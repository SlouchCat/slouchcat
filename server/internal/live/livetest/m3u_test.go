//go:build livetest

package livetest

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"
)

func corpus(t *testing.T, c Corpus) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := WriteCorpus(&b, c, "http://127.0.0.1:8190", []string{"q-a", "q-b"}); err != nil {
		t.Fatalf("%s: %v", c, err)
	}
	return b.Bytes()
}

func TestCorpora(t *testing.T) {
	for _, c := range Corpora {
		t.Run(string(c), func(t *testing.T) {
			b := corpus(t, c)
			text := string(b)
			extinf := strings.Count(text, "#EXTINF")
			switch c {
			case CorpusValid100, CorpusValid1000, CorpusValid10000, CorpusValid100000, CorpusHuge, CorpusShrunk:
				want := map[Corpus]int{CorpusValid100: 100, CorpusValid1000: 1000, CorpusValid10000: 10000,
					CorpusValid100000: 100000, CorpusHuge: 300000, CorpusShrunk: 100}[c]
				if extinf != want || !strings.HasPrefix(text, "#EXTM3U url-tvg=") {
					t.Errorf("%d entries, want %d", extinf, want)
				}
				if vod := strings.Count(text, "/movie/") + strings.Count(text, "/series/"); vod != want-CorpusEntries(want) {
					t.Errorf("%d VOD and series entries, want %d", vod, want-CorpusEntries(want))
				}
				for _, attr := range []string{`tvg-id="testsender-001.livetest"`, `tvg-logo="http://127.0.0.1:8190/logo/1.png"`, `group-title="Testgruppe 01"`, `tvg-chno="1"`} {
					if !strings.Contains(text, attr) {
						t.Errorf("missing %s", attr)
					}
				}
			case CorpusBOM:
				if !bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF, '#'}) {
					t.Error("no BOM")
				}
			case CorpusCRLF:
				if strings.Count(text, "\r\n") != strings.Count(text, "\n") {
					t.Error("not CRLF throughout")
				}
			case CorpusMixedEOL:
				if !strings.Contains(text, "\r\n") || !strings.Contains(strings.ReplaceAll(text, "\r\n", ""), "\r") {
					t.Error("not mixed")
				}
			case CorpusLatin1, CorpusCP1252:
				if utf8.Valid(b) || extinf != 6 {
					t.Errorf("valid UTF-8 %v, %d entries", utf8.Valid(b), extinf)
				}
			case CorpusNoHeader:
				if strings.Contains(text, "#EXTM3U") || extinf != 10 {
					t.Error("has a header")
				}
			case CorpusHTML:
				if !strings.HasPrefix(text, "<!DOCTYPE html>") {
					t.Error("no HTML")
				}
			case CorpusEmpty:
				if len(b) != 0 {
					t.Error("not empty")
				}
			case CorpusTruncated:
				if strings.HasSuffix(text, "\n") {
					t.Error("not cut")
				}
			case CorpusLongLine:
				longest := 0
				for _, l := range strings.Split(text, "\n") {
					longest = max(longest, len(l))
				}
				if longest < 10<<20 {
					t.Errorf("longest line %d", longest)
				}
			case CorpusHLS:
				if !strings.Contains(text, "#EXT-X-TARGETDURATION") {
					t.Error("no HLS")
				}
			case CorpusPrivate500:
				if extinf != 500 || !strings.Contains(text, "http://10.0.0.250:2/live.ts") || !strings.Contains(text, "http://10.0.0.1:1/live.ts") {
					t.Errorf("%d entries", extinf)
				}
			case CorpusFeatures:
				for _, want := range []string{"#EXTVLCOPT:http-user-agent=", "|User-Agent=", `#EXTHTTP:{"Cookie":"x"`, "tvg-id='f-02.livetest'",
					`tvg-name="Komma, im Namen"`, `tvg-id="f-05-dup.livetest"`, "#EXTINF:0 ", "#EXTGRP:", "/live/" + XtreamUser} {
					if !strings.Contains(text, want) {
						t.Errorf("missing %q", want)
					}
				}
			case CorpusHostile:
				for _, want := range []string{"file:///etc/passwd", "javascript:", "http://169.254.169.254/", "\x00", "<script>", "|Referer=http://10.0.0.1/"} {
					if !strings.Contains(text, want) {
						t.Errorf("missing %q", want)
					}
				}
				if utf8.Valid(b) {
					t.Error("hostile corpus is valid UTF-8")
				}
			}
		})
	}
	if err := WriteCorpus(&bytes.Buffer{}, "nope", "", nil); err == nil {
		t.Error("unknown corpus accepted")
	}
}

// The simulator serves the corpora with its own address, and an alias that changes between two
// imports.
func TestServeCorpora(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {}})
	resp, b := get(t, s.URL("/m3u/valid-100.m3u"))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), s.URL("/ts/a/1.ts")) {
		t.Fatalf("%d %.200s", resp.StatusCode, b)
	}
	s.SetList("current", CorpusValid1000)
	_, b = get(t, s.URL("/m3u/current.m3u"))
	before := strings.Count(string(b), "#EXTINF")
	s.SetList("current", CorpusShrunk)
	_, b = get(t, s.URL("/m3u/current.m3u"))
	if after := strings.Count(string(b), "#EXTINF"); before != 1000 || after != 100 {
		t.Errorf("alias: %d then %d entries", before, after)
	}
	if r, _ := get(t, s.URL("/m3u/html-login.m3u")); !strings.HasPrefix(r.Header.Get("Content-Type"), "text/html") {
		t.Errorf("html corpus type %q", r.Header.Get("Content-Type"))
	}
}
