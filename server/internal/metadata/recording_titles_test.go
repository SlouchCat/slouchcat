package metadata

import (
	"context"
	"errors"
	"image"
	_ "image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// libraryRows counts the rows of the tables of the library and the titles outside it: the answers
// for the recordings never write any of them (concept 32 package 5a, K32-T-41).
func (e *env) libraryRows(t *testing.T) int {
	t.Helper()
	n := 0
	for _, table := range []string{"items", "media_files", "external_titles", "external_title_images", "people", "credits", "item_genres"} {
		var c int
		if err := e.db.Read.QueryRow(`SELECT count(*) FROM ` + table).Scan(&c); err != nil {
			t.Fatalf("%s: %v", table, err)
		}
		n += c
	}
	return n
}

// The search, a film, a series and a season answer from TMDB in the text languages of the server,
// once per key for ten minutes, and store nothing in a table.
func TestRecordingTitles(t *testing.T) {
	e := newEnv(t, goodToken)
	ctx := context.Background()
	before := e.libraryRows(t)

	// The search asks in the first text language; the fake knows the film in English only.
	st, err := e.svc.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	st.TextLangs = []string{"en"}
	if err := e.svc.UpdateSettings(ctx, st); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		hits, err := e.svc.SearchRecordingTitles(ctx, MediaMovie, "  Searched   Film ")
		if err != nil {
			t.Fatal(err)
		}
		if len(hits) != 2 || hits[0].TMDBID != 999 || hits[0].Year != 1990 || hits[1].TMDBID != 601 || hits[1].Year != 2002 || hits[1].Media != MediaMovie {
			t.Errorf("film hits %+v", hits)
		}
	}
	if n := e.tmdb.count("/3/search/movie"); n != 1 {
		t.Errorf("%d searches of the same key, want 1", n)
	}
	film, err := e.svc.RecordingTitle(ctx, MediaMovie, 550)
	if err != nil {
		t.Fatal(err)
	}
	if film.Texts["en"].Title != "First Film" || film.IMDBID != "tt0000550" || film.MinAge == nil || *film.MinAge != 12 ||
		film.Certifications["DE"] != "12" || film.Poster != "/poster550.jpg" || film.Backdrop != "/backdrop550.jpg" || len(film.Genres) != 2 {
		t.Errorf("film %+v", film)
	}
	if _, err := e.svc.RecordingTitle(ctx, MediaMovie, 550); err != nil || e.tmdb.count("/3/movie/550") != 1 {
		t.Errorf("film asked again: %d requests, %v", e.tmdb.count("/3/movie/550"), err)
	}
	if _, err := e.svc.RecordingTitle(ctx, MediaMovie, 404); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown film: %v, want not found", err)
	}

	// A series in both languages, with its ids, the first 15 cast members and its seasons.
	st.TextLangs = []string{"de", "en"}
	if err := e.svc.UpdateSettings(ctx, st); err != nil {
		t.Fatal(err)
	}
	hits, err := e.svc.SearchRecordingTitles(ctx, MediaShow, "Test Show")
	if err != nil || len(hits) != 1 || hits[0].TMDBID != 900 || hits[0].Year != 2010 || hits[0].Media != MediaShow {
		t.Errorf("series hits %+v, %v", hits, err)
	}
	show, err := e.svc.RecordingTitle(ctx, MediaShow, 900)
	if err != nil {
		t.Fatal(err)
	}
	if show.Texts["de"].Title != "Testserie" || show.Texts["en"].Title != "Test Show" || show.TVDBID != 81189 || show.IMDBID != "tt0000900" ||
		show.MinAge == nil || *show.MinAge != 12 || len(show.Cast) != maxCast || !slices.Equal(show.Seasons, []int{1, 2}) || show.Year != 2010 {
		t.Errorf("series %+v", show)
	}
	eps, err := e.svc.RecordingSeason(ctx, 900, 1)
	if err != nil || len(eps) != 3 {
		t.Fatalf("season 1: %+v, %v", eps, err)
	}
	if eps[0].Number != 1 || eps[0].Texts["de"].Title != "Der Anfang" || eps[0].Texts["en"].Title != "Pilot" || eps[0].Still != "/still1-1.jpg" {
		t.Errorf("episode 1: %+v", eps[0])
	}
	if _, ok := eps[2].Texts["de"]; ok {
		t.Errorf("episode 3 has an empty German title: %+v", eps[2])
	}
	if _, err := e.svc.RecordingSeason(ctx, 900, 5); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown season: %v, want not found", err)
	}
	age, err := e.svc.RecordingAge(ctx, map[string]string{"US": "R", "DE": "16"})
	if err != nil || age == nil || *age != 16 {
		t.Errorf("age of DE 16: %v, %v", age, err)
	}
	if after := e.libraryRows(t); after != before {
		t.Errorf("rows of the library %d, before %d: the recordings wrote into the library", after, before)
	}
}

// Without a key nothing is asked.
func TestRecordingTitlesWithoutKey(t *testing.T) {
	e := newEnv(t, "")
	ctx := context.Background()
	if _, err := e.svc.SearchRecordingTitles(ctx, "", "Test Show"); !errors.Is(err, model.ErrProviderNotConfigured) {
		t.Errorf("search without key: %v", err)
	}
	if _, err := e.svc.RecordingTitle(ctx, MediaShow, 900); !errors.Is(err, model.ErrProviderNotConfigured) {
		t.Errorf("title without key: %v", err)
	}
	if n := e.tmdb.total(); n != 0 {
		t.Errorf("%d requests without a key", n)
	}
}

// The images of the recordings: fetched from the image host on the first request, scaled into the
// cache once per TMDB path whatever asks for it, never from another address, and removed by the
// upkeep when no recording names them.
func TestRecordingImages(t *testing.T) {
	e := newEnv(t, goodToken)
	ctx := context.Background()
	before := e.libraryRows(t)
	open := func(src, kind, size string, webp bool) (image.Config, error) {
		t.Helper()
		s, err := e.svc.OpenRecordingImage(ctx, src, kind, size, webp)
		if err != nil {
			return image.Config{}, err
		}
		defer s.File.Close()
		if s.ETag == "" || s.Size <= 0 {
			t.Errorf("%s %s: %+v", kind, size, s)
		}
		if webp {
			if s.MediaType != "image/webp" {
				t.Errorf("%s %s as WebP: %s", kind, size, s.MediaType)
			}
			return image.Config{}, nil
		}
		cfg, _, err := image.DecodeConfig(s.File)
		if err != nil {
			t.Fatalf("%s %s: %v", kind, size, err)
		}
		return cfg, nil
	}
	for _, size := range []string{"w200", "w400", "w800"} {
		cfg, err := open("/poster550.jpg", "poster", size, false)
		if err != nil || cfg.Width != map[string]int{"w200": 200, "w400": 400, "w800": 800}[size] {
			t.Errorf("poster %s: %d px, %v", size, cfg.Width, err)
		}
	}
	if _, err := open("/poster550.jpg", "poster", "w400", true); err != nil {
		t.Errorf("poster as WebP: %v", err)
	}
	if n := e.tmdb.count("/t/p/original/poster550.jpg"); n != 1 {
		t.Errorf("the poster was fetched %d times, want once", n)
	}
	if cfg, err := open("/still1-1.jpg", "still", "w780", false); err != nil || cfg.Width != 780 {
		t.Errorf("still w780: %d px, %v", cfg.Width, err)
	}
	for _, bad := range [][3]string{
		{"/poster550.jpg", "poster", "w780"}, {"/poster550.jpg", "logo", "w400"}, {"/poster550.jpg", "still", "w200"},
		{"https://elsewhere.example/x.jpg", "poster", "w200"}, {"/../x.jpg", "poster", "w200"}, {"", "backdrop", "w780"},
	} {
		if _, err := e.svc.OpenRecordingImage(ctx, bad[0], bad[1], bad[2], false); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("%v: %v, want not found", bad, err)
		}
	}
	total := e.tmdb.total()
	dirs := func() int {
		t.Helper()
		list, err := os.ReadDir(filepath.Join(e.cache, recordingImagesDir))
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}
	if n := dirs(); n != 2 {
		t.Errorf("%d image folders, want 2 (one per TMDB path)", n)
	}
	removed, err := e.svc.PruneRecordingImages(ctx, func(context.Context) ([]string, error) { return []string{"/poster550.jpg"}, nil })
	if err != nil || removed != 1 || dirs() != 1 {
		t.Errorf("prune: %d removed, %d left, %v", removed, dirs(), err)
	}
	if _, err := open("/poster550.jpg", "poster", "w200", false); err != nil || e.tmdb.total() != total {
		t.Errorf("the kept poster after the prune: %v, %d requests (was %d)", err, e.tmdb.total(), total)
	}
	if after := e.libraryRows(t); after != before {
		t.Errorf("rows of the library %d, before %d", after, before)
	}
}

// A new rating country tells the recordings after the titles outside the library followed it.
func TestRecordingRatingCountryHook(t *testing.T) {
	e := newEnv(t, goodToken)
	ctx := context.Background()
	calls := 0
	e.svc.OnRatingCountryChanged(func(context.Context) error { calls++; return nil })
	m, err := e.svc.MetadataSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.UpdateMetadataSettings(ctx, m); err != nil || calls != 0 {
		t.Errorf("same country: %d calls, %v", calls, err)
	}
	m.RatingCountry = "CH"
	if _, err := e.svc.UpdateMetadataSettings(ctx, m); err != nil || calls != 1 {
		t.Errorf("new country: %d calls, %v", calls, err)
	}
}
