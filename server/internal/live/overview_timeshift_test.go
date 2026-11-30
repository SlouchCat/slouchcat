package live

import (
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
)

// fakeAdminTimeshift stands for the session buffers (timeshift.Pool) and the location «Timeshift»
// (storage.Manager) of the administration.
type fakeAdminTimeshift struct {
	mu       sync.Mutex
	settings [][2]int64 // every SetSettings: minutes, cap
	stats    timeshift.Stats
	health   string
	since    time.Time
}

func (f *fakeAdminTimeshift) SetSettings(maxMinutes int, capBytes int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.settings = append(f.settings, [2]int64{int64(maxMinutes), capBytes})
}

func (f *fakeAdminTimeshift) Stats() timeshift.Stats {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stats
}

func (f *fakeAdminTimeshift) Health() (string, time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.health, f.since
}

func (f *fakeAdminTimeshift) calls() [][2]int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][2]int64(nil), f.settings...)
}

// TestTimeshiftAdminSettings (stage 4, AK-L-154, LA-15): the stored settings reach the session
// buffers at the start (ApplyTimeshift) and every change of them at once, before updateLiveConfig
// answers; a change of another setting and a refused change do not touch the buffers.
func TestTimeshiftAdminSettings(t *testing.T) {
	db := openDB(t)
	keys, err := secrets.Load(t.TempDir(), discardViewerLog())
	if err != nil {
		t.Fatal(err)
	}
	s, _ := offline(t, 1, db)
	ts := &fakeAdminTimeshift{}
	a := NewAdmin(AdminOptions{Catalog: catalog.New(db, keys, catalog.Options{Logger: discardViewerLog()}), Streams: s, DB: db,
		Timeshift: ts, Storage: ts})
	ctx := t.Context()
	if err := a.ApplyTimeshift(ctx); err != nil {
		t.Fatal(err)
	}
	if got := ts.calls(); len(got) != 1 || got[0] != [2]int64{60, 0} {
		t.Fatalf("at the start: %v, want the factory 60 minutes and the factory cap", got)
	}
	if _, err := a.UpdateConfig(ctx, model.LiveConfigUpdate{TimeshiftMaxMinutes: new(15)}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.UpdateConfig(ctx, model.LiveConfigUpdate{TimeshiftCapBytes: new(int64(2_000_000_000))}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.UpdateConfig(ctx, model.LiveConfigUpdate{GraceSeconds: new(60)}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.UpdateConfig(ctx, model.LiveConfigUpdate{TimeshiftMaxMinutes: new(45)}); err == nil {
		t.Fatal("45 minutes were accepted")
	}
	want := [][2]int64{{60, 0}, {15, 0}, {15, 2_000_000_000}}
	if got := ts.calls(); len(got) != len(want) || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("settings handed to the buffers %v, want %v", got, want)
	}
}

// TestTimeshiftAdminOverview (stage 4, AK-L-201 part, AK-L-155 display part, LA-01): the overview
// counts the bytes of the buffers on the location in use and the running buffers, names the health
// of the location «Timeshift», and a location that is not ready stands in «Braucht Aufmerksamkeit»
// as storage_problem with its health and since when; a ready one does not. Without the session
// buffers (a server without stage 4) nothing of it is reported.
func TestTimeshiftAdminOverview(t *testing.T) {
	db := openDB(t)
	keys, err := secrets.Load(t.TempDir(), discardViewerLog())
	if err != nil {
		t.Fatal(err)
	}
	s, _ := offline(t, 1, db)
	cat := catalog.New(db, keys, catalog.Options{Logger: discardViewerLog()})
	ctx := t.Context()

	plain, err := NewAdmin(AdminOptions{Catalog: cat, Streams: s, DB: db}).Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if plain.TimeshiftBytes != nil || plain.TimeshiftBuffers != nil || plain.TimeshiftStorage != "" {
		t.Fatalf("without stage 4: %v %v %q", plain.TimeshiftBytes, plain.TimeshiftBuffers, plain.TimeshiftStorage)
	}

	since := time.Date(2026, 11, 30, 20, 3, 0, 0, time.UTC)
	ts := &fakeAdminTimeshift{health: model.LiveStorageReady, since: since,
		stats: timeshift.Stats{Bytes: 9_000_000_000, PlaceBytes: 7_000_000_000, Buffers: 3, PlaceBuffers: 2}}
	a := NewAdmin(AdminOptions{Catalog: cat, Streams: s, DB: db, Timeshift: ts, Storage: ts})
	problems := func(o model.LiveOverview) []model.LiveAttention {
		var out []model.LiveAttention
		for _, at := range o.Attention {
			if at.Kind == "storage_problem" {
				out = append(out, at)
			}
		}
		return out
	}
	o, err := a.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if o.TimeshiftBytes == nil || *o.TimeshiftBytes != 7_000_000_000 || o.TimeshiftBuffers == nil || *o.TimeshiftBuffers != 3 ||
		o.TimeshiftStorage != model.LiveStorageReady {
		t.Fatalf("ready: bytes %v, buffers %v, health %q", o.TimeshiftBytes, o.TimeshiftBuffers, o.TimeshiftStorage)
	}
	if p := problems(o); len(p) != 0 {
		t.Fatalf("a ready location in the attention: %+v", p)
	}
	for _, h := range []string{model.LiveStorageLow, model.LiveStorageFull, model.LiveStorageMissing, model.LiveStorageUnwritable} {
		ts.mu.Lock()
		ts.health = h
		ts.mu.Unlock()
		o, err := a.Overview(ctx)
		if err != nil {
			t.Fatal(err)
		}
		p := problems(o)
		if o.TimeshiftStorage != h || len(p) != 1 || p[0].Code != h || !p[0].Since.Equal(since) {
			t.Errorf("%s: health %q, attention %+v", h, o.TimeshiftStorage, p)
		}
	}
}
