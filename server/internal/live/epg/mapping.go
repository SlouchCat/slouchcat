package epg

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/epg/xmltv"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/epgq"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The mapping of channels to EPG channels (concept 28 stage 2, 09 5, DR-19, LA-11): a channel has
// at most one EPG channel of exactly one source (live_channel_epg in slouchcat.db), several
// channels may share one. The automatic mapping maps only by an id (E-28-26 (a)): the Xtream id
// of an Xtream entry in the xmltv.php of its own source (step 1), else the tvg-id in the first
// source, in the order of the administrator, with exactly one hit (step 2). Names only make
// suggestions in epg_suggestions of epg.db (steps 3 to 5): rank 90 for the one EPG channel with
// the same name, 70 for one of several, 50 to 69 for a similar name; a suggestion becomes a
// mapping only by the administrator. A manual mapping and «bewusst ohne» are never touched by the
// automatic mapping. A mapping hangs on the channel id and the text of the XMLTV id, never on a
// row of epg.db, so it survives every import and the rebuild of epg.db; an EPG channel missing in
// the last import of its source makes it orphaned (09 5.4). Only mapped, enabled channels get
// programmes (09 3.4): after a change of the mapping or an enabled channel, the cached file of
// the source is read again (Reimport).

// Reasons and modes of a mapping (07 3.5, contract LiveEpgMappingState).
const (
	mapAuto      = "auto"
	mapManual    = "manual"
	mapNone      = "none"
	mapSuggested = "suggested"
	mapMissing   = "missing"
	mapOrphaned  = "orphaned"

	mapReasonXtream     = "xtream_id"
	mapReasonTvg        = "tvg_id"
	mapReasonSuggestion = "suggestion"
	mapReasonAdmin      = "admin"

	mapShiftNone  = "none"
	mapShiftList  = "list"
	mapShiftAdmin = "admin"
)

// Ranks and reasons of the suggestions (09 5.1 steps 3 to 5).
const (
	mapRankUnique   = 90
	mapRankMulti    = 70
	mapRankSimilar  = 50 // to 69
	mapSimilarFloor = 0.6
	mapSuggestMax   = 10 // per channel (contract LiveEpgMappingState.suggestions)
	mapPreviewMax   = 3  // LiveEpgMappingState.preview
	mapNextMax      = 2  // LiveEpgChannel.next
	// mapTrigramCap skips a trigram that more EPG channels share (" tv" and the like): it adds
	// little to the similarity and much to the work of step 5.
	mapTrigramCap  = 2000
	mapEnabledWait = 10 * time.Second
)

// Mapping is the mapping of the channels to EPG channels. Its zero value is ready; Attach gives it
// the service of the EPG sources once that is open (the service calls AutoMap during an import,
// Options.AutoMap). Its methods behind the administration satisfy api.LiveEPGMappingService.
type Mapping struct {
	mu  sync.Mutex // one mapping run at a time
	svc atomic.Pointer[Service]
}

// Attach sets the service of the EPG sources (after Open, again after a new Open) and follows
// its imports: after an import that was applied, its EPG channels missing in the file make their
// mappings orphaned (09 5.4).
func (m *Mapping) Attach(s *Service) {
	if m.svc.Swap(s) != s {
		s.OnImported(m.afterImport)
	}
}

var errNotAttached = errors.New("live epg mapping: not attached")

// Watch follows the catalogue: an enabled channel gets its programmes read (09 3.4), and after an
// import of a channel list or a merge the automatic mapping runs (09 5.2).
func (m *Mapping) Watch(cat *catalog.Service) {
	cat.OnChannelChange(func(c catalog.ChannelChange) {
		if c.Enabled && !c.Deleted {
			ctx, cancel := context.WithTimeout(context.Background(), mapEnabledWait)
			defer cancel()
			m.channelEnabled(ctx, c.ChannelID)
		}
	})
	cat.OnEPGMapping(func(ctx context.Context, epgSourceID int64) {
		if err := m.afterCatalog(ctx, epgSourceID); err != nil {
			if s := m.service(); s != nil {
				s.log.WarnContext(ctx, "live epg mapping after the catalogue", "err", err)
			}
		}
	})
}

func (m *Mapping) service() *Service { return m.svc.Load() }

// AutoMap maps the channels without a working automatic mapping and computes the suggestions
// again (Options.AutoMap): it runs in the import of epgSourceID right after its EPG channels are
// stored, before the programmes are read, so the import reads the programmes of the new mappings
// at once. An EPG channel of that source not in this import makes its mappings orphaned.
func (m *Mapping) AutoMap(ctx context.Context, epgSourceID int64) error {
	s := m.service()
	if s == nil {
		return errNotAttached
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	res, err := m.run(ctx, s, epgSourceID, 0)
	if err != nil {
		return err
	}
	delete(res.wanted, epgSourceID) // this import reads its programmes itself
	return mapReimport(ctx, s, res.wanted)
}

// afterImport marks the mappings of a source orphaned whose EPG channel was missing in its
// import just applied, clears those whose EPG channel is back, and maps an orphaned automatic
// mapping again where its id is now (09 5.4). A run that failed or was held changes no orphan:
// its file did not become the programme data.
func (m *Mapping) afterImport(ctx context.Context, epgSourceID int64) {
	s := m.service()
	if s == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	res, err := m.run(ctx, s, epgSourceID, epgSourceID)
	if err == nil {
		err = mapReimport(ctx, s, res.wanted)
	}
	if err != nil {
		s.log.WarnContext(ctx, "live epg mapping after an import", "epg_source_id", epgSourceID, "err", err)
	}
}

// RunEPGAutoMapping runs the automatic mapping by hand («Automatisch zuordnen», LA-11).
func (m *Mapping) RunEPGAutoMapping(ctx context.Context) (model.LiveEPGAutoMappingResult, error) {
	s := m.service()
	if s == nil {
		return model.LiveEPGAutoMappingResult{}, errNotAttached
	}
	if s.importing.Load() > 0 {
		return model.LiveEPGAutoMappingResult{}, model.ErrLiveImportRunning
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	res, err := m.run(ctx, s, 0, 0)
	if err != nil {
		return model.LiveEPGAutoMappingResult{}, err
	}
	s.mappingChanged(ctx, 0)
	return model.LiveEPGAutoMappingResult{Mapped: res.mapped, Remaining: res.remaining}, mapReimport(ctx, s, res.wanted)
}

// afterCatalog runs the automatic mapping after an import of a channel list (epgSourceID 0) or a
// merge that took a mapping (its source, which is read again).
func (m *Mapping) afterCatalog(ctx context.Context, epgSourceID int64) error {
	s := m.service()
	if s == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	res, err := m.run(ctx, s, 0, 0)
	if err != nil {
		return err
	}
	if epgSourceID != 0 {
		res.wanted[epgSourceID] = true
	}
	// A list may have changed tvg-shift, a merge may have taken another mapping.
	s.mappingChanged(ctx, epgSourceID)
	return mapReimport(ctx, s, res.wanted)
}

// channelEnabled reads the programmes of a channel that was enabled.
func (m *Mapping) channelEnabled(ctx context.Context, channelID int64) {
	s := m.service()
	if s == nil {
		return
	}
	e, err := s.read.GetLiveChannelEPG(ctx, channelID)
	if err != nil || e.Mode == mapNone || !e.SourceID.Valid {
		return
	}
	if err := s.Reimport(ctx, e.SourceID.Int64); err != nil {
		s.log.WarnContext(ctx, "live epg reimport of an enabled channel", "channel_id", channelID, "err", err)
	}
}

// mapReimport reads the cached files of the sources again (their wanted channels changed).
func mapReimport(ctx context.Context, s *Service, sources map[int64]bool) error {
	ids := make([]int64, 0, len(sources))
	for id := range sources {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		if err := s.Reimport(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// mapSource is an EPG source as the mapping sees it.
type mapSource struct {
	liveq.LiveEpgSource
	// cutoff: an EPG channel last seen at or after it was in the last import of the source; -1:
	// the source has no EPG channels (never imported, or epg.db rebuilt), nothing is orphaned.
	cutoff int64
	byKey  map[string][]*mapEPG // current EPG channels by their folded id
}

// mapEPG is an EPG channel of epg.db.
type mapEPG struct {
	id, source int64
	xmltvID    string
	key        string // the id trimmed and in lower case (09 5.1)
	names      []string
	cores      []string // the names folded for the comparison (mapNorm)
	country    string
	lastSeen   int64
	current    bool
}

// mapChannel is a channel with its mapping and the ids of its entries.
type mapChannel struct {
	row     liveq.ListLiveEPGMapChannelsRow
	streams []liveq.ListLiveEPGMapStreamsRow
	keys    map[string]bool // the folded tvg-ids of its entries
}

func (c *mapChannel) mapped() bool { return c.row.Mode.Valid }

// listShift is the tvg-shift of the first entry that names one (Z-11).
func (c *mapChannel) listShift() (int64, string) {
	for _, s := range c.streams {
		if s.TvgShiftMinutes.Valid {
			return s.TvgShiftMinutes.Int64, mapShiftList
		}
	}
	return 0, mapShiftNone
}

// mapState is everything one mapping run reads.
type mapState struct {
	sources  []*mapSource // by position
	byID     map[int64]*mapSource
	epgs     []*mapEPG
	channels []*mapChannel
}

func mapKey(id string) string { return strings.ToLower(strings.TrimSpace(id)) }

// load reads the EPG sources, the EPG channels and the channels. importing is the source whose
// import runs now (0: none): its EPG channels of this run are those seen since the run started.
func (m *Mapping) load(ctx context.Context, s *Service, importing int64) (*mapState, error) {
	srcs, err := s.read.ListLiveEPGSources(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live epg sources: %w", err)
	}
	st := &mapState{byID: map[int64]*mapSource{}}
	for _, r := range srcs {
		ms := &mapSource{LiveEpgSource: r, cutoff: -1, byKey: map[string][]*mapEPG{}}
		st.sources = append(st.sources, ms)
		st.byID[r.ID] = ms
	}
	db, err := s.file()
	if err != nil {
		return nil, err
	}
	rows, err := epgq.New(db.Read).MapChannels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live epg channels: %w", err)
	}
	for _, r := range rows {
		ms := st.byID[r.SourceID]
		if ms == nil {
			continue // a deleted source whose data the cleanup removes
		}
		if importing == 0 || r.SourceID != importing {
			ms.cutoff = max(ms.cutoff, r.LastSeenAt)
		}
		e := &mapEPG{id: r.ID, source: r.SourceID, xmltvID: r.XmltvID, key: mapKey(r.XmltvID), lastSeen: r.LastSeenAt}
		_ = json.Unmarshal([]byte(r.DisplayNames), &e.names)
		for _, n := range e.names {
			core, country := mapNorm(n)
			if core != "" {
				e.cores = append(e.cores, core)
			}
			if e.country == "" {
				e.country = country
			}
		}
		if e.country == "" {
			e.country = mapIDCountry(r.XmltvID)
		}
		st.epgs = append(st.epgs, e)
	}
	if ms := st.byID[importing]; ms != nil {
		ms.cutoff = ms.LastAttemptAt.Int64
		if !ms.LastAttemptAt.Valid {
			ms.cutoff = 0
		}
	}
	for _, e := range st.epgs {
		ms := st.byID[e.source]
		if ms == nil || ms.cutoff < 0 {
			continue
		}
		e.current = e.lastSeen >= ms.cutoff
		if e.current {
			ms.byKey[e.key] = append(ms.byKey[e.key], e)
		}
	}
	chans, err := s.read.ListLiveEPGMapChannels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live channels: %w", err)
	}
	streams, err := s.read.ListLiveEPGMapStreams(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live streams: %w", err)
	}
	byChannel := map[int64][]liveq.ListLiveEPGMapStreamsRow{}
	for _, r := range streams {
		byChannel[r.ChannelID] = append(byChannel[r.ChannelID], r)
	}
	for _, r := range chans {
		c := &mapChannel{row: r, streams: byChannel[r.ID], keys: map[string]bool{}}
		for _, st := range c.streams {
			if k := mapKey(st.TvgID.String); k != "" {
				c.keys[k] = true
			}
		}
		st.channels = append(st.channels, c)
	}
	return st, nil
}

// mapTarget is the EPG channel of an automatic mapping.
type mapTarget struct {
	source  int64
	xmltvID string
	reason  string
}

// target finds the EPG channel of a channel by an id (09 5.1 steps 1 and 2); ok false: none.
func (st *mapState) target(c *mapChannel) (mapTarget, bool) {
	// Step 1: the Xtream id of an Xtream entry in the xmltv.php of its own source.
	for _, e := range c.streams {
		k := mapKey(e.TvgID.String)
		if e.SourceKind != kindXtream || k == "" {
			continue
		}
		for _, ms := range st.sources {
			if ms.Enabled != 1 || ms.Kind != kindXtream || ms.InputSourceID.Int64 != e.SourceID {
				continue
			}
			if hits := ms.byKey[k]; len(hits) == 1 {
				return mapTarget{source: ms.ID, xmltvID: hits[0].xmltvID, reason: mapReasonXtream}, true
			}
		}
	}
	// Step 2: the tvg-id in the first source with exactly one hit.
	if len(c.keys) == 0 {
		return mapTarget{}, false
	}
	keys := make([]string, 0, len(c.keys))
	for k := range c.keys {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, ms := range st.sources {
		if ms.Enabled != 1 {
			continue
		}
		var hit *mapEPG
		n := 0
		for _, k := range keys {
			for _, e := range ms.byKey[k] {
				if hit == nil || hit.id != e.id {
					n++
					hit = e
				}
			}
		}
		if n == 1 {
			return mapTarget{source: ms.ID, xmltvID: hit.xmltvID, reason: mapReasonTvg}, true
		}
	}
	return mapTarget{}, false
}

// mapRun is what one run changed.
type mapRun struct {
	mapped, remaining int
	wanted            map[int64]bool // sources with a new mapping of an enabled channel
}

// run is one automatic mapping over every channel and the suggestions of every channel without a
// mapping (09 5.2: new channels, changed ids, orphaned automatic mappings, no mapping).
// importing is the source whose import runs (its current EPG channels are those of this run);
// orphanOf the source whose import was just applied, whose mappings become orphaned or not.
func (m *Mapping) run(ctx context.Context, s *Service, importing, orphanOf int64) (mapRun, error) {
	st, err := m.load(ctx, s, importing)
	if err != nil {
		return mapRun{}, err
	}
	res := mapRun{wanted: map[int64]bool{}}
	now := s.nowMs()
	type change struct {
		c *mapChannel
		t mapTarget
	}
	var orphan, back []int64
	var changes []change
	for _, c := range st.channels {
		r := c.row
		orphaned := r.OrphanedSince.Valid
		if r.Mode.Valid && r.Mode.String != mapNone && r.SourceID.Valid && r.SourceID.Int64 == orphanOf {
			if ms := st.byID[r.SourceID.Int64]; ms != nil && ms.cutoff >= 0 {
				seen := false
				for _, e := range ms.byKey[mapKey(r.XmltvID.String)] {
					if e.xmltvID == r.XmltvID.String {
						seen = true
					}
				}
				switch {
				case !seen && !orphaned:
					orphan, orphaned = append(orphan, r.ID), true
				case seen && orphaned:
					back, orphaned = append(back, r.ID), false
				}
			}
		}
		if r.Mode.Valid && (r.Mode.String != mapAuto || (!orphaned && c.keys[mapKey(r.XmltvID.String)])) {
			continue // manual, «bewusst ohne», or an automatic mapping that works (stability)
		}
		t, ok := st.target(c)
		if !ok || (r.Mode.Valid && r.SourceID.Int64 == t.source && r.XmltvID.String == t.xmltvID && r.Reason.String == t.reason) {
			continue
		}
		changes = append(changes, change{c, t})
	}
	err = s.inTx(ctx, func(q *liveq.Queries) error {
		for _, id := range orphan {
			if _, err := q.MarkLiveChannelEPGOrphaned(ctx, liveq.MarkLiveChannelEPGOrphanedParams{Now: nullInt(now, true), ChannelID: id}); err != nil {
				return fmt.Errorf("orphan live epg mapping: %w", err)
			}
		}
		for _, id := range back {
			if _, err := q.ClearLiveChannelEPGOrphaned(ctx, liveq.ClearLiveChannelEPGOrphanedParams{Now: now, ChannelID: id}); err != nil {
				return fmt.Errorf("live epg mapping back: %w", err)
			}
		}
		for _, ch := range changes {
			shift, origin := ch.c.listShift()
			n, err := q.SetLiveChannelEPGAuto(ctx, liveq.SetLiveChannelEPGAutoParams{Reason: nullString(ch.t.reason),
				SourceID: nullInt(ch.t.source, true), XmltvID: nullString(ch.t.xmltvID), ShiftMinutes: shift, ShiftOrigin: origin,
				Now: now, ChannelID: ch.c.row.ID})
			if err != nil {
				return fmt.Errorf("map live channel: %w", err)
			}
			if n == 0 {
				continue // mapped by hand or deleted in between
			}
			res.mapped++
			if !ch.c.row.Mode.Valid {
				ch.c.row.Mode = nullString(mapAuto)
			}
			if ch.c.row.Enabled == 1 {
				res.wanted[ch.t.source] = true
			}
		}
		return nil
	})
	if err != nil {
		return mapRun{}, err
	}
	var open []*mapChannel
	for _, c := range st.channels {
		if !c.mapped() {
			open = append(open, c)
		}
	}
	res.remaining = len(open)
	if err := mapSuggest(ctx, s, st, open); err != nil {
		return mapRun{}, err
	}
	if len(orphan)+len(back)+res.mapped > 0 {
		s.log.InfoContext(ctx, "live epg channels mapped", "epg_source_id", importing, "mapped", res.mapped,
			"orphaned", len(orphan), "back", len(back), "without", res.remaining)
	}
	return res, nil
}

// mapSuggestion is one suggestion by name.
type mapSuggestion struct {
	epg    *mapEPG
	rank   int
	reason string
}

// suggest computes the suggestions of the channels without a mapping again (09 5.1 steps 3 to 5)
// and replaces epg_suggestions. A suggestion never maps a channel (E-28-26 (a)).
func mapSuggest(ctx context.Context, s *Service, st *mapState, open []*mapChannel) error {
	exact := map[string][]*mapEPG{}
	trigrams := map[string][]*mapEPG{}
	for _, e := range st.epgs {
		if ms := st.byID[e.source]; !e.current || ms == nil || ms.Enabled != 1 {
			continue
		}
		seen := map[string]bool{}
		for _, core := range e.cores {
			if !seen[core] {
				seen[core] = true
				exact[core] = append(exact[core], e)
			}
		}
		grams := map[string]bool{}
		for _, core := range e.cores {
			for g := range mapTrigrams(core) {
				grams[g] = true
			}
		}
		for g := range grams {
			trigrams[g] = append(trigrams[g], e)
		}
	}
	all := map[int64][]mapSuggestion{}
	for _, c := range open {
		core, country := mapNorm(c.row.Name)
		if core == "" {
			continue
		}
		if c.row.Country.Valid {
			country = strings.ToLower(c.row.Country.String)
		}
		var list []mapSuggestion
		if cands := exact[core]; len(cands) > 0 {
			if len(cands) == 1 && !mapCountryClash(country, cands[0].country) {
				list = []mapSuggestion{{cands[0], mapRankUnique, "name_unique"}}
			} else {
				for _, e := range cands {
					list = append(list, mapSuggestion{e, mapRankMulti, "name_multi"})
				}
			}
		} else {
			list = mapSimilar(core, trigrams)
		}
		if len(list) > mapSuggestMax {
			list = list[:mapSuggestMax]
		}
		if len(list) > 0 {
			all[c.row.ID] = list
		}
	}
	return s.epgTx(ctx, func(q *epgq.Queries) error {
		if err := q.MapClearSuggestions(ctx); err != nil {
			return fmt.Errorf("clear live epg suggestions: %w", err)
		}
		for channelID, list := range all {
			for _, g := range list {
				if err := q.MapInsertSuggestion(ctx, epgq.MapInsertSuggestionParams{ChannelID: channelID, EpgChannelID: g.epg.id,
					Rank: int64(g.rank), Reason: g.reason}); err != nil {
					return fmt.Errorf("store live epg suggestion: %w", err)
				}
			}
		}
		return nil
	})
}

// mapSimilar are the EPG channels with a similar name (trigram similarity at least 0.6, rank 50
// to 69), best first.
func mapSimilar(core string, trigrams map[string][]*mapEPG) []mapSuggestion {
	mine := mapTrigrams(core)
	shared := map[*mapEPG]bool{}
	for g := range mine {
		if list := trigrams[g]; len(list) <= mapTrigramCap {
			for _, e := range list {
				shared[e] = true
			}
		}
	}
	type scored struct {
		e   *mapEPG
		sim float64
	}
	var out []scored
	for e := range shared {
		best := 0.0
		for _, other := range e.cores {
			theirs := mapTrigrams(other)
			common := 0
			for g := range mine {
				if theirs[g] {
					common++
				}
			}
			if union := len(mine) + len(theirs) - common; union > 0 {
				best = max(best, float64(common)/float64(union))
			}
		}
		if best >= mapSimilarFloor && best < 1 {
			out = append(out, scored{e, best})
		}
	}
	slices.SortFunc(out, func(a, b scored) int {
		if c := cmp.Compare(b.sim, a.sim); c != 0 {
			return c
		}
		return cmp.Compare(a.e.id, b.e.id)
	})
	list := make([]mapSuggestion, 0, min(len(out), mapSuggestMax))
	for _, s := range out[:min(len(out), mapSuggestMax)] {
		rank := mapRankSimilar + int((s.sim-mapSimilarFloor)/(1-mapSimilarFloor)*19)
		list = append(list, mapSuggestion{s.e, min(rank, mapRankMulti-1), "name_similar"})
	}
	return list
}

// mapTrigrams are the trigrams of a folded name, padded with a space at both ends.
func mapTrigrams(core string) map[string]bool {
	r := []rune(" " + core + " ")
	out := make(map[string]bool, len(r))
	for i := 0; i+3 <= len(r); i++ {
		out[string(r[i:i+3])] = true
	}
	return out
}

// Folding of names for the comparison only (09 5.1, R4 §3.2): NFKD without accents, lower case,
// brackets and punctuation as spaces, the quality marks as own words removed; a country or group
// prefix (DE:, |CH|, CH |) is split off as a feature of its own. Numbers and words like +1, tv and
// channel stay: RTL 2 is not RTL.
var (
	mapPrefix  = regexp.MustCompile(`^\s*\|?\s*([A-Za-z]{2})\s*[|:]\s*`)
	mapIDLand  = regexp.MustCompile(`\.([A-Za-z]{2})$`)
	mapQuality = map[string]bool{"hd": true, "fhd": true, "uhd": true, "4k": true, "sd": true, "hevc": true, "h265": true,
		"raw": true, "50fps": true}
)

func mapNorm(s string) (core, country string) {
	if m := mapPrefix.FindStringSubmatch(s); m != nil {
		country, s = strings.ToLower(m[1]), s[len(m[0]):]
	}
	var b strings.Builder
	for _, r := range norm.NFKD.String(s) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '+':
			b.WriteRune(unicode.ToLower(r))
		default:
			b.WriteByte(' ')
		}
	}
	words := strings.Fields(b.String())
	words = slices.DeleteFunc(words, func(w string) bool { return mapQuality[w] })
	return strings.Join(words, " "), mapLand(country)
}

// mapIDCountry is the country of an XMLTV id like name.ch.
func mapIDCountry(id string) string {
	if m := mapIDLand.FindStringSubmatch(strings.TrimSpace(id)); m != nil {
		return mapLand(strings.ToLower(m[1]))
	}
	return ""
}

func mapLand(c string) string {
	if c == "uk" {
		return "gb"
	}
	return c
}

// mapCountryClash: both countries are known and differ.
func mapCountryClash(a, b string) bool { return a != "" && b != "" && a != b }

// EPGMappings answers one page of LA-11 (listLiveEpgMappings): every channel that is no tombstone
// with its mode; the counts ignore the filter of the modes.
func (m *Mapping) EPGMappings(ctx context.Context, q model.LiveEPGMappingQuery) (model.LiveEPGMappingPage, error) {
	s := m.service()
	if s == nil {
		return model.LiveEPGMappingPage{}, errNotAttached
	}
	chans, err := s.read.ListLiveEPGMapChannels(ctx)
	if err != nil {
		return model.LiveEPGMappingPage{}, fmt.Errorf("list live channels: %w", err)
	}
	db, err := s.file()
	if err != nil {
		return model.LiveEPGMappingPage{}, err
	}
	sugg, err := epgq.New(db.Read).MapSuggestedChannels(ctx)
	if err != nil {
		return model.LiveEPGMappingPage{}, fmt.Errorf("list live epg suggestions: %w", err)
	}
	suggested := map[int64]bool{}
	for _, r := range sugg {
		suggested[r.ChannelID] = true
	}
	modes := map[string]bool{}
	for _, md := range q.Modes {
		modes[md] = true
	}
	needle := xmltv.NormTitle(strings.TrimSpace(q.Q))
	out := model.LiveEPGMappingPage{Items: []model.LiveEPGMapping{}, Offset: q.Offset}
	var page []liveq.ListLiveEPGMapChannelsRow
	for _, r := range chans {
		md := mapModeOf(r, suggested[r.ID])
		c := &out.Counts
		c.All++
		switch md {
		case mapAuto:
			c.Auto++
		case mapSuggested:
			c.Suggested++
		case mapManual:
			c.Manual++
		case mapMissing:
			c.Missing++
		case mapNone:
			c.None++
		case mapOrphaned:
			c.Orphaned++
		}
		if len(modes) > 0 && !modes[md] {
			continue
		}
		if needle != "" && !strings.Contains(xmltv.NormTitle(r.Name), needle) &&
			(!r.Number.Valid || strconv.FormatInt(r.Number.Int64, 10) != strings.TrimSpace(q.Q)) {
			continue
		}
		if out.Total >= q.Offset && (q.Limit <= 0 || len(page) < q.Limit) {
			page = append(page, r)
		}
		out.Total++
	}
	items, err := m.details(ctx, s, page, suggested)
	if err != nil {
		return model.LiveEPGMappingPage{}, err
	}
	out.Items = items
	return out, nil
}

// mapModeOf is the mode of a channel in LA-11.
func mapModeOf(r liveq.ListLiveEPGMapChannelsRow, suggested bool) string {
	switch {
	case !r.Mode.Valid && suggested:
		return mapSuggested
	case !r.Mode.Valid:
		return mapMissing
	case r.Mode.String != mapNone && r.OrphanedSince.Valid:
		return mapOrphaned
	}
	return r.Mode.String
}

// details fills the rows of a page: names of the sources and EPG channels, «Programmdaten bis»,
// the preview with the shift of the mapping and the suggestions.
func (m *Mapping) details(ctx context.Context, s *Service, rows []liveq.ListLiveEPGMapChannelsRow, suggested map[int64]bool) ([]model.LiveEPGMapping, error) {
	out := make([]model.LiveEPGMapping, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	names, err := m.sourceNames(ctx, s)
	if err != nil {
		return nil, err
	}
	db, err := s.file()
	if err != nil {
		return nil, err
	}
	eq := epgq.New(db.Read)
	keys, err := eq.MapChannels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live epg channels: %w", err)
	}
	type key struct {
		source int64
		id     string
	}
	epgOf := map[key]epgq.MapChannelsRow{}
	for _, r := range keys {
		epgOf[key{r.SourceID, r.XmltvID}] = r
	}
	var want []int64
	for _, r := range rows {
		if !r.Mode.Valid && suggested[r.ID] {
			want = append(want, r.ID)
		}
	}
	suggs := map[int64][]model.LiveEPGSuggestion{}
	if len(want) > 0 {
		list, err := eq.MapSuggestionsOf(ctx, want)
		if err != nil {
			return nil, fmt.Errorf("list live epg suggestions: %w", err)
		}
		for _, g := range list {
			if len(suggs[g.ChannelID]) < mapSuggestMax {
				suggs[g.ChannelID] = append(suggs[g.ChannelID], model.LiveEPGSuggestion{EPGSourceID: g.SourceID,
					SourceName: names[g.SourceID], XMLTVID: g.XmltvID, DisplayName: mapFirstName(g.DisplayNames, g.XmltvID), Rank: int(g.Rank)})
			}
		}
	}
	now := s.nowMs()
	for _, r := range rows {
		item := model.LiveEPGMapping{ChannelID: r.ID, ChannelNumber: int(r.Number.Int64), ChannelName: r.Name, Enabled: r.Enabled == 1}
		if r.LogoState == "ok" || r.LogoState == "queued" {
			item.LogoHash = r.LogoHash.String
		}
		st := &item.LiveEPGMappingState
		st.Mode = mapModeOf(r, suggested[r.ID])
		st.Suggestions = suggs[r.ID]
		if r.Mode.Valid {
			st.Reason, st.ShiftMinutes, st.ShiftOrigin = r.Reason.String, int(r.ShiftMinutes.Int64), r.ShiftOrigin.String
			if r.OrphanedSince.Valid {
				st.OrphanedSince = time.UnixMilli(r.OrphanedSince.Int64)
			}
		}
		if r.SourceID.Valid {
			st.EPGSourceID, st.SourceName, st.XMLTVID = r.SourceID.Int64, names[r.SourceID.Int64], r.XmltvID.String
			if e, ok := epgOf[key{r.SourceID.Int64, r.XmltvID.String}]; ok {
				st.DisplayName = mapFirstName(e.DisplayNames, "")
				if err := m.preview(ctx, eq, st, e.ID, r.ShiftMinutes.Int64*60_000, now); err != nil {
					return nil, err
				}
			}
		}
		out = append(out, item)
	}
	return out, nil
}

// preview fills «Programmdaten bis» and the preview of a mapped channel (shift in ms).
func (m *Mapping) preview(ctx context.Context, eq *epgq.Queries, st *model.LiveEPGMappingState, epgID, shift, now int64) error {
	until, err := eq.MapUntil(ctx, epgID)
	if err != nil {
		return fmt.Errorf("live epg until: %w", err)
	}
	if until > 0 {
		st.Until = time.UnixMilli(until + shift)
	}
	list, err := eq.MapPreview(ctx, epgq.MapPreviewParams{EpgChannelID: epgID, NowUtc: now - shift, Lim: mapPreviewMax})
	if err != nil {
		return fmt.Errorf("live epg preview: %w", err)
	}
	st.Preview = mapPreviews(list, shift)
	return nil
}

func mapPreviews(list []epgq.MapPreviewRow, shift int64) []model.LiveEPGProgrammePreview {
	if len(list) == 0 {
		return nil
	}
	out := make([]model.LiveEPGProgrammePreview, 0, len(list))
	for _, p := range list {
		pv := model.LiveEPGProgrammePreview{Title: p.Title, Start: time.UnixMilli(p.StartUtc + shift)}
		if p.StopUtc.Valid {
			pv.Stop = time.UnixMilli(p.StopUtc.Int64 + shift)
		}
		out = append(out, pv)
	}
	return out
}

// mapFirstName is the first display name of an EPG channel, else def.
func mapFirstName(raw, def string) string {
	var names []string
	if json.Unmarshal([]byte(raw), &names) == nil && len(names) > 0 && names[0] != "" {
		return names[0]
	}
	return def
}

func (m *Mapping) sourceNames(ctx context.Context, s *Service) (map[int64]string, error) {
	srcs, err := s.read.ListLiveEPGSources(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live epg sources: %w", err)
	}
	out := make(map[int64]string, len(srcs))
	for _, r := range srcs {
		out[r.ID] = r.Name
	}
	return out, nil
}

// mappingOf is the row of LA-11 of one channel.
func (m *Mapping) mappingOf(ctx context.Context, s *Service, channelID int64) (model.LiveEPGMapping, error) {
	chans, err := s.read.ListLiveEPGMapChannels(ctx)
	if err != nil {
		return model.LiveEPGMapping{}, fmt.Errorf("list live channels: %w", err)
	}
	for _, r := range chans {
		if r.ID != channelID {
			continue
		}
		suggested := map[int64]bool{}
		if !r.Mode.Valid {
			db, err := s.file()
			if err != nil {
				return model.LiveEPGMapping{}, err
			}
			list, err := epgq.New(db.Read).MapSuggestionsOf(ctx, []int64{channelID})
			if err != nil {
				return model.LiveEPGMapping{}, fmt.Errorf("list live epg suggestions: %w", err)
			}
			suggested[channelID] = len(list) > 0
		}
		items, err := m.details(ctx, s, []liveq.ListLiveEPGMapChannelsRow{r}, suggested)
		if err != nil {
			return model.LiveEPGMapping{}, err
		}
		return items[0], nil
	}
	return model.LiveEPGMapping{}, model.ErrNotFound
}

// SetEPGMapping maps a channel by hand or marks it «bewusst ohne» (setLiveEpgMapping, 09 5.3):
// mode manual from now on; the automatic mapping never touches it again.
func (m *Mapping) SetEPGMapping(ctx context.Context, channelID int64, w model.LiveEPGMappingWrite) (model.LiveEPGMapping, error) {
	s := m.service()
	if s == nil {
		return model.LiveEPGMapping{}, errNotAttached
	}
	ch, err := s.read.GetLiveChannel(ctx, channelID)
	if err != nil {
		return model.LiveEPGMapping{}, notFound(err)
	}
	cur, err := s.read.GetLiveChannelEPG(ctx, channelID)
	have := err == nil
	if err != nil && !errors.Is(notFound(err), model.ErrNotFound) {
		return model.LiveEPGMapping{}, fmt.Errorf("get live epg mapping: %w", err)
	}
	var verr *model.ValidationError
	p := liveq.SetLiveChannelEPGManualParams{Mode: w.Mode, Reason: nullString(mapReasonAdmin), ChannelID: channelID, Now: s.nowMs()}
	// The shift: given (manual only), else the one the mapping has, else the one of the list.
	c := &mapChannel{}
	if streams, err := s.read.ListLiveEPGMapStreams(ctx); err == nil {
		for _, r := range streams {
			if r.ChannelID == channelID {
				c.streams = append(c.streams, r)
			}
		}
	} else {
		return model.LiveEPGMapping{}, fmt.Errorf("list live streams: %w", err)
	}
	p.ShiftMinutes, p.ShiftOrigin = c.listShift()
	if have {
		p.ShiftMinutes, p.ShiftOrigin = cur.ShiftMinutes, cur.ShiftOrigin
	}
	switch w.Mode {
	case mapManual:
		switch {
		case w.EPGSourceID == nil:
			verr = verr.Add("epgSourceId", "required")
		case w.XMLTVID == nil || strings.TrimSpace(*w.XMLTVID) == "":
			verr = verr.Add("xmltvId", "required")
		default:
			id, code := m.epgChannel(ctx, s, *w.EPGSourceID, *w.XMLTVID)
			if code != "" {
				field := "xmltvId"
				if code == "source" {
					field, code = "epgSourceId", "not_found"
				}
				verr = verr.Add(field, code)
			}
			p.SourceID, p.XmltvID = nullInt(*w.EPGSourceID, true), nullString(id)
		}
		if w.ShiftMinutes != nil {
			if *w.ShiftMinutes < -maxShiftMinutes || *w.ShiftMinutes > maxShiftMinutes {
				verr = verr.Add("shiftMinutes", "invalid")
			}
			p.ShiftMinutes, p.ShiftOrigin = int64(*w.ShiftMinutes), mapShiftAdmin
		}
	case mapNone: // epgSourceId, xmltvId and shiftMinutes belong to manual only
	default:
		verr = verr.Add("mode", "invalid")
	}
	if verr != nil {
		return model.LiveEPGMapping{}, verr
	}
	var n int64
	if err := s.inTx(ctx, func(q *liveq.Queries) error {
		var err error
		n, err = q.SetLiveChannelEPGManual(ctx, p)
		return err
	}); err != nil {
		return model.LiveEPGMapping{}, fmt.Errorf("set live epg mapping: %w", err)
	}
	if n == 0 {
		return model.LiveEPGMapping{}, model.ErrNotFound // a tombstone in between
	}
	changed := !have || cur.Mode != p.Mode || cur.SourceID != p.SourceID || cur.XmltvID != p.XmltvID || cur.OrphanedSince.Valid
	if w.Mode == mapManual && ch.Enabled == 1 && changed {
		if err := s.Reimport(ctx, p.SourceID.Int64); err != nil {
			return model.LiveEPGMapping{}, err
		}
	}
	s.log.InfoContext(ctx, "live epg mapping set", "channel_id", channelID, "mode", w.Mode, "epg_source_id", p.SourceID.Int64)
	s.mappingChanged(ctx, p.SourceID.Int64)
	return m.mappingOf(ctx, s, channelID)
}

// epgChannel finds the XMLTV id of an EPG channel of a source: the exact text, else the one id
// that is the same without regard to case and surrounding spaces. code: "source" for an unknown
// source, not_found for an unknown EPG channel.
func (m *Mapping) epgChannel(ctx context.Context, s *Service, sourceID int64, xmltvID string) (string, string) {
	if _, err := s.read.GetLiveEPGSource(ctx, sourceID); err != nil {
		return "", "source"
	}
	db, err := s.file()
	if err != nil {
		return "", "not_found"
	}
	rows, err := epgq.New(db.Read).ImpListChannels(ctx, sourceID)
	if err != nil {
		return "", "not_found"
	}
	var found []string
	for _, r := range rows {
		if r.XmltvID == xmltvID {
			return xmltvID, ""
		}
		if mapKey(r.XmltvID) == mapKey(xmltvID) {
			found = append(found, r.XmltvID)
		}
	}
	if len(found) == 1 {
		return found[0], ""
	}
	return "", "not_found"
}

// RemoveEPGMapping removes the mapping of a channel (removeLiveEpgMapping, idempotent): the
// channel is without a mapping, so the next automatic mapping may map it again; «bewusst ohne»
// keeps it without one.
func (m *Mapping) RemoveEPGMapping(ctx context.Context, channelID int64) error {
	s := m.service()
	if s == nil {
		return errNotAttached
	}
	if _, err := s.read.GetLiveChannel(ctx, channelID); err != nil {
		return notFound(err)
	}
	if err := s.inTx(ctx, func(q *liveq.Queries) error { return q.DeleteLiveChannelEPG(ctx, channelID) }); err != nil {
		return fmt.Errorf("remove live epg mapping: %w", err)
	}
	s.log.InfoContext(ctx, "live epg mapping removed", "channel_id", channelID)
	s.mappingChanged(ctx, 0)
	return nil
}

// AcceptEPGSuggestions turns the best suggestion of each channel into a manual mapping (reason
// suggestion): of the channels given, or with AllRank 90 of every channel whose best suggestion
// is the one EPG channel with its name («Alle sicheren übernehmen», E-28-26 (a)). A channel that
// has a mapping by now or no suggestion is left out; the answer counts the mapped ones.
func (m *Mapping) AcceptEPGSuggestions(ctx context.Context, a model.LiveEPGSuggestionAccept) (int, error) {
	s := m.service()
	if s == nil {
		return 0, errNotAttached
	}
	db, err := s.file()
	if err != nil {
		return 0, err
	}
	eq := epgq.New(db.Read)
	ids := a.ChannelIDs
	if a.AllRank != 0 {
		if a.AllRank != mapRankUnique {
			return 0, (&model.ValidationError{}).Add("allRank", "invalid")
		}
		list, err := eq.MapSuggestedChannels(ctx)
		if err != nil {
			return 0, fmt.Errorf("list live epg suggestions: %w", err)
		}
		ids = nil
		for _, r := range list {
			if r.Best == mapRankUnique {
				ids = append(ids, r.ChannelID)
			}
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	list, err := eq.MapSuggestionsOf(ctx, ids)
	if err != nil {
		return 0, fmt.Errorf("list live epg suggestions: %w", err)
	}
	best := map[int64]epgq.MapSuggestionsOfRow{}
	for _, g := range list {
		if _, ok := best[g.ChannelID]; !ok && (a.AllRank == 0 || g.Rank == mapRankUnique) {
			best[g.ChannelID] = g // ordered best first
		}
	}
	streams, err := s.read.ListLiveEPGMapStreams(ctx)
	if err != nil {
		return 0, fmt.Errorf("list live streams: %w", err)
	}
	chans := map[int64]*mapChannel{}
	for _, r := range streams {
		if _, ok := best[r.ChannelID]; ok {
			c := chans[r.ChannelID]
			if c == nil {
				c = &mapChannel{}
				chans[r.ChannelID] = c
			}
			c.streams = append(c.streams, r)
		}
	}
	enabled := map[int64]bool{}
	if rows, err := s.read.ListLiveEPGMapChannels(ctx); err == nil {
		for _, r := range rows {
			enabled[r.ID] = r.Enabled == 1
		}
	} else {
		return 0, fmt.Errorf("list live channels: %w", err)
	}
	accepted, wanted := 0, map[int64]bool{}
	now := s.nowMs()
	err = s.inTx(ctx, func(q *liveq.Queries) error {
		for _, id := range ids {
			g, ok := best[id]
			if !ok {
				continue
			}
			c := chans[id]
			if c == nil {
				c = &mapChannel{}
			}
			shift, origin := c.listShift()
			n, err := q.AcceptLiveChannelEPGSuggestion(ctx, liveq.AcceptLiveChannelEPGSuggestionParams{SourceID: nullInt(g.SourceID, true),
				XmltvID: nullString(g.XmltvID), ShiftMinutes: shift, ShiftOrigin: origin, Now: now, ChannelID: id})
			if err != nil {
				return fmt.Errorf("accept live epg suggestion: %w", err)
			}
			if n > 0 {
				accepted++
				if enabled[id] {
					wanted[g.SourceID] = true
				}
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	s.log.InfoContext(ctx, "live epg suggestions accepted", "accepted", accepted, "all_rank", a.AllRank)
	if accepted > 0 {
		s.mappingChanged(ctx, 0)
	}
	return accepted, mapReimport(ctx, s, wanted)
}

// SearchEPGChannels searches the EPG channels of every source by id and name for the manual
// mapping (searchLiveEpgChannels), each with its next two programmes as the source has them.
func (m *Mapping) SearchEPGChannels(ctx context.Context, q string, limit int) ([]model.LiveEPGChannel, error) {
	s := m.service()
	if s == nil {
		return nil, errNotAttached
	}
	q = strings.TrimSpace(q)
	folded := xmltv.NormTitle(q)
	if folded == "" {
		folded = "\x00" // no name matches; the id and the names may
	}
	db, err := s.file()
	if err != nil {
		return nil, err
	}
	eq := epgq.New(db.Read)
	rows, err := eq.MapSearchChannels(ctx, epgq.MapSearchChannelsParams{Folded: folded, Needle: strings.ToLower(q), Lim: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("search live epg channels: %w", err)
	}
	names, err := m.sourceNames(ctx, s)
	if err != nil {
		return nil, err
	}
	now := s.nowMs()
	out := make([]model.LiveEPGChannel, 0, len(rows))
	for _, r := range rows {
		name, ok := names[r.SourceID]
		if !ok {
			continue
		}
		next, err := eq.MapPreview(ctx, epgq.MapPreviewParams{EpgChannelID: r.ID, NowUtc: now, Lim: mapNextMax})
		if err != nil {
			return nil, fmt.Errorf("live epg preview: %w", err)
		}
		out = append(out, model.LiveEPGChannel{EPGSourceID: r.SourceID, SourceName: name, XMLTVID: r.XmltvID,
			DisplayName: mapFirstName(r.DisplayNames, r.XmltvID), Next: mapPreviews(next, 0)})
	}
	return out, nil
}
