package model

import (
	"slices"
	"testing"
)

// AK-L-326: one definition «Profil mit Altersgrenze» = min(profile, account) < 18, for the factory
// setting and new profiles alike.
func TestAgeLimitedOneDefinition(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		profile, account int
		limited          bool
	}{{18, 18, false}, {12, 18, true}, {18, 12, true}, {12, 12, true}, {17, 18, true}, {0, 18, true}} {
		if got := AgeLimited(c.profile, c.account); got != c.limited {
			t.Errorf("AgeLimited(%d, %d) = %v", c.profile, c.account, got)
		}
		if got := LiveTVDefault(c.profile, c.account); got == c.limited {
			t.Errorf("LiveTVDefault(%d, %d) = %v", c.profile, c.account, got)
		}
	}
}

// AK-L-160 (stage 1a): effective only with both switches; the age never enters.
func TestLiveRightsTruthTable(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		account, profile bool
		want             LiveRights
	}{
		{false, false, LiveRights{Reason: LiveReasonAccountNotAllowed}},
		{false, true, LiveRights{Reason: LiveReasonAccountNotAllowed}},
		{true, false, LiveRights{Reason: LiveReasonProfileNotAllowed}},
		{true, true, LiveRights{TV: true}},
	} {
		if got := LiveRightsOf(c.account, c.profile); got != c.want {
			t.Errorf("LiveRightsOf(%v, %v) = %+v", c.account, c.profile, got)
		}
		for _, rating := range []int{0, 6, 12, 18} {
			s := Session{Account: Account{ID: 1, CanLiveTV: c.account, MaxRating: rating},
				Profile: Profile{ID: 2, CanLiveTV: c.profile, MaxRating: rating}}
			if got := s.LiveRights(); got != c.want {
				t.Errorf("session at %d: %+v", rating, got)
			}
		}
	}
	if got := (Session{Account: Account{CanLiveTV: true}}).LiveRights(); got.TV {
		t.Error("right without a profile")
	}
	capped := Profile{CanLiveTV: true, LiveCapped: []string{LiveCappedTV}}
	if capped.LiveTV() || !(Profile{CanLiveTV: true}).LiveTV() || (Profile{LiveCapped: slices.Clip([]string{})}).LiveTV() {
		t.Error("Profile.LiveTV")
	}
}
