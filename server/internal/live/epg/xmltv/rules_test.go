package xmltv

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
)

const ch = "a.test"

func one(start, stop, title string, extra ...string) []byte {
	return doc(chanEl(ch, "A"), prog(ch, start, stop, title, extra...))
}

// AK-L-109: per rule of 09 section 4 the expected result and its counter; nothing is made up.
func TestDataQualityRules(t *testing.T) {
	type check func(t *testing.T, res result)
	kept := func(n int) check {
		return func(t *testing.T, res result) {
			if len(res.programmes) != n {
				t.Fatalf("%d programmes, want %d", len(res.programmes), n)
			}
		}
	}
	counts := func(want Counts) check {
		return func(t *testing.T, res result) {
			got := res.rep.Counts
			got.Directives = 0
			if got != want {
				t.Fatalf("counts\n got %+v\nwant %+v", got, want)
			}
		}
	}
	prog0 := func(f func(t *testing.T, p Programme)) check {
		return func(t *testing.T, res result) { f(t, res.programmes[0]) }
	}
	const s, e = "20261201100000 +0000", "20261201110000 +0000"
	for _, c := range []struct {
		name   string
		b      []byte
		checks []check
	}{
		{"title missing", one(s, e, ""), []check{kept(0), counts(Counts{NoTitle: 1})}},
		{"title empty", one(s, e, "  "), []check{kept(0), counts(Counts{NoTitle: 1})}},
		{"start missing", doc(chanEl(ch, "A"), `<programme channel="a.test"><title>T</title></programme>`), []check{kept(0), counts(Counts{BadStart: 1})}},
		{"start only a date", one("20261201", "", "T"), []check{kept(0), counts(Counts{BadStart: 1})}},
		{"stop unreadable", one(s, "morgen", "T"), []check{kept(1), counts(Counts{BadStop: 1, EndUnknown: 1})}},
		{"stop before start", one(s, "20261201090000 +0000", "T"), []check{kept(0), counts(Counts{StopNotAfterStart: 1})}},
		{"stop equal start", one(s, s, "T"), []check{kept(0), counts(Counts{StopNotAfterStart: 1})}},
		{"over 24 h", one(s, "20261202100001 +0000", "T"), []check{kept(0), counts(Counts{TooLong: 1})}},
		{"exactly 24 h", one(s, "20261202100000 +0000", "T"), []check{kept(1), counts(Counts{})}},
		{"under 1 min", one(s, "20261201100030 +0000", "T"), []check{kept(1), counts(Counts{VeryShort: 1})}},
		{"stop missing", doc(chanEl(ch, "A"), prog(ch, s, "", "A"), prog(ch, "20261201113000 +0000", "", "B")),
			[]check{kept(2), counts(Counts{EndDerived: 1, EndUnknown: 1}), func(t *testing.T, res result) {
				a, b := res.programmes[0], res.programmes[1]
				if !a.Stop.Equal(b.Start) || a.Flags != FlagEndDerived || !b.Stop.IsZero() || b.Flags != FlagEndUnknown {
					t.Fatalf("a %v %b, b %v %b", a.Stop, a.Flags, b.Stop, b.Flags)
				}
			}}},
		{"stop missing, next over 24 h later", doc(chanEl(ch, "A"), prog(ch, s, "", "A"), prog(ch, "20261202110000 +0000", "20261202120000 +0000", "B")),
			[]check{kept(2), counts(Counts{EndUnknown: 1})}},
		{"overlap", doc(chanEl(ch, "A"), prog(ch, s, e, "A"), prog(ch, "20261201103000 +0000", "20261201113000 +0000", "B")),
			[]check{kept(2), counts(Counts{Overlap: 2}), func(t *testing.T, res result) {
				for _, p := range res.programmes {
					if p.Flags != FlagOverlap {
						t.Fatalf("%s flags %b", p.Title, p.Flags)
					}
				}
			}}},
		{"duplicate", doc(chanEl(ch, "A"), prog(ch, s, e, "A"), prog(ch, s, e, "A")), []check{kept(1), counts(Counts{Duplicate: 1})}},
		{"same start, other title", doc(chanEl(ch, "A"), prog(ch, s, e, "A"), prog(ch, s, e, "B")), []check{kept(2), counts(Counts{Overlap: 2})}},
		{"gap kept open", doc(chanEl(ch, "A"), prog(ch, s, e, "A"), prog(ch, "20261201120000 +0000", "20261201130000 +0000", "B")),
			[]check{kept(2), counts(Counts{})}},
		{"unknown channel", doc(chanEl(ch, "A"), prog("b.test", s, e, "B")), []check{kept(0), counts(Counts{UnknownChannel: 1})}},
		{"bad channel id", doc(`<channel id=""><display-name>X</display-name></channel>`, `<channel id="`+strings.Repeat("x", 501)+`"/>`),
			[]check{kept(0), counts(Counts{BadChannels: 2})}},
		{"duplicate channel", doc(chanEl(ch, "A"), chanEl(ch, "B"), prog(ch, s, e, "T")),
			[]check{kept(1), counts(Counts{DuplicateChannels: 1}), func(t *testing.T, res result) {
				if len(res.channels) != 1 || res.channels[0].Names[0] != "A" {
					t.Fatalf("%+v", res.channels)
				}
			}}},
		{"control characters", one(s, e, "Ti\x01tel\x1b", "<desc>Zeile 1\nZeile\x02 2</desc>"),
			[]check{kept(1), counts(Counts{ControlChars: 3}), prog0(func(t *testing.T, p Programme) {
				if p.Title != "Titel" || p.Description != "Zeile 1\nZeile 2" {
					t.Fatalf("%q %q", p.Title, p.Description)
				}
			})}},
		{"html entity", one(s, e, "Film&nbsp;A &amp; B&eacute;"), []check{kept(1), prog0(func(t *testing.T, p Programme) { // &nbsp; is white space of a single-line field
			if p.Title != "Film A & Bé" || p.TitleNorm != "film a be" {
				t.Fatalf("%+q %+q", p.Title, p.TitleNorm)
			}
		})}},
		{"long fields", one(s, e, strings.Repeat("ä", 600),
			"<sub-title>"+strings.Repeat("u", 501)+"</sub-title><desc>"+strings.Repeat("d", 4001)+"</desc>",
			`<icon src="http://img.example.invalid/`+strings.Repeat("x", 2100)+`"/>`,
			strings.Repeat("<category>Genre</category>", 12)),
			[]check{kept(1), counts(Counts{TruncatedFields: 3, DroppedURLs: 1, DroppedCategories: 2}), prog0(func(t *testing.T, p Programme) {
				if utf8.RuneCountInString(p.Title) != 500 || utf8.RuneCountInString(p.Subtitle) != 500 ||
					utf8.RuneCountInString(p.Description) != 4000 || p.Icon != "" || len(p.Categories) != 10 {
					t.Fatalf("title %d, sub %d, desc %d, icon %q, %d categories", utf8.RuneCountInString(p.Title),
						utf8.RuneCountInString(p.Subtitle), utf8.RuneCountInString(p.Description), p.Icon, len(p.Categories))
				}
			})}},
		{"icon not http", one(s, e, "T", `<icon src="file:///etc/passwd"/>`), []check{kept(1), counts(Counts{DroppedURLs: 1})}},
		{"nothing made up", one(s, e, "Nur Titel"), []check{kept(1), counts(Counts{}), prog0(func(t *testing.T, p Programme) {
			want := Programme{Channel: ch, Start: utc("2026-12-01 10:00"), Stop: utc("2026-12-01 11:00"), Title: "Nur Titel", TitleNorm: "nur titel"}
			if !reflect.DeepEqual(p, want) {
				t.Fatalf("%+v", p)
			}
		})}},
		{"all fields", one(s, e, "Serie", `<sub-title>Folge</sub-title><desc>Text</desc><category>Krimi</category>`,
			`<episode-num system="xmltv_ns">1.4.</episode-num><episode-num system="onscreen">S2 E5</episode-num>`,
			`<episode-num system="dd_progid">EP0001.0002</episode-num><new/><previously-shown/><date>1999-05</date>`,
			`<icon src="https://img.example.invalid/a.png"/><rating><value>12</value></rating><unknown><deep/></unknown>`),
			[]check{kept(1), prog0(func(t *testing.T, p Programme) {
				want := Programme{Channel: ch, Start: utc("2026-12-01 10:00"), Stop: utc("2026-12-01 11:00"), Title: "Serie",
					TitleNorm: "serie", Subtitle: "Folge", Description: "Text", Categories: []string{"Krimi"}, EpisodeNS: "1.4.",
					EpisodeOnscreen: "S2 E5", ExtProgID: "EP0001.0002", New: true, Rerun: true, Year: 1999,
					Icon: "https://img.example.invalid/a.png"}
				if !reflect.DeepEqual(p, want) {
					t.Fatalf("\n got %+v\nwant %+v", p, want)
				}
			})}},
		{"out of window", doc(chanEl(ch, "A"), prog(ch, "20261220100000 +0000", "20261220110000 +0000", "Fern"),
			prog(ch, "20261129100000 +0000", "20261129110000 +0000", "Alt"), prog(ch, s, e, "Jetzt")),
			[]check{kept(1), counts(Counts{OutOfWindow: 2})}},
	} {
		t.Run(c.name, func(t *testing.T) {
			res := mustParse(t, c.b, Options{})
			for _, f := range c.checks {
				f(t, res)
			}
		})
	}
}

// The preferred language picks title, description and genres; without it, the first (09 4).
func TestLanguages(t *testing.T) {
	b := one("20261201100000 +0000", "", "",
		`<title lang="de">Tagesschau</title><title lang="en">Daily News</title>`,
		`<desc lang="en">News</desc><desc lang="de-CH">Nachrichten</desc>`,
		`<category lang="de">Nachrichten</category><category lang="en">News</category><category lang="de">Politik</category>`)
	for _, c := range []struct {
		lang, title, desc string
		cats              []string
	}{
		{"", "Tagesschau", "News", []string{"Nachrichten", "Politik"}},
		{"en", "Daily News", "News", []string{"News"}},
		{"de", "Tagesschau", "Nachrichten", []string{"Nachrichten", "Politik"}},
		{"fr", "Tagesschau", "News", []string{"Nachrichten", "Politik"}},
	} {
		p := mustParse(t, b, Options{Lang: c.lang}).programmes[0]
		if p.Title != c.title || p.Description != c.desc || !reflect.DeepEqual(p.Categories, c.cats) {
			t.Errorf("lang %q: %q %q %q", c.lang, p.Title, p.Description, p.Categories)
		}
	}
}

// The charsets of 09 section 4, streaming; an unknown one ends the parse.
func TestCharsets(t *testing.T) {
	text := `<?xml version="1.0" encoding="%s"?><tv><channel id="a.test"><display-name>Zürich €</display-name></channel>` +
		`<programme channel="a.test" start="20261201100000 +0000"><title>Grüezi “Welt”</title></programme></tv>`
	latin1, err := charmap.ISO8859_1.NewEncoder().String(strings.ReplaceAll(strings.ReplaceAll(fmt.Sprintf(text, "ISO-8859-1"), "€", "E"), "“Welt”", "Welt"))
	if err != nil {
		t.Fatal(err)
	}
	cp1252, err := charmap.Windows1252.NewEncoder().String(fmt.Sprintf(text, "windows-1252"))
	if err != nil {
		t.Fatal(err)
	}
	le, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewEncoder().String(fmt.Sprintf(text, "UTF-16"))
	if err != nil {
		t.Fatal(err)
	}
	be, err := unicode.UTF16(unicode.BigEndian, unicode.UseBOM).NewEncoder().String(fmt.Sprintf(text, "UTF-16"))
	if err != nil {
		t.Fatal(err)
	}
	noBOM, err := unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM).NewEncoder().String(fmt.Sprintf(text, "UTF-16"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, b, charset, title, channel string
	}{
		{"utf-8", fmt.Sprintf(text, "UTF-8"), "utf-8", "Grüezi “Welt”", "Zürich €"},
		{"iso-8859-1", latin1, "iso-8859-1", "Grüezi Welt", "Zürich E"},
		{"windows-1252", cp1252, "windows-1252", "Grüezi “Welt”", "Zürich €"},
		{"utf-16le", le, "utf-16le", "Grüezi “Welt”", "Zürich €"},
		{"utf-16be", be, "utf-16be", "Grüezi “Welt”", "Zürich €"},
	} {
		t.Run(c.name, func(t *testing.T) {
			res := mustParse(t, []byte(c.b), Options{})
			if res.rep.Charset != c.charset || len(res.programmes) != 1 || res.programmes[0].Title != c.title ||
				res.channels[0].Names[0] != c.channel {
				t.Fatalf("charset %q, %+v, %+v", res.rep.Charset, res.programmes, res.channels)
			}
		})
	}
	wantCode(t, parseBytes(t, []byte(fmt.Sprintf(text, "KOI8-R")), Options{}).err, CodeCharsetUnknown)
	wantCode(t, parseBytes(t, []byte(noBOM), Options{}).err, CodeCharsetUnknown) // UTF-16 without BOM
	wantCode(t, parseBytes(t, []byte(fmt.Sprintf(text, "UTF-16")), Options{}).err, CodeCharsetUnknown)
	// Invalid UTF-8 in a UTF-8 file is a broken file.
	wantCode(t, parseBytes(t, []byte(strings.Replace(fmt.Sprintf(text, "UTF-8"), "ü", "\xff", 1)), Options{}).err, CodeXMLInvalid)
}

// A broken file ends with its code and the position; what came before reached the Sink, so the
// import throws its stage away (09 3.6).
func TestBrokenFiles(t *testing.T) {
	full := small()
	cut := full[:len(full)/2]
	res := parseBytes(t, cut, Options{})
	wantCode(t, res.err, CodeTruncated)
	var e *Error
	if !errors.As(res.err, &e) || e.Offset <= 0 {
		t.Fatalf("offset of %v", res.err)
	}
	// The first 5 MiB of "Quelle testen": a cut file is no error in Partial mode.
	part := parseBytes(t, cut, Options{Partial: true})
	if part.err != nil || !part.rep.Cut || len(part.programmes) == 0 {
		t.Fatalf("partial: %v, cut %v, %d programmes", part.err, part.rep.Cut, len(part.programmes))
	}
	partGz := parseBytes(t, gz(t, full)[:len(gz(t, full))/2], Options{Partial: true})
	if partGz.err != nil || !partGz.rep.Cut {
		t.Fatalf("partial gzip: %v", partGz.err)
	}
	for _, c := range []struct {
		name, code string
		b          []byte
	}{
		{"html login page", CodeNotXMLTV, []byte(`<!DOCTYPE html><html><body><form>Login</form></body></html>`)},
		{"other root", CodeNotXMLTV, []byte(`<rss><channel/></rss>`)},
		{"wrong end tag", CodeXMLInvalid, doc(chanEl(ch, "A"), `<programme channel="a.test" start="20261201100000"><title>T</programme>`)},
		{"m3u", CodeFormatUnknown, []byte("#EXTM3U\n")},
	} {
		t.Run(c.name, func(t *testing.T) {
			wantCode(t, parseBytes(t, c.b, Options{}).err, c.code)
		})
	}
	if res := mustParse(t, []byte("<tv/>"), Options{}); len(res.programmes) != 0 {
		t.Fatal("programmes from an empty guide")
	}
}

// AK-L-347: at most 500 programmes per channel and UTC day; the rest is counted.
func TestProgrammesPerChannelAndDay(t *testing.T) {
	var b bytes.Buffer
	b.WriteString(`<tv>` + chanEl(ch, "A") + chanEl("b.test", "B"))
	day := utc("2026-12-01 00:00")
	for i := range 10_000 {
		st := day.Add(time.Duration(i) * 8640 * time.Millisecond)
		fmt.Fprintf(&b, `<programme channel="a.test" start="%s" stop="%s"><title>T%d</title></programme>`,
			st.Format("20060102150405 -0700"), st.Add(8*time.Second).Format("20060102150405 -0700"), i)
	}
	for i := range 600 { // b.test: 300 on each of two days
		st := day.Add(time.Duration(i) * 288 * time.Second)
		fmt.Fprintf(&b, `<programme channel="b.test" start="%s"><title>T</title></programme>`, st.Format("20060102150405 -0700"))
	}
	b.WriteString(`</tv>`)
	res := mustParse(t, b.Bytes(), Options{Now: day})
	perChannel := map[string]int{}
	for _, p := range res.programmes {
		perChannel[p.Channel]++
	}
	if perChannel["a.test"] != 500 || perChannel["b.test"] != 600 || res.rep.Counts.OverDayLimit != 9500 {
		t.Fatalf("%v, over %d", perChannel, res.rep.Counts.OverDayLimit)
	}
	capped := mustParse(t, b.Bytes(), Options{Now: day, MaxProgrammes: 700})
	if len(capped.programmes) != 700 || capped.rep.Counts.OverTotalLimit != 400 {
		t.Fatalf("%d programmes, over total %d", len(capped.programmes), capped.rep.Counts.OverTotalLimit)
	}
}

// Wanted decides before the programme is read (09 3.4): unmapped channels are passed over, and
// a mapped channel the file declares only later is read.
func TestWanted(t *testing.T) {
	b := doc(prog("late.test", "20261201100000 +0000", "", "Früh"), chanEl("late.test", "L"), chanEl(ch, "A"),
		prog(ch, "20261201100000 +0000", "", "A"), prog("nobody.test", "20261201100000 +0000", "", "N"))
	var got []string
	rep, err := Parse(context.Background(), bytes.NewReader(b), int64(len(b)), Options{Now: testNow}, Sink{
		Wanted:    func(id string) bool { return id == "late.test" },
		Programme: func(p Programme) error { got = append(got, p.Title); return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"Früh"}) || rep.Counts.Unmapped != 1 || rep.Counts.UnknownChannel != 1 || rep.Channels != 2 {
		t.Fatalf("%v, %+v", got, rep.Counts)
	}
	// An error of the Sink ends the parse with that error.
	stop := errors.New("stop")
	_, err = Parse(context.Background(), bytes.NewReader(b), int64(len(b)), Options{Now: testNow}, Sink{
		Channel: func(Channel) error { return stop },
	})
	if !errors.Is(err, stop) {
		t.Fatalf("%v", err)
	}
}

func TestNormTitle(t *testing.T) {
	for in, want := range map[string]string{
		"Tatort":                    "tatort",
		"  Der   Bergdoktor (Wh.) ": "der bergdoktor wh",
		"Ça va, Élodie?":            "ca va elodie",
		"Straße – 24/7":             "straße 24 7",
		"":                          "",
		"!!!":                       "",
	} {
		if got := NormTitle(in); got != want {
			t.Errorf("NormTitle(%q) = %q, want %q", in, got, want)
		}
	}
}
