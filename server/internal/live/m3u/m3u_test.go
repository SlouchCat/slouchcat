package m3u

import (
	"bytes"
	"errors"
	"io"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// TestReadAttributes is the table of section 9.2: every attribute read, every tolerance, DRM,
// HLS entries and the options that are not evaluated.
func TestReadAttributes(t *testing.T) {
	list := "\ufeff#EXTM3U url-tvg=\"http://198.51.100.9/a.xml, http://198.51.100.9/b.xml\" x-tvg-url='http://198.51.100.9/c.xml'\r\n" +
		"\r\n" +
		"#EXTINF:-1 tvg-id=\"alpen1.example\" tvg-name=\"Alpen 1\" tvg-logo=\"http://198.51.100.9/alpen1.png\" group-title=\"Schweiz;News\" tvg-chno=\"3\",Alpen 1 HD\r\n" +
		"http://198.51.100.7:8080/live/u/pw-FAKE/1.ts\r\n" +
		"#EXTINF:-1 tvg-id='xkt.example' group-title='Deutschland' channel-number=12,XKT, das Andere\n" +
		"#EXTGRP:Ignored because group-title came first\n" +
		"#EXTVLCOPT:http-user-agent=FakeBox/1.0\n" +
		"#EXTVLCOPT:http-referrer=http://198.51.100.9/\n" +
		"#EXTVLCOPT:network-caching=1000\n" +
		"http://198.51.100.7:8080/live/u/pw-FAKE/2.ts\n" +
		"#EXTINF:-1,Atelier\n" +
		"#EXTGRP:Kultur\n" +
		"#KODIPROP:inputstream.adaptive.manifest_type=hls\n" +
		"https://198.51.100.8/atelier/index.m3u8\n" +
		"#EXTINF:-1 tvg-id=\"pay.tv\" catchup=\"default\" catchup-source=\"http://198.51.100.9/cu\",Pay\n" +
		"#KODIPROP:inputstream.adaptive.license_type=com.widevine.alpha\n" +
		"#KODIPROP:inputstream.adaptive.license_key=http://198.51.100.9/lic\n" +
		"http://198.51.100.7/pay.mpd\n" +
		"#EXTINF:-1 tvg-id=\"alpen1.example\" drm-type=\"x\" tvg-chno=\"0\",Doppelt\n" +
		"http://198.51.100.7/dup.ts\n"
	l, err := Read(strings.NewReader(list))
	if err != nil {
		t.Fatal(err)
	}
	if !l.Header || l.Truncated || l.Dropped != 0 {
		t.Fatalf("header %v truncated %v dropped %d", l.Header, l.Truncated, l.Dropped)
	}
	if want := []string{"http://198.51.100.9/a.xml", "http://198.51.100.9/b.xml", "http://198.51.100.9/c.xml"}; !reflect.DeepEqual(l.GuideURLs, want) {
		t.Fatalf("guide addresses %q", l.GuideURLs)
	}
	want := []Entry{
		{Name: "Alpen 1 HD", TvgID: "alpen1.example", TvgName: "Alpen 1", Logo: "http://198.51.100.9/alpen1.png", Group: "Schweiz", Number: 3,
			URL: "http://198.51.100.7:8080/live/u/pw-FAKE/1.ts"},
		{Name: "XKT, das Andere", TvgID: "xkt.example", Group: "Deutschland", Number: 12, URL: "http://198.51.100.7:8080/live/u/pw-FAKE/2.ts",
			UserAgent: "FakeBox/1.0", Referrer: "http://198.51.100.9/"},
		{Name: "Atelier", Group: "Kultur", URL: "https://198.51.100.8/atelier/index.m3u8", HLS: true},
		{Name: "Pay", TvgID: "pay.tv", URL: "http://198.51.100.7/pay.mpd", DRM: true},
		{Name: "Doppelt", TvgID: "alpen1.example", URL: "http://198.51.100.7/dup.ts", DRM: true},
	}
	if !reflect.DeepEqual(l.Entries, want) {
		t.Fatalf("entries\n got %+v\nwant %+v", l.Entries, want)
	}
}

// TestReadTolerances: a list without #EXTM3U, with bare addresses, an #EXTINF without address
// followed by the next one, an unreadable address and a list that ends inside an entry.
func TestReadTolerances(t *testing.T) {
	for _, tc := range []struct {
		name      string
		list      string
		names     []string
		truncated bool
		dropped   int
	}{
		{"no header", "#EXTINF:-1,Eins\nhttp://198.51.100.7/1.ts\n", []string{"Eins"}, false, 0},
		{"bare address", "#EXTM3U\nhttp://198.51.100.7/live/sender.ts\nhttp://198.51.100.7/\n", []string{"sender.ts", "198.51.100.7"}, false, 0},
		{"extinf without address", "#EXTINF:-1,Weg\n#EXTINF:-1,Da\nhttp://198.51.100.7/2.ts", []string{"Da"}, false, 0},
		{"unreadable address", "#EXTINF:-1,Kaputt\nnot an address\n#EXTINF:-1,Gut\nhttp://198.51.100.7/3.ts\n", []string{"Gut"}, false, 1},
		{"ends inside an entry", "#EXTM3U\n#EXTINF:-1,Eins\nhttp://198.51.100.7/1.ts\n#EXTINF:-1,Zwei\n", []string{"Eins"}, true, 0},
		{"empty", "", nil, false, 0},
		{"lower case directives", "#extm3u\n#extinf:-1 group-title=\"G\",Klein\nhttp://198.51.100.7/k.ts\n", []string{"Klein"}, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, err := Read(strings.NewReader(tc.list))
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, e := range l.Entries {
				names = append(names, e.Name)
			}
			if !reflect.DeepEqual(names, tc.names) || l.Truncated != tc.truncated || l.Dropped != tc.dropped {
				t.Fatalf("names %q truncated %v dropped %d", names, l.Truncated, l.Dropped)
			}
		})
	}
}

// TestReadCleansText: control, format and direction characters (an overriding RLO, a zero-width
// joiner, an escape) are removed from names and groups, a script in a name stays plain text, and
// long names, groups, identifiers and lines are cut.
func TestReadCleansText(t *testing.T) {
	long := strings.Repeat("x", 300)
	list := "#EXTINF:-1 tvg-id=\"" + long + "\" group-title=\"\u202eGruppe\u200d\",<script>alert(1)</script>\u202e\x1b[31mRot\n" +
		"http://198.51.100.7/1.ts\n" +
		"#EXTINF:-1," + strings.Repeat("Ä", 150) + "\n" +
		"http://198.51.100.7/2.ts\n" +
		"#EXTINF:-1,Lang " + strings.Repeat("y", 2*MaxLineBytes) + "\n" +
		"http://198.51.100.7/3.ts\n"
	l, err := Read(strings.NewReader(list))
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Entries) != 3 {
		t.Fatalf("%d entries", len(l.Entries))
	}
	e := l.Entries[0]
	if e.Name != "<script>alert(1)</script>[31mRot" || e.Group != "Gruppe" || len(e.TvgID) != MaxValueBytes {
		t.Fatalf("name %q group %q tvg-id %d bytes", e.Name, e.Group, len(e.TvgID))
	}
	if n := len([]rune(l.Entries[1].Name)); n != MaxNameRunes {
		t.Fatalf("name of %d characters", n)
	}
	if n := len([]rune(l.Entries[2].Name)); n != MaxNameRunes || l.Entries[2].URL != "http://198.51.100.7/3.ts" {
		t.Fatalf("overlong line: name of %d characters, address %q", n, l.Entries[2].URL)
	}
}

// TestReadLimits: a list over MaxBytes and one over MaxEntries are refused; an address over
// MaxURLBytes is dropped.
func TestReadLimits(t *testing.T) {
	big := io.MultiReader(strings.NewReader("#EXTM3U\n"), &repeat{b: []byte("# filler line\n"), n: MaxBytes/14 + 2})
	if _, err := Read(big); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("over %d bytes: %v", MaxBytes, err)
	}
	var b bytes.Buffer
	for i := range MaxEntries + 1 {
		b.WriteString("#EXTINF:-1,S" + strconv.Itoa(i) + "\nhttp://198.51.100.7/" + strconv.Itoa(i) + ".ts\n")
	}
	if _, err := Read(&b); !errors.Is(err, ErrTooManyEntries) {
		t.Fatalf("over %d entries: %v", MaxEntries, err)
	}
	l, err := Read(strings.NewReader("#EXTINF:-1,Lang\nhttp://198.51.100.7/" + strings.Repeat("a", MaxURLBytes) + "\n"))
	if err != nil || len(l.Entries) != 0 || l.Dropped != 1 {
		t.Fatalf("overlong address: %v, %d entries, %d dropped", err, len(l.Entries), l.Dropped)
	}
}

// TestReadPassesReadErrors: a broken reader (a cut gzip stream) is an error, not a short list.
func TestReadPassesReadErrors(t *testing.T) {
	r := io.MultiReader(strings.NewReader("#EXTM3U\n#EXTINF:-1,Eins\n"), errReader{io.ErrUnexpectedEOF})
	if _, err := Read(r); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("read error: %v", err)
	}
}

type repeat struct {
	b   []byte
	n   int
	off int
}

func (r *repeat) Read(p []byte) (int, error) {
	if r.n == 0 {
		return 0, io.EOF
	}
	k := copy(p, r.b[r.off:])
	r.off += k
	if r.off == len(r.b) {
		r.off = 0
		r.n--
	}
	return k, nil
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }
