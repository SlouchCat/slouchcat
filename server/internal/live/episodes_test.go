package live

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Episode data of the programme data (concept 32 package 3a, K32-T-33): a load stores it, and
// ChannelProgrammes returns it through the mapping the channel has now.

const (
	episodeHost = "198.51.100.21:80"
	episodeURL  = "http://198.51.100.21/epg.xml"
)

// episodeGuide answers every request with its body (no ETag, so every load reads it); status, if not 0,
// is answered instead.
type episodeGuide struct {
	mu     sync.Mutex
	body   string
	status int
}

func (g *episodeGuide) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	g.mu.Lock()
	body, status := g.body, g.status
	g.mu.Unlock()
	if status != 0 {
		w.WriteHeader(status)
		return
	}
	_, _ = w.Write([]byte(body))
}

func (g *episodeGuide) set(body string, status int) {
	g.mu.Lock()
	g.body, g.status = body, status
	g.mu.Unlock()
}

// episodeXMLTV is programme data around start: on eins.de a programme with every episode datum and one
// without, on zwei.de one with only a series id.
func episodeXMLTV(start time.Time) string {
	f := func(t time.Time) string { return t.UTC().Format("20060102150405 +0000") }
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><tv>`)
	b.WriteString(`<channel id="eins.de"><display-name>Eins</display-name></channel>`)
	b.WriteString(`<channel id="zwei.de"><display-name>Zwei</display-name></channel>`)
	fmt.Fprintf(&b, `<programme start="%s" stop="%s" channel="eins.de"><title>Die Reporter</title><sub-title>Spur im Schnee</sub-title>`+
		`<desc>Eine Folge.</desc><category>Dokumentation</category><category>Serie</category><date>2024</date>`+
		`<episode-num system="xmltv_ns">1.4.</episode-num><episode-num system="dd_progid">EP01234567.0012</episode-num>`+
		`<rating system="FSK"><value>12</value></rating><icon src="https://img.example/p.jpg"/></programme>`, f(start), f(start.Add(time.Hour)))
	fmt.Fprintf(&b, `<programme start="%s" stop="%s" channel="eins.de"><title>Nachrichten</title></programme>`,
		f(start.Add(time.Hour)), f(start.Add(90*time.Minute)))
	fmt.Fprintf(&b, `<programme start="%s" stop="%s" channel="zwei.de"><title>Fussball</title>`+
		`<episode-num system="dd_progid">SP07654321.0000</episode-num><episode-num system="onscreen">2x05</episode-num></programme>`,
		f(start), f(start.Add(2*time.Hour)))
	b.WriteString(`</tv>`)
	return b.String()
}

// episodeEnv is a started service with a programme source at episodeURL and a list whose channel «Eins»
// (tvg-id eins.de) is mapped to it by the first load; it returns the routes to fake providers, the id of
// «Eins» and the start of the programme data.
func episodeEnv(t *testing.T) (*env, *routes, int64, time.Time) {
	t.Helper()
	g := &episodeGuide{}
	u := livetest.NewUpstream(g)
	t.Cleanup(u.Close)
	e, _, r := panelEnv(t, WithCacheDir(t.TempDir()))
	r.set(episodeHost, episodeHost, u)
	a := e.answer()
	start := time.Now().Truncate(time.Hour)
	g.set(episodeXMLTV(start), 0)
	a.set(episodeURL, episodeXMLTV(start))
	if src := e.createList("Programm", episodeURL, model.LiveSourceInput{}); src.Kind != model.LiveSourceGuide {
		t.Fatalf("programme source: %+v", src)
	}
	a.set(listAddress, "#EXTM3U\n#EXTINF:-1 tvg-id=\"eins.de\",Eins\nhttp://198.51.100.7/1.ts\n")
	list := e.createList("Liste", listAddress, model.LiveSourceInput{})
	return e, r, e.channelsOf(list.ID)["Eins"].id, start
}

// TestChannelProgrammesWithEpisodes: a load stores the episode data, ChannelProgrammes returns it by start
// in the window, and a new mapping of the channel changes what it returns.
func TestChannelProgrammesWithEpisodes(t *testing.T) {
	e, _, id, start := episodeEnv(t)
	ctx := t.Context()
	if err := e.s.LoadGuides(ctx, false); err != nil {
		t.Fatal(err)
	}
	from, until := start.Add(-time.Hour), start.Add(6*time.Hour)
	// The programme channel the programmes were found in comes with them (concept 32 section 7.4).
	var source int64
	if err := e.db.Read.QueryRow(`SELECT epg_source_id FROM live_channels WHERE id = ?`, id).Scan(&source); err != nil {
		t.Fatal(err)
	}
	got, err := e.s.ChannelProgrammes(ctx, id, from, until)
	if err != nil {
		t.Fatal(err)
	}
	want := []ChannelProgramme{
		{Start: start.UTC(), End: start.Add(time.Hour).UTC(), Title: "Die Reporter", Subtitle: "Spur im Schnee", Description: "Eine Folge.",
			Season: 2, Episode: 5, EpisodeID: "EP01234567.0012", SeriesID: "EP01234567", Categories: []string{"Dokumentation", "Serie"}, Year: 2024,
			EPGSourceID: source, EPGChannelID: "eins.de"},
		{Start: start.Add(time.Hour).UTC(), End: start.Add(90 * time.Minute).UTC(), Title: "Nachrichten", EPGSourceID: source, EPGChannelID: "eins.de"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("programmes of «Eins»\n%+v\nwant\n%+v", got, want)
	}
	var cats string
	if err := e.db.Read.QueryRow(`SELECT categories FROM live_programmes WHERE title = 'Die Reporter'`).Scan(&cats); err != nil ||
		cats != `["Dokumentation","Serie"]` {
		t.Fatalf("stored categories %q (%v)", cats, err)
	}
	// The window bounds what comes back.
	if got, err := e.s.ChannelProgrammes(ctx, id, start.Add(time.Hour), until); err != nil || len(got) != 1 || got[0].Title != "Nachrichten" {
		t.Fatalf("later window: %+v %v", got, err)
	}
	// An unknown channel has none.
	if got, err := e.s.ChannelProgrammes(ctx, id+1000, from, until); err != nil || len(got) != 0 {
		t.Fatalf("unknown channel: %+v %v", got, err)
	}

	// Mapped by hand to zwei.de: nothing stored there yet, so nothing comes back; the next load stores the
	// programmes of zwei.de, and they come back. SetChannelEpg starts a load of its own; the lock of the
	// loads keeps it waiting until the state before it is read.
	e.s.guideMu.Lock()
	release := sync.OnceFunc(e.s.guideMu.Unlock)
	defer release()
	if _, err := e.s.SetChannelEpg(ctx, id, model.LiveEpgMapping{EpgSourceID: source, EpgChannelID: "zwei.de"}); err != nil {
		t.Fatal(err)
	}
	if got, err := e.s.ChannelProgrammes(ctx, id, from, until); err != nil || len(got) != 0 {
		t.Fatalf("after the new mapping, before a load: %+v %v", got, err)
	}
	release()
	if err := e.s.LoadGuides(ctx, true); err != nil {
		t.Fatal(err)
	}
	got, err = e.s.ChannelProgrammes(ctx, id, from, until)
	if err != nil {
		t.Fatal(err)
	}
	want = []ChannelProgramme{{Start: start.UTC(), End: start.Add(2 * time.Hour).UTC(), Title: "Fussball", Season: 2, Episode: 5,
		SeriesID: "SP07654321", EPGSourceID: source, EPGChannelID: "zwei.de"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("programmes of «Eins» mapped to zwei.de\n%+v\nwant\n%+v", got, want)
	}

	// Without a mapping the channel has none.
	if _, err := e.s.SetChannelEpg(ctx, id, model.LiveEpgMapping{}); err != nil {
		t.Fatal(err)
	}
	if got, err := e.s.ChannelProgrammes(ctx, id, from, until); err != nil || len(got) != 0 {
		t.Fatalf("without a mapping: %+v %v", got, err)
	}
}
