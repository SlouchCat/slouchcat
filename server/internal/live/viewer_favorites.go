package live

import (
	"context"
	"fmt"
	"slices"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Favourite channels of a profile (DR-14, LTV-001.12; 08 3.2, LS-03): each profile has its own, in
// its own order. A channel that is not visible keeps its favourite row and its place behind the
// visible ones and comes back with the channel (DR-16); the viewer does not see it.

// Favorites returns the visible favourites of the profile in their order.
func (v *Viewer) Favorites(ctx context.Context, session model.Session) ([]model.LiveChannel, error) {
	if err := v.rights.Check(session); err != nil {
		return nil, err
	}
	return v.favorites(ctx, session.Profile.ID)
}

func (v *Viewer) favorites(ctx context.Context, profileID int64) ([]model.LiveChannel, error) {
	es, err := v.entries(ctx, profileID)
	if err != nil {
		return nil, err
	}
	es = slices.DeleteFunc(es, func(e catalogEntry) bool { return !e.Favorite })
	slices.SortFunc(es, func(a, b catalogEntry) int { return a.favPos - b.favPos })
	out := make([]model.LiveChannel, 0, len(es))
	for _, e := range es {
		out = append(out, e.LiveChannel)
	}
	return out, nil
}

// SetFavoriteOrder stores the complete order of the visible favourites; another set of ids is a
// *model.ValidationError on channelIds. The invisible favourites follow in their old order.
func (v *Viewer) SetFavoriteOrder(ctx context.Context, session model.Session, channelIDs []int64) error {
	if err := v.rights.Check(session); err != nil {
		return err
	}
	visible, err := v.favorites(ctx, session.Profile.ID)
	if err != nil {
		return err
	}
	want := make([]int64, 0, len(visible))
	for _, c := range visible {
		want = append(want, c.ID)
	}
	got := slices.Clone(channelIDs)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		return (*model.ValidationError)(nil).Add("channelIds", "invalid_value")
	}
	rows, err := v.read.ListLiveFavoriteRows(ctx, session.Profile.ID)
	if err != nil {
		return fmt.Errorf("list live favourites: %w", err)
	}
	order := slices.Clone(channelIDs)
	for _, r := range rows {
		if !slices.Contains(order, r.ChannelID) {
			order = append(order, r.ChannelID)
		}
	}
	tx, err := v.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("set live favourite order: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := v.write.WithTx(tx)
	for pos, id := range order {
		if err := q.SetLiveFavoritePosition(ctx, liveq.SetLiveFavoritePositionParams{Position: int64(pos), ProfileID: session.Profile.ID, ChannelID: id}); err != nil {
			return fmt.Errorf("set live favourite position: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("set live favourite order: commit: %w", err)
	}
	return nil
}

// AddFavorite marks a visible channel (model.ErrNotFound otherwise); adding it again keeps its
// place, a new one goes to the end.
func (v *Viewer) AddFavorite(ctx context.Context, session model.Session, channelID int64) error {
	if err := v.visibleChannel(ctx, session, channelID); err != nil {
		return err
	}
	if err := v.write.AddLiveFavorite(ctx, liveq.AddLiveFavoriteParams{ProfileID: session.Profile.ID, ChannelID: channelID, Now: v.now().UnixMilli()}); err != nil {
		return fmt.Errorf("add live favourite: %w", err)
	}
	return nil
}

// RemoveFavorite takes a visible channel off the favourites (idempotent); a channel that is not
// visible is model.ErrNotFound and keeps its row (DR-16).
func (v *Viewer) RemoveFavorite(ctx context.Context, session model.Session, channelID int64) error {
	if err := v.visibleChannel(ctx, session, channelID); err != nil {
		return err
	}
	if err := v.write.RemoveLiveFavorite(ctx, liveq.RemoveLiveFavoriteParams{ProfileID: session.Profile.ID, ChannelID: channelID}); err != nil {
		return fmt.Errorf("remove live favourite: %w", err)
	}
	return nil
}

// visibleChannel checks the right, then that the channel is visible.
func (v *Viewer) visibleChannel(ctx context.Context, session model.Session, channelID int64) error {
	if err := v.rights.Check(session); err != nil {
		return err
	}
	if _, err := v.read.GetLiveVisibleChannelLogo(ctx, channelID); err != nil {
		return viewerNotFound(err, "get live channel")
	}
	return nil
}
