package epg

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/epgq"
)

// Programme images through the server (09 9; AK-L-119: no connection to a local target, a broken
// image never reaches a converter; part of AK-L-242; AK-L-110: images only through the server).

// guideImages is a fetcher that serves fixed bodies by address and counts the fetches.
type guideImages struct {
	mu     sync.Mutex
	bodies map[string][]byte
	calls  map[string]int
}

func (f *guideImages) Get(_ context.Context, r catalog.Request) (*catalog.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[r.URL]++
	b, ok := f.bodies[r.URL]
	if !ok {
		return nil, &catalog.FetchError{Code: "http_status", Status: 404}
	}
	return &catalog.Response{Body: io.NopCloser(bytes.NewReader(b))}, nil
}

func (f *guideImages) count(u string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[u]
}

func guidePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 128, A: 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// guidePNGHeader is a PNG that names its size and nothing else: the check of the header refuses
// it before any pixel is decoded.
func guidePNGHeader(w, h uint32) []byte {
	var ihdr [13]byte
	binary.BigEndian.PutUint32(ihdr[0:], w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8], ihdr[9] = 8, 6 // 8 bits, RGBA
	chunk := append([]byte("IHDR"), ihdr[:]...)
	out := []byte("\x89PNG\r\n\x1a\n")
	out = binary.BigEndian.AppendUint32(out, 13)
	out = append(out, chunk...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(chunk))
}

func TestGuideProgrammeImages(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	good, broken, huge := "https://bilder.example.invalid/gut.png", "https://bilder.example.invalid/kaputt.png", "https://bilder.example.invalid/gross.png"
	f := &guideImages{bodies: map[string][]byte{good: guidePNG(t, 1600, 1200), broken: []byte("\x89PNG\r\n\x1a\nkein Bild"),
		huge: guidePNGHeader(5000, 4000)}, calls: map[string]int{}}
	h.fetch = f
	start := guideNow.Add(time.Hour)
	for i, icon := range []string{good, broken, huge} {
		s := start.Add(time.Duration(i) * time.Hour)
		h.add(h.epgA, guideProg{Start: s, Stop: s.Add(time.Hour), Title: "Bild " + string(rune('A'+i)), Icon: icon})
	}
	ref := func(i int) string {
		return guideRef(h.a, start.Add(time.Duration(i)*time.Hour).UnixMilli(), "bild "+string(rune('a'+i)))
	}
	// A card never starts a fetch (09 9): the search shows no image before the details.
	page, err := h.g.SearchProgrammes(h.ctx, h.adult, model.LiveProgrammeSearch{Q: "bild", Limit: 10})
	if err != nil || len(page.Items) != 3 || page.Items[0].ImageKey != "" || f.count(good) != 0 {
		t.Fatalf("search before = %+v, %v", page.Items, err)
	}
	// The details wait guideImageWait for the fetch they start; a slower one (decoding and three
	// widths under -race on a busy runner) comes with the next request, as for a viewer.
	p, err := h.g.Programme(h.ctx, h.adult, ref(0))
	for deadline := time.Now().Add(60 * time.Second); err == nil && p.ImageKey == "" && time.Now().Before(deadline); {
		time.Sleep(100 * time.Millisecond)
		p, err = h.g.Programme(h.ctx, h.adult, ref(0))
	}
	if err != nil || p.ImageKey != imageKey(good) {
		t.Fatalf("details = %q, %v", p.ImageKey, err)
	}
	if n := f.count(good); n != 1 {
		t.Fatalf("image fetched %d times, want 1", n)
	}
	for size, want := range map[string][2]int{"w320": {320, 180}, "w640": {640, 360}, "w1280": {1280, 720}} {
		src, err := h.g.ProgrammeImage(h.ctx, h.adult, p.ImageKey, size, true)
		if err != nil {
			t.Fatalf("%s: %v", size, err)
		}
		cfg, err := jpeg.DecodeConfig(src.File)
		_ = src.File.Close()
		if err != nil || cfg.Width != want[0] || cfg.Height != want[1] || src.MediaType != "image/jpeg" {
			t.Errorf("%s = %dx%d %s, %v", size, cfg.Width, cfg.Height, src.MediaType, err)
		}
	}
	// The second call and the card use the stored image.
	if p, _ := h.g.Programme(h.ctx, h.adult, ref(0)); p.ImageKey == "" || f.count(good) != 1 {
		t.Errorf("second call: key %q, fetches %d", p.ImageKey, f.count(good))
	}
	page, _ = h.g.SearchProgrammes(h.ctx, h.child, model.LiveProgrammeSearch{Q: "bild", Limit: 10})
	if page.Items[0].ImageKey != imageKey(good) || page.Items[1].ImageKey != "" {
		t.Errorf("cards = %q %q", page.Items[0].ImageKey, page.Items[1].ImageKey)
	}
	// A broken image and one that is too large: failed, no file, no image; tried again after 7 days.
	for i, u := range []string{broken, huge} {
		p, err := h.g.Programme(h.ctx, h.adult, ref(i+1))
		if err != nil || p.ImageKey != "" {
			t.Errorf("%s: key %q, %v", u, p.ImageKey, err)
		}
		st, err := epgq.New(h.epgDB.Read).GuideImage(h.ctx, imageKey(u))
		if err != nil || st.State != "failed" || st.RetryAfter.Int64 != guideNow.Add(7*24*time.Hour).UnixMilli() {
			t.Errorf("%s: state %+v, %v", u, st, err)
		}
		if files, _ := filepath.Glob(filepath.Join(h.cache, "images", "live", "epg", "*", imageKey(u)+"*")); len(files) != 0 {
			t.Errorf("%s: files %v", u, files)
		}
		if _, err := h.g.ProgrammeImage(h.ctx, h.adult, imageKey(u), "w640", false); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("%s: image err = %v", u, err)
		}
		_, _ = h.g.Programme(h.ctx, h.adult, ref(i+1))
		if f.count(u) != 1 {
			t.Errorf("%s fetched %d times within 7 days", u, f.count(u))
		}
	}
	h.now = guideNow.Add(7*24*time.Hour + time.Minute)
	guideExec(t, h.db.Write, `UPDATE live_epg_sources SET last_success_at = ?`, h.now.UnixMilli())
	h.add(h.epgA, guideProg{Start: h.now.Add(time.Hour), Stop: h.now.Add(2 * time.Hour), Title: "Wieder", Icon: broken})
	if _, err := h.g.Programme(h.ctx, h.adult, guideRef(h.a, h.now.Add(time.Hour).UnixMilli(), "wieder")); err != nil || f.count(broken) != 2 {
		t.Errorf("after 7 days: fetches %d, %v", f.count(broken), err)
	}
	// 404: without the right, an unknown key, a wrong size, a key of another form.
	for name, tc := range map[string]struct {
		key, size string
		session   model.Session
	}{
		"no right": {imageKey(good), "w640", h.noRight}, "unknown": {imageKey("https://bilder.example.invalid/x.png"), "w640", h.adult},
		"size": {imageKey(good), "w100", h.adult}, "short": {imageKey(good)[:16], "w640", h.adult},
		"path": {"../../../../etc/passwd", "w640", h.adult},
	} {
		if _, err := h.g.ProgrammeImage(h.ctx, tc.session, tc.key, tc.size, false); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	// Programme images switched off: no image, no fetch, the stored one is 404.
	guideExec(t, h.db.Write, `UPDATE live_config SET epg_images = 0`)
	h.add(h.epgA, guideProg{Start: h.now.Add(3 * time.Hour), Stop: h.now.Add(4 * time.Hour), Title: "Aus", Icon: "https://bilder.example.invalid/aus.png"})
	if p, err := h.g.Programme(h.ctx, h.adult, guideRef(h.a, h.now.Add(3*time.Hour).UnixMilli(), "aus")); err != nil || p.ImageKey != "" ||
		f.count("https://bilder.example.invalid/aus.png") != 0 {
		t.Errorf("images off: %+v, %v", p.ImageKey, err)
	}
	if _, err := h.g.ProgrammeImage(h.ctx, h.adult, imageKey(good), "w640", false); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("images off: err = %v", err)
	}
}

// AK-L-119: the images go to public addresses only, never to a fixed target of the EPG source in
// the home network, and the target sensor behind the guard sees no connection at all.
func TestGuideImagesNeverLocal(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	guideExec(t, h.db.Write, `INSERT INTO live_net_targets (epg_source_id, proto, family, address, prefix_len, port_from, port_to, confirmed_at)
		VALUES (?, 'tcp', 4, '192.168.1.20', 32, 80, 80, 1)`, h.source)
	var dials atomic.Int64
	h.fetch = catalog.NewHTTPFetcher(catalog.FetcherOptions{Next: func(string, string, syscall.RawConn) error {
		dials.Add(1)
		return errors.New("sensor: no connection allowed in this test")
	}})
	icons := []string{"http://localhost:8096/bild.png", "http://127.0.0.1/bild.png", "http://[::1]/bild.png", "http://192.168.1.20/bild.png",
		"http://10.0.0.5/bild.png", "http://169.254.169.254/latest", "http://[fd00::1]/bild.png", "http://0.0.0.0/bild.png", "file:///etc/passwd",
		"ftp://bilder.example.invalid/x.png"}
	for i, icon := range icons {
		s := guideNow.Add(time.Duration(i+1) * time.Hour)
		h.add(h.epgA, guideProg{Start: s, Stop: s.Add(time.Hour), Title: "Lokal", Icon: icon})
		p, err := h.g.Programme(h.ctx, h.adult, guideRef(h.a, s.UnixMilli(), "lokal"))
		if err != nil || p.ImageKey != "" {
			t.Errorf("%s: key %q, %v", icon, p.ImageKey, err)
		}
	}
	if n := dials.Load(); n != 0 {
		t.Errorf("the sensor saw %d connections", n)
	}
	if files, _ := filepath.Glob(filepath.Join(h.cache, "images", "live", "epg", "*", "*")); len(files) != 0 {
		t.Errorf("files = %v", files)
	}
}

// At most 4 fetches at once (09 9), one per address.
func TestGuideImageSlots(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	var inFlight, peak atomic.Int64
	var calls atomic.Int64
	body := guidePNG(t, 64, 36)
	slow := guideFetchFunc(func(context.Context, catalog.Request) (*catalog.Response, error) {
		calls.Add(1)
		n := inFlight.Add(1)
		for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
		}
		time.Sleep(30 * time.Millisecond)
		inFlight.Add(-1)
		return &catalog.Response{Body: io.NopCloser(bytes.NewReader(body))}, nil
	})
	s := newImageStore(slow, h.cache, guideLog(), func() time.Time { return guideNow })
	w := epgq.New(h.epgDB.Write)
	var done []<-chan struct{}
	for i := range 12 {
		u := "https://bilder.example.invalid/" + string(rune('a'+i)) + ".png"
		done = append(done, s.start(imageKey(u), u, w), s.start(imageKey(u), u, w))
	}
	for _, d := range done {
		<-d
	}
	if p := peak.Load(); p < 1 || p > guideImageSlots {
		t.Errorf("peak = %d, want 1 to %d", p, guideImageSlots)
	}
	if n := calls.Load(); n != 12 {
		t.Errorf("fetches = %d, want 12 (one per address)", n)
	}
	if _, err := os.Stat(s.path(imageKey("https://bilder.example.invalid/a.png"), "w320")); err != nil {
		t.Error(err)
	}
}

func TestGuideScale(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ w, h, max, ww, wh int }{
		{1920, 1080, 640, 640, 360}, {1000, 1000, 640, 640, 360}, {300, 1000, 1280, 300, 168}, {200, 100, 640, 177, 99}, {1, 1, 320, 1, 1},
	} {
		got := guideScale(image.NewNRGBA(image.Rect(0, 0, tc.w, tc.h)), tc.max).Bounds()
		if got.Dx() != tc.ww || got.Dy() != tc.wh {
			t.Errorf("%dx%d to %d = %dx%d, want %dx%d", tc.w, tc.h, tc.max, got.Dx(), got.Dy(), tc.ww, tc.wh)
		}
	}
}

// The cleanup removes images no programme names, then the oldest above 2 GiB.
func TestGuidePruneImages(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	kept, gone := "https://bilder.example.invalid/bleibt.png", "https://bilder.example.invalid/weg.png"
	h.fetch = &guideImages{bodies: map[string][]byte{kept: guidePNG(t, 64, 36), gone: guidePNG(t, 64, 36)}, calls: map[string]int{}}
	for i, u := range []string{kept, gone} {
		s := guideNow.Add(time.Duration(i+1) * time.Hour)
		h.add(h.epgA, guideProg{Start: s, Stop: s.Add(time.Hour), Title: "Bild", Icon: u})
		if p, err := h.g.Programme(h.ctx, h.adult, guideRef(h.a, s.UnixMilli(), "bild")); err != nil || p.ImageKey == "" {
			t.Fatalf("%s: %+v, %v", u, p.ImageKey, err)
		}
	}
	guideExec(t, h.epgDB.Write, `DELETE FROM epg_programmes WHERE icon_url = ?`, gone)
	n, err := h.g.PruneImages(h.ctx)
	if err != nil || n != 1 {
		t.Fatalf("pruned %d, %v", n, err)
	}
	if _, err := os.Stat(h.g.images.path(imageKey(gone), "w320")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the file of the image no programme names: %v", err)
	}
	if _, err := h.g.ProgrammeImage(h.ctx, h.adult, imageKey(kept), "w320", false); err != nil {
		t.Errorf("kept image: %v", err)
	}
	// Above the cap the oldest go first.
	guideExec(t, h.epgDB.Write, `UPDATE epg_images SET bytes = ? WHERE url_sha256 = ?`, int64(3<<30), imageKey(kept))
	if n, err := h.g.PruneImages(h.ctx); err != nil || n != 1 {
		t.Errorf("over the cap: pruned %d, %v", n, err)
	}
}

// S3 of the review: a stored image is served only while a programme on a channel the profile
// sees names it. The key of an image of an EPG channel no visible channel shows, or of an address
// no programme names any more, is 404 like an unknown key.
func TestGuideProgrammeImageNeedsVisibleProgramme(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	img := image.NewNRGBA(image.Rect(0, 0, 32, 18))
	stored := func(u string) string {
		key := imageKey(u)
		if _, err := h.g.images.store(key, img); err != nil {
			t.Fatal(err)
		}
		if err := epgq.New(h.epgDB.Write).GuideSetImage(h.ctx, epgq.GuideSetImageParams{UrlSha256: key, Url: u, State: "ok",
			Bytes: sql.NullInt64{Int64: 1, Valid: true}, FetchedAt: guideNow.UnixMilli()}); err != nil {
			t.Fatal(err)
		}
		return key
	}
	seen, unseen, gone := "https://bilder.example.invalid/sichtbar.jpg", "https://bilder.example.invalid/fremd.jpg",
		"https://bilder.example.invalid/weg.jpg"
	other := h.epgChannel("niemand.invalid") // in epg.db, but no channel shows it
	start := guideNow.Add(time.Hour)
	h.add(h.epgA, guideProg{Start: start, Stop: start.Add(time.Hour), Title: "Sichtbar", Icon: seen})
	h.add(other, guideProg{Start: start, Stop: start.Add(time.Hour), Title: "Fremd", Icon: unseen})
	for _, u := range []string{seen, unseen, gone} {
		stored(u)
	}
	src, err := h.g.ProgrammeImage(h.ctx, h.adult, imageKey(seen), "w320", false)
	if err != nil {
		t.Fatalf("visible programme: %v", err)
	}
	_ = src.File.Close()
	for name, u := range map[string]string{"no visible channel": unseen, "no programme": gone} {
		if _, err := h.g.ProgrammeImage(h.ctx, h.adult, imageKey(u), "w320", false); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	// Only the disabled channel shows the programme data of a: 404 too.
	guideExec(t, h.db.Write, `DELETE FROM live_channel_epg WHERE channel_id = ?`, h.a)
	if _, err := h.g.ProgrammeImage(h.ctx, h.adult, imageKey(seen), "w320", false); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("only a disabled channel: err = %v", err)
	}
}

// guideRecorder keeps the log records of the image store.
type guideRecorder struct {
	mu   sync.Mutex
	recs []slog.Record
}

func (r *guideRecorder) Enabled(context.Context, slog.Level) bool { return true }
func (r *guideRecorder) Handle(_ context.Context, rec slog.Record) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.recs = append(r.recs, rec)
	return nil
}
func (r *guideRecorder) WithAttrs([]slog.Attr) slog.Handler { return r }
func (r *guideRecorder) WithGroup(string) slog.Handler      { return r }

// S4 of the review: a panic in the fetch of an image in the background (a decoder on a hostile
// image) ends that fetch only. The image counts as failed, and the log names only a code.
func TestGuideImagePanicIsRecovered(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	rec := &guideRecorder{}
	const address = "https://bilder.example.invalid/boese.png"
	s := newImageStore(guideFetchFunc(func(context.Context, catalog.Request) (*catalog.Response, error) {
		panic("decoder on a hostile image")
	}), h.cache, slog.New(rec), func() time.Time { return guideNow })
	t.Cleanup(s.close)
	<-s.start(imageKey(address), address, epgq.New(h.epgDB.Write))
	st, err := epgq.New(h.epgDB.Read).GuideImage(h.ctx, imageKey(address))
	if err != nil || st.State != "failed" {
		t.Fatalf("state after a panic %+v, %v", st, err)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.recs) != 1 {
		t.Fatalf("%d log records", len(rec.recs))
	}
	rec.recs[0].Attrs(func(a slog.Attr) bool {
		if a.Key != "code" || a.Value.String() != "panic" {
			t.Errorf("log attribute %s=%v", a.Key, a.Value)
		}
		return true
	})
}

// C9 of the review: Close ends the fetches in the background and waits for them; an ended fetch
// records no state, and a fetch after Close does not start.
func TestGuideImagesCloseWaits(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	started, finished := make(chan struct{}), atomic.Bool{}
	s := newImageStore(guideFetchFunc(func(ctx context.Context, _ catalog.Request) (*catalog.Response, error) {
		close(started)
		<-ctx.Done()
		time.Sleep(50 * time.Millisecond) // a fetch that takes a moment to give up
		finished.Store(true)
		return nil, ctx.Err()
	}), h.cache, guideLog(), func() time.Time { return guideNow })
	const address = "https://bilder.example.invalid/langsam.png"
	done := s.start(imageKey(address), address, epgq.New(h.epgDB.Write))
	<-started
	s.close()
	if !finished.Load() {
		t.Fatal("close returned before the fetch ended")
	}
	select {
	case <-done:
	default:
		t.Fatal("the fetch is still in flight")
	}
	if _, err := epgq.New(h.epgDB.Read).GuideImage(h.ctx, imageKey(address)); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("a state of an ended fetch: %v", err)
	}
	<-s.start(imageKey(address+"2"), address+"2", epgq.New(h.epgDB.Write))
	if _, err := epgq.New(h.epgDB.Read).GuideImage(h.ctx, imageKey(address+"2")); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("a fetch after close: %v", err)
	}
}
