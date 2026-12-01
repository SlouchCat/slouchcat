package epg

import (
	"testing"
	"time"
)

// Stage 5 (P11, 08 3.4, rule 12): the details of a programme say whether the profile may record it
// (the effective right «Aufnahmen», a known end that has not passed) and name the own single
// recording of the programme; a cancelled one, another profile's one and one of another programme
// are not «mine».
func TestGuideProgrammeRecord(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	running := guideProg{Start: guideNow.Add(-10 * time.Minute), Stop: guideNow.Add(50 * time.Minute), Title: "Die Serie"}
	upcoming := guideProg{Start: guideNow.Add(2 * time.Hour), Stop: guideNow.Add(3 * time.Hour), Title: "Die Serie"}
	later := guideProg{Start: guideNow.Add(4 * time.Hour), Stop: guideNow.Add(5 * time.Hour), Title: "Die Serie"}
	past := guideProg{Start: guideNow.Add(-2 * time.Hour), Stop: guideNow.Add(-time.Hour), Title: "Die Serie"}
	for _, p := range []guideProg{running, upcoming, later, past} {
		h.add(h.epgB, p)
	}
	rec := func(id string, profile int64, p guideProg, state, cancel string) {
		var reason any
		if cancel != "" {
			reason = cancel
		}
		guideExec(t, h.db.Write, `INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited, channel_id, channel_name,
			core_start, core_end, pre_minutes, post_minutes, title, prog_start_utc, prog_title, prog_title_norm, prog_match_state, state,
			cancel_reason, created_at, updated_at)
			VALUES (?, 'single', ?, 2, 0, ?, 'Sender B', ?, ?, 2, 10, 'Die Serie', ?, 'Die Serie', 'die serie', 'exact', ?, ?, 1, 1)`,
			id, profile, h.b, p.Start.UnixMilli(), p.Stop.UnixMilli(), p.Start.UnixMilli(), state, reason)
	}
	rec("01KDVC0000000000000000MINE", 2, upcoming, "scheduled", "")
	rec("01KDVC0000000000000000GONE", 2, later, "cancelled", "profile")
	rec("01KDVC000000000000000CHILD", 3, later, "scheduled", "")

	adult, child := h.adult, h.child
	adult.Account.CanLiveRecord, adult.Profile.CanLiveRecord = true, true
	child.Account.CanLiveRecord, child.Profile.CanLiveRecord = true, true
	ref := func(p guideProg) string { return guideRef(h.b, p.Start.UnixMilli(), "die serie") }
	for name, c := range map[string]struct {
		p          guideProg
		canRecord  bool
		mine, kind string
	}{
		"upcoming, mine": {upcoming, true, "01KDVC0000000000000000MINE", "scheduled"},
		"running":        {running, true, "", ""},
		"cancelled":      {later, true, "", ""},
		"past":           {past, false, "", ""},
	} {
		got, err := h.g.Programme(h.ctx, adult, ref(c.p))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got.CanRecord != c.canRecord || got.RecordingID != c.mine || got.RecordingState != c.kind {
			t.Errorf("%s: record %v mine %q %q", name, got.CanRecord, got.RecordingID, got.RecordingState)
		}
	}
	if got, err := h.g.Programme(h.ctx, child, ref(upcoming)); err != nil || got.RecordingID != "" || !got.CanRecord {
		t.Errorf("another profile: %+v %v", got, err)
	}
	if got, err := h.g.Programme(h.ctx, child, ref(later)); err != nil || got.RecordingID != "01KDVC000000000000000CHILD" {
		t.Errorf("own recording of the child: %q %v", got.RecordingID, err)
	}
	// Without the switch «Aufnahmen» (only «Live-TV»): no action, nothing named.
	if got, err := h.g.Programme(h.ctx, h.adult, ref(upcoming)); err != nil || got.CanRecord || got.RecordingID != "" {
		t.Errorf("without the right: record %v mine %q %v", got.CanRecord, got.RecordingID, err)
	}
}
