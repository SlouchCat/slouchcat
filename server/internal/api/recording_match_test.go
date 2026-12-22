package api

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/metadata"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// apiTitles stands for package metadata: one film of 12 and one of 16 years, both named «Der Film»,
// and a poster for every path.
type apiTitles struct {
	mu     sync.Mutex
	opened []string
}

func (f *apiTitles) SearchRecordingTitles(_ context.Context, media, query string) ([]metadata.ExternalHit, error) {
	if media == metadata.MediaShow || !strings.EqualFold(query, "Der Film") {
		return nil, nil
	}
	return []metadata.ExternalHit{{Media: metadata.MediaMovie, TMDBID: 550, Title: "Der Film", Year: 1999},
		{Media: metadata.MediaMovie, TMDBID: 551, Title: "Der Film", OriginalTitle: "The Film", Year: 2010}}, nil
}

func (f *apiTitles) SearchRecordingMatches(ctx context.Context, media, query string) ([]metadata.ExternalHit, bool, error) {
	hits, err := f.SearchRecordingTitles(ctx, media, query)
	return hits, true, err
}

func (f *apiTitles) RecordingTitle(_ context.Context, media string, id int64) (metadata.RecordingTitle, error) {
	age := map[int64]int{550: 12, 551: 16}[id]
	if media != metadata.MediaMovie || age == 0 {
		return metadata.RecordingTitle{}, model.ErrNotFound
	}
	return metadata.RecordingTitle{Media: media, TMDBID: id, IMDBID: "tt0000550", Year: 1999, MinAge: &age,
		Texts: map[string]metadata.RecordingText{"de": {Title: "Der Film", Overview: "Beschreibung"}}, Cast: []string{"Eine Person"},
		Certifications: map[string]string{"DE": strconv.Itoa(age)}, Poster: "/poster550.jpg"}, nil
}

func (f *apiTitles) RecordingSeason(context.Context, int64, int) ([]metadata.RecordingEpisode, error) {
	return nil, model.ErrNotFound
}

// RecordingAge reads the German certificate, like package metadata with the rating country DE.
func (f *apiTitles) RecordingAge(_ context.Context, certs map[string]string) (*int, error) {
	n, err := strconv.Atoi(certs["DE"])
	if err != nil {
		return nil, nil //nolint:nilerr // no certificate: unknown
	}
	return &n, nil
}

// readSeeker is a bytes.Reader that closes.
type readSeeker struct{ *bytes.Reader }

func (readSeeker) Close() error { return nil }

func (f *apiTitles) OpenRecordingImage(_ context.Context, src, kind, size string, _ bool) (model.StreamSource, error) {
	if !metadata.RecordingImageKind(kind, size) {
		return model.StreamSource{}, model.ErrNotFound
	}
	f.mu.Lock()
	f.opened = append(f.opened, src)
	f.mu.Unlock()
	img := image.NewRGBA(image.Rect(0, 0, 4, 6))
	img.Set(0, 0, color.RGBA{R: 1, A: 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		return model.StreamSource{}, err
	}
	return model.StreamSource{File: readSeeker{bytes.NewReader(buf.Bytes())}, MediaType: "image/jpeg", Size: int64(buf.Len()),
		ModTime: time.Unix(1, 0), ETag: `"poster"`}, nil
}

func (f *apiTitles) PruneRecordingImages(context.Context, func(context.Context) ([]string, error)) (int, error) {
	return 0, nil
}

// The correction and the images of a recording through the contract (concept 32 package 5a): the
// rights of section 9.2 in the order of 9.6, the age filter, the metadata on the details and the
// list, the image route with its checks, the other mode.
func TestRecordingMatchViewers(t *testing.T) {
	e := newRecordingEnv(t)
	e.setFolder()
	rec := e.mustOrder("px", singleOrder(e.open, e.next))
	base := recordingsPath + "/" + rec.ID
	type meta struct {
		Match, Media, Title string
		TmdbID              int64 `json:"tmdbId"`
		MinAge              *int
		Images              []string
	}
	details := func(token string) (int, *meta) {
		t.Helper()
		var got struct{ Metadata *meta }
		r := send(t, e.h, http.MethodGet, base, token, "", nil)
		if r.Code == http.StatusOK {
			decodeJSON(t, r.Body.Bytes(), &got)
		}
		return r.Code, got.Metadata
	}
	if code, m := details("px"); code != http.StatusOK || m != nil {
		t.Fatalf("details before a match: %d %+v", code, m)
	}

	// Search: another account and a profile that does not see it 404, the limited profile of the
	// account (12) does not see the recording without an age rating.
	for _, token := range []string{"pg", "p12"} {
		wantProblem(t, token+" searches", send(t, e.h, http.MethodPost, base+"/match/search", token, `{"query":"Der Film"}`, nil), http.StatusNotFound, "not_found")
	}
	r := send(t, e.h, http.MethodPost, base+"/match/search", "p18", `{"query":"Der Film","media":"movie"}`, nil)
	var hits struct {
		Items []struct {
			Media  string
			TmdbID int64 `json:"tmdbId"`
			Year   int
			MinAge *int
		}
	}
	if decodeJSON(t, r.Body.Bytes(), &hits); r.Code != http.StatusOK || len(hits.Items) != 2 || hits.Items[0].TmdbID != 550 || hits.Items[0].MinAge != nil {
		t.Errorf("search of the primary profile: %d %s", r.Code, r.Body.String())
	}
	wantProblem(t, "a query too short", send(t, e.h, http.MethodPost, base+"/match/search", "px", `{"query":"D"}`, nil),
		http.StatusUnprocessableEntity, "validation_failed")

	// Set by the profile that ordered it: the metadata come with the details and the list, and the
	// profile with limit 12 sees the recording now.
	if r := send(t, e.h, http.MethodPut, base+"/match", "px", `{"media":"movie","tmdbId":550}`, nil); r.Code != http.StatusNoContent || r.Body.Len() != 0 {
		t.Fatalf("set: %d %s", r.Code, r.Body.String())
	}
	if code, m := details("p12"); code != http.StatusOK || m == nil || m.Match != "manual" || m.Media != "movie" || m.TmdbID != 550 ||
		m.Title != "Der Film" || m.MinAge == nil || *m.MinAge != 12 || len(m.Images) != 1 || m.Images[0] != "poster" {
		t.Errorf("details after the choice: %d %+v", code, m)
	}
	r = send(t, e.h, http.MethodGet, recordingsPath+"?view=upcoming", "p12", "", nil)
	if !strings.Contains(r.Body.String(), `"metadata":{`) {
		t.Errorf("the list carries no metadata: %s", r.Body.String())
	}
	// The profile with limit 12 neither changes it (403 after the visibility) nor sees a hit above it.
	wantProblem(t, "p12 sets", send(t, e.h, http.MethodPut, base+"/match", "p12", `{"media":"movie","tmdbId":550}`, nil),
		http.StatusForbidden, "recording_not_yours")
	wantProblem(t, "p12 clears", send(t, e.h, http.MethodDelete, base+"/match", "p12", "", nil), http.StatusForbidden, "recording_not_yours")
	wantProblem(t, "pg sets", send(t, e.h, http.MethodPut, base+"/match", "pg", `{"media":"movie","tmdbId":550}`, nil),
		http.StatusNotFound, "not_found")

	// The image: the profile that sees it, as JPEG with its validator; 404 for another account, a
	// kind the recording has not, a size of another kind and a request of another site.
	r = send(t, e.h, http.MethodGet, base+"/images/poster/w400", "p12", "", nil)
	body, _ := io.ReadAll(r.Body)
	if r.Code != http.StatusOK || r.Header().Get("Content-Type") != "image/jpeg" || r.Header().Get("ETag") == "" || len(body) == 0 ||
		!strings.Contains(r.Header().Get("Vary"), "Accept") {
		t.Errorf("image: %d %v", r.Code, r.Header())
	}
	for what, c := range map[string]struct{ token, path string }{
		"another account":   {"pg", base + "/images/poster/w400"},
		"no still":          {"px", base + "/images/still/w780"},
		"a size of another": {"px", base + "/images/poster/w780"},
		"an unknown kind":   {"px", base + "/images/logo/w400"},
		"an unknown id":     {"px", recordingsPath + "/01KD0000000000000000000009/images/poster/w400"},
	} {
		wantProblem(t, "image of "+what, send(t, e.h, http.MethodGet, c.path, c.token, "", nil), http.StatusNotFound, "not_found")
	}
	wantProblem(t, "image of another site", send(t, e.h, http.MethodGet, base+"/images/poster/w400", "px", "",
		map[string]string{"Sec-Fetch-Site": "cross-site"}), http.StatusNotFound, "not_found")

	// The other mode does not change it.
	wantProblem(t, "set in the sandbox", send(t, e.sandbox, http.MethodPut, base+"/match", "p18", `{"media":"movie","tmdbId":550}`, nil),
		http.StatusConflict, "sandbox")
	wantProblem(t, "clear in the sandbox", send(t, e.sandbox, http.MethodDelete, base+"/match", "p18", "", nil), http.StatusConflict, "sandbox")

	// The primary profile removes the match: only match is left, and the profile with limit 12 no
	// longer sees the recording.
	if r := send(t, e.h, http.MethodDelete, base+"/match", "p18", "", nil); r.Code != http.StatusNoContent {
		t.Fatalf("clear: %d %s", r.Code, r.Body.String())
	}
	if code, m := details("px"); code != http.StatusOK || m == nil || m.Match != "manual_none" || m.Title != "" || m.MinAge != nil {
		t.Errorf("details after the removal: %d %+v", code, m)
	}
	if code, _ := details("p12"); code != http.StatusNotFound {
		t.Errorf("p12 after the removal: %d", code)
	}
	wantProblem(t, "image after the removal", send(t, e.h, http.MethodGet, base+"/images/poster/w400", "px", "", nil), http.StatusNotFound, "not_found")
}
