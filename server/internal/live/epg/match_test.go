package epg_test

import (
	"fmt"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/epg"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

func result(rs []epg.Result, id int64) epg.Result {
	for _, r := range rs {
		if r.ChannelID == id {
			return r
		}
	}
	return epg.Result{}
}

// TestMatch (K31-F-41): only what is unambiguous is mapped automatically; same names, «+1»
// channels and HD/SD pairs become suggestions.
func TestMatch(t *testing.T) {
	theirs := []epg.Theirs{
		{SourceID: 1, ID: "DasNeue.example", Names: []string{"Das Neue"}, Upcoming: true, Current: "Nachtjournal"},
		{SourceID: 1, ID: "XKT.example", Names: []string{"XKT"}, Upcoming: false},
		{SourceID: 1, ID: "Tal1.example", Names: []string{"Tal.1"}, Upcoming: true, Current: "Frühstück"},
		{SourceID: 1, ID: "Tal1Plus1.example", Names: []string{"Tal.1 +1"}, Upcoming: true},
		{SourceID: 1, ID: "atelier.fr.example", Names: []string{"Atelier"}, Upcoming: true},
		{SourceID: 1, ID: "atelier.de.example", Names: []string{"ATELIER"}, Upcoming: true},
		{SourceID: 1, ID: "3tal", Names: []string{"3tal"}, Upcoming: true},
		{SourceID: 2, ID: "3tal", Names: []string{"3tal"}, Upcoming: true},
		{SourceID: 1, ID: "kito.example", Names: []string{"KiTo"}, Upcoming: true, Current: "Abendlied"},
		{SourceID: 1, ID: "alpen1.example", Names: []string{"Alpen 1"}, Upcoming: true, Current: "Meteo"},
	}
	ours := []epg.Ours{
		{ChannelID: 1, TvgID: " dasneue.EXAMPLE ", Name: "QRT"}, // by id, ignoring case and spaces
		{ChannelID: 2, TvgID: "XKT.example", Name: "XKT HD"},    // id without programmes in 24 h, then by name
		{ChannelID: 3, TvgID: "", Name: "Tal.1 +1"},             // a shift: never by name
		{ChannelID: 4, TvgID: "", Name: "Atelier HD"},           // the name twice in the programme data
		{ChannelID: 5, TvgID: "3tal", Name: "Drei"},             // the id in two sources
		{ChannelID: 6, TvgID: "", Name: "KiTo HD"},              // an HD/SD pair among the channels
		{ChannelID: 7, TvgID: "", Name: "KiTo SD"},              //
		{ChannelID: 8, TvgID: "", Name: "Alpen 1 UHD"},          // by name without the quality word
		{ChannelID: 9, TvgID: "unknown", Name: "Unbekannt"},     // nothing similar
		{ChannelID: 10, TvgID: "", Name: "Tal.1"},               // by name: «Tal.1 +1» is another name
	}
	rs := epg.Match(ours, theirs)
	want := []struct {
		id     int64
		mode   string
		source int64
		epg    string
		first  string // the first candidate of a suggestion
	}{
		{1, model.LiveEpgByID, 1, "DasNeue.example", ""},
		{2, model.LiveEpgByName, 1, "XKT.example", ""},
		{3, model.LiveEpgNone, 0, "", "Tal1Plus1.example"},
		{4, model.LiveEpgNone, 0, "", "atelier.de.example"},
		{5, model.LiveEpgNone, 0, "", "3tal"},
		{6, model.LiveEpgNone, 0, "", "kito.example"},
		{7, model.LiveEpgNone, 0, "", "kito.example"},
		{8, model.LiveEpgByName, 1, "alpen1.example", ""},
		{9, model.LiveEpgNone, 0, "", ""},
		{10, model.LiveEpgByName, 1, "Tal1.example", ""},
	}
	for _, w := range want {
		r := result(rs, w.id)
		if r.Mode != w.mode || r.SourceID != w.source || r.EpgID != w.epg {
			t.Errorf("channel %d: %s %d %q, want %s %d %q", w.id, r.Mode, r.SourceID, r.EpgID, w.mode, w.source, w.epg)
		}
		switch {
		case w.first == "" && len(r.Candidates) != 0:
			t.Errorf("channel %d: candidates %+v", w.id, r.Candidates)
		case w.first != "" && (len(r.Candidates) == 0 || r.Candidates[0].EpgID != w.first):
			t.Errorf("channel %d: candidates %+v, want %s first", w.id, r.Candidates, w.first)
		}
	}
	if c := result(rs, 6).Candidates[0]; c.Current != "Abendlied" || c.Name != "KiTo" || c.Score != 1 {
		t.Errorf("evidence %+v", c)
	}
	if c := result(rs, 5).Candidates; len(c) != 2 || c[0].SourceID != 1 || c[1].SourceID != 2 {
		t.Errorf("3tal candidates %+v", c)
	}
	if c := result(rs, 3).Candidates; len(c) < 2 || c[1].EpgID != "Tal1.example" || c[0].Score <= c[1].Score {
		t.Errorf("shift candidates %+v", c)
	}
}

// TestMatchManual (K31-F-42): manual and confirmed mappings survive every run; one whose programme
// channel is gone is stale and stays, and is manual again when it comes back; the administrator's
// «Keine» stays; automatic mappings are made anew.
func TestMatchManual(t *testing.T) {
	theirs := []epg.Theirs{
		{SourceID: 1, ID: "eins", Names: []string{"Eins"}, Upcoming: true},
		{SourceID: 1, ID: "zwei", Names: []string{"Zwei"}, Upcoming: true},
	}
	ours := []epg.Ours{
		{ChannelID: 1, TvgID: "eins", Name: "Eins", Mode: model.LiveEpgManual, SourceID: 1, EpgID: "zwei"},
		{ChannelID: 2, TvgID: "", Name: "Drei", Mode: model.LiveEpgManual, SourceID: 1, EpgID: "drei"},
		{ChannelID: 3, TvgID: "", Name: "Vier", Mode: model.LiveEpgStale, SourceID: 1, EpgID: "eins"},
		{ChannelID: 4, TvgID: "eins", Name: "Eins", Mode: model.LiveEpgManual},
		{ChannelID: 5, TvgID: "zwei", Name: "Zwei", Mode: model.LiveEpgByName, SourceID: 1, EpgID: "eins"},
		{ChannelID: 6, TvgID: "gone", Name: "Gone", Mode: model.LiveEpgByID, SourceID: 1, EpgID: "gone"},
	}
	rs := epg.Match(ours, theirs)
	want := []epg.Result{
		{ChannelID: 1, Mode: model.LiveEpgManual, SourceID: 1, EpgID: "zwei"},
		{ChannelID: 2, Mode: model.LiveEpgStale, SourceID: 1, EpgID: "drei"},
		{ChannelID: 3, Mode: model.LiveEpgManual, SourceID: 1, EpgID: "eins"},
		{ChannelID: 4, Mode: model.LiveEpgManual},
		{ChannelID: 5, Mode: model.LiveEpgByID, SourceID: 1, EpgID: "zwei"},
		{ChannelID: 6, Mode: model.LiveEpgNone},
	}
	for _, w := range want {
		r := result(rs, w.ChannelID)
		if r.Mode != w.Mode || r.SourceID != w.SourceID || r.EpgID != w.EpgID || len(r.Candidates) != 0 {
			t.Errorf("channel %d: %+v, want %+v", w.ChannelID, r, w)
		}
	}
	// A second run over the result changes nothing.
	again := make([]epg.Ours, len(rs))
	for i, r := range rs {
		again[i] = epg.Ours{ChannelID: r.ChannelID, TvgID: ours[i].TvgID, Name: ours[i].Name, Mode: r.Mode, SourceID: r.SourceID, EpgID: r.EpgID}
	}
	for i, r := range epg.Match(again, theirs) {
		if r.Mode != rs[i].Mode || r.SourceID != rs[i].SourceID || r.EpgID != rs[i].EpgID {
			t.Errorf("second run changed channel %d: %+v, was %+v", r.ChannelID, r, rs[i])
		}
	}
}

// TestMatchCommonWords: a word in very many programme channels brings no flood of comparisons, and
// a candidate list never has more than MaxCandidates entries.
func TestMatchCommonWords(t *testing.T) {
	var theirs []epg.Theirs
	for i := range 2000 {
		theirs = append(theirs, epg.Theirs{SourceID: 1, ID: fmt.Sprintf("c%d", i), Names: []string{fmt.Sprintf("TV %d", i)}})
	}
	theirs = append(theirs, epg.Theirs{SourceID: 1, ID: "nord", Names: []string{"TV Nord"}})
	rs := epg.Match([]epg.Ours{{ChannelID: 1, Name: "TV Nord HD"}, {ChannelID: 2, Name: "TV 12"}}, theirs)
	if r := result(rs, 1); r.Mode != model.LiveEpgByName || r.EpgID != "nord" {
		t.Errorf("TV Nord: %+v", r)
	}
	if r := result(rs, 2); r.Mode != model.LiveEpgByName || r.EpgID != "c12" {
		t.Errorf("TV 12: %+v", r)
	}
	rs = epg.Match([]epg.Ours{{ChannelID: 3, Name: "TV 1x"}}, theirs)
	if c := result(rs, 3).Candidates; len(c) == 0 || len(c) > epg.MaxCandidates {
		t.Errorf("%d candidates", len(c))
	}
}

// TestSearch (13.3 point 3): the administrator finds any programme channel by a part of its id or
// of a display name, without case, punctuation and white space, the most similar first, at most
// the limit.
func TestSearch(t *testing.T) {
	theirs := []epg.Theirs{
		{SourceID: 1, ID: "alpen1.example", Names: []string{"Alpen 1"}},
		{SourceID: 1, ID: "alpen2.example", Names: []string{"Alpen zwei", "Alpen 2"}},
		{SourceID: 2, ID: "alpen1.example", Names: []string{"Alpen 1 HD"}},
		{SourceID: 1, ID: "DasNeue.example", Names: []string{"Das Neue"}},
		{SourceID: 1, ID: "ch.info", Names: []string{"Alpen info"}},
	}
	ids := func(cs []epg.Candidate) []string {
		out := make([]string, 0, len(cs))
		for _, c := range cs {
			out = append(out, fmt.Sprintf("%d/%s %s", c.SourceID, c.EpgID, c.Name))
		}
		return out
	}
	for _, tc := range []struct {
		q     string
		limit int
		want  string
	}{
		// By name, the most similar first; the name shown is the one most similar to q.
		{"alpen 1", 10, "[1/alpen1.example Alpen 1 2/alpen1.example Alpen 1 HD]"},
		{"Alpen-2", 10, "[1/alpen2.example Alpen 2]"},
		{"alpen", 2, "[1/alpen1.example Alpen 1 1/alpen2.example Alpen 2]"},
		// By id.
		{"dasneue", 10, "[1/DasNeue.example Das Neue]"},
		{"CH.INFO", 10, "[1/ch.info Alpen info]"},
		{"zzz", 10, "[]"},
	} {
		if got := fmt.Sprint(ids(epg.Search(tc.q, theirs, tc.limit))); got != tc.want {
			t.Errorf("Search(%q, %d) = %s, want %s", tc.q, tc.limit, got, tc.want)
		}
	}
}
