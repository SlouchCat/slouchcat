package xmltv

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"testing"
	"time"
	"unicode/utf8"
)

// FuzzXMLTV: the parser never panics (a panic would surface as CodeInternal, which fails here),
// stays within its limits and gives the Sink only programmes that keep the rules of 09
// section 4 (AK-L-254; the seeds run in every test run, the 60 s fuzzing weekly with the other
// fuzz targets of live TV, also under -race).
func FuzzXMLTV(f *testing.F) {
	raw := small()
	for _, s := range [][]byte{
		raw,
		gz(f, raw),
		zipOf(f, zipEntry{"g.xml", zip.Deflate, raw}),
		doc(chanEl("a", "A"), prog("a", "20261025023000", "", "T"), prog("a", "20261025020000", "20261025023000 +0100", "U")),
		doc(chanEl("a", "A"), prog("a", "202612011000 +01:00", "", "T"), prog("a", "202612011000 +01:00", "", "T")),
		[]byte(`<?xml version="1.0" encoding="windows-1252"?><tv><channel id="a"><display-name>` + "\x80\x93" + `</display-name></channel></tv>`),
		[]byte(`<!DOCTYPE tv [<!ENTITY x "y">]><tv>&x;</tv>`),
		[]byte("<tv><!-- \x01 --><a><b><c/></b></a></tv>"),
		{0xFF, 0xFE, '<', 0, 't', 0, 'v', 0, '/', 0, '>', 0},
	} {
		f.Add(s)
	}
	if bz, err := os.ReadFile("testdata/small.xml.bz2"); err == nil {
		f.Add(bz)
	}
	zrh, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		lim := Limits{MaxUnpacked: 8 << 20, MaxDuration: 10 * time.Second}
		var n int
		rep, err := Parse(context.Background(), bytes.NewReader(b), int64(len(b)),
			Options{Zone: zrh, Now: testNow, Days: 14, LookbackHours: 72, Limits: lim}, Sink{
				Programme: func(p Programme) error {
					n++
					switch {
					case p.Title == "" || utf8.RuneCountInString(p.Title) > MaxTitle || p.TitleNorm != NormTitle(p.Title):
						t.Fatalf("title %q", p.Title)
					case !p.Stop.IsZero() && !p.Stop.After(p.Start):
						t.Fatalf("stop %v not after start %v", p.Stop, p.Start)
					case !p.Stop.IsZero() && p.Stop.Sub(p.Start) > MaxProgramme:
						t.Fatalf("longer than 24 h")
					case p.Stop.IsZero() != (p.Flags&FlagEndUnknown != 0):
						t.Fatalf("end unknown flag %b with stop %v", p.Flags, p.Stop)
					case utf8.RuneCountInString(p.Description) > MaxDescription || len(p.Categories) > MaxCategories || len(p.Icon) > MaxURL:
						t.Fatalf("field over its limit")
					}
					return nil
				},
			})
		if CodeOf(err) == CodeInternal {
			t.Fatalf("panic in the parser: %v", err)
		}
		if rep.UnpackedBytes > lim.MaxUnpacked+1 || rep.Programmes != n {
			t.Fatalf("unpacked %d, programmes %d of %d", rep.UnpackedBytes, rep.Programmes, n)
		}
	})
}

// FuzzTime: every time string is either refused or resolves in UTC and Europe/Zurich.
func FuzzTime(f *testing.F) {
	for _, s := range []string{"20261201120000 +0100", "202610250230", "20260329023000", "20261201120000Z", "2026 1201", "99999999999999 -1459"} {
		f.Add(s)
	}
	zrh, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, s string) {
		w, err := parseWall(s)
		if err != nil {
			return
		}
		for _, loc := range []*time.Location{nil, zrh} {
			a, b, r := resolve(w, loc)
			if r == resAmbiguous && b-a != 3600 {
				t.Fatalf("%q: readings %d and %d", s, a, b)
			}
		}
	})
}
