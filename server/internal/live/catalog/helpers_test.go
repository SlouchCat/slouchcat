package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/storetest"
)

type harness struct {
	t     *testing.T
	ctx   context.Context
	db    *store.DB
	keys  *secrets.Keyring
	kdir  string // the folder of the key, to load it again as after a restart
	svc   *Service
	cache string
	srv   *httptest.Server
	mu    sync.Mutex
	files map[string]string // path -> body served by srv
	reg   *jobs.Registry
}

// withQueue gives the harness a job queue and registers the job types.
func withQueue(h *harness, o *Options) {
	q := jobs.NewQueue(h.db.Write, nil)
	h.reg = jobs.NewRegistry(q, discardLog())
	o.Queue = q
}

func newTestServer(t *testing.T, hnd http.Handler) string {
	t.Helper()
	srv := httptest.NewServer(hnd)
	t.Cleanup(srv.Close)
	return srv.URL
}

func discardLog() *slog.Logger { return slog.New(slog.DiscardHandler) }

// newHarness opens a fresh database and a catalogue whose fetcher may reach the test server on
// loopback (LocalTarget allows loopback, as the test build does).
func newHarness(t *testing.T, opts ...func(*harness, *Options)) *harness {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	db, err := storetest.Open(ctx, store.Options{ConfigDir: dir, Version: "test", Logger: discardLog()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	keys, err := secrets.Load(dir, discardLog())
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, ctx: ctx, db: db, keys: keys, kdir: dir, cache: t.TempDir(), files: map[string]string{}}
	h.srv = httptest.NewServer(http.HandlerFunc(h.serve))
	t.Cleanup(h.srv.Close)
	o := Options{CacheDir: h.cache, Fetcher: openFetcher(), LocalTarget: loopbackAllowed, Logger: discardLog()}
	for _, f := range opts {
		f(h, &o)
	}
	h.svc = New(db, keys, o)
	if h.reg != nil {
		h.svc.RegisterJobs(h.reg)
	}
	return h
}

// loopbackAllowed is LocalHost without loopback: the test servers run there.
func loopbackAllowed(host string) bool {
	if host == "127.0.0.1" || host == "localhost" || host == "::1" {
		return false
	}
	return LocalHost(host)
}

func (h *harness) serve(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	body, ok := h.files[r.URL.Path]
	h.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "audio/x-mpegurl")
	_, _ = io.WriteString(w, body)
}

func (h *harness) put(path, body string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.files[path] = body
	return h.srv.URL + path
}

func (h *harness) exec(q string, args ...any) {
	h.t.Helper()
	if _, err := h.db.Write.ExecContext(h.ctx, q, args...); err != nil {
		h.t.Fatalf("%s: %v", q, err)
	}
}

func (h *harness) count(q string, args ...any) int {
	h.t.Helper()
	var n int
	if err := h.db.Read.QueryRowContext(h.ctx, q, args...).Scan(&n); err != nil {
		h.t.Fatalf("%s: %v", q, err)
	}
	return n
}

// profile adds an account with one profile and returns the profile id.
func (h *harness) profile(id int64) int64 {
	h.exec(`INSERT INTO accounts (id, email, password_hash, role, created_at, updated_at) VALUES (?, ?, 'x', 'user', 0, 0)`, id, fmt.Sprintf("p%d@example.invalid", id))
	h.exec(`INSERT INTO profiles (id, account_id, name, max_rating, created_at, updated_at) VALUES (?, ?, 'P', 18, 0, 0)`, id, id)
	return id
}

// tableHash is the hash of the rows of channels, sources, source entries, locks, categories and
// favourites (AK-L-021, AK-L-324: «Hash der Tabellen gleich»).
func (h *harness) tableHash() string {
	h.t.Helper()
	sum := sha256.New()
	for _, q := range []string{
		`SELECT id, name, number, enabled, disabled_at, missing_since, deleted_at, logo_mode, logo_state FROM live_channels ORDER BY id`,
		`SELECT id, kind, name, enabled, url_enc, username_enc, password_enc, rules_rev FROM live_sources ORDER BY id`,
		`SELECT id, channel_id, source_id, rank, xtream_stream_id, tvg_id, url_fp, name_in_source, url_enc, missing_since FROM live_channel_streams ORDER BY id`,
		`SELECT channel_id, field FROM live_channel_locks ORDER BY 1, 2`,
		`SELECT channel_id, category FROM live_channel_categories ORDER BY 1, 2`,
		`SELECT profile_id, channel_id, position FROM live_favorites ORDER BY 1, 2`,
	} {
		h.rows(q, func(vals []any) { fmt.Fprintln(sum, vals...) })
	}
	return hex.EncodeToString(sum.Sum(nil))
}

func ptr[T any](v T) *T { return &v }

// createURLSource adds an m3u_url source without importing it.
func (h *harness) createURLSource(name, u string) model.LiveSource {
	h.t.Helper()
	src, err := h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr(name), URL: ptr(u)})
	if err != nil {
		h.t.Fatal(err)
	}
	return src
}

func (h *harness) runImport(id int64) model.LiveImport {
	h.t.Helper()
	runID, err := h.svc.RunImport(h.ctx, id, "manual")
	if err != nil {
		h.t.Fatal(err)
	}
	im, err := h.svc.Import(h.ctx, runID)
	if err != nil {
		h.t.Fatal(err)
	}
	return im
}

// channelIDs maps tvg-id to channel id for the source entries of a source.
func (h *harness) channelIDs(sourceID int64) map[string]int64 {
	h.t.Helper()
	out := map[string]int64{}
	h.rows(`SELECT tvg_id, channel_id FROM live_channel_streams WHERE source_id = ? AND tvg_id IS NOT NULL`, func(v []any) {
		out[v[0].(string)] = v[1].(int64)
	}, sourceID)
	return out
}

// rows calls fn with the values of every row of q.
func (h *harness) rows(q string, fn func([]any), args ...any) {
	h.t.Helper()
	rows, err := h.db.Read.QueryContext(h.ctx, q, args...)
	if err != nil {
		h.t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	cols, _ := rows.Columns()
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			h.t.Fatal(err)
		}
		fn(vals)
	}
	if err := rows.Err(); err != nil {
		h.t.Fatal(err)
	}
}

// plan returns the details of EXPLAIN QUERY PLAN of q.
func (h *harness) plan(q string) []string {
	var out []string
	h.rows("EXPLAIN QUERY PLAN "+q, func(v []any) { out = append(out, fmt.Sprint(v[3])) })
	return out
}

// m3u builds a list of n entries; f may change entry i (name, tvg-id, path).
func m3u(base string, n int, f func(i int, name, tvg, path *string) bool) string {
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for i := 1; i <= n; i++ {
		name, tvg, path := fmt.Sprintf("Sender %03d", i), fmt.Sprintf("s%03d.invalid", i), fmt.Sprintf("/live/%d.ts", i)
		if f != nil && !f(i, &name, &tvg, &path) {
			continue
		}
		fmt.Fprintf(&b, "#EXTINF:-1 tvg-id=%q tvg-logo=\"%s/logo/%d.png\" tvg-chno=\"%d\" group-title=\"Gruppe %d\",%s\n%s%s\n",
			tvg, base, i, i, (i-1)/10+1, name, base, path)
	}
	return b.String()
}
