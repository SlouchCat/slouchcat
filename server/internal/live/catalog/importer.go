package catalog

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The import (07 7.1 to 7.3, LTV-018): the list is read and compared in memory against the
// entries of the source, then applied in exactly one write transaction (RD-03). A failed fetch or
// parse changes nothing (LTV-018.20). The import never connects to a stream (SM-06).

const (
	maxImportItems = 5000 // 07 7.3 step 6
	// A list that loses more than a third of the present entries is not applied in stage 1a
	// (AK-L-021 «keine Massenentfernung»; 1b holds it back with «trotzdem übernehmen»).
	incompleteMinMissing = 3
)

// Kinds of import items and keys of the counters (live_source_imports.counters).
const (
	itemNew       = "new"
	itemChanged   = "changed"
	itemMissing   = "missing"
	itemDuplicate = "duplicate"
	itemFaulty    = "faulty"

	changeName     = "name_changed"
	changeURL      = "url_changed"
	changeLogo     = "logo_changed"
	changeGroup    = "group_changed"
	changeNumber   = "number_changed"
	changeIdentity = "identity_conflict"
)

// prepared is an entry with its keys of recognition.
type prepared struct {
	e       Entry
	site    string
	scheme  string
	fp      string
	nameKey string
	local   bool
}

// prepare reads the keys of an entry; tg are the fixed targets of the source: an entry in the
// home network outside them is local_not_allowed (12 4.5), decided on the address of the entry
// alone, without a connection (SM-06).
func (s *Service) prepare(e Entry, acct *xtreamAccount, tg []netguard.Target) prepared {
	p := prepared{e: e, nameKey: nameKey(e.Name, e.Group), scheme: "http"}
	var u *url.URL
	if e.XtreamID != 0 && acct != nil {
		u = acct.fingerprintURL(e.XtreamID)
	} else if e.URL != "" {
		u, _ = url.Parse(e.URL)
	}
	if u == nil {
		return p
	}
	p.scheme = strings.ToLower(u.Scheme)
	if udpScheme(p.scheme) {
		ue, ok := parseUDP(u)
		p.site = ue.site(p.scheme)
		p.fp = fingerprint(s.fpKey, ue.normalized(p.scheme))
		p.local = !ok || !ue.addr().IsValid() || !inTargets(tg, netguard.ProtoUDP, netip.AddrPortFrom(ue.addr(), ue.port))
		return p
	}
	p.site = site(u)
	p.fp = fingerprint(s.fpKey, normalizeForFingerprint(u))
	p.local = e.XtreamID == 0 && s.blockedAt(tg, p.scheme, u.Hostname(), urlPort(u))
	return p
}

// existing is a stored source entry with its values decrypted for the comparison.
type existing struct {
	row                 liveq.ListLiveSourceStreamsForImportRow
	url, ua, ref, logo  string
	claimed, conflicted bool
}

type itemDetail struct {
	Changes   []string `json:"changes,omitempty"`
	Kept      []string `json:"kept,omitempty"`
	Favorites int      `json:"favorites,omitempty"`
	Reason    string   `json:"reason,omitempty"`
}

type planItem struct {
	kind      string
	channelID int64
	streamID  int64
	newIndex  int // index into plan.newChannels for a new channel, else -1
	name      string
	line      int
	detail    itemDetail
	excluded  bool
}

type createOp struct {
	p         prepared
	channelID int64 // an existing channel (a further entry of it)
	newIndex  int   // the planned new channel, else -1
	item      int   // index of its item
}

type updateOp struct {
	id, channelID int64
	p             prepared
	nameChanged   bool
	logoChanged   bool
	release       bool // the Xtream id moves: let it go first
}

type newChannel struct {
	name   string
	number int
	logo   bool
}

type counters struct {
	New          int `json:"new"`
	Changed      int `json:"changed"`
	Missing      int `json:"missing"`
	Duplicates   int `json:"duplicates"`
	Faulty       int `json:"faulty"`
	Unchanged    int `json:"unchanged"`
	BlockedLocal int `json:"blocked_local"`
	DRM          int `json:"drm"`
	VODSkipped   int `json:"vod_skipped"`
	// GroupsSkipped are the new group names beyond maxNewGroups (stage 1b, S2).
	GroupsSkipped int `json:"groups_skipped,omitempty"`
}

// plan is the result of the comparison: what the write transaction does.
type plan struct {
	newChannels []newChannel
	creates     []createOp
	updates     []updateOp
	reappear    []int64
	missing     []int64
	items       []planItem
	counts      counters
	local       map[string]int // the blocked entries per site, each once (LiveSourceTest.LocalNotAllowed); in memory only
	seen        int
	present     int // present entries before the run
	hostMis     bool
	// stage1 counts the entries recognised in stage 1 (Xtream id or tvg-id) and stage1Renamed
	// those of them whose name in the list changed: the guard of 07 7.3 step 3 (b) holds a run
	// when more than 10 % of the stage 1 hits are renamed at once (RD-02).
	stage1, stage1Renamed int
	// epgOffer is the site of the XMLTV address the list names (url-tvg, stage 2, Z-6); "" none.
	epgOffer string
}

// readState reads the entries of the source, the locks and favourites of its channels.
func (s *Service) readState(ctx context.Context, sourceID int64) ([]*existing, map[int64]map[string]bool, map[int64]int, error) {
	if sourceID == 0 {
		return nil, map[int64]map[string]bool{}, map[int64]int{}, nil
	}
	rows, err := s.read.ListLiveSourceStreamsForImport(ctx, sourceID)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("read live source entries: %w", err)
	}
	ex := make([]*existing, len(rows))
	for i, r := range rows {
		x := &existing{row: r}
		x.url, _ = s.open(r.UrlEnc, tableStreams, "url_enc", r.ID)
		x.ua, _ = s.open(r.ListUserAgentEnc, tableStreams, "list_user_agent_enc", r.ID)
		x.ref, _ = s.open(r.ListRefererEnc, tableStreams, "list_referer_enc", r.ID)
		x.logo, _ = s.open(r.LogoUrlEnc, tableStreams, "logo_url_enc", r.ID)
		ex[i] = x
	}
	lockRows, err := s.read.ListLiveSourceChannelLocks(ctx, sourceID)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("read live channel locks: %w", err)
	}
	locks := map[int64]map[string]bool{}
	for _, l := range lockRows {
		if locks[l.ChannelID] == nil {
			locks[l.ChannelID] = map[string]bool{}
		}
		locks[l.ChannelID][l.Field] = true
	}
	favRows, err := s.read.LiveSourceChannelFavorites(ctx, sourceID)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("read live favourites: %w", err)
	}
	favs := map[int64]int{}
	for _, f := range favRows {
		favs[f.ChannelID] = int(f.Favorites)
	}
	return ex, locks, favs, nil
}

// compare builds the plan (07 7.1): stage 1 the Xtream stream id or a tvg-id that is unique in
// the list and in the source, only with a second matching feature (RD-02); stage 2 the
// fingerprint of the address (M3U); stage 3 the name with group when unique; otherwise new.
func (s *Service) compare(list *List, acct *xtreamAccount, tg []netguard.Target, ex []*existing, locks map[int64]map[string]bool, favs map[int64]int) *plan {
	pl := &plan{epgOffer: offerSite(list.EPGAddress), local: map[string]int{}}
	byX := map[int64]*existing{}
	byTvg := map[string][]*existing{}
	byFP := map[string][]*existing{}
	byName := map[string][]*existing{}
	for _, x := range ex {
		if x.row.MissingSince.Valid {
			// a missing entry may come back through every stage
		} else {
			pl.present++
		}
		if x.row.XtreamStreamID.Valid {
			byX[x.row.XtreamStreamID.Int64] = x
		}
		if x.row.TvgID.Valid {
			byTvg[x.row.TvgID.String] = append(byTvg[x.row.TvgID.String], x)
		}
		if x.row.UrlFp.Valid {
			byFP[x.row.UrlFp.String] = append(byFP[x.row.UrlFp.String], x)
		}
		byName[x.row.NameKey] = append(byName[x.row.NameKey], x)
	}
	preps := make([]prepared, len(list.Entries))
	tvgNew := map[string]int{}
	nameNew := map[string]int{}
	for i, e := range list.Entries {
		preps[i] = s.prepare(e, acct, tg)
		if e.TvgID != "" {
			tvgNew[e.TvgID]++
		}
		nameNew[preps[i].nameKey]++
	}
	pl.seen = len(list.Entries)
	seenX := map[int64]bool{}
	seenFP := map[string]bool{}
	type ref struct {
		channelID int64
		newIndex  int
	}
	tvgChannel := map[string]ref{} // the channel of the first entry with a tvg-id in this list
	addItem := func(it planItem) int {
		pl.items = append(pl.items, it)
		return len(pl.items) - 1
	}
	unclaimedOne := func(xs []*existing) *existing {
		var hit *existing
		for _, x := range xs {
			if x.claimed {
				continue
			}
			if hit != nil {
				return nil
			}
			hit = x
		}
		return hit
	}
	for _, p := range preps {
		e := p.e
		if p.local {
			pl.counts.BlockedLocal++
		}
		// Doubles within the list: one source entry (07 7.1).
		if e.XtreamID != 0 {
			if seenX[e.XtreamID] {
				pl.counts.Duplicates++
				addItem(planItem{kind: itemDuplicate, name: e.Name, line: e.Line, newIndex: -1})
				continue
			}
			seenX[e.XtreamID] = true
		} else if p.fp != "" {
			if seenFP[p.fp] {
				pl.counts.Duplicates++
				addItem(planItem{kind: itemDuplicate, name: e.Name, line: e.Line, newIndex: -1})
				continue
			}
			seenFP[p.fp] = true
		}
		if p.local && p.site != "" {
			pl.local[p.site]++
		}
		var match, conflict *existing
		// Stage 1 with the counter-check of RD-02.
		var cand *existing
		if e.XtreamID != 0 {
			cand = byX[e.XtreamID]
		} else if e.TvgID != "" && tvgNew[e.TvgID] == 1 && len(byTvg[e.TvgID]) == 1 {
			cand = byTvg[e.TvgID][0]
		}
		if cand != nil && !cand.claimed {
			second := cand.row.NameKey == p.nameKey
			if e.XtreamID != 0 {
				second = second || (e.TvgID != "" && cand.row.TvgID.String == e.TvgID)
			} else {
				second = second || (p.fp != "" && cand.row.UrlFp.String == p.fp)
			}
			if second {
				match = cand
			} else {
				conflict = cand
			}
		}
		// Stage 2: the address without credentials (not for Xtream, whose address is the id).
		if match == nil && e.XtreamID == 0 && p.fp != "" {
			if x := unclaimedOne(byFP[p.fp]); x != nil && x != conflict {
				match = x
			}
		}
		// Stage 3: name and group, when unique on both sides.
		if match == nil && nameNew[p.nameKey] == 1 {
			if x := unclaimedOne(byName[p.nameKey]); x != nil && x != conflict && len(byName[p.nameKey]) == 1 {
				match = x
			}
		}
		switch {
		case match != nil:
			match.claimed = true
			if match == cand {
				pl.stage1++
				if match.row.NameInSource != e.Name {
					pl.stage1Renamed++
				}
			}
			s.compareMatched(pl, match, p, locks)
			if e.TvgID != "" {
				if _, ok := tvgChannel[e.TvgID]; !ok {
					tvgChannel[e.TvgID] = ref{channelID: match.row.ChannelID, newIndex: -1}
				}
			}
		case conflict != nil:
			// Nothing moves silently (AK-L-323): the entry is not applied, the stored one keeps
			// its channel and is not marked missing.
			conflict.claimed, conflict.conflicted = true, true
			pl.counts.Changed++
			addItem(planItem{kind: itemChanged, channelID: conflict.row.ChannelID, streamID: conflict.row.ID, newIndex: -1,
				name: e.Name, line: e.Line, detail: itemDetail{Changes: []string{changeIdentity}}})
		default:
			pl.counts.New++
			op := createOp{p: p, newIndex: -1}
			if r, ok := tvgChannel[e.TvgID]; ok && e.TvgID != "" {
				// a further address of the same channel in this list (07 7.1, LTV-018.19)
				op.channelID, op.newIndex = r.channelID, r.newIndex
			} else {
				pl.newChannels = append(pl.newChannels, newChannel{name: truncateRunes(e.Name, maxChannelName), number: e.Number, logo: e.Logo != ""})
				op.newIndex = len(pl.newChannels) - 1
				if e.TvgID != "" {
					tvgChannel[e.TvgID] = ref{newIndex: op.newIndex}
				}
			}
			op.item = addItem(planItem{kind: itemNew, channelID: op.channelID, newIndex: op.newIndex, name: e.Name, line: e.Line})
			pl.creates = append(pl.creates, op)
		}
	}
	for _, f := range list.Faulty {
		pl.counts.Faulty++
		addItem(planItem{kind: itemFaulty, name: f.Name, line: f.Line, newIndex: -1, detail: itemDetail{Reason: f.Reason}})
	}
	for _, x := range ex {
		if x.claimed || x.row.MissingSince.Valid {
			continue
		}
		pl.counts.Missing++
		pl.missing = append(pl.missing, x.row.ID)
		addItem(planItem{kind: itemMissing, channelID: x.row.ChannelID, streamID: x.row.ID, newIndex: -1,
			name: x.row.NameInSource, detail: itemDetail{Favorites: favs[x.row.ChannelID]}})
	}
	pl.counts.VODSkipped = list.VODSkipped
	return pl
}

// compareMatched records the differences of a recognised entry.
func (s *Service) compareMatched(pl *plan, x *existing, p prepared, locks map[int64]map[string]bool) {
	e, r := p.e, x.row
	var changes, kept []string
	lock := locks[r.ChannelID]
	if r.NameInSource != e.Name {
		changes = append(changes, changeName)
		if lock["name"] {
			kept = append(kept, "own_name")
		}
	}
	if x.url != e.URL || r.XtreamStreamID.Int64 != e.XtreamID {
		changes = append(changes, changeURL)
	}
	if x.logo != e.Logo {
		changes = append(changes, changeLogo)
		if lock["logo"] {
			kept = append(kept, "own_logo")
		}
	}
	if r.GroupInSource.String != e.Group {
		changes = append(changes, changeGroup)
	}
	if r.NumberInSource.Int64 != int64(e.Number) {
		changes = append(changes, changeNumber)
		if lock["number"] {
			kept = append(kept, "own_number")
		}
	}
	shift := r.TvgShiftMinutes.Valid != (e.ShiftMin != nil) || (e.ShiftMin != nil && r.TvgShiftMinutes.Int64 != int64(*e.ShiftMin))
	other := r.TvgID.String != e.TvgID || x.ua != e.UserAgent || x.ref != e.Referer || shift || r.UrlFp.String != p.fp ||
		r.NameKey != p.nameKey || r.Scheme != p.scheme || r.Site.String != p.site
	if len(changes) == 0 && !other {
		pl.counts.Unchanged++
		if r.MissingSince.Valid {
			pl.reappear = append(pl.reappear, r.ID)
		}
		return
	}
	pl.counts.Changed++
	pl.updates = append(pl.updates, updateOp{id: r.ID, channelID: r.ChannelID, p: p,
		nameChanged: slices.Contains(changes, changeName), logoChanged: slices.Contains(changes, changeLogo),
		release: r.XtreamStreamID.Valid && r.XtreamStreamID.Int64 != e.XtreamID})
	if len(changes) > 0 {
		pl.items = append(pl.items, planItem{kind: itemChanged, channelID: r.ChannelID, streamID: r.ID, newIndex: -1,
			name: e.Name, line: e.Line, detail: itemDetail{Changes: changes, Kept: kept}})
	}
}

// incomplete: the list lost more than a third of the present entries.
func (pl *plan) incomplete() bool {
	return len(pl.missing) >= incompleteMinMissing && len(pl.missing)*3 > pl.present
}

// importRun is the record of one run.
type importRun struct {
	id       int64
	sourceID int64
	outcome  string
}

// apply writes the plan in exactly one transaction (RD-03): locks are read inside the
// statements, never from the comparison; the run, its items and the state of the source are part
// of it, so an abort leaves everything as it was.
func (s *Service) apply(ctx context.Context, sourceID int64, src liveq.LiveSource, pl *plan, run importRun, validators *liveq.SetLiveSourceValidatorsParams) error {
	start := time.Now()
	var returned []int64 // the enabled channels found again
	err := s.inTx(ctx, func(q *liveq.Queries) error {
		now := s.nowMs()
		// The plan decided local_not_allowed with the fixed targets of this rule revision: a
		// change committed since then applies nothing (SM-02, T-29).
		cur, err := q.GetLiveSource(ctx, sourceID)
		if err != nil {
			return fmt.Errorf("read live source: %w", err)
		}
		if cur.RulesRev != src.RulesRev {
			return errRulesChanged
		}
		used := map[int64]bool{}
		if src.TakeNumbers == 1 && len(pl.newChannels) > 0 {
			nums, err := q.ListUsedLiveChannelNumbers(ctx)
			if err != nil {
				return fmt.Errorf("read live channel numbers: %w", err)
			}
			for _, n := range nums {
				used[n.Int64] = true
			}
		}
		for _, u := range pl.updates {
			if u.release {
				if err := q.ReleaseLiveStreamXtreamID(ctx, u.id); err != nil {
					return fmt.Errorf("release live stream id: %w", err)
				}
			}
		}
		for _, u := range pl.updates {
			if err := s.fault(); err != nil {
				return err
			}
			if err := s.updateStream(ctx, q, u.id, u.p, now); err != nil {
				return err
			}
			if u.nameChanged {
				name := truncateRunes(u.p.e.Name, maxChannelName)
				if err := q.FollowLiveChannelName(ctx, liveq.FollowLiveChannelNameParams{Name: name, NameNorm: nameNorm(name),
					SortKey: nameNorm(name), Now: now, ChannelID: u.channelID, StreamID: u.id}); err != nil {
					return fmt.Errorf("follow live channel name: %w", err)
				}
			}
			if u.logoChanged {
				if err := q.QueueLiveChannelLogo(ctx, liveq.QueueLiveChannelLogoParams{Now: now, ChannelID: u.channelID, StreamID: u.id}); err != nil {
					return fmt.Errorf("queue live channel logo: %w", err)
				}
			}
		}
		for _, id := range pl.reappear {
			if err := q.ReappearLiveChannelStream(ctx, liveq.ReappearLiveChannelStreamParams{ID: id, Now: now}); err != nil {
				return fmt.Errorf("live stream back: %w", err)
			}
		}
		newIDs := make([]int64, len(pl.newChannels))
		for _, c := range pl.creates {
			if pl.items[c.item].excluded {
				continue
			}
			if err := s.fault(); err != nil {
				return err
			}
			channelID, rank := c.channelID, int64(1)
			if c.newIndex >= 0 && newIDs[c.newIndex] != 0 {
				channelID = newIDs[c.newIndex]
			}
			if channelID == 0 {
				nc := pl.newChannels[c.newIndex]
				p := liveq.InsertLiveChannelParams{Name: nc.name, NameNorm: nameNorm(nc.name), SortKey: nameNorm(nc.name),
					Enabled: src.NewEnabled, LogoState: "none", Now: now}
				if src.NewEnabled == 0 {
					p.DisabledAt = sql.NullInt64{Int64: now, Valid: true}
				}
				if nc.logo {
					p.LogoState = "queued"
				}
				if src.TakeNumbers == 1 && nc.number > 0 && !used[int64(nc.number)] {
					used[int64(nc.number)] = true
					p.Number = sql.NullInt64{Int64: int64(nc.number), Valid: true}
				}
				id, err := q.InsertLiveChannel(ctx, p)
				if err != nil {
					return fmt.Errorf("insert live channel: %w", err)
				}
				channelID, newIDs[c.newIndex] = id, id
			} else {
				r, err := q.MaxLiveChannelStreamRank(ctx, channelID)
				if err != nil {
					return fmt.Errorf("rank of live channel: %w", err)
				}
				rank = r + 1
			}
			streamID, err := s.insertStream(ctx, q, sourceID, channelID, rank, c.p, now)
			if err != nil {
				return err
			}
			pl.items[c.item].channelID, pl.items[c.item].streamID = channelID, streamID
		}
		for _, id := range pl.missing {
			if err := q.MarkLiveChannelStreamMissing(ctx, liveq.MarkLiveChannelStreamMissingParams{ID: id, Now: sql.NullInt64{Int64: now, Valid: true}}); err != nil {
				return fmt.Errorf("mark live stream missing: %w", err)
			}
		}
		if err := q.TouchLiveSourceStreams(ctx, liveq.TouchLiveSourceStreamsParams{SourceID: sourceID, Now: now}); err != nil {
			return fmt.Errorf("touch live streams: %w", err)
		}
		if err := q.MarkLiveSourceChannelsMissing(ctx, liveq.MarkLiveSourceChannelsMissingParams{SourceID: sourceID, Now: sql.NullInt64{Int64: now, Valid: true}}); err != nil {
			return fmt.Errorf("mark live channels missing: %w", err)
		}
		back, err := q.ClearLiveSourceChannelsMissing(ctx, liveq.ClearLiveSourceChannelsMissingParams{SourceID: sourceID, Now: now})
		if err != nil {
			return fmt.Errorf("live channels back: %w", err)
		}
		returned = returned[:0]
		for _, b := range back {
			if b.Enabled == 1 {
				returned = append(returned, b.ID)
			}
		}
		skipped, err := s.syncSourceGroups(ctx, q, sourceID, src.TakeGroups == 1, now)
		if err != nil {
			return err
		}
		pl.counts.GroupsSkipped = skipped
		// Stage 2: the mappings follow tvg-shift of the list (Z-11), and the list offers its
		// XMLTV address (Z-6).
		if _, err := q.SyncLiveChannelEPGShift(ctx, liveq.SyncLiveChannelEPGShiftParams{Now: now, SourceID: sourceID}); err != nil {
			return fmt.Errorf("live epg shift: %w", err)
		}
		if err := q.SetLiveSourceEPGOffer(ctx, liveq.SetLiveSourceEPGOfferParams{Site: nullString(pl.epgOffer), ID: sourceID}); err != nil {
			return fmt.Errorf("live epg offer: %w", err)
		}
		if err := s.writeRun(ctx, q, run, pl, "", 0); err != nil {
			return err
		}
		if err := q.SetLiveSourceHostMismatch(ctx, liveq.SetLiveSourceHostMismatchParams{ID: sourceID, HostMismatch: boolInt(pl.hostMis)}); err != nil {
			return fmt.Errorf("live host mismatch: %w", err)
		}
		if validators != nil {
			if err := q.SetLiveSourceValidators(ctx, *validators); err != nil {
				return fmt.Errorf("live validators: %w", err)
			}
		}
		return s.finishSource(ctx, q, sourceID, "ok", "")
	})
	s.mu.Lock()
	s.lastApply = time.Since(start)
	s.mu.Unlock()
	if err == nil {
		s.tellEPGMapping(ctx, 0) // new channels and changed ids get mapped (09 5.2)
		// Stage 6: the enabled channels found again are visible again (11 2.1).
		for _, id := range returned {
			s.tellChannel(ChannelChange{ChannelID: id, Enabled: true, Returned: true})
		}
	}
	return err
}

// OnEPGMapping adds a listener that runs the automatic EPG mapping (package live/epg, stage 2,
// 09 5.2): after every applied import of a list (epgSourceID 0) and after a merge (the EPG source
// of the mapping the channel that stays has then, or 0). Listeners run after the commit on the
// calling goroutine; package catalog never imports live/epg.
func (s *Service) OnEPGMapping(fn func(ctx context.Context, epgSourceID int64)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.epgFns = append(s.epgFns, fn)
}

func (s *Service) tellEPGMapping(ctx context.Context, epgSourceID int64) {
	s.mu.Lock()
	fns := slices.Clone(s.epgFns)
	s.mu.Unlock()
	for _, fn := range fns {
		fn(ctx, epgSourceID)
	}
}

// offerSite is scheme, host and port of an XMLTV address a list names; "" for none or one that is
// no http or https address.
func offerSite(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if raw == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return ""
	}
	if site := u.Scheme + "://" + u.Host; len(site) <= maxOfferSite {
		return site
	}
	return ""
}

// maxOfferSite is the bound of live_sources.epg_offer_site.
const maxOfferSite = 300

// EPGOfferURL returns the XMLTV address the list of a source names (Options.EPGOffer of package
// live/epg, createLiveEpgSource with offerSourceId): read again from the kept list, because the
// address may carry a token and is not stored (Z-6). model.ErrNotFound when the source offers
// none or its kept list is gone.
func (s *Service) EPGOfferURL(ctx context.Context, sourceID int64) (string, error) {
	r, err := s.read.GetLiveSource(ctx, sourceID)
	if err != nil || !r.EpgOfferSite.Valid || (r.Kind != kindURL && r.Kind != kindFile) {
		return "", model.ErrNotFound
	}
	p, err := s.cachePath("sources", sourceFile(sourceID))
	if err != nil {
		return "", model.ErrNotFound
	}
	b, err := os.ReadFile(p) //nolint:gosec // G304: below <cache>/live
	if err != nil {
		return "", model.ErrNotFound
	}
	if r.Kind == kindURL {
		plain, err := s.keys.DecryptBound(string(b), sourceListBinding(sourceID))
		if err != nil {
			return "", model.ErrNotFound
		}
		b = []byte(plain)
	}
	l, err := ParseM3U(bytes.NewReader(b))
	if err != nil || offerSite(l.EPGAddress) != r.EpgOfferSite.String {
		return "", model.ErrNotFound
	}
	return l.EPGAddress, nil
}

func (s *Service) fault() error {
	if s.applyFault != nil {
		return s.applyFault()
	}
	return nil
}

// finishSource writes the end state of a run on the source and keeps only the items of the
// last run and the last 10 runs.
func (s *Service) finishSource(ctx context.Context, q *liveq.Queries, sourceID int64, state, code string) error {
	if err := q.FinishLiveSourceImport(ctx, liveq.FinishLiveSourceImportParams{ID: sourceID, State: state, Error: nullString(code),
		Now: sql.NullInt64{Int64: s.nowMs(), Valid: true}}); err != nil {
		return fmt.Errorf("finish live source import: %w", err)
	}
	return nil
}

// writeRun stores the end of a run with at most 5'000 items (07 7.3 step 6).
func (s *Service) writeRun(ctx context.Context, q *liveq.Queries, run importRun, pl *plan, code string, line int) error {
	counts := counters{}
	seen := int64(0)
	if pl != nil {
		counts, seen = pl.counts, int64(pl.seen)
	}
	b, _ := json.Marshal(counts)
	if err := q.FinishLiveSourceImportRun(ctx, liveq.FinishLiveSourceImportRunParams{ID: run.id, Outcome: run.outcome,
		Now: sql.NullInt64{Int64: s.nowMs(), Valid: true}, EntriesSeen: sql.NullInt64{Int64: seen, Valid: pl != nil},
		Counters: string(b), Error: nullString(code), ErrorLine: nullInt(int64(line))}); err != nil {
		return fmt.Errorf("finish live import run: %w", err)
	}
	if pl != nil {
		for i, it := range pl.items {
			if i >= maxImportItems {
				break
			}
			var detail sql.NullString
			if d, _ := json.Marshal(it.detail); string(d) != "{}" {
				detail = nullString(string(d))
			}
			if err := q.InsertLiveSourceImportItem(ctx, liveq.InsertLiveSourceImportItemParams{ImportID: run.id, Seq: int64(i + 1),
				Kind: it.kind, ChannelID: nullInt(it.channelID), StreamID: nullInt(it.streamID),
				EntryName: nullString(it.name), Line: nullInt(int64(it.line)), Detail: detail}); err != nil {
				return fmt.Errorf("store live import item: %w", err)
			}
			if it.excluded {
				if err := q.SetLiveSourceImportItemExcluded(ctx, liveq.SetLiveSourceImportItemExcludedParams{ImportID: run.id, Seq: int64(i + 1)}); err != nil {
					return fmt.Errorf("store live import item: %w", err)
				}
			}
		}
	}
	if run.sourceID != 0 && run.outcome != "preview" {
		if err := q.DeleteOlderLiveSourceImportItems(ctx, liveq.DeleteOlderLiveSourceImportItemsParams{SourceID: nullInt(run.sourceID), KeepID: run.id}); err != nil {
			return fmt.Errorf("prune live import items: %w", err)
		}
		if err := q.PruneLiveSourceImports(ctx, nullInt(run.sourceID)); err != nil {
			return fmt.Errorf("prune live imports: %w", err)
		}
	}
	return nil
}

// insertStream inserts a source entry and binds its secrets to the new row (07 6.2).
func (s *Service) insertStream(ctx context.Context, q *liveq.Queries, sourceID, channelID, rank int64, p prepared, now int64) (int64, error) {
	e := p.e
	state := "unknown"
	if p.local {
		state = "local_not_allowed"
	}
	params := liveq.InsertLiveChannelStreamParams{ChannelID: channelID, SourceID: sourceID, Rank: rank,
		XtreamStreamID: nullInt(e.XtreamID), TvgID: nullString(e.TvgID), UrlFp: nullString(p.fp),
		NameInSource: e.Name, NameKey: p.nameKey, GroupInSource: nullString(e.Group),
		NumberInSource: nullInt(int64(e.Number)), TvgShiftMinutes: shiftParam(e.ShiftMin), Site: nullString(p.site),
		Scheme: p.scheme, State: state, Now: now}
	if e.URL != "" {
		params.UrlEnc = nullString(secrets.Placeholder)
	}
	id, err := q.InsertLiveChannelStream(ctx, params)
	if err != nil {
		return 0, fmt.Errorf("insert live stream: %w", err)
	}
	if e.URL == "" && e.UserAgent == "" && e.Referer == "" && e.Logo == "" {
		return id, nil
	}
	sec, err := s.streamSecrets(id, e)
	if err != nil {
		return 0, err
	}
	if err := q.SetLiveChannelStreamSecrets(ctx, liveq.SetLiveChannelStreamSecretsParams{ID: id, UrlEnc: sec[0],
		ListUserAgentEnc: sec[1], ListRefererEnc: sec[2], LogoUrlEnc: sec[3]}); err != nil {
		return 0, fmt.Errorf("store live stream secrets: %w", err)
	}
	return id, nil
}

func (s *Service) streamSecrets(id int64, e Entry) ([4]sql.NullString, error) {
	var out [4]sql.NullString
	var err error
	for i, v := range []struct{ plain, column string }{
		{e.URL, "url_enc"}, {e.UserAgent, "list_user_agent_enc"}, {e.Referer, "list_referer_enc"}, {e.Logo, "logo_url_enc"},
	} {
		if out[i], err = s.seal(v.plain, tableStreams, v.column, id); err != nil {
			return out, err
		}
	}
	return out, nil
}

// updateStream writes the new state of a recognised entry; a running connection keeps its
// address until it ends (04 9, AK-L-050).
func (s *Service) updateStream(ctx context.Context, q *liveq.Queries, id int64, p prepared, now int64) error {
	e := p.e
	sec, err := s.streamSecrets(id, e)
	if err != nil {
		return err
	}
	if err := q.UpdateLiveChannelStreamFromImport(ctx, liveq.UpdateLiveChannelStreamFromImportParams{ID: id,
		XtreamStreamID: nullInt(e.XtreamID), TvgID: nullString(e.TvgID), UrlFp: nullString(p.fp),
		NameInSource: e.Name, NameKey: p.nameKey, GroupInSource: nullString(e.Group),
		NumberInSource: nullInt(int64(e.Number)), TvgShiftMinutes: shiftParam(e.ShiftMin),
		UrlEnc: sec[0], Site: nullString(p.site), Scheme: p.scheme, ListUserAgentEnc: sec[1], ListRefererEnc: sec[2],
		LogoUrlEnc: sec[3], LocalNotAllowed: boolInt(p.local), Now: now}); err != nil {
		return fmt.Errorf("update live stream: %w", err)
	}
	return nil
}

func shiftParam(m *int) sql.NullInt64 {
	if m == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(*m), Valid: true}
}

// tombstone deletes a channel (07 10.4): favourites, recently watched, categories, locks, group
// memberships, dismissed duplicate pairs and source entries go, its appointments are cancelled
// (stage 5), the row stays with deleted_at.
func (s *Service) tombstone(ctx context.Context, q *liveq.Queries, channelID, now int64) error {
	for _, del := range []func(context.Context, int64) error{
		q.DeleteLiveChannelFavorites, q.DeleteLiveChannelRecent, q.DeleteLiveChannelCategories,
		q.DeleteLiveChannelLocks, q.DeleteLiveChannelGroups, q.DeleteLiveChannelDismissals, q.DeleteLiveChannelStreams,
		q.DeleteLiveChannelEPG, // stage 2: a tombstone has no EPG mapping (07 3.5)
	} {
		if err := del(ctx, channelID); err != nil {
			return fmt.Errorf("delete live channel data: %w", err)
		}
	}
	// Stage 5: its appointments are cancelled (channel_deleted); recordings keep their channel id.
	// Every profile with one gets one bell entry live_channel_gone with their number, in this
	// transaction (eighth amendment to question 37).
	if err := q.InsertLiveChannelGoneBells(ctx, liveq.InsertLiveChannelGoneBellsParams{ChannelID: channelID, Now: now}); err != nil {
		return fmt.Errorf("bell of the cancelled live recordings: %w", err)
	}
	if err := q.CancelLiveTombstoneRecordings(ctx, liveq.CancelLiveTombstoneRecordingsParams{Now: now,
		ChannelID: sql.NullInt64{Int64: channelID, Valid: true}}); err != nil {
		return fmt.Errorf("cancel live recordings: %w", err)
	}
	// Stage 6 (07 10.4): its recording rules end as channel_gone; a series on all channels has no
	// channel and stays active. A merge moved its rules before (mergeRules).
	if err := q.EndLiveTombstoneRules(ctx, liveq.EndLiveTombstoneRulesParams{Now: now,
		ChannelID: sql.NullInt64{Int64: channelID, Valid: true}}); err != nil {
		return fmt.Errorf("end live recording rules: %w", err)
	}
	if _, err := q.TombstoneLiveChannel(ctx, liveq.TombstoneLiveChannelParams{ID: channelID, Now: sql.NullInt64{Int64: now, Valid: true}}); err != nil {
		return fmt.Errorf("tombstone live channel: %w", err)
	}
	return nil
}
