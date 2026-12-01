package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// queryRecorder keeps the query attribute of every "http request" record ("" without one).
type queryRecorder struct {
	mu      sync.Mutex
	queries []string
}

func (q *queryRecorder) Enabled(context.Context, slog.Level) bool { return true }
func (q *queryRecorder) Handle(_ context.Context, r slog.Record) error {
	query := ""
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "query" {
			query = a.Value.String()
		}
		return true
	})
	q.mu.Lock()
	defer q.mu.Unlock()
	q.queries = append(q.queries, query)
	return nil
}
func (q *queryRecorder) WithAttrs([]slog.Attr) slog.Handler { return q }
func (q *queryRecorder) WithGroup(string) slog.Handler      { return q }

// The request log never names the search of the recordings (15 «Protokolle», SM-56, review of the
// security of stage 5 N-2): below /live/recordings the query is left out, elsewhere it stays.
func TestRequestLogLeavesOutTheRecordingSearch(t *testing.T) {
	for _, tc := range []struct {
		path string
		want string
	}{
		{BasePath + "/live/recordings?q=Testsendung+Geheim&sort=newest", ""},
		{BasePath + "/live/recordings/usage?profileId=3", ""},
		{BasePath + "/live/guide/search?q=Testsendung", "q=Testsendung"},
		{BasePath + "/items?q=Film", "q=Film"},
	} {
		rec := &queryRecorder{}
		h := requestLog(slog.New(rec))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, tc.path, nil))
		if len(rec.queries) != 1 || rec.queries[0] != tc.want || (tc.want == "" && strings.Contains(rec.queries[0], "Geheim")) {
			t.Errorf("%s: logged query %q, want %q", tc.path, rec.queries, tc.want)
		}
	}
}
