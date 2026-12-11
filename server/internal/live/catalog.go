package live

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// scarceSlots: a channel of a login with at most this many slots is «scarce»; the device waits
// for a pause in the key presses before it loads it (6.4 point 3).
const scarceSlots = 2

// channel is one channel of the catalog.
type channel struct {
	id       int64
	sourceID int64
	name     string // what viewers see: the own name, else the name from the source
	number   int
	group    string
	// enabled: switched on and listed by its source (a channel missing in the source is not
	// watchable, 9.3).
	enabled    bool
	keepWarm   bool
	unplayable string
	kind       string // the kind of its source
	address    string // the stream address (a secret)
	userAgent  string // the User-Agent the provider sees for it
	referrer   string // the http-referrer of its list entry, "" = none
	login      loginKey
}

// catalog is the snapshot of the channels the data path reads (K31-N-02); it is replaced as a
// whole, never changed.
type catalog struct {
	byID   map[int64]*channel
	list   []model.LiveChannel // the watchable channels, ordered by number, then id
	order  []*channel          // the same channels
	logins map[loginKey]*loginSpec
	// sourceLogin is the login of every source.
	sourceLogin map[int64]loginKey
}

// chanRT is the receiver of one channel: its HTTP receiver (created at the first reception), its
// scrubber and the final problem its last reception ended with, and when.
type chanRT struct {
	address, userAgent, referrer string
	src                          receiver // nil: no usable address (the opener seam of the tests, or a later kind)
	sc                           *scrubber
	problem                      problem
	problemAt                    time.Time
}

// refusedLocked reports whether a new reception of the channel is refused without a connection
// because of the final problem of its last one (K31-N-05).
func (rt *chanRT) refusedLocked(now time.Time) bool {
	switch rt.problem {
	case problemAuthRejected:
		return true
	case problemNotMPEGTS, problemEncrypted:
		return now.Sub(rt.problemAt) < finalRetryAfter
	}
	return false
}

func (rt *chanRT) close() {
	if rt.src != nil {
		rt.src.Close()
	}
}

// reload reads the sources and channels, replaces the catalog, configures the slots of the
// logins and brings the receivers in line: a channel with a new address or User-Agent gets a new
// receiver (the old one is closed and its reception ends, K31-S-12), a removed channel's receiver
// is closed.
func (s *Service) reload(ctx context.Context) error {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	q := liveq.New(s.db.Read)
	srows, err := q.ListLiveSourceLogins(ctx)
	if err != nil {
		return fmt.Errorf("live: list source logins: %w", err)
	}
	rows, err := q.ListLiveCatalog(ctx)
	if err != nil {
		return fmt.Errorf("live: list catalog: %w", err)
	}
	logins := make(map[int64]*sourceLogin, len(srows))
	sourceUA := map[int64]string{}
	for _, r := range srows {
		sl := &sourceLogin{id: r.ID, kind: r.Kind, slots: int(r.Slots.Int64), sharesID: r.SharesSlotsWith.Int64,
			lockMS: r.LockMs, maxConn: int(r.XtreamMaxConn.Int64)}
		if r.AddressEnc.Valid {
			if sl.address, err = s.keys.Decrypt(r.AddressEnc.String); err != nil {
				s.log.WarnContext(ctx, "live source address unreadable", "source_id", r.ID, "err", err)
			}
		}
		if r.XtreamUserEnc.Valid {
			if sl.xUser, err = s.keys.Decrypt(r.XtreamUserEnc.String); err != nil {
				s.log.WarnContext(ctx, "live source login unreadable", "source_id", r.ID, "err", err)
			}
		}
		logins[r.ID] = sl
		if r.UserAgent.Valid {
			sourceUA[r.ID] = r.UserAgent.String
		}
	}
	keys, specs := resolveLogins(logins)

	next := &catalog{byID: make(map[int64]*channel, len(rows)), logins: specs, sourceLogin: keys}
	for _, row := range rows {
		address, err := s.keys.Decrypt(row.StreamUrlEnc)
		if err != nil {
			s.log.WarnContext(ctx, "live channel address unreadable", "channel_id", row.ID, "err", err)
			continue
		}
		c := &channel{id: row.ID, sourceID: row.SourceID, name: row.Name, number: int(row.Number.Int64),
			group: row.GroupTitle.String, enabled: row.Enabled == 1 && !row.MissingSince.Valid, keepWarm: row.KeepWarm == 1,
			unplayable: row.Unplayable.String, kind: row.SourceKind, address: address, login: keys[row.SourceID],
			userAgent: s.o.userAgent}
		if row.OwnName.Valid {
			c.name = row.OwnName.String
		}
		if ua, ok := sourceUA[row.SourceID]; ok {
			c.userAgent = ua
		}
		if row.HttpUserAgent.Valid && row.HttpUserAgent.String != "" {
			c.userAgent = row.HttpUserAgent.String
		}
		c.referrer = row.HttpReferrer.String
		next.byID[c.id] = c
		if c.enabled {
			sp := specs[c.login]
			next.order = append(next.order, c)
			next.list = append(next.list, model.LiveChannel{ID: c.id, Name: c.name, Number: c.number, Group: c.group,
				Scarce: sp != nil && sp.capacity <= scarceSlots, Unplayable: c.unplayable})
		}
	}

	if s.reloadRead != nil {
		s.reloadRead()
	}
	s.apply(next, keys, specs)
	s.keepWarm()
	return nil
}

// apply replaces the catalog: the slots follow the logins, receivers whose address, User-Agent or
// Referer changed are closed and their receptions end.
func (s *Service) apply(next *catalog, keys map[int64]loginKey, specs map[loginKey]*loginSpec) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.slots.configure(specs)
	for id, rt := range s.chans {
		c := next.byID[id]
		if c == nil || c.address != rt.address || c.userAgent != rt.userAgent || c.referrer != rt.referrer {
			rt.close()
			delete(s.chans, id)
			if rc := s.recs[id]; rc != nil {
				rc.stop()
			}
		}
	}
	for id := range s.srcs {
		if _, ok := keys[id]; !ok {
			delete(s.srcs, id)
		}
	}
	s.cat.Store(next)
}

// receiverLocked returns the receiver of a channel, created at its first reception.
func (s *Service) receiverLocked(c *channel) *chanRT {
	if rt := s.chans[c.id]; rt != nil {
		return rt
	}
	rt := &chanRT{address: c.address, userAgent: c.userAgent, referrer: c.referrer, sc: newScrubber(c.address)}
	switch {
	case strings.HasPrefix(c.address, "udp://") || strings.HasPrefix(c.address, "rtp://"):
		j, err := multicastJoin(c.address)
		if err != nil {
			s.log.Warn("live channel address not usable", "channel_id", c.id, "err", rt.sc.text(err.Error()))
			break
		}
		rt.src = source.NewMulticast(func(ctx context.Context) (*os.File, error) { return s.join(ctx, j) })
	case strings.HasPrefix(c.address, "http://") || strings.HasPrefix(c.address, "https://"):
		opts := []source.Option{source.WithUserAgent(c.userAgent), source.WithReferrer(c.referrer)}
		if s.o.dialControl != nil {
			opts = append(opts, source.WithDialControl(s.o.dialControl))
		}
		src, err := source.NewHTTP(c.address, opts...)
		if err != nil {
			s.log.Warn("live channel address not usable", "channel_id", c.id, "err", rt.sc.text(err.Error()))
			break
		}
		rt.src = src
	}
	s.chans[c.id] = rt
	return rt
}

// sourceRTLocked returns the runtime state of a source.
func (s *Service) sourceRTLocked(id int64) *sourceRT {
	rt := s.srcs[id]
	if rt == nil {
		rt = &sourceRT{}
		s.srcs[id] = rt
	}
	return rt
}

// channelOf returns the channel of the current catalog, nil when unknown.
func (s *Service) channelOf(id int64) *channel { return s.cat.Load().byID[id] }

// storeLock stores the lock time a login learned in each of its sources (5.6).
func (s *Service) storeLock(key loginKey, lock time.Duration) {
	sp := s.cat.Load().logins[key]
	if sp == nil {
		return
	}
	if err := liveq.New(s.db.Write).SetLiveLoginLock(context.Background(), liveq.SetLiveLoginLockParams{
		LockMs: lock.Milliseconds(), Ids: sp.sources}); err != nil {
		s.log.Warn("live lock time not stored", "err", err)
	}
}
