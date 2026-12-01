//go:build livetest

package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
)

// The private recordings from end to end against the source simulator (concept 28 stage 5, P12;
// Marco's list of 18 4.8 at the HTTP of the contract, plan of stage 5 section 12): the server as
// main wires it (newLiveServices with the recordings), the location «Aufnahmen» on the further
// mounted folder of the test, the channels of livesim. Runs with
// `go test -tags livetest ./internal/api -run RecordingsSim`.

// newSimRecordings is newSimLive with the services of stages 4 and 5, the rights «Live-TV» and
// «Aufnahmen» for P18 and «Live-TV» for PX, and the location «Aufnahmen» set up.
func newSimRecordings(t *testing.T) *simLive {
	t.Helper()
	s := newSimLiveWith(t, func(o *liveOptions) {
		o.timeshift = &timeshift.Options{PieceDuration: 2 * time.Second, Tick: 50 * time.Millisecond, OrphanTick: time.Hour}
		o.recordings = true
	})
	for _, q := range []string{`UPDATE accounts SET can_live_tv = 1, can_live_record = 1 WHERE id = ?`,
		`UPDATE profiles SET can_live_tv = 1, can_live_record = 1 WHERE id IN (?, ?)`} {
		args := []any{s.pf.f.Account.ID}
		if strings.Contains(q, "profiles") {
			args = []any{s.pf.f.P18.ID, s.pf.f.PX.ID}
		}
		if _, err := s.pf.f.DB.Write.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.ls.recStorage.SetLocation(context.Background(), s.ls.storageOther, ""); err != nil {
		t.Fatalf("set the location «Aufnahmen»: %v", err)
	}
	o := s.pf.opts
	o.Live, o.LiveAdmin = s.ls.api()
	s.ls.wireManage(&o)
	s.ls.wireTimeshift(&o)
	s.ls.wireRecordings(&o)
	s.h = NewHandler(o)
	return s
}

// recording reads a recording as token.
func (s *simLive) recording(t *testing.T, token, id string) (gen.LiveRecording, int) {
	t.Helper()
	rec := send(t, s.h, http.MethodGet, BasePath+"/live/recordings/"+id, token, "", nil)
	var r gen.LiveRecording
	if rec.Code == http.StatusOK {
		decode(t, rec, &r)
	}
	return r, rec.Code
}

// waitRecording waits up to within until cond holds for the recording.
func (s *simLive) waitRecording(t *testing.T, id string, within time.Duration, what string, cond func(gen.LiveRecording) bool) gen.LiveRecording {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		r, code := s.recording(t, "p18", id)
		if code == http.StatusOK && cond(r) {
			return r
		}
		if time.Now().After(deadline) {
			t.Fatalf("recording %s: %s not within %v (state %s, bytes %d, code %d)", id, what, within, r.State, deref(r.Bytes), code)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// Marco's list (18 4.8) from end to end, as far as one machine shows it: (1) an appointment records
// on its own, without a request of its profile, in original quality (the bytes of the source as TS
// parts); an instant recording runs and cannot be deleted before it stops (409 running); the
// recording plays as a live session with the recording as its source (VOD list with ENDLIST,
// segments as TS); (4)/(7) with a full quota the next instant recording is refused (507
// live_quota_full) and nothing is deleted; the deletion ends the session that plays it (410) and the
// purge removes the files; (10) a PIN the primary profile replaces ends the live playback of that
// profile within 10 s.
func TestLiveRecordingsSim(t *testing.T) {
	s := newSimRecordings(t)
	ctx := context.Background()

	// An instant recording on channel 2 records at the live edge (E-28-37 (a)).
	rec := send(t, s.h, http.MethodPost, BasePath+"/live/recordings", "p18",
		fmt.Sprintf(`{"kind":"instant","channelId":%d,"until":"until_stopped"}`, s.ch2), nil)
	var created gen.LiveRecordingCreated
	decode(t, rec, &created)
	if rec.Code != http.StatusCreated || created.Recording.Kind != gen.LiveRecordingKindInstant {
		t.Fatalf("instant recording: %d %s", rec.Code, rec.Body.String())
	}
	instant := created.Recording.Id
	s.waitRecording(t, instant, 30*time.Second, "bytes of the instant recording", func(r gen.LiveRecording) bool {
		return r.State == gen.LiveRecordingStateRecording && deref(r.Bytes) > 0
	})
	rec = send(t, s.h, http.MethodDelete, BasePath+"/live/recordings/"+instant, "p18", "", nil)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"reason":"running"`) {
		t.Errorf("delete of a running recording: %d %s, want 409 running", rec.Code, rec.Body.String())
	}

	// (1) An appointment that begins in a few seconds records on its own: no request of P18 until it
	// has ended (the planner of the server, 11 3.1).
	start := time.Now().Add(3 * time.Second).Truncate(time.Second)
	rec = send(t, s.h, http.MethodPost, BasePath+"/live/recordings", "p18", fmt.Sprintf(
		`{"kind":"manual","channelId":%d,"start":%d,"end":%d,"name":"Testsendung Alpha"}`, s.ch1, start.UnixMilli(),
		start.Add(12*time.Second).UnixMilli()), nil)
	decode(t, rec, &created)
	if rec.Code != http.StatusCreated || created.Recording.State != gen.LiveRecordingStateScheduled {
		t.Fatalf("appointment: %d %s", rec.Code, rec.Body.String())
	}
	planned := created.Recording.Id
	time.Sleep(time.Until(start.Add(20 * time.Second)))
	done := s.waitRecording(t, planned, 30*time.Second, "the end of the appointment", func(r gen.LiveRecording) bool {
		return r.State == gen.LiveRecordingStateCompleted || r.State == gen.LiveRecordingStateIncomplete
	})
	if deref(done.Bytes) == 0 || !done.Actions.Play {
		t.Fatalf("recorded appointment %+v, want bytes and play", done)
	}
	folder := filepath.Join(s.ls.storageOther, planned)
	parts, err := filepath.Glob(filepath.Join(folder, "*.ts"))
	if err != nil || len(parts) == 0 {
		t.Fatalf("parts of %s: %v %v", planned, parts, err)
	}
	first, err := os.ReadFile(parts[0])
	if err != nil || len(first) < 188 || first[0] != 0x47 || len(first)%188 != 0 {
		t.Errorf("part %s: %d bytes, want whole TS packets (original quality, AK-L-014)", parts[0], len(first))
	}

	// The recording plays as a live session (08 3.4): a finished VOD list with segments of the parts.
	rec = send(t, s.h, http.MethodPost, BasePath+"/live/sessions", "p18",
		`{"recordingId":"`+planned+`","capabilities":{"video":["h264"],"audio":["aac"],"hls":"mse"}}`, nil)
	var ls gen.LiveSession
	decode(t, rec, &ls)
	if rec.Code != http.StatusCreated || ls.Kind != gen.LiveSessionKindRecording || ls.Recording == nil || ls.Recording.Id != planned {
		t.Fatalf("session of the recording: %d %s", rec.Code, rec.Body.String())
	}
	u, _ := url.Parse(ls.PlaylistUrl)
	lt := url.QueryEscape(u.Query().Get("lt"))
	base := BasePath + "/live/play/" + ls.Id + "/" + fmt.Sprint(ls.Tune) + "/"
	var media string
	tsWait(t, 20*time.Second, "the list of the recording", func() bool {
		r := sendPlain(t, s.h, base+"media.m3u8?lt="+lt, nil)
		media = r.Body.String()
		return r.Code == http.StatusOK && strings.Contains(media, "#EXT-X-ENDLIST")
	})
	segs := segments(media)
	if len(segs) == 0 || !strings.Contains(media, "#EXT-X-PLAYLIST-TYPE:VOD") {
		t.Fatalf("list of the recording:\n%s", media)
	}
	seg := sendPlain(t, s.h, base+segs[0], nil) // the URI carries lt
	if seg.Code != http.StatusOK || seg.Body.Len() == 0 || seg.Body.Bytes()[0] != 0x47 {
		t.Errorf("first segment %s: %d, %d bytes", segs[0], seg.Code, seg.Body.Len())
	}

	// The instant recording stops and is finished (fertig, 11 2.2).
	rec = send(t, s.h, http.MethodPost, BasePath+"/live/recordings/"+instant+"/stop", "p18", "", nil)
	var stopped gen.LiveRecording
	decode(t, rec, &stopped)
	if rec.Code != http.StatusOK || stopped.State != gen.LiveRecordingStateCompleted || deref(stopped.Bytes) == 0 {
		t.Errorf("stop: %d %s", rec.Code, rec.Body.String())
	}

	// (4), (7) The quota of the account is full: the next instant recording is refused at once, and
	// nothing is deleted for it (E-28-46 (a), E-4).
	if _, err := s.pf.f.DB.Write.Exec(`UPDATE accounts SET live_quota_bytes = 1 WHERE id = ?`, s.pf.f.Account.ID); err != nil {
		t.Fatal(err)
	}
	rec = send(t, s.h, http.MethodPost, BasePath+"/live/recordings", "p18",
		fmt.Sprintf(`{"kind":"instant","channelId":%d,"until":"until_stopped"}`, s.ch2), nil)
	if rec.Code != http.StatusInsufficientStorage || problemCode(t, rec) != "live_quota_full" {
		t.Errorf("instant recording with a full quota: %d %s, want 507 live_quota_full", rec.Code, rec.Body.String())
	}
	for _, id := range []string{instant, planned} {
		if _, code := s.recording(t, "p18", id); code != http.StatusOK {
			t.Errorf("recording %s after the refusal: %d, want it kept", id, code)
		}
	}

	// The deletion ends the session that plays the recording (SM-36, 410), the purge removes its
	// files under the marker of the location.
	if rec := send(t, s.h, http.MethodDelete, BasePath+"/live/recordings/"+planned, "p18", "", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	if by := endedBy(t, s.pf, ls.Id, 10*time.Second); by != "revoked" {
		t.Errorf("the session of the deleted recording ended by %s, want revoked (Z-22)", by)
	}
	if rec := send(t, s.h, http.MethodPost, BasePath+"/live/sessions/"+ls.Id+"/heartbeat", "p18", `{"playing":true}`, nil); rec.Code != http.StatusGone {
		t.Errorf("heartbeat after the deletion: %d, want 410", rec.Code)
	}
	if _, err := s.ls.recordings.Purge(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Errorf("the folder of the deleted recording stays: %v", err)
	}

	// (10) The PIN of PX (no age limit): the first PIN ends nothing (NF-5); the primary profile replaces
	// it and the live playback of PX ends within 10 s, ended_by revoked (Z-21, Z-22).
	if rec := send(t, s.h, http.MethodPut, fmt.Sprintf("%s/profiles/%d/pin", BasePath, s.pf.f.PX.ID), "p18", `{"pin":"1357"}`, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("first PIN of PX: %d %s", rec.Code, rec.Body.String())
	}
	rec = send(t, s.h, http.MethodPost, BasePath+"/live/sessions", "px", fmt.Sprintf(`{"channelId":%d,"capabilities":`+
		`{"video":["h264"],"audio":["aac"],"hls":"mse"}}`, s.ch1), nil)
	var px gen.LiveSession
	decode(t, rec, &px)
	if rec.Code != http.StatusCreated {
		t.Fatalf("live session of PX: %d %s", rec.Code, rec.Body.String())
	}
	s.waitLive(t, px, "px")
	replaced := time.Now()
	if rec := send(t, s.h, http.MethodPut, fmt.Sprintf("%s/profiles/%d/pin", BasePath, s.pf.f.PX.ID), "p18", `{"pin":"2468"}`, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("replaced PIN of PX: %d %s", rec.Code, rec.Body.String())
	}
	if by := endedBy(t, s.pf, px.Id, 10*time.Second); by != "revoked" {
		t.Errorf("the live session of PX ended by %s, want revoked", by)
	}
	if d := time.Since(replaced); d > 10*time.Second {
		t.Errorf("the live session of PX ended after %v, want at most 10 s", d)
	}
	var bell int
	if err := s.pf.f.DB.Read.QueryRow(`SELECT count(*) FROM notifications WHERE profile_id = ? AND kind = 'profile_pin_changed'`,
		s.pf.f.PX.ID).Scan(&bell); err != nil || bell != 1 {
		t.Errorf("bell entries profile_pin_changed of PX: %d %v, want 1", bell, err)
	}
}
