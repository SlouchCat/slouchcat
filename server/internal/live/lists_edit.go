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

// Channel lists in guided steps (concept 34, ADR 0063): the tiles of a source with search and
// suggestions, the channel lists with their members, the draft of a source that is not saved yet and
// saving everything in one transaction. The grouping of the qualities is in quality.go.

// errListsEditPending is the answer of the operations of this file that server package S1 of concept
// 34 implements (501 not_implemented until then).
var errListsEditPending = fmt.Errorf("live: channel lists, concept 34 package S1: %w", model.ErrNotImplemented)

// SearchEntries answers searchLiveEntries: the tiles of a source narrowed by in, a page of them or with
// in.IDsOnly the references of all. Computed on the list in memory (listState); the browser never loads
// every entry. The tiles of a list or a login are in the order of the source; a single address has one
// tile. An entry missing in the source comes only when it is in television or named in in.Refs.
// model.ErrNotFound; model.ErrLiveNoSourceList for programme data; *model.ValidationError (q,
// sourceGroupIds, theme, refs, offset, limit; idsOnly with model.LiveTooMany above model.LiveRefsMax).
func (s *Service) SearchEntries(ctx context.Context, sourceID int64, in model.LiveEntrySearch) (model.LiveEntryPage, error) {
	if _, err := setupOf(ctx, liveq.New(s.db.Read), sourceID); err != nil {
		return model.LiveEntryPage{}, err
	}
	return model.LiveEntryPage{}, errListsEditPending
}

// ListSuggestions answers listLiveListSuggestions: the themes (in the order of model.LiveThemes) with at
// least one tile that SearchEntries finds with the same theme, each with its count and at most
// model.LiveListFirst examples. The rules are data in Go: languages from the prefix and the group of
// the source, topics from words in group and name. Errors as SearchEntries, without the validation.
func (s *Service) ListSuggestions(ctx context.Context, sourceID int64) ([]model.LiveListSuggestion, error) {
	if _, err := setupOf(ctx, liveq.New(s.db.Read), sourceID); err != nil {
		return nil, err
	}
	return nil, errListsEditPending
}

// Lists answers listLiveLists: every channel list in the order of the administration with its count and
// at most model.LiveListFirst first members, and how many enabled channels are in no list.
func (s *Service) Lists(ctx context.Context) (model.LiveLists, error) {
	return model.LiveLists{}, errListsEditPending
}

// ListMembers answers getLiveListMembers: every channel of a list in its order, of every source, also
// those switched off or missing; model.ErrNotFound for an unknown list.
func (s *Service) ListMembers(ctx context.Context, groupID int64) ([]model.LiveListMember, error) {
	if err := s.groupsExist(ctx, liveq.New(s.db.Read), []int64{groupID}); err != nil {
		return nil, err
	}
	return nil, errListsEditPending
}

// setupOf returns the stored draft of a source, not valid when it has none; model.ErrNotFound for an
// unknown source.
func setupOf(ctx context.Context, q *liveq.Queries, sourceID int64) (sql.NullString, error) {
	stored, err := q.GetLiveSourceSetup(ctx, sourceID)
	if errors.Is(err, sql.ErrNoRows) {
		return sql.NullString{}, model.ErrNotFound
	}
	if err != nil {
		return sql.NullString{}, fmt.Errorf("live: get draft: %w", err)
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
	if !stored.Valid {
		return model.LiveSetup{}, model.ErrLiveSetupDone
	}
	var out model.LiveSetup
	if err := json.Unmarshal([]byte(stored.String), &out); err != nil {
		return model.LiveSetup{}, fmt.Errorf("live: read draft: %w", err)
	}
	return out, nil
}

// SaveSetup answers saveLiveSetup: it replaces the draft of a source and changes nothing else; that the
// source still has one is checked inside the write. Entries that are gone may stay in the draft.
// model.ErrNotFound, model.ErrLiveSetupDone, *model.ValidationError (step, changes, guide, mappings).
func (s *Service) SaveSetup(ctx context.Context, sourceID int64, in model.LiveSetup) error {
	stored, err := setupOf(ctx, liveq.New(s.db.Read), sourceID)
	if err != nil {
		return err
	}
	if !stored.Valid {
		return model.ErrLiveSetupDone
	}
	return errListsEditPending
}

// SaveLists answers saveLiveLists (concept 34, section 5.2): everything of in in one transaction, or
// with in.DryRun only what it would do. A channel leaves television only when this request takes its last
// list (deleting a list included): an entry through takeOutTx, a single address is switched off; put
// into a list again it is switched on. New channels get numbers behind the last one in the order of the
// lists and their places. Unknown references are left out. Afterwards: reloadAdopting of every source
// concerned, every programme source read anew (byHand), the logo job, the logos of removed channels gone,
// list_version of every source concerned up, the draft of in.SourceID ended.
// model.ErrNotFound (source, list), model.ErrLiveSetupDone, *model.ValidationError (changes, mappings,
// changes.lists.<index>.name), *model.LiveFieldError (name taken, too_many_groups on changes).
func (s *Service) SaveLists(ctx context.Context, in model.LiveListsSave) (model.LiveListsSaved, error) {
	if in.SourceID != 0 {
		stored, err := setupOf(ctx, liveq.New(s.db.Read), in.SourceID)
		if err != nil {
			return model.LiveListsSaved{}, err
		}
		if !stored.Valid {
			return model.LiveListsSaved{}, model.ErrLiveSetupDone
		}
	}
	return model.LiveListsSaved{}, errListsEditPending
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
