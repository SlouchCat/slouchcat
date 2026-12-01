package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/appq"
)

// Profile management (K-2, M2 design section 3). Only the account's primary profile manages
// profiles; the checks here are the authority, the API maps model.ErrPrimaryProfileRequired to 403.

// MaxProfiles is the number of profiles one account may have.
const MaxProfiles = 10

// Accents are the accent colour tokens of the design system (packages/design-tokens
// tokens/color.json); the API schema Accent lists the same names.
var Accents = []string{"ember", "coral", "amber", "lime", "teal", "sky", "violet", "rose"}

// RatingSystem returns the rating system of the server's rating country (concept 22 section
// 4.11): profiles, accounts and invitations pick their ceiling from its steps. DE without the
// setting.
func (s *Service) RatingSystem(ctx context.Context) (model.RatingSystem, error) {
	v, err := s.read.GetSetting(ctx, model.SettingRatingCountry)
	if errors.Is(err, sql.ErrNoRows) {
		return model.RatingSystemOf(model.DefaultRatingCountry), nil
	}
	if err != nil {
		return model.RatingSystem{}, fmt.Errorf("read rating country: %w", err)
	}
	return model.RatingSystemOf(v), nil
}

func requirePrimary(session model.Session) error {
	if !session.IsPrimary() {
		return model.ErrPrimaryProfileRequired
	}
	return nil
}

// ListAccountLibraries returns the libraries the account may see, ordered by name: all of them for
// an account with all libraries, otherwise its own. It needs no profile.
func (s *Service) ListAccountLibraries(ctx context.Context, account model.Account) ([]model.LibraryRef, error) {
	rows, err := s.read.ListLibraries(ctx)
	if err != nil {
		return nil, fmt.Errorf("list libraries: %w", err)
	}
	out := make([]model.LibraryRef, 0, len(rows))
	for _, l := range rows {
		if account.AllLibraries || slices.Contains(account.LibraryIDs, l.ID) {
			ref := model.LibraryRef{ID: l.ID, Name: l.Name, Kind: l.Kind}
			if l.DefaultRating.Valid {
				r := int(l.DefaultRating.Int64)
				ref.DefaultRating = &r
			}
			out = append(out, ref)
		}
	}
	slices.SortStableFunc(out, func(a, b model.LibraryRef) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out, nil
}

// ListMyProfiles returns the profiles of the account for the picker, primary profile first. It
// works without an active profile.
func (s *Service) ListMyProfiles(ctx context.Context, accountID int64) ([]model.Profile, error) {
	return s.profilesOf(ctx, s.read, accountID)
}

// ListProfiles returns the profiles of the account with their settings; the primary profile must
// be active.
func (s *Service) ListProfiles(ctx context.Context, session model.Session) ([]model.Profile, error) {
	if err := requirePrimary(session); err != nil {
		return nil, err
	}
	return s.profilesOf(ctx, s.read, session.Account.ID)
}

func (s *Service) profilesOf(ctx context.Context, q *appq.Queries, accountID int64) ([]model.Profile, error) {
	rows, err := q.ListProfilesByAccount(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("list profiles: %w", err)
	}
	libs, err := q.ListProfileLibrariesByAccount(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("list profile libraries: %w", err)
	}
	acc, err := q.GetAccount(ctx, accountID)
	if err != nil {
		return nil, notFoundOr(err, "get account")
	}
	account := toAccount(acc, nil)
	byProfile := map[int64][]int64{}
	for _, l := range libs {
		byProfile[l.ProfileID] = append(byProfile[l.ProfileID], l.LibraryID)
	}
	out := make([]model.Profile, 0, len(rows))
	for _, r := range rows {
		out = append(out, toProfile(r, byProfile[r.ID], account))
	}
	return out, nil
}

// CreateProfile adds a profile to the account. Errors: model.ErrPrimaryProfileRequired and a
// *model.ValidationError (name, maxRating above_account_limit, language, accent, libraryIds
// unknown_library, pin, name too_many_profiles).
func (s *Service) CreateProfile(ctx context.Context, session model.Session, in model.ProfileInput) (model.Profile, error) {
	if err := requirePrimary(session); err != nil {
		return model.Profile{}, err
	}
	acc := session.Account
	p := appq.InsertProfileParams{AccountID: acc.ID, MaxRating: int64(min(18, acc.MaxRating)), Language: session.Profile.Language, AllLibraries: 1}
	rs, err := s.RatingSystem(ctx)
	if err != nil {
		return model.Profile{}, err
	}
	verr := applyInput(acc, rs, &p.Name, &p.MaxRating, &p.Language, &p.Accent, &p.AllLibraries, in)
	libs, verr, err := s.libraryChoice(ctx, acc, p.AllLibraries == 1, in.LibraryIDs, verr)
	if err != nil {
		return model.Profile{}, err
	}
	if in.Name == nil {
		verr = verr.Add("name", "required")
	}
	if in.PIN != nil && !ValidPIN(*in.PIN) {
		verr = verr.Add("pin", "invalid_pin")
	}
	if in.Limits != nil {
		verr = validateLimits(*in.Limits, true, verr)
		p.MaxBitrateKbps, p.MaxHeight, p.MaxStreams, p.WatchLimitMinutes = limitColumns(*in.Limits)
	}
	if p.AllLibraries == 0 && len(libs) == 0 && !hasField(verr, "libraryIds") {
		verr = verr.Add("libraryIds", "required")
	}
	// The switch «Live-TV» starts from the one definition of a profile with an age limit (07 4.4,
	// DR-01): off with one, on without; the primary profile may set it either way, also beyond the
	// account's switch, where it has no effect until the account gets it (07 4.2, liveCapped). The
	// switches «Timeshift» and «Aufnahmen» start from the same function (07 3.11, RD-05).
	p.CanLiveTv = boolInt(model.LiveTVDefault(int(p.MaxRating), acc.MaxRating))
	if in.CanLiveTV != nil {
		p.CanLiveTv = boolInt(*in.CanLiveTV)
	}
	p.CanLiveTimeshift = boolInt(model.LiveTVDefault(int(p.MaxRating), acc.MaxRating))
	if in.CanLiveTimeshift != nil {
		p.CanLiveTimeshift = boolInt(*in.CanLiveTimeshift)
	}
	p.CanLiveRecord = boolInt(model.LiveTVDefault(int(p.MaxRating), acc.MaxRating))
	if in.CanLiveRecord != nil {
		p.CanLiveRecord = boolInt(*in.CanLiveRecord)
	}
	// Preferences that are not sent start from the profile's language (F-12).
	prefs := initialPrefs(p.Language)
	verr = applyPrefs(&prefs, in, verr)
	p.AudioLanguages, p.SubtitleMode, p.SubtitleLanguages = prefColumns(prefs)
	if verr != nil {
		return model.Profile{}, verr
	}
	var salt sql.NullString
	if in.PIN != nil {
		hash, err := s.hashPIN(ctx, *in.PIN)
		if err != nil {
			return model.Profile{}, err
		}
		p.PinHash = sql.NullString{String: hash, Valid: true}
		if salt, err = newPinSalt(); err != nil {
			return model.Profile{}, err
		}
	}
	p.Now = s.now().UnixMilli()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.Profile{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := s.write.WithTx(tx)
	// The limit is checked inside the write transaction, so two concurrent creations cannot both
	// take the last slot.
	n, err := q.CountProfilesByAccount(ctx, acc.ID)
	if err != nil {
		return model.Profile{}, fmt.Errorf("count profiles: %w", err)
	}
	if n >= MaxProfiles {
		return model.Profile{}, (&model.ValidationError{}).Add("name", "too_many_profiles")
	}
	row, err := q.InsertProfile(ctx, p)
	if err != nil {
		return model.Profile{}, fmt.Errorf("insert profile: %w", err)
	}
	if in.CanRequest != nil {
		if row.CanRequest, err = s.setProfileCanRequest(ctx, q, acc.ID, row.ID, p.MaxRating, *in.CanRequest, p.Now); err != nil {
			return model.Profile{}, err
		}
	}
	if salt.Valid {
		if err := q.SetProfilePinSalt(ctx, appq.SetProfilePinSaltParams{ID: row.ID, PinSalt: salt}); err != nil {
			return model.Profile{}, fmt.Errorf("set pin salt: %w", err)
		}
	}
	for _, id := range libs {
		if err := q.InsertProfileLibrary(ctx, appq.InsertProfileLibraryParams{ProfileID: row.ID, LibraryID: id}); err != nil {
			return model.Profile{}, fmt.Errorf("insert profile library: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return model.Profile{}, fmt.Errorf("commit: %w", err)
	}
	return toProfile(row, libs, acc), nil
}

// UpdateProfile changes the sent fields of a profile of the account (model.ErrNotFound for any
// other); errors as for CreateProfile.
func (s *Service) UpdateProfile(ctx context.Context, session model.Session, id int64, in model.ProfileInput) (model.Profile, error) {
	if err := requirePrimary(session); err != nil {
		return model.Profile{}, err
	}
	row, err := s.read.GetProfileOfAccount(ctx, appq.GetProfileOfAccountParams{ID: id, AccountID: session.Account.ID})
	if err != nil {
		return model.Profile{}, notFoundOr(err, "get profile")
	}
	current, err := s.profileModel(ctx, s.read, row, session.Account)
	if err != nil {
		return model.Profile{}, err
	}
	acc := session.Account
	p := appq.UpdateProfileParams{
		ID: row.ID, Name: row.Name, MaxRating: row.MaxRating, Language: row.Language, MetadataLanguage: row.MetadataLanguage,
		Accent: row.Accent, AllLibraries: row.AllLibraries,
		MaxBitrateKbps: row.MaxBitrateKbps, MaxHeight: row.MaxHeight, MaxStreams: row.MaxStreams, WatchLimitMinutes: row.WatchLimitMinutes,
	}
	rs, err := s.RatingSystem(ctx)
	if err != nil {
		return model.Profile{}, err
	}
	verr := applyInput(acc, rs, &p.Name, &p.MaxRating, &p.Language, &p.Accent, &p.AllLibraries, in)
	prefs := prefsOf(row)
	verr = applyPrefs(&prefs, in, verr)
	p.AudioLanguages, p.SubtitleMode, p.SubtitleLanguages = prefColumns(prefs)
	if in.MetadataLanguage != nil {
		// "" reads the metadata in the interface language again; any other value must be one the
		// server offers (the union of the effective lists, ADR 0018).
		switch v := *in.MetadataLanguage; v {
		case "":
			p.MetadataLanguage = sql.NullString{}
		default:
			avail, err := s.AvailableMetadataLanguages(ctx)
			if err != nil {
				return model.Profile{}, err
			}
			if !slices.Contains(avail, v) {
				verr = verr.Add("metadataLanguage", "invalid_value")
			} else {
				p.MetadataLanguage = sql.NullString{String: v, Valid: true}
			}
		}
	}
	if in.Limits != nil {
		verr = validateLimits(*in.Limits, true, verr)
		p.MaxBitrateKbps, p.MaxHeight, p.MaxStreams, p.WatchLimitMinutes = limitColumns(*in.Limits)
	}
	// A profile with all libraries keeps no rows; library ids that are sent are checked against
	// the libraries and the account's rights, otherwise a restricted profile keeps its rights.
	libs := current.LibraryIDs
	if p.AllLibraries == 1 || in.LibraryIDs != nil {
		if libs, verr, err = s.libraryChoice(ctx, acc, p.AllLibraries == 1, in.LibraryIDs, verr); err != nil {
			return model.Profile{}, err
		}
	}
	if p.AllLibraries == 0 && len(libs) == 0 && !hasField(verr, "libraryIds") {
		verr = verr.Add("libraryIds", "required")
	}
	if verr != nil {
		return model.Profile{}, verr
	}
	p.Now = s.now().UnixMilli()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.Profile{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := s.write.WithTx(tx)
	if err := q.UpdateProfile(ctx, p); err != nil {
		return model.Profile{}, fmt.Errorf("update profile: %w", err)
	}
	// An age limit on a profile with a PIN ends what the PIN guarded, like a replaced PIN (M-1).
	guardLost := row.ID != session.Profile.ID && pinGuardLost(row, row.MaxRating, int64(acc.MaxRating), p.MaxRating, int64(acc.MaxRating))
	if guardLost {
		if err := pinGuardEnds(ctx, q, row.ID, p.Now); err != nil {
			return model.Profile{}, err
		}
	}
	// A rating that crosses 18 sets the right itself (the trigger of migration 00086, ADR 0045), and
	// a canRequest sent with it is the client's old value: the rating wins, nothing is refused.
	if crossed := (row.MaxRating >= model.MaxRatingAge) != (p.MaxRating >= model.MaxRatingAge); crossed {
		row.CanRequest = boolInt(p.MaxRating >= model.MaxRatingAge)
	} else if in.CanRequest != nil {
		if row.CanRequest, err = s.setProfileCanRequest(ctx, q, acc.ID, row.ID, p.MaxRating, *in.CanRequest, p.Now); err != nil {
			return model.Profile{}, err
		}
	}
	// The switches «Live-TV», «Timeshift» and «Aufnahmen» are the primary profile's alone; the rating
	// never changes them (A-5, RD-05).
	liveBefore := liveSwitches{tv: row.CanLiveTv, timeshift: row.CanLiveTimeshift, record: row.CanLiveRecord}
	if in.CanLiveTV != nil && boolInt(*in.CanLiveTV) != row.CanLiveTv {
		row.CanLiveTv = boolInt(*in.CanLiveTV)
		if err := q.SetProfileCanLiveTv(ctx, appq.SetProfileCanLiveTvParams{CanLiveTv: row.CanLiveTv, Now: p.Now, ID: row.ID}); err != nil {
			return model.Profile{}, fmt.Errorf("set live right: %w", err)
		}
	}
	if in.CanLiveTimeshift != nil && boolInt(*in.CanLiveTimeshift) != row.CanLiveTimeshift {
		row.CanLiveTimeshift = boolInt(*in.CanLiveTimeshift)
		if err := q.SetProfileCanLiveTimeshift(ctx, appq.SetProfileCanLiveTimeshiftParams{CanLiveTimeshift: row.CanLiveTimeshift, Now: p.Now, ID: row.ID}); err != nil {
			return model.Profile{}, fmt.Errorf("set live timeshift right: %w", err)
		}
	}
	if in.CanLiveRecord != nil && boolInt(*in.CanLiveRecord) != row.CanLiveRecord {
		row.CanLiveRecord = boolInt(*in.CanLiveRecord)
		if err := q.SetProfileCanLiveRecord(ctx, appq.SetProfileCanLiveRecordParams{CanLiveRecord: row.CanLiveRecord, Now: p.Now, ID: row.ID}); err != nil {
			return model.Profile{}, fmt.Errorf("set live record right: %w", err)
		}
	}
	if err := q.DeleteProfileLibraries(ctx, row.ID); err != nil {
		return model.Profile{}, fmt.Errorf("replace profile libraries: %w", err)
	}
	for _, lib := range libs {
		if err := q.InsertProfileLibrary(ctx, appq.InsertProfileLibraryParams{ProfileID: row.ID, LibraryID: lib}); err != nil {
			return model.Profile{}, fmt.Errorf("insert profile library: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return model.Profile{}, fmt.Errorf("commit: %w", err)
	}
	row.Name, row.MaxRating, row.Language, row.Accent, row.AllLibraries = p.Name, p.MaxRating, p.Language, p.Accent, p.AllLibraries
	row.MetadataLanguage = p.MetadataLanguage
	row.MaxBitrateKbps, row.MaxHeight, row.MaxStreams, row.WatchLimitMinutes = p.MaxBitrateKbps, p.MaxHeight, p.MaxStreams, p.WatchLimitMinutes
	row.AudioLanguages, row.SubtitleMode, row.SubtitleLanguages = p.AudioLanguages, p.SubtitleMode, p.SubtitleLanguages
	if guardLost {
		s.pinGuardEnded(ctx, acc.ID, []int64{row.ID}, "age limit set")
	}
	s.liveSwitchesChanged(ctx, acc.ID, row.ID, liveBefore,
		liveSwitches{tv: row.CanLiveTv, timeshift: row.CanLiveTimeshift, record: row.CanLiveRecord})
	return toProfile(row, libs, acc), nil
}

// setProfileCanRequest writes the request right of a profile with the rating maxRating inside the
// transaction. A profile with an age limit, or of an account with one, never gets it (question 36,
// ADR 0045: *model.ValidationError canRequest age_restricted), nor one whose account does not have
// it (the cap, concept 25, users and profiles 9: account_not_allowed); taking it away always works.
func (s *Service) setProfileCanRequest(ctx context.Context, q *appq.Queries, accountID, profileID, maxRating int64, on bool, now int64) (int64, error) {
	if on {
		acc, err := q.GetAccount(ctx, accountID)
		if err != nil {
			return 0, notFoundOr(err, "get account")
		}
		switch {
		case maxRating < model.MaxRatingAge || acc.MaxRating < model.MaxRatingAge:
			return 0, (&model.ValidationError{}).Add("canRequest", model.WishReasonAgeRestricted)
		case acc.CanRequest != 1:
			return 0, (&model.ValidationError{}).Add("canRequest", "account_not_allowed")
		}
	}
	if err := q.SetProfileCanRequest(ctx, appq.SetProfileCanRequestParams{CanRequest: boolInt(on), Now: now, ID: profileID}); err != nil {
		return 0, fmt.Errorf("set request right: %w", err)
	}
	return boolInt(on), nil
}

// applyInput validates the scalar fields of in and writes the accepted values through the
// pointers.
//
// A ceiling is a step of the rating country rs, the profile's stored value or the account's
// ceiling (section 4.11, «Prüfung»: a profile keeps its «ab 12» after a change of the country).
func applyInput(acc model.Account, rs model.RatingSystem, name *string, maxRating *int64, language *string,
	accent *sql.NullString, allLibraries *int64, in model.ProfileInput,
) *model.ValidationError {
	var verr *model.ValidationError
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		switch {
		case n == "":
			verr = verr.Add("name", "required")
		case utf8.RuneCountInString(n) > maxProfileName:
			verr = verr.Add("name", "too_long")
		default:
			*name = n
		}
	}
	if in.MaxRating != nil {
		switch {
		case !rs.Allows(*in.MaxRating, int(*maxRating), acc.MaxRating):
			verr = verr.Add("maxRating", "invalid_value")
		case *in.MaxRating > acc.MaxRating:
			verr = verr.Add("maxRating", "above_account_limit")
		default:
			*maxRating = int64(*in.MaxRating)
		}
	}
	if in.Language != nil {
		if !model.IsUILanguage(*in.Language) {
			verr = verr.Add("language", "invalid_value")
		} else {
			*language = *in.Language
		}
	}
	if in.Accent != nil {
		if !slices.Contains(Accents, *in.Accent) {
			verr = verr.Add("accent", "invalid_value")
		} else {
			*accent = sql.NullString{String: *in.Accent, Valid: true}
		}
	}
	if in.AllLibraries != nil {
		*allLibraries = 0
		if *in.AllLibraries {
			*allLibraries = 1
		}
	}
	return verr
}

// Bounds of the W-8 and K-5 limits (contract schemas BitrateKbps, OutputHeight, StreamCount,
// WatchMinutes and the CHECK constraints of migration 00011).
const (
	minBitrateKbps    = 200
	maxBitrateKbps    = 200_000
	maxStreamCount    = 16
	maxWatchLimitMins = 1440
)

var outputHeights = []int{360, 480, 720, 1080, 2160}

// validateLimits checks limits (zero = no limit); withWatch is false for the caps of a guest
// account, which ignore the watch-time limit. Field names are "limits.<field>".
func validateLimits(l model.PlaybackLimits, withWatch bool, verr *model.ValidationError) *model.ValidationError {
	switch {
	case l.MaxBitrateKbps < 0, l.MaxBitrateKbps > 0 && l.MaxBitrateKbps < minBitrateKbps:
		verr = verr.Add("limits.maxBitrateKbps", "too_small")
	case l.MaxBitrateKbps > maxBitrateKbps:
		verr = verr.Add("limits.maxBitrateKbps", "too_large")
	}
	if l.MaxHeight != 0 && !slices.Contains(outputHeights, l.MaxHeight) {
		verr = verr.Add("limits.maxHeight", "invalid_value")
	}
	switch {
	case l.MaxStreams < 0:
		verr = verr.Add("limits.maxStreams", "too_small")
	case l.MaxStreams > maxStreamCount:
		verr = verr.Add("limits.maxStreams", "too_large")
	}
	if withWatch {
		switch {
		case l.WatchLimitMinutes < 0:
			verr = verr.Add("limits.watchLimitMinutes", "too_small")
		case l.WatchLimitMinutes > maxWatchLimitMins:
			verr = verr.Add("limits.watchLimitMinutes", "too_large")
		}
	}
	return verr
}

// limitColumns maps limits to nullable columns (zero = NULL = no limit).
func limitColumns(l model.PlaybackLimits) (bitrate, height, streams, watch sql.NullInt64) {
	col := func(v int) sql.NullInt64 { return sql.NullInt64{Int64: int64(v), Valid: v > 0} }
	return col(l.MaxBitrateKbps), col(l.MaxHeight), col(l.MaxStreams), col(l.WatchLimitMinutes)
}

// hasField reports whether verr already has an error for field.
func hasField(verr *model.ValidationError, field string) bool {
	if verr == nil {
		return false
	}
	return slices.ContainsFunc(verr.Fields, func(f model.FieldError) bool { return f.Field == field })
}

// libraryChoice validates the library rights of a profile: every id must exist and, for a
// restricted (guest) account, lie within the account's libraries. A profile with all libraries
// keeps no rows.
func (s *Service) libraryChoice(ctx context.Context, acc model.Account, all bool, ids *[]int64, verr *model.ValidationError) ([]int64, *model.ValidationError, error) {
	if all || ids == nil {
		return []int64{}, verr, nil
	}
	libs, err := s.read.ListLibraries(ctx)
	if err != nil {
		return nil, verr, fmt.Errorf("list libraries: %w", err)
	}
	known := map[int64]bool{}
	for _, l := range libs {
		known[l.ID] = true
	}
	out := make([]int64, 0, len(*ids))
	for _, id := range *ids {
		if !known[id] || (!acc.AllLibraries && !slices.Contains(acc.LibraryIDs, id)) {
			return nil, verr.Add("libraryIds", "unknown_library"), nil
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out, verr, nil
}

// SetProfilePIN sets or replaces the PIN of a profile of the account and clears its lock counters.
// Every new PIN gets a new pin_salt, so offline verifiers of the old PIN stop working (AN-19).
// Replacing the PIN of another profile without an age limit is no longer silent (stage 5, E-28-63
// (b), NF-5; storePIN); setting a first PIN changes nothing else.
func (s *Service) SetProfilePIN(ctx context.Context, session model.Session, id int64, pin string) error {
	if err := requirePrimary(session); err != nil {
		return err
	}
	row, err := s.read.GetProfileOfAccount(ctx, appq.GetProfileOfAccountParams{ID: id, AccountID: session.Account.ID})
	if err != nil {
		return notFoundOr(err, "get profile")
	}
	if !ValidPIN(pin) {
		return (&model.ValidationError{}).Add("pin", "invalid_pin")
	}
	hash, err := s.hashPIN(ctx, pin)
	if err != nil {
		return err
	}
	salt, err := newPinSalt()
	if err != nil {
		return err
	}
	return s.storePIN(ctx, session, row.ID, sql.NullString{String: hash, Valid: true}, salt)
}

// RemoveProfilePIN removes the PIN of a profile of the account together with its salt (the
// separate offline PIN stays); a profile without PIN is fine. Removing the PIN of another profile
// without an age limit is no longer silent (storePIN).
func (s *Service) RemoveProfilePIN(ctx context.Context, session model.Session, id int64) error {
	if err := requirePrimary(session); err != nil {
		return err
	}
	row, err := s.read.GetProfileOfAccount(ctx, appq.GetProfileOfAccountParams{ID: id, AccountID: session.Account.ID})
	if err != nil {
		return notFoundOr(err, "get profile")
	}
	return s.storePIN(ctx, session, row.ID, sql.NullString{}, sql.NullString{})
}

// storePIN writes the PIN hash and the salt of the normal PIN (both NULL to remove) and resets the
// lock counters of the profile.
//
// The primary profile (session) replacing or removing the existing PIN of another profile without
// an age limit (07 4.4) ends the choice of that profile, not the sign-in (stage 5, E-28-63 (b), NF-5,
// SM-57, 07 10.6): in the same transaction every session of the account that has it chosen falls
// back to the profile picker (browser session, app token and device token stay valid, the next
// scoped request is 403 profile_required), and the profile gets the bell entry profile_pin_changed;
// after the commit the hook of WithProfilePinReplaced ends its live playback. A first PIN, a change
// of the primary profile's own PIN and the PIN of a profile with an age limit stay as before.
func (s *Service) storePIN(ctx context.Context, session model.Session, profileID int64, hash, salt sql.NullString) error {
	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := s.write.WithTx(tx)
	// Read in the transaction, under the PIN lock: whether there was a PIN is what this change
	// replaces, not what a request before it saw.
	row, err := q.GetProfileOfAccount(ctx, appq.GetProfileOfAccountParams{ID: profileID, AccountID: session.Account.ID})
	if err != nil {
		return notFoundOr(err, "get profile")
	}
	now := s.now().UnixMilli()
	replaced := row.PinHash.Valid && row.IsDefault == 0 && row.ID != session.Profile.ID &&
		!model.AgeLimited(int(row.MaxRating), session.Account.MaxRating)
	if err := q.SetProfilePin(ctx, appq.SetProfilePinParams{ID: profileID, PinHash: hash, Now: now}); err != nil {
		return fmt.Errorf("set pin: %w", err)
	}
	if err := q.SetProfilePinSalt(ctx, appq.SetProfilePinSaltParams{ID: profileID, PinSalt: salt}); err != nil {
		return fmt.Errorf("set pin salt: %w", err)
	}
	if err := q.DeletePinAttemptsByProfile(ctx, profileID); err != nil {
		return fmt.Errorf("reset pin attempts: %w", err)
	}
	if replaced {
		if err := pinGuardEnds(ctx, q, profileID, now); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	if replaced {
		s.pinGuardEnded(ctx, session.Account.ID, []int64{profileID}, "pin replaced")
	}
	return nil
}

// pinGuardEnds ends what the PIN of a profile without an age limit guarded, inside the transaction
// of the change (E-28-63 (b), NF-5, SM-57): every session of the account that has the profile chosen
// falls back to the profile picker (the sign-in stays), and the profile gets the bell entry
// profile_pin_changed. pinGuardEnded runs after the commit.
func pinGuardEnds(ctx context.Context, q *appq.Queries, profileID, now int64) error {
	if _, err := q.ClearSessionsProfile(ctx, nullInt(profileID)); err != nil {
		return fmt.Errorf("detach sessions: %w", err)
	}
	if err := q.InsertProfilePinChanged(ctx, appq.InsertProfilePinChangedParams{ProfileID: profileID, Now: now}); err != nil {
		return fmt.Errorf("pin changed notification: %w", err)
	}
	return nil
}

// pinGuardEnded logs the end of the PIN guard of profiles after the commit and runs the hook of
// WithProfilePinReplaced for each (it ends their live playback, interpretation Z-21).
func (s *Service) pinGuardEnded(ctx context.Context, accountID int64, profileIDs []int64, why string) {
	for _, id := range profileIDs {
		// Warn and not Info: the project keeps no audit table, these lines are the trace (SM-41).
		s.log.WarnContext(ctx, "profile pin guard ended", "account_id", accountID, "profile_id", id, "reason", why)
		if s.profilePinReplaced != nil {
			s.profilePinReplaced(ctx, accountID, id)
		}
	}
}

// pinGuardLost reports whether a change of the rating takes the protection of a profile's PIN
// against the primary profile away (security review stage 5, M-1, decision of the coordinator): a
// profile with a PIN that is not the primary profile had no age limit before and has one after (07
// 4.4). With an age limit the primary profile could replace the PIN silently and lift the limit
// again, so the lowering counts as a replacement (E-28-63 (b), NF-5).
func pinGuardLost(p appq.Profile, ratingBefore, accountBefore, ratingAfter, accountAfter int64) bool {
	return p.PinHash.Valid && p.IsDefault == 0 &&
		!model.AgeLimited(int(ratingBefore), int(accountBefore)) && model.AgeLimited(int(ratingAfter), int(accountAfter))
}

// DeleteProfile deletes a profile of the account with its progress. The primary profile returns
// model.ErrPrimaryProfile. end runs after the checks and before the delete (the API ends the
// profile's playback there), so a refused delete leaves running streams alone; sessions that had
// the profile active fall back to the picker.
func (s *Service) DeleteProfile(ctx context.Context, session model.Session, id int64, end func(ctx context.Context, profileID int64) error) error {
	if err := requirePrimary(session); err != nil {
		return err
	}
	row, err := s.read.GetProfileOfAccount(ctx, appq.GetProfileOfAccountParams{ID: id, AccountID: session.Account.ID})
	if err != nil {
		return notFoundOr(err, "get profile")
	}
	if row.IsDefault == 1 {
		return model.ErrPrimaryProfile
	}
	// Live TV first, outside every transaction (RD-01 step 1): new starts are blocked and the live
	// sessions end before anything is deleted.
	if s.profileDeletePrepare != nil {
		release, err := s.profileDeletePrepare(ctx, session.Account.ID, row.ID)
		if err != nil {
			return err
		}
		if release != nil {
			defer release()
		}
	}
	// Order matters: first the sessions drop the profile (own committed statement: their next
	// request is a session without profile), then the profile's streams end, then it is deleted.
	if _, err := s.write.ClearSessionsProfile(ctx, nullInt(row.ID)); err != nil {
		return fmt.Errorf("detach sessions: %w", err)
	}
	if end != nil {
		if err := end(ctx, row.ID); err != nil {
			return err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// First wishes, then live (RD-13, 07 10.6).
	if s.profileDeleting != nil {
		if err := s.profileDeleting(ctx, session.Account.ID, row.ID, tx); err != nil {
			return err
		}
	}
	var liveAfter func(context.Context)
	if s.liveProfileDeleting != nil {
		if liveAfter, err = s.liveProfileDeleting(ctx, session.Account.ID, row.ID, tx); err != nil {
			return err
		}
	}
	if err := s.write.WithTx(tx).DeleteProfile(ctx, row.ID); err != nil {
		return fmt.Errorf("delete profile: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	if liveAfter != nil {
		liveAfter(ctx)
	}
	// The activity log keeps nothing of the profile (concept 11); see DeleteAccount.
	if end != nil { // a stream opened by a request that was already past its checks
		if err := end(ctx, row.ID); err != nil {
			return err
		}
	}
	s.log.InfoContext(ctx, "profile deleted", "account_id", session.Account.ID, "profile_id", row.ID)
	return nil
}
