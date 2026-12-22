package live

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/slouchcat/slouchcat/server/internal/live/m3u"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Bringing entries of the channel list into television (concept 34, ADR 0063).

// offerEntry is one entry of a source's channel list that becomes a channel: its stored entry, its
// stable key, the sealed values of the source (channelParams) and what makes it unplayable here.
type offerEntry struct {
	EntryID    int64
	Key        string
	Channel    liveq.InsertLiveListChannelParams
	Unplayable sql.NullString
}

// offerNumbers hands out the numbers of new channels within one write transaction: the one behind the
// last channel; past m3u.MaxNumber the lowest free number from 1, so one channel at 99999 does not
// stop every later save.
type offerNumbers struct {
	taken     map[int]bool
	next, low int
}

// newOfferNumbers reads the numbers in use.
func newOfferNumbers(ctx context.Context, q *liveq.Queries) (*offerNumbers, error) {
	numbers, err := q.ListLiveChannelNumbers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list numbers: %w", err)
	}
	n := &offerNumbers{taken: make(map[int]bool, len(numbers)), next: 1, low: 1}
	for _, v := range numbers {
		n.taken[int(v.Int64)] = true
		n.next = max(n.next, int(v.Int64)+1)
	}
	return n, nil
}

// take returns the number of the next new channel; *model.ValidationError (file too_large) when none
// is left.
func (n *offerNumbers) take() (int, error) {
	number := n.next
	if number > m3u.MaxNumber {
		for n.low <= m3u.MaxNumber && n.taken[n.low] {
			n.low++
		}
		if number = n.low; number > m3u.MaxNumber {
			return 0, (&model.ValidationError{}).Add("file", "too_large")
		}
	} else {
		n.next++
	}
	n.taken[number] = true
	return number, nil
}

// offerEntries makes channels out of entries of one source inside the write transaction of q and
// returns their ids in the order of entries. Every channel gets its entry_id, the values of the
// source, a number from numbers, switched on (an entry with DRM comes in off) and the time now. It
// gets no list, own name, mapping or keeping warm here.
//
// The one caller is saving the channel lists (offerFresh); a sync offers nothing (concept 34, W-2). Do
// not write a second copy. After the commit the caller queues the logo job (queueLogos) and reloads the
// catalog (reloadAdopting): neither may run inside the transaction.
func (s *Service) offerEntries(ctx context.Context, q *liveq.Queries, sourceID int64, entries []offerEntry, numbers *offerNumbers,
	now int64) ([]int64, error) {
	ids := make([]int64, 0, len(entries))
	for _, e := range entries {
		number, err := numbers.take()
		if err != nil {
			return nil, err
		}
		p := e.Channel
		p.SourceID, p.SourceKey, p.Number, p.Now, p.Unplayable = sourceID, e.Key, sql.NullInt64{Int64: int64(number), Valid: true}, now, e.Unplayable
		p.EntryID = sql.NullInt64{Int64: e.EntryID, Valid: true}
		p.Enabled = boolInt(e.Unplayable.String != model.LiveUnplayableDRM)
		id, err := q.InsertLiveListChannel(ctx, p)
		if err != nil {
			return nil, fmt.Errorf("insert channel: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, nil
}
