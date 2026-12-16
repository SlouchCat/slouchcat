package live

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/compat"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// hlsCall is one request of the browser: what (index.m3u8, init/<gen>, seg/<n>) for a player.
func (e *env) hlsCall(session model.Session, channelID int64, player, what string) (*httptest.ResponseRecorder, error) {
	e.t.Helper()
	r := httptest.NewRequestWithContext(e.t.Context(), http.MethodGet,
		"/api/v1/live/channels/"+strconv.FormatInt(channelID, 10)+"/hls/"+what, nil)
	if player != "" {
		r.Header.Set(playerHeader, player)
	}
	w := httptest.NewRecorder()
	var err error
	name, _, _ := strings.Cut(what, "?") // index.m3u8?codecs=… carries the query of the browser
	switch {
	case name == "index.m3u8":
		err = e.s.ServeHLSPlaylist(w, r, session, channelID)
	case strings.HasPrefix(what, "init/"):
		gen, _ := strconv.Atoi(strings.TrimPrefix(what, "init/"))
		err = e.s.ServeHLSInit(w, r, session, channelID, gen)
	default:
		n, _ := strconv.ParseInt(strings.TrimPrefix(what, "seg/"), 10, 64)
		err = e.s.ServeHLSSegment(w, r, session, channelID, n)
	}
	if err != nil && w.Body.Len() > 0 {
		e.t.Fatalf("%s refused after writing %d bytes", what, w.Body.Len())
	}
	return w, err
}

// credited is the watch time credited in memory so far.
func (e *env) credited() time.Duration {
	e.s.vmu.Lock()
	defer e.s.vmu.Unlock()
	var ms int64
	for _, v := range e.s.credits {
		ms += v
	}
	return time.Duration(ms) * time.Millisecond
}

var segLine = regexp.MustCompile(`(?m)^seg/(\d+)$`)

// TestHLSBrowser (5.5, 5.8, plan B.25): the playlist of the form «Kompatibel» with relative init
// and segment URIs and the headers of the contract; a player is a viewer and one stream while it
// fetches the playlist within three target durations; a segment counts once per player towards
// the watch time; init and segments need a player that is a viewer, and the rights of every
// request (K31-S-04).
func TestHLSBrowser(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &fakeRunner{}
		e := newEnv(t, false, WithCompat(run.start))
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 3, 1, 1)[0]
		viewer := viewerSession(1, 1, 10)
		w, err := e.hlsCall(viewer, ch, "tab-1", "index.m3u8")
		if err != nil || w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" ||
			w.Header().Get("Content-Type") != "application/vnd.apple.mpegurl" || !strings.Contains(w.Body.String(), `#EXT-X-MAP:URI="init/0"`) {
			t.Fatalf("playlist %d %v %q", w.Code, err, w.Body.String())
		}
		m := segLine.FindStringSubmatch(w.Body.String())
		if m == nil || run.starts() != 1 {
			t.Fatalf("no segment in %q (%d processes)", w.Body.String(), run.starts())
		}
		if p, _ := e.s.ActiveStreams(10, 1); p != 1 {
			t.Fatalf("active streams %d, want the browser as one", p)
		}
		if w, err := e.hlsCall(viewer, ch, "tab-1", "init/0"); err != nil || w.Body.String() != "init" || w.Header().Get("Content-Type") != "video/mp4" {
			t.Fatalf("init %v %q", err, w.Body.String())
		}
		for range 2 {
			w, err := e.hlsCall(viewer, ch, "tab-1", "seg/"+m[1])
			if err != nil || !strings.HasPrefix(w.Body.String(), "moof-") || w.Header().Get("Cache-Control") != "private, immutable" {
				t.Fatalf("segment %v %q", err, w.Body.String())
			}
		}
		if got := e.credited(); got != time.Second {
			t.Fatalf("credited %v, want one segment of 1 s once", got)
		}
		other := viewerSession(2, 2, 20)
		noRight := viewer
		noRight.Profile.LiveTV = false
		cookie := viewer
		cookie.Kind = model.SessionBrowser
		for _, tc := range []struct {
			name    string
			session model.Session
			player  string
			what    string
		}{
			{"another player", viewer, "tab-2", "seg/" + m[1]},
			{"another session", other, "tab-1", "seg/" + m[1]},
			{"profile without right", noRight, "tab-1", "seg/" + m[1]},
			{"past generation", viewer, "tab-1", "init/7"},
			{"segment outside the window", viewer, "tab-1", "seg/999"},
		} {
			if _, err := e.hlsCall(tc.session, ch, tc.player, tc.what); !isNotFound(err) {
				t.Errorf("%s: %v, want not found", tc.name, err)
			}
		}
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/live/channels/1/hls/seg/0", nil)
		r.Header.Set("Sec-Fetch-Site", "cross-site")
		if err := e.s.ServeHLSSegment(httptest.NewRecorder(), r, cookie, ch, 0); !isNotFound(err) {
			t.Errorf("cookie from another site: %v", err)
		}

		// Without a playlist for three target durations the player is no viewer any more; the
		// conversion lingers after it like a reception.
		time.Sleep(hlsTargets*time.Second + 10*time.Millisecond)
		settle()
		if p, _ := e.s.ActiveStreams(10, 1); p != 0 {
			t.Fatalf("active streams %d after the viewer rule", p)
		}
		if _, err := e.hlsCall(viewer, ch, "tab-1", "seg/"+m[1]); !isNotFound(err) {
			t.Fatalf("segment after the viewer rule: %v", err)
		}
		if run.last().isClosed() {
			t.Fatal("the conversion ended without its linger")
		}
		if _, err := e.hlsCall(viewer, ch, "tab-1", "index.m3u8"); err != nil || run.starts() != 1 {
			t.Fatalf("back within the linger: %v, %d processes", err, run.starts())
		}
		e.s.EndProfile(t.Context(), 10)
		settle()
		if _, err := e.hlsCall(viewer, ch, "tab-1", "init/0"); !isNotFound(err) {
			t.Fatalf("init after the right went: %v", err)
		}
	})
}

// TestHLSRefusals: on a server without the encoding variant a picture no browser decodes is 415
// (with it, TestHLSPictureMPEG2), and the limit of conversions 409, both before any reception; a newer playlist of the player on another channel ends the first (6.4).
// The limit of requests per player is TestHLSPlaylistReloads.
func TestHLSRefusals(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &fakeRunner{}
		e := newEnv(t, false, WithCompat(run.start))
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 3, 3, 1)
		e.setFormats(`["mpeg2","mp2"]`, ch[0])
		viewer := viewerSession(1, 1, 10)
		if _, err := e.hlsCall(viewer, ch[0], "", "index.m3u8"); !errors.Is(err, model.ErrLiveNotPlayable) || e.opens() != 0 {
			t.Fatalf("mpeg2: %v, %d connections", err, e.opens())
		}
		one := 1
		if _, err := e.s.UpdateSettings(t.Context(), model.LiveSettingsInput{MaxConversions: &one}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.hlsCall(viewer, ch[1], "a", "index.m3u8"); err != nil {
			t.Fatal(err)
		}
		opens := e.opens()
		if _, err := e.hlsCall(viewerSession(2, 2, 20), ch[2], "b", "index.m3u8"); !errors.Is(err, model.ErrLiveConversionsBusy) || e.opens() != opens {
			t.Fatalf("beyond the limit: %v", err)
		}
		time.Sleep(playerWindow)
		two := 2
		if _, err := e.s.UpdateSettings(t.Context(), model.LiveSettingsInput{MaxConversions: &two}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.hlsCall(viewer, ch[2], "a", "index.m3u8"); err != nil {
			t.Fatal(err)
		}
		if _, err := e.hlsCall(viewer, ch[1], "a", "seg/0"); !isNotFound(err) {
			t.Fatalf("the first channel after zapping: %v", err)
		}
		if p, _ := e.s.ActiveStreams(10, 1); p != 1 {
			t.Fatalf("active streams %d after zapping", p)
		}
	})
}

// TestHLSPlaylistReloads (6.4 point 4, K31-S-07): the playlist reloads of a running browser on
// its channel are no fetch and do not count toward the requests of the player; every playlist that
// starts or switches counts, the 21st within 10 s is 429, and a reload after the browser ended
// starts it again and counts.
func TestHLSPlaylistReloads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &fakeRunner{}
		e := newEnv(t, false, WithCompat(run.start))
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 3, 3, 1)
		three := 3
		if _, err := e.s.UpdateSettings(t.Context(), model.LiveSettingsInput{MaxConversions: &three}); err != nil {
			t.Fatal(err)
		}
		viewer := viewerSession(1, 1, 10)
		counted := func(player string) int {
			e.s.players.mu.Lock()
			defer e.s.players.mu.Unlock()
			n := 0
			for _, at := range e.s.players.recent[playerKey{sessionID: viewer.ID, player: player}] {
				if time.Since(at) < playerWindow {
					n++
				}
			}
			return n
		}

		if _, err := e.hlsCall(viewer, ch[0], "a", "index.m3u8"); err != nil {
			t.Fatal(err)
		}
		for i := range 60 { // twice the rate of a source with a group of pictures every 0.48 s
			time.Sleep(150 * time.Millisecond)
			if w, err := e.hlsCall(viewer, ch[0], "a", "index.m3u8"); err != nil || w.Code != http.StatusOK {
				t.Fatalf("reload %d: %v", i+1, err)
			}
		}
		if n := counted("a"); n != 1 || run.starts() != 1 {
			t.Fatalf("%d counted requests and %d processes after the reloads, want 1 and 1", n, run.starts())
		}

		// Zapping in the browser: every switch counts.
		var err error
		for i := range playerBurst + 1 {
			_, err = e.hlsCall(viewer, ch[1+i%2], "b", "index.m3u8")
			if i < playerBurst && err != nil {
				t.Fatalf("switch %d: %v", i+1, err)
			}
		}
		if !errors.Is(err, model.ErrLiveTooManyRequests) {
			t.Fatalf("21st switch: %v", err)
		}

		// The browser of a ends without a playlist for three target durations; the next one starts it
		// again and counts.
		time.Sleep(hlsTargets*time.Second + 10*time.Millisecond)
		settle()
		before := counted("a")
		if _, err := e.hlsCall(viewer, ch[0], "a", "index.m3u8"); err != nil {
			t.Fatal(err)
		}
		if n := counted("a"); n != before+1 {
			t.Fatalf("the playlist after the end counted %d, want 1", n-before)
		}
	})
}

// TestHLSNeighbours (5.5 «Nachbarn»): a browser on a multicast channel keeps its neighbours warm
// and their conversions running, within the limit of conversions.
func TestHLSNeighbours(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &fakeRunner{}
		e := newEnv(t, false, WithCompat(run.start))
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceMulticast, 0, 3, 1)
		if _, err := e.hlsCall(viewerSession(1, 1, 10), ch[1], "", "index.m3u8"); err != nil {
			t.Fatal(err)
		}
		settle()
		e.s.mu.Lock()
		running := len(e.s.convs)
		e.s.mu.Unlock()
		if running != 3 || e.warmSet(ch...) != fmt.Sprint(ch) {
			t.Fatalf("%d conversions, warm %s", running, e.warmSet(ch...))
		}
	})
}

// gatedRunner starts conversion processes that give their first segment only once the gate
// opens, as an ffmpeg that needs a few seconds for it.
type gatedRunner struct {
	fakeRunner
	gate chan struct{}
}

type gatedProc struct {
	*echoProc
	gate chan struct{}
}

func (p gatedProc) Next() (transcode.LiveSegment, error) {
	select {
	case <-p.gate:
	case <-p.ended:
	}
	return p.echoProc.Next()
}

func (g *gatedRunner) start(ctx context.Context, in transcode.LiveCompatInput) (compat.Process, error) {
	p, err := g.fakeRunner.start(ctx, in)
	return gatedProc{p.(*echoProc), g.gate}, err
}

// TestHLSAbandonedPlaylist (5.8, 7.2): a playlist request that ends before it has a playlist
// leaves no browser behind. The player asks for channel 3 and switches on at once, then leaves the
// page while the conversion of channel 4 has no segment yet; another player gives up on channel 5
// whose conversion has none within the cold start. The segments come afterwards. Without a
// further request no browser, stream or conversion is left after the viewer rule and the linger;
// keeping channel 4 warm keeps only its reception, not its conversion.
func TestHLSAbandonedPlaylist(t *testing.T) {
	for _, keep := range []bool{false, true} {
		t.Run("keepWarm="+strconv.FormatBool(keep), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				run := &gatedRunner{gate: make(chan struct{})}
				e := newEnv(t, false, WithCompat(run.start))
				e.seedViewer() // the recheck finds the login session and its rights
				e.start()
				e.feed()
				var kept []int
				if keep {
					kept = []int{3}
				}
				ch := e.insertChannels(model.LiveSourceMulticast, 0, 5, 1, kept...)
				viewer := viewerSession(1, 1, 10)
				call := func(id int64, player string) (context.CancelFunc, chan error) {
					ctx, cancel := context.WithCancel(t.Context())
					r := httptest.NewRequestWithContext(ctx, http.MethodGet,
						"/api/v1/live/channels/"+strconv.FormatInt(id, 10)+"/hls/index.m3u8", nil)
					r.Header.Set(playerHeader, player)
					done := make(chan error, 1)
					go func() { done <- e.s.ServeHLSPlaylist(httptest.NewRecorder(), r, viewer, id) }()
					return cancel, done
				}

				cancel3, done3 := call(ch[2], "tab-1")
				cancel3()
				if err := <-done3; err != nil {
					t.Fatalf("channel 3 after the player went: %v", err)
				}
				cancel4, done4 := call(ch[3], "tab-1")
				time.Sleep(time.Second)
				e.s.hmu.Lock()
				b := e.s.browsers[playerKey{sessionID: viewer.ID, player: "tab-1"}]
				e.s.hmu.Unlock()
				if b == nil || b.ch.id != ch[3] {
					t.Fatal("channel 4 is not waiting for its first segment")
				}
				cancel4()
				if err := <-done4; err != nil {
					t.Fatalf("channel 4 after the player went: %v", err)
				}
				if _, done5 := call(ch[4], "tab-2"); !errors.Is(<-done5, model.ErrLiveNoSignal) {
					t.Fatal("channel 5 without a segment within the cold start: want ErrLiveNoSignal")
				}
				close(run.gate)

				time.Sleep(hlsTargets*time.Second + 4*time.Minute)
				settle()
				e.s.hmu.Lock()
				browsers := len(e.s.browsers)
				e.s.hmu.Unlock()
				e.s.mu.Lock()
				convs := len(e.s.convs)
				var recs []int64
				for id := range e.s.recs {
					recs = append(recs, id)
				}
				e.s.mu.Unlock()
				p, _ := e.s.ActiveStreams(10, 1)
				wantRecs := "[]"
				if keep {
					wantRecs = fmt.Sprint([]int64{ch[3]})
				}
				if browsers != 0 || convs != 0 || p != 0 || fmt.Sprint(recs) != wantRecs {
					t.Fatalf("left: %d browsers, %d conversions, %d streams, receptions %v (want %s)", browsers, convs, p, recs, wantRecs)
				}
				for i, proc := range run.procs {
					if !proc.isClosed() {
						t.Errorf("process %d still runs", i+1)
					}
				}
			})
		})
	}
}

// TestHLSPlaylistAfterInputSilent guards point 5 of the analysis of 15 December 2026: the input of a
// conversion delivers, then stays silent without ending. While its reception recovers (5.7) the
// playlist keeps naming the last window, as a TS viewer keeps its still picture; once the reception
// gives up as disturbed the playlist ends with 503 live_no_signal. A frozen window is never
// served as 200 beyond the recovery of the reception.
func TestHLSPlaylistAfterInputSilent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &fakeRunner{}
		e := newEnv(t, false, WithCompat(run.start))
		e.start()
		ch := e.insertChannels(model.LiveSourceList, 3, 1, 1)[0]
		silentFrom := make(chan time.Time, 1)
		go func() {
			// The first connection delivers 5 s, then nothing; the later ones never deliver.
			w := <-e.pipe.conns
			s := livetest.NewStream()
			for range int(5 * time.Second / s.FrameDur) {
				if _, err := w.Write(s.Next()); err != nil {
					return
				}
				time.Sleep(s.FrameDur)
			}
			silentFrom <- time.Now()
			for {
				select {
				case <-e.pipe.conns:
				case <-t.Context().Done():
					return
				}
			}
		}()
		viewer := viewerSession(1, 1, 10)
		w, err := e.hlsCall(viewer, ch, "tab-1", "index.m3u8")
		if err != nil || w.Code != http.StatusOK {
			t.Fatalf("first playlist: %v", err)
		}
		silent := <-silentFrom
		// The reception's longest way to «disturbed»: noDataTimeout for the first break, then one
		// silent connection of noDataTimeout per wait of the ladder.
		recovery := noDataTimeout
		for _, d := range recoveryWaits {
			recovery += d + noDataTimeout
		}
		var lastOK time.Time
		for time.Since(silent) < 2*recovery {
			time.Sleep(time.Second) // a reload per target duration keeps the browser a viewer
			w, err = e.hlsCall(viewer, ch, "tab-1", "index.m3u8")
			if err != nil {
				break
			}
			if w.Code != http.StatusOK {
				t.Fatalf("playlist %d without an error", w.Code)
			}
			lastOK = time.Now()
		}
		if !errors.Is(err, model.ErrLiveNoSignal) {
			t.Fatalf("playlist after the input went silent: %v, want live_no_signal", err)
		}
		if lastOK.Sub(silent) > recovery+time.Second {
			t.Fatalf("the frozen window was served %v after the input went silent, the recovery takes %v", lastOK.Sub(silent), recovery)
		}
		if lastOK.Sub(silent) < noDataTimeout {
			t.Fatalf("the playlist ended %v after the input went silent, before the reception broke", lastOK.Sub(silent))
		}
	})
}

// TestEndedBrowserNotRegistered: a browser that ended during its admission (an End hook, the
// recheck) is not registered and does not end the running browser of its player.
func TestEndedBrowserNotRegistered(t *testing.T) {
	s := &Service{browsers: map[playerKey]*browser{}}
	pk := playerKey{sessionID: 1, player: "p"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	running := &browser{key: pk, cancel: cancel}
	if !s.registerBrowser(running) {
		t.Fatal("a running browser was not registered")
	}
	ended := &browser{key: pk, cancel: func() {}, ended: true}
	if s.registerBrowser(ended) || s.browsers[pk] != running || ctx.Err() != nil {
		t.Fatalf("ended browser registered: %v, running one ended: %v", s.browsers[pk] == ended, ctx.Err())
	}
}
