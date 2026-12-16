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
	err = s.tx(ctx, func(q *liveq.Queries) error {
		src, err := q.InsertLiveSourceFull(ctx, liveq.InsertLiveSourceFullParams{Kind: model.LiveSourceList, Name: name,
			Now: s.now().UnixMilli()})
		if err != nil {
			return fmt.Errorf("insert source: %w", err)
		}
		id = src.ID
		_, err = s.syncLocked(ctx, q, id, false, l, nil, true)
		return err
	})
	if err != nil {
		return model.LiveSource{}, err
	}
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
		res, err = s.syncLocked(ctx, q, sourceID, true, l, nil, in.Force)
		return err
	})
	if err != nil {
		return model.LiveSyncResult{}, err
	}
	return res, s.reloadAdopting(ctx, sourceID)
}

// RefreshSource answers refreshLiveSource: the list of the source is fetched through a slot of its
// login and synced (9.3). A single address and a list from a file have nothing to sync (409
// not_syncable).
func (s *Service) RefreshSource(ctx context.Context, sourceID int64, force bool) (model.LiveSyncResult, error) {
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
		return s.syncXtream(ctx, src, nil, force)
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
			res, err = s.syncLocked(ctx, q, sourceID, true, l, nil, force)
			return err
		})
	})
	var pe *model.LiveProbeError
	if errors.As(err, &pe) && answeredNoList(pe.Code) {
		// The address answered, but with no list (a web page, other data): the protection rule
		// refuses it and the old state stays (K31-F-04).
		err = s.tx(ctx, func(q *liveq.Queries) error {
			var err error
			res, err = s.syncLocked(ctx, q, sourceID, true, nil, nil, force)
			return err
		})
	}
	if err != nil {
		s.markSync(ctx, sourceID, model.LiveSyncFailed)
		return model.LiveSyncResult{}, err
	}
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

// syncLocked brings the channels of a source in line with a list by their stable keys (9.3),
// inside the transaction of q. l nil means the answer was no list. Every entry is written to the
// channel list of the source (live_source_entries, package 14.1) and, until package 14.2, also
// stays or comes in as a channel; new channels of a group that is not chosen come in off. With protect (an existing source) the protection rule refuses an empty
// list, no list, a list that ends inside an entry and one with less than half of the channels so
// far; the old state stays. force takes such a list anyway, never an answer that is no list.
// keys are the stable keys of the entries (an Xtream login's stream_id); nil takes those of a list.
func (s *Service) syncLocked(ctx context.Context, q *liveq.Queries, sourceID int64, protect bool, l *m3u.List, keys []string, force bool) (model.LiveSyncResult, error) {
	now := s.now()
	existing, err := q.ListLiveSourceChannels(ctx, sourceID)
	if err != nil {
		return model.LiveSyncResult{}, fmt.Errorf("list channels: %w", err)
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
	if refused != "" && protect && (!force || l == nil) {
		if err := result(model.LiveSyncRefused); err != nil {
			return model.LiveSyncResult{}, fmt.Errorf("sync state: %w", err)
		}
		return model.LiveSyncResult{Refused: refused}, nil
	}
	if l == nil {
		return model.LiveSyncResult{}, &model.LiveProbeError{Code: model.LiveProbeNotTVData}
	}

	byKey := make(map[string]liveq.ListLiveSourceChannelsRow, len(existing))
	for _, c := range existing {
		byKey[c.SourceKey] = c
	}
	numbers, err := q.ListLiveChannelNumbers(ctx)
	if err != nil {
		return model.LiveSyncResult{}, fmt.Errorf("list numbers: %w", err)
	}
	// A new channel without a free number of its own goes behind the last channel (9.3); past
	// m3u.MaxNumber it takes the lowest free number from 1, so one channel at 99999 does not stop
	// every later sync.
	taken := make(map[int]bool, len(numbers))
	next, low := 1, 1
	for _, n := range numbers {
		taken[int(n.Int64)] = true
		next = max(next, int(n.Int64)+1)
	}
	for _, e := range l.Entries {
		next = max(next, e.Number+1)
	}
	var res model.LiveSyncResult
	seen := map[int64]bool{}
	groups := newSourceGroups(q, sourceID, now.UnixMilli())
	if err := groups.load(ctx); err != nil {
		return model.LiveSyncResult{}, err
	}
	isList := keys == nil
	if isList {
		keys = stableKeys(l.Entries)
	}
	for i, key := range keys {
		e := l.Entries[i]
		unplayable := sql.NullString{}
		if e.DRM {
			unplayable = sql.NullString{String: model.LiveUnplayableDRM, Valid: true}
		}
		sg, err := groups.entryGroup(ctx, e.Group)
		if err != nil {
			return model.LiveSyncResult{}, err
		}
		if c, ok := byKey[key]; ok {
			seen[c.ID] = true
			if !c.MissingSince.Valid && c.Unplayable.Valid && c.Unplayable.String != model.LiveUnplayableDRM {
				unplayable = c.Unplayable // what a reception found stays until it plays again
			}
			changed, logoChanged, err := s.channelChanged(c, e, unplayable)
			if err != nil {
				return model.LiveSyncResult{}, err
			}
			if !changed && c.EntryID.Valid {
				continue
			}
			p, err := s.channelParams(e)
			if err != nil {
				return model.LiveSyncResult{}, err
			}
			entry, err := q.UpsertLiveSourceEntry(ctx, entryParams(sourceID, key, sg.ID, e, p, now.UnixMilli()))
			if err != nil {
				return model.LiveSyncResult{}, fmt.Errorf("store entry: %w", err)
			}
			if !c.EntryID.Valid {
				if err := q.SetLiveChannelEntry(ctx, liveq.SetLiveChannelEntryParams{EntryID: sql.NullInt64{Int64: entry, Valid: true}, ID: c.ID}); err != nil {
					return model.LiveSyncResult{}, fmt.Errorf("link entry: %w", err)
				}
			}
			if !changed {
				continue
			}
			res.Changed++
			if err := q.UpdateLiveListChannel(ctx, liveq.UpdateLiveListChannelParams{Name: e.Name, TvgID: p.TvgID, TvgName: p.TvgName,
				GroupTitle: p.GroupTitle, LogoUrlEnc: p.LogoUrlEnc, HttpUserAgent: p.HttpUserAgent, HttpReferrer: p.HttpReferrer, StreamUrlEnc: p.StreamUrlEnc,
				Unplayable: unplayable, LogoChanged: boolInt(logoChanged), ID: c.ID}); err != nil {
				return model.LiveSyncResult{}, fmt.Errorf("update channel: %w", err)
			}
			continue
		}
		number := e.Number
		if number == 0 || taken[number] {
			for next <= m3u.MaxNumber && taken[next] {
				next++
			}
			for next > m3u.MaxNumber && low <= m3u.MaxNumber && taken[low] {
				low++
			}
			number = next
			if next > m3u.MaxNumber {
				number = low
			}
		}
		if number > m3u.MaxNumber {
			return model.LiveSyncResult{}, (&model.ValidationError{}).Add("file", "too_large")
		}
		taken[number] = true
		p, err := s.channelParams(e)
		if err != nil {
			return model.LiveSyncResult{}, err
		}
		entry, err := q.UpsertLiveSourceEntry(ctx, entryParams(sourceID, key, sg.ID, e, p, now.UnixMilli()))
		if err != nil {
			return model.LiveSyncResult{}, fmt.Errorf("store entry: %w", err)
		}
		p.SourceID, p.SourceKey, p.Number, p.Now, p.Unplayable = sourceID, key, sql.NullInt64{Int64: int64(number), Valid: true}, now.UnixMilli(), unplayable
		p.EntryID = sql.NullInt64{Int64: entry, Valid: true}
		p.Enabled = 1
		if e.DRM || sg.Chosen == 0 {
			p.Enabled = 0
		}
		id, err := q.InsertLiveListChannel(ctx, p)
		if err != nil {
			return model.LiveSyncResult{}, fmt.Errorf("insert channel: %w", err)
		}
		// Only a new channel gets a group (D4): the one made for its group in the source; the
		// groups of a channel the sync knows stay as the administrator left them (K31-F-03).
		group, err := groups.of(ctx, sg)
		if err != nil {
			return model.LiveSyncResult{}, err
		}
		if group != 0 {
			if _, err := q.AddLiveChannelsToGroup(ctx, liveq.AddLiveChannelsToGroupParams{GroupID: group, ChannelIds: []int64{id}}); err != nil {
				return model.LiveSyncResult{}, fmt.Errorf("group of channel: %w", err)
			}
		}
		res.Added++
	}
	var gone, goneEntries []int64
	for _, c := range existing {
		if !seen[c.ID] && !c.MissingSince.Valid {
			gone = append(gone, c.ID)
			if c.EntryID.Valid {
				goneEntries = append(goneEntries, c.EntryID.Int64)
			}
		}
	}
	missingAt := sql.NullInt64{Int64: now.UnixMilli(), Valid: true}
	for part := range slices.Chunk(gone, bulkMax) { // within the bound of SQL variables
		if err := q.MarkLiveChannelsMissing(ctx, liveq.MarkLiveChannelsMissingParams{Now: missingAt, Ids: part}); err != nil {
			return model.LiveSyncResult{}, fmt.Errorf("mark missing: %w", err)
		}
	}
	for part := range slices.Chunk(goneEntries, bulkMax) {
		if err := q.MarkLiveSourceEntriesMissing(ctx, liveq.MarkLiveSourceEntriesMissingParams{Now: missingAt, Ids: part}); err != nil {
			return model.LiveSyncResult{}, fmt.Errorf("mark entries missing: %w", err)
		}
	}
	res.Missing = len(gone)
	if _, err := deleteMissing(ctx, q, now); err != nil {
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
	return res, nil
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

// entryParams returns the values of an entry of the channel list: the sealed values of its channel
// (p, channelParams), its list number and what is derived from its name.
func entryParams(sourceID int64, key string, groupID int64, e m3u.Entry, p liveq.InsertLiveListChannelParams, now int64) liveq.UpsertLiveSourceEntryParams {
	d := deriveFromName(e.Name)
	return liveq.UpsertLiveSourceEntryParams{SourceID: sourceID, SourceKey: key, SourceGroupID: groupID, Name: e.Name,
		TvgID: p.TvgID, TvgName: p.TvgName, ListNumber: sql.NullInt64{Int64: int64(e.Number), Valid: e.Number > 0},
		LogoUrlEnc: p.LogoUrlEnc, HttpUserAgent: p.HttpUserAgent, HttpReferrer: p.HttpReferrer, StreamUrlEnc: p.StreamUrlEnc,
		Drm: boolInt(e.DRM), Prefix: d.prefix, Quality: d.quality, Backup: boolInt(d.backup), Derived: deriveVersion, Now: now}
}

// deleteMissing removes the entries and channels missing in their source for 14 days (9.3); an
// entry takes its channel along (entry_id ON DELETE CASCADE), and a channel stored without an entry
// goes by its own mark. It returns how many rows went.
func deleteMissing(ctx context.Context, q *liveq.Queries, now time.Time) (int64, error) {
	before := sql.NullInt64{Int64: now.Add(-missingKeep).UnixMilli(), Valid: true}
	entries, err := q.DeleteLiveSourceEntriesMissingBefore(ctx, before)
	if err != nil {
		return 0, fmt.Errorf("remove missing entries: %w", err)
	}
	channels, err := q.DeleteLiveChannelsMissingBefore(ctx, before)
	if err != nil {
		return 0, fmt.Errorf("remove missing: %w", err)
	}
	return entries + channels, nil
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

// channelChanged reports whether an entry changes the stored channel and whether it brings
// another logo address (the logo is fetched again, 10.3).
func (s *Service) channelChanged(c liveq.ListLiveSourceChannelsRow, e m3u.Entry, unplayable sql.NullString) (changed, logoChanged bool, err error) {
	logo := ""
	if c.LogoUrlEnc.Valid {
		if logo, err = s.keys.Decrypt(c.LogoUrlEnc.String); err != nil {
			return true, true, nil //nolint:nilerr // an unreadable address is replaced by the list's
		}
	}
	logoChanged = logo != e.Logo
	if logoChanged || c.MissingSince.Valid || c.Name != e.Name || c.TvgID.String != e.TvgID || c.TvgName.String != e.TvgName ||
		c.GroupTitle.String != e.Group ||
		c.HttpUserAgent.String != e.UserAgent || c.HttpReferrer.String != e.Referrer || c.Unplayable != unplayable {
		return true, logoChanged, nil
	}
	stream, err := s.keys.Decrypt(c.StreamUrlEnc)
	if err != nil {
		return true, false, nil //nolint:nilerr // as above
	}
	return stream != e.URL, false, nil
}

// pruneMissing removes channels missing in their source for 14 days (9.3); once a day.
func (s *Service) pruneMissing(ctx context.Context) {
	var n int64
	err := s.tx(ctx, func(q *liveq.Queries) error {
		var err error
		n, err = deleteMissing(ctx, q, s.now())
		return err
	})
	if err != nil {
		s.log.WarnContext(ctx, "live remove missing channels", "err", err)
		return
	}
	if n > 0 {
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
