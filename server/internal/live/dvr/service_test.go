package dvr_test

import (
	"errors"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// AK-L-130, AK-L-356: an instant recording starts at the live edge at once, its size grows, and a
// stop by the profile ends it «completed» (data written); without a stop it ends at the maximum
// (here 1 h) «completed».
func TestDvrPlanInstant(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{FPS: 2, GOP: 2 * time.Second}, nil)
	r.exec(`UPDATE live_config SET dvr_instant_max_hours = 1`)
	r.start()
	ctx := t.Context()
	s := r.session(1)
	r.feed(4 * time.Second) // the ring has a group of pictures before the press
	c, err := r.svc.Create(ctx, s, model.LiveRecordingCreate{Kind: model.LiveRecordingInstant, ChannelID: 1})
	if err != nil {
		t.Fatal(err)
	}
	id := c.Recording.ID
	if !c.Created || !c.Recording.UntilStopped || !c.Recording.Start.Equal(r.clock.Now()) || !c.Recording.Actions.Stop {
		t.Fatalf("instant %+v", c.Recording.LiveRecordingBrief)
	}
	r.feed(20 * time.Second)
	r.waitState(id, model.LiveRecStateRecording)
	if b := r.parts(id); len(b) != 1 || time.UnixMilli(b[0].StartedAt).After(c.Recording.Start) {
		t.Fatalf("the part begins after the press: %+v", b)
	}
	stopped, err := r.svc.Stop(ctx, s, id)
	if err != nil {
		t.Fatal(err)
	}
	if stopped.State != model.LiveRecStateCompleted || stopped.Bytes == 0 {
		t.Fatalf("stopped %s, %d bytes", stopped.State, stopped.Bytes)
	}
	// Without a stop: the maximum.
	c2, err := r.svc.Create(ctx, s, model.LiveRecordingCreate{Kind: model.LiveRecordingInstant, ChannelID: 1, Until: model.LiveUntilStopped})
	if err != nil {
		t.Fatal(err)
	}
	if c2.Recording.ID == id {
		t.Fatal("a new instant recording got the ended one")
	}
	r.feed(time.Hour + time.Second)
	r.waitState(c2.Recording.ID, model.LiveRecStateCompleted)
	if ended := r.column(c2.Recording.ID, "ended_at"); ended.String != itoa(c2.Recording.Start.Add(time.Hour).UnixMilli()) {
		t.Fatalf("ended at %v", ended)
	}
}

// AK-L-131, AK-L-330, RD-10: a single recording from the guide copies the programme; the same
// request twice answers the same row (200, Created false), one row only. An instant recording
// pressed twice is one as well.
func TestDvrPlanSingleIdempotent(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	start := dvwT0.Add(time.Hour)
	ref := "1-" + itoa(start.UnixMilli()) + "-a1b2c3d4"
	r.progs.add(ref, dvr.ProgrammeTarget{ChannelID: 1, EPGSourceID: 0, XMLTVID: "alpha.invalid",
		Programme: dvr.Programme{Start: start, Stop: start.Add(45 * time.Minute), Title: "Testsendung Alpha", TitleNorm: "testsendung alpha",
			Subtitle: "Folge 1"}})
	r.start()
	ctx := t.Context()
	s := r.session(1)
	req := model.LiveRecordingCreate{Kind: model.LiveRecordingSingle, ProgrammeRef: ref}
	a, err := r.svc.Create(ctx, s, req)
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.svc.Create(ctx, s, req)
	if err != nil {
		t.Fatal(err)
	}
	if !a.Created || b.Created || a.Recording.ID != b.Recording.ID {
		t.Fatalf("created %v/%v, ids %s %s", a.Created, b.Created, a.Recording.ID, b.Recording.ID)
	}
	got := a.Recording
	if got.Title != "Testsendung Alpha" || got.Subtitle != "Folge 1" || !got.Start.Equal(start) || got.PreMinutes != 2 || got.PostMinutes != 10 ||
		got.State != model.LiveRecStateScheduled || got.MatchState != model.LiveRecMatchExact {
		t.Fatalf("single %+v", got.LiveRecordingBrief)
	}
	var n int
	if err := r.db.Read.QueryRowContext(ctx, `SELECT count(*) FROM live_recordings`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d rows", n)
	}
	r.feed(2 * time.Second)
	i1, err := r.svc.Create(ctx, s, model.LiveRecordingCreate{Kind: model.LiveRecordingInstant, ChannelID: 1, Until: model.LiveUntilStopped})
	if err != nil {
		t.Fatal(err)
	}
	i2, err := r.svc.Create(ctx, s, model.LiveRecordingCreate{Kind: model.LiveRecordingInstant, ChannelID: 1, Until: model.LiveUntilStopped})
	if err != nil || i2.Created || i2.Recording.ID != i1.Recording.ID {
		t.Fatalf("instant twice: %v %v", i2.Created, err)
	}
	// Past programmes and missing guide data (08 3.5).
	past := "1-" + itoa(dvwT0.Add(-time.Hour).UnixMilli()) + "-e5f6a7b8"
	r.progs.add(past, dvr.ProgrammeTarget{ChannelID: 1, Programme: dvr.Programme{Start: dvwT0.Add(-time.Hour),
		Stop: dvwT0.Add(-time.Minute), Title: "Vorbei", TitleNorm: "vorbei"}})
	if _, err := r.svc.Create(ctx, s, model.LiveRecordingCreate{Kind: model.LiveRecordingSingle, ProgrammeRef: past}); !errors.Is(err, model.ErrLiveProgrammePast) {
		t.Fatalf("past programme: %v", err)
	}
}

// AK-L-132: a manual recording on a channel without guide data, its name as the title, at most
// 24 hours (interpretation Z-9), pre- and post-roll 0 without a value (interpretation Z-7).
func TestDvrPlanManual(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	r.start()
	ctx := t.Context()
	s := r.session(1)
	start := dvwT0.Add(time.Hour)
	c, err := r.svc.Create(ctx, s, model.LiveRecordingCreate{Kind: model.LiveRecordingManual, ChannelID: 1, Start: start,
		End: start.Add(24 * time.Hour), Name: "Manuelle Aufnahme Fiktiv"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Recording.PreMinutes != 0 || c.Recording.PostMinutes != 0 || c.Recording.Title != "Manuelle Aufnahme Fiktiv" {
		t.Fatalf("manual %+v", c.Recording.LiveRecordingBrief)
	}
	_, err = r.svc.Create(ctx, s, model.LiveRecordingCreate{Kind: model.LiveRecordingManual, ChannelID: 1, Start: start,
		End: start.Add(24*time.Hour + time.Minute), Name: "Zu lang"})
	if !isValidation(err, "end") {
		t.Fatalf("25 hours: %v", err)
	}
	if _, err := r.svc.Create(ctx, s, model.LiveRecordingCreate{Kind: model.LiveRecordingManual, ChannelID: 99, Start: start,
		End: start.Add(time.Hour), Name: "Unsichtbar"}); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("invisible channel: %v", err)
	}
}

// AK-L-137, DR-11: the warnings when planning. Two recordings at the same time are no conflict; the
// location below its reserve (K-2), a disabled channel (K-4) and the server cap (K-3) each warn,
// saving works anyway (E-4); without the right the operation is 404 (K-6 never appears).
func TestDvrPlanConflicts(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	r.channel(2, "Fiktiv Zwei", 0)
	r.start()
	ctx := t.Context()
	s := r.session(1)
	start := dvwT0.Add(time.Hour)
	kinds := func(c model.LiveRecordingCreated) []string {
		var out []string
		for _, w := range c.Warnings {
			if w.Severity != model.LiveWarnInfo {
				out = append(out, w.Kind)
			}
		}
		return out
	}
	a := r.manual(s, start, start.Add(time.Hour), 0, 0)
	zero := 0
	b, err := r.svc.Create(ctx, s, model.LiveRecordingCreate{Kind: model.LiveRecordingManual, ChannelID: 2, Start: start, End: start.Add(time.Hour),
		Name: "Testsendung Beta", PreMinutes: &zero, PostMinutes: &zero})
	if err != nil {
		t.Fatal(err)
	}
	if len(kinds(a)) != 0 || len(kinds(b)) != 0 {
		t.Fatalf("two at the same time: %v %v", kinds(a), kinds(b))
	}
	if !slices.ContainsFunc(b.Warnings, func(w model.LiveWarning) bool {
		return w.Kind == model.LiveWarnOverlap && w.OtherRecordingID == a.Recording.ID
	}) {
		t.Fatalf("overlap note missing: %+v", b.Warnings)
	}
	r.space.SetFull(1, true)
	r.exec(`UPDATE live_channels SET enabled = 0, disabled_at = 1 WHERE id = 2`)
	r.exec(`UPDATE live_config SET max_ingests = 1`)
	ws, err := r.svc.Warnings(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, w := range ws {
		for _, x := range w.Warnings {
			got[w.Recording.ID] = append(got[w.Recording.ID], x.Kind)
		}
	}
	for _, want := range []string{model.LiveWarnStorage, model.LiveWarnServerBusy} {
		if !slices.Contains(got[a.Recording.ID], want) {
			t.Fatalf("warnings of a %v, want %s", got[a.Recording.ID], want)
		}
	}
	if !slices.Contains(got[b.Recording.ID], model.LiveWarnChannelGone) {
		t.Fatalf("warnings of b %v", got[b.Recording.ID])
	}
	r.exec(`UPDATE profiles SET can_live_record = 0`)
	if _, err := r.svc.Preview(ctx, r.session(1), model.LiveRecordingCreate{Kind: model.LiveRecordingManual, ChannelID: 1, Start: start,
		End: start.Add(time.Hour), Name: "Ohne Recht"}); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("without the right: %v", err)
	}
}

// AK-L-143 (without «behalte N», stage 6): only the period the profile chose deletes; the factory
// deletes nothing; a kept, a running and a played recording stay.
func TestDvrPlanRetention(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	old := dvwT0.Add(-10 * 24 * time.Hour)
	const (
		due     = "01KB0000000000000000000D01"
		kept    = "01KB0000000000000000000D02"
		forever = "01KB0000000000000000000D03"
		played  = "01KB0000000000000000000D04"
		fresh   = "01KB0000000000000000000D05"
	)
	r.row(due, 1, 1, "completed", old, old.Add(time.Hour), `UPDATE live_recordings SET retention_days = 7 WHERE id = ?`, due)
	r.row(kept, 1, 1, "completed", old.Add(-2*time.Hour), old.Add(-time.Hour), `UPDATE live_recordings SET retention_days = 7, keep = 1 WHERE id = ?`, kept)
	r.row(forever, 1, 1, "incomplete", old.Add(-4*time.Hour), old.Add(-3*time.Hour), "")
	r.row(played, 1, 1, "completed", old.Add(-6*time.Hour), old.Add(-5*time.Hour), `UPDATE live_recordings SET retention_days = 7 WHERE id = ?`, played)
	r.exec(`INSERT INTO live_sessions (id, account_id, profile_id, channel_id, started_at, last_seen_at, kind, recording_id)
		VALUES ('01KB00000000000000000SESS1', 1, 1, NULL, 1, 1, 'recording', ?)`, played)
	r.row(fresh, 1, 1, "completed", dvwT0.Add(-2*time.Hour), dvwT0.Add(-time.Hour), `UPDATE live_recordings SET retention_days = 7 WHERE id = ?`, fresh)
	n, err := r.svc.Retention(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 || r.stateOf(due) != model.LiveRecStateDeleting {
		t.Fatalf("%d deleted, due is %s", n, r.stateOf(due))
	}
	for _, id := range []string{kept, forever, played, fresh} {
		if r.stateOf(id) == model.LiveRecStateDeleting {
			t.Fatalf("%s deleted", id)
		}
	}
}

// AK-L-141: the purge removes the files and the folder of a deleted recording and then its row; a
// deleting row survives a crash (the next run finishes it), a second run finds nothing.
func TestDvrPlanPurge(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	r.start()
	id := r.deletedRecording()
	if n, err := r.svc.Purge(t.Context()); err != nil || n != 1 {
		t.Fatalf("purge: %d %v", n, err)
	}
	if f := dvwFiles(t, r.dir); len(f) != 0 {
		t.Fatalf("files left %v", f)
	}
	if r.stateOf(id) != "" {
		t.Fatal("row left")
	}
	if n, err := r.svc.Purge(t.Context()); err != nil || n != 0 {
		t.Fatalf("second purge: %d %v", n, err)
	}
}

// Delete of an own appointment removes it at once; of a running recording is 409 running; the
// update of another rev is 409 changed (RD-15).
func TestDvrPlanDeleteAndRev(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	r.start()
	ctx := t.Context()
	s := r.session(1)
	a := r.manual(s, dvwT0.Add(time.Hour), dvwT0.Add(2*time.Hour), 0, 0)
	old := a.Recording.Rev + 7
	post := 5
	var conflict *model.LiveRecordingConflictError
	if _, err := r.svc.Update(ctx, s, a.Recording.ID, model.LiveRecordingUpdate{PostMinutes: &post, Rev: &old}); !errors.As(err, &conflict) ||
		conflict.Reason != model.LiveConflictRecordingChanged {
		t.Fatalf("other rev: %v", err)
	}
	u, err := r.svc.Update(ctx, s, a.Recording.ID, model.LiveRecordingUpdate{PostMinutes: &post})
	if err != nil || u.Rev != a.Recording.Rev+1 || u.PostMinutes != 5 {
		t.Fatalf("update: %+v %v", u.LiveRecordingBrief, err)
	}
	if err := r.svc.Delete(ctx, s, a.Recording.ID); err != nil || r.stateOf(a.Recording.ID) != "" || r.svc.Planned(a.Recording.ID) {
		t.Fatalf("delete appointment: %v, state %q", err, r.stateOf(a.Recording.ID))
	}
	r.feed(2 * time.Second)
	c, err := r.svc.Create(ctx, s, model.LiveRecordingCreate{Kind: model.LiveRecordingInstant, ChannelID: 1, Until: model.LiveUntilStopped})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Delete(ctx, s, c.Recording.ID); !errors.As(err, &conflict) || conflict.Reason != model.LiveConflictRunning {
		t.Fatalf("delete running: %v", err)
	}
	d, err := r.svc.DeleteMany(ctx, s, []string{c.Recording.ID, "01KB0000000000000000000ZZZ"})
	if err != nil || d.Deleted != 0 || len(d.Skipped) != 2 || d.Skipped[0].Reason != "running" || d.Skipped[1].Reason != "not_found" {
		t.Fatalf("delete many %+v %v", d, err)
	}
	imp, err := r.svc.UpdateImpact(ctx)
	if err != nil || imp.Running != 1 {
		t.Fatalf("impact %+v %v", imp, err)
	}
}

// dvpVanishing is a location whose share goes away after the first check of a purge: from then on
// OpenRoot answers «missing» (an empty mount point would answer «not there» for every file).
type dvpVanishing struct {
	dvr.Space
	mu     sync.Mutex
	armed  bool
	checks int
}

func (v *dvpVanishing) OpenRoot(p dvr.Place) (*os.Root, error) {
	v.mu.Lock()
	armed := v.armed
	if armed {
		v.checks++
	}
	n := v.checks
	v.mu.Unlock()
	if armed && n > 1 {
		return nil, dvr.ErrStorageMissing
	}
	return v.Space.OpenRoot(p)
}

// N-6 of the security review: the purge removes the files by their paths; when the share went
// away between the check and the removal, the files answer «not there» and the row must stay
// deleting for the next run, not go while the files stay on the share.
func TestDvrPlanPurgeShareGone(t *testing.T) {
	var v *dvpVanishing
	r := newDvpRig(t, mpegtstest.Config{}, func(o *dvr.ServiceOptions) {
		v = &dvpVanishing{Space: o.Space}
		o.Space = v
	})
	r.start()
	id := r.deletedRecording()
	v.mu.Lock()
	v.armed = true
	v.mu.Unlock()
	if _, err := r.svc.Purge(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r.stateOf(id) != model.LiveRecStateDeleting {
		t.Fatalf("the row went while the share was away: %q", r.stateOf(id))
	}
}

// M-3 of the security review: no running recording grows without a bound. A new end is for a
// manual recording only, within its 24 hours (Z-9); an instant recording extends only to the end
// of its programme, a single one only by its post-roll (at most 60 minutes).
func TestDvrPlanExtendBounded(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{FPS: 2, GOP: 2 * time.Second}, nil)
	r.start()
	ctx := t.Context()
	s := r.session(1)
	r.feed(4 * time.Second)
	c, err := r.svc.Create(ctx, s, model.LiveRecordingCreate{Kind: model.LiveRecordingInstant, ChannelID: 1, Until: model.LiveUntilStopped})
	if err != nil {
		t.Fatal(err)
	}
	r.feed(6 * time.Second)
	r.waitState(c.Recording.ID, model.LiveRecStateRecording)
	far := r.clock.Now().Add(30 * 24 * time.Hour)
	if _, err := r.svc.Update(ctx, s, c.Recording.ID, model.LiveRecordingUpdate{End: &far}); !isValidation(err, "end") {
		t.Fatalf("instant to 30 days: %v", err)
	}
	if _, err := r.svc.Stop(ctx, s, c.Recording.ID); err != nil {
		t.Fatal(err)
	}
	now := r.clock.Now()
	m := r.manual(s, now, now.Add(time.Hour), 0, 0)
	r.feed(4 * time.Second)
	r.waitState(m.Recording.ID, model.LiveRecStateRecording)
	if _, err := r.svc.Update(ctx, s, m.Recording.ID, model.LiveRecordingUpdate{End: &far}); !isValidation(err, "end") {
		t.Fatalf("manual to 30 days: %v", err)
	}
	later := now.Add(3 * time.Hour)
	if got, err := r.svc.Update(ctx, s, m.Recording.ID, model.LiveRecordingUpdate{End: &later}); err != nil || !got.End.Equal(later) {
		t.Fatalf("manual to 3 hours: %v %v", got.End, err)
	}
	post := 61
	if _, err := r.svc.Update(ctx, s, m.Recording.ID, model.LiveRecordingUpdate{PostMinutes: &post}); !isValidation(err, "postMinutes") {
		t.Fatalf("post-roll 61: %v", err)
	}
}
