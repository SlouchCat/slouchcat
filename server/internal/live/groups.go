package live

import (
	"context"
	"database/sql"
	"fmt"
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

// ListGroups answers listLiveGroups: every group in the order of the administration with the
// count of its channels, the disabled and the missing ones too.
func (s *Service) ListGroups(ctx context.Context) ([]model.LiveAdminGroup, error) {
	rows, err := liveq.New(s.db.Read).ListLiveGroups(ctx)
	if err != nil {
		return nil, fmt.Errorf("live: list groups: %w", err)
	}
	out := make([]model.LiveAdminGroup, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.LiveAdminGroup{ID: r.ID, Name: r.Name, ChannelCount: int(r.ChannelCount)})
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

// RenameGroup answers updateLiveGroup; the group keeps its group in the source (D4).
// model.ErrNotFound, *model.ValidationError (name), *model.LiveFieldError (name taken).
func (s *Service) RenameGroup(ctx context.Context, id int64, name string) (model.LiveAdminGroup, error) {
	if id < 1 {
		return model.LiveAdminGroup{}, model.ErrNotFound
	}
	name, err := groupName(name)
	if err != nil {
		return model.LiveAdminGroup{}, err
	}
	err = s.tx(ctx, func(q *liveq.Queries) error {
		if err := nameFree(ctx, q, name, id); err != nil {
			return err
		}
		n, err := q.RenameLiveGroup(ctx, liveq.RenameLiveGroupParams{Name: name, ID: id})
		if err != nil {
			return fmt.Errorf("rename group: %w", err)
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

// SetGroupOrder answers setLiveGroupOrder: ids is the complete new order; another set (a group
// missing, unknown or twice) is a *model.ValidationError on groupIds.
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
		if len(ids) != len(rows) {
			return (&model.ValidationError{}).Add("groupIds", "invalid_value")
		}
		for _, id := range ids {
			if !known[id] {
				return (&model.ValidationError{}).Add("groupIds", "invalid_value")
			}
			delete(known, id) // a second time is unknown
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

// sourceGroups finds the groups of the new channels of one sync (D4), inside its transaction.
type sourceGroups struct {
	q        *liveq.Queries
	sourceID int64
	now      int64
	byTitle  map[string]int64 // the group of a group in the source; 0 = none (the cap)
	count    int              // the groups, -1 until read
	label    string           // the name of the source, read at the first taken name
}

func newSourceGroups(q *liveq.Queries, sourceID, now int64) *sourceGroups {
	return &sourceGroups{q: q, sourceID: sourceID, now: now, byTitle: map[string]int64{}, count: -1}
}

// of returns the group a new channel of the group title in the source goes into, 0 for none: the
// group made for that title, else a new one at the end named like it; when the name is taken, the
// name of the source follows in brackets (and a number, should that be taken too). Beyond
// groupsMax groups the channel stays without one.
func (g *sourceGroups) of(ctx context.Context, title string) (int64, error) {
	if title == "" {
		return 0, nil
	}
	if id, ok := g.byTitle[title]; ok {
		return id, nil
	}
	id, err := g.q.LiveGroupBySourceTitle(ctx, sql.NullString{String: title, Valid: true})
	if err != nil {
		return 0, fmt.Errorf("group of source title: %w", err)
	}
	if id == 0 {
		if id, err = g.create(ctx, title); err != nil {
			return 0, err
		}
	}
	g.byTitle[title] = id
	return id, nil
}

func (g *sourceGroups) create(ctx context.Context, title string) (int64, error) {
	if g.count < 0 {
		rows, err := g.q.ListLiveGroups(ctx)
		if err != nil {
			return 0, fmt.Errorf("list groups: %w", err)
		}
		g.count = len(rows)
	}
	if g.count >= groupsMax {
		return 0, nil
	}
	name, err := g.freeName(ctx, title)
	if err != nil || name == "" {
		return 0, err
	}
	row, err := g.q.InsertLiveGroup(ctx, liveq.InsertLiveGroupParams{Name: name,
		SourceTitle: sql.NullString{String: title, Valid: true}, Now: g.now})
	if err != nil {
		return 0, fmt.Errorf("insert group: %w", err)
	}
	g.count++
	return row.ID, nil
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
