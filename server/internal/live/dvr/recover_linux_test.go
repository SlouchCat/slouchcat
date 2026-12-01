//go:build linux

package dvr_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
)

// M-3: a part on a share that hangs (here a FIFO without a writer: opening it blocks) holds the
// start up for RecoverLimit at most; the part stays open for the next start, and the recording
// continues from its start (N-5).
func TestDvrWriterRecoverBounded(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, func(o *dvr.Options) { o.RecoverLimit = 300 * time.Millisecond })
	dirB := filepath.Join(r.dir, dvwRecB)
	if err := os.Mkdir(dirB, 0o700); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(dirB, "000001.ts")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { // lets the blocked open return
		if f, err := os.OpenFile(fifo, os.O_WRONLY, 0); err == nil {
			_ = f.Close()
		}
	})
	r.recording(dvwRecB)
	r.exec(`UPDATE live_recordings SET state = 'recording' WHERE id = ?`, dvwRecB)
	started := r.now.Add(-time.Minute).Truncate(time.Millisecond)
	r.exec(`INSERT INTO live_recording_parts (recording_id, seq, storage_id, started_at, bytes, state) VALUES (?, 1, 1, ?, 9400, 'open')`,
		dvwRecB, started.UnixMilli())
	begin := time.Now()
	got, err := r.rec.Recover(t.Context())
	if took := time.Since(begin); err != nil || took > 5*time.Second {
		t.Fatalf("recovery took %v: %v", took, err)
	}
	if len(got) != 1 || !got[0].From.Equal(started) || got[0].Parts != 1 {
		t.Fatalf("recovered %+v, want from the start of the open part %v", got, started)
	}
	if p := r.parts(dvwRecB); p[0].State != dvr.PartOpen {
		t.Fatalf("part %+v, want it open for the next start", p[0])
	}
}
