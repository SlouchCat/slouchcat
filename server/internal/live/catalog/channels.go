package catalog

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The administration of channels (LA-05, LA-06; 07 7.2, 10.4; 08 3.8).

const (
	channelPageDefault = 100
	channelPageMax     = 500
)

// Categories is the fixed list of E-28-18 (a).
var Categories = []string{"general", "news", "sports", "movies_series", "documentary", "kids", "music", "culture",
	"regional", "entertainment", "other"}

type channelView struct {
	row        liveq.ListAdminLiveChannelRowsRow
	streams    []liveq.ListAdminLiveChannelStreamsRow
	categories []string
	groupIDs   []int64 // every group of the channel in the order of the groups
	status     string
	since      time.Time
	health     string  // of its entries (model.LiveHealthOf, model.LiveSourcesOff), whatever the status
	blocked    int     // the entries that count and are model.LiveStreamBlocked
	noAccess   []int64 // the sources whose access is not there
}

// decides is the source entry that decides the health of the channel, nil when none counts: present,
// of a source that is on and whose access is there (model.LiveHealthOf). It sets health and blocked;
// health is source_off when every present entry belongs to a source that is off (model.LiveSourcesOff).
func (v *channelView) decides() *liveq.ListAdminLiveChannelStreamsRow {
	var counted []*liveq.ListAdminLiveChannelStreamsRow
	var states []string
	for i := range v.streams {
		st := &v.streams[i]
		if !st.MissingSince.Valid && st.SourceEnabled == 1 && st.NoValue == 0 && !slices.Contains(v.noAccess, st.SourceID) {
			counted = append(counted, st)
			states = append(states, st.State)
		}
	}
	present, on := 0, 0
	for _, st := range v.streams {
		if !st.MissingSince.Valid {
			present++
			on += int(st.SourceEnabled)
		}
	}
	i := 0
	v.health, i, v.blocked = model.LiveHealthOf(states)
	if model.LiveSourcesOff(present, on) {
		v.health = model.LiveHealthSourceOff
	}
	if i < 0 {
		return nil
	}
	return counted[i]
}

// first is the first present source entry, else the first one.
func (v *channelView) first() *liveq.ListAdminLiveChannelStreamsRow {
	for i := range v.streams {
		if !v.streams[i].MissingSince.Valid {
			return &v.streams[i]
		}
	}
	if len(v.streams) > 0 {
		return &v.streams[0]
	}
	return nil
}

func (v *channelView) groups() []string {
	var out []string
	for _, s := range v.streams {
		if g := s.GroupInSource.String; g != "" && !slices.Contains(out, g) {
			out = append(out, g)
		}
	}
	return out
}

// classify sets the status of LA-05 (contract AdminLiveChannelStatus).
func (v *channelView) classify() {
	r := v.row
	f := v.decides()
	switch {
	case r.MissingSince.Valid:
		v.status, v.since = "missing", msTime(r.MissingSince)
	case len(v.streams) == 0:
		v.status = "no_source"
	case r.Enabled == 0 && r.DisabledAt.Int64 == r.CreatedAt:
		v.status, v.since = "new", msTime(r.DisabledAt) // came disabled from the import (new_enabled off)
	case r.Enabled == 0:
		v.status, v.since = "inactive", msTime(r.DisabledAt)
	case v.health == model.LiveHealthSourceOff:
		v.status = model.LiveHealthSourceOff
	case v.health == model.LiveHealthDisturbed || v.health == model.LiveHealthNotPermitted:
		v.status, v.since = v.health, time.UnixMilli(f.StateSince)
	default:
		v.status = "available"
	}
}

func (s *Service) channelViews(ctx context.Context) ([]*channelView, error) {
	rows, err := s.read.ListAdminLiveChannelRows(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live channels: %w", err)
	}
	streams, err := s.read.ListAdminLiveChannelStreams(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live streams: %w", err)
	}
	cats, err := s.read.ListAllLiveChannelCategories(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live categories: %w", err)
	}
	noAccess, err := s.SourcesWithoutAccess(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]*channelView, len(rows))
	views := make([]*channelView, len(rows))
	for i, r := range rows {
		views[i] = &channelView{row: r, noAccess: noAccess}
		byID[r.ID] = views[i]
	}
	for _, st := range streams {
		if v := byID[st.ChannelID]; v != nil {
			v.streams = append(v.streams, st)
		}
	}
	for _, c := range cats {
		if v := byID[c.ChannelID]; v != nil {
			v.categories = append(v.categories, c.Category)
		}
	}
	members, err := s.read.ListAllLiveGroupMemberships(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live group memberships: %w", err)
	}
	for _, m := range members {
		if v := byID[m.ChannelID]; v != nil {
			v.groupIDs = append(v.groupIDs, m.GroupID)
		}
	}
	for _, v := range views {
		v.classify()
	}
	return views, nil
}

// AdminChannels is the table of LA-05 (listAdminLiveChannels) for 10'000 channels.
func (s *Service) AdminChannels(ctx context.Context, q model.AdminLiveChannelQuery) (model.AdminLiveChannelPage, error) {
	views, err := s.channelViews(ctx)
	if err != nil {
		return model.AdminLiveChannelPage{}, err
	}
	page := model.AdminLiveChannelPage{ByStatus: map[string]int{}, All: len(views), Offset: max(q.Offset, 0)}
	needle := nameNorm(q.Q)
	var hits []*channelView
	for _, v := range views {
		page.ByStatus[v.status]++
		if v.row.Enabled == 1 && !v.row.MissingSince.Valid {
			page.Active++
		}
		if matchChannel(v, q, needle) {
			hits = append(hits, v)
		}
	}
	sortChannels(hits, q.Sort)
	page.Total = len(hits)
	limit := q.Limit
	if limit <= 0 {
		limit = channelPageDefault
	}
	limit = min(limit, channelPageMax)
	for i := page.Offset; i < len(hits) && i < page.Offset+limit; i++ {
		page.Items = append(page.Items, rowModel(hits[i]))
	}
	return page, nil
}

func matchChannel(v *channelView, q model.AdminLiveChannelQuery, needle string) bool {
	r := v.row
	if len(q.Statuses) > 0 && !slices.Contains(q.Statuses, v.status) {
		return false
	}
	if len(q.SourceIDs) > 0 && !slices.ContainsFunc(v.streams, func(s liveq.ListAdminLiveChannelStreamsRow) bool { return slices.Contains(q.SourceIDs, s.SourceID) }) {
		return false
	}
	if q.Group != "" && !slices.Contains(v.groups(), q.Group) {
		return false
	}
	if len(q.GroupIDs) > 0 && !slices.ContainsFunc(v.groupIDs, func(g int64) bool { return slices.Contains(q.GroupIDs, g) }) {
		return false
	}
	if len(q.Countries) > 0 && !slices.Contains(q.Countries, r.Country.String) {
		return false
	}
	if len(q.Languages) > 0 && !slices.Contains(q.Languages, r.Language.String) {
		return false
	}
	if len(q.Categories) > 0 && !slices.ContainsFunc(v.categories, func(c string) bool { return slices.Contains(q.Categories, c) }) {
		return false
	}
	if len(q.Strategies) > 0 && !matchStrategy(r.Strategy, q.Strategies) {
		return false
	}
	if needle == "" {
		return true
	}
	if strings.Contains(nameNorm(r.Name), needle) || (r.Number.Valid && fmt.Sprint(r.Number.Int64) == strings.TrimSpace(q.Q)) {
		return true
	}
	return slices.ContainsFunc(v.streams, func(s liveq.ListAdminLiveChannelStreamsRow) bool {
		return strings.Contains(nameNorm(s.NameInSource), needle)
	})
}

// matchStrategy: the filter strategy of LA-05 and LA-09 «Ausnahmen je Sender» (stage 3): default
// keeps the channels that follow the default, custom every exception, a strategy its channels.
func matchStrategy(st sql.NullString, filter []string) bool {
	return slices.ContainsFunc(filter, func(f string) bool {
		switch f {
		case model.LiveStrategyDefault:
			return !st.Valid
		case model.LiveStrategyCustom:
			return st.Valid
		}
		return st.Valid && st.String == f
	})
}

// strategyOf is the strategy of a channel in the contract: LiveStrategyDefault for «Standard».
func strategyOf(st sql.NullString) string {
	if !st.Valid {
		return model.LiveStrategyDefault
	}
	return st.String
}

// sortChannels: by number (channels without one after, by name; E-28-17 (A)), by name or by
// status.
func sortChannels(vs []*channelView, by string) {
	byName := func(a, b *channelView) int {
		return cmp.Or(cmp.Compare(a.row.SortKey, b.row.SortKey), cmp.Compare(a.row.ID, b.row.ID))
	}
	slices.SortStableFunc(vs, func(a, b *channelView) int {
		switch by {
		case "name":
			return byName(a, b)
		case "status":
			return cmp.Or(cmp.Compare(a.status, b.status), byName(a, b))
		}
		switch {
		case a.row.Number.Valid && b.row.Number.Valid:
			return cmp.Compare(a.row.Number.Int64, b.row.Number.Int64)
		case a.row.Number.Valid:
			return -1
		case b.row.Number.Valid:
			return 1
		}
		return byName(a, b)
	})
}

func rowModel(v *channelView) model.AdminLiveChannelRow {
	r := v.row
	m := model.AdminLiveChannelRow{ID: r.ID, Number: int(r.Number.Int64), Name: r.Name, LogoHash: logoHash(r.LogoState, r.LogoHash),
		GroupNames: v.groups(), Country: r.Country.String, Language: r.Language.String, Categories: v.categories,
		StreamCount: len(v.streams), Enabled: r.Enabled == 1, Status: v.status, StatusSince: v.since,
		GroupIDs: nonNil(v.groupIDs), Strategy: strategyOf(r.Strategy), ScheduleID: r.ScheduleID.Int64,
		NotPermittedStreams: v.blocked}
	if f := v.first(); f != nil {
		m.SourceName = f.SourceName
	}
	// A blocked entry is never connected, so its source is never the active one.
	if f := v.decides(); f != nil && f.State != model.LiveStreamBlocked {
		m.ActiveSourceName = f.SourceName
	}
	return m
}

// nonNil returns ids, an empty slice for none: the field is present on a server with groups.
func nonNil(ids []int64) []int64 {
	if ids == nil {
		return []int64{}
	}
	return ids
}

func logoHash(state string, h sql.NullString) string {
	if state == "ok" || state == "queued" {
		return h.String
	}
	return ""
}

// AdminChannel returns every detail of a channel (getAdminLiveChannel, LA-06).
func (s *Service) AdminChannel(ctx context.Context, channelID int64) (model.AdminLiveChannel, error) {
	c, err := s.read.GetLiveChannel(ctx, channelID)
	if err != nil {
		return model.AdminLiveChannel{}, notFound(err)
	}
	streams, err := s.read.ListLiveChannelStreamsAdmin(ctx, channelID)
	if err != nil {
		return model.AdminLiveChannel{}, fmt.Errorf("list live channel streams: %w", err)
	}
	cats, err := s.read.ListLiveChannelCategories(ctx, channelID)
	if err != nil {
		return model.AdminLiveChannel{}, fmt.Errorf("list live channel categories: %w", err)
	}
	locks, err := s.read.ListLiveChannelLocks(ctx, channelID)
	if err != nil {
		return model.AdminLiveChannel{}, fmt.Errorf("list live channel locks: %w", err)
	}
	favs, err := s.read.CountLiveChannelFavorites(ctx, channelID)
	if err != nil {
		return model.AdminLiveChannel{}, fmt.Errorf("count live favourites: %w", err)
	}
	rules, err := s.read.CountLiveChannelRules(ctx, sql.NullInt64{Int64: channelID, Valid: true})
	if err != nil {
		return model.AdminLiveChannel{}, fmt.Errorf("count live recording rules: %w", err)
	}
	groupIDs, err := s.read.ListLiveChannelGroupIDs(ctx, channelID)
	if err != nil {
		return model.AdminLiveChannel{}, fmt.Errorf("list live channel groups: %w", err)
	}
	v := &channelView{row: liveq.ListAdminLiveChannelRowsRow{ID: c.ID, Name: c.Name, SortKey: c.SortKey, Number: c.Number,
		Country: c.Country, Language: c.Language, Enabled: c.Enabled, DisabledAt: c.DisabledAt, MissingSince: c.MissingSince,
		LogoHash: c.LogoHash, LogoState: c.LogoState, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt, Strategy: c.Strategy,
		ScheduleID: c.ScheduleID}, categories: cats}
	if v.noAccess, err = s.SourcesWithoutAccess(ctx); err != nil {
		return model.AdminLiveChannel{}, err
	}
	for _, st := range streams {
		v.streams = append(v.streams, liveq.ListAdminLiveChannelStreamsRow{ID: st.ID, ChannelID: st.ChannelID, SourceID: st.SourceID,
			Rank: st.Rank, NameInSource: st.NameInSource, GroupInSource: st.GroupInSource, Site: st.Site, Scheme: st.Scheme,
			Format: st.Format, State: st.State, StateSince: st.StateSince, LastError: st.LastError, MissingSince: st.MissingSince,
			SourceName: st.SourceName, SourceEnabled: st.SourceEnabled, NoValue: st.NoValue})
	}
	v.classify()
	f, nr := int(favs), int(rules)
	out := model.AdminLiveChannel{
		LiveChannel: model.LiveChannel{ID: c.ID, Number: int(c.Number.Int64), Name: c.Name, Country: c.Country.String,
			Language: c.Language.String, Categories: cats, State: "unknown", NoAudio: c.NoAudio == 1, NoVideo: c.NoVideo == 1,
			LogoHash: logoHash(c.LogoState, c.LogoHash), GroupIDs: nonNil(groupIDs)},
		LogoMode: c.LogoMode, Enabled: c.Enabled == 1, DisabledAt: msTime(c.DisabledAt), Status: v.status, MissingSince: msTime(c.MissingSince),
		GroupNames: v.groups(), Locks: locks, Favorites: &f, Rules: &nr, Technical: technical(streams),
		Strategy: strategyOf(c.Strategy), ScheduleID: c.ScheduleID.Int64,
	}
	switch v.status {
	case model.LiveHealthDisturbed:
		out.State, out.DisturbedSince = v.health, v.since
	case model.LiveHealthNotPermitted, model.LiveHealthSourceOff, "available":
		out.State = v.health
	}
	if first := v.first(); first != nil {
		out.SourceName = first.SourceName
	}
	if s.running != nil {
		n := s.running.ChannelViewers(channelID)
		out.RunningViewers = &n
		if rr, ok := s.running.(RecordingRunning); ok {
			r := rr.ChannelRecordings(channelID)
			out.RunningRecordings = &r
		}
	}
	if out.EPG, err = s.channelEPG(ctx, channelID); err != nil {
		return model.AdminLiveChannel{}, err
	}
	for _, st := range streams {
		out.Streams = append(out.Streams, model.AdminLiveStream{ID: st.ID, Rank: int(st.Rank), SourceID: st.SourceID,
			SourceName: st.SourceName, NameInSource: st.NameInSource, Site: st.Site.String, Scheme: st.Scheme,
			Format: st.Format.String, State: st.State, StateSince: time.UnixMilli(st.StateSince), LastError: st.LastError.String,
			MissingSince: msTime(st.MissingSince)})
		if rr, ok := s.running.(RecordingRunning); ok {
			out.Streams[len(out.Streams)-1].OutOfStreamTracks = rr.StreamTracks(channelID, st.ID)
		}
	}
	return out, nil
}

// channelEPG is the EPG mapping of a channel as slouchcat.db has it (AdminLiveChannel.epg, LA-06
// «Programmdaten»; stage 2): nil without one. The names of the EPG channel, «Programmdaten bis»
// and the preview are in epg.db, which only package live/epg reads (listLiveEpgMappings).
func (s *Service) channelEPG(ctx context.Context, channelID int64) (*model.LiveEPGMappingState, error) {
	e, err := s.read.GetLiveChannelEPG(ctx, channelID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get live epg mapping: %w", err)
	}
	st := &model.LiveEPGMappingState{Mode: e.Mode, Reason: e.Reason.String, EPGSourceID: e.SourceID.Int64, SourceName: e.SourceName,
		XMLTVID: e.XmltvID.String, ShiftMinutes: int(e.ShiftMinutes), ShiftOrigin: e.ShiftOrigin, OrphanedSince: msTime(e.OrphanedSince)}
	if e.Mode != "none" && e.OrphanedSince.Valid {
		st.Mode = "orphaned"
	}
	return st, nil
}

// UpdateChannel changes a channel by hand (updateLiveChannel); every changed field of the list
// locks itself, so the import keeps it (07 7.2). Disabling ends nothing that runs (T-29).
func (s *Service) UpdateChannel(ctx context.Context, channelID int64, u model.LiveChannelUpdate) (model.AdminLiveChannel, error) {
	c, err := s.read.GetLiveChannel(ctx, channelID)
	if err != nil {
		return model.AdminLiveChannel{}, notFound(err)
	}
	now := s.nowMs()
	p := liveq.UpdateLiveChannelAdminParams{ID: channelID, Name: c.Name, NameNorm: c.NameNorm, SortKey: c.SortKey, Number: c.Number,
		Country: c.Country, Language: c.Language, Enabled: c.Enabled, DisabledAt: c.DisabledAt, NoAudio: c.NoAudio,
		NoVideo: c.NoVideo, LogoMode: c.LogoMode, LogoUrlEnc: c.LogoUrlEnc, LogoState: c.LogoState, Now: now}
	var verr *model.ValidationError
	lock, unlock := map[string]bool{}, map[string]bool{}
	setName := func(n string) {
		n = truncateRunes(n, maxChannelName)
		p.Name, p.NameNorm, p.SortKey = n, nameNorm(n), nameNorm(n)
	}
	switch {
	case u.ResetName:
		if n, err := s.read.FirstLiveChannelStreamName(ctx, channelID); err == nil {
			setName(n)
		}
		unlock["name"] = true
	case u.Name != nil:
		n := strings.TrimSpace(*u.Name)
		if l := utf8.RuneCountInString(n); l < 1 || l > maxChannelName || strings.ContainsFunc(n, isControl) {
			verr = verr.Add("name", "invalid")
		} else {
			setName(n)
			lock["name"] = true
		}
	}
	if u.Number != nil {
		switch n := *u.Number; {
		case n == 0:
			p.Number = sql.NullInt64{}
			lock["number"] = true
		case n < 1 || n > maxChannelNumber:
			verr = verr.Add("number", "out_of_range")
		default:
			taken, err := s.read.LiveChannelNumberTaken(ctx, liveq.LiveChannelNumberTakenParams{Number: sql.NullInt64{Int64: int64(n), Valid: true}, ChannelID: channelID})
			if err != nil {
				return model.AdminLiveChannel{}, fmt.Errorf("check live channel number: %w", err)
			}
			if taken {
				verr = verr.Add("number", "number_taken") // never overwritten silently (AK-L-055)
			} else {
				p.Number = sql.NullInt64{Int64: int64(n), Valid: true}
				lock["number"] = true
			}
		}
	}
	if u.Country != nil {
		v := strings.ToUpper(strings.TrimSpace(*u.Country))
		if v != "" && (len(v) != 2 || strings.ContainsFunc(v, func(r rune) bool { return r < 'A' || r > 'Z' })) {
			verr = verr.Add("country", "invalid")
		} else {
			p.Country, lock["country"] = nullString(v), true
		}
	}
	if u.Language != nil {
		v := strings.ToLower(strings.TrimSpace(*u.Language))
		if v != "" && (len(v) < 2 || len(v) > 3 || strings.ContainsFunc(v, func(r rune) bool { return r < 'a' || r > 'z' })) {
			verr = verr.Add("language", "invalid")
		} else {
			p.Language, lock["language"] = nullString(v), true
		}
	}
	var cats []string
	if u.Categories != nil {
		for _, cat := range *u.Categories {
			if !slices.Contains(Categories, cat) {
				verr = verr.Add("categories", "invalid")
			} else if !slices.Contains(cats, cat) {
				cats = append(cats, cat)
			}
		}
		lock["categories"] = true
	}
	enabledChanged := false
	if u.Enabled != nil && boolInt(*u.Enabled) != c.Enabled {
		enabledChanged = true
		p.Enabled = boolInt(*u.Enabled)
		if *u.Enabled {
			p.DisabledAt = sql.NullInt64{}
		} else {
			p.DisabledAt = sql.NullInt64{Int64: now, Valid: true}
		}
	}
	if u.NoAudio != nil {
		p.NoAudio = boolInt(*u.NoAudio)
	}
	if u.NoVideo != nil {
		p.NoVideo = boolInt(*u.NoVideo)
	}
	logoQueued := false
	if u.LogoMode != nil {
		switch *u.LogoMode {
		case "source":
			p.LogoMode, p.LogoUrlEnc, p.LogoState, logoQueued = "source", sql.NullString{}, "queued", true
			unlock["logo"] = true
		case "url":
			raw := ""
			if u.LogoURL != nil {
				raw = strings.TrimSpace(*u.LogoURL)
			}
			pu, fault := parseStreamURL(raw)
			switch {
			case raw == "" || fault != "" || len(raw) > maxURLLen:
				verr = verr.Add("logoUrl", "invalid")
			case s.local(pu.u.Hostname()):
				verr = verr.Add("logoUrl", codeLocalNotAllowed) // only public addresses (LA-06, SM-13)
			default:
				enc, err := s.seal(pu.u.String(), tableChannel, "logo_url_enc", channelID)
				if err != nil {
					return model.AdminLiveChannel{}, err
				}
				p.LogoMode, p.LogoUrlEnc, p.LogoState, logoQueued = "url", enc, "queued", true
				lock["logo"] = true
			}
		default:
			verr = verr.Add("logoMode", "invalid") // upload only through uploadLiveChannelLogo
		}
	}
	var groupIDs []int64
	if u.GroupIDs != nil {
		groupIDs = slices.Compact(slices.Sorted(slices.Values(*u.GroupIDs)))
		lock["groups"] = true
	}
	st, sched, stChanged, verr := channelStrategy(c, u, verr)
	if verr != nil {
		return model.AdminLiveChannel{}, verr
	}
	err = s.inTx(ctx, func(q *liveq.Queries) error {
		if err := q.UpdateLiveChannelAdmin(ctx, p); err != nil {
			return fmt.Errorf("update live channel: %w", err)
		}
		if stChanged {
			if err := setChannelStrategy(ctx, q, channelID, st, sched, now); err != nil {
				return err
			}
		}
		if u.Categories != nil {
			if err := q.DeleteLiveChannelCategories(ctx, channelID); err != nil {
				return fmt.Errorf("replace live categories: %w", err)
			}
			for _, cat := range cats {
				if err := q.InsertLiveChannelCategory(ctx, liveq.InsertLiveChannelCategoryParams{ChannelID: channelID, Category: cat}); err != nil {
					return fmt.Errorf("replace live categories: %w", err)
				}
			}
		}
		if u.GroupIDs != nil {
			if err := setChannelGroups(ctx, q, channelID, groupIDs); err != nil {
				return err
			}
		}
		for f := range lock {
			if err := q.LockLiveChannelField(ctx, liveq.LockLiveChannelFieldParams{ChannelID: channelID, Field: f, Now: now}); err != nil {
				return fmt.Errorf("lock live channel: %w", err)
			}
		}
		for f := range unlock {
			if err := q.UnlockLiveChannelField(ctx, liveq.UnlockLiveChannelFieldParams{ChannelID: channelID, Field: f}); err != nil {
				return fmt.Errorf("unlock live channel: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return model.AdminLiveChannel{}, err
	}
	if enabledChanged {
		s.tellChannel(ChannelChange{ChannelID: channelID, Enabled: p.Enabled == 1, Returned: p.Enabled == 1 && !c.MissingSince.Valid})
	}
	if stChanged {
		s.log.WarnContext(ctx, "live channel reception changed", "channel_id", channelID, "strategy", strategyOf(st),
			"schedule_id", sched.Int64)
		s.tellReception(ReceptionChange{Channels: []int64{channelID}})
	}
	if logoQueued && s.queue != nil {
		if _, err := s.queue.Enqueue(ctx, jobs.NewJob{Type: JobLogo, Priority: logoPriority, IdempotencyKey: JobLogo}); err != nil {
			s.log.Warn("queue live logos", "err", err)
		}
	}
	return s.AdminChannel(ctx, channelID)
}

// channelStrategies are the values of LiveChannelUpdate.Strategy and of set_strategy.
var channelStrategies = []string{model.LiveStrategyDefault, model.LiveStrategyOnDemand, model.LiveStrategyPermanent,
	model.LiveStrategyAutomatic, model.LiveStrategyScheduled}

// channelStrategy merges the strategy and the schedule of u with the channel (LA-06 «Empfang»,
// stage 3): default is NULL, scheduled needs a schedule (scheduleId required), every other
// strategy drops it; a schedule alone changes the schedule of a scheduled channel. Whether the
// schedule exists is checked in the transaction (setChannelStrategy).
func channelStrategy(c liveq.LiveChannel, u model.LiveChannelUpdate, verr *model.ValidationError) (sql.NullString, sql.NullInt64, bool, *model.ValidationError) {
	st, sched := c.Strategy, c.ScheduleID
	if u.Strategy == nil && u.ScheduleID == nil {
		return st, sched, false, verr
	}
	if u.Strategy != nil {
		if !slices.Contains(channelStrategies, *u.Strategy) {
			return st, sched, false, verr.Add("strategy", "invalid")
		}
		st = sql.NullString{String: *u.Strategy, Valid: *u.Strategy != model.LiveStrategyDefault}
	}
	if st.String != model.LiveStrategyScheduled || !st.Valid {
		if u.Strategy == nil { // a schedule for a channel that is not scheduled
			return st, sched, false, verr.Add("scheduleId", "invalid")
		}
		return st, sql.NullInt64{}, st != c.Strategy || c.ScheduleID.Valid, verr
	}
	if u.ScheduleID != nil {
		sched = sql.NullInt64{Int64: *u.ScheduleID, Valid: *u.ScheduleID > 0}
	}
	if !sched.Valid {
		return st, sched, false, verr.Add("scheduleId", "required")
	}
	return st, sched, st != c.Strategy || sched != c.ScheduleID, verr
}

// setChannelStrategy stores the strategy of one channel; an unknown schedule is a
// *model.ValidationError scheduleId not_found.
func setChannelStrategy(ctx context.Context, q *liveq.Queries, channelID int64, st sql.NullString, sched sql.NullInt64, now int64) error {
	if err := checkSchedule(ctx, q, sched); err != nil {
		return err
	}
	if err := q.SetLiveChannelStrategy(ctx, liveq.SetLiveChannelStrategyParams{ID: channelID, Strategy: st, ScheduleID: sched, Now: now}); err != nil {
		return fmt.Errorf("set live channel strategy: %w", err)
	}
	return nil
}

// checkSchedule answers a *model.ValidationError scheduleId not_found for a schedule that does not
// exist; an invalid sched is no schedule.
func checkSchedule(ctx context.Context, q *liveq.Queries, sched sql.NullInt64) error {
	if !sched.Valid {
		return nil
	}
	if _, err := q.GetLiveSchedule(ctx, sched.Int64); errors.Is(err, sql.ErrNoRows) {
		var verr *model.ValidationError
		return verr.Add("scheduleId", "not_found")
	} else if err != nil {
		return fmt.Errorf("read live schedule: %w", err)
	}
	return nil
}

// DeleteChannel makes a tombstone of a channel without a present source entry
// (deleteLiveChannel, LA-06; 07 10.4); one with a source is *model.LiveConflictError has_source.
// Slouchcat never deletes a channel by itself.
func (s *Service) DeleteChannel(ctx context.Context, channelID int64) error {
	c, err := s.read.GetLiveChannel(ctx, channelID)
	if err != nil {
		return notFound(err)
	}
	present, err := s.read.CountLiveChannelPresentStreams(ctx, channelID)
	if err != nil {
		return fmt.Errorf("count live streams: %w", err)
	}
	if present > 0 && !c.MissingSince.Valid {
		return &model.LiveConflictError{Reason: model.LiveConflictHasSource}
	}
	if err := s.inTx(ctx, func(q *liveq.Queries) error { return s.tombstone(ctx, q, channelID, s.nowMs()) }); err != nil {
		return err
	}
	s.tellChannel(ChannelChange{ChannelID: channelID, Deleted: true})
	return nil
}

// SetChannelStreams stores the complete ranking of a channel's source entries
// (setLiveChannelStreams) and locks it; a running stream keeps its connection (AK-L-040).
func (s *Service) SetChannelStreams(ctx context.Context, channelID int64, streamIDs []int64) (model.AdminLiveChannel, error) {
	if _, err := s.read.GetLiveChannel(ctx, channelID); err != nil {
		return model.AdminLiveChannel{}, notFound(err)
	}
	have, err := s.read.ListLiveChannelStreamIDs(ctx, channelID)
	if err != nil {
		return model.AdminLiveChannel{}, fmt.Errorf("list live streams: %w", err)
	}
	a, b := slices.Clone(have), slices.Clone(streamIDs)
	slices.Sort(a)
	slices.Sort(b)
	if !slices.Equal(a, b) {
		var verr *model.ValidationError
		return model.AdminLiveChannel{}, verr.Add("streamIds", "invalid")
	}
	err = s.inTx(ctx, func(q *liveq.Queries) error {
		now := s.nowMs()
		for i, id := range streamIDs {
			if err := q.SetLiveChannelStreamRank(ctx, liveq.SetLiveChannelStreamRankParams{ID: id, ChannelID: channelID, Rank: int64(i + 1), Now: now}); err != nil {
				return fmt.Errorf("rank live stream: %w", err)
			}
		}
		return q.LockLiveChannelField(ctx, liveq.LockLiveChannelFieldParams{ChannelID: channelID, Field: "streams", Now: now})
	})
	if err != nil {
		return model.AdminLiveChannel{}, err
	}
	return s.AdminChannel(ctx, channelID)
}

// TestStream checks one source entry within 15 s (testLiveChannelStream) through the Prober.
func (s *Service) TestStream(ctx context.Context, streamID int64) (model.LiveStreamTest, error) {
	t, err := s.StreamTarget(ctx, streamID)
	if err != nil {
		return model.LiveStreamTest{}, err
	}
	if t.State == "local_not_allowed" {
		return model.LiveStreamTest{Code: codeLocalNotAllowed}, nil
	}
	if t.AccessMissing {
		return model.LiveStreamTest{Code: codeAccessMissing}, nil
	}
	if s.prober == nil {
		return model.LiveStreamTest{}, ErrProbeUnavailable
	}
	if err := s.testSlot(); err != nil {
		return model.LiveStreamTest{}, err
	}
	defer s.testDone()
	res, err := s.prober.Probe(ctx, t)
	if err == nil && res.Code == "" && res.Params != nil {
		s.storeParams(ctx, streamID, res.Params)
	}
	return res, err
}

// paramsJSON is live_channel_streams.params: what a test and a running stream measured (the
// stream management writes the same keys, live/stream_params.go, and reads segmentSeconds,
// maxGopSeconds and bitrateKbps for the next start).
type paramsJSON struct {
	SegmentSeconds float64     `json:"segmentSeconds,omitempty"`
	MaxGOPSeconds  float64     `json:"maxGopSeconds,omitempty"`
	BitrateKbps    int         `json:"bitrateKbps,omitempty"`
	VideoCodec     string      `json:"videoCodec,omitempty"`
	Width          int         `json:"width,omitempty"`
	Height         int         `json:"height,omitempty"`
	FPS            float64     `json:"fps,omitempty"`
	Interlaced     bool        `json:"interlaced,omitempty"`
	Audio          []audioJSON `json:"audio,omitempty"`
	Subtitles      []string    `json:"subtitles,omitempty"`
}

type audioJSON struct {
	Codec    string `json:"codec"`
	Channels int    `json:"channels,omitempty"`
	Language string `json:"language,omitempty"`
}

// storeParams merges the parameters a test measured into the source entry (LA-06 «Technik»,
// 04 T-22); the stream management reads the bitrate for the ring of the next start. A failed
// write is logged: the test result stands.
func (s *Service) storeParams(ctx context.Context, streamID int64, p *model.LiveStreamParams) {
	out := paramsJSON{BitrateKbps: p.BitrateKbps, VideoCodec: p.VideoCodec, Width: p.Width, Height: p.Height, FPS: p.FPS,
		Interlaced: p.Interlaced, Subtitles: p.Subtitles}
	for _, a := range p.Audio {
		out.Audio = append(out.Audio, audioJSON{Codec: a.Codec, Channels: a.Channels, Language: a.Language})
	}
	b, err := json.Marshal(out)
	if err != nil {
		return
	}
	if _, err := liveq.New(s.db.Write).MergeLiveChannelStreamParams(ctx, liveq.MergeLiveChannelStreamParamsParams{
		Params: string(b), Now: sql.NullInt64{Int64: s.now().UnixMilli(), Valid: true}, ID: streamID}); err != nil {
		s.log.WarnContext(ctx, "store live stream parameters", "stream_id", streamID, "err", err)
	}
}

// technical returns the stored parameters of the first entry that has any (LA-06 «Technik»);
// nil without.
func technical(rows []liveq.ListLiveChannelStreamsAdminRow) *model.LiveStreamParams {
	for _, r := range rows {
		var p paramsJSON
		if !r.Params.Valid || json.Unmarshal([]byte(r.Params.String), &p) != nil {
			continue
		}
		out := &model.LiveStreamParams{VideoCodec: p.VideoCodec, Width: p.Width, Height: p.Height, FPS: p.FPS,
			Interlaced: p.Interlaced, Subtitles: p.Subtitles, BitrateKbps: p.BitrateKbps, SegmentSeconds: p.SegmentSeconds}
		for _, a := range p.Audio {
			out.Audio = append(out.Audio, model.LiveAudioParams{Codec: a.Codec, Channels: a.Channels, Language: a.Language})
		}
		return out
	}
	return nil
}
