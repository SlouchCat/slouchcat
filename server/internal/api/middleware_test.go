package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// levelRecorder keeps the level of every "http request" record.
type levelRecorder struct {
	mu     sync.Mutex
	levels []slog.Level
}

func (l *levelRecorder) Enabled(context.Context, slog.Level) bool { return true }
func (l *levelRecorder) Handle(_ context.Context, r slog.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.levels = append(l.levels, r.Level)
	return nil
}
func (l *levelRecorder) WithAttrs([]slog.Attr) slog.Handler { return l }
func (l *levelRecorder) WithGroup(string) slog.Handler      { return l }

// The stop watch's answers (every 4 s per playing player, concept 13) log at Debug; its errors and
// every other request stay at Info.
func TestRequestLogQuietsStopWatch(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		status       int
		want         slog.Level
	}{
		{http.MethodGet, BasePath + "/playback/sessions/01JUNKNOWN0000000000000000/state", http.StatusOK, slog.LevelDebug},
		{http.MethodGet, BasePath + "/playback/sessions/01JUNKNOWN0000000000000000/state", http.StatusNotFound, slog.LevelInfo},
		{http.MethodGet, BasePath + "/playback/sessions/01JUNKNOWN0000000000000000/state", http.StatusUnauthorized, slog.LevelInfo},
		{http.MethodDelete, BasePath + "/playback/sessions/01JUNKNOWN0000000000000000", http.StatusOK, slog.LevelInfo},
		{http.MethodGet, BasePath + "/items/x", http.StatusOK, slog.LevelInfo},
	} {
		rec := &levelRecorder{}
		h := requestLog(slog.New(rec))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
		}))
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(tc.method, tc.path, nil))
		if len(rec.levels) != 1 || rec.levels[0] != tc.want {
			t.Errorf("%s %s %d: levels %v, want %v", tc.method, tc.path, tc.status, rec.levels, tc.want)
		}
	}
}

// statusRecorder keeps the status of every "http request" record.
type statusRecorder struct {
	mu       sync.Mutex
	statuses []int64
}

func (l *statusRecorder) Enabled(context.Context, slog.Level) bool { return true }
func (l *statusRecorder) Handle(_ context.Context, r slog.Record) error {
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "status" {
			l.mu.Lock()
			l.statuses = append(l.statuses, a.Value.Int64())
			l.mu.Unlock()
		}
		return true
	})
	return nil
}
func (l *statusRecorder) WithAttrs([]slog.Attr) slog.Handler { return l }
func (l *statusRecorder) WithGroup(string) slog.Handler      { return l }

// A request the client abandoned before any status was written logs 499, not 200; an answer that
// was written keeps its status, and a handler that writes nothing for a client that stays is 200.
func TestRequestLogTellsAbandonedFromAnswered(t *testing.T) {
	for _, tc := range []struct {
		name   string
		gone   bool
		status int // 0: the handler writes nothing
		want   int64
	}{
		{"abandoned before an answer", true, 0, 499},
		{"answered, then the client went", true, http.StatusServiceUnavailable, http.StatusServiceUnavailable},
		{"answered 200, then the client went", true, http.StatusOK, http.StatusOK},
		{"nothing written, client stays", false, 0, http.StatusOK},
	} {
		rec := &statusRecorder{}
		h := requestLog(slog.New(rec))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if tc.status != 0 {
				w.WriteHeader(tc.status)
			}
		}))
		ctx, cancel := context.WithCancel(t.Context())
		if tc.gone {
			cancel()
		}
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodGet, BasePath+"/live/channels/1/hls/index.m3u8", nil))
		cancel()
		if len(rec.statuses) != 1 || rec.statuses[0] != tc.want {
			t.Errorf("%s: statuses %v, want %d", tc.name, rec.statuses, tc.want)
		}
	}
}

// queryRecorder keeps the attribute query of every "http request" record.
type queryRecorder struct {
	mu      sync.Mutex
	queries []string
}

func (l *queryRecorder) Enabled(context.Context, slog.Level) bool { return true }
func (l *queryRecorder) Handle(_ context.Context, r slog.Record) error {
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "query" {
			l.mu.Lock()
			l.queries = append(l.queries, a.Value.String())
			l.mu.Unlock()
		}
		return true
	})
	return nil
}
func (l *queryRecorder) WithAttrs([]slog.Attr) slog.Handler { return l }
func (l *queryRecorder) WithGroup(string) slog.Handler      { return l }

// The search text of the TV recordings is no part of the log (review of package 6 step A, N-2): the
// log keeps that q was given and every other parameter. Other paths log their q as before.
func TestRequestLogHidesTheSearchOfTheRecordings(t *testing.T) {
	for _, tc := range []struct{ target, want string }{
		{BasePath + "/live/recordings?view=library&q=Geheime+Akte&media=show&limit=2", "limit=2&media=show&q=%5Bredacted%5D&view=library"},
		{BasePath + "/live/recordings?view=library&media=movie", "media=movie&view=library"},
		{BasePath + "/live/recordings/rules?q=Geheime", "q=Geheime"},
		{BasePath + "/admin/items/search?q=Geheime", "q=Geheime"},
	} {
		rec := &queryRecorder{}
		h := requestLog(slog.New(rec))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, tc.target, nil))
		if len(rec.queries) != 1 || rec.queries[0] != tc.want {
			t.Errorf("%s: logged %v, want %q", tc.target, rec.queries, tc.want)
		}
	}
}
