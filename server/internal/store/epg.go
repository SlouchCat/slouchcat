package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"strings"
	"sync"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/slouchcat/slouchcat/server/epgschema"
)

// ErrEPGVersion is returned by OpenEPG for a file whose schema version is not epgschema.Version,
// that is not empty without one, or whose schema (sqlite_schema) is not the one of epgschema.SQL.
// epg.db is rebuilt, never migrated (ADR 0049): OpenEPG has closed its connections then, and the
// caller (package live/epg) deletes the file with its -wal and -shm files and opens it again.
var ErrEPGVersion = errors.New("epg.db has another schema version")

// ErrEPGCorrupt is returned by OpenEPG for a file that is no SQLite database or is damaged
// (SQLITE_NOTADB, SQLITE_CORRUPT, or PRAGMA quick_check(1) finds a fault); the caller rebuilds it
// like ErrEPGVersion. Any other error (busy, no permission, a full or failing disk) is neither:
// the file stays (C4 of the review of stage 2).
var ErrEPGCorrupt = errors.New("epg.db is damaged")

// epgCorrupt wraps err in ErrEPGCorrupt when SQLite reports a file that is no database or a
// damaged one.
func epgCorrupt(err error) error {
	var se *sqlite.Error
	if errors.As(err, &se) {
		switch se.Code() & 0xFF {
		case sqlite3.SQLITE_NOTADB, sqlite3.SQLITE_CORRUPT:
			return fmt.Errorf("%w: %w", ErrEPGCorrupt, err)
		}
	}
	return err
}

// EPGDB bundles the writer connection and the reader pool of epg.db, the programme data of live
// TV (concept 28, 07-datenmodell.md 3.7, E-28-24 (a)). It is a file of its own beside slouchcat.db,
// with its own pools so a programme import never holds the write lock of slouchcat.db. It is not
// part of any backup and gets no pre-migration copy: everything in it comes again from the EPG
// sources. Queries are in store/epgq, imported only below internal/live (depguard rule "epgq").
type EPGDB struct {
	Write *sql.DB
	Read  *sql.DB
}

// OpenEPG opens epg.db at path in WAL mode, with one writer connection and a query-only reader
// pool. A missing or empty file gets the schema of package epgschema. Choosing the place (cache,
// or the config directory when the cache is on a network share) and rebuilding on ErrEPGVersion
// is the job of package live/epg, which keeps every file access of live TV programme data in one
// package.
//
// Both pools run with trusted_schema off: a view or trigger in the file never calls a function
// with side effects, and the schema is checked against epgschema.SQL before anything reads it.
func OpenEPG(ctx context.Context, path string) (*EPGDB, error) {
	write, err := openPool(ctx, path, url.Values{"_txlock": {"immediate"}, "_pragma": {"trusted_schema(0)"}}, 1)
	if err != nil {
		return nil, epgCorrupt(err)
	}
	if err := prepareEPG(ctx, write); err != nil {
		return nil, errors.Join(epgCorrupt(err), write.Close())
	}
	read, err := openPool(ctx, path, url.Values{"_pragma": {"query_only(1)", "trusted_schema(0)"}}, max(4, runtime.NumCPU()))
	if err != nil {
		return nil, errors.Join(epgCorrupt(err), write.Close())
	}
	return &EPGDB{Write: write, Read: read}, nil
}

// epgSchemaQuery lists the schema objects that epgschema.SQL creates (the statistics tables of
// SQLite aside), in a stable order.
const epgSchemaQuery = `SELECT type, name, tbl_name, coalesce(sql, '') FROM sqlite_schema
WHERE name NOT LIKE 'sqlite_%' ORDER BY type, name`

// schemaDigest is the SHA-256 of the rows of epgSchemaQuery.
func schemaDigest(ctx context.Context, q interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}) ([sha256.Size]byte, error) {
	rows, err := q.QueryContext(ctx, epgSchemaQuery)
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	defer func() { _ = rows.Close() }()
	h := sha256.New()
	for rows.Next() {
		var typ, name, tbl, text string
		if err := rows.Scan(&typ, &name, &tbl, &text); err != nil {
			return [sha256.Size]byte{}, err
		}
		_, _ = fmt.Fprintf(h, "%q %q %q %q\n", typ, name, tbl, text)
	}
	if err := rows.Err(); err != nil {
		return [sha256.Size]byte{}, err
	}
	return [sha256.Size]byte(h.Sum(nil)), nil
}

// wantSchema is the digest of epgschema.SQL applied to an empty database in memory, computed once.
var wantSchema = sync.OnceValues(func() ([sha256.Size]byte, error) {
	db, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, epgschema.SQL); err != nil {
		return [sha256.Size]byte{}, fmt.Errorf("epg.db: schema in memory: %w", err)
	}
	return schemaDigest(ctx, db)
})

// Close closes the reader pool and the writer.
func (db *EPGDB) Close() error {
	return errors.Join(db.Read.Close(), db.Write.Close())
}

// prepareEPG checks the schema version and applies the schema to an empty file, all in one
// immediate transaction, so two servers racing on a new file cannot both create it.
func prepareEPG(ctx context.Context, db *sql.DB) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("epg.db: begin: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	var version int64
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("epg.db: read version: %w", err)
	}
	switch version {
	case epgschema.Version:
		if err := checkEPGFile(ctx, tx); err != nil {
			return err
		}
		return tx.Commit()
	case 0:
		var objects int64
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema").Scan(&objects); err != nil {
			return fmt.Errorf("epg.db: read schema: %w", err)
		}
		if objects > 0 {
			return fmt.Errorf("%w: found version 0 with %d schema objects, want %d", ErrEPGVersion, objects, epgschema.Version)
		}
	default:
		return fmt.Errorf("%w: found %d, want %d", ErrEPGVersion, version, epgschema.Version)
	}
	if _, err := tx.ExecContext(ctx, epgschema.SQL); err != nil {
		return fmt.Errorf("epg.db: create schema: %w", err)
	}
	// PRAGMA takes no parameters; the version is a constant of this program.
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", epgschema.Version)); err != nil {
		return fmt.Errorf("epg.db: set version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("epg.db: commit schema: %w", err)
	}
	return nil
}

// checkEPGFile checks an epg.db of the current version: its schema is exactly the one of
// epgschema.SQL (a changed or added view, trigger or table is ErrEPGVersion, S5 of the review of
// stage 2), and PRAGMA quick_check(1) finds no fault (ErrEPGCorrupt).
func checkEPGFile(ctx context.Context, tx *sql.Tx) error {
	want, err := wantSchema()
	if err != nil {
		return err
	}
	got, err := schemaDigest(ctx, tx)
	if err != nil {
		return fmt.Errorf("epg.db: read schema: %w", err)
	}
	if got != want {
		return fmt.Errorf("%w: the schema differs from version %d", ErrEPGVersion, epgschema.Version)
	}
	var check string
	if err := tx.QueryRowContext(ctx, "PRAGMA quick_check(1)").Scan(&check); err != nil {
		return fmt.Errorf("epg.db: quick check: %w", err)
	}
	if check != "ok" {
		return fmt.Errorf("%w: quick check failed", ErrEPGCorrupt)
	}
	return nil
}

// FTSQueryRefused reports whether err is SQLite refusing an FTS5 query expression (a syntax
// error of the MATCH text): the search of the guide answers it as no hit. Any other error, busy,
// I/O or a damaged index among them, is not.
func FTSQueryRefused(err error) bool {
	var se *sqlite.Error
	if !errors.As(err, &se) || se.Code()&0xFF != sqlite3.SQLITE_ERROR {
		return false
	}
	// The messages of the expression parser of FTS5 ("fts5: syntax error near ...", "fts5: ...
	// queries are not supported", "unterminated string").
	msg := se.Error()
	return strings.Contains(msg, "fts5:") || strings.Contains(msg, "unterminated string")
}
