package catalog

import (
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The recording rules in the care of the channels (stage 6, P6; 07 7.4, 10.4, 11 2.1, RD-02, RD-09,
// interpretation Z-22): merge, tombstone, import, the number in LA-06 and the event «Sender wieder
// sichtbar». The rows are written directly; titles and channels are made up.

// liveRule writes a rule of the profile: a series of title on channel (0: on all channels) or, with
// title "", a recurring rule on Tuesdays at 20:00 for an hour; keepLast 0 keeps all.
func (h *harness) liveRule(id string, profile, channel int64, title string, keepLast int, created int64) {
	h.t.Helper()
	var ch, keep any
	if channel != 0 {
		ch = channel
	}
	if keepLast != 0 {
		keep = keepLast
	}
	if title == "" {
		h.exec(`INSERT INTO live_recording_rules (id, kind, profile_id, account_id, channel_id, name, weekdays, start_minute,
			duration_minutes, tz, pre_minutes, post_minutes, keep_last, created_at, updated_at)
			VALUES (?, 'recurring', ?, ?, ?, 'Testsendung Gamma', 4, 1200, 60, 'Europe/Zurich', 0, 0, ?, ?, ?)`,
			id, profile, profile, ch, keep, created, created)
		return
	}
	all := 0
	if channel == 0 {
		all = 1
	}
	h.exec(`INSERT INTO live_recording_rules (id, kind, profile_id, account_id, channel_id, all_channels, name, title_norm, epg_source_id,
		tz, pre_minutes, post_minutes, keep_last, created_at, updated_at)
		VALUES (?, 'series', ?, ?, ?, ?, ?, ?, 1, 'Europe/Zurich', 2, 10, ?, ?, ?)`,
		id, profile, profile, ch, all, title, strings.ToLower(title), keep, created, created)
}

// ruleRow writes a row of the rule on channel at start (milliseconds) with key in a state.
func (h *harness) ruleRow(id, ruleID string, profile, channel, start int64, key, state string, created int64) {
	h.t.Helper()
	var name string
	if err := h.db.Read.QueryRow(`SELECT name FROM live_channels WHERE id = ?`, channel).Scan(&name); err != nil {
		h.t.Fatal(err)
	}
	var bytes int64
	if state == "completed" {
		bytes = 5000
	}
	h.exec(`INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited, channel_id, channel_name, core_start, core_end,
		pre_minutes, post_minutes, title, prog_start_utc, prog_title, prog_title_norm, state, bytes, ended_at, rule_id, rule_key,
		created_at, updated_at)
		VALUES (?, 'rule', ?, ?, 0, ?, ?, ?, ?, 2, 10, 'Testserie Beta', ?, 'Testserie Beta', 'testserie beta', ?, ?,
		CASE WHEN ? = 'completed' THEN ? END, ?, ?, ?, ?)`,
		id, profile, profile, channel, name, start, start+3_600_000, start, state, bytes, state, start+3_600_000, ruleID, key, created, created)
}

// ruleState is channel, state and keep_last of a rule, "gone" when the row is deleted.
func (h *harness) ruleState(id string) string {
	h.t.Helper()
	var out string
	if err := h.db.Read.QueryRow(`SELECT coalesce(channel_id, 0) || '|' || state || '|' || coalesce(keep_last, 0)
		FROM live_recording_rules WHERE id = ?`, id).Scan(&out); err != nil {
		return "gone"
	}
	return out
}

// ruleOfRow is rule, key and state of a row.
func (h *harness) ruleOfRow(id string) string {
	h.t.Helper()
	var out string
	if err := h.db.Read.QueryRow(`SELECT coalesce(rule_id, '') || '|' || coalesce(rule_key, '') || '|' || state || '|' ||
		coalesce(cancel_reason, '') FROM live_recordings WHERE id = ?`, id).Scan(&out); err != nil {
		h.t.Fatal(err)
	}
	return out
}

// 07 7.4, 10.4, interpretation Z-22: a merge moves the rules of the channels given up to the channel
// that stays. A rule of the same profile and the same series or time there is united with it: the
// older rule stays with the more generous N, the rows and the episode memory of the other come to it and the other
// goes; of two rows with one key the older stays, an appointment beside a recording goes, the one
// that goes gives its key back and is cancelled «merged». Rules of other profiles, other titles and
// series on all channels stay as they are. LA-06 counts the rules of a channel.
func TestMergeRulesWander(t *testing.T) {
	h := newHarness(t)
	a, b, _, _ := twoSources(h)
	keep, gone, gone2 := a["s001.invalid"], b["s001.invalid"], b["x4.invalid"]
	p1, p2 := h.profile(1), h.profile(2)
	const (
		alone, older, younger = "01KDVG0000000000000000ALON", "01KDVG000000000000000OLDER", "01KDVG00000000000000YOUNGR"
		recA, recB, other     = "01KDVG0000000000000000RECA", "01KDVG0000000000000000RECB", "01KDVG000000000000000OTHER"
		all, p2rule           = "01KDVG00000000000000000ALL", "01KDVG00000000000000P2RULE"
		start                 = int64(10_000_000_000_000)
	)
	h.liveRule(alone, p1, gone, "Testserie Beta", 0, 10)
	h.liveRule(older, p2, gone, "Testserie Beta", 3, 10)   // on a channel given up, older: stays
	h.liveRule(younger, p2, keep, "Testserie Beta", 5, 20) // on the channel that stays, younger: goes
	h.liveRule(recA, p1, keep, "", 0, 30)                  // recurring on the channel that stays, older: stays
	h.liveRule(recB, p1, gone2, "", 2, 40)                 // the same time on the second channel given up: goes
	h.liveRule(other, p2, gone2, "Testserie Delta", 0, 50)
	h.liveRule(all, p1, 0, "Testserie Beta", 0, 60)
	h.liveRule(p2rule, p2, keep, "Testserie Delta", 0, 70) // the same series of the same profile, younger: goes
	// Rows of the two series of profile 2 with the same keys.
	h.ruleRow("01KDVG00000000000000000A01", younger, p2, keep, start, "t:k1", "scheduled", 5) // older row of k1: stays
	h.ruleRow("01KDVG00000000000000000B01", older, p2, gone, start, "t:k1", "scheduled", 7)   // younger row of k1: goes
	h.ruleRow("01KDVG00000000000000000A02", younger, p2, keep, 5_000_000, "ns:1:0.1.", "completed", 9)
	h.ruleRow("01KDVG00000000000000000B02", older, p2, gone, start+86_400_000, "ns:1:0.1.", "scheduled", 1) // beside a recording: goes
	h.ruleRow("01KDVG00000000000000000B03", older, p2, gone, start+2*86_400_000, "t:k3", "scheduled", 3)
	h.exec(`INSERT INTO live_rule_episodes (rule_id, epg_source_id, system, value, recorded_at) VALUES (?, 1, 'xmltv_ns', '0.1.', 1),
		(?, 1, 'xmltv_ns', '0.3.', 1), (?, 1, 'xmltv_ns', '0.2.', 1), (?, 1, 'xmltv_ns', '0.1.', 1)`, younger, younger, older, older)
	if d, err := h.svc.AdminChannel(h.ctx, gone); err != nil || d.Rules == nil || *d.Rules != 2 {
		t.Fatalf("LA-06 rules of the channel given up: %v %v", d.Rules, err)
	}

	if _, err := h.svc.MergeChannels(h.ctx, model.LiveMergeRequest{KeepID: keep, MergeIDs: []int64{gone, gone2}}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		alone:   fmt.Sprintf("%d|active|0", keep),
		older:   fmt.Sprintf("%d|active|5", keep), // the more generous N of the two (review M-2)
		younger: "gone",
		recA:    fmt.Sprintf("%d|active|0", keep),
		recB:    "gone",
		other:   fmt.Sprintf("%d|active|0", keep), // older than the same series of profile 2 on the channel that stays
		all:     "0|active|0",
		p2rule:  "gone",
	} {
		if got := h.ruleState(id); got != want {
			t.Errorf("rule %s = %s, want %s", id, got, want)
		}
	}
	for id, want := range map[string]string{
		"01KDVG00000000000000000A01": older + "|t:k1|scheduled|",
		"01KDVG00000000000000000B01": older + "|r:01KDVG00000000000000000B01|cancelled|merged",
		"01KDVG00000000000000000A02": older + "|ns:1:0.1.|completed|",
		"01KDVG00000000000000000B02": older + "|r:01KDVG00000000000000000B02|cancelled|merged",
		"01KDVG00000000000000000B03": older + "|t:k3|scheduled|",
	} {
		if got := h.ruleOfRow(id); got != want {
			t.Errorf("row %s = %s, want %s", id, got, want)
		}
	}
	if n := h.count(`SELECT count(*) FROM live_rule_episodes WHERE rule_id = ?`, older); n != 3 {
		t.Errorf("episode memory of the rule that stays: %d, want 3 (0.1. once)", n)
	}
	if n := h.count(`SELECT count(*) FROM live_recording_rules WHERE updated_at > 100 AND id IN (?, ?, ?, ?)`, older, alone, other, recA); n != 4 {
		t.Errorf("%d of the moved or united rules got a new updated_at, want 4 (expand plans them again)", n)
	}
	if n := h.count(`SELECT count(*) FROM live_recording_rules WHERE channel_id IN (?, ?)`, gone, gone2); n != 0 {
		t.Errorf("%d rules stayed on a tombstone", n)
	}
	if d, err := h.svc.AdminChannel(h.ctx, keep); err != nil || d.Rules == nil || *d.Rules != 4 {
		t.Errorf("LA-06 rules of the channel that stays: %v %v", d.Rules, err)
	}
	if _, err := h.db.Write.ExecContext(h.ctx, "PRAGMA foreign_key_check"); err != nil {
		t.Fatal(err)
	}
}

// 07 10.4: a deleted channel ends its rules as channel_gone and cancels their appointments
// (channel_deleted); a series on all channels stays active; a rule on another channel stays. Deleting
// a source with «löschen» does the same for the rules of its channels.
func TestMergeRulesTombstone(t *testing.T) {
	h := newHarness(t)
	src := h.createURLSource("A", h.put("/a.m3u", m3u(streamBase, 3, nil)))
	h.runImport(src.ID)
	ids := h.channelIDs(src.ID)
	p := h.profile(1)
	missing, other := ids["s001.invalid"], ids["s002.invalid"]
	h.exec(`UPDATE live_channels SET missing_since = 1 WHERE id = ?`, missing)
	h.liveRule("01KDVG000000000000000SER01", p, missing, "Testserie Beta", 0, 1)
	h.liveRule("01KDVG000000000000000REC01", p, missing, "", 0, 2)
	h.liveRule("01KDVG000000000000000ALL01", p, 0, "Testserie Beta", 0, 3)
	h.liveRule("01KDVG000000000000000OTH01", p, other, "Testserie Beta", 0, 4)
	h.exec(`UPDATE live_recording_rules SET state = 'suspended' WHERE id = '01KDVG000000000000000REC01'`)
	h.ruleRow("01KDVG000000000000000APP01", "01KDVG000000000000000SER01", p, missing, 10_000_000_000_000, "t:k1", "scheduled", 1)
	if err := h.svc.DeleteChannel(h.ctx, missing); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		"01KDVG000000000000000SER01": fmt.Sprintf("%d|channel_gone|0", missing),
		"01KDVG000000000000000REC01": fmt.Sprintf("%d|channel_gone|0", missing),
		"01KDVG000000000000000ALL01": "0|active|0",
		"01KDVG000000000000000OTH01": fmt.Sprintf("%d|active|0", other),
	} {
		if got := h.ruleState(id); got != want {
			t.Errorf("rule %s = %s, want %s", id, got, want)
		}
	}
	if got := h.ruleOfRow("01KDVG000000000000000APP01"); got != "01KDVG000000000000000SER01|t:k1|cancelled|channel_deleted" {
		t.Errorf("appointment %s", got)
	}
	if err := h.svc.DeleteSource(h.ctx, src.ID, true, ptr(0)); err != nil {
		t.Fatal(err)
	}
	if got := h.ruleState("01KDVG000000000000000OTH01"); got != fmt.Sprintf("%d|channel_gone|0", other) {
		t.Errorf("rule on a channel of a deleted source: %s", got)
	}
	if got := h.ruleState("01KDVG000000000000000ALL01"); got != "0|active|0" {
		t.Errorf("series on all channels: %s", got)
	}
}

// AK-L-022 and AK-L-323 (parts of the rules), RD-02, DR-16: a second version of the list (changed
// addresses and names, 5 entries missing) and a renumbered panel leave the rules as they were; a rule
// on a channel that went missing stays on it (it plans again when the channel is back).
func TestMergeRulesImportKeepsRules(t *testing.T) {
	h := newHarness(t)
	src := h.createURLSource("Liste", h.put("/list.m3u", m3u(streamBase, 50, nil)))
	h.runImport(src.ID)
	ids := h.channelIDs(src.ID)
	p := h.profile(1)
	h.liveRule("01KDVG000000000000000IMP01", p, ids["s001.invalid"], "Testserie Beta", 0, 1)
	h.liveRule("01KDVG000000000000000IMP02", p, ids["s010.invalid"], "", 0, 2)
	h.liveRule("01KDVG000000000000000IMP03", p, ids["s047.invalid"], "Testserie Beta", 3, 3)
	rules := func() string {
		var b strings.Builder
		h.rows(`SELECT * FROM live_recording_rules ORDER BY id`, func(v []any) { fmt.Fprintln(&b, v...) })
		return b.String()
	}
	before := rules()
	h.put("/list.m3u", m3u(streamBase, 55, func(i int, name, _, path *string) bool {
		*name = strings.ToUpper(*name)
		*path = fmt.Sprintf("/neu/%d.ts", i)
		return i <= 45 || i > 50
	}))
	h.exec(`UPDATE live_sources SET guard_incomplete = 0 WHERE id = ?`, src.ID)
	if im := h.runImport(src.ID); im.Outcome != "ok" || im.Counts["missing"] != 5 {
		t.Fatalf("second import %+v", im)
	}
	if rules() != before {
		t.Fatal("the import changed the rules")
	}

	pn := &fakePanel{login: `{"user_info":{"auth":1}}`, categories: `[{"category_id":"1","category_name":"Alle"}]`}
	sid := make([]int, 20)
	render := func() {
		var b strings.Builder
		b.WriteString("[")
		for i := range sid {
			if i > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, `{"num":%d,"name":"Kanal %02d","stream_type":"live","stream_id":%d,"category_id":"1"}`, i+1, i, sid[i])
		}
		b.WriteString("]")
		pn.streams = b.String()
	}
	for i := range sid {
		sid[i] = 100 + i
	}
	render()
	panel, err := h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindXtream), Name: ptr("Panel"), URL: ptr(newTestServer(t, pn)),
		Username: ptr("FAKE-u"), Password: ptr("FAKE-p")})
	if err != nil {
		t.Fatal(err)
	}
	h.runImport(panel.ID)
	byName := map[string]int64{}
	h.rows(`SELECT name_in_source, channel_id FROM live_channel_streams WHERE source_id = ?`, func(v []any) { byName[v[0].(string)] = v[1].(int64) },
		panel.ID)
	h.liveRule("01KDVG000000000000000PNL01", p, byName["Kanal 00"], "Testserie Beta", 0, 4)
	h.liveRule("01KDVG000000000000000PNL02", p, byName["Kanal 07"], "", 0, 5)
	before = rules()
	for i := 0; i < len(sid); i += 2 {
		sid[i], sid[i+1] = sid[i+1], sid[i]
	}
	render()
	h.runImport(panel.ID)
	if rules() != before {
		t.Fatal("renumbering moved a rule")
	}
}

// 11 2.1 «Sender wieder sichtbar» (plan of stage 6 Z-17): ChannelChange.Returned is told when a
// channel becomes visible again: enabled again while it is present (alone and in bulk), or found
// again by an import while it is enabled. Enabling a missing channel, disabling it and finding a
// disabled channel again are no return.
func TestMergeRulesChannelReturned(t *testing.T) {
	h := newHarness(t)
	src := h.createURLSource("Liste", h.put("/list.m3u", m3u(streamBase, 4, nil)))
	h.runImport(src.ID)
	ids := h.channelIDs(src.ID)
	var events []ChannelChange
	h.svc.OnChannelChange(func(c ChannelChange) { events = append(events, c) })
	returned := func() []int64 {
		var out []int64
		for _, e := range events {
			if e.Returned {
				if !e.Enabled || e.Deleted {
					t.Errorf("a return that is not enabled: %+v", e)
				}
				out = append(out, e.ChannelID)
			}
		}
		events = nil
		return out
	}
	one, two, three := ids["s001.invalid"], ids["s002.invalid"], ids["s003.invalid"]
	for _, en := range []bool{false, true} {
		if _, err := h.svc.UpdateChannel(h.ctx, one, model.LiveChannelUpdate{Enabled: ptr(en)}); err != nil {
			t.Fatal(err)
		}
	}
	if got := returned(); len(got) != 1 || got[0] != one {
		t.Errorf("disabled and enabled again: returned %v", got)
	}
	for _, act := range []string{model.LiveBulkDisable, model.LiveBulkEnable} {
		if _, err := h.svc.BulkUpdateChannels(h.ctx, model.LiveBulkRequest{Action: act, IDs: []int64{two}}); err != nil {
			t.Fatal(err)
		}
	}
	if got := returned(); len(got) != 1 || got[0] != two {
		t.Errorf("in bulk: returned %v", got)
	}

	// Two entries go missing; the disabled one comes back without a return, the enabled one with one.
	h.put("/list.m3u", m3u(streamBase, 4, func(i int, _, _, _ *string) bool { return i != 1 && i != 3 }))
	h.exec(`UPDATE live_sources SET guard_incomplete = 0 WHERE id = ?`, src.ID)
	h.runImport(src.ID)
	if n := h.count(`SELECT count(*) FROM live_channels WHERE id IN (?, ?) AND missing_since IS NOT NULL`, one, three); n != 2 {
		t.Fatalf("%d channels missing, want 2", n)
	}
	if _, err := h.svc.UpdateChannel(h.ctx, three, model.LiveChannelUpdate{Enabled: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.UpdateChannel(h.ctx, three, model.LiveChannelUpdate{Enabled: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if got := returned(); len(got) != 0 {
		t.Errorf("a missing channel enabled: returned %v", got)
	}
	if _, err := h.svc.UpdateChannel(h.ctx, three, model.LiveChannelUpdate{Enabled: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	events = nil
	h.put("/list.m3u", m3u(streamBase, 4, nil))
	h.runImport(src.ID)
	if got := returned(); len(got) != 1 || got[0] != one {
		t.Errorf("found again: returned %v, want only %d", got, one)
	}
}

// Review of the security of stage 6, M-2 (addendum to interpretation Z-22): two rules united by a
// merge keep the more generous N: none when one of them keeps all, else the larger one; the mark keep
// stays. The run of «behalte die letzten N» after the merge deletes nothing.
func TestMergeRulesKeepTheMoreGenerousN(t *testing.T) {
	h := newHarness(t)
	a, b, _, _ := twoSources(h)
	keep, gone := a["s001.invalid"], b["s001.invalid"]
	p1, p2 := h.profile(1), h.profile(2)
	const (
		stay1, gone1 = "01KDVG000000000000000STAY1", "01KDVG000000000000000GONE1"
		stay2, gone2 = "01KDVG000000000000000STAY2", "01KDVG000000000000000GONE2"
		day          = int64(86_400_000)
	)
	h.liveRule(stay1, p1, gone, "Testserie Beta", 1, 10) // older: stays, N 1
	h.liveRule(gone1, p1, keep, "Testserie Beta", 3, 20) // N 3
	h.liveRule(stay2, p2, gone, "Testserie Beta", 2, 10) // older: stays, N 2
	h.liveRule(gone2, p2, keep, "Testserie Beta", 0, 20) // keeps all
	for i := range int64(3) {
		h.ruleRow(fmt.Sprintf("01KDVG00000000000000000P1%d", i), gone1, p1, keep, 1_000_000+i*day, fmt.Sprintf("t:a%d", i), "completed", 1)
		h.ruleRow(fmt.Sprintf("01KDVG00000000000000000P2%d", i), gone2, p2, keep, 1_000_000+i*day, fmt.Sprintf("t:b%d", i), "completed", 1)
	}
	h.ruleRow("01KDVG000000000000000KEPT1", stay1, p1, gone, 500_000, "t:kept", "completed", 1)
	h.exec(`UPDATE live_recordings SET keep = 1 WHERE id = '01KDVG000000000000000KEPT1'`)

	if _, err := h.svc.MergeChannels(h.ctx, model.LiveMergeRequest{KeepID: keep, MergeIDs: []int64{gone}}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		stay1: fmt.Sprintf("%d|active|3", keep),
		stay2: fmt.Sprintf("%d|active|0", keep),
		gone1: "gone",
		gone2: "gone",
	} {
		if got := h.ruleState(id); got != want {
			t.Errorf("rule %s = %s, want %s", id, got, want)
		}
	}
	svc := dvr.NewService(dvr.ServiceOptions{DB: h.db, Logger: slog.New(slog.DiscardHandler)})
	if n, err := svc.Retention(h.ctx); err != nil || n != 0 {
		t.Fatalf("retention after the merge: %d deleted, %v", n, err)
	}
	if n := h.count(`SELECT count(*) FROM live_recordings WHERE state = 'deleting'`); n != 0 {
		t.Fatalf("%d recordings deleting after the merge", n)
	}
	if n := h.count(`SELECT count(*) FROM live_recordings WHERE id = '01KDVG000000000000000KEPT1' AND keep = 1 AND state = 'completed'`); n != 1 {
		t.Fatal("the mark keep was lost")
	}
}
