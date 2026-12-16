package live

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Channel groups as a managed list (concept 31 package 10, plan k31-paket-10 D4 and D8): the
// administrator names, orders and deletes them; a sync puts a new channel into the group made for
// its group in the source and makes that group at the end when it is missing.

// groupsMax (admin.go) also caps the groups (contract LiveGroupList); a sync beyond it leaves a new
// channel without a group.

// sourceLabelMax caps the name of the source a sync appends to a group name that is taken.
const sourceLabelMax = 40

// placeMax caps the channels of one placeLiveGroupChannels (contract LiveGroupPlace).
const placeMax = 50000

// effectiveOn reports whether a channel is on for the viewers (package 12, D3): its own switch is on,
// its source lists it, and it is in no group or in at least one group that is not hidden. Every
// reader of «on» goes through it: the catalog (list, favourites, streams, keeping warm, neighbours,
// pauses, the recheck) and the administration's list (groupHidden, the filters).
func effectiveOn(enabled, missing bool, groups []int64, hidden map[int64]bool) bool {
	if !enabled || missing {
		return false
	}
	if len(groups) == 0 {
		return true
	}
	for _, g := range groups {
		if !hidden[g] {
			return true
		}
	}
	return false
}

// ListGroups answers listLiveGroups: every group in the order of the administration with the
// count of its channels, the disabled and the missing ones too.
func (s *Service) ListGroups(ctx context.Context) ([]model.LiveAdminGroup, error) {
	rows, err := liveq.New(s.db.Read).ListLiveGroups(ctx)
	if err != nil {
		return nil, fmt.Errorf("live: list groups: %w", err)
	}
	out := make([]model.LiveAdminGroup, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.LiveAdminGroup{ID: r.ID, Name: r.Name, ChannelCount: int(r.ChannelCount), Hidden: r.Hidden == 1})
	}
	return out, nil
}

// CreateGroup answers createLiveGroup: a group without channels behind the last one;
// *model.ValidationError (name required, too_long), *model.LiveFieldError (name taken,
// too_many_groups).
func (s *Service) CreateGroup(ctx context.Context, name string) (model.LiveAdminGroup, error) {
	name, err := groupName(name)
	if err != nil {
		return model.LiveAdminGroup{}, err
	}
	var out model.LiveAdminGroup
	err = s.tx(ctx, func(q *liveq.Queries) error {
		rows, err := q.ListLiveGroups(ctx)
		if err != nil {
			return fmt.Errorf("list groups: %w", err)
		}
		if len(rows) >= groupsMax {
			return &model.LiveFieldError{Field: "name", Code: model.LiveTooManyGroups}
		}
		if err := nameFree(ctx, q, name, 0); err != nil {
			return err
		}
		g, err := q.InsertLiveGroup(ctx, liveq.InsertLiveGroupParams{Name: name, Now: s.now().UnixMilli()})
		if err != nil {
			return fmt.Errorf("insert group: %w", err)
		}
		out = model.LiveAdminGroup{ID: g.ID, Name: g.Name}
		return nil
	})
	if err != nil {
		return model.LiveAdminGroup{}, err
	}
	return out, s.reload(ctx)
}

// UpdateGroup answers updateLiveGroup: a new name (the group keeps its group in the source, D4)
// and hiding it from the viewers (package 12, D3); nil keeps the value, one of them is required.
// model.ErrNotFound, *model.ValidationError (name), *model.LiveFieldError (name taken).
func (s *Service) UpdateGroup(ctx context.Context, id int64, name *string, hidden *bool) (model.LiveAdminGroup, error) {
	if id < 1 {
		return model.LiveAdminGroup{}, model.ErrNotFound
	}
	if name == nil && hidden == nil {
		return model.LiveAdminGroup{}, (&model.ValidationError{}).Add("name", "required")
	}
	var clean string
	if name != nil {
		var err error
		if clean, err = groupName(*name); err != nil {
			return model.LiveAdminGroup{}, err
		}
	}
	err := s.tx(ctx, func(q *liveq.Queries) error {
		var n int64
		var err error
		if name != nil {
			if err := nameFree(ctx, q, clean, id); err != nil {
				return err
			}
			if n, err = q.RenameLiveGroup(ctx, liveq.RenameLiveGroupParams{Name: clean, ID: id}); err != nil {
				return fmt.Errorf("rename group: %w", err)
			}
			// A group of a source makes it again under its new name, should it be deleted (9.3).
			if err := q.RenameLiveSourceGroupTargets(ctx, liveq.RenameLiveSourceGroupTargetsParams{Name: sql.NullString{String: clean, Valid: true},
				ID: sql.NullInt64{Int64: id, Valid: true}}); err != nil {
				return fmt.Errorf("rename group targets: %w", err)
			}
		}
		if hidden != nil {
			if n, err = q.SetLiveGroupHidden(ctx, liveq.SetLiveGroupHiddenParams{Hidden: boolInt(*hidden), ID: id}); err != nil {
				return fmt.Errorf("hide group: %w", err)
			}
		}
		if n == 0 {
			return model.ErrNotFound
		}
		return nil
	})
	if err != nil {
		return model.LiveAdminGroup{}, err
	}
	if err := s.reload(ctx); err != nil {
		return model.LiveAdminGroup{}, err
	}
	groups, err := s.ListGroups(ctx)
	if err != nil {
		return model.LiveAdminGroup{}, err
	}
	for _, g := range groups {
		if g.ID == id {
			return g, nil
		}
	}
	return model.LiveAdminGroup{}, model.ErrNotFound
}

// DeleteGroup answers deleteLiveGroup: the group and its assignments go, the channels stay. A later
// sync makes the group again for a new channel of its group in the source (Marco's answer F1).
func (s *Service) DeleteGroup(ctx context.Context, id int64) error {
	if id < 1 {
		return model.ErrNotFound
	}
	n, err := liveq.New(s.db.Write).DeleteLiveGroup(ctx, id)
	if err != nil {
		return fmt.Errorf("live: delete group: %w", err)
	}
	if n == 0 {
		return model.ErrNotFound
	}
	return s.reload(ctx)
}

// SetGroupOrder answers setLiveGroupOrder: ids is the new order; a group it leaves out (one a sync
// made meanwhile) goes behind the named ones in its previous order. None, an unknown id or one
// twice is a *model.ValidationError on groupIds.
func (s *Service) SetGroupOrder(ctx context.Context, ids []int64) error {
	err := s.tx(ctx, func(q *liveq.Queries) error {
		rows, err := q.ListLiveGroups(ctx)
		if err != nil {
			return fmt.Errorf("list groups: %w", err)
		}
		known := make(map[int64]bool, len(rows))
		for _, r := range rows {
			known[r.ID] = true
		}
		if len(ids) == 0 && len(rows) > 0 {
			return (&model.ValidationError{}).Add("groupIds", "invalid_value")
		}
		for _, id := range ids {
			if !known[id] {
				return (&model.ValidationError{}).Add("groupIds", "invalid_value")
			}
			delete(known, id) // a second time is unknown
		}
		for _, r := range rows { // in their previous order
			if known[r.ID] {
				ids = append(ids, r.ID)
			}
		}
		for i, id := range ids {
			if _, err := q.SetLiveGroupPosition(ctx, liveq.SetLiveGroupPositionParams{Position: int64(i), ID: id}); err != nil {
				return fmt.Errorf("set group position: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.reload(ctx)
}

// ListGroupChannels answers listLiveGroupChannels: every channel of the group, the disabled and the
// missing ones too, in the order of the group (package 12, D6); model.ErrNotFound for an unknown
// group.
func (s *Service) ListGroupChannels(ctx context.Context, id int64) ([]model.LiveAdminChannel, error) {
	if err := s.groupsExist(ctx, liveq.New(s.db.Read), []int64{id}); err != nil {
		return nil, err
	}
	q := liveq.New(s.db.Read)
	members, err := q.ListLiveGroupMembers(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("live: list group members: %w", err)
	}
	rows, err := q.ListLiveAdminChannels(ctx, liveq.ListLiveAdminChannelsParams{})
	if err != nil {
		return nil, fmt.Errorf("live: list channels: %w", err)
	}
	byID := make(map[int64]liveq.ListLiveAdminChannelsRow, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}
	groups, _, hidden, err := s.channelGroups(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]model.LiveAdminChannel, 0, len(members))
	for _, m := range members {
		if r, ok := byID[m.ChannelID]; ok {
			out = append(out, s.adminChannel(r, groups, hidden))
		}
	}
	return out, nil
}

// PlaceGroupChannels answers placeLiveGroupChannels (package 12, D8): the channels, in their order,
// go in front of in.Before or, with 0, at the end of the group; a channel already in the group moves
// there. When in.Before is one of the channels, they go in front of the next channel of the group
// that is not. in.From (not the group) loses them in the same transaction. Unknown channels are
// skipped. model.ErrNotFound for an unknown group or From, *model.ValidationError for channelIds
// (none, too many) and beforeChannelId (not in the group).
func (s *Service) PlaceGroupChannels(ctx context.Context, groupID int64, in model.LiveGroupPlace) error {
	ids := make([]int64, 0, len(in.ChannelIDs))
	placing := make(map[int64]bool, len(in.ChannelIDs))
	for _, id := range in.ChannelIDs {
		if !placing[id] {
			placing[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || len(ids) > placeMax {
		return (&model.ValidationError{}).Add("channelIds", "invalid_value")
	}
	check := []int64{groupID}
	if in.From != 0 {
		check = append(check, in.From)
	}
	err := s.tx(ctx, func(q *liveq.Queries) error {
		if err := s.groupsExist(ctx, q, check); err != nil { // inside the write: a group deleted meanwhile is 404
			return err
		}
		members, err := q.ListLiveGroupMembers(ctx, groupID)
		if err != nil {
			return fmt.Errorf("list group members: %w", err)
		}
		at := int64(-1) // the position the channels take, -1 = at the end
		if in.Before != 0 {
			found := false
			for _, m := range members {
				if m.ChannelID == in.Before {
					found = true
				}
				if found && !placing[m.ChannelID] {
					at = m.Position
					break
				}
			}
			if !found {
				return (&model.ValidationError{}).Add("beforeChannelId", "invalid_value")
			}
		}
		if at < 0 {
			if at, err = q.LiveGroupEndPosition(ctx, groupID); err != nil {
				return fmt.Errorf("group end: %w", err)
			}
		} else if err := q.ShiftLiveGroupPositions(ctx, liveq.ShiftLiveGroupPositionsParams{
			Count: int64(len(ids)), GroupID: groupID, Position: at}); err != nil {
			return fmt.Errorf("shift group positions: %w", err)
		}
		for i, id := range ids {
			if _, err := q.PlaceLiveChannelInGroup(ctx, liveq.PlaceLiveChannelInGroupParams{
				GroupID: groupID, Position: at + int64(i), ChannelID: id}); err != nil {
				return fmt.Errorf("place channel: %w", err)
			}
		}
		if in.From != 0 && in.From != groupID {
			for part := range slices.Chunk(ids, bulkMax) { // within the bound of SQL variables
				if _, err := q.RemoveLiveChannelsFromGroup(ctx, liveq.RemoveLiveChannelsFromGroupParams{
					GroupID: in.From, ChannelIds: part}); err != nil {
					return fmt.Errorf("remove channels from group: %w", err)
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.reload(ctx)
}

// groupName cleans a name of the administration: no control characters, no surrounding spaces,
// 1 to 100 characters.
func groupName(name string) (string, error) {
	name = model.CleanDeviceName(name, 0)
	switch {
	case name == "":
		return "", (&model.ValidationError{}).Add("name", "required")
	case utf8.RuneCountInString(name) > nameMaxLen:
		return "", (&model.ValidationError{}).Add("name", "too_long")
	}
	return name, nil
}

// nameFree reports *model.LiveFieldError (name taken) when a group other than self has the name
// without regard to case.
func nameFree(ctx context.Context, q *liveq.Queries, name string, self int64) error {
	other, err := q.LiveGroupWithName(ctx, name)
	if err != nil {
		return fmt.Errorf("group name: %w", err)
	}
	if other != 0 && other != self {
		return &model.LiveFieldError{Field: "name", Code: model.LiveGroupTaken}
	}
	return nil
}

// sourceGroups finds the groups of the source and the viewers' groups of the new channels of one
// sync (D4, package 14.1), inside its transaction.
type sourceGroups struct {
	q        *liveq.Queries
	sourceID int64
	now      int64
	byTitle  map[string]*liveq.ListLiveSourceGroupsRow // the groups of the source by their title
	count    int                                       // the viewers' groups, -1 until read
	label    string                                    // the name of the source, read at the first taken name
}

func newSourceGroups(q *liveq.Queries, sourceID, now int64) *sourceGroups {
	return &sourceGroups{q: q, sourceID: sourceID, now: now, byTitle: map[string]*liveq.ListLiveSourceGroupsRow{}, count: -1}
}

// load reads the groups of the source.
func (g *sourceGroups) load(ctx context.Context) error {
	rows, err := g.q.ListLiveSourceGroups(ctx, g.sourceID)
	if err != nil {
		return fmt.Errorf("list source groups: %w", err)
	}
	for i := range rows {
		g.byTitle[rows[i].Title] = &rows[i]
	}
	return nil
}

// entryGroup returns the group of the source an entry of the group title belongs to ("" for none);
// a group the source did not list so far is made chosen, as new groups came in on until package 14.2.
func (g *sourceGroups) entryGroup(ctx context.Context, title string) (*liveq.ListLiveSourceGroupsRow, error) {
	if sg, ok := g.byTitle[title]; ok {
		return sg, nil
	}
	row, err := g.q.UpsertLiveSourceGroup(ctx, liveq.UpsertLiveSourceGroupParams{SourceID: g.sourceID, Title: title,
		Prefix: namePrefix(title), Chosen: 1, Now: g.now})
	if err != nil {
		return nil, fmt.Errorf("store source group: %w", err)
	}
	sg := &liveq.ListLiveSourceGroupsRow{ID: row.ID, Title: row.Title, Chosen: row.Chosen, GroupID: row.GroupID, GroupName: row.GroupName}
	g.byTitle[title] = sg
	return sg, nil
}

// of returns the viewers' group a new channel of a group of the source goes into, 0 for none: the
// target of the group of the source; else the group a group of that title in any source targets
// (one title, one group, as before package 14); else a new one at the end named like the stored
// group_name or the title; when the name is taken, the name of the source follows in brackets (and
// a number, should that be taken too). The group of the source keeps the result as its target.
// Beyond groupsMax groups the channel stays without one.
func (g *sourceGroups) of(ctx context.Context, sg *liveq.ListLiveSourceGroupsRow) (int64, error) {
	if sg.Title == "" {
		return 0, nil
	}
	if sg.GroupID.Valid {
		return sg.GroupID.Int64, nil
	}
	var id int64
	var name string
	switch row, err := g.q.LiveGroupForSourceTitle(ctx, sg.Title); {
	case err == nil:
		id, name = row.ID, row.Name
	case errors.Is(err, sql.ErrNoRows):
		name = sg.Title
		if sg.GroupName.Valid {
			name = sg.GroupName.String
		}
		if id, name, err = g.create(ctx, name); err != nil {
			return 0, err
		}
	default:
		return 0, fmt.Errorf("group of source title: %w", err)
	}
	if id == 0 {
		return 0, nil
	}
	sg.GroupID, sg.GroupName = sql.NullInt64{Int64: id, Valid: true}, sql.NullString{String: name, Valid: true}
	if err := g.q.SetLiveSourceGroupTarget(ctx, liveq.SetLiveSourceGroupTargetParams{GroupID: sg.GroupID, GroupName: sg.GroupName, ID: sg.ID}); err != nil {
		return 0, fmt.Errorf("store group target: %w", err)
	}
	return id, nil
}

// create makes a viewers' group named like title (freeName) at the end, with this source as its
// origin; 0 and "" beyond groupsMax or without a free name.
func (g *sourceGroups) create(ctx context.Context, title string) (int64, string, error) {
	if g.count < 0 {
		rows, err := g.q.ListLiveGroups(ctx)
		if err != nil {
			return 0, "", fmt.Errorf("list groups: %w", err)
		}
		g.count = len(rows)
	}
	if g.count >= groupsMax {
		return 0, "", nil
	}
	name, err := g.freeName(ctx, title)
	if err != nil || name == "" {
		return 0, "", err
	}
	row, err := g.q.InsertLiveGroup(ctx, liveq.InsertLiveGroupParams{Name: name,
		OriginSourceID: sql.NullInt64{Int64: g.sourceID, Valid: true}, Now: g.now})
	if err != nil {
		return 0, "", fmt.Errorf("insert group: %w", err)
	}
	g.count++
	return row.ID, row.Name, nil
}

// freeName returns the first free name of title, title (source), title (source 2) …; "" when
// none is free.
func (g *sourceGroups) freeName(ctx context.Context, title string) (string, error) {
	for n := 1; n <= groupsMax+1; n++ {
		name := title
		if n > 1 {
			if g.label == "" {
				src, err := g.q.GetLiveSource(ctx, g.sourceID)
				if err != nil {
					return "", fmt.Errorf("get source: %w", err)
				}
				g.label = truncateRunes(src.Name, sourceLabelMax)
			}
			label := g.label
			if n > 2 {
				label += " " + strconv.Itoa(n-1)
			}
			suffix := " (" + label + ")"
			name = truncateRunes(title, nameMaxLen-utf8.RuneCountInString(suffix)) + suffix
		}
		other, err := g.q.LiveGroupWithName(ctx, name)
		if err != nil {
			return "", fmt.Errorf("group name: %w", err)
		}
		if other == 0 {
			return name, nil
		}
	}
	return "", nil
}
