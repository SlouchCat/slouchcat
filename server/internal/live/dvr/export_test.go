package dvr

import (
	"context"
	"io"
	"os"
	"time"
)

// The internals the tests of package dvr_test look at (they import dvrtest, which imports dvr).

type Entry = entry

const (
	EntryKeyframe      = entryKeyframe
	EntryDiscontinuity = entryDiscontinuity
	EntryWrap          = entryWrap
	EntryEnd           = entryEnd
	RecordSize         = recordSize
	HeaderSize         = headerSize
)

func ReadIndex(r io.Reader) ([]Entry, int64, bool, error) { return readIndex(r) }

func AppendRecord(dst []byte, e Entry) []byte { return appendRecord(dst, e) }

func IndexHeader() []byte { return indexHeader() }

// Fed is the stream position up to which the feed of w read the ring.
func (w *Writer) Fed() int64 { return w.fed.Load() }

// Idle reports that the writer goroutine of w handled every item.
func (w *Writer) Idle() bool { return w.q.idle() }

// SetProbe runs f before every file step of the writers.
func (r *Recorder) SetProbe(f func(op, recordingID string)) { r.probe = f }

// RepairPart is the repair of the recovery on a folder; read is how much of the TS it read.
func RepairPart(ctx context.Context, r *os.Root, recordingID string, seq int, started time.Time) (size, read int64, err error) {
	res, err := repairPart(ctx, r, recordingID, seq, started)
	return res.size, res.read, err
}
