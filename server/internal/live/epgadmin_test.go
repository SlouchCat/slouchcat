package live

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// TestEpgAdmin is 13.3 in the administration: the overview counts and suggests, a mapping by hand
// stays and brings the programmes, «Keine» is a mapping without a source.
func TestEpgAdmin(t *testing.T) {
	e, _, _, a := guideEnv(t)
	second := "http://198.51.100.20/zwei.xml"
	a.set(guideURL, xmltvAround(time.Now()))
	a.set(second, xmltvAround(time.Now()))
	one := e.createList("Programm", guideURL, model.LiveSourceInput{})
	e.createList("Programm 2", second, model.LiveSourceInput{})
	a.set(listAddress, "#EXTM3U\n#EXTINF:-1 tvg-id=\"eins.de\",Eins\nhttp://198.51.100.7/1.ts\n#EXTINF:-1,Drei\nhttp://198.51.100.7/3.ts\n")
	list := e.createList("Liste", listAddress, model.LiveSourceInput{})
	if err := e.s.LoadGuides(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	ov, err := e.s.ListEpg(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.Sources) != 2 || ov.Sources[0].Channels != 2 || ov.Sources[0].LastFetch == nil {
		t.Fatalf("sources: %+v", ov.Sources)
	}
	// eins.de is in both sources: a suggestion with two candidates; Drei has nothing.
	if ov.Counts != (model.LiveEpgCounts{Suggested: 1, None: 1}) || len(ov.Suggestions) != 1 || len(ov.Suggestions[0].Candidates) != 2 {
		t.Fatalf("counts %+v, suggestions %+v", ov.Counts, ov.Suggestions)
	}
	ch := e.channelsOf(list.ID)
	eins, drei := ch["Eins"].id, ch["Drei"].id
	if got, err := e.s.ListAdminChannels(t.Context(), model.LiveAdminChannelFilter{Filter: "guide_suggested"}); err != nil || len(got) != 1 || got[0].ID != eins {
		t.Fatalf("filter guide_suggested: %+v %v", got, err)
	}

	c, err := e.s.SetChannelEpg(t.Context(), eins, model.LiveEpgMapping{EpgSourceID: one.ID, EpgChannelID: "eins.de"})
	if err != nil || c.EpgMode != model.LiveEpgManual || c.EpgSourceID != one.ID || c.EpgChannelID != "eins.de" {
		t.Fatalf("set: %+v %v", c, err)
	}
	e.s.bg.Wait() // the load the call started
	chs, err := e.channels(t.Context(), nil, viewerSession(1, 1, 10))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range chs {
		if c.ID == eins && (c.Now == nil || c.Now.Title != "Sendung 0") {
			t.Fatalf("now after the mapping by hand: %+v", c.Now)
		}
	}
	// The mapping by hand stays at the next load.
	if err := e.s.LoadGuides(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if ov, err = e.s.ListEpg(t.Context()); err != nil || ov.Counts != (model.LiveEpgCounts{Manual: 1, None: 1}) || len(ov.Suggestions) != 0 {
		t.Fatalf("after the mapping: %+v %v", ov, err)
	}

	if _, err := e.s.SetChannelEpg(t.Context(), drei, model.LiveEpgMapping{EpgSourceID: one.ID, EpgChannelID: "nope"}); !hasField(err, "epgChannelId", "invalid_value") {
		t.Fatalf("unknown programme channel: %v", err)
	}
	if _, err := e.s.SetChannelEpg(t.Context(), drei, model.LiveEpgMapping{EpgChannelID: "eins.de"}); !hasField(err, "epgChannelId", "invalid_value") {
		t.Fatalf("half a mapping: %v", err)
	}
	if _, err := e.s.SetChannelEpg(t.Context(), 9999, model.LiveEpgMapping{}); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("unknown channel: %v", err)
	}
	if c, err := e.s.SetChannelEpg(t.Context(), eins, model.LiveEpgMapping{}); err != nil || c.EpgMode != model.LiveEpgManual || c.EpgSourceID != 0 {
		t.Fatalf("Keine: %+v %v", c, err)
	}
	if ov, err = e.s.ListEpg(t.Context()); err != nil || ov.Counts != (model.LiveEpgCounts{None: 2}) {
		t.Fatalf("after Keine: %+v %v", ov.Counts, err)
	}
	if err := e.s.RefreshEpg(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.s.bg.Wait()
}

// TestEpgSearch is 13.3 point 3 and K31-F-41: the administrator finds any channel of the programme
// data by name or id, not only the suggested ones, and maps a channel to one found that way.
func TestEpgSearch(t *testing.T) {
	e, _, _, a := guideEnv(t)
	second := "http://198.51.100.20/zwei.xml"
	a.set(guideURL, xmltvAround(time.Now()))
	a.set(second, xmltvAround(time.Now()))
	one := e.createList("Programm", guideURL, model.LiveSourceInput{})
	two := e.createList("Programm 2", second, model.LiveSourceInput{})
	a.set(listAddress, "#EXTM3U\n#EXTINF:-1,Drei\nhttp://198.51.100.7/3.ts\n")
	list := e.createList("Liste", listAddress, model.LiveSourceInput{})
	if err := e.s.LoadGuides(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	hits := func(q string, source int64, limit int) string {
		t.Helper()
		got, err := e.s.SearchEpgChannels(t.Context(), q, source, limit)
		if err != nil {
			t.Fatalf("search %q: %v", q, err)
		}
		out := ""
		for _, h := range got {
			out += fmt.Sprintf("%d %s %s %s|", h.SourceID, h.SourceName, h.ID, h.Name)
		}
		return out
	}
	// By name (without case and punctuation) in both sources, by id, in one source, the limit.
	if got, want := hits(" ganz-ANDERS ", 0, 0), fmt.Sprintf("%d Programm andere.de Ganz Anders|%d Programm 2 andere.de Ganz Anders|", one.ID, two.ID); got != want {
		t.Fatalf("by name: %q, want %q", got, want)
	}
	if got, want := hits("andere.de", two.ID, 0), fmt.Sprintf("%d Programm 2 andere.de Ganz Anders|", two.ID); got != want {
		t.Fatalf("by id in one source: %q, want %q", got, want)
	}
	if got, want := hits(".de", 0, 1), fmt.Sprintf("%d Programm eins.de Eins|", one.ID); got != want { // the shorter id is more similar
		t.Fatalf("limit 1: %q, want %q", got, want)
	}
	if got := hits("nirgends", 0, 0); got != "" {
		t.Fatalf("nothing found: %q", got)
	}
	if got := hits("eins", list.ID, 0); got != "" {
		t.Fatalf("a source that is no programme source: %q", got)
	}
	for _, tc := range []struct {
		q           string
		limit       int
		field, code string
	}{{"e", 0, "q", "too_short"}, {strings.Repeat("e", 101), 0, "q", "too_long"}, {"eins", 51, "limit", "invalid_value"},
		{"eins", -1, "limit", "invalid_value"}} {
		if _, err := e.s.SearchEpgChannels(t.Context(), tc.q, 0, tc.limit); !hasField(err, tc.field, tc.code) {
			t.Fatalf("q %q limit %d: %v", tc.q, tc.limit, err)
		}
	}

	// «Drei» has no suggestion; the channel found is accepted by hand and brings its programmes.
	found, err := e.s.SearchEpgChannels(t.Context(), "eins", two.ID, 0)
	if err != nil || len(found) != 1 {
		t.Fatalf("eins: %+v %v", found, err)
	}
	drei := e.channelsOf(list.ID)["Drei"].id
	c, err := e.s.SetChannelEpg(t.Context(), drei, model.LiveEpgMapping{EpgSourceID: found[0].SourceID, EpgChannelID: found[0].ID})
	if err != nil || c.EpgMode != model.LiveEpgManual || c.EpgSourceID != two.ID || c.EpgChannelID != "eins.de" {
		t.Fatalf("set: %+v %v", c, err)
	}
	e.s.bg.Wait() // the load the call started
	found, err = e.s.SearchEpgChannels(t.Context(), "eins", two.ID, 0)
	if err != nil || len(found) != 1 || found[0].Now == nil || found[0].Now.Title != "Sendung 0" {
		t.Fatalf("now of the mapped channel: %+v %v", found, err)
	}
}

const logoHost = "198.51.100.21:80"

// fakeRecoder writes a stand-in for the recoded WebP.
type fakeRecoder struct {
	mu    sync.Mutex
	calls int
}

func (f *fakeRecoder) FitImage(_ context.Context, _, _ string, outs []transcode.ImageOutput) error {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	return os.WriteFile(outs[0].Path, []byte("RIFF-webp"), 0o600)
}

// logoServer answers every path with a small PNG and counts the requests.
type logoServer struct {
	mu       sync.Mutex
	requests int
}

func (l *logoServer) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	l.mu.Lock()
	l.requests++
	l.mu.Unlock()
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	_, _ = w.Write(b.Bytes())
}

func (l *logoServer) count() int { l.mu.Lock(); defer l.mu.Unlock(); return l.requests }

// TestLogo is 10.3 and K31-S-05: the server fetches a logo itself, encodes it anew and serves it
// from the cache, versioned; a logo address with the credentials of the source is never asked; a
// viewer's request never reaches the provider.
func TestLogo(t *testing.T) {
	rec := &fakeRecoder{}
	ls := &logoServer{}
	lu := livetest.NewUpstream(ls)
	t.Cleanup(lu.Close)
	e, r := grantEnv(t, WithCacheDir(t.TempDir()), WithLogoRecoder(rec))
	r.set(logoHost, logoHost, lu)
	a := e.answer()
	a.set(listAddress, "#EXTM3U\n#EXTINF:-1 tvg-logo=\"http://198.51.100.21/eins.png\",Eins\nhttp://198.51.100.7/1.ts\n"+
		"#EXTINF:-1,Zwei\nhttp://198.51.100.7/2.ts\n")
	list := e.createList("Liste", listAddress, model.LiveSourceInput{})
	xaddr := "http://198.51.100.7/get.php?username=u-logo&password=pw-FAKE&type=m3u"
	a.set(xaddr, "#EXTM3U\n#EXTINF:-1 tvg-logo=\"http://198.51.100.21/x.png?k=pw-FAKE\",Drei\nhttp://198.51.100.7/3.ts\n")
	xl := e.createList("Panel-Liste", xaddr, model.LiveSourceInput{})
	e.s.bg.Wait()
	if ls.count() != 1 || rec.calls != 1 {
		t.Fatalf("%d logo requests, %d encodings; want one (the address with the password is never asked)", ls.count(), rec.calls)
	}
	viewer := viewerSession(1, 1, 10)
	chs, err := e.channels(t.Context(), nil, viewer)
	if err != nil {
		t.Fatal(err)
	}
	ids := e.channelsOf(list.ID)
	eins, zwei, drei := ids["Eins"].id, ids["Zwei"].id, e.channelsOf(xl.ID)["Drei"].id
	version := ""
	for _, c := range chs {
		if c.ID == eins {
			version = c.LogoVersion
		} else if c.LogoVersion != "" {
			t.Fatalf("channel %d has a logo version", c.ID)
		}
	}
	if len(version) != 68 || !strings.HasPrefix(version, "fit-") {
		t.Fatalf("logo version %q", version)
	}
	serve := func(s model.Session, id int64, v string) (*httptest.ResponseRecorder, error) {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/live/channels/"+strconv.FormatInt(id, 10)+"/logo?v="+v, nil)
		return w, e.s.ServeLogo(w, req, s, id)
	}
	w, err := serve(viewer, eins, version)
	if err != nil || w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/webp" ||
		w.Header().Get("Cache-Control") != "private, max-age=31536000, immutable" || w.Body.String() != "RIFF-webp" {
		t.Fatalf("logo: %d %v %v", w.Code, w.Header(), err)
	}
	for _, id := range []int64{zwei, drei, 9999} {
		if _, err := serve(viewer, id, ""); !errors.Is(err, model.ErrNotFound) {
			t.Fatalf("channel %d without a logo: %v", id, err)
		}
	}
	noRight := viewer
	noRight.Profile.LiveTV = false
	if _, err := serve(noRight, eins, version); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("without the right: %v", err)
	}
	// A logo in the cache is not fetched again; a viewer's request never reaches the provider.
	if err := e.s.FetchLogos(t.Context()); err == nil {
		t.Fatal("the logo with the password should count as failed")
	}
	if ls.count() != 1 {
		t.Fatalf("%d logo requests after the second run", ls.count())
	}
}
