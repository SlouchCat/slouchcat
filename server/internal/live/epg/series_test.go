package epg

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/epg/xmltv"
)

// RecordingSeries, the guide as the series rules see it (stage 6, P4): the rule part of AK-L-115
// (09 7.3: the full normalised title only; 20 similar titles give no hit), the visible channels of
// the rule only (a disabled channel that shows the same EPG channel has none), the shift of the
// mapping, the window [from, to), the marks of the source and its rerun mark (09 4, 7.1).
func TestGuideSeriesAirings(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	const title = "Testserie Beta"
	norm := xmltv.NormTitle(title)
	at := func(hours int) time.Time { return guideNow.Add(time.Duration(hours) * time.Hour).Truncate(time.Minute) }
	similar := []string{"Testserie Beta (Wh.)", "Testserie Betas", "Testserie", "Beta", "Die Testserie Beta", "Testserie Beta 2",
		"Testserie Beta - Spezial", "Testserie Beta: Neue Folgen", "Testserie Alpha", "Testserie Beta Junior", "Neue Testserie Beta",
		"Testserien Beta", "TestserieBeta", "Testserie Bet", "Testserie Beta XL", "Testserie Beta (OV)", "Testserie Beta Classics",
		"Beta Testserie", "Testserie Gamma", "Testserie Beta extra"}
	for i, s := range similar {
		if xmltv.NormTitle(s) == norm {
			t.Fatalf("%q is no similar title, it normalises to %q", s, norm)
		}
		h.add(h.epgA, guideProg{Start: at(1).Add(time.Duration(i) * time.Minute), Stop: at(2), Title: s})
	}
	h.add(h.epgA, guideProg{Start: at(3), Stop: at(4), Title: title, Subtitle: "Folge Eins", EpisodeNS: "0.0.", Onscreen: "S1 E1"})
	h.add(h.epgB, guideProg{Start: at(3), Stop: at(4), Title: title})
	h.add(h.epgB, guideProg{Start: at(30), Stop: at(31), Title: title})
	h.add(h.epgB, guideProg{Start: at(60), Stop: at(61), Title: title}) // after the window
	h.add(h.epgC, guideProg{Start: at(5), Title: title})                // end unknown
	guideExec(t, h.epgDB.Write, `UPDATE epg_programmes SET is_rerun = 1, ext_prog_id = 'EP000002.0001' WHERE epg_channel_id = ? AND start_utc = ?`,
		h.epgB, at(30).UnixMilli())
	guideExec(t, h.db.Write, `UPDATE live_channel_epg SET shift_minutes = 60, shift_origin = 'list' WHERE channel_id = ?`, h.c)

	rs := RecordingSeries{Guide: h.g}
	got, err := rs.Airings(h.ctx, norm, []int64{h.a, h.b, h.c, h.d, h.hidden}, guideNow, at(48))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, a := range got {
		lines = append(lines, fmt.Sprintf("%d %s-%s %s|%s|%s|%s|%s src=%d %s rerun=%v", a.ChannelID, a.Start.Format("02T15:04"),
			a.Stop.Format("15:04"), a.Title, a.Subtitle, a.EpisodeNS, a.Onscreen, a.ExtID, a.EPGSourceID, a.XMLTVID, a.Rerun))
	}
	xmltvID := map[int64]string{h.a: "a.invalid", h.b: "b.invalid", h.c: "c.invalid"}
	f := func(ch int64, start, stop time.Time, marks string, rerun bool) string {
		return fmt.Sprintf("%d %s-%s %s|%s src=%d %s rerun=%v", ch, start.Format("02T15:04"), stop.Format("15:04"), title, marks, h.source,
			xmltvID[ch], rerun)
	}
	want := []string{
		f(h.a, at(3), at(4), "Folge Eins|0.0.|S1 E1|", false),
		f(h.b, at(3), at(4), "|||", false),
		f(h.c, at(6), time.Time{}, "|||", false), // 60 minutes of shift, end unknown
		f(h.b, at(30), at(31), "|||EP000002.0001", true),
	}
	if !slices.Equal(lines, want) {
		t.Fatalf("airings\n%s\nwant\n%s", lines, want)
	}

	none, err := rs.Airings(h.ctx, xmltv.NormTitle("Testseri"), []int64{h.a, h.b, h.c}, guideNow, at(48))
	if err != nil || len(none) != 0 {
		t.Fatalf("a part of the title: %d airings, %v", len(none), err)
	}

	reruns, err := rs.MarksReruns(h.ctx, []int64{h.a, h.b, h.c, h.hidden})
	if err != nil || len(reruns) != 1 || !reruns[h.b] {
		t.Fatalf("channels marking reruns %v, %v", reruns, err)
	}
}

// Review L-6: the query of the airings of a series runs on the normalised title (epg_titles_norm, then
// epg_programmes_title_start), not over every programme of the channels.
func TestGuideSeriesQueryPlan(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	b, err := os.ReadFile("../../../queries/epg/series.sql")
	if err != nil {
		t.Fatal(err)
	}
	q := string(b)
	q = q[strings.Index(q, "-- name: SeriesProgrammes"):strings.Index(q, "-- name: SeriesRerunChannels")]
	q = strings.NewReplacer("sqlc.slice('channel_ids')", "1, 2, 3", "@title_norm", "'testserie beta'", "@from_utc", "0",
		"@to_utc", "1").Replace(q)
	rows, err := h.epgDB.Read.QueryContext(h.ctx, "EXPLAIN QUERY PLAN "+q)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(plan, "\n"), "epg_programmes_title_start") {
		t.Fatalf("plan without epg_programmes_title_start:\n%s", strings.Join(plan, "\n"))
	}
}
