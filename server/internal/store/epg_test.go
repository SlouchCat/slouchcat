package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/epgschema"
	"github.com/slouchcat/slouchcat/server/internal/store/epgq"
)

func openTestEPG(t *testing.T, path string) *EPGDB {
	t.Helper()
	db, err := OpenEPG(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// A new file gets the schema and the version; opening it again keeps both (07-datenmodell.md 3.7).
func TestOpenEPGCreatesSchema(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "odd name #1 %20 ?", "epg.db")
	if err := os.Mkdir(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	db, err := OpenEPG(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("epg.db not created at the given path: %v", err)
	}
	var version int64
	var mode string
	if err := db.Read.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != epgschema.Version {
		t.Fatalf("user_version = %d, %v; want %d", version, err, epgschema.Version)
	}
	if err := db.Read.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode = %q, %v; want wal", mode, err)
	}
	want := []string{"epg_channels", "epg_images", "epg_programmes", "epg_stage", "epg_suggestions", "epg_titles", "epg_titles_fts"}
	if got := epgTables(t, db.Read); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("tables = %v, want %v", got, want)
	}
	if _, err := db.Read.ExecContext(ctx, "INSERT INTO epg_images (url_sha256, state, fetched_at) VALUES (?, 'ok', 1)", strings.Repeat("a", 64)); err == nil {
		t.Fatal("the reader pool accepted a write; it must be query-only")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	again := openTestEPG(t, path)
	if err := again.Read.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != epgschema.Version {
		t.Fatalf("user_version after reopening = %d, %v", version, err)
	}
}

// epgTables lists the tables and virtual tables of epg.db, without the shadow tables of FTS5.
func epgTables(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM sqlite_schema WHERE type = 'table'
		AND name NOT LIKE 'sqlite_%' AND name NOT LIKE 'epg_titles_fts_%' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return names
}

// FTS5 with external content works in modernc.org/sqlite (OT-28-34): the triggers keep the index
// in step on insert, update and delete, prefixes from two characters and folded diacritics match.
func TestEPGTitleSearchFTS5(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestEPG(t, filepath.Join(t.TempDir(), "epg.db"))
	for _, s := range []string{
		"INSERT INTO epg_titles (id, kind, text, text_norm) VALUES (1, 'title', 'Abendschau', 'abendschau')",
		"INSERT INTO epg_titles (id, kind, text, text_norm) VALUES (2, 'title', 'Café Zürich', 'cafe zurich')",
		"INSERT INTO epg_titles (id, kind, text, text_norm) VALUES (3, 'subtitle', 'Die Rückkehr', 'die ruckkehr')",
		"INSERT INTO epg_titles (id, kind, text, text_norm) VALUES (4, 'title', 'Wetter', 'wetter')",
	} {
		if _, err := db.Write.ExecContext(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	search := func(match string) []int64 {
		t.Helper()
		rows, err := db.Read.QueryContext(ctx, `SELECT t.id FROM epg_titles_fts f JOIN epg_titles t ON t.id = f.rowid
			WHERE epg_titles_fts MATCH ? ORDER BY t.id`, match)
		if err != nil {
			t.Fatalf("MATCH %q: %v", match, err)
		}
		defer rows.Close()
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return ids
	}
	check := func(match string, want ...int64) {
		t.Helper()
		if got := search(match); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("MATCH %q = %v, want %v", match, got, want)
		}
	}
	check(`"zurich"`, 2)
	check(`"cafe"*`, 2)
	check(`"ab"*`, 1)
	check(`"ruck"*`, 3)
	check(`"wetter"`, 4)

	if _, err := db.Write.ExecContext(ctx, "UPDATE epg_titles SET text = 'Morgenschau', text_norm = 'morgenschau' WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	check(`"abendschau"`)
	check(`"morgen"*`, 1)
	if _, err := db.Write.ExecContext(ctx, "DELETE FROM epg_titles WHERE id = 4"); err != nil {
		t.Fatal(err)
	}
	check(`"wetter"`)
	if _, err := db.Write.ExecContext(ctx, "INSERT INTO epg_titles_fts (epg_titles_fts) VALUES ('integrity-check')"); err != nil {
		t.Fatalf("FTS5 index out of step with epg_titles: %v", err)
	}
}

// Programmes belong to their EPG channel (cascade) and satisfy the checks of the draft; the
// generated package epgq reads the schema (sqlc check query).
func TestEPGProgrammesAndQueries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestEPG(t, filepath.Join(t.TempDir(), "epg.db"))
	for _, s := range []string{
		`INSERT INTO epg_channels (id, source_id, xmltv_id, display_names, name_norm, last_seen_at)
			VALUES (1, 7, 'one.invalid', '["One"]', 'one', 1), (2, 8, 'two.invalid', '["Two"]', 'two', 1)`,
		"INSERT INTO epg_titles (id, kind, text, text_norm) VALUES (1, 'title', 'News', 'news')",
		`INSERT INTO epg_programmes (epg_channel_id, start_utc, stop_utc, title_id, title_norm)
			VALUES (1, 1000, 2000, 1, 'news'), (1, 1000, 3000, 1, 'news'), (1, 3000, NULL, 1, 'news'),
			       (2, 1000, 2000, 1, 'news')`,
		"INSERT INTO epg_suggestions (channel_id, epg_channel_id, rank, reason) VALUES (5, 1, 90, 'name_unique')",
	} {
		if _, err := db.Write.ExecContext(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	q := epgq.New(db.Read)
	if n, err := q.CountSourceProgrammes(ctx, 7); err != nil || n != 3 {
		t.Fatalf("CountSourceProgrammes(7) = %d, %v; want 3 (overlaps with the same start allowed)", n, err)
	}
	for name, s := range map[string]string{
		"stop before start": "INSERT INTO epg_programmes (epg_channel_id, start_utc, stop_utc, title_id, title_norm) VALUES (1, 5000, 5000, 1, 'news')",
		"unknown channel":   "INSERT INTO epg_programmes (epg_channel_id, start_utc, title_id, title_norm) VALUES (99, 5000, 1, 'news')",
		"names not JSON":    "INSERT INTO epg_channels (source_id, xmltv_id, display_names, name_norm, last_seen_at) VALUES (7, 'x.invalid', 'One', 'one', 1)",
		"rank out of range": "INSERT INTO epg_suggestions (channel_id, epg_channel_id, rank, reason) VALUES (6, 1, 95, 'name_unique')",
		"duplicate channel": "INSERT INTO epg_channels (source_id, xmltv_id, display_names, name_norm, last_seen_at) VALUES (7, 'one.invalid', '[]', 'one', 1)",
	} {
		if _, err := db.Write.ExecContext(ctx, s); err == nil {
			t.Errorf("%s: insert accepted, want a constraint error", name)
		}
	}
	if _, err := db.Write.ExecContext(ctx, "DELETE FROM epg_channels WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	var left int64
	if err := db.Read.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM epg_programmes) + (SELECT count(*) FROM epg_suggestions)").Scan(&left); err != nil || left != 1 {
		t.Fatalf("rows left after deleting the channel = %d, %v; want 1 (cascade)", left, err)
	}
}

// A file with another version, or a foreign file without a version, is refused with
// ErrEPGVersion, the signal of package live/epg to rebuild it (AK-L-118 part); after deleting
// it, OpenEPG builds it anew.
func TestOpenEPGWrongVersion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, setup := range map[string]string{
		"newer version":            fmt.Sprintf("CREATE TABLE epg_channels (id INTEGER PRIMARY KEY); PRAGMA user_version = %d", epgschema.Version+1),
		"foreign file, no version": "CREATE TABLE notes (id INTEGER PRIMARY KEY)",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "epg.db")
			raw, err := openPool(ctx, path, nil, 1)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := raw.ExecContext(ctx, setup); err != nil {
				t.Fatal(err)
			}
			if err := raw.Close(); err != nil {
				t.Fatal(err)
			}

			if db, err := OpenEPG(ctx, path); !errors.Is(err, ErrEPGVersion) {
				if db != nil {
					_ = db.Close()
				}
				t.Fatalf("OpenEPG = %v, want ErrEPGVersion", err)
			}
			for _, suffix := range []string{"", "-wal", "-shm"} {
				if err := os.Remove(path + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
			}
			db := openTestEPG(t, path)
			if got := epgTables(t, db.Read); len(got) != 7 {
				t.Fatalf("rebuilt tables = %v", got)
			}
		})
	}
}

// S5 of the review of stage 2: a file of the current version whose schema was changed (a view, a
// trigger, a changed table) is refused with ErrEPGVersion and rebuilt; both pools run with
// trusted_schema off.
func TestOpenEPGChangedSchema(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, change := range map[string]string{
		"view":          "CREATE VIEW epg_x AS SELECT 1",
		"trigger":       "CREATE TRIGGER epg_x AFTER INSERT ON epg_images BEGIN DELETE FROM epg_titles; END",
		"changed table": "ALTER TABLE epg_images ADD COLUMN extra TEXT",
		"dropped index": "DROP INDEX epg_programmes_icon",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "epg.db")
			db, err := OpenEPG(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			for _, pool := range []*sql.DB{db.Write, db.Read} {
				var trusted int
				if err := pool.QueryRowContext(ctx, "PRAGMA trusted_schema").Scan(&trusted); err != nil || trusted != 0 {
					t.Errorf("trusted_schema = %d, %v", trusted, err)
				}
			}
			if _, err := db.Write.ExecContext(ctx, change); err != nil {
				t.Fatal(err)
			}
			_ = db.Close()
			if db, err := OpenEPG(ctx, path); !errors.Is(err, ErrEPGVersion) {
				if db != nil {
					_ = db.Close()
				}
				t.Fatalf("OpenEPG = %v, want ErrEPGVersion", err)
			}
		})
	}
	// The same schema opens again.
	path := filepath.Join(t.TempDir(), "epg.db")
	db, err := OpenEPG(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	openTestEPG(t, path)
}

// C4 of the review of stage 2: a file that is no database is ErrEPGCorrupt (the caller rebuilds
// it); an error of the file system is neither ErrEPGCorrupt nor ErrEPGVersion (the file stays).
func TestOpenEPGCorruptAndOtherErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	junk := filepath.Join(dir, "junk.db")
	if err := os.WriteFile(junk, []byte(strings.Repeat("kein SQLite ", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
	if db, err := OpenEPG(ctx, junk); !errors.Is(err, ErrEPGCorrupt) {
		if db != nil {
			_ = db.Close()
		}
		t.Fatalf("junk: %v, want ErrEPGCorrupt", err)
	}
	// A damaged page: the header stays, a page of a table is overwritten.
	path := filepath.Join(dir, "epg.db")
	db, err := OpenEPG(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2000 {
		if _, err := db.Write.ExecContext(ctx, "INSERT INTO epg_titles (kind, text, text_norm) VALUES ('title', ?, ?)",
			fmt.Sprintf("Titel %d %s", i, strings.Repeat("x", 100)), "t"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Write.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	copy(b[len(b)-3*4096:], strings.Repeat("\xff", 4096))
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if db, err := OpenEPG(ctx, path); !errors.Is(err, ErrEPGCorrupt) {
		if db != nil {
			_ = db.Close()
		}
		t.Fatalf("damaged page: %v, want ErrEPGCorrupt", err)
	}
	// No permission on the directory: another error, the file is not touched.
	if os.Geteuid() != 0 {
		locked := filepath.Join(t.TempDir(), "locked")
		if err := os.Mkdir(locked, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(locked, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
		_, err := OpenEPG(ctx, filepath.Join(locked, "epg.db"))
		if err == nil || errors.Is(err, ErrEPGCorrupt) || errors.Is(err, ErrEPGVersion) {
			t.Fatalf("no permission: %v", err)
		}
	}
}

// epg.db is a store of its own (E-28-24 (a), AK-L-118 part): slouchcat.db holds none of its
// tables, and a write transaction held on epg.db does not block a write to slouchcat.db.
func TestEPGSeparateFromMainDatabase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	main, err := Open(ctx, testOptions(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	defer main.Close()
	epg := openTestEPG(t, filepath.Join(dir, "live-epg.db"))

	var mainEPG int64
	if err := main.Read.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema WHERE name LIKE 'epg\\_%' ESCAPE '\\'").Scan(&mainEPG); err != nil || mainEPG != 0 {
		t.Fatalf("slouchcat.db has %d epg_ objects, %v; want 0", mainEPG, err)
	}
	var epgMain int64
	if err := epg.Read.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema WHERE name IN ('settings', 'live_channels', 'live_epg_sources')").Scan(&epgMain); err != nil || epgMain != 0 {
		t.Fatalf("epg.db has %d tables of slouchcat.db, %v; want 0", epgMain, err)
	}

	tx, err := epg.Write.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "INSERT INTO epg_images (url_sha256, url, state, fetched_at) VALUES (?, 'https://x.invalid/b', 'ok', 1)", strings.Repeat("b", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err := main.Write.ExecContext(ctx, "CREATE TABLE test_epg_probe (id INTEGER PRIMARY KEY) STRICT"); err != nil {
		t.Fatalf("write to slouchcat.db while epg.db holds its write lock: %v", err)
	}
}

// No programme query or schema line names items, media_files or tracks (rule 2): the itemsaccess
// analyzer checks the generated store/epgq, this test the sources, comments included.
func TestEPGSourcesNoTitleTables(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(filepath.Join("..", "..", "queries", "epg", "*.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no queries found in queries/epg")
	}
	files = append(files, filepath.Join("..", "..", "epgschema", "epg.sql"))
	title := regexp.MustCompile(`(?i)\b(items|media_files|tracks)\b`)
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(data), "\n") {
			if m := title.FindString(line); m != "" {
				t.Errorf("%s:%d names %s (rule 2)", filepath.Base(f), i+1, m)
			}
		}
	}
}

// C8 of the review of stage 2: FTSQueryRefused names a refused MATCH expression and nothing else.
func TestFTSQueryRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestEPG(t, filepath.Join(t.TempDir(), "epg.db"))
	for _, expr := range []string{`"open`, `AND`, `tatort AND`, `(`} {
		_, err := db.Read.ExecContext(ctx, `SELECT rowid FROM epg_titles_fts WHERE epg_titles_fts MATCH ?`, expr)
		if !FTSQueryRefused(err) {
			t.Errorf("%q: syntax error not refused: %v", expr, err)
		}
	}
	_, err := db.Read.ExecContext(ctx, `SELECT rowid FROM epg_titles_gone WHERE x MATCH ?`, `a`)
	if err == nil || FTSQueryRefused(err) {
		t.Errorf("another error counted as refused: %v", err)
	}
	if FTSQueryRefused(nil) || FTSQueryRefused(errors.New("fts5: not from sqlite")) {
		t.Error("nil or a foreign error counted as refused")
	}
}
