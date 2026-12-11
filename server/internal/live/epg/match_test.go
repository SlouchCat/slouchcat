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
		{SourceID: 1, ID: "DasErste.de", Names: []string{"Das Erste"}, Upcoming: true, Current: "Tagesschau"},
		{SourceID: 1, ID: "ZDF.de", Names: []string{"ZDF"}, Upcoming: false},
		{SourceID: 1, ID: "Sat1.de", Names: []string{"Sat.1"}, Upcoming: true, Current: "Frühstück"},
		{SourceID: 1, ID: "Sat1Plus1.de", Names: []string{"Sat.1 +1"}, Upcoming: true},
		{SourceID: 1, ID: "arte.fr", Names: []string{"Arte"}, Upcoming: true},
		{SourceID: 1, ID: "arte.de", Names: []string{"ARTE"}, Upcoming: true},
		{SourceID: 1, ID: "3sat", Names: []string{"3sat"}, Upcoming: true},
		{SourceID: 2, ID: "3sat", Names: []string{"3sat"}, Upcoming: true},
		{SourceID: 1, ID: "kika.de", Names: []string{"KiKA"}, Upcoming: true, Current: "Sandmann"},
		{SourceID: 1, ID: "srf1.ch", Names: []string{"SRF 1"}, Upcoming: true, Current: "Meteo"},
	}
	ours := []epg.Ours{
		{ChannelID: 1, TvgID: " daserste.DE ", Name: "ARD"}, // by id, ignoring case and spaces
		{ChannelID: 2, TvgID: "ZDF.de", Name: "ZDF HD"},     // id without programmes in 24 h, then by name
		{ChannelID: 3, TvgID: "", Name: "Sat.1 +1"},         // a shift: never by name
		{ChannelID: 4, TvgID: "", Name: "Arte HD"},          // the name twice in the programme data
		{ChannelID: 5, TvgID: "3sat", Name: "Drei"},         // the id in two sources
		{ChannelID: 6, TvgID: "", Name: "KiKA HD"},          // an HD/SD pair among the channels
		{ChannelID: 7, TvgID: "", Name: "KiKA SD"},          //
		{ChannelID: 8, TvgID: "", Name: "SRF 1 UHD"},        // by name without the quality word
		{ChannelID: 9, TvgID: "unknown", Name: "Unbekannt"}, // nothing similar
		{ChannelID: 10, TvgID: "", Name: "Sat.1"},           // by name: «Sat.1 +1» is another name
	}
	rs := epg.Match(ours, theirs)
	want := []struct {
		id     int64
		mode   string
		source int64
		epg    string
		first  string // the first candidate of a suggestion
	}{
		{1, model.LiveEpgByID, 1, "DasErste.de", ""},
		{2, model.LiveEpgByName, 1, "ZDF.de", ""},
		{3, model.LiveEpgNone, 0, "", "Sat1Plus1.de"},
		{4, model.LiveEpgNone, 0, "", "arte.de"},
		{5, model.LiveEpgNone, 0, "", "3sat"},
		{6, model.LiveEpgNone, 0, "", "kika.de"},
		{7, model.LiveEpgNone, 0, "", "kika.de"},
		{8, model.LiveEpgByName, 1, "srf1.ch", ""},
		{9, model.LiveEpgNone, 0, "", ""},
		{10, model.LiveEpgByName, 1, "Sat1.de", ""},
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
	if c := result(rs, 6).Candidates[0]; c.Current != "Sandmann" || c.Name != "KiKA" || c.Score != 1 {
		t.Errorf("evidence %+v", c)
	}
	if c := result(rs, 5).Candidates; len(c) != 2 || c[0].SourceID != 1 || c[1].SourceID != 2 {
		t.Errorf("3sat candidates %+v", c)
	}
	if c := result(rs, 3).Candidates; len(c) < 2 || c[1].EpgID != "Sat1.de" || c[0].Score <= c[1].Score {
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
		{SourceID: 1, ID: "srf1.ch", Names: []string{"SRF 1"}},
		{SourceID: 1, ID: "srf2.ch", Names: []string{"SRF zwei", "SRF 2"}},
		{SourceID: 2, ID: "srf1.ch", Names: []string{"SRF 1 HD"}},
		{SourceID: 1, ID: "DasErste.de", Names: []string{"Das Erste"}},
		{SourceID: 1, ID: "ch.info", Names: []string{"SRF info"}},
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
		{"srf 1", 10, "[1/srf1.ch SRF 1 2/srf1.ch SRF 1 HD]"},
		{"SRF-2", 10, "[1/srf2.ch SRF 2]"},
		{"srf", 2, "[1/srf1.ch SRF 1 1/srf2.ch SRF 2]"},
		// By id.
		{"daserste", 10, "[1/DasErste.de Das Erste]"},
		{"CH.INFO", 10, "[1/ch.info SRF info]"},
		{"zzz", 10, "[]"},
	} {
		if got := fmt.Sprint(ids(epg.Search(tc.q, theirs, tc.limit))); got != tc.want {
			t.Errorf("Search(%q, %d) = %s, want %s", tc.q, tc.limit, got, tc.want)
		}
	}
}
