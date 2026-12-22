package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
)

// TestLiveGuideReach is decision E-M24 at the contract: from reaches 168 hours ahead (a minute
// more is 422 validation_failed on from), and every window names the same dataUntil, the start of
// the latest programme of the channels the session sees. A guide open for hours reads its first
// window again: from 4 hours back answers the programmes stored.
func TestLiveGuideReach(t *testing.T) {
	e := newRecordingEnv(t)
	guide := func(remote, query string) *httptest.ResponseRecorder {
		t.Helper()
		return e.from(remote, http.MethodGet, BasePath+"/live/guide"+query, "p18", "")
	}
	at := func(d time.Duration) string {
		return "?from=" + url.QueryEscape(time.Now().UTC().Add(d).Format(time.RFC3339)) + "&hours=24"
	}
	for _, remote := range []string{recHome, ""} {
		for _, c := range []struct {
			query  string
			stored bool // programmes lie in the window
		}{{"", true}, {at(-4 * time.Hour), true}, {at(167 * time.Hour), false}} {
			res := guide(remote, c.query)
			var g gen.LiveGuide
			if err := json.Unmarshal(res.Body.Bytes(), &g); err != nil || res.Code != http.StatusOK {
				t.Fatalf("%q from %q: status %d, %v", c.query, remote, res.Code, err)
			}
			// The last programme starts at e.later; the entry of twelve hours at e.long is a filler.
			if g.DataUntil == nil || !g.DataUntil.Equal(e.later) {
				t.Errorf("%q from %q: dataUntil %v, want %v", c.query, remote, g.DataUntil, e.later)
			}
			programmes := 0
			for _, ch := range g.Channels {
				programmes += len(ch.Programmes)
			}
			if (programmes > 0) != c.stored {
				t.Errorf("%q from %q: %d programmes, want some: %v", c.query, remote, programmes, c.stored)
			}
		}
	}
	res := guide(recHome, at(169*time.Hour))
	var p gen.Problem
	if err := json.Unmarshal(res.Body.Bytes(), &p); err != nil || res.Code != http.StatusUnprocessableEntity ||
		p.Code != "validation_failed" || p.Errors == nil || len(*p.Errors) != 1 || (*p.Errors)[0].Field != "from" ||
		(*p.Errors)[0].Code != "invalid_value" {
		t.Errorf("169 hours ahead: status %d, %+v %v; want 422 validation_failed on from", res.Code, p, err)
	}
}
