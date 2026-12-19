package metadata

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/logging"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The correction round of package 5a (review W-1, H-8, H-13).

// W-1: a title kept in memory is read again for another rating country, so its minimum age is
// never the one of the old country.
func TestRecordingTitleAgePerCountry(t *testing.T) {
	e := newEnv(t, goodToken)
	ctx := context.Background()
	st, err := e.svc.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	st.RatingCountry = "DE"
	if err := e.svc.UpdateSettings(ctx, st); err != nil {
		t.Fatal(err)
	}
	film, err := e.svc.RecordingTitle(ctx, MediaMovie, 550)
	if err != nil || film.MinAge == nil || *film.MinAge != 12 {
		t.Fatalf("film in DE: %+v, %v", film.MinAge, err)
	}
	if _, err := e.svc.RecordingTitle(ctx, MediaMovie, 550); err != nil {
		t.Fatal(err)
	}
	once := e.tmdb.count("/3/movie/550") // the requests of one read, in every text language
	st.RatingCountry = "US"
	if err := e.svc.UpdateSettings(ctx, st); err != nil {
		t.Fatal(err)
	}
	film, err = e.svc.RecordingTitle(ctx, MediaMovie, 550)
	want, _ := ageFromCertifications(film.Certifications, "US")
	if err != nil || film.MinAge == nil || want == nil || *film.MinAge != *want || *film.MinAge == 12 {
		t.Errorf("film in US: %v, want %v, %v", film.MinAge, want, err)
	}
	if n := e.tmdb.count("/3/movie/550"); n != 2*once {
		t.Errorf("%d requests of the film, want %d (one read per country)", n, 2*once)
	}
}

// H-8: the search of the match reads the further pages up to its limit and says whether it saw all
// of them; the search of the correction reads the first page.
func TestRecordingSearchPages(t *testing.T) {
	e := newEnv(t, goodToken)
	ctx := context.Background()
	hits, complete, err := e.svc.SearchRecordingMatches(ctx, MediaMovie, "Two Pages")
	if err != nil || !complete || len(hits) != 2 || hits[0].TMDBID != 701 || hits[1].TMDBID != 702 {
		t.Errorf("two pages: %+v, complete %v, %v", hits, complete, err)
	}
	hits, complete, err = e.svc.SearchRecordingMatches(ctx, MediaMovie, "Many Pages")
	if err != nil || complete || len(hits) != recordingMatchPages {
		t.Errorf("many pages: %+v, complete %v, %v", hits, complete, err)
	}
	if n := e.tmdb.count("/3/search/movie"); n != 2+recordingMatchPages {
		t.Errorf("%d searches, want %d", n, 2+recordingMatchPages)
	}
	if hits, err := e.svc.SearchRecordingTitles(ctx, MediaMovie, "Two Pages"); err != nil || len(hits) != 1 {
		t.Errorf("the correction: %+v, %v", hits, err)
	}
}

// H-13 (rule 10): when TMDB cannot be reached, the error names neither the search term nor the key,
// also through the redacting log handler.
func TestRecordingSearchErrorNamesNoTerm(t *testing.T) {
	e := newEnv(t, goodToken)
	e.tmdb.srv.Close()
	const term = "Geheimer Sendungstitel"
	_, err := e.svc.SearchRecordingTitles(context.Background(), MediaMovie, term)
	if !errors.Is(err, model.ErrTMDBUnreachable) {
		t.Fatalf("search without TMDB: %v", err)
	}
	var buf bytes.Buffer
	slog.New(logging.NewRedactingHandler(slog.NewTextHandler(&buf, nil))).Warn("search failed", "err", err)
	for _, text := range []string{err.Error(), buf.String()} {
		for _, secret := range []string{"Geheimer", "Sendungstitel", goodToken} {
			if strings.Contains(text, secret) {
				t.Errorf("%q in %q", secret, text)
			}
		}
	}
}
