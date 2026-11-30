package admin

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
)

// seedLive adds a live TV source with every kind of encrypted value, as package live/catalog
// writes them (v2, bound to the row), and returns the plain test values.
func (st *stack) seedLive(t *testing.T) []string {
	t.Helper()
	plain := []string{"https://FAKE-host-1.example.invalid/FAKE-path/list.m3u?token=FAKE-token", "FAKE-live-user", "FAKE-live-pass",
		"FAKE-live-agent", "FAKE-live-header", "http://FAKE-stream.example.invalid/1.ts", "FAKE-list-agent", "https://FAKE-logo.example.invalid/l.png"}
	seal := func(v, table, column string, row int64) string {
		c, err := st.ring.EncryptBound(v, secrets.Binding{Table: table, Column: column, Row: row})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if _, err := st.db.Write.Exec(`INSERT INTO live_sources (id, kind, name, url_enc, site, username_enc, password_enc, user_agent_enc, created_at, updated_at)
		VALUES (1, 'm3u_url', 'Liste', ?, 'https://fake-host-1.example.invalid', ?, ?, ?, 1, 1)`,
		seal(plain[0], "live_sources", "url_enc", 1), seal(plain[1], "live_sources", "username_enc", 1),
		seal(plain[2], "live_sources", "password_enc", 1), seal(plain[3], "live_sources", "user_agent_enc", 1)); err != nil {
		t.Fatal(err)
	}
	exec(t, st.db.Write,
		`INSERT INTO live_source_origins (source_id, origin, added_by, created_at) VALUES (1, 'https://fake-host-1.example.invalid:443', 'default', 1)`,
		`INSERT INTO live_channels (id, name, name_norm, sort_key, number, logo_mode, logo_url_enc, created_at, updated_at)
		   VALUES (1, 'Sender', 'sender', 'sender', 1, 'url', 'v2:placeholder-for-the-update', 1, 1)`,
		// Stage 1b: a group of the source and an own group, both with the channel (no secrets).
		`INSERT INTO live_groups (id, name, source_id, source_key, position, created_at, updated_at)
		   VALUES (1, 'Gruppe', 1, 'Gruppe', 0, 1, 1), (2, 'Eigene', NULL, NULL, 1, 1, 1)`,
		`INSERT INTO live_group_channels (group_id, channel_id, origin) VALUES (1, 1, 'source'), (2, 1, 'manual')`)
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO live_source_headers (source_id, name, value_enc, position) VALUES (1, 'X-Token', ?, 0)`,
			[]any{seal(plain[4], "live_source_headers", "value_enc.x-token", 1)}},
		{`UPDATE live_channels SET logo_url_enc = ? WHERE id = 1`, []any{seal(plain[7], "live_channels", "logo_url_enc", 1)}},
		{`INSERT INTO live_channel_streams (id, channel_id, source_id, rank, url_fp, name_in_source, name_key, url_enc, site, scheme,
		   list_user_agent_enc, logo_url_enc, state_since, seen_at, created_at, updated_at)
		   VALUES (1, 1, 1, 1, ?, 'Sender', 'sender|', ?, 'http://fake-stream.example.invalid', 'http', ?, ?, 1, 1, 1, 1)`,
			[]any{string(bytes.Repeat([]byte("a"), 64)), seal(plain[5], "live_channel_streams", "url_enc", 1),
				seal(plain[6], "live_channel_streams", "list_user_agent_enc", 1), seal(plain[7], "live_channel_streams", "logo_url_enc", 1)}},
	} {
		if _, err := st.db.Write.Exec(q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	return plain
}

// TestBackupWithoutSecretsLivePlaceholder (AK-L-247, AK-L-329, RD-08): every encrypted live value
// of the copy is the placeholder v0:, not NULL; the CHECK rules, integrity_check and
// foreign_key_check pass; a byte search finds neither a test value nor v2: ciphertext; the live
// database keeps its values; a backup with secrets keeps them too. The groups of stage 1b stay in
// the copy without secrets.
func TestBackupWithoutSecretsLivePlaceholder(t *testing.T) {
	ctx := context.Background()
	st := newStack(t, "0.9.0")
	st.seed(t)
	plain := st.seedLive(t)
	b, err := st.svc.CreateBackup(ctx, model.BackupRequest{})
	if err != nil {
		t.Fatal(err)
	}
	db, raw := entryDB(t, readArchive(t, filepath.Join(st.dir, "backups", b.Name), ""))
	for query, want := range map[string]int{
		`SELECT count(*) FROM live_sources WHERE url_enc = 'v0:' AND username_enc = 'v0:' AND password_enc = 'v0:' AND user_agent_enc = 'v0:'`: 1,
		`SELECT count(*) FROM live_source_headers WHERE value_enc = 'v0:'`:                                                                     1,
		`SELECT count(*) FROM live_channel_streams WHERE url_enc = 'v0:' AND list_user_agent_enc = 'v0:' AND logo_url_enc = 'v0:'`:             1,
		`SELECT count(*) FROM live_channel_streams WHERE list_referer_enc IS NULL`:                                                             1,
		`SELECT count(*) FROM live_channels WHERE logo_url_enc = 'v0:'`:                                                                        1,
		`SELECT count(*) FROM live_sources WHERE site = 'https://fake-host-1.example.invalid'`:                                                 1,
		`SELECT count(*) FROM live_group_channels gc JOIN live_groups g ON g.id = gc.group_id WHERE gc.channel_id = 1`:                         2,
	} {
		if got := count(t, db, query); got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}
	var integrity string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Errorf("integrity %q %v", integrity, err)
	}
	if n := count(t, db, "SELECT count(*) FROM pragma_foreign_key_check"); n != 0 {
		t.Errorf("%d foreign key violations", n)
	}
	for _, v := range append(plain, "v2:") {
		if bytes.Contains(raw, []byte(v)) {
			t.Errorf("the copy contains %q", v)
		}
	}
	if count(t, st.db.Read, `SELECT count(*) FROM live_sources WHERE url_enc LIKE 'v2:%'`) != 1 {
		t.Error("the live database lost its values")
	}
	withSecrets, err := st.svc.CreateBackup(ctx, model.BackupRequest{IncludeSecrets: true, Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}
	db2, _ := entryDB(t, readArchive(t, filepath.Join(st.dir, "backups", withSecrets.Name), testPassphrase))
	if count(t, db2, `SELECT count(*) FROM live_sources WHERE url_enc LIKE 'v2:%'`) != 1 {
		t.Error("a backup with secrets lost the live values")
	}
}

// RD-08 for stage 2 (ADR 0049): a backup without secrets holds the address of an EPG source of
// kind url as the placeholder v0:, a file source keeps its row, and no archive holds the
// programme data (epg.db, also as <config>/live-epg.db on a network share).
func TestBackupWithoutSecretsEPGSource(t *testing.T) {
	ctx := context.Background()
	st := newStack(t, "0.9.0")
	st.seed(t)
	const plain = "https://FAKE-epg.example.invalid/FAKE-guide.xml.gz?token=FAKE-epg-token"
	sealed, err := st.ring.EncryptBound(plain, secrets.Binding{Table: "live_epg_sources", Column: "url_enc", Row: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Write.Exec(`INSERT INTO live_epg_sources (id, kind, name, position, url_enc, site, every_minutes, created_at, updated_at)
		VALUES (1, 'url', 'EPG', 0, ?, 'https://fake-epg.example.invalid', 1440, 1, 1)`, sealed); err != nil {
		t.Fatal(err)
	}
	exec(t, st.db.Write, `INSERT INTO live_epg_sources (id, kind, name, position, file_sha256, created_at, updated_at)
		VALUES (2, 'file', 'Datei', 1, '`+strings.Repeat("b", 64)+`', 1, 1)`)
	if err := os.WriteFile(filepath.Join(st.dir, "live-epg.db"), []byte("FAKE-programme-data"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, req := range []model.BackupRequest{{}, {IncludeSecrets: true, Passphrase: testPassphrase}} {
		b, err := st.svc.CreateBackup(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		pass := ""
		if req.IncludeSecrets {
			pass = testPassphrase
		}
		entries := readArchive(t, filepath.Join(st.dir, "backups", b.Name), pass)
		for _, e := range entries {
			if e.name != manifestEntry && e.name != databaseEntry && e.name != keyEntry {
				t.Errorf("archive entry %q (programme data never go into a backup)", e.name)
			}
			if bytes.Contains(e.data, []byte("FAKE-programme-data")) {
				t.Errorf("archive entry %q holds the programme data", e.name)
			}
		}
		db, raw := entryDB(t, entries)
		want := `SELECT count(*) FROM live_epg_sources WHERE id = 1 AND url_enc = 'v0:'`
		if req.IncludeSecrets {
			want = `SELECT count(*) FROM live_epg_sources WHERE id = 1 AND url_enc LIKE 'v2:%'`
		} else {
			for _, v := range []string{plain, "FAKE-epg-token", "v2:"} {
				if bytes.Contains(raw, []byte(v)) {
					t.Errorf("the copy without secrets contains %q", v)
				}
			}
		}
		if got := count(t, db, want); got != 1 {
			t.Errorf("secrets %t: %s = %d, want 1", req.IncludeSecrets, want, got)
		}
		if got := count(t, db, `SELECT count(*) FROM live_epg_sources WHERE id = 2 AND url_enc IS NULL AND site IS NULL`); got != 1 {
			t.Errorf("secrets %t: the file source changed", req.IncludeSecrets)
		}
	}
}
