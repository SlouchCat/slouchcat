package live

import (
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestEpgLoadOfOneSource is refreshLiveEpgSource (13.2): one programme source loads by itself, also
// one that follows a list; an unknown source is 404, a source of another kind 422 on sourceId.
// Loads of two sources wait side by side, a second press on the same one queues nothing, and
// listLiveEpg shows per source that a load waits or runs. The job fetches only its source.
func TestEpgLoadOfOneSource(t *testing.T) {
	e, _, g, a := guideEnv(t)
	a.set(guideURL, xmltvAround(time.Now()))
	own := e.createList("Programm", guideURL, model.LiveSourceInput{})
	a.set(listAddress, "#EXTM3U url-tvg=\"http://198.51.100.20/epg.xml.gz\"\n#EXTINF:-1 tvg-id=\"eins.de\",Eins\nhttp://198.51.100.7/1.ts\n")
	list := e.createList("Liste", listAddress, model.LiveSourceInput{})
	// The queue comes after the sources: a sync that brings channels in queues every load
	// (20.3.4, TestSyncChosenGroupFollows); here the loads start from nothing.
	q := jobs.NewQueue(e.db.Write, time.Now)
	e.s.o.queue = q
	ov, err := e.s.ListEpg(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var derived int64
	for _, src := range ov.Sources {
		if src.DerivedFrom == list.ID {
			derived = src.ID
		}
		if src.Load != "" {
			t.Fatalf("load before any: %+v", src)
		}
	}
	if derived == 0 {
		t.Fatalf("no programme source of the list: %+v", ov.Sources)
	}

	if err := e.s.RefreshEpgSource(t.Context(), 9999); !isNotFound(err) {
		t.Fatalf("unknown source: %v", err)
	}
	if err := e.s.RefreshEpgSource(t.Context(), list.ID); fieldCode(err) != "sourceId/invalid_value" {
		t.Fatalf("a list: %v", err)
	}
	for _, id := range []int64{own.ID, own.ID, derived} {
		if err := e.s.RefreshEpgSource(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	active, err := q.ListActive(t.Context(), JobEpgLoad)
	if err != nil || len(active) != 2 {
		t.Fatalf("active loads %d (%v), want one per source", len(active), err)
	}
	loadOf := func() map[int64]string {
		t.Helper()
		ov, err := e.s.ListEpg(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		out := map[int64]string{}
		for _, src := range ov.Sources {
			out[src.ID] = src.Load
		}
		return out
	}
	if got := loadOf(); got[own.ID] != "queued" || got[derived] != "queued" {
		t.Fatalf("loads %v, want both queued", got)
	}
	j, err := q.Claim(t.Context(), "w", []string{JobEpgLoad})
	if err != nil || j == nil {
		t.Fatalf("claim: %+v %v", j, err)
	}
	if got := loadOf(); got[own.ID] != "running" || got[derived] != "queued" {
		t.Fatalf("loads %v, want the own one running", got)
	}
	before := g.count()
	if err := e.s.handleEpgLoad(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	if n := g.count() - before; n != 1 {
		t.Fatalf("%d requests to the programme sources, want only the own one", n)
	}
	if src, err := e.s.getSource(t.Context(), own.ID); err != nil || src.LastSync == nil || src.LastSync.Result != model.LiveSyncOK {
		t.Fatalf("own source after its load: %+v %v", src.LastSync, err)
	}
	if src, err := e.s.getSource(t.Context(), derived); err != nil || src.LastSync != nil {
		t.Fatalf("the other source was loaded too: %+v %v", src.LastSync, err)
	}
	if err := q.Complete(t.Context(), "w", j.ID); err != nil {
		t.Fatal(err)
	}
	if got := loadOf(); got[own.ID] != "" || got[derived] != "queued" {
		t.Fatalf("loads after the own one ended %v", got)
	}

	// A load of every source covers each.
	if err := e.s.RefreshEpg(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := loadOf(); got[own.ID] != "queued" {
		t.Fatalf("loads with a load of every source waiting %v", got)
	}
}
