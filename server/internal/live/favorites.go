package live

import (
	"context"
	"fmt"
	"net/http"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Favourite channels of a profile (concept 31 sections 5.9 and 11.5, K31-F-52).

// PutFavorite answers putLiveFavorite; a channel the profile does not see from the place of r is
// 404.
func (s *Service) PutFavorite(ctx context.Context, r *http.Request, session model.Session, channelID int64) error {
	if _, err := s.visibleChannel(r, session, channelID); err != nil {
		return err
	}
	if err := liveq.New(s.db.Write).PutLiveFavorite(ctx, liveq.PutLiveFavoriteParams{ProfileID: session.Profile.ID, ChannelID: channelID}); err != nil {
		return fmt.Errorf("live: put favourite: %w", err)
	}
	return nil
}

// DeleteFavorite answers deleteLiveFavorite; a channel that is no favourite stays none, one the
// profile does not see from the place of r is 404.
func (s *Service) DeleteFavorite(ctx context.Context, r *http.Request, session model.Session, channelID int64) error {
	if _, err := s.visibleChannel(r, session, channelID); err != nil {
		return err
	}
	if err := liveq.New(s.db.Write).DeleteLiveFavorite(ctx, liveq.DeleteLiveFavoriteParams{ProfileID: session.Profile.ID, ChannelID: channelID}); err != nil {
		return fmt.Errorf("live: delete favourite: %w", err)
	}
	return nil
}

// withFavorites marks the favourites of the profile in list.
func (s *Service) withFavorites(ctx context.Context, profileID int64, list []model.LiveChannel) error {
	ids, err := liveq.New(s.db.Read).ListLiveFavorites(ctx, profileID)
	if err != nil {
		return fmt.Errorf("live: favourites: %w", err)
	}
	fav := make(map[int64]bool, len(ids))
	for _, id := range ids {
		fav[id] = true
	}
	for i := range list {
		list[i].Favorite = fav[list[i].ID]
	}
	return nil
}
