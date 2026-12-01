package model

import "slices"

// The right «Live-TV» (concept 28 stage 1a, 07-datenmodell.md 4; ADR 0046 points 3 and 8): a
// switch on the account (the administrator's cap) and one on the profile (the primary profile's);
// effective only when both are on. No age check enters it (LTV-015.01, A-5): the age limit decides
// only the factory setting of a new profile, through the one definition AgeLimited.

// Values of Profile.LiveCapped (contract ProfileLiveCapped): tv since stage 1a, timeshift since stage
// 4, recordings since stage 5.
const (
	LiveCappedTV         = "tv"
	LiveCappedTimeshift  = "timeshift"
	LiveCappedRecordings = "recordings"
)

// Reasons of LiveRights without TV (contract LiveRightsReason).
const (
	LiveReasonAccountNotAllowed = "account_not_allowed"
	LiveReasonProfileNotAllowed = "profile_not_allowed"
)

// AgeLimited is the one definition «Profil mit Altersgrenze» (07 4.4, RD-05): the lower of the
// profile's and the account's ceiling is below 18. The factory setting of the live switches, the
// default of a new profile (DR-01) and owner_age_limited use it.
func AgeLimited(profileMaxRating, accountMaxRating int) bool {
	return min(profileMaxRating, accountMaxRating) < MaxRatingAge
}

// LiveTVDefault is the switch «Live-TV» a new profile starts with (DR-01, E-28-09 (a)): on without
// an age limit, off with one. The account's switch caps it in any case. The switch «Timeshift» of a
// new profile starts with the same function (07 3.11, RD-05, stage 4 interpretation Z-4).
func LiveTVDefault(profileMaxRating, accountMaxRating int) bool {
	return !AgeLimited(profileMaxRating, accountMaxRating)
}

// LiveRightsOf decides the right «Live-TV» from the two switches (07 4.2): effective only when
// the account and the profile have it. Without it the reason names the first switch that is off.
func LiveRightsOf(accountTV, profileTV bool) LiveRights {
	switch {
	case !accountTV:
		return LiveRights{Reason: LiveReasonAccountNotAllowed}
	case !profileTV:
		return LiveRights{Reason: LiveReasonProfileNotAllowed}
	}
	return LiveRights{TV: true}
}

// LiveTimeshiftOf decides the right «Timeshift» (stage 4, 07 4.2, DR-22): effective only with the
// right «Live-TV» and the switch «Timeshift» of the account and of the profile. Each switch is stored
// on its own; the dependency on «Live-TV» counts here, when evaluating.
func LiveTimeshiftOf(accountTV, profileTV, accountTimeshift, profileTimeshift bool) bool {
	return LiveRightsOf(accountTV, profileTV).TV && accountTimeshift && profileTimeshift
}

// LiveRights is the right «Live-TV» and, with it, «Timeshift» and «Aufnahmen» of the active profile;
// without a profile nothing is allowed (reason profile_not_allowed). ProfileRecordings is the page
// LS-14 of the primary profile: it needs no own «Live-TV» (A-12), only an account with a profile
// with an age limit today (Account.HasAgeLimitedProfile, set by package auth).
func (s Session) LiveRights() LiveRights {
	if !s.HasProfile() {
		return LiveRights{Reason: LiveReasonProfileNotAllowed}
	}
	r := LiveRightsOf(s.Account.CanLiveTV, s.Profile.CanLiveTV)
	r.Timeshift = LiveTimeshiftOf(s.Account.CanLiveTV, s.Profile.CanLiveTV, s.Account.CanLiveTimeshift, s.Profile.CanLiveTimeshift)
	r.Recordings = LiveRecordOf(s.Account.CanLiveTV, s.Profile.CanLiveTV, s.Account.CanLiveRecord, s.Profile.CanLiveRecord)
	r.ProfileRecordings = s.IsPrimary() && s.Account.HasAgeLimitedProfile
	return r
}

// LiveTV reports whether the right «Live-TV» of the profile is effective: its switch is on and
// its account does not cap it (LiveCapped, set from the account when the profile was loaded).
func (p Profile) LiveTV() bool {
	return p.CanLiveTV && !slices.Contains(p.LiveCapped, LiveCappedTV)
}
