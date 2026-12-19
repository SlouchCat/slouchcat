package recording

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
)

// The writer at the ends of a recording: the disk, the folder, a crash, a restart of the server,
// the stop by a profile, the admission and the double start (concept 32 sections 6.5, 7.1, 8.3,
// K32-T-21, K32-T-25, K32-T-39).

// recordingFolders lists the recording folders below every account folder of the store.
func (e *writerEnv) recordingFolders() []string {
	e.t.Helper()
	var out []string
	accounts, _ := os.ReadDir(filepath.Join(e.media, "tv", recstore.AccountsDir))
	for _, a := range accounts {
		rs, _ := os.ReadDir(filepath.Join(e.media, "tv", recstore.AccountsDir, a.Name()))
		for _, r := range rs {
			out = append(out, r.Name())
		}
	}
	return out
}

// A full disk, a failing write and the reserve reached (section 8.3): the recording ends at once
// with what is written, the slot is free, and nothing is tried again.
func TestWriterDiskFullAndWriteError(t *testing.T) {
	for _, tc := range []struct {
		name   string
		harm   func(free *atomic.Int64, fail *atomic.Pointer[error])
		reason string
	}{
		{name: "disk full", reason: model.RecordingDiskFull, harm: func(_ *atomic.Int64, fail *atomic.Pointer[error]) { err := error(syscall.ENOSPC); fail.Store(&err) }},
		{name: "write error", reason: model.RecordingWriteError, harm: func(_ *atomic.Int64, fail *atomic.Pointer[error]) { err := errDisk; fail.Store(&err) }},
		{name: "reserve reached", reason: model.RecordingDiskFull, harm: func(free *atomic.Int64, _ *atomic.Pointer[error]) { free.Store(recstore.Reserve - 1) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newWriterEnv(t, false)
				var fail atomic.Pointer[error]
				var free atomic.Int64
				free.Store(100 << 30)
				e.svc.space = func(recstore.Folder, recstore.Env) (int64, int64, error) { return free.Load(), 500 << 30, nil }
				e.w.wrap = func(s sink) sink {
					return sinkFunc{s, func() error {
						if err := fail.Load(); err != nil {
							return *err
						}
						return nil
					}}
				}
				e.start()
				p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
				id := e.order(pPrimary, chOne, p)
				time.Sleep(12 * time.Minute)
				synctest.Wait()
				before := e.row(id).bytes
				tc.harm(&free, &fail)
				time.Sleep(15 * time.Second)
				synctest.Wait()
				r := e.row(id)
				if r.state != model.RecordingIncomplete || r.reason != tc.reason || r.bytes < before || r.ended == 0 {
					t.Fatalf("row %+v, want incomplete %s", r, tc.reason)
				}
				if tries, _, open := e.taps.counts(); tries != 1 || open != 0 {
					t.Fatalf("%d attempts, %d taps open; want 1 and 0", tries, open)
				}
				time.Sleep(15 * time.Minute)
				synctest.Wait()
				if tries, _, _ := e.taps.counts(); tries != 1 || e.row(id).state != model.RecordingIncomplete {
					t.Fatal("tried again after the end")
				}
				data, entries := e.files(id)
				checkEntries(t, data, entries)
			})
		})
	}
}

// The folder becomes unavailable during the recording (a share that is gone leaves an empty mount
// point): at the next check, at most 10 s later, the recording ends with storage_unavailable and
// keeps what it wrote.
func TestWriterFolderBecomesUnavailable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		e.start()
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
		id := e.order(pPrimary, chOne, p)
		time.Sleep(12 * time.Minute)
		synctest.Wait()
		tv := filepath.Join(e.media, "tv")
		if err := os.Rename(tv, tv+"-away"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(tv, 0o700); err != nil {
			t.Fatal(err)
		}
		time.Sleep(checkEvery + syncEvery)
		synctest.Wait()
		r := e.row(id)
		if r.state != model.RecordingIncomplete || r.reason != model.RecordingStorageUnavailable || r.bytes == 0 {
			t.Fatalf("row %+v", r)
		}
		if _, _, open := e.taps.counts(); open != 0 {
			t.Fatal("the slot is held")
		}
		if entries, _ := os.ReadDir(tv); len(entries) != 0 {
			t.Fatalf("written into the empty mount point: %v", entries)
		}
	})
}

// A panic of the writer ends only its recording, with write_error (K32-T-10); the planner and the
// next recording go on.
func TestWriterPanicEndsOneRecording(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		var armed atomic.Bool
		e.w.wrap = func(s sink) sink {
			return sinkFunc{s, func() error {
				if armed.CompareAndSwap(true, false) {
					panic("broken")
				}
				return nil
			}}
		}
		e.start()
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
		id := e.order(pPrimary, chOne, p)
		time.Sleep(12 * time.Minute)
		armed.Store(true)
		time.Sleep(time.Minute)
		synctest.Wait()
		if r := e.row(id); r.state != model.RecordingIncomplete || r.reason != model.RecordingWriteError {
			t.Fatalf("row %+v", r)
		}
		next := e.order(pPrimary, chTwo, e.programme(chTwo, "Krimi", time.Now().Add(10*time.Minute), 10*time.Minute))
		time.Sleep(30 * time.Minute)
		synctest.Wait()
		if r := e.row(next); r.state != model.RecordingCompleted {
			t.Fatalf("the next recording: %+v", r)
		}
	})
}

// A restart of the server in the middle of the programme (section 6.5, K32-T-25): the recording is
// resumed into the same file after a seam whose gap is the downtime. Before, the index is checked
// against the file: entries beyond its end and a broken entry with all after it are cut, and only
// an unfinished packet is cut from the file. Nothing is overwritten, and there is never a second
// file.
func TestWriterResumeAfterRestart(t *testing.T) {
	for _, tc := range []struct {
		name string
		harm func(t *testing.T, file, index string, entries []entry)
	}{
		{name: "clean"},
		{name: "index ahead of the file", harm: func(t *testing.T, file, _ string, entries []entry) {
			if err := os.Truncate(file, entries[len(entries)-3].offset+50); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "broken index", harm: func(t *testing.T, _, index string, entries []entry) {
			b, err := os.ReadFile(index)
			if err != nil {
				t.Fatal(err)
			}
			b[16+32*(len(entries)/2)+3] ^= 0xFF
			if err := os.WriteFile(index, b, 0o600); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newWriterEnv(t, false)
				e.start()
				p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
				id := e.order(pPrimary, chOne, p)
				time.Sleep(13 * time.Minute)
				synctest.Wait()
				dir := e.folder(id)
				file := filepath.Join(dir, recstore.FileName)
				var before []byte
				e.restart(2*time.Minute, func() {
					if r := e.row(id); r.state != model.RecordingRunning {
						t.Fatalf("after the stop of the server: %+v", r)
					}
					data, entries := e.files(id)
					if tc.harm != nil {
						tc.harm(t, file, filepath.Join(dir, recstore.IndexName), entries)
						data, _ = os.ReadFile(file)
					}
					before = data[:len(data)/recstore.PacketSize*recstore.PacketSize]
				})
				time.Sleep(15 * time.Minute)
				synctest.Wait()
				r := e.row(id)
				// The downtime is missing; with a harmed index also what lies after its last sound entry
				// (at most the three minutes of the programme before the stop).
				most := 2*time.Minute + 10*time.Second
				if tc.harm != nil {
					most += 3 * time.Minute
				}
				if r.state != model.RecordingIncomplete || r.reason != model.RecordingGap || r.seams != 1 ||
					r.missing < (2*time.Minute).Milliseconds() || r.missing > most.Milliseconds() {
					t.Fatalf("row %+v", r)
				}
				data, entries := e.files(id)
				checkEntries(t, data, entries)
				if !bytes.HasPrefix(data, before) || len(data) <= len(before) {
					t.Fatal("the file was not continued after its end")
				}
				var seam *entry
				for i := range entries {
					if entries[i].seam {
						seam = &entries[i]
					}
				}
				if seam == nil || seam.offset < int64(len(before)) || seam.gap < 2*time.Minute {
					t.Fatalf("the seam of the restart: %+v", seam)
				}
				// H-2: the recording time after the restart is greater than every time before.
				for i := range entries {
					if entries[i].seam && i > 0 && entries[i].time <= entries[i-1].time {
						t.Fatalf("the first entry after the restart has the time %v, the one before %v", entries[i].time, entries[i-1].time)
					}
				}
				if names := e.recordingFolders(); len(names) != 1 {
					t.Fatalf("recording folders %v, want one", names)
				}
			})
		})
	}
}

// The stop by a profile with the real writer, every cell of the right column of K32-T-21: without
// data the row goes and no folder stays; with at most 10 s missing «Abgeschlossen»; else
// «Abgebrochen» with the file.
func TestWriterStopByProfile(t *testing.T) {
	for _, tc := range []struct {
		name   string
		silent bool
		at     time.Duration // after the order
		state  string
	}{
		{name: "without data", silent: true, at: 12 * time.Minute},
		{name: "in the lag", at: 21 * time.Minute, state: model.RecordingCompleted},
		{name: "in the programme", at: 15 * time.Minute, state: model.RecordingCancelled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newWriterEnv(t, false)
				e.taps.set(func(f *fakeTaps) { f.channel(chOne).silent = tc.silent })
				e.start()
				p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
				id := e.order(pPrimary, chOne, p)
				time.Sleep(tc.at)
				synctest.Wait()
				if err := e.svc.StopRecording(e.ctx, nil, session(pPrimary), id); err != nil {
					t.Fatal(err)
				}
				r := e.row(id)
				if _, _, open := e.taps.counts(); open != 0 {
					t.Fatal("the slot is held after the stop")
				}
				if tc.state == "" {
					if r.found || len(e.recordingFolders()) != 0 {
						t.Fatalf("stopped without data: row %+v, folders %v", r, e.recordingFolders())
					}
					return
				}
				reason := ""
				if tc.state == model.RecordingCancelled {
					reason = model.RecordingStoppedByUser
				}
				if r.state != tc.state || r.reason != reason || r.bytes == 0 {
					t.Fatalf("row %+v, want %s %q", r, tc.state, reason)
				}
				data, entries := e.files(id)
				checkFile(t, data, entries, e.taps.sent(chOne))
			})
		})
	}
}

// The admission fails after the tap was opened (K32-T-39): the run is stopped before it writes, the
// slot is free at once, no folder is made, and the recording waits for its quota.
func TestWriterAdmissionFailsAfterTheOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		e.exec(`UPDATE accounts SET recording_quota_gb = 1 WHERE id = 1`)
		old := e.insert(9, model.RecordingCompleted, time.Now().Add(-48*time.Hour), time.Now().Add(-47*time.Hour),
			map[string]any{"store_id": e.store, "bytes": int64(1)<<30 - 1})
		e.taps.onOpen = func(int64) { e.exec(`UPDATE recordings SET bytes = bytes + 1 WHERE public_id = ?`, old) }
		e.start()
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
		id := e.order(pPrimary, chOne, p)
		time.Sleep(6 * time.Minute)
		synctest.Wait()
		if tries, opens, open := e.taps.counts(); tries != 1 || opens != 1 || open != 0 {
			t.Fatalf("%d attempts, %d taps, %d open; want 1, 1, 0", tries, opens, open)
		}
		if r := e.row(id); r.state != model.RecordingWaiting || r.reason != model.RecordingQuota || r.rel != "" {
			t.Fatalf("row %+v", r)
		}
		if names := e.recordingFolders(); len(names) != 0 {
			t.Fatalf("recording folders %v", names)
		}
	})
}

// The planner started twice and rounds at once: one tap, one run, one file.
func TestWriterDoubleStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
		id := e.order(pPrimary, chOne, p)
		time.Sleep(5 * time.Minute)
		e.start()
		e.start()
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				e.svc.SlotAvailable()
				e.svc.round(t.Context())
			})
		}
		wg.Wait()
		time.Sleep(21 * time.Minute)
		synctest.Wait()
		if _, opens, _ := e.taps.counts(); opens != 1 || e.row(id).state != model.RecordingCompleted {
			t.Fatalf("%d taps, row %+v", opens, e.row(id))
		}
		if names := e.recordingFolders(); len(names) != 1 {
			t.Fatalf("recording folders %v", names)
		}
	})
}

// An instant recording is measured from its first entry point (K32-T-20, A-10): a source that needs
// 30 s for its first picture costs it nothing.
func TestWriterInstantFromTheFirstEntryPoint(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		e.taps.set(func(f *fakeTaps) { f.channel(chOne).silent = true })
		e.start()
		rec, created, err := e.instant(pPrimary, chOne, intp(30))
		if err != nil || !created {
			t.Fatal(err)
		}
		time.Sleep(30 * time.Second)
		e.taps.set(func(f *fakeTaps) { f.channel(chOne).silent = false })
		time.Sleep(40 * time.Minute)
		synctest.Wait()
		if r := e.row(rec.ID); r.state != model.RecordingCompleted || r.missing != 0 || r.bytes == 0 {
			t.Fatalf("row %+v", r)
		}
	})
}

// The writer reads the end of the broadcast from the row: the follow of section 7.4 extends it
// during the recording, and a disturbance after the old end is now in the programme and counts.
func TestWriterFollowsTheExtendedEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		e.start()
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
		id := e.order(pPrimary, chOne, p)
		time.Sleep(12 * time.Minute)
		e.exec(`UPDATE recordings SET air_end = air_end + ?, programme_end = programme_end + ?, window_end = window_end + ? WHERE public_id = ?`,
			(10 * time.Minute).Milliseconds(), (10 * time.Minute).Milliseconds(), (10 * time.Minute).Milliseconds(), id)
		e.svc.SlotAvailable()
		time.Sleep(10 * time.Minute) // 2 minutes after the old end of the broadcast
		e.taps.disturb(chOne, 30*time.Second)
		time.Sleep(20 * time.Minute)
		synctest.Wait()
		r := e.row(id)
		if r.state != model.RecordingIncomplete || r.reason != model.RecordingGap || r.ended != p.End.Add(10*time.Minute+Lag).UnixMilli() {
			t.Fatalf("row %+v", r)
		}
	})
}

// While the writer records, the folder does not change (section 6.7): the change is refused with
// model.ErrRecordingActive, and the recording ends complete in its folder.
func TestWriterHoldsTheFolder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		e.start()
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
		id := e.order(pPrimary, chOne, p)
		time.Sleep(12 * time.Minute)
		synctest.Wait()
		if err := os.Mkdir(filepath.Join(e.media, "other"), 0o700); err != nil {
			t.Fatal(err)
		}
		_, err := e.svc.UpdateSettings(e.ctx, model.RecordingSettingsInput{Folder: &model.RecordingFolderInput{RootID: "c0", Rel: "other"}})
		if !errors.Is(err, model.ErrRecordingActive) {
			t.Fatalf("change of the folder during a recording: %v", err)
		}
		time.Sleep(15 * time.Minute)
		synctest.Wait()
		if r := e.row(id); r.state != model.RecordingCompleted {
			t.Fatalf("row %+v", r)
		}
		if entries, _ := os.ReadDir(filepath.Join(e.media, "other")); len(entries) != 0 {
			t.Fatalf("the other folder: %v", entries)
		}
	})
}

// hangEngine opens runs whose end never comes after Stop: an engine that does not answer.
type hangEngine struct {
	mu   sync.Mutex
	runs []*hangRun
}

type hangRun struct {
	done chan struct{}
	once sync.Once
}

func (h *hangEngine) Begin(context.Context, Job) (Run, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := &hangRun{done: make(chan struct{})}
	h.runs = append(h.runs, r)
	return r, ""
}

func (h *hangEngine) Settle(context.Context, Job) Result { return Result{} }

func (h *hangEngine) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.runs)
}

func (r *hangRun) Write()                {}
func (r *hangRun) Stop()                 {}
func (r *hangRun) Done() <-chan struct{} { return r.done }
func (r *hangRun) Result() Result        { return Result{Data: true, Missing: time.Hour} }
func (r *hangRun) end()                  { r.once.Do(func() { close(r.done) }) }

// A profile's stop waits at most stopWait for the run, then reports an error and frees the round
// of the planner; the stop is stored when the run ends. Stop of the server waits at most
// shutdownWait.
func TestStopRecordingDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		h := &hangEngine{}
		e.svc.Start(h)
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), time.Hour)
		id := e.order(pPrimary, chOne, p)
		time.Sleep(6 * time.Minute)
		synctest.Wait()
		began := time.Now()
		if err := e.svc.StopRecording(e.ctx, nil, session(pPrimary), id); err == nil || time.Since(began) != stopWait {
			t.Fatalf("stop of a hanging run: %v after %v, want an error after %v", err, time.Since(began), stopWait)
		}
		// The round is free: another recording begins.
		e.order(pPrimary, chTwo, e.programme(chTwo, "Krimi", time.Now().Add(5*time.Minute), time.Hour))
		time.Sleep(retryInterval)
		synctest.Wait()
		if h.count() != 2 {
			t.Fatalf("%d runs, want 2", h.count())
		}
		h.mu.Lock()
		first, second := h.runs[0], h.runs[1]
		h.mu.Unlock()
		first.end()
		synctest.Wait()
		if r := e.row(id); r.state != model.RecordingCancelled || r.reason != model.RecordingStoppedByUser {
			t.Fatalf("after the run ended: %+v", r)
		}
		began = time.Now()
		e.svc.Stop()
		if time.Since(began) != shutdownWait {
			t.Fatalf("Stop took %v, want %v", time.Since(began), shutdownWait)
		}
		second.end()
		synctest.Wait()
	})
}

// TestSandboxRecordingWriterKeepsOutOfProduction (section 17.2, K32-S-18): in sandbox mode with the
// folder and the store of production in its settings, a run of the writer never opens the files of
// a recording there; it ends with storage_unavailable, and the folder keeps only its marker, the
// same byte for byte.
func TestSandboxRecordingWriterKeepsOutOfProduction(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, true)
		e.svc.now = time.Now
		taps := newFakeTaps()
		w := newWriter(e.svc, taps)
		prod, err := recstore.CreateMarker(recstore.Folder{Root: e.media, Rel: "tv"}, recstore.Env{BrowseRoots: []string{e.media}}, newKey(t), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range map[string]string{"recording.root": `{"root":"` + e.media + `","rel":"tv"}`, "recording.store": prod.Store} {
			if _, err := e.db.Write.ExecContext(e.ctx, `INSERT INTO settings (key, value, updated_at) VALUES (?, ?, 1)`, k, v); err != nil {
				t.Fatal(err)
			}
		}
		tv := filepath.Join(e.media, "tv")
		marker, err := os.ReadFile(filepath.Join(tv, recstore.MarkerName))
		if err != nil {
			t.Fatal(err)
		}
		job := Job{RecordingID: newKey(t), AccountID: e.owner, ChannelID: chOne, StoreID: prod.Store,
			AirStart: time.Now(), AirEnd: time.Now().Add(time.Hour)}
		// Begin refuses before the tap: the folder is readonly in sandbox mode.
		if run, reason := w.Begin(e.ctx, job); run != nil || reason != model.RecordingStorageUnavailable {
			t.Fatalf("begin: %v, %s; want no run and storage_unavailable", run, reason)
		}
		if tries, _, _ := taps.counts(); tries != 0 {
			t.Fatal("the tap was opened for a folder that is not usable")
		}
		// And a run that got past it never opens the files of a recording there.
		run, reason := w.begin(e.ctx, job)
		if run == nil {
			t.Fatalf("begin: %s", reason)
		}
		run.Write()
		time.Sleep(time.Minute)
		synctest.Wait()
		select {
		case <-run.Done():
		default:
			t.Fatal("the run did not end")
		}
		if res := run.Result(); res.Reason != model.RecordingStorageUnavailable || res.Data || res.RelPath != "" {
			t.Fatalf("result %+v", res)
		}
		if _, _, open := taps.counts(); open != 0 {
			t.Fatal("the tap is held")
		}
		entries, err := os.ReadDir(tv)
		if err != nil || len(entries) != 1 || entries[0].Name() != recstore.MarkerName {
			t.Fatalf("entries of the folder of production %v, %v; want only the marker", entries, err)
		}
		if after, _ := os.ReadFile(filepath.Join(tv, recstore.MarkerName)); !bytes.Equal(marker, after) {
			t.Fatal("the marker of production changed")
		}
		// Settle reads what is on disk without creating anything there (H-5).
		if res := w.Settle(e.ctx, job); res.Reason != model.RecordingStorageUnavailable || res.Data {
			t.Fatalf("settle: %+v", res)
		}
		entries, err = os.ReadDir(tv)
		if err != nil || len(entries) != 1 || entries[0].Name() != recstore.MarkerName {
			t.Fatalf("entries of the folder of production after Settle %v, %v; want only the marker", entries, err)
		}
	})
}

// K-1: after a restart the recording folder is not there yet (a share not mounted): the recording
// keeps the state «Läuft», no tap is opened, and it is resumed with a seam once the folder is back
// (K32-T-25). The begin of a new recording does not open a tap without the folder either.
func TestWriterResumeWaitsForTheFolder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newWriterEnv(t, false)
		e.start()
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
		id := e.order(pPrimary, chOne, p)
		time.Sleep(13 * time.Minute)
		synctest.Wait()
		tv := filepath.Join(e.media, "tv")
		e.restart(time.Minute, func() {
			if err := os.Rename(tv, tv+"-away"); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(tv, 0o700); err != nil {
				t.Fatal(err)
			}
		})
		tries, _, _ := e.taps.counts()
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if r := e.row(id); r.state != model.RecordingRunning || r.ended != 0 {
			t.Fatalf("without the folder: %+v", r)
		}
		if n, _, open := e.taps.counts(); n != tries || open != 0 {
			t.Fatalf("%d attempts, %d taps open without the folder; want %d and 0", n, open, tries)
		}
		if entries, _ := os.ReadDir(tv); len(entries) != 0 {
			t.Fatalf("written into the empty mount point: %v", entries)
		}
		if err := os.Remove(tv); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tv+"-away", tv); err != nil {
			t.Fatal(err)
		}
		time.Sleep(retryInterval + time.Second)
		synctest.Wait()
		if _, _, open := e.taps.counts(); open != 1 {
			t.Fatal("not resumed once the folder was back")
		}
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		r := e.row(id)
		if r.state != model.RecordingIncomplete || r.reason != model.RecordingGap || r.seams != 1 ||
			r.missing < (3*time.Minute).Milliseconds() || r.missing > (3*time.Minute+20*time.Second).Milliseconds() {
			t.Fatalf("row %+v", r)
		}
		data, entries := e.files(id)
		checkEntries(t, data, entries)
	})
}

// H-4: the stop of the server ends within shutdownWait, below the 10 s of the server, also when a
// profile's stop holds the round of the planner for a run that does not answer.
func TestStopEndsInTimeBehindAProfileStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		h := &hangEngine{}
		e.svc.Start(h)
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), time.Hour)
		id := e.order(pPrimary, chOne, p)
		time.Sleep(6 * time.Minute)
		synctest.Wait()
		stopped := make(chan error, 1)
		go func() { stopped <- e.svc.StopRecording(e.ctx, nil, session(pPrimary), id) }()
		time.Sleep(time.Second)
		began := time.Now()
		e.svc.Stop()
		if d := time.Since(began); d > shutdownWait || shutdownWait >= 10*time.Second {
			t.Fatalf("Stop took %v, want at most %v below 10 s", d, shutdownWait)
		}
		if err := <-stopped; err == nil {
			t.Error("the profile's stop of a run that does not answer reported success")
		}
		h.mu.Lock()
		for _, r := range h.runs {
			r.end()
		}
		h.mu.Unlock()
		time.Sleep(time.Second) // the barrier of Stop polls s.begin until the profile's stop let go
		synctest.Wait()
	})
}

// The real writer with a hanging disk (K32-T-10): a profile's stop gives the tap back at once and
// ends the recording within stopGrace; the stop of the server ends within shutdownWait, gives the
// tap back at once and leaves the recording «Läuft».
func TestWriterStopsWithAHangingDisk(t *testing.T) {
	for _, byProfile := range []bool{true, false} {
		t.Run(map[bool]string{true: "profile", false: "server"}[byProfile], func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newWriterEnv(t, false)
				var g gate
				e.w.wrap = func(s sink) sink { return sinkFunc{s, g.wait} }
				e.start()
				p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), 10*time.Minute)
				id := e.order(pPrimary, chOne, p)
				time.Sleep(13 * time.Minute)
				g.close()
				time.Sleep(time.Minute)
				began := time.Now()
				if byProfile {
					if err := e.svc.StopRecording(e.ctx, nil, session(pPrimary), id); err != nil {
						t.Fatal(err)
					}
				} else {
					e.svc.Stop()
				}
				took := time.Since(began)
				if _, _, open := e.taps.counts(); open != 0 {
					t.Fatal("the tap is held")
				}
				r := e.row(id)
				switch {
				case byProfile && (took > stopGrace+3*dbWait || r.state != model.RecordingCancelled || r.reason != model.RecordingStoppedByUser):
					t.Fatalf("stop by the profile after %v: %+v", took, r)
				case !byProfile && (took > shutdownWait || r.state != model.RecordingRunning):
					t.Fatalf("stop of the server after %v: %+v", took, r)
				}
				g.open()
				synctest.Wait()
			})
		})
	}
}
