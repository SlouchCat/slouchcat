package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

type myMediaRow struct {
	id, key              string
	library              sql.NullInt64
	position             int64
	sidebar, home, mtime int64
}

func myMediaRows(t *testing.T, db *sql.DB) []myMediaRow {
	t.Helper()
	rows, err := db.Query(`SELECT id, key, library_id, position, hide_sidebar, hide_home, updated_at FROM my_media ORDER BY position, id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []myMediaRow
	for rows.Next() {
		var r myMediaRow
		if err := rows.Scan(&r.id, &r.key, &r.library, &r.position, &r.sidebar, &r.home, &r.mtime); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// Migration 00090 (concept 28, 07-datenmodell.md 3.11, DR-23): «Meine Medien» rebuilt with the key
// livetv. Run on the frozen state of the previous version (android.sql, migrated to 00086) like the
// server does at start (AK-L-279): the backup with VACUUM INTO holds the state before the live
// migrations, foreign_key_check is empty, every row of my_media is kept with its flags, the
// entries behind Radio move one place down and livetv stands directly behind Radio, in the side
// navigation and without a tile (row count before + 1). The trigger of 00059 works again on the
// rebuilt table, and the closed list still refuses other keys.
func TestMigration00090MyMediaLiveTV(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cfg := t.TempDir()
	replay(t, filepath.Join(cfg, FileName), frozenState(t, "android.sql"))
	opts := testOptions(t, cfg)
	opts.migrations = migrationsBefore(t, "00087")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	// A hand-made order: picks in front of Radio, collections hidden in the side navigation.
	mustExec(t, db.Write, `UPDATE my_media SET position = position + 1 WHERE id <> 'picks'`)
	mustExec(t, db.Write, `UPDATE my_media SET position = 0 WHERE id = 'picks'`)
	mustExec(t, db.Write, `UPDATE my_media SET hide_sidebar = 1, updated_at = 7 WHERE id = 'collections'`)
	before := myMediaRows(t, db.Write)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	backupsBefore := backups(t, cfg)

	opts = testOptions(t, cfg)
	opts.now = func() time.Time { return time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC) }
	db, err = Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for query, want := range map[string]int64{
		`SELECT count(*) FROM goose_db_version WHERE version_id BETWEEN 87 AND 90 AND is_applied = 1`:   4,
		`SELECT count(*) FROM pragma_foreign_key_check`:                                                 0,
		`SELECT count(*) FROM sqlite_master WHERE name = 'my_media_new'`:                                0,
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'my_media_library'`:         1,
		`SELECT count(*) FROM sqlite_master WHERE type = 'trigger' AND name = 'my_media_library_added'`: 1,
		`SELECT count(*) FROM live_visible_channels`:                                                    0,
	} {
		if got := queryInt(t, db.Read, query).Int64; got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}

	// The backup before the live migrations holds the state of the previous version.
	newer := slices.DeleteFunc(backups(t, cfg), func(p string) bool { return slices.Contains(backupsBefore, p) })
	if len(newer) != 1 {
		t.Fatalf("backups before the live migrations %v, want one", newer)
	}
	bak, err := sql.Open("sqlite", "file:"+newer[0]+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer bak.Close()
	var top int64
	if err := bak.QueryRow(`SELECT max(version_id) FROM goose_db_version WHERE is_applied = 1`).Scan(&top); err != nil || top != 86 {
		t.Errorf("backup at version %d (%v), want 86", top, err)
	}
	if err := bak.QueryRow(`SELECT name FROM sqlite_master WHERE name = 'live_config'`).Scan(new(string)); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("backup holds live tables: %v", err)
	}
	if got := myMediaRows(t, bak); !slices.Equal(got, before) {
		t.Errorf("backup my_media %v, want %v", got, before)
	}

	after := myMediaRows(t, db.Read)
	if len(after) != len(before)+1 {
		t.Fatalf("my_media holds %d rows, want %d + 1", len(after), len(before))
	}
	radio := slices.IndexFunc(before, func(r myMediaRow) bool { return r.id == "radio" })
	want := slices.Clone(before)
	for i := range want {
		if want[i].position > before[radio].position {
			want[i].position++
		}
	}
	want = slices.Insert(want, radio+1, myMediaRow{id: "livetv", key: "livetv", position: before[radio].position + 1, home: 1})
	if !slices.Equal(after, want) {
		t.Errorf("my_media after 00090\n got %v\nwant %v", after, want)
	}

	// The trigger of 00059: a new library behind the last library, livetv moves one place down.
	mustExec(t, db.Write, `INSERT INTO libraries (id, name, kind, created_at, updated_at) VALUES (99, 'Neu', 'video', 9, 9)`)
	added := myMediaRows(t, db.Read)
	lastLibrary := -1
	for i, r := range added {
		if r.key == "library" && r.id != "library:99" {
			lastLibrary = i
		}
	}
	if lastLibrary < 0 || lastLibrary+1 >= len(added) || added[lastLibrary+1].id != "library:99" || added[lastLibrary+1].home != 0 || added[lastLibrary+1].sidebar != 0 {
		t.Errorf("after a new library my_media = %v, want library:99 behind the last library, visible", added)
	}
	mustExec(t, db.Write, `DELETE FROM libraries WHERE id = 99`)

	for what, q := range map[string]string{
		"an unknown key":          `INSERT INTO my_media (id, key, position, updated_at) VALUES ('live', 'live', 9, 0)`,
		"livetv with a library":   `UPDATE my_media SET library_id = 1 WHERE id = 'livetv'`,
		"livetv a second time":    `INSERT INTO my_media (id, key, position, updated_at) VALUES ('livetv', 'livetv', 9, 0)`,
		"livetv under another id": `INSERT INTO my_media (id, key, position, updated_at) VALUES ('tv', 'livetv', 9, 0)`,
	} {
		if _, err := db.Write.ExecContext(ctx, q); err == nil {
			t.Errorf("%s was accepted", what)
		}
	}
}

// Without a Radio entry the new entry goes to the end.
func TestMigration00090WithoutRadio(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	opts := testOptions(t, dir)
	opts.migrations = migrationsBefore(t, "00090")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, db.Write, `DELETE FROM my_media WHERE id = 'radio'`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(ctx, testOptions(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	got := myMediaRows(t, db.Read)
	ids := make([]string, len(got))
	for i, r := range got {
		ids[i] = r.id
	}
	if !slices.Equal(ids, []string{"collections", "picks", "livetv"}) || got[2].position != got[1].position+1 {
		t.Errorf("my_media without radio %v, want livetv at the end", got)
	}
}
