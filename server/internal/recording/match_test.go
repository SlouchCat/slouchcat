package recording

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/metadata"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// The match with the metadata services and the correction by hand (concept 32 package 5a,
// sections 10 and 9.3). The fake below stands for package metadata; the requests to TMDB behind
// it are tested in package metadata against a fake TMDB server.

// fakeTitles answers like package metadata and counts the requests per kind and key.
type fakeTitles struct {
	mu       sync.Mutex
	hits     map[string][]metadata.ExternalHit // by medium and title
	titles   map[string]metadata.RecordingTitle
	seasons  map[string][]metadata.RecordingEpisode
	fail     error // every request answers it
	requests map[string]int
	opened   []string // the TMDB paths of the images opened
	// Package 5a, correction round: partial names the queries whose search has more pages than the
	// match reads (H-8); onTitle runs on every request of a title, outside the lock (W-1, W-3).
	partial map[string]bool
	onTitle func()
	// ageHook runs on every RecordingAge, outside the lock; an error is its answer (W-2).
	ageHook func() error
}

func newFakeTitles() *fakeTitles {
	return &fakeTitles{hits: map[string][]metadata.ExternalHit{}, titles: map[string]metadata.RecordingTitle{},
		seasons: map[string][]metadata.RecordingEpisode{}, requests: map[string]int{}}
}

func titleKey(media string, id int64) string { return fmt.Sprintf("%s:%d", media, id) }

func seasonKey(id int64, n int) string {
	return fmt.Sprintf("%s/%d", titleKey(metadata.MediaShow, id), n)
}

// certificate is the German certificate of an age.
func certificate(age int) string { return fmt.Sprintf("%02d", age) }

func (f *fakeTitles) count(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for k, v := range f.requests {
		if strings.HasPrefix(k, prefix) {
			n += v
		}
	}
	return n
}

func (f *fakeTitles) SearchRecordingTitles(_ context.Context, media, query string) ([]metadata.ExternalHit, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests["search:"+media+":"+query]++
	if f.fail != nil {
		return nil, f.fail
	}
	var out []metadata.ExternalHit
	for _, list := range f.hits {
		for _, h := range list {
			if (media == "" || h.Media == media) && (strings.EqualFold(h.Title, query) || strings.EqualFold(h.OriginalTitle, query)) &&
				!slices.Contains(out, h) {
				out = append(out, h)
			}
		}
	}
	slices.SortFunc(out, func(a, b metadata.ExternalHit) int { return int(a.TMDBID - b.TMDBID) })
	return out, nil
}

// SearchRecordingMatches is SearchRecordingTitles with all the pages, unless the test marked the
// title as one with more pages than the match reads (partial).
func (f *fakeTitles) SearchRecordingMatches(ctx context.Context, media, query string) ([]metadata.ExternalHit, bool, error) {
	hits, err := f.SearchRecordingTitles(ctx, media, query)
	f.mu.Lock()
	defer f.mu.Unlock()
	return hits, !f.partial[query], err
}

func (f *fakeTitles) RecordingTitle(_ context.Context, media string, id int64) (metadata.RecordingTitle, error) {
	f.mu.Lock()
	hook := f.onTitle
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests["title:"+titleKey(media, id)]++
	if f.fail != nil {
		return metadata.RecordingTitle{}, f.fail
	}
	t, ok := f.titles[titleKey(media, id)]
	if !ok {
		return metadata.RecordingTitle{}, model.ErrNotFound
	}
	return t, nil
}

func (f *fakeTitles) RecordingSeason(_ context.Context, id int64, n int) ([]metadata.RecordingEpisode, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests["season:"+seasonKey(id, n)]++
	if f.fail != nil {
		return nil, f.fail
	}
	eps, ok := f.seasons[seasonKey(id, n)]
	if !ok {
		return nil, model.ErrNotFound
	}
	return eps, nil
}

// RecordingAge reads the age from the certificate of "DE" or, when the test switched the country,
// of "CH".
func (f *fakeTitles) RecordingAge(_ context.Context, certs map[string]string) (*int, error) {
	f.mu.Lock()
	hook := f.ageHook
	f.mu.Unlock()
	if hook != nil {
		if err := hook(); err != nil {
			return nil, err
		}
	}
	f.mu.Lock()
	country := "DE"
	if f.requests["country:CH"] > 0 {
		country = "CH"
	}
	f.mu.Unlock()
	v, ok := certs[country]
	if !ok {
		return nil, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

func (f *fakeTitles) OpenRecordingImage(_ context.Context, src, kind, size string, _ bool) (model.StreamSource, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !metadata.RecordingImageKind(kind, size) {
		return model.StreamSource{}, model.ErrNotFound
	}
	f.opened = append(f.opened, src)
	return model.StreamSource{MediaType: "image/jpeg", Name: src}, nil
}

func (f *fakeTitles) PruneRecordingImages(ctx context.Context, keep func(ctx context.Context) ([]string, error)) (int, error) {
	list, err := keep(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests["prune"]++
	f.opened = append(f.opened, list...)
	return 0, err
}

// film and show are the titles of the fake; age nil is a title without a certificate.
func (f *fakeTitles) film(id int64, title, original string, year int, age *int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hits[metadata.MediaMovie+":"+title] = append(f.hits[metadata.MediaMovie+":"+title],
		metadata.ExternalHit{Media: metadata.MediaMovie, TMDBID: id, Title: title, OriginalTitle: original, Year: year})
	certs := map[string]string{}
	if age != nil {
		certs["DE"] = certificate(*age)
	}
	f.titles[titleKey(metadata.MediaMovie, id)] = metadata.RecordingTitle{Media: metadata.MediaMovie, TMDBID: id, OriginalTitle: original,
		Year: year, MinAge: age, Certifications: certs, Texts: map[string]metadata.RecordingText{"de": {Title: title + " DE", Overview: "Inhalt"}, "en": {Title: title}},
		Genres: []metadata.ExternalGenre{{ID: 1, Names: map[string]string{"de": "Komödie", "en": "Comedy"}}}, Cast: []string{"A", "B"},
		Poster: fmt.Sprintf("/p%d.jpg", id), Backdrop: fmt.Sprintf("/b%d.jpg", id)}
}

func (f *fakeTitles) show(id int64, title string, age int, seasons map[int][]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hits[metadata.MediaShow+":"+title] = append(f.hits[metadata.MediaShow+":"+title],
		metadata.ExternalHit{Media: metadata.MediaShow, TMDBID: id, Title: title, OriginalTitle: title, Year: 2010})
	t := metadata.RecordingTitle{Media: metadata.MediaShow, TMDBID: id, TVDBID: 81189, OriginalTitle: title, Year: 2010, MinAge: &age,
		Certifications: map[string]string{"DE": certificate(age)},
		Texts:          map[string]metadata.RecordingText{"de": {Title: title}}, Poster: "/sp.jpg"}
	for n, names := range seasons {
		t.Seasons = append(t.Seasons, n)
		var eps []metadata.RecordingEpisode
		for i, name := range names {
			eps = append(eps, metadata.RecordingEpisode{Season: n, Number: i + 1, Still: "/still.jpg",
				Texts: map[string]metadata.RecordingText{"de": {Title: name}}})
		}
		f.seasons[seasonKey(id, n)] = eps
	}
	slices.Sort(t.Seasons)
	f.titles[titleKey(metadata.MediaShow, id)] = t
}

func ptr(n int) *int { return &n }

// matchEnv is a planEnv with the fake metadata, a job queue and a clock the test moves.
type matchEnv struct {
	*planEnv
	titles *fakeTitles
	queue  *jobs.Queue
	clock  time.Time
	aged   []int64 // the recordings OnAgeRatingChanged heard of
	amu    sync.Mutex
}

func newMatchEnv(t *testing.T) *matchEnv {
	t.Helper()
	e := &matchEnv{planEnv: newPlanEnv(t, false), titles: newFakeTitles(), clock: time.Now().UTC().Truncate(time.Millisecond)}
	e.queue = jobs.NewQueue(e.db.Write, nil)
	e.svc.UseTitles(e.titles, e.queue)
	e.svc.matchPause = 0
	e.svc.now = func() time.Time { return e.clock }
	e.svc.OnAgeRatingChanged(func(_ context.Context, id int64) {
		e.amu.Lock()
		e.aged = append(e.aged, id)
		e.amu.Unlock()
	})
	return e
}

// ended inserts a completed recording of the primary profile that ended an hour ago.
func (e *matchEnv) ended(n int, set map[string]any) string {
	e.t.Helper()
	at := e.clock.Add(-3 * time.Hour)
	cols := map[string]any{"ended_at": e.clock.Add(-time.Hour).UnixMilli(), "started_at": at.UnixMilli(), "store_id": e.store}
	for k, v := range set {
		cols[k] = v
	}
	return e.insert(n, model.RecordingCompleted, at, at.Add(time.Hour), cols)
}

func (e *matchEnv) match() {
	e.t.Helper()
	if err := e.svc.Match(e.ctx); err != nil {
		e.t.Fatalf("match: %v", err)
	}
}

// meta reads the stored match of a recording: kind ("" without a row), TMDB id, season and episode.
func (e *matchEnv) meta(publicID string) (kind string, tmdb, season, episode int64) {
	e.t.Helper()
	var k sql.NullString
	var id, s, ep sql.NullInt64
	err := e.db.Write.QueryRowContext(e.ctx, `SELECT m.match, m.tmdb_id, m.season, m.episode FROM recordings AS r
		LEFT JOIN recording_meta AS m ON m.recording_id = r.id WHERE r.public_id = ?`, publicID).Scan(&k, &id, &s, &ep)
	if err != nil {
		e.t.Fatal(err)
	}
	return k.String, id.Int64, s.Int64, ep.Int64
}

func (e *matchEnv) age(publicID string) *int {
	e.t.Helper()
	var a sql.NullInt64
	if err := e.db.Write.QueryRowContext(e.ctx, `SELECT age_rating FROM recordings WHERE public_id = ?`, publicID).Scan(&a); err != nil {
		e.t.Fatal(err)
	}
	if !a.Valid {
		return nil
	}
	v := int(a.Int64)
	return &v
}

func ageText(a *int) string {
	if a == nil {
		return "unknown"
	}
	return certificate(*a)
}

// libraryRows counts the rows of the library: the match never writes there (K32-T-41).
func (e *matchEnv) libraryRows() int {
	e.t.Helper()
	n := 0
	for _, table := range []string{"items", "media_files", "tracks", "external_titles", "external_title_images", "people", "credits"} {
		n += e.count(`SELECT count(*) FROM ` + table)
	}
	return n
}

// The rule of uniqueness (K32-T-42): a film by its title and a year within one, a series by its
// title and its episode by season and number or by exactly one episode title; everything else
// keeps the programme data. The state and the history of a recording never change, nothing goes
// into the library, and one search is made per search key.
func TestMatchUniqueness(t *testing.T) {
	t.Parallel()
	e := newMatchEnv(t)
	e.titles.film(1, "Der Film", "The Film", 2001, ptr(12))
	e.titles.film(2, "Ohne Jahr", "", 1980, ptr(6))
	e.titles.film(3, "Weit weg", "", 1990, ptr(0))
	e.titles.film(4, "Doppelt", "", 2000, ptr(0))
	e.titles.film(5, "Doppelt", "", 2000, ptr(0))
	e.titles.film(6, "Original", "Original Title", 2005, nil)
	e.titles.show(9, "Die Serie", 16, map[int][]string{1: {"Anfang", "Mitte", "Ende"}, 2: {"Neu", "Ende"}})

	ids := map[string]string{
		"film year +1":         e.ended(1, map[string]any{"title": "Der Film", "year": 2000}),
		"film no year":         e.ended(2, map[string]any{"title": "Ohne Jahr"}),
		"film year far":        e.ended(3, map[string]any{"title": "Weit weg", "year": 2000}),
		"two candidates":       e.ended(4, map[string]any{"title": "Doppelt"}),
		"no candidate":         e.ended(5, map[string]any{"title": "Nachrichten"}),
		"by the original":      e.ended(6, map[string]any{"title": "Original Title"}),
		"same key again":       e.ended(7, map[string]any{"title": "der  film", "year": 2002}),
		"episode by number":    e.ended(8, map[string]any{"title": "Die Serie", "season": 1, "episode": 2}),
		"episode by its title": e.ended(9, map[string]any{"title": "Die Serie", "subtitle": "Anfang"}),
		"title twice":          e.ended(10, map[string]any{"title": "Die Serie", "subtitle": "Ende"}),
		"series by category":   e.ended(11, map[string]any{"title": "Die Serie", "categories": `["Serie"]`}),
		"instant without one":  e.ended(12, map[string]any{"title": nil, "programme_start": nil, "programme_end": nil, "kind": "instant"}),
		"being deleted":        e.ended(13, map[string]any{"title": "Der Film", "deleting": 1}),
		"other origin":         e.ended(14, map[string]any{"title": "Der Film", "sandbox_origin": 1}),
	}
	states := e.text(`SELECT group_concat(public_id || state || coalesce(reason, ''), ',') FROM (SELECT * FROM recordings ORDER BY id)`)
	history := e.count(`SELECT count(*) FROM recording_history`)
	library := e.libraryRows()
	e.match()

	for what, want := range map[string]struct {
		kind            string
		tmdb, s, ep     int64
		age             string
		images, grouped bool
	}{
		"film year +1":         {"auto", 1, 0, 0, "12", true, false},
		"film no year":         {"auto", 2, 0, 0, "06", true, false},
		"film year far":        {"none", 0, 0, 0, "unknown", false, false},
		"two candidates":       {"none", 0, 0, 0, "unknown", false, false},
		"no candidate":         {"none", 0, 0, 0, "unknown", false, false},
		"by the original":      {"auto", 6, 0, 0, "unknown", true, false},
		"same key again":       {"auto", 1, 0, 0, "12", true, false},
		"episode by number":    {"auto", 9, 1, 2, "16", true, true},
		"episode by its title": {"auto", 9, 1, 1, "16", true, true},
		"title twice":          {"auto", 9, 0, 0, "16", true, true},
		"series by category":   {"auto", 9, 0, 0, "16", true, true},
		"instant without one":  {"", 0, 0, 0, "unknown", false, false},
		"being deleted":        {"", 0, 0, 0, "unknown", false, false},
		"other origin":         {"", 0, 0, 0, "unknown", false, false},
	} {
		id := ids[what]
		kind, tmdb, s, ep := e.meta(id)
		if kind != want.kind || tmdb != want.tmdb || s != want.s || ep != want.ep || ageText(e.age(id)) != want.age {
			t.Errorf("%s: %s %d S%dE%d age %s, want %+v", what, kind, tmdb, s, ep, ageText(e.age(id)), want)
		}
		r := e.row(id)
		if n := e.count(`SELECT count(*) FROM recording_images WHERE recording_id = ?`, r.id); (n > 0) != want.images {
			t.Errorf("%s: %d images", what, n)
		}
		if grouped := e.text(`SELECT series_key FROM recordings WHERE id = ?`, r.id) != ""; grouped != want.grouped {
			t.Errorf("%s: group key %v, want %v", what, grouped, want.grouped)
		}
	}
	// A film never gets a still, an episode does.
	if n := e.count(`SELECT count(*) FROM recording_images WHERE kind = 'still' AND recording_id = ?`, e.row(ids["episode by number"]).id); n != 1 {
		t.Errorf("episode without its still: %d", n)
	}
	if got := e.text(`SELECT group_concat(public_id || state || coalesce(reason, ''), ',') FROM (SELECT * FROM recordings ORDER BY id)`); got != states {
		t.Errorf("the match changed a state:\n%s\n%s", got, states)
	}
	if n := e.count(`SELECT count(*) FROM recording_history`); n != history {
		t.Errorf("history %d rows, was %d", n, history)
	}
	if n := e.libraryRows(); n != library {
		t.Errorf("library %d rows, was %d", n, library)
	}
	// One search per medium and title, one request per title and season.
	if n := e.titles.count("search:movie:Der Film"); n != 1 {
		t.Errorf("%d searches of the same key", n)
	}
	if n := e.titles.count("search:movie:der  film"); n != 0 {
		t.Errorf("%d searches of the folded key", n)
	}
	if n := e.titles.count("title:" + titleKey(metadata.MediaShow, 9)); n != 1 {
		t.Errorf("%d requests of the series", n)
	}
	if n := e.titles.count("search:"); n != 7 {
		t.Errorf("%d searches, want 7 (six titles of films, one series)", n)
	}
	// Nothing is due any more: a second run asks nothing.
	before := e.titles.count("")
	e.match()
	if n := e.titles.count(""); n != before {
		t.Errorf("a second run asked %d times", n-before)
	}
	// The details carry what the match found, in the language of the profile.
	english := session(pPrimary)
	english.Profile.Language = "en"
	rec, err := e.svc.Recording(e.ctx, nil, english, ids["film year +1"])
	if err != nil {
		t.Fatal(err)
	}
	m := rec.Meta
	if m.Match != "auto" || m.Media != "movie" || m.Title != "Der Film" || m.OriginalTitle != "The Film" || m.Year != 2001 ||
		m.MinAge == nil || *m.MinAge != 12 || !slices.Equal(m.Genres, []string{"Comedy"}) || !slices.Equal(m.Images, []string{"backdrop", "poster"}) {
		t.Errorf("details %+v", m)
	}
	s := session(pPrimary)
	s.Profile.MetadataLanguage = "de"
	if rec, err = e.svc.Recording(e.ctx, nil, s, ids["film year +1"]); err != nil || rec.Meta.Title != "Der Film DE" || rec.Meta.Genres[0] != "Komödie" {
		t.Errorf("details in German %+v, %v", rec.Meta, err)
	}
	rec, err = e.svc.Recording(e.ctx, nil, session(pPrimary), ids["episode by number"])
	if err != nil || rec.Meta.Season != 1 || rec.Meta.Episode != 2 || rec.Meta.EpisodeTitle != "Mitte" || !slices.Contains(rec.Meta.Images, "still") {
		t.Errorf("episode details %+v, %v", rec.Meta, err)
	}
	if rec, err = e.svc.Recording(e.ctx, nil, session(pPrimary), ids["no candidate"]); err != nil || rec.Meta.Match != "none" || rec.Meta.Title != "" {
		t.Errorf("details without a match %+v, %v", rec.Meta, err)
	}
	list, err := e.svc.Recordings(e.ctx, nil, session(pPrimary), model.RecordingsLibrary, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	matched := 0
	for _, it := range list.Items {
		if it.Meta.Match == "auto" {
			matched++
		}
	}
	if matched == 0 {
		t.Errorf("the library lists no metadata: %+v", list.Items)
	}
}

// An assignment by hand (manual, manual_none) survives every run; an automatic one is replaced
// only by another unique match and stays when a run finds none (K32-T-42). A run that found a match
// while the hand changed the recording does not overwrite it.
func TestMatchKeepsHand(t *testing.T) {
	t.Parallel()
	e := newMatchEnv(t)
	e.titles.film(1, "Der Film", "", 2000, ptr(12))
	e.titles.film(2, "Ein Film", "", 2000, ptr(16))
	manual := e.ended(1, map[string]any{"title": "Der Film"})
	none := e.ended(2, map[string]any{"title": "Der Film"})
	auto := e.ended(3, map[string]any{"title": "Der Film"})
	e.match()
	if err := e.svc.SetMatch(e.ctx, nil, session(pPrimary), manual, model.RecordingMatchInput{Media: "movie", TMDBID: 2}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.ClearMatch(e.ctx, nil, session(pPrimary), none); err != nil {
		t.Fatal(err)
	}
	// The next days: the hand is never due again.
	before := e.titles.count("")
	for range 3 {
		e.clock = e.clock.Add(25 * time.Hour)
		e.match()
	}
	if n := e.titles.count(""); n != before {
		t.Errorf("the runs asked %d times for recordings with a match", n-before)
	}
	// What a run stores: the hand stays, auto stays without a match and follows a unique other one.
	film, err := e.titles.RecordingTitle(e.ctx, metadata.MediaMovie, 1)
	if err != nil {
		t.Fatal(err)
	}
	other, err := e.titles.RecordingTitle(e.ctx, metadata.MediaMovie, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{manual, none, auto} {
		if err := e.svc.storeAuto(e.ctx, e.row(id).id, &matchFound{title: film}); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.svc.storeAuto(e.ctx, e.row(auto).id, nil); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{manual: "manual 2 16", none: "manual_none 0 unknown", auto: "auto 1 12"} {
		kind, tmdb, _, _ := e.meta(id)
		if got := fmt.Sprintf("%s %d %s", kind, tmdb, ageText(e.age(id))); got != want {
			t.Errorf("after a run: %s, want %s", got, want)
		}
	}
	if err := e.svc.storeAuto(e.ctx, e.row(auto).id, &matchFound{title: other}); err != nil {
		t.Fatal(err)
	}
	if kind, tmdb, _, _ := e.meta(auto); kind != "auto" || tmdb != 2 || ageText(e.age(auto)) != "16" {
		t.Errorf("auto after another unique match: %s %d %s", kind, tmdb, ageText(e.age(auto)))
	}
}

// When the matches run (section 10.1): a recording is tried when it is ordered, once more at its
// end, then daily up to seven days after its end; never after that. A failure of the service
// changes no state and is tried again.
func TestMatchSchedule(t *testing.T) {
	t.Parallel()
	e := newMatchEnv(t)
	planned := e.insert(1, model.RecordingPlanned, e.clock.Add(time.Hour), e.clock.Add(2*time.Hour), map[string]any{"title": "Nichts"})
	searches := func() int { return e.titles.count("search:") }
	e.match()
	if n := searches(); n != 1 {
		t.Fatalf("the order: %d searches", n)
	}
	e.match()
	if n := searches(); n != 1 {
		t.Errorf("tried again before its end: %d", n)
	}
	// It ends: once more.
	e.clock = e.clock.Add(3 * time.Hour)
	e.exec(`UPDATE recordings SET state = 'completed', ended_at = ? WHERE public_id = ?`, e.clock.UnixMilli(), planned)
	e.match()
	e.match()
	if n := searches(); n != 2 {
		t.Errorf("the end: %d searches, want 2", n)
	}
	// Daily for seven days.
	for day := 1; day <= 7; day++ {
		e.clock = e.clock.Add(24 * time.Hour)
		e.match()
		e.match()
		if n := searches(); n != 2+day {
			t.Errorf("day %d: %d searches, want %d", day, n, 2+day)
		}
	}
	e.clock = e.clock.Add(24 * time.Hour)
	e.match()
	if n := searches(); n != 9 {
		t.Errorf("after seven days: %d searches, want 9", n)
	}

	// A failure: no error of the job, no state changed, tried again the next day.
	e.titles.mu.Lock()
	e.titles.fail = model.ErrTMDBUnreachable
	e.titles.mu.Unlock()
	failing := e.ended(2, map[string]any{"title": "Der Film"})
	state := e.row(failing).state
	e.match()
	if kind, _, _, _ := e.meta(failing); kind != "none" || e.row(failing).state != state {
		t.Errorf("after a failure: %s, %s", kind, e.row(failing).state)
	}
	e.titles.mu.Lock()
	e.titles.fail = nil
	e.titles.mu.Unlock()
	e.titles.film(1, "Der Film", "", 2000, ptr(0))
	e.clock = e.clock.Add(24 * time.Hour)
	e.exec(`UPDATE recordings SET ended_at = ? WHERE public_id = ?`, e.clock.Add(-time.Hour).UnixMilli(), failing)
	e.match()
	if kind, _, _, _ := e.meta(failing); kind != "auto" {
		t.Errorf("the day after the failure: %s", kind)
	}
	// Without a key the run stops asking after the first answer.
	e.titles.mu.Lock()
	e.titles.fail = model.ErrProviderNotConfigured
	e.titles.mu.Unlock()
	for i := range 3 {
		e.ended(10+i, map[string]any{"title": "Titel " + string(rune('A'+i))})
	}
	before := searches()
	e.match()
	if n := searches() - before; n != 1 {
		t.Errorf("without a key %d searches, want 1", n)
	}
}

// The match is queued when a programme is ordered and at the end of a recording, not for an
// instant recording without a programme.
func TestMatchQueued(t *testing.T) {
	t.Parallel()
	e := newMatchEnv(t)
	e.svc.now = time.Now
	queued := func() int { return e.count(`SELECT count(*) FROM jobs WHERE type = ? AND state = 'queued'`, JobMatch) }
	e.order(pPrimary, chOne, e.programme(chOne, "Der Film", time.Now().Add(time.Hour), time.Hour))
	if n := queued(); n != 1 {
		t.Fatalf("after an order: %d jobs", n)
	}
	e.exec(`DELETE FROM jobs`)
	if _, _, err := e.svc.Create(e.ctx, nil, session(pPrimary), model.RecordingInput{ChannelID: chTwo, Instant: true, Minutes: ptr(30)}); err != nil {
		t.Fatal(err)
	}
	if n := queued(); n != 0 {
		t.Errorf("after an instant recording without a programme: %d jobs", n)
	}
	id := e.ended(1, map[string]any{"title": "Der Film"})
	row, err := recordingq.New(e.db.Read).GetRecording(e.ctx, e.row(id).id)
	if err != nil {
		t.Fatal(err)
	}
	e.svc.ended(e.ctx, row, model.RecordingCompleted, "")
	if n := queued(); n != 1 {
		t.Errorf("after an end: %d jobs", n)
	}
	var priority int
	if err := e.db.Read.QueryRow(`SELECT priority FROM jobs WHERE type = ?`, JobMatch).Scan(&priority); err != nil || priority != matchPriority {
		t.Errorf("priority %d, %v", priority, err)
	}
}

// Neither the planner nor the writer nor the reception ever asks the metadata: only the job and
// the correction use the fake behind Titles, and package recording/store does not import metadata.
func TestMatchNeverInThePlanner(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	for _, name := range []string{"planner.go", "writer.go", "follow.go", "rules.go"} {
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				switch sel.Sel.Name {
				case "titles", "Match", "decide", "storeAuto", "SearchRecordingTitles", "RecordingTitle":
					t.Errorf("%s uses %s at %s", name, sel.Sel.Name, fset.Position(sel.Pos()))
				}
			}
			return true
		})
	}
	entries, err := os.ReadDir("store")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join("store", entry.Name()), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			if strings.Contains(imp.Path.Value, "internal/metadata") {
				t.Errorf("%s imports metadata", entry.Name())
			}
		}
	}
}

// The age rating of a match is the age rule at once (section 9.3): list, details, marks, the image
// and the profile of a message follow it; unknown is invisible to a profile with a limit, and a
// match removed by hand makes the recording invisible again.
func TestMatchAgeRule(t *testing.T) {
	t.Parallel()
	e := newMatchEnv(t)
	e.titles.film(1, "Kinderfilm", "", 2000, ptr(6))
	e.titles.film(2, "Krimi", "", 2000, ptr(16))
	kids := e.ended(1, map[string]any{"title": "Kinderfilm", "profile_id": pSix})
	crime := e.ended(2, map[string]any{"title": "Krimi", "profile_id": pTwelve})
	plannedAt := e.clock.Add(time.Hour)
	planned := e.insert(3, model.RecordingPlanned, plannedAt, plannedAt.Add(time.Hour), map[string]any{"title": "Kinderfilm"})
	sees := func(profile int64, id string) bool {
		t.Helper()
		_, err := e.svc.Recording(e.ctx, nil, session(profile), id)
		if err != nil && !errors.Is(err, model.ErrNotFound) {
			t.Fatal(err)
		}
		ids, _ := e.ids(profile, model.RecordingsLibrary)
		up, _ := e.ids(profile, model.RecordingsUpcoming)
		listed := slices.Contains(ids, id) || slices.Contains(up, id)
		if listed != (err == nil) {
			t.Errorf("profile %d, %s: listed %v, details %v", profile, id, listed, err)
		}
		// Every recording has a poster after the match: the image follows the details.
		if e.count(`SELECT count(*) FROM recording_images AS i JOIN recordings AS r ON r.id = i.recording_id WHERE r.public_id = ? AND i.kind = 'poster'`, id) > 0 {
			_, ierr := e.svc.RecordingImage(e.ctx, httptest.NewRequest(http.MethodGet, "/", nil), session(profile), id, "poster", "w200", false)
			if (ierr == nil) != (err == nil) {
				t.Errorf("profile %d, %s: image %v, details %v", profile, id, ierr, err)
			}
		}
		return err == nil
	}
	notice := func(id string) int64 {
		t.Helper()
		p, err := recordingq.New(e.db.Read).GetRecordingNoticeProfile(e.ctx, e.row(id).id)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	// Before the match nothing is known: only profiles without a limit see the recordings.
	if sees(pSix, kids) || sees(pTwelve, crime) || !sees(pPrimary, crime) || notice(crime) != pPrimary {
		t.Errorf("before the match")
	}
	e.match()
	if !sees(pSix, kids) || sees(pSix, crime) || sees(pTwelve, crime) || !sees(pTwelve, kids) || !sees(pSix, planned) {
		t.Errorf("after the match")
	}
	marks, err := e.svc.Marks(e.ctx, nil, session(pSix))
	if err != nil || len(marks) != 1 || marks[0].ID != planned {
		t.Errorf("marks of the profile with limit 6: %+v, %v", marks, err)
	}
	if notice(kids) != pSix || notice(crime) != pPrimary {
		t.Errorf("message profiles %d %d", notice(kids), notice(crime))
	}
	e.amu.Lock()
	heard := len(e.aged)
	e.amu.Unlock()
	if heard != 3 {
		t.Errorf("%d recordings with a new age heard of, want 3", heard)
	}
	// Removed by hand: unknown again, invisible to the profile with a limit.
	if err := e.svc.ClearMatch(e.ctx, nil, session(pPrimary), kids); err != nil {
		t.Fatal(err)
	}
	if sees(pSix, kids) || notice(kids) != pPrimary {
		t.Errorf("after the removal the child still sees it")
	}
	// A new rating country computes the ages from the stored certificates; the CH certificate is
	// missing, so the matches are unknown now.
	e.titles.mu.Lock()
	e.titles.requests["country:CH"] = 1
	e.titles.mu.Unlock()
	if err := e.svc.RatingCountryChanged(e.ctx); err != nil {
		t.Fatal(err)
	}
	if e.age(planned) != nil || sees(pSix, planned) {
		t.Errorf("after the new country: age %s", ageText(e.age(planned)))
	}
}

// The correction by hand (K32-T-44): the rights of section 9.2 in the order of 9.6, the age filter
// of the search and the choice, the limit of the searches, only this one recording.
func TestMatchCorrection(t *testing.T) {
	t.Parallel()
	e := newMatchEnv(t)
	e.titles.film(1, "Der Film", "", 2000, ptr(6))
	e.titles.film(2, "Der Film", "", 2010, ptr(16))
	e.titles.film(3, "Der Film", "", 2020, nil)
	e.titles.show(9, "Die Serie", 12, map[int][]string{1: {"Anfang", "Mitte"}})
	mine := e.ended(1, map[string]any{"title": "Irgendwas", "profile_id": pTwelve, "age_rating": 6})
	other := e.ended(2, map[string]any{"title": "Irgendwas"})
	foreign := e.ended(3, map[string]any{"title": "Irgendwas", "sandbox_origin": 1})
	query := model.RecordingMatchQuery{Query: "Der Film"}

	// Another account: 404; a profile that neither ordered it nor is the primary profile: 403.
	if _, err := e.svc.SearchMatch(e.ctx, nil, session(pGuest), mine, query); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("another account: %v", err)
	}
	if err := e.svc.SetMatch(e.ctx, nil, session(pGuest), mine, model.RecordingMatchInput{Media: "movie", TMDBID: 1}); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("another account sets: %v", err)
	}
	if err := e.svc.ClearMatch(e.ctx, nil, session(pSecond), mine); !errors.Is(err, model.ErrRecordingNotYours) {
		t.Errorf("another profile clears: %v", err)
	}
	if _, err := e.svc.SearchMatch(e.ctx, nil, session(pSecond), mine, query); !errors.Is(err, model.ErrRecordingNotYours) {
		t.Errorf("another profile searches: %v", err)
	}
	// The profile with limit 12 sees no hit above it nor one without a certificate.
	hits, err := e.svc.SearchMatch(e.ctx, nil, session(pTwelve), mine, query)
	if err != nil || len(hits) != 1 || hits[0].TMDBID != 1 || hits[0].MinAge == nil || *hits[0].MinAge != 6 {
		t.Errorf("search of the profile with limit 12: %+v, %v", hits, err)
	}
	if hits, err = e.svc.SearchMatch(e.ctx, nil, session(pPrimary), other, model.RecordingMatchQuery{Query: "Der Film", Year: 2011}); err != nil || len(hits) != 1 || hits[0].TMDBID != 2 {
		t.Errorf("search with a year: %+v, %v", hits, err)
	}
	for _, bad := range []model.RecordingMatchQuery{{Query: "x"}, {Query: strings.Repeat("x", 101)}, {Query: "Der Film", Media: "book"}, {Query: "Der Film", Year: 12}} {
		var verr *model.ValidationError
		if _, err := e.svc.SearchMatch(e.ctx, nil, session(pPrimary), other, bad); !errors.As(err, &verr) {
			t.Errorf("search %+v: %v", bad, err)
		}
	}
	// It cannot set one above its limit or without a certificate: the same answer as an unknown one.
	for _, id := range []int64{2, 3, 77} {
		var verr *model.ValidationError
		if err := e.svc.SetMatch(e.ctx, nil, session(pTwelve), mine, model.RecordingMatchInput{Media: "movie", TMDBID: id}); !errors.As(err, &verr) || verr.Fields[0].Field != "tmdbId" {
			t.Errorf("set %d with limit 12: %v", id, err)
		}
	}
	if err := e.svc.SetMatch(e.ctx, nil, session(pTwelve), mine, model.RecordingMatchInput{Media: "show", TMDBID: 9, Season: 1, Episode: 2}); err != nil {
		t.Fatal(err)
	}
	if kind, tmdb, s, ep := e.meta(mine); kind != "manual" || tmdb != 9 || s != 1 || ep != 2 || ageText(e.age(mine)) != "12" {
		t.Errorf("after the choice: %s %d S%dE%d age %s", kind, tmdb, s, ep, ageText(e.age(mine)))
	}
	if kind, _, _, _ := e.meta(other); kind != "" {
		t.Errorf("the correction reached another recording: %s", kind)
	}
	for _, bad := range []model.RecordingMatchInput{{Media: "show", TMDBID: 9, Season: 1, Episode: 5}, {Media: "show", TMDBID: 9, Season: 1},
		{Media: "movie", TMDBID: 1, Season: 1, Episode: 1}, {Media: "book", TMDBID: 1}, {Media: "movie"}} {
		var verr *model.ValidationError
		if err := e.svc.SetMatch(e.ctx, nil, session(pPrimary), other, bad); !errors.As(err, &verr) {
			t.Errorf("set %+v: %v", bad, err)
		}
	}
	// The primary profile may change it, also above the limit of the profile that ordered it: then
	// that profile sees it no more.
	if err := e.svc.SetMatch(e.ctx, nil, session(pPrimary), mine, model.RecordingMatchInput{Media: "movie", TMDBID: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Recording(e.ctx, nil, session(pTwelve), mine); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("above its limit the profile still sees it: %v", err)
	}
	if err := e.svc.SetMatch(e.ctx, nil, session(pTwelve), mine, model.RecordingMatchInput{Media: "movie", TMDBID: 1}); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("a correction of what the profile does not see: %v", err)
	}
	// A recording of the other mode is not changed.
	if err := e.svc.SetMatch(e.ctx, nil, session(pPrimary), foreign, model.RecordingMatchInput{Media: "movie", TMDBID: 1}); !errors.Is(err, model.ErrSandbox) {
		t.Errorf("set in the other mode: %v", err)
	}
	if err := e.svc.ClearMatch(e.ctx, nil, session(pPrimary), foreign); !errors.Is(err, model.ErrSandbox) {
		t.Errorf("clear in the other mode: %v", err)
	}
	// The searches of an account are limited.
	limited := false
	for range correctPerMin + 1 {
		if _, err := e.svc.SearchMatch(e.ctx, nil, session(pPrimary), other, query); errors.Is(err, model.ErrTooManyAttempts) {
			limited = true
			break
		}
	}
	if !limited {
		t.Errorf("the searches are not limited")
	}
	if _, err := e.svc.SearchMatch(e.ctx, nil, session(pGuest), e.ended(4, map[string]any{"account_id": 2, "profile_id": pGuest}), query); err != nil {
		t.Errorf("the limit of another account: %v", err)
	}
}

// The image route (K32-T-43, K32-S-21): only what the profile sees, never a request of another
// site with a cookie, only the kinds the recording has.
func TestMatchImageRoute(t *testing.T) {
	t.Parallel()
	e := newMatchEnv(t)
	e.titles.film(1, "Der Film", "", 2000, ptr(0))
	id := e.ended(1, map[string]any{"title": "Der Film"})
	e.match()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	src, err := e.svc.RecordingImage(e.ctx, r, session(pPrimary), id, "poster", "w400", true)
	if err != nil || src.Name != "/p1.jpg" {
		t.Errorf("poster: %+v, %v", src, err)
	}
	for _, c := range []struct {
		profile     int64
		kind, size  string
		crossSite   bool
		bearer      bool
		wantVisible bool
	}{
		{pGuest, "poster", "w400", false, false, false},
		{pPrimary, "still", "w780", false, false, false},
		{pPrimary, "poster", "w780", false, false, false},
		{pPrimary, "backdrop", "w780", true, false, false},
		{pPrimary, "backdrop", "w780", true, true, true},
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if c.crossSite {
			req.Header.Set("Sec-Fetch-Site", "cross-site")
		}
		s := session(c.profile)
		if c.bearer {
			s.Kind = model.SessionApp
		}
		_, err := e.svc.RecordingImage(e.ctx, req, s, id, c.kind, c.size, false)
		if (err == nil) != c.wantVisible || (err != nil && !errors.Is(err, model.ErrNotFound)) {
			t.Errorf("%+v: %v", c, err)
		}
	}
	// The upkeep keeps the images the recordings name.
	if err := e.svc.Maintain(e.ctx); err != nil {
		t.Fatal(err)
	}
	e.titles.mu.Lock()
	kept := slices.Clone(e.titles.opened)
	e.titles.mu.Unlock()
	if !slices.Contains(kept, "/b1.jpg") || !slices.Contains(kept, "/p1.jpg") {
		t.Errorf("the upkeep keeps %v", kept)
	}
}

// Season and episode of a match count as the episode key of a series rule (section 7.7): an
// episode recorded without them in its programme data is not planned again.
func TestMatchEpisodeKeyInTheRule(t *testing.T) {
	t.Parallel()
	e := newMatchEnv(t)
	e.svc.now = time.Now
	now := time.Now()
	done := e.ended(1, map[string]any{"title": "Die Reporter", "kind": "series", "series_id": "EP01234567", "whole_programme": 1,
		"rel_path": "a.ts", "ended_at": now.Add(-time.Hour).UnixMilli()})
	e.exec(`INSERT INTO recording_meta (recording_id, match, media, tmdb_id, season, episode, updated_at) VALUES (?, 'auto', 'show', 9, 1, 2, 1)`, e.row(done).id)
	p1 := e.episodeAt(chOne, "Die Reporter", now.Add(time.Hour), 1, 1, "", "EP01234567")
	e.episodeAt(chOne, "Die Reporter", now.Add(2*time.Hour), 1, 2, "", "EP01234567")
	e.rule(pPrimary, chOne, p1)
	if got, want := e.ruleStarts(model.RecordingPlanned), starts(p1); !slices.Equal(got, want) {
		t.Errorf("planned %v, want only the first episode %v", got, want)
	}
}
