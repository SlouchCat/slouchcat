// The programme data and the channel logos (concept 31 package 6, contract 1.59.0) until they are
// built; this file is removed by step K1-17 of the build plan (.omc/plans/k31-pakete-2-8.md),
// K1-16 replaces Guide.

package live

import (
	"context"
	"net/http"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Guide answers getLiveGuide (built by K1-16).
func (s *Service) Guide(context.Context, model.Session, model.LiveGuideWindow) ([]model.LiveGuideChannel, error) {
	return nil, model.ErrLiveNotBuilt
}

// ServeLogo answers getLiveChannelLogo (built by K1-17).
func (s *Service) ServeLogo(http.ResponseWriter, *http.Request, model.Session, int64) error {
	return model.ErrLiveNotBuilt
}

// ListEpg answers listLiveEpg (built by K1-17).
func (s *Service) ListEpg(context.Context) (model.LiveEpgOverview, error) {
	return model.LiveEpgOverview{}, model.ErrLiveNotBuilt
}

// SetChannelEpg answers setLiveChannelEpg (built by K1-17).
func (s *Service) SetChannelEpg(context.Context, int64, model.LiveEpgMapping) (model.LiveAdminChannel, error) {
	return model.LiveAdminChannel{}, model.ErrLiveNotBuilt
}

// RefreshEpg answers refreshLiveEpg (built by K1-17).
func (s *Service) RefreshEpg(context.Context) error {
	return model.ErrLiveNotBuilt
}
