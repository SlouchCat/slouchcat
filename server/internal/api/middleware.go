package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/slouchcat/slouchcat/server/internal/logging"
)

// HeaderRequestID carries the request ID in both directions.
const HeaderRequestID = "X-Request-Id"

type requestIDKey struct{}

var validRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// requestID accepts a well-formed incoming X-Request-Id (from a reverse proxy) or creates one,
// stores it in the context and echoes it in the response.
func requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(HeaderRequestID)
		if !validRequestID.MatchString(id) {
			var b [12]byte
			_, _ = rand.Read(b[:]) // crypto/rand.Read never fails
			id = hex.EncodeToString(b[:])
		}
		w.Header().Set(HeaderRequestID, id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey{}, id)))
	})
}

func requestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// statusClientGone is the status the request log names for a request whose client went before any
// status was written (the convention of nginx): nothing was answered, so it is no 200.
const statusClientGone = 499

// requestLog logs one line per request. The query string is a separate attribute, so the
// redacting handler masks secret parameters (api_key, st); it is never part of "path". A request
// the client abandoned before an answer logs status 499.
func requestLog(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)
			status := ww.Status()
			switch {
			case status == 0 && r.Context().Err() != nil:
				status = statusClientGone
			case status == 0:
				status = http.StatusOK
			}
			attrs := []slog.Attr{
				slog.String("method", r.Method),
				slog.String("path", logging.RedactString(r.URL.Path)),
				slog.Int("status", status),
				slog.Float64("duration_ms", float64(time.Since(start).Microseconds())/1000),
				slog.String("request_id", requestIDFrom(r.Context())),
			}
			if r.URL.RawQuery != "" {
				attrs = append(attrs, slog.String("query", logQuery(r)))
			}
			level := slog.LevelInfo
			if stopWatchPoll(r, status) {
				level = slog.LevelDebug
			}
			log.LogAttrs(r.Context(), level, "http request", attrs...)
		})
	}
}

// recordingsLogPath is the list of the TV recordings: its search text names what an account recorded
// (concept 32 section 13.4, review of package 6 step A, N-2), so the log keeps only that one was
// given. The other searches of the contract log their text.
const recordingsLogPath = BasePath + "/live/recordings"

// logQuery is the query string of a request for the log.
func logQuery(r *http.Request) string {
	values := r.URL.Query()
	if r.URL.Path == recordingsLogPath && values.Has("q") {
		values.Set("q", "[redacted]")
	}
	return values.Encode()
}

// stopWatchPoll reports a successful getPlaybackSessionState: every playing player asks it every
// 4 s (concept 13), which at Info would bury the other lines. Its errors stay at Info.
func stopWatchPoll(r *http.Request, status int) bool {
	return r.Method == http.MethodGet && status == http.StatusOK &&
		strings.HasPrefix(r.URL.Path, BasePath+"/playback/sessions/") && strings.HasSuffix(r.URL.Path, "/state")
}

// compressedTypes are the text media types that compressText gzips (P-10: the uncompressed
// bundle dominated the start page on slow mobile links). Images, media streams and the spike
// download are binary and never pass through it. Go's mime table names JavaScript text/javascript.
var compressedTypes = []string{
	"text/html", "text/css", "text/javascript", "application/javascript", "application/json",
	"application/problem+json", "application/manifest+json", "image/svg+xml",
}

// compressText compresses text responses of the web app and the JSON API (gzip level 5). The
// response varies by Accept-Encoding: chi adds the Vary header when it compresses, this wrapper
// adds it when the client accepts no encoding. A client that accepts one gets the whole body, as a
// byte range of the identity body does not apply to the compressed one.
func compressText(next http.Handler) http.Handler {
	compress := middleware.Compress(5, compressedTypes...)(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accept := strings.ToLower(r.Header.Get("Accept-Encoding"))
		if strings.Contains(accept, "gzip") || strings.Contains(accept, "deflate") {
			r.Header.Del("Range")
			r.Header.Del("If-Range")
		} else {
			w.Header().Add("Vary", "Accept-Encoding")
		}
		compress.ServeHTTP(w, r)
	})
}
