//go:build livetest

package api

import (
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
)

// The personal timeshift from end to end against the source simulator (concept 28 stage 4, P9;
// Marco's list of 18 4.7 (1) to (5) at the HTTP of the contract): the server as main wires it, with
// the location «Timeshift» below the cache of the test (test free space, O-7) and pieces of 2 s
// instead of 60 s (Z-1). Runs with `go test -tags livetest ./internal/api -run TimeshiftSim`.

// simTimeshift is newSimLive with the services of stage 4.
func newSimTimeshift(t *testing.T) *simLive {
	t.Helper()
	s := newSimLiveWith(t, func(o *liveOptions) {
		o.timeshift = &timeshift.Options{PieceDuration: 2 * time.Second, Tick: 50 * time.Millisecond, OrphanTick: time.Hour}
	})
	grantTimeshift(t, s.pf)
	o := s.pf.opts
	o.Live, o.LiveAdmin = s.ls.api()
	s.ls.wireManage(&o)
	s.ls.wireTimeshift(&o)
	s.h = NewHandler(o)
	return s
}

// newSimLiveWith is newSimLive with changed options of the live services.
func newSimLiveWith(t *testing.T, change func(*liveOptions)) *simLive {
	t.Helper()
	base := newSimLive(t)
	simHost := netip.MustParseAddrPort(base.sim.Addr()).Addr().String()
	o := liveOptions{local: func(host string) bool { return host != simHost && catalog.LocalHost(host) }}
	change(&o)
	ls := newLiveServices(t, base.pf.f, base.pf.ring, base.pf.queue, base.pf.pb, base.pf.admin, base.pf.a, o)
	return &simLive{pf: base.pf, sim: base.sim, ls: ls, ch1: base.ch1, ch2: base.ch2}
}

// tsBeat is one heartbeat of a session, paced at the limit of one call every 2 s.
func (s *simLive) tsBeat(t *testing.T, id, token, body string) gen.LiveHeartbeat {
	t.Helper()
	time.Sleep(2100 * time.Millisecond)
	rec := send(t, s.h, http.MethodPost, BasePath+"/live/sessions/"+id+"/heartbeat", token, body, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("heartbeat of %s: %d %s", id, rec.Code, rec.Body.String())
	}
	var hb gen.LiveHeartbeat
	decode(t, rec, &hb)
	return hb
}

// tsStart starts a session of token on channel ch, waits until it is live and its heartbeat names
// the rewind limit of its buffer, and returns it with the limit.
func (s *simLive) tsStart(t *testing.T, token string, ch int64) (gen.LiveSession, time.Time) {
	t.Helper()
	rec := send(t, s.h, http.MethodPost, BasePath+"/live/sessions", token, fmt.Sprintf(`{"channelId":%d,"capabilities":`+
		`{"video":["h264"],"audio":["aac"],"hls":"mse"}}`, ch), nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("createLiveSession as %s: %d %s", token, rec.Code, rec.Body.String())
	}
	var ls gen.LiveSession
	decode(t, rec, &ls)
	if ls.Timeshift == nil || ls.Actions == nil || !deref(ls.Actions.Pause) {
		t.Fatalf("session with the right Timeshift: timeshift %+v, actions %+v", ls.Timeshift, ls.Actions)
	}
	s.waitLive(t, ls, token)
	return ls, s.tsWindow(t, ls.Id, token)
}

// tsWindow beats until the heartbeat names windowStart (at most 20 s).
func (s *simLive) tsWindow(t *testing.T, id, token string) time.Time {
	t.Helper()
	for range 10 {
		if hb := s.tsBeat(t, id, token, `{"playing":true}`); hb.WindowStart != nil {
			return time.UnixMilli(*hb.WindowStart)
		}
	}
	t.Fatalf("no windowStart for %s within 20 s", id)
	return time.Time{}
}

// tsMedia loads the media playlist of a session: the body and its segment URIs.
func (s *simLive) tsMedia(t *testing.T, ls gen.LiveSession) (string, []string) {
	t.Helper()
	u, _ := url.Parse(ls.PlaylistUrl)
	base := BasePath + "/live/play/" + ls.Id + "/" + strconv.Itoa(ls.Tune) + "/"
	rec := sendPlain(t, s.h, base+"media.m3u8?lt="+url.QueryEscape(u.Query().Get("lt")), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("media playlist of %s: %d %s", ls.Id, rec.Code, rec.Body.String())
	}
	return rec.Body.String(), segments(rec.Body.String())
}

// tsFolder is the folder of the buffer of a tune at the location in use. The location is the row
// of the database, which the first services of the fixture set up below their cache.
func (s *simLive) tsFolder(t *testing.T, id string, tune int) string {
	t.Helper()
	var st gen.LiveStorage
	decode(t, send(t, s.h, http.MethodGet, BasePath+"/admin/live/storage", "p18", "", nil), &st)
	return filepath.Join(st.Locations[0].Path, timeshift.Owner{Session: id, Tune: tune}.Dir())
}

// tsWait waits up to within for cond.
func tsWait(t *testing.T, within time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("%s not within %v", what, within)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// The buffer segments of a playlist: their URIs carry the generation 2^30 + k (P6).
func bufferSegments(segs []string) []string {
	return slices.DeleteFunc(slices.Clone(segs), func(s string) bool { return !strings.HasPrefix(s, "seg/1073741") })
}

// Marco's list (18 4.7) from end to end: (1) pause, back, live; (2) never before the own switch-on;
// (3) a switch deletes the old buffer and the location counts less; (4) a second viewer of another
// account has a buffer of its own, which the first cannot reach; (5) the location full to the
// reserve (test free space): the new tune plays without a buffer («storage_full»), the running
// buffer ends, live goes on and the server stays (AK-L-307, CI part). The seek of the own session
// with its buffer is the allowed cell of SM-37 (TestLiveTimeshiftSeekMatrix has the others).
func TestLiveTimeshiftSim(t *testing.T) {
	s := newSimTimeshift(t)
	h := s.h

	// (1) The session of P18 on channel 1 with its buffer: a folder of its own (0700), pieces 0600.
	a, startA := s.tsStart(t, "p18", s.ch1)
	dirA := s.tsFolder(t, a.Id, 1)
	tsWait(t, 5*time.Second, "a piece of A", func() bool { return countFiles(dirA) >= 1 })
	if fi, err := os.Stat(dirA); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("folder of A: %v %v, want 0700", fi, err)
	}
	pieces, _ := os.ReadDir(dirA)
	for _, p := range pieces {
		if fi, err := p.Info(); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("piece %s: %v %v, want 0600", p.Name(), fi, err)
		}
	}

	// Pause: the writer runs on, the session stays (no 60-s rule with a buffer).
	if hb := s.tsBeat(t, a.Id, "p18", `{"playing":false}`); hb.State != gen.LiveSessionStatePaused || hb.WindowStart == nil {
		t.Fatalf("paused: %+v", hb)
	}
	n := countFiles(dirA)
	for range 3 {
		if hb := s.tsBeat(t, a.Id, "p18", `{"playing":false}`); hb.State != gen.LiveSessionStatePaused {
			t.Fatalf("still paused: %+v", hb)
		}
	}
	if countFiles(dirA) <= n {
		t.Errorf("the buffer did not grow in the pause: %d pieces, before %d", countFiles(dirA), n)
	}

	// Back to the rewind limit: the playlist lists the segments of the buffer, one plays.
	seek := func(token string, ls gen.LiveSession, at time.Time) (int, gen.LiveSession) {
		rec := send(t, h, http.MethodPost, BasePath+"/live/sessions/"+ls.Id+"/seek", token,
			fmt.Sprintf(`{"positionDateTime":%d}`, at.UnixMilli()), nil)
		var out gen.LiveSession
		if rec.Code == http.StatusOK {
			decode(t, rec, &out)
		}
		return rec.Code, out
	}
	code, back := seek("p18", a, startA)
	if code != http.StatusOK || back.Id != a.Id || back.Tune != 1 || back.Timeshift == nil || !back.Timeshift.Enabled {
		t.Fatalf("seek to the rewind limit: %d %+v", code, back)
	}
	body, segs := s.tsMedia(t, a)
	buf := bufferSegments(segs)
	if len(buf) < 2 || !strings.Contains(body, "#EXT-X-START:") || strings.Contains(body, "#EXT-X-PLAYLIST-TYPE") {
		t.Fatalf("playlist of the buffer:\n%s", body)
	}
	base := BasePath + "/live/play/" + a.Id + "/1/"
	seg := sendPlain(t, h, base+buf[0], nil)
	if seg.Code != http.StatusOK || seg.Body.Len() < 188 || seg.Body.Bytes()[0] != 0x47 || seg.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("segment of the buffer: %d %v %d", seg.Code, seg.Header(), seg.Body.Len())
	}
	if hb := s.tsBeat(t, a.Id, "p18", `{"playing":true}`); hb.State != gen.LiveSessionStateShifted {
		t.Errorf("behind the live edge: state %s, want shifted", hb.State)
	}

	// (2) Never before the own switch-on (E-28-35 (a)): a time before the limit plays from it.
	code, early := seek("p18", a, startA.Add(-10*time.Minute))
	if code != http.StatusOK || deref(early.StartPosition) != 0 || early.Timeshift == nil || early.Timeshift.WindowStart == nil ||
		time.UnixMilli(*early.Timeshift.WindowStart).Before(startA) {
		t.Errorf("seek before the switch-on: %d %+v", code, early)
	}
	if body, _ := s.tsMedia(t, a); strings.Contains(body, "#EXT-X-PROGRAM-DATE-TIME:"+startA.Add(-time.Minute).UTC().Format("2006-01-02T15:04")) {
		t.Errorf("the playlist lists a time before the switch-on:\n%s", body)
	}

	// Back to live: the newest segment, the state live.
	if code, _ := seek("p18", a, time.Now().Add(time.Minute)); code != http.StatusOK {
		t.Fatalf("seek to live: %d", code)
	}
	_, segs = s.tsMedia(t, a)
	if rec := sendPlain(t, h, base+segs[len(segs)-1], nil); rec.Code != http.StatusOK {
		t.Fatalf("newest segment: %d", rec.Code)
	}
	if hb := s.tsBeat(t, a.Id, "p18", `{"playing":true}`); hb.State != gen.LiveSessionStateLive {
		t.Errorf("at the live edge: state %s, want live", hb.State)
	}

	// (4) A second viewer of another account on the same channel: its own buffer from its own
	// switch-on, no file of A; it cannot seek in A, A not in it (SM-37, AK-L-009, AK-L-172).
	b, startB := s.tsStart(t, "pg18", s.ch1)
	dirB := s.tsFolder(t, b.Id, 1)
	tsWait(t, 5*time.Second, "a piece of B", func() bool { return countFiles(dirB) >= 1 })
	if !startB.After(startA) {
		t.Errorf("rewind limit of B %v not after A's %v", startB, startA)
	}
	if shared := sharedInodes(t, dirA, dirB); shared != 0 {
		t.Errorf("A and B share %d files", shared)
	}
	for _, c := range []struct {
		token string
		ls    gen.LiveSession
	}{{"pg18", a}, {"p18", b}, {"pa2", a}, {"p16", a}} {
		if code, _ := seek(c.token, c.ls, time.Now()); code != http.StatusNotFound {
			t.Errorf("seek of %s in the session of another profile: %d, want 404", c.token, code)
		}
	}
	var st gen.LiveStorage
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/storage", "p18", "", nil), &st)
	if loc := st.Locations[0]; loc.Buffers != 2 || loc.UsedBytes <= 0 {
		t.Errorf("location with two buffers: buffers %d, used %d", loc.Buffers, loc.UsedBytes)
	}
	var ov gen.LiveOverview
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/overview", "p18", "", nil), &ov)
	if ov.Resources.TimeshiftBuffers == nil || *ov.Resources.TimeshiftBuffers != 2 || ov.TimeshiftStorage == nil ||
		*ov.TimeshiftStorage != gen.LiveStorageHealthReady {
		t.Errorf("overview: buffers %v, storage %v", ov.Resources.TimeshiftBuffers, ov.TimeshiftStorage)
	}

	// (3) A switch deletes the old buffer at once (AK-L-010: within 2 s) and starts a new one.
	tune := send(t, h, http.MethodPost, BasePath+"/live/sessions/"+a.Id+"/tune", "p18", fmt.Sprintf(`{"channelId":%d}`, s.ch2), nil)
	if tune.Code != http.StatusOK {
		t.Fatalf("tune: %d %s", tune.Code, tune.Body.String())
	}
	var a2 gen.LiveSession
	decode(t, tune, &a2)
	tsWait(t, 2*time.Second, "the old buffer deleted", func() bool { return countFiles(dirA) < 0 })
	s.waitLive(t, a2, "p18")
	s.tsWindow(t, a2.Id, "p18")
	dirA2 := s.tsFolder(t, a.Id, 2)
	tsWait(t, 5*time.Second, "a piece of the new tune", func() bool { return countFiles(dirA2) >= 1 })
	if countFiles(dirB) < 1 {
		t.Errorf("the switch of A touched B")
	}

	// (5) The location full to the reserve (test free space): no new piece; the room does not hold
	// 5 minutes of each buffer, so the larger one ends first (B, the older; Marco, 30 November 2026:
	// «Puffer beenden»), one at a time; a new tune plays without one; live goes on everywhere.
	s.ls.free.Store(liveStorageTotal / 100) // 1 % free, below the reserve of 5 %
	var loc gen.LiveStorageLocation
	decode(t, send(t, h, http.MethodPost, BasePath+"/admin/live/storage/timeshift/check", "p18", "", nil), &loc)
	if loc.Health != gen.LiveStorageHealthFull {
		t.Errorf("location below the reserve: health %s, want full", loc.Health)
	}
	tsWait(t, 10*time.Second, "the end of the larger buffer B", func() bool { return countFiles(dirB) < 0 })
	tune = send(t, h, http.MethodPost, BasePath+"/live/sessions/"+a.Id+"/tune", "p18", fmt.Sprintf(`{"channelId":%d}`, s.ch1), nil)
	var a3 gen.LiveSession
	decode(t, tune, &a3)
	if tune.Code != http.StatusOK || a3.Timeshift == nil || a3.Timeshift.Enabled {
		t.Fatalf("tune with a full location: %d %s", tune.Code, tune.Body.String())
	}
	if countFiles(dirA2) >= 0 {
		t.Errorf("the switch left the buffer of tune 2")
	}
	s.waitLive(t, a3, "p18")
	if hb := s.tsBeat(t, a3.Id, "p18", `{"playing":true}`); hb.State != gen.LiveSessionStateLive || hb.WindowStart != nil {
		t.Errorf("A without a buffer: %+v", hb)
	}
	if code, _ := seek("p18", a3, time.Now()); code != http.StatusNotFound {
		t.Errorf("seek without a buffer: %d, want 404", code)
	}
	hb := s.tsBeat(t, b.Id, "pg18", `{"playing":true}`)
	if hb.State != gen.LiveSessionStateLive || hb.WindowStart != nil {
		t.Errorf("B after its buffer ended: %+v", hb)
	}
	_, segs = s.tsMedia(t, b)
	if len(segs) == 0 || len(bufferSegments(segs)) != 0 {
		t.Errorf("B plays on from the ring: %v", segs)
	}
	if rec := sendPlain(t, h, BasePath+"/live/play/"+b.Id+"/1/"+segs[len(segs)-1], nil); rec.Code != http.StatusOK {
		t.Errorf("B's newest segment from the ring: %d", rec.Code)
	}
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/overview", "p18", "", nil), &ov)
	if ov.Counts.Viewers != 2 || ov.TimeshiftStorage == nil || *ov.TimeshiftStorage != gen.LiveStorageHealthFull {
		t.Errorf("overview with a full location: viewers %d, storage %v", ov.Counts.Viewers, ov.TimeshiftStorage)
	}
}

// countFiles counts the entries of dir; -1 when it is missing.
func countFiles(dir string) int {
	list, err := os.ReadDir(dir)
	if err != nil {
		return -1
	}
	return len(list)
}

// sharedInodes counts the files of a that are files of b (one inode in both).
func sharedInodes(t *testing.T, a, b string) int {
	t.Helper()
	inodes := func(dir string) map[uint64]bool {
		out := map[uint64]bool{}
		list, _ := os.ReadDir(dir)
		for _, e := range list {
			if fi, err := e.Info(); err == nil {
				if st, ok := fi.Sys().(*syscall.Stat_t); ok {
					out[st.Ino] = true
				}
			}
		}
		return out
	}
	ia, ib := inodes(a), inodes(b)
	n := 0
	for i := range ia {
		if ib[i] {
			n++
		}
	}
	return n
}

// SM-37 for seekLiveSession with running sessions (review of P8/P9, L-3 and the surviving mutation
// in session_seek.go): the own live session of a profile that got «Timeshift» only after its tune
// has no buffer, and the own session with a buffer of a profile whose «Timeshift» went off: both
// are the 404 of an unknown session, byte for byte, never 410 or 200.
func TestLiveTimeshiftSeekWithoutBufferSim(t *testing.T) {
	s := newSimTimeshift(t)
	h, f := s.h, s.pf.f
	setRight := func(profile int64, on int) {
		t.Helper()
		if _, err := f.DB.Write.ExecContext(t.Context(), `UPDATE profiles SET can_live_timeshift = ? WHERE id = ?`, on, profile); err != nil {
			t.Fatal(err)
		}
	}
	seek := func(token, id string) (int, string) {
		rec := send(t, h, http.MethodPost, BasePath+"/live/sessions/"+id+"/seek", token, fmt.Sprintf(`{"positionDateTime":%d}`, time.Now().UnixMilli()), nil)
		return rec.Code, liveProblemBody(t, rec.Body.Bytes())
	}
	_, want := seek("pg18", liveUnknownSession)

	// PG18 tunes without «Timeshift», then gets it: the running tune keeps no buffer.
	setRight(f.PG18.ID, 0)
	rec := send(t, h, http.MethodPost, BasePath+"/live/sessions", "pg18", fmt.Sprintf(`{"channelId":%d,"capabilities":`+
		`{"video":["h264"],"audio":["aac"],"hls":"mse"}}`, s.ch1), nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("createLiveSession: %d %s", rec.Code, rec.Body.String())
	}
	var late gen.LiveSession
	decode(t, rec, &late)
	if late.Timeshift == nil || late.Timeshift.Enabled || late.Timeshift.Reason == nil || *late.Timeshift.Reason != gen.LiveTimeshiftReasonNoRight {
		t.Fatalf("session without the right: %+v", late.Timeshift)
	}
	s.waitLive(t, late, "pg18")
	setRight(f.PG18.ID, 1)
	if code, body := seek("pg18", late.Id); code != http.StatusNotFound || body != want {
		t.Errorf("own running session without a buffer: %d %s, want the 404 of an unknown session", code, body)
	}

	// P18 with a buffer loses «Timeshift» on its profile: the same 404, the session plays on.
	a, _ := s.tsStart(t, "p18", s.ch2)
	setRight(f.P18.ID, 0)
	if code, body := seek("p18", a.Id); code != http.StatusNotFound || body != want {
		t.Errorf("own session with a buffer, profile without the right: %d %s, want the 404 of an unknown session", code, body)
	}
	if hb := s.tsBeat(t, a.Id, "p18", `{"playing":true}`); hb.State != gen.LiveSessionStateLive && hb.State != gen.LiveSessionStateShifted {
		t.Errorf("the session after the right went off: %+v", hb)
	}
}
