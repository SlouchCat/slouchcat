package live

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
)

// healthEntry is one source entry of a channel in TestChannelHealthEveryCombination.
type healthEntry struct {
	source  string // on, off, v0 (the placeholder of a backup without secrets), key (another key)
	state   string
	missing bool
	noValue bool // the address of the entry itself is the placeholder
}

// counts is the rule as the test knows it: an entry that is present, of a source that is turned on
// and whose access is there.
func (e healthEntry) counts() bool { return !e.missing && !e.noValue && e.source == "on" }

// connects: the server connects to an entry that counts and is not barred by its state.
func (e healthEntry) connects() bool {
	return e.counts() && slices.Contains([]string{"ok", "unknown", "failing"}, e.state)
}

// healthWant is what every place shows for a channel.
type healthWant struct {
	viewer  string
	blocked int // entries that count and wait for a confirmation
	start   int // the index of the entry a start connects to, -1 for none
}

func wantHealth(es []healthEntry) healthWant {
	w := healthWant{viewer: "unknown", start: slices.IndexFunc(es, healthEntry.connects)}
	counted, present, on := 0, 0, 0
	for _, e := range es {
		if !e.missing {
			present++
			if e.source != "off" {
				on++
			}
		}
		if e.counts() {
			counted++
			if e.state == model.LiveStreamBlocked {
				w.blocked++
			}
		}
	}
	switch {
	case present > 0 && on == 0:
		// Contract 1.54.0 (Z-7a): every present entry belongs to a source that is off.
		w.viewer = "source_off"
	case w.start >= 0 && es[w.start].state == "ok":
		w.viewer = "ok"
	case w.start >= 0 && es[w.start].state == "failing":
		w.viewer = "disturbed"
	case w.start >= 0 || counted == 0:
	case w.blocked == counted:
		w.viewer = "not_permitted"
	default:
		w.viewer = "disturbed" // what is left is encrypted or not supported
	}
	return w
}

// healthReceiver runs at once and connects nowhere.
type healthReceiver struct{ o ingest.Options }

func (healthReceiver) Site() string { return "" }
func (r healthReceiver) Run(ctx context.Context, _ *hub.Hub) error {
	r.o.Events.Connect()
	r.o.Events.FirstByte()
	r.o.Events.Running()
	<-ctx.Done()
	return &ingest.Error{Code: ingest.CodeStopped}
}

// TestChannelHealthEveryCombination (second review of stage 3, finding 7): one rule says which
// entries of a channel are usable, for SQL, Go and the resolver. Every channel with no, one or two
// entries, each in every state, of a source that is on, off or without its access, present or
// missing (since contract 1.54.0 with source_off when every present entry is of a source that is
// off): the list and the channel of the viewers, the row, the filter, the counts and the detail of
// the administration, the counts of the source and of the overview, and what a start of the channel
// does all agree. A start connects to an entry exactly when the viewers may expect one, and ends with
// live_channel_not_permitted exactly when they see not_permitted. Its own database and service, no
// real waits: it runs in parallel beside the other tests of the package.
func TestChannelHealthEveryCombination(t *testing.T) {
	t.Parallel()
	db := openDB(t)
	keys, err := secrets.Load(t.TempDir(), discardViewerLog())
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	tx, err := db.Write.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	seal := func(table string, id int64, v string) string {
		t.Helper()
		s, err := keys.EncryptBound(v, secrets.Binding{Table: table, Column: "url_enc", Row: id})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	sources := map[string]int64{"on": 1, "off": 2, "v0": 3, "key": 4}
	for name, id := range sources {
		value := seal("live_sources", id, "http://liste.invalid/l.m3u")
		switch name {
		case "v0":
			value = "v0:"
		case "key":
			value = "v1:x"
		}
		exec(`INSERT INTO live_sources (id, kind, name, url_enc, enabled, created_at, updated_at) VALUES (?, 'm3u_url', ?, ?, ?, 0, 0)`,
			id, "Q-"+name, value, name != "off")
	}

	var variants []healthEntry
	for _, state := range []string{"ok", "unknown", "failing", "drm", "encrypted", "unsupported", model.LiveStreamBlocked} {
		variants = append(variants, healthEntry{source: "on", state: state}, healthEntry{source: "off", state: state},
			healthEntry{source: "on", state: state, missing: true})
	}
	for _, state := range []string{"ok", model.LiveStreamBlocked} {
		variants = append(variants, healthEntry{source: "v0", state: state}, healthEntry{source: "key", state: state},
			healthEntry{source: "on", state: state, noValue: true})
	}
	channels := map[int64][]healthEntry{1: nil}
	add := func(es ...healthEntry) { channels[int64(len(channels)+1)] = es }
	for _, a := range variants {
		add(a)
		for _, b := range variants {
			add(a, b)
		}
	}
	for id, es := range channels {
		exec(`INSERT INTO live_channels (id, name, name_norm, sort_key, number, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 0, 0)`,
			id, fmt.Sprintf("S%04d", id), fmt.Sprintf("s%04d", id), fmt.Sprintf("s%04d", id), id)
		for i, e := range es {
			stream := id*10 + int64(i)
			value := seal("live_channel_streams", stream, fmt.Sprintf("http://sender.invalid/%d.ts", stream))
			if e.noValue {
				value = "v0:"
			}
			var missing any
			if e.missing {
				missing = 1
			}
			exec(`INSERT INTO live_channel_streams (id, channel_id, source_id, rank, name_in_source, name_key, scheme, site, url_enc,
				state, state_since, seen_at, missing_since, created_at, updated_at)
				VALUES (?, ?, ?, ?, 'n', 'n', 'http', 'http://sender.invalid:80', ?, ?, 5000, 1, ?, 1, 1)`,
				stream, id, sources[e.source], i+1, value, e.state, missing)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	cat := catalog.New(db, keys, catalog.Options{CacheDir: t.TempDir(), Logger: discardViewerLog(), LocalTarget: func(string) bool { return false }})
	viewer := NewViewer(db, NewRights(discardViewerLog()), cat, discardViewerLog())
	svc := New(Options{Resolver: NewCatalogResolver(cat, db), Logger: slog.New(slog.DiscardHandler),
		newReceiver: func(_ *ingest.Client, _ ingest.Target, o ingest.Options) (ingest.Receiver, error) {
			return healthReceiver{o}, nil
		}})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = svc.Shutdown(ctx)
	})

	list, err := viewer.entries(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int64]string{}
	for _, c := range list {
		seen[c.ID] = c.State
	}
	rows := map[int64]model.AdminLiveChannelRow{}
	byStatus := map[string]int{}
	for off := 0; off < len(channels); off += 500 {
		page, err := cat.AdminChannels(ctx, model.AdminLiveChannelQuery{Offset: off, Limit: 500})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range page.Items {
			rows[r.ID] = r
		}
		byStatus = page.ByStatus
	}
	adminOf := map[string]string{"ok": "available", "unknown": "available", "disturbed": "disturbed", "not_permitted": "not_permitted",
		"source_off": "source_off"}

	failures := 0
	fail := func(id int64, format string, args ...any) {
		if failures++; failures <= 20 {
			t.Errorf("%+v: %s", channels[id], fmt.Sprintf(format, args...))
		}
	}
	notPermitted, perSource, statuses := 0, map[int64]int{}, map[string]int{}
	for id, es := range channels {
		w := wantHealth(es)
		status := adminOf[w.viewer]
		if len(es) == 0 {
			status = "no_source"
		}
		statuses[status]++
		if w.viewer == "not_permitted" {
			notPermitted++
			per := map[int64]bool{}
			for _, e := range es {
				if e.counts() {
					per[sources[e.source]] = true
				}
			}
			for s := range per {
				perSource[s]++
			}
		}
		one, err := viewer.oneChannel(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if seen[id] != w.viewer || one.State != w.viewer {
			fail(id, "viewers see %s in the list and %s alone, want %s", seen[id], one.State, w.viewer)
		}
		active := ""
		if w.start >= 0 {
			active = "Q-" + es[w.start].source
		}
		if r := rows[id]; r.Status != status || r.NotPermittedStreams != w.blocked || (w.viewer != "disturbed" && r.ActiveSourceName != active) {
			fail(id, "the row is %s with %d blocked and source %q, want %s, %d, %q", r.Status, r.NotPermittedStreams, r.ActiveSourceName,
				status, w.blocked, active)
		}
		d, err := cat.AdminChannel(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if d.Status != status || d.State != w.viewer {
			fail(id, "the detail is %s and %s, want %s and %s", d.Status, d.State, status, w.viewer)
		}

		h, err := svc.Acquire(ctx, id, "v")
		if err != nil {
			t.Fatal(err)
		}
		select {
		case <-h.Ready():
			svc.mu.Lock()
			got := h.st.cur.StreamID
			svc.mu.Unlock()
			if w.start < 0 || got != id*10+int64(w.start) {
				fail(id, "a start connects to entry %d, want index %d", got, w.start)
			}
		case <-h.Done():
			want := CodeUnavailable
			if w.viewer == "not_permitted" {
				want = CodeNotPermitted
			}
			if code := codeOfErr(h.Err()); w.start >= 0 || code != want {
				fail(id, "a start ends with %s, want %s or entry index %d", code, want, w.start)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%+v: the start does not end", es)
		}
		h.Release(EndOther)
	}
	if failures > 20 {
		t.Errorf("%d differences in all", failures)
	}

	if statuses["source_off"] == 0 || statuses["not_permitted"] == 0 {
		t.Errorf("statuses %v: the combinations miss source_off or not_permitted", statuses)
	}
	for status, n := range statuses {
		p, err := cat.AdminChannels(ctx, model.AdminLiveChannelQuery{Statuses: []string{status}})
		if err != nil {
			t.Fatal(err)
		}
		if p.Total != n || byStatus[status] != n {
			t.Errorf("filter %s finds %d and the count is %d, want %d", status, p.Total, byStatus[status], n)
		}
	}
	for name, id := range sources {
		src, err := cat.Source(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if src.NotPermitted != perSource[id] {
			t.Errorf("source %s: %d channels not permitted, want %d", name, src.NotPermitted, perSource[id])
		}
	}
	o, err := NewAdmin(AdminOptions{Catalog: cat, Streams: svc, DB: db}).Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if o.NotPermitted == nil || *o.NotPermitted != notPermitted || notPermitted == 0 {
		t.Errorf("overview: %v channels not permitted, want %s", o.NotPermitted, strconv.Itoa(notPermitted))
	}
	t.Log(strings.TrimSpace(fmt.Sprintf("%d channels, %d not permitted, %d source_off", len(channels), notPermitted, statuses["source_off"])))
}
