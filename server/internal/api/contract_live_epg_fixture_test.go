package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/epg"
	"github.com/slouchcat/slouchcat/server/internal/live/epg/xmltv"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// The programme data of the contract fixture (concept 28 stage 2): the real EPG service, mapping,
// guide and reminders of newLiveServices, wired as in cmd/slouchcat (live.go). seedLiveEPG uploads
// one XMLTV file as the EPG source «Fiktiv-XMLTV» and runs its import on a worker of the pool epg:
// the automatic mapping finds channel 1 by its tvg-id, channel 2 stays without programme data.
// Channel 1 has three programmes around the start of the test binary: one that ended, one that
// runs now (with an image, an episode, a genre and an age rating that nothing reads) and the next
// one. The image comes from a fetcher of the test (no network).

// The fixture programme data.
const (
	liveEPGTitle    = "Fiktivsendung"
	liveEPGXMLTVID  = "eins.fiktiv"
	liveEPGSource   = int64(1)
	liveEPGImageURL = "https://bilder.invalid/fiktivsendung.jpg"
	// liveUnknownReminder is a well-formed reminder id that no reminder has.
	liveUnknownReminder = "01J9FAKE0000000000000000RM"
)

var (
	// liveEPGNow is the clock of the fixture programmes: one time per test binary, so the
	// references the registry builds at start match those of each fixture.
	liveEPGNow = time.Now().UTC().Truncate(time.Minute)
	// The three programmes of channel 1: past (5 to 4 hours ago), running (from an hour ago for two
	// hours) and next (an hour from now for an hour).
	livePastStart    = liveEPGNow.Add(-5 * time.Hour)
	liveRunningStart = liveEPGNow.Add(-time.Hour)
	liveNextStart    = liveEPGNow.Add(time.Hour)
	livePastRef      = liveEPGRef(liveChannel1, livePastStart, "Fiktiv vorbei")
	liveRunningRef   = liveEPGRef(liveChannel1, liveRunningStart, liveEPGTitle)
	liveNextRef      = liveEPGRef(liveChannel1, liveNextStart, "Fiktiv danach")
	// liveEPGImageKey is the content key of the image of the running programme (the SHA-256 of
	// its address).
	liveEPGImageKey = liveEPGSHA(liveEPGImageURL)
	// liveEPGDay is the day of the running programme in Zurich.
	liveEPGDay    = liveRunningStart.In(liveZurich()).Format(time.DateOnly)
	liveGuidePath = fmt.Sprintf("/live/guide?from=%d&to=%d&limit=20", liveEPGNow.Add(-time.Hour).UnixMilli(),
		liveEPGNow.Add(2*time.Hour).UnixMilli())
)

func liveZurich() *time.Location {
	loc, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		panic(err)
	}
	return loc
}

func liveEPGSHA(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// liveEPGRef is the LiveProgrammeRef of a programme: channel, start in milliseconds and 8 hex
// digits of the SHA-256 of the normalised title (09 6.2).
func liveEPGRef(channelID int64, start time.Time, title string) string {
	return liveProgrammeRefOf(channelID, start, liveEPGSHA(xmltv.NormTitle(title))[:8])
}

func liveProgrammeRefOf(channelID int64, start time.Time, hash string) string {
	return strconv.FormatInt(channelID, 10) + "-" + strconv.FormatInt(start.UnixMilli(), 10) + "-" + hash
}

// liveEPGXMLTV is the XMLTV file of the fixture source.
func liveEPGXMLTV() string {
	stamp := func(t time.Time) string { return t.UTC().Format("20060102150405") + " +0000" }
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n<tv>\n")
	b.WriteString(`<channel id="` + liveEPGXMLTVID + `"><display-name>Fiktiv Eins</display-name></channel>` + "\n")
	b.WriteString(`<channel id="andere.fiktiv"><display-name>Fiktiv Anders</display-name></channel>` + "\n")
	fmt.Fprintf(&b, `<programme channel="%s" start="%s" stop="%s"><title>Fiktiv vorbei</title></programme>`+"\n",
		liveEPGXMLTVID, stamp(livePastStart), stamp(livePastStart.Add(time.Hour)))
	fmt.Fprintf(&b, `<programme channel="%s" start="%s" stop="%s"><title>%s</title><sub-title>Folge 1</sub-title>`+
		`<desc>Eine erfundene Sendung.</desc><category>Serie</category><episode-num system="xmltv_ns">0.0.</episode-num>`+
		`<icon src="%s"/><rating system="FSK"><value>18</value></rating></programme>`+"\n",
		liveEPGXMLTVID, stamp(liveRunningStart), stamp(liveRunningStart.Add(2*time.Hour)), liveEPGTitle, liveEPGImageURL)
	fmt.Fprintf(&b, `<programme channel="%s" start="%s" stop="%s"><title>Fiktiv danach</title></programme>`+"\n",
		liveEPGXMLTVID, stamp(liveNextStart), stamp(liveNextStart.Add(time.Hour)))
	b.WriteString("</tv>\n")
	return b.String()
}

// liveEPGJPEG is the image the fetcher of the fixture serves for every address: a grey 640×360
// JPEG.
var liveEPGJPEG = func() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 640, 360))
	for y := range 360 {
		for x := range 640 {
			img.Set(x, y, color.RGBA{R: 0x60, G: 0x60, B: 0x60, A: 0xff})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		panic(err)
	}
	return buf.Bytes()
}()

// imageFetcher serves liveEPGJPEG for every GET and counts the requests.
type imageFetcher struct{ gets chan string }

func (f imageFetcher) Get(_ context.Context, r catalog.Request) (*catalog.Response, error) {
	if f.gets != nil {
		select {
		case f.gets <- r.URL:
		default:
		}
	}
	return &catalog.Response{Body: io.NopCloser(bytes.NewReader(liveEPGJPEG)), ContentType: "image/jpeg"}, nil
}

// seedLiveEPG creates the fixture EPG source from an upload, runs its import on a worker of the
// pool epg of registry (as main does), checks the mapping of channel 1 and fetches the image of
// the running programme through its details.
func seedLiveEPG(t testing.TB, pf profileFixture, registry *jobs.Registry) {
	t.Helper()
	ctx := context.Background()
	l := pf.live
	up, err := l.cat.Upload(ctx, "xmltv", strings.NewReader(liveEPGXMLTV()))
	if err != nil {
		t.Fatalf("live epg fixture: upload: %v", err)
	}
	kind, name, zone := "file", "Fiktiv-XMLTV", "UTC"
	src, err := l.epg.CreateEPGSource(ctx, model.LiveEPGSourceWrite{Kind: &kind, Name: &name, UploadID: &up.ID, NaiveTZ: &zone,
		AdminID: pf.f.Account.ID})
	if err != nil {
		t.Fatalf("live epg fixture: create source: %v", err)
	}
	if src.ID != liveEPGSource {
		t.Fatalf("live epg fixture: source %d, want %d", src.ID, liveEPGSource)
	}
	runLiveEPGImport(t, pf.queue, registry, l.epg, liveEPGSource)
	m, err := l.mapping.EPGMappings(ctx, model.LiveEPGMappingQuery{})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range m.Items {
		want := "missing"
		if it.ChannelID == liveChannel1 {
			want = "auto"
		}
		if it.Mode != want {
			t.Fatalf("live epg fixture: channel %d mapped %q, want %q", it.ChannelID, it.Mode, want)
		}
	}
	// The session as the middleware resolves it: with the right «Live-TV» of grantLive.
	session, _, err := pf.a.Resolve(ctx, pf.pa.tokens["p18"])
	if err != nil {
		t.Fatal(err)
	}
	p, err := l.guide.Programme(ctx, session, liveRunningRef)
	if err != nil {
		t.Fatalf("live epg fixture: the running programme %s: %v", liveRunningRef, err)
	}
	if p.ImageKey != liveEPGImageKey {
		t.Fatalf("live epg fixture: the running programme has the image %q, want %s", p.ImageKey, liveEPGImageKey)
	}
}

// runLiveEPGImport runs the queued import of the EPG source id of svc on a worker of the pool epg
// of registry and waits until the source left the states new and running.
func runLiveEPGImport(t testing.TB, queue *jobs.Queue, registry *jobs.Registry, svc *epg.Service, id int64) model.LiveEPGSource {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	w := jobs.NewWorker(queue, "epg-1", vistest.Logger())
	registry.Attach(w, jobs.PoolEPG)
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.Run(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()
	deadline := time.Now().Add(20 * time.Second)
	for {
		list, err := svc.EPGSources(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, src := range list {
			if src.ID == id && src.State != "new" && src.State != "running" {
				if src.State != "ok" {
					t.Fatalf("live epg import of source %d: %s %s", id, src.State, src.StateReason)
				}
				return src
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("live epg import of source %d did not finish: %+v", id, list)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
