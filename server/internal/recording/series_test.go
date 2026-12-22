package recording

import "testing"

// The series id of the programme data counts by its digits for EP and SH followed only by digits
// (finding of the review of package 3a); every other id is compared as it is.
func TestNormSeriesID(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ in, want string }{
		{"EP01234567", "01234567"},
		{"SH01234567", "01234567"},
		{"EP0123456A", "EP0123456A"},
		{"SP07654321", "SP07654321"},
		{"EP", "EP"},
		{"ep01234567", "ep01234567"},
		{"EP01234567.0012", "EP01234567.0012"},
		{"crid://example/serie", "crid://example/serie"},
		{"", ""},
	} {
		if got := normSeriesID(tc.in); got != tc.want {
			t.Errorf("normSeriesID(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if seriesKey("EP01234567", "A") != seriesKey("SH01234567", "B") {
		t.Error("EP and SH of the same digits have different group keys")
	}
	if seriesKey("", "Die  Reporter") != seriesKey("", "die reporter") || seriesKey("", "Die Reporter") == seriesKey("", "Die Reporterin") {
		t.Error("the group key of a title does not follow the folded title")
	}
	if seriesKey("EP01234567", "Die Reporter") == seriesKey("", "Die Reporter") {
		t.Error("a series id and a title give the same group key")
	}
	if k := seriesKey("", "Die Reporter"); len(k) != 32 {
		t.Errorf("group key %q is not 32 characters long", k)
	}
}

// Membership in a series (K32-T-34): two series ids decide; else the titles.
func TestInSeries(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                         string
		ruleID, ruleTitle, id, title string
		want                         bool
	}{
		{"same id, other title", "EP01234567", "Die Reporter", "SH01234567", "Reporter (Wh.)", true},
		{"other id, same title", "EP01234567", "Die Reporter", "EP07654321", "Die Reporter", false},
		{"rule without id", "", "Die Reporter", "EP01234567", "die  REPORTER", true},
		{"programme without id", "EP01234567", "Die Reporter", "", "Die Reporter", true},
		{"no id, other title", "", "Die Reporter", "", "Die Reporterin", false},
		{"width forms of the title", "", "ＡＢＣ", "", "abc", true},
	} {
		if got := inSeries(tc.ruleID, tc.ruleTitle, tc.id, tc.title); got != tc.want {
			t.Errorf("%s: inSeries = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Episodes compare on their strongest common key (K32-T-34); without one they are not the same, and
// a subtitle equal to the title is no key.
func TestSameEpisode(t *testing.T) {
	t.Parallel()
	ep := episodeOf
	for _, tc := range []struct {
		name string
		a, b episode
		want bool
	}{
		{"same episode id", ep("EP1.1", 1, 1, "T", "a"), ep("EP1.1", 2, 2, "T", "b"), true},
		{"episode id decides over season", ep("EP1.1", 1, 1, "T", ""), ep("EP1.2", 1, 1, "T", ""), false},
		{"season and episode", ep("", 1, 2, "T", "a"), ep("", 1, 2, "T", "b"), true},
		{"other episode", ep("", 1, 2, "T", "a"), ep("", 1, 3, "T", "a"), false},
		{"subtitle when nothing stronger is common", ep("EP1.1", 0, 0, "T", "Spur im Schnee"), ep("", 1, 1, "T", "spur im  schnee"), true},
		{"other subtitle", ep("", 0, 0, "T", "Spur"), ep("", 0, 0, "T", "Hafen"), false},
		{"subtitle equal to the title is no key", ep("", 0, 0, "Tatort", "Tatort"), ep("", 0, 0, "Tatort", "Tatort"), false},
		{"no common key", ep("EP1.1", 0, 0, "T", ""), ep("", 1, 1, "T", ""), false},
		{"no key at all", ep("", 0, 0, "T", ""), ep("", 0, 0, "T", ""), false},
		{"season without episode is no key", ep("", 1, 0, "T", ""), ep("", 1, 0, "T", ""), false},
	} {
		if got := sameEpisode(tc.a, tc.b); got != tc.want {
			t.Errorf("%s: sameEpisode = %v, want %v", tc.name, got, tc.want)
		}
	}
	if ep("", 0, 0, "Tatort", "Tatort").hasKey() || !ep("", 0, 0, "Tatort", "Spur").hasKey() || !ep("x", 0, 0, "T", "").hasKey() {
		t.Error("hasKey does not follow the keys")
	}
}
