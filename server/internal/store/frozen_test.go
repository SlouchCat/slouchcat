package store

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Every frozen milestone state in testdata/db/*.sql must load into an empty database and
// migrate to the current schema without foreign key violations (plan 6.2 point 4, risk
// "Datenmodell-Migrationen"). The file is replayed with the plain driver, then Open runs the
// pending migrations (with the pre-migration backup) exactly as the server does at startup.
// Whatever row order a state stored, migration 00021 (M11, ADR 0011) leaves exactly the eight
// keys of today on the positions 0 to 7, spotlight first and released directly behind recent.
func TestFrozenStatesMigrate(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("..", "..", "..", "testdata", "db")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var states []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			states = append(states, e.Name())
		}
	}
	if len(states) == 0 {
		t.Fatal("no frozen states in testdata/db; every milestone from M1a on adds one")
	}
	for _, name := range states {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			script, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			cfg := t.TempDir()
			replay(t, filepath.Join(cfg, FileName), string(script))
			db, err := Open(context.Background(), Options{ConfigDir: cfg, Version: "frozen-test", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
			if err != nil {
				t.Fatalf("migrate frozen state: %v", err)
			}
			defer db.Close()
			var n int
			if err := db.Read.QueryRow(`SELECT count(*) FROM items`).Scan(&n); err != nil {
				t.Fatalf("items table after migration: %v", err)
			}
			if n == 0 {
				t.Error("frozen state should carry sample items")
			}
			var violations int
			if err := db.Read.QueryRow(`SELECT count(*) FROM pragma_foreign_key_check`).Scan(&violations); err != nil {
				t.Fatalf("foreign_key_check: %v", err)
			}
			if violations != 0 {
				t.Errorf("foreign_key_check after migration: %d violations", violations)
			}
			order := homeRowOrder(t, db)
			// The eight rows of 00021, «Meine Medien» and one row per library (00035, concept 15
			// P-7; TestMigration00035HomeRows checks where the migration puts them) and «Meine
			// Sender» (00039, concept 16 stage 2; TestMigration00039RadioStage2) and «Erfüllte Wünsche»
			// (00079, concept 25; TestMigration00079HomeRowsWishes).
			var libraries int
			if err := db.Read.QueryRow(`SELECT count(*) FROM libraries`).Scan(&libraries); err != nil {
				t.Fatal(err)
			}
			want := []string{"collections", "continue", "genres", "libraries", "picks", "radio", "recent", "released", "spotlight", "watchlist", "wishes"}
			for range libraries {
				want = append(want, "library")
			}
			if keys := slices.Sorted(slices.Values(order)); !slices.Equal(keys, slices.Sorted(slices.Values(want))) {
				t.Errorf("home_rows keys = %v, want %v", keys, want)
			}
			if len(order) > 0 && order[0] != "spotlight" {
				t.Errorf("home_rows order %v, want spotlight first", order)
			}
			if r := slices.Index(order, "recent"); r < 0 || slices.Index(order, "released") != r+1 {
				t.Errorf("home_rows order %v, want released directly behind recent", order)
			}
			// «Meine Medien» (migration 00059): every library once, radio, collections and picks;
			// livetv since migration 00090 (concept 28).
			var media, mediaLibraries int
			if err := db.Read.QueryRow(`SELECT count(*), count(DISTINCT library_id) FROM my_media`).Scan(&media, &mediaLibraries); err != nil {
				t.Fatal(err)
			}
			if media != libraries+4 || mediaLibraries != libraries {
				t.Errorf("my_media holds %d entries for %d libraries, want one per library and radio, livetv, collections, picks", media, mediaLibraries)
			}
			// What a state of its own must hold, checked on the database this subtest migrated
			// anyway instead of replaying and migrating it a second time.
			if check := frozenCoverage[name]; check != nil {
				check(t, db)
			}
		})
	}
}

// homeRowOrder returns the keys of home_rows by position and fails the test unless the positions
// are exactly 0 to n-1.
func homeRowOrder(t *testing.T, db *DB) []string {
	t.Helper()
	rows, err := db.Read.Query(`SELECT key, position FROM home_rows ORDER BY position, key`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var key string
		var pos int
		if err := rows.Scan(&key, &pos); err != nil {
			t.Fatal(err)
		}
		if pos != len(keys) {
			t.Errorf("home_rows: %s on position %d, want %d (positions 0 to n-1)", key, pos, len(keys))
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return keys
}

// Dump followed by replay yields the same tables, rows and schema objects.
func TestDumpRoundTrip(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	seedTree(t, db.Write)
	addFile(t, db.Write, "01FILE0000000000000000000A", idEp1, "Show/Season 01/E1.mkv")
	mustExec(t, db.Write, `UPDATE media_files SET keyframes = X'0001ff' WHERE id = '01FILE0000000000000000000A'`)

	var buf bytes.Buffer
	if err := Dump(context.Background(), db.Read, &buf); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"CREATE TABLE items", "CREATE VIEW visible_items", "CREATE TRIGGER items_rating_update",
		`INSERT INTO "goose_db_version"`, "X'0001ff'", "'Show'"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("dump lacks %q", want)
		}
	}
	cfg := t.TempDir()
	replay(t, filepath.Join(cfg, FileName), buf.String())
	again, err := Open(context.Background(), Options{ConfigDir: cfg, Version: "t", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	for _, q := range []string{`SELECT count(*) FROM items`, `SELECT count(*) FROM visible_items`, `SELECT count(*) FROM sqlite_master`,
		`SELECT count(*) FROM search_index`, `SELECT count(*) FROM search_index WHERE search_index MATCH '"sh"*'`} {
		var a, b int
		if err := db.Read.QueryRow(q).Scan(&a); err != nil {
			t.Fatal(err)
		}
		if err := again.Read.QueryRow(q).Scan(&b); err != nil {
			t.Fatal(err)
		}
		if a != b {
			t.Errorf("%s: original %d, replayed %d", q, a, b)
		}
	}
}

// replay writes script into a new database file at path with the plain driver.
//
// synchronous(OFF): the dump is one statement per line, and on a new file the plain driver is in
// rollback-journal mode, so every INSERT is a transaction of its own with four fsyncs (journal,
// directory, journal, database). A state of 1600 rows cost 33 s of waiting on the disk, and the
// fsyncs of parallel tests queue behind each other in the file system's journal: the package
// used 3 of 24 cores, and its migration tests took 150 s each (measured 26 November 2026). The
// file is a throwaway copy in the test's own directory that store.Open reads in the same process
// right after, so durability across a power loss buys nothing here; the rows, the schema and
// what store.Open then does with them are the same.
func replay(t *testing.T, path, script string) {
	t.Helper()
	dsn := (&url.URL{Scheme: "file", Path: path, RawQuery: url.Values{"_pragma": {"foreign_keys(0)", "synchronous(OFF)"}}.Encode()}).String()
	raw, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(script); err != nil {
		t.Fatalf("replay: %v", err)
	}
}
