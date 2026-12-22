package api

import (
	"net/http"
	"testing"
)

// The playback of a recording through the contract (concept 32 package 5b): the checks of section
// 9.6 come first (404), a recording without data is 409 recording_not_playable, and a session id of
// the wrong form or of no playback is 404 on every operation. The service tests of package recording
// (playback_test.go) play recordings with data.
func TestRecordingPlaybackViewers(t *testing.T) {
	e := newRecordingEnv(t)
	e.setFolder()
	rec := e.mustOrder("px", singleOrder(e.open, e.next))
	play := recordingsPath + "/" + rec.ID + "/play"
	body := `{"capabilities":{"containers":["ts"],"video":["h264"],"audio":["aac"],"hls":"native"}}`
	for _, token := range []string{"pg", "p12"} {
		wantProblem(t, token+" plays", send(t, e.h, http.MethodPost, play, token, body, nil), http.StatusNotFound, "not_found")
	}
	wantProblem(t, "a planned recording", send(t, e.h, http.MethodPost, play, "p18", body, nil), http.StatusConflict, "recording_not_playable")
	wantProblem(t, "without a body", send(t, e.h, http.MethodPost, play, "p18", `{}`, nil), http.StatusConflict, "recording_not_playable")

	sessions := recordingsPath + "/sessions/"
	for _, id := range []string{"0123456789abcdef0123456789abcdef", "0123456789ABCDEF0123456789ABCDEF", "x"} {
		wantProblem(t, "playlist "+id, send(t, e.h, http.MethodGet, sessions+id+"/index.m3u8", "p18", "", nil), http.StatusNotFound, "not_found")
		wantProblem(t, "segment "+id, send(t, e.h, http.MethodGet, sessions+id+"/seg/0", "p18", "", nil), http.StatusNotFound, "not_found")
		wantProblem(t, "head "+id, send(t, e.h, http.MethodGet, sessions+id+"/init/0", "p18", "", nil), http.StatusNotFound, "not_found")
		wantProblem(t, "report "+id, send(t, e.h, http.MethodPost, sessions+id+"/progress", "p18",
			`{"seq":1,"positionMs":0,"playedMs":0,"state":"playing"}`, nil), http.StatusNotFound, "not_found")
		wantProblem(t, "end "+id, send(t, e.h, http.MethodDelete, sessions+id, "p18", "", nil), http.StatusNotFound, "not_found")
	}
	wantProblem(t, "segment -1", send(t, e.h, http.MethodGet, sessions+"0123456789abcdef0123456789abcdef/seg/-1", "p18", "", nil),
		http.StatusNotFound, "not_found")
	wantProblem(t, "head -1", send(t, e.h, http.MethodGet, sessions+"0123456789abcdef0123456789abcdef/init/-1", "p18", "", nil),
		http.StatusNotFound, "not_found")
}
