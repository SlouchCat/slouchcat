//go:build livetest

package xmltv

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
)

var simBase = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func startGuideSim(t *testing.T) *livetest.Sim {
	t.Helper()
	s, err := livetest.Start(livetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	for _, g := range livetest.Guides {
		s.SetGuide(string(g), livetest.GuideConfig{Guide: g, Base: simBase})
	}
	return s
}

// fetch downloads a guide as the import would (Accept-Encoding: identity, 09 2.2); a cut body
// comes back with its error.
func fetch(t *testing.T, url string) ([]byte, error) {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %d", url, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func parseURL(t *testing.T, url string, o Options) result {
	t.Helper()
	b, err := fetch(t, url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	if o.Now.IsZero() {
		o.Now = simBase.Add(12 * time.Hour)
	}
	return parseBytes(t, b, o)
}

// AK-L-104 over HTTP: the guide of the simulator raw, gzip, zip and bzip2, also under a wrong
// extension and with a lying Content-Encoding, gives the same programmes.
func TestSimFormats(t *testing.T) {
	s := startGuideSim(t)
	want := parseURL(t, s.URL("/epg/small.xml"), Options{})
	if want.err != nil || len(want.channels) != livetest.SmallChannels || len(want.programmes) < 200 {
		t.Fatalf("small: %v, %d channels, %d programmes, %+v", want.err, len(want.channels), len(want.programmes), want.rep.Counts)
	}
	for _, c := range []struct{ path, format string }{
		{"/epg/small.xml.gz", FormatGzip},
		{"/epg/small.zip", FormatZip},
		{"/epg/small.xml.bz2", FormatBzip2},
		{"/epg/small.xml?pack=zip", FormatZip},
		{"/epg/small.zip?pack=raw", FormatXML},
		{"/epg/small.xml.gz?pack=bzip2&ce=gzip", FormatBzip2},
	} {
		got := parseURL(t, s.URL(c.path), Options{})
		if got.err != nil || got.rep.Format != c.format {
			t.Fatalf("%s: %v, format %q", c.path, got.err, got.rep.Format)
		}
		if !reflect.DeepEqual(got.programmes, want.programmes) || !reflect.DeepEqual(got.channels, want.channels) {
			t.Fatalf("%s: other programmes", c.path)
		}
	}
	// Every field of the small guide arrives; the fifth channel writes +0100 for the same times.
	p := want.programmes[0]
	if p.Channel != "testsender-001.livetest" || p.Subtitle == "" || p.Description == "" || len(p.Categories) != 1 ||
		p.EpisodeNS == "" || p.EpisodeOnscreen == "" || p.ExtProgID == "" || !p.New || p.Year == 0 ||
		!strings.HasPrefix(p.Icon, s.URL("/logo/")) || want.channels[0].Icon == "" {
		t.Fatalf("first programme %+v", p)
	}
	var shrunk result
	if shrunk = parseURL(t, s.URL("/epg/shrunk.xml"), Options{}); 2*len(shrunk.programmes) >= len(want.programmes) {
		t.Fatalf("shrunk keeps %d of %d", len(shrunk.programmes), len(want.programmes))
	}
	// A break in the middle of reading leaves a cut file: truncated, never a partial state.
	s.SetGuide("cut", livetest.GuideConfig{Guide: livetest.GuideSmall, Base: simBase, Cut: 4000})
	b, err := fetch(t, s.URL("/epg/cut.xml.gz"))
	if err == nil {
		t.Fatal("no break")
	}
	wantCode(t, parseBytes(t, b, Options{Now: simBase}).err, CodeTruncated)
}

// AK-L-107, AK-L-108 over the guide "zones": the expected UTC times for a source in UTC and in
// Europe/Zurich, under TZ=UTC and TZ=Europe/Zurich.
func TestSimZones(t *testing.T) {
	s := startGuideSim(t)
	b, err := fetch(t, s.URL("/epg/zones.xml"))
	if err != nil {
		t.Fatal(err)
	}
	zrh := zurich(t)
	starts := func(res result, ch string) []string {
		var out []string
		for _, p := range res.programmes {
			if p.Channel == ch+".livetest" {
				out = append(out, p.Start.Format("2006-01-02 15:04")+"/"+p.Stop.Format("15:04"))
			}
		}
		return out
	}
	eachLocal(t, func(t *testing.T) {
		for _, c := range []struct {
			zone   *time.Location
			now    time.Time
			ch     string
			starts []string
		}{
			{nil, simBase, "offset", []string{"2026-12-01 12:00/13:00", "2026-12-01 13:00/14:00", "2026-12-01 14:00/15:00"}},
			{zrh, simBase, "offset", []string{"2026-12-01 12:00/13:00", "2026-12-01 13:00/14:00", "2026-12-01 14:00/15:00"}},
			{nil, simBase, "local", []string{"2026-12-01 12:00/13:00"}},
			{zrh, simBase, "local", []string{"2026-12-01 11:00/12:00"}},
			{zrh, simBase, "midnight", []string{"2026-12-02 00:30/01:30"}},
			{zrh, utc("2026-03-29 00:00"), "march", []string{"2026-03-29 00:30/01:00", "2026-03-29 01:00/01:30", "2026-03-29 01:30/02:30"}},
			{nil, utc("2026-03-29 00:00"), "march", []string{"2026-03-29 01:30/02:30", "2026-03-29 02:30/03:30", "2026-03-29 03:30/04:30"}},
			{zrh, utc("2026-10-25 00:00"), "october", []string{"2026-10-24 23:30/00:00", "2026-10-25 00:00/00:30",
				"2026-10-25 00:30/01:00", "2026-10-25 01:00/01:30", "2026-10-25 01:30/02:00", "2026-10-25 02:00/03:00"}},
		} {
			got := starts(mustParse(t, b, Options{Zone: c.zone, Now: c.now}), c.ch)
			if !reflect.DeepEqual(got, c.starts) {
				t.Errorf("%s in %v:\n got %v\nwant %v", c.ch, c.zone, got, c.starts)
			}
		}
	})
}

// AK-L-109 over the guides "fehlerhaft": each rule with its counter; AK-L-347 with day-10000.
func TestSimFaulty(t *testing.T) {
	s := startGuideSim(t)
	for _, c := range []struct {
		g    livetest.Guide
		code string
		kept int
		want func(Counts) bool
	}{
		{livetest.GuideNoTitle, "", 1, func(c Counts) bool { return c.NoTitle == 2 }},
		{livetest.GuideNoStart, "", 1, func(c Counts) bool { return c.BadStart == 2 }},
		{livetest.GuideNoStop, "", 3, func(c Counts) bool { return c.EndDerived == 1 && c.EndUnknown == 1 }},
		{livetest.GuideStopBefore, "", 1, func(c Counts) bool { return c.StopNotAfterStart == 2 }},
		{livetest.GuideOver24h, "", 1, func(c Counts) bool { return c.TooLong == 1 }},
		{livetest.GuideOverlap, "", 4, func(c Counts) bool { return c.Overlap == 4 }},
		{livetest.GuideDuplicate, "", 2, func(c Counts) bool { return c.Duplicate == 1 }},
		{livetest.GuideUnknownChannel, "", 1, func(c Counts) bool { return c.UnknownChannel == 1 }},
		{livetest.GuideControl, "", 1, func(c Counts) bool { return c.ControlChars == 3 }},
		{livetest.GuideNbsp, "", 1, func(Counts) bool { return true }},
		{livetest.GuideUTF8, "", 1, func(Counts) bool { return true }},
		{livetest.GuideUTF16, "", 1, func(Counts) bool { return true }},
		{livetest.GuideLatin1, "", 1, func(Counts) bool { return true }},
		{livetest.GuideCP1252, "", 1, func(Counts) bool { return true }},
		{livetest.GuideCharsetUnknown, CodeCharsetUnknown, 0, nil},
		{livetest.GuideLongFields, "", 1, func(c Counts) bool { return c.TruncatedFields == 2 && c.DroppedCategories == 2 && c.DroppedURLs == 1 }},
		{livetest.GuideTruncated, CodeTruncated, -1, nil},
		{livetest.GuideEmpty, CodeEmpty, 0, nil},
		{livetest.GuideUnmapped, "", 1, func(Counts) bool { return true }},
		{livetest.GuideDayLimit, "", 500, func(c Counts) bool { return c.OverDayLimit == 9500 && c.VeryShort == 500 }},
	} {
		t.Run(string(c.g), func(t *testing.T) {
			b, err := fetch(t, s.URL("/epg/"+string(c.g)+".xml"))
			if err != nil {
				t.Fatal(err)
			}
			res := parseBytes(t, b, Options{Now: simBase.Add(6 * time.Hour)})
			if c.code != "" {
				wantCode(t, res.err, c.code)
				return
			}
			if res.err != nil || len(res.programmes) != c.kept || !c.want(res.rep.Counts) {
				t.Fatalf("%v, %d programmes, %+v", res.err, len(res.programmes), res.rep.Counts)
			}
			switch c.g {
			case livetest.GuideNbsp:
				if p := res.programmes[0]; p.Title != "Film am Abend & mehr é" {
					t.Fatalf("%q", p.Title)
				}
			case livetest.GuideUTF8, livetest.GuideUTF16, livetest.GuideCP1252:
				if p := res.programmes[0]; p.Title != "Grüezi Bühl" || p.Description != "Straße, Genève, 5 €, «Zitat»" {
					t.Fatalf("%s: %q %q", res.rep.Charset, p.Title, p.Description)
				}
			case livetest.GuideLatin1:
				if p := res.programmes[0]; p.Description != "Straße, Genève, 5 ?, «Zitat»" {
					t.Fatalf("%q", p.Description)
				}
			}
		})
	}
	// "Datei ohne Sendungen für zugeordnete Sender": with the mapping of the small guide nothing
	// is left; the import holds it (09 3.6, package live/epg).
	b, _ := fetch(t, s.URL("/epg/unmapped.xml"))
	rep, err := Parse(context.Background(), bytes.NewReader(b), int64(len(b)), Options{Now: simBase}, Sink{
		Wanted: func(id string) bool { return strings.HasPrefix(id, "testsender-") },
	})
	if err != nil || rep.Programmes != 0 || rep.Counts.Unmapped != 1 {
		t.Fatalf("%v %+v", err, rep)
	}
}

// AK-L-257, AK-L-258 and SM-30 over the guides "feindlich".
func TestSimHostile(t *testing.T) {
	s := startGuideSim(t)
	for _, c := range []struct {
		g    livetest.Guide
		code string
	}{
		{livetest.GuideXXE, CodeXMLInvalid},
		{livetest.GuideHugeDesc, CodeElementTooLarge},
		{livetest.GuideGzipBomb, CodeRatio},
		{livetest.GuideZipTwo, CodeZipEntries},
		{livetest.GuideZipBzip2, CodeZipMethod},
		{livetest.GuideDoublePacked, CodeNestedCompression},
		{livetest.GuideDeep, CodeTooDeep},
		{livetest.GuideXZ, CodeFormatUnsupported},
	} {
		t.Run(string(c.g), func(t *testing.T) {
			b, err := fetch(t, s.URL("/epg/"+string(c.g)+".xml"))
			if err != nil {
				t.Fatal(err)
			}
			res := parseBytes(t, b, Options{Now: simBase})
			wantCode(t, res.err, c.code)
			if limit := max(100*int64(len(b)), DefaultLimits.RatioFloor); res.rep.UnpackedBytes > limit+1 {
				t.Fatalf("unpacked %d of limit %d", res.rep.UnpackedBytes, limit)
			}
		})
	}
	if st := s.Stats("/status/500"); st.Requests != 0 {
		t.Fatalf("the entity of the DOCTYPE was fetched %d times", st.Requests)
	}
	res := parseURL(t, s.URL("/epg/fts-operators.xml"), Options{})
	if res.err != nil || len(res.programmes) != 5 || res.programmes[0].Title != `"a* OR b* NEAR(` {
		t.Fatalf("%v %+v", res.err, res.programmes)
	}
}

// xmltv.php of the Xtream panel: the channels of the simulator with their epg_channel_id.
func TestSimXtreamGuide(t *testing.T) {
	s := startGuideSim(t)
	for _, n := range []string{"a", "b"} {
		l, err := livetest.ParseLoop(n, livetest.Synthetic(livetest.SynthOptions{}))
		if err != nil {
			t.Fatal(err)
		}
		if err = s.AddChannel(livetest.Channel{Name: n, Loop: l}); err != nil {
			t.Fatal(err)
		}
	}
	s.SetGuide(livetest.XtreamGuide, livetest.GuideConfig{Base: simBase, Pack: livetest.PackGzip})
	res := parseURL(t, s.URL("/xmltv.php?username="+livetest.XtreamUser+"&password="+livetest.XtreamPass), Options{})
	if res.err != nil || len(res.channels) != 2 || res.channels[0].ID != "a.livetest" || res.rep.Format != FormatGzip ||
		len(res.programmes) == 0 {
		t.Fatalf("%v %+v %d", res.err, res.channels, len(res.programmes))
	}
}

// The large guide as a stream (200 channels, 7 days, gzip): every programme in the window.
func TestSimLarge(t *testing.T) {
	s := startGuideSim(t)
	b, err := fetch(t, s.URL("/epg/large.xml.gz?channels=200&days=7"))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	res := mustParse(t, b, Options{Now: simBase, Days: 7, LookbackHours: 6})
	t.Logf("large: %d bytes packed, %d unpacked, %d programmes in %v", len(b), res.rep.UnpackedBytes, len(res.programmes), time.Since(start))
	if len(res.channels) != 200 || len(res.programmes) < 200*7*68 {
		t.Fatalf("%d channels, %d programmes, %+v", len(res.channels), len(res.programmes), res.rep.Counts)
	}
}
