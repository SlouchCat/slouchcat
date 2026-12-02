//go:build livetest

package livetest

import (
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"strings"
	"time"
)

// Guide names an XMLTV test guide (test plan 17 section 2.3). Every guide is generated, all
// channels, titles and programmes are made up ("Testsender 001"); no programme image, only one
// reference to a logo of the simulator.
type Guide string

const (
	// Sets "klein", "gross", "Zeitzonen".
	GuideSmall  Guide = "small"  // 5 channels (the tvg-ids of the M3U corpora), 2 days from the base, about 240 programmes, every field
	GuideShrunk Guide = "shrunk" // GuideSmall with 40 % of its programmes (under the 50 % of 09 3.6)
	GuideZones  Guide = "zones"  // offsets, times without offset, both clock changes of 2026 in Zurich, the day boundary (fixed dates)
	// Set "serien" (stage 6, interpretation Z-20): five days from the base in Zurich time with its
	// offset (a base before 25 October 2026 crosses the clock change), episodes, reruns marked with
	// previously-shown, programmes without the statement, one over midnight, the same programme on two
	// channels and a similar title.
	GuideSeries Guide = "serien"
	GuideLarge  Guide = "large" // 5'000 channels, 7 days, about 2.4 million programmes, written as a stream (never a file in the repo)
	// Set "fehlerhaft": one guide per rule of 09 section 4.
	GuideNoTitle        Guide = "no-title"
	GuideNoStart        Guide = "no-start"
	GuideNoStop         Guide = "no-stop" // a programme without stop before another and one at the end
	GuideStopBefore     Guide = "stop-before-start"
	GuideOver24h        Guide = "over-24h"
	GuideOverlap        Guide = "overlap"
	GuideDuplicate      Guide = "duplicate"
	GuideUnknownChannel Guide = "unknown-channel"
	GuideControl        Guide = "control-chars"
	GuideNbsp           Guide = "nbsp"
	GuideUTF8           Guide = "charset-utf-8"
	GuideUTF16          Guide = "charset-utf-16" // little endian with byte order mark
	GuideLatin1         Guide = "charset-iso-8859-1"
	GuideCP1252         Guide = "charset-windows-1252"
	GuideCharsetUnknown Guide = "charset-unknown"
	GuideLongFields     Guide = "long-fields"
	GuideTruncated      Guide = "truncated"
	GuideEmpty          Guide = "empty"
	GuideUnmapped       Guide = "unmapped"  // programmes only for a channel no M3U corpus has
	GuideDayLimit       Guide = "day-10000" // 10'000 programmes of testsender-001 in one day (SM-53)
	// Set "feindlich" (SM-28, SM-29, SM-30). These are packed as they are, whatever the path asks.
	GuideXXE          Guide = "xxe"             // <!DOCTYPE> with a system identifier, internal entities and &xxe;
	GuideHugeDesc     Guide = "huge-desc"       // a <desc> of 2 GB, gzip of 2'048 members (about 2 MB)
	GuideGzipBomb     Guide = "gzip-bomb"       // gzip of about 1:1000, 200 MiB unpacked
	GuideZipTwo       Guide = "zip-two-entries" // zip with two .xml entries
	GuideZipBzip2     Guide = "zip-bzip2"       // zip whose entry uses method 12 (bzip2)
	GuideDoublePacked Guide = "double-packed"   // gzip of a gzip
	GuideDeep         Guide = "deep"            // elements 40 deep
	GuideFTS          Guide = "fts-operators"   // titles with FTS5 syntax for the programme search
	GuideXZ           Guide = "xz"              // xz magic bytes (refused, 09 O-1)
)

// Guides lists every guide.
var Guides = []Guide{
	GuideSmall, GuideShrunk, GuideZones, GuideSeries, GuideLarge,
	GuideNoTitle, GuideNoStart, GuideNoStop, GuideStopBefore, GuideOver24h, GuideOverlap, GuideDuplicate,
	GuideUnknownChannel, GuideControl, GuideNbsp, GuideUTF8, GuideUTF16, GuideLatin1, GuideCP1252,
	GuideCharsetUnknown, GuideLongFields, GuideTruncated, GuideEmpty, GuideUnmapped, GuideDayLimit,
	GuideXXE, GuideHugeDesc, GuideGzipBomb, GuideZipTwo, GuideZipBzip2, GuideDoublePacked, GuideDeep, GuideFTS, GuideXZ,
}

// Packing of a served guide (09 2.2).
const (
	PackRaw   = "raw"
	PackGzip  = "gzip"
	PackZip   = "zip"
	PackBzip2 = "bzip2"
)

// packed reports whether g is written packed already (hostile guides) and in what.
func (g Guide) packed() string {
	switch g {
	case GuideHugeDesc, GuideGzipBomb, GuideDoublePacked:
		return PackGzip
	case GuideZipTwo, GuideZipBzip2:
		return PackZip
	case GuideXZ:
		return "xz"
	}
	return ""
}

// FileName is the name of g as a file: .xml, or the extension of its own packing.
func (g Guide) FileName() string {
	switch g.packed() {
	case PackGzip:
		return string(g) + ".xml.gz"
	case PackZip:
		return string(g) + ".zip"
	case "xz":
		return string(g) + ".xml.xz"
	}
	return string(g) + ".xml"
}

// GuideOptions shape a written guide.
type GuideOptions struct {
	// Base is the first day of the guides with relative dates (UTC midnight; zero: today).
	Base time.Time
	// URL is the simulator address the guide points at (logo of GuideSmall).
	URL string
	// Channels and Days size GuideLarge (default 5'000 and 7).
	Channels, Days int
	// Names are the channels of the simulator (for the Xtream guide); unused otherwise.
	Names []NamedChannel
}

// NamedChannel is a channel of a guide: xmltv id and display name.
type NamedChannel struct{ ID, Name string }

func (o GuideOptions) base() time.Time {
	if o.Base.IsZero() {
		return time.Now().UTC().Truncate(24 * time.Hour)
	}
	return o.Base.UTC()
}

// SmallChannels is the number of channels of GuideSmall; their ids are testsender-001.livetest
// and on, as in the M3U corpora.
const SmallChannels = 5

// WriteGuide writes guide g unpacked (or, for the hostile guides, packed as they are) to w.
func WriteGuide(w io.Writer, g Guide, o GuideOptions) error {
	bw := bufio.NewWriterSize(w, 64<<10)
	x := &xw{w: bw}
	switch g {
	case GuideSmall:
		x.small(o, 1)
	case GuideShrunk:
		x.small(o, 0.4)
	case GuideZones:
		x.zones()
	case GuideSeries:
		x.series(o)
	case GuideLarge:
		x.large(o)
	case GuideNoTitle, GuideNoStart, GuideNoStop, GuideStopBefore, GuideOver24h, GuideOverlap, GuideDuplicate,
		GuideUnknownChannel, GuideControl, GuideNbsp, GuideLongFields, GuideUnmapped, GuideDayLimit:
		x.fault(g, o.base())
	case GuideUTF8, GuideUTF16, GuideLatin1, GuideCP1252, GuideCharsetUnknown:
		x.charset(g, o.base())
	case GuideTruncated:
		var b bytes.Buffer
		if err := WriteGuide(&b, GuideSmall, o); err != nil {
			return err
		}
		x.s(b.String()[:b.Len()/2])
	case GuideEmpty:
	case GuideXXE:
		x.s(`<?xml version="1.0"?>` + "\n" + `<!DOCTYPE tv SYSTEM "` + o.URL + `/epg/xmltv.dtd" [` + "\n" +
			`<!ENTITY xxe SYSTEM "` + o.URL + `/status/500">` + "\n" + `<!ENTITY lol "lol">` + "\n" +
			`<!ENTITY lol2 "&lol;&lol;&lol;&lol;&lol;&lol;&lol;&lol;&lol;&lol;">` + "\n]>\n<tv>\n")
		x.channel("testsender-001.livetest", "Testsender 001", "")
		x.s(`<programme channel="testsender-001.livetest" start="` + stamp(o.base().Add(10*time.Hour), "+0000") +
			`"><title>&xxe;</title><desc>&lol2;</desc></programme>` + "\n</tv>\n")
	case GuideHugeDesc:
		x.err = hugeDesc(bw, o.base())
	case GuideGzipBomb:
		x.err = gzipBomb(bw)
	case GuideZipTwo:
		var b bytes.Buffer
		if err := WriteGuide(&b, GuideSmall, o); err != nil {
			return err
		}
		x.err = zipEntries(bw, zipItem{"guide-a.xml", zip.Deflate, b.Bytes()}, zipItem{"guide-b.xml", zip.Deflate, b.Bytes()})
	case GuideZipBzip2:
		var b, bz bytes.Buffer
		if err := WriteGuide(&b, GuideSmall, o); err != nil {
			return err
		}
		if err := writeBzip2(&bz, b.Bytes()); err != nil {
			return err
		}
		x.err = zipEntries(bw, zipItem{"guide.xml", 12, bz.Bytes()})
	case GuideDoublePacked:
		var b, inner bytes.Buffer
		if err := WriteGuide(&b, GuideSmall, o); err != nil {
			return err
		}
		if err := Pack(&inner, PackGzip, b.Bytes()); err != nil {
			return err
		}
		x.err = Pack(bw, PackGzip, inner.Bytes())
	case GuideDeep:
		x.s("<tv>" + strings.Repeat("<deep>", 40) + strings.Repeat("</deep>", 40) + "</tv>\n")
	case GuideFTS:
		x.fts(o.base())
	case GuideXZ:
		x.s("\xFD7zXZ\x00\x00\x04\xE6\xD6\xB4\x46\x02\x00\x21\x01\x16\x00\x00\x00")
	default:
		return fmt.Errorf("livetest: no guide %q", g)
	}
	if x.err != nil {
		return x.err
	}
	return bw.Flush()
}

// Pack writes raw packed as pack (09 2.2): raw, gzip, zip with one entry guide.xml, bzip2.
func Pack(w io.Writer, pack string, raw []byte) error {
	switch pack {
	case PackRaw, "":
		_, err := w.Write(raw)
		return err
	case PackGzip:
		zw := gzip.NewWriter(w)
		if _, err := zw.Write(raw); err != nil {
			return err
		}
		return zw.Close()
	case PackZip:
		return zipEntries(w, zipItem{"guide.xml", zip.Deflate, raw})
	case PackBzip2:
		return writeBzip2(w, raw)
	}
	return fmt.Errorf("livetest: no packing %q", pack)
}

type zipItem struct {
	name   string
	method uint16
	data   []byte
}

func zipEntries(w io.Writer, items ...zipItem) error {
	zw := zip.NewWriter(w)
	for _, it := range items {
		var f io.Writer
		var err error
		if it.method == zip.Deflate || it.method == zip.Store {
			f, err = zw.CreateHeader(&zip.FileHeader{Name: it.name, Method: it.method})
		} else {
			f, err = zw.CreateRaw(&zip.FileHeader{Name: it.name, Method: it.method,
				CompressedSize64: uint64(len(it.data)), UncompressedSize64: uint64(len(it.data))})
		}
		if err != nil {
			return err
		}
		if _, err = f.Write(it.data); err != nil {
			return err
		}
	}
	return zw.Close()
}

// xw writes XMLTV.
type xw struct {
	w   *bufio.Writer
	err error
}

func (x *xw) s(v string) {
	if x.err == nil {
		_, x.err = x.w.WriteString(v)
	}
}

func (x *xw) f(format string, args ...any) { x.s(fmt.Sprintf(format, args...)) }

func (x *xw) head() {
	x.s(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<!DOCTYPE tv SYSTEM "xmltv.dtd">` + "\n" +
		`<tv generator-info-name="livetest" source-info-name="Slouchcat simulator">` + "\n")
}

func (x *xw) channel(id, name, icon string) {
	x.f(`<channel id="%s"><display-name lang="de">%s</display-name>`, id, name)
	if icon != "" {
		x.f(`<icon src="%s"/>`, icon)
	}
	x.s("</channel>\n")
}

// stamp writes t in XMLTV form with the given offset ("" none).
func stamp(t time.Time, off string) string {
	if off == "" {
		return t.Format("20060102150405")
	}
	loc := time.UTC
	if off != "+0000" {
		o, _ := time.Parse("-0700", off)
		_, sec := o.Zone()
		loc = time.FixedZone(off, sec)
	}
	return t.In(loc).Format("20060102150405") + " " + off
}

// prog writes a programme; stop zero leaves the attribute out.
func (x *xw) prog(ch string, start, stop time.Time, off, inner string) {
	x.f(`<programme channel="%s" start="%s"`, ch, stamp(start, off))
	if !stop.IsZero() {
		x.f(` stop="%s"`, stamp(stop, off))
	}
	x.s(">" + inner + "</programme>\n")
}

var smallTitles = []string{"Abendnachrichten", "Tierwelt kompakt", "Kochstudio", "Krimi am Abend", "Wetter", "Sport heute", "Film des Tages", "Kinderstunde"}

// SmallDurations is the cycle of programme lengths of GuideSmall (minutes): each channel fills
// two days from the base with it, channel n starting at the (n-1)th length.
var SmallDurations = []int{45, 60, 90, 30, 75}

// small writes GuideSmall; keep < 1 leaves out programmes (every one whose number modulo 5 is
// not below keep*5), with the same base and channels.
func (x *xw) small(o GuideOptions, keep float64) {
	base := o.base()
	x.head()
	for c := 1; c <= SmallChannels; c++ {
		x.channel(fmt.Sprintf("testsender-%03d.livetest", c), fmt.Sprintf("Testsender %03d", c), fmt.Sprintf("%s/logo/%d.png", o.URL, c))
	}
	for c := 1; c <= SmallChannels; c++ {
		id := fmt.Sprintf("testsender-%03d.livetest", c)
		off := "+0000"
		if c == SmallChannels {
			off = "+0100" // the same instants, written with another offset
		}
		t := base
		for i := 0; t.Before(base.Add(48 * time.Hour)); i++ {
			d := time.Duration(SmallDurations[(i+c-1)%len(SmallDurations)]) * time.Minute
			if float64(i%5) < keep*5 {
				x.prog(id, t, t.Add(d), off, smallInner(o, c, i))
			}
			t = t.Add(d)
		}
	}
	x.s("</tv>\n")
}

func smallInner(o GuideOptions, c, i int) string {
	title := smallTitles[(i+c)%len(smallTitles)]
	var b strings.Builder
	fmt.Fprintf(&b, `<title lang="de">%s</title><title lang="en">Test show %d</title>`, title, i+1)
	fmt.Fprintf(&b, `<sub-title lang="de">Folge %d</sub-title>`, i+1)
	fmt.Fprintf(&b, `<desc lang="de">Erfundene Sendung %d auf Testsender %03d. Keine echten Inhalte.</desc>`, i+1, c)
	fmt.Fprintf(&b, `<category lang="de">%s</category><category lang="en">Test</category>`, []string{"Nachrichten", "Dokumentation", "Unterhaltung", "Krimi", "Sport"}[(i+c)%5])
	fmt.Fprintf(&b, `<episode-num system="xmltv_ns">0.%d.</episode-num><episode-num system="onscreen">S1 E%d</episode-num>`, i, i+1)
	if c == 1 {
		fmt.Fprintf(&b, `<episode-num system="dd_progid">EP%06d.%04d</episode-num>`, c, i)
	}
	if i%4 == 3 {
		b.WriteString(`<previously-shown/>`)
	}
	if i%3 == 0 {
		b.WriteString(`<new/>`)
	}
	fmt.Fprintf(&b, `<date>%d</date>`, 2000+i%26)
	if i == 0 && c == 1 {
		fmt.Fprintf(&b, `<icon src="%s/logo/%d.png"/>`, o.URL, 100+c)
	}
	return b.String()
}

// zones writes GuideZones: fixed dates, one channel per case (17 2.3 "Zeitzonen").
func (x *xw) zones() {
	x.head()
	for _, c := range []string{"offset", "local", "march", "october", "midnight"} {
		x.channel(c+".livetest", "Zone "+c, "")
	}
	p := func(ch, start, stop, title string) {
		x.f(`<programme channel="%s.livetest" start="%s" stop="%s"><title>%s</title></programme>`+"\n", ch, start, stop, title)
	}
	// With offsets: +0100, -0500 and Z, one after the other from 12:00 UTC on 1 December 2026.
	p("offset", "20261201130000 +0100", "20261201140000 +0100", "Plus eins")
	p("offset", "20261201080000 -0500", "20261201090000 -0500", "Minus fuenf")
	p("offset", "20261201140000 Z", "20261201150000 Z", "Zulu")
	// Without offset: the zone of the source decides (UTC: 12:00 UTC; Europe/Zurich: 11:00 UTC).
	p("local", "20261201120000", "20261201130000", "Mittag")
	// The night of 29 March 2026: 02:00 to 03:00 does not exist in Zurich.
	p("march", "20260329013000", "20260329023000", "Vor der Umstellung")
	p("march", "20260329023000", "20260329033000", "In der Luecke")
	p("march", "20260329033000", "20260329043000", "Danach")
	// The night of 25 October 2026: 02:00 to 03:00 comes twice in Zurich.
	p("october", "20261025013000", "20261025020000", "Eins")
	p("october", "20261025020000", "20261025023000", "Zwei Sommer")
	p("october", "20261025023000", "20261025020000", "Drei Sommer")
	p("october", "20261025020000", "20261025023000", "Zwei Winter")
	p("october", "20261025023000", "20261025030000", "Drei Winter")
	p("october", "20261025030000", "20261025040000", "Vier")
	// Over midnight with an offset: 23:30 -0100 is 00:30 UTC of the next day.
	p("midnight", "20261201233000 -0100", "20261202003000 -0100", "Mitternacht")
	x.s("</tv>\n")
}

// SeriesDays is the number of days of GuideSeries; SeriesChannels are its channels.
const SeriesDays = 5

var SeriesChannels = []NamedChannel{{"serien-1.livetest", "Serienkanal 1"}, {"serien-2.livetest", "Serienkanal 2"}}

// series writes GuideSeries. On each local day d of Europe/Zurich from the base, on serien-1:
// «Testserie Beta» 20:15 to 21:00, season 1 episode d+1 (xmltv_ns 0.d.), and 23:30 to 00:15 the
// episode of the day before marked as a rerun (the first night without episode and without the
// statement); on serien-2 the same programme at 20:15 without episode marks, «Testserie Delta»
// 14:00 to 14:30 without marks and without the statement, and at 23:30 the similar title
// «Testserie Beta (Wh.)». 25 programmes.
func (x *xw) series(o GuideOptions) {
	zurich, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		x.err = err
		return
	}
	base := o.base().In(zurich)
	x.head()
	for _, c := range SeriesChannels {
		x.channel(c.ID, c.Name, "")
	}
	at := func(d, h, m int) time.Time {
		return time.Date(base.Year(), base.Month(), base.Day()+d, h, m, 0, 0, zurich)
	}
	p := func(ch string, start, stop time.Time, inner string) {
		x.prog(ch, start, stop, start.Format("-0700"), inner)
	}
	one, two := SeriesChannels[0].ID, SeriesChannels[1].ID
	for d := range SeriesDays {
		p(one, at(d, 20, 15), at(d, 21, 0), fmt.Sprintf(`<title lang="de">Testserie Beta</title><sub-title lang="de">Folge %d</sub-title>`+
			`<episode-num system="xmltv_ns">0.%d.</episode-num><episode-num system="onscreen">S1 E%d</episode-num>`, d+1, d, d+1))
		if d == 0 {
			p(one, at(d, 23, 30), at(d+1, 0, 15), `<title lang="de">Testserie Beta</title>`)
		} else {
			p(one, at(d, 23, 30), at(d+1, 0, 15), fmt.Sprintf(`<title lang="de">Testserie Beta</title><sub-title lang="de">Folge %d</sub-title>`+
				`<episode-num system="xmltv_ns">0.%d.</episode-num><previously-shown/>`, d, d-1))
		}
		p(two, at(d, 14, 0), at(d, 14, 30), `<title lang="de">Testserie Delta</title>`)
		p(two, at(d, 20, 15), at(d, 21, 0), `<title lang="de">Testserie Beta</title>`)
		p(two, at(d, 23, 30), at(d+1, 0, 15), `<title lang="de">Testserie Beta (Wh.)</title>`)
	}
	x.s("</tv>\n")
}

// large writes GuideLarge as a stream: channels x days, programmes of 15 to 25 minutes.
func (x *xw) large(o GuideOptions) {
	chs, days := o.Channels, o.Days
	if chs <= 0 {
		chs = 5000
	}
	if days <= 0 {
		days = 7
	}
	base := o.base()
	x.head()
	for c := 1; c <= chs; c++ {
		x.channel(fmt.Sprintf("gross-%05d.livetest", c), fmt.Sprintf("Grosssender %05d", c), "")
	}
	durs := []time.Duration{15, 20, 25, 20, 25}
	for c := 1; c <= chs && x.err == nil; c++ {
		id := fmt.Sprintf("gross-%05d.livetest", c)
		t := base
		for i := 0; t.Before(base.Add(time.Duration(days)*24*time.Hour)) && x.err == nil; i++ {
			d := durs[(i+c)%len(durs)] * time.Minute
			x.prog(id, t, t.Add(d), "+0000", fmt.Sprintf(`<title>Sendung %d</title><desc>Erfundene Beschreibung %d.</desc><category>Test</category>`, i%500, i))
			t = t.Add(d)
		}
	}
	x.s("</tv>\n")
}

// fault writes one guide per rule; each has one valid programme besides the faulty ones.
func (x *xw) fault(g Guide, base time.Time) {
	const id = "testsender-001.livetest"
	at := func(h, m int) time.Time { return base.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute) }
	x.head()
	x.channel(id, "Testsender 001", "")
	ok := func() { x.prog(id, at(6, 0), at(7, 0), "+0000", "<title>Gueltig</title>") }
	switch g {
	case GuideNoTitle:
		ok()
		x.prog(id, at(8, 0), at(9, 0), "+0000", "<desc>Ohne Titel</desc>")
		x.prog(id, at(9, 0), at(10, 0), "+0000", "<title>  </title>")
	case GuideNoStart:
		ok()
		x.s(`<programme channel="` + id + `" stop="` + stamp(at(9, 0), "+0000") + `"><title>Ohne Beginn</title></programme>` + "\n")
		x.s(`<programme channel="` + id + `" start="` + base.Format("20060102") + `"><title>Nur Datum</title></programme>` + "\n")
	case GuideNoStop:
		ok()
		x.prog(id, at(8, 0), time.Time{}, "+0000", "<title>Ohne Ende</title>")
		x.prog(id, at(9, 30), time.Time{}, "+0000", "<title>Letzte ohne Ende</title>")
	case GuideStopBefore:
		ok()
		x.prog(id, at(9, 0), at(8, 0), "+0000", "<title>Ende vor Beginn</title>")
		x.prog(id, at(10, 0), at(10, 0), "+0000", "<title>Ende gleich Beginn</title>")
	case GuideOver24h:
		ok()
		x.prog(id, at(8, 0), at(32, 1), "+0000", "<title>Zu lang</title>")
	case GuideOverlap:
		x.prog(id, at(8, 0), at(9, 0), "+0000", "<title>Erste</title>")
		x.prog(id, at(8, 30), at(9, 30), "+0000", "<title>Zweite</title>")
		x.prog(id, at(9, 30), at(10, 0), "+0000", "<title>Dritte</title>")
		x.prog(id, at(9, 30), at(10, 0), "+0000", "<title>Gleicher Beginn</title>")
	case GuideDuplicate:
		ok()
		x.prog(id, at(8, 0), at(9, 0), "+0000", "<title>Doppelt</title>")
		x.prog(id, at(8, 0), at(9, 0), "+0000", "<title>Doppelt</title>")
	case GuideUnknownChannel:
		ok()
		x.prog("niemand.livetest", at(8, 0), at(9, 0), "+0000", "<title>Unbekannt</title>")
	case GuideControl:
		x.prog(id, at(6, 0), at(7, 0), "+0000", "<title>Steuer\x01zeichen\x1b</title><desc>Zeile\x07 eins\nZeile zwei</desc>")
	case GuideNbsp:
		x.prog(id, at(6, 0), at(7, 0), "+0000", "<title>Film&nbsp;am&nbsp;Abend &amp; mehr &eacute;</title>")
	case GuideLongFields:
		x.prog(id, at(6, 0), at(7, 0), "+0000", "<title>"+strings.Repeat("T", 600)+"</title><desc>"+strings.Repeat("D", 5000)+
			"</desc>"+strings.Repeat("<category>Genre</category>", 12)+`<icon src="http://img.example.invalid/`+strings.Repeat("x", 2100)+`"/>`)
	case GuideUnmapped:
		x.channel("unmapped.livetest", "Ohne Zuordnung", "")
		x.prog("unmapped.livetest", at(6, 0), at(7, 0), "+0000", "<title>Fuer niemanden</title>")
	case GuideDayLimit:
		for i := range 10_000 {
			t := base.Add(time.Duration(i) * 8640 * time.Millisecond)
			x.prog(id, t, t.Add(8*time.Second), "+0000", fmt.Sprintf("<title>Kurz %d</title>", i))
		}
	}
	x.s("</tv>\n")
}

// charset writes a guide with umlauts in the charset of its name.
func (x *xw) charset(g Guide, base time.Time) {
	label := map[Guide]string{GuideUTF8: "UTF-8", GuideUTF16: "UTF-16", GuideLatin1: "ISO-8859-1",
		GuideCP1252: "windows-1252", GuideCharsetUnknown: "KOI8-R"}[g]
	text := fmt.Sprintf(`<?xml version="1.0" encoding="%s"?>`+"\n<tv>\n", label) +
		`<channel id="testsender-001.livetest"><display-name>Testsender Zürich</display-name></channel>` + "\n" +
		`<programme channel="testsender-001.livetest" start="` + stamp(base.Add(6*time.Hour), "+0000") +
		`" stop="` + stamp(base.Add(7*time.Hour), "+0000") + `"><title>Grüezi Bühl</title>` +
		`<desc>Straße, Genève, 5 €, «Zitat»</desc></programme>` + "\n</tv>\n"
	switch g {
	case GuideUTF16:
		u := []byte{0xFF, 0xFE}
		for _, r := range text {
			u = append(u, byte(r&0xFF), byte(r>>8&0xFF)) // every rune here is in the basic plane
		}
		x.s(string(u))
	case GuideLatin1, GuideCP1252:
		table := map[rune]byte{'ü': 0xFC, 'ß': 0xDF, 'è': 0xE8, '«': 0xAB, '»': 0xBB, '€': 0x80}
		if g == GuideLatin1 {
			delete(table, '€')
		}
		var b []byte
		for _, r := range text {
			switch c, ok := table[r]; {
			case ok:
				b = append(b, c)
			case r < 0x80:
				b = append(b, byte(r&0x7F))
			default:
				b = append(b, '?')
			}
		}
		x.s(string(b))
	default:
		x.s(text)
	}
}

// fts writes titles that carry the syntax of FTS5 (SM-30): a search must find them as text.
func (x *xw) fts(base time.Time) {
	x.head()
	x.channel("testsender-001.livetest", "Testsender 001", "")
	for i, t := range []string{`"a* OR b* NEAR(`, `title:Krimi`, `^Anfang AND -Ende`, `Klammer ( ) * "`, `NOT NEAR/2 OR`} {
		start := base.Add(time.Duration(6+i) * time.Hour)
		x.prog("testsender-001.livetest", start, start.Add(time.Hour), "+0000", "<title>"+xmlEscape(t)+"</title>")
	}
	x.s("</tv>\n")
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

// hugeDesc writes a guide whose <desc> holds 2 GB, as gzip members (one megabyte member written
// 2'048 times), so it costs about 2 MB.
func hugeDesc(w io.Writer, base time.Time) error {
	member := func(b []byte) ([]byte, error) {
		var buf bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		if _, err := zw.Write(b); err != nil {
			return nil, err
		}
		err := zw.Close()
		return buf.Bytes(), err
	}
	head, err := member([]byte(`<?xml version="1.0" encoding="UTF-8"?>` + "\n<tv>\n" +
		`<channel id="testsender-001.livetest"><display-name>Testsender 001</display-name></channel>` + "\n" +
		`<programme channel="testsender-001.livetest" start="` + stamp(base.Add(6*time.Hour), "+0000") + `"><title>Riesig</title><desc>`))
	if err != nil {
		return err
	}
	mb, err := member(bytes.Repeat([]byte("D"), 1<<20))
	if err != nil {
		return err
	}
	tail, err := member([]byte("</desc></programme>\n</tv>\n"))
	if err != nil {
		return err
	}
	if _, err = w.Write(head); err != nil {
		return err
	}
	for range 2048 {
		if _, err = w.Write(mb); err != nil {
			return err
		}
	}
	_, err = w.Write(tail)
	return err
}

// gzipBomb writes about 200 KiB of gzip that unpack to 200 MiB of valid XMLTV (empty elements
// in white space), about 1:1000.
func gzipBomb(w io.Writer) error {
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if _, err := zw.Write([]byte(strings.Repeat("<x/>"+strings.Repeat(" ", 128<<10-4), 8))); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := Pack(w, PackGzip, []byte("<tv>\n")); err != nil {
		return err
	}
	for range 200 {
		if _, err := w.Write(buf.Bytes()); err != nil {
			return err
		}
	}
	return nil
}
