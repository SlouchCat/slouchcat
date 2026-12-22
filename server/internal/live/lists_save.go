package live

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Saving channel lists (concept 34, section 5.2). planLists works out from the stored state what a
// request does, without writing; the dry run ends there, the save carries the plan out (applyLists) in
// the write transaction the plan was read in. So both say the same, and a state older than the write
// never decides which channel leaves television.

// SaveLists answers saveLiveLists: everything of in in one transaction, or with in.DryRun only what it
// would do. A channel leaves television only when this request takes its last list (deleting a list
// included): an entry through takeOutTx, a single address is switched off. A channel that is off and in no
// list is switched on when it is put into one (one with DRM stays off); off by hand in a list it stays off. New channels get numbers behind the last one in the order of the lists and their places.
// Unknown references, and missing entries not in television, are left out. The channels of a source with
// a draft come into a list only with that source as in.SourceID (changes invalid_value).
//
// Afterwards, also when the request ended meanwhile and without an error of its own (afterSave), the
// catalog is reloaded and the grants of the sources concerned adopted, the logos of
// removed channels go, and with new channels, mappings or the end of a draft every programme source is
// read anew (byHand: an unchanged file would bring the new channels no programmes) and the logo job runs.
// list_version of a source goes up with a channel that came or left and with the end of its draft.
// model.ErrNotFound (source, list), model.ErrLiveSetupDone, model.ErrLiveSetupChanged,
// *model.ValidationError (changes, mappings, changes.lists.<index>.name), *model.LiveFieldError (name taken, too_many_groups on changes).
func (s *Service) SaveLists(ctx context.Context, in model.LiveListsSave) (model.LiveListsSaved, error) {
	if in.SourceID != 0 {
		if err := openSetup(ctx, liveq.New(s.db.Read), in.SourceID, in.SetupRevision); err != nil {
			return model.LiveListsSaved{}, err
		}
	}
	if verr := validateMappings(validateListChanges(nil, in.Changes), in.Mappings); verr != nil {
		return model.LiveListsSaved{}, verr
	}
	if in.DryRun {
		tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return model.LiveListsSaved{}, fmt.Errorf("live: begin read: %w", err)
		}
		defer func() { _ = tx.Rollback() }()
		p, err := s.planLists(ctx, liveq.New(tx), in)
		if err != nil {
			return model.LiveListsSaved{}, err
		}
		return p.saved(), nil
	}
	var p *listsPlan
	var done listsDone
	err := s.tx(ctx, func(q *liveq.Queries) error {
		var err error
		if p, err = s.planLists(ctx, q, in); err != nil {
			return err
		}
		done, err = s.applyLists(ctx, q, in, p)
		return err
	})
	if err != nil {
		return model.LiveListsSaved{}, err
	}
	out := p.saved()
	out.Created = done.created
	s.afterSave(ctx, p, done, &out)
	return out, nil
}

// afterSaveTime bounds what follows the commit of a save.
const afterSaveTime = 30 * time.Second

// afterCommit is the context of what follows a commit: the request may have ended, what is stored still
// needs its jobs, the catalog and the grants.
func afterCommit(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), afterSaveTime)
}

// logAfterSave logs a step after the commit that failed; the answer stays that of the save. No address
// reaches the log.
func (s *Service) logAfterSave(ctx context.Context, step string, err error) {
	s.log.WarnContext(ctx, "after saving the channel lists: "+step+" failed", "err", urlShaped.ReplaceAllString(err.Error(), redacted))
}

// afterSave does what follows the commit of SaveLists and fills the open network proposals. The jobs
// come first: nothing that fails later, nor a request that ended, keeps the new channels without
// programmes and logos.
func (s *Service) afterSave(ctx context.Context, p *listsPlan, done listsDone, out *model.LiveListsSaved) {
	ctx, cancel := afterCommit(ctx)
	defer cancel()
	s.list.touch()
	s.removeLogos(ctx, done.removed) // before the logo job: a new channel may have the id of a removed one
	if out.Added > 0 || len(done.mapped) > 0 || p.endsDraft {
		if err := s.loadGuidesAfterSave(ctx); err != nil {
			s.logAfterSave(ctx, "queueing the programme load", err)
		}
	}
	if out.Added > 0 {
		s.queueLogos(ctx)
	}
	s.dropSuggestions(done.mapped, nil)
	if len(p.sources) == 0 { // only names, order and places
		if err := s.reload(ctx); err != nil {
			s.logAfterSave(ctx, "the reload", err)
		}
	}
	for _, id := range p.sources {
		if err := s.reloadAdopting(ctx, id); err != nil {
			s.logAfterSave(ctx, "adopting the grants", err)
		}
	}
	if len(done.mapped) > 0 {
		s.refreshNowNext(ctx) // «Ohne Programm lassen» at once, the rest with the load
	}
	grants, err := s.ListGrants(ctx)
	if err != nil {
		s.logAfterSave(ctx, "reading the grants", err)
	}
	for _, g := range grants.Proposals {
		if slices.Contains(p.sources, g.SourceID) {
			out.NetworkOpen = append(out.NetworkOpen, model.LiveOpenGrant{SourceID: g.SourceID, Kind: g.Kind, Count: len(g.Items)})
		}
	}
}

// withoutDrafts leaves out the channels of sources with a draft: until it is saved, nothing but SaveLists
// with that source brings them into television. Only a single address has a channel by then.
func withoutDrafts(ctx context.Context, q *liveq.Queries, ids []int64) ([]int64, error) {
	rows, err := q.ListLiveDraftSingles(ctx)
	if err != nil {
		return nil, fmt.Errorf("live: channels of drafts: %w", err)
	}
	if len(rows) == 0 {
		return ids, nil
	}
	draft := idSet(rows)
	return slices.DeleteFunc(slices.Clone(ids), func(id int64) bool { return draft[id] }), nil
}

// validateListChanges checks what needs no stored state. A name taken by another list is found by
// planLists.
func validateListChanges(verr *model.ValidationError, c model.LiveListChanges) *model.ValidationError {
	if len(c.Lists) > model.LiveChangeListsMax || len(c.DeletedGroupIDs) > model.LiveChangeListsMax || len(c.ListOrder) > model.LiveChangeListsMax {
		return verr.Add("changes", model.LiveTooMany)
	}
	invalid, tooMany, total := false, false, 0
	named := map[model.LiveListKey]bool{}
	validKey := func(k model.LiveListKey) bool {
		return k.Valid() && utf8.RuneCountInString(k.Key) <= model.LiveListKeyMax
	}
	for i, l := range c.Lists {
		invalid = invalid || !validKey(l.LiveListKey) || named[l.LiveListKey]
		named[l.LiveListKey] = true
		for _, refs := range [][]model.LiveEntryRef{l.Add, l.Remove, l.Order} {
			total += len(refs)
			tooMany = tooMany || len(refs) > model.LiveRefsMax
			invalid = invalid || slices.ContainsFunc(refs, func(r model.LiveEntryRef) bool { return !r.Valid() })
		}
		if l.Name == nil {
			if l.Key != "" {
				verr = verr.Add(listNameField(i), "required")
			}
			continue
		}
		var nameErr *model.ValidationError
		if _, err := groupName(*l.Name); errors.As(err, &nameErr) {
			verr = verr.Add(listNameField(i), nameErr.Fields[0].Code)
		}
	}
	for _, id := range c.DeletedGroupIDs {
		k := model.LiveListKey{GroupID: id}
		invalid = invalid || id < 1 || named[k] // twice, or changed and deleted
		named[k] = true
	}
	ordered := map[model.LiveListKey]bool{}
	for _, k := range c.ListOrder {
		// A deleted list and an unknown new one have no place.
		invalid = invalid || !validKey(k) || ordered[k] || (k.Key != "" && !named[k]) || slices.Contains(c.DeletedGroupIDs, k.GroupID)
		ordered[k] = true
	}
	switch {
	case tooMany || total > model.LiveChangeRefsMax:
		return verr.Add("changes", model.LiveTooMany)
	case invalid:
		return verr.Add("changes", "invalid_value")
	}
	return verr
}

func listNameField(i int) string { return fmt.Sprintf("changes.lists.%d.name", i) }

// validateMappings checks what needs no stored state; that the programme channel exists is checked by
// planLists.
func validateMappings(verr *model.ValidationError, mappings []model.LiveEntryMapping) *model.ValidationError {
	if len(mappings) > model.LiveRefsMax {
		return verr.Add("mappings", model.LiveTooMany)
	}
	seen := map[model.LiveEntryRef]bool{}
	for _, m := range mappings {
		if !m.Ref.Valid() || seen[m.Ref] || m.EpgSourceID < 0 || (m.EpgSourceID == 0) != (m.EpgChannelID == "") {
			return verr.Add("mappings", "invalid_value")
		}
		seen[m.Ref] = true
	}
	return verr
}

// listMember is a channel in the plan: a stored one by its id, or an entry that is not in television yet
// by its negative id, until the save has made its channel.
type listMember = int64

// listPlan is one channel list as it is after the save.
type listPlan struct {
	id      int64 // 0 for a new list
	key     string
	name    string // the new name, "" = unchanged
	hidden  *bool
	changed bool            // its members or their order may differ from the stored ones
	members []listMember    // in their order
	places  map[int64]int64 // the stored positions
}

// listsPlan is what a request does.
type listsPlan struct {
	lists     []*listPlan // in their order afterwards
	reorder   bool
	deleted   []int64
	fresh     []listMember    // the entries that come into television, in the order of their numbers
	entryFrom map[int64]int64 // the source of an entry, by the id of the entry
	switchOn  []int64         // channels that are off and come into their first list, or their draft ends
	leaving   []liveq.ListLiveTakeOutChannelsRow
	mappings  []plannedMapping
	sources   []int64 // with a channel that comes or leaves, and the source whose draft ends
	endsDraft bool
	removal   *model.LiveRemovalFacts
}

type plannedMapping struct {
	member    listMember
	source    int64
	channelID string
}

// saved is the answer of the plan, without what only a save knows.
func (p *listsPlan) saved() model.LiveListsSaved {
	return model.LiveListsSaved{Created: []model.LiveListCreated{}, Added: len(p.fresh) + len(p.switchOn), Removed: len(p.leaving),
		Removal: p.removal, NetworkOpen: []model.LiveOpenGrant{}}
}

// planLists reads the stored state through q and works out what in does. Errors as SaveLists.
func (s *Service) planLists(ctx context.Context, q *liveq.Queries, in model.LiveListsSave) (*listsPlan, error) {
	if in.SourceID != 0 {
		if err := openSetup(ctx, q, in.SourceID, in.SetupRevision); err != nil {
			return nil, err
		}
	}
	p := &listsPlan{deleted: in.Changes.DeletedGroupIDs, endsDraft: in.SourceID != 0}
	refs, err := resolveRefs(ctx, q, in)
	if err != nil {
		return nil, err
	}
	p.entryFrom = refs.entryFrom
	assigned, err := q.ListLiveGroupMembers(ctx, 0)
	if err != nil {
		return nil, fmt.Errorf("live: list group members: %w", err)
	}
	changes, err := p.planNames(ctx, q, in.Changes)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]*listPlan, len(p.lists))
	for _, l := range p.lists {
		if l.id != 0 {
			byID[l.id] = l
		}
	}
	before := map[listMember]bool{} // in a list now
	for _, a := range assigned {
		before[a.ChannelID] = true
		if l := byID[a.GroupID]; l != nil {
			l.members = append(l.members, a.ChannelID)
			l.places[a.ChannelID] = a.Position
		}
	}
	for i, c := range in.Changes.Lists {
		if err := changes[i].change(c, refs, in.SourceID); err != nil {
			return nil, err
		}
	}
	after := map[listMember]bool{}
	for _, l := range p.lists {
		for _, m := range l.members {
			if m < 0 && !after[m] {
				p.fresh = append(p.fresh, m)
			}
			after[m] = true
		}
	}
	if err := numbersFor(ctx, q, len(p.fresh)); err != nil {
		return nil, err
	}
	sources := map[int64]bool{}
	if in.SourceID != 0 {
		sources[in.SourceID] = true
	}
	for _, m := range p.fresh {
		sources[refs.entryFrom[-m]] = true
	}
	// Switched off by hand a channel stays off in the list it was in; one in no list goes on.
	var first []int64
	for m := range after {
		if m > 0 && !before[m] {
			first = append(first, m)
		}
	}
	slices.Sort(first)
	for part := range slices.Chunk(first, bulkMax) {
		off, err := q.ListLiveChannelsOff(ctx, part)
		if err != nil {
			return nil, fmt.Errorf("live: channels switched off: %w", err)
		}
		for _, r := range off {
			p.switchOn = append(p.switchOn, r.ID)
			sources[r.SourceID] = true
		}
	}
	for _, r := range refs.singles { // the draft made its channel off, whatever list has it
		if after[r.ID] && r.Enabled == 0 && before[r.ID] && r.SourceID == in.SourceID {
			p.switchOn = append(p.switchOn, r.ID)
		}
	}
	slices.Sort(p.switchOn)
	var leaving []int64
	for m := range before {
		if !after[m] {
			leaving = append(leaving, m)
		}
	}
	slices.Sort(leaving)
	if p.leaving, err = takeOutRows(ctx, q, leaving); err != nil {
		return nil, err
	}
	for _, r := range p.leaving {
		sources[r.SourceID] = true
	}
	p.sources = slices.Sorted(maps.Keys(sources))
	if len(p.leaving) > 0 {
		if p.removal, err = s.removalFacts(ctx, q, p.leaving, nil); err != nil {
			return nil, err
		}
	}
	gone := idSet(leaving)
	for _, m := range in.Mappings {
		member, ok := refs.member[m.Ref]
		if !ok || gone[member] || (member < 0 && !after[member]) { // no channel to map after the save
			continue
		}
		if m.EpgSourceID != 0 {
			known, err := q.LiveEpgChannelExists(ctx, liveq.LiveEpgChannelExistsParams{SourceID: m.EpgSourceID, EpgChannelID: m.EpgChannelID})
			if err != nil {
				return nil, fmt.Errorf("live: guide channel: %w", err)
			}
			if known != 1 {
				return nil, (&model.ValidationError{}).Add("mappings", "invalid_value")
			}
		}
		p.mappings = append(p.mappings, plannedMapping{member: member, source: m.EpgSourceID, channelID: m.EpgChannelID})
	}
	return p, nil
}

// numbersFor checks that n new channels get a number (offerFresh): *model.ValidationError (changes
// too_many) when every number up to 99999 is taken before.
func numbersFor(ctx context.Context, q *liveq.Queries, n int) error {
	if n == 0 {
		return nil
	}
	numbers, err := newOfferNumbers(ctx, q, 0, nil)
	if err != nil {
		return err
	}
	for range n {
		if _, err := numbers.take(0); err != nil {
			return (&model.ValidationError{}).Add("changes", model.LiveTooMany)
		}
	}
	return nil
}

// planNames fills the lists of the plan in their order afterwards, with names and hidden, and returns
// the list of every change. model.ErrNotFound for an unknown list, *model.LiveFieldError.
func (p *listsPlan) planNames(ctx context.Context, q *liveq.Queries, c model.LiveListChanges) ([]*listPlan, error) {
	rows, err := q.ListLiveGroups(ctx)
	if err != nil {
		return nil, fmt.Errorf("live: list groups: %w", err)
	}
	byKey := make(map[model.LiveListKey]*listPlan, len(rows)+len(c.Lists))
	names := make(map[*listPlan]string, len(rows)) // the stored ones
	var order []*listPlan
	deleted := idSet(p.deleted)
	for _, r := range rows {
		if deleted[r.ID] {
			delete(deleted, r.ID)
			continue
		}
		l := &listPlan{id: r.ID, places: map[int64]int64{}}
		byKey[model.LiveListKey{GroupID: r.ID}], names[l] = l, r.Name
		order = append(order, l)
	}
	if len(deleted) > 0 {
		return nil, model.ErrNotFound
	}
	changes := make([]*listPlan, len(c.Lists))
	renamed := map[*listPlan]bool{}
	for i, ch := range c.Lists {
		l := byKey[ch.LiveListKey]
		switch {
		case l == nil && ch.GroupID != 0:
			return nil, model.ErrNotFound
		case l == nil:
			l = &listPlan{key: ch.Key, places: map[int64]int64{}}
			byKey[ch.LiveListKey] = l
			order = append(order, l)
		}
		changes[i], l.hidden = l, ch.Hidden
		if ch.Name != nil {
			name, err := groupName(*ch.Name) // validated by validateListChanges
			if err != nil {
				return nil, err
			}
			if name != names[l] {
				l.name = name
			}
			renamed[l] = true
		}
	}
	if len(order) > groupsMax && len(order) > len(rows) {
		return nil, &model.LiveFieldError{Field: "changes", Code: model.LiveTooManyGroups}
	}
	// The names afterwards count, so two lists may swap theirs and a new one may take that of a
	// deleted one.
	taken := map[string]bool{}
	for l, name := range names {
		if !renamed[l] {
			taken[asciiLower(name)] = true
		}
	}
	for i, ch := range c.Lists {
		if ch.Name == nil {
			continue
		}
		l := changes[i]
		name := l.name
		if name == "" {
			name = names[l]
		}
		if taken[asciiLower(name)] {
			return nil, &model.LiveFieldError{Field: listNameField(i), Code: model.LiveGroupTaken}
		}
		taken[asciiLower(name)] = true
	}
	placed := map[*listPlan]bool{}
	for _, k := range c.ListOrder {
		l := byKey[k]
		if l == nil {
			return nil, model.ErrNotFound
		}
		p.lists = append(p.lists, l)
		placed[l] = true
	}
	for _, l := range order { // those not named stay behind, in their order
		if !placed[l] {
			p.lists = append(p.lists, l)
		}
	}
	p.reorder = len(c.ListOrder) > 0
	return changes, nil
}

// change applies one change to the members of a list: add at the end, remove, then order. A channel of
// another source with a draft than sourceID does not come in.
func (l *listPlan) change(c model.LiveListChange, refs *resolvedRefs, sourceID int64) error {
	l.changed = len(c.Add) > 0 || len(c.Remove) > 0 || len(c.Order) > 0
	in := idSet(l.members)
	for _, r := range c.Add {
		m, ok := refs.member[r]
		if !ok || in[m] {
			continue
		}
		if from := refs.draftOf[m]; from != 0 && from != sourceID {
			return (&model.ValidationError{}).Add("changes", "invalid_value")
		}
		in[m] = true
		l.members = append(l.members, m)
	}
	for _, r := range c.Remove {
		if m, ok := refs.member[r]; ok {
			delete(in, m)
		}
	}
	ordered := make([]listMember, 0, len(in))
	take := func(m listMember) {
		if in[m] {
			ordered = append(ordered, m)
			delete(in, m) // a second time is ignored
		}
	}
	for _, r := range c.Order {
		if m, ok := refs.member[r]; ok {
			take(m)
		}
	}
	for _, m := range l.members {
		take(m)
	}
	l.members = ordered
	return nil
}

// resolvedRefs are the references of a request as they are stored now.
type resolvedRefs struct {
	member    map[model.LiveEntryRef]listMember // without the unknown ones and the missing entries not in television
	draftOf   map[listMember]int64              // the source with a draft a member is from
	entryFrom map[int64]int64
	singles   []liveq.ListLiveRefSinglesRow
}

// resolveRefs reads what the references of a request stand for. A browser that loaded the lists before a
// channel took another quality still names the old one: an entry the request takes out of a list, which
// has no channel itself, means the one channel of its tile, everywhere in the request, so moving it does
// not make a second channel. An entry only put in is that quality.
func resolveRefs(ctx context.Context, q *liveq.Queries, in model.LiveListsSave) (*resolvedRefs, error) {
	entries, channels, removed := map[int64]bool{}, map[int64]bool{}, map[int64]bool{}
	note := func(r model.LiveEntryRef) {
		if r.EntryID != 0 {
			entries[r.EntryID] = true
		} else {
			channels[r.ChannelID] = true
		}
	}
	for _, l := range in.Changes.Lists {
		for _, refs := range [][]model.LiveEntryRef{l.Add, l.Remove, l.Order} {
			for _, r := range refs {
				note(r)
			}
		}
		for _, r := range l.Remove {
			removed[r.EntryID] = true
		}
	}
	tiles := tileChannels{tile: map[int64]tileKey{}, channels: map[tileKey][]int64{}}
	for _, m := range in.Mappings {
		note(m.Ref)
	}
	out := &resolvedRefs{member: map[model.LiveEntryRef]listMember{}, draftOf: map[listMember]int64{}, entryFrom: map[int64]int64{}}
	for part := range slices.Chunk(slices.Sorted(maps.Keys(entries)), bulkMax) {
		rows, err := q.ListLiveRefEntries(ctx, part)
		if err != nil {
			return nil, fmt.Errorf("live: entries of the lists: %w", err)
		}
		for _, r := range rows {
			m := r.ChannelID
			if m == 0 && removed[r.ID] {
				if m, err = tiles.only(ctx, q, r.ID); err != nil {
					return nil, err
				}
			}
			if m == 0 {
				if r.Missing == 1 {
					continue
				}
				m = -r.ID
			}
			out.member[model.LiveEntryRef{EntryID: r.ID}], out.entryFrom[r.ID] = m, r.SourceID
			if r.HasSetup == 1 {
				out.draftOf[m] = r.SourceID
			}
		}
	}
	for part := range slices.Chunk(slices.Sorted(maps.Keys(channels)), bulkMax) {
		rows, err := q.ListLiveRefSingles(ctx, part)
		if err != nil {
			return nil, fmt.Errorf("live: channels of the lists: %w", err)
		}
		for _, r := range rows {
			out.member[model.LiveEntryRef{ChannelID: r.ID}] = r.ID
			if r.HasSetup == 1 {
				out.draftOf[r.ID] = r.SourceID
			}
		}
		out.singles = append(out.singles, rows...)
	}
	return out, nil
}

// tileChannels are the channels of the tiles of the source groups read so far.
type tileChannels struct {
	tile     map[int64]tileKey // of every entry read; the zero key for one that is a tile of its own
	channels map[tileKey][]int64
}

// only returns the channel of the tile of an entry when it has exactly one, else 0.
func (t *tileChannels) only(ctx context.Context, q *liveq.Queries, entryID int64) (int64, error) {
	if _, read := t.tile[entryID]; !read {
		rows, err := q.ListLiveQualitySiblings(ctx, entryID)
		if err != nil {
			return 0, fmt.Errorf("live: qualities: %w", err)
		}
		for _, r := range rows {
			k, ok := tileKeyOf(r.SourceGroupID, r.Name)
			t.tile[r.ID] = k
			if ok && r.ChannelID != 0 {
				t.channels[k] = append(t.channels[k], r.ChannelID)
			}
		}
	}
	if c := t.channels[t.tile[entryID]]; len(c) == 1 {
		return c[0], nil
	}
	return 0, nil
}

// listsDone is what a save needs after its commit.
type listsDone struct {
	created         []model.LiveListCreated
	removed, mapped []int64 // channels
}

// applyLists carries the plan out inside the write transaction of q.
func (s *Service) applyLists(ctx context.Context, q *liveq.Queries, in model.LiveListsSave, p *listsPlan) (listsDone, error) {
	done := listsDone{created: []model.LiveListCreated{}}
	now := s.now().UnixMilli()
	// «Behind the last one» means the last one before anything leaves: no new channel takes the number
	// a viewer knows from another.
	numbers, err := newOfferNumbers(ctx, q, 0, nil)
	if err != nil {
		return done, err
	}
	if err := p.storeLists(ctx, q, now, &done); err != nil {
		return done, err
	}
	leaving := make([]int64, 0, len(p.leaving))
	var off []int64
	for _, r := range p.leaving {
		leaving = append(leaving, r.ID)
		if r.EntryID == 0 {
			off = append(off, r.ID)
		}
	}
	if done.removed, _, _, err = takeOutTx(ctx, q, leaving); err != nil {
		return done, err
	}
	for _, sw := range []struct {
		ids []int64
		on  bool
	}{{off, false}, {p.switchOn, true}} {
		for part := range slices.Chunk(sw.ids, bulkMax) {
			if _, err := q.UpdateLiveChannelsEnabled(ctx, liveq.UpdateLiveChannelsEnabledParams{Enabled: boolInt(sw.on), Ids: part}); err != nil {
				return done, fmt.Errorf("switch channels: %w", err)
			}
		}
	}
	channelOf, err := s.offerFresh(ctx, q, p, numbers, now)
	if err != nil {
		return done, err
	}
	channel := func(m listMember) int64 {
		if m < 0 {
			return channelOf[-m]
		}
		return m
	}
	for _, l := range p.lists {
		if l.changed {
			if err := l.store(ctx, q, channel); err != nil {
				return done, err
			}
		}
	}
	for _, m := range p.mappings {
		id := channel(m.member)
		if err := q.SetLiveChannelEpgMapping(ctx, liveq.SetLiveChannelEpgMappingParams{EpgMode: model.LiveEpgManual,
			EpgSourceID: sql.NullInt64{Int64: m.source, Valid: m.source != 0}, EpgChannelID: nullString(m.channelID), ID: id}); err != nil {
			return done, fmt.Errorf("store mapping: %w", err)
		}
		done.mapped = append(done.mapped, id)
	}
	if in.SourceID != 0 {
		if _, err := q.SetLiveSourceSetup(ctx, liveq.SetLiveSourceSetupParams{Now: now, ID: in.SourceID}); err != nil {
			return done, fmt.Errorf("end draft: %w", err)
		}
	}
	for _, id := range p.sources {
		if err := q.ClearLiveSourceGroupsNew(ctx, id); err != nil {
			return done, fmt.Errorf("source groups not new: %w", err)
		}
		if err := q.BumpLiveSourceListVersion(ctx, id); err != nil {
			return done, fmt.Errorf("list version: %w", err)
		}
	}
	return done, nil
}

// storeLists deletes, renames, hides, makes and orders the lists; the plan gets the ids of new ones.
func (p *listsPlan) storeLists(ctx context.Context, q *liveq.Queries, now int64, done *listsDone) error {
	if err := dropGroups(ctx, q, p.deleted); err != nil {
		return err
	}
	// Names are unique in the table at every moment: the renamed lists give theirs up first. A name
	// never holds a control character (groupName), so the one in between is free.
	for _, l := range p.lists {
		if l.id != 0 && l.name != "" {
			if _, err := q.RenameLiveGroup(ctx, liveq.RenameLiveGroupParams{Name: fmt.Sprintf("\x01%d", l.id), ID: l.id}); err != nil {
				return fmt.Errorf("free group name: %w", err)
			}
		}
	}
	for _, l := range p.lists {
		switch {
		case l.id == 0:
			row, err := q.InsertLiveGroup(ctx, liveq.InsertLiveGroupParams{Name: l.name, Now: now})
			if err != nil {
				return fmt.Errorf("insert group: %w", err)
			}
			l.id = row.ID
			done.created = append(done.created, model.LiveListCreated{Key: l.key, GroupID: l.id})
		case l.name != "":
			if _, err := q.RenameLiveGroup(ctx, liveq.RenameLiveGroupParams{Name: l.name, ID: l.id}); err != nil {
				return fmt.Errorf("rename group: %w", err)
			}
			if err := q.RenameLiveSourceGroupTargets(ctx, liveq.RenameLiveSourceGroupTargetsParams{Name: nullString(l.name),
				ID: sql.NullInt64{Int64: l.id, Valid: true}}); err != nil {
				return fmt.Errorf("rename group targets: %w", err)
			}
		}
		if l.hidden != nil {
			if _, err := q.SetLiveGroupHidden(ctx, liveq.SetLiveGroupHiddenParams{Hidden: boolInt(*l.hidden), ID: l.id}); err != nil {
				return fmt.Errorf("hide group: %w", err)
			}
		}
	}
	if !p.reorder {
		return nil
	}
	for i, l := range p.lists {
		if _, err := q.SetLiveGroupPosition(ctx, liveq.SetLiveGroupPositionParams{Position: int64(i), ID: l.id}); err != nil {
			return fmt.Errorf("set group position: %w", err)
		}
	}
	return nil
}

// offerFresh brings the new entries of the plan into television and returns their channels by entry.
func (s *Service) offerFresh(ctx context.Context, q *liveq.Queries, p *listsPlan, numbers *offerNumbers, now int64) (map[int64]int64, error) {
	if len(p.fresh) == 0 {
		return nil, nil
	}
	bySource := map[int64][]int64{}
	ids := make([]int64, 0, len(p.fresh))
	for _, m := range p.fresh {
		ids = append(ids, -m)
		bySource[p.entryFrom[-m]] = append(bySource[p.entryFrom[-m]], -m)
	}
	entries := make(map[int64]offerEntry, len(ids))
	for source, of := range bySource {
		list, err := offerList(ctx, q, source, of)
		if err != nil {
			return nil, err
		}
		for _, e := range list {
			e.ListNumber = 0 // behind the last one, never the number of the list
			entries[e.EntryID] = e
		}
	}
	out := make(map[int64]int64, len(ids))
	// The numbers follow the lists, so the entries go in runs of one source.
	for len(ids) > 0 {
		source := p.entryFrom[ids[0]]
		n := 1
		for n < len(ids) && p.entryFrom[ids[n]] == source {
			n++
		}
		run := make([]offerEntry, 0, n)
		for _, id := range ids[:n] {
			run = append(run, entries[id])
		}
		channels, err := s.offerEntries(ctx, q, source, run, numbers, true, offerTarget{}, now)
		if err != nil {
			return nil, err
		}
		for i, id := range channels {
			out[ids[i]] = id
		}
		ids = ids[n:]
	}
	for _, m := range p.fresh {
		ids = append(ids, -m)
	}
	for part := range slices.Chunk(ids, bulkMax) {
		if err := q.RestoreLiveKeptValues(ctx, part); err != nil {
			return nil, fmt.Errorf("restore kept values: %w", err)
		}
		if err := q.ClearLiveOfferedEntries(ctx, part); err != nil {
			return nil, fmt.Errorf("entries offered: %w", err)
		}
	}
	return out, nil
}

// store writes the members of a list: those gone leave it, the others get a position only where theirs
// does not follow the order already.
func (l *listPlan) store(ctx context.Context, q *liveq.Queries, channel func(listMember) int64) error {
	stay := idSet(l.members)
	var gone []int64
	for id := range l.places {
		if !stay[id] {
			gone = append(gone, id)
		}
	}
	for part := range slices.Chunk(gone, bulkMax) {
		if _, err := q.RemoveLiveChannelsFromGroup(ctx, liveq.RemoveLiveChannelsFromGroupParams{GroupID: l.id, ChannelIds: part}); err != nil {
			return fmt.Errorf("remove channels from group: %w", err)
		}
	}
	next := int64(0)
	for _, m := range l.members {
		at, stored := l.places[m]
		if !stored || at < next {
			if _, err := q.PlaceLiveChannelInGroup(ctx, liveq.PlaceLiveChannelInGroupParams{GroupID: l.id, Position: next,
				ChannelID: channel(m)}); err != nil {
				return fmt.Errorf("place channel: %w", err)
			}
			at = next
		}
		next = at + 1
	}
	return nil
}
