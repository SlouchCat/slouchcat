// The last operation of concept 31 package 2 (the multicast companion, contract 1.59.0) until it is
// built; this file is removed by step K1-11 of the build plan (.omc/plans/k31-pakete-2-8.md).

package live

import (
	"context"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Multicast answers getLiveMulticast (built by K1-11).
func (s *Service) Multicast(context.Context) (model.LiveMulticast, error) {
	return model.LiveMulticast{}, model.ErrLiveNotBuilt
}
