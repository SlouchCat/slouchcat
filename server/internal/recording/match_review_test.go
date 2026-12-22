package recording

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/metadata"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The correction round of package 5a (review W-1 to W-3, H-1, H-3, H-5, H-6, H-8, H-10).

// country switches the rating country of the fake (RecordingAge reads "CH" from then on).
func (e *matchEnv) country(c string) {
	e.titles.mu.Lock()
	defer e.titles.mu.Unlock()
	if c == "CH" {
		e.titles.requests["country:CH"] = 1
	} else {
		delete(e.titles.requests, "country:CH")
	}
}

// swiss gives a title of the fake a Swiss certificate.
func (e *matchEnv) swiss(media string, id int64, age string) {
	e.titles.mu.Lock()
	defer e.titles.mu.Unlock()
	e.titles.titles[titleKey(media, id)].Certifications["CH"] = age
}

// W-1: the age rating is computed when a match is stored, in the rating country of then; the
// minimum age the fake keeps with the title (the German one, like a title kept in the cache of
// package metadata) never counts. The search and the choice filter by the country of now.
func TestMatchAgeFollowsTheCountry(t *testing.T) {
	t.Parallel()
	e := newMatchEnv(t)
	e.titles.film(1, "Der Film", "", 2000, ptr(12))
	e.swiss(metadata.MediaMovie, 1, "16")
	first := e.ended(1, map[string]any{"title": "Der Film"})
	e.match()
	if got := ageText(e.age(first)); got != "12" {
		t.Fatalf("age in DE: %s", got)
	}
	e.country("CH")
	chosen := e.ended(2, map[string]any{"title": "Irgendwas"})
	if err := e.svc.SetMatch(e.ctx, nil, session(pPrimary), chosen, model.RecordingMatchInput{Media: "movie", TMDBID: 1}); err != nil {
		t.Fatal(err)
	}
	e.clock = e.clock.Add(time.Minute)
	later := e.ended(3, map[string]any{"title": "Der Film"})
	e.match()
	if a, b := ageText(e.age(chosen)), ageText(e.age(later)); a != "16" || b != "16" {
		t.Errorf("after the change to CH: chosen %s, matched %s, want 16", a, b)
	}
	if err := e.svc.RatingCountryChanged(e.ctx); err != nil || ageText(e.age(first)) != "16" {
		t.Errorf("recomputed: %s, %v", ageText(e.age(first)), err)
	}
	// The profile with limit 12 neither finds the film (16 in CH) nor sets it.
	mine := e.ended(4, map[string]any{"title": "Irgendwas", "profile_id": pTwelve, "age_rating": 6})
	hits, err := e.svc.SearchMatch(e.ctx, nil, session(pTwelve), mine, model.RecordingMatchQuery{Query: "Der Film"})
	if err != nil || len(hits) != 0 {
		t.Errorf("search with limit 12 in CH: %+v, %v", hits, err)
	}
	var verr *model.ValidationError
	if err := e.svc.SetMatch(e.ctx, nil, session(pTwelve), mine, model.RecordingMatchInput{Media: "movie", TMDBID: 1}); !errors.As(err, &verr) {
		t.Errorf("set with limit 12 in CH: %v", err)
	}
	e.country("DE")
	if hits, err = e.svc.SearchMatch(e.ctx, nil, session(pTwelve), mine, model.RecordingMatchQuery{Query: "Der Film"}); err != nil ||
		len(hits) != 1 || hits[0].MinAge == nil || *hits[0].MinAge != 12 {
		t.Errorf("search with limit 12 in DE: %+v, %v", hits, err)
	}
}

// W-1: the country changes while a run reads a title, and the recomputation of the new country runs
// meanwhile: the stored age is the one of the new country.
func TestMatchCountryChangesDuringARun(t *testing.T) {
	t.Parallel()
	e := newMatchEnv(t)
	e.titles.film(1, "Der Film", "", 2000, ptr(6))
	e.swiss(metadata.MediaMovie, 1, "12")
	id := e.ended(1, map[string]any{"title": "Der Film"})
	var wg sync.WaitGroup
	var once sync.Once
	e.titles.onTitle = func() {
		once.Do(func() {
			e.country("CH")
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := e.svc.RatingCountryChanged(context.Background()); err != nil {
					t.Error(err)
				}
			}()
		})
	}
	e.match()
	wg.Wait()
	if got := ageText(e.age(id)); got != "12" {
		t.Errorf("age %s, want 12 (CH)", got)
	}
}

// W-2: a recomputation that failed half way is completed by the daily upkeep.
func TestMatchAgesCompletedByTheUpkeep(t *testing.T) {
	t.Parallel()
	e := newMatchEnv(t)
	e.titles.film(1, "Der Film", "", 2000, ptr(12))
	e.titles.film(2, "Ohne Jahr", "", 2000, ptr(6))
	e.swiss(metadata.MediaMovie, 1, "16")
	e.swiss(metadata.MediaMovie, 2, "12")
	a := e.ended(1, map[string]any{"title": "Der Film"})
	b := e.ended(2, map[string]any{"title": "Ohne Jahr"})
	e.match()
	e.country("CH")
	calls := 0
	e.titles.onTitle = nil
	e.titles.mu.Lock()
	e.titles.ageHook = func() error {
		calls++
		if calls == 2 {
			return errors.New("settings unreadable")
		}
		return nil
	}
	e.titles.mu.Unlock()
	if err := e.svc.RatingCountryChanged(e.ctx); err == nil {
		t.Fatal("the recomputation did not fail")
	}
	if ageText(e.age(a)) != "16" || ageText(e.age(b)) != "06" {
		t.Fatalf("half way: %s %s", ageText(e.age(a)), ageText(e.age(b)))
	}
	e.titles.mu.Lock()
	e.titles.ageHook = nil
	e.titles.mu.Unlock()
	_ = e.svc.Maintain(e.ctx) // the folder of the test environment may wait; the ages do not
	if ageText(e.age(a)) != "16" || ageText(e.age(b)) != "12" {
		t.Errorf("after the upkeep: %s %s, want 16 12", ageText(e.age(a)), ageText(e.age(b)))
	}
}

// W-3: a recording deleted or being deleted while the run works on it ends neither the run nor
// leaves a row; the next recording is matched. The correction answers 404 for one deleted meanwhile.
func TestMatchGoesOnAfterAGoneRecording(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"deleted", "being deleted"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			e := newMatchEnv(t)
			e.titles.film(1, "Der Film", "", 2000, ptr(12))
			e.titles.film(2, "Ohne Jahr", "", 2000, ptr(6))
			gone := e.ended(1, map[string]any{"title": "Der Film"})
			kept := e.ended(2, map[string]any{"title": "Ohne Jahr"})
			goneID := e.row(gone).id
			var once sync.Once
			e.titles.onTitle = func() {
				once.Do(func() {
					if how == "deleted" {
						e.exec(`DELETE FROM recordings WHERE id = ?`, goneID)
					} else {
						e.exec(`UPDATE recordings SET deleting = 1 WHERE id = ?`, goneID)
					}
				})
			}
			e.match()
			if kind, tmdb, _, _ := e.meta(kept); kind != "auto" || tmdb != 2 {
				t.Errorf("the next recording: %s %d", kind, tmdb)
			}
			if n := e.count(`SELECT count(*) FROM recording_meta WHERE recording_id = ?`, goneID); n != 0 {
				t.Errorf("%d rows of metadata for the gone recording", n)
			}
			// The correction of a recording deleted while it reads the title.
			other := e.ended(3, map[string]any{"title": "Irgendwas"})
			otherID := e.row(other).id
			e.titles.onTitle = func() {
				if how == "deleted" {
					e.exec(`DELETE FROM recordings WHERE id = ?`, otherID)
				} else {
					e.exec(`UPDATE recordings SET deleting = 1 WHERE id = ?`, otherID)
				}
			}
			if err := e.svc.SetMatch(e.ctx, nil, session(pPrimary), other, model.RecordingMatchInput{Media: "movie", TMDBID: 1}); !errors.Is(err, model.ErrNotFound) {
				t.Errorf("set on a recording deleted meanwhile: %v", err)
			}
		})
	}
}

// H-1: an automatic match that is incomplete (a series without its episode, a title without an age
// rating) is tried again after the end and daily up to seven days after it, and replaced only by a
// unique one; a complete one is never tried again.
func TestMatchRetriesAnIncompleteAutoMatch(t *testing.T) {
	t.Parallel()
	e := newMatchEnv(t)
	e.titles.show(9, "Die Serie", 16, map[int][]string{1: {"Anfang", "Mitte"}})
	e.titles.film(1, "Der Film", "", 2000, ptr(12))
	e.titles.film(2, "Ohne Alter", "", 2000, nil)
	e.titles.film(3, "Alt", "", 2000, nil)
	e.titles.film(4, "Zweimal", "", 2000, nil)
	series := e.ended(1, map[string]any{"title": "Die Serie", "subtitle": "Später"})
	film := e.ended(2, map[string]any{"title": "Der Film"})
	noAge := e.ended(3, map[string]any{"title": "Ohne Alter"})
	old := e.ended(4, map[string]any{"title": "Alt", "ended_at": e.clock.Add(-6*24*time.Hour - 23*time.Hour).UnixMilli()})
	twice := e.ended(5, map[string]any{"title": "Zweimal"})
	e.match()
	for id, want := range map[string]int64{series: 9, film: 1, noAge: 2, old: 3, twice: 4} {
		if kind, tmdb, s, ep := e.meta(id); kind != "auto" || tmdb != want || s != 0 || ep != 0 {
			t.Fatalf("first run %s: %s %d S%dE%d", id, kind, tmdb, s, ep)
		}
	}
	// The episode and the certificate become known, and a second film of the same title.
	e.titles.mu.Lock()
	k := seasonKey(9, 1)
	e.titles.seasons[k] = append(e.titles.seasons[k], metadata.RecordingEpisode{Season: 1, Number: 3,
		Texts: map[string]metadata.RecordingText{"de": {Title: "Später"}}})
	e.titles.titles[titleKey(metadata.MediaMovie, 2)].Certifications["DE"] = "06"
	e.titles.mu.Unlock()
	e.titles.film(44, "Zweimal", "", 2000, ptr(0))
	before := e.titles.count("")
	e.match()
	if n := e.titles.count(""); n != before {
		t.Errorf("tried again before a day: %d requests", n-before)
	}
	e.clock = e.clock.Add(25 * time.Hour)
	films := e.titles.count("title:" + titleKey(metadata.MediaMovie, 1))
	olds := e.titles.count("title:" + titleKey(metadata.MediaMovie, 3))
	e.match()
	if kind, _, s, ep := e.meta(series); kind != "auto" || s != 1 || ep != 3 {
		t.Errorf("series after a day: %s S%dE%d", kind, s, ep)
	}
	if got := ageText(e.age(noAge)); got != "06" {
		t.Errorf("film without age after a day: %s", got)
	}
	if kind, tmdb, _, _ := e.meta(twice); kind != "auto" || tmdb != 4 {
		t.Errorf("two candidates replaced the match: %s %d", kind, tmdb)
	}
	if n := e.titles.count("title:" + titleKey(metadata.MediaMovie, 1)); n != films {
		t.Errorf("a complete match was tried again")
	}
	if n := e.titles.count("title:" + titleKey(metadata.MediaMovie, 3)); n != olds {
		t.Errorf("a match more than seven days after the end was tried again")
	}
}

// H-8: a search with more pages than the match reads finds no unique candidate.
func TestMatchNeedsAllPages(t *testing.T) {
	t.Parallel()
	e := newMatchEnv(t)
	e.titles.film(1, "Der Film", "", 2000, ptr(12))
	e.titles.partial = map[string]bool{"Der Film": true}
	id := e.ended(1, map[string]any{"title": "Der Film"})
	e.match()
	if kind, _, _, _ := e.meta(id); kind != "none" {
		t.Errorf("match from a partial search: %s", kind)
	}
}

// H-5: a recording serial only through a series match loses its group when the match goes or
// becomes a film; one with an episode key of its own keeps it (K32-T-55).
func TestMatchGroupFollowsTheMatch(t *testing.T) {
	t.Parallel()
	e := newMatchEnv(t)
	e.titles.show(9, "Die Serie", 12, map[int][]string{1: {"Anfang"}})
	e.titles.film(1, "Der Film", "", 2000, ptr(12))
	cleared := e.ended(1, map[string]any{"title": "Die Serie", "categories": `["Serie"]`})
	film := e.ended(2, map[string]any{"title": "Die Serie", "categories": `["Serie"]`})
	own := e.ended(3, map[string]any{"title": "Die Serie", "subtitle": "Anfang"})
	e.match()
	grouped := func(id string) bool {
		return e.text(`SELECT coalesce(series_key, '') FROM recordings WHERE public_id = ?`, id) != ""
	}
	for _, id := range []string{cleared, film, own} {
		if !grouped(id) {
			t.Fatalf("%s without a group after the series match", id)
		}
	}
	if err := e.svc.ClearMatch(e.ctx, nil, session(pPrimary), cleared); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{film, own} {
		if err := e.svc.SetMatch(e.ctx, nil, session(pPrimary), id, model.RecordingMatchInput{Media: "movie", TMDBID: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if grouped(cleared) || grouped(film) || !grouped(own) {
		t.Errorf("groups: removed %v, film %v, own key %v", grouped(cleared), grouped(film), grouped(own))
	}
}

// H-3: season and episode a recording has only from its match make an airing the same episode only
// when the subtitles of the programme data do not differ.
func TestMatchEpisodeKeyYieldsToSubtitles(t *testing.T) {
	t.Parallel()
	e := newMatchEnv(t)
	e.svc.now = time.Now
	now := time.Now()
	done := e.ended(1, map[string]any{"title": "Die Reporter", "kind": "series", "series_id": "EP01234567", "whole_programme": 1,
		"rel_path": "a.ts", "subtitle": "A", "ended_at": now.Add(-time.Hour).UnixMilli()})
	e.exec(`INSERT INTO recording_meta (recording_id, match, media, tmdb_id, season, episode, updated_at) VALUES (?, 'auto', 'show', 9, 3, 5, 1)`, e.row(done).id)
	airing := func(at time.Duration, subtitle string) live.ChannelProgramme {
		e.episodeAt(chOne, "Die Reporter", now.Add(at), 3, 5, "", "EP01234567")
		e.live.mu.Lock()
		defer e.live.mu.Unlock()
		list := e.live.programmes[chOne]
		list[len(list)-1].Subtitle = subtitle
		return list[len(list)-1]
	}
	same := airing(time.Hour, "A")
	airing(2*time.Hour, "")
	other := airing(3*time.Hour, "B")
	e.rule(pPrimary, chOne, same)
	if got, want := e.ruleStarts(model.RecordingPlanned), starts(other); len(got) != 1 || got[0] != want[0] {
		t.Errorf("planned %v, want only the airing with another subtitle %v", got, want)
	}
}

// H-6, H-10: the entry of a group in the library shows title and images of the newest episode with
// a match that the profile sees; the age rule holds for the entry, its count and the series.
func TestMatchGroupEntryAndAgeRule(t *testing.T) {
	t.Parallel()
	e := newMatchEnv(t)
	key := seriesKey("", "Die Serie")
	at := func(h int) map[string]any {
		return map[string]any{"title": "Die Serie", "series_key": key, "air_start": e.clock.Add(-time.Duration(h) * time.Hour).UnixMilli()}
	}
	with := func(m map[string]any, k string, v any) map[string]any { m[k] = v; return m }
	matched := e.ended(1, with(with(with(at(5), "season", 1), "episode", 1), "age_rating", 12))
	older := e.ended(2, with(with(with(at(4), "season", 1), "episode", 2), "age_rating", 16))
	newest := e.ended(3, with(with(at(3), "season", 1), "episode", 3))
	e.exec(`INSERT INTO recording_meta (recording_id, match, media, tmdb_id, texts, season, episode, episode_texts, updated_at)
		VALUES (?, 'manual', 'show', 9, '{"de":{"title":"Serie DE"}}', 1, 1, '{"de":{"title":"Folge"}}', 1)`, e.row(matched).id)
	e.exec(`INSERT INTO recording_images (recording_id, kind, source) VALUES (?, 'poster', '/sp.jpg'), (?, 'still', '/st.jpg')`,
		e.row(matched).id, e.row(matched).id)

	entry := func(profile int64) *model.Recording {
		t.Helper()
		list, err := e.svc.Recordings(e.ctx, nil, session(profile), model.RecordingsLibrary, "", 50)
		if err != nil {
			t.Fatal(err)
		}
		if len(list.Items) > 1 {
			t.Fatalf("profile %d: %d entries of one group", profile, len(list.Items))
		}
		if len(list.Items) == 0 {
			return nil
		}
		return &list.Items[0]
	}
	series := func(profile int64) int {
		t.Helper()
		list, err := e.svc.SeriesRecordings(e.ctx, nil, session(profile), e.svc.outKey(1, key), "", 50)
		if err != nil {
			t.Fatal(err)
		}
		return len(list.Items)
	}
	// Without a limit: the newest episode stands for the group with title and poster of the matched.
	got := entry(pPrimary)
	if got == nil || got.ID != newest || got.Episodes != 3 || got.Meta.Title != "Serie DE" || got.Meta.Season != 0 ||
		len(got.Meta.Images) != 1 || got.Meta.Images[0] != "poster" || series(pPrimary) != 3 {
		t.Fatalf("entry without a limit: %+v", got)
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if src, err := e.svc.RecordingImage(e.ctx, r, session(pPrimary), newest, "poster", "w400", false); err != nil || src.Name != "/sp.jpg" {
		t.Errorf("poster of the entry: %+v, %v", src, err)
	}
	// Limit 12: only the matched episode (12); 16 and unknown are not counted, listed or shown.
	got = entry(pTwelve)
	if got == nil || got.ID != matched || got.Episodes != 1 || got.Meta.Title != "Serie DE" || series(pTwelve) != 1 {
		t.Errorf("entry with limit 12: %+v, series %d", got, series(pTwelve))
	}
	for _, id := range []string{older, newest} {
		if _, err := e.svc.RecordingImage(e.ctx, r, session(pTwelve), id, "poster", "w400", false); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("image of %s with limit 12: %v", id, err)
		}
	}
	// Limit 6: nothing of the group.
	if got := entry(pSix); got != nil || series(pSix) != 0 {
		t.Errorf("entry with limit 6: %+v", got)
	}
	// Without a matched episode the entry keeps its programme data.
	e.exec(`DELETE FROM recording_meta`)
	if got := entry(pPrimary); got == nil || got.Meta.Match != model.RecordingMatchNone || got.Meta.Title != "" {
		t.Errorf("entry without a match: %+v", got)
	}
}
