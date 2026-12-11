// The HLS of the browser (concept 31 package 4, contract 1.59.0) until it is built; this file is
// removed by step K1-13 of the build plan (.omc/plans/k31-pakete-2-8.md).

package live

import (
	"net/http"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// ServeHLSPlaylist answers getLiveHlsPlaylist (built by K1-13).
func (s *Service) ServeHLSPlaylist(http.ResponseWriter, *http.Request, model.Session, int64) error {
	return model.ErrLiveNotBuilt
}

// ServeHLSInit answers getLiveHlsInit (built by K1-13).
func (s *Service) ServeHLSInit(http.ResponseWriter, *http.Request, model.Session, int64, int) error {
	return model.ErrLiveNotBuilt
}

// ServeHLSSegment answers getLiveHlsSegment (built by K1-13).
func (s *Service) ServeHLSSegment(http.ResponseWriter, *http.Request, model.Session, int64, int64) error {
	return model.ErrLiveNotBuilt
}
