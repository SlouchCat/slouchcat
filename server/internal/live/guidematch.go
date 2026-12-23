package live

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/epg"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Mapping before saving (concept 34, section 4.4): step «Programm» shows which programme data the
// chosen channels will get, by the rules of the load (epg.Match, concept 31 section 13.3) and against the
// whole offer plus the choice, so the preview does not differ from the next load.
//
// The programmes in the database are only those of mapped channels. What runs on the others, and whether
// anything does in the next 24 hours (mapping rule 1 needs it), a load keeps in memory here; after a
// restart it is gone and the step asks for a load.

// guideMemory is what the last successful read of each programme source said.
type guideMemory struct {
	mu sync.Mutex
	by map[int64]*guideSnapshot
}

// guideSnapshot is one read: the sealed address it read, when, and what it said of each programme channel.
type guideSnapshot struct {
	addressEnc string
	at         time.Time
	channels   map[string]guideChannel
}

type guideChannel struct {
	upcoming bool
	near     []epg.Programme // epg.Channel.Near
}

// keep replaces what is known of a source.
func (m *guideMemory) keep(r liveq.ListLiveGuideSourcesRow, g *epg.Guide, at time.Time) {
	read := &guideSnapshot{addressEnc: r.AddressEnc.String, at: at, channels: make(map[string]guideChannel, len(g.Channels))}
	for _, c := range g.Channels {
		read.channels[c.ID] = guideChannel{upcoming: c.Upcoming, near: c.Near}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.by == nil {
		m.by = map[int64]*guideSnapshot{}
	}
	m.by[r.ID] = read
}

// of returns the reads of the sources rows, without one of an address the source had before; those of
// other sources (deleted) are dropped.
func (m *guideMemory) of(rows []liveq.ListLiveGuideSourcesRow) map[int64]*guideSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[int64]*guideSnapshot, len(rows))
	for _, r := range rows {
		if read := m.by[r.ID]; read != nil && read.addressEnc == r.AddressEnc.String {
			out[r.ID] = read
		}
	}
	m.by = make(map[int64]*guideSnapshot, len(out))
	for id, read := range out {
		m.by[id] = read
	}
	return out
}

// epgKey names a channel of the programme data.
type epgKey struct {
	source int64
	id     string
}

// MatchEntries answers matchLiveEntries: what epg.Match maps with every channel in television plus refs,
// against every programme source; nothing is stored. The hit of guideSourceID (0: no choice) counts
// before those of the others and is pinned when the ordinary run would not find it. A stored mapping by
// hand stays; one whose programme channel is gone is matched like a channel without a mapping, and its
// hit is pinned, since a load never changes a mapping by hand. The order is that of refs; unknown
// references are left out. removed are the channels the same change takes out of television: they no
// longer make a name or an id ambiguous. *model.ValidationError (refs, removed, guideSourceId).
func (s *Service) MatchEntries(ctx context.Context, refs, removed []model.LiveEntryRef, guideSourceID int64) (model.LiveEntryMatches, error) {
	var verr *model.ValidationError
	invalid := func(refs []model.LiveEntryRef) bool {
		return len(refs) > model.LiveRefsMax || slices.ContainsFunc(refs, func(r model.LiveEntryRef) bool { return !r.Valid() })
	}
	if len(refs) == 0 || invalid(refs) {
		verr = verr.Add("refs", "invalid_value")
	}
	if invalid(removed) {
		verr = verr.Add("removed", "invalid_value")
	}
	q := liveq.New(s.db.Read)
	guides, err := q.ListLiveGuideSources(ctx)
	if err != nil {
		return model.LiveEntryMatches{}, fmt.Errorf("live: list guides: %w", err)
	}
	if guideSourceID != 0 && !slices.ContainsFunc(guides, func(r liveq.ListLiveGuideSourcesRow) bool { return r.ID == guideSourceID }) {
		verr = verr.Add("guideSourceId", "invalid_value")
	}
	if verr != nil {
		return model.LiveEntryMatches{}, verr
	}
	now := s.now()
	reads := s.guideSeen.of(guides)
	out := model.LiveEntryMatches{Matches: make([]model.LiveEntryMatch, 0, len(refs))}
	for _, r := range guides {
		// A source that could not be read is no reason to ask for another load.
		if _, failed := s.guideFailureOf(r.ID); !failed && (reads[r.ID] == nil || now.Sub(reads[r.ID].at) >= nowNextSpan) {
			out.NeedsLoad = true
		}
	}
	loads, err := s.epgLoads(ctx)
	if err != nil {
		return model.LiveEntryMatches{}, err
	}
	out.Loading = len(loads) > 0

	theirs, names, err := matchTheirs(ctx, q, reads, now)
	if err != nil {
		return model.LiveEntryMatches{}, err
	}
	ours, byRef, repin, err := matchOurs(ctx, q, refs, removed, names)
	if err != nil {
		return model.LiveEntryMatches{}, err
	}
	all := matchResults(ours, theirs)
	var chosen map[int64]epg.Result
	if guideSourceID != 0 {
		chosen = matchResults(ours, slices.DeleteFunc(theirs, func(t epg.Theirs) bool { return t.SourceID != guideSourceID }))
	}

	running := map[epgKey]*model.LiveProgrammeBrief{}
	candidate := func(source int64, id, name string) (model.LiveEpgCandidate, error) {
		k := epgKey{source, id}
		brief, known := running[k]
		if !known {
			var err error
			if brief, err = guideNow(ctx, q, reads[source], k, now); err != nil {
				return model.LiveEpgCandidate{}, err
			}
			running[k] = brief
		}
		return model.LiveEpgCandidate{EpgSourceID: source, EpgChannelID: id, Name: cmp.Or(name, names[k], id), Now: brief}, nil
	}
	for _, ref := range refs {
		id, ok := byRef[ref]
		if !ok {
			continue
		}
		r, m := all[id], model.LiveEntryMatch{Ref: ref}
		if c, ok := chosen[id]; ok && r.Mode != model.LiveEpgManual {
			if c.SourceID != 0 {
				m.Pin = r.SourceID != c.SourceID || r.EpgID != c.EpgID
				r = c
			} else {
				r.Candidates = mergeCandidates(r.Candidates, c.Candidates)
			}
		}
		m.Mode = r.Mode
		if r.SourceID != 0 {
			hit, err := candidate(r.SourceID, r.EpgID, "")
			if err != nil {
				return model.LiveEntryMatches{}, err
			}
			m.Hit, m.Pin = &hit, m.Pin || repin[id]
		} else {
			for _, c := range r.Candidates {
				lc, err := candidate(c.SourceID, c.EpgID, c.Name)
				if err != nil {
					return model.LiveEntryMatches{}, err
				}
				m.Candidates = append(m.Candidates, lc)
			}
		}
		out.Matches = append(out.Matches, m)
	}
	return out, nil
}

// matchTheirs are the channels of the programme data of every source as a load would hand them to
// epg.Match (mapGuides): what the last read said, else what is stored, which knows programmes only of
// mapped channels. names has the first name of each.
func matchTheirs(ctx context.Context, q *liveq.Queries, reads map[int64]*guideSnapshot, now time.Time) ([]epg.Theirs, map[epgKey]string, error) {
	rows, err := q.ListLiveEpgChannels(ctx, liveq.ListLiveEpgChannelsParams{Now: now.UnixMilli(), Until: now.Add(upcomingSpan).UnixMilli()})
	if err != nil {
		return nil, nil, fmt.Errorf("live: list guide channels: %w", err)
	}
	theirs := make([]epg.Theirs, 0, len(rows))
	names := make(map[epgKey]string, len(rows))
	for _, r := range rows {
		t := epg.Theirs{SourceID: r.SourceID, ID: r.EpgChannelID, Upcoming: r.Upcoming == 1}
		_ = json.Unmarshal([]byte(r.Names), &t.Names) // the column holds a JSON array (CHECK)
		if read := reads[r.SourceID]; read != nil && read.channels[r.EpgChannelID].upcoming {
			t.Upcoming = true
		}
		names[epgKey{t.SourceID, t.ID}] = ""
		if len(t.Names) > 0 {
			names[epgKey{t.SourceID, t.ID}] = t.Names[0]
		}
		theirs = append(theirs, t)
	}
	return theirs, names, nil
}

// matchOurs are the channels in television as mapGuides takes them plus those of refs that are not, as
// saving would bring them in, without those of removed; a single address stays, since it is only switched
// off and a load maps it all the same. byRef has the ChannelID of each known reference (negative for an entry that
// is no channel yet); repin the channels whose mapping by hand names a programme channel that is gone:
// they are matched as unmapped.
func matchOurs(ctx context.Context, q *liveq.Queries, refs, removed []model.LiveEntryRef, present map[epgKey]string) (ours []epg.Ours, byRef map[model.LiveEntryRef]int64, repin map[int64]bool, err error) {
	rows, err := q.ListLiveMatchChannels(ctx)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("live: list mappings: %w", err)
	}
	wanted := make(map[model.LiveEntryRef]bool, len(refs))
	for _, r := range refs {
		wanted[r] = true
	}
	leaving := make(map[model.LiveEntryRef]bool, len(removed))
	for _, r := range removed {
		leaving[r] = true
	}
	byRef, repin = make(map[model.LiveEntryRef]int64, len(refs)), map[int64]bool{}
	add := func(o epg.Ours) {
		if _, ok := present[epgKey{o.SourceID, o.EpgID}]; !ok && o.SourceID != 0 && (o.Mode == model.LiveEpgManual || o.Mode == model.LiveEpgStale) {
			repin[o.ChannelID] = true
			o.Mode, o.SourceID, o.EpgID = model.LiveEpgNone, 0, ""
		}
		ours = append(ours, o)
	}
	for _, r := range rows {
		ref := model.LiveEntryRef{EntryID: r.EntryID}
		if r.EntryID == 0 {
			ref = model.LiveEntryRef{ChannelID: r.ID}
		}
		if wanted[ref] {
			byRef[ref] = r.ID
		} else if r.Missing == 1 || (r.EntryID != 0 && leaving[ref]) {
			continue
		}
		o := epg.Ours{ChannelID: r.ID, TvgID: r.TvgID.String, Name: r.Name, Mode: r.EpgMode, SourceID: r.EpgSourceID.Int64, EpgID: r.EpgChannelID.String}
		if r.OwnName.Valid {
			o.Name = r.OwnName.String
		}
		add(o)
	}
	var ids []int64
	for r := range wanted {
		if _, known := byRef[r]; !known && r.EntryID != 0 {
			ids = append(ids, r.EntryID)
		}
	}
	slices.Sort(ids)
	for part := range slices.Chunk(ids, bulkMax) {
		entries, err := q.ListLiveMatchEntries(ctx, part)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("live: entries to map: %w", err)
		}
		for _, e := range entries {
			byRef[model.LiveEntryRef{EntryID: e.ID}] = -e.ID
			o := epg.Ours{ChannelID: -e.ID, TvgID: e.TvgID.String, Name: e.Name, Mode: model.LiveEpgNone}
			if e.KeptOwnName.Valid {
				o.Name = e.KeptOwnName.String
			}
			if e.KeptEpgSourceID.Valid {
				o.Mode, o.SourceID, o.EpgID = model.LiveEpgManual, e.KeptEpgSourceID.Int64, e.KeptEpgChannelID.String
			}
			add(o)
		}
	}
	return ours, byRef, repin, nil
}

// matchResults is epg.Match by channel.
func matchResults(ours []epg.Ours, theirs []epg.Theirs) map[int64]epg.Result {
	out := make(map[int64]epg.Result, len(ours))
	for _, r := range epg.Match(ours, theirs) {
		out[r.ChannelID] = r
	}
	return out
}

// mergeCandidates are the most similar candidates of both, each programme channel once; b, those of the
// chosen source, come first among equals.
func mergeCandidates(a, b []epg.Candidate) []epg.Candidate {
	out := slices.Clone(b)
	for _, c := range a {
		if !slices.ContainsFunc(b, func(o epg.Candidate) bool { return o.SourceID == c.SourceID && o.EpgID == c.EpgID }) {
			out = append(out, c)
		}
	}
	slices.SortStableFunc(out, func(x, y epg.Candidate) int { return cmp.Compare(y.Score, x.Score) })
	return out[:min(len(out), epg.MaxCandidates)]
}

// guideNow is the programme running on a channel of the programme data at now: from the last read of its
// source, else from the stored programmes; nil when unknown.
func guideNow(ctx context.Context, q *liveq.Queries, read *guideSnapshot, k epgKey, now time.Time) (*model.LiveProgrammeBrief, error) {
	if read != nil {
		for _, p := range read.channels[k.id].near {
			if !p.Start.After(now) && p.Stop.After(now) {
				return &model.LiveProgrammeBrief{Title: p.Title, Start: p.Start.UTC(), End: p.Stop.UTC()}, nil
			}
		}
	}
	p, err := q.GetLiveEpgNow(ctx, liveq.GetLiveEpgNowParams{SourceID: k.source, EpgChannelID: k.id, Now: now.UnixMilli()})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("live: now of a guide channel: %w", err)
	}
	return &model.LiveProgrammeBrief{Title: p.Title, Start: time.UnixMilli(p.StartMs).UTC(), End: time.UnixMilli(p.StopMs).UTC()}, nil
}
