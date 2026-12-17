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
	"github.com/slouchcat/slouchcat/server/internal/live/m3u"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The channel list of a source in the administration (concept 31 package 14.3, plan section 20.3.5,
// ADR 0061). The model is the radio's offer: the server keeps no draft. The browser sends its draft
// as steps; the server applies them to a copy of the stored state and answers with the list as the
// draft has it (preview), or stores it in one transaction («Übernehmen»).
//
// Reading 25 000 entries [reasoning, not measured]: one query over the index (source_id, …) reads
// the entries of a source into compact values (listEntry); steps, filter, facet counts and the page
// are one pass in Go. An entry holds two ids, a few ints and flags (about 50 bytes) and its name, the
// own name and the lower-case search text (about 100 bytes for names of some 30 characters), so
// roughly 150 bytes, about 4 MB for 25 000 entries. The state of the source read last stays in
// memory, marked with list_version and a generation of the writes it depends on (sourceListCache),
// until another source is read, one of them changes or 10 minutes pass without a request; otherwise every page while scrolling would read the same 25 000 rows again. The counts
// per filter value «without the filter's own choice» would need a grouping per filter over every row
// in SQL, some twelve queries per page, and the draft is not in the database anyway.

const (
	// listStepsMax and listIDsMax bound a request (20.3.5): at most 200 steps, at most 5000 ids in
	// a step or a list of exceptions.
	listStepsMax = 200
	listIDsMax   = bulkMax
	// listPageMax is the longest page (offset and limit as web/src/lib/pagedList.ts); pageOffsetMax
	// the largest offset, far beyond any list (m3u.MaxEntries per source), so offset plus limit
	// never overflows.
	listPageMax   = 100
	pageOffsetMax = 1_000_000
	// prefixMaxLen bounds a prefix of a filter (the contract's maxLength; namePrefix makes two).
	prefixMaxLen = 8
	// listKeep: the state of a source stays this long after its last request.
	listKeep = 10 * time.Minute
	// previewGroupsMax: the dialog «Übernehmen» names at most five groups of each kind.
	previewGroupsMax = 5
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
	entBackup
	entSourceLogo
	entTvgID
)

// listEntry is one entry of a channel list in memory.
type listEntry struct {
	id, channelID   int64
	group, number   int // group: index into listState.groups
	flags           uint8
	name, own       string
	prefix, quality string
	hay             string // the search text in lower case: name, own name, the channel's groups
}

func (e *listEntry) has(f uint8) bool { return e.flags&f != 0 }

// listGroup is one group of the source in memory; its entries are entries[first:end].
type listGroup struct {
	id            int64
	title, prefix string
	hay           string // the title in lower case
	chosen, isNew bool
	targetID      int64  // live_source_groups.group_id, 0 = none
	targetName    string // the current name of that group
	keptName      string // live_source_groups.group_name
	first, end    int
}

// listState is the stored channel list of one source, never changed once built.
type listState struct {
	sourceID, version int64
	gen               uint64
	groups            []listGroup
	entries           []listEntry
	groupIdx          map[int64]int
	entryIdx          map[int64]int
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
		entries: make([]listEntry, len(erows)), groupIdx: make(map[int64]int, len(grows)), entryIdx: make(map[int64]int, len(erows))}
	for i, r := range grows {
		st.groups[i] = listGroup{id: r.ID, title: r.Title, prefix: r.Prefix, hay: foldText(r.Title), chosen: r.Chosen == 1,
			isNew: r.IsNew == 1, targetID: r.GroupID.Int64, targetName: r.TargetName, keptName: r.GroupName.String}
		st.groupIdx[r.ID] = i
	}
	intern := map[string]string{}
	share := func(v string) string { // prefixes and qualities repeat: one string each
		if w, ok := intern[v]; ok {
			return w
		}
		intern[v] = v
		return v
	}
	last := -1
	for i, r := range erows {
		g, ok := st.groupIdx[r.SourceGroupID]
		if !ok { // the foreign key forbids it
			return nil, fmt.Errorf("live: entry %d without its group", r.ID)
		}
		e := listEntry{id: r.ID, channelID: r.ChannelID, group: g, number: int(r.Number), name: r.Name, own: r.OwnName,
			prefix: share(r.Prefix), quality: share(r.Quality)}
		for _, f := range []struct {
			on   bool
			flag uint8
		}{{r.ChannelID != 0, entOffered}, {r.IsNew == 1, entNew}, {r.Missing == 1, entMissing}, {r.Backup == 1, entBackup},
			{r.SourceLogo == 1, entSourceLogo}, {r.HasTvgID == 1, entTvgID}} {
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
	return st, nil
}

// draft is a channel list as a draft has it: the marks of its entries and the choice of its groups.
type draft struct {
	st     *listState
	marked []bool
	chosen []bool
}

func (st *listState) draft() *draft {
	d := &draft{st: st, marked: make([]bool, len(st.entries)), chosen: make([]bool, len(st.groups))}
	for i := range st.entries {
		d.marked[i] = st.entries[i].has(entOffered)
	}
	for i := range st.groups {
		d.chosen[i] = st.groups[i].chosen
	}
	return d
}

// markable: an entry missing in its source cannot come into the offer.
func (d *draft) markable(i int) bool {
	e := &d.st.entries[i]
	return !e.has(entMissing) || e.has(entOffered)
}

func (d *draft) mark(i int, on bool) {
	if !on || d.markable(i) {
		d.marked[i] = on
	}
}

// groupMode sets the mode of a group (model.LiveGroupMode*).
func (d *draft) groupMode(g int, mode string) {
	d.chosen[g] = mode == model.LiveGroupModeAll
	if mode == model.LiveGroupModeMarked {
		return
	}
	for i := d.st.groups[g].first; i < d.st.groups[g].end; i++ {
		d.mark(i, mode == model.LiveGroupModeAll)
	}
}

// markOf returns the mark of an entry (model.LiveMark*); an entry that cannot be marked is never an
// exception.
func (d *draft) markOf(i int) string {
	switch {
	case d.marked[i]:
		return model.LiveMarkIn
	case d.chosen[d.st.entries[i].group] && d.markable(i):
		return model.LiveMarkExcepted
	}
	return model.LiveMarkOut
}

// changed: the draft changes the mark of the entry or the choice of its group.
func (d *draft) changed(i int) bool {
	e := &d.st.entries[i]
	return d.marked[i] != e.has(entOffered) || d.chosen[e.group] != d.st.groups[e.group].chosen
}

// groupCount is the state of one group in a draft; exceptions counts the entries of a chosen group
// that could be marked and are not.
type groupCount struct{ marked, isNew, exceptions int }

func (d *draft) groupCounts() []groupCount {
	out := make([]groupCount, len(d.st.groups))
	for i := range d.st.entries {
		g := d.st.entries[i].group
		switch {
		case d.marked[i]:
			out[g].marked++
		case d.chosen[g] && d.markable(i):
			out[g].exceptions++
		}
		if d.st.entries[i].has(entNew) {
			out[g].isNew++
		}
	}
	return out
}

// modeOf returns the mode of a group in the draft.
func (d *draft) modeOf(g int, c groupCount) string {
	switch {
	case d.chosen[g]:
		return model.LiveGroupModeAll
	case c.marked > 0:
		return model.LiveGroupModeMarked
	}
	return model.LiveGroupModeNone
}

// apply applies validated steps in order.
func (d *draft) apply(steps []model.LiveListStep) {
	for _, step := range steps {
		switch step.Kind {
		case model.LiveStepGroupMode:
			if g, ok := d.st.groupIdx[step.GroupID]; ok {
				d.groupMode(g, step.Mode)
			}
		case model.LiveStepGroupModeMatching:
			f := compileGroupFilter(step.Groups)
			except := idSet(step.ExceptIDs)
			counts := d.groupCounts()
			for g := range d.st.groups {
				if !except[d.st.groups[g].id] && f.matches(d, g, counts[g]) {
					d.groupMode(g, step.Mode)
				}
			}
		case model.LiveStepMark, model.LiveStepDemark:
			for _, id := range step.EntryIDs {
				if i, ok := d.st.entryIdx[id]; ok {
					d.mark(i, step.Kind == model.LiveStepMark)
				}
			}
		case model.LiveStepMarkMatching, model.LiveStepDemarkMatching:
			except := idSet(step.ExceptIDs)
			on := step.Kind == model.LiveStepMarkMatching
			var hits []int // marks change the facet «Markierung»: decide first, then mark
			d.scan(compileFilter(step.Filter), nil, func(i int) {
				if !except[d.st.entries[i].id] {
					hits = append(hits, i)
				}
			})
			for _, i := range hits {
				d.mark(i, on)
			}
		}
	}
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

// groupFilter is a compiled model.LiveListGroupFilter.
type groupFilter struct {
	q        listQuery
	show     string
	prefixes map[string]bool // nil: every prefix
}

func compileGroupFilter(f model.LiveListGroupFilter) groupFilter {
	out := groupFilter{q: parseListQuery(f.Q), show: f.Show}
	if len(f.Prefixes) > 0 {
		out.prefixes = map[string]bool{}
		for _, p := range f.Prefixes {
			out.prefixes[p] = true
		}
	}
	return out
}

// matchesBase: the search and «Alle / Im Angebot / Mit Neuem», without the prefixes.
func (f groupFilter) matchesBase(d *draft, g int, c groupCount) bool {
	grp := &d.st.groups[g]
	if !f.q.empty() && !f.q.match(grp.hay) {
		return false
	}
	switch f.show {
	case model.LiveShowOffered:
		return d.modeOf(g, c) != model.LiveGroupModeNone
	case model.LiveShowNew:
		return grp.isNew || c.isNew > 0
	}
	return true
}

func (f groupFilter) matches(d *draft, g int, c groupCount) bool {
	return f.matchesBase(d, g, c) && (f.prefixes == nil || f.prefixes[d.st.groups[g].prefix])
}

// The facets of the channel list, in the order of entryFilter.sets.
const (
	facetSourceGroup = iota
	facetPrefix
	facetQuality
	facetBackup
	facetMark
	facetNew
	facetChanged
	facetSourceLogo
	facetTvgID
	facetCount
)

// entryFilter is a compiled model.LiveChannelFilter: one set of accepted values per facet, nil for a
// facet without a choice. Values are strings: ids in decimal, booleans "true" and "false".
type entryFilter struct {
	q    listQuery
	sets [facetCount]map[string]bool
}

func compileFilter(f model.LiveChannelFilter) *entryFilter {
	out := &entryFilter{q: parseListQuery(f.Q)}
	set := func(k int, values []string) {
		if len(values) == 0 {
			return
		}
		out.sets[k] = make(map[string]bool, len(values))
		for _, v := range values {
			out.sets[k][v] = true
		}
	}
	ids := make([]string, 0, len(f.SourceGroupIDs))
	for _, id := range f.SourceGroupIDs {
		ids = append(ids, strconv.FormatInt(id, 10))
	}
	set(facetSourceGroup, ids)
	set(facetPrefix, f.Prefixes)
	set(facetQuality, f.Qualities)
	set(facetBackup, boolStrings(f.Backup))
	set(facetMark, f.Marks)
	set(facetNew, boolStrings(f.New))
	set(facetChanged, boolStrings(f.Changed))
	set(facetSourceLogo, boolStrings(f.SourceLogo))
	set(facetTvgID, boolStrings(f.TvgID))
	return out
}

func boolStrings(v []bool) []string {
	out := make([]string, 0, len(v))
	for _, b := range v {
		out = append(out, strconv.FormatBool(b))
	}
	return out
}

// facetValues returns the value of every facet of an entry; groupIDs are the ids of the groups in
// decimal (computed once per scan).
func (d *draft) facetValues(i int, groupIDs []string, out *[facetCount]string) {
	e := &d.st.entries[i]
	out[facetSourceGroup] = groupIDs[e.group]
	out[facetPrefix] = e.prefix
	out[facetQuality] = e.quality
	out[facetBackup] = strconv.FormatBool(e.has(entBackup))
	out[facetMark] = d.markOf(i)
	out[facetNew] = strconv.FormatBool(e.has(entNew))
	out[facetChanged] = strconv.FormatBool(d.changed(i))
	out[facetSourceLogo] = strconv.FormatBool(e.has(entSourceLogo))
	out[facetTvgID] = strconv.FormatBool(e.has(entTvgID))
}

// scan filters the entries in one pass: visit gets every match in list order; with counts, every
// facet's values are counted over the entries that pass the other facets (runFilter in the mockup).
// It returns the number of matches.
func (d *draft) scan(f *entryFilter, counts *[facetCount]map[string]int, visit func(i int)) int {
	groupIDs := make([]string, len(d.st.groups))
	for g := range d.st.groups {
		groupIDs[g] = strconv.FormatInt(d.st.groups[g].id, 10)
	}
	if counts != nil {
		for k := range counts {
			counts[k] = map[string]int{}
		}
	}
	matched := 0
	var vals [facetCount]string
	for i := range d.st.entries {
		e := &d.st.entries[i]
		if !f.q.empty() && !f.q.match(e.hay, d.st.groups[e.group].hay) {
			continue
		}
		d.facetValues(i, groupIDs, &vals)
		fails, failed := 0, -1
		for k, set := range f.sets {
			if set != nil && !set[vals[k]] {
				fails++
				failed = k
				if fails > 1 {
					break
				}
			}
		}
		if fails > 1 {
			continue
		}
		if counts != nil {
			for k := range counts {
				if fails == 0 || failed == k {
					counts[k][vals[k]]++
				}
			}
		}
		if fails == 0 {
			matched++
			if visit != nil {
				visit(i)
			}
		}
	}
	return matched
}

// validQualities are the qualities derive.go stores.
var validQualities = map[string]bool{"": true, "4K": true, "FHD": true, "HD": true, "SD": true, "HEVC": true}

// validateFilter adds the problems of a filter to verr: on field, or on q for the search text of the
// filter of a request (field filter).
func validateFilter(verr *model.ValidationError, field string, f model.LiveChannelFilter) *model.ValidationError {
	if !model.LiveSearchValid(f.Q) {
		qField := field
		if field == "filter" {
			qField = "q"
		}
		verr = verr.Add(qField, "invalid_value")
	}
	bad := len(f.SourceGroupIDs) > model.LiveFilterValuesMax || !validPrefixes(f.Prefixes) ||
		len(f.Qualities) > len(validQualities) || len(f.Marks) > 3 || len(f.Backup) > 2 || len(f.New) > 2 ||
		len(f.Changed) > 2 || len(f.SourceLogo) > 2 || len(f.TvgID) > 2
	for _, q := range f.Qualities {
		bad = bad || !validQualities[q]
	}
	for _, m := range f.Marks {
		bad = bad || (m != model.LiveMarkIn && m != model.LiveMarkExcepted && m != model.LiveMarkOut)
	}
	if bad {
		return verr.Add(field, "invalid_value")
	}
	return verr
}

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

func validGroupFilter(f model.LiveListGroupFilter) bool {
	switch f.Show {
	case "", model.LiveShowAll, model.LiveShowOffered, model.LiveShowNew:
		return validPrefixes(f.Prefixes) && model.LiveSearchValid(f.Q)
	}
	return false
}

func validMode(mode string) bool {
	return mode == model.LiveGroupModeAll || mode == model.LiveGroupModeMarked || mode == model.LiveGroupModeNone
}

// validateSteps adds the problems of the steps to verr (field steps).
func validateSteps(verr *model.ValidationError, steps []model.LiveListStep) *model.ValidationError {
	if len(steps) > listStepsMax {
		return verr.Add("steps", "invalid_value")
	}
	for _, st := range steps {
		ok := len(st.EntryIDs) <= listIDsMax && len(st.ExceptIDs) <= listIDsMax
		switch st.Kind {
		case model.LiveStepGroupMode:
			ok = ok && validMode(st.Mode)
		case model.LiveStepGroupModeMatching:
			ok = ok && validMode(st.Mode) && validGroupFilter(st.Groups)
		case model.LiveStepMark, model.LiveStepDemark:
		case model.LiveStepMarkMatching, model.LiveStepDemarkMatching:
			ok = ok && validateFilter(nil, "steps", st.Filter) == nil
		default:
			ok = false
		}
		if !ok {
			return verr.Add("steps", "invalid_value")
		}
	}
	return verr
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

// groupsByName returns the viewers' groups by their name in asciiLower and the name of every group.
func groupsByName(ctx context.Context, q *liveq.Queries) (map[string]int64, map[int64]string, error) {
	rows, err := q.ListLiveGroups(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("live: list groups: %w", err)
	}
	byName := make(map[string]int64, len(rows))
	names := make(map[int64]string, len(rows))
	for _, r := range rows {
		byName[asciiLower(r.Name)] = r.ID
		names[r.ID] = r.Name
	}
	return byName, names, nil
}

// suggestion is the target of a group of the source when nothing else is named (20.3.5): its stored
// target; else the group named like the name it is made again with (group_name) or the suggested
// name (suggestGroupName); else a new group of that name. A group without a title has none.
func (g *listGroup) suggestion(byName map[string]int64, names map[int64]string) model.LiveGroupTarget {
	if g.targetID != 0 {
		return model.LiveGroupTarget{Kind: model.LiveTargetGroup, GroupID: g.targetID, Name: g.targetName}
	}
	name := g.keptName
	if name == "" && g.title != "" {
		name = truncateRunes(suggestGroupName(g.title), nameMaxLen) // as the sync names it (entryGroup)
	}
	if name == "" {
		return model.LiveGroupTarget{Kind: model.LiveTargetNone}
	}
	if id, ok := byName[asciiLower(name)]; ok {
		return model.LiveGroupTarget{Kind: model.LiveTargetGroup, GroupID: id, Name: names[id]}
	}
	return model.LiveGroupTarget{Kind: model.LiveTargetNew, Name: name}
}

// ListSourceGroups answers listLiveSourceGroups: a page of the groups of the channel list of a source
// as the draft has it. model.ErrNotFound, model.ErrLiveNoSourceList, *model.ValidationError (steps,
// filter, offset, limit).
func (s *Service) ListSourceGroups(ctx context.Context, sourceID int64, in model.LiveListGroupQuery) (model.LiveListGroupPage, error) {
	verr := validateSteps(nil, in.Steps)
	switch {
	case !model.LiveSearchValid(in.Filter.Q):
		verr = verr.Add("q", "invalid_value")
	case !validGroupFilter(in.Filter):
		verr = verr.Add("filter", "invalid_value")
	}
	verr, limit := validatePage(verr, in.Offset, in.Limit)
	if verr != nil {
		return model.LiveListGroupPage{}, verr
	}
	st, err := s.listState(ctx, sourceID)
	if err != nil {
		return model.LiveListGroupPage{}, err
	}
	d := st.draft()
	d.apply(in.Steps)
	counts := d.groupCounts()
	f := compileGroupFilter(in.Filter)
	out := model.LiveListGroupPage{ListVersion: st.version, Total: len(st.groups), Groups: []model.LiveListGroup{}}
	if in.Offset == 0 {
		out.Prefixes = map[string]int{}
	}
	var page []int
	for g := range st.groups {
		if !f.matchesBase(d, g, counts[g]) {
			continue
		}
		if out.Prefixes != nil {
			out.Prefixes[st.groups[g].prefix]++
		}
		if f.prefixes != nil && !f.prefixes[st.groups[g].prefix] {
			continue
		}
		if out.Matching >= in.Offset && out.Matching < in.Offset+limit {
			page = append(page, g)
		}
		out.Matching++
	}
	if len(page) == 0 {
		return out, nil
	}
	byName, names, err := groupsByName(ctx, liveq.New(s.db.Read))
	if err != nil {
		return model.LiveListGroupPage{}, err
	}
	for _, g := range page {
		grp := &st.groups[g]
		c := counts[g]
		n := grp.end - grp.first
		lg := model.LiveListGroup{ID: grp.id, Title: grp.title, Prefix: grp.prefix, Entries: n, Marked: c.marked, New: c.isNew,
			IsNew: grp.isNew, Mode: d.modeOf(g, c), Changed: d.chosen[g] != grp.chosen, Suggestion: grp.suggestion(byName, names),
			Exceptions: c.exceptions}
		for i := grp.first; i < grp.end && !lg.Changed; i++ {
			lg.Changed = d.marked[i] != st.entries[i].has(entOffered)
		}
		out.Groups = append(out.Groups, lg)
	}
	return out, nil
}

// PreviewSourceList answers previewLiveSourceList: a page of the entries of the channel list of a
// source as the draft has it; the page at offset 0 carries the facet counts and the summary for the
// bar and the dialog «Übernehmen» with the facts of the channels that would leave the offer.
// model.ErrNotFound, model.ErrLiveNoSourceList, *model.ValidationError (steps, filter, offset, limit,
// numberFrom).
func (s *Service) PreviewSourceList(ctx context.Context, sourceID int64, in model.LiveListQuery) (model.LiveListPage, error) {
	verr := validateFilter(validateSteps(nil, in.Steps), "filter", in.Filter)
	verr, limit := validatePage(verr, in.Offset, in.Limit)
	if in.NumberFrom < 0 || in.NumberFrom > m3u.MaxNumber {
		verr = verr.Add("numberFrom", "invalid_value")
	}
	if verr != nil {
		return model.LiveListPage{}, verr
	}
	st, err := s.listState(ctx, sourceID)
	if err != nil {
		return model.LiveListPage{}, err
	}
	d := st.draft()
	d.apply(in.Steps)
	var counts *[facetCount]map[string]int
	if in.Offset == 0 {
		counts = &[facetCount]map[string]int{}
	}
	out := model.LiveListPage{ListVersion: st.version, Total: len(st.entries), Entries: []model.LiveListEntry{}}
	seen := 0
	out.Matching = d.scan(compileFilter(in.Filter), counts, func(i int) {
		if seen >= in.Offset && seen < in.Offset+limit {
			out.Entries = append(out.Entries, d.entryOut(i))
		}
		seen++
	})
	if counts == nil {
		return out, nil
	}
	out.Facets = facetsOut(counts)
	sum, err := s.summary(ctx, d, in.NumberFrom)
	if err != nil {
		return model.LiveListPage{}, err
	}
	out.Summary = sum
	return out, nil
}

// entryOut is an entry of a page as the draft has it.
func (d *draft) entryOut(i int) model.LiveListEntry {
	e := &d.st.entries[i]
	g := &d.st.groups[e.group]
	return model.LiveListEntry{ID: e.id, Name: e.name, OwnName: e.own, SourceGroupID: g.id, SourceGroupTitle: g.title,
		ChannelID: e.channelID, Number: e.number, Offered: e.has(entOffered), Marked: d.marked[i], Mark: d.markOf(i),
		New: e.has(entNew), Missing: e.has(entMissing), Changed: d.changed(i), Prefix: e.prefix, Quality: e.quality,
		Backup: e.has(entBackup), SourceLogo: e.has(entSourceLogo), TvgID: e.has(entTvgID)}
}

// facetsOut converts the counts of scan.
func facetsOut(c *[facetCount]map[string]int) *model.LiveListFacets {
	bools := func(m map[string]int) map[bool]int {
		return map[bool]int{true: m["true"], false: m["false"]}
	}
	groups := make(map[int64]int, len(c[facetSourceGroup]))
	for k, v := range c[facetSourceGroup] {
		if id, err := strconv.ParseInt(k, 10, 64); err == nil {
			groups[id] = v
		}
	}
	return &model.LiveListFacets{SourceGroups: groups, Prefixes: c[facetPrefix], Qualities: c[facetQuality], Marks: c[facetMark],
		Backup: bools(c[facetBackup]), New: bools(c[facetNew]), Changed: bools(c[facetChanged]),
		SourceLogo: bools(c[facetSourceLogo]), TvgID: bools(c[facetTvgID])}
}

// summary is what the bar of the draft and the dialog «Übernehmen» say about a draft.
func (s *Service) summary(ctx context.Context, d *draft, from int) (*model.LiveListSummary, error) {
	q := liveq.New(s.db.Read)
	byName, names, err := groupsByName(ctx, q)
	if err != nil {
		return nil, err
	}
	sum := &model.LiveListSummary{NewlyChosen: []model.LiveListGroupRef{}, NoLongerChosen: []model.LiveListGroupRef{},
		Groups: []model.LiveListApplyGroup{}}
	counts := d.groupCounts()
	var removes []int64
	// freed: numbers of the removals, free for the adds of the same draft as in the apply; refill:
	// viewers' groups the adds go into by default, which do not become empty.
	var freed []int
	refill := map[int64]bool{}
	for g := range d.st.groups {
		grp := &d.st.groups[g]
		ref := model.LiveListGroupRef{ID: grp.id, Title: grp.title}
		switch {
		case d.chosen[g] && !grp.chosen:
			if sum.NewlyChosenCount++; len(sum.NewlyChosen) < previewGroupsMax {
				sum.NewlyChosen = append(sum.NewlyChosen, ref)
			}
		case !d.chosen[g] && grp.chosen:
			if sum.NoLongerChosenCount++; len(sum.NoLongerChosen) < previewGroupsMax {
				sum.NoLongerChosen = append(sum.NoLongerChosen, ref)
			}
		}
		added := 0
		for i := grp.first; i < grp.end; i++ {
			offered := d.st.entries[i].has(entOffered)
			switch {
			case d.marked[i] && !offered:
				added++
			case !d.marked[i] && offered:
				removes = append(removes, d.st.entries[i].channelID)
				if n := d.st.entries[i].number; n > 0 {
					freed = append(freed, n)
				}
			}
		}
		sum.Added += added
		switch {
		case added == 0:
		case !d.chosen[g]:
			sum.Singles += added
		default:
			sugg := grp.suggestion(byName, names)
			if sugg.Kind == model.LiveTargetGroup {
				refill[sugg.GroupID] = true
			}
			if sum.GroupsCount++; len(sum.Groups) < previewGroupsMax {
				n := grp.end - grp.first
				sum.Groups = append(sum.Groups, model.LiveListApplyGroup{ID: grp.id, Title: grp.title, Entries: n,
					Marked: counts[g].marked, Exceptions: counts[g].exceptions, Added: added, Suggestion: sugg})
			}
		}
	}
	sum.Removed = len(removes)
	if sum.NumberFrom, sum.NumberLast, sum.NumbersExceedMax, err = planNumbers(ctx, q, from, sum.Added, freed); err != nil {
		return nil, err
	}
	if len(removes) == 0 {
		return sum, nil
	}
	rows, err := takeOutRows(ctx, q, removes)
	if err != nil {
		return nil, err
	}
	sum.Removal, err = s.removalFacts(ctx, q, rows, func(sourceGroupID int64, stored bool) bool {
		if g, ok := d.st.groupIdx[sourceGroupID]; ok {
			return d.chosen[g]
		}
		return stored
	}, refill)
	return sum, err
}

// planNumbers returns the numbers n new channels get from «Nummern ab» from (0: behind the last
// number), as offerNumbers hands them out, without storing anything: the first, the last and
// whether the last would lie past 99999. freed are numbers the same draft takes out first: the apply
// runs takeOutTx before offerEntries, so they are free here too.
func planNumbers(ctx context.Context, q *liveq.Queries, from, n int, freed []int) (first, last int, exceed bool, err error) {
	if from == 0 {
		if from, err = defaultNumberFrom(ctx, q); err != nil {
			return 0, 0, false, err
		}
	}
	if n == 0 {
		return from, 0, false, nil
	}
	if from > m3u.MaxNumber {
		return from, 0, true, nil
	}
	numbers, err := newOfferNumbers(ctx, q, from, nil)
	if err != nil {
		return 0, 0, false, fmt.Errorf("live: %w", err)
	}
	for _, f := range freed {
		delete(numbers.taken, f)
	}
	for range n {
		v, terr := numbers.take(0) // its only error: no number left up to 99999
		if terr != nil {
			return from, 0, true, nil
		}
		last = v
	}
	return from, last, false, nil
}

// defaultNumberFrom is the preset of «Nummern ab»: the last number plus one.
func defaultNumberFrom(ctx context.Context, q *liveq.Queries) (int, error) {
	numbers, err := newOfferNumbers(ctx, q, 0, nil)
	if err != nil {
		return 0, fmt.Errorf("live: %w", err)
	}
	return numbers.next, nil
}

// cleanTarget checks a target of «Übernehmen»; the zero target is none.
func cleanTarget(t model.LiveGroupTarget) (model.LiveGroupTarget, bool) {
	switch t.Kind {
	case "", model.LiveTargetNone:
		return model.LiveGroupTarget{Kind: model.LiveTargetNone}, true
	case model.LiveTargetGroup:
		return model.LiveGroupTarget{Kind: model.LiveTargetGroup, GroupID: t.GroupID}, t.GroupID > 0
	case model.LiveTargetNew:
		name, err := groupName(t.Name)
		return model.LiveGroupTarget{Kind: model.LiveTargetNew, Name: name}, err == nil
	}
	return model.LiveGroupTarget{}, false
}

// ApplySourceList answers applyLiveSourceList: the draft of a source's channel list is stored in one
// transaction (20.3.5). Entries the draft unmarks leave the offer (takeOutTx), the choice of the
// groups is stored, the marked entries come into the offer through offerEntries: numbered from
// «Nummern ab» in the order group of the source, then entry, each chosen group into its target (the
// named one, else its Suggestion, which it keeps as its stored target), the singly marked ones into
// Single; they take back an own name and a mapping by hand they kept and are no longer new. Groups
// from a source that became empty go; list_version goes up. Then the catalog is reloaded, the logo
// folders of the channels taken out are removed and, with new channels, the programme sources and
// the logo job are queued. model.ErrNotFound, model.ErrLiveNoSourceList, model.ErrLiveListChanged,
// *model.ValidationError (steps, numberFrom, targets).
func (s *Service) ApplySourceList(ctx context.Context, sourceID int64, in model.LiveListApply) (model.LiveListApplied, error) {
	verr := validateSteps(nil, in.Steps)
	if in.NumberFrom < 0 || in.NumberFrom > m3u.MaxNumber {
		verr = verr.Add("numberFrom", "invalid_value")
	}
	targets := make(map[int64]model.LiveGroupTarget, len(in.Targets))
	var known []int64 // the existing groups the targets name
	badTarget := false
	for id, t := range in.Targets {
		c, ok := cleanTarget(t)
		badTarget = badTarget || !ok
		targets[id] = c
		if c.Kind == model.LiveTargetGroup {
			known = append(known, c.GroupID)
		}
	}
	single, ok := cleanTarget(in.Single)
	if single.Kind == model.LiveTargetGroup {
		known = append(known, single.GroupID)
	}
	if badTarget || !ok {
		verr = verr.Add("targets", "invalid_value")
	}
	if verr != nil {
		return model.LiveListApplied{}, verr
	}
	// The draft is worked out before the write, on the list state of the version the draft names
	// (listState): the same version means the same entries, groups, marks and choice, since every
	// write of them raises list_version. Inside the write only the version is checked.
	st, err := s.listState(ctx, sourceID)
	if err != nil {
		return model.LiveListApplied{}, err
	}
	if st.version != in.ListVersion {
		return model.LiveListApplied{}, model.ErrLiveListChanged
	}
	d := st.draft()
	d.apply(in.Steps)
	adds := make([][]int64, len(st.groups)) // entry ids per group, in list order
	var removeIDs []int64
	total := 0
	for i := range st.entries {
		e := &st.entries[i]
		switch offered := e.has(entOffered); {
		case d.marked[i] && !offered:
			adds[e.group] = append(adds[e.group], e.id)
			total++
		case !d.marked[i] && offered:
			removeIDs = append(removeIDs, e.channelID)
		}
	}
	out := model.LiveListApplied{GroupsCreated: []string{}, GroupsDropped: []string{}}
	var removed []int64
	now := s.now().UnixMilli()
	err = s.tx(ctx, func(q *liveq.Queries) error {
		version, err := listHead(ctx, q, sourceID)
		if err != nil {
			return err
		}
		if version != in.ListVersion {
			return model.ErrLiveListChanged
		}
		if err := s.groupsExist(ctx, q, known); errors.Is(err, model.ErrNotFound) {
			return (&model.ValidationError{}).Add("targets", "invalid_value")
		} else if err != nil {
			return err
		}
		if d.st, err = withTargets(ctx, q, st); err != nil {
			return err
		}
		// «Nummern ab» is preset from the state before the take-out, as the preview showed it.
		from := in.NumberFrom
		if total > 0 && from == 0 {
			if from, err = defaultNumberFrom(ctx, q); err != nil {
				return err
			}
		}
		if total > 0 && from > m3u.MaxNumber {
			return (&model.ValidationError{}).Add("numberFrom", model.LiveNumbersExceedMax)
		}
		taken, touched, _, _, err := takeOutTx(ctx, q, removeIDs)
		if err != nil {
			return err
		}
		removed, out.Removed = taken, len(taken)
		for g := range st.groups {
			if d.chosen[g] != st.groups[g].chosen {
				if err := q.SetLiveSourceGroupChosen(ctx, liveq.SetLiveSourceGroupChosenParams{Chosen: boolInt(d.chosen[g]),
					ID: st.groups[g].id, SourceID: sourceID}); err != nil {
					return fmt.Errorf("choose source group: %w", err)
				}
			}
		}
		if total > 0 {
			if err := s.offerDraft(ctx, q, d, adds, offerPlan{sourceID: sourceID, from: from, targets: targets, single: single, now: now}, &out); err != nil {
				return err
			}
		}
		if err := q.ClearLiveSourceGroupsNew(ctx, sourceID); err != nil {
			return fmt.Errorf("source groups not new: %w", err)
		}
		if out.GroupsDropped, err = dropEmptyGroups(ctx, q, touched); err != nil {
			return err
		}
		if err := q.BumpLiveSourceListVersion(ctx, sourceID); err != nil {
			return fmt.Errorf("list version: %w", err)
		}
		out.ListVersion = version + 1
		return nil
	})
	if err != nil {
		return model.LiveListApplied{}, err
	}
	s.list.touch()
	s.removeLogos(ctx, removed)
	if err := s.reloadAdopting(ctx, sourceID); err != nil {
		return model.LiveListApplied{}, err
	}
	if out.Added > 0 { // «Danach» as after a sync: the programme sources, then the logos
		s.afterSync(ctx, model.LiveSyncResult{Offered: out.Added})
		s.queueLogos(ctx)
	}
	return out, nil
}

// withTargets returns a copy of st whose groups carry their targets as q reads them now: a target
// changes without a new list_version (deleting a viewers' group clears it and keeps its name,
// renaming one renames it). Groups other than those of st mean another version
// (model.ErrLiveListChanged).
func withTargets(ctx context.Context, q *liveq.Queries, st *listState) (*listState, error) {
	rows, err := q.ListLiveSourceListGroups(ctx, st.sourceID)
	if err != nil {
		return nil, fmt.Errorf("live: list source groups: %w", err)
	}
	if len(rows) != len(st.groups) {
		return nil, model.ErrLiveListChanged
	}
	cp := *st
	cp.groups = slices.Clone(st.groups)
	for i, r := range rows {
		g := &cp.groups[i]
		if g.id != r.ID {
			return nil, model.ErrLiveListChanged
		}
		g.targetID, g.targetName, g.keptName = r.GroupID.Int64, r.TargetName, r.GroupName.String
	}
	return &cp, nil
}

// offerPlan is what offerDraft needs of «Übernehmen».
type offerPlan struct {
	sourceID int64
	from     int
	targets  map[int64]model.LiveGroupTarget
	single   model.LiveGroupTarget
	now      int64
}

// offerDraft brings the entries adds (per group of the source) into the offer inside the write
// transaction of q and counts them and the groups it made in out.
func (s *Service) offerDraft(ctx context.Context, q *liveq.Queries, d *draft, adds [][]int64, p offerPlan, out *model.LiveListApplied) error {
	byName, names, err := groupsByName(ctx, q)
	if err != nil {
		return err
	}
	numbers, err := newOfferNumbers(ctx, q, p.from, nil)
	if err != nil {
		return err
	}
	var offered []int64
	for g, ids := range adds {
		if len(ids) == 0 {
			continue
		}
		grp := &d.st.groups[g]
		target := p.single
		if d.chosen[g] {
			var ok bool
			if target, ok = p.targets[grp.id]; !ok {
				target = grp.suggestion(byName, names)
			}
		}
		group, name, created, err := resolveTarget(ctx, q, p.sourceID, target, byName, names, p.now)
		if err != nil {
			return err
		}
		if created {
			out.GroupsCreated = append(out.GroupsCreated, name)
		}
		entries, err := offerList(ctx, q, p.sourceID, ids)
		if err != nil {
			return err
		}
		if _, err := s.offerEntries(ctx, q, p.sourceID, entries, numbers, true, offerTarget{GroupID: group}, p.now); err != nil {
			var verr *model.ValidationError
			if errors.As(err, &verr) { // from n, the only refusal is a number past 99999
				return (&model.ValidationError{}).Add("numberFrom", model.LiveNumbersExceedMax)
			}
			return err
		}
		if d.chosen[g] { // a chosen group keeps its target for the new entries of later syncs
			if err := q.SetLiveSourceGroupTarget(ctx, liveq.SetLiveSourceGroupTargetParams{GroupID: sql.NullInt64{Int64: group, Valid: group != 0},
				GroupName: nullString(name), ID: grp.id}); err != nil {
				return fmt.Errorf("store group target: %w", err)
			}
		}
		offered = append(offered, ids...)
	}
	for part := range slices.Chunk(offered, bulkMax) { // within the bound of SQL variables
		if err := q.RestoreLiveKeptValues(ctx, part); err != nil {
			return fmt.Errorf("restore kept values: %w", err)
		}
		if err := q.ClearLiveOfferedEntries(ctx, part); err != nil {
			return fmt.Errorf("entries offered: %w", err)
		}
	}
	out.Added = len(offered)
	return nil
}

// resolveTarget returns the viewers' group of a target (0 for none), its name and whether it was made
// now: an existing group; a group by name, the one of that name without regard to case (resolveGroup
// in the mockup), else a new one at the end with the source as its origin (offerGroup).
func resolveTarget(ctx context.Context, q *liveq.Queries, sourceID int64, t model.LiveGroupTarget, byName map[string]int64,
	names map[int64]string, now int64) (int64, string, bool, error) {
	switch t.Kind {
	case model.LiveTargetGroup:
		return t.GroupID, names[t.GroupID], false, nil
	case model.LiveTargetNew:
		if id, ok := byName[asciiLower(t.Name)]; ok {
			return id, names[id], false, nil
		}
		id, err := offerGroup(ctx, q, sourceID, offerTarget{NewName: t.Name}, now)
		if err != nil || id == 0 { // beyond groupsMax: no group now, the name stays for a later sync
			return 0, t.Name, false, err
		}
		byName[asciiLower(t.Name)], names[id] = id, t.Name
		return id, t.Name, true, nil
	}
	return 0, "", false, nil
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
		e := offerEntry{EntryID: r.ID, Key: r.SourceKey, ListNumber: int(r.ListNumber.Int64), Channel: liveq.InsertLiveListChannelParams{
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
// single address has no channel list and is skipped (20.3.12, point 8). A channel of a chosen group
// becomes an exception there by itself: the group stays chosen, its entry is not in the offer. It
// returns the channels taken out, the viewers' groups that held them (the caller drops those that
// became empty, after it brought new channels in), how many were skipped and the sources touched.
func takeOutTx(ctx context.Context, q *liveq.Queries, ids []int64) (taken, touched []int64, skipped int, sources []int64, err error) {
	if len(ids) == 0 {
		return nil, nil, 0, nil, nil
	}
	rows, err := takeOutRows(ctx, q, ids)
	if err != nil {
		return nil, nil, 0, nil, err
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
	groups := map[int64]bool{}
	for part := range slices.Chunk(taken, bulkMax) {
		ids, err := q.ListLiveGroupsOfChannels(ctx, part)
		if err != nil {
			return nil, nil, 0, nil, fmt.Errorf("groups of channels: %w", err)
		}
		for _, id := range ids {
			if !groups[id] {
				groups[id] = true
				touched = append(touched, id)
			}
		}
		if err := q.KeepLiveEntryValues(ctx, part); err != nil {
			return nil, nil, 0, nil, fmt.Errorf("keep entry values: %w", err)
		}
		if _, err := q.DeleteLiveOfferedChannels(ctx, part); err != nil {
			return nil, nil, 0, nil, fmt.Errorf("take channels out: %w", err)
		}
	}
	return taken, touched, skipped, sources, nil
}

// dropEmptyGroups drops those of the groups that came from a source and hold no channel any more;
// own groups stay, also empty. It returns their names.
func dropEmptyGroups(ctx context.Context, q *liveq.Queries, groups []int64) ([]string, error) {
	names := []string{}
	var ids []int64
	for part := range slices.Chunk(groups, bulkMax) {
		rows, err := q.ListLiveEmptySourceGroups(ctx, part)
		if err != nil {
			return nil, fmt.Errorf("empty groups: %w", err)
		}
		for _, r := range rows {
			ids = append(ids, r.ID)
			names = append(names, r.Name)
		}
	}
	return names, dropGroups(ctx, q, ids)
}

// dropGroups deletes viewers' groups inside the write transaction of q; the groups of sources that
// target them keep the name, so a later sync makes them again at the end (9.3). Also the helper of
// deleting groups in bulk (package 14.4).
func dropGroups(ctx context.Context, q *liveq.Queries, ids []int64) error {
	for part := range slices.Chunk(ids, bulkMax) {
		if err := q.KeepLiveSourceGroupTargetNames(ctx, part); err != nil {
			return fmt.Errorf("keep target names: %w", err)
		}
	}
	for _, id := range ids {
		if _, err := q.DeleteLiveGroup(ctx, id); err != nil {
			return fmt.Errorf("delete group: %w", err)
		}
	}
	return nil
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

// TakeOutChannels takes channels out of the offer («Aus dem Angebot nehmen» under «Sender», and the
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
	out := model.LiveTakeOut{GroupsDropped: []string{}}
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
		out.Facts, err = s.removalFacts(ctx, q, offered, nil, nil)
		return out, err
	}
	var taken []int64
	err := s.tx(ctx, func(q *liveq.Queries) error {
		var touched, sources []int64
		var err error
		if ids, err = recheck.apply(ids); err != nil {
			return err
		}
		ids = slices.Compact(slices.Sorted(slices.Values(ids)))
		if taken, touched, out.Skipped, sources, err = takeOutTx(ctx, q, ids); err != nil {
			return err
		}
		if out.GroupsDropped, err = dropEmptyGroups(ctx, q, touched); err != nil {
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

// removalFacts are the facts of channels with an entry that would leave the offer (20.3.5).
// chosen tells whether a group of the source is chosen (the draft of the preview); nil takes the
// stored choice. refill are viewers' groups the same draft brings new channels into: they do not
// become empty (the apply drops empty groups after the adds).
func (s *Service) removalFacts(ctx context.Context, q *liveq.Queries, rows []liveq.ListLiveTakeOutChannelsRow,
	chosen func(sourceGroupID int64, stored bool) bool, refill map[int64]bool) (*model.LiveRemovalFacts, error) {
	f := &model.LiveRemovalFacts{Channels: len(rows), Watching: []model.LiveRemovalViewer{}, OwnGroups: []model.LiveGroupCount{},
		DroppedGroups: []string{}, Exceptions: []model.LiveListGroupRef{}, Remaining: []model.LiveRemovalRemaining{}}
	ids := make([]int64, 0, len(rows))
	sourceOf := make(map[int64]int64, len(rows))
	bySource := map[int64]int{}
	sourceName := map[int64]string{}
	exceptions := map[int64]*model.LiveListGroupRef{}
	for _, r := range rows {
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
		isChosen := r.Chosen == 1
		if chosen != nil {
			isChosen = chosen(r.SourceGroupID, isChosen)
		}
		if isChosen && r.SourceGroupID != 0 && exceptions[r.SourceGroupID] == nil {
			exceptions[r.SourceGroupID] = &model.LiveListGroupRef{ID: r.SourceGroupID, Title: r.SourceGroupTitle}
		}
	}
	for _, id := range slices.Sorted(func(yield func(int64) bool) {
		for id := range exceptions {
			if !yield(id) {
				return
			}
		}
	}) {
		if f.ExceptionsCount++; len(f.Exceptions) < factsTop {
			f.Exceptions = append(f.Exceptions, *exceptions[id])
		}
	}
	s.watchingFacts(f, idSet(ids))
	if err := groupFacts(ctx, q, f, ids, sourceOf, bySource, sourceName, refill); err != nil {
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

// groupFacts adds the places in own groups, the groups from a source that become empty and what of
// each source stays in the offer.
func groupFacts(ctx context.Context, q *liveq.Queries, f *model.LiveRemovalFacts, ids []int64, sourceOf map[int64]int64,
	bySource map[int64]int, sourceName map[int64]string, refill map[int64]bool) error {
	type group struct {
		name            string
		origin          bool
		members, leaves int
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
				g = &group{name: r.Name, origin: r.OriginSourceID.Valid, members: int(r.Members)}
				groups[r.ID] = g
				order = append(order, r.ID)
			}
			g.leaves++
			leaving[[2]int64{sourceOf[r.ChannelID], r.ID}]++
		}
	}
	for _, id := range order {
		g := groups[id]
		switch {
		case !g.origin:
			if f.OwnGroupsCount++; len(f.OwnGroups) < factsTop {
				f.OwnGroups = append(f.OwnGroups, model.LiveGroupCount{ID: id, Name: g.name, Channels: g.leaves})
			}
		case g.leaves == g.members && !refill[id]:
			if f.DroppedGroupsCount++; len(f.DroppedGroups) < factsTop {
				f.DroppedGroups = append(f.DroppedGroups, g.name)
			}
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

// MarkSourceEntriesSeen answers markLiveSourceEntriesSeen («Nicht mehr als neu zeigen», at once and
// without a draft): the entries in.IDs, or without ids every entry matching in.Filter as the draft
// in.Steps has it, except in.ExceptIDs, are no longer new; a group is no longer new once it has no new
// entry. It returns how many entries changed. A list_version other than in.ListVersion, before or
// inside the write, is model.ErrLiveListChanged and changes nothing. model.ErrNotFound,
// model.ErrLiveNoSourceList, *model.ValidationError (steps, filter, ids).
func (s *Service) MarkSourceEntriesSeen(ctx context.Context, sourceID int64, in model.LiveSeenInput) (int, error) {
	verr := validateFilter(validateSteps(nil, in.Steps), "filter", in.Filter)
	if len(in.IDs) > listIDsMax || len(in.ExceptIDs) > listIDsMax {
		verr = verr.Add("ids", "invalid_value")
	}
	if verr != nil {
		return 0, verr
	}
	ids := in.IDs
	if len(ids) == 0 {
		st, err := s.listState(ctx, sourceID)
		if err != nil {
			return 0, err
		}
		if st.version != in.ListVersion {
			return 0, model.ErrLiveListChanged
		}
		d := st.draft()
		d.apply(in.Steps)
		except := idSet(in.ExceptIDs)
		d.scan(compileFilter(in.Filter), nil, func(i int) {
			if e := &st.entries[i]; e.has(entNew) && !except[e.id] {
				ids = append(ids, e.id)
			}
		})
	} else if version, err := listHead(ctx, liveq.New(s.db.Read), sourceID); err != nil {
		return 0, err
	} else if version != in.ListVersion {
		return 0, model.ErrLiveListChanged
	}
	var n int64
	err := s.tx(ctx, func(q *liveq.Queries) error {
		version, err := listHead(ctx, q, sourceID)
		if err != nil {
			return err
		}
		if version != in.ListVersion { // a sync committed after the read above
			return model.ErrLiveListChanged
		}
		for part := range slices.Chunk(ids, bulkMax) {
			c, err := q.ClearLiveSourceEntriesNew(ctx, liveq.ClearLiveSourceEntriesNewParams{SourceID: sourceID, Ids: part})
			if err != nil {
				return fmt.Errorf("entries not new: %w", err)
			}
			n += c
		}
		if err := q.ClearLiveSourceGroupsNew(ctx, sourceID); err != nil {
			return fmt.Errorf("source groups not new: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	s.list.touch()
	return int(n), nil
}

// Underway answers getLiveUnderway, the strip «Unterwegs» (20.3.5); it needs no store of its own.
// Since is the newest created_at of the channels (an «Übernehmen» writes all of its channels with one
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
