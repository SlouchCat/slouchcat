package live

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/grants"
	"github.com/slouchcat/slouchcat/server/internal/live/m3u"
	"github.com/slouchcat/slouchcat/server/internal/live/probe"
	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/ratelimit"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Lists and probes (concept 31 sections 9.1 to 9.3, build plan B.17 and B.19).
const (
	// probesPerMinute and probeBurst: at most 10 probes per minute and administrator (B.17).
	probesPerMinute = 10
	// missingKeep: a channel missing in its source is removed after this long (9.3).
	missingKeep = 14 * 24 * time.Hour
)

// probeLimiters holds the probe limiter of every administrator.
type probeLimiters struct {
	mu sync.Mutex
	by map[int64]*ratelimit.Limiter
}

func (p *probeLimiters) allow(accountID int64, now func() time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.by == nil {
		p.by = map[int64]*ratelimit.Limiter{}
	}
	l := p.by[accountID]
	if l == nil {
		l = ratelimit.New("live-probe", probesPerMinute/60.0, probesPerMinute, ratelimit.WithClock(now))
		p.by[accountID] = l
	}
	return l.Allow()
}

// Probe answers probeLiveSource: what the address is (9.1), without storing anything. Every
// probe is logged with the account and the origin of the address (S-03); an http(s) address takes
// a reception slot of its login for the fetch.
func (s *Service) Probe(ctx context.Context, session model.Session, address string) (model.LiveProbe, error) {
	if !s.probes.allow(session.Account.ID, s.now) {
		return model.LiveProbe{}, model.ErrLiveTooManyRequests
	}
	address = strings.TrimSpace(address)
	if code := lengthProblem(address); code != "" {
		return model.LiveProbe{}, (&model.ValidationError{}).Add("address", code)
	}
	s.log.InfoContext(ctx, "live probe", "account_id", session.Account.ID, "origin", originOf(address))
	kind, _, err := probe.Scheme(address)
	if err != nil {
		return model.LiveProbe{}, err
	}
	if kind == model.LiveProbeMulticast {
		return model.LiveProbe{Kind: kind, GrantsNeeded: s.grantCounts(ctx, []grants.Entry{{Address: address}})}, nil
	}
	if out, done, err := s.probeXtream(ctx, address); done {
		return out, err
	}
	switch needsGrant, refused := s.localState(ctx, address); {
	case refused:
		return model.LiveProbe{}, &model.LiveProbeError{Code: model.LiveProbeLocalNotAllowed}
	case needsGrant:
		// Nothing is fetched in the home network before a grant (K31-S-02): the probe names what the
		// address needs, and it becomes a single address with its proposal.
		return model.LiveProbe{Kind: model.LiveProbeStream,
			GrantsNeeded: s.grantCounts(ctx, []grants.Entry{{Address: address, HLS: isHLSAddress(address)}})}, nil
	}
	var out model.LiveProbe
	err = s.fetchAddress(ctx, address, loginOf(0, model.LiveSourceStream, address, ""), s.o.userAgent, noGrants.set, func(k string, r io.Reader) error {
		out.Kind = k
		if k != model.LiveProbeList {
			return nil
		}
		l, err := m3u.Read(r)
		if err != nil {
			return listError(err)
		}
		n := len(l.Entries)
		out.Channels, out.Groups = &n, groupsOf(l.Entries)
		entries := make([]grants.Entry, 0, len(l.Entries))
		for _, e := range l.Entries {
			entries = append(entries, grants.Entry{Address: e.URL, HLS: isHLSAddress(e.URL)})
		}
		out.GrantsNeeded = s.grantCounts(ctx, entries)
		return nil
	})
	return out, err
}

// fetchAddress fetches an address through a slot of the login key (B.17) and its HTTP receiver,
// guarded by the grants of its source (none for a new one), and tells use what it is (probe.Run).
func (s *Service) fetchAddress(ctx context.Context, address string, key loginKey, userAgent string, set *grants.Set, use func(kind string, r io.Reader) error) error {
	var open opener
	if s.probeOpen != nil {
		open = s.probeOpen(address)
	} else {
		opts := []source.Option{source.WithUserAgent(userAgent), source.WithGrants(set, s.homePrefixes)}
		opts = append(opts, s.testDial()...)
		src, err := source.NewHTTP(address, opts...)
		if err != nil {
			return (&model.ValidationError{}).Add("address", model.LiveAddressInvalid)
		}
		defer src.Close()
		open = src.Open
	}
	if err := s.slots.acquire(key, forProbe); err != nil {
		return err
	}
	var opened atomic.Bool
	defer func() { s.slots.release(key, opened.Load()) }()
	return probe.Run(ctx, probe.Opener(gated(s.slots, key, open, &opened)), use)
}

// listError maps an error of reading a list to the problem code of a probe.
func listError(err error) error {
	var pe *model.LiveProbeError
	if errors.As(err, &pe) {
		return err
	}
	return &model.LiveProbeError{Code: model.LiveProbeNotTVData}
}

// groupsOf returns the groups of a list in the order they first appear.
func groupsOf(entries []m3u.Entry) []string {
	groups := []string{}
	for _, e := range entries {
		if e.Group != "" && !slices.Contains(groups, e.Group) {
			groups = append(groups, e.Group)
		}
	}
	return groups
}

// CreateSourceFile answers createLiveSourceFile: a list from an uploaded file (B.19), without an
// address and without a sync.
func (s *Service) CreateSourceFile(ctx context.Context, in model.LiveSourceFile) (model.LiveSource, error) {
	defer s.queueLogos(ctx) // new logo addresses (10.3)
	var name string
	if in.Name != nil {
		name = *in.Name
	}
	name, _, verr := s.validate(ctx, name, "", true, false)
	if verr != nil {
		return model.LiveSource{}, verr
	}
	l, err := readListFile(in.File)
	if err != nil {
		return model.LiveSource{}, err
	}
	if len(l.Entries) == 0 {
		return model.LiveSource{}, &model.LiveProbeError{Code: model.LiveProbeNotTVData}
	}
	var id int64
	var res model.LiveSyncResult
	err = s.tx(ctx, func(q *liveq.Queries) error {
		src, err := q.InsertLiveSourceFull(ctx, liveq.InsertLiveSourceFullParams{Kind: model.LiveSourceList, Name: name,
			Now: s.now().UnixMilli()})
		if err != nil {
			return fmt.Errorf("insert source: %w", err)
		}
		id = src.ID
		res, err = s.syncLocked(ctx, q, id, createMode(in.Choose), l, nil, true)
		return err
	})
	if err != nil {
		return model.LiveSource{}, err
	}
	s.afterSync(ctx, res)
	if err := s.reloadAdopting(ctx, id); err != nil {
		return model.LiveSource{}, err
	}
	return s.getSource(ctx, id)
}

// readListFile reads an uploaded list: gzip is recognised by its content; anything but a list is
// refused with the code of the probe, a list over the limits with the field error too_large.
func readListFile(r io.Reader) (*m3u.List, error) {
	if r == nil {
		return nil, (&model.ValidationError{}).Add("file", "required")
	}
	kind, content, err := probe.Detect(r)
	if err != nil {
		var pe *model.LiveProbeError
		if errors.As(err, &pe) {
			return nil, err
		}
		return nil, (&model.ValidationError{}).Add("file", "invalid_value")
	}
	if kind != model.LiveProbeList {
		return nil, &model.LiveProbeError{Code: model.LiveProbeNotTVData}
	}
	l, err := m3u.Read(content)
	switch {
	case errors.Is(err, m3u.ErrTooLarge), errors.Is(err, m3u.ErrTooManyEntries):
		return nil, (&model.ValidationError{}).Add("file", "too_large")
	case err != nil:
		return nil, (&model.ValidationError{}).Add("file", "invalid_value")
	}
	return l, nil
}

// UpdateSourceFile answers updateLiveSourceFile: a new version of a list from a file, synced by
// the stable keys under the protection rule (force takes it anyway).
func (s *Service) UpdateSourceFile(ctx context.Context, sourceID int64, in model.LiveSourceFile) (model.LiveSyncResult, error) {
	defer s.queueLogos(ctx) // new logo addresses (10.3)
	row, err := s.sourceRow(ctx, sourceID)
	if err != nil {
		return model.LiveSyncResult{}, err
	}
	if row.Kind != model.LiveSourceList || !row.FromFile {
		return model.LiveSyncResult{}, (&model.ValidationError{}).Add("file", "not_a_file_source")
	}
	name := row.Name
	if in.Name != nil {
		var verr error
		if name, _, verr = s.validate(ctx, *in.Name, "", true, false); verr != nil {
			return model.LiveSyncResult{}, verr
		}
	}
	l, err := readListFile(in.File)
	if err != nil {
		return model.LiveSyncResult{}, err
	}
	var res model.LiveSyncResult
	err = s.tx(ctx, func(q *liveq.Queries) error {
		if name != row.Name {
			src, err := q.GetLiveSource(ctx, sourceID)
			if err != nil {
				return fmt.Errorf("get source: %w", err)
			}
			if _, err := q.UpdateLiveSourceFields(ctx, fieldsOf(src, name)); err != nil {
				return fmt.Errorf("update source: %w", err)
			}
		}
		var err error
		res, err = s.syncLocked(ctx, q, sourceID, syncByHand, l, nil, in.Force)
		return err
	})
	if err != nil {
		return model.LiveSyncResult{}, err
	}
	s.afterSync(ctx, res)
	return res, s.reloadAdopting(ctx, sourceID)
}

// RefreshSource answers refreshLiveSource: the list of the source is fetched through a slot of its
// login and synced (9.3). A single address and a list from a file have nothing to sync (409
// not_syncable).
func (s *Service) RefreshSource(ctx context.Context, sourceID int64, force bool) (model.LiveSyncResult, error) {
	return s.refreshSource(ctx, sourceID, force, syncByHand)
}

// refreshSource is RefreshSource by hand or, from syncScheduled, by the schedule (mode); the report
// of the sync says which.
func (s *Service) refreshSource(ctx context.Context, sourceID int64, force bool, mode syncMode) (model.LiveSyncResult, error) {
	defer s.queueLogos(ctx) // new logo addresses (10.3)
	row, err := s.sourceRow(ctx, sourceID)
	if err != nil {
		return model.LiveSyncResult{}, err
	}
	if (row.Kind != model.LiveSourceList && row.Kind != model.LiveSourceXtream) || row.FromFile {
		return model.LiveSyncResult{}, &model.LiveProbeError{Code: model.LiveProbeNotSyncable}
	}
	src, err := liveq.New(s.db.Read).GetLiveSource(ctx, sourceID)
	if err != nil {
		return model.LiveSyncResult{}, fmt.Errorf("live: get source: %w", err)
	}
	if src.Kind == model.LiveSourceXtream {
		return s.syncXtream(ctx, src, nil, force, mode)
	}
	address, err := s.keys.Decrypt(src.AddressEnc.String)
	if err != nil {
		return model.LiveSyncResult{}, fmt.Errorf("live: open address: %w", err)
	}
	ua := s.o.userAgent
	if src.UserAgent.Valid {
		ua = src.UserAgent.String
	}
	key := s.cat.Load().sourceLogin[sourceID]
	if key == "" {
		key = loginOf(sourceID, src.Kind, address, "")
	}
	var res model.LiveSyncResult
	err = s.fetchAddress(ctx, address, key, ua, s.cat.Load().grantsOf(sourceID).set, func(kind string, r io.Reader) error {
		var l *m3u.List
		if kind == model.LiveProbeList {
			var err error
			if l, err = m3u.Read(r); err != nil {
				return listError(err)
			}
		}
		return s.tx(ctx, func(q *liveq.Queries) error {
			var err error
			res, err = s.syncLocked(ctx, q, sourceID, mode, l, nil, force)
			return err
		})
	})
	var pe *model.LiveProbeError
	if errors.As(err, &pe) && answeredNoList(pe.Code) {
		// The address answered, but with no list (a web page, other data): the protection rule
		// refuses it and the old state stays (K31-F-04).
		err = s.tx(ctx, func(q *liveq.Queries) error {
			var err error
			res, err = s.syncLocked(ctx, q, sourceID, mode, nil, nil, force)
			return err
		})
	}
	if err != nil {
		s.markSync(ctx, sourceID, model.LiveSyncFailed)
		return model.LiveSyncResult{}, err
	}
	s.afterSync(ctx, res)
	return res, s.reloadAdopting(ctx, sourceID)
}

// answeredNoList tells a probe code of an answer that is no list from a fetch that failed.
func answeredNoList(code string) bool {
	switch code {
	case model.LiveProbeHTMLPage, model.LiveProbeNotTVData, model.LiveProbeEncryptedHLS, model.LiveProbeSeparateAudio:
		return true
	}
	return false
}

// markSync stores the result of a sync that did not get as far as the list.
func (s *Service) markSync(ctx context.Context, sourceID int64, result string) {
	err := liveq.New(s.db.Write).SetLiveSourceSync(context.WithoutCancel(ctx), liveq.SetLiveSourceSyncParams{
		SyncAt: sql.NullInt64{Int64: s.now().UnixMilli(), Valid: true}, SyncResult: sql.NullString{String: result, Valid: true}, ID: sourceID})
	if err != nil {
		s.log.WarnContext(ctx, "live sync state not stored", "source_id", sourceID, "err", err)
	}
}

// syncMode says why a list is read: the first read when a source is created, with «Alles übernehmen»
// or «Auswählen …», or a later sync by hand or by the schedule (plan 20.3.4).
type syncMode int

const (
	syncCreateAll syncMode = iota
	syncCreateChoose
	syncByHand
	syncScheduled
)

// first reports the first read of a source: no protection rule, nothing «neu», no report.
func (m syncMode) first() bool { return m == syncCreateAll || m == syncCreateChoose }

// createMode is the mode of the first read for «Auswählen …» (choose) or «Alles übernehmen».
func createMode(choose bool) syncMode {
	if choose {
		return syncCreateChoose
	}
	return syncCreateAll
}

// syncLocked brings the channel list of a source in line with a list by the stable keys of its
// entries (9.3, plan 20.3.4), inside the transaction of q. l nil means the answer was no list.
//
// Every entry is written to the channel list (live_source_entries). Only a new entry of a chosen
// group comes into the offer, switched on, with a number by 9.3, at the end of the group's target
// (offerEntries); an entry that is not in the offer stays out, also in a chosen group (the
// exception stays). A new group of the source is not chosen and «neu», like a new entry of a group
// that is not chosen. A known entry in the offer carries the source's values to its channel; the
// own values stay (K31-F-03). A missing entry and its channel are marked and go after 14 days, a
// group of the source without entries with them. The first read when a source is created (mode)
// marks nothing «neu»: with «Alles übernehmen» every group but the disabled ones is chosen and
// every entry of them comes in, with «Auswählen …» nothing.
//
// Without mode.first() the protection rule refuses an empty list, no list, a list that ends inside
// an entry and one with less than half of the entries present so far; the old state stays. force
// takes such a list anyway, never an answer that is no list. keys are the stable keys of the
// entries (an Xtream login's stream_id); nil takes those of a list. The result counts the entries of
// the list (Offered the channels that came into the offer); a sync that is not the first stores its
// report on the source (model.LiveSyncReport).
func (s *Service) syncLocked(ctx context.Context, q *liveq.Queries, sourceID int64, mode syncMode, l *m3u.List, keys []string, force bool) (model.LiveSyncResult, error) {
	now := s.now()
	existing, err := q.ListLiveSourceEntriesForSync(ctx, sourceID)
	if err != nil {
		return model.LiveSyncResult{}, fmt.Errorf("list entries: %w", err)
	}
	present := 0
	for _, c := range existing {
		if !c.MissingSince.Valid {
			present++
		}
	}
	refused := ""
	switch {
	case l == nil:
		refused = model.LiveRefusedNotAList
	case len(l.Entries) == 0:
		refused = model.LiveRefusedEmpty
	case l.Truncated:
		refused = model.LiveRefusedTruncated
	case 2*len(l.Entries) < present:
		refused = model.LiveRefusedShrunk
	}
	result := func(res string) error {
		return q.SetLiveSourceSync(ctx, liveq.SetLiveSourceSyncParams{SyncAt: sql.NullInt64{Int64: now.UnixMilli(), Valid: true},
			SyncResult: sql.NullString{String: res, Valid: true}, ID: sourceID})
	}
	if refused != "" && !mode.first() && (!force || l == nil) {
		if err := result(model.LiveSyncRefused); err != nil {
			return model.LiveSyncResult{}, fmt.Errorf("sync state: %w", err)
		}
		return model.LiveSyncResult{Refused: refused}, nil
	}
	if l == nil {
		return model.LiveSyncResult{}, &model.LiveProbeError{Code: model.LiveProbeNotTVData}
	}

	byKey := make(map[string]liveq.ListLiveSourceEntriesForSyncRow, len(existing))
	for _, c := range existing {
		byKey[c.SourceKey] = c
	}
	listNumbers := make([]int, len(l.Entries))
	for i, e := range l.Entries {
		listNumbers[i] = e.Number
	}
	numbers, err := newOfferNumbers(ctx, q, 0, listNumbers)
	if err != nil {
		return model.LiveSyncResult{}, err
	}
	groups := newSourceGroups(q, sourceID, mode, now.UnixMilli())
	if err := groups.load(ctx); err != nil {
		return model.LiveSyncResult{}, err
	}
	var res model.LiveSyncResult
	var report syncReport
	wrote := false // an entry of the channel list changed (list_version)
	seen := make(map[int64]bool, len(existing))
	isList := keys == nil
	if isList {
		keys = stableKeys(l.Entries)
	}
	for i, key := range keys {
		e := l.Entries[i]
		sg, err := groups.entryGroup(ctx, e.Group)
		if err != nil {
			return model.LiveSyncResult{}, err
		}
		if c, ok := byKey[key]; ok {
			seen[c.ID] = true
			changed, written, err := s.syncKnown(ctx, q, c, e, sg.ID)
			if err != nil {
				return model.LiveSyncResult{}, err
			}
			if changed {
				res.Changed++
			}
			wrote = wrote || written
			continue
		}
		p, err := s.channelParams(e)
		if err != nil {
			return model.LiveSyncResult{}, err
		}
		offer := sg.Chosen == 1
		d := deriveFromName(e.Name)
		entry, err := q.InsertLiveSourceEntry(ctx, liveq.InsertLiveSourceEntryParams{SourceID: sourceID, SourceKey: key, SourceGroupID: sg.ID,
			Name: e.Name, TvgID: p.TvgID, TvgName: p.TvgName, ListNumber: listNumber(e), LogoUrlEnc: p.LogoUrlEnc,
			HttpUserAgent: p.HttpUserAgent, HttpReferrer: p.HttpReferrer, StreamUrlEnc: p.StreamUrlEnc, Drm: boolInt(e.DRM),
			Prefix: d.prefix, Quality: d.quality, Backup: boolInt(d.backup), Derived: deriveVersion,
			IsNew: boolInt(!mode.first() && !offer), Now: now.UnixMilli()})
		if err != nil {
			return model.LiveSyncResult{}, fmt.Errorf("insert entry: %w", err)
		}
		res.Added++
		switch {
		case offer:
			// Only a new channel gets a group (D4): the target of its group in the source.
			group, err := groups.of(ctx, sg)
			if err != nil {
				return model.LiveSyncResult{}, err
			}
			unplayable := sql.NullString{}
			if e.DRM {
				unplayable = sql.NullString{String: model.LiveUnplayableDRM, Valid: true}
			}
			if _, err := s.offerEntries(ctx, q, sourceID, []offerEntry{{EntryID: entry, Key: key, ListNumber: e.Number, Channel: p, Unplayable: unplayable}},
				numbers, true, offerTarget{GroupID: group}, now.UnixMilli()); err != nil {
				return model.LiveSyncResult{}, err
			}
			res.Offered++
			report.newChosen.add(sg.Title)
		case sg.created:
			report.newGroups.add(sg.Title)
		case sg.Offered > 0:
			report.newMarked.add(sg.Title)
		default:
			report.newOther.add(sg.Title)
		}
	}
	var goneEntries, goneChannels []int64
	for _, c := range existing {
		if seen[c.ID] || c.MissingSince.Valid {
			continue
		}
		goneEntries = append(goneEntries, c.ID)
		if c.ChannelID.Valid {
			goneChannels = append(goneChannels, c.ChannelID.Int64)
		}
		report.missing.add(groups.title(c.SourceGroupID))
	}
	missingAt := sql.NullInt64{Int64: now.UnixMilli(), Valid: true}
	for part := range slices.Chunk(goneEntries, bulkMax) { // within the bound of SQL variables
		if err := q.MarkLiveSourceEntriesMissing(ctx, liveq.MarkLiveSourceEntriesMissingParams{Now: missingAt, Ids: part}); err != nil {
			return model.LiveSyncResult{}, fmt.Errorf("mark entries missing: %w", err)
		}
	}
	for part := range slices.Chunk(goneChannels, bulkMax) {
		if err := q.MarkLiveChannelsMissing(ctx, liveq.MarkLiveChannelsMissingParams{Now: missingAt, Ids: part}); err != nil {
			return model.LiveSyncResult{}, fmt.Errorf("mark missing: %w", err)
		}
	}
	res.Missing = len(goneEntries)
	if err := groups.dropEmptied(ctx); err != nil {
		return model.LiveSyncResult{}, err
	}
	purged, err := deleteMissing(ctx, q, now, sourceID)
	if err != nil {
		return model.LiveSyncResult{}, err
	}
	if isList {
		// The url-tvg of the list is a programme source of its own that follows the list (13.1).
		guide := ""
		if len(l.GuideURLs) > 0 {
			guide = l.GuideURLs[0]
		}
		src, err := q.GetLiveSource(ctx, sourceID)
		if err != nil {
			return model.LiveSyncResult{}, fmt.Errorf("get source: %w", err)
		}
		if err := s.ensureDerivedGuide(ctx, q, sourceID, src.Name, guide); err != nil {
			return model.LiveSyncResult{}, err
		}
	}
	state := model.LiveSyncOK
	if res.Added == 0 && res.Changed == 0 && res.Missing == 0 {
		state = model.LiveSyncUnchanged
	}
	if err := result(state); err != nil {
		return model.LiveSyncResult{}, fmt.Errorf("sync state: %w", err)
	}
	finish := liveq.FinishLiveSourceSyncParams{Changed: boolInt(wrote || state == model.LiveSyncOK || slices.Contains(purged, sourceID)), ID: sourceID}
	if !mode.first() {
		raw, err := json.Marshal(report.out(now, mode == syncScheduled))
		if err != nil {
			return model.LiveSyncResult{}, fmt.Errorf("sync report: %w", err)
		}
		finish.Report = sql.NullString{String: string(raw), Valid: true}
	}
	if err := q.FinishLiveSourceSync(ctx, finish); err != nil {
		return model.LiveSyncResult{}, fmt.Errorf("finish sync: %w", err)
	}
	return res, nil
}

// syncKnown brings a known entry in line with the list and, when it is in the offer, its channel
// too. It reports whether the values of the source changed and whether it wrote the entry (a list
// number alone is written without counting as a change: an entry of migration 00108 has none yet).
func (s *Service) syncKnown(ctx context.Context, q *liveq.Queries, c liveq.ListLiveSourceEntriesForSyncRow, e m3u.Entry, groupID int64) (changed, written bool, err error) {
	unplayable := sql.NullString{}
	if e.DRM {
		unplayable = sql.NullString{String: model.LiveUnplayableDRM, Valid: true}
	}
	if !c.MissingSince.Valid && c.ChannelUnplayable.Valid && c.ChannelUnplayable.String != model.LiveUnplayableDRM {
		unplayable = c.ChannelUnplayable // what a reception found stays until it plays again
	}
	changed, logoChanged := s.entryChanged(c, e, groupID)
	channelChanged := c.ChannelID.Valid && (changed || c.ChannelUnplayable != unplayable)
	if !changed && !channelChanged && c.ListNumber == listNumber(e) {
		return false, false, nil
	}
	p, err := s.channelParams(e)
	if err != nil {
		return false, false, err
	}
	d := deriveFromName(e.Name)
	if err := q.UpdateLiveSourceEntry(ctx, liveq.UpdateLiveSourceEntryParams{SourceGroupID: groupID, Name: e.Name, TvgID: p.TvgID,
		TvgName: p.TvgName, ListNumber: listNumber(e), LogoUrlEnc: p.LogoUrlEnc, HttpUserAgent: p.HttpUserAgent,
		HttpReferrer: p.HttpReferrer, StreamUrlEnc: p.StreamUrlEnc, Drm: boolInt(e.DRM), Prefix: d.prefix, Quality: d.quality,
		Backup: boolInt(d.backup), Derived: deriveVersion, ID: c.ID}); err != nil {
		return false, false, fmt.Errorf("update entry: %w", err)
	}
	if channelChanged {
		if err := q.UpdateLiveListChannel(ctx, liveq.UpdateLiveListChannelParams{Name: e.Name, TvgID: p.TvgID, TvgName: p.TvgName,
			GroupTitle: p.GroupTitle, LogoUrlEnc: p.LogoUrlEnc, HttpUserAgent: p.HttpUserAgent, HttpReferrer: p.HttpReferrer, StreamUrlEnc: p.StreamUrlEnc,
			Unplayable: unplayable, LogoChanged: boolInt(logoChanged), ID: c.ChannelID.Int64}); err != nil {
			return false, false, fmt.Errorf("update channel: %w", err)
		}
	}
	return changed || channelChanged, true, nil
}

// afterSync queues, after the commit of a sync that brought channels into the offer, the load of
// every programme source, one job each (20.3.5 «Danach»; the idempotency key of a source keeps one
// waiting job). The logo job follows from the deferred queueLogos of the caller, so the programme
// data do not wait for the logos. Without a queue (tests) nothing is loaded.
func (s *Service) afterSync(ctx context.Context, res model.LiveSyncResult) {
	if res.Offered == 0 || s.o.queue == nil {
		return
	}
	rows, err := liveq.New(s.db.Read).ListLiveGuideSources(ctx)
	if err != nil {
		s.log.WarnContext(ctx, "live programme loads not queued", "err", err)
		return
	}
	for _, r := range rows {
		if _, err := enqueueEpgLoad(ctx, s.o.queue, sourcesSyncPriority+1, false, r.ID); err != nil {
			s.log.WarnContext(ctx, "live programme load not queued", "source_id", r.ID, "err", err)
		}
	}
}

// listNumber is the number the list gives an entry, NULL for none.
func listNumber(e m3u.Entry) sql.NullInt64 {
	return sql.NullInt64{Int64: int64(e.Number), Valid: e.Number > 0}
}

// syncReport collects the parts of model.LiveSyncReport during a sync.
type syncReport struct {
	newChosen, newMarked, newOther, newGroups, missing reportPart
}

// reportPart counts entries and keeps the titles of their groups in the order they come.
type reportPart struct {
	channels int
	titles   []string
	seen     map[string]bool
}

func (p *reportPart) add(title string) {
	p.channels++
	if p.seen == nil {
		p.seen = map[string]bool{}
	}
	if !p.seen[title] {
		p.seen[title] = true
		p.titles = append(p.titles, title)
	}
}

// reportTitles is the most titles a part names (plan 20.3.4).
const reportTitles = 3

func (p *reportPart) out() *model.LiveSyncPart {
	if p.channels == 0 {
		return nil
	}
	shown := p.titles[:min(len(p.titles), reportTitles)]
	return &model.LiveSyncPart{Channels: p.channels, Groups: append([]string{}, shown...), MoreGroups: len(p.titles) - len(shown)}
}

func (r *syncReport) out(at time.Time, scheduled bool) model.LiveSyncReport {
	return model.LiveSyncReport{At: at.UTC(), Scheduled: scheduled, NewChosen: r.newChosen.out(), NewMarked: r.newMarked.out(),
		NewOther: r.newOther.out(), NewGroups: r.newGroups.out(), Missing: r.missing.out()}
}

// stableKeys returns the stable key of every entry (9.3): the tvg-id where it is unique in the
// list, else name and group; a key that repeats gets its rank.
func stableKeys(entries []m3u.Entry) []string {
	ids := map[string]int{}
	for _, e := range entries {
		if e.TvgID != "" {
			ids[e.TvgID]++
		}
	}
	keys := make([]string, len(entries))
	used := map[string]int{}
	for i, e := range entries {
		k := "name:" + e.Name + "\x1f" + e.Group
		if e.TvgID != "" && ids[e.TvgID] == 1 {
			k = "id:" + e.TvgID
		}
		used[k]++
		if used[k] > 1 {
			k += "#" + strconv.Itoa(used[k])
		}
		keys[i] = k
	}
	return keys
}

// deleteMissing removes the entries and channels missing in their source for 14 days (9.3); an
// entry takes its channel along (entry_id ON DELETE CASCADE), a group of a source whose entries all
// go takes them along, and a channel stored without an entry goes by its own mark. It returns how
// the sources whose rows went; list_version of each but self (0 for none; the sync of self raises
// its own) goes up here, so a draft of its channel list gets the 409.
func deleteMissing(ctx context.Context, q *liveq.Queries, now time.Time, self int64) ([]int64, error) {
	before := sql.NullInt64{Int64: now.Add(-missingKeep).UnixMilli(), Valid: true}
	sources, err := q.ListLiveSourcesMissingBefore(ctx, before)
	if err != nil {
		return nil, fmt.Errorf("sources with missing rows: %w", err)
	}
	if len(sources) == 0 {
		return nil, nil
	}
	groups, err := q.DeleteLiveSourceGroupsMissingBefore(ctx, before)
	if err != nil {
		return nil, fmt.Errorf("remove missing source groups: %w", err)
	}
	entries, err := q.DeleteLiveSourceEntriesMissingBefore(ctx, before)
	if err != nil {
		return nil, fmt.Errorf("remove missing entries: %w", err)
	}
	channels, err := q.DeleteLiveChannelsMissingBefore(ctx, before)
	if err != nil {
		return nil, fmt.Errorf("remove missing: %w", err)
	}
	if groups+entries+channels == 0 {
		return nil, nil
	}
	for _, id := range sources {
		if id == self {
			continue // FinishLiveSourceSync raises it
		}
		if err := q.BumpLiveSourceListVersion(ctx, id); err != nil {
			return nil, fmt.Errorf("list version: %w", err)
		}
	}
	return sources, nil
}

// channelParams returns the sealed values of an entry.
func (s *Service) channelParams(e m3u.Entry) (liveq.InsertLiveListChannelParams, error) {
	stream, err := s.keys.Encrypt(e.URL)
	if err != nil {
		return liveq.InsertLiveListChannelParams{}, fmt.Errorf("seal address: %w", err)
	}
	p := liveq.InsertLiveListChannelParams{Name: e.Name, StreamUrlEnc: stream, TvgID: nullString(e.TvgID), TvgName: nullString(e.TvgName),
		GroupTitle: nullString(e.Group), HttpUserAgent: nullString(e.UserAgent), HttpReferrer: nullString(e.Referrer)}
	if e.Logo != "" {
		logo, err := s.keys.Encrypt(e.Logo)
		if err != nil {
			return liveq.InsertLiveListChannelParams{}, fmt.Errorf("seal logo: %w", err)
		}
		p.LogoUrlEnc = nullString(logo)
	}
	return p, nil
}

// entryChanged reports whether the list changes the values of the source of a stored entry (its
// group in the source included; a missing entry that comes back changes) and whether it brings
// another logo address (the logo is fetched again, 10.3).
func (s *Service) entryChanged(c liveq.ListLiveSourceEntriesForSyncRow, e m3u.Entry, groupID int64) (changed, logoChanged bool) {
	logo := ""
	if c.LogoUrlEnc.Valid {
		var err error
		if logo, err = s.keys.Decrypt(c.LogoUrlEnc.String); err != nil {
			return true, true // an unreadable address is replaced by the list's
		}
	}
	logoChanged = logo != e.Logo
	if logoChanged || c.MissingSince.Valid || c.Name != e.Name || c.TvgID.String != e.TvgID || c.TvgName.String != e.TvgName ||
		c.SourceGroupID != groupID || c.HttpUserAgent.String != e.UserAgent || c.HttpReferrer.String != e.Referrer ||
		(c.Drm == 1) != e.DRM {
		return true, logoChanged
	}
	stream, err := s.keys.Decrypt(c.StreamUrlEnc)
	if err != nil {
		return true, false // as above
	}
	return stream != e.URL, false
}

// pruneMissing removes channels missing in their source for 14 days (9.3); once a day.
func (s *Service) pruneMissing(ctx context.Context) {
	var purged []int64
	err := s.tx(ctx, func(q *liveq.Queries) error {
		var err error
		purged, err = deleteMissing(ctx, q, s.now(), 0)
		return err
	})
	if err != nil {
		s.log.WarnContext(ctx, "live remove missing channels", "err", err)
		return
	}
	if len(purged) > 0 {
		if err := s.reload(ctx); err != nil {
			s.log.WarnContext(ctx, "live reload", "err", err)
		}
	}
}

func nullString(v string) sql.NullString { return sql.NullString{String: v, Valid: v != ""} }

// decodeGroups reads the JSON array of disabled groups.
func decodeGroups(raw string) []string {
	var groups []string
	if err := json.Unmarshal([]byte(raw), &groups); err != nil {
		return nil
	}
	return groups
}
