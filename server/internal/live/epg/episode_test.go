package epg_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/epg"
)

// episode is the episode data of a programme as the reader keeps it.
type episode struct {
	Season, Episode     int
	EpisodeID, SeriesID string
	Categories          []string
	Year                int
}

// readEpisodes reads one programme per body (each an hour after the last, from 11:00 on) and returns the
// episode data of each, by title.
func readEpisodes(t *testing.T, bodies map[string]string) map[string]episode {
	t.Helper()
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><tv><channel id="eins.de"><display-name>Eins</display-name></channel>`)
	i := 0
	for title, body := range bodies {
		fmt.Fprintf(&b, `<programme start="202612111%d0000 +0000" stop="202612111%d3000 +0000" channel="eins.de"><title>%s</title>%s</programme>`,
			i, i, title, body)
		i++
	}
	b.WriteString(`</tv>`)
	if i > 10 {
		t.Fatal("at most ten programmes")
	}
	g, err := read(t, []byte(b.String()), epg.DefaultLimits, epg.Options{Now: now, Want: all})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]episode{}
	for _, p := range channel(g, "eins.de").Programmes {
		out[p.Title] = episode{p.Season, p.Episode, p.EpisodeID, p.SeriesID, p.Categories, p.Year}
	}
	if len(out) != len(bodies) {
		t.Fatalf("read %d programmes, want %d", len(out), len(bodies))
	}
	return out
}

func checkEpisodes(t *testing.T, bodies map[string]string, want map[string]episode) {
	t.Helper()
	got := readEpisodes(t, bodies)
	for title, w := range want {
		if g := got[title]; !reflect.DeepEqual(g, w) {
			t.Errorf("%s: got %+v, want %+v", title, g, w)
		}
	}
}

// TestReaderEpisodeNum (K32-T-33): xmltv_ns is zero-based in the file and one-based in what the reader
// keeps; a part «n/total» counts n; an unknown season leaves only the episode. onscreen is kept only in
// the forms «S02E05» and «2x05», and xmltv_ns goes first. Anything else stays empty.
func TestReaderEpisodeNum(t *testing.T) {
	ns := func(v string) string { return `<episode-num system="xmltv_ns">` + v + `</episode-num>` }
	on := func(v string) string { return `<episode-num system="onscreen">` + v + `</episode-num>` }
	checkEpisodes(t, map[string]string{
		"ns full":       ns("1.4.0/1"),
		"ns no season":  ns(" . 4 . "),
		"ns parts":      ns("0/3 . 9/12 . 0/2"),
		"ns two parts":  ns("2.0"),
		"ns over first": ns("x.4.") + ns("3.1."),
		"on S02E05":     on("S02E05"),
		"on 2x05":       on("2x05"),
		"on words":      on("Staffel 2, Folge 5"),
		"on partial":    on("E05"),
		"ns before on":  on("S07E07") + ns("1.4."),
	}, map[string]episode{
		"ns full":       {Season: 2, Episode: 5},
		"ns no season":  {Episode: 5},
		"ns parts":      {Season: 1, Episode: 10},
		"ns two parts":  {Season: 3, Episode: 1},
		"ns over first": {Season: 4, Episode: 2}, // the unreadable first one is passed over
		"on S02E05":     {Season: 2, Episode: 5},
		"on 2x05":       {Season: 2, Episode: 5},
		"on words":      {},
		"on partial":    {},
		"ns before on":  {Season: 2, Episode: 5},
	})
}

// TestReaderEpisodeNumInvalid: values that do not read safely stay empty, the programme stays.
func TestReaderEpisodeNumInvalid(t *testing.T) {
	ns := func(v string) string { return `<episode-num system="xmltv_ns">` + v + `</episode-num>` }
	on := func(v string) string { return `<episode-num system="onscreen">` + v + `</episode-num>` }
	checkEpisodes(t, map[string]string{
		"ns empty":      ns(".."),
		"ns one part":   ns("4"),
		"ns four parts": ns("1.2.3.4"),
		"ns letters":    ns("a.4."),
		"ns negative":   ns("-1.4."),
		"ns too big":    ns("9999.4."),
		"ns too long":   ns(strings.Repeat(" ", 70) + "1.4."),
		"ns bad total":  ns("1/x.4."),
		"on S00E05":     on("S00E05"),
		"other system":  `<episode-num system="common">S02E05</episode-num>`,
	}, map[string]episode{
		"ns empty": {}, "ns one part": {}, "ns four parts": {}, "ns letters": {}, "ns negative": {}, "ns too big": {},
		"ns too long": {}, "ns bad total": {}, "on S00E05": {}, "other system": {},
	})
}

// TestReaderProgID (K32-T-33): dd_progid gives the series id (before the dot) and the episode id (the
// whole id) only with an episode part that is not all zeros.
func TestReaderProgID(t *testing.T) {
	dd := func(v string) string { return `<episode-num system="dd_progid">` + v + `</episode-num>` }
	checkEpisodes(t, map[string]string{
		"with episode":  dd(" EP01234567.0012 "),
		"without part":  dd("SH01234567"),
		"zeros":         dd("SH01234567.0000"),
		"empty part":    dd("SH01234567."),
		"no series":     dd(".0012"),
		"two dots":      dd("EP1.2.3"),
		"bad character": dd("EP0123&amp;4567 Ä.0012"),
		"too long":      dd(strings.Repeat("E", 129)),
		"with numbers":  dd("EP01234567.0012") + `<episode-num system="xmltv_ns">0.1.</episode-num>`,
	}, map[string]episode{
		"with episode":  {SeriesID: "EP01234567", EpisodeID: "EP01234567.0012"},
		"without part":  {SeriesID: "SH01234567"},
		"zeros":         {SeriesID: "SH01234567"},
		"empty part":    {SeriesID: "SH01234567"},
		"no series":     {},
		"two dots":      {},
		"bad character": {},
		"too long":      {},
		"with numbers":  {Season: 1, Episode: 2, SeriesID: "EP01234567", EpisodeID: "EP01234567.0012"},
	})
}

// TestReaderCategoriesAndYear (K32-T-33): every category in the order of the file, cleaned, without
// repetitions, at most 16 of at most 128 characters; the year of date in the usual forms, four digits.
func TestReaderCategoriesAndYear(t *testing.T) {
	var many strings.Builder
	for i := range 20 {
		fmt.Fprintf(&many, `<category>K%02d</category>`, i)
	}
	wantMany := make([]string, 16)
	for i := range wantMany {
		wantMany[i] = fmt.Sprintf("K%02d", i)
	}
	date := func(v string) string { return `<date>` + v + `</date>` }
	checkEpisodes(t, map[string]string{
		"categories": `<category lang="de">Krimi</category><category lang="en">Crime</category><category>  Serie&#x202e; </category>` +
			`<category>Krimi</category><category></category>`,
		"many": many.String(),
		"long": `<category>` + strings.Repeat("a", 200) + `</category>`,
	}, map[string]episode{
		"categories": {Categories: []string{"Krimi", "Crime", "Serie"}},
		"many":       {Categories: wantMany},
		"long":       {Categories: []string{strings.Repeat("a", 128)}},
	})
	checkEpisodes(t, map[string]string{
		"year":      date("2024"),
		"full date": date("20240131"),
		"with time": date("20240131203000 +0100"),
		"dashes":    date("2024-01-31"),
		"bad years": date("24"),
		"odd":       date("12345"),
		"words":     date("2024abc"),
		"early":     date("0999"),
	}, map[string]episode{
		"year":      {Year: 2024},
		"full date": {Year: 2024},
		"with time": {Year: 2024},
		"dashes":    {Year: 2024},
		"bad years": {},
		"odd":       {},
		"words":     {},
		"early":     {},
	})
}

// TestReaderNoRatingNoIcon (K32-T-33, 9.3 and 10.4): ratings and pictures of the programme data are not
// kept; the programme has no field for them, and they change nothing else that is read.
func TestReaderNoRatingNoIcon(t *testing.T) {
	for _, f := range reflect.VisibleFields(reflect.TypeFor[epg.Programme]()) {
		if n := strings.ToLower(f.Name); strings.Contains(n, "rating") || strings.Contains(n, "icon") || strings.Contains(n, "image") {
			t.Errorf("programme keeps %s", f.Name)
		}
	}
	checkEpisodes(t, map[string]string{
		"rated": `<rating system="FSK"><value>16</value><icon src="https://img.example/fsk16.png"/></rating>` +
			`<icon src="https://img.example/p.jpg"/><star-rating><value>4/5</value></star-rating>`,
	}, map[string]episode{"rated": {}})
}

// TestReaderEpisodeNumBothSystems: xmltv_ns with season and episode holds; without a season, onscreen
// with season and the same (or no other) episode holds; when the episode numbers differ, xmltv_ns stays.
// The form «2x05» takes at most three digits of season and four of episode: resolutions stay empty.
func TestReaderEpisodeNumBothSystems(t *testing.T) {
	ns := func(v string) string { return `<episode-num system="xmltv_ns">` + v + `</episode-num>` }
	on := func(v string) string { return `<episode-num system="onscreen">` + v + `</episode-num>` }
	checkEpisodes(t, map[string]string{
		"ns whole":       ns("0.3.") + on("S02E05"),
		"ns no season":   ns(".4.") + on("S02E05"),
		"ns other ep":    ns(".6.") + on("S02E05"),
		"ns season only": ns("1..") + on("S02E05"),
		"resolution":     on("1920x1080"),
		"resolution 2":   on("1280x720"),
		"x short":        on("2x05"),
		"x long":         on("12x105"),
	}, map[string]episode{
		"ns whole":       {Season: 1, Episode: 4},
		"ns no season":   {Season: 2, Episode: 5},
		"ns other ep":    {Episode: 7},
		"ns season only": {Season: 2},
		"resolution":     {},
		"resolution 2":   {},
		"x short":        {Season: 2, Episode: 5},
		"x long":         {Season: 12, Episode: 105},
	})
}

// TestReaderEpisodeDataOnlyWhenKept: the episode data is read only for programmes that are kept; a
// mapping run (no Want) and programmes outside the window give the same channels and summaries as a
// file without episode data, and a kept programme still has it.
func TestReaderEpisodeDataOnlyWhenKept(t *testing.T) {
	file := func(extra string) []byte {
		return []byte(`<?xml version="1.0" encoding="UTF-8"?><tv><channel id="eins.de"><display-name>Eins</display-name></channel>` +
			`<programme start="20261211110000 +0000" stop="20261211130000 +0000" channel="eins.de"><title>Jetzt</title>` + extra + `</programme>` +
			`<programme start="20261201110000 +0000" stop="20261201130000 +0000" channel="eins.de"><title>Alt</title>` + extra + `</programme>` +
			`</tv>`)
	}
	extra := `<episode-num system="xmltv_ns">1.4.</episode-num><episode-num system="dd_progid">EP1.2</episode-num>` +
		`<category>Krimi</category><date>2024</date>`
	for _, want := range []func(string) bool{nil, all} {
		plain, err := read(t, file(""), epg.DefaultLimits, epg.Options{Now: now, Want: want})
		if err != nil {
			t.Fatal(err)
		}
		rich, err := read(t, file(extra), epg.DefaultLimits, epg.Options{Now: now, Want: want})
		if err != nil {
			t.Fatal(err)
		}
		if want == nil {
			if !reflect.DeepEqual(plain, rich) {
				t.Fatalf("mapping run differs:\n%+v\n%+v", plain, rich)
			}
			continue
		}
		ps := channel(rich, "eins.de").Programmes
		if len(ps) != 1 || ps[0].Title != "Jetzt" || ps[0].Season != 2 || ps[0].SeriesID != "EP1" || ps[0].Year != 2024 {
			t.Fatalf("kept programmes: %+v", ps)
		}
	}
}
