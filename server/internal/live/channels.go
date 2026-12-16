package live

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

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

// ListAdminChannels answers listLiveAdminChannels: every channel by number, of one source, found by
// a part of its name, own name or the name of one of its groups, or by a filter of the contract.
// guide_suggested are the channels with suggestions of the last programme load (13.3 rule 3; kept
// in memory).
func (s *Service) ListAdminChannels(ctx context.Context, f model.LiveAdminChannelFilter) ([]model.LiveAdminChannel, error) {
	rows, err := liveq.New(s.db.Read).ListLiveAdminChannels(ctx, liveq.ListLiveAdminChannelsParams{SourceID: f.SourceID})
	if err != nil {
		return nil, fmt.Errorf("live: list channels: %w", err)
	}
	groups, names, hidden, err := s.channelGroups(ctx)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(f.Q))
	out := make([]model.LiveAdminChannel, 0, len(rows))
	for _, r := range rows {
		c := s.adminChannel(r, groups, hidden)
		if q != "" && !adminChannelMatches(c, q, names) {
			continue
		}
		on := effectiveOn(c.Enabled, !c.MissingSince.IsZero(), c.GroupIDs, hidden)
		if !matchesFilter(c, f.Filter, on, s.suggested(c.ID)) {
			continue
		}
		out = append(out, c)
	}
	return out, nil
}

// adminChannelMatches: q (lower case) is part of the name from the source, the own name or the name
// of one of its groups.
func adminChannelMatches(c model.LiveAdminChannel, q string, groupNames map[int64]string) bool {
	values := []string{c.SourceName, c.OwnName}
	for _, g := range c.GroupIDs {
		values = append(values, groupNames[g])
	}
	for _, v := range values {
		if strings.Contains(strings.ToLower(v), q) {
			return true
		}
	}
	return false
}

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

// matchesFilter: enabled and disabled mean on for the viewers (effectiveOn, package 12 D8).
func matchesFilter(c model.LiveAdminChannel, filter string, on, suggested bool) bool {
	switch filter {
	case "enabled":
		return on
	case "disabled":
		return !on
	case "keep_warm":
		return c.KeepWarm
	case "missing":
		return !c.MissingSince.IsZero()
	case "unplayable":
		return c.Unplayable != ""
	case "no_guide":
		return c.EpgMode == model.LiveEpgNone
	case "guide_suggested":
		return suggested
	}
	return true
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
	return c
}

// adminChannelByID returns one channel, model.ErrNotFound when unknown.
func (s *Service) adminChannelByID(ctx context.Context, id int64) (liveq.ListLiveAdminChannelsRow, error) {
	if id < 1 {
		return liveq.ListLiveAdminChannelsRow{}, model.ErrNotFound
	}
	rows, err := liveq.New(s.db.Read).ListLiveAdminChannels(ctx, liveq.ListLiveAdminChannelsParams{ID: id})
	if err != nil {
		return liveq.ListLiveAdminChannelsRow{}, fmt.Errorf("live: get channel: %w", err)
	}
	if len(rows) == 0 {
		return liveq.ListLiveAdminChannelsRow{}, model.ErrNotFound
	}
	return rows[0], nil
}

// UpdateChannel answers updateLiveChannel: the own name (empty: the name from the source), the
// number (unique, 1 to 99999), the groups (replaced as a set, empty: none; an unknown group is
// model.ErrNotFound), on and off and keeping warm (at most the slots of the login minus one, none on
// a login with one slot, 7.2 and 7.3).
func (s *Service) UpdateChannel(ctx context.Context, id int64, in model.LiveChannelInput) (model.LiveAdminChannel, error) {
	r, err := s.adminChannelByID(ctx, id)
	if err != nil {
		return model.LiveAdminChannel{}, err
	}
	p := liveq.UpdateLiveChannelAdminParams{OwnName: r.OwnName, Number: r.Number, Enabled: r.Enabled,
		KeepWarm: r.KeepWarm, ID: id}
	var verr *model.ValidationError
	var refused *model.LiveFieldError // number_taken or keep_warm_exceeds_slots, after the invalid values
	if in.Name != nil {
		name := model.CleanDeviceName(*in.Name, 0)
		switch {
		case name == "":
			p.OwnName = sql.NullString{}
		case utf8.RuneCountInString(name) > nameMaxLen:
			verr = verr.Add("name", "too_long")
		default:
			p.OwnName = sql.NullString{String: name, Valid: true}
		}
	}
	if in.Number != nil {
		if n := *in.Number; n < 1 || n > numberMax {
			verr = verr.Add("number", "invalid_value")
		} else {
			p.Number = sql.NullInt64{Int64: int64(n), Valid: true} // taken or not: inside the write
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
	if in.Enabled != nil {
		p.Enabled = boolInt(*in.Enabled)
	}
	if in.KeepWarm != nil {
		p.KeepWarm = boolInt(*in.KeepWarm)
		if *in.KeepWarm && r.KeepWarm == 0 && !s.mayKeepWarm([]int64{id}) {
			refused = &model.LiveFieldError{Field: "keepWarm", Code: model.LiveKeepWarmExceedsSlots}
		}
	}
	if verr != nil {
		return model.LiveAdminChannel{}, verr
	}
	// The groups and the number are checked inside the write, so a group deleted or a number taken
	// meanwhile answers 404 or number_taken, not a failed write.
	err = s.tx(ctx, func(q *liveq.Queries) error {
		if in.GroupIDs != nil {
			if err := s.groupsExist(ctx, q, groupIDs); err != nil {
				return err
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
		if refused != nil {
			return refused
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
	if in.Enabled != nil && *in.Enabled {
		s.queueLogos(ctx) // a channel switched on gets a logo not fetched yet now, not with the daily run
	}
	return s.adminChannelOf(ctx, id)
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

// adminChannelOf returns one channel as the administration sees it, with its groups;
// model.ErrNotFound when unknown.
func (s *Service) adminChannelOf(ctx context.Context, id int64) (model.LiveAdminChannel, error) {
	r, err := s.adminChannelByID(ctx, id)
	if err != nil {
		return model.LiveAdminChannel{}, err
	}
	groups, _, hidden, err := s.channelGroups(ctx)
	if err != nil {
		return model.LiveAdminChannel{}, err
	}
	return s.adminChannel(r, groups, hidden), nil
}

// UpdateChannels answers updateLiveChannels: on and off, keeping warm, into a group or out of one
// for many channels at once; unknown ids are left out, an unknown group is model.ErrNotFound. It
// returns how many channels changed.
func (s *Service) UpdateChannels(ctx context.Context, in model.LiveChannelsInput) (int, error) {
	var verr *model.ValidationError
	if len(in.IDs) == 0 || len(in.IDs) > bulkMax {
		verr = verr.Add("ids", "invalid_value")
	}
	if in.Enabled == nil && in.KeepWarm == nil && in.AddGroupID == nil && in.RemoveGroupID == nil {
		verr = verr.Add("enabled", "required")
	}
	if verr != nil {
		return 0, verr
	}
	var groups []int64
	for _, g := range []*int64{in.AddGroupID, in.RemoveGroupID} {
		if g != nil {
			groups = append(groups, *g)
		}
	}
	if in.KeepWarm != nil && *in.KeepWarm && !s.mayKeepWarm(in.IDs) {
		return 0, &model.LiveFieldError{Field: "keepWarm", Code: model.LiveKeepWarmExceedsSlots}
	}
	var n int64
	err := s.tx(ctx, func(q *liveq.Queries) error {
		if err := s.groupsExist(ctx, q, groups); err != nil { // inside the write: a group deleted meanwhile is 404
			return err
		}
		if in.Enabled != nil {
			c, err := q.UpdateLiveChannelsEnabled(ctx, liveq.UpdateLiveChannelsEnabledParams{Enabled: boolInt(*in.Enabled), Ids: in.IDs})
			if err != nil {
				return fmt.Errorf("update channels: %w", err)
			}
			n = max(n, c)
		}
		if in.KeepWarm != nil {
			c, err := q.UpdateLiveChannelsKeepWarm(ctx, liveq.UpdateLiveChannelsKeepWarmParams{KeepWarm: boolInt(*in.KeepWarm), Ids: in.IDs})
			if err != nil {
				return fmt.Errorf("update channels: %w", err)
			}
			n = max(n, c)
		}
		if in.AddGroupID != nil {
			c, err := q.AddLiveChannelsToGroup(ctx, liveq.AddLiveChannelsToGroupParams{GroupID: *in.AddGroupID, ChannelIds: in.IDs})
			if err != nil {
				return fmt.Errorf("add channels to group: %w", err)
			}
			n = max(n, c)
		}
		if in.RemoveGroupID != nil {
			c, err := q.RemoveLiveChannelsFromGroup(ctx, liveq.RemoveLiveChannelsFromGroupParams{GroupID: *in.RemoveGroupID, ChannelIds: in.IDs})
			if err != nil {
				return fmt.Errorf("remove channels from group: %w", err)
			}
			n = max(n, c)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if err := s.reload(ctx); err != nil {
		return 0, err
	}
	if in.Enabled != nil && *in.Enabled {
		s.queueLogos(ctx) // once per call: the channels switched on get logos not fetched yet now
	}
	return int(n), nil
}

// mayKeepWarm reports whether the channels may be kept warm besides those kept so far: per login at
// most its slots minus one (7.2), none on a login with one slot (7.3).
func (s *Service) mayKeepWarm(ids []int64) bool {
	cat := s.cat.Load()
	adding := map[int64]bool{}
	for _, id := range ids {
		adding[id] = true
	}
	kept := map[loginKey]int{}
	for _, c := range cat.byID {
		if c.keepWarm || adding[c.id] {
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
			return false
		}
	}
	return true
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
