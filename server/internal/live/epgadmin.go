package live

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live/epg"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The administration of the programme data (concept 31 section 13.3): the overview with counts
// and the suggestions, the mapping by hand and the button «Programmdaten laden».

// ListEpg answers listLiveEpg.
func (s *Service) ListEpg(ctx context.Context) (model.LiveEpgOverview, error) {
	q := liveq.New(s.db.Read)
	srcs, err := q.ListLiveGuideSources(ctx)
	if err != nil {
		return model.LiveEpgOverview{}, fmt.Errorf("live: list guides: %w", err)
	}
	counts, err := q.CountLiveEpgBySource(ctx)
	if err != nil {
		return model.LiveEpgOverview{}, fmt.Errorf("live: count guides: %w", err)
	}
	loads, err := s.epgLoads(ctx)
	if err != nil {
		return model.LiveEpgOverview{}, err
	}
	byID := map[int64]liveq.CountLiveEpgBySourceRow{}
	for _, c := range counts {
		byID[c.ID] = c
	}
	out := model.LiveEpgOverview{Sources: make([]model.LiveEpgSource, 0, len(srcs))}
	for _, r := range srcs {
		src := model.LiveEpgSource{ID: r.ID, DerivedFrom: r.DerivedFrom.Int64, Name: r.Name,
			Channels: int(byID[r.ID].Channels), Programmes: int(byID[r.ID].Programmes), Load: loads[r.ID]}
		if loads[0] == string(jobs.StateRunning) || (src.Load == "" && loads[0] != "") {
			src.Load = loads[0] // a load of every source covers this one
		}
		if r.SyncAt.Valid {
			src.LastFetch = &model.LiveSyncState{At: time.UnixMilli(r.SyncAt.Int64), Result: r.SyncResult.String}
			s.withGuideProblem(r.ID, src.LastFetch)
		}
		src.Progress, _ = s.guideProg.progress(r.ID) // nil unless it downloads with a known size
		out.Sources = append(out.Sources, src)
	}
	chans, err := q.ListLiveEpgMappings(ctx)
	if err != nil {
		return model.LiveEpgOverview{}, fmt.Errorf("live: list mappings: %w", err)
	}
	sug := s.suggest.Load()
	now := s.now().UnixMilli()
	numbers := s.numbers(ctx)
	loading := len(loads) > 0
	for _, c := range chans {
		switch guideWay(c.EpgMode, c.EpgSourceID.Valid, sug != nil && len((*sug)[c.ID]) > 0, loading) {
		case model.LiveWayByID:
			out.Counts.Automatic++
			out.Counts.ByID++
		case model.LiveWayByName:
			out.Counts.Automatic++
			out.Counts.ByName++
		case model.LiveWayManual:
			out.Counts.Manual++
		case model.LiveWayStale:
			out.Counts.Stale++
		case model.LiveWayLoading:
			out.Counts.Loading++
		case model.LiveWaySuggested:
			out.Counts.Suggested++
			name := c.Name
			if c.OwnName.Valid {
				name = c.OwnName.String
			}
			item := model.LiveEpgSuggestion{ChannelID: c.ID, ChannelName: name, Number: numbers[c.ID]}
			for _, cand := range (*sug)[c.ID] {
				lc := model.LiveEpgCandidate{EpgSourceID: cand.SourceID, EpgChannelID: cand.EpgID, Name: cand.Name}
				p, err := q.GetLiveEpgNow(ctx, liveq.GetLiveEpgNowParams{SourceID: cand.SourceID, EpgChannelID: cand.EpgID, Now: now})
				if err == nil {
					lc.Now = &model.LiveProgrammeBrief{Title: p.Title, Start: time.UnixMilli(p.StartMs).UTC(), End: time.UnixMilli(p.StopMs).UTC()}
				} else if !errors.Is(err, sql.ErrNoRows) {
					return model.LiveEpgOverview{}, fmt.Errorf("live: now of a candidate: %w", err)
				}
				item.Candidates = append(item.Candidates, lc)
			}
			out.Suggestions = append(out.Suggestions, item)
		default: // none, and «Keine» (manual without a source)
			out.Counts.None++
		}
	}
	return out, nil
}

// numbers returns the channel numbers of the administration by id.
func (s *Service) numbers(ctx context.Context) map[int64]int {
	rows, err := liveq.New(s.db.Read).ListLiveAdminChannels(ctx, liveq.ListLiveAdminChannelsParams{})
	out := make(map[int64]int, len(rows))
	if err != nil {
		return out
	}
	for _, r := range rows {
		out[r.ID] = int(r.Number.Int64)
	}
	return out
}

// SetChannelEpg answers setLiveChannelEpg: a programme channel of a programme source, or both
// zero for «Keine». A mapping by hand stays at every load (13.3 rule 4); the programmes of the
// channel come with the next load, which the call starts.
func (s *Service) SetChannelEpg(ctx context.Context, channelID int64, m model.LiveEpgMapping) (model.LiveAdminChannel, error) {
	if _, err := s.adminChannelByID(ctx, channelID); err != nil {
		return model.LiveAdminChannel{}, err
	}
	p := liveq.SetLiveChannelEpgMappingParams{EpgMode: model.LiveEpgManual, ID: channelID}
	switch {
	case m.EpgSourceID == 0 && m.EpgChannelID == "":
	case m.EpgSourceID == 0 || m.EpgChannelID == "":
		return model.LiveAdminChannel{}, (&model.ValidationError{}).Add("epgChannelId", "invalid_value")
	default:
		ok, err := liveq.New(s.db.Read).LiveEpgChannelExists(ctx, liveq.LiveEpgChannelExistsParams{SourceID: m.EpgSourceID,
			EpgChannelID: m.EpgChannelID})
		if err != nil {
			return model.LiveAdminChannel{}, fmt.Errorf("live: guide channel: %w", err)
		}
		if ok != 1 {
			return model.LiveAdminChannel{}, (&model.ValidationError{}).Add("epgChannelId", "invalid_value")
		}
		p.EpgSourceID = sql.NullInt64{Int64: m.EpgSourceID, Valid: true}
		p.EpgChannelID = sql.NullString{String: m.EpgChannelID, Valid: true}
	}
	if err := liveq.New(s.db.Write).SetLiveChannelEpgMapping(ctx, p); err != nil {
		return model.LiveAdminChannel{}, fmt.Errorf("live: store mapping: %w", err)
	}
	if old := s.suggest.Load(); old != nil && len((*old)[channelID]) > 0 {
		next := make(map[int64][]epg.Candidate, len(*old))
		for id, c := range *old {
			if id != channelID {
				next[id] = c
			}
		}
		s.suggest.Store(&next)
	}
	if m.EpgSourceID != 0 {
		if err := s.RefreshEpg(ctx); err != nil {
			return model.LiveAdminChannel{}, err
		}
	} else {
		s.refreshNowNext(ctx)
	}
	return s.adminChannelOf(ctx, channelID)
}

// Limits of searchLiveEpgChannels.
const (
	epgSearchMinQuery = 2
	epgSearchMaxQuery = 100
	epgSearchDefault  = 20
	epgSearchMax      = 50
)

// SearchEpgChannels answers searchLiveEpgChannels: the channels of the programme sources (of one
// when sourceID is not 0) whose id or display name contains query, ordered by similarity like the
// candidates of a suggestion, each with the programme running there (13.3 point 3, K31-F-41). It
// reads only what the loads stored.
func (s *Service) SearchEpgChannels(ctx context.Context, query string, sourceID int64, limit int) ([]model.LiveEpgChannelHit, error) {
	query = strings.TrimSpace(query)
	var verr *model.ValidationError
	switch n := utf8.RuneCountInString(query); {
	case n < epgSearchMinQuery:
		verr = verr.Add("q", "too_short")
	case n > epgSearchMaxQuery:
		verr = verr.Add("q", "too_long")
	}
	if limit == 0 {
		limit = epgSearchDefault
	}
	if limit < 1 || limit > epgSearchMax {
		verr = verr.Add("limit", "invalid_value")
	}
	if sourceID < 0 {
		verr = verr.Add("sourceId", "invalid_value")
	}
	if verr != nil {
		return nil, verr
	}
	q := liveq.New(s.db.Read)
	rows, err := q.ListLiveEpgChannelNames(ctx, sourceID)
	if err != nil {
		return nil, fmt.Errorf("live: list guide channels: %w", err)
	}
	theirs := make([]epg.Theirs, 0, len(rows))
	sources := map[int64]string{}
	for _, r := range rows {
		var names []string
		_ = json.Unmarshal([]byte(r.Names), &names) // the column holds a JSON array (CHECK)
		theirs = append(theirs, epg.Theirs{SourceID: r.SourceID, ID: r.EpgChannelID, Names: names})
		sources[r.SourceID] = r.SourceName
	}
	now := s.now().UnixMilli()
	found := epg.Search(query, theirs, limit)
	out := make([]model.LiveEpgChannelHit, 0, len(found))
	for _, c := range found {
		hit := model.LiveEpgChannelHit{SourceID: c.SourceID, SourceName: sources[c.SourceID], ID: c.EpgID, Name: c.Name}
		p, err := q.GetLiveEpgNow(ctx, liveq.GetLiveEpgNowParams{SourceID: c.SourceID, EpgChannelID: c.EpgID, Now: now})
		if err == nil {
			hit.Now = &model.LiveProgrammeBrief{Title: p.Title, Start: time.UnixMilli(p.StartMs).UTC(), End: time.UnixMilli(p.StopMs).UTC()}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("live: now of a guide channel: %w", err)
		}
		out = append(out, hit)
	}
	return out, nil
}

// RefreshEpg answers refreshLiveEpg: the administrator's button starts live.epg.load; the answer
// comes before it ends.
func (s *Service) RefreshEpg(ctx context.Context) error {
	if s.o.queue != nil {
		if _, err := enqueueEpgLoad(ctx, s.o.queue, sourcesSyncPriority+1, true, 0); err != nil {
			return fmt.Errorf("live: %w", err)
		}
		return nil
	}
	s.bg.Go(func() {
		if err := s.LoadGuides(context.WithoutCancel(ctx), true); err != nil {
			s.log.WarnContext(ctx, "live programme load", "err", err)
		}
	})
	return nil
}

// RefreshEpgSource answers refreshLiveEpgSource: the load of one programme source, fetched anew;
// the answer comes before it ends. model.ErrNotFound for an unknown source, a
// *model.ValidationError on sourceId for one of another kind.
func (s *Service) RefreshEpgSource(ctx context.Context, sourceID int64) error {
	src, err := s.sourceRow(ctx, sourceID)
	if err != nil {
		return err
	}
	if src.Kind != model.LiveSourceGuide {
		return (&model.ValidationError{}).Add("sourceId", "invalid_value")
	}
	if s.o.queue != nil {
		if _, err := enqueueEpgLoad(ctx, s.o.queue, sourcesSyncPriority+1, true, sourceID); err != nil {
			return fmt.Errorf("live: %w", err)
		}
		return nil
	}
	s.bg.Go(func() {
		if err := s.loadGuides(context.WithoutCancel(ctx), true, sourceID); err != nil {
			s.log.WarnContext(ctx, "live programme load", "source_id", sourceID, "err", err)
		}
	})
	return nil
}

// epgLoads returns the state of the programme loads that cover each source (LiveEpgSource.load):
// a load of one source or one of every source (key 0), running before waiting. Empty without
// a queue.
func (s *Service) epgLoads(ctx context.Context) (map[int64]string, error) {
	out := map[int64]string{}
	if s.o.queue == nil {
		return out, nil
	}
	active, err := s.o.queue.ListActive(ctx, JobEpgLoad)
	if err != nil {
		return nil, fmt.Errorf("live: %w", err)
	}
	for _, j := range active {
		var p epgLoadPayload
		_ = json.Unmarshal(j.Payload, &p) // written by enqueueEpgLoad; an unreadable one covers every source
		if out[p.SourceID] != string(jobs.StateRunning) {
			out[p.SourceID] = string(j.State)
		}
	}
	return out, nil
}
