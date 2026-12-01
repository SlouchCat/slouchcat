package dvr_test

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// The findings of the review of stage 5 (review-5-dvr.md, «An P4»), each as a test.

// H-1: a file of a part without its row (left by a crash) takes the next number; it is no state of
// the location and blocks nothing.
func TestDvrWriterStaleFileTakesNextNumber(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	if err := os.MkdirAll(filepath.Join(r.dir, dvwRecA), 0o700); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(r.dir, filepath.FromSlash(dvr.PartPath(dvwRecA, 1)))
	if err := os.WriteFile(stale, []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(10 * time.Second)
	r.settle(w)
	res := r.stop(w)
	p := r.parts(dvwRecA)
	if res.Parts != 1 || res.Gaps != 0 || len(p) != 2 || p[0].State != dvr.PartMissing || p[1].Seq != 2 ||
		p[1].State != dvr.PartClosed || len(r.space.Failures()) != 0 {
		t.Fatalf("result %+v, parts %+v, location failures %v", res, p, r.space.Failures())
	}
	if b, _ := os.ReadFile(stale); string(b) != "stale" {
		t.Fatal("the leftover file was overwritten")
	}
	if l := r.list(dvwRecA); len(l.Segments) == 0 || l.Segments[0].Part != 2 {
		t.Fatalf("list %+v", l)
	}
}

// M-2: the row of a part comes before its files: when it cannot be written, no file is made and
// the location is not blamed; the next keyframe tries again.
func TestDvrWriterRowBeforeFiles(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.exec(`CREATE TRIGGER dvw_no_part BEFORE INSERT ON live_recording_parts BEGIN SELECT RAISE(ABORT, 'test'); END`)
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(6 * time.Second)
	r.settle(w)
	if files := dvwFiles(t, r.dir); len(files) != 0 || len(r.space.Failures()) != 0 {
		t.Fatalf("files %v without a row, location failures %v", files, r.space.Failures())
	}
	r.exec(`DROP TRIGGER dvw_no_part`)
	r.write(6 * time.Second)
	r.settle(w)
	res := r.stop(w)
	if p := r.parts(dvwRecA); res.Parts != 1 || len(p) != 1 || p[0].State != dvr.PartClosed {
		t.Fatalf("result %+v, parts %+v", res, p)
	}
}

// H-1, recovery: an open row without a file and without saved bytes (a crash between the row and
// the files) is missing, but no data of the recording is.
func TestDvrWriterRecoverRowWithoutFile(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.recording(dvwRecB)
	r.exec(`UPDATE live_recordings SET state = 'recording' WHERE id = ?`, dvwRecB)
	r.exec(`INSERT INTO live_recording_parts (recording_id, seq, storage_id, started_at, bytes, state) VALUES (?, 1, 1, 1, 0, 'open')`, dvwRecB)
	if _, err := r.rec.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	var missing int
	if err := r.db.Read.QueryRowContext(t.Context(), `SELECT files_missing FROM live_recordings WHERE id = ?`, dvwRecB).Scan(&missing); err != nil {
		t.Fatal(err)
	}
	if p := r.parts(dvwRecB); p[0].State != dvr.PartMissing || missing != 0 {
		t.Fatalf("parts %+v, files_missing %d", p, missing)
	}
}

// writeCrashed copies part 1 of recording A as an open part of recording B with the first keep
// records of its index; the row has nothing saved.
func (r *dvwRig) writeCrashed(whole []dvr.Entry, ts []byte, keep int) {
	r.t.Helper()
	dirB := filepath.Join(r.dir, dvwRecB)
	if err := os.Mkdir(dirB, 0o700); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirB, "000001.ts"), ts, 0o600); err != nil {
		r.t.Fatal(err)
	}
	idx := dvr.IndexHeader()
	for _, e := range whole[:keep] {
		idx = dvr.AppendRecord(idx, e)
	}
	if err := os.WriteFile(filepath.Join(dirB, "000001.idx"), idx, 0o600); err != nil {
		r.t.Fatal(err)
	}
	r.recording(dvwRecB)
	r.exec(`UPDATE live_recordings SET state = 'recording' WHERE id = ?`, dvwRecB)
	r.exec(`INSERT INTO live_recording_parts (recording_id, seq, storage_id, started_at, bytes, state) VALUES (?, 1, 1, ?, 0, 'open')`,
		dvwRecB, r.parts(dvwRecA)[0].StartedAt)
}

// H-2, M-3: the rebuild of a part larger than a block of 1 MiB (no multiple of 188) gives the
// index the writer wrote, and it reads only the rest after the last good keyframe.
func TestDvrWriterRecoverLargePart(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{KeyBytes: 60000, FrameBytes: 20000, AudioBytes: 2000}, nil)
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(25 * time.Second)
	r.settle(w)
	r.stop(w)
	whole := r.index(dvwRecA, 1)
	ts := r.partFile(dvwRecA, 1)
	if len(ts) < 3*dvr.BlockSize {
		t.Fatalf("part of %d bytes, want several blocks", len(ts))
	}
	for _, keep := range []int{1, len(whole) - 3} {
		t.Run("", func(t *testing.T) {
			r.exec(`DELETE FROM live_recordings WHERE id = ?`, dvwRecB)
			_ = os.RemoveAll(filepath.Join(r.dir, dvwRecB))
			r.writeCrashed(whole, ts, keep)
			root, err := paths.NewRoot(r.dir)
			if err != nil {
				t.Fatal(err)
			}
			rt, err := paths.Open(root)
			if err != nil {
				t.Fatal(err)
			}
			_, read, err := dvr.RepairPart(t.Context(), rt, dvwRecB, 1, time.UnixMilli(r.parts(dvwRecA)[0].StartedAt))
			_ = rt.Close()
			if err != nil {
				t.Fatal(err)
			}
			rest := int64(len(ts)) - whole[keep-1].Offset
			if keep > 1 && read > rest {
				t.Fatalf("read %d bytes, the rest after the last good keyframe is %d", read, rest)
			}
			rebuilt := r.index(dvwRecB, 1)
			if len(rebuilt) != len(whole) {
				t.Fatalf("%d records rebuilt, %d written", len(rebuilt), len(whole))
			}
			for i := range whole {
				if whole[i].Offset != rebuilt[i].Offset || whole[i].Kind != rebuilt[i].Kind || whole[i].PTS != rebuilt[i].PTS {
					t.Fatalf("record %d: %+v, want %+v", i, rebuilt[i], whole[i])
				}
			}
		})
	}
}

// H-3: for a moment the location is an empty mount point (the share went away, the minute check
// has not run yet). A playlist then marks nothing missing; once the share is back, it plays.
func TestDvrWriterEmptyMountMarksNothing(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	const marker = ".slouchcat-live-store"
	if err := os.WriteFile(filepath.Join(r.dir, marker), []byte("01KB00000000000000000MARK1"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.space.RequireMarker(marker)
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(20 * time.Second)
	r.settle(w)
	r.stop(w)
	aside := r.dir + "-aside"
	if err := os.Rename(r.dir, aside); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(r.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	pr, err := r.rec.Parts(t.Context(), dvwRecA)
	if err != nil {
		t.Fatal(err)
	}
	if l, _ := pr.List(t.Context()); len(l.Segments) != 0 {
		t.Fatalf("segments from an empty mount point: %+v", l)
	}
	if err := os.Remove(r.dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(aside, r.dir); err != nil {
		t.Fatal(err)
	}
	if p := r.parts(dvwRecA); p[0].State != dvr.PartClosed {
		t.Fatalf("the part is %s after an empty mount point", p[0].State)
	}
	if l := r.list(dvwRecA); len(l.Segments) == 0 {
		t.Fatal("no segments once the share is back")
	}
}

// N-7: fdatasync every 10 s and at the end of each part, the folder entries saved once per part.
func TestDvrWriterSyncCalls(t *testing.T) {
	var (
		mu  sync.Mutex
		ops = map[string]int{}
	)
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.rec.SetProbe(func(op, _ string) {
		mu.Lock()
		ops[op]++
		mu.Unlock()
	})
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	for range 5 { // in steps, so the clock of the writer follows the stream
		r.write(5 * time.Second)
		r.settle(w)
	}
	r.g.SetSize(1920, 1080)
	r.write(5 * time.Second)
	r.settle(w)
	res := r.stop(w)
	mu.Lock()
	defer mu.Unlock()
	// Part 1: two syncs of the clock and one at its end; part 2: one at its end.
	if res.Parts != 2 || ops["syncdir"] != 2 || ops["create"] != 2 || ops["sync"] < 4 {
		t.Fatalf("result %+v, steps %v", res, ops)
	}
}

// N-7, 11 3.7: the recovery ends the gap that ran at the stop at the saved stand, so the planner
// continues with a gap «server_not_running» from there.
func TestDvrWriterRecoverEndsRunningGap(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(4 * time.Second)
	r.settle(w)
	r.space.SetFull(1, true)
	r.write(11 * time.Second)
	r.settle(w)
	r.rec.Shutdown(t.Context())
	g := r.gaps(dvwRecA)
	if len(g) != 1 || !g[0].running {
		t.Fatalf("gaps before the start %+v", g)
	}
	next := dvr.NewRecorder(dvr.Options{DB: r.db, Space: r.space, Clock: r.clock})
	got, err := next.Recover(t.Context())
	if err != nil || len(got) != 1 || !got[0].From.Equal(g[0].from) {
		t.Fatalf("recovered %+v, %v; gap from %v", got, err, g[0].from)
	}
	if g := r.gaps(dvwRecA); g[0].running || !g[0].to.Equal(g[0].from) {
		t.Fatalf("gaps after the start %+v", g)
	}
}

// N-4: the creation of a part's files hangs: after HungAfter its row says «hängt»; once the call
// returns, the part is given up, a gap «disk_too_slow» runs and the next keyframe starts a new part.
func TestDvrWriterCreateHung(t *testing.T) {
	var (
		mu    sync.Mutex
		stall = make(chan struct{})
		in    = make(chan struct{}, 1)
	)
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.rec.SetProbe(func(op, _ string) {
		mu.Lock()
		ch := stall
		mu.Unlock()
		if ch != nil && op == "create" {
			in <- struct{}{}
			<-ch
		}
	})
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(time.Second)
	<-in
	r.pass(dvr.HungAfter + time.Second)
	if p := r.parts(dvwRecA); len(p) != 1 || p[0].State != dvr.PartHung {
		t.Fatalf("parts %+v, want the part hung", p)
	}
	mu.Lock()
	close(stall)
	stall = nil
	mu.Unlock()
	r.settle(w)
	r.g.Jump(mpegts.Ticks(dvr.HungAfter + time.Second))
	r.write(6 * time.Second)
	r.settle(w)
	res := r.stop(w)
	p := r.parts(dvwRecA)
	g := r.gaps(dvwRecA)
	if res.Parts != 1 || len(p) != 2 || p[0].State != dvr.PartMissing || p[1].State != dvr.PartClosed ||
		len(g) != 1 || g[0].reason != string(dvr.GapDiskTooSlow) || g[0].running {
		t.Fatalf("result %+v, parts %+v, gaps %+v", res, p, g)
	}
}
