package recording

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// The form Wandlung (package 5c) in the session service of the recordings, with a fake transcoder:
// the transcoder itself and ffmpeg are tested in package transcode.

// fakeConverter records the transcode sessions the recordings start and stop.
type fakeConverter struct {
	mu   sync.Mutex
	caps transcode.Capabilities
	busy bool // StartRecording answers transcode.ErrBusy
	// extendErr is what the sessions' Extend answers.
	extendErr error
	stopWait  chan struct{} // Stop waits for it when set
	sessions  map[string]*fakeConversion
	stopped   []string
}

type fakeConversion struct {
	id    string
	probe transcode.Probe
	plan  transcode.Plan
	feed  transcode.Feeder
	start int
	mu    sync.Mutex
	segs  []transcode.RecordingSegment // handed by Extend
	ended bool
	// extendErr is what Extend answers.
	extendErr error
}

func (f *fakeConverter) Capabilities() transcode.Capabilities { return f.caps }

func (f *fakeConverter) StartRecording(_ context.Context, id string, probe transcode.Probe, plan transcode.Plan, feed transcode.Feeder,
	ended bool, start int) (Conversion, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.busy {
		return nil, transcode.ErrBusy
	}
	if f.sessions == nil {
		f.sessions = map[string]*fakeConversion{}
	}
	c := &fakeConversion{id: id, probe: probe, plan: plan, feed: feed, start: start, ended: ended, extendErr: f.extendErr}
	f.sessions[id] = c
	return c, nil
}

func (f *fakeConverter) Stop(id string) {
	f.mu.Lock()
	wait := f.stopWait
	f.mu.Unlock()
	if wait != nil {
		<-wait
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = append(f.stopped, id)
}

func (f *fakeConverter) started() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sessions)
}

// only returns the one session started.
func (f *fakeConverter) only(t *testing.T) *fakeConversion {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sessions) != 1 {
		t.Fatalf("%d transcode sessions, want 1", len(f.sessions))
	}
	for _, c := range f.sessions {
		return c
	}
	return nil
}

// waitStopped waits until the transcode session id was stopped.
func (f *fakeConverter) waitStopped(t *testing.T, id string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		f.mu.Lock()
		ok := slices.Contains(f.stopped, id)
		f.mu.Unlock()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("transcode session not stopped")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (c *fakeConversion) Extend(segs []transcode.RecordingSegment, ended bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.extendErr != nil {
		return c.extendErr
	}
	c.segs = append(c.segs, segs...)
	c.ended = ended
	return nil
}

func (c *fakeConversion) Sections() int {
	n := 1
	for i := range c.plan.Segments {
		if i > 0 && c.plan.Pieces[i].Section != c.plan.Pieces[i-1].Section {
			n++
		}
	}
	return n
}

func (c *fakeConversion) RecordingPlaylist(initURL func(int) string, segmentURL func(int) string) []byte {
	return []byte("#EXTM3U\n#EXT-X-MAP:URI=\"" + initURL(0) + "\"\n" + segmentURL(0) + "\n")
}

func (c *fakeConversion) OpenSectionInit(_ context.Context, k int) (io.ReadSeekCloser, error) {
	return nopSeekCloser{bytes.NewReader([]byte("init" + strconv.Itoa(k)))}, nil
}

// OpenSegment hands the bytes the feeder gives for the segment.
func (c *fakeConversion) OpenSegment(ctx context.Context, i int) (io.ReadSeekCloser, error) {
	if i >= len(c.plan.Pieces) {
		return nil, transcode.ErrNoSegment
	}
	p := c.plan.Pieces[i]
	rc, err := c.feed(ctx, p.Offset, p.End-p.Offset)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	b, err := io.ReadAll(rc)
	if err != nil {
		return nil, err
	}
	return nopSeekCloser{bytes.NewReader(b)}, nil
}

type nopSeekCloser struct{ *bytes.Reader }

func (nopSeekCloser) Close() error { return nil }

// browserCaps is a browser: MSE, H.264 and AAC in MP4, no MPEG-TS.
var browserCaps = &model.PlaybackCapabilities{Containers: []string{"mp4"}, Video: []string{"h264"}, Audio: []string{"aac"}, HLS: "mse"}

// getInit fetches the head of section k.
func (e *playEnv) getInit(s model.Session, sid string, k int64) (*httptest.ResponseRecorder, error) {
	w := httptest.NewRecorder()
	err := e.svc.ServeInit(w, httptest.NewRequest(http.MethodGet, "/x", nil), s, sid, k)
	return w, err
}

// TestConversionForADeviceWithoutTS (H-10, 11.2): a browser gets the form Wandlung on the
// library's transcoder with the host's capabilities; the transcode session has an id of its own,
// starts at the segment of the position, gets the segments of the index and the bytes of the file
// through the store; playlist, head and segments come from it as fMP4, not cached.
func TestConversionForADeviceWithoutTS(t *testing.T) {
	e := newPlayEnv(t)
	fc := &fakeConverter{caps: transcode.Capabilities{Backend: transcode.BackendVAAPI}}
	e.svc.conv = fc
	id, dir := e.recorded(1, model.RecordingCompleted, 12, 6)
	s := login(pPrimary, 1)
	out, err := e.start(s, id, browserCaps)
	if err != nil || out.Form != model.RecordingFormConversion {
		t.Fatalf("browser: %+v, %v", out, err)
	}
	c := fc.only(t)
	if c.id == out.SessionID || len(c.id) != 32 {
		t.Errorf("transcode session id %q: want a random one of its own", c.id)
	}
	if c.plan.Target.Mode != transcode.ModeRemux || !c.plan.Target.VideoCopy || c.start != 0 || !c.ended {
		t.Errorf("plan %+v start %d ended %v", c.plan.Target, c.start, c.ended)
	}
	if n := len(c.plan.Segments); n == 0 || c.plan.Segments[0].Start != 0 || c.plan.Pieces[n-1].Section != 1 {
		t.Errorf("plan segments %v pieces %v: want the index's segments from 0 with a section at the seam", c.plan.Segments, c.plan.Pieces)
	}
	pl := e.playlist(s, out.SessionID)
	if !strings.Contains(pl, `#EXT-X-MAP:URI="init/0"`) || !strings.Contains(pl, "\nseg/0\n") {
		t.Errorf("playlist:\n%s", pl)
	}
	w, err := e.getInit(s, out.SessionID, 0)
	if err != nil || w.Body.String() != "init0" || w.Header().Get("Content-Type") != "video/mp4" || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("init: %v %q %v", err, w.Body.String(), w.Header())
	}
	if _, err := e.getInit(s, out.SessionID, 2); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("a section the plan does not have: %v", err)
	}
	code, body, err := e.get(s, out.SessionID, 1)
	file := readRecording(t, dir)
	p := c.plan.Pieces[1]
	if err != nil || code != http.StatusOK || !bytes.Equal(body, file[p.Offset:p.End]) {
		t.Errorf("segment 1: %d %v, %d bytes, want the bytes of the file the transcoder was fed", code, err, len(body))
	}
	// Original's playbacks have no head.
	orig := e.mustStart(login(pPrimary, 2), id)
	if _, err := e.getInit(login(pPrimary, 2), orig.SessionID, 0); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("head of the form Original: %v", err)
	}
	// H-10: a device without HLS gets the form Wandlung, even with MPEG-TS.
	noHLS := &model.PlaybackCapabilities{Containers: []string{"mp4", "ts"}, Video: []string{"h264"}, Audio: []string{"aac"}, HLS: "none"}
	if out, err := e.start(login(pPrimary, 3), id, noHLS); err != nil || out.Form != model.RecordingFormConversion {
		t.Errorf("hls none: %+v, %v", out, err)
	}
}

// readRecording reads the file of the recording in dir.
func readRecording(t *testing.T, dir string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, recstore.FileName))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestConversionProfileLimits: the limits of the profile go into the decision and the plan: a
// height limit transcodes within it, an unknown bit rate under a bit-rate limit transcodes, and
// the position of the profile picks the starting segment.
func TestConversionProfileLimits(t *testing.T) {
	e := newPlayEnv(t)
	fc := &fakeConverter{}
	e.svc.conv = fc
	id, _ := e.recorded(1, model.RecordingCompleted, 20)
	s := login(pPrimary, 1)
	s.Profile.Effective.MaxHeight = 480
	out, err := e.start(s, id, appCaps)
	if err != nil || out.Form != model.RecordingFormConversion {
		t.Fatalf("height limit: %+v %v", out, err)
	}
	c := fc.only(t)
	if c.plan.Target.Mode != transcode.ModeTranscode || c.plan.Height > 480 {
		t.Errorf("target %+v, height %d: want a transcode within 480 lines", c.plan.Target, c.plan.Height)
	}
	if err := e.report(s, out.SessionID, 1, 9500, 0); err != nil {
		t.Fatal(err)
	}
	e.svc.EndLoginPlayback(e.ctx, 1)
	fc.waitStopped(t, c.id)
	fc.sessions = nil
	again, err := e.start(s, id, appCaps)
	if err != nil {
		t.Fatal(err)
	}
	if c := fc.only(t); again.PositionMs != 9500 || c.start != 2 {
		t.Errorf("position %d, start segment %d: want 9500 and the segment that holds 9.5 s", again.PositionMs, c.start)
	}
}

// TestConversionBudget: refused by the transcoder's budget, the playback is gone again: it counts
// as no stream and has no session (no phantom stream).
func TestConversionBudget(t *testing.T) {
	e := newPlayEnv(t)
	e.svc.conv = &fakeConverter{busy: true}
	id, _ := e.recorded(1, model.RecordingCompleted, 8)
	s := login(pPrimary, 1)
	s.Profile.Effective.MaxStreams = 1
	if _, err := e.start(s, id, browserCaps); !errors.Is(err, model.ErrTranscodeBusy) {
		t.Fatalf("busy: %v, want transcode_busy", err)
	}
	if n := e.playCount(); n != 0 {
		t.Errorf("%d playbacks after a refused conversion", n)
	}
	if p, a := e.svc.ActiveStreams(pPrimary, 1); p != 0 || a != 0 {
		t.Errorf("a refused conversion counts: %d, %d", p, a)
	}
	// The stream is free: the form Original of the same profile starts.
	if _, err := e.start(s, id, appCaps); err != nil {
		t.Errorf("after the refusal: %v", err)
	}
}

// TestConversionEndsWithItsPlayback: the transcode session ends at every place the playback ends:
// its end, the end of its login, profile or account, the recording's deletion, a recording no
// longer seen, idle, the cap of a login, and Stop, which waits for it within its deadline.
func TestConversionEndsWithItsPlayback(t *testing.T) {
	e := newPlayEnv(t)
	fc := &fakeConverter{}
	e.svc.conv = fc
	id, _ := e.recorded(1, model.RecordingCompleted, 8)
	s := login(pPrimary, 1)
	ends := []struct {
		name string
		end  func(sid string)
	}{
		{"end", func(sid string) { _ = e.svc.EndPlayback(e.ctx, s, sid) }},
		{"login", func(string) { e.svc.EndLoginPlayback(e.ctx, s.ID) }},
		{"profile", func(string) { e.svc.EndProfilePlayback(e.ctx, pPrimary) }},
		{"account", func(string) { e.svc.EndAccountPlayback(e.ctx, 1) }},
		{"deletion", func(string) {
			e.svc.endRecordingPlayback(int64(e.count(`SELECT id FROM recordings WHERE public_id = ?`, id)))
		}},
		{"idle", func(sid string) {
			e.advance(playIdle + time.Second)
			_, _, _ = e.get(s, sid, -1)
		}},
		{"no longer seen", func(sid string) {
			e.exec(`UPDATE recordings SET home_only = 1 WHERE public_id = ?`, id)
			e.live.mu.Lock()
			e.live.away = true
			e.live.mu.Unlock()
			_, _, _ = e.get(s, sid, -1)
			e.exec(`UPDATE recordings SET home_only = 0 WHERE public_id = ?`, id)
			e.live.mu.Lock()
			e.live.away = false
			e.live.mu.Unlock()
		}},
	}
	for _, c := range ends {
		before := fc.started()
		out, err := e.start(s, id, browserCaps)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		fc.mu.Lock()
		var cid string
		for k, v := range fc.sessions {
			if len(fc.sessions) == before+1 && !slices.Contains(fc.stopped, k) {
				cid = v.id
			}
		}
		fc.mu.Unlock()
		c.end(out.SessionID)
		fc.waitStopped(t, cid)
		if _, _, err := e.get(s, out.SessionID, 0); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("%s: a segment after the end: %v", c.name, err)
		}
	}
	// The cap of a login: the ninth start ends the oldest conversion.
	var first string
	for i := range maxPlaysPerLogin + 1 {
		if _, err := e.start(s, id, browserCaps); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			fc.mu.Lock()
			for k := range fc.sessions {
				if !slices.Contains(fc.stopped, k) {
					first = k
				}
			}
			fc.mu.Unlock()
		}
	}
	fc.waitStopped(t, first)
	// Stop: the stops of the transcode sessions under way hold it up to its deadline.
	release := make(chan struct{})
	fc.mu.Lock()
	fc.stopWait = release
	fc.mu.Unlock()
	stopped := make(chan struct{})
	go func() {
		e.svc.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
		t.Fatal("Stop returned while a transcode session was still stopping")
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	<-stopped
	if n := e.playCount(); n != 0 {
		t.Errorf("%d playbacks after Stop", n)
	}
}

// TestConversionGrows (11.3): the transcode session of a running recording learns the segments the
// index closes later, and the end when the recording ends; every request checks the playback again
// (the duty to report holds for heads as for segments).
func TestConversionGrows(t *testing.T) {
	e := newPlayEnv(t)
	fc := &fakeConverter{}
	e.svc.conv = fc
	id, _ := e.recorded(1, model.RecordingRunning, 8)
	s := login(pPrimary, 1)
	out, err := e.start(s, id, browserCaps)
	if err != nil {
		t.Fatal(err)
	}
	c := fc.only(t)
	known := len(c.plan.Segments)
	if c.ended {
		t.Error("a running recording's session knows its end")
	}
	e.append(id, 8, 8)
	e.playlist(s, out.SessionID)
	c.mu.Lock()
	grown, ended := len(c.segs), c.ended
	if grown > 0 && c.segs[0].Offset != c.plan.Pieces[known-1].End {
		t.Errorf("first new segment at byte %d, want %d", c.segs[0].Offset, c.plan.Pieces[known-1].End)
	}
	c.mu.Unlock()
	if grown == 0 || ended {
		t.Errorf("after the index grew: %d new segments, ended %v", grown, ended)
	}
	e.exec(`UPDATE recordings SET state = 'completed', ended_at = ? WHERE public_id = ?`, e.now.UnixMilli(), id)
	e.playlist(s, out.SessionID)
	c.mu.Lock()
	ended = c.ended
	c.mu.Unlock()
	if !ended {
		t.Error("the session did not learn the end")
	}
	e.advance(reportWithin + time.Second)
	if _, err := e.getInit(s, out.SessionID, 0); !errors.Is(err, model.ErrProgressRequired) {
		t.Errorf("head without a report: %v", err)
	}
	if _, _, err := e.get(s, out.SessionID, 0); !errors.Is(err, model.ErrProgressRequired) {
		t.Errorf("segment without a report: %v", err)
	}
	if _, err := e.getInit(login(pSecond, 1), out.SessionID, 0); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("head for another profile: %v", err)
	}
}

// TestConversionSoundOfTheProfile (W-1): the form Wandlung plays the sound in the language of the
// profile, not the first track of the tables; the plan's target names its stream, whose PID the
// runs map (package transcode, TestRecordingPIDAfterTableChange).
func TestConversionSoundOfTheProfile(t *testing.T) {
	e := newPlayEnv(t)
	fc := &fakeConverter{}
	e.svc.conv = fc
	e.svc.prober = func(context.Context, string, []byte) (transcode.Probe, error) {
		return transcode.Probe{Format: transcode.Format{Name: "mpegts", BitRate: 4_000_000}, Streams: []transcode.Stream{
			{Index: 0, Type: "video", Codec: "h264", Width: 1280, Height: 720, PixFmt: "yuv420p", PID: 256},
			{Index: 1, Type: "audio", Codec: "aac", Channels: 2, Language: "fra", PID: 257},
			{Index: 2, Type: "audio", Codec: "aac", Channels: 2, Language: "deu", PID: 258}}}, nil
	}
	id, _ := e.recorded(1, model.RecordingCompleted, 8)
	s := login(pPrimary, 1)
	s.Profile.Prefs.AudioLanguages = []string{"de"}
	if out, err := e.start(s, id, browserCaps); err != nil || out.Form != model.RecordingFormConversion {
		t.Fatalf("browser: %+v, %v", out, err)
	}
	if c := fc.only(t); c.plan.Target.AudioStream != 2 {
		t.Errorf("sound %d, want stream 2 (deu)", c.plan.Target.AudioStream)
	}
}

// TestConversionPlanTakesEveryPiece (W-3): pieces of the form Original whose times overlap by the
// millisecond of a piece without length (an entry before a seam of the same time; two seams of the
// same time; the first entry with a seam as old as itself) make a plan with a segment for every
// piece.
func TestConversionPlanTakesEveryPiece(t *testing.T) {
	sec := time.Second
	for _, c := range []struct {
		name    string
		entries []recstore.IndexEntry
	}{
		{"two seams of the same time", []recstore.IndexEntry{
			{Offset: 0, Time: 0}, {Offset: 1000, Time: 4 * sec, Seam: true}, {Offset: 2000, Time: 4 * sec, Seam: true},
			{Offset: 3000, Time: 8 * sec}, {Offset: 4000, Time: 12 * sec}}},
		{"first entry with a seam as old as itself", []recstore.IndexEntry{
			{Offset: 0, Time: 0, Seam: true}, {Offset: 1000, Time: 0, Seam: true}, {Offset: 2000, Time: 4 * sec},
			{Offset: 3000, Time: 8 * sec}}},
	} {
		var cu cutter
		pieces := append(cu.add(c.entries, true), cu.finish(5000, 16*sec)...)
		plan, err := transcode.NewRecordingPlan(transcode.Probe{Streams: []transcode.Stream{{Index: 0, Type: "video", Codec: "h264"}}},
			transcode.Target{Mode: transcode.ModeRemux, VideoCopy: true, AudioStream: -1}, conversionSegments(pieces, pieces[0].at))
		if err != nil {
			t.Errorf("%s: pieces %+v: %v", c.name, pieces, err)
			continue
		}
		if len(plan.Segments) != len(pieces) {
			t.Errorf("%s: %d segments for %d pieces", c.name, len(plan.Segments), len(pieces))
		}
	}
}

// TestConversionEndsWhenItCannotGrow (W-3): a transcode session that does not take the segments
// the index closes later can never deliver them nor end its playlist: the playback ends, and the
// next request finds none.
func TestConversionEndsWhenItCannotGrow(t *testing.T) {
	e := newPlayEnv(t)
	fc := &fakeConverter{extendErr: errors.New("refused")}
	e.svc.conv = fc
	id, _ := e.recorded(1, model.RecordingRunning, 8)
	s := login(pPrimary, 1)
	out, err := e.start(s, id, browserCaps)
	if err != nil {
		t.Fatal(err)
	}
	c := fc.only(t)
	e.append(id, 8, 8)
	if err := e.svc.ServePlaylist(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil), s, out.SessionID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("playlist after a refused growth: %v, want not found", err)
	}
	fc.waitStopped(t, c.id)
	if _, _, err := e.get(s, out.SessionID, 0); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("segment after the playback ended: %v", err)
	}
	if n := e.playCount(); n != 0 {
		t.Errorf("%d playbacks after a refused growth", n)
	}
}

// TestConversionFeedReadsOnlyIndexedBytes (N-1 of the review of 5c): the transcoder prepares a
// run over one reader of the feed, read in order and at places within it. While the recording
// runs, the file holds bytes the index does not name yet: the reader of the plan's bytes never
// reaches them, neither in order nor at a place. After the recording's folder is gone the feed
// fails with ErrRecordingNotPlayable and names no path.
func TestConversionFeedReadsOnlyIndexedBytes(t *testing.T) {
	e := newPlayEnv(t)
	fc := &fakeConverter{}
	e.svc.conv = fc
	id, dir := e.recorded(1, model.RecordingRunning, 8)
	if _, err := e.start(login(pPrimary, 1), id, browserCaps); err != nil {
		t.Fatal(err)
	}
	c := fc.only(t)
	end := c.plan.Pieces[len(c.plan.Pieces)-1].End
	f, err := os.OpenFile(filepath.Join(dir, recstore.FileName), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(bytes.Repeat([]byte{0x47, 0xEE, 0, 0}, recstore.PacketSize/4*10)); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	file := readRecording(t, dir)
	if int64(len(file)) <= end {
		t.Fatalf("file %d bytes, indexed %d: no unindexed tail", len(file), end)
	}
	r, err := c.feed(e.ctx, 0, end)
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, recstore.PacketSize)
	if n, err := r.ReadAt(b, end-int64(len(b))); n != len(b) || (err != nil && !errors.Is(err, io.EOF)) || !bytes.Equal(b, file[end-int64(len(b)):end]) {
		t.Errorf("the last indexed packet at its place: %d, %v", n, err)
	}
	if n, err := r.ReadAt(b, end); n != 0 || !errors.Is(err, io.EOF) {
		t.Errorf("a read at the first unindexed byte: %d, %v; want 0, EOF", n, err)
	}
	if n, err := r.ReadAt(b, end-10); n != 10 || !errors.Is(err, io.EOF) {
		t.Errorf("a read across the indexed end: %d, %v; want 10, EOF", n, err)
	}
	all, err := io.ReadAll(r)
	if err != nil || !bytes.Equal(all, file[:end]) {
		t.Errorf("read in order: %d bytes, %v; want the %d indexed ones", len(all), err, end)
	}
	if err := r.Close(); err != nil {
		t.Error(err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if r, err := c.feed(e.ctx, 0, end); !errors.Is(err, model.ErrRecordingNotPlayable) || r != nil {
		t.Errorf("after the recording is gone: %v, want ErrRecordingNotPlayable", err)
	} else if strings.Contains(err.Error(), dir) {
		t.Errorf("the error names the path: %v", err)
	}
}
