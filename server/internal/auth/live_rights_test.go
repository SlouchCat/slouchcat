package auth

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/appq"
)

// The switch «Live-TV» on account, profile and invitation (concept 28 stage 1a; 07 3.11, 4.2, 4.4;
// AK-L-160, AK-L-161, AK-L-162, AK-L-326).

// liveRecorder collects the calls of the live hooks.
type liveRecorder struct {
	mu       sync.Mutex
	revoked  [][2]int64
	shifted  [][2]int64 // the hook of WithLiveTimeshiftRevoked (stage 4)
	prepared []string
	released []string
	fail     error
}

func (r *liveRecorder) install(s *Service) {
	s.WithLiveRightRevoked(func(_ context.Context, accountID, profileID int64) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.revoked = append(r.revoked, [2]int64{accountID, profileID})
	})
	s.WithLiveTimeshiftRevoked(func(_ context.Context, accountID, profileID int64) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.shifted = append(r.shifted, [2]int64{accountID, profileID})
	})
	prep := func(what string) (func(), error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.prepared = append(r.prepared, what)
		if r.fail != nil {
			return nil, r.fail
		}
		return func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.released = append(r.released, what)
		}, nil
	}
	s.WithProfileDeletePrepare(func(_ context.Context, _, profileID int64) (func(), error) {
		return prep("profile")
	})
	s.WithAccountDeletePrepare(func(_ context.Context, _ int64) (func(), error) {
		return prep("account")
	})
}

func (r *liveRecorder) revocations() [][2]int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.revoked)
}

func (r *liveRecorder) timeshiftRevocations() [][2]int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.shifted)
}

// resolved reloads a session the way every request does.
func resolved(t *testing.T, s *Service, session model.Session) model.Session {
	t.Helper()
	got, _, err := s.Resolve(context.Background(), mustToken(t, s, session))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// AK-L-162, AK-L-326: the factory setting of new accounts and profiles comes from the one
// definition «Profil mit Altersgrenze» = min(profile, account) < 18; the rating never switches
// anything afterwards (A-5).
func TestLiveTVFactorySetting(t *testing.T) {
	t.Parallel()
	s, _ := newService(t)
	ownerSess, _ := owner(t, s)
	if !ownerSess.Account.CanLiveTV || !ownerSess.Profile.CanLiveTV || !ownerSess.LiveRights().TV {
		t.Fatalf("owner: account %v, profile %v (an administrator starts with live TV, E-28-09 (i))",
			ownerSess.Account.CanLiveTV, ownerSess.Profile.CanLiveTV)
	}
	adult, err := s.CreateProfile(ctxOn(deviceA), ownerSess, model.ProfileInput{Name: new("Erwachsen")})
	if err != nil || !adult.CanLiveTV {
		t.Fatalf("profile without an age limit = %+v, %v", adult, err)
	}
	kid, err := s.CreateProfile(ctxOn(deviceA), ownerSess, model.ProfileInput{Name: new("Kind"), MaxRating: new(12)})
	if err != nil || kid.CanLiveTV {
		t.Fatalf("profile with an age limit = %+v, %v (DR-01)", kid, err)
	}
	// The rating never moves the switch, in either direction (A-5, RD-05).
	if kid, err = s.UpdateProfile(ctxOn(deviceA), ownerSess, kid.ID, model.ProfileInput{MaxRating: new(18)}); err != nil || kid.CanLiveTV {
		t.Errorf("age limit removed = %+v, %v", kid, err)
	}
	if adult, err = s.UpdateProfile(ctxOn(deviceA), ownerSess, adult.ID, model.ProfileInput{MaxRating: new(6)}); err != nil || !adult.CanLiveTV {
		t.Errorf("age limit set later = %+v, %v", adult, err)
	}
	// An invitation carries the switch off unless it is sent; the guest's first profile follows the
	// one definition with the guest account's ceiling.
	inv, err := s.CreateInvitation(ctxOn(deviceA), ownerSess.Account, model.InvitationRequest{MaxRating: 18, AllLibraries: true})
	if err != nil || inv.LiveTV {
		t.Fatalf("invitation = %+v, %v", inv, err)
	}
	guest, _, err := s.AcceptInvitation(fresh(), model.AcceptInvitation{Token: inv.Token, Email: "gast@example.ch", Password: "guest-password-1", ProfileName: "Gast"}, "ua")
	if err != nil {
		t.Fatal(err)
	}
	if guest.Account.CanLiveTV || !guest.Profile.CanLiveTV || guest.LiveRights().TV {
		t.Errorf("guest: account %v, profile %v, effective %v; want off, on, off (E-28-09 (a))",
			guest.Account.CanLiveTV, guest.Profile.CanLiveTV, guest.LiveRights().TV)
	}
	if !slices.Equal(guest.Profile.LiveCapped, []string{model.LiveCappedTV, model.LiveCappedTimeshift, model.LiveCappedRecordings}) {
		t.Errorf("guest profile liveCapped = %v", guest.Profile.LiveCapped)
	}
	inv, err = s.CreateInvitation(ctxOn(deviceA), ownerSess.Account, model.InvitationRequest{MaxRating: 12, AllLibraries: true, LiveTV: true})
	if err != nil || !inv.LiveTV {
		t.Fatalf("invitation with live TV = %+v, %v", inv, err)
	}
	listed, err := s.ListInvitations(context.Background())
	if err != nil || !byIDOf(listed, inv.ID).LiveTV {
		t.Errorf("listed invitation = %+v, %v", byIDOf(listed, inv.ID), err)
	}
	child, _, err := s.AcceptInvitation(fresh(), model.AcceptInvitation{Token: inv.Token, Email: "kind@example.ch", Password: "guest-password-2", ProfileName: "Kind"}, "ua")
	if err != nil {
		t.Fatal(err)
	}
	if !child.Account.CanLiveTV || child.Profile.CanLiveTV {
		t.Errorf("guest at 12: account %v, profile %v; want on, off", child.Account.CanLiveTV, child.Profile.CanLiveTV)
	}
	// AK-L-326: an account with the ceiling 12 makes every new profile one with an age limit.
	acc12 := addGuestAccount(t, s, "zwoelf@example.ch", 12, true, nil)
	prof, err := s.write.InsertProfile(context.Background(), insertDefaultProfile(acc12.ID, 18))
	if err == nil && prof.CanLiveTv != 0 {
		t.Errorf("profile at 18 of an account at 12 starts with live TV")
	}
	if err != nil {
		t.Fatal(err)
	}
	sess12, _, err := s.StartSession(ctxOn(deviceA), toAccount(acc12, nil), toProfile(prof, nil, toAccount(acc12, nil)), "ua")
	if err != nil {
		t.Fatal(err)
	}
	p12, err := s.CreateProfile(ctxOn(deviceA), sess12, model.ProfileInput{Name: new("Zweites")})
	if err != nil || p12.CanLiveTV {
		t.Errorf("new profile of an account at 12 = %+v, %v", p12, err)
	}
	if err := s.UpdateAccountAccess(ctxOn(deviceA), acc12.ID, model.AccountAccessUpdate{LiveTV: new(true)}); err != nil {
		t.Fatal(err)
	}
	sess12 = resolved(t, s, sess12)
	if sess12.LiveRights().TV {
		t.Error("account at 12 got live TV: its primary profile must stay without it until it is given")
	}
}

// AK-L-160: effective only with both switches (truth table); the administrator sets the cap, the
// primary profile the profiles' switches; the reason names the switch that is off.
func TestLiveTVTruthTable(t *testing.T) {
	t.Parallel()
	s, _ := newService(t)
	ownerSess, _ := owner(t, s)
	inv, err := s.CreateInvitation(ctxOn(deviceA), ownerSess.Account, model.InvitationRequest{MaxRating: 18, AllLibraries: true})
	if err != nil {
		t.Fatal(err)
	}
	guest, _, err := s.AcceptInvitation(fresh(), model.AcceptInvitation{Token: inv.Token, Email: "gast@example.ch", Password: "guest-password-1", ProfileName: "Gast"}, "ua")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		account, profile bool
		want             model.LiveRights
	}{
		{false, false, model.LiveRights{Reason: model.LiveReasonAccountNotAllowed}},
		{false, true, model.LiveRights{Reason: model.LiveReasonAccountNotAllowed}},
		{true, false, model.LiveRights{Reason: model.LiveReasonProfileNotAllowed}},
		{true, true, model.LiveRights{TV: true}},
	} {
		if err := s.UpdateAccountAccess(ctxOn(deviceA), guest.Account.ID, model.AccountAccessUpdate{LiveTV: new(c.account)}); err != nil {
			t.Fatal(err)
		}
		guest = resolved(t, s, guest)
		if _, err := s.UpdateProfile(ctxOn(deviceA), guest, guest.Profile.ID, model.ProfileInput{CanLiveTV: new(c.profile)}); err != nil {
			t.Fatal(err)
		}
		guest = resolved(t, s, guest)
		if got := guest.LiveRights(); got != c.want {
			t.Errorf("account %v, profile %v: %+v, want %+v", c.account, c.profile, got, c.want)
		}
		if got := guest.Profile.LiveTV(); got != c.want.TV {
			t.Errorf("account %v, profile %v: Profile.LiveTV %v", c.account, c.profile, got)
		}
	}
}

// AK-L-161 and check list (5): the primary profile may store the switch beyond the cap, but it has
// no effect (liveCapped); a profile that is not the primary one changes nothing; taking either
// switch away fires the event «Recht entzogen» once, after the commit.
func TestLiveTVCapAndRevocation(t *testing.T) {
	t.Parallel()
	s, _ := newService(t)
	rec := &liveRecorder{}
	rec.install(s)
	ownerSess, _ := owner(t, s)
	inv, err := s.CreateInvitation(ctxOn(deviceA), ownerSess.Account, model.InvitationRequest{MaxRating: 18, AllLibraries: true})
	if err != nil {
		t.Fatal(err)
	}
	guest, _, err := s.AcceptInvitation(fresh(), model.AcceptInvitation{Token: inv.Token, Email: "gast@example.ch", Password: "guest-password-1", ProfileName: "Gast"}, "ua")
	if err != nil {
		t.Fatal(err)
	}
	kid, err := s.CreateProfile(ctxOn(deviceA), guest, model.ProfileInput{Name: new("Kind"), MaxRating: new(6), CanLiveTV: new(true)})
	if err != nil || !kid.CanLiveTV || !slices.Equal(kid.LiveCapped, []string{model.LiveCappedTV, model.LiveCappedTimeshift, model.LiveCappedRecordings}) || kid.LiveTV() {
		t.Fatalf("profile above the cap = %+v, %v; want stored, capped, not effective", kid, err)
	}
	// A profile that is not the primary one cannot change its own rights (08 3.10: 403 as today).
	kidSess, err := s.SelectProfile(ctxOn(deviceA), guest, kid.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateProfile(ctxOn(deviceA), kidSess, kid.ID, model.ProfileInput{CanLiveTV: new(false)}); !errors.Is(err, model.ErrPrimaryProfileRequired) {
		t.Errorf("profile changes its own switch: %v", err)
	}
	if err := s.UpdateAccountAccess(ctxOn(deviceA), guest.Account.ID, model.AccountAccessUpdate{LiveTV: new(true)}); err != nil {
		t.Fatal(err)
	}
	if kidSess = resolved(t, s, kidSess); !kidSess.LiveRights().TV {
		t.Error("the profile's switch does not apply once the account has it")
	}
	if len(rec.revocations()) != 0 {
		t.Fatalf("revocations while giving: %v", rec.revocations())
	}
	// Unchanged, a rating change and giving fire nothing; taking away fires once.
	if _, err := s.UpdateProfile(ctxOn(deviceA), guest, kid.ID, model.ProfileInput{CanLiveTV: new(true), MaxRating: new(12)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateProfile(ctxOn(deviceA), guest, kid.ID, model.ProfileInput{CanLiveTV: new(false)}); err != nil {
		t.Fatal(err)
	}
	if kidSess = resolved(t, s, kidSess); kidSess.LiveRights().TV {
		t.Error("taking the profile's switch away does not apply at once")
	}
	if err := s.UpdateAccountAccess(ctxOn(deviceA), guest.Account.ID, model.AccountAccessUpdate{LiveTV: new(true)}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateAccountAccess(ctxOn(deviceA), guest.Account.ID, model.AccountAccessUpdate{LiveTV: new(false)}); err != nil {
		t.Fatal(err)
	}
	want := [][2]int64{{guest.Account.ID, kid.ID}, {guest.Account.ID, 0}}
	if got := rec.revocations(); !slices.Equal(got, want) {
		t.Errorf("revocations = %v, want %v", got, want)
	}
	// An administrator account takes the switch alone (no access limits), and loses it the same way.
	if err := s.UpdateAccountAccess(ctxOn(deviceA), ownerSess.Account.ID, model.AccountAccessUpdate{LiveTV: new(false)}); err != nil {
		t.Fatal(err)
	}
	if got := resolved(t, s, ownerSess).LiveRights(); got.TV || got.Reason != model.LiveReasonAccountNotAllowed {
		t.Errorf("owner after taking live TV away = %+v", got)
	}
	if err := s.UpdateAccountAccess(ctxOn(deviceA), ownerSess.Account.ID, model.AccountAccessUpdate{LiveTV: new(true), MaxRating: new(12)}); !errors.Is(err, model.ErrAdminLimitsFixed) {
		t.Errorf("administrator with a limit: %v", err)
	}
	if got := rec.revocations(); len(got) != 3 || got[2] != [2]int64{ownerSess.Account.ID, 0} {
		t.Errorf("revocations = %v", got)
	}
	admins, err := s.read.ListAccountsAdmin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range admins {
		if a.CanLiveTv != 0 {
			t.Errorf("account %d still has live TV in the administration list", a.ID)
		}
	}
}

// RD-01 step 1: the live hook runs before a deletion and outside its transaction; its error stops
// the deletion, its release runs either way.
func TestLiveDeletePrepare(t *testing.T) {
	t.Parallel()
	s, _ := newService(t)
	rec := &liveRecorder{}
	rec.install(s)
	ownerSess, _ := owner(t, s)
	kid, err := s.CreateProfile(ctxOn(deviceA), ownerSess, model.ProfileInput{Name: new("Kind"), MaxRating: new(6)})
	if err != nil {
		t.Fatal(err)
	}
	rec.fail = errors.New("live sessions did not end")
	if err := s.DeleteProfile(ctxOn(deviceA), ownerSess, kid.ID, nil); !errors.Is(err, rec.fail) {
		t.Fatalf("deletion with a failing live hook: %v", err)
	}
	if _, err := s.read.GetProfile(context.Background(), kid.ID); err != nil {
		t.Errorf("profile gone after a failed live hook: %v", err)
	}
	rec.fail = nil
	if err := s.DeleteProfile(ctxOn(deviceA), ownerSess, kid.ID, nil); err != nil {
		t.Fatal(err)
	}
	inv, err := s.CreateInvitation(ctxOn(deviceA), ownerSess.Account, model.InvitationRequest{MaxRating: 18, AllLibraries: true})
	if err != nil {
		t.Fatal(err)
	}
	guest, _, err := s.AcceptInvitation(fresh(), model.AcceptInvitation{Token: inv.Token, Email: "gast@example.ch", Password: "guest-password-1", ProfileName: "Gast"}, "ua")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAccount(ctxOn(deviceA), guest.Account.ID, nil); err != nil {
		t.Fatal(err)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if want := []string{"profile", "profile", "account"}; !slices.Equal(rec.prepared, want) {
		t.Errorf("prepared = %v, want %v", rec.prepared, want)
	}
	if want := []string{"profile", "account"}; !slices.Equal(rec.released, want) {
		t.Errorf("released = %v, want %v", rec.released, want)
	}
}

// insertDefaultProfile is the primary profile of a test account with the ceiling 12; the switches
// «Live-TV» and «Timeshift» come from the one definition as in the service.
func insertDefaultProfile(accountID int64, maxRating int64) appq.InsertProfileParams {
	audio, mode, subs := prefColumns(initialPrefs("de"))
	return appq.InsertProfileParams{AccountID: accountID, Name: "Haupt", MaxRating: maxRating, Language: "de", AllLibraries: 1, IsDefault: 1,
		AudioLanguages: audio, SubtitleMode: mode, SubtitleLanguages: subs, Now: 1,
		CanLiveTv: boolInt(model.LiveTVDefault(int(maxRating), 12)), CanLiveTimeshift: boolInt(model.LiveTVDefault(int(maxRating), 12))}
}

// A change of the switch «Live-TV» of an account or a profile leaves a WARN line with the ids and
// the new value (SM-41, review of stage 1a, S7: the project keeps no audit table); an unchanged
// switch leaves none.
func TestLiveTVSwitchIsLogged(t *testing.T) {
	t.Parallel()
	s, _ := newService(t)
	var buf syncBuffer
	s.log = slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	ownerSess, _ := owner(t, s)
	acc := addGuestAccount(t, s, "protokoll@example.ch", 18, true, nil)
	if err := s.UpdateAccountAccess(ctxOn(deviceA), acc.ID, model.AccountAccessUpdate{LiveTV: new(true)}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateAccountAccess(ctxOn(deviceA), acc.ID, model.AccountAccessUpdate{LiveTV: new(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateProfile(ctxOn(deviceA), ownerSess, ownerSess.Profile.ID, model.ProfileInput{CanLiveTV: new(false)}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if n := strings.Count(out, `"msg":"account live tv right changed"`); n != 1 {
		t.Errorf("%d lines of the account switch, want 1:\n%s", n, out)
	}
	if !strings.Contains(out, `"msg":"profile live tv right changed"`) || !strings.Contains(out, `"can_live_tv":false`) {
		t.Errorf("no line of the profile switch:\n%s", out)
	}
}

// syncBuffer is a bytes.Buffer for a log handler that hooks may write from other goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}
