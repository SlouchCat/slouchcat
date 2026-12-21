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
// the latest programme of the channels the session sees.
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
		for _, query := range []string{"", at(-2 * time.Hour), at(167 * time.Hour)} {
			res := guide(remote, query)
			var g gen.LiveGuide
			if err := json.Unmarshal(res.Body.Bytes(), &g); err != nil || res.Code != http.StatusOK {
				t.Fatalf("%q from %q: status %d, %v", query, remote, res.Code, err)
			}
			// «Eins» starts its last programme at e.long; the next of «Heim» comes earlier.
			if g.DataUntil == nil || !g.DataUntil.Equal(e.long) {
				t.Errorf("%q from %q: dataUntil %v, want %v", query, remote, g.DataUntil, e.long)
			}
		}
	}
	for _, query := range []string{at(169 * time.Hour), at(-4 * time.Hour)} {
		res := guide(recHome, query)
		var p gen.Problem
		if err := json.Unmarshal(res.Body.Bytes(), &p); err != nil || res.Code != http.StatusUnprocessableEntity ||
			p.Code != "validation_failed" || p.Errors == nil || len(*p.Errors) != 1 || (*p.Errors)[0].Field != "from" ||
			(*p.Errors)[0].Code != "invalid_value" {
			t.Errorf("%q: status %d, %+v %v; want 422 validation_failed on from", query, res.Code, p, err)
		}
	}
}
