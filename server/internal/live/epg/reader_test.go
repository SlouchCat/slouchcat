package epg_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/epg"
)

var now = time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

func all(string) bool { return true }

// read spools and reads data with the limits.
func read(t *testing.T, data []byte, limits epg.Limits, opts epg.Options) (*epg.Guide, error) {
	t.Helper()
	dir := t.TempDir()
	f, err := epg.Spool(context.Background(), bytes.NewReader(data), dir, limits)
	if err != nil {
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("a failed spool left %v", entries)
		}
		return nil, err
	}
	defer func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	}()
	return f.Read(context.Background(), opts)
}

func channel(g *epg.Guide, id string) *epg.Channel {
	for i := range g.Channels {
		if g.Channels[i].ID == id {
			return &g.Channels[i]
		}
	}
	return nil
}

type prog struct{ start, stop, title string }

func progs(c *epg.Channel) []prog {
	var out []prog
	for _, p := range c.Programmes {
		out = append(out, prog{p.Start.Format("02T15:04"), p.Stop.Format("02T15:04"), p.Title})
	}
	return out
}

const basic = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE tv SYSTEM "xmltv.dtd">
<tv generator-info-name="test">
  <!-- a comment with <channel id="fake"> inside -->
  <channel id=" eins.de "><display-name>Das Neue HD</display-name><display-name>Das&#160;Neue&nbsp;HD</display-name><display-name>QRT&#x202e;</display-name></channel>
  <channel id="zwei.de"><display-name lang="de">XKT &amp; mehr</display-name></channel>
  <channel id="drei.de"><display-name>Drei</display-name></channel>
  <channel id=""><display-name>no id</display-name></channel>
  <programme start="20261211070000 +0000" stop="20261211083000 +0000" channel="eins.de"><title>Too old</title></programme>
  <programme start="20261211100000 +0000" stop="20261211113000 +0000" channel="eins.de"><title>Morgen</title><sub-title>Folge 1</sub-title><desc>Zeile eins
  und zwei


  drei</desc></programme>
  <programme start="20261211113000 +0000" channel="eins.de"><title lang="de">Mittag</title><title lang="en">Noon</title></programme>
  <programme start="20261211123000 +0000" stop="20261211140000 +0000" channel="eins.de"><title><![CDATA[Nach <Mittag>]]></title></programme>
  <programme start="20261211123000 +0000" stop="20261211133000 +0000" channel="eins.de"><title>Nachmittag &auml;ndert &unknown; sich</title></programme>
  <programme start="20261211130000 +0000" stop="20261211150000 +0000" channel="eins.de"><title>Überlappt</title></programme>
  <programme start="20261211160000 +0000" stop="20261211150000 +0000" channel="eins.de"><title>Ende vor Beginn</title></programme>
  <programme start="20261211170000 +0000" stop="20261211180000 +0000" channel="eins.de"><title></title></programme>
  <programme start="20261213130000 +0000" stop="20261213140000 +0000" channel="eins.de"><title>In 49 h</title></programme>
  <programme start="20261218130000 +0000" stop="20261218140000 +0000" channel="eins.de"><title>Zu weit</title></programme>
  <programme start="20261211200000 +0000" stop="20261211210000 +0000" channel="eins.de"><title>Abend</title></programme>
  <programme start="20261212100000 +0000" stop="20261212110000 +0000" channel="zwei.de"><title>Morgen in 22 h</title></programme>
  <programme start="20261213100000 +0000" stop="20261213110000 +0000" channel="drei.de"><title>In 46 h</title></programme>
  <programme start="20261211110000 +0000" stop="20261211130000 +0000" channel="vier.de"><title>Läuft</title></programme>
  <programme start="garbage" stop="20261211130000 +0000" channel="vier.de"><title>Bad time</title></programme>
</tv>
`

func TestReaderBasic(t *testing.T) {
	g, err := read(t, []byte(basic), epg.DefaultLimits, epg.Options{Now: now, Want: func(id string) bool { return id == "eins.de" }})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, c := range g.Channels {
		ids = append(ids, c.ID)
	}
	if want := []string{"eins.de", "zwei.de", "drei.de", "vier.de"}; !slices.Equal(ids, want) {
		t.Fatalf("channels %v, want %v", ids, want)
	}
	eins := channel(g, "eins.de")
	if want := []string{"Das Neue HD", "QRT"}; !slices.Equal(eins.Names, want) {
		t.Errorf("names %q, want %q", eins.Names, want)
	}
	if n := channel(g, "zwei.de").Names; !slices.Equal(n, []string{"XKT & mehr"}) {
		t.Errorf("names %q", n)
	}
	want := []prog{
		{"11T10:00", "11T11:30", "Morgen"},
		{"11T11:30", "11T12:30", "Mittag"},                           // no end: the next start
		{"11T12:30", "11T13:00", "Nachmittag ändert &unknown; sich"}, // same start: the last wins; overlap cut
		{"11T13:00", "11T15:00", "Überlappt"},
		{"11T20:00", "11T21:00", "Abend"},   // gaps stay gaps
		{"13T13:00", "13T14:00", "In 49 h"}, // kept since decision E-M24 (7 days ahead); 169 h is too far
	}
	if got := progs(eins); !slices.Equal(got, want) {
		t.Errorf("programmes\n%v\nwant\n%v", got, want)
	}
	if d := eins.Programmes[0]; d.Subtitle != "Folge 1" || d.Description != "Zeile eins\nund zwei\n\ndrei" {
		t.Errorf("subtitle %q, description %q", d.Subtitle, d.Description)
	}
	if channel(g, "zwei.de").Programmes != nil {
		t.Error("programmes of an unwanted channel kept")
	}
	sum := []struct {
		id       string
		upcoming bool
		current  string
	}{{"eins.de", true, "Mittag"}, {"zwei.de", true, ""}, {"drei.de", false, ""}, {"vier.de", true, "Läuft"}}
	for _, s := range sum {
		c := channel(g, s.id)
		if c.Upcoming != s.upcoming || c.Current != s.current {
			t.Errorf("%s: upcoming %v current %q, want %v %q", s.id, c.Upcoming, c.Current, s.upcoming, s.current)
		}
	}
}

// TestReaderTimezones (K31-F-43): times without a zone are UTC, or in the substitute zone of the
// source; summer and winter time come out right in March and October.
func TestReaderTimezones(t *testing.T) {
	zurich, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		t.Fatal(err)
	}
	doc := `<tv><channel id="c"/>
<programme start="20270328013000" stop="20270328033000" channel="c"><title>Umstellung März</title></programme>
<programme start="20271031013000" stop="20271031033000" channel="c"><title>Umstellung Oktober</title></programme>
<programme start="20270601200000 +0200" stop="2027060121" channel="c"><title>Mit Zone</title></programme>
<programme start="20270101" stop="20270101Z" channel="c"><title>Kurz</title></programme>
</tv>`
	cases := []struct {
		zone *time.Location
		now  time.Time
		want []string
	}{
		{zurich, time.Date(2027, 3, 28, 1, 0, 0, 0, time.UTC), []string{"2027-03-28T00:30:00Z", "2027-03-28T01:30:00Z"}},
		{zurich, time.Date(2027, 10, 31, 1, 0, 0, 0, time.UTC), []string{"2027-10-30T23:30:00Z", "2027-10-31T02:30:00Z"}},
		{nil, time.Date(2027, 3, 28, 1, 0, 0, 0, time.UTC), []string{"2027-03-28T01:30:00Z", "2027-03-28T03:30:00Z"}},
		{zurich, time.Date(2027, 6, 1, 18, 0, 0, 0, time.UTC), []string{"2027-06-01T18:00:00Z", "2027-06-01T19:00:00Z"}},
		{nil, time.Date(2027, 1, 1, 1, 0, 0, 0, time.UTC), nil}, // start equals stop: dropped
	}
	for _, tc := range cases {
		g, err := read(t, []byte(doc), epg.DefaultLimits, epg.Options{Now: tc.now, Zone: tc.zone, Want: all})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, p := range g.Channels[0].Programmes {
			got = append(got, p.Start.Format(time.RFC3339), p.Stop.Format(time.RFC3339))
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("zone %v now %v: %v, want %v", tc.zone, tc.now, got, tc.want)
		}
	}
}

// TestReaderNestedEntities: declared entities are never expanded (billion laughs).
func TestReaderNestedEntities(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?><!DOCTYPE tv [<!ENTITY lol "lol">`)
	for i := 1; i <= 9; i++ {
		fmt.Fprintf(&b, `<!ENTITY lol%d "%s">`, i, strings.Repeat(fmt.Sprintf("&lol%d;", i-1), 10))
	}
	b.WriteString(`<!ENTITY ext SYSTEM "file:///etc/passwd">]><tv><channel id="c"><display-name>&lol9;&ext;</display-name></channel></tv>`)
	g, err := read(t, []byte(b.String()), epg.DefaultLimits, epg.Options{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if n := g.Channels[0].Names; len(n) != 1 || len(n[0]) > 64 || strings.Contains(n[0], "root") {
		t.Errorf("names %q", n)
	}
}

func gz(t *testing.T, data []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestReaderGzip(t *testing.T) {
	g, err := read(t, gz(t, []byte(basic)), epg.DefaultLimits, epg.Options{Now: now, Want: all})
	if err != nil || len(g.Channels) != 4 {
		t.Fatalf("gzip: %v, %v", g, err)
	}
	// A small gzip whose content is over the limit after unpacking (a bomb): named error. The limit
	// is lowered, so the test unpacks 64 MB instead of 1 GB.
	limits := epg.DefaultLimits
	limits.Unpacked = 16 << 20
	bomb := gz(t, slices.Concat([]byte("<tv>"), make([]byte, 64<<20), []byte("</tv>")))
	if _, err := read(t, bomb, limits, epg.Options{Now: now}); !errors.Is(err, epg.ErrTooLarge) {
		t.Errorf("bomb: %v", err)
	}
	broken := gz(t, []byte(basic))
	broken = append(broken[:len(broken)/2], bytes.Repeat([]byte{0xff}, 100)...)
	if _, err := read(t, broken, epg.DefaultLimits, epg.Options{Now: now}); !errors.Is(err, epg.ErrGzip) {
		t.Errorf("broken gzip: %v", err)
	}
	limits = epg.DefaultLimits
	limits.Packed = 100
	if _, err := read(t, []byte(basic), limits, epg.Options{Now: now}); !errors.Is(err, epg.ErrTooLarge) {
		t.Errorf("packed: %v", err)
	}
}

// TestReaderHugeField: a text field of 100 MB is cut to 64 KiB without being loaded.
func TestReaderHugeField(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "huge.xml")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(f, `<tv><channel id="c"/><programme start="20261211110000" stop="20261211130000" channel="c"><title>Lang</title><desc>`)
	chunk := []byte(strings.Repeat("äöü &amp; x ", 1<<16))
	for written := 0; written < 100<<20; written += len(chunk) {
		if _, err := f.Write(chunk); err != nil {
			t.Fatal(err)
		}
	}
	_, _ = io.WriteString(f, `</desc></programme></tv>`)
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	spool, err := epg.Spool(context.Background(), in, dir, epg.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = spool.Close() }()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	g, err := spool.Read(context.Background(), epg.Options{Now: now, Want: all})
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	d := g.Channels[0].Programmes[0].Description
	if len(d) > 64<<10 || len(d) < 40<<10 || !strings.HasPrefix(d, "äöü & x") {
		t.Errorf("description of %d bytes: %.20q", len(d), d)
	}
	if alloc := after.TotalAlloc - before.TotalAlloc; alloc > 16<<20 {
		t.Errorf("reading allocated %d MB", alloc>>20)
	}
}

func TestReaderBroken(t *testing.T) {
	cases := []struct {
		name string
		data string
		err  error
	}{
		{"truncated", basic[:len(basic)/2], epg.ErrTruncated},
		{"no xmltv", `<html><body>Not found</body></html>`, epg.ErrTruncated},
		{"empty", ``, epg.ErrTruncated},
		{"unknown encoding", `<?xml version="1.0" encoding="x-klingon"?><tv></tv>`, epg.ErrSyntax},
		{"invalid utf-8", "<tv><channel id=\"c\"><display-name>\xff\xfe</display-name></channel></tv>", epg.ErrSyntax},
		{"no element name", `<tv><channel id="c"/><=></tv>`, epg.ErrSyntax},
		{"tag over the limit", `<tv><channel id="` + strings.Repeat("x", 70<<10) + `"/></tv>`, epg.ErrSyntax},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := read(t, []byte(tc.data), epg.DefaultLimits, epg.Options{Now: now}); !errors.Is(err, tc.err) {
				t.Errorf("err = %v, want %v", err, tc.err)
			}
		})
	}
}

// TestReaderEncoding: a declared foreign encoding is read.
func TestReaderEncoding(t *testing.T) {
	doc := "<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?><tv><channel id=\"c\"><display-name>M\xfcnchen</display-name></channel></tv>"
	g, err := read(t, []byte(doc), epg.DefaultLimits, epg.Options{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if n := g.Channels[0].Names; !slices.Equal(n, []string{"München"}) {
		t.Errorf("names %q", n)
	}
}

func TestReaderLimits(t *testing.T) {
	var b strings.Builder
	b.WriteString("<tv>")
	for i := range 3 {
		fmt.Fprintf(&b, `<channel id="c%d"/>`, i)
	}
	for h := range 10 {
		fmt.Fprintf(&b, `<programme start="202612111%d0000" stop="202612111%d3000" channel="c0"><title>P%d</title></programme>`, h, h, h)
	}
	b.WriteString(`<programme start="20261211110000" stop="20261211113000" channel="c2"><title>X</title></programme></tv>`)
	limits := epg.DefaultLimits
	limits.Channels, limits.Programmes = 2, 3
	g, err := read(t, []byte(b.String()), limits, epg.Options{Now: now, Want: all})
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Channels) != 2 || !g.Capped {
		t.Errorf("%d channels, capped %v", len(g.Channels), g.Capped)
	}
	if p := g.Channels[0].Programmes; len(p) != 3 || p[0].Title != "P0" {
		t.Errorf("programmes %v", p)
	}

	dir := t.TempDir()
	f, err := epg.Spool(context.Background(), strings.NewReader(b.String()), dir, epg.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.Read(ctx, epg.Options{Now: now}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled read: %v", err)
	}
}

// TestReaderNear: of a channel whose programmes are not kept the read says what runs and what follows,
// at most nearMax, by start whatever the order of the file; a missing end is the next start.
func TestReaderNear(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	prog := func(start, stop, title string) string {
		if stop != "" {
			stop = ` stop="20261222` + stop + `00 +0000"`
		}
		return `<programme start="20261222` + start + `00 +0000"` + stop + ` channel="a"><title>` + title + `</title></programme>`
	}
	f, err := epg.Spool(t.Context(), strings.NewReader(`<tv><channel id="a"/>`+prog("1500", "1600", "E")+prog("1130", "", "B")+prog("1300", "1430", "C")+
		prog("1000", "1130", "A")+prog("1400", "1500", "D")+prog("1700", "", "G")+prog("1600", "1700", "F")+`</tv>`), t.TempDir(), epg.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	g, err := f.Read(t.Context(), epg.Options{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range g.Channels[0].Near {
		got = append(got, p.Title+p.Start.Format(" 15:04")+p.Stop.Format("-15:04"))
	}
	if s := strings.Join(got, ","); s != "B 11:30-13:00,C 13:00-14:00,D 14:00-15:00,E 15:00-16:00" {
		t.Fatalf("near %s", s)
	}
}
