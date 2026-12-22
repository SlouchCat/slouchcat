package live

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Channel groups as a managed list (concept 31 package 10, plan k31-paket-10 D4 and D8): the
// administrator names, orders and deletes them; a sync puts a new channel into the group made for
// its group in the source and makes that group at the end when it is missing.

// groupsMax (admin.go) also caps the groups (contract LiveGroupList); a sync beyond it leaves a new
// channel without a group.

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
		out = append(out, model.LiveAdminGroup{ID: r.ID, Name: r.Name, ChannelCount: int(r.ChannelCount), Hidden: r.Hidden == 1,
			OriginSourceID: r.OriginSourceID.Int64, RecreatedBy: int(r.RecreatedBy)})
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
// sync makes the group again for a new channel of its group in the source (Marco's answer F1), under
// the name it had (dropGroups, package 14.4).
func (s *Service) DeleteGroup(ctx context.Context, id int64) error {
	if id < 1 {
		return model.ErrNotFound
	}
	err := s.tx(ctx, func(q *liveq.Queries) error {
		if err := s.groupsExist(ctx, q, []int64{id}); err != nil {
			return err
		}
		return dropGroups(ctx, q, []int64{id})
	})
	if err != nil {
		return err
	}
	return s.reload(ctx)
}

// groupBulkMax caps the ids of updateLiveGroups and deleteLiveGroups (contract: as many as groups).
const groupBulkMax = groupsMax

// validGroupIDs is the check of the ids of a bulk change of groups (field ids).
func validGroupIDs(ids []int64) *model.ValidationError {
	if len(ids) == 0 || len(ids) > groupBulkMax {
		return (&model.ValidationError{}).Add("ids", "invalid_value")
	}
	return nil
}

// UpdateGroups answers updateLiveGroups (package 14.4): hides or shows every group of ids; unknown
// ids are left out. It returns how many groups changed. *model.ValidationError (ids).
func (s *Service) UpdateGroups(ctx context.Context, ids []int64, hidden bool) (int, error) {
	if verr := validGroupIDs(ids); verr != nil {
		return 0, verr
	}
	var n int64
	err := s.tx(ctx, func(q *liveq.Queries) error {
		for _, id := range slices.Compact(slices.Sorted(slices.Values(ids))) {
			c, err := q.SetLiveGroupHidden(ctx, liveq.SetLiveGroupHiddenParams{Hidden: boolInt(hidden), ID: id})
			if err != nil {
				return fmt.Errorf("hide group: %w", err)
			}
			n += c
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return int(n), s.reload(ctx)
}

// MoveGroup answers moveLiveGroup (package 14.4, «Verschieben …»): the group goes to place position
// (1 to the number of groups), the others keep their order. model.ErrNotFound, *model.ValidationError
// (position).
func (s *Service) MoveGroup(ctx context.Context, id int64, position int) error {
	if id < 1 {
		return model.ErrNotFound
	}
	err := s.tx(ctx, func(q *liveq.Queries) error {
		rows, err := q.ListLiveGroups(ctx)
		if err != nil {
			return fmt.Errorf("list groups: %w", err)
		}
		order := make([]int64, 0, len(rows))
		for _, r := range rows {
			if r.ID != id {
				order = append(order, r.ID)
			}
		}
		if len(order) == len(rows) {
			return model.ErrNotFound
		}
		if position < 1 || position > len(rows) {
			return (&model.ValidationError{}).Add("position", "invalid_value")
		}
		order = slices.Insert(order, position-1, id)
		for i, g := range order {
			if _, err := q.SetLiveGroupPosition(ctx, liveq.SetLiveGroupPositionParams{Position: int64(i), ID: g}); err != nil {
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

// DeleteGroups answers deleteLiveGroups (package 14.4): the groups of ids and their assignments go
// through dropGroups, so a group a chosen group of a source targets keeps its name there and the next
// sync that brings it a new channel makes it again (9.3). Unknown ids are left out. With dryRun
// nothing is deleted. BecomeVisible counts the channels switched on and listed whose every group is
// hidden and deleted: effectiveOn turns them on, as in no group. *model.ValidationError (ids).
func (s *Service) DeleteGroups(ctx context.Context, ids []int64, dryRun bool) (model.LiveGroupsDeleted, error) {
	if verr := validGroupIDs(ids); verr != nil {
		return model.LiveGroupsDeleted{}, verr
	}
	var out model.LiveGroupsDeleted
	facts := func(q *liveq.Queries) ([]int64, error) {
		rows, err := q.ListLiveGroups(ctx)
		if err != nil {
			return nil, fmt.Errorf("list groups: %w", err)
		}
		chosen := idSet(ids)
		var found []int64
		hiddenGone := map[int64]bool{} // the hidden groups among those deleted
		out = model.LiveGroupsDeleted{Recreated: []string{}}
		for _, r := range rows {
			if !chosen[r.ID] {
				continue
			}
			found = append(found, r.ID)
			if r.Hidden == 1 {
				hiddenGone[r.ID] = true
			}
			if r.RecreatedBy > 0 {
				if out.RecreatedCount++; len(out.Recreated) < factsTop {
					out.Recreated = append(out.Recreated, r.Name)
				}
			}
		}
		assigned, err := q.ListLiveChannelGroups(ctx)
		if err != nil {
			return nil, fmt.Errorf("list channel groups: %w", err)
		}
		in, other := map[int64]bool{}, map[int64]bool{}
		shown := map[int64]bool{} // in a group that is not hidden or not deleted
		for _, a := range assigned {
			if chosen[a.GroupID] {
				in[a.ChannelID] = true
			} else {
				other[a.ChannelID] = true
			}
			if !hiddenGone[a.GroupID] {
				shown[a.ChannelID] = true
			}
		}
		out.Deleted, out.Channels = len(found), len(in)
		var hiddenOnly []int64 // every group hidden and deleted
		for c := range in {
			if !other[c] {
				out.Orphans++
			}
			if !shown[c] {
				hiddenOnly = append(hiddenOnly, c)
			}
		}
		if len(hiddenOnly) > 0 {
			on, err := q.ListLiveChannelsSwitchedOn(ctx)
			if err != nil {
				return nil, fmt.Errorf("channels switched on: %w", err)
			}
			switched := idSet(on)
			for _, c := range hiddenOnly {
				if switched[c] {
					out.BecomeVisible++
				}
			}
		}
		return found, nil
	}
	if dryRun {
		_, err := facts(liveq.New(s.db.Read))
		return out, err
	}
	err := s.tx(ctx, func(q *liveq.Queries) error {
		found, err := facts(q)
		if err != nil {
			return err
		}
		return dropGroups(ctx, q, found)
	})
	if err != nil {
		return model.LiveGroupsDeleted{}, err
	}
	return out, s.reload(ctx)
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
// skipped, as is the channel of a source with a draft (withoutDrafts). model.ErrNotFound for an
// unknown group or From, *model.ValidationError for channelIds (none, too many) and beforeChannelId
// (not in the group).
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
		var err error
		if ids, err = withoutDrafts(ctx, q, ids); err != nil {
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
// sync (D4, plan 20.3.4), inside its transaction.
type sourceGroups struct {
	q        *liveq.Queries
	sourceID int64
	mode     syncMode
	now      int64
	byTitle  map[string]*sourceGroup
	byID     map[int64]*sourceGroup
}

// sourceGroup is a group of the source; created marks one this sync made, named one the list names,
// noGroup one whose target name found no room this sync (groupsMax), so of does not look again.
type sourceGroup struct {
	liveq.ListLiveSourceGroupsForSyncRow
	created, named, noGroup bool
}

func newSourceGroups(q *liveq.Queries, sourceID int64, mode syncMode, now int64) *sourceGroups {
	return &sourceGroups{q: q, sourceID: sourceID, mode: mode, now: now, byTitle: map[string]*sourceGroup{}, byID: map[int64]*sourceGroup{}}
}

// load reads the groups of the source.
func (g *sourceGroups) load(ctx context.Context) error {
	rows, err := g.q.ListLiveSourceGroupsForSync(ctx, g.sourceID)
	if err != nil {
		return fmt.Errorf("list source groups: %w", err)
	}
	for _, r := range rows {
		sg := &sourceGroup{ListLiveSourceGroupsForSyncRow: r}
		g.byTitle[r.Title], g.byID[r.ID] = sg, sg
	}
	return nil
}

// title returns the title of a group of the source ("" when unknown).
func (g *sourceGroups) title(id int64) string {
	if sg := g.byID[id]; sg != nil {
		return sg.Title
	}
	return ""
}

// entryGroup returns the group of the source an entry of the group title belongs to ("" for none).
// A group the source names for the first time is made: not chosen and «neu» after a later sync;
// at the first read with «Alles übernehmen» chosen, with the suggested name of its viewers' group
// as target (the group of that name, else a new one; takeAll in the mockup).
func (g *sourceGroups) entryGroup(ctx context.Context, title string) (*sourceGroup, error) {
	if sg, ok := g.byTitle[title]; ok {
		sg.named = true
		return sg, nil
	}
	chosen := g.mode == syncCreateAll
	name := sql.NullString{}
	if chosen && title != "" {
		name = sql.NullString{String: truncateRunes(suggestGroupName(title), nameMaxLen), Valid: true}
	}
	id, err := g.q.InsertLiveSourceGroup(ctx, liveq.InsertLiveSourceGroupParams{SourceID: g.sourceID, Title: title,
		Prefix: namePrefix(title), Chosen: boolInt(chosen), IsNew: boolInt(!g.mode.first()), GroupName: name, Now: g.now})
	if err != nil {
		return nil, fmt.Errorf("insert source group: %w", err)
	}
	sg := &sourceGroup{ListLiveSourceGroupsForSyncRow: liveq.ListLiveSourceGroupsForSyncRow{ID: id, Title: title, Chosen: boolInt(chosen),
		GroupName: name}, created: !g.mode.first(), named: true}
	g.byTitle[title], g.byID[id] = sg, sg
	return sg, nil
}

// dropEmptied removes the groups that had entries before the sync, which the list no longer names,
// and which have no entry left: the source moved them to other groups. A group whose entries are
// missing keeps them for 14 days (deleteMissing); a group that never had one stays.
func (g *sourceGroups) dropEmptied(ctx context.Context) error {
	var ids []int64
	for _, sg := range g.byID {
		if !sg.named && sg.Entries > 0 {
			ids = append(ids, sg.ID)
		}
	}
	for part := range slices.Chunk(ids, bulkMax) {
		if _, err := g.q.DeleteEmptyLiveSourceGroups(ctx, part); err != nil {
			return fmt.Errorf("remove emptied source groups: %w", err)
		}
	}
	return nil
}

// of returns the viewers' group a new channel of a group of the source goes into, 0 for none: the
// target of the group; when it was deleted (or not made yet), the group named group_name without
// regard to case, else a new one at the end with this source as its origin (9.3, offerGroup); no
// target and no name, or no title, is no group. The group of the source keeps the result as its
// target.
func (g *sourceGroups) of(ctx context.Context, sg *sourceGroup) (int64, error) {
	switch {
	case sg.GroupID.Valid: // also for a group without a title: «Übernehmen» may give it a target
		return sg.GroupID.Int64, nil
	case sg.Title == "" || !sg.GroupName.Valid || sg.noGroup:
		return 0, nil
	}
	id, err := offerGroup(ctx, g.q, g.sourceID, offerTarget{NewName: sg.GroupName.String}, g.now)
	if err != nil {
		return 0, err
	}
	if id == 0 { // no room for a new group (groupsMax): the name stays for a later sync
		sg.noGroup = true
		return 0, nil
	}
	sg.GroupID = sql.NullInt64{Int64: id, Valid: true}
	if err := g.q.SetLiveSourceGroupTarget(ctx, liveq.SetLiveSourceGroupTargetParams{GroupID: sg.GroupID, GroupName: sg.GroupName, ID: sg.ID}); err != nil {
		return 0, fmt.Errorf("store group target: %w", err)
	}
	return id, nil
}
