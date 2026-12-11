package live

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Programme data (concept 31 section 13, package 6) against a fake XMLTV provider: K31-F-40, F-44,
// N-07.

const (
	guideHost = "198.51.100.20:80"
	guideURL  = "http://198.51.100.20/epg.xml"
)

// fakeGuide answers /epg.xml (and /epg.xml.gz packed) with XMLTV data around now, with an ETag; a
// request with the same If-None-Match gets 304. It counts the requests.
type fakeGuide struct {
	mu       sync.Mutex
	etag     string
	requests int
	revalid  int
}

func xmltvAround(now time.Time) string {
	f := func(t time.Time) string { return t.UTC().Format("20060102150405 +0000") }
	start := now.Add(-30 * time.Minute)
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><tv>`)
	b.WriteString(`<channel id="eins.de"><display-name>Eins</display-name></channel>`)
	b.WriteString(`<channel id="andere.de"><display-name>Ganz Anders</display-name></channel>`)
	for i := range 4 {
		s := start.Add(time.Duration(i) * time.Hour)
		fmt.Fprintf(&b, `<programme start="%s" stop="%s" channel="eins.de"><title>Sendung %d</title><desc>%s</desc></programme>`,
			f(s), f(s.Add(time.Hour)), i, strings.Repeat("x", 1500))
	}
	b.WriteString(`</tv>`)
	return b.String()
}

func (g *fakeGuide) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	g.requests++
	etag := g.etag
	if r.Header.Get("If-None-Match") != "" && r.Header.Get("If-None-Match") == etag {
		g.revalid++
		g.mu.Unlock()
		w.WriteHeader(http.StatusNotModified)
		return
	}
	g.mu.Unlock()
	if etag != "" {
		w.Header().Set("ETag", etag)
	}
	body := []byte(xmltvAround(time.Now()))
	if strings.HasSuffix(r.URL.Path, ".gz") || r.URL.Path == "/xmltv.php" {
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		_, _ = zw.Write(body)
		_ = zw.Close()
		body = buf.Bytes()
	}
	_, _ = w.Write(body)
}

func (g *fakeGuide) count() int { g.mu.Lock(); defer g.mu.Unlock(); return g.requests }

// guideEnv is a started service with the fake panel and the fake XMLTV provider.
func guideEnv(t *testing.T, opts ...Option) (*env, *fakePanel, *fakeGuide, *answers) {
	g := &fakeGuide{etag: `"v1"`}
	gu := livetest.NewUpstream(g)
	t.Cleanup(gu.Close)
	e, p, r := panelEnv(t, append([]Option{WithCacheDir(t.TempDir())}, opts...)...)
	r.set(guideHost, guideHost, gu)
	return e, p, g, e.answer()
}

// TestGuideFromEveryOrigin is K31-F-40: programme data from an own address, from the url-tvg of a
// list (gzip) and from the xmltv.php of a login (gzip) is loaded; a second load revalidates with
// the ETag.
func TestGuideFromEveryOrigin(t *testing.T) {
	e, _, g, a := guideEnv(t)
	a.set(guideURL, xmltvAround(time.Now()))
	own := e.createList("Programm", guideURL, model.LiveSourceInput{})
	if own.Kind != model.LiveSourceGuide {
		t.Fatalf("own address: %+v", own)
	}
	a.set(listAddress, "#EXTM3U url-tvg=\"http://198.51.100.20/epg.xml.gz\"\n#EXTINF:-1 tvg-id=\"eins.de\",Eins\nhttp://198.51.100.7/1.ts\n")
	list := e.createList("Liste", listAddress, model.LiveSourceInput{})
	e.createXtream("Panel") // its channel «Eins» has epg_channel_id eins.de
	if err := e.s.LoadGuides(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	all, err := e.s.ListSources(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	guides := 0
	for _, s := range all {
		if s.Kind == model.LiveSourceGuide {
			guides++
			if s.LastSync == nil || s.LastSync.Result != model.LiveSyncOK {
				t.Errorf("guide %q: %+v", s.Name, s.LastSync)
			}
		}
	}
	if guides != 3 {
		t.Fatalf("%d programme sources, want own, url-tvg and xmltv.php", guides)
	}
	// eins.de is in all three sources: rule 1 maps only an id of exactly one source, so both
	// channels «Eins» wait as suggestions (13.3 rule 3).
	sug, err := e.s.ListAdminChannels(t.Context(), model.LiveAdminChannelFilter{Filter: "guide_suggested"})
	if err != nil || len(sug) != 2 {
		t.Fatalf("suggested: %+v %v", sug, err)
	}
	// The second load revalidates with the ETag: nothing is read again.
	before := g.count()
	if err := e.s.LoadGuides(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	revalid := g.revalid
	g.mu.Unlock()
	// The own address and the url-tvg answer 304; the login's xmltv.php (no ETag there) is read again.
	if g.count()-before != 2 || revalid != 2 {
		t.Fatalf("second load: %d requests, %d revalidated", g.count()-before, revalid)
	}
	if got, _ := e.s.getSource(t.Context(), own.ID); got.LastSync == nil || got.LastSync.Result != model.LiveSyncUnchanged {
		t.Fatalf("unchanged guide: %+v", got.LastSync)
	}
	_ = list
}

// TestNowNextWithoutGuideCall is K31-F-44 and N-07: a channel mapped by id gets now and next from
// the table in memory; zapping and the channel list ask no programme source. The guide cuts the
// description to 1000 characters and takes 1 to 24 hours.
func TestNowNextWithoutGuideCall(t *testing.T) {
	e, _, g, a := guideEnv(t)
	a.set(listAddress, "#EXTM3U url-tvg=\""+guideURL+"\"\n#EXTINF:-1 tvg-id=\"eins.de\",Eins\nhttp://198.51.100.7/1.ts\n")
	list := e.createList("Liste", listAddress, model.LiveSourceInput{})
	if err := e.s.LoadGuides(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	calls := g.count()
	viewer := viewerSession(1, 1, 10)
	guide, err := e.s.Guide(t.Context(), nil, viewer, model.LiveGuideWindow{})
	if err != nil || len(guide) != 1 || len(guide[0].Programmes) < 4 {
		t.Fatalf("guide: %+v %v", guide, err)
	}
	for _, pr := range guide[0].Programmes {
		if len([]rune(pr.Description)) != guideDescMax {
			t.Fatalf("description of %d runes", len([]rune(pr.Description)))
		}
	}
	if _, err := e.s.Guide(t.Context(), nil, viewer, model.LiveGuideWindow{Hours: 25}); !hasField(err, "hours", "invalid_value") {
		t.Fatalf("25 hours: %v", err)
	}
	id := e.channelsOf(list.ID)["Eins"].id
	for range 5 {
		chs, err := e.s.ListChannels(t.Context(), nil, viewer)
		if err != nil || len(chs) != 1 || chs[0].Now == nil || chs[0].Now.Title != "Sendung 0" || chs[0].Next == nil ||
			chs[0].Next.Title != "Sendung 1" {
			t.Fatalf("list: %+v %v", chs, err)
		}
		f := e.fetch(viewer, id)
		f.cancel()
		if err := <-f.done; err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("zap: %v", err)
		}
	}
	if g.count() != calls {
		t.Fatalf("%d calls to the programme source while zapping", g.count()-calls)
	}
}

// TestEpgJob: the job live.epg.load loads the programme data; mapping by name works when the name
// is unique on both sides (13.3 rule 2).
func TestEpgJob(t *testing.T) {
	e, _, _, a := guideEnv(t)
	a.set(guideURL, xmltvAround(time.Now()))
	e.createList("Programm", guideURL, model.LiveSourceInput{})
	a.set(listAddress, "#EXTM3U\n#EXTINF:-1,Ganz Anders HD\nhttp://198.51.100.7/2.ts\n")
	list := e.createList("Liste", listAddress, model.LiveSourceInput{})
	if err := e.s.handleEpgLoad(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	chs, err := e.s.ListAdminChannels(t.Context(), model.LiveAdminChannelFilter{SourceID: list.ID})
	if err != nil || len(chs) != 1 || chs[0].EpgMode != model.LiveEpgByName || chs[0].EpgChannelID != "andere.de" {
		t.Fatalf("mapping by name: %+v %v", chs, err)
	}
}
