package live

import (
	"context"
	"fmt"

	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// channel is one channel of the catalog.
type channel struct {
	id       int64
	sourceID int64
	name     string
	enabled  bool
}

// catalog is the snapshot of the channels the data path reads (K31-N-02); it is replaced as a
// whole, never changed.
type catalog struct {
	byID map[int64]*channel
	list []model.LiveChannel // the enabled channels, ordered by number, then id
}

// reload reads the channels and their sources, replaces the catalog and brings the receivers in
// line: a source with a new address gets a new receiver (the old one is closed and its reception
// ends, K31-S-12), a removed source is closed.
func (s *Service) reload(ctx context.Context) error {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	rows, err := liveq.New(s.db.Read).ListLiveCatalog(ctx)
	if err != nil {
		return fmt.Errorf("live: list catalog: %w", err)
	}
	next := &catalog{byID: make(map[int64]*channel, len(rows))}
	addresses := map[int64]string{}
	for _, row := range rows {
		address, err := s.keys.Decrypt(row.StreamUrlEnc)
		if err != nil {
			s.log.WarnContext(ctx, "live channel address unreadable", "channel_id", row.ID, "err", err)
			continue
		}
		addresses[row.SourceID] = address
		c := &channel{id: row.ID, sourceID: row.SourceID, name: row.Name, enabled: row.Enabled == 1}
		next.byID[c.id] = c
		if c.enabled {
			next.list = append(next.list, model.LiveChannel{ID: c.id, Name: c.name, Number: int(row.Number.Int64)})
		}
	}

	if s.reloadRead != nil {
		s.reloadRead()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, rt := range s.srcs {
		if addresses[id] != rt.address {
			s.closeSourceLocked(rt)
			delete(s.srcs, id)
		}
	}
	for id, address := range addresses {
		if _, ok := s.srcs[id]; ok {
			continue
		}
		opts := []source.Option{source.WithUserAgent(s.o.userAgent)}
		if s.o.dialControl != nil {
			opts = append(opts, source.WithDialControl(s.o.dialControl))
		}
		src, err := source.NewHTTP(address, opts...)
		if err != nil {
			s.log.WarnContext(ctx, "live source address not usable", "source_id", id, "err", err)
			continue
		}
		s.srcs[id] = &sourceRT{id: id, address: address, src: src, sc: newScrubber(address)}
	}
	s.cat.Store(next)
	return nil
}

// closeSourceLocked closes the receiver of a source and stops the receptions of its channels.
func (s *Service) closeSourceLocked(rt *sourceRT) {
	rt.src.Close()
	for chID, rc := range s.recs {
		if c := s.channelOf(chID); c == nil || c.sourceID == rt.id {
			rc.stop()
		}
	}
}

// channelOf returns the channel of the current catalog, nil when unknown.
func (s *Service) channelOf(id int64) *channel { return s.cat.Load().byID[id] }
