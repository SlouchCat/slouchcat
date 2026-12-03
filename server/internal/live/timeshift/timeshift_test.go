package timeshift

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// The session buffer of concept 28 stage 4 (10-timeshift.md; AK-L-009 and -010 file parts, -025,
// the piece-0 part of -123, -124, -128, -156, -157, -260, -261 and the CI part of -293).

// TestTimeshiftRunUpPieceZero: the run-up lies in piece 0, piece 1 starts at the first keyframe
// after the key press, and piece 0 goes as soon as the first segment of piece 1 is complete; no
// segment of the window lies before the key press (AK-L-123, E-28-35 (a)).
func TestTimeshiftRunUpPieceZero(t *testing.T) {
	r := newRig(t, nil)
	r.write(7 * time.Second) // keyframes at 0, 2, 4, 6 s: the ring holds a complete GOP before the press
	press := r.now
	b := r.open(sessA, 1)
	r.write(time.Second)
	waitFor(t, "piece 0 written", func() bool { return exists(filepath.Join(r.dir, b.dir, "000000.ts")) })
	r.advance(12*time.Second, b)
	waitFor(t, "piece 0 deleted", func() bool { return !exists(filepath.Join(r.dir, b.dir, "000000.ts")) })
	segs := b.Segments()
	if len(segs) == 0 {
		t.Fatal("no segments")
	}
	for _, s := range segs {
		if s.Piece == 0 || s.At.Before(press) {
			t.Fatalf("segment %d of piece %d at %s lies before the press %s", s.Seq, s.Piece, s.At, press)
		}
	}
	if ws := b.WindowStart(); ws.Before(press) || ws.Sub(press) > 2*time.Second {
		t.Fatalf("window start %s, press %s", ws, press)
	}
	if segs[0].Seq == 0 {
		t.Fatal("the segments of piece 0 kept their numbers: the first listed one should come after them")
	}
	if _, err := b.Read(Segment{Seq: 0}); !errors.Is(err, ErrGone) {
		t.Fatalf("segment 0 of piece 0: %v, want ErrGone", err)
	}
	data, err := b.Read(segs[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 2*mpegts.PacketSize || data[0] != 0x47 || data[1]&0x1F != 0 || data[2] != 0 {
		t.Fatal("a segment does not start with PAT")
	}
}

// TestTimeshiftSeparateBuffers: two tunes of the same channel have two folders with identifiers
// only, no file in both, modes 0700 and 0600, and each starts at its own key press: B, tuned
// 10 s later, starts ≥ 10 s later; closing A leaves B untouched (AK-L-009 file part).
func TestTimeshiftSeparateBuffers(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	a := r.open(sessA, 1)
	r.advance(10*time.Second, a)
	b := r.open(sessB, 3)
	r.advance(25*time.Second, a, b)

	da, db := filepath.Join(r.dir, sessA+"-1"), filepath.Join(r.dir, sessB+"-3")
	for _, d := range []string{da, db} {
		fi, err := os.Stat(d)
		if err != nil || fi.Mode().Perm() != 0o700 {
			t.Fatalf("folder %s: %v %v", d, fi.Mode(), err)
		}
	}
	inodes := map[uint64]string{}
	for _, d := range []string{da, db} {
		for _, f := range files(t, d) {
			fi, err := os.Lstat(filepath.Join(d, f))
			if err != nil {
				t.Fatal(err)
			}
			if fi.Mode().Perm() != 0o600 || !piecePattern.MatchString(f) {
				t.Fatalf("piece %s/%s: mode %v", d, f, fi.Mode())
			}
			st := fi.Sys().(*syscall.Stat_t)
			if st.Nlink != 1 {
				t.Fatalf("piece %s/%s has %d links", d, f, st.Nlink)
			}
			if other, dup := inodes[st.Ino]; dup {
				t.Fatalf("one inode in %s and %s", other, d)
			}
			inodes[st.Ino] = d
		}
	}
	sa, sb := a.Segments(), b.Segments()
	if len(sa) == 0 || len(sb) == 0 {
		t.Fatal("no segments")
	}
	if d := durOf(sb[0].PTS - sa[0].PTS); d < 10*time.Second {
		t.Fatalf("B starts %s after A, want ≥ 10 s", d)
	}
	before := files(t, db)
	a.Close()
	waitFor(t, "A deleted", func() bool { return !exists(da) })
	if after := files(t, db); len(after) < len(before) {
		t.Fatalf("closing A changed B: %v → %v", before, after)
	}
	if b.isEnded() || len(b.Segments()) == 0 {
		t.Fatal("B ended with A")
	}
}

// TestTimeshiftCloseDeletes: closing a buffer deletes every piece and the folder within 2 s, the
// bytes of the pool fall by its size, a reader of the old buffer gets nothing, and a symlink in
// the folder stays with its target (AK-L-010 file part, AK-L-261, SM-32).
func TestTimeshiftCloseDeletes(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	b := r.open(sessA, 1)
	r.advance(2*time.Minute, b)
	dir := filepath.Join(r.dir, b.dir)
	if n := len(files(t, dir)); n < 10 {
		t.Fatalf("%d pieces after 2 min", n)
	}
	seg := b.Segments()[0]
	// The writer may still write what came last: compare once it wrote it (review M10).
	var size int64
	waitFor(t, "the writer to write its backlog", func() bool {
		size = r.pool.Stats().Bytes
		return b.q.size() == 0 && size == b.Bytes() && size > 0
	})
	start := time.Now()
	b.Close()
	select {
	case <-b.Deleted():
	case <-time.After(2 * time.Second):
		t.Fatal("not deleted within 2 s")
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("deleting took %s", took)
	}
	if exists(dir) {
		t.Fatalf("folder left: %v", files(t, dir))
	}
	if s := r.pool.Stats(); s.Bytes != 0 || s.Buffers != 0 {
		t.Fatalf("pool after close: %+v", s)
	}
	if _, err := b.Read(seg); !errors.Is(err, ErrGone) {
		t.Fatalf("read after close: %v", err)
	}

	// A symlink in the folder of a buffer (to a file outside the location) stays, and so does
	// its target and, with it, the folder.
	outside := filepath.Join(t.TempDir(), "film.mkv")
	if err := os.WriteFile(outside, []byte("film"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := r.open(sessC, 1)
	r.advance(15*time.Second, c)
	if err := os.Symlink(outside, filepath.Join(r.dir, c.dir, "999999.ts")); err != nil {
		t.Fatal(err)
	}
	c.Close()
	<-c.Deleted()
	if got := files(t, filepath.Join(r.dir, c.dir)); len(got) != 1 || got[0] != "999999.ts" {
		t.Fatalf("left after close: %v", got)
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "film" {
		t.Fatalf("target of the symlink: %q %v", data, err)
	}
}

// TestTimeshiftWindow: with a set clock the window is never longer than the longest time shift,
// the media sequence of the first segment rises by the dropped segments, a dropped segment is
// gone, a shorter setting acts at once and a longer one from now on (AK-L-124).
func TestTimeshiftWindow(t *testing.T) {
	r := newRig(t, func(o *Options) { o.PieceDuration = time.Minute; o.MaxMinutes = 30 })
	r.write(5 * time.Second)
	b := r.open(sessA, 1)
	check := func(limit time.Duration) {
		t.Helper()
		segs := b.Segments()
		if len(segs) == 0 {
			t.Fatal("no segments")
		}
		if w := segs[len(segs)-1].End().Sub(segs[0].At); w > limit {
			t.Fatalf("window %s longer than %s", w, limit)
		}
		for i := 1; i < len(segs); i++ {
			if segs[i].Seq != segs[i-1].Seq+1 {
				t.Fatalf("sequence jumps %d → %d", segs[i-1].Seq, segs[i].Seq)
			}
		}
	}
	r.advance(20*time.Minute, b)
	check(30 * time.Minute)
	first := b.Segments()[0]

	r.settings(15, 0) // shorter: at once
	check(15 * time.Minute)
	now := b.Segments()[0]
	if now.Seq <= first.Seq {
		t.Fatalf("media sequence %d after the shorter setting, was %d", now.Seq, first.Seq)
	}
	if _, err := b.Read(first); !errors.Is(err, ErrGone) {
		t.Fatalf("dropped segment: %v", err)
	}
	if exists(filepath.Join(r.dir, b.dir, pieceName(first.Piece))) {
		t.Fatal("the piece of a dropped segment is still on disk")
	}

	for range 6 {
		r.advance(time.Minute, b)
		check(15 * time.Minute)
	}
	r.settings(60, 0) // longer: grows from now on, nothing comes back
	ws := b.WindowStart()
	r.advance(5*time.Minute, b)
	if got := b.WindowStart(); !got.Equal(ws) {
		t.Fatalf("window start moved from %s to %s after the longer setting", ws, got)
	}
	if w := b.Segments()[len(b.Segments())-1].End().Sub(ws); w < 19*time.Minute {
		t.Fatalf("window %s, want it to grow past 15 min", w)
	}
	if r.pool.Stats().MaxMinutes != 60 {
		t.Fatal("setting not kept")
	}
	// The bytes of the pool are the bytes on disk plus the block not yet written, after every drop.
	waitFor(t, "pool bytes = disk + block", func() bool {
		var disk int64
		for _, f := range files(t, r.dir) {
			if fi, err := os.Lstat(filepath.Join(r.dir, f)); err == nil {
				disk += fi.Size()
			}
		}
		b.mu.Lock()
		for _, p := range b.pieces {
			disk += p.size - p.flushed
		}
		b.mu.Unlock()
		return r.pool.Stats().Bytes == disk
	})
	r.settings(45, 0)
	if r.pool.Stats().MaxMinutes != DefaultMaxMinutes {
		t.Fatal("a value off the list is not the factory 60")
	}
}

// TestTimeshiftCap: at the cap the largest buffer loses its oldest piece first, none falls below
// MinKeep, none goes wholly, the shortened one hears it, the bytes stay at most the cap, and a new
// tune without room gets no buffer (W-10; the parts of AK-L-128, -025, -260 and the CI part of
// -293 with a cap that holds the least windows; rules_test.go has the rest).
func TestTimeshiftCap(t *testing.T) {
	retries := 0
	r := newRig(t, func(o *Options) { o.OnRecover = func() { retries++ } })
	r.write(5 * time.Second)
	a := r.open(sessA, 1)
	r.advance(80*time.Second, a)
	b := r.open(sessB, 1)
	r.advance(10*time.Second, a, b)
	aBefore, bBefore := a.WindowStart(), b.WindowStart()
	limit := a.least() + b.least()
	r.settings(60, limit)

	maxOver := int64(0)
	for range 20 {
		r.advance(5*time.Second, a, b)
		maxOver = max(maxOver, r.pool.Stats().Bytes-limit)
	}
	if maxOver > 0 {
		t.Fatalf("bytes over the cap by %d", maxOver)
	}
	if !a.WindowStart().After(aBefore) {
		t.Fatal("the largest buffer A was not shortened")
	}
	if b.WindowStart().Before(bBefore) {
		t.Fatal("B's window start moved back")
	}
	// None ends, none goes wholly, none falls below MinKeep (30 s).
	for _, x := range []*Buffer{a, b} {
		segs := x.Segments()
		if x.isEnded() || len(segs) == 0 {
			t.Fatalf("buffer %s ended or emptied by the cap", x.dir)
		}
		if w := content(x); w < 30*time.Second {
			t.Fatalf("buffer %s shortened to %s", x.dir, w)
		}
	}
	if !hasNotice(a.Notices(), NoticeShortened) {
		t.Fatal("A did not hear timeshift_shortened")
	}

	// At its least window: a new tune gets no buffer, and none ends for it.
	_, err := r.pool.Open(Owner{Session: sessC, Tune: 1}, r.h, r.now)
	if !errors.Is(err, ErrStorageFull) || ReasonOf(err) != ReasonStorageFull {
		t.Fatalf("open at the cap: %v", err)
	}
	if exists(filepath.Join(r.dir, sessC+"-1")) {
		t.Fatal("a refused buffer left a folder")
	}
	if a.isEnded() || b.isEnded() {
		t.Fatal("a running buffer ended for a new tune")
	}
	// A cap without room for MinKeep of every buffer ends them (Marco, 30 November 2026).
	r.settings(60, 1)
	waitFor(t, "the buffers to end", func() bool { return a.isEnded() && b.isEnded() })
	// The tunes try again only once the least windows have fitted for 60 s: not under this cap
	// («kein Hin und Her», review M8), then 60 s after the cap is raised.
	r.pool.tick(t0.Add(2 * time.Minute))
	if retries != 0 {
		t.Fatalf("OnRecover called %d times without room", retries)
	}
	raised := t0.Add(3 * time.Minute)
	r.pool.tick(raised) // the last tick without room
	r.settings(60, 0)
	r.pool.tick(raised.Add(59 * time.Second))
	if retries != 0 {
		t.Fatal("recovered before 60 s of room")
	}
	r.pool.tick(raised.Add(60 * time.Second))
	if retries != 1 {
		t.Fatalf("OnRecover called %d times after 60 s of room, want 1", retries)
	}
}

func hasNotice(list []Notice, n Notice) bool {
	for _, x := range list {
		if x == n {
			return true
		}
	}
	return false
}

// TestTimeshiftReserve: others fill the volume down to the reserve: no new piece starts, and a new
// tune gets no buffer; the running one keeps its window (it holds MinKeep above the reserve) and
// goes on once there is room again. Others filling the volume deeper end it (Marco's decision of 30
// November 2026); the free space returning for 60 s calls OnRecover once (parts of AK-L-025, -152,
// -157 and -260).
func TestTimeshiftReserve(t *testing.T) {
	recovered := 0
	r := newRig(t, func(o *Options) { o.OnRecover = func() { recovered++ }; o.Tick = 5 * time.Millisecond })
	r.write(5 * time.Second)
	b := r.open(sessA, 1)
	r.advance(40*time.Second, b)
	dir := filepath.Join(r.dir, b.dir)
	highest := func() int {
		n := -1
		for _, f := range files(t, dir) {
			if k, err := strconv.Atoi(strings.TrimSuffix(f, ".ts")); err == nil && k > n {
				n = k
			}
		}
		return n
	}
	top, window := highest(), content(b)
	r.space.set(func(s *fakeSpace) { s.fixed, s.reserve = 10<<20, 10<<20 })
	r.write(32 * time.Second)
	waitFor(t, "the writer to wait for room", b.stalled)
	if n := highest(); n > top+1 || b.isEnded() || content(b) < min(window, r.pool.o.MinKeep) {
		t.Fatalf("piece %d (last before: %d), window %s, was %s, ended %v", n, top, content(b), window, b.Err())
	}
	if _, err := r.pool.Open(Owner{Session: sessB, Tune: 1}, r.h, r.now); !errors.Is(err, ErrStorageFull) {
		t.Fatalf("open below the reserve: %v", err)
	}
	r.space.set(func(s *fakeSpace) { s.fixed = 0 })
	waitFor(t, "the writer to go on", func() bool { return highest() > top+1 })

	// Others take the volume below the reserve: no room for MinKeep any more.
	r.space.set(func(s *fakeSpace) { s.fixed = 1 })
	r.write(32 * time.Second)
	waitFor(t, "buffer ends far below the reserve", b.isEnded)
	if !errors.Is(b.Err(), ErrStorageFull) || ReasonOf(b.Err()) != ReasonStorageFull || !hasNotice(b.Notices(), NoticeUnavailable) {
		t.Fatalf("err %v", b.Err())
	}
	<-b.Deleted()
	if exists(filepath.Join(r.dir, b.dir)) {
		t.Fatal("files of the ended buffer left")
	}

	// The location is in order again: after 60 s (set clock) every running tune gets a new
	// buffer through OnRecover, once.
	back := t0.Add(time.Hour)
	r.space.set(func(s *fakeSpace) { s.fixed = 0; s.health, s.since = model.LiveStorageReady, back })
	r.pool.tick(back)
	r.pool.tick(back.Add(59 * time.Second))
	if recovered != 0 {
		t.Fatal("recovered before 60 s")
	}
	r.pool.tick(back.Add(60 * time.Second))
	r.pool.tick(back.Add(61 * time.Second))
	if recovered != 1 {
		t.Fatalf("OnRecover called %d times, want 1", recovered)
	}
	if _, err := r.pool.Open(Owner{Session: sessB, Tune: 2}, r.h, r.now); err != nil {
		t.Fatalf("open after the return: %v", err)
	}
}

// TestTimeshiftLocationFails: a write error ends the buffer, the location hears it, nothing is
// written anywhere else (no fallback, T-25); a location that turns missing ends the buffers on it
// at the next tick, and a new tune gets no buffer (AK-L-157, 10 10.3).
func TestTimeshiftLocationFails(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	b := r.open(sessA, 1)
	r.advance(15*time.Second, b)
	dir := filepath.Join(r.dir, b.dir)
	top := -1
	for _, f := range files(t, dir) {
		if k, err := strconv.Atoi(strings.TrimSuffix(f, ".ts")); err == nil && k > top {
			top = k
		}
	}
	// The next piece cannot be created: its name is taken (as an I/O error would refuse it).
	if err := os.WriteFile(filepath.Join(dir, pieceName(top+1)), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r.advance(15*time.Second, b)
	waitFor(t, "buffer ends on the write error", b.isEnded)
	if !errors.Is(b.Err(), ErrStorageMissing) || !hasNotice(b.Notices(), NoticeUnavailable) {
		t.Fatalf("err %v", b.Err())
	}
	r.space.mu.Lock()
	failed := len(r.space.failed)
	r.space.mu.Unlock()
	if failed == 0 {
		t.Fatal("the location did not hear the write error")
	}
	<-b.Deleted()
	if others := files(t, r.dir); len(others) != 0 {
		t.Fatalf("files after the failure: %v", others)
	}

	c := r.open(sessC, 1)
	r.advance(10*time.Second, c)
	r.space.set(func(s *fakeSpace) { s.health, s.since = model.LiveStorageMissing, r.now })
	r.pool.tick(r.now)
	waitFor(t, "buffer ends with the location", c.isEnded)
	if ReasonOf(c.Err()) != ReasonStorageMissing {
		t.Fatalf("reason %q", ReasonOf(c.Err()))
	}
	r.space.set(func(s *fakeSpace) { s.missing = true })
	if _, err := r.pool.Open(Owner{Session: sessD, Tune: 1}, r.h, r.now); ReasonOf(err) != ReasonStorageMissing {
		t.Fatalf("open without location: %v", err)
	}
}

// TestTimeshiftSweep: the start sweep empties the location of folders and pieces of the own
// pattern only; a foreign file, a folder of another name and a symlink with a piece name stay,
// and so does the target of the symlink. In operation a folder without an active tune goes after
// 60 s, the folder of a running buffer never (AK-L-156, -261).
func TestTimeshiftSweep(t *testing.T) {
	r := newRig(t, nil)
	mk := func(rel string, data string) {
		t.Helper()
		p := filepath.Join(r.dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mk(sessA+"-1/000001.ts", "x")
	mk(sessA+"-1/000002.ts", "xy")
	mk(sessB+"-2/000000.ts", "x")
	mk(sessB+"-2/notes.txt", "foreign")
	mk("foreign.txt", "foreign")
	mk("Sendung ../000001.ts", "foreign")
	outside := filepath.Join(t.TempDir(), "keep.ts")
	if err := os.WriteFile(outside, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(r.dir, sessC+"-1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(r.dir, sessC+"-1", "000003.ts")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(r.dir, sessD+"-1")); err != nil {
		t.Fatal(err)
	}

	res, err := r.pool.Sweep(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Buffers < 1 || res.Bytes != 4 {
		t.Fatalf("sweep %+v", res)
	}
	want := []string{"Sendung ../000001.ts", sessB + "-2/notes.txt", sessC + "-1/000003.ts", sessD + "-1", "foreign.txt"}
	sort.Strings(want)
	got := files(t, r.dir)
	if !equalStrings(got, want) {
		t.Fatalf("left after the sweep: %v, want %v", got, want)
	}
	if exists(filepath.Join(r.dir, sessA+"-1")) {
		t.Fatal("own folder left")
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "keep" {
		t.Fatal("target of the symlink touched")
	}

	// In operation: a running buffer stays, an orphan goes after 60 s on the set clock.
	r.write(5 * time.Second)
	b := r.open(sessA, 5)
	r.advance(10*time.Second, b)
	mk(sessB+"-9/000001.ts", "orphan")
	now := t0.Add(2 * time.Hour)
	r.pool.sweepOrphans(now)
	if !exists(filepath.Join(r.dir, sessB+"-9")) {
		t.Fatal("orphan deleted before 60 s")
	}
	if s := r.pool.Stats(); s.OrphanBuffers < 1 || s.OrphanBytes < 6 || !s.LastCleanup.Equal(now) {
		t.Fatalf("stats %+v", s)
	}
	r.pool.sweepOrphans(now.Add(OrphanAfter))
	if exists(filepath.Join(r.dir, sessB+"-9")) {
		t.Fatal("orphan left after 60 s")
	}
	if !exists(filepath.Join(r.dir, b.dir)) || b.isEnded() {
		t.Fatal("the sweep touched a running buffer")
	}

	// The administration's cleanup deletes orphans at once.
	mk(sessB+"-10/000001.ts", "orphan")
	res, err = r.pool.Cleanup(context.Background())
	if err != nil || res.Buffers != 1 || res.Bytes != 6 {
		t.Fatalf("cleanup %+v %v", res, err)
	}
	r.space.set(func(s *fakeSpace) { s.missing = true })
	if _, err := r.pool.Sweep(context.Background()); !errors.Is(err, ErrStorageMissing) {
		t.Fatalf("sweep without own marker: %v", err)
	}
}

// TestTimeshiftSweepSameFolder: a running buffer stays while its folder is the location in use
// under another ID or another path, for the clock and for the cleanup (review of stage 4, item
// 14). A folder of that name is an orphan again once the buffer is gone: nothing is protected for
// good.
func TestTimeshiftSweepSameFolder(t *testing.T) {
	for name, alias := range map[string]func(t *testing.T, dir string) string{
		"another ID": func(_ *testing.T, dir string) string { return dir },
		"another path": func(t *testing.T, dir string) string {
			link := filepath.Join(t.TempDir(), "link")
			if err := os.Symlink(dir, link); err != nil {
				t.Fatal(err)
			}
			return link
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, nil)
			r.write(5 * time.Second)
			b := r.open(sessA, 1)
			r.advance(10*time.Second, b)
			before := files(t, r.dir)
			root, err := paths.NewRoot(alias(t, r.dir))
			if err != nil {
				t.Fatal(err)
			}
			r.space.set(func(s *fakeSpace) { s.place = Place{ID: 3, Root: root} })
			r.pool.sweepOrphans(t0)
			r.pool.sweepOrphans(t0.Add(2 * OrphanAfter))
			if _, err := r.pool.Cleanup(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got := files(t, r.dir); len(before) == 0 || !equalStrings(got, before) {
				t.Fatalf("files %v, before %v", got, before)
			}
			if s := r.pool.Stats(); s.OrphanBuffers != 0 {
				t.Fatalf("stats %+v", s)
			}

			b.Close()
			<-b.Deleted()
			left := filepath.Join(r.dir, b.dir)
			if err := os.MkdirAll(left, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(left, "000001.ts"), []byte("left"), 0o600); err != nil {
				t.Fatal(err)
			}
			if c, err := r.pool.Cleanup(context.Background()); err != nil || c.Buffers != 1 || exists(left) {
				t.Fatalf("a leftover of an ended buffer stays: %+v %v", c, err)
			}
		})
	}
}

// TestTimeshiftSweepWhileOpening: a sweep does not delete the folder of a buffer that is just
// being opened, and a refused buffer protects nothing.
func TestTimeshiftSweepWhileOpening(t *testing.T) {
	r := newRig(t, nil)
	owner := Owner{Session: sessA, Tune: 1}
	dir := filepath.Join(r.dir, owner.Dir())
	swept := 0
	r.space.set(func(s *fakeSpace) {
		s.onRoom = func() {
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Error(err)
			}
			if c, err := r.pool.Cleanup(context.Background()); err != nil || c.Buffers != 0 || !exists(dir) {
				t.Errorf("the folder of an opening buffer went: %+v %v", c, err)
			}
			swept++
			r.space.set(func(s *fakeSpace) { s.missing = true })
		}
	})
	if _, err := r.pool.Open(owner, r.h, r.now); !errors.Is(err, ErrStorageMissing) || swept != 1 {
		t.Fatalf("open: %v, swept %d", err, swept)
	}
	r.space.set(func(s *fakeSpace) { s.missing, s.onRoom = false, nil })
	if c, err := r.pool.Cleanup(context.Background()); err != nil || c.Buffers != 1 || exists(dir) {
		t.Fatalf("a refused buffer still protects its folder: %+v %v", c, err)
	}
}

// TestTimeshiftNotResponding: on a location that hangs, a lower cap drops one piece and not every
// piece down to the least, ends nothing, the cleanup says that it could not look, and the bytes that could not
// be deleted stay counted until the buffer ends.
func TestTimeshiftNotResponding(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	b := r.open(sessA, 1)
	r.advance(2*time.Minute, b)
	r.quiet(b)
	pieces, bytes := len(files(t, r.dir)), r.pool.Stats().Bytes
	list := func() int {
		b.mu.Lock()
		defer b.mu.Unlock()
		return len(b.pieces)
	}
	before := list()
	r.space.set(func(s *fakeSpace) { s.hang = true })
	r.settings(60, bytes-1) // one piece too many, the least window fits
	if got := list(); got != before-1 || b.isEnded() {
		t.Fatalf("%d pieces, want %d", got, before-1)
	}
	if got := r.pool.Stats().Bytes; got != bytes {
		t.Fatalf("%d bytes counted, want %d: nothing was deleted", got, bytes)
	}
	if c, err := r.pool.Cleanup(context.Background()); err != nil || !c.NotResponding || c.Buffers != 0 {
		t.Fatalf("cleanup %+v %v", c, err)
	}
	if got := len(files(t, r.dir)); got != pieces {
		t.Fatalf("%d files, want %d", got, pieces)
	}
	r.space.set(func(s *fakeSpace) { s.hang = false })
	b.Close()
	<-b.Deleted()
	if got := r.pool.Stats().Bytes; got != 0 || len(files(t, r.dir)) != 0 {
		t.Fatalf("%d bytes counted, files %v after the end", got, files(t, r.dir))
	}
}

// TestTimeshiftCapReached: the state is on while the cap keeps shortening, although the bytes lie
// below the cap after each time; it goes 2 minutes later, at once with a new cap, and the reserve
// does not set it.
func TestTimeshiftCapReached(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	b := r.open(sessA, 1)
	r.advance(time.Minute, b)
	if r.pool.Stats().CapReached {
		t.Fatal("reached without a cap")
	}
	// Room for three more pieces: more than the writer still has in its queue, less than a minute.
	limit := r.pool.Stats().Bytes * 3 / 2
	r.settings(60, limit)
	if r.pool.Stats().CapReached {
		t.Fatal("reached below the cap")
	}
	r.advance(time.Minute, b)
	waitFor(t, "the cap to be reached", func() bool { return r.pool.Stats().CapReached })
	r.settings(60, 100*limit)
	if r.pool.Stats().CapReached {
		t.Fatal("reached after the cap was raised")
	}
	r.space.set(func(s *fakeSpace) { s.fixed, s.reserve = 1, 1 })
	r.write(30 * time.Second)
	waitFor(t, "the writer to wait for room above the reserve", b.stalled)
	if r.pool.Stats().CapReached {
		t.Fatal("the reserve counts as the cap")
	}

	// Nothing writes any more: a refused buffer sets the state, and it goes after two minutes.
	b.Close()
	<-b.Deleted()
	r.space.set(func(s *fakeSpace) { s.fixed, s.reserve = 0, 0 })
	r.settings(60, 1)
	if r.pool.Stats().CapReached {
		t.Fatal("reached by an empty pool")
	}
	other := newRig(t, nil) // the own channel has ended
	if _, err := r.pool.Open(Owner{Session: sessB, Tune: 1}, other.h, r.now); !errors.Is(err, ErrStorageFull) {
		t.Fatalf("open over the cap: %v", err)
	}
	for _, step := range []struct {
		after time.Duration
		want  bool
	}{{0, true}, {capRecent - time.Second, true}, {time.Second, false}} {
		r.mu.Lock()
		r.clock = r.clock.Add(step.after)
		r.mu.Unlock()
		if got := r.pool.Stats().CapReached; got != step.want {
			t.Fatalf("reached %t at %s, want %t", got, r.clockNow().Format(time.TimeOnly), step.want)
		}
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestTimeshiftAlive: a buffer whose tune no longer runs is closed after 60 s (orphan in
// operation).
func TestTimeshiftAlive(t *testing.T) {
	alive := true
	r := newRig(t, func(o *Options) {
		o.Alive = func(Owner) bool { return alive }
	})
	r.write(5 * time.Second)
	b := r.open(sessA, 1)
	r.advance(5*time.Second, b)
	alive = false
	now := t0.Add(time.Hour)
	r.pool.tick(now)
	r.pool.tick(now.Add(59 * time.Second))
	if b.isEnded() {
		t.Fatal("closed before 60 s")
	}
	r.pool.tick(now.Add(60 * time.Second))
	waitFor(t, "deleted", func() bool { return !exists(filepath.Join(r.dir, b.dir)) })
}

// TestTimeshiftBacklog: a byte budget without room drops data up to the next keyframe; the next
// piece starts with a discontinuity, the ring is never held up, and nothing stays taken.
func TestTimeshiftBacklog(t *testing.T) {
	bud := &fakeBudget{}
	r := newRig(t, func(o *Options) { o.Budget = bud })
	r.write(5 * time.Second)
	b := r.open(sessA, 1)
	r.advance(12*time.Second, b)
	bud.mu.Lock()
	bud.refuse = true
	bud.mu.Unlock()
	r.write(3 * time.Second)
	waitFor(t, "refusal seen", func() bool { bud.mu.Lock(); defer bud.mu.Unlock(); return bud.refused > 0 })
	bud.mu.Lock()
	bud.refuse = false
	bud.mu.Unlock()
	r.advance(12*time.Second, b)
	disc := false
	for _, s := range b.Segments() {
		if s.Discontinuity {
			disc = true
			if s.Offset != int64(len(s.Tables)) {
				t.Fatal("the segment after the drop does not start a piece")
			}
		}
	}
	if !disc {
		t.Fatal("no discontinuity after the drop")
	}
	b.Close()
	<-b.Deleted()
	if n := bud.inUse(); n != 0 {
		t.Fatalf("%d bytes of the budget left taken", n)
	}
}

// TestTimeshiftCursor: a cursor reads from a segment's keyframe with the tables first, across
// the pieces in order, and gets ErrGone when its piece is dropped.
func TestTimeshiftCursor(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	b := r.open(sessA, 1)
	r.advance(40*time.Second, b)
	segs := b.Segments()
	e, ok := b.Entry(segs[0].Seq)
	if !ok {
		t.Fatal("no entry")
	}
	c, err := b.Open(e)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	buf := make([]byte, hub.BlockSize)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ch, err := c.Read(ctx, buf)
	if err != nil {
		t.Fatal(err)
	}
	if ch.Entry == nil || ch.Tables == 0 || !bytes.Equal(ch.Data[:ch.Tables], e.Tables) {
		t.Fatalf("first chunk: entry %v tables %d", ch.Entry, ch.Tables)
	}
	first, _ := b.Read(segs[0])
	if !bytes.Equal(ch.Data[:min(len(first), len(ch.Data))], first[:min(len(first), len(ch.Data))]) {
		t.Fatal("cursor bytes differ from the segment")
	}
	pieces := map[int]bool{}
	var total int
	for total < int(b.Bytes())/2 {
		ch, err := c.Read(ctx, buf)
		if err != nil {
			t.Fatal(err)
		}
		if ch.Entry != nil {
			pieces[ch.Entry.Piece] = true
		}
		if len(ch.Data)%mpegts.PacketSize != 0 {
			t.Fatal("partial packet")
		}
		total += len(ch.Data)
	}
	delete(pieces, e.Piece)
	if len(pieces) == 0 {
		t.Fatal("the cursor did not cross into another piece")
	}
	r.settings(15, 0)
	b.mu.Lock()
	b.dropLocked()
	b.mu.Unlock()
	c2, err := b.Open(e)
	if !errors.Is(err, ErrGone) {
		if c2 != nil {
			c2.Close()
		}
		t.Fatalf("open at a dropped piece: %v", err)
	}
}

// TestTimeshiftOwner: names come from identifiers only; a title, a path or a foreign name is
// refused before anything is created (AK-L-261 «Sendungstitel ../../x»).
func TestTimeshiftOwner(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	for _, o := range []Owner{{Session: "../../x", Tune: 1}, {Session: sessA, Tune: 0}, {Session: "Tagesschau", Tune: 1},
		{Session: sessA + "/..", Tune: 1}} {
		if _, err := r.pool.Open(o, r.h, r.now); !errors.Is(err, ErrOwner) {
			t.Fatalf("owner %+v: %v", o, err)
		}
	}
	if got := files(t, r.dir); len(got) != 0 {
		t.Fatalf("files: %v", got)
	}
	r.open(sessA, 1)
	if _, err := r.pool.Open(Owner{Session: sessA, Tune: 1}, r.h, r.now); !errors.Is(err, ErrOwner) {
		t.Fatalf("second buffer of one tune: %v", err)
	}
}

// TestTimeshiftLongGOPsKeepTheCounters: a GOP of 1 s at about 10 Mbit/s spans several read blocks
// of the ring; the feed follows every packet in between, so the tables before a segment that
// starts inside a piece fit the packets after them.
func TestTimeshiftLongGOPsKeepTheCounters(t *testing.T) {
	r := newRig(t, nil)
	r.g = mpegtstest.New(mpegtstest.Config{GOP: time.Second, KeyBytes: 150000, FrameBytes: 45000})
	r.write(3 * time.Second)
	b := r.open(sessA, 1)
	r.advance(8*time.Second, b)
	segs := b.Segments()
	if len(segs) < 2 {
		t.Fatalf("%d segments", len(segs))
	}
	inside := 0
	for _, s := range segs {
		if s.Length <= hub.BlockSize {
			t.Fatalf("segment %d holds %d bytes, want more than one read block", s.Seq, s.Length)
		}
		if s.Offset > int64(len(s.Tables)) {
			inside++ // starts inside its piece: its tables come from the feed's analyzer
		}
		data, err := b.Read(s)
		if err != nil {
			t.Fatal(err)
		}
		an := mpegts.NewAnalyzer(0)
		for j := 0; j+mpegts.PacketSize <= len(data); j += mpegts.PacketSize {
			if _, err := an.Feed(data[j : j+mpegts.PacketSize]); err != nil {
				t.Fatal(err)
			}
		}
		if n := an.CCErrors(); len(n) != 0 {
			t.Errorf("segment %d: continuity errors %v (the inserted tables must fit)", s.Seq, n)
		}
	}
	if inside == 0 {
		t.Fatal("no segment starts inside a piece")
	}
}

// wholePackets fails unless every chunk holds whole packets, each starting with the sync byte.
func wholePackets(t *testing.T, what string, ch Chunk) {
	t.Helper()
	d := ch.Data[ch.Tables:]
	if len(d)%mpegts.PacketSize != 0 {
		t.Fatalf("%s: %d bytes, not whole packets", what, len(d))
	}
	for i := 0; i < len(d); i += mpegts.PacketSize {
		if d[i] != mpegts.SyncByte {
			t.Fatalf("%s: packet at %d starts with %#x", what, i, d[i])
		}
	}
}

// TestTimeshiftCursorAtTheLiveEdgeGivesWholePackets: a cursor that caught up with the writer reads
// each new block as it is flushed; every block ends at a packet boundary and every chunk holds
// whole packets, also with GOPs of about 10 Mbit/s that fill several blocks.
func TestTimeshiftCursorAtTheLiveEdgeGivesWholePackets(t *testing.T) {
	r := newRig(t, nil)
	r.g = mpegtstest.New(mpegtstest.Config{GOP: time.Second, KeyBytes: 150000, FrameBytes: 45000})
	r.write(3 * time.Second)
	b := r.open(sessA, 1)
	r.advance(4*time.Second, b)
	segs := b.Segments()
	e, ok := b.Entry(segs[0].Seq)
	if !ok {
		t.Fatal("no entry")
	}
	c, err := b.Open(e)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	buf := make([]byte, hub.BlockSize+hub.MinRead)
	chunks := 0
	for k := range 40 {
		r.write(100 * time.Millisecond)
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
			ch, err := c.Read(ctx, buf)
			cancel()
			if errors.Is(err, context.DeadlineExceeded) {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			chunks++
			wholePackets(t, fmt.Sprintf("step %d, chunk %d", k, chunks), ch)
		}
		b.mu.Lock()
		for _, p := range b.pieces {
			if p.flushed%mpegts.PacketSize != 0 {
				b.mu.Unlock()
				t.Fatalf("step %d: piece %d readable up to %d, inside a packet", k, p.n, p.flushed)
			}
		}
		b.mu.Unlock()
	}
	if chunks < 10 {
		t.Fatalf("%d chunks: the cursor did not follow the writer", chunks)
	}
}

// TestTimeshiftCursorWaitsForTheRestOfAPacket: when the readable end of the piece being written
// lies inside a packet, the cursor hands out the packets before it and waits for the rest.
func TestTimeshiftCursorWaitsForTheRestOfAPacket(t *testing.T) {
	r := newRig(t, nil)
	r.g = mpegtstest.New(mpegtstest.Config{GOP: time.Second, KeyBytes: 150000, FrameBytes: 45000})
	r.write(3 * time.Second)
	b := r.open(sessA, 1)
	r.advance(8*time.Second, b)
	segs := b.Segments()
	e, ok := b.Entry(segs[0].Seq)
	if !ok {
		t.Fatal("no entry")
	}
	c, err := b.Open(e)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	const short = 100 // the readable end moves this many bytes back into the last packet
	b.mu.Lock()
	p := b.pieces[len(b.pieces)-1]
	if p.closed || p.flushed < 2*mpegts.PacketSize {
		b.mu.Unlock()
		t.Fatalf("last piece: closed %v, %d bytes readable", p.closed, p.flushed)
	}
	p.flushed -= short
	b.mu.Unlock()
	buf := make([]byte, hub.BlockSize+hub.MinRead)
	read := func(what string) int {
		n := 0
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
			ch, err := c.Read(ctx, buf)
			cancel()
			if errors.Is(err, context.DeadlineExceeded) {
				return n
			}
			if err != nil {
				t.Fatal(err)
			}
			wholePackets(t, what, ch)
			n += len(ch.Data)
		}
	}
	if read("before the rest") == 0 {
		t.Fatal("the cursor read nothing")
	}
	b.mu.Lock()
	p.flushed += short
	b.signalLocked()
	b.mu.Unlock()
	if n := read("with the rest"); n < mpegts.PacketSize {
		t.Fatalf("%d bytes after the rest came", n)
	}
}
