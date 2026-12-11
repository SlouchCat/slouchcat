// The operations of concept 31 package 2 (network grants and the multicast companion, contract
// 1.59.0) until they are built; this file is removed by step K1-11 of the build plan
// (.omc/plans/k31-pakete-2-8.md), K1-10 replaces the three grant methods.

package live

import (
	"context"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// ListGrants answers listLiveGrants (built by K1-10).
func (s *Service) ListGrants(context.Context) (model.LiveGrantOverview, error) {
	return model.LiveGrantOverview{}, model.ErrLiveNotBuilt
}

// DecideGrants answers decideLiveGrants (built by K1-10).
func (s *Service) DecideGrants(context.Context, model.Session, int64, model.LiveGrantDecision) error {
	return model.ErrLiveNotBuilt
}

// RevokeGrant answers revokeLiveGrant (built by K1-10).
func (s *Service) RevokeGrant(context.Context, int64) error {
	return model.ErrLiveNotBuilt
}

// Multicast answers getLiveMulticast (built by K1-11).
func (s *Service) Multicast(context.Context) (model.LiveMulticast, error) {
	return model.LiveMulticast{}, model.ErrLiveNotBuilt
}
