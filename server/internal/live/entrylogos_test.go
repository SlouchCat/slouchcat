package live

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/logo"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// gatedLogos is a provider of logos: it counts the requests by path and the most at a time, holds them
// while gate is set, redirects the paths of redirects and answers 404 while fail is set.
type gatedLogos struct {
	mu        sync.Mutex
	src       []byte
	by        map[string]int
	now, most int
	gate      chan struct{}
	fail      bool
	redirects map[string]string
}

func (g *gatedLogos) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	g.by[r.URL.Path]++
	g.now++
	g.most = max(g.most, g.now)
	gate, fail, to := g.gate, g.fail, g.redirects[r.URL.Path]
	g.mu.Unlock()
	if gate != nil {
		<-gate
	}
	g.mu.Lock()
	g.now--
	g.mu.Unlock()
	switch {
	case to != "":
		http.Redirect(w, r, to, http.StatusFound)
	case fail:
		http.NotFound(w, r)
	default:
		_, _ = w.Write(g.src)
	}
}

func (g *gatedLogos) hold(gate chan struct{}) { g.mu.Lock(); g.gate = gate; g.mu.Unlock() }
func (g *gatedLogos) refuse(fail bool)        { g.mu.Lock(); g.fail = fail; g.mu.Unlock() }
func (g *gatedLogos) count(path string) int   { g.mu.Lock(); defer g.mu.Unlock(); return g.by[path] }
func (g *gatedLogos) state() (now, most int)  { g.mu.Lock(); defer g.mu.Unlock(); return g.now, g.most }

// entryLogoEnv is a list in the guided steps with an entry per logo address, by name «E0», «E1» …
func entryLogoEnv(t *testing.T, logos ...string) (*env, *gatedLogos, *routes, func(name string) int64) {
	t.Helper()
	g := &gatedLogos{src: pngLogo(t), by: map[string]int{}, redirects: map[string]string{}}
	lu := livetest.NewUpstream(g)
	t.Cleanup(lu.Close)
	e, r := grantEnv(t, WithCacheDir(t.TempDir()), WithLogoRecoder(&fakeRecoder{}))
	r.set(logoHost, logoHost, lu)
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for i, l := range logos {
		fmt.Fprintf(&b, "#EXTINF:-1 tvg-logo=%q,E%d\nhttp://198.51.100.7/%d.ts\n", l, i, i)
	}
	e.answer().set(listAddress, b.String())
	e.createList("Liste", listAddress, model.LiveSourceInput{Setup: true})
	return e, g, r, func(name string) int64 {
		t.Helper()
		var id int64
		if err := e.db.Read.QueryRow(`SELECT id FROM live_source_entries WHERE name = ?`, name).Scan(&id); err != nil {
			t.Fatal(name, err)
		}
		return id
	}
}

func (e *env) entryLogo(ctx context.Context, id int64) (*httptest.ResponseRecorder, error) {
	w := httptest.NewRecorder()
	return w, e.s.ServeEntryLogo(w, httptest.NewRequest(http.MethodGet, "/logo", nil).WithContext(ctx), id)
}

// waitUntil waits for ok, at most five seconds.
func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("waited for ", what)
		}
	}
}

// TestEntryLogo is concept 34 section 4.2: the logo of an entry is fetched when it is asked for, at
// most four at a time, once for the same logo, then served from the cache; no channel and no database
// entry comes of it.
func TestEntryLogo(t *testing.T) {
	logos := []string{"http://198.51.100.21/same.png", "http://198.51.100.21/same.png", ""}
	for i := range 6 {
		logos = append(logos, fmt.Sprintf("http://198.51.100.21/%d.png", i))
	}
	e, g, _, id := entryLogoEnv(t, logos...)
	if n := g.count("/same.png"); n != 0 {
		t.Fatalf("%d logos fetched ahead", n)
	}
	gate := make(chan struct{})
	g.hold(gate)
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	ask := func(name string) {
		eid := id(name)
		wg.Go(func() {
			w, err := e.entryLogo(t.Context(), eid)
			if err == nil && (w.Body.String() != "RIFF-webp" || w.Header().Get("Content-Type") != logo.MediaType || w.Header().Get("ETag") == "") {
				err = fmt.Errorf("%s: %q %v", name, w.Body.String(), w.Header())
			}
			errs <- err
		})
	}
	for range 3 {
		ask("E0")
		ask("E1")
	}
	for i := 3; i < 9; i++ {
		ask(fmt.Sprintf("E%d", i))
	}
	waitUntil(t, "four fetches", func() bool { now, _ := g.state(); return now == entryLogoFetches })
	waitUntil(t, "seven flights", func() bool {
		e.s.entryLogos.mu.Lock()
		defer e.s.entryLogos.mu.Unlock()
		waiting := 0
		for _, f := range e.s.entryLogos.flights {
			waiting += f.waiting
		}
		return len(e.s.entryLogos.flights) == 7 && waiting == 12
	})
	close(gate)
	g.hold(nil)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, most := g.state(); most != entryLogoFetches {
		t.Fatalf("%d fetches at a time", most)
	}
	if n := g.count("/same.png"); n != 1 {
		t.Fatalf("the same logo fetched %d times", n)
	}
	if _, err := e.entryLogo(t.Context(), id("E3")); err != nil || g.count("/0.png") != 1 {
		t.Fatalf("from the cache: %v, %d requests", err, g.count("/0.png"))
	}
	for name, eid := range map[string]int64{"without a logo": id("E2"), "unknown": 9999} {
		if _, err := e.entryLogo(t.Context(), eid); !errors.Is(err, model.ErrNotFound) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if n := e.text(`SELECT count(*) FROM live_channels`); n != "0" {
		t.Fatalf("%s channels", n)
	}
}

// TestEntryLogoRefusals: a logo at a local address is never asked for, not through a redirect either;
// a failed fetch is not repeated for an hour, and no address reaches the log.
func TestEntryLogoRefusals(t *testing.T) {
	const home = "192.168.1.5:80"
	e, g, r, id := entryLogoEnv(t, "http://192.168.1.5/direct.png", "http://198.51.100.21/hop.png", "http://198.51.100.21/late.png")
	inside := &gatedLogos{src: pngLogo(t), by: map[string]int{}}
	iu := livetest.NewUpstream(inside)
	t.Cleanup(iu.Close)
	r.set(home, home, iu)
	g.redirects["/hop.png"] = "http://192.168.1.5/behind.png"
	for _, name := range []string{"E0", "E1"} {
		if _, err := e.entryLogo(t.Context(), id(name)); !errors.Is(err, model.ErrNotFound) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if iu.Requests() != 0 {
		t.Fatalf("%d requests to a local address", iu.Requests())
	}
	if g.count("/hop.png") != 1 {
		t.Fatalf("the redirect was asked %d times", g.count("/hop.png"))
	}

	g.refuse(true)
	for range 3 {
		if _, err := e.entryLogo(t.Context(), id("E2")); !errors.Is(err, model.ErrNotFound) {
			t.Fatal(err)
		}
	}
	if n := g.count("/late.png"); n != 1 {
		t.Fatalf("a failed logo asked %d times within the hour", n)
	}
	g.refuse(false)
	e.s.entryLogos.mu.Lock()
	for k := range e.s.entryLogos.failed {
		e.s.entryLogos.failed[k] = e.s.now().Add(-time.Second) // the hour is over
	}
	e.s.entryLogos.mu.Unlock()
	if _, err := e.entryLogo(t.Context(), id("E2")); err != nil || g.count("/late.png") != 2 {
		t.Fatalf("after the hour: %v, %d requests", err, g.count("/late.png"))
	}
}

// TestEntryLogoAbandoned: a request that ends while its fetch waits for a slot takes the fetch with it,
// and that is no failure to remember; one that runs ends in the cache.
func TestEntryLogoAbandoned(t *testing.T) {
	var logos []string
	for i := range 5 {
		logos = append(logos, fmt.Sprintf("http://198.51.100.21/%d.png", i))
	}
	e, g, _, id := entryLogoEnv(t, logos...)
	gate := make(chan struct{})
	g.hold(gate)
	ctx, cancel := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	ask := func(name string) {
		eid := id(name)
		wg.Go(func() { _, _ = e.entryLogo(ctx, eid) })
	}
	for i := range 4 {
		ask(fmt.Sprintf("E%d", i))
	}
	waitUntil(t, "four fetches", func() bool { now, _ := g.state(); return now == entryLogoFetches })
	ask("E4")
	waitUntil(t, "five flights", func() bool {
		e.s.entryLogos.mu.Lock()
		defer e.s.entryLogos.mu.Unlock()
		return len(e.s.entryLogos.flights) == 5
	})
	cancel()
	wg.Wait()
	close(gate)
	g.hold(nil)
	e.s.bg.Wait()
	if n := g.count("/4.png"); n != 0 {
		t.Fatalf("a logo nobody waits for was fetched %d times", n)
	}
	for i, want := range []int{1, 1, 1, 1, 1} {
		if _, err := e.entryLogo(t.Context(), id(fmt.Sprintf("E%d", i))); err != nil || g.count(fmt.Sprintf("/%d.png", i)) != want {
			t.Fatalf("E%d: %v, %d requests", i, err, g.count(fmt.Sprintf("/%d.png", i)))
		}
	}
}

// TestEntryLogoLimit: beyond the limit of the folder the oldest logos go, the others stay.
func TestEntryLogoLimit(t *testing.T) {
	var logos []string
	for i := range 4 {
		logos = append(logos, fmt.Sprintf("http://198.51.100.21/%d.png", i))
	}
	e, g, _, id := entryLogoEnv(t, logos...)
	e.s.entryLogos.limit = 3 * int64(len("RIFF-webp"))
	path := func(i int) string { return filepath.Join(e.s.o.cacheDir, logo.EntryFile(logos[i])) }
	for i := range 4 {
		if _, err := e.entryLogo(t.Context(), id(fmt.Sprintf("E%d", i))); err != nil {
			t.Fatal(i, err)
		}
		if i < 3 {
			at := time.Now().Add(time.Duration(i-10) * time.Minute)
			if err := os.Chtimes(path(i), at, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i, there := range []bool{false, false, true, true} {
		if _, err := os.Stat(path(i)); (err == nil) != there {
			t.Fatalf("logo %d: %v, want there %v", i, err, there)
		}
	}
	if _, err := e.entryLogo(t.Context(), id("E0")); err != nil || g.count("/0.png") != 2 {
		t.Fatalf("an evicted logo: %v, %d requests", err, g.count("/0.png"))
	}
}

// TestEntryLogoRevalidated: the ids of entries come back after a source is deleted, so the browser asks
// again every time: 304 while the logo of the id is the same, the other logo at once when it is not.
func TestEntryLogoRevalidated(t *testing.T) {
	e, _, _, id := entryLogoEnv(t, "http://198.51.100.21/alt.png", "http://198.51.100.21/neu.png")
	ask := func(etag string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/logo", nil)
		r.Header.Set("If-None-Match", etag)
		w := httptest.NewRecorder()
		if err := e.s.ServeEntryLogo(w, r, id("E0")); err != nil {
			t.Fatal(err)
		}
		return w
	}
	first := ask("")
	etag := first.Header().Get("ETag")
	if first.Code != http.StatusOK || etag == "" || first.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("first: %d %v", first.Code, first.Header())
	}
	if w := ask(etag); w.Code != http.StatusNotModified || w.Body.Len() != 0 {
		t.Fatalf("the same logo: %d", w.Code)
	}
	if _, err := e.db.Write.Exec(`UPDATE live_source_entries SET logo_url_enc = (SELECT logo_url_enc FROM live_source_entries WHERE name = 'E1') WHERE name = 'E0'`); err != nil {
		t.Fatal(err)
	}
	if w := ask(etag); w.Code != http.StatusOK || w.Header().Get("ETag") == etag {
		t.Fatalf("another logo under the id: %d %v", w.Code, w.Header())
	}
}
