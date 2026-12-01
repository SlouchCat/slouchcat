package dvr_test

import (
	"database/sql"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/dvr/dvrtest"
	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
	"github.com/slouchcat/slouchcat/server/internal/store/storetest"
)

// The test rig of the writers: a database with one profile and the location «Aufnahmen» as row 1,
// a hub fed by the stream generator with arrival times of a set clock (Europe/Zurich, no wall
// clock in the assertions), the fakes of package dvrtest and the recorder. Tests wait for
// conditions, never for fixed times.

var dvwZurich = func() *time.Location {
	l, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		panic(err)
	}
	return l
}()

var dvwT0 = time.Date(2026, 12, 1, 20, 0, 0, 0, dvwZurich).UTC()

// Recording identifiers of the tests (ULIDs, invented).
const (
	dvwRecA = "01KB0000000000000000000AAA"
	dvwRecB = "01KB0000000000000000000BBB"
)

type dvwRig struct {
	t      *testing.T
	db     *store.DB
	h      *hub.Hub
	g      *mpegtstest.Generator
	now    time.Time // arrival of the next frame
	clock  *dvrtest.Clock
	space  *dvrtest.Space
	budget *dvrtest.Budget
	st     *dvrtest.Stream
	rec    *dvr.Recorder
	dir    string
	mu     sync.Mutex
	stream []byte // everything written to the hub, in order
}

func newDvwRig(t *testing.T, cfg mpegtstest.Config, mod func(*dvr.Options)) *dvwRig {
	t.Helper()
	db, err := storetest.Open(t.Context(), store.Options{ConfigDir: t.TempDir(), Version: "test",
		Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	r := &dvwRig{t: t, db: db, now: dvwT0, clock: dvrtest.NewClock(dvwT0), space: &dvrtest.Space{},
		budget: &dvrtest.Budget{}, dir: t.TempDir()}
	if cfg.FPS == 0 {
		cfg.FPS = 10
	}
	if cfg.KeyBytes == 0 {
		cfg.KeyBytes, cfg.FrameBytes, cfg.AudioBytes = 3000, 500, 100
	}
	r.g = mpegtstest.New(cfg)
	r.h = r.newHub()
	r.space.Add(1, r.dir)
	r.exec(`INSERT INTO accounts (id, email, password_hash, role, created_at, updated_at) VALUES (1, 'r@example.invalid', 'x', 'user', 1, 1)`)
	r.exec(`INSERT INTO profiles (id, account_id, name, max_rating, is_default, created_at, updated_at) VALUES (1, 1, 'Eins', 18, 1, 1, 1)`)
	r.exec(`INSERT INTO live_storage (id, role, status, path, marker_id, fs_type, reserve_bytes, health, health_since, checked_at,
		created_at) VALUES (1, 'recordings', 'active', '/recordings', '01KB00000000000000000MARK1', 'ext4', 0, 'ready', 0, 0, 0)`)
	r.st = dvrtest.NewStream(r.h, dvr.StreamParams{StreamID: 0})
	o := dvr.Options{DB: db, Space: r.space, Budget: r.budget, Clock: r.clock, Logger: slog.New(slog.DiscardHandler)}
	if mod != nil {
		mod(&o)
	}
	r.rec = dvr.NewRecorder(o)
	t.Cleanup(func() { r.rec.Shutdown(t.Context()) })
	return r
}

func (r *dvwRig) newHub() *hub.Hub {
	r.t.Helper()
	h, err := hub.New(hub.Config{Bytes: 16 << 20, Length: hub.MaxLength})
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { h.Close(nil) })
	return h
}

func (r *dvwRig) exec(q string, args ...any) {
	r.t.Helper()
	if _, err := r.db.Write.ExecContext(r.t.Context(), q, args...); err != nil {
		r.t.Fatalf("%s: %v", q, err)
	}
}

// recording adds a manual recording of an hour from now in the state waiting.
func (r *dvwRig) recording(id string) {
	r.t.Helper()
	start := r.now.UnixMilli()
	r.exec(`INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited, channel_name, core_start, core_end,
		pre_minutes, post_minutes, title, state, created_at, updated_at) VALUES (?, 'manual', 1, 1, 0, 'Fiktiv Eins', ?, ?, 0, 0,
		'Testsendung Alpha', 'waiting', ?, ?)`, id, start, start+3_600_000, start, start)
}

// start starts the writer of a new recording on the rig's stream.
func (r *dvwRig) start(id string, mod func(*dvr.Job)) *dvr.Writer {
	r.t.Helper()
	r.recording(id)
	j := dvr.Job{RecordingID: id, Stream: r.st}
	if mod != nil {
		mod(&j)
	}
	w, err := r.rec.Start(r.t.Context(), j)
	if err != nil {
		r.t.Fatal(err)
	}
	return w
}

// write writes d of stream into the hub; the clock follows the arrivals.
func (r *dvwRig) write(d time.Duration) {
	r.t.Helper()
	fps := r.g.Config().FPS
	for range int(d * time.Duration(fps) / time.Second) {
		r.frame(r.g.Frame())
	}
}

// frame writes the packets of one frame period at the arrival r.now and moves the clocks on.
func (r *dvwRig) frame(pkts []byte) {
	r.t.Helper()
	if err := r.h.Write(pkts, r.now); err != nil {
		r.t.Fatal(err)
	}
	r.mu.Lock()
	r.stream = append(r.stream, pkts...)
	r.mu.Unlock()
	step := time.Second / time.Duration(r.g.Config().FPS)
	r.now = r.now.Add(step)
	r.clock.Advance(step)
}

// pass moves the clocks without stream (an outage).
func (r *dvwRig) pass(d time.Duration) {
	r.now = r.now.Add(d)
	r.clock.Advance(d)
}

// settle waits until the feed of w read everything in the hub and the writer handled it.
func (r *dvwRig) settle(w *dvr.Writer) {
	r.t.Helper()
	buf := make([]byte, hub.BlockSize)
	dvwWait(r.t, "the writer to settle", func() bool {
		_, err := r.h.ReadAt(w.Fed(), buf) // the feed is at the end of what readers may read
		return (errors.Is(err, hub.ErrNotReady) || errors.Is(err, hub.ErrClosed)) && w.Idle()
	})
}

func (r *dvwRig) parts(id string) []liveq.LiveRecordingPart {
	r.t.Helper()
	rows, err := liveq.New(r.db.Read).DvwParts(r.t.Context(), id)
	if err != nil {
		r.t.Fatal(err)
	}
	return rows
}

type dvwGap struct {
	seq     int64
	from    time.Time
	to      time.Time // zero: running
	reason  string
	after   int64
	running bool
}

func (r *dvwRig) gaps(id string) []dvwGap {
	r.t.Helper()
	rows, err := r.db.Read.QueryContext(r.t.Context(), `SELECT seq, started_at, ended_at, reason, after_part
		FROM live_recording_gaps WHERE recording_id = ? ORDER BY seq`, id)
	if err != nil {
		r.t.Fatal(err)
	}
	defer rows.Close()
	var out []dvwGap
	for rows.Next() {
		var (
			g        dvwGap
			from     int64
			to, aftr sql.NullInt64
		)
		if err := rows.Scan(&g.seq, &from, &to, &g.reason, &aftr); err != nil {
			r.t.Fatal(err)
		}
		g.from, g.after = time.UnixMilli(from).UTC(), aftr.Int64
		if to.Valid {
			g.to = time.UnixMilli(to.Int64).UTC()
		} else {
			g.running = true
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		r.t.Fatal(err)
	}
	return out
}

func (r *dvwRig) state(id string) string {
	r.t.Helper()
	var s string
	if err := r.db.Read.QueryRowContext(r.t.Context(), `SELECT state FROM live_recordings WHERE id = ?`, id).Scan(&s); err != nil {
		r.t.Fatal(err)
	}
	return s
}

func (r *dvwRig) recordingBytes(id string) int64 {
	r.t.Helper()
	var n int64
	if err := r.db.Read.QueryRowContext(r.t.Context(), `SELECT bytes FROM live_recordings WHERE id = ?`, id).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

func (r *dvwRig) stop(w *dvr.Writer) dvr.Result {
	r.t.Helper()
	res, err := w.Stop(r.t.Context(), r.now)
	if err != nil {
		r.t.Fatal(err)
	}
	return res
}

// list is the playlist of a recording.
func (r *dvwRig) list(id string) dvr.Listing {
	r.t.Helper()
	pr, err := r.rec.Parts(r.t.Context(), id)
	if err != nil {
		r.t.Fatal(err)
	}
	l, err := pr.List(r.t.Context())
	if err != nil {
		r.t.Fatal(err)
	}
	return l
}

// index reads the index of part seq of a recording.
func (r *dvwRig) index(id string, seq int) []dvr.Entry {
	r.t.Helper()
	f, err := os.Open(filepath.Join(r.dir, filepath.FromSlash(dvr.IndexPath(id, seq))))
	if err != nil {
		r.t.Fatal(err)
	}
	defer f.Close()
	entries, _, complete, err := dvr.ReadIndex(f)
	if err != nil || !complete {
		r.t.Fatalf("index %s/%d: complete %v, %v", id, seq, complete, err)
	}
	return entries
}

func (r *dvwRig) partFile(id string, seq int) []byte {
	r.t.Helper()
	b, err := os.ReadFile(filepath.Join(r.dir, filepath.FromSlash(dvr.PartPath(id, seq))))
	if err != nil {
		r.t.Fatal(err)
	}
	return b
}

// dvwFiles lists the files below dir (relative, sorted).
func dvwFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

// dvwWait polls cond until it holds; it fails the test after 10 s.
func dvwWait(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting: %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}
