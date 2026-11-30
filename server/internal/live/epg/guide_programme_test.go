package epg

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Details, search and start page of the guide (AK-L-110 genres, AK-L-259 hostile search input,
// LS-05, LS-06, LS-01).

func TestGuideProgrammeDetails(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	running := guideProg{Start: guideNow.Add(-10 * time.Minute), Stop: guideNow.Add(50 * time.Minute), Title: "Die Serie",
		Subtitle: "Der Anfang", Desc: "Eine erfundene Folge.", Categories: []string{"Serie", " Krimi ", ""}, EpisodeNS: "1.4.", Onscreen: "S02 E05",
		Year: 2024}
	h.add(h.epgA, running)
	h.add(h.epgA, guideProg{Start: guideNow.Add(-2 * time.Hour), Stop: guideNow.Add(-time.Hour), Title: "Die Serie"})
	h.add(h.epgB, guideProg{Start: guideNow.Add(2 * time.Hour), Stop: guideNow.Add(3 * time.Hour), Title: "Die Serie"})
	h.add(h.epgC, guideProg{Start: guideNow.Add(26 * time.Hour), Stop: guideNow.Add(27 * time.Hour), Title: "Die Serie"})
	h.add(h.epgB, guideProg{Start: guideNow.Add(4 * time.Hour), Stop: guideNow.Add(5 * time.Hour), Title: "Die Serie (Wh.)"})
	// Same start on A, another title: an overlap with its own ref.
	h.add(h.epgA, guideProg{Start: running.Start, Stop: running.Start.Add(5 * time.Minute), Title: "Kurzmeldung", Flags: 1 << 5})

	ref := guideRef(h.a, running.Start.UnixMilli(), "die serie")
	p, err := h.g.Programme(h.ctx, h.adult, ref)
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "Die Serie" || p.Subtitle != "Der Anfang" || p.Description != "Eine erfundene Folge." || p.Year != 2024 ||
		!slices.Equal(p.Genres, []string{"Serie", "Krimi"}) || p.Channel.ID != h.a {
		t.Errorf("details = %+v", p)
	}
	if e := p.Episode; e == nil || e.Season != 2 || e.Number != 5 || !e.Reliable || e.Onscreen != "S02 E05" {
		t.Errorf("episode = %+v", p.Episode)
	}
	if p.State != guideStateLive || !p.CanWatch || p.CanRemind || p.ReminderID != "" || p.ImageKey != "" {
		t.Errorf("state %q watch %v remind %v mine %q image %q", p.State, p.CanWatch, p.CanRemind, p.ReminderID, p.ImageKey)
	}
	if !p.EPGAsOf.Equal(guideNow.Add(-time.Hour)) || p.EPGStale {
		t.Errorf("as of %v stale %v", p.EPGAsOf, p.EPGStale)
	}
	// Further airings: the same title on visible channels from now, not the programme itself, not
	// a title with an addition (09 O-10), not the past one.
	var more []string
	for _, c := range p.MoreAirings {
		more = append(more, c.Channel.Name+" "+c.Start.UTC().Format("15:04"))
		if c.Ref == ref {
			t.Error("more airings name the programme itself")
		}
	}
	if !slices.Equal(more, []string{"Sender B 22:10", "Sender C 22:10"}) {
		t.Errorf("more airings = %v", more)
	}
	// The other programme with the same start has its own ref.
	short, err := h.g.Programme(h.ctx, h.adult, guideRef(h.a, running.Start.UnixMilli(), "kurzmeldung"))
	if err != nil || short.Title != "Kurzmeldung" || !slices.Contains(short.Flags, "overlap") {
		t.Errorf("same start = %+v, %v", short, err)
	}
	// An upcoming programme: remind, no watch; the open reminder of the profile is mine.
	upRef := guideRef(h.b, guideNow.Add(2*time.Hour).UnixMilli(), "die serie")
	guideExec(t, h.db.Write, `INSERT INTO live_reminders (id, profile_id, account_id, remind_at, channel_id, epg_source_id, epg_xmltv_id,
		prog_start_utc, prog_stop_utc, prog_title, prog_title_norm, created_at, updated_at)
		VALUES ('01JBZZZZZZZZZZZZZZZZZZZZZZ', 2, 2, 1, ?, ?, 'b.invalid', ?, ?, 'Die Serie', 'die serie', 1, 1)`,
		h.b, h.source, guideNow.Add(2*time.Hour).UnixMilli(), guideNow.Add(3*time.Hour).UnixMilli())
	up, err := h.g.Programme(h.ctx, h.adult, upRef)
	if err != nil || up.State != guideStateUpcoming || up.CanWatch || !up.CanRemind || up.ReminderID != "01JBZZZZZZZZZZZZZZZZZZZZZZ" {
		t.Errorf("upcoming = %+v, %v", up, err)
	}
	if other, err := h.g.Programme(h.ctx, h.child, upRef); err != nil || other.ReminderID != "" {
		t.Errorf("another profile sees the reminder: %+v, %v", other, err)
	}
	past, err := h.g.Programme(h.ctx, h.adult, guideRef(h.a, guideNow.Add(-2*time.Hour).UnixMilli(), "die serie"))
	if err != nil || past.State != guideStatePast || past.CanWatch || past.CanRemind {
		t.Errorf("past = %+v, %v", past, err)
	}
	// One 404 for everything not found: wrong title hash, wrong start, malformed, the disabled
	// channel on the same EPG channel, a channel without data, an unknown one, without the right.
	for name, tc := range map[string]struct {
		ref     string
		session model.Session
	}{
		"hash":       {guideRef(h.a, running.Start.UnixMilli(), "andere sendung"), h.adult},
		"start":      {guideRef(h.a, running.Start.UnixMilli()+1, "die serie"), h.adult},
		"malformed":  {"a-b-c", h.adult},
		"hidden":     {guideRef(h.hidden, running.Start.UnixMilli(), "die serie"), h.owner},
		"no data":    {guideRef(h.d, running.Start.UnixMilli(), "die serie"), h.adult},
		"unknown":    {guideRef(9999, running.Start.UnixMilli(), "die serie"), h.adult},
		"no right":   {ref, h.noRight},
		"no profile": {ref, model.Session{Account: h.adult.Account}},
	} {
		if _, err := h.g.Programme(h.ctx, tc.session, tc.ref); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	// No age filter: the child profile with the right sees the details.
	if _, err := h.g.Programme(h.ctx, h.child, ref); err != nil {
		t.Errorf("child: %v", err)
	}
}

func TestGuideEpisode(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		ns, onscreen, prog string
		want               *model.LiveEpisode
	}{
		{"", "", "", nil},
		{"1.4.0/2", "", "", &model.LiveEpisode{Season: 2, Number: 5, Reliable: true}},
		{"0 . 11/24 . ", "", "", &model.LiveEpisode{Season: 1, Number: 12, Reliable: true}},
		{".4.", "Folge 5", "", &model.LiveEpisode{Onscreen: "Folge 5"}},
		{"x.y.", "", "", nil},
		{"", "", "EP012345670003", &model.LiveEpisode{Reliable: true}},
		{"", "", "MV0001", nil},
	} {
		got := guideEpisode(tc.ns, tc.onscreen, tc.prog)
		if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
			t.Errorf("episode(%q, %q, %q) = %+v, want %+v", tc.ns, tc.onscreen, tc.prog, got, tc.want)
		}
	}
}

func TestGuideSearch(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	h.add(h.epgA, guideProg{Start: guideNow.Add(time.Hour), Stop: guideNow.Add(2 * time.Hour), Title: "Tatort", Subtitle: "Der Fall Zürich",
		Categories: []string{"Krimi"}, Desc: "Ein Sonderling ermittelt"})
	h.add(h.epgB, guideProg{Start: guideNow.Add(-10 * time.Minute), Stop: guideNow.Add(30 * time.Minute), Title: "Tatort Classics", Categories: []string{"krimi", "Serie"}})
	h.add(h.epgC, guideProg{Start: guideNow.Add(26 * time.Hour), Stop: guideNow.Add(27 * time.Hour), Title: "Wetter", Subtitle: "Tatortreiniger spezial", Categories: []string{"Info"}})
	h.add(h.epgA, guideProg{Start: guideNow.Add(-3 * time.Hour), Stop: guideNow.Add(-2 * time.Hour), Title: "Tatort", Categories: []string{"Krimi"}}) // over
	h.add(h.epgA, guideProg{Start: guideNow.Add(8 * 24 * time.Hour), Stop: guideNow.Add(8*24*time.Hour + time.Hour), Title: "Tatort"})                // after the week
	search := func(q model.LiveProgrammeSearch) model.LiveProgrammeSearchPage {
		t.Helper()
		if q.Limit == 0 {
			q.Limit = 50
		}
		h.g.search = map[int64]*guideSearcher{} // no throttling between the cases
		page, err := h.g.SearchProgrammes(h.ctx, h.adult, q)
		if err != nil {
			t.Fatalf("%+v: %v", q, err)
		}
		return page
	}
	names := func(p model.LiveProgrammeSearchPage) []string {
		var out []string
		for _, c := range p.Items {
			out = append(out, c.Title)
		}
		return out
	}
	// Prefix over titles and episode titles, by start; not the description, not over, not after
	// the week; diacritics folded.
	p := search(model.LiveProgrammeSearch{Q: "tator"})
	if got := names(p); !slices.Equal(got, []string{"Tatort Classics", "Tatort", "Wetter"}) || p.Total != 3 || p.MissingEPGChannels != 1 {
		t.Errorf("tator = %v (total %d, missing %d)", got, p.Total, p.MissingEPGChannels)
	}
	if got := names(search(model.LiveProgrammeSearch{Q: "zurich"})); !slices.Equal(got, []string{"Tatort"}) {
		t.Errorf("zurich = %v", got)
	}
	if got := names(search(model.LiveProgrammeSearch{Q: "Sonderling"})); len(got) != 0 {
		t.Errorf("the description was searched: %v", got)
	}
	// Genres count every hit without regard to case; the genre filter narrows the hits.
	p = search(model.LiveProgrammeSearch{Q: "tatort", Genres: []string{"SERIE"}})
	if got := names(p); !slices.Equal(got, []string{"Tatort Classics"}) {
		t.Errorf("tatort + Serie = %v", got)
	}
	if len(p.Genres) < 2 || p.Genres[0] != (model.LiveGenreCount{Name: "krimi", Count: 2}) {
		t.Errorf("genres = %+v", p.Genres)
	}
	// Genre listing without a text; when, in the zone of the device.
	if got := names(search(model.LiveProgrammeSearch{Genres: []string{"Info"}})); !slices.Equal(got, []string{"Wetter"}) {
		t.Errorf("genre Info = %v", got)
	}
	if got := names(search(model.LiveProgrammeSearch{Q: "tatort", When: "now"})); !slices.Equal(got, []string{"Tatort Classics"}) {
		t.Errorf("now = %v", got)
	}
	// 20:10 UTC: in Europe/Zurich today ends at 23:00 UTC; in Pacific/Kiritimati (UTC+14) it is
	// 1 December already, and today there ends at 10:00 UTC, before «Wetter» at 22:10 UTC.
	if got := names(search(model.LiveProgrammeSearch{Q: "tatort", When: "today", TZ: "Europe/Zurich"})); len(got) != 2 {
		t.Errorf("today in Zurich = %v", got)
	}
	if got := names(search(model.LiveProgrammeSearch{Q: "wetter", When: "tomorrow", TZ: "Europe/Zurich"})); !slices.Equal(got, []string{"Wetter"}) {
		t.Errorf("tomorrow in Zurich = %v", got)
	}
	if got := names(search(model.LiveProgrammeSearch{Q: "wetter", When: "today", TZ: "Pacific/Kiritimati"})); len(got) != 0 {
		t.Errorf("today in Kiritimati = %v", got)
	}
	if got := names(search(model.LiveProgrammeSearch{Q: "wetter", When: "tomorrow", TZ: "Pacific/Kiritimati"})); !slices.Equal(got, []string{"Wetter"}) {
		t.Errorf("tomorrow in Kiritimati = %v", got)
	}
	// Hostile input is a plain string: never an error, never another syntax (AK-L-259, R-7).
	for _, q := range []string{`"`, `""`, `tatort"`, `"tatort" OR "wetter"`, `NEAR(tatort wetter)`, `tatort*`, `*`, `^tatort`, `text:tatort`,
		`tatort AND`, `OR`, `NOT tatort`, `(`, `)`, `-tatort`, `+`, `'; DROP TABLE epg_titles; --`, "\x00\x01", strings.Repeat("ä", 100),
		`{text}: tatort`, `tat ort`, "\u202etatort"} {
		page, err := h.g.SearchProgrammes(h.ctx, h.adult, model.LiveProgrammeSearch{Q: q, Limit: 10})
		h.g.search = map[int64]*guideSearcher{}
		var verr *model.ValidationError
		if utf8.RuneCountInString(q) < 2 && errors.As(err, &verr) {
			continue // one character is too short, as the contract says
		}
		if err != nil {
			t.Errorf("%q: %v", q, err)
			continue
		}
		for _, c := range page.Items {
			if !strings.Contains(strings.ToLower(c.Title+" "+c.Subtitle), "tatort") {
				t.Errorf("%q found %q", q, c.Title)
			}
		}
	}
	// The hidden channel shares the EPG channel of A; only A shows. The group filter.
	for _, c := range search(model.LiveProgrammeSearch{Q: "tatort"}).Items {
		if c.Channel.ID == h.hidden {
			t.Error("a hit on the disabled channel")
		}
	}
	if got := search(model.LiveProgrammeSearch{Q: "tatort", Groups: []int64{h.hidden2}}); len(got.Items) != 0 || got.MissingEPGChannels != 0 {
		t.Errorf("hidden group = %+v", got)
	}
	// Validation, the right first, then the throttle (5 a second, burst 10).
	var verr *model.ValidationError
	for _, q := range []model.LiveProgrammeSearch{{Limit: 10}, {Q: "t", Limit: 10}, {Q: "tatort", TZ: "Nowhere/City", Limit: 10}, {Q: "tatort", When: "year", Limit: 10}} {
		if _, err := h.g.SearchProgrammes(h.ctx, h.adult, q); !errors.As(err, &verr) {
			t.Errorf("%+v: err = %v", q, err)
		}
	}
	if _, err := h.g.SearchProgrammes(h.ctx, h.noRight, model.LiveProgrammeSearch{Limit: 10}); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("no right: %v", err)
	}
	var tooFast *model.LiveTooFastError
	h.g.search = map[int64]*guideSearcher{}
	for i := range 11 {
		_, err := h.g.SearchProgrammes(h.ctx, h.adult, model.LiveProgrammeSearch{Q: "tatort", Limit: 10})
		if i < 10 && err != nil || i == 10 && !errors.As(err, &tooFast) {
			t.Errorf("search %d: %v", i, err)
		}
	}
}

func TestGuideSearchAtMost100(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	for i := range 150 {
		s := guideNow.Add(time.Duration(i) * 30 * time.Minute)
		h.add(h.epgA, guideProg{Start: s, Stop: s.Add(30 * time.Minute), Title: "Nachrichten"})
	}
	page, err := h.g.SearchProgrammes(h.ctx, h.adult, model.LiveProgrammeSearch{Q: "nachr", Offset: 90, Limit: 50})
	if err != nil || page.Total != 100 || len(page.Items) != 10 || page.Offset != 90 {
		t.Fatalf("page = total %d items %d, %v", page.Total, len(page.Items), err)
	}
}

func TestGuideHomeRows(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	home, err := h.viewer.Home(h.ctx, h.adult)
	if err != nil || home.EPGAvailable || len(home.Now) != 0 {
		t.Fatalf("without programmes = %+v, %v", home, err)
	}
	h.add(h.epgA, guideProg{Start: guideNow.Add(-time.Hour), Stop: guideNow.Add(time.Hour), Title: "Film", Categories: []string{"Film"}})
	h.add(h.epgB, guideProg{Start: guideNow.Add(-time.Minute), Stop: guideNow.Add(20 * time.Minute), Title: "Sport live", Categories: []string{"Sport"}})
	h.add(h.epgB, guideProg{Start: guideNow.Add(20 * time.Minute), Stop: guideNow.Add(2 * time.Hour), Title: "Spielfilm", Categories: []string{"Film"}})
	h.add(h.epgC, guideProg{Start: guideNow.Add(50 * time.Minute), Stop: guideNow.Add(2 * time.Hour), Title: "Doku", Categories: []string{"Doku"}})
	h.add(h.epgC, guideProg{Start: guideNow.Add(2 * time.Hour), Stop: guideNow.Add(4 * time.Hour), Title: "Spaet", Categories: []string{"Film"}})
	h.add(h.epgC, guideProg{Start: guideNow.Add(5 * time.Hour), Stop: guideNow.Add(6 * time.Hour), Title: "Zu spaet", Categories: []string{"Nacht"}})
	if err := h.viewer.AddFavorite(h.ctx, h.adult, h.b); err != nil {
		t.Fatal(err)
	}
	home, err = h.viewer.Home(h.ctx, h.adult)
	if err != nil || !home.EPGAvailable {
		t.Fatalf("home = %+v, %v", home, err)
	}
	var now, soon []string
	for _, c := range home.Now {
		now = append(now, c.Title)
	}
	for _, c := range home.Soon {
		soon = append(soon, c.Title)
	}
	if !slices.Equal(now, []string{"Sport live", "Film"}) || !slices.Equal(soon, []string{"Spielfilm", "Doku"}) {
		t.Errorf("now %v (favourites first), soon %v", now, soon)
	}
	want := []model.LiveGenreCount{{Name: "Film", Count: 3}, {Name: "Doku", Count: 1}, {Name: "Sport", Count: 1}}
	if !slices.Equal(home.Genres, want) {
		t.Errorf("genres = %+v", home.Genres)
	}
	if len(home.Favorites) != 1 || !home.Favorites[0].HasEPG {
		t.Errorf("favourites = %+v", home.Favorites)
	}
}

// C8 of the review of stage 2: only a refused FTS5 expression is an empty page; another error of
// epg.db (here the search index is gone) is an error. The buckets of profiles that stopped
// searching go after a minute.
func TestGuideSearchErrorsAndBuckets(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	h.add(h.epgA, guideProg{Start: guideNow.Add(time.Hour), Stop: guideNow.Add(2 * time.Hour), Title: "Tatort"})
	for _, s := range []model.Session{h.owner, h.adult, h.child} {
		if _, err := h.g.SearchProgrammes(h.ctx, s, model.LiveProgrammeSearch{Q: "tatort", Limit: 10}); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(h.g.search); n != 3 {
		t.Fatalf("%d buckets", n)
	}
	h.now = guideNow.Add(2 * time.Minute)
	if _, err := h.g.SearchProgrammes(h.ctx, h.adult, model.LiveProgrammeSearch{Q: "tatort", Limit: 10}); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.g.search[h.adult.Profile.ID]; !ok || len(h.g.search) != 1 {
		t.Errorf("buckets after a minute: %d", len(h.g.search))
	}
	guideExec(t, h.epgDB.Write, `DROP TABLE epg_titles_fts`)
	if _, err := h.g.SearchProgrammes(h.ctx, h.adult, model.LiveProgrammeSearch{Q: "tatort", Limit: 10}); err == nil {
		t.Error("a search without its index answered an empty page")
	}
}
