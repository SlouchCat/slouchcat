//go:build livetest

package live

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/dvr/dvrtest"
	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The playback of recordings in live sessions (stage 5, P7): the sessions of the simulator rig
// (newSessEnv) with real recordings, written by the recorder of package dvr from a hub the stream
// generator feeds, on a location «Aufnahmen» in a temporary folder, and the access rule of the
// recording service. Names and titles are invented.

var rcpT0 = time.Date(2026, 12, 1, 20, 0, 0, 0, time.UTC)

// rcpRig is a session rig with a recorder, its location and the recording service.
type rcpRig struct {
	*sessEnv
	space  *dvrtest.Space
	rec    *dvr.Recorder
	svc    *dvr.Service
	dir    string
	ids    int
	owner  model.Profile
	login  model.Session
	other  model.Session // a sibling profile without age limit
	parent model.Session // the primary profile of the account
}

func newRcpRig(t *testing.T, o sessOpt) *rcpRig {
	t.Helper()
	se := newSessEnv(t, o)
	r := &rcpRig{sessEnv: se, space: &dvrtest.Space{}, dir: t.TempDir()}
	r.space.Add(1, r.dir)
	se.exec(`UPDATE accounts SET can_live_record = 1 WHERE id = ?`, se.acct)
	se.exec(`INSERT INTO live_storage (id, role, status, path, marker_id, fs_type, reserve_bytes, health, health_since, checked_at,
		created_at) VALUES (1, 'recordings', 'active', '/recordings', '01KB00000000000000000MARK1', 'ext4', 0, 'ready', 0, 0, 0)`)
	r.rec = dvr.NewRecorder(dvr.Options{DB: se.db, Space: r.space, Budget: &dvrtest.Budget{}, Logger: slog.New(slog.DiscardHandler),
		SyncEvery: 100 * time.Millisecond})
	t.Cleanup(func() { r.rec.Shutdown(context.Background()) })
	r.svc = dvr.NewService(dvr.ServiceOptions{DB: se.db, Recorder: r.rec, Space: r.space, Logger: slog.New(slog.DiscardHandler)})
	se.sess.recs = NewRecordingSource(r.svc, r.rec)
	r.owner = r.profileWith("Kind", 12)
	r.login = r.signIn(r.owner, false)
	r.other = r.signIn(r.profileWith("Geschwister", 18), false)
	r.parent = r.signIn(r.profileWith("Haupt", 18), true)
	return r
}

// profileWith adds a profile with «Live-TV» and «Aufnahmen» and the age rating maxRating.
func (r *rcpRig) profileWith(name string, maxRating int) model.Profile {
	p := r.profile(name, model.PlaybackLimits{})
	r.exec(`UPDATE profiles SET can_live_record = 1, max_rating = ? WHERE id = ?`, maxRating, p.ID)
	p.MaxRating, p.CanLiveRecord = maxRating, true
	return p
}

// signIn signs p in with the switches of the account; primary marks the primary profile.
func (r *rcpRig) signIn(p model.Profile, primary bool) model.Session {
	if primary {
		r.exec(`UPDATE profiles SET is_default = 1 WHERE id = ?`, p.ID)
		p.IsPrimary = true
	}
	s := r.sessEnv.login(p)
	s.Account.CanLiveRecord, s.Account.HasAgeLimitedProfile = true, true
	s.Profile = p
	return s
}

// rcpRecording is a recording in the making: its hub, its generator and its writer.
type rcpRecording struct {
	r   *rcpRig
	id  string
	h   *hub.Hub
	g   *mpegtstest.Generator
	st  *dvrtest.Stream
	w   *dvr.Writer
	now time.Time
	ts  []byte // what the hub got
}

// record starts a recording of the profile p with the core start core (pre-roll before it is
// recorded too) on a stream of cfg.
func (r *rcpRig) record(p model.Profile, cfg mpegtstest.Config, core time.Time) *rcpRecording {
	r.t.Helper()
	r.ids++
	id := "01KB00000000000000000REC" + strconv.Itoa(10+r.ids)
	limited := 0
	if p.MaxRating < 18 {
		limited = 1
	}
	r.exec(`INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited, channel_name, core_start, core_end,
		pre_minutes, post_minutes, title, state, created_at, updated_at, started_at) VALUES (?, 'manual', ?, ?, ?, 'Fiktiv Eins', ?, ?, 2, 0,
		'Testsendung Alpha', 'waiting', 1, 1, 1)`, id, p.ID, p.AccountID, limited, core.UnixMilli(), core.Add(time.Hour).UnixMilli())
	if cfg.FPS == 0 {
		cfg.FPS = 10
	}
	if cfg.GOP == 0 {
		cfg.GOP = time.Second
	}
	if cfg.KeyBytes == 0 {
		cfg.KeyBytes, cfg.FrameBytes, cfg.AudioBytes = 3000, 500, 100
	}
	h, err := hub.New(hub.Config{Bytes: 16 << 20, Length: hub.MaxLength})
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { h.Close(nil) })
	rc := &rcpRecording{r: r, id: id, h: h, g: mpegtstest.New(cfg), now: rcpT0}
	rc.st = dvrtest.NewStream(h, dvr.StreamParams{})
	st := &rcpStream{Stream: rc.st, reading: make(chan struct{})}
	rc.w, err = r.rec.Start(context.Background(), dvr.Job{RecordingID: id, Stream: st, PlaceID: 1})
	if err != nil {
		r.t.Fatal(err)
	}
	select { // the writer reads the ring before the first frame: it records from the start
	case <-st.reading:
	case <-time.After(10 * time.Second):
		r.t.Fatal("the writer did not open its reader")
	}
	return rc
}

// rcpStream reports when the writer opened its reader at the ring.
type rcpStream struct {
	*dvrtest.Stream
	reading chan struct{}
	once    sync.Once
}

func (s *rcpStream) Reader(ctx context.Context) (*hub.Reader, error) {
	rd, err := s.Stream.Reader(ctx)
	if err == nil {
		s.once.Do(func() { close(s.reading) })
	}
	return rd, err
}

// write writes d of stream with arrival times from rc.now on.
func (rc *rcpRecording) write(d time.Duration) {
	rc.r.t.Helper()
	fps := rc.g.Config().FPS
	for range int(d * time.Duration(fps) / time.Second) {
		pkts := rc.g.Frame()
		if err := rc.h.Write(pkts, rc.now); err != nil {
			rc.r.t.Fatal(err)
		}
		rc.ts = append(rc.ts, pkts...)
		rc.now = rc.now.Add(time.Second / time.Duration(fps))
	}
}

// segments waits until the playlist of the recording lists at least n segments.
func (rc *rcpRecording) segments(n int) dvr.Listing {
	rc.r.t.Helper()
	var l dvr.Listing
	rcpWait(rc.r.t, "the recording to list "+strconv.Itoa(n)+" segments", func() bool {
		p, err := rc.r.rec.Parts(context.Background(), rc.id)
		if err != nil {
			return false
		}
		l, err = p.List(context.Background())
		return err == nil && len(l.Segments) >= n
	})
	return l
}

// finish stops the writer and ends the recording as the planner does.
func (rc *rcpRecording) finish() {
	rc.r.t.Helper()
	if _, err := rc.w.Stop(context.Background(), rc.now); err != nil {
		rc.r.t.Fatal(err)
	}
	rc.r.exec(`UPDATE live_recordings SET state = 'completed', ended_at = ? WHERE id = ?`, rc.now.UnixMilli(), rc.id)
}

// recorded writes a complete recording of d (and the segments n it must list) for p.
func (r *rcpRig) recorded(p model.Profile, cfg mpegtstest.Config, core time.Time, d time.Duration, n int) *rcpRecording {
	r.t.Helper()
	rc := r.record(p, cfg, core)
	rc.write(d)
	rc.segments(n)
	rc.finish()
	return rc
}

// partFile reads part seq of the recording.
func (rc *rcpRecording) partFile(seq int) []byte {
	rc.r.t.Helper()
	b, err := os.ReadFile(filepath.Join(rc.r.dir, dvr.PartPath(rc.id, seq)))
	if err != nil {
		rc.r.t.Fatal(err)
	}
	return b
}

// play opens a session on the recording for login.
func (r *rcpRig) play(login model.Session, id string, caps *model.PlaybackCapabilities, out model.LiveOutput) (*viewer, error) {
	ls, err := r.sess.CreateSession(context.Background(), login, model.LiveSessionRequest{RecordingID: id, Capabilities: caps, Output: out})
	if err != nil {
		return nil, err
	}
	return &viewer{se: r.sessEnv, login: login, ls: ls}, nil
}

func (r *rcpRig) mustPlay(login model.Session, id string) *viewer {
	r.t.Helper()
	v, err := r.play(login, id, nil, model.LiveOutput{})
	if err != nil {
		r.t.Fatalf("play %s: %v", id, err)
	}
	return v
}

// rcpList is a media playlist of a recording session.
type rcpList struct {
	raw   string
	segs  []listed
	start float64 // EXT-X-START, -1 without
	pdt   []time.Time
	dur   []time.Duration
}

var rcpStartRe = regexp.MustCompile(`#EXT-X-START:TIME-OFFSET=([0-9.]+)`)

func (v *viewer) rcpMedia() (rcpList, error) {
	segs, raw, err := v.media()
	if err != nil {
		return rcpList{}, err
	}
	l := rcpList{raw: raw, segs: segs, start: -1}
	if m := rcpStartRe.FindStringSubmatch(raw); m != nil {
		l.start, _ = strconv.ParseFloat(m[1], 64)
	}
	for _, line := range strings.Split(raw, "\n") {
		if at, ok := strings.CutPrefix(line, "#EXT-X-PROGRAM-DATE-TIME:"); ok {
			ts, _ := time.Parse("2006-01-02T15:04:05.000Z07:00", at)
			l.pdt = append(l.pdt, ts)
		}
		if d, ok := strings.CutPrefix(line, "#EXTINF:"); ok {
			f, _ := strconv.ParseFloat(strings.TrimSuffix(d, ","), 64)
			l.dur = append(l.dur, time.Duration(f*float64(time.Second)))
		}
	}
	return l, nil
}

func (v *viewer) beatAt(playing bool, pos time.Duration) (model.LiveHeartbeat, error) {
	return v.se.sess.Heartbeat(context.Background(), v.login, v.ls.ID, model.LiveHeartbeatRequest{Playing: playing, Position: &pos})
}

func rcpWait(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("waiting for %s: timed out", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// rcpProgress reads the progress of a recording.
func (r *rcpRig) rcpProgress(id string) (pos sql.NullInt64, watched int64) {
	r.t.Helper()
	if err := r.db.Read.QueryRowContext(context.Background(), `SELECT position_ms, watched FROM live_recordings WHERE id = ?`, id).
		Scan(&pos, &watched); err != nil {
		r.t.Fatal(err)
	}
	return pos, watched
}

// rcpPIDs are the PIDs of the packets of a TS.
func rcpPIDs(ts []byte) map[uint16]bool {
	out := map[uint16]bool{}
	for i := 0; i+mpegts.PacketSize <= len(ts); i += mpegts.PacketSize {
		out[mpegts.PID(ts[i:])] = true
	}
	return out
}

// rcpWithout drops the PAT and PMT packets before the first packet of another PID.
func rcpWithout(ts []byte, pmt uint16) []byte {
	i := 0
	for ; i+mpegts.PacketSize <= len(ts); i += mpegts.PacketSize {
		if p := mpegts.PID(ts[i:]); p != mpegts.PATPID && p != pmt {
			break
		}
	}
	return ts[i:]
}

func rcpGone(err error) bool { return errors.Is(err, model.ErrLiveSessionGone) }

var _ = bytes.Equal
