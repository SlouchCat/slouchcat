package epg

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/storetest"
)

// impHarness is slouchcat.db, the catalogue and the EPG service on a clock that stands until a
// test moves it, with an HTTP server that serves XMLTV files from memory (ETag and 304).
type impHarness struct {
	t      testing.TB
	ctx    context.Context
	db     *store.DB
	keys   *secrets.Keyring
	cat    *catalog.Service
	svc    *Service
	reg    *jobs.Registry
	cache  string
	config string
	srv    *httptest.Server

	mu      sync.Mutex
	now     time.Time
	files   map[string][]byte
	gets    map[string]int
	free    uint64 // bytes the volume has free
	freeFn  func() uint64
	failed  []string // the Failed calls: "<id>:<code>"
	options func(*Options)
	local   func(host string) bool // the LocalTarget of the catalogue (nil: nothing is local)
}

func impLog() *slog.Logger { return slog.New(slog.DiscardHandler) }

// impNow is the clock of the tests: a Monday morning (UTC) far from a clock change.
var impNow = time.Date(2026, 12, 7, 9, 10, 0, 0, time.UTC)

func newImpHarness(t testing.TB, opts ...func(*impHarness)) *impHarness {
	t.Helper()
	ctx := context.Background()
	h := &impHarness{t: t, ctx: ctx, now: impNow, files: map[string][]byte{}, gets: map[string]int{}, free: 1 << 50,
		cache: t.TempDir(), config: t.TempDir()}
	for _, o := range opts {
		o(h)
	}
	db, err := storetest.Open(ctx, store.Options{ConfigDir: h.config, Version: "test", Logger: impLog()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	keys, err := secrets.Load(h.config, impLog())
	if err != nil {
		t.Fatal(err)
	}
	h.db, h.keys = db, keys
	h.srv = httptest.NewServer(http.HandlerFunc(h.serve))
	t.Cleanup(h.srv.Close)
	q := jobs.NewQueue(db.Write, nil)
	h.reg = jobs.NewRegistry(q, impLog())
	if h.local == nil {
		h.local = func(string) bool { return false }
	}
	h.cat = catalog.New(db, keys, catalog.Options{CacheDir: h.cache, Queue: q, Logger: impLog(), // the real clock: uploads expire by their file time
		Fetcher:     catalog.NewHTTPFetcher(catalog.FetcherOptions{Control: func(string, string, syscall.RawConn) error { return nil }}),
		LocalTarget: h.local})
	h.open()
	return h
}

// open opens the EPG service (again, as after a restart).
func (h *impHarness) open() {
	h.t.Helper()
	o := Options{CacheDir: h.cache, ConfigDir: h.config, Targets: h.cat, Queue: h.reg.Queue(), Now: h.clock, Logger: impLog(),
		Pause: -1, Language: "de", Free: h.volume, Failed: func(_ context.Context, id int64, _, code string) {
			h.mu.Lock()
			h.failed = append(h.failed, fmt.Sprintf("%d:%s", id, code))
			h.mu.Unlock()
		}}
	if h.options != nil {
		h.options(&o)
	}
	svc, err := Open(h.ctx, h.db, h.keys, o)
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { _ = svc.Close() })
	h.svc = svc
}

func (h *impHarness) clock() time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.now
}

func (h *impHarness) advance(d time.Duration) {
	h.mu.Lock()
	h.now = h.now.Add(d)
	h.mu.Unlock()
}

func (h *impHarness) volume(string) (uint64, uint64, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.freeFn != nil {
		return h.freeFn(), 1 << 40, nil
	}
	return h.free, 1 << 40, nil
}

func (h *impHarness) serve(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	body, ok := h.files[r.URL.Path]
	h.gets[r.URL.Path]++
	h.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	sum := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/xml")
	_, _ = w.Write(body)
}

// put serves body at path and returns its address.
func (h *impHarness) put(path string, body []byte) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.files[path] = body
	return h.srv.URL + path
}

func (h *impHarness) getCount(path string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.gets[path]
}

func (h *impHarness) exec(q string, args ...any) int64 {
	h.t.Helper()
	res, err := h.db.Write.ExecContext(h.ctx, q, args...)
	if err != nil {
		h.t.Fatalf("%s: %v", q, err)
	}
	id, _ := res.LastInsertId()
	return id
}

func (h *impHarness) count(q string, args ...any) int {
	h.t.Helper()
	var n int
	if err := h.db.Read.QueryRowContext(h.ctx, q, args...).Scan(&n); err != nil {
		h.t.Fatalf("%s: %v", q, err)
	}
	return n
}

func (h *impHarness) epgCount(q string, args ...any) int {
	h.t.Helper()
	var n int
	if err := h.svc.epg.Read.QueryRowContext(h.ctx, q, args...).Scan(&n); err != nil {
		h.t.Fatalf("%s: %v", q, err)
	}
	return n
}

// channel adds an enabled channel mapped to xmltvID of the EPG source src (0: no mapping).
func (h *impHarness) channel(name string, src int64, xmltvID string) int64 {
	h.t.Helper()
	id := h.exec(`INSERT INTO live_channels (name, name_norm, sort_key, enabled, created_at, updated_at) VALUES (?, lower(?), lower(?), 1, 1, 1)`,
		name, name, name)
	if src != 0 {
		h.exec(`INSERT INTO live_channel_epg (channel_id, mode, reason, source_id, xmltv_id, updated_at) VALUES (?, 'auto', 'tvg_id', ?, ?, 1)`,
			id, src, xmltvID)
	}
	return id
}

func impPtr[T any](v T) *T { return &v }

// urlSource creates a url source of address raw.
func (h *impHarness) urlSource(name, raw string) int64 {
	h.t.Helper()
	src, err := h.svc.CreateEPGSource(h.ctx, model.LiveEPGSourceWrite{Kind: impPtr(kindURL), Name: impPtr(name), URL: impPtr(raw), AdminID: 1})
	if err != nil {
		h.t.Fatal(err)
	}
	return src.ID
}

// importNow runs one import of the source as its job would.
func (h *impHarness) importNow(id int64, p payload) {
	h.t.Helper()
	if err := h.svc.RunImport(h.ctx, id, p); err != nil {
		h.t.Fatal(err)
	}
}

// lastRun is the newest run of a source.
func (h *impHarness) lastRun(id int64) model.LiveEPGImport {
	h.t.Helper()
	runs, err := h.svc.EPGImports(h.ctx, id)
	if err != nil || len(runs) == 0 {
		h.t.Fatalf("runs %v %v", runs, err)
	}
	return runs[0]
}

func (h *impHarness) source(id int64) model.LiveEPGSource {
	h.t.Helper()
	src, err := h.svc.epgSource(h.ctx, id)
	if err != nil {
		h.t.Fatal(err)
	}
	return src
}

// programmeHash is the hash of every programme of epg.db with its titles («Hash des Rasters»).
func (h *impHarness) programmeHash() string {
	h.t.Helper()
	rows, err := h.svc.epg.Read.QueryContext(h.ctx, `SELECT c.xmltv_id, p.start_utc, coalesce(p.stop_utc, -1), t.text, p.flags
		FROM epg_programmes p JOIN epg_channels c ON c.id = p.epg_channel_id JOIN epg_titles t ON t.id = p.title_id
		ORDER BY c.xmltv_id, p.start_utc, t.text`)
	if err != nil {
		h.t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	sum := sha256.New()
	for rows.Next() {
		var id, title string
		var start, stop, flags int64
		if err := rows.Scan(&id, &start, &stop, &title, &flags); err != nil {
			h.t.Fatal(err)
		}
		_, _ = fmt.Fprintf(sum, "%s|%d|%d|%s|%d\n", id, start, stop, title, flags)
	}
	if err := rows.Err(); err != nil {
		h.t.Fatal(err)
	}
	return hex.EncodeToString(sum.Sum(nil))
}

// impGuide writes an XMLTV file: channels ch-001.invalid and on, each with one programme every
// step from base for hours hours, titles "<prefix> <n>".
type impGuide struct {
	channels int
	base     time.Time
	hours    int
	step     time.Duration
	prefix   string
	offset   string // "+0000" by default; "-" writes no offset
	cut      int    // write only the first cut bytes (0: all)
	skip     func(ch, i int) bool
}

func (g impGuide) bytes() []byte {
	if g.step == 0 {
		g.step = 30 * time.Minute
	}
	if g.offset == "" {
		g.offset = "+0000"
	}
	if g.prefix == "" {
		g.prefix = "Sendung"
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n<tv>\n")
	for c := 1; c <= g.channels; c++ {
		fmt.Fprintf(&b, `<channel id="ch-%03d.invalid"><display-name>Testsender %03d</display-name></channel>`+"\n", c, c)
	}
	stamp := func(t time.Time) string {
		if g.offset == "-" {
			return t.Format("20060102150405")
		}
		return t.Format("20060102150405") + " " + g.offset
	}
	for c := 1; c <= g.channels; c++ {
		n := int(time.Duration(g.hours) * time.Hour / g.step)
		for i := range n {
			if g.skip != nil && g.skip(c, i) {
				continue
			}
			start := g.base.Add(time.Duration(i) * g.step)
			fmt.Fprintf(&b, `<programme channel="ch-%03d.invalid" start="%s" stop="%s"><title>%s %d</title><sub-title>Folge %d</sub-title><category>Test</category></programme>`+"\n",
				c, stamp(start), stamp(start.Add(g.step)), g.prefix, i, i%7)
		}
	}
	b.WriteString("</tv>\n")
	out := []byte(b.String())
	if g.cut > 0 && g.cut < len(out) {
		out = out[:g.cut]
	}
	return out
}

func impJSON(t testing.TB, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
