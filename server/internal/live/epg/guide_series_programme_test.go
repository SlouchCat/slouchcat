package epg

import (
	"testing"
	"time"
)

// Stage 6 (P6, Z-19, 08 3.3, rule 12): the details of a programme offer «Serie aufnehmen» only with
// the right «Aufnahmen», for a programme that has not ended and carries an episode mark of its
// source (xmltv_ns, onscreen or dd_progid); the own appointment of a rule is the own recording of
// the programme and names its rule (mine.ruleId). Titles and channels are made up.
func TestGuideProgrammeSeries(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	marked := guideProg{Start: guideNow.Add(2 * time.Hour), Stop: guideNow.Add(3 * time.Hour), Title: "Testserie Beta", EpisodeNS: "1.4."}
	onscreen := guideProg{Start: guideNow.Add(4 * time.Hour), Stop: guideNow.Add(5 * time.Hour), Title: "Testserie Beta", Onscreen: "S2 F5"}
	progID := guideProg{Start: guideNow.Add(6 * time.Hour), Stop: guideNow.Add(7 * time.Hour), Title: "Testserie Beta"}
	bare := guideProg{Start: guideNow.Add(8 * time.Hour), Stop: guideNow.Add(9 * time.Hour), Title: "Testserie Beta"}
	running := guideProg{Start: guideNow.Add(-10 * time.Minute), Stop: guideNow.Add(50 * time.Minute), Title: "Testserie Beta", EpisodeNS: "1.3."}
	past := guideProg{Start: guideNow.Add(-2 * time.Hour), Stop: guideNow.Add(-time.Hour), Title: "Testserie Beta", EpisodeNS: "1.2."}
	for _, p := range []guideProg{marked, onscreen, progID, bare, running, past} {
		h.add(h.epgB, p)
	}
	guideExec(t, h.epgDB.Write, `UPDATE epg_programmes SET ext_prog_id = 'EP000000010005' WHERE start_utc = ?`, progID.Start.UnixMilli())
	guideExec(t, h.db.Write, `INSERT INTO live_recording_rules (id, kind, profile_id, account_id, channel_id, name, title_norm, pre_minutes,
		post_minutes, tz, created_at, updated_at) VALUES ('01KDVG0000000000000000RULE', 'series', 2, 2, ?, 'Testserie Beta', 'testserie beta',
		2, 10, 'Europe/Zurich', 1, 1)`, h.b)
	guideExec(t, h.db.Write, `INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited, channel_id, channel_name,
		core_start, core_end, pre_minutes, post_minutes, title, prog_start_utc, prog_title, prog_title_norm, prog_match_state, state,
		rule_id, rule_key, created_at, updated_at)
		VALUES ('01KDVG000000000000000APPT1', 'rule', 2, 2, 0, ?, 'Sender B', ?, ?, 2, 10, 'Testserie Beta', ?, 'Testserie Beta',
		'testserie beta', 'exact', 'scheduled', '01KDVG0000000000000000RULE', 'ns:1:1.4.', 1, 1)`,
		h.b, marked.Start.UnixMilli(), marked.Stop.UnixMilli(), marked.Start.UnixMilli())

	adult := h.adult
	adult.Account.CanLiveRecord, adult.Profile.CanLiveRecord = true, true
	ref := func(p guideProg) string { return guideRef(h.b, p.Start.UnixMilli(), "testserie beta") }
	for name, c := range map[string]struct {
		p            guideProg
		series       bool
		mine, ruleID string
	}{
		"xmltv_ns, planned by a rule": {marked, true, "01KDVG000000000000000APPT1", "01KDVG0000000000000000RULE"},
		"onscreen":                    {onscreen, true, "", ""},
		"dd_progid":                   {progID, true, "", ""},
		"no episode mark":             {bare, false, "", ""},
		"running":                     {running, true, "", ""},
		"past":                        {past, false, "", ""},
	} {
		got, err := h.g.Programme(h.ctx, adult, ref(c.p))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got.CanRecordSeries != c.series || got.RecordingID != c.mine || got.RuleID != c.ruleID {
			t.Errorf("%s: recordSeries %v mine %q rule %q", name, got.CanRecordSeries, got.RecordingID, got.RuleID)
		}
	}
	// Without the switch «Aufnahmen» (only «Live-TV»): no action, nothing named.
	if got, err := h.g.Programme(h.ctx, h.adult, ref(marked)); err != nil || got.CanRecordSeries || got.RuleID != "" {
		t.Errorf("without the right: recordSeries %v rule %q %v", got.CanRecordSeries, got.RuleID, err)
	}
}
