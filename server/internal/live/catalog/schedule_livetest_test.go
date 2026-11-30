//go:build livetest

package catalog

import (
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestSimulatorShrunkListHeld (U-7 against the simulator, AK-L-046 test plan): the simulator cuts
// its list by 90 % on command; the run is held and hides no channel; «Liste trotzdem so
// übernehmen» applies that list as a job of the job system.
func TestSimulatorShrunkListHeld(t *testing.T) {
	h, sim, _ := simHarness(t)
	q := jobs.NewQueue(h.db.Write, nil)
	h.reg = jobs.NewRegistry(q, discardLog())
	h.svc.queue = q
	h.svc.RegisterJobs(h.reg)
	sim.SetList("main", livetest.CorpusValid1000)
	src, err := h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("Simulator"), URL: ptr(sim.URL("/m3u/main.m3u"))})
	if err != nil {
		t.Fatal(err)
	}
	if h.runJob() == nil {
		t.Fatal("no first import")
	}
	full := livetest.CorpusEntries(1000)
	if im := h.lastRun(src.ID); im.Outcome != "ok" || im.Counts["new"] != full {
		t.Fatalf("first import: %+v", im)
	}
	hash := h.tableHash()
	sim.SetList("main", livetest.CorpusShrunk)
	if _, err := h.svc.RefreshSource(h.ctx, src.ID); err != nil {
		t.Fatal(err)
	}
	h.runJob()
	held := h.lastRun(src.ID)
	short := livetest.CorpusEntries(100)
	if held.Outcome != "held" || held.HeldReason == nil || held.HeldReason.Kind != heldMissing || held.HeldReason.Before != full {
		t.Fatalf("shrunk list: %+v %+v", held, held.HeldReason)
	}
	if h.tableHash() != hash || h.count(`SELECT count(*) FROM live_channels WHERE missing_since IS NOT NULL`) != 0 {
		t.Error("the held list hid channels")
	}
	if _, err := h.svc.ApplyHeldImport(h.ctx, held.ID); err != nil {
		t.Fatal(err)
	}
	sim.SetList("main", livetest.CorpusValid1000) // the job applies what the held run read
	h.runJob()
	applied := h.lastRun(src.ID)
	if applied.Trigger != triggerApplyHeld || applied.Outcome != "ok" {
		t.Fatalf("apply_held: %+v", applied)
	}
	if n := h.count(`SELECT count(*) FROM live_channels WHERE missing_since IS NOT NULL`); n != full-short {
		t.Errorf("%d channels missing, want %d", n, full-short)
	}
}
