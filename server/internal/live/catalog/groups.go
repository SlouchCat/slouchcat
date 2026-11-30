package catalog

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Channel groups (LA-08, LTV-006.02 to .04; 07 3.4, 7.2, 10.3). A group comes from a list (the
// group-title of an M3U or the category of Xtream) or is an own one; a channel can be in many
// groups, in each once. Groups order the channels for the viewers and are no rights. The methods
// satisfy api.LiveGroupService.

const (
	maxGroupName = 200
	// batchSize is the number of channels one statement of a group or bulk change names
	// (bulkUpdateLiveChannels «in Stapeln zu 500», 07 8.1); every batch of a request runs in the
	// same transaction.
	batchSize = 500
	// maxNewGroups is the most groups one import creates for its source (security review of stage
	// 1b, S2): a list with more group names gets the rest at its next runs, the run counts them
	// (counts.groupsSkipped).
	maxNewGroups = 1000
)

func groupModel(r liveq.ListLiveGroupsRow) model.LiveGroup {
	return model.LiveGroup{ID: r.ID, Name: r.Name, SourceID: r.SourceID.Int64, SourceName: r.SourceName, SourceKey: r.SourceKey.String,
		NameLocked: r.NameLocked == 1, Visible: r.Visible == 1, Position: int(r.Position), Channels: int(r.Channels)}
}

// Groups returns every group in its order, hidden ones too (listLiveGroups).
func (s *Service) Groups(ctx context.Context) ([]model.LiveGroup, error) {
	rows, err := s.read.ListLiveGroups(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live groups: %w", err)
	}
	out := make([]model.LiveGroup, 0, len(rows))
	for _, r := range rows {
		out = append(out, groupModel(r))
	}
	return out, nil
}

func (s *Service) group(ctx context.Context, id int64) (model.LiveGroup, error) {
	r, err := s.read.GetLiveGroup(ctx, id)
	if err != nil {
		return model.LiveGroup{}, notFound(err)
	}
	return groupModel(liveq.ListLiveGroupsRow(r)), nil
}

// groupName validates the name of a group: 1 to 200 characters without control characters.
func groupName(n *string, verr *model.ValidationError) (string, *model.ValidationError) {
	v := strings.TrimSpace(*n)
	if v == "" {
		return "", verr.Add("name", "required")
	}
	if utf8.RuneCountInString(v) > maxGroupName || strings.ContainsFunc(v, isControl) {
		return "", verr.Add("name", "invalid_value")
	}
	return v, verr
}

// CreateGroup adds an own group at the end of the order (createLiveGroup); ChannelIDs sets its
// channels and their lock groups.
func (s *Service) CreateGroup(ctx context.Context, w model.LiveGroupWrite) (model.LiveGroup, error) {
	var verr *model.ValidationError
	var name string
	if w.Name == nil {
		verr = verr.Add("name", "required")
	} else {
		name, verr = groupName(w.Name, verr)
	}
	if verr != nil {
		return model.LiveGroup{}, verr
	}
	visible := w.Visible == nil || *w.Visible
	var id int64
	err := s.inTx(ctx, func(q *liveq.Queries) error {
		now := s.nowMs()
		var err error
		if id, err = q.InsertLiveGroup(ctx, liveq.InsertLiveGroupParams{Name: name, Visible: boolInt(visible), Now: now}); err != nil {
			return fmt.Errorf("insert live group: %w", err)
		}
		if w.ChannelIDs != nil {
			return s.setGroupChannels(ctx, q, id, *w.ChannelIDs, now)
		}
		return nil
	})
	if err != nil {
		return model.LiveGroup{}, err
	}
	members := -1
	if w.ChannelIDs != nil {
		members = len(*w.ChannelIDs)
	}
	s.log.WarnContext(ctx, "live group created", "group_id", id, "visible", visible, "channels", members)
	return s.group(ctx, id)
}

// UpdateGroup changes a group (updateLiveGroup): a new name of a group from a source locks the
// name, ChannelIDs replaces the members and locks the groups of every channel that joins or
// leaves. The group is read in the write transaction, so a change in between is never undone.
//
// name_locked only records that the administrator renamed a group of a source (LiveGroup
// nameLocked). No import reads it: an import never rewrites the name of a group, because the name
// in the list is the key of the group (a renamed group-title or Xtream category is a new group).
func (s *Service) UpdateGroup(ctx context.Context, groupID int64, w model.LiveGroupWrite) (model.LiveGroup, error) {
	var verr *model.ValidationError
	var name string
	if w.Name != nil {
		name, verr = groupName(w.Name, verr)
	}
	if verr != nil {
		return model.LiveGroup{}, verr
	}
	renamed := false
	err := s.inTx(ctx, func(q *liveq.Queries) error {
		g, err := q.GetLiveGroup(ctx, groupID)
		if err != nil {
			return notFound(err)
		}
		p := liveq.UpdateLiveGroupParams{ID: groupID, Name: g.Name, NameLocked: g.NameLocked, Visible: g.Visible, Now: s.nowMs()}
		if w.Name != nil && name != g.Name {
			p.Name, renamed = name, true
			if g.SourceID.Valid {
				p.NameLocked = 1
			}
		}
		if w.Visible != nil {
			p.Visible = boolInt(*w.Visible)
		}
		if err := q.UpdateLiveGroup(ctx, p); err != nil {
			return fmt.Errorf("update live group: %w", err)
		}
		if w.ChannelIDs != nil {
			return s.setGroupChannels(ctx, q, groupID, *w.ChannelIDs, p.Now)
		}
		return nil
	})
	if err != nil {
		return model.LiveGroup{}, err
	}
	members := -1
	if w.ChannelIDs != nil {
		members = len(*w.ChannelIDs)
	}
	s.log.WarnContext(ctx, "live group changed", "group_id", groupID, "renamed", renamed, "visible_set", w.Visible != nil, "channels", members)
	return s.group(ctx, groupID)
}

// setGroupChannels makes ids the whole set of the group's channels; every channel that joins or
// leaves gets the lock groups, so an import leaves its groups alone (07 7.2). An id that is no
// channel is a *model.ValidationError on field channelIds.
func (s *Service) setGroupChannels(ctx context.Context, q *liveq.Queries, groupID int64, ids []int64, now int64) error {
	alive, err := q.ListLiveChannelIDsAlive(ctx)
	if err != nil {
		return fmt.Errorf("list live channels: %w", err)
	}
	want := slices.Compact(slices.Sorted(slices.Values(ids)))
	for _, id := range want {
		if _, ok := slices.BinarySearch(alive, id); !ok {
			var verr *model.ValidationError
			return verr.Add("channelIds", "not_found")
		}
	}
	have, err := q.ListLiveGroupChannelIDs(ctx, groupID)
	if err != nil {
		return fmt.Errorf("list live group channels: %w", err)
	}
	var join, leave []int64
	for _, id := range want {
		if _, ok := slices.BinarySearch(have, id); !ok {
			join = append(join, id)
		}
	}
	for _, id := range have {
		if _, ok := slices.BinarySearch(want, id); !ok {
			leave = append(leave, id)
		}
	}
	for b := range slices.Chunk(join, batchSize) {
		if _, err := q.AddLiveGroupChannels(ctx, liveq.AddLiveGroupChannelsParams{GroupID: groupID, ChannelIds: b}); err != nil {
			return fmt.Errorf("add live group channels: %w", err)
		}
	}
	for b := range slices.Chunk(leave, batchSize) {
		if _, err := q.RemoveLiveGroupChannels(ctx, liveq.RemoveLiveGroupChannelsParams{GroupID: groupID, ChannelIds: b}); err != nil {
			return fmt.Errorf("remove live group channels: %w", err)
		}
	}
	return lockChannels(ctx, q, append(join, leave...), "groups", now)
}

// lockChannels sets the lock field on the channels ids in batches.
func lockChannels(ctx context.Context, q *liveq.Queries, ids []int64, field string, now int64) error {
	for b := range slices.Chunk(ids, batchSize) {
		if err := q.BulkLockLiveChannelField(ctx, liveq.BulkLockLiveChannelFieldParams{Field: field, Now: now, Ids: b}); err != nil {
			return fmt.Errorf("lock live channels: %w", err)
		}
	}
	return nil
}

// DeleteGroup deletes a group and its memberships, never a channel (deleteLiveGroup). A group
// its source still delivers is a *model.LiveConflictError from_source: it can only be hidden
// (15 LA-08).
func (s *Service) DeleteGroup(ctx context.Context, groupID int64) error {
	err := s.inTx(ctx, func(q *liveq.Queries) error {
		g, err := q.GetLiveGroup(ctx, groupID)
		if err != nil {
			return notFound(err)
		}
		if g.SourceID.Valid {
			delivered, err := q.LiveGroupDelivered(ctx, liveq.LiveGroupDeliveredParams{SourceID: g.SourceID.Int64, SourceKey: g.SourceKey})
			if err != nil {
				return fmt.Errorf("check live group: %w", err)
			}
			if delivered {
				return &model.LiveConflictError{Reason: model.LiveConflictFromSource}
			}
		}
		if _, err := q.DeleteLiveGroup(ctx, groupID); err != nil {
			return fmt.Errorf("delete live group: %w", err)
		}
		return nil
	})
	if err == nil {
		s.log.WarnContext(ctx, "live group deleted", "group_id", groupID)
	}
	return err
}

// SetGroupOrder stores the complete order of every group (setLiveGroupOrder); another set is a
// *model.ValidationError on field groupIds.
func (s *Service) SetGroupOrder(ctx context.Context, groupIDs []int64) ([]model.LiveGroup, error) {
	err := s.inTx(ctx, func(q *liveq.Queries) error {
		have, err := q.ListLiveGroupIDs(ctx)
		if err != nil {
			return fmt.Errorf("list live groups: %w", err)
		}
		if !slices.Equal(slices.Sorted(slices.Values(have)), slices.Sorted(slices.Values(groupIDs))) {
			var verr *model.ValidationError
			return verr.Add("groupIds", "invalid_value")
		}
		now := s.nowMs()
		for i, id := range groupIDs {
			if err := q.SetLiveGroupPosition(ctx, liveq.SetLiveGroupPositionParams{ID: id, Position: int64(i), Now: now}); err != nil {
				return fmt.Errorf("order live groups: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.log.WarnContext(ctx, "live groups ordered", "groups", len(groupIDs))
	return s.Groups(ctx)
}

// setChannelGroups makes groupIDs the whole set of groups of one channel (updateLiveChannel
// groupIds); the caller locks groups. An id that is no group is a *model.ValidationError on field
// groupIds.
func setChannelGroups(ctx context.Context, q *liveq.Queries, channelID int64, groupIDs []int64) error {
	all, err := q.ListLiveGroupIDs(ctx)
	if err != nil {
		return fmt.Errorf("list live groups: %w", err)
	}
	for _, id := range groupIDs {
		if !slices.Contains(all, id) {
			var verr *model.ValidationError
			return verr.Add("groupIds", "not_found")
		}
	}
	have, err := q.ListLiveChannelGroupIDs(ctx, channelID)
	if err != nil {
		return fmt.Errorf("list live channel groups: %w", err)
	}
	one := []int64{channelID}
	for _, id := range groupIDs {
		if !slices.Contains(have, id) {
			if _, err := q.AddLiveGroupChannels(ctx, liveq.AddLiveGroupChannelsParams{GroupID: id, ChannelIds: one}); err != nil {
				return fmt.Errorf("add live group channel: %w", err)
			}
		}
	}
	for _, id := range have {
		if !slices.Contains(groupIDs, id) {
			if _, err := q.RemoveLiveGroupChannels(ctx, liveq.RemoveLiveGroupChannelsParams{GroupID: id, ChannelIds: one}); err != nil {
				return fmt.Errorf("remove live group channel: %w", err)
			}
		}
	}
	return nil
}

// syncSourceGroups maintains the groups of a list in a write transaction (RD-03): of an import,
// and of a change of the source that turns take_groups on. With take_groups a group per new group
// name of the source's entries (at the end of the order, by name, at most maxNewGroups per call;
// skipped counts the rest), then the memberships of origin source follow the entries. Own groups,
// memberships by hand and channels with the lock groups stay as they are (07 3.4, LTV-018.09); the
// lock is read in the statements.
func (s *Service) syncSourceGroups(ctx context.Context, q *liveq.Queries, sourceID int64, takeGroups bool, now int64) (skipped int, err error) {
	if takeGroups {
		keys, err := q.ListLiveSourceNewGroupKeys(ctx, sourceID)
		if err != nil {
			return 0, fmt.Errorf("list new live groups: %w", err)
		}
		if len(keys) > maxNewGroups {
			skipped, keys = len(keys)-maxNewGroups, keys[:maxNewGroups]
		}
		for _, k := range keys {
			if _, err := q.InsertLiveGroup(ctx, liveq.InsertLiveGroupParams{Name: truncateRunes(strings.TrimSpace(k), maxGroupName),
				SourceID: sql.NullInt64{Int64: sourceID, Valid: true}, SourceKey: nullString(k), Visible: 1, Now: now}); err != nil {
				return 0, fmt.Errorf("insert live group: %w", err)
			}
		}
	}
	if err := q.DeleteStaleLiveSourceMemberships(ctx, sql.NullInt64{Int64: sourceID, Valid: true}); err != nil {
		return 0, fmt.Errorf("live group memberships: %w", err)
	}
	if err := q.InsertLiveSourceMemberships(ctx, sourceID); err != nil {
		return 0, fmt.Errorf("live group memberships: %w", err)
	}
	return skipped, nil
}

// detachSourceGroups turns the groups of a source into own groups before the source is deleted,
// in the same transaction (07 3.4, 10.3).
func detachSourceGroups(ctx context.Context, q *liveq.Queries, sourceID, now int64) error {
	if err := q.DetachLiveSourceGroups(ctx, liveq.DetachLiveSourceGroupsParams{SourceID: sql.NullInt64{Int64: sourceID, Valid: true}, Now: now}); err != nil {
		return fmt.Errorf("detach live groups: %w", err)
	}
	return nil
}
