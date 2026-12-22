package recording

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/playback"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// appCaps is what the Android apps report: MPEG-TS with H.264 and AAC.
var appCaps = &model.PlaybackCapabilities{Containers: []string{"mp4", "ts"}, Video: []string{"h264"}, Audio: []string{"aac"}, HLS: "native"}

// playEnv is a planEnv with a clock, a prober that counts and the library's playback.
type playEnv struct {
	*planEnv
	mu     sync.Mutex
	now    time.Time
	probes atomic.Int32
	probed []byte
	pb     *playback.Service
	// extra are the streams outside the recordings the library's hook reports (live TV).
	extra func(profileID, accountID int64) (int, int)
}

func newPlayEnv(t *testing.T) *playEnv {
	t.Helper()
	e := &playEnv{planEnv: newPlanEnv(t, false), now: time.Date(2026, 12, 2, 20, 0, 0, 0, time.UTC)}
	e.svc.now = e.clock
	e.svc.prober = func(_ context.Context, root string, data []byte) (transcode.Probe, error) {
		e.probes.Add(1)
		e.mu.Lock()
		e.probed = append([]byte(nil), data...)
		e.mu.Unlock()
		if root != e.svc.cache {
			t.Errorf("probe below %q, want the cache", root)
		}
		return transcode.Probe{Format: transcode.Format{Name: "mpegts", BitRate: 4_000_000}, Streams: []transcode.Stream{
			{Index: 0, Type: "video", Codec: "h264", Width: 1280, Height: 720, PixFmt: "yuv420p"},
			{Index: 1, Type: "audio", Codec: "aac", Channels: 2, Language: "deu"}}}, nil
	}
	e.pb = playback.New(e.db, e.svc.log, playback.WithClock(e.clock))
	e.pb.OnExtraStreams(func(profileID, accountID int64) (int, int) {
		p, a := e.svc.ActiveStreams(profileID, accountID)
		if e.extra != nil {
			xp, xa := e.extra(profileID, accountID)
			p, a = p+xp, a+xa
		}
		return p, a
	})
	e.svc.UsePlayback(e.pb)
	return e
}

func (e *playEnv) clock() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.now
}

func (e *playEnv) advance(d time.Duration) {
	e.mu.Lock()
	e.now = e.now.Add(d)
	e.mu.Unlock()
}

// login is the session of a profile with a login id.
func login(profile, id int64) model.Session {
	s := session(profile)
	s.ID = id
	return s
}

// recorded stores a recording of account 1 in state with a file and an index of entries entry points,
// one every second, 10 packets each, with a seam before the entries in seams; it returns the public
// id and the folder of the recording.
func (e *playEnv) recorded(n int, state string, entries int, seams ...int) (string, string) {
	e.t.Helper()
	end := e.now.Add(-time.Minute)
	set := map[string]any{"store_id": e.store, "started_at": end.Add(-time.Hour).UnixMilli()}
	if state != model.RecordingRunning {
		set["ended_at"] = end.UnixMilli()
	}
	id := e.insert(n, state, end.Add(-time.Hour), end, set)
	key, err := e.svc.AccountKey(e.ctx, 1)
	if err != nil {
		e.t.Fatal(err)
	}
	e.exec(`UPDATE recordings SET rel_path = ? WHERE public_id = ?`, recstore.RecordingPath(key, id), id)
	e.exec(`INSERT INTO recording_history (account_id, recording_id, channel_id, channel_name, kind, created_at, updated_at)
		SELECT account_id, id, channel_id, channel_name, kind, 1, 1 FROM recordings WHERE public_id = ?`, id)
	e.append(id, 0, entries, seams...)
	return id, filepath.Join(e.media, "tv", recstore.AccountsDir, key, id)
}

// append writes entries more entry points to the recording, from entry from on.
func (e *playEnv) append(id string, from, entries int, seams ...int) {
	e.t.Helper()
	st, err := e.svc.settings(e.ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	env, err := e.svc.env(e.ctx, st.store)
	if err != nil {
		e.t.Fatal(err)
	}
	key, err := e.svc.AccountKey(e.ctx, 1)
	if err != nil {
		e.t.Fatal(err)
	}
	acct, err := recstore.OpenAccount(st.folder, env, key)
	if err != nil {
		e.t.Fatal(err)
	}
	defer acct.Close()
	rec, _, err := acct.OpenRecording(id)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rec.Close()
	for i := from; i < from+entries; i++ {
		off := rec.Size()
		pkt := bytes.Repeat([]byte{0x47, byte(i), 0, 0}, recstore.PacketSize/4*10)
		if err := rec.Write(pkt); err != nil {
			e.t.Fatal(err)
		}
		seam := false
		for _, s := range seams {
			seam = seam || s == i
		}
		if err := rec.Append(recstore.IndexEntry{Offset: off, Received: e.now, Time: time.Duration(i) * time.Second, Kind: 1, Seam: seam}); err != nil {
			e.t.Fatal(err)
		}
	}
}

func (e *playEnv) start(s model.Session, id string, caps *model.PlaybackCapabilities) (model.RecordingPlayback, error) {
	return e.svc.StartPlayback(e.ctx, nil, s, id, model.RecordingPlayInput{Capabilities: caps})
}

func (e *playEnv) mustStart(s model.Session, id string) model.RecordingPlayback {
	e.t.Helper()
	out, err := e.start(s, id, appCaps)
	if err != nil {
		e.t.Fatalf("start: %v", err)
	}
	return out
}

// get fetches the playlist ("") or a segment of a playback and returns the status, the body and the
// error of the service.
func (e *playEnv) get(s model.Session, sid string, segment int64) (int, []byte, error) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/x", nil)
	var err error
	if segment < 0 {
		err = e.svc.ServePlaylist(w, r, s, sid)
	} else {
		err = e.svc.ServeSegment(w, r, s, sid, segment)
	}
	return w.Code, w.Body.Bytes(), err
}

func (e *playEnv) playlist(s model.Session, sid string) string {
	e.t.Helper()
	_, body, err := e.get(s, sid, -1)
	if err != nil {
		e.t.Fatalf("playlist: %v", err)
	}
	return string(body)
}

func (e *playEnv) report(s model.Session, sid string, seq, position, played int64) error {
	return e.svc.ReportProgress(e.ctx, nil, s, sid, model.RecordingProgressReport{Seq: seq, PositionMs: position, PlayedMs: played, State: "playing"})
}

func (e *playEnv) played(profile int64) int64 {
	return int64(e.count(`SELECT COALESCE(SUM(played_ms), 0) FROM recording_watch_time WHERE profile_id = ?`, profile))
}

// K32-T-46: segments from entry point to entry point of about four seconds, a forced boundary and a
// discontinuity at every seam, the fixed target duration, the type EVENT with a start at 0, the end
// of a completed recording; a segment is exactly the bytes of the index, and beyond it there is none.
func TestPlaybackPlaylistAndSegments(t *testing.T) {
	e := newPlayEnv(t)
	id, dir := e.recorded(1, model.RecordingCompleted, 12, 6)
	s := login(pPrimary, 1)
	out := e.mustStart(s, id)
	if out.Form != model.RecordingFormOriginal || out.Growing || out.AvailableMs != 12_000 || len(out.SessionID) != 32 {
		t.Fatalf("start: %+v", out)
	}
	want := "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:10\n#EXT-X-PLAYLIST-TYPE:EVENT\n#EXT-X-MEDIA-SEQUENCE:0\n" +
		"#EXT-X-START:TIME-OFFSET=0\n#EXTINF:4.000,\nseg/0\n#EXTINF:2.000,\nseg/1\n#EXT-X-DISCONTINUITY\n#EXTINF:4.000,\nseg/2\n#EXTINF:2.000,\nseg/3\n#EXT-X-ENDLIST\n"
	if got := e.playlist(s, out.SessionID); got != want {
		t.Fatalf("playlist:\n%s\nwant:\n%s", got, want)
	}
	file, err := os.ReadFile(filepath.Join(dir, recstore.FileName))
	if err != nil {
		t.Fatal(err)
	}
	pkt := int64(recstore.PacketSize * 10)
	for n, r := range [][2]int64{{0, 4}, {4, 6}, {6, 10}, {10, 12}} {
		code, body, err := e.get(s, out.SessionID, int64(n))
		if err != nil || code != http.StatusOK || !bytes.Equal(body, file[r[0]*pkt:r[1]*pkt]) {
			t.Errorf("segment %d: %d, %d bytes, %v", n, code, len(body), err)
		}
	}
	if _, _, err := e.get(s, out.SessionID, 4); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("segment beyond the index: %v", err)
	}
}

// K32-T-48: a running recording plays once it has a segment; its playlist is EVENT without an end and
// grows: known segments stay as they were, new ones are appended, and the end comes with the end
// state.
func TestPlaybackGrowingRecording(t *testing.T) {
	e := newPlayEnv(t)
	id, _ := e.recorded(1, model.RecordingRunning, 3)
	s := login(pPrimary, 1)
	if _, err := e.start(s, id, appCaps); !errors.Is(err, model.ErrRecordingNotPlayable) {
		t.Fatalf("three seconds: %v, want not playable", err)
	}
	e.append(id, 3, 3)
	out := e.mustStart(s, id)
	if !out.Growing || out.AvailableMs != 4000 {
		t.Fatalf("start: %+v", out)
	}
	first := e.playlist(s, out.SessionID)
	if strings.Contains(first, "ENDLIST") || strings.Count(first, "seg/") != 1 {
		t.Fatalf("first playlist:\n%s", first)
	}
	if _, _, err := e.get(s, out.SessionID, 1); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("a segment not yet closed: %v", err)
	}
	e.append(id, 6, 6)
	second := e.playlist(s, out.SessionID)
	if !strings.HasPrefix(second, first) || strings.Count(second, "seg/") != 2 || strings.Contains(second, "ENDLIST") {
		t.Fatalf("second playlist:\n%s\nfirst:\n%s", second, first)
	}
	e.exec(`UPDATE recordings SET state = 'completed', ended_at = 1 WHERE public_id = ?`, id)
	if third := e.playlist(s, out.SessionID); !strings.HasPrefix(third, second) || !strings.HasSuffix(third, "#EXT-X-ENDLIST\n") {
		t.Fatalf("after the end:\n%s", third)
	}
}

// Playing changes nothing at the recording: file, index and row stay as they were, and no reception
// begins (the engine of the planner is never asked).
func TestPlaybackChangesNothing(t *testing.T) {
	e := newPlayEnv(t)
	id, dir := e.recorded(1, model.RecordingRunning, 10)
	read := func() ([]byte, []byte, row) {
		f, err := os.ReadFile(filepath.Join(dir, recstore.FileName))
		if err != nil {
			t.Fatal(err)
		}
		i, err := os.ReadFile(filepath.Join(dir, recstore.IndexName))
		if err != nil {
			t.Fatal(err)
		}
		return f, i, e.row(id)
	}
	f0, i0, r0 := read()
	s := login(pPrimary, 1)
	out := e.mustStart(s, id)
	e.playlist(s, out.SessionID)
	if _, _, err := e.get(s, out.SessionID, 1); err != nil {
		t.Fatal(err)
	}
	e.advance(5 * time.Second)
	if err := e.report(s, out.SessionID, 1, 9000, 5000); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.EndPlayback(e.ctx, s, out.SessionID); err != nil {
		t.Fatal(err)
	}
	f1, i1, r1 := read()
	if !bytes.Equal(f0, f1) || !bytes.Equal(i0, i1) || r0 != r1 {
		t.Errorf("the playback changed the recording: row %+v, now %+v", r0, r1)
	}
	e.engine.mu.Lock()
	begins := len(e.engine.begins)
	e.engine.mu.Unlock()
	if begins != 0 {
		t.Errorf("%d receptions began", begins)
	}
}

// The probe is made once, by the prober, from the bytes from the first entry on; it is stored
// without a name. A device that does not play the form Original gets the form Wandlung (package
// 5c), and none without a transcoder.
func TestPlaybackProbeAndForm(t *testing.T) {
	e := newPlayEnv(t)
	id, dir := e.recorded(1, model.RecordingCompleted, 8)
	s := login(pPrimary, 1)
	e.mustStart(s, id)
	e.mustStart(login(pSecond, 2), id)
	if n := e.probes.Load(); n != 1 {
		t.Errorf("%d probes, want 1", n)
	}
	file, _ := os.ReadFile(filepath.Join(dir, recstore.FileName))
	e.mu.Lock()
	probed := e.probed
	e.mu.Unlock()
	if !bytes.Equal(probed, file[:8*recstore.PacketSize*10]) {
		t.Errorf("probed %d bytes, want the bytes of the segments up to the end of the data", len(probed))
	}
	if got := e.text(`SELECT json_extract(probe, '$.format.name') FROM recordings WHERE public_id = ?`, id); got != "mpegts" {
		t.Errorf("stored probe: %q", got)
	}
	// A running recording is probed only from the bytes of its closed segments.
	running, runDir := e.recorded(2, model.RecordingRunning, 8)
	e.mustStart(s, running)
	runFile, _ := os.ReadFile(filepath.Join(runDir, recstore.FileName))
	e.mu.Lock()
	probed = e.probed
	e.mu.Unlock()
	if !bytes.Equal(probed, runFile[:4*recstore.PacketSize*10]) {
		t.Errorf("probed %d bytes of a running recording, want the bytes of the closed segments", len(probed))
	}
	// A browser (no MPEG-TS) gets the form Wandlung; without a transcoder none.
	if _, err := e.start(s, id, nil); !errors.Is(err, model.ErrRecordingNotPlayable) {
		t.Errorf("browser without a transcoder: %v, want not playable", err)
	}
	fc := &fakeConverter{}
	e.svc.conv = fc
	if out, err := e.start(s, id, nil); err != nil || out.Form != model.RecordingFormConversion || fc.started() != 1 {
		t.Errorf("browser: %+v, %v, %d conversions, want the form Wandlung", out, err, fc.started())
	}
	e.exec(`UPDATE recordings SET state = 'planned', store_id = NULL WHERE public_id = ?`, id)
	if _, err := e.start(s, id, appCaps); !errors.Is(err, model.ErrRecordingNotPlayable) {
		t.Errorf("planned: %v", err)
	}
}

// A playback is valid only with the login and the profile that began it: another login, profile or
// account, an ended or an idle one is 404.
func TestPlaybackSessionOwnership(t *testing.T) {
	e := newPlayEnv(t)
	id, _ := e.recorded(1, model.RecordingCompleted, 8)
	s := login(pPrimary, 1)
	out := e.mustStart(s, id)
	for name, other := range map[string]model.Session{
		"another login": login(pPrimary, 2), "another profile": login(pSecond, 1), "another account": login(pGuest, 1),
	} {
		if _, _, err := e.get(other, out.SessionID, -1); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
		if err := e.svc.EndPlayback(e.ctx, other, out.SessionID); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("%s ends it: %v", name, err)
		}
	}
	if _, _, err := e.get(s, "0123456789abcdef0123456789abcdef", -1); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown id: %v", err)
	}
	e.advance(playIdle + time.Second)
	if _, _, err := e.get(s, out.SessionID, -1); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("idle: %v", err)
	}
	if p, a := e.svc.ActiveStreams(pPrimary, 1); p != 0 || a != 0 {
		t.Errorf("an idle playback counts: %d, %d", p, a)
	}
}

// Every request checks again: the TV right, the place and a request of another site.
func TestPlaybackChecksEveryRequest(t *testing.T) {
	e := newPlayEnv(t)
	id, _ := e.recorded(1, model.RecordingCompleted, 8)
	s := login(pPrimary, 1)
	out := e.mustStart(s, id)
	e.exec(`UPDATE recordings SET home_only = 1 WHERE public_id = ?`, id)
	e.live.mu.Lock()
	e.live.away = true
	e.live.mu.Unlock()
	if _, _, err := e.get(s, out.SessionID, 0); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("away from home: %v", err)
	}
	e.live.mu.Lock()
	e.live.away = false
	e.live.mu.Unlock()
	out = e.mustStart(s, id)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/x", nil)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	if err := e.svc.ServeSegment(w, r, s, out.SessionID, 0); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("another site: %v", err)
	}
	out = e.mustStart(s, id)
	noTV := s
	noTV.Profile.LiveTV = false
	if _, _, err := e.get(noTV, out.SessionID, 0); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("without the TV right: %v", err)
	}
	if _, _, err := e.get(s, out.SessionID, 0); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("the playback outlived the check: %v", err)
	}
}

// Every end of section 11.1: a logout or profile switch (the login), a device signed out, the
// profile and the account (deletion, TV right), the deletion of the recording, an age rating the
// profile may no longer see, Stop.
func TestPlaybackEnds(t *testing.T) {
	e := newPlayEnv(t)
	id, _ := e.recorded(1, model.RecordingCompleted, 8)
	gone := func(what string, s model.Session, sid string) {
		t.Helper()
		if _, _, err := e.get(s, sid, -1); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("%s: %v", what, err)
		}
	}
	s := login(pPrimary, 1)
	sid := e.mustStart(s, id).SessionID
	e.svc.EndLoginPlayback(e.ctx, 1)
	gone("login", s, sid)
	sid = e.mustStart(s, id).SessionID
	e.svc.EndProfilePlayback(e.ctx, pPrimary)
	gone("profile", s, sid)
	sid = e.mustStart(s, id).SessionID
	e.svc.EndAccountPlayback(e.ctx, 1)
	gone("account", s, sid)
	sid = e.mustStart(s, id).SessionID
	if err := e.svc.EndAccount(e.ctx, 1); err != nil {
		t.Fatal(err)
	}
	gone("account deleted", s, sid)

	kid := login(pTwelve, 3)
	e.exec(`UPDATE recordings SET age_rating = 12 WHERE public_id = ?`, id)
	sid = e.mustStart(kid, id).SessionID
	keep := e.mustStart(s, id).SessionID
	e.exec(`UPDATE recordings SET age_rating = 16 WHERE public_id = ?`, id)
	e.svc.RecheckPlayback(e.ctx, e.row(id).id)
	e.svc.plmu.Lock()
	_, kidPlays := e.svc.plays[sid]
	_, adultPlays := e.svc.plays[keep]
	e.svc.plmu.Unlock()
	if kidPlays || !adultPlays {
		t.Errorf("age rating: the profile of 12 plays %v, the primary %v", kidPlays, adultPlays)
	}
	if err := e.svc.DeleteRecording(e.ctx, nil, s, id); err != nil {
		t.Fatal(err)
	}
	gone("recording deleted", s, keep)

	other, _ := e.recorded(2, model.RecordingCompleted, 8)
	sid = e.mustStart(s, other).SessionID
	e.svc.Stop()
	gone("stop", s, sid)
	if _, err := e.start(s, other, appCaps); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("a start after Stop: %v", err)
	}
}

// K32-S-07: a playback of a recording is a stream of the profile and of the account, counted with
// the library and live TV (the hook) under the library's start lock; two starts at once never both
// take the last stream (run with -race). Without a limit nothing is counted.
func TestPlaybackStreamLimits(t *testing.T) {
	e := newPlayEnv(t)
	id, _ := e.recorded(1, model.RecordingCompleted, 8)
	s := login(pPrimary, 1)
	s.Profile.Effective.MaxStreams = 1
	e.extra = func(profileID, _ int64) (int, int) {
		if profileID == pPrimary {
			return 1, 1 // a TV stream
		}
		return 0, 0
	}
	var sl *model.StreamLimitError
	if _, err := e.start(s, id, appCaps); !errors.As(err, &sl) || sl.MaxStreams != 1 || sl.ActiveStreams != 1 {
		t.Fatalf("with a TV stream: %v", err)
	}
	e.extra = nil
	var wg sync.WaitGroup
	var admitted atomic.Int32
	for i := range 6 {
		wg.Go(func() {
			if _, err := e.start(login(pPrimary, int64(10+i)), id, appCaps); err == nil {
				admitted.Add(1)
			} else if !errors.Is(err, model.ErrStreamLimit) {
				t.Errorf("start: %v", err)
			}
		})
	}
	wg.Wait()
	// The sessions of the goroutines have no limit of their own: only the limited session counts.
	if admitted.Load() != 6 {
		t.Fatalf("%d of 6 unlimited starts", admitted.Load())
	}
	e.svc.EndProfilePlayback(e.ctx, pPrimary)
	admitted.Store(0)
	for i := range 6 {
		wg.Go(func() {
			ls := login(pPrimary, int64(20+i))
			ls.Profile.Effective.MaxStreams = 1
			if _, err := e.start(ls, id, appCaps); err == nil {
				admitted.Add(1)
			}
		})
	}
	wg.Wait()
	if admitted.Load() != 1 {
		t.Fatalf("%d starts took the last stream, want 1", admitted.Load())
	}
	if p, a := e.svc.ActiveStreams(pPrimary, 1); p != 1 || a != 1 {
		t.Errorf("ActiveStreams = %d, %d", p, a)
	}
	e.svc.EndProfilePlayback(e.ctx, pPrimary)
	capped := login(pSecond, 30)
	capped.Account.Limits.MaxStreams = 1
	e.extra = func(_, accountID int64) (int, int) {
		if accountID == 1 {
			return 0, 1 // a stream on another profile of the account
		}
		return 0, 0
	}
	if _, err := e.start(capped, id, appCaps); !errors.As(err, &sl) || sl.MaxStreams != 1 || sl.ActiveStreams != 1 {
		t.Errorf("account limit with a stream on another profile: %v", err)
	}
	e.extra = nil
	e.mustStart(capped, id)
}

// K32-T-50: the played time is bounded by the time since the last accepted report (or the start)
// plus 10 %; a pause and a seek count only what was played; a repeated or late report counts
// nothing; two playbacks count twice; each profile for itself; the sum goes to the history row in
// the same transaction.
func TestPlaybackPlayedTime(t *testing.T) {
	e := newPlayEnv(t)
	id, _ := e.recorded(1, model.RecordingCompleted, 13)
	rid := e.row(id).id
	s := login(pPrimary, 1)
	sid := e.mustStart(s, id).SessionID
	e.advance(10 * time.Second)
	if err := e.report(s, sid, 1, 9000, 60_000); err != nil { // claims a minute: 11 s at most
		t.Fatal(err)
	}
	if got := e.played(pPrimary); got != 11_000 {
		t.Fatalf("bounded: %d", got)
	}
	e.advance(10 * time.Second)
	if err := e.report(s, sid, 1, 9000, 10_000); err != nil { // repeated
		t.Fatal(err)
	}
	if err := e.svc.ReportProgress(e.ctx, nil, s, sid, model.RecordingProgressReport{Seq: 2, PositionMs: 9000, State: "paused"}); err != nil {
		t.Fatal(err) // a pause: nothing played
	}
	e.advance(10 * time.Second)
	if err := e.report(s, sid, 3, 2000, 3000); err != nil { // a seek back: what was played
		t.Fatal(err)
	}
	if got := e.played(pPrimary); got != 14_000 {
		t.Fatalf("after repeat, pause and seek: %d", got)
	}
	second := e.mustStart(login(pPrimary, 2), id).SessionID
	other := e.mustStart(login(pSecond, 3), id).SessionID
	e.advance(10 * time.Second)
	if err := e.report(login(pPrimary, 2), second, 1, 10_000, 10_000); err != nil {
		t.Fatal(err)
	}
	if err := e.report(login(pSecond, 3), other, 1, 12_000, 10_000); err != nil {
		t.Fatal(err)
	}
	if got, want := e.played(pPrimary), int64(24_000); got != want {
		t.Errorf("twice: %d, want %d", got, want)
	}
	if got := e.played(pSecond); got != 10_000 {
		t.Errorf("another profile: %d", got)
	}
	if got := e.count(`SELECT played_ms FROM recording_history WHERE recording_id = ?`, rid); got != 34_000 {
		t.Errorf("history sum: %d", got)
	}
	if got := e.count(`SELECT watched_at IS NOT NULL AND completed FROM recording_progress WHERE profile_id = ? AND recording_id = ?`, pSecond, rid); got != 1 {
		t.Errorf("more than 90 %% of a completed recording is not watched")
	}
	if got := e.count(`SELECT position_ms FROM recording_progress WHERE profile_id = ? AND recording_id = ?`, pPrimary, rid); got != 10_000 {
		t.Errorf("position: %d", got)
	}
	// One transaction: a failure before the commit leaves both places as they were.
	e.svc.creditHook = func() error { return errors.New("injected") }
	e.advance(10 * time.Second)
	if err := e.report(s, sid, 4, 3000, 10_000); err == nil {
		t.Fatal("the injected failure did not reach the caller")
	}
	e.svc.creditHook = nil
	if e.played(pPrimary) != 24_000 || e.count(`SELECT played_ms FROM recording_history WHERE recording_id = ?`, rid) != 34_000 {
		t.Errorf("a failed report wrote: %d", e.played(pPrimary))
	}
	// The quarter hours: a credit that crosses one is split.
	e.mu.Lock()
	e.now = time.Date(2026, 12, 2, 20, 59, 54, 0, time.UTC)
	e.mu.Unlock()
	late := login(pSix, 9)
	e.exec(`UPDATE recordings SET age_rating = 6 WHERE public_id = ?`, id)
	lid := e.mustStart(late, id).SessionID
	e.advance(10 * time.Second)
	if err := e.report(late, lid, 1, 3000, 10_000); err != nil {
		t.Fatal(err)
	}
	q := e.now.UnixMilli() / quarterMs
	for quarter, want := range map[int64]int{q: 4000, q - 1: 6000} {
		if got := e.count(`SELECT played_ms FROM recording_watch_time WHERE profile_id = ? AND quarter = ?`, pSix, quarter); got != want {
			t.Errorf("quarter %d: %d, want %d", quarter-q, got, want)
		}
	}
}

// K32-S-07 and K32-S-22: at the daily limit the start is 403 and a report that reaches it ends the
// playbacks of the profile; recordings, TV and the library count together once each. Without a
// report for more than 60 s there is no segment until one comes.
func TestPlaybackWatchLimitAndDuty(t *testing.T) {
	e := newPlayEnv(t)
	id, _ := e.recorded(1, model.RecordingCompleted, 12)
	s := login(pPrimary, 1)
	s.Profile.Effective.WatchLimitMinutes = 2
	sid := e.mustStart(s, id).SessionID
	e.advance(reportWithin + time.Second)
	if _, _, err := e.get(s, sid, 0); !errors.Is(err, model.ErrProgressRequired) {
		t.Fatalf("after 61 s without a report: %v", err)
	}
	if err := e.report(s, sid, 1, 1000, 1000); err != nil {
		t.Fatal(err)
	}
	if code, _, err := e.get(s, sid, 0); err != nil || code != http.StatusOK {
		t.Fatalf("after a report: %d, %v", code, err)
	}
	// TV watched in the quarter before: 61 s; with the 1 s of the recording and 58 s more the
	// limit of 2 minutes is reached.
	e.exec(`INSERT INTO live_watch_time (profile_id, quarter, played_ms) VALUES (?, ?, 61000)`, pPrimary, e.now.UnixMilli()/quarterMs-1)
	e.advance(58 * time.Second)
	var wl *model.WatchLimitError
	if err := e.report(s, sid, 2, 59_000, 58_000); !errors.As(err, &wl) || wl.LimitMinutes != 2 || wl.UsedMinutes != 2 {
		t.Fatalf("at the limit: %v", err)
	}
	if _, _, err := e.get(s, sid, -1); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("the playback outlived the limit: %v", err)
	}
	if _, err := e.start(s, id, appCaps); !errors.As(err, &wl) {
		t.Errorf("a start at the limit: %v", err)
	}
	wt, err := e.pb.WatchTime(e.ctx, s.Profile, e.now)
	if err != nil || wt == nil || wt.UsedMinutes != 2 {
		t.Errorf("watch time %+v, %v: each source once", wt, err)
	}
}

// pieces: every segment ends at an entry point, a seam forces a boundary, the numbers of known
// segments never change while entries are appended, and the bytes after the last entry are named
// by no segment.
func TestPieces(t *testing.T) {
	t.Parallel()
	var entries []recstore.IndexEntry
	for i := range 20 {
		entries = append(entries, recstore.IndexEntry{Offset: int64(i) * 1880, Time: time.Duration(i) * 1500 * time.Millisecond, Seam: i == 7})
	}
	all := pieces(entries)
	for n := 1; n <= len(entries); n++ {
		part := pieces(entries[:n])
		for i, p := range part {
			if p != all[i] {
				t.Fatalf("%d entries: segment %d %+v, with all %+v", n, i, p, all[i])
			}
		}
	}
	for i, p := range all {
		if p.end <= p.start || (i > 0 && p.start != all[i-1].end) {
			t.Errorf("segment %d: %+v", i, p)
		}
		if p.seam != (p.start == 7*1880) {
			t.Errorf("segment %d: seam %v", i, p.seam)
		}
	}
	if last := all[len(all)-1]; last.end > entries[len(entries)-1].Offset {
		t.Errorf("a segment reaches beyond the last entry: %+v", last)
	}
}

// S-1: a repeated sequence number renews neither the duty to report nor skips the daily limit; the
// 403 ends the playback.
func TestPlaybackRepeatedSeqKeepsNoDuty(t *testing.T) {
	e := newPlayEnv(t)
	id, _ := e.recorded(1, model.RecordingCompleted, 12)
	s := login(pPrimary, 1)
	s.Profile.Effective.WatchLimitMinutes = 60
	sid := e.mustStart(s, id).SessionID
	if err := e.report(s, sid, 1, 1000, 0); err != nil {
		t.Fatal(err)
	}
	e.advance(59 * time.Second)
	if err := e.report(s, sid, 1, 1000, 0); err != nil {
		t.Fatal(err)
	}
	e.advance(59 * time.Second)
	if _, _, err := e.get(s, sid, 0); !errors.Is(err, model.ErrProgressRequired) {
		t.Fatalf("after a repeated report: %v, want progress_required", err)
	}
	// The library used up the limit: a repeated report is 403 and ends the playback.
	e.exec(`INSERT INTO live_watch_time (profile_id, quarter, played_ms) VALUES (?, ?, 900000), (?, ?, 900000), (?, ?, 900000), (?, ?, 900000)`,
		pPrimary, e.now.UnixMilli()/quarterMs-1, pPrimary, e.now.UnixMilli()/quarterMs-2, pPrimary, e.now.UnixMilli()/quarterMs-3,
		pPrimary, e.now.UnixMilli()/quarterMs-4)
	var wl *model.WatchLimitError
	if err := e.report(s, sid, 1, 1000, 0); !errors.As(err, &wl) {
		t.Fatalf("a repeated report at the limit: %v, want watch_limit_reached", err)
	}
	if _, _, err := e.get(s, sid, 0); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("the playback outlived the 403: %v", err)
	}
}

// playCount is the number of playbacks in memory.
func (e *playEnv) playCount() int {
	e.svc.plmu.Lock()
	defer e.svc.plmu.Unlock()
	return len(e.svc.plays)
}

// S-2: idle playbacks leave memory at the next start, and one login keeps at most eight: a ninth
// start ends the oldest.
func TestPlaybackIdleSessionsSwept(t *testing.T) {
	e := newPlayEnv(t)
	// Twenty recordings: a start replaces the playback of the same login and recording (W-2).
	var ids []string
	for n := 1; n <= 20; n++ {
		id, _ := e.recorded(n, model.RecordingCompleted, 8)
		ids = append(ids, id)
	}
	e.mustStart(login(pPrimary, 1), ids[0])
	e.advance(playIdle + time.Second)
	e.mustStart(login(pPrimary, 2), ids[0])
	if n := e.playCount(); n != 1 {
		t.Fatalf("%d playbacks in memory after an idle one, want 1", n)
	}
	s := login(pPrimary, 3)
	var sids []string
	for i := range 20 {
		sids = append(sids, e.mustStart(s, ids[i]).SessionID)
		e.advance(time.Second)
	}
	e.svc.plmu.Lock()
	of := 0
	for _, p := range e.svc.plays {
		if p.login == 3 {
			of++
		}
	}
	e.svc.plmu.Unlock()
	if of > maxPlaysPerLogin {
		t.Errorf("%d playbacks of one login, want at most %d", of, maxPlaysPerLogin)
	}
	if _, _, err := e.get(s, sids[0], -1); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("the oldest playback: %v, want 404", err)
	}
	if _, _, err := e.get(s, sids[19], -1); err != nil {
		t.Errorf("the newest playback: %v", err)
	}
}

// W-2: with one stream a restart of the same recording on the same login replaces the playback;
// another login of the profile is still refused.
func TestPlaybackRestartReplaces(t *testing.T) {
	e := newPlayEnv(t)
	id, _ := e.recorded(1, model.RecordingCompleted, 8)
	s := login(pPrimary, 1)
	s.Profile.Effective.MaxStreams = 1
	first := e.mustStart(s, id).SessionID
	second, err := e.start(s, id, appCaps)
	if err != nil {
		t.Fatalf("a restart of the same recording: %v", err)
	}
	if _, _, err := e.get(s, first, -1); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("the replaced playback: %v, want 404", err)
	}
	if _, _, err := e.get(s, second.SessionID, -1); err != nil {
		t.Errorf("the new playback: %v", err)
	}
	other := login(pPrimary, 2)
	other.Profile.Effective.MaxStreams = 1
	if _, err := e.start(other, id, appCaps); !errors.Is(err, model.ErrStreamLimit) {
		t.Errorf("another login of the profile: %v, want stream_limit_reached", err)
	}
}

// S-3: a failed probe is not tried again for five minutes; two starts of the same recording make
// one probe; a probe that hangs on one recording does not hold the start of another.
func TestPlaybackProbeOncePerRecording(t *testing.T) {
	e := newPlayEnv(t)
	good := e.svc.prober
	var calls atomic.Int32
	e.svc.prober = func(context.Context, string, []byte) (transcode.Probe, error) {
		calls.Add(1)
		return transcode.Probe{}, errors.New("ffprobe: exit status 1")
	}
	bad, _ := e.recorded(1, model.RecordingCompleted, 8)
	s := login(pPrimary, 1)
	for range 2 {
		if _, err := e.start(s, bad, appCaps); !errors.Is(err, model.ErrRecordingNotPlayable) {
			t.Fatalf("a recording the prober refuses: %v", err)
		}
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("%d probes in the retry time, want 1", n)
	}
	e.advance(probeRetry + time.Second)
	_, _ = e.start(s, bad, appCaps)
	if n := calls.Load(); n != 2 {
		t.Fatalf("%d probes after the retry time, want 2", n)
	}

	// A probe that hangs on recording a: two starts of a make one probe, and b starts meanwhile.
	a, _ := e.recorded(2, model.RecordingCompleted, 8)
	b, _ := e.recorded(3, model.RecordingCompleted, 8)
	entered, release := make(chan struct{}), make(chan struct{})
	// The first probe is the one of a (it hangs); every later one counts too.
	var later atomic.Int32
	first := atomic.Bool{}
	e.svc.prober = func(ctx context.Context, root string, data []byte) (transcode.Probe, error) {
		if first.CompareAndSwap(false, true) {
			close(entered)
			<-release
		} else {
			later.Add(1)
		}
		return good(ctx, root, data)
	}
	waiting := make(chan struct{}, 1)
	e.svc.probeWaits = func() { waiting <- struct{}{} }
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	wg.Go(func() { _, err := e.start(login(pPrimary, 2), a, appCaps); errs <- err })
	<-entered
	second := make(chan error, 1)
	wg.Go(func() { _, err := e.start(login(pPrimary, 3), a, appCaps); second <- err })
	select {
	case <-waiting:
	case err := <-second:
		t.Fatalf("the second start of a did not wait for the probe: %v", err)
	}
	if _, err := e.start(login(pPrimary, 4), b, appCaps); err != nil {
		t.Errorf("recording b while a probe of a hangs: %v", err)
	}
	close(release)
	wg.Wait()
	errs <- <-second
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("a start of a: %v", err)
		}
	}
	if n := later.Load(); n != 1 {
		t.Errorf("%d probes besides the first of a, want 1 (b)", n)
	}
}

// segments reads the segments of a playlist: their durations in ms.
func segments(t *testing.T, list string) []int64 {
	t.Helper()
	var out []int64
	for _, line := range strings.Split(list, "\n") {
		if v, ok := strings.CutPrefix(line, "#EXTINF:"); ok {
			f, err := strconv.ParseFloat(strings.TrimSuffix(v, ","), 64)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, int64(f*1000+0.5))
		}
	}
	return out
}

// W-1: an ended recording plays to the end of its data, in whole packets: its last segment ends
// where the data ends, the segments add up to the duration of the row, and a packet begun at the
// end is not delivered. A recording that ends while it plays gets exactly its last segments, the
// ones before stay as they were.
func TestPlaybackEndsWithTheData(t *testing.T) {
	e := newPlayEnv(t)
	id, dir := e.recorded(1, model.RecordingRunning, 12)
	s := login(pPrimary, 1)
	out := e.mustStart(s, id)
	if !out.Growing || out.AvailableMs != 8000 {
		t.Fatalf("running: %+v", out)
	}
	before := e.playlist(s, out.SessionID)
	f, err := os.OpenFile(filepath.Join(dir, recstore.FileName), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(bytes.Repeat([]byte{0x47}, 100)); err != nil { // a packet begun
		t.Fatal(err)
	}
	_ = f.Close()
	e.exec(`UPDATE recordings SET state = 'completed', ended_at = 1, duration_ms = 12500 WHERE public_id = ?`, id)
	after := e.playlist(s, out.SessionID)
	if !strings.HasPrefix(after, before) || !strings.HasSuffix(after, "#EXT-X-ENDLIST\n") {
		t.Fatalf("after the end:\n%s\nbefore:\n%s", after, before)
	}
	durs := segments(t, after)
	if len(durs) != len(segments(t, before))+1 {
		t.Fatalf("segments %v before %v: want exactly one more", durs, segments(t, before))
	}
	var sum int64
	for _, d := range durs {
		sum += d
	}
	if sum != 12_500 {
		t.Errorf("the segments add up to %d ms, want the duration of the row 12500", sum)
	}
	file, _ := os.ReadFile(filepath.Join(dir, recstore.FileName))
	last := int64(len(durs) - 1)
	code, body, err := e.get(s, out.SessionID, last)
	whole := len(file) - len(file)%recstore.PacketSize
	if err != nil || code != http.StatusOK || !bytes.Equal(body, file[8*recstore.PacketSize*10:whole]) {
		t.Errorf("the last segment: %d, %d bytes, %v; want the bytes up to the last whole packet", code, len(body), err)
	}
	// Without a duration in the row the time is estimated from the bytes (tailTime): 13 entry points
	// one second apart and the data of one more second give 13 s.
	other, _ := e.recorded(2, model.RecordingCompleted, 13)
	if got := e.mustStart(s, other).AvailableMs; got != 13_000 {
		t.Errorf("estimated: %d ms, want 13000", got)
	}
}

// W-6, H-4: no segment longer than the target duration when an entry point before allows a cut, no
// segment of no length; a growing index gives the same segments as the whole index read at once.
func TestPiecesTargetAndSeams(t *testing.T) {
	t.Parallel()
	ms := func(v int) time.Duration { return time.Duration(v) * time.Millisecond }
	var entries []recstore.IndexEntry
	// 0, 3 s, 12 s: the cut comes at 3 s; then gaps of 3 s and 9 s; at 28 s an entry point that
	// closes a segment and right after it a seam of the same time; a single gap of 14 s.
	times := []int{0, 3000, 12000, 15000, 24000, 28000, 28000, 31000, 32000, 46000, 49000}
	for i, at := range times {
		entries = append(entries, recstore.IndexEntry{Offset: int64(i) * 1880, Time: ms(at), Seam: i == 6})
	}
	var whole cutter
	all := whole.add(entries, true)
	all = append(all, whole.finish(int64(len(entries)+1)*1880, 0)...)
	for i, p := range all {
		single := i > 0 && p.start == all[i-1].end && p.dur > targetDuration*time.Second
		if p.dur > targetDuration*time.Second && p.start != 8*1880 && !single {
			t.Errorf("segment %d is %v long: %+v", i, p.dur, p)
		}
		if p.dur <= 0 || p.end <= p.start {
			t.Errorf("segment %d without length: %+v", i, p)
		}
		if p.seam != (p.start == 6*1880) {
			t.Errorf("segment %d: seam %v", i, p.seam)
		}
	}
	var grow cutter
	var got []piece
	for i := range entries {
		got = append(got, grow.add(entries[i:i+1], false)...)
	}
	got = append(got, grow.add(nil, true)...)
	got = append(got, grow.finish(int64(len(entries)+1)*1880, 0)...)
	if len(got) != len(all) {
		t.Fatalf("growing: %d segments, at once %d", len(got), len(all))
	}
	for i := range all {
		if got[i] != all[i] {
			t.Errorf("segment %d growing %+v, at once %+v", i, got[i], all[i])
		}
	}
	// H-4: the seam at 27 s lies at the time of the entry before it: no segment of no length, and
	// the segment before ends at the seam, never across it.
	for i, p := range all {
		if p.end == 6*1880 && (p.start != 4*1880 || p.dur != 4*time.Second) {
			t.Errorf("segment %d before the seam: %+v, want the one from 24 s, 4 s long", i, p)
		}
		if p.start < 6*1880 && p.end > 6*1880 {
			t.Errorf("segment %d crosses the seam: %+v", i, p)
		}
	}
}

// H-8: a running recording reads its index only from where the last read stopped, an ended one never
// again once its last segment is known.
func TestPlaybackReadsTheIndexOnce(t *testing.T) {
	e := newPlayEnv(t)
	id, _ := e.recorded(1, model.RecordingRunning, 10)
	s := login(pPrimary, 1)
	sid := e.mustStart(s, id).SessionID
	full := e.svc.indexBytes.Load()
	if full != 16+10*32 {
		t.Fatalf("first read: %d bytes, want the whole index", full)
	}
	e.playlist(s, sid)
	if got := e.svc.indexBytes.Load(); got != full {
		t.Errorf("a playlist without new entries read %d bytes", got-full)
	}
	e.append(id, 10, 3)
	e.playlist(s, sid)
	if got := e.svc.indexBytes.Load(); got != full+3*32 {
		t.Errorf("three new entries: %d bytes read, want %d", got-full, 3*32)
	}
	e.exec(`UPDATE recordings SET state = 'completed', ended_at = 1 WHERE public_id = ?`, id)
	e.playlist(s, sid)
	reads := e.svc.indexReads.Load()
	for range 3 {
		e.playlist(s, sid)
	}
	if _, _, err := e.get(s, sid, 0); err != nil {
		t.Fatal(err)
	}
	if got := e.svc.indexReads.Load(); got != reads {
		t.Errorf("%d reads of the index of an ended recording after its end", got-reads)
	}
}

// W-3: the marks of the library. A report beyond 90 % of an ended recording finishes it; after a
// restart a report at 10 % reopens it for «Weiterschauen» (completed), but the check mark «gesehen»
// (watched_at) stays.
func TestPlaybackWatchedStays(t *testing.T) {
	e := newPlayEnv(t)
	id, _ := e.recorded(1, model.RecordingCompleted, 13)
	s := login(pPrimary, 1)
	sid := e.mustStart(s, id).SessionID
	e.advance(10 * time.Second)
	if err := e.report(s, sid, 1, 12_500, 10_000); err != nil {
		t.Fatal(err)
	}
	rec, err := e.svc.Recording(e.ctx, nil, s, id)
	if err != nil || rec.Progress == nil || !rec.Progress.Completed || rec.Progress.WatchedAt == nil || !rec.Progress.Watched {
		t.Fatalf("beyond 90 %%: %+v, %v", rec.Progress, err)
	}
	finished := *rec.Progress.WatchedAt
	sid = e.mustStart(s, id).SessionID
	e.advance(10 * time.Second)
	if err := e.report(s, sid, 1, 1300, 1000); err != nil {
		t.Fatal(err)
	}
	rec, err = e.svc.Recording(e.ctx, nil, s, id)
	if err != nil || rec.Progress == nil {
		t.Fatal(err)
	}
	if p := rec.Progress; p.Completed || p.WatchedAt == nil || !p.WatchedAt.Equal(finished) || !p.Watched || p.PositionMs != 1300 {
		t.Errorf("at 10 %% after a restart: %+v, want reopened, the check mark of %v kept", p, finished)
	}
}

// W-4: without a bit rate in the probe the bit rate of the recording comes from its index (10 packets
// per second: 15040 bit/s); the limit of the profile counts against it.
func TestPlaybackBitrateFromTheIndex(t *testing.T) {
	e := newPlayEnv(t)
	good := e.svc.prober
	e.svc.prober = func(ctx context.Context, root string, data []byte) (transcode.Probe, error) {
		p, err := good(ctx, root, data)
		p.Format.BitRate = 0
		return p, err
	}
	id, _ := e.recorded(1, model.RecordingCompleted, 8)
	s := login(pPrimary, 1)
	s.Profile.Effective.MaxBitrateKbps = 14
	e.svc.conv = &fakeConverter{}
	if out, err := e.start(s, id, appCaps); err != nil || out.Form != model.RecordingFormConversion {
		t.Errorf("15 kbit/s against a limit of 14: %+v, %v, want the conversion", out, err)
	}
	s.Profile.Effective.MaxBitrateKbps = 16
	if _, err := e.start(s, id, appCaps); err != nil {
		t.Errorf("15 kbit/s against a limit of 16: %v, want the form Original", err)
	}
}

// H-1: the daily upkeep deletes played time of recordings older than 400 days and keeps the rest (R-7).
func TestMaintainDeletesOldRecordingWatchTime(t *testing.T) {
	e := newPlayEnv(t)
	now := e.svc.now().UnixMilli() / quarterMs
	old, kept := now-int64(401*24*4), now-int64(399*24*4)
	e.exec(`INSERT INTO recording_watch_time (profile_id, quarter, played_ms) VALUES (?, ?, 1000), (?, ?, 2000)`, pPrimary, old, pPrimary, kept)
	if err := e.svc.Maintain(e.ctx); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM recording_watch_time WHERE quarter = ?`, old); n != 0 {
		t.Errorf("played time of 401 days ago: %d rows, want none", n)
	}
	if n := e.count(`SELECT count(*) FROM recording_watch_time WHERE quarter = ? AND played_ms = 2000`, kept); n != 1 {
		t.Errorf("played time of 399 days ago: %d rows, want it kept", n)
	}
}

// H-3: once the recording is visible and the segment exists, a file that cannot be read here is
// 409 recording_not_playable; a segment beyond the index stays 404.
func TestPlaybackSegmentOfAnUnreadableFile(t *testing.T) {
	e := newPlayEnv(t)
	id, dir := e.recorded(1, model.RecordingCompleted, 8)
	s := login(pPrimary, 1)
	sid := e.mustStart(s, id).SessionID
	e.playlist(s, sid)
	if _, _, err := e.get(s, sid, 0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.get(s, sid, 99); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("beyond the index: %v, want not found", err)
	}
	if err := os.Rename(dir, dir+".away"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.get(s, sid, 0); !errors.Is(err, model.ErrRecordingNotPlayable) {
		t.Errorf("a file that cannot be read: %v, want recording_not_playable", err)
	}
}

// S-4: a recheck whose read fails logs the class of the error, never its text.
func TestRecheckPlaybackLogsTheErrorClass(t *testing.T) {
	e := newPlayEnv(t)
	var out lockedBuffer
	e.svc.log = slog.New(slog.NewTextHandler(&out, nil))
	id, _ := e.recorded(1, model.RecordingCompleted, 8)
	e.mustStart(login(pPrimary, 1), id)
	ctx, cancel := context.WithCancel(e.ctx)
	cancel()
	e.svc.RecheckPlayback(ctx, e.row(id).id)
	if log := out.String(); !strings.Contains(log, "error_class=") || strings.Contains(log, "canceled") {
		t.Errorf("log %q, want the class of the error without its text", log)
	}
}

// H-9: a report that races with the deletion of its profile (the profile goes between the checks of
// the report and its write) is 404, the playback ends and the log names only the class.
func TestPlaybackReportRacesTheProfileDeletion(t *testing.T) {
	e := newPlayEnv(t)
	var out lockedBuffer
	e.svc.log = slog.New(slog.NewTextHandler(&out, nil))
	id, _ := e.recorded(1, model.RecordingCompleted, 8)
	s := login(pSecond, 1)
	sid := e.mustStart(s, id).SessionID
	e.advance(5 * time.Second)
	// The deletion comes in the write itself, after every check of the report.
	e.exec(`CREATE TEMP TRIGGER profile_goes BEFORE INSERT ON recording_watch_time
		BEGIN DELETE FROM profiles WHERE id = NEW.profile_id; END`)
	err := e.report(s, sid, 1, 4000, 5000)
	if !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("report after the deletion: %v, want not found", err)
	}
	if p, _ := e.svc.ActiveStreams(pSecond, 1); p != 0 {
		t.Errorf("%d playbacks of the deleted profile, want none", p)
	}
	if log := out.String(); strings.Contains(log, "FOREIGN KEY") || !strings.Contains(log, `error_class="foreign key"`) {
		t.Errorf("log %q, want the class only", log)
	}
}

// H-7: Stop cancels a probe under way and waits for a credit under way; after it nothing of the
// playback writes: the probe stays unstored and a later report finds nothing.
func TestPlaybackStopCancelsAndWaits(t *testing.T) {
	e := newPlayEnv(t)
	probing, credit, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	e.svc.prober = func(ctx context.Context, _ string, _ []byte) (transcode.Probe, error) {
		close(probing)
		<-ctx.Done()
		return transcode.Probe{}, ctx.Err()
	}
	probed, _ := e.recorded(1, model.RecordingCompleted, 8)
	known, _ := e.recorded(2, model.RecordingCompleted, 8)
	e.exec(`UPDATE recordings SET probe = '{"format":{"name":"mpegts"},"streams":[{"index":0,"type":"video","codec":"h264","width":1280,"height":720,"pixFmt":"yuv420p"},{"index":1,"type":"audio","codec":"aac","channels":2}]}' WHERE public_id = ?`, known)
	s := login(pPrimary, 1)
	sid := e.mustStart(s, known).SessionID
	e.advance(5 * time.Second)
	e.svc.creditHook = func() error {
		close(credit)
		<-release
		return nil
	}
	reported := make(chan error, 1)
	go func() { reported <- e.report(s, sid, 1, 4000, 5000) }()
	<-credit
	started := make(chan error, 1)
	go func() {
		_, err := e.start(login(pPrimary, 2), probed, appCaps)
		started <- err
	}()
	<-probing
	stopped := make(chan struct{})
	go func() {
		e.svc.Stop()
		close(stopped)
	}()
	if err := <-started; err == nil {
		t.Error("a start whose probe Stop cancelled went on")
	}
	select {
	case <-stopped:
		t.Fatal("Stop returned while a credit was under way")
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	<-stopped
	if err := <-reported; err != nil {
		t.Errorf("the credit under way: %v", err)
	}
	if n := e.count(`SELECT count(*) FROM recordings WHERE public_id = ? AND probe IS NOT NULL`, probed); n != 0 {
		t.Error("the cancelled probe was stored")
	}
	e.svc.creditHook = nil
	if err := e.report(s, sid, 2, 4000, 5000); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("a report after Stop: %v, want not found", err)
	}
}

// R-1: the bit rate of a large recording: 4 GiB in 3600 s is about 9.54 Mbit/s and positive, beyond
// the bound of int64 the product bytes·8·10⁹ had; a profile with a limit of 5000 kbit/s does not get
// the form Original.
func TestPlaybackBitrateLargeRecording(t *testing.T) {
	ps := &playSession{pieces: []piece{{start: 0, end: 4 << 30, at: 0, dur: time.Hour}}}
	got := ps.bitrate(recordingq.Recording{})
	if want := int64(4<<30) * 8 / 3600; got < want-1000 || got > want+1000 {
		t.Errorf("bit rate of 4 GiB in an hour: %d, want about %d", got, want)
	}
	row := recordingq.Recording{Bytes: 4 << 30, DurationMs: 3_600_000}
	if got := (&playSession{}).bitrate(row); got < 9_000_000 || got > 10_000_000 {
		t.Errorf("bit rate from the row: %d, want about 9.54 Mbit/s", got)
	}

	probe := transcode.Probe{Format: transcode.Format{Name: "mpegts", BitRate: got}, Streams: []transcode.Stream{
		{Index: 0, Type: "video", Codec: "h264", Width: 1280, Height: 720, PixFmt: "yuv420p"},
		{Index: 1, Type: "audio", Codec: "aac", Channels: 2}}}
	if d := playback.DecideRecording(probe, appCaps, model.PlaybackLimits{MaxBitrateKbps: 5000}, transcode.Capabilities{}); d.Mode == playback.ModeDirect {
		t.Error("9.54 Mbit/s against a limit of 5000 kbit/s got the form Original")
	}
}

// R-3: a recording with a gap as long as its data (50 %). The writer goes on with the recording time
// across the seam without the gap (the entry after it carries the gap in Gap, its Time continues,
// writer.go fileWriter.base), so the measured bit rate is that of the data, not half of it.
func TestPlaybackBitrateWithAGap(t *testing.T) {
	const perSecond = 125_000 // 1 Mbit/s
	var entries []recstore.IndexEntry
	for i := range 41 {
		e := recstore.IndexEntry{Offset: int64(i) * perSecond, Time: time.Duration(i) * time.Second, Kind: 1}
		if i == 20 {
			e.Seam, e.Gap = true, 20*time.Second // 20 s of data, 20 s missing, 20 s of data
		}
		entries = append(entries, e)
	}
	ps := &playSession{pieces: pieces(entries)}
	if got := ps.bitrate(recordingq.Recording{}); got < 990_000 || got > 1_010_000 {
		t.Errorf("bit rate with a gap of 50 %%: %d, want about 1 Mbit/s", got)
	}
}

// R-2: cutting the index of a long recording at once costs memory linear in its entries: 50 000
// entry points one second apart (about 14 hours) allocate less than three times their size, where a
// copy of the rest at every cut allocated about the square.
func TestCutterLinear(t *testing.T) {
	const n = 50_000
	entries := make([]recstore.IndexEntry, n)
	for i := range entries {
		entries[i] = recstore.IndexEntry{Offset: int64(i) * 1880, Time: time.Duration(i) * time.Second, Kind: 1}
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	var c cutter
	out := c.add(entries, false)
	out = append(out, c.finish(n*1880, 0)...)
	runtime.ReadMemStats(&after)
	if len(out) < n/5 {
		t.Fatalf("%d segments of %d entries", len(out), n)
	}
	bound := 3 * n * uint64(unsafe.Sizeof(recstore.IndexEntry{}))
	if got := after.TotalAlloc - before.TotalAlloc; got > bound {
		t.Errorf("cutting %d entries allocated %d bytes, want under %d", n, got, bound)
	}
}

// R-8: the probe runs with a context of the service. The client that began it goes away; a second
// start that waits for the probe still gets the form, and the first one only stops waiting.
func TestPlaybackProbeOutlivesItsClient(t *testing.T) {
	e := newPlayEnv(t)
	good := e.svc.prober
	entered, release := make(chan struct{}), make(chan struct{})
	e.svc.prober = func(ctx context.Context, root string, data []byte) (transcode.Probe, error) {
		close(entered)
		<-release
		if err := ctx.Err(); err != nil {
			return transcode.Probe{}, err
		}
		return good(ctx, root, data)
	}
	waits := make(chan struct{})
	e.svc.probeWaits = func() { close(waits) }
	id, _ := e.recorded(1, model.RecordingCompleted, 8)
	ctx, cancel := context.WithCancel(e.ctx)
	first := make(chan error, 1)
	go func() {
		_, err := e.svc.StartPlayback(ctx, nil, login(pPrimary, 1), id, model.RecordingPlayInput{Capabilities: appCaps})
		first <- err
	}()
	<-entered
	second := make(chan error, 1)
	go func() {
		_, err := e.start(login(pPrimary, 2), id, appCaps)
		second <- err
	}()
	<-waits
	cancel()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Errorf("the client that went away: %v, want its own cancel", err)
	}
	close(release)
	if err := <-second; err != nil {
		t.Errorf("the start that waited for the probe: %v, want the form Original", err)
	}
}

// R-4: a failed probe is forgotten when the recording is deleted, and a remembered failure that
// has expired goes when a new one is remembered (no timer).
func TestPlaybackProbeFailuresDoNotGrow(t *testing.T) {
	e := newPlayEnv(t)
	e.svc.prober = func(context.Context, string, []byte) (transcode.Probe, error) {
		return transcode.Probe{}, errors.New("ffprobe: exit status 1")
	}
	a, _ := e.recorded(1, model.RecordingCompleted, 8)
	b, _ := e.recorded(2, model.RecordingCompleted, 8)
	s := login(pPrimary, 1)
	if _, err := e.start(s, a, appCaps); !errors.Is(err, model.ErrRecordingNotPlayable) {
		t.Fatal(err)
	}
	failed := func(id string) bool {
		e.svc.probeMu.Lock()
		defer e.svc.probeMu.Unlock()
		_, ok := e.svc.probeFailed[e.row(id).id]
		return ok
	}
	if !failed(a) {
		t.Fatal("the failure of a is not remembered")
	}
	e.advance(probeRetry + time.Second)
	if _, err := e.start(s, b, appCaps); !errors.Is(err, model.ErrRecordingNotPlayable) {
		t.Fatal(err)
	}
	if failed(a) || !failed(b) {
		t.Errorf("after a new failure: a %v (expired), b %v", failed(a), failed(b))
	}
	e.svc.endRecordingPlayback(e.row(b).id)
	if failed(b) {
		t.Error("the failure of a deleted recording stays")
	}
}

// P-1: a start that leaves between its registration and its admission in an unexpected way (here a
// panic in the count of the streams) leaves no playback behind that would count as a stream.
func TestPlaybackRegistrationGoesOnEveryWayOut(t *testing.T) {
	e := newPlayEnv(t)
	id, _ := e.recorded(1, model.RecordingCompleted, 8)
	s := login(pPrimary, 1)
	s.Profile.Effective.MaxStreams = 1
	e.extra = func(int64, int64) (int, int) { panic("count") }
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the start did not panic")
			}
		}()
		_, _ = e.start(s, id, appCaps)
	}()
	e.extra = nil
	if n := e.playCount(); n != 0 {
		t.Errorf("%d playbacks after a start that panicked", n)
	}
	if _, err := e.start(s, id, appCaps); err != nil {
		t.Errorf("the next start: %v", err)
	}
}

// P-3: a probe that still runs when its recording is deleted does not remember its failure after the
// deletion.
func TestPlaybackProbeFailureAfterDeletion(t *testing.T) {
	e := newPlayEnv(t)
	entered, release := make(chan struct{}), make(chan struct{})
	e.svc.prober = func(context.Context, string, []byte) (transcode.Probe, error) {
		close(entered)
		<-release
		return transcode.Probe{}, errors.New("ffprobe: exit status 1")
	}
	id, _ := e.recorded(1, model.RecordingCompleted, 8)
	row := int64(e.count(`SELECT id FROM recordings WHERE public_id = ?`, id))
	done := make(chan error, 1)
	go func() {
		_, err := e.start(login(pPrimary, 1), id, appCaps)
		done <- err
	}()
	<-entered
	e.svc.endRecordingPlayback(row)
	close(release)
	if err := <-done; err == nil {
		t.Fatal("a failed probe gave a playback")
	}
	e.svc.probeMu.Lock()
	_, kept := e.svc.probeFailed[row]
	e.svc.probeMu.Unlock()
	if kept {
		t.Error("the failure of a deleted recording's probe is remembered")
	}
}
