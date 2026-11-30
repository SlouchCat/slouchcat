package xmltv

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// result is what one parse gave the Sink.
type result struct {
	channels   []Channel
	programmes []Programme
	rep        *Report
	err        error
}

// testNow lies inside the window of every test file (they are around 1 December 2026).
var testNow = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func parseBytes(t testing.TB, b []byte, o Options) result {
	t.Helper()
	if o.Now.IsZero() {
		o.Now = testNow
	}
	var res result
	res.rep, res.err = Parse(context.Background(), bytes.NewReader(b), int64(len(b)), o, Sink{
		Channel:   func(c Channel) error { res.channels = append(res.channels, c); return nil },
		Programme: func(p Programme) error { res.programmes = append(res.programmes, p); return nil },
	})
	return res
}

func mustParse(t testing.TB, b []byte, o Options) result {
	t.Helper()
	res := parseBytes(t, b, o)
	if res.err != nil {
		t.Fatalf("parse: %v", res.err)
	}
	return res
}

func wantCode(t testing.TB, err error, code string) {
	t.Helper()
	if got := CodeOf(err); got != code {
		t.Fatalf("error %v (code %q), want code %q", err, got, code)
	}
}

// doc wraps channel and programme elements into an XMLTV document.
func doc(body ...string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>` + "\n<tv generator-info-name=\"livetest\">\n" +
		strings.Join(body, "\n") + "\n</tv>\n")
}

func chanEl(id, name string) string {
	return fmt.Sprintf(`<channel id=%q><display-name>%s</display-name></channel>`, id, name)
}

// prog writes a programme; stop "" leaves the attribute out; extra goes inside.
func prog(ch, start, stop, title string, extra ...string) string {
	s := fmt.Sprintf(`<programme channel=%q start=%q`, ch, start)
	if stop != "" {
		s += fmt.Sprintf(` stop=%q`, stop)
	}
	s += ">"
	if title != "" {
		s += "<title>" + title + "</title>"
	}
	return s + strings.Join(extra, "") + "</programme>"
}

func gz(t testing.TB, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type zipEntry struct {
	name   string
	method uint16
	data   []byte
}

func zipOf(t testing.TB, entries ...zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, e := range entries {
		if e.method == zip.Store || e.method == zip.Deflate {
			f, err := w.CreateHeader(&zip.FileHeader{Name: e.name, Method: e.method})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.Write(e.data); err != nil {
				t.Fatal(err)
			}
			continue
		}
		// Another method (bzip2 = 12): the bytes go in as they are.
		f, err := w.CreateRaw(&zip.FileHeader{Name: e.name, Method: e.method, CompressedSize64: uint64(len(e.data)), UncompressedSize64: uint64(len(e.data))})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write(e.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// small is a guide of two channels and a day, every field present.
func small() []byte {
	var body []string
	body = append(body, chanEl("eins.test", "Testsender Eins"), chanEl("zwei.test", "Testsender Zwei"))
	for _, ch := range []string{"eins.test", "zwei.test"} {
		start := time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC)
		for i := range 12 {
			stop := start.Add(time.Duration(30+15*(i%3)) * time.Minute)
			body = append(body, prog(ch, start.Format("20060102150405 -0700"), stop.Format("20060102150405 -0700"),
				fmt.Sprintf("Sendung %d", i+1),
				`<sub-title>Folge `+fmt.Sprint(i+1)+`</sub-title><desc lang="de">Beschreibung</desc>`,
				`<category lang="de">Dokumentation</category><episode-num system="xmltv_ns">0.`+fmt.Sprint(i)+`.</episode-num>`,
				`<episode-num system="onscreen">S1 E`+fmt.Sprint(i+1)+`</episode-num><new/><date>2025</date>`,
				`<icon src="http://img.example.invalid/`+fmt.Sprint(i)+`.png"/>`))
			start = stop
		}
	}
	return doc(body...)
}
