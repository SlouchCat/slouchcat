package dvr_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The access matrix of the recordings (AK-L-016, -163, -164, -199, -266, -364, -368; 11 7, 12
// SM-37, E-3, E-28-07, E-28-42 (a), E-28-43 (B), A-12). Account 1: primary profile H (1), K1 (2,
// age limit 12), P2 (3, no age limit). Account 2: Q (4). Every cell that is not allowed is
// model.ErrNotFound, the same 404 as an unknown id.

const (
	dvpRecK1    = "01KB00000000000000000K1REC" // a recording of K1
	dvpAptK1    = "01KB00000000000000000K1APT" // an appointment of K1
	dvpRecP2    = "01KB00000000000000000P2REC" // a recording of P2
	dvpAptP2    = "01KB00000000000000000P2APT"
	dvpRecQ     = "01KB000000000000000000QREC"
	dvpUnknown  = "01KB0000000000000000UNKNWN"
	dvpLimitOld = "01KB0000000000000000K1OLD0" // made before K1 had an age limit
)

func newDvpAccessRig(t *testing.T) *dvpRig {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	r.profile(2, 1, "Kind", 12, false)
	r.profile(3, 1, "Erwachsen", 18, false)
	r.account(2, 0)
	r.profile(4, 2, "Fremd", 18, true)
	past := dvwT0.Add(-3 * time.Hour)
	r.row(dvpRecK1, 2, 1, "completed", past, past.Add(time.Hour), "")
	r.row(dvpAptK1, 2, 1, "scheduled", dvwT0.Add(time.Hour), dvwT0.Add(2*time.Hour), "")
	r.row(dvpRecP2, 3, 1, "completed", past, past.Add(time.Hour), "")
	r.row(dvpAptP2, 3, 1, "scheduled", dvwT0.Add(time.Hour), dvwT0.Add(2*time.Hour), "")
	r.row(dvpRecQ, 4, 2, "completed", past, past.Add(time.Hour), "")
	r.row(dvpLimitOld, 2, 1, "completed", past.Add(-2*time.Hour), past.Add(-time.Hour), `UPDATE live_recordings SET owner_age_limited = 0 WHERE id = ?`,
		dvpLimitOld)
	r.start()
	return r
}

func TestDvrPlanAccessMatrix(t *testing.T) {
	r := newDvpAccessRig(t)
	ctx := t.Context()
	h, k1, p2, q := r.session(1), r.session(2), r.session(3), r.session(4)
	read := func(s model.Session, id string) error {
		_, err := r.svc.Recording(ctx, s, id)
		return err
	}
	cases := []struct {
		name string
		s    model.Session
		id   string
		ok   bool
	}{
		{"K1 own recording", k1, dvpRecK1, true},
		{"K1 own appointment", k1, dvpAptK1, true},
		{"H recording of K1", h, dvpRecK1, true},
		{"H appointment of K1 (read only)", h, dvpAptK1, true},
		{"H recording of P2", h, dvpRecP2, false},
		{"H appointment of P2", h, dvpAptP2, false},
		{"H old recording of K1 (made without limit)", h, dvpLimitOld, false},
		{"P2 recording of K1", p2, dvpRecK1, false},
		{"K1 recording of P2", k1, dvpRecP2, false},
		{"Q recording of P2", q, dvpRecP2, false},
		{"Q recording of K1", q, dvpRecK1, false},
		{"P2 recording of Q", p2, dvpRecQ, false},
		{"P2 unknown", p2, dvpUnknown, false},
	}
	var body string
	for _, c := range cases {
		err := read(c.s, c.id)
		if c.ok != (err == nil) {
			t.Errorf("%s: %v", c.name, err)
		}
		if !c.ok {
			if !errors.Is(err, model.ErrNotFound) {
				t.Errorf("%s: %v, want not found", c.name, err)
			}
			if body == "" {
				body = err.Error()
			} else if err.Error() != body {
				t.Errorf("%s: answer %q differs from %q", c.name, err.Error(), body)
			}
		}
	}
	// H on the appointment of K1: read only (AK-L-364); every change is 404 and nothing changes.
	got, err := r.svc.Recording(ctx, h, dvpAptK1)
	if err != nil {
		t.Fatal(err)
	}
	if got.Actions != (model.LiveRecordingActions{}) || got.OwnedBy == nil || got.OwnedBy.ProfileName != "Kind" {
		t.Fatalf("H on the appointment of K1: actions %+v, owner %+v", got.Actions, got.OwnedBy)
	}
	pre := 3
	if _, err := r.svc.Update(ctx, h, dvpAptK1, model.LiveRecordingUpdate{PreMinutes: &pre}); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("H updates the appointment of K1: %v", err)
	}
	if _, err := r.svc.Stop(ctx, h, dvpAptK1); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("H stops the appointment of K1: %v", err)
	}
	if err := r.svc.Delete(ctx, h, dvpAptK1); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("H deletes the appointment of K1: %v", err)
	}
	if r.stateOf(dvpAptK1) != model.LiveRecStateScheduled || r.column(dvpAptK1, "pre_minutes").String != "0" {
		t.Fatal("the appointment of K1 changed")
	}
	// H on the recording of K1: play and delete, nothing else; no progress of its own.
	got, err = r.svc.Recording(ctx, h, dvpRecK1)
	if err != nil {
		t.Fatal(err)
	}
	if want := (model.LiveRecordingActions{Play: true, Delete: true}); got.Actions != want {
		t.Fatalf("H on the recording of K1: %+v", got.Actions)
	}
	// Lists: H sees K1 apart from its own (LS-14), never P2 (AK-L-199).
	page, err := r.svc.Recordings(ctx, h, model.LiveRecordingQuery{View: model.LiveRecViewLibrary, ProfileID: 2, Sort: "newest", Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != dvpRecK1 {
		t.Fatalf("H lists K1: %+v", page.Items)
	}
	own, err := r.svc.Recordings(ctx, h, model.LiveRecordingQuery{View: model.LiveRecViewLibrary, Sort: "newest", Limit: 50})
	if err != nil || len(own.Items) != 0 {
		t.Fatalf("H's own list mixes in K1: %+v %v", own.Items, err)
	}
	for _, target := range []int64{3, 4} {
		if _, err := r.svc.Recordings(ctx, h, model.LiveRecordingQuery{View: model.LiveRecViewLibrary, ProfileID: target, Limit: 50}); !errors.Is(err, model.ErrNotFound) {
			t.Fatalf("H lists profile %d: %v", target, err)
		}
	}
	if _, err := r.svc.Recordings(ctx, p2, model.LiveRecordingQuery{View: model.LiveRecViewLibrary, ProfileID: 2, Limit: 50}); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("P2 lists K1: %v", err)
	}
	profiles, total, err := r.svc.ProfileRecordings(ctx, h, 0, 10)
	if err != nil || total != 1 || len(profiles) != 1 || profiles[0].ProfileID != 2 || profiles[0].Count != 1 || profiles[0].Scheduled == nil ||
		*profiles[0].Scheduled != 1 {
		t.Fatalf("LS-14 for H: %+v %d %v", profiles, total, err)
	}
	if _, _, err := r.svc.ProfileRecordings(ctx, p2, 0, 10); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("LS-14 for P2: %v", err)
	}
}

// AK-L-163, AK-L-368 (A-12): without its own «Live-TV» the primary profile still lists, measures
// and deletes the recordings of K1, but does not play them and sees no appointments; the deletion
// writes the bell entry of K1 in the same transaction (E-28-43 (B)).
func TestDvrPlanPrimaryWithoutLiveTV(t *testing.T) {
	r := newDvpAccessRig(t)
	ctx := t.Context()
	r.exec(`UPDATE accounts SET can_live_tv = 0 WHERE id = 1`)
	h := r.session(1)
	if h.LiveRights().TV || !h.LiveRights().ProfileRecordings {
		t.Fatalf("rights %+v", h.LiveRights())
	}
	got, err := r.svc.Recording(ctx, h, dvpRecK1)
	if err != nil {
		t.Fatal(err)
	}
	if want := (model.LiveRecordingActions{Delete: true}); got.Actions != want {
		t.Fatalf("actions without Live-TV %+v", got.Actions)
	}
	if _, err := r.svc.Recording(ctx, h, dvpAptK1); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("appointment without Live-TV: %v", err)
	}
	if _, err := r.svc.Recordings(ctx, h, model.LiveRecordingQuery{View: model.LiveRecViewUpcoming, ProfileID: 2, Limit: 50}); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("appointments without Live-TV: %v", err)
	}
	before, err := r.svc.Usage(ctx, h, 2)
	if err != nil || before.ScheduledBytes != nil || before.OwnBytes != 10000 {
		t.Fatalf("usage of K1: %+v %v", before, err)
	}
	if err := r.svc.Delete(ctx, h, dvpRecK1); err != nil {
		t.Fatal(err)
	}
	if st := r.stateOf(dvpRecK1); st != model.LiveRecStateDeleting {
		t.Fatalf("state %s", st)
	}
	var n int
	var detail string
	if err := r.db.Read.QueryRowContext(ctx, `SELECT count(*), max(live_detail) FROM notifications WHERE profile_id = 2
		AND kind = 'live_recording_deleted' AND live_ref = ?`, dvpRecK1).Scan(&n, &detail); err != nil || n != 1 {
		t.Fatalf("bell of K1: %d %v", n, err)
	}
	if !strings.Contains(detail, "Testsendung Alpha") {
		t.Fatalf("bell detail %s", detail)
	}
	if _, err := r.svc.Purge(ctx); err != nil {
		t.Fatal(err)
	}
	after, err := r.svc.Usage(ctx, h, 2)
	if err != nil || after.OwnBytes != before.OwnBytes-5000 || after.FreeBytes != before.FreeBytes+5000 {
		t.Fatalf("usage after the deletion %+v (before %+v) %v", after, before, err)
	}
}

// The right «Aufnahmen» of the own profile: without it the own rows are 404 and stay stored
// (11 7 «Recht entzogen»).
func TestDvrPlanOwnWithoutRight(t *testing.T) {
	r := newDvpAccessRig(t)
	r.exec(`UPDATE profiles SET can_live_record = 0 WHERE id = 3`)
	p2 := r.session(3)
	if _, err := r.svc.Recording(t.Context(), p2, dvpRecP2); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("own recording without the right: %v", err)
	}
	if _, err := r.svc.Recordings(t.Context(), p2, model.LiveRecordingQuery{Limit: 10}); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("own list without the right: %v", err)
	}
	if r.stateOf(dvpRecP2) != model.LiveRecStateCompleted {
		t.Fatal("the recording went")
	}
}
