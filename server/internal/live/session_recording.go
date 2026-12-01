package live

import (
	"context"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The playback of a recording in a live session (concept 28 stage 5, 11-dvr.md 6, T-9): the same
// session type as live TV with the recording instead of the ring as its source. This is the seam
// of P4 for P7, which builds the sessions here; package dvr fulfils RecordingSource (P5: the access
// rule, P4: the playlist and the segments of the parts).

// RecordingSource is what a live session needs to play a recording.
type RecordingSource interface {
	// Listing returns the playlist of the recording for the profile of the session: complete
	// once it ended, growing while it runs. A recording the profile may not see is
	// model.ErrNotFound (404, never 403).
	Listing(ctx context.Context, session model.Session, recordingID string) (dvr.Listing, error)
	// Segment returns the bytes of one segment of the listing with PAT and PMT before it.
	Segment(ctx context.Context, recordingID string, seg dvr.Segment) ([]byte, error)
	// Changed is closed when the playlist of the running recording grew or the recording ended.
	Changed(recordingID string) <-chan struct{}
}
