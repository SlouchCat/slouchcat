package recording

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/metadata"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// The correction by hand (concept 32 section 10.5, K32-T-44) and the images of a recording (10.4,
// K32-T-43). The correction holds for this one recording; the search and the choice filter by the
// age limit of the profile like the search of the titles outside the library: a profile with a limit
// gets no hit above it and sets none above it. Every operation checks in the order of section 9.6:
// the TV right and the place (scopeOf), the visibility (404), then the right to change (403).

const (
	// correctPerMin is how many searches of the correction an account may start per minute (K32-S-14;
	// the rate of the search of the wishes).
	correctPerMin = 30
	// correctMinRunes and correctMaxRunes bound the query of the search (K32-S-14).
	correctMinRunes = 2
	correctMaxRunes = 100
	// correctHits is how many hits the search returns at most; correctDetails how many of them it
	// reads in detail for a profile with an age limit (their minimum age).
	correctHits    = 20
	correctDetails = 20
	// noLimit is the age limit of a profile that sees everything.
	noLimit = 18
)

// ageLimit is the age limit of the profile: the lower of the profile's and the account's ceiling,
// as the view visible_recordings has it.
func ageLimit(session model.Session) int {
	return min(session.Profile.MaxRating, session.Account.MaxRating)
}

// admits reports whether a minimum age is within limit; unknown counts as 18 (section 9.3).
func admits(age *int, limit int) bool {
	if limit >= noLimit {
		return true
	}
	return age != nil && *age <= limit
}

// editable returns the row of a recording the profile may correct: model.ErrNotFound for everything
// it may not see, model.ErrRecordingNotYours when it neither ordered it nor is the primary profile.
func (s *Service) editable(ctx context.Context, r *http.Request, session model.Session, publicID string) (recordingq.Recording, error) {
	sc, err := s.scopeOf(ctx, r, session)
	if err != nil {
		return recordingq.Recording{}, err
	}
	row, err := s.visible(ctx, sc, publicID)
	if err != nil {
		return recordingq.Recording{}, err
	}
	if !canEdit(session, row) {
		return recordingq.Recording{}, model.ErrRecordingNotYours
	}
	return row, nil
}

// SearchMatch answers searchLiveRecordingMatch: films, series or both whose title matches the
// query, optionally of a year (one either side), within the age limit of the profile. It asks the
// metadata services and changes nothing.
//
// Errors: model.ErrNotFound, model.ErrRecordingNotYours (editable); a *model.ValidationError for a
// query too short or too long, a medium or a year that is none; model.ErrTooManyAttempts beyond the
// rate of the account; model.ErrProviderNotConfigured, model.ErrTMDBKeyInvalid and
// model.ErrTMDBUnreachable as the metadata services answered.
func (s *Service) SearchMatch(ctx context.Context, r *http.Request, session model.Session, publicID string, in model.RecordingMatchQuery) ([]model.RecordingMatchHit, error) {
	if _, err := s.editable(ctx, r, session, publicID); err != nil {
		return nil, err
	}
	query := strings.Join(strings.Fields(in.Query), " ")
	verr := &model.ValidationError{}
	switch n := utf8.RuneCountInString(query); {
	case n < correctMinRunes:
		_ = verr.Add("query", "too_short")
	case n > correctMaxRunes:
		_ = verr.Add("query", "too_long")
	}
	if in.Media != "" && in.Media != metadata.MediaMovie && in.Media != metadata.MediaShow {
		_ = verr.Add("media", "invalid_value")
	}
	if in.Year != 0 && (in.Year < 1800 || in.Year > 9999) {
		_ = verr.Add("year", "invalid_value")
	}
	if len(verr.Fields) > 0 {
		return nil, verr
	}
	if s.titles == nil {
		return nil, model.ErrProviderNotConfigured
	}
	if err := s.correct.Allow(strconv.FormatInt(session.Account.ID, 10), s.now()); err != nil {
		return nil, err // model.ErrTooManyAttempts: every search may ask TMDB
	}
	hits, err := s.titles.SearchRecordingTitles(ctx, in.Media, query)
	if err != nil {
		return nil, err
	}
	limit := ageLimit(session)
	out := []model.RecordingMatchHit{}
	details := 0
	for _, h := range hits {
		if len(out) == correctHits {
			break
		}
		if in.Year != 0 && (h.Year == 0 || h.Year < in.Year-1 || h.Year > in.Year+1) {
			continue
		}
		hit := model.RecordingMatchHit{Media: h.Media, TMDBID: h.TMDBID, Title: h.Title, OriginalTitle: h.OriginalTitle, Year: h.Year}
		if limit < noLimit {
			// Only a hit whose minimum age is known and within the limit is shown (K32-T-44).
			if details == correctDetails {
				break
			}
			details++
			t, err := s.titles.RecordingTitle(ctx, h.Media, h.TMDBID)
			if errors.Is(err, model.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			// The age in the rating country of now, never one kept with the title (W-1).
			age, err := s.titles.RecordingAge(ctx, t.Certifications)
			if err != nil {
				return nil, err
			}
			if !admits(age, limit) {
				continue
			}
			hit.MinAge = age
		}
		out = append(out, hit)
	}
	return out, nil
}

// SetMatch answers setLiveRecordingMatch: the recording gets the film or the series (for a series
// optionally season and episode) by hand; no later run of the match changes it (K32-T-42). Its age
// rating follows from the choice at once, for every profile.
//
// Errors: model.ErrNotFound, model.ErrRecordingNotYours (editable); model.ErrSandbox for a recording
// of the other mode (section 17.2); a *model.ValidationError for a medium or numbers that are none,
// and for a title that TMDB does not know or that is above the age limit of the profile (the same
// answer, so the choice tells nothing about a title above the limit); model.ErrTooManyAttempts
// beyond the rate of the account, which the search and the choice share (H-4); the errors of the
// metadata services as SearchMatch. model.ErrNotFound too for a recording deleted meanwhile.
func (s *Service) SetMatch(ctx context.Context, r *http.Request, session model.Session, publicID string, in model.RecordingMatchInput) error {
	row, err := s.editable(ctx, r, session, publicID)
	if err != nil {
		return err
	}
	verr := &model.ValidationError{}
	if in.Media != metadata.MediaMovie && in.Media != metadata.MediaShow {
		_ = verr.Add("media", "invalid_value")
	}
	if in.TMDBID <= 0 {
		_ = verr.Add("tmdbId", "invalid_value")
	}
	switch {
	case in.Season < 0 || in.Episode < 0 || (in.Season == 0) != (in.Episode == 0):
		_ = verr.Add("episode", "invalid_value")
	case in.Season > 0 && in.Media != metadata.MediaShow:
		_ = verr.Add("season", "not_allowed")
	}
	if len(verr.Fields) > 0 {
		return verr
	}
	if s.foreign(row) {
		return fmt.Errorf("recording: ordered in the other mode: %w", model.ErrSandbox)
	}
	if s.titles == nil {
		return model.ErrProviderNotConfigured
	}
	if err := s.correct.Allow(strconv.FormatInt(session.Account.ID, 10), s.now()); err != nil {
		return err // model.ErrTooManyAttempts: every choice asks TMDB
	}
	t, err := s.titles.RecordingTitle(ctx, in.Media, in.TMDBID)
	if errors.Is(err, model.ErrNotFound) {
		return (&model.ValidationError{}).Add("tmdbId", "invalid_value")
	}
	if err != nil {
		return err
	}
	// The age in the rating country of now (W-1); storeMeta computes it again under its lock.
	age, err := s.titles.RecordingAge(ctx, t.Certifications)
	if err != nil {
		return err
	}
	if !admits(age, ageLimit(session)) {
		return (&model.ValidationError{}).Add("tmdbId", "invalid_value")
	}
	found := &matchFound{title: t}
	if in.Season > 0 {
		eps, err := s.titles.RecordingSeason(ctx, in.TMDBID, in.Season)
		if err != nil && !errors.Is(err, model.ErrNotFound) {
			return err
		}
		for i := range eps {
			if eps[i].Number == in.Episode {
				found.ep = &eps[i]
				break
			}
		}
		if found.ep == nil {
			return (&model.ValidationError{}).Add("episode", "invalid_value")
		}
	}
	if err := s.storeMeta(ctx, row.ID, model.RecordingMatchManual, found, func(string) bool { return true }); err != nil {
		if errors.Is(err, errRecordingGone) {
			return model.ErrNotFound
		}
		return err
	}
	s.log.InfoContext(ctx, "recording match set", "recording", row.ID, "account_id", row.AccountID)
	return nil
}

// ClearMatch answers clearLiveRecordingMatch: the recording loses its match, shows its programme
// data again and its age rating is unknown (invisible to profiles with an age limit); no later run
// of the match assigns it again (manual_none).
//
// Errors: model.ErrNotFound, model.ErrRecordingNotYours (editable); model.ErrSandbox for a recording
// of the other mode.
func (s *Service) ClearMatch(ctx context.Context, r *http.Request, session model.Session, publicID string) error {
	row, err := s.editable(ctx, r, session, publicID)
	if err != nil {
		return err
	}
	if s.foreign(row) {
		return fmt.Errorf("recording: ordered in the other mode: %w", model.ErrSandbox)
	}
	if err := s.storeMeta(ctx, row.ID, model.RecordingMatchManualNone, nil, func(string) bool { return true }); err != nil {
		if errors.Is(err, errRecordingGone) {
			return model.ErrNotFound
		}
		return err
	}
	s.log.InfoContext(ctx, "recording match cleared", "recording", row.ID, "account_id", row.AccountID)
	return nil
}

// RecordingImage answers getLiveRecordingImage: the poster, the backdrop or the still of a
// recording the profile sees, scaled to size, as WebP with preferWebP. A recording of a group without
// an image of that kind shows the one of the newest episode of its group with a match that the
// profile sees (K32-T-55, H-6): the entry of the group in the library names its kinds. model.ErrNotFound for a
// recording the profile may not see, a request another site started (K32-S-21), a kind the
// recording has no image of and an image the provider refuses; model.ErrTMDBUnreachable when it
// could not be fetched for now.
func (s *Service) RecordingImage(ctx context.Context, r *http.Request, session model.Session, publicID, kind, size string, preferWebP bool) (model.StreamSource, error) {
	sc, err := s.scopeOf(ctx, r, session)
	if err != nil {
		return model.StreamSource{}, err
	}
	row, err := s.visible(ctx, sc, publicID)
	if err != nil {
		return model.StreamSource{}, err
	}
	if live.CrossSite(r, session) || s.titles == nil || !metadata.RecordingImageKind(kind, size) {
		return model.StreamSource{}, model.ErrNotFound
	}
	q := recordingq.New(s.db.Read)
	src, err := q.GetRecordingImage(ctx, recordingq.GetRecordingImageParams{RecordingID: row.ID, Kind: kind})
	if errors.Is(err, sql.ErrNoRows) && row.SeriesKey.Valid && kind != "still" {
		err = s.ownMatch(ctx, q, row.ID) // only where the list shows the group's metadata (remainder 1)
	}
	if errors.Is(err, errNoOwnMatch) {
		var other int64
		if other, err = s.groupMatch(ctx, q, sc, row.SeriesKey.String); err == nil && other != 0 && other != row.ID {
			src, err = q.GetRecordingImage(ctx, recordingq.GetRecordingImageParams{RecordingID: other, Kind: kind})
		} else if err == nil {
			err = sql.ErrNoRows
		}
	}
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.StreamSource{}, model.ErrNotFound
		}
		return model.StreamSource{}, fmt.Errorf("recording: image: %w", err)
	}
	return s.titles.OpenRecordingImage(ctx, src, kind, size, preferWebP)
}

// errNoOwnMatch: the recording has no match auto or manual of its own (ownMatch).
var errNoOwnMatch = errors.New("recording: no match of its own")

// ownMatch answers errNoOwnMatch for a recording without a match yet (none or no row): the entry of
// a group shows the metadata of another episode only then (countEpisodes), and its image route falls
// back only then. sql.ErrNoRows for one with a match of its own (auto, manual) and for one whose match
// was removed by hand (manual_none): that one shows its programme data.
func (s *Service) ownMatch(ctx context.Context, q *recordingq.Queries, id int64) error {
	m, err := q.GetRecordingMeta(ctx, id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return errNoOwnMatch
	case err != nil:
		return fmt.Errorf("recording: metadata: %w", err)
	case m.Match == model.RecordingMatchNone:
		return errNoOwnMatch
	}
	return sql.ErrNoRows
}
