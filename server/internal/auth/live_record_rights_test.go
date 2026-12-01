package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/appq"
)

// The switch «Aufnahmen», the recording quota, the deletion hooks of live TV and the replaced PIN in
// package auth (concept 28 stage 5; 07 3.11, 4.1, 4.2, 4.4, 10.1, 10.2, 10.6; AK-L-029 hook part,
// AK-L-160 recording part, AK-L-146/322 hook order, AK-L-223 server part, AK-L-357, AK-L-366 server
// part; E-28-41 (a), E-28-63 (b), NF-5, RD-05, RD-13).

// AK-L-160, AK-L-223 (server part): «Aufnahmen» starts with the same function as «Live-TV»: the
// owner's account on, a new profile on without an age limit and off with one, an invitation off
// unless it is sent, and its quota goes to the new account; the rating never switches it afterwards.
func TestLiveRecordFactorySetting(t *testing.T) {
	t.Parallel()
	s, _ := newService(t)
	ownerSess, _ := owner(t, s)
	if !ownerSess.Account.CanLiveRecord || !ownerSess.Profile.CanLiveRecord || !ownerSess.LiveRights().Recordings {
		t.Fatalf("owner: account %v, profile %v, rights %+v; want recordings on", ownerSess.Account.CanLiveRecord,
			ownerSess.Profile.CanLiveRecord, ownerSess.LiveRights())
	}
	kid, err := s.CreateProfile(ctxOn(deviceA), ownerSess, model.ProfileInput{Name: new("Kind"), MaxRating: new(6)})
	if err != nil || kid.CanLiveRecord {
		t.Fatalf("profile with an age limit = %+v, %v; want recordings off (DR-01)", kid, err)
	}
	adult, err := s.CreateProfile(ctxOn(deviceA), ownerSess, model.ProfileInput{Name: new("Gross")})
	if err != nil || !adult.CanLiveRecord {
		t.Fatalf("profile without an age limit = %+v, %v; want recordings on", adult, err)
	}
	sent, err := s.CreateProfile(ctxOn(deviceA), ownerSess, model.ProfileInput{Name: new("Ohne"), CanLiveRecord: new(false)})
	if err != nil || sent.CanLiveRecord {
		t.Fatalf("profile created without recordings = %+v, %v", sent, err)
	}
	if kid, err = s.UpdateProfile(ctxOn(deviceA), ownerSess, kid.ID, model.ProfileInput{MaxRating: new(18)}); err != nil || kid.CanLiveRecord {
		t.Errorf("age limit removed = %+v, %v; the switch stays off", kid, err)
	}
	if adult, err = s.UpdateProfile(ctxOn(deviceA), ownerSess, adult.ID, model.ProfileInput{MaxRating: new(6)}); err != nil || !adult.CanLiveRecord {
		t.Errorf("age limit set later = %+v, %v; the switch stays on", adult, err)
	}

	inv, err := s.CreateInvitation(ctxOn(deviceA), ownerSess.Account, model.InvitationRequest{MaxRating: 18, AllLibraries: true, LiveTV: true})
	if err != nil || inv.LiveRecord || inv.LiveQuotaBytes != nil {
		t.Fatalf("invitation = %+v, %v; want recordings off and the default quota", inv, err)
	}
	guest, _, err := s.AcceptInvitation(fresh(), model.AcceptInvitation{Token: inv.Token, Email: "gast@example.ch", Password: "guest-password-1", ProfileName: "Gast"}, "ua")
	if err != nil {
		t.Fatal(err)
	}
	if r := guest.LiveRights(); guest.Account.CanLiveRecord || !guest.Profile.CanLiveRecord || !r.TV || r.Recordings {
		t.Errorf("guest: account %v, profile %v, rights %+v; want off, on, live TV without recordings",
			guest.Account.CanLiveRecord, guest.Profile.CanLiveRecord, r)
	}
	if got := quotaOf(t, s, guest.Account.ID); got.Valid {
		t.Errorf("guest quota %v, want NULL (the default quota)", got)
	}

	for what, quota := range map[string]*int64{"no quota": nil, "quota 0": new(int64(0))} {
		inv, err := s.CreateInvitation(ctxOn(deviceA), ownerSess.Account, model.InvitationRequest{MaxRating: 18, AllLibraries: true, LiveQuotaBytes: quota})
		if err != nil || inv.LiveQuotaBytes != nil {
			t.Errorf("%s: invitation = %+v, %v; want the default quota (nil)", what, inv, err)
		}
	}
	if _, err := s.CreateInvitation(ctxOn(deviceA), ownerSess.Account, model.InvitationRequest{MaxRating: 18, AllLibraries: true, LiveQuotaBytes: new(int64(-1))}); !slices.Contains(validationCodes(err), "live.quotaBytes:invalid_value") {
		t.Errorf("negative invitation quota: %v, want 422 live.quotaBytes", err)
	}
	inv, err = s.CreateInvitation(ctxOn(deviceA), ownerSess.Account, model.InvitationRequest{
		MaxRating: 12, AllLibraries: true, LiveTV: true, LiveRecord: true, LiveQuotaBytes: new(int64(5_000_000_000)),
	})
	if err != nil || !inv.LiveRecord || inv.LiveQuotaBytes == nil || *inv.LiveQuotaBytes != 5_000_000_000 {
		t.Fatalf("invitation with recordings = %+v, %v", inv, err)
	}
	listed, err := s.ListInvitations(context.Background())
	if l := byIDOf(listed, inv.ID); err != nil || !l.LiveRecord || l.LiveQuotaBytes == nil || *l.LiveQuotaBytes != 5_000_000_000 {
		t.Errorf("listed invitation = %+v, %v", l, err)
	}
	child, _, err := s.AcceptInvitation(fresh(), model.AcceptInvitation{Token: inv.Token, Email: "kind@example.ch", Password: "guest-password-2", ProfileName: "Kind"}, "ua")
	if err != nil {
		t.Fatal(err)
	}
	if !child.Account.CanLiveRecord || child.Profile.CanLiveRecord || child.LiveRights().Recordings {
		t.Errorf("guest at 12: account %v, profile %v; want on, off (the profile has an age limit)",
			child.Account.CanLiveRecord, child.Profile.CanLiveRecord)
	}
	if got := quotaOf(t, s, child.Account.ID); !got.Valid || got.Int64 != 5_000_000_000 {
		t.Errorf("guest quota %v, want the invitation's 5 GB", got)
	}
	// An account with the ceiling 12 makes every new profile one with an age limit (RD-05).
	acc12 := addGuestAccount(t, s, "zwoelf@example.ch", 12, true, nil)
	if err := s.UpdateAccountAccess(ctxOn(deviceA), acc12.ID, model.AccountAccessUpdate{LiveTV: new(true), LiveRecord: new(true)}); err != nil {
		t.Fatal(err)
	}
	prof, err := s.write.InsertProfile(context.Background(), insertDefaultProfile(acc12.ID, 12))
	if err != nil {
		t.Fatal(err)
	}
	sess12, _, err := s.StartSession(ctxOn(deviceA), toAccount(acc12, nil), toProfile(prof, nil, toAccount(acc12, nil)), "ua")
	if err != nil {
		t.Fatal(err)
	}
	if p, err := s.CreateProfile(ctxOn(deviceA), resolved(t, s, sess12), model.ProfileInput{Name: new("Neu")}); err != nil || p.CanLiveRecord {
		t.Errorf("new profile of the account at 12 = %+v, %v; want recordings off", p, err)
	}
}

// quotaOf reads the stored quota of an account.
func quotaOf(t *testing.T, s *Service, accountID int64) sql.NullInt64 {
	t.Helper()
	rows, err := s.read.ListAccountsAdmin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.ID == accountID {
			return r.LiveQuotaBytes
		}
	}
	t.Fatalf("account %d not listed", accountID)
	return sql.NullInt64{}
}

// AK-L-160, recording part: every combination of the four stored switches «Live-TV» and «Aufnahmen»
// on account and profile, set through the administration and the primary profile and read back as
// every request does. «Aufnahmen» is effective only with effective «Live-TV» and both of its own
// switches; it changes neither «Live-TV» nor «Timeshift»; liveCapped names what the account does
// not allow.
func TestLiveRecordTruthTable(t *testing.T) {
	t.Parallel()
	s, _ := newService(t)
	ownerSess, _ := owner(t, s)
	inv, err := s.CreateInvitation(ctxOn(deviceA), ownerSess.Account, model.InvitationRequest{MaxRating: 18, AllLibraries: true, LiveTimeshift: true})
	if err != nil {
		t.Fatal(err)
	}
	guest, _, err := s.AcceptInvitation(fresh(), model.AcceptInvitation{Token: inv.Token, Email: "gast@example.ch", Password: "guest-password-1", ProfileName: "Gast"}, "ua")
	if err != nil {
		t.Fatal(err)
	}
	rows := 0
	for _, accTV := range []bool{false, true} {
		for _, profTV := range []bool{false, true} {
			for _, accRec := range []bool{false, true} {
				for _, profRec := range []bool{false, true} {
					rows++
					name := fmt.Sprintf("account tv %v rec %v, profile tv %v rec %v", accTV, accRec, profTV, profRec)
					if err := s.UpdateAccountAccess(ctxOn(deviceA), guest.Account.ID, model.AccountAccessUpdate{LiveTV: new(accTV), LiveRecord: new(accRec)}); err != nil {
						t.Fatal(err)
					}
					guest = resolved(t, s, guest)
					if _, err := s.UpdateProfile(ctxOn(deviceA), guest, guest.Profile.ID, model.ProfileInput{CanLiveTV: new(profTV), CanLiveRecord: new(profRec)}); err != nil {
						t.Fatal(err)
					}
					guest = resolved(t, s, guest)
					want := accTV && profTV && accRec && profRec
					got := guest.LiveRights()
					if got.Recordings != want || got.TV != (accTV && profTV) || got.Timeshift != (accTV && profTV) {
						t.Errorf("%s: %+v, want recordings %v and timeshift as live TV", name, got, want)
					}
					if model.LiveRecordOf(accTV, profTV, accRec, profRec) != want {
						t.Errorf("%s: LiveRecordOf disagrees", name)
					}
					if guest.Account.CanLiveRecord != accRec || guest.Profile.CanLiveRecord != profRec {
						t.Errorf("%s: stored account %v, profile %v (each switch on its own)", name, guest.Account.CanLiveRecord, guest.Profile.CanLiveRecord)
					}
					var capped []string
					if !accTV {
						capped = append(capped, model.LiveCappedTV)
					}
					if !accRec {
						capped = append(capped, model.LiveCappedRecordings)
					}
					if !slices.Equal(guest.Profile.LiveCapped, capped) {
						t.Errorf("%s: liveCapped %v, want %v", name, guest.Profile.LiveCapped, capped)
					}
				}
			}
		}
	}
	if rows != 16 {
		t.Fatalf("%d rows, want 16", rows)
	}
}

// recordRecorder collects the calls of the stage 5 hooks of package auth in one sequence.
type recordRecorder struct {
	mu    sync.Mutex
	calls []string
	fail  error
}

func (r *recordRecorder) add(call string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, call)
}

func (r *recordRecorder) take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.calls
	r.calls = nil
	return out
}

func (r *recordRecorder) install(s *Service) {
	s.WithLiveRightRevoked(func(_ context.Context, accountID, profileID int64) {
		r.add(fmt.Sprintf("tv revoked %d/%d", accountID, profileID))
	})
	s.WithLiveTimeshiftRevoked(func(_ context.Context, accountID, profileID int64) {
		r.add(fmt.Sprintf("timeshift revoked %d/%d", accountID, profileID))
	})
	s.WithLiveRecordChanged(func(_ context.Context, accountID, profileID int64) {
		r.add(fmt.Sprintf("record changed %d/%d", accountID, profileID))
	})
	s.WithProfilePinReplaced(func(_ context.Context, accountID, profileID int64) {
		r.add(fmt.Sprintf("pin replaced %d/%d", accountID, profileID))
	})
	s.WithProfileDeleting(func(_ context.Context, _, profileID int64, tx *sql.Tx) error {
		r.add(fmt.Sprintf("wishes profile %d", profileID))
		return nil
	})
	s.WithLiveProfileDeleting(func(ctx context.Context, _, profileID int64, tx *sql.Tx) (func(context.Context), error) {
		// Only SQL, in the transaction that deletes: the profile is still there.
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM profiles WHERE id = ?`, profileID).Scan(&n); err != nil || n != 1 {
			r.add(fmt.Sprintf("live profile %d without its row: %d, %v", profileID, n, err))
		}
		r.add(fmt.Sprintf("live profile %d", profileID))
		if r.fail != nil {
			return nil, r.fail
		}
		return func(context.Context) { r.add(fmt.Sprintf("live after profile %d", profileID)) }, nil
	})
	s.WithAccountDeleting(func(_ context.Context, accountID int64, tx *sql.Tx) (func(context.Context), error) {
		r.add(fmt.Sprintf("wishes account %d", accountID))
		return func(context.Context) { r.add(fmt.Sprintf("wishes after account %d", accountID)) }, nil
	})
	s.WithLiveAccountDeleting(func(ctx context.Context, accountID int64, tx *sql.Tx) (func(context.Context), error) {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM accounts WHERE id = ?`, accountID).Scan(&n); err != nil || n != 1 {
			r.add(fmt.Sprintf("live account %d without its row: %d, %v", accountID, n, err))
		}
		r.add(fmt.Sprintf("live account %d", accountID))
		if r.fail != nil {
			return nil, r.fail
		}
		return func(context.Context) { r.add(fmt.Sprintf("live after account %d", accountID)) }, nil
	})
}

// AK-L-029, hook part for «Aufnahmen» (E-28-41 (a)): the hook of WithLiveRecordChanged runs after
// the commit whenever «Live-TV» and «Aufnahmen» of an account or a profile together went off or on
// again (the planned recordings rest and wake), after the revocation hooks of stages 1a and 4, and
// not for a change that leaves the pair as it was.
func TestLiveRecordChangedHook(t *testing.T) {
	t.Parallel()
	s, _ := newService(t)
	rec := &recordRecorder{}
	rec.install(s)
	ownerSess, _ := owner(t, s)
	acc, prof := ownerSess.Account.ID, ownerSess.Profile.ID
	ctx := ctxOn(deviceA)
	update := func(in model.AccountAccessUpdate) {
		t.Helper()
		if err := s.UpdateAccountAccess(ctx, acc, in); err != nil {
			t.Fatal(err)
		}
	}
	updateProfile := func(in model.ProfileInput) {
		t.Helper()
		if _, err := s.UpdateProfile(ctx, resolved(t, s, ownerSess), prof, in); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []struct {
		name string
		do   func()
		want []string
	}{
		{"account: recordings off", func() { update(model.AccountAccessUpdate{LiveRecord: new(false)}) },
			[]string{fmt.Sprintf("record changed %d/0", acc)}},
		{"account: recordings off again", func() { update(model.AccountAccessUpdate{LiveRecord: new(false)}) }, nil},
		{"account: recordings back", func() { update(model.AccountAccessUpdate{LiveRecord: new(true)}) },
			[]string{fmt.Sprintf("record changed %d/0", acc)}},
		{"account: only timeshift off", func() { update(model.AccountAccessUpdate{LiveTimeshift: new(false)}) },
			[]string{fmt.Sprintf("timeshift revoked %d/0", acc)}},
		{"account: live TV off takes recordings along", func() { update(model.AccountAccessUpdate{LiveTV: new(false)}) },
			[]string{fmt.Sprintf("tv revoked %d/0", acc), fmt.Sprintf("record changed %d/0", acc)}},
		{"account: recordings off without live TV", func() { update(model.AccountAccessUpdate{LiveRecord: new(false)}) }, nil},
		{"account: live TV back without recordings", func() { update(model.AccountAccessUpdate{LiveTV: new(true)}) }, nil},
		{"account: recordings back with live TV", func() { update(model.AccountAccessUpdate{LiveRecord: new(true), LiveTimeshift: new(true)}) },
			[]string{fmt.Sprintf("record changed %d/0", acc)}},
		{"account: quota only", func() { update(model.AccountAccessUpdate{LiveQuotaBytes: new(int64(1_000_000_000))}) }, nil},
		{"profile: recordings off", func() { updateProfile(model.ProfileInput{CanLiveRecord: new(false)}) },
			[]string{fmt.Sprintf("record changed %d/%d", acc, prof)}},
		{"profile: recordings back", func() { updateProfile(model.ProfileInput{CanLiveRecord: new(true)}) },
			[]string{fmt.Sprintf("record changed %d/%d", acc, prof)}},
		{"profile: live TV off", func() { updateProfile(model.ProfileInput{CanLiveTV: new(false)}) },
			[]string{fmt.Sprintf("tv revoked %d/%d", acc, prof), fmt.Sprintf("record changed %d/%d", acc, prof)}},
		{"profile: name only", func() { updateProfile(model.ProfileInput{Name: new("Neu")}) }, nil},
	} {
		step.do()
		if got := rec.take(); !slices.Equal(got, step.want) {
			t.Errorf("%s: hooks %v, want %v", step.name, got, step.want)
		}
	}
}

// AK-L-223, server part: the administrator sets the quota of an account, also of an administrator's
// (the block «Live-TV» is no access limit); 0 goes back to the default quota, a negative one is 422
// and changes nothing.
func TestLiveRecordAccountQuota(t *testing.T) {
	t.Parallel()
	s, _ := newService(t)
	ownerSess, _ := owner(t, s)
	guest := addGuestAccount(t, s, "gast@example.ch", 18, true, nil)
	ctx := ctxOn(deviceA)
	for _, id := range []int64{ownerSess.Account.ID, guest.ID} {
		if err := s.UpdateAccountAccess(ctx, id, model.AccountAccessUpdate{LiveQuotaBytes: new(int64(7_000_000_000))}); err != nil {
			t.Fatalf("account %d: %v", id, err)
		}
		if got := quotaOf(t, s, id); !got.Valid || got.Int64 != 7_000_000_000 {
			t.Errorf("account %d: quota %v, want 7 GB", id, got)
		}
		if err := s.UpdateAccountAccess(ctx, id, model.AccountAccessUpdate{LiveQuotaBytes: new(int64(-1))}); !slices.Contains(validationCodes(err), "live.quotaBytes:invalid_value") {
			t.Errorf("account %d: negative quota %v, want 422 live.quotaBytes", id, err)
		}
		if got := quotaOf(t, s, id); got.Int64 != 7_000_000_000 {
			t.Errorf("account %d: quota %v after the refused change", id, got)
		}
		if err := s.UpdateAccountAccess(ctx, id, model.AccountAccessUpdate{LiveQuotaBytes: new(int64(0))}); err != nil {
			t.Fatal(err)
		}
		if got := quotaOf(t, s, id); got.Valid {
			t.Errorf("account %d: quota %v after 0, want NULL (the default quota)", id, got)
		}
	}
	// The administrator's switches «Aufnahmen» alone are no access limit either.
	if err := s.UpdateAccountAccess(ctx, ownerSess.Account.ID, model.AccountAccessUpdate{LiveRecord: new(false)}); err != nil {
		t.Errorf("administrator's switch «Aufnahmen»: %v", err)
	}
	if err := s.UpdateAccountAccess(ctx, ownerSess.Account.ID, model.AccountAccessUpdate{}); !errors.Is(err, model.ErrAdminLimitsFixed) {
		t.Errorf("empty change of an administrator: %v, want ErrAdminLimitsFixed", err)
	}
}

// LS-14 (A-6, A-12): the session tells the primary profile whether its account has another profile
// with an age limit today (the one definition, 07 4.4), without an own «Live-TV»; a profile without
// one, a profile that is not the primary one and a profile that lost its limit do not reach it.
func TestLiveRecordAgeLimitedProfile(t *testing.T) {
	t.Parallel()
	s, _ := newService(t)
	ownerSess, _ := owner(t, s)
	ctx := ctxOn(deviceA)
	if got := resolved(t, s, ownerSess); got.Account.HasAgeLimitedProfile || got.LiveRights().ProfileRecordings {
		t.Fatalf("owner alone: %+v", got.LiveRights())
	}
	adult, err := s.CreateProfile(ctx, ownerSess, model.ProfileInput{Name: new("Gross")})
	if err != nil {
		t.Fatal(err)
	}
	if got := resolved(t, s, ownerSess); got.Account.HasAgeLimitedProfile {
		t.Errorf("with an adult profile: has an age limited profile")
	}
	kid, err := s.CreateProfile(ctx, ownerSess, model.ProfileInput{Name: new("Kind"), MaxRating: new(6)})
	if err != nil {
		t.Fatal(err)
	}
	// Without an own «Live-TV» (A-12).
	if err := s.UpdateAccountAccess(ctx, ownerSess.Account.ID, model.AccountAccessUpdate{LiveTV: new(false)}); err != nil {
		t.Fatal(err)
	}
	if got := resolved(t, s, ownerSess); !got.Account.HasAgeLimitedProfile || !got.LiveRights().ProfileRecordings || got.LiveRights().TV {
		t.Errorf("primary profile with a child, without live TV: %+v, want profile recordings", got.LiveRights())
	}
	adultSess, err := s.SelectProfile(ctx, resolved(t, s, ownerSess), adult.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := resolved(t, s, adultSess); got.LiveRights().ProfileRecordings {
		t.Errorf("a profile that is not the primary one reaches LS-14")
	}
	if _, err := s.UpdateProfile(ctx, resolved(t, s, ownerSess), kid.ID, model.ProfileInput{MaxRating: new(18)}); err != nil {
		t.Fatal(err)
	}
	if got := resolved(t, s, ownerSess); got.Account.HasAgeLimitedProfile {
		t.Errorf("the child lost its limit, the primary profile still reaches LS-14 (07 4.3 «heute noch»)")
	}
	// The ceiling of the account counts (E-28-07 part B (a)): every other profile has a limit.
	guest := addGuestAccount(t, s, "zwoelf@example.ch", 12, true, nil)
	primary, err := s.write.InsertProfile(context.Background(), insertDefaultProfile(guest.ID, 12))
	if err != nil {
		t.Fatal(err)
	}
	other := insertDefaultProfile(guest.ID, 12)
	other.Name, other.IsDefault = "Zweit", 0
	if _, err := s.write.InsertProfile(context.Background(), other); err != nil {
		t.Fatal(err)
	}
	sess12, _, err := s.StartSession(ctx, toAccount(guest, nil), toProfile(primary, nil, toAccount(guest, nil)), "ua")
	if err != nil {
		t.Fatal(err)
	}
	if got := resolved(t, s, sess12); !got.Account.HasAgeLimitedProfile || !got.LiveRights().ProfileRecordings {
		t.Errorf("account at 12 with two profiles: %+v", got.LiveRights())
	}
}

// AK-L-146 and AK-L-322, hook part (RD-01, RD-13, 07 10.1, 10.2, 10.6): in the deleting transaction
// the hook of live runs after the one of wishes while the rows still exist, its function after the
// commit after the one of wishes; an error of live stops the deletion and leaves everything as it
// was.
func TestLiveDeletingHookOrder(t *testing.T) {
	t.Parallel()
	s, _ := newService(t)
	rec := &recordRecorder{}
	rec.install(s)
	ownerSess, _ := owner(t, s)
	ctx := ctxOn(deviceA)
	kid, err := s.CreateProfile(ctx, ownerSess, model.ProfileInput{Name: new("Kind"), MaxRating: new(6)})
	if err != nil {
		t.Fatal(err)
	}
	rec.fail = errors.New("a recording is still running")
	if err := s.DeleteProfile(ctx, ownerSess, kid.ID, nil); !errors.Is(err, rec.fail) {
		t.Fatalf("delete with a failing live hook: %v", err)
	}
	if got, want := rec.take(), []string{fmt.Sprintf("wishes profile %d", kid.ID), fmt.Sprintf("live profile %d", kid.ID)}; !slices.Equal(got, want) {
		t.Errorf("refused deletion: hooks %v, want %v", got, want)
	}
	if _, err := s.read.GetProfile(context.Background(), kid.ID); err != nil {
		t.Errorf("profile after the refused deletion: %v", err)
	}
	rec.fail = nil
	if err := s.DeleteProfile(ctx, ownerSess, kid.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got, want := rec.take(), []string{fmt.Sprintf("wishes profile %d", kid.ID), fmt.Sprintf("live profile %d", kid.ID),
		fmt.Sprintf("live after profile %d", kid.ID)}; !slices.Equal(got, want) {
		t.Errorf("profile deletion: hooks %v, want %v", got, want)
	}

	guest := addGuestAccount(t, s, "gast@example.ch", 18, true, nil)
	rec.fail = errors.New("a recording is still running")
	if err := s.DeleteAccount(ctx, guest.ID, nil); !errors.Is(err, rec.fail) {
		t.Fatalf("delete account with a failing live hook: %v", err)
	}
	if got, want := rec.take(), []string{fmt.Sprintf("wishes account %d", guest.ID), fmt.Sprintf("live account %d", guest.ID)}; !slices.Equal(got, want) {
		t.Errorf("refused account deletion: hooks %v, want %v", got, want)
	}
	if _, err := s.read.GetAccount(context.Background(), guest.ID); err != nil {
		t.Errorf("account after the refused deletion: %v", err)
	}
	rec.fail = nil
	if err := s.DeleteAccount(ctx, guest.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got, want := rec.take(), []string{fmt.Sprintf("wishes account %d", guest.ID), fmt.Sprintf("live account %d", guest.ID),
		fmt.Sprintf("wishes after account %d", guest.ID), fmt.Sprintf("live after account %d", guest.ID)}; !slices.Equal(got, want) {
		t.Errorf("account deletion: hooks %v, want %v", got, want)
	}
}

// pinChangedEntries counts the bell entries profile_pin_changed of a profile and checks that they
// carry nothing (no reference, no detail, no title).
func pinChangedEntries(t *testing.T, s *Service, profileID int64) int {
	t.Helper()
	var n, bare int
	if err := s.db.QueryRow(`SELECT count(*), count(*) FILTER (WHERE live_ref IS NULL AND live_detail IS NULL AND item_id IS NULL
		AND wish_id IS NULL AND dedupe_key GLOB 'pin:*') FROM notifications WHERE profile_id = ? AND kind = 'profile_pin_changed'`, profileID).Scan(&n, &bare); err != nil {
		t.Fatal(err)
	}
	if bare != n {
		t.Errorf("profile %d: %d of %d entries profile_pin_changed carry content", profileID, n-bare, n)
	}
	return n
}

// AK-L-357, AK-L-366 server part (E-28-63 (b), NF-5, SM-57, interpretation Z-21): the primary
// profile replacing (a) or removing (b) the PIN of a profile without an age limit ends the choice of
// that profile in every session of the account (browser, app token, device token), not the
// sign-in: each still resolves, without profile; the profile is chosen again only with the new PIN;
// it has exactly one bell entry without content per change, and the hook ends its live playback.
// Setting a first PIN, the primary profile's own PIN (d) and the PIN of a profile with an age limit
// (e) stay as before.
func TestProfilePinReplaced(t *testing.T) {
	t.Parallel()
	s, clock := newService(t)
	rec := &recordRecorder{}
	rec.install(s)
	ownerSess, _ := owner(t, s)
	ctx := ctxOn(deviceA)
	acc := ownerSess.Account.ID
	adult, err := s.CreateProfile(ctx, ownerSess, model.ProfileInput{Name: new("Gross"), PIN: new("4711")})
	if err != nil {
		t.Fatal(err)
	}
	kid, err := s.CreateProfile(ctx, ownerSess, model.ProfileInput{Name: new("Kind"), MaxRating: new(6), PIN: new("1234")})
	if err != nil {
		t.Fatal(err)
	}
	rec.take()

	// Three sessions of the account with the adult profile chosen: a browser session, an app token
	// and a device token (ADR 0040), each with its own token.
	type signedIn struct {
		session model.Session
		token   string
	}
	resolve := func(in signedIn) (model.Session, error) {
		got, _, err := s.Resolve(context.Background(), in.token)
		return got, err
	}
	chosen := func(pin string) []signedIn {
		t.Helper()
		browser, token, err := s.StartSession(ctx, ownerSess.Account, adult, "ua")
		if err != nil {
			t.Fatal(err)
		}
		out := []signedIn{{browser, token}}
		for _, device := range []string{AppDevicePhone, AppDeviceTV} {
			sess, token, err := s.AppLogin(context.Background(), testEmail, testPassword, "Geraet", device, "", "okhttp/5")
			if err != nil {
				t.Fatal(err)
			}
			if sess, err = s.SelectProfile(ctxOn(sess.DeviceID), sess, adult.ID, pin); err != nil {
				t.Fatalf("%s: select with PIN %s: %v", device, pin, err)
			}
			out = append(out, signedIn{sess, token})
		}
		for _, in := range out {
			if got, err := resolve(in); err != nil || got.Profile.ID != adult.ID {
				t.Fatalf("%s session has profile %d (%v), want %d", in.session.Kind, got.Profile.ID, err, adult.ID)
			}
		}
		return out
	}
	stillSignedInWithoutProfile := func(what string, sessions []signedIn) {
		t.Helper()
		for _, in := range sessions {
			got, err := resolve(in)
			if err != nil {
				t.Errorf("%s: %s session no longer resolves (%v), want it signed in", what, in.session.Kind, err)
				continue
			}
			if got.HasProfile() {
				t.Errorf("%s: %s session still has profile %d", what, in.session.Kind, got.Profile.ID)
			}
		}
	}

	// (a) Replace.
	sessions := chosen("4711")
	if err := s.SetProfilePIN(ctx, ownerSess, adult.ID, "8080"); err != nil {
		t.Fatal(err)
	}
	stillSignedInWithoutProfile("replaced", sessions)
	if n := pinChangedEntries(t, s, adult.ID); n != 1 {
		t.Errorf("replaced: %d bell entries, want 1", n)
	}
	if got, want := rec.take(), []string{fmt.Sprintf("pin replaced %d/%d", acc, adult.ID)}; !slices.Equal(got, want) {
		t.Errorf("replaced: hooks %v, want %v", got, want)
	}
	if _, err := s.SelectProfile(ctxOn(deviceB), sessions[0].session, adult.ID, "4711"); err == nil {
		t.Errorf("the old PIN still chooses the profile")
	}
	if got := resolved(t, s, ownerSess); got.Profile.ID != ownerSess.Profile.ID {
		t.Errorf("the primary profile's own session lost its profile")
	}
	// A choice checked against the old PIN does not land after the replacement (SetSessionProfile).
	old, err := s.read.GetProfile(context.Background(), adult.ID)
	if err != nil {
		t.Fatal(err)
	}
	sessions = chosen("8080")
	clock.advance(time.Second)
	if err := s.SetProfilePIN(ctx, ownerSess, adult.ID, "9090"); err != nil {
		t.Fatal(err)
	}
	if n, err := s.write.SetSessionProfile(context.Background(), appq.SetSessionProfileParams{
		ID: sessions[0].session.ID, ProfileID: sql.NullInt64{Int64: adult.ID, Valid: true}, Now: 1, PinHash: old.PinHash,
	}); err != nil || n != 0 {
		t.Errorf("choice with a replaced PIN: %d rows, %v; want 0", n, err)
	}
	if n := pinChangedEntries(t, s, adult.ID); n != 2 {
		t.Errorf("second replacement: %d bell entries, want 2", n)
	}
	rec.take()

	// (b) Remove.
	sessions = chosen("9090")
	clock.advance(time.Second)
	if err := s.RemoveProfilePIN(ctx, ownerSess, adult.ID); err != nil {
		t.Fatal(err)
	}
	stillSignedInWithoutProfile("removed", sessions)
	if n := pinChangedEntries(t, s, adult.ID); n != 3 {
		t.Errorf("removed: %d bell entries, want 3", n)
	}
	if got, want := rec.take(), []string{fmt.Sprintf("pin replaced %d/%d", acc, adult.ID)}; !slices.Equal(got, want) {
		t.Errorf("removed: hooks %v, want %v", got, want)
	}

	// A first PIN (NF-5) and removing a PIN that is not there change nothing else.
	sessions = chosen("")
	if err := s.RemoveProfilePIN(ctx, ownerSess, adult.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetProfilePIN(ctx, ownerSess, adult.ID, "2468"); err != nil {
		t.Fatal(err)
	}
	for _, in := range sessions {
		if got, err := resolve(in); err != nil || got.Profile.ID != adult.ID {
			t.Errorf("first PIN: %s session lost the profile (%v)", in.session.Kind, err)
		}
	}
	if n := pinChangedEntries(t, s, adult.ID); n != 3 {
		t.Errorf("first PIN: %d bell entries, want still 3", n)
	}

	// (d) The primary profile's own PIN.
	if err := s.SetProfilePIN(ctx, ownerSess, ownerSess.Profile.ID, "1111"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetProfilePIN(ctx, ownerSess, ownerSess.Profile.ID, "2222"); err != nil {
		t.Fatal(err)
	}
	if got := resolved(t, s, ownerSess); got.Profile.ID != ownerSess.Profile.ID || pinChangedEntries(t, s, ownerSess.Profile.ID) != 0 {
		t.Errorf("own PIN: profile %d, entries %d; want unchanged, none", got.Profile.ID, pinChangedEntries(t, s, ownerSess.Profile.ID))
	}

	// (e) A profile with an age limit: as before.
	kidBrowser, kidToken, err := s.StartSession(ctxOn(deviceB), ownerSess.Account, ownerSess.Profile, "ua")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SelectProfile(ctxOn(deviceB), kidBrowser, kid.ID, "1234"); err != nil {
		t.Fatal(err)
	}
	kidSess := signedIn{kidBrowser, kidToken}
	if err := s.SetProfilePIN(ctx, ownerSess, kid.ID, "5678"); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveProfilePIN(ctx, ownerSess, kid.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := resolve(kidSess); got.Profile.ID != kid.ID || pinChangedEntries(t, s, kid.ID) != 0 {
		t.Errorf("profile with an age limit: profile %d, entries %d; want unchanged, none", got.Profile.ID, pinChangedEntries(t, s, kid.ID))
	}
	if got := rec.take(); len(got) != 0 {
		t.Errorf("hooks without a replacement: %v", got)
	}
}

// Security review stage 5, M-1 (probe TestZZSec5PinReplacedAfterRatingTrick, decision of the
// coordinator): the primary profile setting an age limit on an adult profile with a PIN, replacing
// the PIN while the limit holds and lifting it again is not silent. The age limit counts as a
// replacement: the choice of the profile ends in every session and the bell has an entry; the PIN
// replaced afterwards changes nothing more. No PIN, a profile that already has a limit and lifting a
// limit change nothing.
func TestProfilePinGuardAfterAgeLimit(t *testing.T) {
	t.Parallel()
	s, _ := newService(t)
	rec := &recordRecorder{}
	rec.install(s)
	ownerSess, _ := owner(t, s)
	ctx := ctxOn(deviceA)
	acc := ownerSess.Account.ID
	adult, err := s.CreateProfile(ctx, ownerSess, model.ProfileInput{Name: new("Gross"), PIN: new("4711")})
	if err != nil {
		t.Fatal(err)
	}
	open, err := s.CreateProfile(ctx, ownerSess, model.ProfileInput{Name: new("Offen")})
	if err != nil {
		t.Fatal(err)
	}
	kid, err := s.CreateProfile(ctx, ownerSess, model.ProfileInput{Name: new("Kind"), MaxRating: new(12), PIN: new("1234")})
	if err != nil {
		t.Fatal(err)
	}
	chosen := func(p model.Profile) string {
		t.Helper()
		_, token, err := s.StartSession(ctx, ownerSess.Account, p, "ua")
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	hasProfile := func(token string) bool {
		t.Helper()
		got, _, err := s.Resolve(context.Background(), token)
		if err != nil {
			t.Fatalf("session no longer resolves: %v", err)
		}
		return got.HasProfile()
	}
	adultToken, openToken, kidToken := chosen(adult), chosen(open), chosen(kid)
	rec.take()

	if _, err := s.UpdateProfile(ctx, ownerSess, adult.ID, model.ProfileInput{MaxRating: new(16)}); err != nil {
		t.Fatal(err)
	}
	if hasProfile(adultToken) || pinChangedEntries(t, s, adult.ID) != 1 {
		t.Errorf("age limit on an adult with PIN: still chosen %v, entries %d; want ended, 1", hasProfile(adultToken), pinChangedEntries(t, s, adult.ID))
	}
	if got, want := rec.take(), []string{fmt.Sprintf("pin replaced %d/%d", acc, adult.ID)}; !slices.Equal(got, want) {
		t.Errorf("age limit: hooks %v, want %v", got, want)
	}
	// The trick of the probe goes on: replace the PIN under the limit, lift the limit.
	if err := s.SetProfilePIN(ctx, ownerSess, adult.ID, "0000"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateProfile(ctx, ownerSess, adult.ID, model.ProfileInput{MaxRating: new(18)}); err != nil {
		t.Fatal(err)
	}
	if n := pinChangedEntries(t, s, adult.ID); n != 1 {
		t.Errorf("after the trick: %d entries, want 1", n)
	}
	// No PIN, a limit that was already there (12 to 6) and lifting change nothing.
	for _, step := range []struct {
		id     int64
		rating int
	}{{open.ID, 12}, {kid.ID, 6}, {kid.ID, 18}} {
		if _, err := s.UpdateProfile(ctx, ownerSess, step.id, model.ProfileInput{MaxRating: new(step.rating)}); err != nil {
			t.Fatal(err)
		}
	}
	if !hasProfile(openToken) || !hasProfile(kidToken) || pinChangedEntries(t, s, open.ID) != 0 || pinChangedEntries(t, s, kid.ID) != 0 {
		t.Errorf("no PIN or a limit before: sessions %v %v, entries %d %d; want unchanged", hasProfile(openToken), hasProfile(kidToken),
			pinChangedEntries(t, s, open.ID), pinChangedEntries(t, s, kid.ID))
	}
	if got := rec.take(); len(got) != 0 {
		t.Errorf("hooks without a lost guard: %v", got)
	}

	// The administrator sets an age limit on a guest account: every other profile with a PIN loses
	// its guard against the guest's primary profile, so the same happens there.
	guest := addGuestAccount(t, s, "gast@example.ch", 18, true, nil)
	primary, err := s.write.InsertProfile(context.Background(), insertDefaultProfile(guest.ID, 18))
	if err != nil {
		t.Fatal(err)
	}
	guestSess, _, err := s.StartSession(ctx, toAccount(guest, nil), toProfile(primary, nil, toAccount(guest, nil)), "ua")
	if err != nil {
		t.Fatal(err)
	}
	guestSess = resolved(t, s, guestSess)
	guestAdult, err := s.CreateProfile(ctx, guestSess, model.ProfileInput{Name: new("Partner"), PIN: new("4711")})
	if err != nil {
		t.Fatal(err)
	}
	guestOpen, err := s.CreateProfile(ctx, guestSess, model.ProfileInput{Name: new("Ohne")})
	if err != nil {
		t.Fatal(err)
	}
	_, partnerToken, err := s.StartSession(ctx, guestSess.Account, guestAdult, "ua")
	if err != nil {
		t.Fatal(err)
	}
	rec.take()
	if err := s.UpdateAccountAccess(ctx, guest.ID, model.AccountAccessUpdate{MaxRating: new(12)}); err != nil {
		t.Fatal(err)
	}
	if hasProfile(partnerToken) || pinChangedEntries(t, s, guestAdult.ID) != 1 || pinChangedEntries(t, s, guestOpen.ID) != 0 ||
		pinChangedEntries(t, s, primary.ID) != 0 {
		t.Errorf("account age limit: partner still chosen %v, entries %d/%d/%d; want ended, 1/0/0", hasProfile(partnerToken),
			pinChangedEntries(t, s, guestAdult.ID), pinChangedEntries(t, s, guestOpen.ID), pinChangedEntries(t, s, primary.ID))
	}
	if got, want := rec.take(), []string{fmt.Sprintf("pin replaced %d/%d", guest.ID, guestAdult.ID)}; !slices.Equal(got, want) {
		t.Errorf("account age limit: hooks %v, want %v", got, want)
	}
	if err := s.UpdateAccountAccess(ctx, guest.ID, model.AccountAccessUpdate{MaxRating: new(6)}); err != nil {
		t.Fatal(err)
	}
	if n := pinChangedEntries(t, s, guestAdult.ID); n != 1 {
		t.Errorf("a lower limit on a limited account: %d entries, want still 1", n)
	}
}
