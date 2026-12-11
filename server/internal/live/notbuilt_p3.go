// The operations of concept 31 package 3 (lists, the probe, channels and settings, contract
// 1.59.0) until they are built; this file is removed by step K1-7 of the build plan
// (.omc/plans/k31-pakete-2-8.md), K1-4 replaces the probe, the file and refresh methods.

package live

import (
	"context"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Probe answers probeLiveSource (built by K1-4).
func (s *Service) Probe(context.Context, model.Session, string) (model.LiveProbe, error) {
	return model.LiveProbe{}, model.ErrLiveNotBuilt
}

// CreateSourceFile answers createLiveSourceFile (built by K1-4).
func (s *Service) CreateSourceFile(context.Context, model.LiveSourceFile) (model.LiveSource, error) {
	return model.LiveSource{}, model.ErrLiveNotBuilt
}

// UpdateSourceFile answers updateLiveSourceFile (built by K1-4).
func (s *Service) UpdateSourceFile(context.Context, int64, model.LiveSourceFile) (model.LiveSyncResult, error) {
	return model.LiveSyncResult{}, model.ErrLiveNotBuilt
}

// RefreshSource answers refreshLiveSource (built by K1-4).
func (s *Service) RefreshSource(context.Context, int64, bool) (model.LiveSyncResult, error) {
	return model.LiveSyncResult{}, model.ErrLiveNotBuilt
}

// ListAdminChannels answers listLiveAdminChannels (built by K1-7).
func (s *Service) ListAdminChannels(context.Context, model.LiveAdminChannelFilter) ([]model.LiveAdminChannel, error) {
	return nil, model.ErrLiveNotBuilt
}

// UpdateChannel answers updateLiveChannel (built by K1-7).
func (s *Service) UpdateChannel(context.Context, int64, model.LiveChannelInput) (model.LiveAdminChannel, error) {
	return model.LiveAdminChannel{}, model.ErrLiveNotBuilt
}

// UpdateChannels answers updateLiveChannels (built by K1-7).
func (s *Service) UpdateChannels(context.Context, model.LiveChannelsInput) (int, error) {
	return 0, model.ErrLiveNotBuilt
}

// Settings answers getLiveSettings (built by K1-7).
func (s *Service) Settings(context.Context) (model.LiveSettings, error) {
	return model.LiveSettings{}, model.ErrLiveNotBuilt
}

// UpdateSettings answers updateLiveSettings (built by K1-7).
func (s *Service) UpdateSettings(context.Context, model.LiveSettingsInput) (model.LiveSettings, error) {
	return model.LiveSettings{}, model.ErrLiveNotBuilt
}
