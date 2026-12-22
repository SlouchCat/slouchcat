package live

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Network grants before the first saving (concept 34, section 4.5): step «Netzwerk» shows which targets
// the draft of a source will need. They are proposals for the eye only: DecideGrants and the adoption
// of a group ask with show off, so nothing is granted or received for a channel that is not saved.

// draftNeeds is what the sources with a draft are and, with show, would need once saved.
type draftNeeds struct {
	show    bool
	sources map[int64]bool // the sources with a draft
	// addresses are the stream addresses (secrets) of the entries the drafts put into a list, by the
	// source of the entry; an entry may be one of a source that is saved already.
	addresses map[int64][]string
}

// saved is d without what waits for the saving.
func (d draftNeeds) saved() draftNeeds { return draftNeeds{sources: d.sources} }

// loadDrafts reads the drafts, with show also the addresses of what they put into the lists: added and
// not removed again, in a list that is there and not deleted by the draft, still listed by its source.
// As in SaveLists, a draft brings in no entry of another source with a draft.
func (s *Service) loadDrafts(ctx context.Context, q *liveq.Queries, show bool) (draftNeeds, error) {
	d := draftNeeds{show: show, sources: map[int64]bool{}, addresses: map[int64][]string{}}
	rows, err := q.ListLiveDrafts(ctx)
	if err != nil {
		return draftNeeds{}, fmt.Errorf("live: list drafts: %w", err)
	}
	for _, r := range rows {
		d.sources[r.ID] = true
	}
	if !show || len(rows) == 0 {
		return d, nil
	}
	groups, err := q.ListLiveGroups(ctx)
	if err != nil {
		return draftNeeds{}, fmt.Errorf("live: list groups: %w", err)
	}
	lists := make(map[int64]bool, len(groups))
	for _, g := range groups {
		lists[g.ID] = true
	}
	by := map[int64][]int64{} // the drafts that put an entry into a list
	var ids []int64
	for _, r := range rows {
		var setup model.LiveSetup
		if err := json.Unmarshal([]byte(r.Setup), &setup); err != nil {
			return draftNeeds{}, fmt.Errorf("live: read draft: %w", err)
		}
		for _, id := range draftEntries(setup.Changes, lists) {
			if by[id] == nil {
				ids = append(ids, id)
			}
			by[id] = append(by[id], r.ID)
		}
	}
	for part := range slices.Chunk(ids, bulkMax) {
		entries, err := q.ListLiveDraftEntries(ctx, part)
		if err != nil {
			return draftNeeds{}, fmt.Errorf("live: entries of drafts: %w", err)
		}
		for _, e := range entries {
			if d.sources[e.SourceID] && !slices.Contains(by[e.ID], e.SourceID) {
				continue
			}
			address, err := s.keys.Decrypt(e.StreamUrlEnc)
			if err != nil {
				continue // unreadable until the next sync writes it again; its channel would be too
			}
			d.addresses[e.SourceID] = append(d.addresses[e.SourceID], address)
		}
	}
	return d, nil
}

// draftEntries are the entries the changes put into a list, each once; lists are the stored ones.
func draftEntries(c model.LiveListChanges, lists map[int64]bool) []int64 {
	var out []int64
	seen := map[int64]bool{}
	for _, l := range c.Lists {
		if l.GroupID != 0 && (!lists[l.GroupID] || slices.Contains(c.DeletedGroupIDs, l.GroupID)) {
			continue
		}
		removed := make(map[model.LiveEntryRef]bool, len(l.Remove))
		for _, r := range l.Remove {
			removed[r] = true
		}
		for _, r := range l.Add {
			if r.EntryID != 0 && !removed[r] && !seen[r.EntryID] {
				seen[r.EntryID] = true
				out = append(out, r.EntryID)
			}
		}
	}
	return out
}
