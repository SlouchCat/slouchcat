package live

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/ts"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// HLS sources (concept 31 section 5.3, package 5) against a fake provider of playlists and TS
// segments, and the scheduled sync of lists and logins (5.10, K31-F-03, F-04).

// fakeHLS answers /a.m3u8 with a live playlist of four TS segments of 2 s (or the playlist set), and
// every segment with a few MPEG-TS pictures.
type fakeHLS struct {
	mu       sync.Mutex
	playlist string
	segments int
}

func (f *fakeHLS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.HasSuffix(r.URL.Path, ".m3u8") {
		_, _ = w.Write([]byte(f.playlist))
		return
	}
	f.segments++
	st := livetest.NewStream()
	_, _ = w.Write(append(st.Tables(), st.Frames(5)...))
}

// hlsPlaylist is a live playlist, without #EXT-X-ENDLIST: with it the receiver hands on the four
// segments at once and ends with io.EOF, and the reconnect that follows starts a new generation
// within milliseconds. A viewer that found its start point just before then ends with
// errGeneration before its first byte (a clean end, 5.7) and waitData fails, though nothing is
// wrong. Live, the stream stays in its generation and the reload waits for hlsMinReload.
const hlsPlaylist = "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:2\n#EXT-X-MEDIA-SEQUENCE:7\n" +
	"#EXTINF:2.0,\ns7.ts\n#EXTINF:2.0,\ns8.ts\n#EXTINF:2.0,\ns9.ts\n#EXTINF:2.0,\ns10.ts\n"

// TestHLSSource: a single address of an HLS playlist is received over its segments through the
// source's guarded transport; an encrypted HLS source and one with separate sound end with their
// reason at the channel (9.4), without a new attempt.
func TestHLSSource(t *testing.T) {
	f := &fakeHLS{playlist: hlsPlaylist}
	u := livetest.NewUpstream(f)
	t.Cleanup(u.Close)
	e, r := grantEnv(t)
	r.set("198.51.100.8:80", "198.51.100.8:80", u)
	src := e.addSource("HLS", "http://198.51.100.8/tv/a.m3u8")
	fe := e.fetch(viewerSession(1, 1, 10), src.ChannelID)
	fe.waitData(t)
	f.mu.Lock()
	n := f.segments
	f.mu.Unlock()
	if n == 0 {
		t.Fatal("no segment fetched")
	}
	fe.cancel()

	for _, tc := range []struct {
		playlist, reason string
	}{
		{"#EXTM3U\n#EXT-X-TARGETDURATION:2\n#EXT-X-KEY:METHOD=AES-128,URI=\"k\"\n#EXTINF:2,\ns1.ts\n", model.LiveUnplayableEncryptedHLS},
		{"#EXTM3U\n#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"a\",NAME=\"de\",URI=\"a.m3u8\"\n#EXT-X-STREAM-INF:BANDWIDTH=1,AUDIO=\"a\"\nv.m3u8\n",
			model.LiveUnplayableSeparateAudio},
	} {
		f.mu.Lock()
		f.playlist = tc.playlist
		f.mu.Unlock()
		// Another user: a login of its own, so the slot of the first reception does not matter.
		other := e.addSource(tc.reason, "http://"+tc.reason+"@198.51.100.8/tv/"+tc.reason+".m3u8")
		if err := e.refused(viewerSession(2, 2, 20), other.ChannelID); !errors.Is(err, model.ErrLiveNoSignal) {
			t.Fatalf("%s: %v", tc.reason, err)
		}
		waitUnplayable(t, e, other.ChannelID, tc.reason)
	}
}

// TestHLSSourceWithoutSuffix: an address whose path does not end in .m3u8 but whose answer is an
// HLS playlist plays like an HLS source (20.2); the receiver keeps the decision, so a reconnect asks
// for the playlist only once, for the HLS receiver, and not a second time to tell what it is.
func TestHLSSourceWithoutSuffix(t *testing.T) {
	var mu sync.Mutex
	plays, segments := 0, 0
	u := livetest.NewUpstream(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/tv/play" {
			plays++
			_, _ = w.Write([]byte(hlsPlaylist))
			return
		}
		segments++
		st := livetest.NewStream()
		_, _ = w.Write(append(st.Tables(), st.Frames(5)...))
	}))
	t.Cleanup(u.Close)
	count := func() (int, int) {
		mu.Lock()
		defer mu.Unlock()
		return plays, segments
	}
	e, r := grantEnv(t)
	r.set("198.51.100.8:80", "198.51.100.8:80", u)
	src := e.addSource("HLS ohne Endung", "http://198.51.100.8/tv/play?id=1")

	before, _ := count() // the probe of the new source
	if err := openChannel(t, e, src.ChannelID); err != nil {
		t.Fatal(err)
	}
	if p, _ := count(); p != before+2 {
		t.Fatalf("first connection asked for the playlist %d times, want 2", p-before)
	}
	if err := openChannel(t, e, src.ChannelID); err != nil {
		t.Fatal(err)
	}
	if p, _ := count(); p != before+3 {
		t.Fatalf("the reconnect asked for the playlist %d times, want 1", p-before-2)
	}

	fe := e.fetch(viewerSession(1, 1, 10), src.ChannelID)
	fe.waitData(t)
	if _, n := count(); n == 0 {
		t.Fatal("no segment fetched")
	}
	fe.cancel()
}

// TestHLSSourceWithoutSuffixAtHome: a playlist without .m3u8 in the home network gets the grant of
// its exact address only (its proposal names no segment folder, isHLSAddress); the segments stay
// refused by the dial guard, and the source ends as grant_missing without a segment request.
func TestHLSSourceWithoutSuffixAtHome(t *testing.T) {
	var mu sync.Mutex
	segments := 0
	u := livetest.NewUpstream(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/tv/play" {
			_, _ = w.Write([]byte(hlsPlaylist))
			return
		}
		segments++
	}))
	t.Cleanup(u.Close)
	e, r := grantEnv(t)
	r.set("10.0.0.5:8080", "10.0.0.5:8080", u)
	src := e.addSource("Heim", "http://10.0.0.5:8080/tv/play?id=1")
	e.grant(src.ID, model.LiveGrantLocal)
	fe := e.fetch(viewerSession(1, 1, 10), src.ChannelID)
	if p := sourceProblem(t, e, src.ID); p != model.LiveProblemGrantMissing {
		t.Fatalf("problem %q, want %q", p, model.LiveProblemGrantMissing)
	}
	fe.cancel()
	mu.Lock()
	defer mu.Unlock()
	if segments != 0 {
		t.Fatalf("%d segment requests reached the home address", segments)
	}
}

// waitUnplayable waits until the channel carries the reason.
func waitUnplayable(t *testing.T, e *env, channelID int64, reason string) {
	t.Helper()
	for range 500 {
		if c := e.s.channelOf(channelID); c != nil && c.unplayable == reason {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("channel %d not unplayable %q", channelID, reason)
}

// TestHLSSourceStartsBack: a viewer of an HLS source starts at least one target duration back
// (5.3), at the youngest access point with that much stream behind it.
func TestHLSSourceStartsBack(t *testing.T) {
	r := newRing()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lead = 2 * time.Second
	pkt := testPacket()
	var nums []uint64
	for _, at := range []time.Duration{0, time.Second, 2 * time.Second, 3 * time.Second} {
		r.appendLocked(pkt, at)
		r.markRAPLocked(0, ts.RAPIDR, false)
		nums = append(nums, r.head-1)
	}
	r.appendLocked(pkt, 3*time.Second+300*time.Millisecond)
	if got, ok := r.startLocked(); !ok || got != nums[1] {
		t.Fatalf("start %d %v, want %d (one target duration back)", got, ok, nums[1])
	}
}

// TestSyncScheduled is K31-F-03 and F-04 in the job live.sources.sync: lists by address and
// logins are synced with the protection rule, a list from a file and a single address are not
// touched, and a failed login is not asked again (10.2). The job's error names ids and codes only.
func TestSyncScheduled(t *testing.T) {
	e, p, _ := panelEnv(t)
	a := e.answer()
	a.set(listAddress, "#EXTM3U\n#EXTINF:-1,Eins\nhttp://198.51.100.7/1.ts\n#EXTINF:-1,Zwei\nhttp://198.51.100.7/2.ts\n")
	list := e.createList("L", listAddress, model.LiveSourceInput{})
	x := e.createXtream("Panel")
	a.set(listAddress, "#EXTM3U\n#EXTINF:-1,Eins\nhttp://198.51.100.7/1.ts\n#EXTINF:-1,Zwei\nhttp://198.51.100.7/2.ts\n#EXTINF:-1,Drei\nhttp://198.51.100.7/3.ts\n")
	p.mu.Lock()
	p.channels = append(p.channels, map[string]any{"num": 4, "name": "Vier", "stream_type": "live", "stream_id": 104, "category_id": "1"})
	p.mu.Unlock()
	calls := p.apiCalls()
	if err := e.s.handleSourcesSync(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.s.getSource(t.Context(), list.ID); got.Offer.Total != 3 || got.ChannelCount != 2 || got.LastSync == nil || got.LastSync.Result != model.LiveSyncOK {
		t.Fatalf("list after the job: %+v", got)
	}
	if got, _ := e.s.getSource(t.Context(), x.ID); got.Offer.Total != 3 || got.ChannelCount != 2 || p.apiCalls() != calls+3 {
		t.Fatalf("login after the job: %+v, %d calls", got, p.apiCalls()-calls)
	}

	// F-04 in the job: an answer that is no list is refused, the old state stays.
	a.set(listAddress, "<html>Wartung</html>")
	if err := e.s.syncScheduled(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.s.getSource(t.Context(), list.ID); got.Offer.Total != 3 || got.LastSync.Result != model.LiveSyncRefused {
		t.Fatalf("refused list: %+v", got.LastSync)
	}

	// A refused login fails the run with its code and is not asked by the next run.
	p.mu.Lock()
	p.refuse = true
	p.mu.Unlock()
	err := e.s.syncScheduled(t.Context())
	if err == nil || !strings.Contains(err.Error(), model.LiveProbeLoginFailed) || strings.Contains(err.Error(), xtreamPass) {
		t.Fatalf("refused login: %v", err)
	}
	calls = p.apiCalls()
	if err := e.s.syncScheduled(t.Context()); err != nil || p.apiCalls() != calls {
		t.Fatalf("the failed login was asked again: %v, %d calls", err, p.apiCalls()-calls)
	}
}
