package live

import (
	"context"
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Channel lists (stored as live_groups since concept 31 package 10): the administrator names, orders
// and deletes them, only saving the lists writes them (lists_save.go, ADR 0063); a sync touches none.
// Below them the groups of a source, which a sync keeps up (sourceGroups).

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

// sourceGroups finds the groups of the source during one sync, inside its transaction.
type sourceGroups struct {
	q        *liveq.Queries
	sourceID int64
	mode     syncMode
	now      int64
	byTitle  map[string]*sourceGroup
	byID     map[int64]*sourceGroup
}

// sourceGroup is a group of the source; created marks one this sync made, named one the list names.
type sourceGroup struct {
	liveq.ListLiveSourceGroupsForSyncRow
	created, named bool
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

// entryGroup returns the group of the source an entry of the group title belongs to ("" for none). A
// group the source names for the first time is made, «neu» after a later sync.
func (g *sourceGroups) entryGroup(ctx context.Context, title string) (*sourceGroup, error) {
	if sg, ok := g.byTitle[title]; ok {
		sg.named = true
		return sg, nil
	}
	later := g.mode != syncCreate
	id, err := g.q.InsertLiveSourceGroup(ctx, liveq.InsertLiveSourceGroupParams{SourceID: g.sourceID, Title: title,
		Prefix: namePrefix(title), IsNew: boolInt(later), Now: g.now})
	if err != nil {
		return nil, fmt.Errorf("insert source group: %w", err)
	}
	sg := &sourceGroup{ListLiveSourceGroupsForSyncRow: liveq.ListLiveSourceGroupsForSyncRow{ID: id, Title: title}, created: later, named: true}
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
