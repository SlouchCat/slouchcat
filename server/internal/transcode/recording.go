package transcode

import (
	"context"
	"io"
)

// Feeder opens n bytes of a recording's file from off on (concept 32 section 11.6). The session
// hands ffmpeg nothing else: no path, no address. The caller (package recording) reads them through
// its store; the returned reader is closed when the run ends.
type Feeder func(ctx context.Context, off, n int64) (io.ReadCloser, error)

// recordingInput is the input of a recording's session: the feed of its bytes and the environment
// of its encodes (recordingEnv).
type recordingInput struct {
	feed Feeder
	env  []string
}
