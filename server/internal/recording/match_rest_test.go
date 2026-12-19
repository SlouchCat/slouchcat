package recording

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The remainders of the review of package 5a (points 1 to 4).

// groupEpisode inserts an ended episode of the group key that aired h hours ago.
func (e *matchEnv) groupEpisode(n int, key string, h int, set map[string]any) string {
	e.t.Helper()
	cols := map[string]any{"title": "Die Serie", "series_key": key, "air_start": e.clock.Add(-time.Duration(h) * time.Hour).UnixMilli()}
	for k, v := range set {
		cols[k] = v
	}
	return e.ended(n, cols)
}

// matchedEpisode gives a recording a manual series match with a title, poster, backdrop and still.
func (e *matchEnv) matchedEpisode(id, title string) {
	e.t.Helper()
	row := e.row(id).id
	e.exec(`INSERT INTO recording_meta (recording_id, match, media, tmdb_id, texts, season, episode, updated_at)
		VALUES (?, 'manual', 'show', 9, '{"de":{"title":"`+title+`"}}', 1, 1, 1)`, row)
	e.exec(`INSERT INTO recording_images (recording_id, kind, source) VALUES (?, 'poster', '/sp.jpg'), (?, 'backdrop', '/sb.jpg'), (?, 'still', '/st.jpg')`,
		row, row, row)
}

// Remainder 1: the image route falls back on the group only for a recording without a match yet,
// and only for poster and backdrop.
func TestMatchImageFallsBackLikeTheList(t *testing.T) {
	t.Parallel()
	e := newMatchEnv(t)
	key := seriesKey("", "Die Serie")
	matched := e.groupEpisode(1, key, 6, nil)
	e.matchedEpisode(matched, "Serie DE")
	none := e.groupEpisode(2, key, 5, nil)
	removed := e.groupEpisode(3, key, 4, nil)
	e.exec(`INSERT INTO recording_meta (recording_id, match, updated_at) VALUES (?, 'manual_none', 1)`, e.row(removed).id)
	own := e.groupEpisode(4, key, 7, nil) // older than matched: matched is the newest with a match
	e.exec(`INSERT INTO recording_meta (recording_id, match, media, tmdb_id, updated_at) VALUES (?, 'manual', 'movie', 1, 1)`, e.row(own).id)
	for _, c := range []struct {
		id, kind string
		want     bool
	}{
		{none, "poster", true}, {none, "backdrop", true}, {none, "still", false},
		{removed, "poster", false}, {own, "poster", false}, {own, "backdrop", false},
	} {
		size := "w400"
		if c.kind != "poster" {
			size = "w780"
		}
		src, err := e.svc.RecordingImage(e.ctx, httptest.NewRequest(http.MethodGet, "/", nil), session(pPrimary), c.id, c.kind, size, false)
		if c.want && (err != nil || src.Name == "") || !c.want && !errors.Is(err, model.ErrNotFound) {
			t.Errorf("%s of %s: %+v, %v, want image %v", c.kind, c.id, src, err, c.want)
		}
	}
}

// Remainders 2 and 3: every entry of the page gets the metadata of its group (read together), never
// the age rating of the other episode; an entry whose match was removed by hand keeps its
// programme data.
func TestMatchGroupEntriesOfAPage(t *testing.T) {
	t.Parallel()
	e := newMatchEnv(t)
	want := map[string]string{}
	for g := range 3 {
		key := seriesKey("", fmt.Sprintf("Serie %d", g))
		set := map[string]any{"title": fmt.Sprintf("Serie %d", g)}
		older := e.groupEpisode(10*g+1, key, 10+g, map[string]any{"title": set["title"], "age_rating": 12})
		e.matchedEpisode(older, fmt.Sprintf("Titel %d", g))
		newest := e.groupEpisode(10*g+2, key, 3+g, set)
		want[newest] = fmt.Sprintf("Titel %d", g)
	}
	removedKey := seriesKey("", "Entfernt")
	older := e.groupEpisode(91, removedKey, 20, map[string]any{"title": "Entfernt"})
	e.matchedEpisode(older, "Nicht zeigen")
	removed := e.groupEpisode(92, removedKey, 3, map[string]any{"title": "Entfernt"})
	e.exec(`INSERT INTO recording_meta (recording_id, match, updated_at) VALUES (?, 'manual_none', 1)`, e.row(removed).id)
	want[removed] = ""

	list, err := e.svc.Recordings(e.ctx, nil, session(pPrimary), model.RecordingsLibrary, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != len(want) {
		t.Fatalf("%d entries, want %d", len(list.Items), len(want))
	}
	for _, it := range list.Items {
		title, ok := want[it.ID]
		if !ok || it.Meta.Title != title || it.Meta.MinAge != nil {
			t.Errorf("entry %s: title %q, age %v; want %q and no age", it.ID, it.Meta.Title, it.Meta.MinAge, title)
		}
	}
}

// Remainder 4: a whole page of recordings that cannot be stored does not end the run; the
// recording after it is matched.
func TestMatchPagesPastUnstorableRows(t *testing.T) {
	t.Parallel()
	e := newMatchEnv(t)
	e.titles.film(1, "Der Film", "", 2000, ptr(12))
	e.titles.film(2, "Ohne Jahr", "", 2000, ptr(6))
	for n := range matchPage {
		e.ended(n+1, map[string]any{"title": "Der Film"})
	}
	last := e.ended(matchPage+1, map[string]any{"title": "Ohne Jahr"})
	// Only the store after the first page succeeds: that is the recording after it, unless the run
	// tries the failed rows again or stops.
	calls := 0
	e.titles.mu.Lock()
	e.titles.ageHook = func() error {
		calls++
		if calls != matchPage+1 {
			return errors.New("not now")
		}
		return nil
	}
	e.titles.mu.Unlock()
	e.match()
	if kind, tmdb, _, _ := e.meta(last); kind != "auto" || tmdb != 2 {
		t.Errorf("the recording after a page of failures: %s %d", kind, tmdb)
	}
	e.titles.mu.Lock()
	defer e.titles.mu.Unlock()
	if calls != matchPage+1 {
		t.Errorf("%d stores in the run, want every due recording once: %d", calls, matchPage+1)
	}
}
