package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The switch «Timeshift» on account, profile and invitation (concept 28 stage 4; 07 3.11, 4.1, 4.2;
// AK-L-029 hook part, AK-L-160 timeshift part, AK-L-161, AK-L-162; interpretation Z-4).

// AK-L-162: «Timeshift» starts with the same function as «Live-TV»: the owner's account on, a new
// profile on without an age limit and off with one, an invitation off unless it is sent; the rating
// never switches anything afterwards (A-5, RD-05).
func TestLiveTimeshiftFactorySetting(t *testing.T) {
	t.Parallel()
	s, _ := newService(t)
	ownerSess, _ := owner(t, s)
	if !ownerSess.Account.CanLiveTimeshift || !ownerSess.Profile.CanLiveTimeshift || !ownerSess.LiveRights().Timeshift {
		t.Fatalf("owner: account %v, profile %v (an administrator starts with timeshift, Z-4)",
			ownerSess.Account.CanLiveTimeshift, ownerSess.Profile.CanLiveTimeshift)
	}
	adult, err := s.CreateProfile(ctxOn(deviceA), ownerSess, model.ProfileInput{Name: new("Erwachsen")})
	if err != nil || !adult.CanLiveTimeshift {
		t.Fatalf("profile without an age limit = %+v, %v", adult, err)
	}
	kid, err := s.CreateProfile(ctxOn(deviceA), ownerSess, model.ProfileInput{Name: new("Kind"), MaxRating: new(12)})
	if err != nil || kid.CanLiveTimeshift {
		t.Fatalf("profile with an age limit = %+v, %v (DR-01)", kid, err)
	}
	// Sent on creation, the switch is stored as sent, in either direction.
	sent, err := s.CreateProfile(ctxOn(deviceA), ownerSess, model.ProfileInput{Name: new("Ohne"), CanLiveTimeshift: new(false)})
	if err != nil || sent.CanLiveTimeshift || !sent.CanLiveTV {
		t.Fatalf("profile created without timeshift = %+v, %v", sent, err)
	}
	if kid, err = s.UpdateProfile(ctxOn(deviceA), ownerSess, kid.ID, model.ProfileInput{MaxRating: new(18)}); err != nil || kid.CanLiveTimeshift {
		t.Errorf("age limit removed = %+v, %v", kid, err)
	}
	if adult, err = s.UpdateProfile(ctxOn(deviceA), ownerSess, adult.ID, model.ProfileInput{MaxRating: new(6)}); err != nil || !adult.CanLiveTimeshift {
		t.Errorf("age limit set later = %+v, %v", adult, err)
	}
	inv, err := s.CreateInvitation(ctxOn(deviceA), ownerSess.Account, model.InvitationRequest{MaxRating: 18, AllLibraries: true, LiveTV: true})
	if err != nil || inv.LiveTimeshift {
		t.Fatalf("invitation = %+v, %v", inv, err)
	}
	guest, _, err := s.AcceptInvitation(fresh(), model.AcceptInvitation{Token: inv.Token, Email: "gast@example.ch", Password: "guest-password-1", ProfileName: "Gast"}, "ua")
	if err != nil {
		t.Fatal(err)
	}
	if r := guest.LiveRights(); guest.Account.CanLiveTimeshift || !guest.Profile.CanLiveTimeshift || !r.TV || r.Timeshift {
		t.Errorf("guest: account %v, profile %v, rights %+v; want off, on, live TV without timeshift",
			guest.Account.CanLiveTimeshift, guest.Profile.CanLiveTimeshift, r)
	}
	if !slices.Equal(guest.Profile.LiveCapped, []string{model.LiveCappedTimeshift, model.LiveCappedRecordings}) {
		t.Errorf("guest profile liveCapped = %v, want [timeshift recordings]", guest.Profile.LiveCapped)
	}
	inv, err = s.CreateInvitation(ctxOn(deviceA), ownerSess.Account, model.InvitationRequest{MaxRating: 12, AllLibraries: true, LiveTV: true, LiveTimeshift: true})
	if err != nil || !inv.LiveTimeshift {
		t.Fatalf("invitation with timeshift = %+v, %v", inv, err)
	}
	listed, err := s.ListInvitations(context.Background())
	if err != nil || !byIDOf(listed, inv.ID).LiveTimeshift {
		t.Errorf("listed invitation = %+v, %v", byIDOf(listed, inv.ID), err)
	}
	child, _, err := s.AcceptInvitation(fresh(), model.AcceptInvitation{Token: inv.Token, Email: "kind@example.ch", Password: "guest-password-2", ProfileName: "Kind"}, "ua")
	if err != nil {
		t.Fatal(err)
	}
	if !child.Account.CanLiveTimeshift || child.Profile.CanLiveTimeshift || !slices.Equal(child.Profile.LiveCapped, []string{model.LiveCappedRecordings}) {
		t.Errorf("guest at 12: account %v, profile %v, capped %v; want on, off, only recordings (stage 5)",
			child.Account.CanLiveTimeshift, child.Profile.CanLiveTimeshift, child.Profile.LiveCapped)
	}
	// An account with the ceiling 12 makes every new profile one with an age limit (AK-L-326).
	acc12 := addGuestAccount(t, s, "zwoelf@example.ch", 12, true, nil)
	prof, err := s.write.InsertProfile(context.Background(), insertDefaultProfile(acc12.ID, 18))
	if err != nil {
		t.Fatal(err)
	}
	if prof.CanLiveTimeshift != 0 {
		t.Error("profile at 18 of an account at 12 starts with timeshift")
	}
	sess12, _, err := s.StartSession(ctxOn(deviceA), toAccount(acc12, nil), toProfile(prof, nil, toAccount(acc12, nil)), "ua")
	if err != nil {
		t.Fatal(err)
	}
	if p12, err := s.CreateProfile(ctxOn(deviceA), sess12, model.ProfileInput{Name: new("Zweites")}); err != nil || p12.CanLiveTimeshift {
		t.Errorf("new profile of an account at 12 = %+v, %v", p12, err)
	}
	if err := s.UpdateAccountAccess(ctxOn(deviceA), acc12.ID, model.AccountAccessUpdate{LiveTV: new(true), LiveTimeshift: new(true)}); err != nil {
		t.Fatal(err)
	}
	if r := resolved(t, s, sess12).LiveRights(); r.Timeshift {
		t.Errorf("account at 12 got both switches: its primary profile has %+v, want no timeshift until it is given", r)
	}
}

// AK-L-160, timeshift part: every combination of the four stored switches (account and profile,
// «Live-TV» and «Timeshift»), set through the administration and the primary profile and read back
// as every request does. «Timeshift» is effective only with effective «Live-TV» and both of its own
// switches; it never changes «Live-TV»; liveCapped names what the account does not allow.
func TestLiveTimeshiftTruthTable(t *testing.T) {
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
	rows := 0
	for _, accTV := range []bool{false, true} {
		for _, profTV := range []bool{false, true} {
			for _, accTS := range []bool{false, true} {
				for _, profTS := range []bool{false, true} {
					rows++
					name := fmt.Sprintf("account tv %v ts %v, profile tv %v ts %v", accTV, accTS, profTV, profTS)
					if err := s.UpdateAccountAccess(ctxOn(deviceA), guest.Account.ID, model.AccountAccessUpdate{LiveTV: new(accTV), LiveTimeshift: new(accTS)}); err != nil {
						t.Fatal(err)
					}
					guest = resolved(t, s, guest)
					if _, err := s.UpdateProfile(ctxOn(deviceA), guest, guest.Profile.ID, model.ProfileInput{CanLiveTV: new(profTV), CanLiveTimeshift: new(profTS)}); err != nil {
						t.Fatal(err)
					}
					guest = resolved(t, s, guest)
					want := accTV && profTV && accTS && profTS
					got := guest.LiveRights()
					if got.Timeshift != want || got.TV != (accTV && profTV) {
						t.Errorf("%s: %+v, want timeshift %v", name, got, want)
					}
					if model.LiveTimeshiftOf(accTV, profTV, accTS, profTS) != want {
						t.Errorf("%s: LiveTimeshiftOf disagrees", name)
					}
					if guest.Account.CanLiveTimeshift != accTS || guest.Profile.CanLiveTimeshift != profTS {
						t.Errorf("%s: stored account %v, profile %v (each switch on its own)", name, guest.Account.CanLiveTimeshift, guest.Profile.CanLiveTimeshift)
					}
					var capped []string
					if !accTV {
						capped = append(capped, model.LiveCappedTV)
					}
					if !accTS {
						capped = append(capped, model.LiveCappedTimeshift)
					}
					// The guest account never gets «Aufnahmen» here (stage 5).
					capped = append(capped, model.LiveCappedRecordings)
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
	// Without a profile nothing is allowed.
	if r := (model.Session{Account: model.Account{CanLiveTV: true, CanLiveTimeshift: true}}).LiveRights(); r.TV || r.Timeshift {
		t.Errorf("rights without a profile = %+v", r)
	}
}

// AK-L-161 and the hook part of AK-L-029: the primary profile may store «Timeshift» beyond the cap
// (no effect, liveCapped); another profile changes nothing; taking only «Timeshift» away fires the
// hook of WithLiveTimeshiftRevoked once, after the commit, and not the one of «Live-TV»; taking
// «Live-TV» away with it fires only the hook of «Live-TV»; giving fires nothing. An administrator
// account takes the switch alone.
func TestLiveTimeshiftCapAndRevocation(t *testing.T) {
	t.Parallel()
	s, _ := newService(t)
	rec := &liveRecorder{}
	rec.install(s)
	ownerSess, _ := owner(t, s)
	inv, err := s.CreateInvitation(ctxOn(deviceA), ownerSess.Account, model.InvitationRequest{MaxRating: 18, AllLibraries: true, LiveTV: true})
	if err != nil {
		t.Fatal(err)
	}
	guest, _, err := s.AcceptInvitation(fresh(), model.AcceptInvitation{Token: inv.Token, Email: "gast@example.ch", Password: "guest-password-1", ProfileName: "Gast"}, "ua")
	if err != nil {
		t.Fatal(err)
	}
	kid, err := s.CreateProfile(ctxOn(deviceA), guest, model.ProfileInput{Name: new("Kind"), MaxRating: new(6), CanLiveTV: new(true), CanLiveTimeshift: new(true)})
	if err != nil || !kid.CanLiveTimeshift || !slices.Equal(kid.LiveCapped, []string{model.LiveCappedTimeshift, model.LiveCappedRecordings}) {
		t.Fatalf("profile above the cap = %+v, %v; want stored and capped", kid, err)
	}
	kidSess, err := s.SelectProfile(ctxOn(deviceA), guest, kid.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if r := kidSess.LiveRights(); !r.TV || r.Timeshift {
		t.Errorf("profile above the cap = %+v, want live TV without timeshift", r)
	}
	if _, err := s.UpdateProfile(ctxOn(deviceA), kidSess, kid.ID, model.ProfileInput{CanLiveTimeshift: new(false)}); !errors.Is(err, model.ErrPrimaryProfileRequired) {
		t.Errorf("profile changes its own switch: %v", err)
	}
	if err := s.UpdateAccountAccess(ctxOn(deviceA), guest.Account.ID, model.AccountAccessUpdate{LiveTimeshift: new(true)}); err != nil {
		t.Fatal(err)
	}
	if kidSess = resolved(t, s, kidSess); !kidSess.LiveRights().Timeshift {
		t.Error("the profile's switch does not apply once the account has it")
	}
	// Unchanged, a rating change and giving fire nothing.
	if _, err := s.UpdateProfile(ctxOn(deviceA), guest, kid.ID, model.ProfileInput{CanLiveTimeshift: new(true), MaxRating: new(12)}); err != nil {
		t.Fatal(err)
	}
	if got, gotTS := rec.revocations(), rec.timeshiftRevocations(); len(got) != 0 || len(gotTS) != 0 {
		t.Fatalf("revocations while giving: %v %v", got, gotTS)
	}
	// Only «Timeshift» of the profile, then only the one of the account.
	if _, err := s.UpdateProfile(ctxOn(deviceA), guest, kid.ID, model.ProfileInput{CanLiveTimeshift: new(false)}); err != nil {
		t.Fatal(err)
	}
	if kidSess = resolved(t, s, kidSess); kidSess.LiveRights().Timeshift || !kidSess.LiveRights().TV {
		t.Errorf("taking the profile's timeshift away = %+v, want live TV only", kidSess.LiveRights())
	}
	if err := s.UpdateAccountAccess(ctxOn(deviceA), guest.Account.ID, model.AccountAccessUpdate{LiveTimeshift: new(false)}); err != nil {
		t.Fatal(err)
	}
	wantTS := [][2]int64{{guest.Account.ID, kid.ID}, {guest.Account.ID, 0}}
	if got := rec.timeshiftRevocations(); !slices.Equal(got, wantTS) {
		t.Errorf("timeshift revocations = %v, want %v", got, wantTS)
	}
	if got := rec.revocations(); len(got) != 0 {
		t.Errorf("live TV revocations for a timeshift change = %v", got)
	}
	// «Live-TV» and «Timeshift» off in one change: only the hook of «Live-TV» (it ends the playback
	// and every buffer with it).
	if err := s.UpdateAccountAccess(ctxOn(deviceA), guest.Account.ID, model.AccountAccessUpdate{LiveTimeshift: new(true)}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateAccountAccess(ctxOn(deviceA), guest.Account.ID, model.AccountAccessUpdate{LiveTV: new(false), LiveTimeshift: new(false)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateProfile(ctxOn(deviceA), guest, guest.Profile.ID, model.ProfileInput{CanLiveTV: new(false), CanLiveTimeshift: new(false)}); err != nil {
		t.Fatal(err)
	}
	if got, want := rec.revocations(), [][2]int64{{guest.Account.ID, 0}, {guest.Account.ID, guest.Profile.ID}}; !slices.Equal(got, want) {
		t.Errorf("live TV revocations = %v, want %v", got, want)
	}
	if got := rec.timeshiftRevocations(); !slices.Equal(got, wantTS) {
		t.Errorf("timeshift revocations after taking both = %v, want still %v", got, wantTS)
	}
	// An administrator account takes «Timeshift» alone (no access limits) and loses it the same way.
	if err := s.UpdateAccountAccess(ctxOn(deviceA), ownerSess.Account.ID, model.AccountAccessUpdate{LiveTimeshift: new(false)}); err != nil {
		t.Fatal(err)
	}
	if r := resolved(t, s, ownerSess).LiveRights(); !r.TV || r.Timeshift {
		t.Errorf("owner after taking timeshift away = %+v", r)
	}
	if err := s.UpdateAccountAccess(ctxOn(deviceA), ownerSess.Account.ID, model.AccountAccessUpdate{LiveTimeshift: new(true), MaxRating: new(12)}); !errors.Is(err, model.ErrAdminLimitsFixed) {
		t.Errorf("administrator with a limit: %v", err)
	}
	if got := rec.timeshiftRevocations(); len(got) != 3 || got[2] != [2]int64{ownerSess.Account.ID, 0} {
		t.Errorf("timeshift revocations = %v", got)
	}
	admins, err := s.read.ListAccountsAdmin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range admins {
		if a.CanLiveTimeshift != 0 {
			t.Errorf("account %d still has timeshift in the administration list", a.ID)
		}
	}
}

// A change of the switch «Timeshift» leaves a WARN line with the ids and the new value (SM-41); an
// unchanged switch leaves none.
func TestLiveTimeshiftSwitchIsLogged(t *testing.T) {
	t.Parallel()
	s, _ := newService(t)
	var buf syncBuffer
	s.log = slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	ownerSess, _ := owner(t, s)
	acc := addGuestAccount(t, s, "protokoll@example.ch", 18, true, nil)
	for range 2 {
		if err := s.UpdateAccountAccess(ctxOn(deviceA), acc.ID, model.AccountAccessUpdate{LiveTimeshift: new(true)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.UpdateProfile(ctxOn(deviceA), ownerSess, ownerSess.Profile.ID, model.ProfileInput{CanLiveTimeshift: new(false)}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if n := strings.Count(out, `"msg":"account live timeshift right changed"`); n != 1 {
		t.Errorf("%d lines of the account switch, want 1:\n%s", n, out)
	}
	if !strings.Contains(out, `"msg":"profile live timeshift right changed"`) || !strings.Contains(out, `"can_live_timeshift":false`) {
		t.Errorf("no line of the profile switch:\n%s", out)
	}
	if strings.Contains(out, "live tv right changed") {
		t.Errorf("a line of «Live-TV» for a timeshift change:\n%s", out)
	}
}
