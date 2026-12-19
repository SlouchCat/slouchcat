package api

import (
	"net/http"
	"strings"
	"testing"
)

// The correction round of package 5a (review W-4, H-12).

// DVR-009 (W-4): a recording with a match whose TMDB id is a title of the library appears in no
// operation of the library, the home page and the search, and the library keeps its rows.
func TestRecordingMatchStaysOutOfTheLibrary(t *testing.T) {
	e := newRecordingEnv(t)
	e.setFolder()
	film := e.pf.f.Movies[0]
	e.exec(`UPDATE items SET tmdb_id = 550 WHERE id = ?`, film.ID)
	rows := func() int {
		t.Helper()
		var n int
		if err := e.pf.f.DB.Read.QueryRow(`SELECT (SELECT count(*) FROM items) + (SELECT count(*) FROM media_files)`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	type call struct{ method, path, body string }
	calls := []call{
		{http.MethodGet, BasePath + "/home", ""},
		{http.MethodGet, BasePath + "/home/rows/recent?limit=100", ""},
		{http.MethodGet, BasePath + "/libraries/visible", ""},
		{http.MethodGet, BasePath + "/libraries/1/items?limit=100", ""},
		{http.MethodGet, BasePath + "/items/" + film.ID, ""},
		{http.MethodPost, BasePath + "/search", `{"query":"Fi"}`},
		{http.MethodPost, BasePath + "/search", `{"query":"Der Film"}`},
	}
	read := func() []string {
		t.Helper()
		out := make([]string, 0, len(calls))
		for _, c := range calls {
			r := send(t, e.h, c.method, c.path, "p18", c.body, nil)
			if r.Code != http.StatusOK {
				t.Fatalf("%s %s: %d %s", c.method, c.path, r.Code, r.Body.String())
			}
			out = append(out, r.Body.String())
		}
		return out
	}
	before, n := read(), rows()
	rec := e.mustOrder("p18", singleOrder(e.open, e.next))
	if r := send(t, e.h, http.MethodPut, recordingsPath+"/"+rec.ID+"/match", "p18", `{"media":"movie","tmdbId":550}`, nil); r.Code != http.StatusNoContent {
		t.Fatalf("set: %d %s", r.Code, r.Body.String())
	}
	after := read()
	for i, c := range calls {
		if after[i] != before[i] {
			t.Errorf("%s %s changed with the match of a recording:\n%s\n%s", c.method, c.path, before[i], after[i])
		}
		if strings.Contains(after[i], rec.ID) {
			t.Errorf("%s %s names the recording", c.method, c.path)
		}
	}
	if rows() != n {
		t.Errorf("rows of the library %d, before %d", rows(), n)
	}

	// A completed recording with a match stays out of the library as well (remainder 5 of the review
	// of package 5a): it has run into the store (what package 4b does) and is in the recordings.
	done := e.mustOrder("p18", singleOrder(e.open, e.later))
	e.exec(`UPDATE accounts SET recording_key = '0123456789ABCDEFGHJKMNPQRS' WHERE id = ? AND recording_key IS NULL`, e.pf.f.Account.ID)
	e.exec(`UPDATE recordings SET state = 'completed', bytes = 100, started_at = air_start, ended_at = window_end, whole_programme = 1,
		store_id = (SELECT value FROM settings WHERE key = 'recording.store') WHERE public_id = ?`, done.ID)
	if r := send(t, e.h, http.MethodPut, recordingsPath+"/"+done.ID+"/match", "p18", `{"media":"movie","tmdbId":550}`, nil); r.Code != http.StatusNoContent {
		t.Fatalf("set on the completed recording: %d %s", r.Code, r.Body.String())
	}
	if l := e.list("p18", "library"); l.Total != 1 || len(l.Items) != 1 || l.Items[0].ID != done.ID || l.Items[0].State != "completed" {
		t.Fatalf("the completed recording in the recordings: %+v", l)
	}
	completed := read()
	for i, c := range calls {
		if completed[i] != before[i] {
			t.Errorf("%s %s changed with a completed recording with a match:\n%s\n%s", c.method, c.path, before[i], completed[i])
		}
		if strings.Contains(completed[i], done.ID) {
			t.Errorf("%s %s names the completed recording", c.method, c.path)
		}
	}
	if rows() != n {
		t.Errorf("rows of the library with a completed recording %d, before %d", rows(), n)
	}
}

// H-12: the image of a recording is not kept by the browser without asking; a request with the
// validator gets 304 while the profile sees the recording, and 404 once it does not.
func TestRecordingImageAsksEveryTime(t *testing.T) {
	e := newRecordingEnv(t)
	e.setFolder()
	rec := e.mustOrder("px", singleOrder(e.open, e.next))
	base := recordingsPath + "/" + rec.ID
	if r := send(t, e.h, http.MethodPut, base+"/match", "px", `{"media":"movie","tmdbId":550}`, nil); r.Code != http.StatusNoContent {
		t.Fatalf("set: %d %s", r.Code, r.Body.String())
	}
	r := send(t, e.h, http.MethodGet, base+"/images/poster/w400", "p12", "", nil)
	tag := r.Header().Get("ETag")
	if r.Code != http.StatusOK || r.Header().Get("Cache-Control") != "private, no-cache" || tag == "" {
		t.Fatalf("image: %d %v", r.Code, r.Header())
	}
	again := map[string]string{"If-None-Match": tag}
	if r := send(t, e.h, http.MethodGet, base+"/images/poster/w400", "p12", "", again); r.Code != http.StatusNotModified {
		t.Errorf("with the validator: %d", r.Code)
	}
	// Without the match the age is unknown: the profile with limit 12 sees the recording no more,
	// and nobody gets the image, validator or not.
	if r := send(t, e.h, http.MethodDelete, base+"/match", "px", "", nil); r.Code != http.StatusNoContent {
		t.Fatalf("clear: %d %s", r.Code, r.Body.String())
	}
	for _, token := range []string{"p12", "px"} {
		wantProblem(t, token+" after the removal", send(t, e.h, http.MethodGet, base+"/images/poster/w400", token, "", again),
			http.StatusNotFound, "not_found")
	}
}
