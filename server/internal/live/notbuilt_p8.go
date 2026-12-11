// The overview, favourites and the last administration (concept 31 package 8, contract 1.59.0)
// until they are built; this file is removed by step K1-19 of the build plan
// (.omc/plans/k31-pakete-2-8.md), K1-18 replaces Status, EndViewer and CheckChannel.

package live

import (
	"context"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Status answers getLiveStatus (built by K1-18).
func (s *Service) Status(context.Context) (model.LiveStatus, error) {
	return model.LiveStatus{}, model.ErrLiveNotBuilt
}

// EndViewer answers endLiveViewer (built by K1-18).
func (s *Service) EndViewer(context.Context, int64) error {
	return model.ErrLiveNotBuilt
}

// CheckChannel answers checkLiveChannel (built by K1-18).
func (s *Service) CheckChannel(context.Context, int64) (model.LiveChannelCheck, error) {
	return model.LiveChannelCheck{}, model.ErrLiveNotBuilt
}

// PutFavorite answers putLiveFavorite (built by K1-19).
func (s *Service) PutFavorite(context.Context, model.Session, int64) error {
	return model.ErrLiveNotBuilt
}

// DeleteFavorite answers deleteLiveFavorite (built by K1-19).
func (s *Service) DeleteFavorite(context.Context, model.Session, int64) error {
	return model.ErrLiveNotBuilt
}
