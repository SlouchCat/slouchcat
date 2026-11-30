//go:build livetest

package livetest

import (
	"archive/zip"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"encoding/xml"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"strings"
	"testing"
	"time"
)

var guideBase = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func guide(t *testing.T, g Guide) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := WriteGuide(&b, g, GuideOptions{Base: guideBase, URL: "http://127.0.0.1:8190", Channels: 3, Days: 1}); err != nil {
		t.Fatalf("%s: %v", g, err)
	}
	return b.Bytes()
}

// The encoder writes what compress/bzip2 reads back, for text, runs, binary and nothing.
func TestBzip2RoundTrip(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	random := make([]byte, 300_000)
	for i := range random {
		random[i] = byte(rnd.IntN(256))
	}
	for name, in := range map[string][]byte{
		"empty":  nil,
		"one":    []byte("a"),
		"runs":   append(bytes.Repeat([]byte("a"), 1000), bytes.Repeat([]byte("b"), 3)...),
		"random": random,
		"guide":  guide(t, GuideSmall),
		"zeros":  make([]byte, 250_000),
	} {
		t.Run(name, func(t *testing.T) {
			var b bytes.Buffer
			if err := writeBzip2(&b, in); err != nil {
				t.Fatal(err)
			}
			out, err := io.ReadAll(bzip2.NewReader(&b))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(out, in) {
				t.Fatalf("round trip: %d bytes back of %d", len(out), len(in))
			}
		})
	}
}

// Every guide is written; the XML ones are well-formed where they should be.
func TestGuides(t *testing.T) {
	for _, g := range Guides {
		t.Run(string(g), func(t *testing.T) {
			b := guide(t, g)
			switch g {
			case GuideEmpty:
				if len(b) != 0 {
					t.Fatal("not empty")
				}
				return
			case GuideTruncated, GuideCharsetUnknown, GuideUTF16, GuideLatin1, GuideCP1252, GuideXXE, GuideControl: // broken on purpose, or not UTF-8
				return
			}
			if g.packed() != "" {
				return
			}
			d := xml.NewDecoder(bytes.NewReader(b))
			d.Strict, d.Entity = true, xml.HTMLEntity
			for {
				_, err := d.Token()
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					t.Fatalf("not well-formed: %v", err)
				}
			}
		})
	}
	small := string(guide(t, GuideSmall))
	if n := strings.Count(small, "<programme "); n < 200 || n > 260 || strings.Count(small, "<channel ") != SmallChannels {
		t.Fatalf("small: %d programmes", n)
	}
	if shrunk := strings.Count(string(guide(t, GuideShrunk)), "<programme "); shrunk*2 >= strings.Count(small, "<programme ") {
		t.Fatalf("shrunk keeps %d", shrunk)
	}
	if n := strings.Count(string(guide(t, GuideLarge)), "<programme "); n < 3*69 || n > 3*72 {
		t.Fatalf("large 3 x 1: %d programmes", n)
	}
}

func unpack(t *testing.T, pack string, b []byte) []byte {
	t.Helper()
	var r io.Reader
	switch pack {
	case PackRaw:
		return b
	case PackGzip:
		zr, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		r = zr
	case PackBzip2:
		r = bzip2.NewReader(bytes.NewReader(b))
	case PackZip:
		zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			t.Fatal(err)
		}
		if len(zr.File) != 1 {
			t.Fatalf("%d entries", len(zr.File))
		}
		f, err := zr.File[0].Open()
		if err != nil {
			t.Fatal(err)
		}
		r = f
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// getWith sends a GET with headers; a body cut short comes back with its error.
func getWith(t *testing.T, url string, h http.Header) (reply, []byte, error) {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	req.Header = h
	resp, err := client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return reply{resp.StatusCode, resp.Header}, b, err
}

// /epg/<guide>.<ext> serves the guide raw, gzip, zip and bzip2 with ETag and Last-Modified, and
// answers conditional requests with 304; the packing follows the extension or ?pack=.
func TestServeGuides(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {}})
	s.SetGuide("mine", GuideConfig{Guide: GuideSmall, Base: guideBase})
	var raw bytes.Buffer
	if err := WriteGuide(&raw, GuideSmall, GuideOptions{Base: guideBase, URL: s.URL("")}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ path, pack, ct string }{
		{"/epg/mine.xml", PackRaw, "application/xml"},
		{"/epg/mine.xml.gz", PackGzip, "application/gzip"},
		{"/epg/mine.zip", PackZip, "application/zip"},
		{"/epg/mine.xml.bz2", PackBzip2, "application/x-bzip2"},
		{"/epg/mine.xml?pack=gzip&ce=gzip", PackGzip, "application/gzip"}, // wrong extension and header
	} {
		resp, b, err := getWith(t, s.URL(c.path), nil)
		if err != nil || resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != c.ct {
			t.Fatalf("%s: %v %d %q", c.path, err, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
		if !bytes.Equal(unpack(t, c.pack, b), raw.Bytes()) {
			t.Fatalf("%s: other content", c.path)
		}
		etag, mod := resp.Header.Get("ETag"), resp.Header.Get("Last-Modified")
		if etag == "" || mod == "" {
			t.Fatalf("%s: no validators", c.path)
		}
		resp, _, _ = getWith(t, s.URL(c.path), http.Header{"If-None-Match": {etag}})
		if resp.StatusCode != http.StatusNotModified {
			t.Fatalf("%s If-None-Match: %d", c.path, resp.StatusCode)
		}
		resp, _, _ = getWith(t, s.URL(c.path), http.Header{"If-Modified-Since": {mod}})
		if resp.StatusCode != http.StatusNotModified {
			t.Fatalf("%s If-Modified-Since: %d", c.path, resp.StatusCode)
		}
	}
	first, _, _ := getWith(t, s.URL("/epg/mine.xml"), nil)
	// Shrink on command: a new version with other validators.
	s.SetGuide("mine", GuideConfig{Guide: GuideShrunk, Base: guideBase})
	resp, b, _ := getWith(t, s.URL("/epg/mine.xml"), http.Header{"If-None-Match": {first.Header.Get("ETag")}})
	if resp.StatusCode != http.StatusOK || resp.Header.Get("ETag") == first.Header.Get("ETag") ||
		strings.Count(string(b), "<programme ") >= strings.Count(raw.String(), "<programme ") {
		t.Fatalf("shrunk: %d", resp.StatusCode)
	}
	// A break in the middle of reading.
	s.SetGuide("cut", GuideConfig{Guide: GuideSmall, Cut: 1000})
	if _, b, err := getWith(t, s.URL("/epg/cut.xml.gz"), nil); err == nil || len(b) != 1000 {
		t.Fatalf("cut: %v after %d bytes", err, len(b))
	}
	s.SetGuide("down", GuideConfig{Guide: GuideSmall, Status: 503})
	if resp, _, _ := getWith(t, s.URL("/epg/down.xml"), nil); resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status %d", resp.StatusCode)
	}
	// Hostile guides come packed as they are; the large one is a stream.
	resp, b, _ = getWith(t, s.URL("/epg/zip-two-entries.xml"), nil)
	if resp.StatusCode != http.StatusOK || !bytes.HasPrefix(b, []byte("PK\x03\x04")) {
		t.Fatalf("zip-two-entries: %d % x", resp.StatusCode, b[:4])
	}
	resp, b, err := getWith(t, s.URL("/epg/large.xml.gz?channels=4&days=1"), nil)
	if err != nil || resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Length") != "" {
		t.Fatalf("large: %v %d %q", err, resp.StatusCode, resp.Header.Get("Content-Length"))
	}
	if n := strings.Count(string(unpack(t, PackGzip, b)), "<programme "); n < 4*69 {
		t.Fatalf("large: %d programmes", n)
	}
	if resp, _, _ := getWith(t, s.URL("/epg/nothing.xml"), nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown guide %d", resp.StatusCode)
	}
}

// xmltv.php answers with the simulator's channels under the Xtream account, 401 otherwise.
func TestServeXtreamGuide(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {}, "b": {}})
	resp, b, err := getWith(t, s.URL("/xmltv.php?username="+XtreamUser+"&password="+XtreamPass), nil)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("%v %d", err, resp.StatusCode)
	}
	text := string(b)
	if !strings.Contains(text, `<channel id="a.livetest">`) || !strings.Contains(text, `<channel id="b.livetest">`) ||
		strings.Count(text, "<programme ") != 96 {
		t.Fatalf("%.300s", text)
	}
	if resp, _, _ := getWith(t, s.URL("/xmltv.php?username="+XtreamUser+"&password=wrong"), nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", resp.StatusCode)
	}
	s.SetGuide(XtreamGuide, GuideConfig{Pack: PackGzip})
	resp, b, _ = getWith(t, s.URL("/xmltv.php?username="+XtreamUser+"&password="+XtreamPass), nil)
	if !bytes.HasPrefix(b, []byte{0x1F, 0x8B}) || resp.Header.Get("Content-Type") != "application/gzip" {
		t.Fatalf("gzip xmltv.php: %q", resp.Header.Get("Content-Type"))
	}
}

// The control API sets an alias.
func TestControlGuides(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {}})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, s.URL("/_sim/epg/x?guide=zones&pack=bzip2"), nil)
	resp, err := client().Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("%v", err)
	}
	resp.Body.Close()
	_, b := get(t, s.URL("/epg/x.xml"))
	if !strings.Contains(string(unpack(t, PackBzip2, b)), `channel="october.livetest"`) {
		t.Fatal("alias not set")
	}
	req, _ = http.NewRequestWithContext(t.Context(), http.MethodPost, s.URL("/_sim/epg/x?guide=none"), nil)
	resp, err = client().Do(req)
	if err != nil || resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown guide accepted")
	}
	resp.Body.Close()
}
