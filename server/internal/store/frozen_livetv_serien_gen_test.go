//go:build freeze

package store

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

// TestFreezeLiveTVSerien writes testdata/db/livetv-serien.sql, the frozen state after live TV stage 6
// (concept 28): livetv-aufnahmen.sql migrated to the newest migration (the rules, 00100 at the time
// of writing) with the invented rows of liveTVSerienRows, dumped with Dump. It only exists with the
// build tag freeze, so no normal run writes into testdata:
//
//	go test -tags freeze ./internal/store -run TestFreezeLiveTVSerien
//
// When the migration of the rules gets another number (the merge with stage 5 brings its own 00100,
// then the rules are 00101), run it again: the state then records the right versions. The rows do
// not depend on the number.
func TestFreezeLiveTVSerien(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "testdata", "db")
	script, err := os.ReadFile(filepath.Join(dir, "livetv-aufnahmen.sql"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := t.TempDir()
	replay(t, filepath.Join(cfg, FileName), string(script))
	ctx := context.Background()
	db, err := Open(ctx, Options{ConfigDir: cfg, Version: "frozen-livetv-serien", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatalf("migrate livetv-aufnahmen.sql: %v", err)
	}
	defer db.Close()
	if _, err := db.Write.ExecContext(ctx, liveTVSerienRows); err != nil {
		t.Fatalf("rows of stage 6: %v", err)
	}
	var out bytes.Buffer
	if err := Dump(ctx, db.Write, &out); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "livetv-serien.sql"), out.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// liveTVSerienRows are the invented rows of stage 6 (stamp 4 December 2026, 06:00 UTC =
// 1796364000000): a series of the administrator on «Fiktiv Eins» with «Behalte die letzten 5», a
// series on all channels with every filter (window over midnight, Monday to Friday, first runs only,
// onscreen and subtitle marks) and a period, a recurring rule on «Fiktiv Zwei» with N 2, the resting
// recurring rule of the child (owner with an age limit), a series whose channel is gone; the memory
// with every system; the appointments and recordings of the rules: planned with an episode key,
// recorded, recurring recorded and planned, skipped, failed with its key given back, one of a rule
// ended with «behalten» (rule_id NULL) and the resting one of the child.
const liveTVSerienRows = `
INSERT INTO live_recording_rules (id, kind, profile_id, account_id, channel_id, all_channels, name, title_norm, epg_source_id,
	origin_prog_start, match_onscreen, match_subtitle, weekdays, start_minute, duration_minutes, tz, window_from_minute,
	window_to_minute, first_run_only, pre_minutes, post_minutes, retention_days, keep_last, state, created_at, updated_at) VALUES
('01KBFRZ0RUL000000000000001', 'series', 1, 1, 1, 0, 'Testserie Beta', 'testserie beta', 1, 1796412900000, 0, 0, NULL, NULL,
	NULL, 'Europe/Zurich', NULL, NULL, 0, 3, 15, NULL, 5, 'active', 1796277600000, 1796360400000),
('01KBFRZ0RUL000000000000002', 'series', 1, 1, NULL, 1, 'Testserie Delta', 'testserie delta', 1, 1796394600000, 1, 1, 31,
	NULL, NULL, 'Europe/Zurich', 1290, 120, 1, 0, 0, 30, NULL, 'active', 1796277600000, 1796277600000),
('01KBFRZ0RUL000000000000003', 'recurring', 1, 1, 2, 0, 'Fiktiv Zwei, Mo-Fr 19:30', NULL, NULL, NULL, 0, 0, 31, 1170, 25,
	'Europe/Zurich', NULL, NULL, 0, 0, 0, NULL, 2, 'active', 1796191200000, 1796191200000),
('01KBFRZ0RUL000000000000004', 'recurring', 3, 1, 1, 0, 'Fiktiv Eins, Sa 09:00', NULL, NULL, NULL, 0, 0, 32, 540, 30,
	'Europe/Zurich', NULL, NULL, 0, 0, 0, NULL, NULL, 'suspended', 1796191200000, 1796320800000),
('01KBFRZ0RUL000000000000005', 'series', 1, 1, 5, 0, 'Testserie Gamma', 'testserie gamma', 1, 1796000000000, 0, 0, NULL, NULL,
	NULL, 'Europe/Zurich', NULL, NULL, 0, 3, 15, NULL, NULL, 'channel_gone', 1795990000000, 1796000001000);

INSERT INTO live_rule_episodes (rule_id, epg_source_id, system, value, recorded_at) VALUES
('01KBFRZ0RUL000000000000001', 1, 'xmltv_ns', '0.1.', 1796329800000),
('01KBFRZ0RUL000000000000001', 1, 'dd_progid', 'EP000000010002', 1796329800000),
('01KBFRZ0RUL000000000000002', 1, 'onscreen', 'S1 E3', 1796243400000),
('01KBFRZ0RUL000000000000002', 1, 'subtitle', 'folge drei', 1796243400000);

INSERT INTO live_recordings (id, kind, rule_id, rule_key, profile_id, account_id, owner_age_limited, channel_id, channel_name,
	channel_number, rev, core_start, core_end, pre_minutes, post_minutes, title, subtitle, epg_source_id, epg_xmltv_id,
	prog_start_utc, prog_stop_utc, prog_title, prog_title_norm, prog_subtitle, prog_episode_ns, prog_episode_onscreen,
	prog_ext_id, prog_match_state, state, fail_reason, cancel_reason, expected_bytes, bytes, retention_days, created_at,
	updated_at, started_at, ended_at) VALUES
('01KBFRZ0REC000000000000011', 'rule', '01KBFRZ0RUL000000000000001', 'ext:1:EP000000010003', 1, 1, 0, 1, 'Fiktiv Eins', 1, 1,
	1796412900000, 1796415600000, 3, 15, 'Testserie Beta', 'Folge 3', 1, 'eins.fiktiv', 1796412900000, 1796415600000,
	'Testserie Beta', 'testserie beta', 'Folge 3', '0.2.', 'S1 E3', 'EP000000010003', 'exact', 'scheduled', NULL, NULL,
	2400000000, 0, NULL, 1796277600000, 1796360400000, NULL, NULL),
('01KBFRZ0REC000000000000012', 'rule', '01KBFRZ0RUL000000000000001', 'ns:1:0.1.', 1, 1, 0, 1, 'Fiktiv Eins', 1, 0,
	1796326500000, 1796329200000, 3, 15, 'Testserie Beta', 'Folge 2', 1, 'eins.fiktiv', 1796326500000, 1796329200000,
	'Testserie Beta', 'testserie beta', 'Folge 2', '0.1.', 'S1 E2', 'EP000000010002', 'exact', 'completed', NULL, NULL,
	2400000000, 2300000000, NULL, 1796277600000, 1796330100000, 1796326320000, 1796330100000),
('01KBFRZ0REC000000000000013', 'rule', '01KBFRZ0RUL000000000000003', 'd:2026-12-03', 1, 1, 0, 2, 'Fiktiv Zwei', 2, 0,
	1796322600000, 1796324100000, 0, 0, 'Fiktiv Zwei, Mo-Fr 19:30', NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL,
	NULL, NULL, NULL, 'completed', NULL, NULL, 1000000000, 990000000, NULL, 1796191200000, 1796324100000, 1796322600000,
	1796324100000),
('01KBFRZ0REC000000000000014', 'rule', '01KBFRZ0RUL000000000000003', 'd:2026-12-04', 1, 1, 0, 2, 'Fiktiv Zwei', 2, 0,
	1796409000000, 1796410500000, 0, 0, 'Fiktiv Zwei, Mo-Fr 19:30', NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL,
	NULL, NULL, NULL, 'scheduled', NULL, NULL, 1000000000, 0, NULL, 1796191200000, 1796191200000, NULL, NULL),
('01KBFRZ0REC000000000000015', 'rule', '01KBFRZ0RUL000000000000001', 't:3f2a9c1d:2026-12-05T23:30+01:00', 1, 1, 0, 1,
	'Fiktiv Eins', 1, 1, 1796509800000, 1796512500000, 3, 15, 'Testserie Beta', NULL, 1, 'eins.fiktiv', 1796509800000,
	1796512500000, 'Testserie Beta', 'testserie beta', NULL, NULL, NULL, NULL, 'exact', 'cancelled', NULL, 'skipped',
	2400000000, 0, NULL, 1796277600000, 1796356800000, NULL, NULL),
('01KBFRZ0REC000000000000016', 'rule', '01KBFRZ0RUL000000000000001', 'r:01KBFRZ0REC000000000000016', 1, 1, 0, 1,
	'Fiktiv Eins', 1, 0, 1796240100000, 1796242800000, 3, 15, 'Testserie Beta', 'Folge 1', 1, 'eins.fiktiv', 1796240100000,
	1796242800000, 'Testserie Beta', 'testserie beta', 'Folge 1', '0.0.', 'S1 E1', NULL, 'exact', 'failed',
	'source_unreachable', NULL, 2400000000, 0, NULL, 1796191200000, 1796239920000, NULL, 1796239920000),
('01KBFRZ0REC000000000000017', 'rule', NULL, 'ns:1:0.0.', 1, 1, 0, 1, 'Fiktiv Eins', 1, 0, 1796153700000, 1796156400000, 3,
	15, 'Testserie Alt', 'Folge 1', 1, 'eins.fiktiv', 1796153700000, 1796156400000, 'Testserie Alt', 'testserie alt',
	'Folge 1', '0.0.', NULL, NULL, 'exact', 'completed', NULL, NULL, 2400000000, 2350000000, 30, 1796100000000,
	1796157300000, 1796153520000, 1796157300000),
('01KBFRZ0REC000000000000018', 'rule', '01KBFRZ0RUL000000000000004', 'd:2026-12-05', 3, 1, 1, 1, 'Fiktiv Eins', 1, 0,
	1796457600000, 1796459400000, 0, 0, 'Fiktiv Eins, Sa 09:00', NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL,
	NULL, NULL, 'suspended', NULL, NULL, 1200000000, 0, NULL, 1796191200000, 1796320800000, NULL, NULL);
`
