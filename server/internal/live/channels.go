package live

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/collate"

	"github.com/slouchcat/slouchcat/server/internal/live/epg"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Bounds of the channels and the settings of the administration (contract LiveChannelUpdate,
// LiveSettings).
const (
	numberMax         = 99999
	bulkMax           = 5000
	lingerMaxSeconds  = 300
	maxWarmMax        = 64
	maxConversionsMax = 16
	conversionsDef    = 4
	homeNetworksMax   = 64
	homeNetworkMaxLen = 64
)

// Keys of the settings of live TV in the table settings (B.4).
const (
	settingLinger       = "live.linger_seconds"
	settingMaxWarm      = "live.max_warm"
	settingConversions  = "live.max_conversions"
	settingHomeNetworks = "live.home_networks"
	settingZapping      = "live.zapping"
	// The pause over the server (package 11): its most minutes (0 = off) and the budget in GiB.
	settingPauseMinutes = "live.pause_minutes"
	settingPauseBudget  = "live.pause_budget_gb"
)

// channelGroups returns the groups of every channel in the order of the administration, the name
// of every group and the hidden groups (package 12, D3).
func (s *Service) channelGroups(ctx context.Context) (map[int64][]int64, map[int64]string, map[int64]bool, error) {
	q := liveq.New(s.db.Read)
	rows, err := q.ListLiveGroups(ctx)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("live: list groups: %w", err)
	}
	names := make(map[int64]string, len(rows))
	hidden := map[int64]bool{}
	for _, r := range rows {
		names[r.ID] = r.Name
		if r.Hidden == 1 {
			hidden[r.ID] = true
		}
	}
	assigned, err := q.ListLiveChannelGroups(ctx)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("live: list channel groups: %w", err)
	}
	groups := map[int64][]int64{}
	for _, a := range assigned {
		groups[a.ChannelID] = append(groups[a.ChannelID], a.GroupID)
	}
	return groups, names, hidden, nil
}

// adminChannelRow is the administration's view of a stored channel.
func adminChannelRow(r liveq.ListLiveAdminChannelsRow) model.LiveAdminChannel {
	c := model.LiveAdminChannel{ID: r.ID, SourceID: r.SourceID, SourceName: r.Name, OwnName: r.OwnName.String, Name: r.Name,
		Number: int(r.Number.Int64), GroupIDs: []int64{}, Enabled: r.Enabled == 1, KeepWarm: r.KeepWarm == 1,
		Unplayable: r.Unplayable.String, EpgMode: r.EpgMode, EpgSourceID: r.EpgSourceID.Int64, EpgChannelID: r.EpgChannelID.String,
		Formats: []string{}}
	if r.OwnName.Valid {
		c.Name = r.OwnName.String
	}
	if r.MissingSince.Valid {
		c.MissingSince = time.UnixMilli(r.MissingSince.Int64)
	}
	if r.Formats.Valid {
		_ = json.Unmarshal([]byte(r.Formats.String), &c.Formats)
	}
	c.AddedAt, c.Logo, c.EntryID = time.UnixMilli(r.CreatedAt), r.Logo, r.EntryID.Int64
	if r.SourceGroupID != 0 {
		c.HasSourceGroup, c.SourceGroupID, c.SourceGroupTitle = true, r.SourceGroupID, r.SourceGroupTitle
	}
	return c
}

// adminChannelByID returns one channel, model.ErrNotFound when unknown.
func (s *Service) adminChannelByID(ctx context.Context, id int64) (liveq.ListLiveAdminChannelsRow, error) {
	return readAdminChannel(ctx, liveq.New(s.db.Read), id)
}

// readAdminChannel is adminChannelByID as q sees it.
func readAdminChannel(ctx context.Context, q *liveq.Queries, id int64) (liveq.ListLiveAdminChannelsRow, error) {
	if id < 1 {
		return liveq.ListLiveAdminChannelsRow{}, model.ErrNotFound
	}
	rows, err := q.ListLiveAdminChannels(ctx, liveq.ListLiveAdminChannelsParams{ID: id})
	if err != nil {
		return liveq.ListLiveAdminChannelsRow{}, fmt.Errorf("live: get channel: %w", err)
	}
	if len(rows) == 0 {
		return liveq.ListLiveAdminChannelsRow{}, model.ErrNotFound
	}
	return rows[0], nil
}

// UpdateChannel answers updateLiveChannel: the own name (empty: the name from the source), the
// number (unique, 1 to 99999), the groups (replaced as a set; an unknown group is
// model.ErrNotFound; none for a channel that has one is refused, lastListRefused; neither groups nor on for a source with a draft, SaveLists), on and off and keeping warm (at most the slots of the login minus one, none on
// a login with one slot, 7.2 and 7.3), and the quality (EntryID, switchQuality). The row is read inside
// the write, so a change another request stored just before stays.
func (s *Service) UpdateChannel(ctx context.Context, id int64, in model.LiveChannelInput) (model.LiveAdminChannel, error) {
	if _, err := s.adminChannelByID(ctx, id); err != nil {
		return model.LiveAdminChannel{}, err
	}
	var verr *model.ValidationError
	var ownName sql.NullString // with Name set
	if in.Name != nil {
		name := model.CleanDeviceName(*in.Name, 0)
		switch {
		case name == "":
			// the name from the source
		case utf8.RuneCountInString(name) > nameMaxLen:
			verr = verr.Add("name", "too_long")
		default:
			ownName = sql.NullString{String: name, Valid: true}
		}
	}
	if in.Number != nil {
		if n := *in.Number; n < 1 || n > numberMax { // taken or not: inside the write
			verr = verr.Add("number", "invalid_value")
		}
	}
	var groupIDs []int64 // the new set without repeats, with GroupIDs set
	if in.GroupIDs != nil {
		if len(*in.GroupIDs) > groupsMax {
			verr = verr.Add("groupIds", "invalid_value")
		}
		groupIDs = make([]int64, 0, len(*in.GroupIDs))
		for _, g := range *in.GroupIDs {
			if !slices.Contains(groupIDs, g) {
				groupIDs = append(groupIDs, g)
			}
		}
	}
	if verr != nil {
		return model.LiveAdminChannel{}, verr
	}
	// The groups and the number are checked inside the write, so a group deleted or a number taken
	// meanwhile answers 404 or number_taken, not a failed write.
	err := s.tx(ctx, func(q *liveq.Queries) error {
		r, err := readAdminChannel(ctx, q, id)
		if err != nil {
			return err
		}
		p := liveq.UpdateLiveChannelAdminParams{OwnName: r.OwnName, Number: r.Number, Enabled: r.Enabled,
			KeepWarm: r.KeepWarm, ID: id}
		if in.Name != nil {
			p.OwnName = ownName
		}
		if in.Number != nil {
			p.Number = sql.NullInt64{Int64: int64(*in.Number), Valid: true}
		}
		if in.Enabled != nil {
			p.Enabled = boolInt(*in.Enabled)
		}
		if in.KeepWarm != nil {
			p.KeepWarm = boolInt(*in.KeepWarm)
		}
		if free, err := withoutDrafts(ctx, q, []int64{id}); err != nil {
			return err
		} else if len(free) == 0 {
			if in.Enabled != nil && *in.Enabled {
				return (&model.ValidationError{}).Add("enabled", "invalid_value")
			}
			if len(groupIDs) > 0 {
				return (&model.ValidationError{}).Add("groupIds", "invalid_value")
			}
		}
		if in.GroupIDs != nil {
			if err := s.groupsExist(ctx, q, groupIDs); err != nil {
				return err
			}
			if len(groupIDs) == 0 {
				if err := lastListRefused(ctx, q, "groupIds", []int64{id}, 0); err != nil {
					return err
				}
			}
		}
		if in.Number != nil {
			other, err := q.LiveChannelWithNumber(ctx, p.Number)
			if err != nil {
				return fmt.Errorf("number: %w", err)
			}
			if other != 0 && other != id {
				return &model.LiveFieldError{Field: "number", Code: model.LiveNumberTaken}
			}
		}
		// Also against the database: two requests at once must not keep more than the slots allow.
		if in.KeepWarm != nil && *in.KeepWarm && r.KeepWarm == 0 {
			if err := s.keepWarmRefused("keepWarm", []int64{id}); err != nil {
				return err
			}
			if err := s.keepWarmRefusedTx(ctx, q, "keepWarm", []int64{id}); err != nil {
				return err
			}
		}
		if in.EntryID != nil {
			if err := s.switchQuality(ctx, q, r, *in.EntryID); err != nil {
				return err
			}
		}
		if _, err := q.UpdateLiveChannelAdmin(ctx, p); err != nil {
			return fmt.Errorf("update channel: %w", err)
		}
		if in.GroupIDs == nil {
			return nil
		}
		if len(groupIDs) == 0 {
			if err := q.ClearLiveChannelGroups(ctx, id); err != nil {
				return fmt.Errorf("clear channel groups: %w", err)
			}
			return nil
		}
		// The groups it stays in keep its place, a new one takes it at its end (package 12, D2).
		if err := q.KeepLiveChannelGroups(ctx, liveq.KeepLiveChannelGroupsParams{ChannelID: id, GroupIds: groupIDs}); err != nil {
			return fmt.Errorf("keep channel groups: %w", err)
		}
		if err := q.AddLiveChannelGroups(ctx, liveq.AddLiveChannelGroupsParams{ChannelID: id, GroupIds: groupIDs}); err != nil {
			return fmt.Errorf("add channel groups: %w", err)
		}
		return nil
	})
	if err != nil {
		return model.LiveAdminChannel{}, err
	}
	if err := s.reload(ctx); err != nil {
		return model.LiveAdminChannel{}, err
	}
	if (in.Enabled != nil && *in.Enabled) || in.EntryID != nil {
		s.queueLogos(ctx) // a channel switched on or to another quality gets a logo not fetched yet now, not with the daily run
	}
	return s.adminChannelOf(ctx, id)
}

// lastListRefused refuses on field (last_list) what would leave a channel of ids in no channel list: taking
// them out of group, or with 0 out of every one. What is in no list is not in television, and only SaveLists
// takes a channel out of it. A channel that is in no list already is none of them.
func lastListRefused(ctx context.Context, q *liveq.Queries, field string, ids []int64, group int64) error {
	members, err := q.ListLiveGroupMembers(ctx, 0)
	if err != nil {
		return fmt.Errorf("live: group members: %w", err)
	}
	leaves, stays := map[int64]bool{}, map[int64]bool{}
	for _, m := range members {
		if group == 0 || m.GroupID == group {
			leaves[m.ChannelID] = true
		} else {
			stays[m.ChannelID] = true
		}
	}
	for _, id := range ids {
		if leaves[id] && !stays[id] {
			return &model.LiveFieldError{Field: field, Code: model.LiveLastList}
		}
	}
	return nil
}

// groupsExist returns model.ErrNotFound when one of the groups is unknown.
func (s *Service) groupsExist(ctx context.Context, q *liveq.Queries, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	rows, err := q.ListLiveGroups(ctx)
	if err != nil {
		return fmt.Errorf("live: list groups: %w", err)
	}
	known := make(map[int64]bool, len(rows))
	for _, r := range rows {
		known[r.ID] = true
	}
	for _, id := range ids {
		if !known[id] {
			return model.ErrNotFound
		}
	}
	return nil
}

// adminChannelOf returns one channel as the administration sees it, with its groups and
// the qualities of its source; model.ErrNotFound when unknown.
func (s *Service) adminChannelOf(ctx context.Context, id int64) (model.LiveAdminChannel, error) {
	r, err := s.adminChannelByID(ctx, id)
	if err != nil {
		return model.LiveAdminChannel{}, err
	}
	groups, _, hidden, err := s.channelGroups(ctx)
	if err != nil {
		return model.LiveAdminChannel{}, err
	}
	out := s.adminChannel(r, groups, hidden)
	if out.Qualities, err = s.qualitiesOf(ctx, out.EntryID); err != nil {
		return model.LiveAdminChannel{}, err
	}
	return out, nil
}

// mayKeepWarm reports whether the channels may be kept warm besides those kept so far: per login at
// most its slots minus one (7.2), none on a login with one slot (7.3). When not, it also returns a
// source of the login refused and the slots of that login (the sentence of the refusal names both).
func (s *Service) mayKeepWarm(ids []int64) (ok bool, sourceID int64, slots int) {
	return s.mayKeepWarmWith(ids, nil)
}

// mayKeepWarmWith is mayKeepWarm with the channels kept warm so far as the database has them inside
// a write (stored); nil takes those of the catalog.
func (s *Service) mayKeepWarmWith(ids []int64, stored map[int64]bool) (ok bool, sourceID int64, slots int) {
	cat := s.cat.Load()
	adding := map[int64]bool{}
	for _, id := range ids {
		adding[id] = true
	}
	kept := map[loginKey]int{}
	for _, c := range cat.byID {
		warm := c.keepWarm
		if stored != nil {
			warm = stored[c.id]
		}
		if warm || adding[c.id] {
			kept[cat.boundOf(c.login)]++
		}
	}
	for _, id := range ids {
		c := cat.byID[id]
		if c == nil {
			continue
		}
		b := cat.boundOf(c.login)
		sp := cat.logins[b]
		if singleSlot(sp) || kept[b] > sp.capacity-1 {
			if sp != nil {
				slots = sp.capacity
			}
			return false, c.sourceID, slots
		}
	}
	return true, 0, 0
}

// keepWarmRefused is the refusal of mayKeepWarm on field.
func (s *Service) keepWarmRefused(field string, ids []int64) error {
	if ok, src, slots := s.mayKeepWarm(ids); !ok {
		return &model.LiveFieldError{Field: field, Code: model.LiveKeepWarmExceedsSlots, SourceID: src, Slots: slots}
	}
	return nil
}

// keepWarmRefusedTx is keepWarmRefused inside a write: the channels kept warm so far come from the
// database, so one kept warm meanwhile (and not reloaded yet) counts.
func (s *Service) keepWarmRefusedTx(ctx context.Context, q *liveq.Queries, field string, ids []int64) error {
	rows, err := q.ListLiveKeptWarm(ctx)
	if err != nil {
		return fmt.Errorf("channels kept warm: %w", err)
	}
	if ok, src, slots := s.mayKeepWarmWith(ids, idSet(rows)); !ok {
		return &model.LiveFieldError{Field: field, Code: model.LiveKeepWarmExceedsSlots, SourceID: src, Slots: slots}
	}
	return nil
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// markUnplayable stores that a reception found the channel encrypted (B.14): viewers see it as
// not playable, and a sync of its source keeps it.
func (s *Service) markUnplayable(id int64, reason string) {
	ctx := context.Background()
	err := liveq.New(s.db.Write).SetLiveChannelUnplayable(ctx, liveq.SetLiveChannelUnplayableParams{
		Unplayable: sql.NullString{String: reason, Valid: true}, ID: id})
	if err == nil {
		err = s.reload(ctx)
	}
	if err != nil {
		s.log.Warn("live channel state not stored", "channel_id", id, "err", err)
	}
}

// Settings answers getLiveSettings: the stored values, else the defaults.
func (s *Service) Settings(ctx context.Context) (model.LiveSettings, error) {
	out := model.LiveSettings{LingerSeconds: int(lingerDefault / time.Second), MaxWarm: maxWarmDefault,
		MaxConversions: conversionsDef, HomeNetworks: []string{}, Zapping: zapBoth,
		PauseMinutes: pauseMinutesDef, PauseBudgetGb: pauseBudgetGbDef}
	rows, err := liveq.New(s.db.Read).ListLiveSettings(ctx)
	if err != nil {
		return out, fmt.Errorf("live: settings: %w", err)
	}
	for _, r := range rows {
		n, nerr := strconv.Atoi(r.Value)
		switch r.Key {
		case settingLinger:
			if nerr == nil {
				out.LingerSeconds = n
			}
		case settingMaxWarm:
			if nerr == nil {
				out.MaxWarm = n
			}
		case settingConversions:
			if nerr == nil {
				out.MaxConversions = n
			}
		case settingPauseMinutes:
			if nerr == nil {
				out.PauseMinutes = n
			}
		case settingPauseBudget:
			if nerr == nil {
				out.PauseBudgetGb = n
			}
		case settingZapping:
			if validZapping(r.Value) {
				out.Zapping = r.Value
			}
		case settingHomeNetworks:
			var nets []string
			if json.Unmarshal([]byte(r.Value), &nets) == nil {
				out.HomeNetworks = append([]string{}, nets...)
			}
		}
	}
	out.PauseStore = s.pauseStoreOf(out.PauseMinutes)
	return out, nil
}

// UpdateSettings answers updateLiveSettings: the linger (0 to 300 s), the warm channels without a
// viewer (0 to 64), the conversions (0 to 16), the home networks (CIDR, at most 64) and the
// setting for fast zapping (zapNeighbours). The linger and the limit apply at once; the setting for
// fast zapping from the next channel a viewer starts (zapSelect): the neighbours a running viewer
// holds stay until its next channel change.
func (s *Service) UpdateSettings(ctx context.Context, in model.LiveSettingsInput) (model.LiveSettings, error) {
	var verr *model.ValidationError
	values := map[string]string{}
	check := func(field, key string, v *int, hi int) {
		if v == nil {
			return
		}
		if *v < 0 || *v > hi {
			verr = verr.Add(field, "invalid_value")
			return
		}
		values[key] = strconv.Itoa(*v)
	}
	check("lingerSeconds", settingLinger, in.LingerSeconds, lingerMaxSeconds)
	check("maxWarm", settingMaxWarm, in.MaxWarm, maxWarmMax)
	check("maxConversions", settingConversions, in.MaxConversions, maxConversionsMax)
	check("pauseMinutes", settingPauseMinutes, in.PauseMinutes, pauseMinutesMax)
	if in.PauseBudgetGb != nil && *in.PauseBudgetGb < pauseBudgetGbMin {
		verr = verr.Add("pauseBudgetGb", "invalid_value")
	} else {
		check("pauseBudgetGb", settingPauseBudget, in.PauseBudgetGb, pauseBudgetGbMax)
	}
	if in.Zapping != nil {
		if validZapping(*in.Zapping) {
			values[settingZapping] = *in.Zapping
		} else {
			verr = verr.Add("zapping", "invalid_value")
		}
	}
	if in.HomeNetworks != nil {
		nets := make([]string, 0, len(*in.HomeNetworks))
		bad := len(*in.HomeNetworks) > homeNetworksMax
		for _, n := range *in.HomeNetworks {
			p, err := netip.ParsePrefix(strings.TrimSpace(n))
			if err != nil || len(n) > homeNetworkMaxLen {
				bad = true
				continue
			}
			nets = append(nets, p.Masked().String())
		}
		if bad {
			verr = verr.Add("homeNetworks", "invalid_value")
		}
		raw, _ := json.Marshal(nets)
		values[settingHomeNetworks] = string(raw)
	}
	if verr != nil {
		return model.LiveSettings{}, verr
	}
	now := s.now().UnixMilli()
	err := s.tx(ctx, func(q *liveq.Queries) error {
		for k, v := range values {
			if err := q.SetLiveSetting(ctx, liveq.SetLiveSettingParams{Key: k, Value: v, Now: now}); err != nil {
				return fmt.Errorf("store setting: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return model.LiveSettings{}, err
	}
	out, err := s.Settings(ctx)
	if err != nil {
		return out, err
	}
	s.mu.Lock()
	s.maxConv = out.MaxConversions // a running conversion beyond a lowered limit runs on to its end
	s.zapping = out.Zapping
	s.mu.Unlock()
	s.setWarm(time.Duration(out.LingerSeconds)*time.Second, out.MaxWarm)
	s.setHomeNets(out.HomeNetworks)
	s.applyPause(out.PauseMinutes, out.PauseBudgetGb) // for new pauses; running ones keep theirs
	return out, nil
}

// loadSettings applies the stored linger and limit at the start.
func (s *Service) loadSettings(ctx context.Context) error {
	set, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.linger, s.maxWarm, s.maxConv = time.Duration(set.LingerSeconds)*time.Second, set.MaxWarm, set.MaxConversions
	s.zapping = set.Zapping
	s.mu.Unlock()
	s.setHomeNets(set.HomeNetworks)
	s.applyPause(set.PauseMinutes, set.PauseBudgetGb)
	return nil
}

// suggested reports whether the last programme load suggested programme channels for the channel.
func (s *Service) suggested(channelID int64) bool {
	m := s.suggest.Load()
	return m != nil && len((*m)[channelID]) > 0
}

// adminChannel is adminChannelRow with its groups (of channelGroups), whether only hidden groups
// keep it off (package 12, D8) and the operating counters of the last hour (17.3).
func (s *Service) adminChannel(r liveq.ListLiveAdminChannelsRow, groups map[int64][]int64, hidden map[int64]bool) model.LiveAdminChannel {
	c := adminChannelRow(r)
	c.GroupIDs = append(c.GroupIDs, groups[c.ID]...)
	c.GroupHidden = c.Enabled && !effectiveOn(true, false, c.GroupIDs, hidden)
	c.GenerationsPerHour, c.EntriesWithoutIDR = s.countsRead(c.ID)
	return c
}

// The search of the page «Alle Kanäle» (searchLiveAdminChannels, package 14.4, 20.3.5).
//
// Design for 25 000 channels, by reasoning (nothing here was measured): every request reads all
// channels in one query (ListLiveAdminChannels: the channel row and two LEFT JOINs by primary key,
// some hundred bytes per row, a few MB for 25 000), then filters, counts and sorts in Go in one pass
// over the rows. The facets need «the matching channels per value, each without the filter's own
// choice»; with ten facets that is one pass that counts a row for every facet when it passes all
// filters and only for the one it fails when it fails exactly one. Sorting by number is free (the
// query's order), by name or source O(n log n) on 25 000 collation keys, computed once per request
// for the matching rows only. No SQL is built from the input and nothing uses LIKE: the search words
// are matched with strings.Contains on texts folded by foldText. There is no cache: the logo job and the programme loads write channel rows without a reload
// of the catalog, so a cache would show stale states; a request is cheap enough to read afresh.

// adminFacets indexes the facets of the page «Alle Kanäle» (LiveAdminChannelFacets).
const (
	afSource = iota
	afSourceGroup
	afGroup
	afState
	afGuide
	afLogo
	afKeepWarm
	afPrefix
	afQuality
	afBackup
	afCount
)

// Bounds of the value lists of LiveAdminChannelFilter with a fixed set of values; the search text
// and the open lists keep the shared bounds of model (LiveSearchValid, LiveFilterValuesMax).
const (
	adminStatesMax = 5
	adminGuideMax  = 7
	adminLogosMax  = 4
	adminBoolsMax  = 2
)

var (
	validStates = map[string]bool{model.LiveChannelStateOn: true, model.LiveChannelStateOff: true, model.LiveChannelStateHidden: true,
		model.LiveChannelStateMissing: true, model.LiveChannelStateUnplayable: true}
	validWays = map[string]bool{model.LiveWayByID: true, model.LiveWayByName: true, model.LiveWayManual: true, model.LiveWayStale: true,
		model.LiveWaySuggested: true, model.LiveWayLoading: true, model.LiveWayNone: true}
	validLogos = map[string]bool{model.LiveLogoOK: true, model.LiveLogoPending: true, model.LiveLogoNone: true, model.LiveLogoFailed: true}
)

// validateAdminFilter adds the problems of a filter of the page «Alle Kanäle» to verr: on field, or on
// q for the search text of the filter of a request (field filter).
func validateAdminFilter(verr *model.ValidationError, field string, f model.LiveAdminChannelFilter) *model.ValidationError {
	if !model.LiveSearchValid(f.Q) {
		qField := field
		if field == "filter" {
			qField = "q"
		}
		verr = verr.Add(qField, "invalid_value")
	}
	bad := len(f.SourceGroupIDs) > model.LiveFilterValuesMax || !validPrefixes(f.Prefixes) || len(f.Qualities) > len(validQualities) ||
		len(f.Backup) > adminBoolsMax ||
		len(f.SourceIDs) > model.LiveFilterValuesMax || len(f.GroupIDs) > model.LiveFilterValuesMax ||
		len(f.States) > adminStatesMax || len(f.Guide) > adminGuideMax || len(f.Logos) > adminLogosMax || len(f.KeepWarm) > adminBoolsMax
	for _, v := range f.Qualities {
		bad = bad || !validQualities[v]
	}
	for _, v := range f.States {
		bad = bad || !validStates[v]
	}
	for _, v := range f.Guide {
		bad = bad || !validWays[v]
	}
	for _, v := range f.Logos {
		bad = bad || !validLogos[v]
	}
	if bad {
		return verr.Add(field, "invalid_value")
	}
	return verr
}

// adminRow is a channel of the search with the values its facets read.
type adminRow struct {
	c      model.LiveAdminChannel
	text   []string // folded (foldText): the name from the source, the own name, the group of the source, the viewers' groups
	values [afCount][]string
}

// channelState is the one state of a channel (LiveAdminChannelFilter.States), by priority.
func channelState(c model.LiveAdminChannel) string {
	switch {
	case !c.MissingSince.IsZero():
		return model.LiveChannelStateMissing
	case !c.Enabled:
		return model.LiveChannelStateOff
	case c.GroupHidden:
		return model.LiveChannelStateHidden
	case c.Unplayable != "":
		return model.LiveChannelStateUnplayable
	}
	return model.LiveChannelStateOn
}

// guideWay is the one way of the programme data of a channel (LiveAdminChannelFilter.Guide and the
// counters of listLiveEpg): a manual mapping without a source is «Keine» and counts as none, also
// with a suggestion; a channel without a mapping and without a suggestion is loading while a load
// waits or runs.
func guideWay(mode string, hasSource, suggested, loading bool) string {
	switch {
	case mode == model.LiveEpgByID:
		return model.LiveWayByID
	case mode == model.LiveEpgByName:
		return model.LiveWayByName
	case mode == model.LiveEpgManual && hasSource:
		return model.LiveWayManual
	case mode == model.LiveEpgStale:
		return model.LiveWayStale
	case mode == model.LiveEpgNone && suggested:
		return model.LiveWaySuggested
	case mode == model.LiveEpgNone && loading:
		return model.LiveWayLoading
	}
	return model.LiveWayNone
}

// guideLoading reports whether a programme load waits or runs.
func (s *Service) guideLoading(ctx context.Context) (bool, error) {
	loads, err := s.epgLoads(ctx)
	return len(loads) > 0, err
}

// adminRows reads every channel with the values of its facets, in the order of numbers.
func (s *Service) adminRows(ctx context.Context) ([]adminRow, error) {
	loading, err := s.guideLoading(ctx)
	if err != nil {
		return nil, err
	}
	return s.adminRowsLoading(ctx, loading)
}

// adminRowsLoading is adminRows with the state of programme loads given. Inside s.tx only this one
// may run: the job queue reads through the write pool, whose one connection the transaction holds.
func (s *Service) adminRowsLoading(ctx context.Context, loading bool) ([]adminRow, error) {
	rows, err := liveq.New(s.db.Read).ListLiveAdminChannels(ctx, liveq.ListLiveAdminChannelsParams{})
	if err != nil {
		return nil, fmt.Errorf("live: list channels: %w", err)
	}
	groups, names, hidden, err := s.channelGroups(ctx)
	if err != nil {
		return nil, err
	}
	foldedNames := make(map[int64]string, len(names))
	for id, n := range names {
		foldedNames[id] = foldText(n)
	}
	out := make([]adminRow, len(rows))
	for i, r := range rows {
		c := adminChannelRow(r)
		c.GroupIDs = append(c.GroupIDs, groups[c.ID]...)
		c.GroupHidden = c.Enabled && !effectiveOn(true, false, c.GroupIDs, hidden)
		a := &out[i]
		a.c = c
		a.text = append(make([]string, 0, 3+len(c.GroupIDs)), foldText(c.SourceName), foldText(c.OwnName),
			foldText(c.SourceGroupTitle))
		d := derived{prefix: r.EntryPrefix, quality: r.EntryQuality, backup: r.EntryBackup == 1}
		if r.EntryDerived != deriveVersion { // a single address, or an entry the backfill has not reached
			d = deriveFromName(r.Name)
		}
		a.values[afSource] = []string{strconv.FormatInt(c.SourceID, 10)}
		if c.HasSourceGroup {
			a.values[afSourceGroup] = []string{strconv.FormatInt(c.SourceGroupID, 10)}
		}
		if len(c.GroupIDs) == 0 {
			a.values[afGroup] = []string{"0"}
		}
		for _, g := range c.GroupIDs {
			a.values[afGroup] = append(a.values[afGroup], strconv.FormatInt(g, 10))
			a.text = append(a.text, foldedNames[g])
		}
		a.values[afState] = []string{channelState(c)}
		a.values[afGuide] = []string{guideWay(c.EpgMode, c.EpgSourceID != 0, s.suggested(c.ID), loading)}
		a.values[afLogo] = []string{c.Logo}
		a.values[afKeepWarm] = []string{strconv.FormatBool(c.KeepWarm)}
		a.values[afPrefix] = []string{d.prefix}
		a.values[afQuality] = []string{d.quality}
		a.values[afBackup] = []string{strconv.FormatBool(d.backup)}
	}
	return out, nil
}

// adminFilter is a compiled model.LiveAdminChannelFilter: the search, the time and one set of values
// per facet (nil = not narrowed).
type adminFilter struct {
	q           listQuery
	since       int64 // Unix ms, 0 = not narrowed
	withoutList bool
	sets        [afCount]map[string]bool
}

func compileAdminFilter(f model.LiveAdminChannelFilter) adminFilter {
	out := adminFilter{q: parseListQuery(f.Q), withoutList: f.WithoutList}
	if !f.AddedSince.IsZero() {
		out.since = f.AddedSince.UnixMilli()
	}
	ids := func(v []int64) []string {
		s := make([]string, len(v))
		for i, id := range v {
			s[i] = strconv.FormatInt(id, 10)
		}
		return s
	}
	for k, v := range map[int][]string{afSource: ids(f.SourceIDs), afSourceGroup: ids(f.SourceGroupIDs), afGroup: ids(f.GroupIDs),
		afState: f.States, afGuide: f.Guide, afLogo: f.Logos, afKeepWarm: boolStrings(f.KeepWarm), afPrefix: f.Prefixes,
		afQuality: f.Qualities, afBackup: boolStrings(f.Backup)} {
		if len(v) > 0 {
			out.sets[k] = make(map[string]bool, len(v))
			for _, x := range v {
				out.sets[k][x] = true
			}
		}
	}
	return out
}

// base: the search, the time and «Ohne Liste», which every facet count obeys. «Ohne Liste» is the set
// CountLiveChannelsWithoutList counts.
func (f *adminFilter) base(a *adminRow) bool {
	return (!f.withoutList || (a.c.Enabled && len(a.c.GroupIDs) == 0)) && (f.since == 0 || a.c.AddedAt.UnixMilli() >= f.since) && (f.q.empty() || f.q.match(a.text...))
}

// facetOK: the row has one of the chosen values of facet k.
func (f *adminFilter) facetOK(a *adminRow, k int) bool {
	set := f.sets[k]
	if set == nil {
		return true
	}
	for _, v := range a.values[k] {
		if set[v] {
			return true
		}
	}
	return false
}

// scanAdmin visits every matching row in order and, with counts, counts every facet value without the
// facet's own choice. It returns the matching rows.
func scanAdmin(rows []adminRow, f *adminFilter, counts *[afCount]map[string]int) []int {
	var hits []int
	for i := range rows {
		a := &rows[i]
		if !f.base(a) {
			continue
		}
		failed, fails := -1, 0
		for k := range afCount {
			if !f.facetOK(a, k) {
				failed = k
				if fails++; fails > 1 {
					break
				}
			}
		}
		if fails > 1 {
			continue
		}
		if counts != nil {
			for k := range afCount {
				if fails == 1 && k != failed {
					continue
				}
				for _, v := range a.values[k] {
					counts[k][v]++
				}
			}
		}
		if fails == 0 {
			hits = append(hits, i)
		}
	}
	return hits
}

// sortAdmin orders the hits: by number (the order of the rows), by name, or by source, group of the
// source and number. Channels without a number come last, a tie goes by id. Names and titles compare
// by their collation keys (newCollator), computed once per hit before sorting.
func sortAdmin(rows []adminRow, hits []int, by string) {
	if by != model.LiveSortName && by != model.LiveSortSource {
		return
	}
	col, buf := newCollator(), &collate.Buffer{}
	keys := make([][]byte, len(rows))
	for _, i := range hits {
		text := rows[i].c.Name
		if by == model.LiveSortSource {
			text = rows[i].c.SourceGroupTitle
		}
		keys[i] = col.KeyFromString(buf, text)
	}
	slices.SortStableFunc(hits, func(a, b int) int {
		if x, y := rows[a].c.SourceID, rows[b].c.SourceID; by == model.LiveSortSource && x != y {
			return cmpInt64(x, y)
		}
		return bytes.Compare(keys[a], keys[b])
	})
}

func cmpInt64(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// SearchAdminChannels answers searchLiveAdminChannels: a page of the channels in the offer narrowed by
// the filter; the page at offset 0 with the counts per facet value and, with a search text, the
// entries outside the offer per source that match it. *model.ValidationError (filter, sort, offset,
// limit).
func (s *Service) SearchAdminChannels(ctx context.Context, in model.LiveAdminChannelQuery) (model.LiveAdminChannelPage, error) {
	verr := validateAdminFilter(nil, "filter", in.Filter)
	switch in.Sort {
	case "", model.LiveSortNumber, model.LiveSortName, model.LiveSortSource:
	default:
		verr = verr.Add("sort", "invalid_value")
	}
	verr, limit := validatePage(verr, in.Offset, in.Limit)
	switch {
	case len(in.WithinIDs) > bulkMax:
		verr = verr.Add("withinIds", "too_long")
	case len(slices.Compact(slices.Sorted(slices.Values(in.WithinIDs)))) != len(in.WithinIDs),
		slices.ContainsFunc(in.WithinIDs, func(id int64) bool { return id < 1 }):
		verr = verr.Add("withinIds", "invalid_value")
	}
	if verr != nil {
		return model.LiveAdminChannelPage{}, verr
	}
	rows, err := s.adminRows(ctx)
	if err != nil {
		return model.LiveAdminChannelPage{}, err
	}
	f := compileAdminFilter(in.Filter)
	var counts *[afCount]map[string]int
	if in.Offset == 0 {
		counts = &[afCount]map[string]int{}
		for k := range counts {
			counts[k] = map[string]int{}
		}
	}
	hits := scanAdmin(rows, &f, counts)
	sortAdmin(rows, hits, in.Sort)
	out := model.LiveAdminChannelPage{Total: len(rows), Matching: len(hits), Channels: []model.LiveAdminChannel{}}
	start := min(in.Offset, len(hits)) // in.Offset is at most pageOffsetMax (validatePage)
	for _, i := range hits[start : start+min(limit, len(hits)-start)] {
		c := rows[i].c
		c.GenerationsPerHour, c.EntriesWithoutIDR = s.countsRead(c.ID)
		out.Channels = append(out.Channels, c)
	}
	if counts != nil && in.WithinIDs != nil { // one pass over the hits: which of WithinIDs match
		hit := make(map[int64]bool, len(hits))
		for _, i := range hits {
			hit[rows[i].c.ID] = true
		}
		out.WithinMatching = []int64{}
		for _, id := range in.WithinIDs {
			if hit[id] {
				out.WithinMatching = append(out.WithinMatching, id)
			}
		}
	}
	if counts != nil {
		out.Facets = &model.LiveAdminChannelFacets{Sources: counts[afSource], SourceGroups: counts[afSourceGroup], Groups: counts[afGroup],
			States: counts[afState], Guide: counts[afGuide], Logos: counts[afLogo], KeepWarm: counts[afKeepWarm],
			Prefixes: counts[afPrefix], Qualities: counts[afQuality], Backup: counts[afBackup]}
		if !f.q.empty() {
			if out.Outside, err = s.outsideCounts(ctx, f.q); err != nil {
				return model.LiveAdminChannelPage{}, err
			}
		}
	}
	return out, nil
}

// outsideCounts counts per source the entries outside the offer whose name from the source, kept own
// name or group of the source match the search (the viewers' groups hold only channels in the offer).
func (s *Service) outsideCounts(ctx context.Context, q listQuery) ([]model.LiveOutsideCount, error) {
	rows, err := liveq.New(s.db.Read).ListLiveOutsideEntries(ctx)
	if err != nil {
		return nil, fmt.Errorf("live: entries outside the offer: %w", err)
	}
	out := []model.LiveOutsideCount{}
	for _, r := range rows {
		if !q.match(foldText(r.Name), foldText(r.KeptOwnName.String), foldText(r.Title)) {
			continue
		}
		if n := len(out); n == 0 || out[n-1].SourceID != r.SourceID {
			out = append(out, model.LiveOutsideCount{SourceID: r.SourceID, SourceName: r.SourceName})
		}
		out[len(out)-1].Entries++
	}
	return out, nil
}

// selectedChannels returns the channels of a bulk change: the ids without repeats, or the channels
// matching the selection now except its exceptions, in the order of numbers.
func (s *Service) selectedChannels(ctx context.Context, in model.LiveChannelsInput) ([]int64, error) {
	if in.Selection == nil {
		return slices.Compact(slices.Sorted(slices.Values(in.IDs))), nil
	}
	loading, err := s.guideLoading(ctx)
	if err != nil {
		return nil, err
	}
	return s.selectedLoading(ctx, in, loading)
}

// selectedLoading is selectedChannels of a selection with the state of programme loads given.
func (s *Service) selectedLoading(ctx context.Context, in model.LiveChannelsInput, loading bool) ([]int64, error) {
	rows, err := s.adminRowsLoading(ctx, loading)
	if err != nil {
		return nil, err
	}
	f := compileAdminFilter(in.Selection.Filter)
	except := idSet(in.Selection.ExceptIDs)
	var ids []int64
	for _, i := range scanAdmin(rows, &f, nil) {
		if id := rows[i].c.ID; !except[id] {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// recheckFunc returns the channels of a bulk change again inside its write (selectionRecheck).
type recheckFunc func() ([]int64, error)

// selectionRecheck returns, for a bulk change by selection that stores, what its write calls first
// inside the transaction: the selection resolved again, refused with model.ErrLiveSelectionChanged
// when it no longer takes Selection.Expected channels; nil for ids and for a dry run, which answers
// with what it finds. Inside s.tx the read pool sees the state the write starts from: the write
// connection holds the only write lock (_txlock immediate), so nothing commits in between.
func (s *Service) selectionRecheck(ctx context.Context, in model.LiveChannelsInput) recheckFunc {
	if in.Selection == nil || in.DryRun {
		return nil
	}
	// Programme loads are read before the write: the job queue reads through the write pool, whose
	// one connection the transaction holds. A load that starts or ends in between only moves
	// channels into or out of the guide value «loading».
	loading, loadErr := s.guideLoading(ctx)
	return func() ([]int64, error) {
		if loadErr != nil {
			return nil, loadErr
		}
		ids, err := s.selectedLoading(ctx, in, loading)
		if err != nil {
			return nil, err
		}
		if len(ids) != in.Selection.Expected {
			return nil, model.ErrLiveSelectionChanged
		}
		return ids, nil
	}
}

// apply returns the channels resolved again; a nil recheckFunc keeps ids.
func (r recheckFunc) apply(ids []int64) ([]int64, error) {
	if r == nil {
		return ids, nil
	}
	return r()
}

// validateBulk checks a bulk change (20.3.6): ids or a selection, exactly one change, its values.
func validateBulk(in model.LiveChannelsInput) *model.ValidationError {
	var verr *model.ValidationError
	switch {
	case in.Selection == nil && len(in.IDs) == 0:
		verr = verr.Add("ids", "required")
	case in.Selection != nil && len(in.IDs) > 0:
		verr = verr.Add("ids", "invalid_value")
	case len(in.IDs) > bulkMax: // its own code: the page says «höchstens 5000»
		verr = verr.Add("ids", "too_long")
	}
	if in.Selection != nil {
		verr = validateAdminFilter(verr, "selection", in.Selection.Filter)
		if len(in.Selection.ExceptIDs) > bulkMax || in.Selection.Expected < 0 {
			verr = verr.Add("selection", "invalid_value")
		}
	}
	changes := 0
	for _, set := range []bool{in.Enabled != nil, in.KeepWarm != nil, in.AddGroupID != nil, in.AddGroupName != nil,
		in.RemoveGroupID != nil, in.NumberFrom != nil, in.Epg != nil, in.TakeOut} {
		if set {
			changes++
		}
	}
	switch {
	case changes == 0:
		verr = verr.Add("change", "required")
	case changes > 1:
		verr = verr.Add("change", "invalid_value")
	}
	if in.NumberFrom != nil && (*in.NumberFrom < 1 || *in.NumberFrom > numberMax) {
		verr = verr.Add("numberFrom", "invalid_value")
	}
	switch in.NumberOrder {
	case "", model.LiveSortNumber, model.LiveSortName:
		if in.NumberOrder != "" && in.NumberFrom == nil {
			verr = verr.Add("numberOrder", "invalid_value")
		}
	default:
		verr = verr.Add("numberOrder", "invalid_value")
	}
	if in.AddGroupName != nil {
		if _, err := groupName(*in.AddGroupName); err != nil {
			verr = verr.Add("addGroupName", "invalid_value")
		}
	}
	if in.Epg != nil {
		switch in.Epg.Mode {
		case model.LiveEpgBulkConfirm, model.LiveEpgBulkNone:
		case model.LiveEpgBulkSearchSource:
			if in.Epg.SourceID < 1 {
				verr = verr.Add("epg", "invalid_value")
			}
		default:
			verr = verr.Add("epg", "invalid_value")
		}
	}
	return verr
}

// UpdateChannels answers updateLiveChannels (package 14.4, 20.3.6): one change for the channels of
// ids or of a selection; with DryRun the plan without storing. A selection is resolved again inside
// the write (selectionRecheck). Unknown ids are left out, an unknown group is model.ErrNotFound.
// *model.ValidationError, *model.LiveFieldError (keep_warm_exceeds_slots, too_many_groups, last_list),
// model.ErrLiveSelectionChanged.
func (s *Service) UpdateChannels(ctx context.Context, in model.LiveChannelsInput) (model.LiveChannelsResult, error) {
	if verr := validateBulk(in); verr != nil {
		return model.LiveChannelsResult{}, verr
	}
	ids, err := s.selectedChannels(ctx, in)
	if err != nil {
		return model.LiveChannelsResult{}, err
	}
	recheck := s.selectionRecheck(ctx, in)
	switch {
	case in.TakeOut:
		t, err := s.takeOutChannels(ctx, ids, in.DryRun, recheck)
		if err != nil {
			return model.LiveChannelsResult{}, err
		}
		return model.LiveChannelsResult{Updated: t.Channels, Skipped: t.Skipped, Removal: t.Facts}, nil
	case in.NumberFrom != nil:
		return s.numberChannels(ctx, ids, *in.NumberFrom, in.NumberOrder, in.DryRun, recheck)
	case in.Epg != nil:
		return s.bulkEpg(ctx, ids, *in.Epg, in.DryRun, recheck)
	case in.AddGroupName != nil:
		return s.addToNamedGroup(ctx, ids, *in.AddGroupName, in.DryRun, recheck)
	}
	return s.bulkSwitches(ctx, ids, in, recheck)
}

// groupDryCount is what a dry run of a change into a group (add) or out of it says: the known
// channels of ids not in the group yet, or those in it, as the write counts the rows it changes.
func (s *Service) groupDryCount(ctx context.Context, ids []int64, group int64, add bool) (int, error) {
	rows, err := liveq.New(s.db.Read).ListLiveGroupMembers(ctx, group)
	if err != nil {
		return 0, fmt.Errorf("live: group members: %w", err)
	}
	in := make(map[int64]bool, len(rows))
	for _, r := range rows {
		in[r.ChannelID] = true
	}
	n := 0
	for _, id := range s.knownChannels(ids) {
		if in[id] != add {
			n++
		}
	}
	return n, nil
}

// knownChannels returns those of the ids the catalog holds.
func (s *Service) knownChannels(ids []int64) []int64 {
	cat := s.cat.Load()
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if cat.byID[id] != nil {
			out = append(out, id)
		}
	}
	return out
}

// bulkSwitches is the change of on and off, keeping warm, into a group or out of one. The channel of a
// source with a draft is neither switched on nor put into a group (withoutDrafts); out of its last group
// none goes (lastListRefused).
func (s *Service) bulkSwitches(ctx context.Context, ids []int64, in model.LiveChannelsInput, recheck recheckFunc) (model.LiveChannelsResult, error) {
	var out model.LiveChannelsResult
	var groups []int64
	for _, g := range []*int64{in.AddGroupID, in.RemoveGroupID} {
		if g != nil {
			groups = append(groups, *g)
		}
	}
	warm := in.KeepWarm != nil && *in.KeepWarm
	brings := (in.Enabled != nil && *in.Enabled) || in.AddGroupID != nil
	if warm {
		if err := s.keepWarmRefused("keepWarm", ids); err != nil {
			return out, err
		}
	}
	if in.DryRun {
		if err := s.groupsExist(ctx, liveq.New(s.db.Read), groups); err != nil {
			return out, err
		}
		if in.RemoveGroupID != nil {
			if err := lastListRefused(ctx, liveq.New(s.db.Read), "removeGroupId", ids, *in.RemoveGroupID); err != nil {
				return out, err
			}
		}
		if brings {
			var err error
			if ids, err = withoutDrafts(ctx, liveq.New(s.db.Read), ids); err != nil {
				return out, err
			}
		}
		known := s.knownChannels(ids)
		out.Updated = len(known)
		if len(groups) == 1 {
			n, err := s.groupDryCount(ctx, ids, groups[0], in.AddGroupID != nil)
			if err != nil {
				return out, err
			}
			out.Updated = n
		}
		if in.Enabled != nil && !*in.Enabled {
			f := &model.LiveRemovalFacts{Watching: []model.LiveRemovalViewer{}}
			s.watchingFacts(f, idSet(known))
			out.Watching, out.WatchingCount = f.Watching, f.WatchingCount
		}
		return out, nil
	}
	var n int64
	err := s.tx(ctx, func(q *liveq.Queries) error {
		var err error
		if ids, err = recheck.apply(ids); err != nil {
			return err
		}
		if err := s.groupsExist(ctx, q, groups); err != nil { // inside the write: a group deleted meanwhile is 404
			return err
		}
		if in.RemoveGroupID != nil {
			if err := lastListRefused(ctx, q, "removeGroupId", ids, *in.RemoveGroupID); err != nil {
				return err
			}
		}
		if brings {
			if ids, err = withoutDrafts(ctx, q, ids); err != nil {
				return err
			}
		}
		if warm { // again inside the write, against the database: one kept warm meanwhile counts
			if err := s.keepWarmRefusedTx(ctx, q, "keepWarm", ids); err != nil {
				return err
			}
		}
		for part := range slices.Chunk(ids, bulkMax) {
			var c int64
			var err error
			switch {
			case in.Enabled != nil:
				c, err = q.UpdateLiveChannelsEnabled(ctx, liveq.UpdateLiveChannelsEnabledParams{Enabled: boolInt(*in.Enabled), Ids: part})
			case in.KeepWarm != nil:
				c, err = q.UpdateLiveChannelsKeepWarm(ctx, liveq.UpdateLiveChannelsKeepWarmParams{KeepWarm: boolInt(*in.KeepWarm), Ids: part})
			case in.AddGroupID != nil:
				c, err = q.AddLiveChannelsToGroup(ctx, liveq.AddLiveChannelsToGroupParams{GroupID: *in.AddGroupID, ChannelIds: part})
			case in.RemoveGroupID != nil:
				c, err = q.RemoveLiveChannelsFromGroup(ctx, liveq.RemoveLiveChannelsFromGroupParams{GroupID: *in.RemoveGroupID, ChannelIds: part})
			}
			if err != nil {
				return fmt.Errorf("update channels: %w", err)
			}
			n += c
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	if err := s.reload(ctx); err != nil {
		return out, err
	}
	if in.Enabled != nil && *in.Enabled {
		s.queueLogos(ctx) // once per call: the channels switched on get logos not fetched yet now
	}
	out.Updated = int(n)
	return out, nil
}

// addToNamedGroup puts the channels into the group of that name without regard to case, made as an
// own group at the end when missing (*model.LiveFieldError too_many_groups beyond groupsMax). The
// channel of a source with a draft is left out (withoutDrafts).
func (s *Service) addToNamedGroup(ctx context.Context, ids []int64, name string, dryRun bool, recheck recheckFunc) (model.LiveChannelsResult, error) {
	name, _ = groupName(name) // validated by validateBulk
	var out model.LiveChannelsResult
	find := func(q *liveq.Queries) (id int64, count int, err error) {
		rows, err := q.ListLiveGroups(ctx)
		if err != nil {
			return 0, 0, fmt.Errorf("list groups: %w", err)
		}
		for _, r := range rows {
			if asciiLower(r.Name) == asciiLower(name) {
				return r.ID, len(rows), nil
			}
		}
		return 0, len(rows), nil
	}
	if dryRun {
		q := liveq.New(s.db.Read)
		ids, err := withoutDrafts(ctx, q, ids)
		if err != nil {
			return out, err
		}
		id, count, err := find(q)
		if err != nil {
			return out, err
		}
		if id == 0 && count >= groupsMax {
			return out, &model.LiveFieldError{Field: "addGroupName", Code: model.LiveTooManyGroups}
		}
		out.GroupID, out.Updated = id, len(s.knownChannels(ids))
		if id != 0 { // as the write counts: the channels not in the group yet
			if out.Updated, err = s.groupDryCount(ctx, ids, id, true); err != nil {
				return out, err
			}
		}
		return out, nil
	}
	var n int64
	err := s.tx(ctx, func(q *liveq.Queries) error {
		var err error
		if ids, err = recheck.apply(ids); err != nil {
			return err
		}
		if ids, err = withoutDrafts(ctx, q, ids); err != nil {
			return err
		}
		id, count, err := find(q)
		if err != nil {
			return err
		}
		if id == 0 {
			if count >= groupsMax {
				return &model.LiveFieldError{Field: "addGroupName", Code: model.LiveTooManyGroups}
			}
			g, err := q.InsertLiveGroup(ctx, liveq.InsertLiveGroupParams{Name: name, Now: s.now().UnixMilli()})
			if err != nil {
				return fmt.Errorf("insert group: %w", err)
			}
			id = g.ID
		}
		out.GroupID = id
		for part := range slices.Chunk(ids, bulkMax) {
			c, err := q.AddLiveChannelsToGroup(ctx, liveq.AddLiveChannelsToGroupParams{GroupID: id, ChannelIds: part})
			if err != nil {
				return fmt.Errorf("add channels to group: %w", err)
			}
			n += c
		}
		return nil
	})
	if err != nil {
		return model.LiveChannelsResult{}, err
	}
	out.Updated = int(n)
	return out, s.reload(ctx)
}

// numbering is one channel of numberChannels.
type numbering struct {
	id     int64
	name   string
	before int
	key    []byte // the collation key of name, when sorting by name
}

// numberChannels gives the channels consecutive numbers from `from` in the order of their numbers so
// far or of their names; the numbers of the other channels are skipped. The plan names the first four
// and the last; past 99999 it is a dry run's ExceedsMax and a write's 422 (numberFrom,
// numbers_exceed_max). The plan is made inside the write, so a number taken meanwhile is skipped.
func (s *Service) numberChannels(ctx context.Context, ids []int64, from int, order string, dryRun bool, recheck recheckFunc) (model.LiveChannelsResult, error) {
	var out model.LiveChannelsResult
	plan := func(q *liveq.Queries) ([]numbering, []int, error) {
		rows, err := q.ListLiveAdminChannels(ctx, liveq.ListLiveAdminChannelsParams{})
		if err != nil {
			return nil, nil, fmt.Errorf("live: list channels: %w", err)
		}
		chosen := idSet(ids)
		taken := map[int]bool{}
		var list []numbering
		for _, r := range rows {
			if !chosen[r.ID] {
				if r.Number.Valid {
					taken[int(r.Number.Int64)] = true
				}
				continue
			}
			c := adminChannelRow(r)
			list = append(list, numbering{id: r.ID, name: c.Name, before: c.Number})
		}
		if order == model.LiveSortName {
			col, buf := newCollator(), &collate.Buffer{}
			for i := range list {
				list[i].key = col.KeyFromString(buf, list[i].name)
			}
			slices.SortStableFunc(list, func(a, b numbering) int { return bytes.Compare(a.key, b.key) })
		}
		numbers := make([]int, len(list))
		n, skipped := from, 0
		for i := range list {
			for taken[n] {
				n++
				skipped++
			}
			numbers[i] = n
			n++
		}
		out.Numbers = &model.LiveNumberPlan{First: []model.LiveNumberItem{}, Skipped: skipped}
		for i, c := range list {
			item := model.LiveNumberItem{ChannelID: c.id, Name: c.name, Before: c.before, Number: numbers[i]}
			if i < 4 {
				out.Numbers.First = append(out.Numbers.First, item)
			}
			if i == len(list)-1 {
				out.Numbers.Last = &item
				out.Numbers.ExceedsMax = item.Number > numberMax
			}
		}
		out.Updated = len(list)
		return list, numbers, nil
	}
	if dryRun {
		_, _, err := plan(liveq.New(s.db.Read))
		return out, err
	}
	err := s.tx(ctx, func(q *liveq.Queries) error {
		var err error
		if ids, err = recheck.apply(ids); err != nil {
			return err
		}
		list, numbers, err := plan(q)
		if err != nil {
			return err
		}
		if out.Numbers.ExceedsMax {
			return (&model.ValidationError{}).Add("numberFrom", model.LiveNumbersExceedMax)
		}
		ids := make([]int64, len(list))
		for i, c := range list {
			ids[i] = c.id
		}
		for part := range slices.Chunk(ids, bulkMax) {
			if err := q.ClearLiveChannelNumbers(ctx, part); err != nil {
				return fmt.Errorf("clear numbers: %w", err)
			}
		}
		for i, c := range list {
			if err := q.SetLiveChannelNumber(ctx, liveq.SetLiveChannelNumberParams{Number: sql.NullInt64{Int64: int64(numbers[i]), Valid: true},
				ID: c.id}); err != nil {
				return fmt.Errorf("set number: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return model.LiveChannelsResult{}, err
	}
	return out, s.reload(ctx)
}

// bulkEpg is the programme-data change of updateLiveChannels: confirm the suggestions (the best
// candidate becomes a mapping by hand), «Keine» (a mapping by hand without a source), or a search in
// one programme source (epg.Match of the channels against what the source stored; a source never
// loaded is queued instead).
func (s *Service) bulkEpg(ctx context.Context, ids []int64, in model.LiveChannelsEpg, dryRun bool, recheck recheckFunc) (model.LiveChannelsResult, error) {
	var out model.LiveChannelsResult
	sug := map[int64][]epg.Candidate{}
	if m := s.suggest.Load(); m != nil {
		sug = *m
	}
	switch in.Mode {
	case model.LiveEpgBulkConfirm:
		withSuggestion := func(ids []int64) []int64 {
			var with []int64
			for _, id := range ids {
				if len(sug[id]) > 0 {
					with = append(with, id)
				}
			}
			return with
		}
		with := withSuggestion(ids)
		n := len(with)
		out.Suggested, out.Updated = &n, n
		if dryRun || (n == 0 && recheck == nil) {
			return out, nil
		}
		err := s.tx(ctx, func(q *liveq.Queries) error {
			again, err := recheck.apply(ids)
			if err != nil {
				return err
			}
			with = withSuggestion(again)
			for _, id := range with {
				c := sug[id][0] // the most similar first (epg.Match)
				if err := q.SetLiveChannelEpgMapping(ctx, liveq.SetLiveChannelEpgMappingParams{EpgMode: model.LiveEpgManual,
					EpgSourceID: sql.NullInt64{Int64: c.SourceID, Valid: true}, EpgChannelID: nullString(c.EpgID), ID: id}); err != nil {
					return fmt.Errorf("store mapping: %w", err)
				}
			}
			return nil
		})
		if err != nil {
			return model.LiveChannelsResult{}, err
		}
		n = len(with)
		out.Suggested, out.Updated = &n, n
		if n == 0 {
			return out, nil
		}
		s.dropSuggestions(with, nil)
		return out, s.RefreshEpg(ctx) // the programmes of the new mappings come with the load
	case model.LiveEpgBulkNone:
		known := s.knownChannels(ids)
		out.Updated = len(known)
		if dryRun || (len(known) == 0 && recheck == nil) {
			return out, nil
		}
		err := s.tx(ctx, func(q *liveq.Queries) error {
			again, err := recheck.apply(ids)
			if err != nil {
				return err
			}
			known = s.knownChannels(again)
			for _, id := range known {
				if err := q.SetLiveChannelEpgMapping(ctx, liveq.SetLiveChannelEpgMappingParams{EpgMode: model.LiveEpgManual, ID: id}); err != nil {
					return fmt.Errorf("store mapping: %w", err)
				}
			}
			return nil
		})
		if err != nil {
			return model.LiveChannelsResult{}, err
		}
		out.Updated = len(known)
		s.dropSuggestions(known, nil)
		s.refreshNowNext(ctx)
		return out, nil
	}
	return s.searchGuideSource(ctx, ids, in.SourceID, dryRun, recheck)
}

// dropSuggestions replaces the suggestions of the channels by next (nil: none).
func (s *Service) dropSuggestions(ids []int64, next map[int64][]epg.Candidate) {
	old := s.suggest.Load()
	merged := map[int64][]epg.Candidate{}
	if old != nil {
		maps.Copy(merged, *old)
	}
	for _, id := range ids {
		delete(merged, id)
	}
	for id, c := range next {
		merged[id] = c
	}
	s.suggest.Store(&merged)
}

// searchGuideSource maps the channels in one programme source (13.3: by id, then by the full name;
// the rest get suggestions of that source; mappings by hand stay). Updated counts the channels
// mapped. A source never loaded is queued (LoadQueued) and nothing is mapped; an unknown source or one
// of another kind is a *model.ValidationError on epg.
func (s *Service) searchGuideSource(ctx context.Context, ids []int64, sourceID int64, dryRun bool, recheck recheckFunc) (model.LiveChannelsResult, error) {
	var out model.LiveChannelsResult
	src, err := s.sourceRow(ctx, sourceID)
	if errors.Is(err, model.ErrNotFound) || (err == nil && src.Kind != model.LiveSourceGuide) {
		return out, (&model.ValidationError{}).Add("epg", "invalid_value")
	}
	if err != nil {
		return out, err
	}
	q := liveq.New(s.db.Read)
	sync, err := q.GetLiveGuideSourceSync(ctx, sourceID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, fmt.Errorf("live: guide source: %w", err)
	}
	if !sync.SyncAt.Valid {
		if !dryRun {
			if err := s.RefreshEpgSource(ctx, sourceID); err != nil {
				return out, err
			}
		}
		out.LoadQueued = true
		return out, nil
	}
	now := s.now()
	stored, err := q.ListLiveEpgChannels(ctx, liveq.ListLiveEpgChannelsParams{Now: now.UnixMilli(), Until: now.Add(upcomingSpan).UnixMilli()})
	if err != nil {
		return out, fmt.Errorf("live: list guide channels: %w", err)
	}
	var theirs []epg.Theirs
	for _, r := range stored {
		if r.SourceID != sourceID {
			continue
		}
		var names []string
		_ = json.Unmarshal([]byte(r.Names), &names) // the column holds a JSON array (CHECK)
		theirs = append(theirs, epg.Theirs{SourceID: r.SourceID, ID: r.EpgChannelID, Names: names, Upcoming: r.Upcoming == 1})
	}
	chans, err := q.ListLiveEpgMappings(ctx)
	if err != nil {
		return out, fmt.Errorf("live: list mappings: %w", err)
	}
	chosen := idSet(ids)
	var ours []epg.Ours
	byID := map[int64]liveq.ListLiveEpgMappingsRow{}
	for _, c := range chans {
		if !chosen[c.ID] {
			continue
		}
		name := c.Name
		if c.OwnName.Valid {
			name = c.OwnName.String
		}
		ours = append(ours, epg.Ours{ChannelID: c.ID, TvgID: c.TvgID.String, Name: name, Mode: c.EpgMode,
			SourceID: c.EpgSourceID.Int64, EpgID: c.EpgChannelID.String})
		byID[c.ID] = c
	}
	var mapped []epg.Result
	suggestions := map[int64][]epg.Candidate{}
	var touched []int64
	for _, r := range epg.Match(ours, theirs) {
		c := byID[r.ChannelID]
		if c.EpgMode == model.LiveEpgManual || c.EpgMode == model.LiveEpgStale {
			continue // a mapping by hand stays, also «Keine» and a stale one (as epg.Match keeps them)
		}
		touched = append(touched, r.ChannelID)
		if r.Mode == model.LiveEpgByID || r.Mode == model.LiveEpgByName {
			mapped = append(mapped, r)
		} else if len(r.Candidates) > 0 {
			suggestions[r.ChannelID] = r.Candidates
		}
	}
	out.Updated = len(mapped)
	if dryRun {
		return out, nil
	}
	var still map[int64]bool // the channels still selected inside the write
	err = s.tx(ctx, func(q *liveq.Queries) error {
		again, err := recheck.apply(ids)
		if err != nil {
			return err
		}
		still = idSet(again)
		out.Updated = 0
		for _, r := range mapped {
			if !still[r.ChannelID] { // the selection holds as many channels, but not this one any more
				continue
			}
			out.Updated++
			c := byID[r.ChannelID]
			// Only while the channel has the mapping read above: one set by hand meanwhile stays.
			if err := q.SetLiveChannelEpgMappingIfUnchanged(ctx, liveq.SetLiveChannelEpgMappingIfUnchangedParams{EpgMode: r.Mode,
				EpgSourceID: sql.NullInt64{Int64: r.SourceID, Valid: true}, EpgChannelID: nullString(r.EpgID), ID: r.ChannelID,
				WasMode: c.EpgMode, WasSourceID: c.EpgSourceID, WasChannelID: c.EpgChannelID}); err != nil {
				return fmt.Errorf("store mapping: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return model.LiveChannelsResult{}, err
	}
	// Suggestions change only for the channels still selected: one that left the selection keeps its.
	touched = slices.DeleteFunc(touched, func(id int64) bool { return !still[id] })
	maps.DeleteFunc(suggestions, func(id int64, _ []epg.Candidate) bool { return !still[id] })
	s.dropSuggestions(touched, suggestions)
	if len(mapped) == 0 {
		return out, nil
	}
	return out, s.RefreshEpgSource(ctx, sourceID) // the programmes of the new mappings come with the load
}
