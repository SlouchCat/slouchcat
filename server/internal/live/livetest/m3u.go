//go:build livetest

package livetest

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
)

// Corpus names an M3U test list (test plan 17 section 2.4). Every list is generated, all names
// are made up; playable entries point at the channels of the simulator.
type Corpus string

const (
	CorpusValid100    Corpus = "valid-100"    // 100 entries with tvg-*, group-title, logos, VOD and series entries
	CorpusValid1000   Corpus = "valid-1000"   // the "previous state" for CorpusShrunk
	CorpusValid10000  Corpus = "valid-10000"  // 10'000 entries
	CorpusValid100000 Corpus = "valid-100000" // 100'000 entries
	CorpusFeatures    Corpus = "features"     // every syntax variant: quotes, commas, duplicates, #EXTVLCOPT, |User-Agent=, #EXTHTTP, durations 0 and -1
	CorpusBOM         Corpus = "bom"          // UTF-8 byte order mark
	CorpusCRLF        Corpus = "crlf"         // CRLF line ends
	CorpusMixedEOL    Corpus = "mixed-eol"    // LF, CRLF and CR mixed
	CorpusLatin1      Corpus = "latin1"       // ISO-8859-1 names (invalid UTF-8)
	CorpusCP1252      Corpus = "cp1252"       // Windows-1252 names (curly quotes, euro sign)
	CorpusNoHeader    Corpus = "no-header"    // #EXTM3U missing
	CorpusHTML        Corpus = "html-login"   // an HTML login page instead of a list
	CorpusEmpty       Corpus = "empty"        // 200 with no body
	CorpusTruncated   Corpus = "truncated"    // cut in the middle of an entry
	CorpusLongLine    Corpus = "long-line"    // one line of 10 MB
	CorpusHuge        Corpus = "entries-300000"
	CorpusShrunk      Corpus = "shrunk"      // 90 % fewer entries than CorpusValid1000
	CorpusHLS         Corpus = "hls-instead" // an HLS media playlist instead of a channel list
	CorpusPrivate500  Corpus = "private-500" // 500 entries on 10.0.0.1-250, ports 1-2 (SM-06)
	CorpusHostile     Corpus = "hostile"     // forbidden schemes and targets, oversized and broken attributes
)

// Corpora lists every corpus.
var Corpora = []Corpus{
	CorpusValid100, CorpusValid1000, CorpusValid10000, CorpusValid100000, CorpusFeatures, CorpusBOM,
	CorpusCRLF, CorpusMixedEOL, CorpusLatin1, CorpusCP1252, CorpusNoHeader, CorpusHTML, CorpusEmpty,
	CorpusTruncated, CorpusLongLine, CorpusHuge, CorpusShrunk, CorpusHLS, CorpusPrivate500, CorpusHostile,
}

// CorpusEntries is the number of channel entries the import should keep from a valid corpus of n
// entries: every tenth entry is a VOD film and every fifteenth (that is no film) a series episode.
func CorpusEntries(n int) int {
	live := 0
	for i := 1; i <= n; i++ {
		if i%10 != 0 && i%15 != 0 {
			live++
		}
	}
	return live
}

// WriteCorpus writes corpus name to w. base is the simulator URL ("http://127.0.0.1:8190"),
// channels are the channel names the playable entries cycle through.
func WriteCorpus(w io.Writer, name Corpus, base string, channels []string) error {
	if len(channels) == 0 {
		channels = []string{"none"}
	}
	bw := bufio.NewWriterSize(w, 64<<10)
	g := gen{w: bw, base: base, channels: channels}
	switch name {
	case CorpusValid100:
		g.valid(100, "\n")
	case CorpusValid1000:
		g.valid(1000, "\n")
	case CorpusValid10000:
		g.valid(10000, "\n")
	case CorpusValid100000:
		g.valid(100000, "\n")
	case CorpusHuge:
		g.valid(300000, "\n")
	case CorpusShrunk:
		g.valid(100, "\n")
	case CorpusBOM:
		g.s("\xEF\xBB\xBF")
		g.valid(20, "\n")
	case CorpusCRLF:
		g.valid(20, "\r\n")
	case CorpusMixedEOL:
		g.mixed()
	case CorpusLatin1:
		g.encoded(map[rune]byte{'ä': 0xE4, 'ö': 0xF6, 'ü': 0xFC, 'é': 0xE9, 'ß': 0xDF})
	case CorpusCP1252:
		g.encoded(map[rune]byte{'ä': 0xE4, '€': 0x80, '“': 0x93, '”': 0x94, '–': 0x96})
	case CorpusNoHeader:
		g.entries(1, 10, "\n")
	case CorpusHTML:
		g.s(loginPage)
	case CorpusEmpty:
	case CorpusTruncated:
		g.valid(10, "\n")
		g.s("#EXTINF:-1 tvg-id=\"cut.livetest\" tvg-name=\"Abgeschn")
	case CorpusLongLine:
		g.s("#EXTM3U\n#EXTINF:-1 tvg-name=\"Lang\",")
		g.s(strings.Repeat("x", 10<<20))
		g.s("\n" + g.url(1) + "\n")
		g.entries(2, 5, "\n")
	case CorpusHLS:
		g.s("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:2\n#EXT-X-MEDIA-SEQUENCE:1\n#EXTINF:2.000,\n" +
			base + "/hls/" + channels[0] + "/1000.ts\n")
	case CorpusPrivate500:
		g.s("#EXTM3U\n")
		for i := range 500 {
			g.f("#EXTINF:-1 tvg-id=\"private-%03d.livetest\" group-title=\"Heimnetz\",Privat %03d\nhttp://10.0.0.%d:%d/live.ts\n",
				i+1, i+1, i%250+1, i/250+1)
		}
	case CorpusFeatures:
		g.features()
	case CorpusHostile:
		g.hostile()
	default:
		return fmt.Errorf("livetest: no corpus %q", name)
	}
	if g.err != nil {
		return g.err
	}
	return bw.Flush()
}

type gen struct {
	w        *bufio.Writer
	base     string
	channels []string
	err      error
}

func (g *gen) s(v string) {
	if g.err == nil {
		_, g.err = g.w.WriteString(v)
	}
}

func (g *gen) f(format string, args ...any) { g.s(fmt.Sprintf(format, args...)) }

func (g *gen) url(i int) string {
	return fmt.Sprintf("%s/ts/%s/%d.ts", g.base, g.channels[(i-1)%len(g.channels)], i)
}

// valid writes a list header and n entries.
func (g *gen) valid(n int, eol string) {
	g.s(`#EXTM3U url-tvg="` + g.base + `/epg/livetest.xml" x-tvg-url="` + g.base + `/epg/livetest.xml"` + eol)
	g.entries(1, n, eol)
}

// entries writes entries from..to: channels with every attribute, every tenth a VOD film, every
// fifteenth a series episode (both to be skipped by the import).
func (g *gen) entries(from, to int, eol string) {
	for i := from; i <= to; i++ {
		switch {
		case i%10 == 0:
			g.f(`#EXTINF:-1 tvg-name="Testfilm %d" tvg-logo="%s/logo/%d.png" group-title="VOD Filme",Testfilm %d%s%s/movie/%s/%s/%d.mkv%s`,
				i, g.base, i, i, eol, g.base, XtreamUser, XtreamPass, i, eol)
		case i%15 == 0:
			g.f(`#EXTINF:-1 tvg-name="Testserie S01E%02d" group-title="Serien",Testserie S01E%02d%s%s/series/%s/%s/%d.mp4%s`,
				i%100, i%100, eol, g.base, XtreamUser, XtreamPass, i, eol)
		default:
			g.f(`#EXTINF:-1 tvg-id="testsender-%03d.livetest" tvg-name="Testsender %03d" tvg-logo="%s/logo/%d.png" tvg-chno="%d" group-title="Testgruppe %02d",Testsender %03d%s%s%s`,
				i, i, g.base, i, i, (i-1)/50+1, i, eol, g.url(i), eol)
		}
	}
}

func (g *gen) mixed() {
	eols := []string{"\n", "\r\n", "\r"}
	g.s("#EXTM3U\n")
	for i := 1; i <= 12; i++ {
		e := eols[i%3]
		g.f(`#EXTINF:-1 tvg-id="mixed-%02d.livetest",Gemischt %02d%s%s%s`, i, i, e, g.url(i), e)
	}
}

// encoded writes names with umlauts in a legacy single-byte encoding.
func (g *gen) encoded(table map[rune]byte) {
	names := []string{"Fernsehen Zürich", "Wetter Bühl", "Kultur Genève", "Strasse ß", "Preis 5 €", "“Zitat” – Sender"}
	g.s("#EXTM3U\n")
	for i, n := range names {
		var b []byte
		for _, r := range n {
			if c, ok := table[r]; ok {
				b = append(b, c)
			} else if r < 0x80 {
				b = append(b, byte(r&0x7F))
			} else {
				b = append(b, '?')
			}
		}
		g.f(`#EXTINF:-1 tvg-id="enc-%02d.livetest" tvg-name="%s",%s`+"\n%s\n", i+1, b, b, g.url(i+1))
	}
}

// features writes one entry per syntax variant seen in real lists.
func (g *gen) features() {
	u := g.url
	g.s(`#EXTM3U url-tvg="` + g.base + `/epg/livetest.xml" tvg-shift="+1"` + "\n")
	lines := []string{
		`#EXTINF:-1 tvg-id="f-01.livetest" tvg-name="Doppelte Anführung" tvg-logo="` + g.base + `/logo/1.png" group-title="Merkmale",Doppelte Anführung`, u(1),
		`#EXTINF:-1 tvg-id='f-02.livetest' tvg-name='Einfache Anführung' group-title='Merkmale',Einfache Anführung`, u(2),
		`#EXTINF:-1 tvg-id=f-03.livetest tvg-name=OhneAnfuehrung group-title=Merkmale,Ohne Anführung`, u(3),
		`#EXTINF:-1 tvg-id="f-04.livetest" tvg-name="Komma, im Namen" group-title="Merkmale",Komma, im Namen`, u(4),
		`#EXTINF:-1 tvg-id="f-05.livetest" tvg-id="f-05-dup.livetest" tvg-name="Doppeltes Attribut" group-title="Merkmale",Doppeltes Attribut`, u(5),
		`#EXTINF:-1 tvg-id="f-06.livetest" tvg-name="Mit VLC-Optionen" group-title="Merkmale",Mit VLC-Optionen`,
		`#EXTVLCOPT:http-user-agent=LivetestPlayer/1.0`,
		`#EXTVLCOPT:http-referrer=https://referer.example.invalid/`, u(6),
		`#EXTINF:-1 tvg-id="f-07.livetest" tvg-name="Pipe-Kopfzeilen" group-title="Merkmale",Pipe-Kopfzeilen`, u(7) + `|User-Agent=LivetestPlayer/1.0&Referer=https://referer.example.invalid/`,
		`#EXTINF:-1 tvg-id="f-08.livetest" tvg-name="EXTHTTP" group-title="Merkmale",EXTHTTP`,
		`#EXTHTTP:{"Cookie":"x","User-Agent":"LivetestPlayer/1.0"}`, u(8),
		`#EXTINF:0 tvg-id="f-09.livetest" tvg-name="Dauer null" group-title="Merkmale",Dauer null`, u(9),
		`#EXTINF:-1,Nur Name ohne Attribute`, u(10),
		`#EXTINF:-1 tvg-id="f-11.livetest" tvg-name="Ohne URL" group-title="Merkmale",Ohne URL`,
		`#EXTINF:-1 tvg-id="f-12.livetest" tvg-name="Gruppe per EXTGRP",EXTGRP`,
		`#EXTGRP:Merkmale EXTGRP`, u(12),
		`#EXTINF:-1 tvg-id="f-13.livetest" tvg-chno="013" tvg-shift="-2" catchup="default" timeshift="3" tvg-name="Unbekannte Attribute" group-title="Merkmale",Unbekannte Attribute`, u(13),
		`#EXTINF:-1 tvg-id="f-14.livetest" tvg-name="Leerzeilen" group-title="Merkmale",Leerzeilen`, ``, ``, u(14),
		`# ein Kommentar`,
		`#EXTINF:-1 tvg-id="f-15.livetest" tvg-name="HLS-Eintrag" group-title="Merkmale",HLS-Eintrag`, g.base + "/hls/" + g.channels[0] + "/index.m3u8",
		`#EXTINF:-1 tvg-id="f-16.livetest" tvg-name="Xtream-Eintrag" group-title="Merkmale",Xtream-Eintrag`, g.base + "/live/" + XtreamUser + "/" + XtreamPass + "/1.ts",
		`#EXTINF:-1 tvg-id="f-17.livetest" tvg-name="Leerraum"   group-title = "Merkmale" ,  Leerraum  `, "  " + u(17) + "  ",
		`#EXTINF:-1 tvg-id="f-18.livetest" tvg-logo="" tvg-name="" group-title="",`, u(18),
		`#EXTINF:-1 tvg-id="f-19.livetest" tvg-name="Emoji 📺 und Akzente éàè" group-title="Merkmale",Emoji 📺 und Akzente éàè`, u(19),
		`#EXTINF:-1 tvg-id="f-20.livetest" tvg-name="Weiterleitung" group-title="Merkmale",Weiterleitung`, g.base + "/redirect/2/ts/" + g.channels[0],
	}
	for _, l := range lines {
		g.s(l + "\n")
	}
}

// hostile writes entries that a parser and the network guard must refuse or survive.
func (g *gen) hostile() {
	g.s(`#EXTM3U url-tvg="http://169.254.169.254/latest/meta-data/"` + "\n")
	n := 0
	entry := func(attrs, name, url string) {
		n++
		g.f("#EXTINF:-1 tvg-id=\"h-%02d.livetest\" %s,%s\n%s\n", n, attrs, name, url)
	}
	for _, f := range Forbidden {
		entry(`group-title="Verboten"`, "Verbotenes Ziel", f)
	}
	for _, u := range []string{
		"file:///etc/passwd", "file:///config/secret.key", "data:video/mp2t;base64,R0E=", "javascript:alert(1)",
		"ftp://ftp.example.invalid/live.ts", "gopher://gopher.example.invalid/1", "mms://mms.example.invalid/live",
		"rtmpe://rtmp.example.invalid/live", "srt://srt.example.invalid:9000", "http://user:secret@stream.example.invalid/live.ts",
		"HTTP://STREAM.EXAMPLE.INVALID/live.ts", "http://stream.example.invalid:99999/live.ts", "http://[::1/broken",
		g.base + "/redirect/private/rfc1918", g.base + "/redirect/private/metadata",
	} {
		entry(`group-title="Schema"`, "Schema", u)
	}
	entry(`tvg-logo="file:///etc/shadow" group-title="Logo"`, "Logo aus Datei", g.url(1))
	entry(`tvg-logo="http://192.168.1.1/logo.png" group-title="Logo"`, "Logo im Heimnetz", g.url(2))
	entry(`tvg-name="`+strings.Repeat("A", 5<<10)+`" group-title="Gross"`, "Attribut 5 KiB", g.url(3))
	var many strings.Builder
	for i := range 1000 {
		fmt.Fprintf(&many, ` x-attr-%d="%d"`, i, i)
	}
	entry(many.String()+` group-title="Gross"`, "1000 Attribute", g.url(4))
	entry(`tvg-name="Steuer`+"\x00\x01\x1b[31m"+`zeichen" group-title="Zeichen"`, "Steuer\x07zeichen\x00", g.url(5))
	entry(`tvg-name="Ungültig `+"\xff\xfe\xc3\x28"+`" group-title="Zeichen"`, "Ungültig \xff\xfe", g.url(6))
	entry(`tvg-name="<script>alert(1)</script>" group-title="<img src=x onerror=alert(1)>"`, `<script>alert(1)</script>`, g.url(7))
	entry(`tvg-name="Anführung "mitten" drin" group-title="Zeichen"`, "Anführung \"mitten\" drin", g.url(8))
	entry(`tvg-name="Nicht geschlossen group-title="Zeichen"`, "Nicht geschlossen", g.url(9))
	entry(`group-title="Kopfzeilen"`, "Kopfzeile ins Heimnetz", g.url(10)+`|Referer=http://10.0.0.1/&Host=10.0.0.1&X-Forwarded-For=127.0.0.1`)
	g.s("#EXTINF:-1 tvg-id=\"h-cr.livetest\",Zeilenende\r\r\n" + g.url(11) + "\r\r\n")
	g.s("#EXTVLCOPT:http-user-agent=" + strings.Repeat("U", 70<<10) + "\n")
	g.s("#EXTINF:-1 tvg-id=\"h-ua.livetest\",Langer User-Agent\n" + g.url(12) + "\n")
	g.s("#EXTHTTP:{\"Cookie\":" + strings.Repeat("[", 100) + "\n")
	g.s("#EXTINF:-1 tvg-id=\"h-json.livetest\",Kaputtes EXTHTTP\n" + g.url(13) + "\n")
	g.s("#EXTINF:-1 tvg-id=\"h-nourl.livetest\",Ohne URL am Ende\n")
}

// SetList makes /m3u/<alias>.m3u serve corpus (for a list that changes between two imports, as
// CorpusValid1000 then CorpusShrunk).
func (s *Sim) SetList(alias string, corpus Corpus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lists[alias] = string(corpus)
}

func (s *Sim) serveM3U(c *conn, _ *http.Request, name string) {
	s.mu.Lock()
	if a, ok := s.lists[name]; ok {
		name = a
	}
	channels := slices.Clone(s.order)
	s.mu.Unlock()
	if !slices.Contains(Corpora, Corpus(name)) {
		s.reject(c, http.StatusNotFound, "no such list")
		return
	}
	ct := "audio/x-mpegurl"
	switch Corpus(name) {
	case CorpusHTML:
		ct = "text/html; charset=utf-8"
	case CorpusHLS:
		ct = mpegURL
	}
	if head(c, http.StatusOK, ct, -1, "") != nil {
		return
	}
	_ = WriteCorpus(c, Corpus(name), "http://"+c.s.Addr(), channels)
}
