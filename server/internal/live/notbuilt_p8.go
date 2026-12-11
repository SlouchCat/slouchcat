// The overview, favourites and the last administration (concept 31 package 8, contract 1.59.0)
// until they are built; this file is removed by step K1-19 of the build plan
// (.omc/plans/k31-pakete-2-8.md).

package live

import (
	"context"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// PutFavorite answers putLiveFavorite (built by K1-19).
func (s *Service) PutFavorite(context.Context, model.Session, int64) error {
	return model.ErrLiveNotBuilt
}

// DeleteFavorite answers deleteLiveFavorite (built by K1-19).
func (s *Service) DeleteFavorite(context.Context, model.Session, int64) error {
	return model.ErrLiveNotBuilt
}
