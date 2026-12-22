package live

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/slouchcat/slouchcat/server/internal/live/m3u"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Bringing entries of the channel list into the offer (concept 31 package 14, plan 20.3.4 and 20.3.5,
// ADR 0061): one way for every caller, so a channel that comes in is the same whoever brings it.

// offerEntry is one entry of a source's channel list that becomes a channel: its stored entry, its
// stable key, the number the list gives it (0 = none), the sealed values of the source (channelParams)
// and what makes it unplayable here.
type offerEntry struct {
	EntryID    int64
	Key        string
	ListNumber int
	Channel    liveq.InsertLiveListChannelParams
	Unplayable sql.NullString
}

// offerTarget is the viewers' group new channels go to: an existing group (GroupID), a group by name
// (NewName: the group of that name without regard to case, else a new one at the end with the source
// as its origin; beyond groupsMax none), or neither (no group, only in «Alle»).
type offerTarget struct {
	GroupID int64
	NewName string
}

// offerNumbers hands out the numbers of new channels within one write transaction. With from = 0 it
// follows 9.3: the number of the list when it is free, else the one behind the last channel (and
// behind every number the list names); past m3u.MaxNumber the lowest free number from 1, so one
// channel at 99999 does not stop every later sync. With from = n («Nummern ab» of «Übernehmen») it
// counts up from n, skips numbers in use and refuses past m3u.MaxNumber.
type offerNumbers struct {
	taken     map[int]bool
	next, low int
	from      bool
}

// newOfferNumbers reads the numbers in use. listNumbers are the numbers the list names (sync: every
// entry of the list); they only move «behind the last» further back and do not matter with from > 0.
func newOfferNumbers(ctx context.Context, q *liveq.Queries, from int, listNumbers []int) (*offerNumbers, error) {
	numbers, err := q.ListLiveChannelNumbers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list numbers: %w", err)
	}
	n := &offerNumbers{taken: make(map[int]bool, len(numbers)), next: 1, low: 1, from: from > 0}
	for _, v := range numbers {
		n.taken[int(v.Int64)] = true
		n.next = max(n.next, int(v.Int64)+1)
	}
	if n.from {
		n.next = from
		return n, nil
	}
	for _, v := range listNumbers {
		n.next = max(n.next, v+1)
	}
	return n, nil
}

// take returns the number of the next new channel; *model.ValidationError (file too_large) when none
// is left.
func (n *offerNumbers) take(listNumber int) (int, error) {
	number := listNumber
	if n.from || number == 0 || n.taken[number] {
		for n.next <= m3u.MaxNumber && n.taken[n.next] {
			n.next++
		}
		for !n.from && n.next > m3u.MaxNumber && n.low <= m3u.MaxNumber && n.taken[n.low] {
			n.low++
		}
		number = n.next
		if !n.from && n.next > m3u.MaxNumber {
			number = n.low
		}
	}
	if number > m3u.MaxNumber {
		return 0, (&model.ValidationError{}).Add("file", "too_large")
	}
	n.taken[number] = true
	return number, nil
}

// offerEntries makes channels out of entries of one source inside the write transaction of q and
// returns their ids in the order of entries. Every channel gets its entry_id, the values of the
// source, a number from numbers, switched on when enabled (an entry with DRM always comes in off) and
// the time now; then all of them go to the end of the target group, by number. A channel keeps no
// own name, mapping or keeping warm here.
//
// Callers: saving the channel lists (offerFresh), «Übernehmen» for marked entries (offerDraft) and the
// first sync of a source created with everything (syncLocked with syncCreateAll); a later sync offers
// nothing (concept 34, W-2). Do not write a second copy. After the commit the caller queues the logo job
// (queueLogos) and reloads the catalog (reloadAdopting): neither may run inside the transaction.
func (s *Service) offerEntries(ctx context.Context, q *liveq.Queries, sourceID int64, entries []offerEntry, numbers *offerNumbers,
	enabled bool, target offerTarget, now int64) ([]int64, error) {
	ids := make([]int64, 0, len(entries))
	for _, e := range entries {
		number, err := numbers.take(e.ListNumber)
		if err != nil {
			return nil, err
		}
		p := e.Channel
		p.SourceID, p.SourceKey, p.Number, p.Now, p.Unplayable = sourceID, e.Key, sql.NullInt64{Int64: int64(number), Valid: true}, now, e.Unplayable
		p.EntryID = sql.NullInt64{Int64: e.EntryID, Valid: true}
		drm := e.Unplayable.Valid && e.Unplayable.String == model.LiveUnplayableDRM
		p.Enabled = boolInt(enabled && !drm)
		id, err := q.InsertLiveListChannel(ctx, p)
		if err != nil {
			return nil, fmt.Errorf("insert channel: %w", err)
		}
		ids = append(ids, id)
	}
	group, err := offerGroup(ctx, q, sourceID, target, now)
	if err != nil || group == 0 || len(ids) == 0 {
		return ids, err
	}
	for part := range slices.Chunk(ids, bulkMax) { // within the bound of SQL variables
		if _, err := q.AddLiveChannelsToGroup(ctx, liveq.AddLiveChannelsToGroupParams{GroupID: group, ChannelIds: part}); err != nil {
			return nil, fmt.Errorf("group of channel: %w", err)
		}
	}
	return ids, nil
}

// offerGroup resolves a target to a group id, 0 for none.
func offerGroup(ctx context.Context, q *liveq.Queries, sourceID int64, target offerTarget, now int64) (int64, error) {
	switch {
	case target.GroupID != 0:
		return target.GroupID, nil
	case target.NewName == "":
		return 0, nil
	}
	if id, err := q.LiveGroupWithName(ctx, target.NewName); err != nil || id != 0 {
		if err != nil {
			return 0, fmt.Errorf("group name: %w", err)
		}
		return id, nil
	}
	rows, err := q.ListLiveGroups(ctx)
	if err != nil {
		return 0, fmt.Errorf("list groups: %w", err)
	}
	if len(rows) >= groupsMax {
		return 0, nil
	}
	row, err := q.InsertLiveGroup(ctx, liveq.InsertLiveGroupParams{Name: target.NewName,
		OriginSourceID: sql.NullInt64{Int64: sourceID, Valid: true}, Now: now})
	if err != nil {
		return 0, fmt.Errorf("insert group: %w", err)
	}
	return row.ID, nil
}
