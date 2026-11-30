package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"runtime"

	"github.com/slouchcat/slouchcat/server/epgschema"
)

// ErrEPGVersion is returned by OpenEPG for a file whose schema version is not epgschema.Version,
// or that is not empty without one. epg.db is rebuilt, never migrated (ADR 0049): OpenEPG has
// closed its connections then, and the caller (package live/epg) deletes the file with its -wal
// and -shm files and opens it again.
var ErrEPGVersion = errors.New("epg.db has another schema version")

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
func OpenEPG(ctx context.Context, path string) (*EPGDB, error) {
	write, err := openPool(ctx, path, url.Values{"_txlock": {"immediate"}}, 1)
	if err != nil {
		return nil, err
	}
	if err := prepareEPG(ctx, write); err != nil {
		return nil, errors.Join(err, write.Close())
	}
	read, err := openPool(ctx, path, url.Values{"_pragma": {"query_only(1)"}}, max(4, runtime.NumCPU()))
	if err != nil {
		return nil, errors.Join(err, write.Close())
	}
	return &EPGDB{Write: write, Read: read}, nil
}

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
