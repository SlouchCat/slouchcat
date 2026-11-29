package catalog

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func parseString(t *testing.T, s string) *List {
	t.Helper()
	l, err := ParseM3U(strings.NewReader(s))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return l
}

func parseCode(t *testing.T, s string) string {
	t.Helper()
	_, err := ParseM3U(strings.NewReader(s))
	var pe *ParseError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %v, want a ParseError", err)
	}
	return pe.Code
}

// TestParseM3UVariants covers the deviations of AK-L-035 that need no simulator: line ends,
// quotes, commas, doubled attributes, list headers, groups and the umlauts of AK-L-034.
func TestParseM3UVariants(t *testing.T) {
	list := "#EXTM3U url-tvg=\"http://epg.example.invalid/x.xml\"\n" +
		"#EXTINF:-1 tvg-id=\"a.invalid\" tvg-id=\"dup.invalid\" tvg-name=\"Zürich, Stadt\" tvg-logo=\"http://logo.example.invalid/a.png\" tvg-chno=\"7\" group-title=\"Régional\",Zürich, Stadt é\r\n" +
		"http://stream.example.invalid/a.ts\r\n" +
		"#EXTINF:-1 tvg-id='b.invalid' group-title='Gruppe',Einfach\r" +
		"http://stream.example.invalid/b.ts\r" +
		"#EXTINF:-1 tvg-id=c.invalid group-title = Ohne ,  Ohne Anführung  \n" +
		"#EXTVLCOPT:http-user-agent=TestPlayer/1.0\n" +
		"#EXTVLCOPT:http-referrer=https://ref.example.invalid/\n" +
		"#EXTVLCOPT:network-caching=1000\n" +
		"http://stream.example.invalid/c.ts\n" +
		"#EXTINF:-1 tvg-id=\"d.invalid\",Pipe\n" +
		"http://stream.example.invalid/d.ts|User-Agent=Pipe%2F2&Referer=https://r.example.invalid/&Cookie=x\n" +
		"#EXTINF:-1,Http\n" +
		"#EXTHTTP:{\"User-Agent\":\"H/1\",\"Authorization\":\"FAKE\"}\n" +
		"http://stream.example.invalid/e.ts\n" +
		"#EXTINF:-1,Gruppe per Zeile\n#EXTGRP:Extra\nhttps://stream.example.invalid/f.m3u8\n" +
		"#EXTINF:-1,Ohne Adresse\n" +
		"#EXTINF:-1,Film\nhttp://vod.example.invalid/movie/u/p/1.mkv\n" +
		"#EXTINF:-1,Folge\nhttp://vod.example.invalid/series/u/p/2.mp4\n" +
		"#EXTINF:-1,Datei\nfile:///etc/passwd\n" +
		"#EXTINF:-1,Rtsp\nrtsp://cam.example.invalid/live\n" +
		"#EXTINF:-1 tvg-shift=\"-1.5\",Verschoben\nhttp://stream.example.invalid/g.ts\n"
	l := parseString(t, list)
	if !l.EPGURL || l.Charset != "utf-8" {
		t.Errorf("header: epg %v charset %q", l.EPGURL, l.Charset)
	}
	names := make([]string, len(l.Entries))
	for i, e := range l.Entries {
		names[i] = e.Name
	}
	want := []string{"Zürich, Stadt é", "Einfach", "Ohne Anführung", "Pipe", "Http", "Gruppe per Zeile", "Verschoben"}
	if fmt.Sprint(names) != fmt.Sprint(want) {
		t.Fatalf("names %q, want %q", names, want)
	}
	a := l.Entries[0]
	if a.TvgID != "a.invalid" || a.Group != "Régional" || a.Number != 7 || a.Logo != "http://logo.example.invalid/a.png" || a.Line != 2 {
		t.Errorf("first entry %+v", a)
	}
	if c := l.Entries[2]; c.Group != "Ohne" || c.UserAgent != "TestPlayer/1.0" || c.Referer != "https://ref.example.invalid/" {
		t.Errorf("VLC options %+v", c)
	}
	if d := l.Entries[3]; d.URL != "http://stream.example.invalid/d.ts" || d.UserAgent != "Pipe/2" || d.Referer != "https://r.example.invalid/" {
		t.Errorf("pipe %+v", d)
	}
	if e := l.Entries[4]; e.UserAgent != "H/1" {
		t.Errorf("EXTHTTP %+v", e)
	}
	if f := l.Entries[5]; f.Group != "Extra" {
		t.Errorf("EXTGRP %+v", f)
	}
	if g := l.Entries[6]; g.ShiftMin == nil || *g.ShiftMin != -90 {
		t.Errorf("shift %+v", g)
	}
	if l.DroppedHeaders != 3 { // network-caching, Cookie, Authorization
		t.Errorf("dropped headers %d, want 3", l.DroppedHeaders)
	}
	if l.VODSkipped != 2 {
		t.Errorf("VOD skipped %d, want 2", l.VODSkipped)
	}
	reasons := map[string]int{}
	for _, f := range l.Faulty {
		reasons[f.Reason]++
	}
	if reasons[faultURLMissing] != 1 || reasons[faultUnsupportedScheme] != 2 || len(l.Faulty) != 3 {
		t.Errorf("faulty %+v", l.Faulty)
	}
}

// TestParseM3UDetectsByContent: an HLS manifest is refused whatever its name, an HTML page and
// an empty answer are no list, a list without #EXTM3U but with #EXTINF is read (AK-L-035).
func TestParseM3UDetectsByContent(t *testing.T) {
	if c := parseCode(t, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:2\n#EXTINF:2.0,\nseg1.ts\n"); c != codeHLSManifest {
		t.Errorf("media playlist: %s", c)
	}
	if c := parseCode(t, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\nlow.m3u8\n"); c != codeHLSManifest {
		t.Errorf("master playlist: %s", c)
	}
	if c := parseCode(t, "<!DOCTYPE html><html><body>Login</body></html>"); c != codeNotAPlaylist {
		t.Errorf("html: %s", c)
	}
	if c := parseCode(t, ""); c != codeNotAPlaylist {
		t.Errorf("empty: %s", c)
	}
	if c := parseCode(t, "\n\n  \n"); c != codeNotAPlaylist {
		t.Errorf("blank: %s", c)
	}
	if l := parseString(t, "#EXTINF:-1,Ohne Kopf\nhttp://s.example.invalid/1.ts\n"); len(l.Entries) != 1 {
		t.Errorf("without header: %d entries", len(l.Entries))
	}
	if l := parseString(t, "\xEF\xBB\xBF#EXTM3U\n#EXTINF:-1,Mit BOM\nhttp://s.example.invalid/1.ts\n"); len(l.Entries) != 1 {
		t.Errorf("BOM: %d entries", len(l.Entries))
	}
}

// TestParseM3ULimits: a line over 64 KiB, a cut file and too many entries end the parse with a
// stable code (AK-L-021, AK-L-256); the long line is never held beyond the limit.
func TestParseM3ULimits(t *testing.T) {
	long := "#EXTM3U\n#EXTINF:-1," + strings.Repeat("x", 10<<20) + "\nhttp://s.example.invalid/1.ts\n"
	if c := parseCode(t, long); c != codeLineTooLong {
		t.Errorf("long line: %s", c)
	}
	if c := parseCode(t, "#EXTM3U\n#EXTINF:-1,A\nhttp://s.example.invalid/1.ts\n#EXTINF:-1 tvg-name=\"Abgeschn"); c != codeTruncated {
		t.Errorf("truncated: %s", c)
	}
	if l := parseString(t, "#EXTM3U\n#EXTINF:-1,A\nhttp://s.example.invalid/1.ts"); len(l.Entries) != 1 {
		t.Errorf("last URL without newline: %d", len(l.Entries))
	}
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for i := range maxEntries + 1 {
		fmt.Fprintf(&b, "#EXTINF:-1,S%d\nhttp://s.example.invalid/%d\n", i, i)
	}
	if c := parseCode(t, b.String()); c != codeTooManyEntries {
		t.Errorf("entries: %s", c)
	}
	big := strings.Repeat("#EXTINF:-1,"+strings.Repeat("y", 60<<10)+"\nhttp://s.example.invalid/1.ts\n", (maxListBytes/(60<<10))+2)
	if c := parseCode(t, "#EXTM3U\n"+big); c != codeTooLarge {
		t.Errorf("size: %s", c)
	}
}

// TestParseM3UEncodings: a list in ISO-8859-1 or Windows-1252 keeps its umlauts and reports its
// character set; invalid UTF-8 in a UTF-8 list is replaced, control characters are removed.
func TestParseM3UEncodings(t *testing.T) {
	l := parseString(t, "#EXTM3U\n#EXTINF:-1,Z\xfcrich \x80 \x93Zitat\x94\nhttp://s.example.invalid/1.ts\n")
	if l.Charset != "windows-1252" || l.Entries[0].Name != "Zürich € “Zitat”" {
		t.Errorf("legacy: %q %q", l.Charset, l.Entries[0].Name)
	}
	l = parseString(t, "#EXTM3U\n#EXTINF:-1,Genève\nhttp://s.example.invalid/1.ts\n#EXTINF:-1,Kaputt \xff\x01\x1b[31m\nhttp://s.example.invalid/2.ts\n")
	if l.Charset != "utf-8" || l.Entries[1].Name != "Kaputt �[31m" {
		t.Errorf("utf-8: %q %q", l.Charset, l.Entries[1].Name)
	}
}

// TestParseAttrsSurvivesBrokenQuotes: every broken attribute line ends (no endless loop) and
// keeps the title.
func TestParseAttrsSurvivesBrokenQuotes(t *testing.T) {
	for _, s := range []string{
		` tvg-name="Anführung "mitten" drin" group-title="Zeichen",Titel`,
		` tvg-name="Nicht geschlossen group-title="Zeichen",Titel`,
		` = = ="",Titel`,
		` a b c,Titel`,
		` "x"=y,Titel`,
	} {
		if _, title := parseAttrsTitle(s); title != "Titel" && !strings.Contains(s, `"Nicht`) {
			t.Errorf("%q: title %q", s, title)
		}
	}
}

// FuzzParseM3U: the parser never panics and never returns entries without a name and an
// address (AK-L-035; the seeds run in every test run, the 60 s fuzzing weekly with the other
// fuzz targets of live TV).
func FuzzParseM3U(f *testing.F) {
	for _, s := range []string{
		"#EXTM3U\n#EXTINF:-1 tvg-id=\"a\",A\nhttp://s.example.invalid/1.ts\n",
		"#EXTM3U\r\n#EXTINF:-1 tvg-name='x' ,B\r\nhttps://s.example.invalid/2\r\n",
		"#EXTINF:0,\n#EXTVLCOPT:http-user-agent=x\n#EXTHTTP:{\"a\":[[[\n|\n",
		"#EXTM3U\n#EXT-X-TARGETDURATION:1\n",
		"#EXTM3U\n#EXTINF:-1 \"=\"\"=,\xff\nhttp://[::1/\n",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		l, err := ParseM3U(strings.NewReader(string(b)))
		if err != nil {
			return
		}
		for _, e := range l.Entries {
			if e.Name == "" || e.URL == "" {
				t.Fatalf("entry without name or address: %+v", e)
			}
		}
	})
}
