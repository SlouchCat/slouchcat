package live

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/companion"
	"github.com/slouchcat/slouchcat/server/internal/live/grants"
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
	groups   []int64 // its shown groups in the order of the administration (package 10 D9, package 12 D5)
	// enabled: on for the viewers (effectiveOn): switched on, listed by its source (a channel missing
	// in the source is not watchable, 9.3) and not only in hidden groups (package 12, D3).
	enabled    bool
	keepWarm   bool
	unplayable string
	kind       string // the kind of its source
	address    string // the stream address (a secret)
	userAgent  string // the User-Agent the provider sees for it
	referrer   string // the http-referrer of its list entry, "" = none
	login      loginKey
	formats    []string // learned at its first reception (plan B.23), nil = unknown
	onlyHome   bool     // its source is «Nur im Heimnetz» (8.6)
	logo       string   // the version of its logo in the cache, "" = none (10.3, B.27)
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
	// sourceAddr and sourceKind are the address (a secret) and the kind of every source;
	// bySource its channels (for the targets its grants need, section 8.4).
	sourceAddr map[int64]string
	sourceKind map[int64]string
	bySource   map[int64][]*channel
	// grants are the granted targets of the sources that have any (the dial guard, K31-S-02).
	grants map[int64]*sourceGrants
	// groups are the shown channel groups in the order of the administration (package 10 D7,
	// package 12 D5), without ChannelIDs; members are their watchable channels in the order of each
	// group (package 12, D6 and D7).
	groups  []model.LiveGroup
	members map[int64][]*channel
}

// chanRT is the receiver of one channel: its HTTP receiver (created at the first reception), its
// scrubber and the final problem its last reception ended with, and when.
type chanRT struct {
	address, userAgent, referrer string
	grantKey                     string   // the grants of its source it was built with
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
	case problemNotMPEGTS, problemEncrypted, problemGrantMissing, problemAddressChanged:
		// A grant renews the receiver (and its problem) at once; a name may resolve back.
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
// is closed. It runs on a context without the caller's cancellation: every caller has just
// committed a change, and a request that ends after its commit (tab closed, connection lost) must
// not leave the catalog at the old state (D9).
func (s *Service) reload(ctx context.Context) error {
	s.list.touch() // the write before it may change the channel list of a source (sourceListCache)
	return s.reloadCatalog(ctx)
}

// reloadCatalog is reload without touching the channel list in memory, for writes the list does not
// show (the logo states of the logo job).
func (s *Service) reloadCatalog(ctx context.Context) error {
	ctx = context.WithoutCancel(ctx)
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	// One read transaction, so channels, grants, groups and memberships come from one state: a
	// commit between the reads cannot mix old hidden flags with new memberships.
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("live: begin read: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := liveq.New(tx)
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
	if s.reloadBetween != nil {
		s.reloadBetween()
	}
	_, sets, err := loadGrants(ctx, q)
	if err != nil {
		return err
	}
	grows, err := q.ListLiveGroups(ctx)
	if err != nil {
		return fmt.Errorf("live: list groups: %w", err)
	}
	members, err := q.ListLiveGroupMembers(ctx, 0)
	if err != nil {
		return fmt.Errorf("live: list group members: %w", err)
	}
	_ = tx.Rollback() // every read is done
	// By group in the order of the administration (the order of the query), so the groups of a
	// channel follow it too.
	groupsOf := map[int64][]int64{}
	for _, m := range members {
		groupsOf[m.ChannelID] = append(groupsOf[m.ChannelID], m.GroupID)
	}

	next := &catalog{byID: make(map[int64]*channel, len(rows)), logins: specs, sourceLogin: keys,
		sourceAddr: make(map[int64]string, len(logins)), sourceKind: make(map[int64]string, len(logins)),
		bySource: map[int64][]*channel{}, grants: sets, groups: make([]model.LiveGroup, 0, len(grows)),
		members: map[int64][]*channel{}}
	hidden := map[int64]bool{}
	for _, g := range grows {
		if g.Hidden == 1 {
			hidden[g.ID] = true
			continue
		}
		next.groups = append(next.groups, model.LiveGroup{ID: g.ID, Name: g.Name})
	}
	// The provider logins with watchable channels of both kinds, multicast and not (a mixed list).
	hasMulticast, hasProvider := map[loginKey]bool{}, map[loginKey]bool{}
	for id, sl := range logins {
		next.sourceAddr[id], next.sourceKind[id] = sl.address, sl.kind
	}
	for _, row := range rows {
		address, err := s.keys.Decrypt(row.StreamUrlEnc)
		if err != nil {
			s.log.WarnContext(ctx, "live channel address unreadable", "channel_id", row.ID, "err", err)
			continue
		}
		c := &channel{id: row.ID, sourceID: row.SourceID, name: row.Name, number: int(row.Number.Int64),
			groups: shownOf(groupsOf[row.ID], hidden), keepWarm: row.KeepWarm == 1,
			enabled:    effectiveOn(row.Enabled == 1, row.MissingSince.Valid, groupsOf[row.ID], hidden),
			unplayable: row.Unplayable.String, kind: row.SourceKind, address: address, login: keys[row.SourceID],
			userAgent: s.o.userAgent, onlyHome: row.OnlyHome == 1}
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
		if isMulticastAddress(c.address) {
			if c.enabled {
				hasMulticast[c.login] = true
			}
			c.login = multicastLogin(specs, c.login)
		} else if c.enabled {
			hasProvider[c.login] = true
		}
		if row.LogoState == logoOK && row.LogoHash.Valid {
			c.logo = row.LogoHash.String // the logo in the cache (10.3, B.27)
		}
		if row.Formats.Valid {
			_ = json.Unmarshal([]byte(row.Formats.String), &c.formats) // the column holds a JSON array (CHECK)
		}
		next.byID[c.id] = c
		next.bySource[c.sourceID] = append(next.bySource[c.sourceID], c)
		if c.enabled {
			sp := specs[c.login]
			next.order = append(next.order, c)
			lc := model.LiveChannel{ID: c.id, Name: c.name, Number: c.number, GroupIDs: groupIDs(c.groups),
				Scarce: sp != nil && sp.capacity <= scarceSlots, Unplayable: c.unplayable, LogoVersion: c.logo}
			next.list = append(next.list, lc)
		}
	}

	for _, m := range members {
		if c := next.byID[m.ChannelID]; c != nil && c.enabled && !hidden[m.GroupID] {
			next.members[m.GroupID] = append(next.members[m.GroupID], c)
		}
	}

	mixed := map[loginKey]bool{}
	for k := range hasMulticast {
		if hasProvider[k] {
			mixed[k] = true
		}
	}
	poolMulticastLogins(specs, mixed)

	if s.reloadRead != nil {
		s.reloadRead()
	}
	s.apply(next, keys, specs)
	// A channel that is no longer on ends at once (package 12, D9): apply closed its receiver, its
	// receptions and conversions; here its fetches and pauses end, without waiting for the recheck.
	s.endWhere(func(w *watcher) bool {
		c := next.byID[w.channelID]
		return c == nil || !c.enabled
	})
	s.keepWarm()
	return nil
}

// shownOf returns the groups that are not hidden, in their order; nil without any.
func shownOf(groups []int64, hidden map[int64]bool) []int64 {
	var out []int64
	for _, g := range groups {
		if !hidden[g] {
			out = append(out, g)
		}
	}
	return out
}

// groupIDs returns the groups of a channel for a viewer's list: never nil (the contract wants an
// array), never shared with the catalog.
func groupIDs(ids []int64) []int64 { return append([]int64{}, ids...) }

// apply replaces the catalog: the slots follow the logins, receivers of channels that are gone or
// went off (package 12, D9) or whose address, User-Agent, Referer or grants changed are closed and their
// receptions and conversions end; closing a receiver closes the idle
// connections of its transport, so a revoked grant leaves no connection to reuse (K31-S-12).
func (s *Service) apply(next *catalog, keys map[int64]loginKey, specs map[loginKey]*loginSpec) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.slots.configure(specs)
	prev := s.cat.Load()
	turnedOff := func(c *channel) bool { // a check of a channel that was off already runs on (B.28)
		if c.enabled || prev == nil {
			return false
		}
		was := prev.byID[c.id]
		return was != nil && was.enabled
	}
	for id, rt := range s.chans {
		c := next.byID[id]
		if c == nil || turnedOff(c) || c.address != rt.address || c.userAgent != rt.userAgent || c.referrer != rt.referrer ||
			next.grantsOf(c.sourceID).key != rt.grantKey {
			rt.close()
			delete(s.chans, id)
			if rc := s.recs[id]; rc != nil {
				rc.stop()
			}
			s.stopConversionLocked(id)
		}
	}
	for id := range s.srcs {
		if _, ok := keys[id]; !ok {
			delete(s.srcs, id)
		}
	}
	for id := range s.learned {
		// Gone, or switched to another quality (formats cleared, another address): learned anew.
		c := next.byID[id]
		if c == nil || (len(c.formats) == 0 && prev != nil && prev.byID[id] != nil && prev.byID[id].address != c.address) {
			delete(s.learned, id)
		}
	}
	s.cat.Store(next)
}

// receiverLocked returns the receiver of a channel, created at its first reception.
func (s *Service) receiverLocked(c *channel) *chanRT {
	if rt := s.chans[c.id]; rt != nil {
		return rt
	}
	g := s.cat.Load().grantsOf(c.sourceID)
	rt := &chanRT{address: c.address, userAgent: c.userAgent, referrer: c.referrer, grantKey: g.key, sc: newScrubber(c.address)}
	switch {
	case isMulticastAddress(c.address):
		t, err := multicastTarget(c.address)
		if err != nil {
			s.log.Warn("live channel address not usable", "channel_id", c.id, "err", rt.sc.text(err.Error()))
			break
		}
		// A group is joined only with its grant, on the interface the grant names (8.4).
		iface, ok := g.set.MulticastInterface(t)
		if !ok {
			rt.src = refusedReceiver{err: grants.ErrGrantMissing}
			break
		}
		j := companion.Join{Group: t.IP, Source: t.SourceIP, Port: t.Port, Interface: iface}
		if s.testMulticast != nil {
			rt.src = s.testMulticast(j)
			break
		}
		rt.src = source.NewMulticast(func(ctx context.Context) (*os.File, error) { return s.join(ctx, j) })
	case strings.HasPrefix(c.address, "http://") || strings.HasPrefix(c.address, "https://"):
		opts := []source.Option{source.WithUserAgent(c.userAgent), source.WithReferrer(c.referrer),
			source.WithGrants(g.set, s.homePrefixes)}
		opts = append(opts, s.testDial()...)
		src, err := source.NewHTTP(c.address, opts...)
		if err != nil {
			s.log.Warn("live channel address not usable", "channel_id", c.id, "err", rt.sc.text(err.Error()))
			break
		}
		if isHLSAddress(c.address) {
			// An HLS source (5.3): the server reads the playlist and its segments over the same
			// guarded transport; fMP4 segments go through the repack of package transcode.
			h, err := source.NewHLS(c.address, src.Client(), s.o.repack, source.WithHLSUserAgent(c.userAgent))
			if err != nil {
				src.Close()
				s.log.Warn("live channel address not usable", "channel_id", c.id, "err", rt.sc.text(err.Error()))
				break
			}
			rt.src = hlsReceiver{HLS: h, http: src}
			break
		}
		// Any other address may still answer with an HLS playlist (20.2): its first answer decides,
		// and the receiver keeps the decision for its life.
		d, err := source.NewDetecting(src, s.o.repack, source.WithHLSUserAgent(c.userAgent))
		if err != nil {
			src.Close()
			s.log.Warn("live channel address not usable", "channel_id", c.id, "err", rt.sc.text(err.Error()))
			break
		}
		rt.src = d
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

// slotsLogin returns the login whose slots the administration shows for a source: the one its
// watchable channels are bounded by when that is a single one (the multicast login of a list of
// multicast groups, the provider login of a mixed list whose number of slots bounds both), else
// the login of the source.
func (c *catalog) slotsLogin(sourceID int64) loginKey {
	var k loginKey
	for _, ch := range c.bySource[sourceID] {
		if !ch.enabled {
			continue
		}
		b := c.boundOf(ch.login)
		if k != "" && b != k {
			return c.sourceLogin[sourceID]
		}
		k = b
	}
	if k == "" {
		return c.sourceLogin[sourceID]
	}
	return k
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

// hlsReceiver is the receiver of an HLS source: the playlist reader over the transport of the
// source's HTTP receiver, whose idle connections it closes.
type hlsReceiver struct {
	*source.HLS
	http *source.HTTP
}

func (h hlsReceiver) CloseIdle() { h.http.CloseIdle() }

func (h hlsReceiver) Close() {
	h.HLS.Close()
	h.http.Close()
}
