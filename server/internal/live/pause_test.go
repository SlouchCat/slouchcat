package live

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/pause"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The pause over the server (concept 31 package 11, plan step K2; table «Fälle (12.2 neu)»).

// pauseEnv is a started service with a pause store in a temporary folder, the linger 0 (a
// reception without a viewer ends at once) and one channel of a list.
type pauseEnv struct {
	*env
	st  *pause.Store
	dir string
	ch  int64
}

func newPauseEnv(t *testing.T, opts ...Option) *pauseEnv {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "live-pause")
	st := pause.Open(pause.Config{Dir: dir, ConfigDir: filepath.Join(t.TempDir(), "config"), Budget: 1 << 30, Log: discardLog()}, nil)
	t.Cleanup(func() { _ = st.Close() })
	e := newEnv(t, false, append([]Option{WithPauseStore(st, nil)}, opts...)...)
	e.start()
	e.feed()
	zero := 0
	if _, err := e.s.UpdateSettings(t.Context(), model.LiveSettingsInput{LingerSeconds: &zero}); err != nil {
		t.Fatal(err)
	}
	return &pauseEnv{env: e, st: st, dir: dir, ch: e.insertChannels(model.LiveSourceList, 3, 2, 1)[0]}
}

// setPause calls setLivePause for the player.
func (e *env) setPause(session model.Session, channelID int64, player, state string) (model.LivePause, error) {
	r := httptest.NewRequestWithContext(e.t.Context(), http.MethodPost, "/api/v1/live/channels/"+strconv.FormatInt(channelID, 10)+"/pause", nil)
	r.RemoteAddr = "192.168.1.50:40000"
	if player != "" {
		r.Header.Set(playerHeader, player)
	}
	return e.s.SetPause(e.t.Context(), r, session, channelID, state)
}

// spools are the pause folders p-* in the store's folder.
func (e *pauseEnv) spools() []string {
	e.t.Helper()
	entries, err := os.ReadDir(e.dir)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []string
	for _, d := range entries {
		out = append(out, d.Name())
	}
	return out
}

func (e *pauseEnv) receptions() int {
	e.s.mu.Lock()
	defer e.s.mu.Unlock()
	return len(e.s.recs)
}

func (e *env) setPauseMax(d time.Duration) {
	e.s.pmu.Lock()
	e.s.pauseMax = d
	e.s.pmu.Unlock()
}

func pidOf(pkt []byte) uint16 { return uint16(pkt[1]&0x1f)<<8 | uint16(pkt[2]) }

// esPackets returns the packets of the two elementary streams of livetest.Stream in data.
func esPackets(t *testing.T, data []byte) [][]byte {
	t.Helper()
	if len(data)%livetest.PacketSize != 0 {
		t.Fatalf("%d bytes are no whole number of packets", len(data))
	}
	var out [][]byte
	for i := 0; i < len(data); i += livetest.PacketSize {
		pkt := data[i : i+livetest.PacketSize]
		if pkt[0] != 0x47 {
			t.Fatalf("packet %d without sync byte", i/livetest.PacketSize)
		}
		if pid := pidOf(pkt); pid == livetest.VideoPID || pid == livetest.AudioPID {
			out = append(out, pkt)
		}
	}
	return out
}

// checkContinuity fails at the first packet of an elementary stream whose continuity counter does
// not follow its predecessor: a lost or repeated packet (the number of the ring's packets is not
// on the wire; the counter is).
func checkContinuity(t *testing.T, data []byte) int {
	t.Helper()
	last := map[uint16]int{}
	pkts := esPackets(t, data)
	for i, pkt := range pkts {
		if pkt[3]&0x10 == 0 { // no payload: the counter stays
			continue
		}
		pid, cc := pidOf(pkt), int(pkt[3]&0x0f)
		if prev, ok := last[pid]; ok && cc != (prev+1)%16 {
			t.Fatalf("packet %d of PID %#x: counter %d after %d", i, pid, cc, prev)
		}
		last[pid] = cc
	}
	return len(pkts)
}

// onlyNull reports whether data holds only null packets.
func onlyNull(data []byte) bool {
	for i := 0; i+livetest.PacketSize <= len(data); i += livetest.PacketSize {
		if pidOf(data[i:]) != 0x1FFF {
			return false
		}
	}
	return len(data)%livetest.PacketSize == 0
}

// TestPauseResumeWithoutGap (D2, D3, D4): the pause starts after the last packet sent; while paused
// the device gets only null packets; after «playing» it gets the stored stream behind live, and
// the packets of both elementary streams follow each other without a gap. In the state live no
// file exists.
func TestPauseResumeWithoutGap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPauseEnv(t)
		viewer := viewerSession(1, 1, 10)
		f := e.fetch(viewer, e.ch, playerHeader, "phone")
		f.waitData(t)
		time.Sleep(2 * time.Second)
		if got := e.spools(); len(got) != 0 || e.st.Usage().Active != 0 {
			t.Fatalf("live wrote into the pause store: %v", got)
		}
		if got := f.d.Header().Get("X-Slouchcat-Live-Behind"); got != "0" {
			t.Fatalf("live behind header %q", got)
		}
		p, err := e.setPause(viewer, e.ch, "phone", model.LivePausePaused)
		if err != nil || p.State != model.LivePausePaused {
			t.Fatalf("pause: %+v %v", p, err)
		}
		before := len(f.d.bytes())
		time.Sleep(3 * time.Second)
		settle()
		during := f.d.bytes()[before:]
		if len(during) < 2*livetest.PacketSize || !onlyNull(during) {
			t.Fatalf("while paused the device got %d bytes, not only null packets", len(during))
		}
		if got := e.spools(); len(got) != 1 || !strings.HasPrefix(got[0], "p-") {
			t.Fatalf("pause folders %v", got)
		}
		if p, err := e.setPause(viewer, e.ch, "phone", model.LivePausePaused); err != nil || p.BehindSeconds < 3 || p.StoredSeconds < 2 {
			t.Fatalf("sign of life: %+v %v", p, err)
		}
		p, err = e.setPause(viewer, e.ch, "phone", model.LivePausePlaying)
		if err != nil || p.State != model.LivePauseBehind || p.BehindSeconds < 3 {
			t.Fatalf("play: %+v %v", p, err)
		}
		time.Sleep(4 * time.Second)
		settle()
		f.stop(t)
		all := f.d.bytes()
		if n := len(esPackets(t, all[before+len(during):])); n == 0 {
			t.Fatal("no stream after playing")
		}
		checkContinuity(t, all)
		// Playing in real time: four seconds of play brought about four seconds of the stream, not
		// all that was stored (D4).
		if p, _ := e.setPause(viewer, e.ch, "phone", model.LivePausePaused); p.BehindSeconds < 3 {
			t.Fatalf("behind %d s after playing in real time", p.BehindSeconds)
		}
	})
}

// TestPauseLive (D7): «live» ends the pause, the stream and the pause folder; the next fetch is
// live (header 0). A pause of the player on another channel ends when it fetches that channel.
func TestPauseLive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPauseEnv(t)
		viewer := viewerSession(1, 1, 10)
		f := e.fetch(viewer, e.ch, playerHeader, "phone")
		f.waitData(t)
		if _, err := e.setPause(viewer, e.ch, "phone", model.LivePausePaused); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		if p, err := e.setPause(viewer, e.ch, "phone", model.LivePauseLive); err != nil || p.State != model.LivePauseLive {
			t.Fatalf("live: %+v %v", p, err)
		}
		if err := <-f.done; err != nil {
			t.Fatalf("the stream of the pause: %v", err)
		}
		settle()
		if got := e.spools(); len(got) != 0 || e.st.Usage().Active != 0 || e.st.Usage().UsedBytes != 0 {
			t.Fatalf("after live: %v %+v", got, e.st.Usage())
		}
		f = e.fetch(viewer, e.ch, playerHeader, "phone")
		f.waitData(t)
		if got := f.d.Header().Get("X-Slouchcat-Live-Behind"); got != "0" {
			t.Fatalf("behind after live: %q", got)
		}

		// Another channel of the player.
		if _, err := e.setPause(viewer, e.ch, "phone", model.LivePausePaused); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		other := e.ch + 1
		g := e.fetch(viewer, other, playerHeader, "phone")
		g.waitData(t)
		settle()
		if got := e.spools(); len(got) != 0 || e.s.pauseOf(playerKey{1, "phone"}, e.ch) != nil {
			t.Fatalf("pause after another channel: %v", got)
		}
		g.stop(t)
	})
}

// TestPauseWithoutSignOfLife (D6, D7): a pause whose stream broke off lives 90 s without a sign of
// life; then it ends, its folder goes and its tap gives the reception back.
func TestPauseWithoutSignOfLife(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPauseEnv(t)
		e.seedViewer() // the recheck of every 60 s finds the session
		viewer := viewerSession(1, 1, 10)
		f := e.fetch(viewer, e.ch, playerHeader, "phone")
		f.waitData(t)
		if _, err := e.setPause(viewer, e.ch, "phone", model.LivePausePaused); err != nil {
			t.Fatal(err)
		}
		f.stop(t)
		time.Sleep(pauseBeat - 2*time.Second)
		settle()
		if len(e.spools()) != 1 || e.receptions() != 1 {
			t.Fatalf("before 90 s: %v, %d receptions (the tap holds one)", e.spools(), e.receptions())
		}
		time.Sleep(3 * time.Second)
		settle()
		if got := e.spools(); len(got) != 0 || e.receptions() != 0 || e.s.pauseOf(playerKey{1, "phone"}, e.ch) != nil {
			t.Fatalf("after 90 s: %v, %d receptions", got, e.receptions())
		}
	})
}

// TestPauseFull (D8): at the most minutes the store stops (end full), the reception is free, what
// it holds plays, then the stream ends cleanly and the next fetch is live.
func TestPauseFull(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPauseEnv(t)
		e.setPauseMax(3 * time.Second)
		viewer := viewerSession(1, 1, 10)
		f := e.fetch(viewer, e.ch, playerHeader, "phone")
		f.waitData(t)
		if _, err := e.setPause(viewer, e.ch, "phone", model.LivePausePaused); err != nil {
			t.Fatal(err)
		}
		time.Sleep(6 * time.Second)
		settle()
		p, err := e.setPause(viewer, e.ch, "phone", model.LivePausePaused)
		if err != nil || p.End != model.LivePauseEndFull || p.StoredSeconds > 4 {
			t.Fatalf("full: %+v %v", p, err)
		}
		if e.receptions() != 0 {
			t.Fatalf("%d receptions after the store stopped", e.receptions())
		}
		before := len(f.d.bytes())
		if _, err := e.setPause(viewer, e.ch, "phone", model.LivePausePlaying); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-f.done:
			if err != nil {
				t.Fatalf("played out: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the stream did not end after the store was played out")
		}
		if n := checkContinuity(t, f.d.bytes()[before:]); n == 0 {
			t.Fatal("nothing of the store played")
		}
		settle()
		if got := e.spools(); len(got) != 0 {
			t.Fatalf("folder after playing out: %v", got)
		}
		g := e.fetch(viewer, e.ch, playerHeader, "phone")
		g.waitData(t)
		if got := g.d.Header().Get("X-Slouchcat-Live-Behind"); got != "0" {
			t.Fatalf("behind after the pause: %q", got)
		}
	})
}

// TestPauseFullStanding (D8): a stopped pause that stands paused longer than its most minutes is
// dropped.
func TestPauseFullStanding(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPauseEnv(t)
		e.setPauseMax(2 * time.Second)
		viewer := viewerSession(1, 1, 10)
		f := e.fetch(viewer, e.ch, playerHeader, "phone")
		f.waitData(t)
		if _, err := e.setPause(viewer, e.ch, "phone", model.LivePausePaused); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Second)
		if p, _ := e.setPause(viewer, e.ch, "phone", model.LivePausePaused); p.End != model.LivePauseEndFull {
			t.Fatalf("not full: %+v", p)
		}
		time.Sleep(3 * time.Second)
		settle()
		if err := <-f.done; err != nil || len(e.spools()) != 0 {
			t.Fatalf("stale pause: %v, %v", err, e.spools())
		}
	})
}

// TestPauseNewGeneration (D9): a new generation during the pause ends the store at the seam (end
// source); what it holds still plays.
func TestPauseNewGeneration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPauseEnv(t)
		viewer := viewerSession(1, 1, 10)
		f := e.fetch(viewer, e.ch, playerHeader, "phone")
		f.waitData(t)
		if _, err := e.setPause(viewer, e.ch, "phone", model.LivePausePaused); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second)
		e.s.mu.Lock()
		rc := e.s.recs[e.ch]
		e.s.mu.Unlock()
		rc.newGeneration()
		settle()
		// While it is paused nothing reads the store. Once it plays, the whole of it is within
		// pauseLead: the stream may have played it out before «playing» answers.
		p, err := e.setPause(viewer, e.ch, "phone", model.LivePausePaused)
		if err != nil || p.End != model.LivePauseEndSource || p.StoredSeconds < 1 {
			t.Fatalf("seam: %+v %v", p, err)
		}
		before := len(f.d.bytes())
		p, err = e.setPause(viewer, e.ch, "phone", model.LivePausePlaying)
		if err != nil || p.State != model.LivePauseBehind || p.End != model.LivePauseEndSource {
			t.Fatalf("play: %+v %v", p, err)
		}
		select {
		case err := <-f.done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the stream did not end after the seam")
		}
		if n := checkContinuity(t, f.d.bytes()[before:]); n == 0 {
			t.Fatal("nothing before the seam played")
		}
	})
}

// TestPauseRefusals (D12, D13): 404 without a running stream of the player on the channel or
// without the right; 409 with the reasons off, full, unusable and limit; the picture plays on.
func TestPauseRefusals(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPauseEnv(t)
		viewer := viewerSession(1, 1, 10)
		reason := func(err error) string {
			var refused *model.LivePauseUnavailableError
			if !errors.As(err, &refused) {
				return "not refused: " + errString(err)
			}
			return refused.Reason
		}
		if _, err := e.setPause(viewer, e.ch, "phone", model.LivePausePaused); !isNotFound(err) {
			t.Fatalf("without a stream: %v", err)
		}
		f := e.fetch(viewer, e.ch, playerHeader, "phone")
		f.waitData(t)
		noRight := viewer
		noRight.Profile.LiveTV = false
		for name, call := range map[string]func() error{
			"another player":  func() error { _, err := e.setPause(viewer, e.ch, "tablet", model.LivePausePaused); return err },
			"another channel": func() error { _, err := e.setPause(viewer, e.ch+1, "phone", model.LivePausePaused); return err },
			"no right":        func() error { _, err := e.setPause(noRight, e.ch, "phone", model.LivePausePaused); return err },
		} {
			if err := call(); !isNotFound(err) {
				t.Errorf("%s: %v", name, err)
			}
		}
		if _, err := e.setPause(viewer, e.ch, "phone", "rewind"); err == nil {
			t.Error("an unknown state was taken")
		}

		e.setPauseMax(0)
		if _, err := e.setPause(viewer, e.ch, "phone", model.LivePausePaused); reason(err) != model.LivePauseOff {
			t.Errorf("off: %v", err)
		}
		e.setPauseMax(time.Minute)
		e.st.SetBudget(0)
		if _, err := e.setPause(viewer, e.ch, "phone", model.LivePausePaused); reason(err) != model.LivePauseFull {
			t.Errorf("full: %v", err)
		}
		e.st.SetBudget(1 << 30)
		before := len(f.d.bytes())
		time.Sleep(time.Second)
		if len(f.d.bytes()) <= before || onlyNull(f.d.bytes()[before:]) {
			t.Fatal("the picture stopped after a refusal")
		}

		// The limit of the account: four players of the account pause, the fifth is refused.
		for i := range pauseAccountMax {
			s := viewerSession(int64(10+i), 1, 10)
			g := e.fetch(s, e.ch, playerHeader, "p")
			g.waitData(t)
			if _, err := e.setPause(s, e.ch, "p", model.LivePausePaused); err != nil {
				t.Fatalf("pause %d: %v", i+1, err)
			}
		}
		if _, err := e.setPause(viewer, e.ch, "phone", model.LivePausePaused); reason(err) != model.LivePauseLimit {
			t.Errorf("limit: %v", err)
		}
		other := viewerSession(30, 2, 20)
		g := e.fetch(other, e.ch, playerHeader, "p")
		g.waitData(t)
		if _, err := e.setPause(other, e.ch, "p", model.LivePausePaused); err != nil {
			t.Errorf("another account: %v", err)
		}
	})
}

func errString(err error) string {
	if err == nil {
		return "nil"
	}
	return err.Error()
}

// TestPauseUnusable (D11, D13): a folder in the config folder is unusable: 409 unusable, and the
// settings show it.
func TestPauseUnusable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		config := t.TempDir()
		st := pause.Open(pause.Config{Dir: filepath.Join(config, "pause"), ConfigDir: config, Budget: 1 << 30, Log: discardLog()}, nil)
		e := newEnv(t, false, WithPauseStore(st, nil))
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 3, 1, 1)[0]
		viewer := viewerSession(1, 1, 10)
		f := e.fetch(viewer, ch, playerHeader, "phone")
		f.waitData(t)
		var refused *model.LivePauseUnavailableError
		if _, err := e.setPause(viewer, ch, "phone", model.LivePausePaused); !errors.As(err, &refused) || refused.Reason != model.LivePauseUnusable {
			t.Fatalf("unusable: %v", err)
		}
		set, err := e.s.Settings(t.Context())
		if err != nil || set.PauseStore.State != model.LivePauseUnusable {
			t.Fatalf("settings: %+v %v", set.PauseStore, err)
		}
	})
}

// TestPauseRightsTaken (D7): an End hook ends the pause and removes its folder.
func TestPauseRightsTaken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPauseEnv(t)
		viewer := viewerSession(1, 1, 10)
		f := e.fetch(viewer, e.ch, playerHeader, "phone")
		f.waitData(t)
		if _, err := e.setPause(viewer, e.ch, "phone", model.LivePausePaused); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		e.s.EndProfile(t.Context(), 10)
		if err := <-f.done; err != nil {
			t.Fatalf("the stream after the right went: %v", err)
		}
		settle()
		if got := e.spools(); len(got) != 0 || e.s.pauseOf(playerKey{1, "phone"}, e.ch) != nil {
			t.Fatalf("after the right went: %v", got)
		}
	})
}

// TestPauseContinueAfterBreak (D5): a stream behind live that breaks off is continued by the next
// fetch of the player on the channel: the header names the distance, the tables come first, then
// the stream from an access point.
func TestPauseContinueAfterBreak(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPauseEnv(t)
		viewer := viewerSession(1, 1, 10)
		f := e.fetch(viewer, e.ch, playerHeader, "phone")
		f.waitData(t)
		if _, err := e.setPause(viewer, e.ch, "phone", model.LivePausePaused); err != nil {
			t.Fatal(err)
		}
		time.Sleep(4 * time.Second)
		if _, err := e.setPause(viewer, e.ch, "phone", model.LivePausePlaying); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second)
		f.stop(t) // the network went
		time.Sleep(time.Second)
		g := e.fetch(viewer, e.ch, playerHeader, "phone")
		g.waitData(t)
		behind, err := strconv.Atoi(g.d.Header().Get("X-Slouchcat-Live-Behind"))
		if err != nil || behind < 4 {
			t.Fatalf("behind header %q", g.d.Header().Get("X-Slouchcat-Live-Behind"))
		}
		time.Sleep(2 * time.Second)
		settle()
		data := g.d.bytes()
		if pidOf(data) != 0 {
			t.Fatalf("the continued stream starts with PID %#x, not the tables", pidOf(data))
		}
		es := esPackets(t, data)
		if len(es) == 0 || pidOf(es[0]) != livetest.VideoPID || es[0][1]&0x40 == 0 {
			t.Fatal("the continued stream does not start at the start of a picture")
		}
		if p := e.s.pauseOf(playerKey{1, "phone"}, e.ch); p == nil {
			t.Fatal("the pause ended with the break")
		}
		g.stop(t)
	})
}

// TestPauseStatusAndSettings (17.3, settings): the overview names the paused viewer and its
// distance; the settings carry the minutes, the budget and the store, within their bounds.
func TestPauseStatusAndSettings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPauseEnv(t)
		set, err := e.s.Settings(t.Context())
		if err != nil || set.PauseMinutes != pauseMinutesDef || set.PauseBudgetGb != pauseBudgetGbDef ||
			set.PauseStore.State != "ok" || set.PauseStore.Dir != e.dir || set.PauseStore.Active != 0 {
			t.Fatalf("defaults: %+v %v", set, err)
		}
		viewer := viewerSession(1, 1, 10)
		f := e.fetch(viewer, e.ch, playerHeader, "phone")
		f.waitData(t)
		if _, err := e.setPause(viewer, e.ch, "phone", model.LivePausePaused); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Second)
		st, err := e.s.Status(t.Context())
		if err != nil || len(st.Viewers) != 1 || !st.Viewers[0].Paused || st.Viewers[0].BehindSeconds < 3 {
			t.Fatalf("status: %+v %v", st.Viewers, err)
		}
		if set, _ := e.s.Settings(t.Context()); set.PauseStore.Active != 1 || set.PauseStore.UsedBytes == 0 {
			t.Fatalf("store in use: %+v", set.PauseStore)
		}
		for name, in := range map[string]model.LiveSettingsInput{
			"pauseMinutes":  {PauseMinutes: new(pauseMinutesMax + 1)},
			"pauseBudgetGb": {PauseBudgetGb: new(0)},
			"budget high":   {PauseBudgetGb: new(pauseBudgetGbMax + 1)},
		} {
			var verr *model.ValidationError
			if _, err := e.s.UpdateSettings(t.Context(), in); !errors.As(err, &verr) {
				t.Errorf("%s: %v", name, err)
			}
		}
		set, err = e.s.UpdateSettings(t.Context(), model.LiveSettingsInput{PauseMinutes: new(0), PauseBudgetGb: new(2)})
		if err != nil || set.PauseMinutes != 0 || set.PauseBudgetGb != 2 || set.PauseStore.State != model.LivePauseOff ||
			e.st.Usage().Budget != 2<<30 {
			t.Fatalf("update: %+v %v", set, err)
		}
		var refused *model.LivePauseUnavailableError
		g := e.fetch(viewerSession(2, 2, 20), e.ch, playerHeader, "x")
		g.waitData(t)
		if _, err := e.setPause(viewerSession(2, 2, 20), e.ch, "x", model.LivePausePaused); !errors.As(err, &refused) || refused.Reason != model.LivePauseOff {
			t.Fatalf("off after the setting: %v", err)
		}
	})
}

// TestPauseBrowser (D2, D4, D6, D8 for the browser): the pause starts after the newest segment
// delivered; while it lives the viewer rule rests; the playlist from the store continues the
// numbers without a seam mark and ends with #EXT-X-ENDLIST once the store stopped; after its last
// segment the pause ends.
func TestPauseBrowser(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &fakeRunner{}
		e := newPauseEnv(t, WithCompat(run.start))
		e.setPauseMax(4 * time.Second)
		viewer := viewerSession(1, 1, 10)
		w, err := e.hlsCall(viewer, e.ch, "tab", "index.m3u8")
		if err != nil {
			t.Fatal(err)
		}
		m := segLine.FindAllStringSubmatch(w.Body.String(), -1)
		last := m[len(m)-1][1]
		if _, err := e.hlsCall(viewer, e.ch, "tab", "seg/"+last); err != nil {
			t.Fatal(err)
		}
		p, err := e.setPause(viewer, e.ch, "tab", model.LivePausePaused)
		if err != nil || p.State != model.LivePausePaused {
			t.Fatalf("pause: %+v %v", p, err)
		}
		time.Sleep(6 * time.Second) // longer than three target durations and than the most seconds, shorter than twice them (D8)
		settle()
		if a, _ := e.s.ActiveStreams(10, 1); a != 1 {
			t.Fatalf("active streams %d while paused", a)
		}
		p, err = e.setPause(viewer, e.ch, "tab", model.LivePausePlaying)
		if err != nil || p.State != model.LivePauseBehind || p.End != model.LivePauseEndFull {
			t.Fatalf("play: %+v %v", p, err)
		}
		w, err = e.hlsCall(viewer, e.ch, "tab", "index.m3u8")
		body := w.Body.String()
		n, _ := strconv.ParseInt(last, 10, 64)
		if err != nil || !strings.Contains(body, "#EXT-X-MEDIA-SEQUENCE:"+strconv.FormatInt(n+1, 10)+"\n") ||
			strings.Contains(body, "#EXT-X-DISCONTINUITY\n") || !strings.Contains(body, `#EXT-X-MAP:URI="init/0"`) ||
			!strings.HasSuffix(body, "#EXT-X-ENDLIST\n") {
			t.Fatalf("playlist of the pause %v:\n%s", err, body)
		}
		if w, err := e.hlsCall(viewer, e.ch, "tab", "init/0"); err != nil || w.Body.String() != "init" {
			t.Fatalf("init of the pause: %v", err)
		}
		segs := segLine.FindAllStringSubmatch(body, -1)
		for _, sm := range segs {
			if w, err := e.hlsCall(viewer, e.ch, "tab", "seg/"+sm[1]); err != nil || !strings.HasPrefix(w.Body.String(), "moof-") {
				t.Fatalf("segment %s of the pause: %v", sm[1], err)
			}
		}
		settle()
		if e.s.pauseOf(playerKey{1, "tab"}, e.ch) != nil || len(e.spools()) != 0 {
			t.Fatalf("the pause lives after its last segment: %v", e.spools())
		}
		w, err = e.hlsCall(viewer, e.ch, "tab", "index.m3u8")
		if err != nil || strings.Contains(w.Body.String(), "ENDLIST") {
			t.Fatalf("live after the pause: %v\n%s", err, w.Body.String())
		}
	})
}

// TestPauseBrowserWithoutSignOfLife (D6): a browser in a pause that loads nothing for 90 s loses
// the pause and stops being a viewer.
func TestPauseBrowserWithoutSignOfLife(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &fakeRunner{}
		e := newPauseEnv(t, WithCompat(run.start))
		e.seedViewer()
		viewer := viewerSession(1, 1, 10)
		if _, err := e.hlsCall(viewer, e.ch, "tab", "index.m3u8"); err != nil {
			t.Fatal(err)
		}
		if _, err := e.setPause(viewer, e.ch, "tab", model.LivePausePaused); err != nil {
			t.Fatal(err)
		}
		time.Sleep(pauseBeat + time.Second)
		settle()
		if a, _ := e.s.ActiveStreams(10, 1); a != 0 || len(e.spools()) != 0 {
			t.Fatalf("after 90 s: %d streams, %v", a, e.spools())
		}
	})
}

// TestPauseLostAnswersLive (D6, D8): a browser whose pause the server ended (here stale: stopped
// and paused longer than its most minutes) and that loaded a live playlist meanwhile sends
// «paused» as its sign of life. The answer is live with the end of the pause, not a new pause at a
// position the device left long ago; after «live» the next «paused» is a new pause.
func TestPauseLostAnswersLive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &fakeRunner{}
		e := newPauseEnv(t, WithCompat(run.start))
		e.setPauseMax(2 * time.Second)
		viewer := viewerSession(1, 1, 10)
		if _, err := e.hlsCall(viewer, e.ch, "tab", "index.m3u8"); err != nil {
			t.Fatal(err)
		}
		if _, err := e.setPause(viewer, e.ch, "tab", model.LivePausePaused); err != nil {
			t.Fatal(err)
		}
		time.Sleep(6 * time.Second)
		settle()
		if e.s.pauseOf(playerKey{1, "tab"}, e.ch) != nil {
			t.Fatal("the stale pause lives")
		}
		if _, err := e.hlsCall(viewer, e.ch, "tab", "index.m3u8"); err != nil { // the player reloads
			t.Fatal(err)
		}
		p, err := e.setPause(viewer, e.ch, "tab", model.LivePausePaused)
		if err != nil || p.State != model.LivePauseLive || p.End != model.LivePauseEndFull {
			t.Fatalf("sign of life of a lost pause: %+v %v", p, err)
		}
		settle()
		if got := e.spools(); len(got) != 0 {
			t.Fatalf("a new pause after the lost one: %v", got)
		}
		if _, err := e.setPause(viewer, e.ch, "tab", model.LivePauseLive); err != nil {
			t.Fatal(err)
		}
		if p, err := e.setPause(viewer, e.ch, "tab", model.LivePausePaused); err != nil || p.State != model.LivePausePaused {
			t.Fatalf("a pause after live: %+v %v", p, err)
		}
	})
}

// TestPauseLostApp (D6): an app whose pause ended without a sign of life gets 404 on «paused»
// while it has no stream; a new stream is live and pauses anew.
func TestPauseLostApp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPauseEnv(t)
		e.seedViewer()
		viewer := viewerSession(1, 1, 10)
		f := e.fetch(viewer, e.ch, playerHeader, "phone")
		f.waitData(t)
		if _, err := e.setPause(viewer, e.ch, "phone", model.LivePausePaused); err != nil {
			t.Fatal(err)
		}
		f.stop(t)
		time.Sleep(pauseBeat + time.Second)
		settle()
		if _, err := e.setPause(viewer, e.ch, "phone", model.LivePausePaused); !isNotFound(err) {
			t.Fatalf("without a stream: %v", err)
		}
		g := e.fetch(viewer, e.ch, playerHeader, "phone")
		g.waitData(t)
		if p, err := e.setPause(viewer, e.ch, "phone", model.LivePausePaused); err != nil || p.State != model.LivePausePaused {
			t.Fatalf("a pause on the new stream: %+v %v", p, err)
		}
		g.stop(t)
	})
}

// TestPauseBrowserStepBack: in a pause of the browser a delivered segment keeps the one before it
// in the store, so a player that skips back by a segment still gets it.
func TestPauseBrowserStepBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &fakeRunner{}
		e := newPauseEnv(t, WithCompat(run.start))
		e.setPauseMax(4 * time.Second)
		viewer := viewerSession(1, 1, 10)
		w, err := e.hlsCall(viewer, e.ch, "tab", "index.m3u8")
		if err != nil {
			t.Fatal(err)
		}
		m := segLine.FindAllStringSubmatch(w.Body.String(), -1)
		if _, err := e.hlsCall(viewer, e.ch, "tab", "seg/"+m[len(m)-1][1]); err != nil {
			t.Fatal(err)
		}
		if _, err := e.setPause(viewer, e.ch, "tab", model.LivePausePaused); err != nil {
			t.Fatal(err)
		}
		time.Sleep(6 * time.Second)
		settle()
		if _, err := e.setPause(viewer, e.ch, "tab", model.LivePausePlaying); err != nil {
			t.Fatal(err)
		}
		w, err = e.hlsCall(viewer, e.ch, "tab", "index.m3u8")
		if err != nil {
			t.Fatal(err)
		}
		segs := segLine.FindAllStringSubmatch(w.Body.String(), -1)
		if len(segs) < 3 {
			t.Fatalf("%d segments in the pause", len(segs))
		}
		for _, n := range []string{segs[1][1], segs[0][1]} {
			if w, err := e.hlsCall(viewer, e.ch, "tab", "seg/"+n); err != nil || !strings.HasPrefix(w.Body.String(), "moof-") {
				t.Fatalf("segment %s after the one behind it: %v", n, err)
			}
		}
	})
}

// TestPausePaceOnServiceClock (D4): the real-time pace of a stream behind live runs on the clock
// of the service, like every other time of the pause: while that clock stands, nothing beyond
// the lead is sent.
func TestPausePaceOnServiceClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "live-pause")
		st := pause.Open(pause.Config{Dir: dir, ConfigDir: filepath.Join(t.TempDir(), "config"), Budget: 1 << 30, Log: discardLog()}, nil)
		t.Cleanup(func() { _ = st.Close() })
		e := newEnv(t, false, WithPauseStore(st, nil))
		var stand atomic.Pointer[time.Time]
		e.s.now = func() time.Time {
			if at := stand.Load(); at != nil {
				return *at
			}
			return time.Now()
		}
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 3, 2, 1)[0]
		viewer := viewerSession(1, 1, 10)
		f := e.fetch(viewer, ch, playerHeader, "phone")
		f.waitData(t)
		if _, err := e.setPause(viewer, ch, "phone", model.LivePausePaused); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Second)
		if _, err := e.setPause(viewer, ch, "phone", model.LivePausePlaying); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		settle()
		at := time.Now()
		stand.Store(&at)
		time.Sleep(pauseLead + time.Second) // the lead is used up
		settle()
		before := len(esPackets(t, f.d.bytes()))
		time.Sleep(5 * time.Second)
		settle()
		if after := len(esPackets(t, f.d.bytes())); after != before {
			t.Fatalf("%d packets of the stream while the clock of the service stood", after-before)
		}
		f.stop(t)
	})
}

// TestStopEndsPauses (D7): Stop with running pauses of the app and of the browser ends their taps,
// their streams and their receptions, and removes every pause folder before it returns.
func TestStopEndsPauses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &fakeRunner{}
		e := newPauseEnv(t, WithCompat(run.start))
		viewer := viewerSession(1, 1, 10)
		f := e.fetch(viewer, e.ch, playerHeader, "phone")
		f.waitData(t)
		if _, err := e.setPause(viewer, e.ch, "phone", model.LivePausePaused); err != nil {
			t.Fatal(err)
		}
		browser := viewerSession(2, 2, 20)
		if _, err := e.hlsCall(browser, e.ch, "tab", "index.m3u8"); err != nil {
			t.Fatal(err)
		}
		if _, err := e.setPause(browser, e.ch, "tab", model.LivePausePaused); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second)
		settle()
		var taps []chan struct{}
		e.s.pmu.Lock()
		for _, p := range e.s.pauses {
			p.mu.Lock()
			if p.tapping {
				taps = append(taps, p.tapDone)
			}
			p.mu.Unlock()
		}
		e.s.pmu.Unlock()
		if len(taps) != 2 || len(e.spools()) != 2 {
			t.Fatalf("%d taps, pause folders %v", len(taps), e.spools())
		}
		e.s.Stop()
		if got := e.spools(); len(got) != 0 {
			t.Fatalf("pause folders after Stop: %v", got)
		}
		for _, done := range taps {
			select {
			case <-done:
			default:
				t.Fatal("a tap runs after Stop")
			}
		}
		if err := <-f.done; err != nil {
			t.Fatalf("the paused fetch: %v", err)
		}
		if n := e.receptions(); n != 0 || e.st.Usage().Active != 0 {
			t.Fatalf("%d receptions and %d spools after Stop", n, e.st.Usage().Active)
		}
	})
}
