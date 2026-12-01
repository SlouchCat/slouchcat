package dvr_test

import (
	"context"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// AK-L-029 (part «Aufnahmen», E-28-41 (a)): taking the right «Aufnahmen» away lets the appointments
// rest and ends a running recording at once as «cancelled (right_revoked)», which stays stored;
// giving it back plans the resting appointments again.
func TestDvrPlanRightRevoked(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	r.start()
	ctx := t.Context()
	s := r.session(1)
	apt := r.manual(s, dvwT0.Add(time.Hour), dvwT0.Add(2*time.Hour), 0, 0)
	r.feed(2 * time.Second)
	run, err := r.svc.Create(ctx, s, model.LiveRecordingCreate{Kind: model.LiveRecordingInstant, ChannelID: 1, Until: model.LiveUntilStopped})
	if err != nil {
		t.Fatal(err)
	}
	r.feed(5 * time.Second)
	r.exec(`UPDATE profiles SET can_live_record = 0 WHERE id = 1`)
	began := time.Now()
	if err := r.svc.RecordChanged(ctx, 1, 1); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(began); d > 10*time.Second {
		t.Fatalf("the running recording ended after %v", d)
	}
	if st := r.stateOf(run.Recording.ID); st != model.LiveRecStateCancelled ||
		r.column(run.Recording.ID, "cancel_reason").String != string(dvr.CancelRightRevoked) {
		t.Fatalf("running: %s %v", st, r.column(run.Recording.ID, "cancel_reason"))
	}
	if r.rec.Running(run.Recording.ID) || len(r.parts(run.Recording.ID)) == 0 {
		t.Fatal("writer still runs or the data went")
	}
	if st := r.stateOf(apt.Recording.ID); st != model.LiveRecStateSuspended || r.svc.Planned(apt.Recording.ID) {
		t.Fatalf("appointment: %s planned %v", st, r.svc.Planned(apt.Recording.ID))
	}
	r.exec(`UPDATE profiles SET can_live_record = 1 WHERE id = 1`)
	if err := r.svc.RecordChanged(ctx, 1, 0); err != nil {
		t.Fatal(err)
	}
	if st := r.stateOf(apt.Recording.ID); st != model.LiveRecStateScheduled || !r.svc.Planned(apt.Recording.ID) {
		t.Fatalf("woken appointment: %s planned %v", st, r.svc.Planned(apt.Recording.ID))
	}
}

// AK-L-146, AK-L-322 (RD-01, 07 10.1): a profile with a running recording, a recording and an
// appointment is deleted in two steps. Before the transaction the running recording ends and its
// writer is waited for (outside any transaction); in the transaction the hook writes SQL only and
// refuses while a running row is left; after the commit the purge leaves 0 files and 0 rows. The
// primary profile is untouched. The whole deletion stays within its bound under -race.
func TestDvrPlanDeleteProfile(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	r.profile(2, 1, "Zweit", 18, false)
	r.start()
	ctx := t.Context()
	s, own := r.session(2), r.session(1)
	keep := r.manual(own, dvwT0.Add(time.Hour), dvwT0.Add(2*time.Hour), 0, 0)
	apt := r.manual(s, dvwT0.Add(time.Hour), dvwT0.Add(2*time.Hour), 0, 0)
	r.feed(2 * time.Second)
	done, err := r.svc.Create(ctx, s, model.LiveRecordingCreate{Kind: model.LiveRecordingInstant, ChannelID: 1, Until: model.LiveUntilStopped})
	if err != nil {
		t.Fatal(err)
	}
	r.feed(5 * time.Second)
	if _, err := r.svc.Stop(ctx, s, done.Recording.ID); err != nil {
		t.Fatal(err)
	}
	run, err := r.svc.Create(ctx, s, model.LiveRecordingCreate{Kind: model.LiveRecordingInstant, ChannelID: 1, Until: model.LiveUntilStopped})
	if err != nil {
		t.Fatal(err)
	}
	r.feed(5 * time.Second)
	// The hook alone refuses while a recording runs: nothing is deleted.
	tx, err := r.db.Write.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, herr := r.svc.ProfileDeleting(ctx, 1, 2, tx)
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if herr == nil {
		t.Fatal("the hook passed with a running recording")
	}
	if r.stateOf(apt.Recording.ID) != model.LiveRecStateScheduled {
		t.Fatal("the refused deletion changed rows")
	}
	bound, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	stepCtx, stepCancel := context.WithTimeout(bound, 10*time.Second)
	if err := r.svc.EndRecordings(stepCtx, 1, 2); err != nil {
		t.Fatal(err)
	}
	stepCancel()
	if r.rec.Running(run.Recording.ID) || r.stateOf(run.Recording.ID) != model.LiveRecStateCancelled {
		t.Fatalf("running recording after step 1: %s", r.stateOf(run.Recording.ID))
	}
	if err := r.deleteProfile(bound, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Purge(bound); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := r.db.Read.QueryRowContext(ctx, `SELECT count(*) FROM live_recordings WHERE id <> ?`, keep.Recording.ID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d rows left: %v", n, err)
	}
	if f := dvwFiles(t, r.dir); len(f) != 0 {
		t.Fatalf("files left %v", f)
	}
	if r.stateOf(keep.Recording.ID) != model.LiveRecStateScheduled || !r.svc.Planned(keep.Recording.ID) {
		t.Fatal("the primary profile's appointment changed")
	}
	if r.svc.Planned(apt.Recording.ID) {
		t.Fatal("the deleted profile's appointment is still planned")
	}
}

// deleteProfile is the deletion transaction of package auth with the hook (07 10.1 steps 2 to 4).
func (r *dvpRig) deleteProfile(ctx context.Context, profileID int64) error {
	tx, err := r.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	after, err := r.svc.ProfileDeleting(ctx, 1, profileID, tx)
	if err == nil {
		_, err = tx.ExecContext(ctx, `DELETE FROM profiles WHERE id = ?`, profileID)
	}
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	after(ctx)
	return nil
}
