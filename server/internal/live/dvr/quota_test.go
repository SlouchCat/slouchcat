package dvr_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/dvr/dvrtest"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

const gib = int64(1) << 30

// dvpKbps is the bitrate of a channel whose 4 minutes of writing are expected at about bytes
// (11 4.2: bitrate ÷ 8 × duration × 1.05).
func dvpKbps(bytes int64) int64 { return bytes * 8 / 1000 / 240 * 100 / 105 }

// AK-L-017, RD-14: an account with a quota of 1 GiB, two profiles plan 0.6 GiB each at the same
// time, then 0.1 GiB. The second gets the warning K-1 when it is planned; at the start only one of
// the two passes the start transition (two starts at once on the one write connection), the other
// fails «quota_full» with a message to its profile and the primary profile (RD-07, its own kind);
// the third (0.1) is accepted; nothing is deleted. A recording that grows above the quota runs to
// its end; then a new instant recording is refused with 507.
func TestDvrPlanQuota(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	r.account(2, gib)
	r.profile(2, 2, "Primär", 18, true)
	r.profile(3, 2, "Zweit", 18, false)
	r.channel(2, "Fiktiv Zwei", dvpKbps(6*gib/10))
	r.channel(3, "Fiktiv Drei", dvpKbps(6*gib/10))
	r.channel(4, "Fiktiv Vier", dvpKbps(gib/10))
	for _, ch := range []int64{2, 3, 4} {
		r.streams.Set(ch, dvrtest.NewStream(nil, dvr.StreamParams{}))
	}
	r.start()
	ctx := t.Context()
	p1, p2 := r.session(2), r.session(3)
	start, end := dvwT0.Add(5*time.Minute), dvwT0.Add(9*time.Minute)
	plan := func(s model.Session, ch int64) model.LiveRecordingCreated {
		t.Helper()
		zero := 0
		c, err := r.svc.Create(ctx, s, model.LiveRecordingCreate{Kind: model.LiveRecordingManual, ChannelID: ch, Start: start, End: end,
			Name: "Testsendung Alpha", PreMinutes: &zero, PostMinutes: &zero})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	a := plan(p1, 2)
	if len(a.Warnings) != 0 {
		t.Fatalf("first planning warns: %+v", a.Warnings)
	}
	b := plan(p2, 3)
	if !slices.ContainsFunc(b.Warnings, func(w model.LiveWarning) bool { return w.Kind == model.LiveWarnQuota }) {
		t.Fatalf("second planning without the warning K-1: %+v", b.Warnings)
	}
	r.svc.CheckConflicts(ctx) // the daily check: the first planning now conflicts with the second
	r.pass(5 * time.Minute)
	dvwWait(t, "both starts decided", func() bool {
		sa, sb := r.stateOf(a.Recording.ID), r.stateOf(b.Recording.ID)
		return sa != model.LiveRecStateScheduled && sb != model.LiveRecStateScheduled
	})
	states := []string{r.stateOf(a.Recording.ID), r.stateOf(b.Recording.ID)}
	failed := a.Recording.ID
	if states[1] == model.LiveRecStateFailed {
		failed = b.Recording.ID
	}
	if (states[0] == model.LiveRecStateFailed) == (states[1] == model.LiveRecStateFailed) {
		t.Fatalf("states %v: exactly one start must fail", states)
	}
	if r.column(failed, "fail_reason").String != string(dvr.FailQuotaFull) {
		t.Fatalf("fail reason %v", r.column(failed, "fail_reason"))
	}
	// The first planning got the conflict K-1 with the second one: one bell entry (11 4.3).
	if k := r.noteKinds(a.Recording.ID); !slices.Contains(k, dvr.NoteConflict) {
		t.Fatalf("first planning without its conflict message: %v", k)
	}
	wantKinds := []dvr.NoteKind{dvr.NoteRejected}
	if failed == b.Recording.ID { // the profile Zweit is not the primary one: the primary profile hears of it too
		wantKinds = append(wantKinds, dvr.NoteQuotaRejected)
	}
	kinds := func() []dvr.NoteKind {
		return slices.DeleteFunc(r.noteKinds(failed), func(k dvr.NoteKind) bool { return k == dvr.NoteConflict })
	}
	dvwWait(t, "the messages of the refused start", func() bool { return len(kinds()) >= len(wantKinds) })
	if !slices.Equal(kinds(), wantKinds) {
		t.Fatalf("notes %v, want %v", kinds(), wantKinds)
	}
	use, err := r.svc.Usage(ctx, p1, 0)
	if err != nil || use.OwnBytes+use.OtherProfilesBytes > gib {
		t.Fatalf("use %+v above the quota: %v", use, err)
	}
	// The third (0.1 GiB) fits beside the running one.
	zero := 0
	c, err := r.svc.Create(ctx, p1, model.LiveRecordingCreate{Kind: model.LiveRecordingManual, ChannelID: 4, Start: dvwT0.Add(6 * time.Minute),
		End: dvwT0.Add(10 * time.Minute), Name: "Testsendung Beta", PreMinutes: &zero, PostMinutes: &zero})
	if err != nil {
		t.Fatal(err)
	}
	r.pass(time.Minute)
	dvwWait(t, "the third starts", func() bool { return r.stateOf(c.Recording.ID) != model.LiveRecStateScheduled })
	if st := r.stateOf(c.Recording.ID); st == model.LiveRecStateFailed {
		t.Fatalf("third refused: %v", r.column(c.Recording.ID, "fail_reason"))
	}
	// A recording above the quota (it grew): the next instant recording is refused with 507,
	// nothing is deleted.
	r.exec(`UPDATE live_recordings SET bytes = ? WHERE id = ?`, 2*gib, failed)
	r.exec(`UPDATE live_recordings SET state = 'completed', fail_reason = NULL WHERE id = ?`, failed)
	if _, err := r.svc.Create(ctx, p2, model.LiveRecordingCreate{Kind: model.LiveRecordingInstant, ChannelID: 4,
		Until: model.LiveUntilStopped}); !errors.Is(err, model.ErrLiveQuotaFull) {
		t.Fatalf("instant above the quota: %v", err)
	}
	var n int
	if err := r.db.Read.QueryRowContext(ctx, `SELECT count(*) FROM live_recordings WHERE state = 'deleting'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d rows deleting, %v", n, err)
	}
}

// AK-L-362: the maximum of concurrent recordings. With 2, the third overlapping planning warns
// K-3 and fails «server_busy» at its start with a message; an instant recording is refused while
// two run; lowering the maximum to 1 ends no running recording.
func TestDvrPlanMaxConcurrent(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	for ch := int64(2); ch <= 4; ch++ {
		r.channel(ch, "Fiktiv "+itoa(ch), 0)
		r.streams.Set(ch, dvrtest.NewStream(nil, dvr.StreamParams{}))
	}
	r.exec(`UPDATE live_config SET dvr_max_concurrent = 2`)
	r.start()
	ctx := t.Context()
	s := r.session(1)
	zero := 0
	var ids []string
	for i, ch := range []int64{2, 3, 4} {
		c, err := r.svc.Create(ctx, s, model.LiveRecordingCreate{Kind: model.LiveRecordingManual, ChannelID: ch,
			Start: dvwT0.Add(time.Duration(5+i) * time.Second * 60), End: dvwT0.Add(20 * time.Minute), Name: "Testsendung Alpha",
			PreMinutes: &zero, PostMinutes: &zero})
		if err != nil {
			t.Fatal(err)
		}
		busy := slices.ContainsFunc(c.Warnings, func(w model.LiveWarning) bool { return w.Kind == model.LiveWarnServerBusy })
		if busy != (i == 2) {
			t.Fatalf("planning %d: warnings %+v", i, c.Warnings)
		}
		ids = append(ids, c.Recording.ID)
	}
	r.pass(5 * time.Minute)
	dvwWait(t, "the first start", func() bool { return r.rec.Running(ids[0]) })
	r.pass(time.Minute)
	dvwWait(t, "the second start", func() bool { return r.rec.Running(ids[1]) })
	r.pass(time.Minute)
	r.waitState(ids[2], model.LiveRecStateFailed)
	dvwWait(t, "the message of the third", func() bool { return len(r.noteKinds(ids[2])) > 0 })
	if r.column(ids[2], "fail_reason").String != string(dvr.FailServerBusy) || !slices.Equal(r.noteKinds(ids[2]), []dvr.NoteKind{dvr.NoteFailed}) {
		t.Fatalf("third: %v %v", r.column(ids[2], "fail_reason"), r.noteKinds(ids[2]))
	}
	var capErr *model.LiveCapacityError
	if _, err := r.svc.Create(ctx, s, model.LiveRecordingCreate{Kind: model.LiveRecordingInstant, ChannelID: 1,
		Until: model.LiveUntilStopped}); !errors.As(err, &capErr) {
		t.Fatalf("instant while two run: %v", err)
	}
	r.exec(`UPDATE live_config SET dvr_max_concurrent = 1`)
	if err := r.svc.ConfigChanged(ctx); err != nil {
		t.Fatal(err)
	}
	r.pass(time.Minute)
	for _, id := range ids[:2] {
		if !r.rec.Running(id) {
			t.Fatalf("%s ended after lowering the maximum", id)
		}
	}
}

// RD-14 under -race: many starts of one account at the same moment never take more than the
// quota (the one write connection serialises the start transitions).
func TestDvrPlanQuotaRace(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	r.account(2, gib)
	r.profile(2, 2, "Primär", 18, true)
	const n = 8
	zero := 0
	for ch := int64(2); ch < 2+n; ch++ {
		r.channel(ch, "Fiktiv "+itoa(ch), dvpKbps(3*gib/10))
		r.streams.Set(ch, dvrtest.NewStream(nil, dvr.StreamParams{}))
	}
	r.start()
	s := r.session(2)
	var ids []string
	for ch := int64(2); ch < 2+n; ch++ {
		c, err := r.svc.Create(t.Context(), s, model.LiveRecordingCreate{Kind: model.LiveRecordingManual, ChannelID: ch,
			Start: dvwT0.Add(5 * time.Minute), End: dvwT0.Add(9 * time.Minute), Name: "Testsendung Alpha", PreMinutes: &zero, PostMinutes: &zero})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, c.Recording.ID)
	}
	r.pass(5 * time.Minute)
	dvwWait(t, "every start decided", func() bool {
		for _, id := range ids {
			if r.stateOf(id) == model.LiveRecStateScheduled {
				return false
			}
		}
		return true
	})
	running := 0
	for _, id := range ids {
		if r.stateOf(id) != model.LiveRecStateFailed {
			running++
		}
	}
	if running != 3 { // 3 × 0.3 GiB ≤ 1 GiB < 4 × 0.3 GiB
		t.Fatalf("%d started, want 3", running)
	}
}

// dvpRejected is a hold whose source refused the further connection (P6: Rejected, 11 3.3a).
type dvpRejected struct{ *dvrtest.Stream }

func (dvpRejected) Rejected() bool { return true }

// 11 3.3a, Z-13: a recording that got no connection until its end because the source refused it
// fails «source_rejected» with its message.
func TestDvrPlanSourceRejected(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	r.channel(2, "Fiktiv Zwei", 0)
	r.start()
	zero := 0
	c, err := r.svc.Create(t.Context(), r.session(1), model.LiveRecordingCreate{Kind: model.LiveRecordingManual, ChannelID: 2,
		Start: dvwT0.Add(time.Minute), End: dvwT0.Add(2 * time.Minute), Name: "Testsendung Alpha", PreMinutes: &zero, PostMinutes: &zero})
	if err != nil {
		t.Fatal(err)
	}
	r.rejectOn(2)
	for range 18 {
		r.pass(10 * time.Second)
		dvwWait(t, "the actions of the planner", func() bool { return !r.svc.Busy() })
	}
	r.waitState(c.Recording.ID, model.LiveRecStateFailed)
	if got := r.column(c.Recording.ID, "fail_reason").String; got != string(dvr.FailSourceRejected) {
		t.Fatalf("fail reason %s", got)
	}
	notes := r.notes.Notes()
	if len(notes) == 0 || notes[len(notes)-1].Kind != dvr.NoteFailed || notes[len(notes)-1].Reason != dvr.FailSourceRejected {
		t.Fatalf("notes %+v", notes)
	}
}

// Eighth amendment to question 37 (1.12.2026, M-2 of the security review): every recording with
// data counts to the quota and expires after its retention, also «cancelled»; a cancelled one
// without data counts nothing.
func TestDvrPlanCancelledWithDataCounts(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	old := dvwT0.Add(-10 * 24 * time.Hour)
	const (
		withData = "01KB0000000000000000000C01"
		noData   = "01KB0000000000000000000C02"
	)
	r.row(withData, 1, 1, "cancelled", old, old.Add(time.Hour), `UPDATE live_recordings SET bytes = 7000, retention_days = 7 WHERE id = ?`,
		withData)
	r.row(noData, 1, 1, "cancelled", old.Add(-2*time.Hour), old.Add(-time.Hour), `UPDATE live_recordings SET retention_days = 7 WHERE id = ?`,
		noData)
	r.start()
	ctx := t.Context()
	u, err := r.svc.Usage(ctx, r.session(1), 0)
	if err != nil || u.OwnBytes != 7000 {
		t.Fatalf("own bytes %d (want 7000): %v", u.OwnBytes, err)
	}
	acc, err := r.svc.AccountRecordings(ctx)
	if err != nil || acc[1].UsedBytes != 7000 || acc[1].Count != 1 {
		t.Fatalf("account use %+v: %v", acc[1], err)
	}
	n, err := r.svc.Retention(ctx)
	if err != nil || n != 1 || r.stateOf(withData) != model.LiveRecStateDeleting || r.stateOf(noData) != model.LiveRecStateCancelled {
		t.Fatalf("retention %d %v: %s, %s", n, err, r.stateOf(withData), r.stateOf(noData))
	}
}

// N-1 (review of the amendments): «with data» is a part that is not missing, as the end state
// counts it, not the saved bytes: a recording stopped early whose part is still hung (bytes 0)
// counts and expires like any recording with data.
func TestDvrPlanCancelledHungPartCounts(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	old := dvwT0.Add(-10 * 24 * time.Hour)
	const id = "01KB0000000000000000000C03"
	r.row(id, 1, 1, "cancelled", old, old.Add(time.Hour), `UPDATE live_recordings SET retention_days = 7 WHERE id = ?`, id)
	r.start() // after the recovery, which would find no file and mark the part missing
	r.exec(`INSERT INTO live_recording_parts (recording_id, seq, storage_id, started_at, state) VALUES (?, 1, 1, ?, 'hung')`, id,
		old.UnixMilli())
	acc, err := r.svc.AccountRecordings(t.Context())
	if err != nil || acc[1].Count != 1 {
		t.Fatalf("account use %+v: %v", acc[1], err)
	}
	if n, err := r.svc.Retention(t.Context()); err != nil || n != 1 || r.stateOf(id) != model.LiveRecStateDeleting {
		t.Fatalf("retention %d %v: %s", n, err, r.stateOf(id))
	}
}

// N-2 (review of the amendments): the dialog that deletes a profile (DR-04) and the overview of the
// primary profile (LS-14) count a cancelled recording without data as little as the quota does.
func TestDvrPlanCancelledWithoutDataNotCounted(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	r.profile(2, 1, "Kind", 12, false)
	old := dvwT0.Add(-10 * 24 * time.Hour)
	r.row("01KB0000000000000000000C04", 2, 1, "cancelled", old, old.Add(time.Hour), "")
	r.row("01KB0000000000000000000C05", 2, 1, "completed", old.Add(-2*time.Hour), old.Add(-time.Hour), "")
	r.start()
	h := r.session(1)
	u, err := r.svc.ProfileLiveUsage(t.Context(), h, 2)
	if err != nil || u.Recordings != 1 || u.Bytes != 5000 {
		t.Fatalf("profile usage %+v: %v", u, err)
	}
	ps, _, err := r.svc.ProfileRecordings(t.Context(), h, 0, 10)
	if err != nil || len(ps) != 1 || ps[0].Count != 1 {
		t.Fatalf("LS-14 %+v: %v", ps, err)
	}
}
