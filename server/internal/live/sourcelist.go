package live

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live/logo"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The channel list of a source in the administration (concept 31 package 14.3, ADR 0061; concept 34,
// ADR 0063): its state in memory for the tiles (tiles.go) and the suggestions, and taking channels out
// of television.
//
// Reading 25 000 entries [reasoning, not measured]: one query over the index (source_id, …) reads
// the entries of a source into compact values (listEntry); search, filter and the page are one pass
// in Go. An entry holds two ids and flags and its name, the own name and the lower-case search text
// (about 100 bytes for names of some 30 characters), so roughly 150 bytes, about 4 MB for 25 000
// entries. The state of the source read last stays in memory, marked with list_version and a
// generation of the writes it depends on (sourceListCache), until another source is read, one of them
// changes or 10 minutes pass without a request; otherwise every page while scrolling would read the
// same 25 000 rows again.

const (
	// listPageMax is the longest page (offset and limit as web/src/lib/pagedList.ts); pageOffsetMax
	// the largest offset, far beyond any list (m3u.MaxEntries per source), so offset plus limit
	// never overflows.
	listPageMax   = 100
	pageOffsetMax = 1_000_000
	// prefixMaxLen bounds a prefix of a filter (the contract's maxLength; namePrefix makes two).
	prefixMaxLen = 8
	// listKeep: the state of a source stays this long after its last request.
	listKeep = 10 * time.Minute
	// factsViewers and factsTop: who is watching in at most four rows, other lists of the facts in
	// at most three.
	factsViewers = 4
	factsTop     = 3
)

// Flags of a listEntry.
const (
	entOffered uint8 = 1 << iota
	entNew
	entMissing
	entSourceLogo
)

// listEntry is one entry of a channel list in memory.
type listEntry struct {
	id, channelID int64
	group         int // index into listState.groups
	flags         uint8
	name, own     string
	quality       string
	hay           string // the search text in lower case: name, own name, the channel's groups
}

func (e *listEntry) has(f uint8) bool { return e.flags&f != 0 }

// listGroup is one group of the source in memory; its entries are entries[first:end].
type listGroup struct {
	id         int64
	title      string
	hay        string // the title in lower case
	first, end int
}

// listState is the stored channel list of one source, never changed once built.
type listState struct {
	sourceID, version int64
	gen               uint64
	groups            []listGroup
	entries           []listEntry
	entryIdx          map[int64]int
	tiles             []listTile // tiles.go
}

// sourceListCache holds the state of the source read last (see the head of the file). The state
// depends on the entries and groups of the source (a sync raises list_version) and on the channels
// of its entries: whether there is one, its number, its own name, the names of its viewers' groups.
// Every write of these calls touch after its commit: the apply, the take-out, «Nicht mehr als neu
// zeigen» here, and every write followed by Service.reload (channels, groups, sources), because
// reload touches. The logo job reloads the catalog after each portion through reloadCatalog, which
// does not touch: logo states are not part of the list. A new write of the list's values without a
// reload calls s.list.touch() itself.
type sourceListCache struct {
	mu    sync.Mutex
	st    *listState
	gen   uint64 // counts the writes above; a state read before one is stale
	used  time.Time
	timer *time.Timer
}

// touch drops the state after a write it depends on (see sourceListCache).
func (c *sourceListCache) touch() {
	c.mu.Lock()
	c.gen++
	c.st = nil
	c.mu.Unlock()
}

// expire drops the state after listKeep without a request; it frees the memory without one.
func (c *sourceListCache) expire() {
	c.mu.Lock()
	c.st = nil
	c.mu.Unlock()
}

// touchLocked restarts the timer of expire.
func (c *sourceListCache) touchLocked(now time.Time) {
	c.used = now
	if c.timer == nil {
		c.timer = time.AfterFunc(listKeep, c.expire)
		return
	}
	c.timer.Reset(listKeep)
}

// listHead returns the version of the list of a source: model.ErrNotFound for an unknown source,
// model.ErrLiveNoSourceList for one without a channel list.
func listHead(ctx context.Context, q *liveq.Queries, sourceID int64) (int64, error) {
	if sourceID < 1 {
		return 0, model.ErrNotFound
	}
	head, err := q.GetLiveSourceListHead(ctx, sourceID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return 0, model.ErrNotFound
	case err != nil:
		return 0, fmt.Errorf("live: source list: %w", err)
	case head.Kind != model.LiveSourceList && head.Kind != model.LiveSourceXtream:
		return 0, model.ErrLiveNoSourceList
	}
	return head.ListVersion, nil
}

// listState returns the stored channel list of a source, from memory when it is still current.
func (s *Service) listState(ctx context.Context, sourceID int64) (*listState, error) {
	version, err := listHead(ctx, liveq.New(s.db.Read), sourceID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	c := &s.list
	c.mu.Lock()
	gen, st := c.gen, c.st
	if st != nil && st.sourceID == sourceID && st.version == version && st.gen == gen && now.Sub(c.used) < listKeep {
		c.touchLocked(now)
		c.mu.Unlock()
		return st, nil
	}
	c.mu.Unlock()
	// One read transaction, so groups and entries come from one state.
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("live: begin read: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := liveq.New(tx)
	if version, err = listHead(ctx, q, sourceID); err != nil { // the version of the state read
		return nil, err
	}
	st, err = loadList(ctx, q, sourceID, version)
	if err != nil {
		return nil, err
	}
	st.gen = gen
	c.mu.Lock()
	if c.gen == gen {
		c.st = st
		c.touchLocked(now)
	}
	c.mu.Unlock()
	return st, nil
}

// loadList reads the channel list of a source.
func loadList(ctx context.Context, q *liveq.Queries, sourceID, version int64) (*listState, error) {
	grows, err := q.ListLiveSourceListGroups(ctx, sourceID)
	if err != nil {
		return nil, fmt.Errorf("live: list source groups: %w", err)
	}
	erows, err := q.ListLiveSourceListEntries(ctx, sourceID)
	if err != nil {
		return nil, fmt.Errorf("live: list source entries: %w", err)
	}
	st := &listState{sourceID: sourceID, version: version, groups: make([]listGroup, len(grows)),
		entries: make([]listEntry, len(erows)), entryIdx: make(map[int64]int, len(erows))}
	groupIdx := make(map[int64]int, len(grows))
	for i, r := range grows {
		st.groups[i] = listGroup{id: r.ID, title: r.Title, hay: foldText(r.Title)}
		groupIdx[r.ID] = i
	}
	intern := map[string]string{}
	share := func(v string) string { // qualities repeat: one string each
		if w, ok := intern[v]; ok {
			return w
		}
		intern[v] = v
		return v
	}
	last := -1
	for i, r := range erows {
		g, ok := groupIdx[r.SourceGroupID]
		if !ok { // the foreign key forbids it
			return nil, fmt.Errorf("live: entry %d without its group", r.ID)
		}
		e := listEntry{id: r.ID, channelID: r.ChannelID, group: g, name: r.Name, own: r.OwnName,
			quality: share(r.Quality)}
		for _, f := range []struct {
			on   bool
			flag uint8
		}{{r.ChannelID != 0, entOffered}, {r.IsNew == 1, entNew}, {r.Missing == 1, entMissing},
			{r.SourceLogo == 1, entSourceLogo}} {
			if f.on {
				e.flags |= f.flag
			}
		}
		e.hay = foldText(strings.Join([]string{r.Name, r.OwnName, r.GroupNames}, " "))
		st.entries[i] = e
		st.entryIdx[r.ID] = i
		if g != last { // entries come by group in the order of the groups
			if last >= 0 {
				st.groups[last].end = i
			}
			st.groups[g].first = i
			last = g
		}
	}
	if last >= 0 {
		st.groups[last].end = len(erows)
	}
	st.tiles = st.buildTiles()
	return st, nil
}

func idSet(ids []int64) map[int64]bool {
	out := make(map[int64]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}

// foldText prepares a text of the search, the texts searched and the words typed alike: case folded
// with x/text (so «ß» also matches «ss») and then in NFC, so a name stored decomposed matches a
// word typed composed. Cost by reasoning, not measured: a fold and a normalisation per text are
// linear in its length and allocate like strings.ToLower did, some 100 000 short texts for 25 000
// channels per request.
func foldText(s string) string {
	c := folders.Get().(*cases.Caser)
	defer folders.Put(c)
	return norm.NFC.String(c.String(s))
}

// folders keeps the casers of foldText: building one per text allocates its tables each time, and
// a cases.Caser is not safe for concurrent use, so each call takes one of its own from the pool
// (String resets it). Reasoned, not measured.
var folders = sync.Pool{New: func() any {
	c := cases.Fold()
	return &c
}}

// newCollator returns a collator for the order of names (German rules: «Ö1» before «ZDF»). A
// collator keeps state: one per sort, never shared between goroutines.
func newCollator() *collate.Collator {
	return collate.New(language.German)
}

// listQuery is a parsed search: every word of inc must be in the text, none of exc.
type listQuery struct{ inc, exc []string }

func parseListQuery(q string) listQuery {
	var out listQuery
	words := strings.Fields(foldText(q))
	for _, w := range words[:min(len(words), model.LiveSearchMaxWords)] { // validated before; a bound all the same
		switch {
		case strings.HasPrefix(w, "-") && len(w) > 1:
			out.exc = append(out.exc, w[1:])
		case !strings.HasPrefix(w, "-"):
			out.inc = append(out.inc, w)
		}
	}
	return out
}

func (q listQuery) empty() bool { return len(q.inc) == 0 && len(q.exc) == 0 }

// match: the texts are joined with a space; a word holds none, so it never spans two of them.
func (q listQuery) match(texts ...string) bool {
	in := func(w string) bool {
		for _, t := range texts {
			if strings.Contains(t, w) {
				return true
			}
		}
		return false
	}
	for _, w := range q.inc {
		if !in(w) {
			return false
		}
	}
	for _, w := range q.exc {
		if in(w) {
			return false
		}
	}
	return true
}

func boolStrings(v []bool) []string {
	out := make([]string, 0, len(v))
	for _, b := range v {
		out = append(out, strconv.FormatBool(b))
	}
	return out
}

// validQualities are the qualities derive.go stores.
var validQualities = map[string]bool{"": true, "4K": true, "FHD": true, "HD": true, "SD": true, "HEVC": true}

// validPrefixes: at most LiveFilterValuesMax prefixes of at most prefixMaxLen characters each (the
// contract's maxLength).
func validPrefixes(prefixes []string) bool {
	if len(prefixes) > model.LiveFilterValuesMax {
		return false
	}
	for _, p := range prefixes {
		if utf8.RuneCountInString(p) > prefixMaxLen {
			return false
		}
	}
	return true
}

// validatePage checks offset and limit and returns the limit (0 is listPageMax).
func validatePage(verr *model.ValidationError, offset, limit int) (*model.ValidationError, int) {
	if offset < 0 || offset > pageOffsetMax {
		verr = verr.Add("offset", "invalid_value")
	}
	if limit < 0 || limit > listPageMax {
		verr = verr.Add("limit", "invalid_value")
	}
	if limit == 0 {
		limit = listPageMax
	}
	return verr, limit
}

// asciiLower folds A to Z only, as SQLite's NOCASE does for the names of groups.
func asciiLower(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

// offerList returns the entries ids of a source as offerEntries takes them, in the order of ids.
func offerList(ctx context.Context, q *liveq.Queries, sourceID int64, ids []int64) ([]offerEntry, error) {
	byID := make(map[int64]liveq.ListLiveSourceEntriesForOfferRow, len(ids))
	for part := range slices.Chunk(ids, bulkMax) {
		rows, err := q.ListLiveSourceEntriesForOffer(ctx, liveq.ListLiveSourceEntriesForOfferParams{SourceID: sourceID, Ids: part})
		if err != nil {
			return nil, fmt.Errorf("entries for the offer: %w", err)
		}
		for _, r := range rows {
			byID[r.ID] = r
		}
	}
	out := make([]offerEntry, 0, len(ids))
	for _, id := range ids {
		r, ok := byID[id]
		if !ok {
			continue
		}
		e := offerEntry{EntryID: r.ID, Key: r.SourceKey, Channel: liveq.InsertLiveListChannelParams{
			Name: r.Name, StreamUrlEnc: r.StreamUrlEnc, TvgID: r.TvgID, TvgName: r.TvgName, GroupTitle: nullString(r.GroupTitle),
			LogoUrlEnc: r.LogoUrlEnc, HttpUserAgent: r.HttpUserAgent, HttpReferrer: r.HttpReferrer}}
		if r.Drm == 1 {
			e.Unplayable = sql.NullString{String: model.LiveUnplayableDRM, Valid: true}
		}
		out = append(out, e)
	}
	return out, nil
}

// takeOutRows reads channels by id (unknown ids are left out).
func takeOutRows(ctx context.Context, q *liveq.Queries, ids []int64) ([]liveq.ListLiveTakeOutChannelsRow, error) {
	var out []liveq.ListLiveTakeOutChannelsRow
	for part := range slices.Chunk(ids, bulkMax) {
		rows, err := q.ListLiveTakeOutChannels(ctx, part)
		if err != nil {
			return nil, fmt.Errorf("live: channels to take out: %w", err)
		}
		out = append(out, rows...)
	}
	return out, nil
}

// takeOutTx takes channels out of the offer inside the write transaction of q (20.3.2, «Aus dem
// Angebot nehmen»): the entry keeps the own name and a mapping by hand, the channel row goes and with
// it number, places in groups, keeping warm and the favourites of the profiles. The channel of a
// single address has no channel list and is skipped (20.3.12, point 8). It returns the
// channels taken out, how many were skipped and the sources touched. A list that becomes empty stays.
func takeOutTx(ctx context.Context, q *liveq.Queries, ids []int64) (taken []int64, skipped int, sources []int64, err error) {
	if len(ids) == 0 {
		return nil, 0, nil, nil
	}
	rows, err := takeOutRows(ctx, q, ids)
	if err != nil {
		return nil, 0, nil, err
	}
	seen := map[int64]bool{}
	for _, r := range rows {
		if r.EntryID == 0 {
			skipped++
			continue
		}
		taken = append(taken, r.ID)
		if !seen[r.SourceID] {
			seen[r.SourceID] = true
			sources = append(sources, r.SourceID)
		}
	}
	for part := range slices.Chunk(taken, bulkMax) {
		if err := q.KeepLiveEntryValues(ctx, part); err != nil {
			return nil, 0, nil, fmt.Errorf("keep entry values: %w", err)
		}
		if _, err := q.DeleteLiveOfferedChannels(ctx, part); err != nil {
			return nil, 0, nil, fmt.Errorf("take channels out: %w", err)
		}
	}
	return taken, skipped, sources, nil
}

// removeLogos removes the logo folders of channels taken out, after the commit and without the
// database (20.3.11): a channel that comes back has a new id and fetches its logo again. A folder
// left behind does no harm.
func (s *Service) removeLogos(ctx context.Context, ids []int64) {
	for _, id := range ids {
		if err := logo.Remove(s.o.cacheDir, id); err != nil {
			s.log.WarnContext(ctx, "live logo folder not removed", "channel_id", id, "err", err)
		}
	}
}

// TakeOutChannels takes channels out of the offer («Aus dem Angebot nehmen» under «Alle Kanäle», and the
// take-out of package 14.4 by filter): see takeOutTx. Channels of a single address are skipped and
// counted. With dryRun nothing is stored and the answer carries the facts. Unknown ids are left out.
// After the commit list_version of every source touched goes up, the catalog is reloaded (fetches,
// conversions, keeping warm and pauses of the channels end at once) and their logo folders go.
func (s *Service) TakeOutChannels(ctx context.Context, ids []int64, dryRun bool) (model.LiveTakeOut, error) {
	return s.takeOutChannels(ctx, ids, dryRun, nil)
}

// takeOutChannels is TakeOutChannels; recheck resolves the channels of a selection again inside the
// write (selectionRecheck, nil for ids).
func (s *Service) takeOutChannels(ctx context.Context, ids []int64, dryRun bool, recheck recheckFunc) (model.LiveTakeOut, error) {
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	var out model.LiveTakeOut
	if len(ids) == 0 && recheck == nil {
		return out, nil
	}
	if dryRun {
		q := liveq.New(s.db.Read)
		rows, err := takeOutRows(ctx, q, ids)
		if err != nil {
			return model.LiveTakeOut{}, err
		}
		offered := rows[:0:0]
		for _, r := range rows {
			if r.EntryID == 0 {
				out.Skipped++
				continue
			}
			offered = append(offered, r)
		}
		out.Channels = len(offered)
		out.Facts, err = s.removalFacts(ctx, q, offered)
		return out, err
	}
	var taken []int64
	err := s.tx(ctx, func(q *liveq.Queries) error {
		var sources []int64
		var err error
		if ids, err = recheck.apply(ids); err != nil {
			return err
		}
		ids = slices.Compact(slices.Sorted(slices.Values(ids)))
		if taken, out.Skipped, sources, err = takeOutTx(ctx, q, ids); err != nil {
			return err
		}
		for _, id := range sources {
			if err := q.BumpLiveSourceListVersion(ctx, id); err != nil {
				return fmt.Errorf("list version: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return model.LiveTakeOut{}, err
	}
	out.Channels = len(taken)
	s.list.touch()
	s.removeLogos(ctx, taken)
	return out, s.reload(ctx)
}

// removalFacts are the facts of channels that would leave the offer (20.3.5). The channel of a single
// address (EntryID 0, only from SaveLists) is only switched off: it counts among the channels, the
// viewers and the recordings and keeps everything else. A list that becomes empty stays (concept 34,
// section 3 point 7).
func (s *Service) removalFacts(ctx context.Context, q *liveq.Queries, rows []liveq.ListLiveTakeOutChannelsRow) (*model.LiveRemovalFacts, error) {
	f := &model.LiveRemovalFacts{Channels: len(rows), Watching: []model.LiveRemovalViewer{}, OwnGroups: []model.LiveGroupCount{},
		Remaining: []model.LiveRemovalRemaining{}}
	all := make([]int64, 0, len(rows)) // with the single addresses
	ids := make([]int64, 0, len(rows))
	sourceOf := make(map[int64]int64, len(rows))
	bySource := map[int64]int{}
	sourceName := map[int64]string{}
	for _, r := range rows {
		all = append(all, r.ID)
		if r.EntryID == 0 {
			continue
		}
		ids = append(ids, r.ID)
		sourceOf[r.ID] = r.SourceID
		bySource[r.SourceID]++
		sourceName[r.SourceID] = r.SourceName
		if r.Number.Valid {
			n := int(r.Number.Int64)
			if f.Numbers == 0 || n < f.NumberLow {
				f.NumberLow = n
			}
			f.NumberHigh = max(f.NumberHigh, n)
			f.Numbers++
		}
		if r.KeepWarm == 1 {
			f.KeepWarm++
		}
		if r.OwnName.Valid {
			f.KeptNames++
		}
		if r.EpgMode == model.LiveEpgManual && r.EpgSourceID.Valid {
			f.KeptMappings++
		}
	}
	s.watchingFacts(f, idSet(all))
	for part := range slices.Chunk(all, bulkMax) {
		channels := make([]sql.NullInt64, 0, len(part))
		for _, id := range part {
			channels = append(channels, sql.NullInt64{Int64: id, Valid: true})
		}
		recordings, err := q.CountLiveChannelsRecordings(ctx, channels)
		if err != nil {
			return nil, fmt.Errorf("live: recordings of channels: %w", err)
		}
		rules, err := q.CountLiveChannelsRecordingRules(ctx, channels)
		if err != nil {
			return nil, fmt.Errorf("live: recording rules of channels: %w", err)
		}
		f.Recordings += int(recordings)
		f.RecordingRules += int(rules)
	}
	if err := groupFacts(ctx, q, f, ids, sourceOf, bySource, sourceName); err != nil {
		return nil, err
	}
	profiles := map[int64]bool{}
	for part := range slices.Chunk(ids, bulkMax) {
		favs, err := q.ListLiveFavoritesOfChannels(ctx, part)
		if err != nil {
			return nil, fmt.Errorf("live: favourites: %w", err)
		}
		for _, fv := range favs {
			f.Favorites++
			profiles[fv.ProfileID] = true
		}
	}
	f.FavoriteProfiles = len(profiles)
	return f, nil
}

// watchingFacts names who is watching one of the channels now, from the memory of the service.
func (s *Service) watchingFacts(f *model.LiveRemovalFacts, channels map[int64]bool) {
	type seen struct {
		seq     int64
		profile string
		channel int64
		since   time.Time
	}
	var all []seen
	s.vmu.Lock()
	for w := range s.viewers {
		if channels[w.channelID] {
			all = append(all, seen{w.seq, w.profile.Name, w.channelID, w.since})
		}
	}
	s.vmu.Unlock()
	slices.SortFunc(all, func(a, b seen) int { return cmp.Compare(a.seq, b.seq) })
	f.WatchingCount = len(all)
	cat := s.cat.Load()
	for _, w := range all[:min(len(all), factsViewers)] {
		v := model.LiveRemovalViewer{ProfileName: w.profile, Since: w.since}
		if c := cat.byID[w.channel]; c != nil {
			v.ChannelName = c.name
		}
		f.Watching = append(f.Watching, v)
	}
}

// groupFacts adds the places in channel lists and what of each source stays in the offer.
func groupFacts(ctx context.Context, q *liveq.Queries, f *model.LiveRemovalFacts, ids []int64, sourceOf map[int64]int64,
	bySource map[int64]int, sourceName map[int64]string) error {
	type group struct {
		name   string
		leaves int
	}
	groups := map[int64]*group{}
	var order []int64
	leaving := map[[2]int64]int{} // channels leaving per source and group
	for part := range slices.Chunk(ids, bulkMax) {
		rows, err := q.ListLiveChannelGroupFacts(ctx, part)
		if err != nil {
			return fmt.Errorf("live: groups of channels: %w", err)
		}
		for _, r := range rows {
			g := groups[r.ID]
			if g == nil {
				g = &group{name: r.Name}
				groups[r.ID] = g
				order = append(order, r.ID)
			}
			g.leaves++
			leaving[[2]int64{sourceOf[r.ChannelID], r.ID}]++
		}
	}
	for _, id := range order {
		g := groups[id]
		if f.OwnGroupsCount++; len(f.OwnGroups) < factsTop {
			f.OwnGroups = append(f.OwnGroups, model.LiveGroupCount{ID: id, Name: g.name, Channels: g.leaves})
		}
	}
	for _, src := range slices.Sorted(func(yield func(int64) bool) {
		for id := range bySource {
			if !yield(id) {
				return
			}
		}
	}) {
		total, err := q.CountLiveSourceChannels(ctx, src)
		if err != nil {
			return fmt.Errorf("live: channels of source: %w", err)
		}
		counts, err := q.ListLiveSourceChannelGroupCounts(ctx, src)
		if err != nil {
			return fmt.Errorf("live: groups of source: %w", err)
		}
		r := model.LiveRemovalRemaining{SourceID: src, SourceName: sourceName[src], Channels: int(total) - bySource[src],
			Groups: []model.LiveGroupCount{}}
		for _, c := range counts {
			if left := int(c.Channels) - leaving[[2]int64{src, c.ID}]; left > 0 && len(r.Groups) < factsTop {
				r.Groups = append(r.Groups, model.LiveGroupCount{ID: c.ID, Name: c.Name, Channels: left})
			}
		}
		f.Remaining = append(f.Remaining, r)
	}
	return nil
}

// Underway answers getLiveUnderway, the strip «Unterwegs» (20.3.5); it needs no store of its own.
// Since is the newest created_at of the channels (a saving writes all of its channels with one
// time), with how many came then and the state of their logos; every programme source with its state
// (loading while its job runs or its download is read, waiting while a job waits or before its first
// load, failed after a failed load, else done) and, while it downloads with a known size, the read
// share; and the logos still due for the whole offer.
func (s *Service) Underway(ctx context.Context) (model.LiveUnderway, error) {
	q := liveq.New(s.db.Read)
	out := model.LiveUnderway{Guides: []model.LiveUnderwayGuide{}}
	since, err := q.GetLiveNewestChannelTime(ctx)
	if err != nil {
		return model.LiveUnderway{}, fmt.Errorf("live: newest channels: %w", err)
	}
	if since > 0 {
		out.Since = time.UnixMilli(since)
		logos, err := q.CountLiveLogosSince(ctx, since)
		if err != nil {
			return model.LiveUnderway{}, fmt.Errorf("live: logos of the newest channels: %w", err)
		}
		for _, l := range logos {
			n := int(l.Channels)
			out.Channels += n
			switch l.Logo {
			case logoOK:
				out.Logos.OK += n
			case logoFailed:
				out.Logos.Failed += n
			case logoPending:
				out.Logos.Pending += n
			default:
				out.Logos.None += n
			}
		}
	}
	due, err := q.CountLiveLogosOutstanding(ctx)
	if err != nil {
		return model.LiveUnderway{}, fmt.Errorf("live: logos due: %w", err)
	}
	out.LogosOutstanding = int(due)
	guides, err := q.ListLiveGuideSources(ctx)
	if err != nil {
		return model.LiveUnderway{}, fmt.Errorf("live: list guides: %w", err)
	}
	loads, err := s.epgLoads(ctx)
	if err != nil {
		return model.LiveUnderway{}, err
	}
	running := string(jobs.StateRunning)
	for _, r := range guides {
		load := loads[r.ID]
		if loads[0] == running || (load == "" && loads[0] != "") {
			load = loads[0] // a load of every source covers this one
		}
		g := model.LiveUnderwayGuide{SourceID: r.ID, Name: r.Name, State: model.LiveGuideDone}
		progress, reading := s.guideProg.progress(r.ID)
		switch {
		case load == running || reading:
			g.State, g.Progress = model.LiveGuideLoading, progress
		case load != "" || !r.SyncAt.Valid:
			g.State = model.LiveGuideWaiting
		case r.SyncResult.String == model.LiveSyncFailed:
			g.State = model.LiveGuideFailed
		}
		out.Guides = append(out.Guides, g)
	}
	return out, nil
}

// guideProgress is how far the download of each programme source is (20.3.5), in memory only.
type guideProgress struct {
	mu sync.Mutex
	by map[int64]*guideRead
}

// guideRead counts the bytes of one download read so far against its announced size (0: unknown).
type guideRead struct {
	read   atomic.Int64
	size   int64
	active bool
}

// track starts counting a download of a programme source; the function it returns ends this
// download only: an older download that overlaps a newer one of the same source ends without
// marking the newer one done.
func (p *guideProgress) track(sourceID, size int64, body io.Reader) (io.Reader, func()) {
	r := &guideRead{size: max(size, 0), active: true}
	p.mu.Lock()
	if p.by == nil {
		p.by = map[int64]*guideRead{}
	}
	p.by[sourceID] = r
	p.mu.Unlock()
	done := func() {
		p.mu.Lock()
		r.active = false
		p.mu.Unlock()
	}
	return countingReader{r: body, n: &r.read}, done
}

// progress returns the read share of a running download (nil when its size is unknown) and whether
// one runs.
func (p *guideProgress) progress(sourceID int64) (*float64, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.by[sourceID]
	if r == nil || !r.active {
		return nil, false
	}
	if r.size == 0 {
		return nil, true
	}
	v := min(1, float64(r.read.Load())/float64(r.size))
	return &v, true
}

// countingReader counts what passes through it.
type countingReader struct {
	r io.Reader
	n *atomic.Int64
}

func (c countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n.Add(int64(n))
	return n, err
}
