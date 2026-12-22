package recording

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/metadata"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// The match of the recordings with the metadata services (concept 32 package 5a, section 10,
// K32-T-41, K32-T-42). Package metadata searches and reads (Titles) and returns what it found;
// this package alone decides whether a match is unique and writes it into its own tables
// (recording_meta, recording_images, recordings.age_rating). Nothing here touches items or any other
// table of the library.
//
// The match runs as the job recording.match (pool general, low priority), never in the planner,
// the writer or the reception: it is queued when a recording is ordered (so a unique match brings
// the age rating before the begin, section 9.3), when a recording ends without a match, and the
// daily schedule tries every recording without a match up to seven days after its end. A failure,
// a missing service or no match changes nothing at the state of a recording. Recordings of the
// other origin (section 17.2) are never matched on a copy. Recordings with the same search key
// share one request: a run asks once per medium and title and pauses between two requests.

// JobMatch is the job type of the match.
const JobMatch = "recording.match"

const (
	// matchPriority is the rung of the match: low, below the scans and the match of the library,
	// above the bulk jobs of an import (ladder in jobs/queue.go).
	matchPriority = 3
	// matchEvery is the default interval of its schedule: daily.
	matchEvery = 24 * time.Hour
	// matchDaily is how often a recording without a match is tried again after its end, matchFor
	// how long after its end it is tried (section 10.1).
	matchDaily = 24 * time.Hour
	matchFor   = 7 * 24 * time.Hour
	// matchPage is how many due recordings one pass reads, matchPasses how many passes one run
	// makes at most (a recording ordered while the run works is due in the next pass).
	matchPage   = 200
	matchPasses = 20
	// matchSeasons bounds the seasons read to find an episode by its title.
	matchSeasons = 40
)

// matchStartDelay is when the schedule runs after the start of the server.
var matchStartDelay = 5 * time.Minute

// matchPause is the pause between two requests of a run (K32-S-15, S-24: no flood of requests);
// Service.matchPause, which tests shorten.
const matchPause = 250 * time.Millisecond

// Titles is package metadata as the recordings need it; *metadata.Service is one. It returns what
// it found and writes nothing of the recordings.
type Titles interface {
	SearchRecordingTitles(ctx context.Context, media, query string) ([]metadata.ExternalHit, error)
	SearchRecordingMatches(ctx context.Context, media, query string) (hits []metadata.ExternalHit, complete bool, err error)
	RecordingTitle(ctx context.Context, media string, tmdbID int64) (metadata.RecordingTitle, error)
	RecordingSeason(ctx context.Context, tmdbID int64, season int) ([]metadata.RecordingEpisode, error)
	RecordingAge(ctx context.Context, certs map[string]string) (*int, error)
	OpenRecordingImage(ctx context.Context, src, kind, size string, preferWebP bool) (model.StreamSource, error)
	PruneRecordingImages(ctx context.Context, keep func(ctx context.Context) ([]string, error)) (int, error)
}

// UseTitles sets package metadata and the job queue the match is queued in. The server calls it
// once, before the first request; without it nothing is matched and the correction answers
// model.ErrTMDBUnreachable.
func (s *Service) UseTitles(t Titles, q *jobs.Queue) { s.titles, s.queue = t, q }

// OnAgeRatingChanged sets what hears of a recording whose age rating a match, a correction or a new
// rating country changed, after the change is stored: the playback (package 5b) ends the sessions
// of profiles that may no longer see it (section 9.3). The server sets it once, before the first
// request; nil hears nothing.
func (s *Service) OnAgeRatingChanged(fn func(ctx context.Context, recordingID int64)) {
	s.ageChanged = fn
}

// runMatch queues one match with prio (Type.Run); a waiting one is raised to prio.
func runMatch(ctx context.Context, q *jobs.Queue, prio int) ([]int64, error) {
	id, err := q.Enqueue(ctx, jobs.NewJob{Type: JobMatch, Priority: prio, IdempotencyKey: JobMatch, Payload: []byte(`{}`), MaxAttempts: 1})
	if err != nil {
		return nil, fmt.Errorf("enqueue %s: %w", JobMatch, err)
	}
	if _, err := q.RaiseQueuedPriority(ctx, id, prio); err != nil {
		return nil, fmt.Errorf("raise %s: %w", JobMatch, err)
	}
	return []int64{id}, nil
}

// queueMatch queues the match after an order or an end; a failure is logged, the daily run
// catches up.
func (s *Service) queueMatch(ctx context.Context) {
	if s.queue == nil || s.titles == nil {
		return
	}
	if _, err := s.queue.Enqueue(context.WithoutCancel(ctx), jobs.NewJob{Type: JobMatch, Priority: matchPriority,
		IdempotencyKey: JobMatch, Payload: []byte(`{}`), MaxAttempts: 1}); err != nil {
		s.log.WarnContext(ctx, "recording match not queued", "err", err)
	}
}

// matchFound is a unique match: the title and, for a series, the episode when it was found.
type matchFound struct {
	title metadata.RecordingTitle
	ep    *metadata.RecordingEpisode
}

// matchSearch is a search of a run: its hits and whether they are all of them (H-8).
type matchSearch struct {
	hits     []metadata.ExternalHit
	complete bool
}

// matchCache keeps the answers of one run: one request per search key, title and season.
type matchCache struct {
	search  map[string]matchSearch
	titles  map[string]metadata.RecordingTitle
	seasons map[string][]metadata.RecordingEpisode
	failed  map[string]error
	stop    error         // a missing or rejected key: the rest of the run asks nothing
	asked   bool          // a request was made: the next one waits pause
	pause   time.Duration // between two requests
}

func newMatchCache(pause time.Duration) *matchCache {
	return &matchCache{search: map[string]matchSearch{}, titles: map[string]metadata.RecordingTitle{},
		seasons: map[string][]metadata.RecordingEpisode{}, failed: map[string]error{}, pause: pause}
}

// ask runs one request of the run under key: a key asked already answers its error again, and
// every request after the first waits the pause.
func (c *matchCache) ask(ctx context.Context, key string, f func() error) error {
	if c.stop != nil {
		return c.stop
	}
	if err, ok := c.failed[key]; ok {
		return err
	}
	if c.asked && c.pause > 0 {
		t := time.NewTimer(c.pause)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
	c.asked = true
	err := f()
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		c.failed[key] = err
		if errors.Is(err, model.ErrProviderNotConfigured) || errors.Is(err, model.ErrTMDBKeyInvalid) {
			c.stop = err
		}
	}
	return err
}

func (s *Service) searchOnce(ctx context.Context, c *matchCache, media, title string) (matchSearch, error) {
	key := "s:" + media + ":" + foldTitle(title)
	if r, ok := c.search[key]; ok {
		return r, nil
	}
	var r matchSearch
	err := c.ask(ctx, key, func() (err error) {
		r.hits, r.complete, err = s.titles.SearchRecordingMatches(ctx, media, title)
		return err
	})
	if err != nil {
		return matchSearch{}, err
	}
	c.search[key] = r
	return r, nil
}

func (s *Service) titleOnce(ctx context.Context, c *matchCache, media string, id int64) (metadata.RecordingTitle, error) {
	key := fmt.Sprintf("t:%s:%d", media, id)
	if t, ok := c.titles[key]; ok {
		return t, nil
	}
	var t metadata.RecordingTitle
	err := c.ask(ctx, key, func() (err error) { t, err = s.titles.RecordingTitle(ctx, media, id); return err })
	if err != nil {
		return metadata.RecordingTitle{}, err
	}
	c.titles[key] = t
	return t, nil
}

func (s *Service) seasonOnce(ctx context.Context, c *matchCache, id int64, n int) ([]metadata.RecordingEpisode, error) {
	key := fmt.Sprintf("e:%d:%d", id, n)
	if eps, ok := c.seasons[key]; ok {
		return eps, nil
	}
	var eps []metadata.RecordingEpisode
	err := c.ask(ctx, key, func() (err error) { eps, err = s.titles.RecordingSeason(ctx, id, n); return err })
	if errors.Is(err, model.ErrNotFound) {
		c.seasons[key] = nil
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c.seasons[key] = eps
	return eps, nil
}

// Match is one run of the job: it tries every recording that is due (ListDueRecordingMatches) and
// stores what it found. A failure of a service is no failure of the job: the recordings it could not
// try are tried again at their end or the next day, and their state never changes. A recording that
// fails to store (gone meanwhile, a failed write) counts as a failure and the run goes on with the
// others (W-3); only a cancelled run ends early.
func (s *Service) Match(ctx context.Context) error {
	if s.titles == nil {
		jobs.Skip(ctx)
		return nil
	}
	c := newMatchCache(s.matchPause)
	failures := 0
	// The rows tried in this run: a row that failed to store stays due and is left out of the next
	// pages, so a page of such rows does not end the run (remainder 4 of the review of package 5a).
	tried := []int64{}
	for range matchPasses {
		now := s.now()
		skip, err := json.Marshal(tried)
		if err != nil {
			return err
		}
		rows, err := recordingq.New(s.db.Read).ListDueRecordingMatches(ctx, recordingq.ListDueRecordingMatchesParams{
			SandboxOrigin: flag(s.sandbox),
			EndedSince:    sql.NullInt64{Int64: now.Add(-matchFor).UnixMilli(), Valid: true},
			TriedBefore:   sql.NullInt64{Int64: now.Add(-matchDaily).UnixMilli(), Valid: true},
			Skip:          string(skip),
			Page:          matchPage,
		})
		if err != nil {
			return fmt.Errorf("%s: due recordings: %w", JobMatch, err)
		}
		if len(rows) == 0 {
			break
		}
		for _, row := range rows {
			tried = append(tried, row.ID)
			found, err := s.decide(ctx, c, row)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				failures++ // the recording stays as it is; its try is noted below
				found = nil
			}
			err = s.storeAuto(ctx, row.ID, found)
			if errors.Is(err, errMatchStale) {
				tried = tried[:len(tried)-1] // still due: the next pass decides with the data of now
				continue
			}
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				failures++
			}
		}
	}
	if failures > 0 {
		// Never a title or a search term (rule 10): the number and the kind of the last failure.
		s.log.WarnContext(ctx, "recordings not matched for now", "count", failures, "stopped", c.stop != nil)
	}
	return nil
}

// serial reports whether a recording counts as a series for the match (section 10.2): it has season
// and episode, an episode title, a category of a series, or comes from a series rule.
func serial(row recordingq.ListDueRecordingMatchesRow) bool {
	if row.RuleID.Valid || row.Kind == model.RecordingSeries {
		return true
	}
	if episodeOf("", int(row.Season.Int64), int(row.Episode.Int64), row.Title.String, row.Subtitle.String).hasKey() {
		return true
	}
	var cats []string
	if row.Categories.Valid && json.Unmarshal([]byte(row.Categories.String), &cats) == nil {
		for _, c := range cats {
			if strings.Contains(foldTitle(c), "serie") {
				return true
			}
		}
	}
	return false
}

// serialKey is serial for a row as the transaction that stores a match reads it.
func serialKey(k recordingq.GetRecordingMatchKeyRow) bool {
	return serial(recordingq.ListDueRecordingMatchesRow{RuleID: k.RuleID, Kind: k.Kind, Season: k.Season, Episode: k.Episode,
		Title: k.Title, Subtitle: k.Subtitle, Categories: k.Categories})
}

// decide finds the unique match of a recording (K32-T-42), nil when there is none. A series is
// unique when exactly one candidate has the title of the programme (or its original title, compared
// like section 7.7); its episode by season and number, else by exactly one episode with the same
// episode title; a series without a unique episode keeps the series. A film is unique when exactly
// one candidate has the title and, when the programme names a year, a year within one of it.
func (s *Service) decide(ctx context.Context, c *matchCache, row recordingq.ListDueRecordingMatchesRow) (*matchFound, error) {
	title := strings.TrimSpace(row.Title.String)
	if title == "" {
		return nil, nil
	}
	series := serial(row)
	media := metadata.MediaMovie
	if series {
		media = metadata.MediaShow
	}
	search, err := s.searchOnce(ctx, c, media, title)
	if err != nil {
		return nil, err
	}
	want, year := foldTitle(title), int(row.Year.Int64)
	var ids []int64
	for _, h := range search.hits {
		if h.Media != media || (foldTitle(h.Title) != want && foldTitle(h.OriginalTitle) != want) {
			continue
		}
		if !series && year > 0 && (h.Year == 0 || h.Year < year-1 || h.Year > year+1) {
			continue
		}
		if !slices.Contains(ids, h.TMDBID) {
			ids = append(ids, h.TMDBID)
		}
	}
	if len(ids) != 1 || !search.complete {
		return nil, nil // two candidates, none, or more pages than were read (H-8)
	}
	t, err := s.titleOnce(ctx, c, media, ids[0])
	if errors.Is(err, model.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	found := &matchFound{title: t}
	if series {
		ep, err := s.episodeOf(ctx, c, t, int(row.Season.Int64), int(row.Episode.Int64), title, row.Subtitle.String)
		if err != nil {
			return nil, err
		}
		found.ep = ep
	}
	return found, nil
}

// episodeOf finds the episode of a series: by season and number, else by exactly one episode whose
// title in a text language equals the episode title of the programme; nil when neither is unique.
func (s *Service) episodeOf(ctx context.Context, c *matchCache, t metadata.RecordingTitle, season, number int, title, subtitle string) (*metadata.RecordingEpisode, error) {
	if season > 0 && number > 0 {
		eps, err := s.seasonOnce(ctx, c, t.TMDBID, season)
		if err != nil {
			return nil, err
		}
		for i := range eps {
			if eps[i].Number == number {
				return &eps[i], nil
			}
		}
	}
	sub := foldTitle(subtitle)
	if sub == "" || sub == foldTitle(title) {
		return nil, nil
	}
	seasons := slices.Clone(t.Seasons)
	if season > 0 && slices.Contains(seasons, season) { // the season the programme names first
		seasons = append([]int{season}, slices.DeleteFunc(seasons, func(n int) bool { return n == season })...)
	}
	var hit *metadata.RecordingEpisode
	for i, n := range seasons {
		if i == matchSeasons {
			break
		}
		eps, err := s.seasonOnce(ctx, c, t.TMDBID, n)
		if err != nil {
			return nil, err
		}
		for j := range eps {
			for _, tx := range eps[j].Texts {
				if foldTitle(tx.Title) == sub {
					if hit != nil && (hit.Season != eps[j].Season || hit.Number != eps[j].Number) {
						return nil, nil // two episodes of that title: not unique
					}
					hit = &eps[j]
					break
				}
			}
		}
	}
	return hit, nil
}

// storeAuto stores what a run of the job found for a recording in one transaction: a unique match
// replaces none and auto; a run without one keeps an auto match and notes the try. A recording set
// or removed by hand meanwhile (manual, manual_none) is never changed (K32-T-42). A failed try is
// noted the same way as one without a match. A recording gone meanwhile is left alone. errMatchStale for a
// film of a recording that has become serial since the run read it: nothing is stored.
func (s *Service) storeAuto(ctx context.Context, id int64, found *matchFound) error {
	err := s.storeMeta(ctx, id, model.RecordingMatchAuto, found, func(cur string) bool {
		return cur == model.RecordingMatchNone || (cur == model.RecordingMatchAuto && found != nil)
	})
	if errors.Is(err, errRecordingGone) {
		return nil
	}
	return err
}

// errRecordingGone is storeMeta's answer for a recording that is gone or being deleted (W-3).
var errRecordingGone = errors.New("recording: gone")

// errMatchStale is storeAuto's answer for a film found for data the recording no longer has: following
// the programme data made it an episode meanwhile, which must never carry the age rating of a film.
var errMatchStale = errors.New("recording: match for older programme data")

// storeMeta writes the metadata of a recording in one transaction when may allows it for the kind
// of assignment it has now ("none" without a row): kind auto or manual with found, manual_none or
// none without. It replaces the images, sets the age rating from the certifications in the rating
// country of now (unknown without a match; W-1: never a minimum age kept from an earlier request)
// and gives a series match the group of its programme data (K32-T-55); a recording that was serial
// only through a series match loses the group when it has none any more (H-5). Without permission it
// only notes the try of the job. errRecordingGone for a recording that is gone or being deleted.
// After the commit a changed age rating is told (OnAgeRatingChanged).
func (s *Service) storeMeta(ctx context.Context, id int64, kind string, found *matchFound, may func(cur string) bool) error {
	changed, err := s.storeMetaTx(ctx, id, kind, found, may)
	if err != nil {
		return err
	}
	if changed && s.ageChanged != nil {
		s.ageChanged(ctx, id)
	}
	return nil
}

func (s *Service) storeMetaTx(ctx context.Context, id int64, kind string, found *matchFound, may func(cur string) bool) (bool, error) {
	s.ageMu.Lock()
	defer s.ageMu.Unlock()
	tx, err := s.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("recording: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := recordingq.New(tx)
	k, err := q.GetRecordingMatchKey(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || err == nil && k.Deleting != 0 {
		return false, errRecordingGone
	}
	if err != nil {
		return false, fmt.Errorf("recording: metadata: %w", err)
	}
	now := s.now().UnixMilli()
	cur := model.RecordingMatchNone
	meta, err := q.GetRecordingMeta(ctx, id)
	switch {
	case err == nil:
		cur = meta.Match
	case !errors.Is(err, sql.ErrNoRows):
		return false, fmt.Errorf("recording: metadata: %w", err)
	}
	auto := kind == model.RecordingMatchAuto
	if auto && found != nil && found.title.Media == metadata.MediaMovie && serialKey(k) {
		return false, errMatchStale
	}
	tried := sql.NullInt64{Int64: now, Valid: auto}
	if !auto && err == nil {
		tried = meta.TriedAt
	}
	if !may(cur) {
		if auto && err == nil {
			if err := q.TouchRecordingMatch(ctx, recordingq.TouchRecordingMatchParams{Now: tried, RecordingID: id}); err != nil {
				return false, fmt.Errorf("recording: metadata: %w", err)
			}
		}
		return false, tx.Commit()
	}
	if found == nil && auto {
		kind = model.RecordingMatchNone
	}
	changed, err := s.writeMeta(ctx, q, id, k, kind, found, tried, now)
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("recording: commit: %w", err)
	}
	return changed, nil
}

// dropFilm takes the automatic match with a film from a recording whose programme data have just made
// it serial, inside the transaction that wrote them: the match is none and due again, and data,
// images and age rating go with it. What a person set (manual, manual_none) stays. It reports
// whether it did and whether the age rating changed; the caller holds ageMu.
func (s *Service) dropFilm(ctx context.Context, q *recordingq.Queries, id, now int64) (dropped, aged bool, err error) {
	meta, err := q.GetRecordingMeta(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (meta.Match != model.RecordingMatchAuto || meta.Media.String != metadata.MediaMovie) {
		return false, false, nil
	}
	if err != nil {
		return false, false, fmt.Errorf("recording: metadata: %w", err)
	}
	k, err := q.GetRecordingMatchKey(ctx, id)
	if err != nil {
		return false, false, fmt.Errorf("recording: metadata: %w", err)
	}
	if !serialKey(k) {
		return false, false, nil
	}
	aged, err = s.writeMeta(ctx, q, id, k, model.RecordingMatchNone, nil, sql.NullInt64{}, now)
	return err == nil, aged, err
}

// writeMeta writes what storeMeta describes inside a transaction and reports whether the age rating
// changed; the caller holds ageMu.
func (s *Service) writeMeta(ctx context.Context, q *recordingq.Queries, id int64, k recordingq.GetRecordingMatchKeyRow,
	kind string, found *matchFound, tried sql.NullInt64, now int64) (bool, error) {
	params, err := metaParams(id, kind, found, tried, now)
	if err != nil {
		return false, err
	}
	if err := q.UpsertRecordingMeta(ctx, params); err != nil {
		return false, fmt.Errorf("recording: metadata: %w", err)
	}
	if err := q.DeleteRecordingImages(ctx, id); err != nil {
		return false, fmt.Errorf("recording: images: %w", err)
	}
	var age sql.NullInt64
	series := found != nil && found.title.Media == metadata.MediaShow
	if found != nil {
		images := map[string]string{"poster": found.title.Poster, "backdrop": found.title.Backdrop}
		if found.ep != nil {
			images["still"] = found.ep.Still
		}
		for _, kind := range []string{"backdrop", "poster", "still"} {
			if src := images[kind]; src != "" {
				if err := q.InsertRecordingImage(ctx, recordingq.InsertRecordingImageParams{RecordingID: id, Kind: kind, Source: src}); err != nil {
					return false, fmt.Errorf("recording: images: %w", err)
				}
			}
		}
		a, err := s.titles.RecordingAge(ctx, found.title.Certifications)
		if err != nil {
			return false, fmt.Errorf("recording: age rating: %w", err)
		}
		if a != nil {
			age = sql.NullInt64{Int64: int64(*a), Valid: true}
		}
	}
	switch {
	case series && !k.SeriesKey.Valid && k.Title.Valid:
		if _, err := q.SetRecordingSeriesKey(ctx, recordingq.SetRecordingSeriesKeyParams{
			SeriesKey: sql.NullString{String: seriesKey(k.SeriesID.String, k.Title.String), Valid: true}, ID: id}); err != nil {
			return false, fmt.Errorf("recording: group: %w", err)
		}
	case !series && k.SeriesKey.Valid && !k.RuleID.Valid && k.Kind != model.RecordingSeries &&
		!episodeOf(k.EpisodeID.String, int(k.Season.Int64), int(k.Episode.Int64), k.Title.String, k.Subtitle.String).hasKey():
		if _, err := q.ClearRecordingSeriesKey(ctx, id); err != nil {
			return false, fmt.Errorf("recording: group: %w", err)
		}
	}
	changed, err := q.SetRecordingAgeRating(ctx, recordingq.SetRecordingAgeRatingParams{AgeRating: age, ID: id})
	if err != nil {
		return false, fmt.Errorf("recording: age rating: %w", err)
	}
	return changed > 0, nil
}

// metaParams are the columns of recording_meta for kind with found (nil: the columns of a match
// stay empty).
func metaParams(id int64, kind string, found *matchFound, tried sql.NullInt64, now int64) (recordingq.UpsertRecordingMetaParams, error) {
	p := recordingq.UpsertRecordingMetaParams{RecordingID: id, Match: kind, Texts: "{}", Genres: "[]", CastNames: "[]",
		Certifications: "{}", EpisodeTexts: "{}", TriedAt: tried, Now: now}
	if found == nil {
		return p, nil
	}
	t := found.title
	text := func(v string) sql.NullString { return sql.NullString{String: v, Valid: v != ""} }
	number := func(v int64) sql.NullInt64 { return sql.NullInt64{Int64: v, Valid: v > 0} }
	p.Media, p.TmdbID, p.TvdbID, p.ImdbID = text(t.Media), number(t.TMDBID), number(t.TVDBID), text(t.IMDBID)
	p.OriginalTitle, p.Year = text(t.OriginalTitle), number(int64(t.Year))
	if t.Year < 1000 || t.Year > 9999 {
		p.Year = sql.NullInt64{}
	}
	for _, f := range []struct {
		to *string
		v  any
	}{{&p.Texts, t.Texts}, {&p.Genres, t.Genres}, {&p.CastNames, t.Cast}, {&p.Certifications, t.Certifications}} {
		raw, err := json.Marshal(f.v)
		if err != nil {
			return p, fmt.Errorf("recording: metadata: %w", err)
		}
		if string(raw) != "null" {
			*f.to = string(raw)
		}
	}
	if ep := found.ep; ep != nil && t.Media == metadata.MediaShow {
		p.Season, p.Episode = number(int64(ep.Season)), number(int64(ep.Number))
		raw, err := json.Marshal(ep.Texts)
		if err != nil {
			return p, fmt.Errorf("recording: metadata: %w", err)
		}
		if string(raw) != "null" {
			p.EpisodeTexts = string(raw)
		}
	}
	return p, nil
}

// RatingCountryChanged computes the age rating of every match again from its stored certifications
// with the rating country of today (section 9.3: the new visibility holds at once); no request to a
// service. Package metadata calls it after a change of the rating country; the daily upkeep and so
// the first one after a start repeat it, so a run that failed half way is completed (W-2). It holds
// ageMu for the whole run: a match stored meanwhile waits and then computes with the new country.
func (s *Service) RatingCountryChanged(ctx context.Context) error {
	if s.titles == nil {
		return nil
	}
	var told []int64
	err := s.recomputeAges(ctx, &told)
	if s.ageChanged != nil {
		for _, id := range told {
			s.ageChanged(ctx, id)
		}
	}
	return err
}

func (s *Service) recomputeAges(ctx context.Context, told *[]int64) error {
	s.ageMu.Lock()
	defer s.ageMu.Unlock()
	var after int64
	for {
		rows, err := recordingq.New(s.db.Read).ListRecordingCertifications(ctx, recordingq.ListRecordingCertificationsParams{AfterID: after, Page: 500})
		if err != nil {
			return fmt.Errorf("recording: certifications: %w", err)
		}
		for _, r := range rows {
			after = r.RecordingID
			var certs map[string]string
			if err := json.Unmarshal([]byte(r.Certifications), &certs); err != nil {
				return fmt.Errorf("recording: certifications: %w", err)
			}
			a, err := s.titles.RecordingAge(ctx, certs)
			if err != nil {
				return err
			}
			age := sql.NullInt64{}
			if a != nil {
				age = sql.NullInt64{Int64: int64(*a), Valid: true}
			}
			n, err := recordingq.New(s.db.Write).SetRecordingAgeRating(ctx, recordingq.SetRecordingAgeRatingParams{AgeRating: age, ID: r.RecordingID})
			if err != nil {
				return fmt.Errorf("recording: age rating: %w", err)
			}
			if n > 0 {
				*told = append(*told, r.RecordingID)
			}
		}
		if len(rows) < 500 {
			return nil
		}
	}
}

// pruneImages removes the images in the cache that no recording names any more (the daily upkeep).
func (s *Service) pruneImages(ctx context.Context) error {
	if s.titles == nil {
		return nil
	}
	_, err := s.titles.PruneRecordingImages(ctx, func(ctx context.Context) ([]string, error) {
		return recordingq.New(s.db.Read).ListRecordingImageSources(ctx)
	})
	return err
}

// matchEpisodes returns season and episode of the series matches of the recordings ids (section
// 7.7): they take part in the comparison of the episodes where the programme data name none.
func matchEpisodes(ctx context.Context, q *recordingq.Queries, ids []int64) (map[int64][2]int, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := q.ListRecordingMatchEpisodes(ctx, string(raw))
	if err != nil {
		return nil, fmt.Errorf("recording: matched episodes: %w", err)
	}
	out := make(map[int64][2]int, len(rows))
	for _, r := range rows {
		out[r.RecordingID] = [2]int{int(r.Season.Int64), int(r.Episode.Int64)}
	}
	return out, nil
}

// withMatchEpisode gives season and episode of its match to a recording whose programme names none.
func withMatchEpisode(season, number sql.NullInt64, m map[int64][2]int, id int64) (sql.NullInt64, sql.NullInt64) {
	if season.Valid && number.Valid {
		return season, number
	}
	if e, ok := m[id]; ok && e[0] > 0 && e[1] > 0 {
		return sql.NullInt64{Int64: int64(e[0]), Valid: true}, sql.NullInt64{Int64: int64(e[1]), Valid: true}
	}
	return season, number
}
