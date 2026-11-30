package epg

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The guide of the viewers (concept 28 stage 2, P7): AK-L-110 server part (now and next, exact
// times for the progress, empty fields instead of placeholders, genres), AK-L-111 (guide and day
// programme), AK-L-179 and part of AK-L-019 (no age filter), part of AK-L-113 («Keine
// Programmdaten», playback reads no programme data), no leak of hidden channels or groups.

var guideNow = time.Date(2026, 11, 30, 20, 10, 0, 0, time.UTC)

func TestGuideNowNextOnTheChannelList(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	h.add(h.epgA, guideProg{Start: guideNow.Add(-40 * time.Minute), Stop: guideNow.Add(20 * time.Minute), Title: "Tagesschau"})
	h.add(h.epgA, guideProg{Start: guideNow.Add(20 * time.Minute), Stop: guideNow.Add(80 * time.Minute), Title: "Krimi", Subtitle: "Folge eins", New: true})
	// Two overlapping programmes on B: «läuft jetzt» is the one begun last (09 4).
	h.add(h.epgB, guideProg{Start: guideNow.Add(-2 * time.Hour), Stop: guideNow.Add(time.Hour), Title: "Lang", Flags: 1 << 5})
	h.add(h.epgB, guideProg{Start: guideNow.Add(-10 * time.Minute), Stop: guideNow.Add(10 * time.Minute), Title: "Kurz", Flags: 1 << 5})
	// C: the last programme with an unknown end runs on.
	h.add(h.epgC, guideProg{Start: guideNow.Add(-3 * time.Hour), Title: "Offen", Flags: 1 << 1})

	page, err := h.viewer.ListChannels(h.ctx, h.adult, model.LiveChannelQuery{Now: true})
	if err != nil {
		t.Fatal(err)
	}
	byID := map[int64]model.LiveChannel{}
	for _, c := range page.Items {
		byID[c.ID] = c
	}
	if _, ok := byID[h.hidden]; ok {
		t.Fatal("the disabled channel is in the list")
	}
	a := byID[h.a]
	if !a.HasEPG || a.Now == nil || a.Next == nil {
		t.Fatalf("channel A = %+v, want now and next", a)
	}
	if a.Now.Title != "Tagesschau" || !a.Now.Start.Equal(guideNow.Add(-40*time.Minute)) || !a.Now.Stop.Equal(guideNow.Add(20*time.Minute)) {
		t.Errorf("now = %+v", a.Now)
	}
	// The progress the client draws from start and stop: 40 of 60 minutes, exact to the millisecond.
	if p := float64(guideNow.Sub(a.Now.Start)) / float64(a.Now.Stop.Sub(a.Now.Start)); p < 0.666 || p > 0.667 {
		t.Errorf("progress = %f, want 2/3", p)
	}
	if a.Now.Subtitle != "" || len(a.Now.Flags) != 0 {
		t.Errorf("now has filled-in fields: %+v", a.Now)
	}
	if a.Next.Title != "Krimi" || a.Next.Subtitle != "Folge eins" || !slices.Equal(a.Next.Flags, []string{"new"}) {
		t.Errorf("next = %+v", a.Next)
	}
	if b := byID[h.b]; b.Now == nil || b.Now.Title != "Kurz" || !slices.Contains(b.Now.Flags, "overlap") {
		t.Errorf("channel B now = %+v, want the one begun last", b.Now)
	}
	if c := byID[h.c]; c.Now == nil || c.Now.Title != "Offen" || !c.Now.Stop.IsZero() || !slices.Equal(c.Now.Flags, []string{"end_unknown"}) || c.Next != nil {
		t.Errorf("channel C = now %+v next %+v", c.Now, c.Next)
	}
	if d := byID[h.d]; d.HasEPG || d.Now != nil || d.Next != nil {
		t.Errorf("channel D without programme data = %+v", d)
	}
	// Without now the list carries no programme, but hasEpg.
	page, err = h.viewer.ListChannels(h.ctx, h.adult, model.LiveChannelQuery{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range page.Items {
		if c.Now != nil || c.Next != nil || c.HasEPG != (c.ID != h.d) {
			t.Errorf("channel %d without now = %+v", c.ID, c)
		}
	}
	one, err := h.viewer.Channel(h.ctx, h.adult, h.d)
	if err != nil || one.HasEPG {
		t.Errorf("Channel(D) = %+v, %v", one, err)
	}
}

func TestGuidePageWindowAndLeaks(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	from := guideNow.Truncate(time.Hour)
	h.series(h.epgA, from.Add(-2*time.Hour), from.Add(5*time.Hour), "A")
	h.series(h.epgB, from.Add(-2*time.Hour), from.Add(5*time.Hour), "B")
	// A programme beginning before from and ending inside the window is in it.
	h.add(h.epgC, guideProg{Start: from.Add(-45 * time.Minute), Stop: from.Add(15 * time.Minute), Title: "Ueber den Rand"})
	h.add(h.epgC, guideProg{Start: from.Add(-2 * time.Hour), Stop: from.Add(-time.Hour), Title: "Vorbei"})

	g, err := h.g.Guide(h.ctx, h.adult, model.LiveGuideQuery{From: from, To: from.Add(3 * time.Hour), Offset: 0, Limit: 3})
	if err != nil {
		t.Fatal(err)
	}
	if g.Total != 4 || len(g.Rows) != 3 || g.Rows[0].Channel.ID != h.a || g.Rows[2].Channel.ID != h.c {
		t.Fatalf("guide = total %d, rows %d", g.Total, len(g.Rows))
	}
	if n := len(g.Rows[0].Programmes); n != 6 || g.Rows[0].Programmes[0].Title != "A 20:00" {
		t.Errorf("row A = %v", titlesOf(g.Rows[0].Programmes))
	}
	if got := titlesOf(g.Rows[2].Programmes); !slices.Equal(got, []string{"Ueber den Rand"}) {
		t.Errorf("row C = %v", got)
	}
	if !g.Rows[0].EPGAsOf.Equal(guideNow.Add(-time.Hour)) || g.Rows[0].EPGStale {
		t.Errorf("as of = %v stale %v", g.Rows[0].EPGAsOf, g.Rows[0].EPGStale)
	}
	// The second page: channel D without programme data stays, with an empty list.
	g, err = h.g.Guide(h.ctx, h.adult, model.LiveGuideQuery{From: from, To: from.Add(3 * time.Hour), Offset: 3, Limit: 3})
	if err != nil || len(g.Rows) != 1 || g.Rows[0].Channel.ID != h.d || g.Rows[0].Programmes == nil || len(g.Rows[0].Programmes) != 0 {
		t.Fatalf("page 2 = %+v, %v", g.Rows, err)
	}
	// Groups: the visible group has B; the hidden group (with A) matches nothing, like an unknown one.
	for _, tc := range []struct {
		groups []int64
		want   []int64
	}{{[]int64{h.visibleGroup}, []int64{h.b}}, {[]int64{h.hidden2}, nil}, {[]int64{9999}, nil}} {
		g, err := h.g.Guide(h.ctx, h.adult, model.LiveGuideQuery{From: from, To: from.Add(time.Hour), Groups: tc.groups, Limit: 50})
		if err != nil {
			t.Fatal(err)
		}
		var got []int64
		for _, r := range g.Rows {
			got = append(got, r.Channel.ID)
		}
		if !slices.Equal(got, tc.want) || g.Total != len(tc.want) {
			t.Errorf("groups %v = %v, want %v", tc.groups, got, tc.want)
		}
	}
	// Favourites only.
	if err := h.viewer.AddFavorite(h.ctx, h.adult, h.c); err != nil {
		t.Fatal(err)
	}
	g, err = h.g.Guide(h.ctx, h.adult, model.LiveGuideQuery{From: from, To: from.Add(time.Hour), Favorites: true, Limit: 50})
	if err != nil || len(g.Rows) != 1 || g.Rows[0].Channel.ID != h.c {
		t.Errorf("favourites = %+v, %v", g.Rows, err)
	}
	// Windows: longer than 6 hours, before the look-back, after the preview.
	for name, q := range map[string]model.LiveGuideQuery{
		"long":     {From: from, To: from.Add(7 * time.Hour), Limit: 50},
		"empty":    {From: from, To: from, Limit: 50},
		"lookback": {From: guideNow.Add(-25 * time.Hour), To: guideNow.Add(-24 * time.Hour), Limit: 50},
		"preview":  {From: guideNow.Add(8 * 24 * time.Hour), To: guideNow.Add(8*24*time.Hour + time.Hour), Limit: 50},
	} {
		var verr *model.ValidationError
		if _, err := h.g.Guide(h.ctx, h.adult, q); !errors.As(err, &verr) {
			t.Errorf("%s: err = %v, want a validation error", name, err)
		}
	}
	// Without the right 404, before any check of the values.
	if _, err := h.g.Guide(h.ctx, h.noRight, model.LiveGuideQuery{From: from, To: from.Add(9 * time.Hour)}); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("no right: err = %v", err)
	}
	// The disabled channel shares the EPG channel of A: it never shows.
	g, _ = h.g.Guide(h.ctx, h.owner, model.LiveGuideQuery{From: from, To: from.Add(time.Hour), Limit: 100})
	for _, r := range g.Rows {
		if r.Channel.ID == h.hidden {
			t.Error("the disabled channel is in the guide of the owner")
		}
	}
}

func TestGuideStaleAndNoAgeFilter(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	from := guideNow.Truncate(time.Hour)
	// A programme with an adult theme: programmes carry no age rating, the child profile with the
	// right «Live-TV» sees it like the adult (LTV-015, AK-L-179, AK-L-019).
	h.add(h.epgA, guideProg{Start: from, Stop: from.Add(time.Hour), Title: "Spaetfilm ab 18", Categories: []string{"Erotik"}})
	adult, err := h.g.Guide(h.ctx, h.adult, model.LiveGuideQuery{From: from, To: from.Add(time.Hour), Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	child, err := h.g.Guide(h.ctx, h.child, model.LiveGuideQuery{From: from, To: from.Add(time.Hour), Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(titlesOf(adult.Rows[0].Programmes), titlesOf(child.Rows[0].Programmes)) || len(child.Rows[0].Programmes) != 1 {
		t.Errorf("child = %v, adult = %v", titlesOf(child.Rows[0].Programmes), titlesOf(adult.Rows[0].Programmes))
	}
	// «Programmdaten vom …» from twice the interval of the source (24 h): stale after 48 h.
	guideExec(t, h.db.Write, `UPDATE live_epg_sources SET last_success_at = ?`, guideNow.Add(-49*time.Hour).UnixMilli())
	g, err := h.g.Guide(h.ctx, h.adult, model.LiveGuideQuery{From: from, To: from.Add(time.Hour), Limit: 1})
	if err != nil || !g.Rows[0].EPGStale || len(g.Rows[0].Programmes) != 1 {
		t.Errorf("stale = %+v, %v", g.Rows, err)
	}
	// A source switched off, an orphaned mapping or «bewusst ohne»: no programme data.
	guideExec(t, h.db.Write, `UPDATE live_channel_epg SET orphaned_since = 1 WHERE channel_id = ?`, h.a)
	g, err = h.g.Guide(h.ctx, h.adult, model.LiveGuideQuery{From: from, To: from.Add(time.Hour), Limit: 1})
	if err != nil || len(g.Rows[0].Programmes) != 0 || !g.Rows[0].EPGAsOf.IsZero() {
		t.Errorf("orphaned = %+v, %v", g.Rows, err)
	}
}

// AK-L-113 part: playback and the channel list read no programme data; epg.db unreadable or being
// rebuilt leaves the channels, and only the programme operations answer it.
func TestGuideUnreadableKeepsTheChannels(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	h.add(h.epgA, guideProg{Start: guideNow.Add(-time.Minute), Stop: guideNow.Add(time.Hour), Title: "Jetzt"})
	for _, fault := range []error{model.ErrLiveEPGRebuilding, errors.New("epg.db: file is not a database")} {
		h.epgErr = fault
		page, err := h.viewer.ListChannels(h.ctx, h.adult, model.LiveChannelQuery{Now: true})
		if err != nil || page.Total != 4 {
			t.Fatalf("%v: list = %d, %v", fault, page.Total, err)
		}
		for _, c := range page.Items {
			if c.Now != nil {
				t.Errorf("%v: channel %d has now", fault, c.ID)
			}
		}
		home, err := h.viewer.Home(h.ctx, h.adult)
		if err != nil || home.EPGAvailable || home.Now != nil {
			t.Errorf("%v: home = %+v, %v", fault, home, err)
		}
		if _, err := h.viewer.Channel(h.ctx, h.adult, h.a); err != nil {
			t.Errorf("%v: channel = %v", fault, err)
		}
		_, err = h.g.Guide(h.ctx, h.adult, model.LiveGuideQuery{From: guideNow, To: guideNow.Add(time.Hour), Limit: 10})
		if errors.Is(fault, model.ErrLiveEPGRebuilding) != errors.Is(err, model.ErrLiveEPGRebuilding) || err == nil {
			t.Errorf("%v: guide err = %v", fault, err)
		}
	}
}

// Day programme in a time zone with a clock change (AK-L-111, R-4): 23 hours on the last Sunday of
// March, 25 on the last Sunday of October in Europe/Zurich; the gaps are entries of their own.
func TestGuideDayProgrammeAcrossClockChanges(t *testing.T) {
	t.Parallel()
	zurich, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		day    string
		hours  int
		now    time.Time
		first  string // UTC start of the first programme of the day
		lastTo string
	}{
		{"2026-03-29", 23, time.Date(2026, 3, 29, 12, 0, 0, 0, time.UTC), "2026-03-28T23:00:00Z", "2026-03-29T22:00:00Z"},
		{"2026-10-25", 25, time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC), "2026-10-24T22:00:00Z", "2026-10-25T23:00:00Z"},
		{"2026-11-30", 24, guideNow, "2026-11-29T23:00:00Z", "2026-11-30T23:00:00Z"},
	} {
		t.Run(tc.day, func(t *testing.T) {
			t.Parallel()
			h := newGuideHarness(t, tc.now)
			d, _ := time.ParseInLocation(time.DateOnly, tc.day, zurich)
			end := time.Date(d.Year(), d.Month(), d.Day()+1, 0, 0, 0, 0, zurich)
			if got := int(end.Sub(d).Hours()); got != tc.hours {
				t.Fatalf("day has %d hours", got)
			}
			// One programme an hour over the whole day and the hour around it, but a gap of one hour at noon UTC.
			for t0 := d.Add(-time.Hour); t0.Before(end.Add(time.Hour)); t0 = t0.Add(time.Hour) {
				if t0.UTC().Hour() == 10 {
					continue
				}
				h.add(h.epgA, guideProg{Start: t0, Stop: t0.Add(time.Hour), Title: "Stunde " + t0.UTC().Format(time.RFC3339)})
			}
			out, err := h.g.ChannelProgrammes(h.ctx, h.adult, h.a, tc.day, "Europe/Zurich")
			if err != nil {
				t.Fatal(err)
			}
			if !out.HasEPG || out.TZ != "Europe/Zurich" || out.Day != tc.day {
				t.Fatalf("day = %+v", out)
			}
			var progs, gaps int
			for _, e := range out.Entries {
				if e.Programme != nil {
					progs++
					continue
				}
				gaps++
				if e.GapTo.Sub(e.GapFrom) != time.Hour || e.GapFrom.UTC().Hour() != 10 {
					t.Errorf("gap = %v to %v", e.GapFrom.UTC(), e.GapTo.UTC())
				}
			}
			if progs != tc.hours-1 || gaps != 1 {
				t.Errorf("programmes %d, gaps %d; want %d and 1", progs, gaps, tc.hours-1)
			}
			first := out.Entries[0].Programme
			last := out.Entries[len(out.Entries)-1].Programme
			if first.Start.UTC().Format(time.RFC3339) != tc.first || last.Stop.UTC().Format(time.RFC3339) != tc.lastTo {
				t.Errorf("first %v, last ends %v", first.Start.UTC(), last.Stop.UTC())
			}
			// The same day in UTC is another cut.
			utc, err := h.g.ChannelProgrammes(h.ctx, h.adult, h.a, tc.day, "UTC")
			if err != nil || utc.Entries[0].Programme.Start.UTC().Format("15:04") != "00:00" {
				t.Errorf("UTC day = %v, %v", utc.Entries[0], err)
			}
		})
	}
	h := newGuideHarness(t, guideNow)
	var verr *model.ValidationError
	for _, tc := range [][2]string{{"2026-11-30", "Mars/Olympus"}, {"2026-11-30", "Local"}, {"30.11.2026", "UTC"}, {"2026-11-20", "UTC"}, {"2026-12-20", "UTC"}} {
		if _, err := h.g.ChannelProgrammes(h.ctx, h.adult, h.a, tc[0], tc[1]); !errors.As(err, &verr) {
			t.Errorf("%v: err = %v", tc, err)
		}
	}
	// A channel without data: hasEpg false and no entries; invisible and without the right: 404.
	out, err := h.g.ChannelProgrammes(h.ctx, h.adult, h.d, "2026-11-30", "UTC")
	if err != nil || out.HasEPG || len(out.Entries) != 0 {
		t.Errorf("channel D = %+v, %v", out, err)
	}
	for _, s := range []struct {
		ch      int64
		session model.Session
	}{{h.hidden, h.owner}, {9999, h.adult}, {h.a, h.noRight}} {
		if _, err := h.g.ChannelProgrammes(h.ctx, s.session, s.ch, "2026-11-30", "UTC"); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("channel %d: err = %v", s.ch, err)
		}
	}
}

// «Läuft jetzt» around the clock changes: the times are UTC, so now and next do not jump.
func TestGuideNowAcrossClockChange(t *testing.T) {
	t.Parallel()
	// 25 October 2026, 00:30 UTC = 02:30 CEST; at 01:00 UTC the clocks go back to 02:00 CET.
	now := time.Date(2026, 10, 25, 0, 50, 0, 0, time.UTC)
	h := newGuideHarness(t, now)
	h.add(h.epgA, guideProg{Start: now.Add(-20 * time.Minute), Stop: now.Add(10 * time.Minute), Title: "Vor der Umstellung"})
	h.add(h.epgA, guideProg{Start: now.Add(10 * time.Minute), Stop: now.Add(70 * time.Minute), Title: "Doppelte Stunde", Flags: 1 << 3})
	page, err := h.viewer.ListChannels(h.ctx, h.adult, model.LiveChannelQuery{Now: true, IDs: []int64{h.a}})
	if err != nil || len(page.Items) != 1 {
		t.Fatal(err)
	}
	c := page.Items[0]
	if c.Now == nil || c.Now.Title != "Vor der Umstellung" || c.Next == nil || c.Next.Title != "Doppelte Stunde" ||
		!slices.Equal(c.Next.Flags, []string{"time_ambiguous"}) || c.Next.Stop.Sub(c.Next.Start) != time.Hour {
		t.Errorf("now %+v next %+v", c.Now, c.Next)
	}
	h.now = now.Add(15 * time.Minute)
	page, _ = h.viewer.ListChannels(h.ctx, h.adult, model.LiveChannelQuery{Now: true, IDs: []int64{h.a}})
	if c := page.Items[0]; c.Now == nil || c.Now.Title != "Doppelte Stunde" || c.Next != nil {
		t.Errorf("after the change: now %+v next %+v", c.Now, c.Next)
	}
}

// The shift of a mapping (tvg-shift, Z-11) moves every time of the channel, marks it shifted and
// is part of the ref.
func TestGuideShiftOfAMapping(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	guideExec(t, h.db.Write, `UPDATE live_channel_epg SET shift_minutes = 60, shift_origin = 'list' WHERE channel_id = ?`, h.b)
	start := guideNow.Add(-30 * time.Minute)
	h.add(h.epgB, guideProg{Start: start, Stop: start.Add(time.Hour), Title: "Nachrichten"})
	page, err := h.viewer.ListChannels(h.ctx, h.adult, model.LiveChannelQuery{Now: true, IDs: []int64{h.b}})
	if err != nil {
		t.Fatal(err)
	}
	c := page.Items[0]
	if c.Now != nil || c.Next == nil || !c.Next.Start.Equal(start.Add(time.Hour)) || !slices.Equal(c.Next.Flags, []string{"shifted"}) {
		t.Fatalf("shifted channel: now %+v next %+v", c.Now, c.Next)
	}
	p, err := h.g.Programme(h.ctx, h.adult, c.Next.Ref)
	if err != nil || !p.Start.Equal(start.Add(time.Hour)) || p.State != guideStateUpcoming {
		t.Errorf("programme = %+v, %v", p, err)
	}
	g, err := h.g.Guide(h.ctx, h.adult, model.LiveGuideQuery{From: guideNow.Add(time.Hour), To: guideNow.Add(2 * time.Hour), Groups: []int64{h.visibleGroup}, Limit: 5})
	if err != nil || len(g.Rows[0].Programmes) != 1 {
		t.Errorf("guide of the shifted channel = %+v, %v", g.Rows, err)
	}
}

func TestGuideProgrammeRef(t *testing.T) {
	t.Parallel()
	ref := guideRef(12, 1795118400000, "tagesschau")
	ch, start, hash, ok := ParseProgrammeRef(ref)
	if !ok || ch != 12 || start != 1795118400000 || hash != guideTitleHash("tagesschau") || len(hash) != 8 {
		t.Fatalf("parse %q = %d %d %q %v", ref, ch, start, hash, ok)
	}
	for _, bad := range []string{"", "12-1-abc", "12-1-ABCDEF12", "0-1-abcdef12", "-1-1-abcdef12", "1--1-abcdef12", "1-1-abcdef12-1",
		"+1-1-abcdef12", "1-1-abcdefgh", "1 -1-abcdef12", "99999999999999999999-1-abcdef12"} {
		if _, _, _, ok := ParseProgrammeRef(bad); ok {
			t.Errorf("%q parsed", bad)
		}
	}
}
