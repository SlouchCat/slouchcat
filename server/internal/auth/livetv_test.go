package auth

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// acceptGuest creates an invitation with req and accepts it; it returns the guest's session on its
// primary profile.
func acceptGuest(t *testing.T, s *Service, owner model.Account, email string, req model.InvitationRequest) (model.Invitation, model.Session) {
	t.Helper()
	inv, err := s.CreateInvitation(ctxOn(deviceA), owner, req)
	if err != nil {
		t.Fatal(err)
	}
	sess, _, err := s.AcceptInvitation(fresh(), model.AcceptInvitation{Token: inv.Token, Email: email, Password: "guest-password-1", ProfileName: "G"}, "ua")
	if err != nil {
		t.Fatal(err)
	}
	return inv, sess
}

// Concept 31 section 14 (K31-F-60): the defaults of the TV right. The owner's account and profile
// are on; a guest account is off unless its invitation says otherwise; a profile is on without an
// age limit and off with one.
func TestLiveTVDefaults(t *testing.T) {
	t.Parallel()
	s, _ := newService(t)
	ownerSess, _ := owner(t, s)
	if !ownerSess.Account.LiveTV || !ownerSess.Profile.LiveTV {
		t.Errorf("owner account %v, profile %v; want both on", ownerSess.Account.LiveTV, ownerSess.Profile.LiveTV)
	}

	inv, guest := acceptGuest(t, s, ownerSess.Account, "plain@example.ch", model.InvitationRequest{MaxRating: 18, AllLibraries: true})
	if inv.LiveTV {
		t.Error("invitation without liveTv carries the right; want off")
	}
	if guest.Account.LiveTV || !guest.Profile.LiveTV {
		t.Errorf("guest account %v, primary profile aged 18 %v; want off and on", guest.Account.LiveTV, guest.Profile.LiveTV)
	}

	inv, guest = acceptGuest(t, s, ownerSess.Account, "tv@example.ch", model.InvitationRequest{MaxRating: 12, AllLibraries: true, LiveTV: boolPtr(true)})
	if !inv.LiveTV {
		t.Error("invitation with liveTv true does not carry the right")
	}
	if !guest.Account.LiveTV || guest.Profile.LiveTV {
		t.Errorf("guest account %v, primary profile aged 12 %v; want on and off", guest.Account.LiveTV, guest.Profile.LiveTV)
	}
	list, err := s.ListInvitations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := byIDOf(list, inv.ID); !got.LiveTV {
		t.Errorf("listed invitation = %+v; want liveTv on", got)
	}

	for _, tc := range []struct {
		rating int
		want   bool
	}{{18, true}, {16, false}, {6, false}} {
		p, err := s.CreateProfile(context.Background(), ownerSess, model.ProfileInput{Name: str("P" + string(rune('A'+tc.rating))), MaxRating: num(tc.rating)})
		if err != nil {
			t.Fatal(err)
		}
		if p.LiveTV != tc.want {
			t.Errorf("new profile aged %d: liveTv %v, want %v", tc.rating, p.LiveTV, tc.want)
		}
	}
}

// K31-F-60: the primary profile may switch TV on for a child profile (no age rule, unlike the
// request right of ADR 0045), the switch never follows the rating, and it needs the account's right.
func TestLiveTVProfileSwitch(t *testing.T) {
	t.Parallel()
	s, _ := newService(t)
	ownerSess, _ := owner(t, s)
	ctx := context.Background()

	child, err := s.CreateProfile(ctx, ownerSess, model.ProfileInput{Name: str("Kind"), MaxRating: num(6), LiveTV: boolPtr(true)})
	if err != nil || !child.LiveTV {
		t.Fatalf("child created with liveTv = %+v, %v; want on", child, err)
	}
	// The rating crosses 18 and back: the switch stays where the primary profile put it.
	for _, rating := range []int{18, 12} {
		p, err := s.UpdateProfile(ctx, ownerSess, child.ID, model.ProfileInput{MaxRating: num(rating)})
		if err != nil || !p.LiveTV {
			t.Fatalf("rating %d: liveTv = %v, %v; want it kept on", rating, p.LiveTV, err)
		}
	}
	p, err := s.UpdateProfile(ctx, ownerSess, child.ID, model.ProfileInput{LiveTV: boolPtr(false)})
	if err != nil || p.LiveTV {
		t.Fatalf("switched off = %v, %v", p.LiveTV, err)
	}
	if p, err = s.UpdateProfile(ctx, ownerSess, child.ID, model.ProfileInput{MaxRating: num(18)}); err != nil || p.LiveTV {
		t.Fatalf("lifted to 18: liveTv = %v, %v; want it kept off (no trigger)", p.LiveTV, err)
	}

	// An account without the right: its profiles cannot switch TV on, switching off still works.
	_, guest := acceptGuest(t, s, ownerSess.Account, "kein-tv@example.ch", model.InvitationRequest{MaxRating: 18, AllLibraries: true})
	_, err = s.CreateProfile(ctx, guest, model.ProfileInput{Name: str("Neu"), LiveTV: boolPtr(true)})
	if !slices.Contains(validationCodes(err), "liveTv:account_not_allowed") {
		t.Errorf("create with liveTv on an account without the right = %v; want liveTv account_not_allowed", err)
	}
	_, err = s.UpdateProfile(ctx, guest, guest.Profile.ID, model.ProfileInput{LiveTV: boolPtr(true)})
	if !slices.Contains(validationCodes(err), "liveTv:account_not_allowed") {
		t.Errorf("update with liveTv on an account without the right = %v; want liveTv account_not_allowed", err)
	}
	if p, err := s.UpdateProfile(ctx, guest, guest.Profile.ID, model.ProfileInput{LiveTV: boolPtr(false)}); err != nil || p.LiveTV {
		t.Errorf("switching off without the right = %v, %v", p.LiveTV, err)
	}

	// With the account's right the guest's primary profile may switch it on again.
	if err := s.UpdateAccountAccess(ctx, guest.Account.ID, model.AccountAccessUpdate{LiveTV: boolPtr(true)}); err != nil {
		t.Fatal(err)
	}
	if p, err := s.UpdateProfile(ctx, guest, guest.Profile.ID, model.ProfileInput{LiveTV: boolPtr(true)}); err != nil || !p.LiveTV {
		t.Errorf("switching on with the right = %v, %v", p.LiveTV, err)
	}
}

// K31-F-60: the account's right is set by an administrator for guests and administrators alike;
// it knows no age rule, and an administrator still takes no access limit.
func TestLiveTVAccountRight(t *testing.T) {
	t.Parallel()
	s, _ := newService(t)
	ownerSess, _ := owner(t, s)
	ctx := context.Background()

	if err := s.UpdateAccountAccess(ctx, ownerSess.Account.ID, model.AccountAccessUpdate{LiveTV: boolPtr(false)}); err != nil {
		t.Fatalf("administrator with liveTv only = %v", err)
	}
	if acc := roleOf(t, s, ownerSess.Account.ID); acc.LiveTv != 0 {
		t.Errorf("administrator live_tv = %d after switching off", acc.LiveTv)
	}
	if err := s.UpdateAccountAccess(ctx, ownerSess.Account.ID, model.AccountAccessUpdate{LiveTV: boolPtr(true), MaxRating: num(12)}); !errors.Is(err, model.ErrAdminLimitsFixed) {
		t.Errorf("administrator with liveTv and a rating = %v, want ErrAdminLimitsFixed", err)
	}
	if err := s.UpdateAccountAccess(ctx, ownerSess.Account.ID, model.AccountAccessUpdate{}); !errors.Is(err, model.ErrAdminLimitsFixed) {
		t.Errorf("administrator without a field = %v, want ErrAdminLimitsFixed", err)
	}

	guest := addGuestAccount(t, s, "kind@example.ch", 6, true, nil)
	if err := s.UpdateAccountAccess(ctx, guest.ID, model.AccountAccessUpdate{LiveTV: boolPtr(true)}); err != nil {
		t.Fatalf("guest aged 6 with liveTv = %v; want no age rule", err)
	}
	if acc := roleOf(t, s, guest.ID); acc.LiveTv != 1 || acc.MaxRating != 6 {
		t.Errorf("guest = live_tv %d, rating %d; want 1 and 6", acc.LiveTv, acc.MaxRating)
	}
	// A rating change without liveTv leaves the right alone.
	if err := s.UpdateAccountAccess(ctx, guest.ID, model.AccountAccessUpdate{MaxRating: num(18)}); err != nil {
		t.Fatal(err)
	}
	if acc := roleOf(t, s, guest.ID); acc.LiveTv != 1 {
		t.Errorf("guest live_tv = %d after a rating change; want 1", acc.LiveTv)
	}
}
