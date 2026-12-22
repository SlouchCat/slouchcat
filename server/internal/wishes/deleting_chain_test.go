package wishes

import (
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/auth"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/recording"
)

// The hooks of the wishes and of the recordings together on one auth.Service, as the server wires
// them (W-4 of the review of package 3b part 2, section 9.4, K32-S-18): a deleted profile hands
// its wishes, recordings and rules to the primary profile; a deleted account takes its recordings
// and rules along and closes its wishes.
func TestDeletingChainWithWishesAndRecordings(t *testing.T) {
	r := newRequestFixture(t)
	rec := recording.New(r.db, r.log)
	seed := func(account, profile int64, n string) {
		r.exec(`INSERT INTO recordings (public_id, account_id, profile_id, kind, sandbox_origin, channel_name, home_only,
			programme_start, programme_end, title, air_start, air_end, window_start, window_end, state, created_at, updated_at)
			VALUES (?, ?, ?, 'single', 0, 'Eins', 0, 4000000, 7600000, 'Sendung', 4000000, 7600000, 3700000, 7900000, 'planned', 1, 1)`,
			"01KD00000000000000000000"+n, account, profile)
		r.exec(`INSERT INTO recording_rules (public_id, account_id, profile_id, sandbox_origin, channel_name, title, series_key, created_at, updated_at)
			VALUES (?, ?, ?, 0, 'Eins', 'Serie', ?, 1, 1)`, "01KR00000000000000000000"+n, account, profile, "0000000000000000000000000000000"+n[1:])
	}
	seed(1, r.noah.ID, "01")
	seed(2, r.gast.ID, "02")
	noahs := r.create(r.noah, film(matrix))
	guests := r.create(r.gast, film(alien))

	a := auth.New(r.db, r.log).
		WithProfileDeleting(r.svc.ProfileDeleting).WithProfileDeleting(rec.ProfileDeleting).
		WithAccountDeleting(r.svc.AccountDeleting).WithAccountDeleting(rec.AccountDeleting)

	primary := model.Session{Account: model.Account{ID: 1}, Profile: model.Profile{ID: r.marco.ID, AccountID: 1, IsPrimary: true}}
	if err := a.DeleteProfile(r.ctx, primary, r.noah.ID, nil); err != nil {
		t.Fatal(err)
	}
	if w := r.wish(noahs.Wish.ID); len(w.Requesters) != 1 || w.Requesters[0].ProfileID != r.marco.ID {
		t.Errorf("the wish of the deleted profile: %+v", w)
	}
	for _, table := range []string{"recordings", "recording_rules"} {
		if n := r.count(`SELECT count(*) FROM `+table+` WHERE account_id = 1 AND profile_id = ?`, r.marco.ID); n != 1 {
			t.Errorf("%s of the primary profile: %d, want 1", table, n)
		}
	}

	if err := a.DeleteAccount(r.ctx, 2, nil); err != nil {
		t.Fatal(err)
	}
	if w := r.wish(guests.Wish.ID); w.State != model.WishFailed || w.FailReason != model.WishFailAccountDeleted {
		t.Errorf("the wish of the deleted account: %+v", w)
	}
	for _, table := range []string{"recordings", "recording_rules"} {
		if n := r.count(`SELECT count(*) FROM ` + table + ` WHERE account_id = 2`); n != 0 {
			t.Errorf("%s of the deleted account: %d, want 0", table, n)
		}
		if n := r.count(`SELECT count(*) FROM ` + table + ` WHERE account_id = 1`); n != 1 {
			t.Errorf("%s of the other account: %d, want 1", table, n)
		}
	}
}
