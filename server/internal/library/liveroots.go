package library

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The folders of the live recordings are never library roots (concept 28 stage 5, AK-L-148,
// LTV-008.X-05, 11-dvr.md 10): a recording is no title of a library, and a scan of the location
// «Aufnahmen» would turn private recordings into titles every profile could find. Package library
// reads no live table (rule 2): the folders come from live/storage through the hook
// WithLiveRecordingRoots, in use and read_only alike.

// ErrLiveRecordingsRoot is the reason of model.ErrLibraryPathInvalid when a folder is, lies below or
// holds a location «Aufnahmen» of live TV. It wraps model.ErrLibraryPathInvalid, so the API answers
// 422 library_path_invalid as for every other path that cannot be a library root.
var ErrLiveRecordingsRoot = fmt.Errorf("%w: a location of the live recordings", model.ErrLibraryPathInvalid)

// WithLiveRecordingRoots sets the hook that answers the folders of the locations «Aufnahmen»
// (storage.Recordings.Roots). Without it no folder is refused for this reason.
func WithLiveRecordingRoots(roots func(ctx context.Context) ([]string, error)) Option {
	return func(s *Service) { s.liveRecordingRoots = roots }
}

// refuseLiveRecordings refuses path, absolute and cleaned, when it shares a folder with a location
// «Aufnahmen»: the location itself, a folder below it and a folder that holds it, compared on the
// written and on the resolved paths like refuseOverlap.
func (s *Service) refuseLiveRecordings(ctx context.Context, path string) error {
	if s.liveRecordingRoots == nil {
		return nil
	}
	roots, err := s.liveRecordingRoots(ctx)
	if err != nil {
		return fmt.Errorf("live recording roots: %w", err)
	}
	real := resolved(path)
	for _, r := range roots {
		rec := filepath.Clean(r)
		recReal := resolved(rec)
		if nested(path, rec) || nested(rec, path) || nested(real, recReal) || nested(recReal, real) {
			return ErrLiveRecordingsRoot
		}
	}
	return nil
}
