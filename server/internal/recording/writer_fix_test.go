package recording

import (
	"bytes"
	"database/sql"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/model"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// The corrections of the writer after the review of package 4b.

// An instant recording that waited 2 minutes for a slot is «Unvollständig» with late_start: only
// the way from the open of its tap to its first entry point is excused (K32-T-20, K32-T-21).
func TestWriterInstantWaitCounts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		e.taps.set(func(f *fakeTaps) { f.refuse[chOne] = live.ErrTapNoSlot })
		e.start()
		rec, created, err := e.instant(pPrimary, chOne, intp(30))
		if err != nil || !created {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if r := e.row(rec.ID); r.state != model.RecordingWaiting || r.reason != model.RecordingNoSlot {
			t.Fatalf("without a slot: %+v", r)
		}
		e.taps.set(func(f *fakeTaps) { delete(f.refuse, chOne) })
		e.taps.hint()
		time.Sleep(40 * time.Minute)
		synctest.Wait()
		r := e.row(rec.ID)
		if r.state != model.RecordingIncomplete || r.reason != model.RecordingLateStart ||
			r.missing < (2*time.Minute).Milliseconds() || r.missing > (2*time.Minute+10*time.Second).Milliseconds() {
			t.Fatalf("row %+v, want incomplete late_start with about 2 minutes missing", r)
		}
	})
}

// A resumed run that wrote nothing new ends while the disk does not answer: Done comes anyway
// within its bounds, from the summary of the row, and the recording does not stay «Läuft».
func TestWriterDoneWithAHangingDiskAfterAResume(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		e.start()
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
		id := e.order(pPrimary, chOne, p)
		time.Sleep(13 * time.Minute)
		synctest.Wait()
		hang := make(chan struct{})
		e.trap = func(where string) {
			if where == "disk" {
				<-hang
			}
		}
		e.restart(time.Minute, func() {
			e.taps.set(func(f *fakeTaps) { f.channel(chOne).silent = true })
		})
		time.Sleep(12*time.Minute + stopGrace + 2*dbWait + 4*dbWait)
		synctest.Wait()
		r := e.row(id)
		if r.state != model.RecordingIncomplete || r.reason != model.RecordingStorageUnavailable || r.bytes == 0 {
			t.Fatalf("row %+v, want incomplete storage_unavailable from the summary", r)
		}
		if _, _, open := e.taps.counts(); open != 0 {
			t.Fatal("the tap is held")
		}
		close(hang)
		synctest.Wait()
	})
}

// A run that ended without its hanging writer writes nothing more once the disk answers: the
// index stays as it was at the end, the file grows at most by the write that was under way
// (section 6.5).
func TestWriterAbandonedWritesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		var g gate
		e.w.wrap = func(s sink) sink { return sinkFunc{s, g.wait} }
		t.Cleanup(g.open)
		e.start()
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
		id := e.order(pPrimary, chOne, p)
		time.Sleep(12 * time.Minute)
		g.close()
		time.Sleep(14 * time.Minute)
		synctest.Wait()
		if r := e.row(id); r.state == model.RecordingRunning {
			t.Fatalf("still running: %+v", r)
		}
		dir := e.folder(id)
		size := func(name string) int64 {
			fi, err := os.Stat(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			return fi.Size()
		}
		file, index := size(recstore.FileName), size(recstore.IndexName)
		g.open()
		time.Sleep(time.Minute)
		synctest.Wait()
		if n := size(recstore.IndexName); n != index {
			t.Fatalf("the index grew from %d to %d bytes after the end", index, n)
		}
		if n := size(recstore.FileName); n-file > 4*1024 {
			t.Fatalf("the file grew by %d bytes after the end", n-file)
		}
	})
}

// The writer fails while the run waits to open its tap again: no new open, Done at once
// (K32-T-53).
func TestWriterFailureEndsTheWaitToReopen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		var free atomic.Int64
		free.Store(100 << 30)
		e.svc.space = func(recstore.Folder, recstore.Env) (int64, int64, error) { return free.Load(), 500 << 30, nil }
		e.start()
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
		id := e.order(pPrimary, chOne, p)
		time.Sleep(15 * time.Minute)
		e.taps.end(chOne, live.TapLimit)
		synctest.Wait()
		free.Store(recstore.Reserve - 1)
		time.Sleep(checkEvery + syncEvery)
		synctest.Wait()
		if r := e.row(id); r.state != model.RecordingIncomplete || r.reason != model.RecordingDiskFull {
			t.Fatalf("row %+v, want incomplete disk_full at once", r)
		}
		time.Sleep(reopenAfter)
		synctest.Wait()
		if tries, _, open := e.taps.counts(); tries != 1 || open != 0 {
			t.Fatalf("%d attempts, %d open; want 1 and 0", tries, open)
		}
	})
}

// syncBuffer is a log destination for several goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// The log names neither a path nor the keys of the account and the recording: a write error is
// logged by its class, a panic by the type of its value (rule 10, K32-S-11).
func TestWriterLogsNoPath(t *testing.T) {
	for _, tc := range []struct {
		name string
		harm func(path string) error
	}{
		{name: "write error", harm: func(path string) error { return &fs.PathError{Op: "write", Path: path, Err: syscall.EIO} }},
		{name: "panic", harm: func(path string) error { panic(path) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newWriterEnv(t, false)
				var out syncBuffer
				e.svc.log = slog.New(slog.NewTextHandler(&out, nil))
				var armed atomic.Pointer[string]
				e.w.wrap = func(s sink) sink {
					return sinkFunc{s, func() error {
						if p := armed.Swap(nil); p != nil {
							return tc.harm(*p)
						}
						return nil
					}}
				}
				e.start()
				p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
				id := e.order(pPrimary, chOne, p)
				time.Sleep(12 * time.Minute)
				synctest.Wait()
				path := filepath.Join(e.folder(id), recstore.FileName)
				armed.Store(&path)
				time.Sleep(time.Minute)
				synctest.Wait()
				if r := e.row(id); r.state != model.RecordingIncomplete || r.reason != model.RecordingWriteError {
					t.Fatalf("row %+v", r)
				}
				rel := e.row(id).rel
				log := out.String()
				for _, secret := range append(strings.Split(rel, "/"), e.media) {
					if secret != recstore.AccountsDir && strings.Contains(log, secret) {
						t.Fatalf("the log names %q:\n%s", secret, log)
					}
				}
				if !strings.Contains(log, "recording ends") && !strings.Contains(log, "crashed") {
					t.Fatalf("nothing logged:\n%s", log)
				}
			})
		})
	}
}

// The writer never waits for the database (H-6): while the summary hangs, the file keeps growing.
func TestWriterDoesNotWaitForTheSummary(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		hang := make(chan struct{})
		var armed atomic.Bool
		e.w.trap = func(where string) {
			if where == "summary" && armed.Load() {
				<-hang
			}
		}
		e.start()
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
		id := e.order(pPrimary, chOne, p)
		time.Sleep(12 * time.Minute)
		synctest.Wait()
		file := filepath.Join(e.folder(id), recstore.FileName)
		armed.Store(true)
		time.Sleep(checkEvery + syncEvery)
		synctest.Wait()
		before, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		after, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		if after.Size()-before.Size() < 40*fakeSize {
			t.Fatalf("the file grew by %d bytes in a minute while the summary hung", after.Size()-before.Size())
		}
		armed.Store(false)
		close(hang)
		time.Sleep(15 * time.Minute)
		synctest.Wait()
		if r := e.row(id); r.state != model.RecordingCompleted {
			t.Fatalf("row %+v", r)
		}
	})
}

// A panic at the end of a run ends only this recording: Done comes, the end state is stored (with
// nothing missing it is «Abgeschlossen», K32-T-21 ranks the missing time first, the reason
// write_error is kept only where data is missing); a panic at a hint «Platz verfügbar» ends
// nothing. The server goes on and the next recording is made (K32-T-10). A panic as the run
// begins to end ("ending") still ends the goroutine of the summary: a goroutine left blocked fails
// the synctest bubble.
func TestWriterPanicAtTheEndAndAtAHint(t *testing.T) {
	for _, place := range []string{"finish", "ending"} {
		t.Run(place, func(t *testing.T) { panicAtTheEnd(t, place) })
	}
}

func panicAtTheEnd(t *testing.T, place string) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		var finish, hint atomic.Bool
		e.w.trap = func(where string) {
			if (where == place && finish.Swap(false)) || (where == "hint" && hint.Swap(false)) {
				panic("broken")
			}
		}
		e.start()
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
		id := e.order(pPrimary, chOne, p)
		finish.Store(true)
		hint.Store(true)
		e.taps.hint()
		time.Sleep(26 * time.Minute)
		synctest.Wait()
		if r := e.row(id); r.state != model.RecordingCompleted || r.bytes == 0 || r.ended == 0 {
			t.Fatalf("row %+v", r)
		}
		next := e.order(pPrimary, chTwo, e.programme(chTwo, "Krimi", time.Now().Add(10*time.Minute), 10*time.Minute))
		time.Sleep(26 * time.Minute)
		synctest.Wait()
		if r := e.row(next); r.state != model.RecordingCompleted {
			t.Fatalf("the next recording: %+v", r)
		}
	})
}

// The fallback on the row when the disk does not answer at the end (fromRow): a folder in the row
// means data even without a summary (the server stopped before the first one), so the recording
// ends «Unvollständig», not «Fehlgeschlagen»; the missing time comes from the row's figures, never
// from the time of its last change, and is at least the missing time the row names.
func TestFromRowIsConservative(t *testing.T) {
	start := time.Date(2026, 12, 19, 20, 0, 0, 0, time.UTC)
	a := airTimes{start: start, end: start.Add(30 * time.Minute)}
	late := start.Add(40 * time.Minute).UnixMilli() // a later change of the row, after the end
	for _, tc := range []struct {
		name    string
		row     recordingq.Recording
		data    bool
		missing time.Duration
		state   string
	}{
		{"no summary yet", recordingq.Recording{RelPath: sql.NullString{String: "accounts/k/r", Valid: true}, UpdatedAt: late},
			true, 30 * time.Minute, model.RecordingIncomplete},
		{"a summary", recordingq.Recording{RelPath: sql.NullString{String: "accounts/k/r", Valid: true}, Bytes: 1 << 20,
			DurationMs: (20 * time.Minute).Milliseconds(), MissingMs: (time.Minute).Milliseconds(), UpdatedAt: late},
			true, 10 * time.Minute, model.RecordingIncomplete},
		{"more missing than unrecorded", recordingq.Recording{RelPath: sql.NullString{String: "accounts/k/r", Valid: true}, Bytes: 1 << 20,
			DurationMs: (29 * time.Minute).Milliseconds(), MissingMs: (3 * time.Minute).Milliseconds(), UpdatedAt: late},
			true, 3 * time.Minute, model.RecordingIncomplete},
		{"no folder", recordingq.Recording{UpdatedAt: late}, false, 0, model.RecordingFailed},
		{"a folder that is no relative path", recordingq.Recording{RelPath: sql.NullString{String: "../x", Valid: true}, UpdatedAt: late},
			false, 0, model.RecordingFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := fromRow(a, tc.row, true)
			state, reason, _ := endState(res, false, false)
			if res.Data != tc.data || (tc.data && res.Missing != tc.missing) || state != tc.state || reason != model.RecordingStorageUnavailable {
				t.Fatalf("%+v: %s %s", res, state, reason)
			}
		})
	}
}
