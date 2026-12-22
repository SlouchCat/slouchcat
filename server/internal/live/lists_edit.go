package live

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Channel lists in guided steps (concept 34, ADR 0063): the channel lists with their members, the draft
// of a source that is not saved yet and the marks «neu». The tiles are in tiles.go, the suggestions in
// themes.go, saving in lists_save.go.

// Lists answers listLiveLists: every channel list in the order of the administration with its count and
// at most model.LiveListFirst first members, and how many enabled channels are in no list.
func (s *Service) Lists(ctx context.Context) (model.LiveLists, error) {
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true}) // one state for lists and members
	if err != nil {
		return model.LiveLists{}, fmt.Errorf("live: begin read: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := liveq.New(tx)
	groups, err := q.ListLiveGroups(ctx)
	if err != nil {
		return model.LiveLists{}, fmt.Errorf("live: list groups: %w", err)
	}
	assigned, err := q.ListLiveGroupMembers(ctx, 0)
	if err != nil {
		return model.LiveLists{}, fmt.Errorf("live: list group members: %w", err)
	}
	first := map[int64][]int64{}
	var ids []int64
	for _, a := range assigned {
		if len(first[a.GroupID]) < model.LiveListFirst {
			first[a.GroupID] = append(first[a.GroupID], a.ChannelID)
			ids = append(ids, a.ChannelID)
		}
	}
	members, err := s.listMembers(ctx, q, ids)
	if err != nil {
		return model.LiveLists{}, err
	}
	without, err := q.CountLiveChannelsWithoutList(ctx)
	if err != nil {
		return model.LiveLists{}, fmt.Errorf("live: channels without a list: %w", err)
	}
	out := model.LiveLists{Lists: make([]model.LiveListOverview, 0, len(groups)), WithoutList: int(without)}
	for _, g := range groups {
		l := model.LiveListOverview{ID: g.ID, Name: g.Name, Hidden: g.Hidden == 1, Count: int(g.ChannelCount), First: []model.LiveListMember{}}
		for _, id := range first[g.ID] {
			l.First = append(l.First, members[id])
		}
		out.Lists = append(out.Lists, l)
	}
	return out, nil
}

// ListMembers answers getLiveListMembers: every channel of a list in its order, of every source, also
// those switched off or missing; model.ErrNotFound for an unknown list.
func (s *Service) ListMembers(ctx context.Context, groupID int64) ([]model.LiveListMember, error) {
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("live: begin read: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := liveq.New(tx)
	if err := s.groupsExist(ctx, q, []int64{groupID}); err != nil {
		return nil, err
	}
	assigned, err := q.ListLiveGroupMembers(ctx, groupID)
	if err != nil {
		return nil, fmt.Errorf("live: list group members: %w", err)
	}
	ids := make([]int64, 0, len(assigned))
	for _, a := range assigned {
		ids = append(ids, a.ChannelID)
	}
	members, err := s.listMembers(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	out := make([]model.LiveListMember, 0, len(ids))
	for _, id := range ids {
		out = append(out, members[id])
	}
	return out, nil
}

// listMembers reads channels as members of a channel list, by id. Whether one comes by multicast is read
// from its address here, not from the catalog: that one may be older than the rows.
func (s *Service) listMembers(ctx context.Context, q *liveq.Queries, ids []int64) (map[int64]model.LiveListMember, error) {
	out := make(map[int64]model.LiveListMember, len(ids))
	for part := range slices.Chunk(ids, bulkMax) {
		rows, err := q.ListLiveListMemberRows(ctx, part)
		if err != nil {
			return nil, fmt.Errorf("live: members of lists: %w", err)
		}
		for _, r := range rows {
			m := model.LiveListMember{Ref: model.LiveEntryRef{EntryID: r.EntryID.Int64}, ChannelID: r.ID, Name: r.Name,
				Number: int(r.Number.Int64), SourceID: r.SourceID, SourceName: r.SourceName, Quality: r.Quality, EpgMode: r.EpgMode,
				Enabled: r.Enabled == 1, Missing: r.Missing == 1, HasLogo: r.HasLogo == 1}
			address, err := s.keys.Decrypt(r.StreamUrlEnc)
			m.Multicast = err == nil && isMulticastAddress(address)
			if !r.EntryID.Valid {
				m.Ref = model.LiveEntryRef{ChannelID: r.ID}
			}
			if r.OwnName.Valid {
				m.Name = r.OwnName.String
			}
			out[r.ID] = m
		}
	}
	return out, nil
}

// setupOf returns the stored draft of a source with its revision, not valid when it has none;
// model.ErrNotFound for an unknown source.
func setupOf(ctx context.Context, q *liveq.Queries, sourceID int64) (liveq.GetLiveSourceSetupRow, error) {
	stored, err := q.GetLiveSourceSetup(ctx, sourceID)
	if errors.Is(err, sql.ErrNoRows) {
		return stored, model.ErrNotFound
	}
	if err != nil {
		return stored, fmt.Errorf("live: get draft: %w", err)
	}
	return stored, nil
}

// Setup answers getLiveSetup: the stored draft of a source. model.ErrNotFound; model.ErrLiveSetupDone
// for a source without a draft.
func (s *Service) Setup(ctx context.Context, sourceID int64) (model.LiveSetup, error) {
	stored, err := setupOf(ctx, liveq.New(s.db.Read), sourceID)
	if err != nil {
		return model.LiveSetup{}, err
	}
	if !stored.Setup.Valid {
		return model.LiveSetup{}, model.ErrLiveSetupDone
	}
	out := model.LiveSetup{Revision: stored.SetupRevision}
	if err := json.Unmarshal([]byte(stored.Setup.String), &out); err != nil {
		return model.LiveSetup{}, fmt.Errorf("live: read draft: %w", err)
	}
	return out, nil
}

// SaveSetup answers saveLiveSetup: it replaces the draft of a source and changes nothing else; that the
// source still has one, and still that of in.Revision, is checked inside the write. It returns the new
// revision. Entries that are gone may stay in the draft, and that a name is free is checked only by
// SaveLists. model.ErrNotFound, model.ErrLiveSetupDone, model.ErrLiveSetupChanged,
// *model.ValidationError (step, changes, changes.lists.<index>.name, guide, mappings).
func (s *Service) SaveSetup(ctx context.Context, sourceID int64, in model.LiveSetup) (int64, error) {
	if err := openSetup(ctx, liveq.New(s.db.Read), sourceID, &in.Revision); err != nil {
		return 0, err
	}
	verr := validateListChanges(nil, in.Changes)
	verr = validateMappings(verr, in.Mappings)
	if in.Step < model.LiveSetupLists || in.Step > model.LiveSetupNetwork {
		verr = verr.Add("step", "invalid_value")
	}
	if g := in.Guide; g != nil && (g.Kind != model.LiveSetupGuideSource || g.SourceID < 1) &&
		(g.Kind != model.LiveSetupGuideNone || g.SourceID != 0) {
		verr = verr.Add("guide", "invalid_value")
	}
	if verr != nil {
		return 0, verr
	}
	stored, err := json.Marshal(in)
	if err != nil {
		return 0, fmt.Errorf("live: write draft: %w", err)
	}
	var revision int64
	err = s.tx(ctx, func(q *liveq.Queries) error {
		if err := openSetup(ctx, q, sourceID, &in.Revision); err != nil {
			return err
		}
		if g := in.Guide; g != nil && g.Kind == model.LiveSetupGuideSource {
			head, err := q.GetLiveSourceListHead(ctx, g.SourceID)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("programme source of the draft: %w", err)
			}
			if err != nil || head.Kind != model.LiveSourceGuide {
				return (&model.ValidationError{}).Add("guide", "invalid_value")
			}
		}
		if revision, err = q.SetLiveSourceSetup(ctx, liveq.SetLiveSourceSetupParams{Setup: sql.NullString{String: string(stored), Valid: true},
			Now: s.now().UnixMilli(), ID: sourceID}); err != nil {
			return fmt.Errorf("store draft: %w", err)
		}
		return nil
	})
	return revision, err
}

// openSetup checks that a source has a draft, and with revision that of this revision:
// model.ErrNotFound, model.ErrLiveSetupDone, model.ErrLiveSetupChanged.
func openSetup(ctx context.Context, q *liveq.Queries, sourceID int64, revision *int64) error {
	stored, err := setupOf(ctx, q, sourceID)
	switch {
	case err != nil:
		return err
	case !stored.Setup.Valid:
		return model.ErrLiveSetupDone
	case revision != nil && *revision != stored.SetupRevision:
		return model.ErrLiveSetupChanged
	}
	return nil
}

// MarkSourceEntriesSeen answers markLiveSourceEntriesSeen («Nicht mehr zeigen», at once): every entry of
// the source, or those of in.Refs, are no longer new; a group is no longer new once it has no new entry.
// It returns how many entries changed. A list_version other than in.ListVersion is
// model.ErrLiveListChanged and changes nothing. model.ErrNotFound, model.ErrLiveNoSourceList,
// *model.ValidationError (refs: required without exactly one of All and Refs, invalid_value).
func (s *Service) MarkSourceEntriesSeen(ctx context.Context, sourceID int64, in model.LiveSeenInput) (int, error) {
	if in.All == (in.Refs != nil) {
		return 0, (&model.ValidationError{}).Add("refs", "required")
	}
	ids := make([]int64, 0, len(in.Refs))
	for _, r := range in.Refs {
		if !r.Valid() || r.EntryID == 0 || len(in.Refs) > model.LiveRefsMax {
			return 0, (&model.ValidationError{}).Add("refs", "invalid_value")
		}
		ids = append(ids, r.EntryID)
	}
	var n int64
	err := s.tx(ctx, func(q *liveq.Queries) error {
		version, err := listHead(ctx, q, sourceID)
		if err != nil {
			return err
		}
		if version != in.ListVersion {
			return model.ErrLiveListChanged
		}
		if in.All {
			if n, err = q.ClearLiveSourceNew(ctx, sourceID); err != nil {
				return fmt.Errorf("source entries not new: %w", err)
			}
		}
		for part := range slices.Chunk(ids, bulkMax) {
			c, err := q.ClearLiveSourceEntriesNew(ctx, liveq.ClearLiveSourceEntriesNewParams{SourceID: sourceID, Ids: part})
			if err != nil {
				return fmt.Errorf("entries not new: %w", err)
			}
			n += c
		}
		if err := q.ClearLiveSourceGroupsNew(ctx, sourceID); err != nil {
			return fmt.Errorf("source groups not new: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	s.list.touch()
	return int(n), nil
}
