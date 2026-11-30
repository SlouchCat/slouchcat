package catalog

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// testClock is the set clock of the catalogue and its job queue (risk R-8: no sleep).
type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = t
}

// withClock gives the harness a job queue on the set clock c and registers the job types.
func withClock(c *testClock) func(*harness, *Options) {
	return func(h *harness, o *Options) {
		q := jobs.NewQueue(h.db.Write, c.now)
		h.reg = jobs.NewRegistry(q, discardLog())
		o.Queue, o.Now = q, c.now
	}
}

// runJob claims the next refresh job at the set clock and runs it as a worker would; nil when no
// job is due.
func (h *harness) runJob() *jobs.Job {
	h.t.Helper()
	j, err := h.reg.Queue().Claim(h.ctx, "w", []string{JobRefresh})
	if err != nil {
		h.t.Fatal(err)
	}
	if j == nil {
		return nil
	}
	if err := h.svc.handleRefresh(h.ctx, j); err != nil {
		h.t.Fatal(err)
	}
	if err := h.reg.Queue().Complete(h.ctx, "w", j.ID); err != nil {
		h.t.Fatal(err)
	}
	return j
}

func (h *harness) lastRun(sourceID int64) model.LiveImport {
	h.t.Helper()
	runs, err := h.svc.SourceImports(h.ctx, sourceID)
	if err != nil || len(runs) == 0 {
		h.t.Fatalf("runs of source %d: %v", sourceID, err)
	}
	return runs[0]
}

func conflictReason(err error) string {
	var c *model.LiveConflictError
	if errors.As(err, &c) {
		return c.Reason
	}
	return fmt.Sprint(err)
}

// TestNextRefresh: the interval counts from the end of a run; with a minute of the day the runs
// keep their grid in the time zone of the job windows (interpretation B-6).
func TestNextRefresh(t *testing.T) {
	loc := time.FixedZone("UTC+1", 3600)
	at := func(m int64) sql.NullInt64 { return sql.NullInt64{Int64: m, Valid: true} }
	day := func(d, h, m int) time.Time { return time.Date(2026, 11, d, h, m, 0, 0, loc) }
	for _, c := range []struct {
		name    string
		end     time.Time
		minutes int64
		at      sql.NullInt64
		want    time.Time
	}{
		{"6 h", day(30, 10, 17), 360, sql.NullInt64{}, day(30, 16, 17)},
		{"6 h at 06:00", day(30, 6, 1), 360, at(360), day(30, 12, 0)},
		{"6 h at 06:00, long run", day(30, 11, 59), 360, at(360), day(30, 18, 0)},
		{"12 h at 06:00", day(30, 6, 2), 720, at(360), day(30, 18, 0)},
		{"daily at 06:00", day(30, 6, 1), 1440, at(360), time.Date(2026, 12, 1, 6, 0, 0, 0, loc)},
		{"daily at 06:00 by hand before", day(30, 5, 59), 1440, at(360), time.Date(2026, 12, 1, 6, 0, 0, 0, loc)},
		{"daily at 23:30 over midnight", day(30, 23, 31), 1440, at(1410), time.Date(2026, 12, 1, 23, 30, 0, 0, loc)},
		{"weekly at 06:00", day(23, 6, 1), 10080, at(360), day(30, 6, 0)},
		{"90 min at 00:30", day(30, 0, 31), 90, at(30), day(30, 2, 0)},
		{"100 min at 06:00 (no grid)", day(30, 6, 1), 100, at(360), time.Date(2026, 12, 1, 6, 0, 0, 0, loc)},
		{"2000 min at 06:00", day(30, 6, 1), 2000, at(360), time.Date(2026, 12, 2, 6, 0, 0, 0, loc)},
	} {
		if got := nextRefresh(c.end, c.minutes, c.at, loc); !got.Equal(c.want) {
			t.Errorf("%s: %s, want %s", c.name, got.In(loc), c.want)
		}
	}
}

// TestRefreshSettings (LA-03 step 5, contract LiveSourceWrite): a new list by address refreshes
// every 24 hours, Xtream every 12; a file and a single stream only by hand; the bounds are checked;
// 0 and -1 remove interval and time; the guard is always on (interpretation B-4).
func TestRefreshSettings(t *testing.T) {
	clk := &testClock{t: time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)}
	h := newHarness(t, withClock(clk))
	src := h.createURLSource("Liste", h.put("/l.m3u", m3u(streamBase, 3, nil)))
	if src.RefreshEveryMinutes != defaultRefreshURL || src.RefreshAtMinute != nil || !src.GuardIncomplete ||
		!src.NextRefreshAt.Equal(clk.now().Add(24*time.Hour)) {
		t.Errorf("default of a list: %d %v %v %v", src.RefreshEveryMinutes, src.RefreshAtMinute, src.GuardIncomplete, src.NextRefreshAt)
	}
	x, err := h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindXtream), Name: ptr("Panel"), URL: ptr("http://panel.example.invalid/"),
		Username: ptr("u"), Password: ptr("p")})
	if err != nil || x.RefreshEveryMinutes != defaultRefreshXtream {
		t.Errorf("default of Xtream: %d %v", x.RefreshEveryMinutes, err)
	}
	field := func(err error) string {
		var v *model.ValidationError
		if !errors.As(err, &v) || len(v.Fields) == 0 {
			return fmt.Sprint(err)
		}
		return v.Fields[0].Field + ":" + v.Fields[0].Code
	}
	for name, c := range map[string]struct {
		w    model.LiveSourceWrite
		want string
	}{
		"below an hour":   {model.LiveSourceWrite{RefreshEveryMinutes: ptr(59)}, "refreshEveryMinutes:out_of_range"},
		"beyond a week":   {model.LiveSourceWrite{RefreshEveryMinutes: ptr(10081)}, "refreshEveryMinutes:out_of_range"},
		"minute too late": {model.LiveSourceWrite{RefreshAtMinute: ptr(1440)}, "refreshAtMinute:out_of_range"},
		"minute below -1": {model.LiveSourceWrite{RefreshAtMinute: ptr(-2)}, "refreshAtMinute:out_of_range"},
	} {
		if _, err := h.svc.UpdateSource(h.ctx, src.ID, c.w, nil); field(err) != c.want {
			t.Errorf("%s: %s, want %s", name, field(err), c.want)
		}
	}
	single, err := h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindSingle), Name: ptr("Einzeln"), URL: ptr(streamBase + "/1.ts")})
	if err != nil || single.RefreshEveryMinutes != 0 || !single.NextRefreshAt.IsZero() {
		t.Fatalf("single stream: %+v %v", single.RefreshEveryMinutes, err)
	}
	if _, err := h.svc.UpdateSource(h.ctx, single.ID, model.LiveSourceWrite{RefreshEveryMinutes: ptr(60)}, nil); field(err) != "refreshEveryMinutes:invalid" {
		t.Errorf("interval of a single stream: %s", field(err))
	}
	// Six hours at 06:00 counted from the last run, then only by hand again.
	h.runImport(src.ID)
	got, err := h.svc.UpdateSource(h.ctx, src.ID, model.LiveSourceWrite{RefreshEveryMinutes: ptr(360), RefreshAtMinute: ptr(360)}, nil)
	if err != nil || got.RefreshEveryMinutes != 360 || got.RefreshAtMinute == nil || *got.RefreshAtMinute != 360 ||
		!got.NextRefreshAt.Equal(nextRefresh(clk.now(), 360, sql.NullInt64{Int64: 360, Valid: true}, time.Local)) {
		t.Errorf("6 h at 06:00: %+v %v", got, err)
	}
	got, err = h.svc.UpdateSource(h.ctx, src.ID, model.LiveSourceWrite{RefreshEveryMinutes: ptr(0), RefreshAtMinute: ptr(-1)}, nil)
	if err != nil || got.RefreshEveryMinutes != 0 || got.RefreshAtMinute != nil || !got.NextRefreshAt.IsZero() {
		t.Errorf("by hand only: %+v %v", got, err)
	}
	if n := h.count(`SELECT count(*) FROM live_sources WHERE id = ? AND refresh_minutes IS NULL AND next_refresh_at IS NULL`, src.ID); n != 1 {
		t.Error("by hand only left an interval or a next run")
	}
	h.runImport(src.ID)
	if n := h.count(`SELECT count(*) FROM live_sources WHERE id = ? AND next_refresh_at IS NULL`, src.ID); n != 1 {
		t.Error("a run of a source by hand only set a next run")
	}
}

// TestScheduledRefresh (AK-L-046, schedule part): a source refreshing every 6 hours runs as a job
// of the existing job system, queued by the planner livetv.sources.poll; it starts not earlier
// than the interval after the end of the last run and at most a minute later; by hand and on
// schedule at once give one run; a planned refresh that is no longer due does nothing.
func TestScheduledRefresh(t *testing.T) {
	t0 := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	clk := &testClock{t: t0}
	h := newHarness(t, withClock(clk))
	q := h.reg.Queue()
	sched := jobs.NewScheduler(q, h.reg, discardLog())
	if err := sched.Start(h.ctx); err != nil {
		t.Fatal(err)
	}
	if typ, ok := h.reg.Lookup(JobPoll); !ok || typ.Group != "livetv" || !typ.Scheduled() {
		t.Fatalf("job type %s: %+v", JobPoll, typ)
	}
	src, err := h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("Liste"),
		URL: ptr(h.put("/l.m3u", m3u(streamBase, 5, nil))), RefreshEveryMinutes: ptr(360)})
	if err != nil {
		t.Fatal(err)
	}
	if j := h.runJob(); j == nil || h.lastRun(src.ID).Trigger != "create" {
		t.Fatalf("first import: %+v", j)
	}
	due := t0.Add(6 * time.Hour)
	tick := func(at time.Time) {
		t.Helper()
		clk.set(at)
		if err := sched.Tick(h.ctx); err != nil {
			t.Fatal(err)
		}
	}
	queued := func() int {
		return h.count(`SELECT count(*) FROM jobs WHERE type = ? AND state = 'queued'`, JobRefresh)
	}
	tick(t0.Add(time.Minute))
	if n := queued(); n != 0 {
		t.Fatalf("%d refreshes queued long before the interval", n)
	}
	tick(due.Add(-5 * time.Minute))
	if n := queued(); n != 1 {
		t.Fatalf("%d refreshes queued shortly before the interval", n)
	}
	clk.set(due.Add(-time.Second))
	if h.runJob() != nil {
		t.Fatal("the refresh started before the interval")
	}
	// A further run of the planner queues no second refresh.
	if _, err := h.svc.runPoll(h.ctx, q, pollPriority); err != nil {
		t.Fatal(err)
	}
	if n := queued(); n != 1 {
		t.Errorf("%d queued refreshes after a second tick", n)
	}
	clk.set(due)
	j := h.runJob()
	if j == nil {
		t.Fatal("the refresh did not start when due")
	}
	run := h.lastRun(src.ID)
	if run.Trigger != "schedule" || run.StartedAt.Before(due) || run.StartedAt.After(due.Add(time.Minute)) {
		t.Errorf("scheduled run: %+v (due %s)", run, due)
	}
	if got, err := q.Get(h.ctx, j.ID); err != nil || got.Type != JobRefresh || got.State != jobs.StateDone {
		t.Errorf("the run as job: %+v %v", got, err)
	}
	// By hand while the planner's refresh waits: one job, run at once as manual.
	next := due.Add(6 * time.Hour)
	tick(next.Add(-3 * time.Minute))
	waiting, err := q.ListActive(h.ctx, JobRefresh)
	if err != nil || len(waiting) != 1 || !waiting[0].RunAfter.Equal(next) {
		t.Fatalf("planned refresh: %+v %v", waiting, err)
	}
	id, err := h.svc.RefreshSource(h.ctx, src.ID)
	if err != nil || id != waiting[0].ID || queued() != 1 {
		t.Fatalf("refresh by hand: %d (planned %d) %v, %d queued", id, waiting[0].ID, err, queued())
	}
	if h.runJob() == nil || h.lastRun(src.ID).Trigger != "manual" {
		t.Fatalf("the refresh by hand did not run at once: %+v", h.lastRun(src.ID))
	}
	clk.set(next)
	if _, err := h.svc.runPoll(h.ctx, q, pollPriority); err != nil {
		t.Fatal(err)
	}
	if n := queued(); n != 0 {
		t.Errorf("%d refreshes queued after the run by hand moved the next one", n)
	}
	// A planned refresh that is no longer due (the interval was removed) does nothing.
	runs := h.count(`SELECT count(*) FROM live_source_imports WHERE source_id = ?`, src.ID)
	payload, _ := json.Marshal(refreshPayload{SourceID: src.ID, Trigger: triggerSchedule})
	if _, err := q.Enqueue(h.ctx, jobs.NewJob{Type: JobRefresh, IdempotencyKey: refreshKey(src.ID), Payload: payload, MaxAttempts: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.UpdateSource(h.ctx, src.ID, model.LiveSourceWrite{RefreshEveryMinutes: ptr(0)}, nil); err != nil {
		t.Fatal(err)
	}
	if h.runJob() == nil || h.count(`SELECT count(*) FROM live_source_imports WHERE source_id = ?`, src.ID) != runs {
		t.Error("a refresh that is no longer due ran")
	}
}

// TestHeldListChangesNothing (U-7, LTV-018.22, 07 7.3 step 3; checklist (9)): a list that lost
// 61 % of its streams or renames more than 10 % of the stage 1 hits is held: nothing applied, no
// channel hidden, the source held. A faulty list afterwards keeps the state too and discards the
// held list; «trotzdem übernehmen» applies exactly the list the newest held run read, as a run
// apply_held, and refuses an older run, a run that is not held and changed rules.
func TestHeldListChangesNothing(t *testing.T) {
	h := newHarness(t, withQueue)
	src := h.createURLSource("Liste", h.put("/l.m3u", m3u(streamBase, 100, nil)))
	h.exec(`DELETE FROM jobs`) // the first import of the new source runs here, not as a job
	if im := h.runImport(src.ID); im.Outcome != "ok" || im.Counts["new"] != 100 {
		t.Fatalf("first import: %+v", im)
	}
	hash := h.tableHash()
	short := m3u(streamBase, 39, nil)
	h.put("/l.m3u", short)
	held1 := h.runImport(src.ID)
	if held1.Outcome != "held" || held1.HeldReason == nil || *held1.HeldReason != (model.LiveHeldReason{Kind: heldMissing, Before: 100, After: 39}) {
		t.Fatalf("61 %% fewer: %+v %+v", held1, held1.HeldReason)
	}
	if h.tableHash() != hash || h.count(`SELECT count(*) FROM live_channels WHERE missing_since IS NOT NULL`) != 0 {
		t.Error("a held list changed channels")
	}
	if s, _ := h.svc.Source(h.ctx, src.ID); s.ImportState != "held" || s.ImportError != "" {
		t.Errorf("source after a held run: %s %q", s.ImportState, s.ImportError)
	}
	if page, err := h.svc.ImportItems(h.ctx, held1.ID, model.LiveImportItemQuery{Kinds: []string{itemMissing}}); err != nil || page.Total != 61 {
		t.Errorf("items of the held run: %d %v", page.Total, err)
	}
	raw, err := os.ReadFile(filepath.Join(h.cache, "live", "held", heldFile(src.ID)))
	if err != nil || !strings.HasPrefix(string(raw), "v2:") || strings.Contains(string(raw), "stream.example.invalid") {
		t.Errorf("held list not sealed: %v %.40s", err, raw)
	}
	// A faulty list keeps the state (checklist (9)) and, as a new run, discards the held list (B-8).
	h.put("/l.m3u", "<!DOCTYPE html><html><body>Login</body></html>")
	if im := h.runImport(src.ID); im.Outcome != "failed" || im.Error != codeNotAPlaylist || h.tableHash() != hash {
		t.Errorf("faulty list after a held one: %+v", im)
	}
	if _, err := h.svc.ApplyHeldImport(h.ctx, held1.ID); conflictReason(err) != model.LiveConflictNotHeld {
		t.Errorf("held run before a newer run: %v", err)
	}
	h.put("/l.m3u", short)
	held2 := h.runImport(src.ID)
	if held2.Outcome != "held" {
		t.Fatalf("held again: %+v", held2)
	}
	a, err := h.svc.ApplyHeldImport(h.ctx, held2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := h.svc.ApplyHeldImport(h.ctx, held2.ID); err != nil || a != b {
		t.Errorf("two calls: jobs %d and %d (%v)", a, b, err)
	}
	// The list changes before the job runs: the job applies the list the held run read.
	h.put("/l.m3u", m3u(streamBase, 100, nil))
	if h.runJob() == nil {
		t.Fatal("no apply job")
	}
	applied := h.lastRun(src.ID)
	if applied.Trigger != triggerApplyHeld || applied.Outcome != "ok" || applied.Counts["missing"] != 61 {
		t.Fatalf("apply_held: %+v", applied)
	}
	if n := h.count(`SELECT count(*) FROM live_channels WHERE missing_since IS NOT NULL`); n != 61 {
		t.Errorf("%d channels missing after apply_held, want 61", n)
	}
	if _, err := h.svc.ApplyHeldImport(h.ctx, held2.ID); conflictReason(err) != model.LiveConflictNotHeld {
		t.Errorf("a held run applied twice: %v", err)
	}
	if _, err := h.svc.ApplyHeldImport(h.ctx, applied.ID); conflictReason(err) != model.LiveConflictNotHeld {
		t.Errorf("a run that is not held: %v", err)
	}
	if _, err := h.svc.ApplyHeldImport(h.ctx, 999999); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown run: %v", err)
	}
	// The same state: the next fetch of the list that was applied is unchanged.
	h.put("/l.m3u", short)
	if im := h.runImport(src.ID); im.Outcome != "unchanged" {
		t.Errorf("list of apply_held read again: %+v", im)
	}
	// Renames: more than 10 % of the stage 1 hits are held, 10 % are applied.
	full := m3u(streamBase, 100, nil)
	h.put("/l.m3u", full)
	if im := h.runImport(src.ID); im.Outcome != "ok" {
		t.Fatalf("full list again: %+v", im)
	}
	renamed := func(n int) string {
		return m3u(streamBase, 100, func(i int, name, _, _ *string) bool {
			if i <= n {
				*name = fmt.Sprintf("Neu %03d", i)
			}
			return true
		})
	}
	hash = h.tableHash()
	h.put("/l.m3u", renamed(11))
	held3 := h.runImport(src.ID)
	if held3.Outcome != "held" || held3.HeldReason == nil || *held3.HeldReason != (model.LiveHeldReason{Kind: heldRenamed, Before: 100, After: 11}) {
		t.Fatalf("11 %% renamed: %+v %+v", held3, held3.HeldReason)
	}
	if h.tableHash() != hash {
		t.Error("a list held for renames changed channels")
	}
	// Changed rules between the hold and «trotzdem übernehmen»: 409 changed.
	if _, err := h.svc.UpdateSource(h.ctx, src.ID, model.LiveSourceWrite{Origins: &[]string{"https://cdn.example.invalid"}}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.ApplyHeldImport(h.ctx, held3.ID); conflictReason(err) != model.LiveConflictChanged {
		t.Errorf("held run after a change of the rules: %v", err)
	}
	h.put("/l.m3u", renamed(10))
	if im := h.runImport(src.ID); im.Outcome != "ok" || im.Counts["changed"] != 10 {
		t.Errorf("10 %% renamed: %+v", im)
	}
	// While an import runs, the held run waits.
	h.put("/l.m3u", short)
	held4 := h.runImport(src.ID)
	h.exec(`UPDATE live_sources SET import_state = 'running' WHERE id = ?`, src.ID)
	if _, err := h.svc.ApplyHeldImport(h.ctx, held4.ID); !errors.Is(err, model.ErrLiveImportRunning) {
		t.Errorf("held run during an import: %v", err)
	}
}

// TestHeldPreview: applying a preview is held by the same guard (07 7.3 step 3 holds every run).
func TestHeldPreview(t *testing.T) {
	h := newHarness(t, withQueue)
	src := h.createURLSource("Liste", h.put("/l.m3u", m3u(streamBase, 30, nil)))
	h.exec(`DELETE FROM jobs`)
	h.runImport(src.ID)
	hash := h.tableHash()
	h.put("/l.m3u", m3u(streamBase, 10, nil))
	h.svc.lastTest = time.Time{}
	test, err := h.svc.TestSource(h.ctx, src.ID, model.LiveSourceWrite{})
	if err != nil || test.PreviewImportID == 0 {
		t.Fatalf("test: %+v %v", test, err)
	}
	if _, err := h.svc.UpdateSource(h.ctx, src.ID, model.LiveSourceWrite{PreviewImportID: &test.PreviewImportID}, nil); err != nil {
		t.Fatal(err)
	}
	run := h.lastRun(src.ID)
	if run.Outcome != "held" || run.HeldReason == nil || run.HeldReason.Kind != heldMissing || h.tableHash() != hash {
		t.Fatalf("preview with 2/3 missing: %+v", run)
	}
	if _, err := h.svc.ApplyHeldImport(h.ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	if h.runJob() == nil || h.lastRun(src.ID).Outcome != "ok" || h.count(`SELECT count(*) FROM live_channels WHERE missing_since IS NOT NULL`) != 20 {
		t.Errorf("held preview applied: %+v", h.lastRun(src.ID))
	}
}

// TestApplyHeldAfterAnotherRun: a run that ends between the check of the held list and the start
// of apply_held makes the take-over a conflict not_held without a run of its own: no failed run
// «interrupted», the state of the source stays that of the run in between (review of stage 1b,
// finding 5).
func TestApplyHeldAfterAnotherRun(t *testing.T) {
	h := newHarness(t, withQueue)
	full := m3u(streamBase, 100, nil)
	src := h.createURLSource("Liste", h.put("/l.m3u", full))
	h.exec(`DELETE FROM jobs`)
	h.runImport(src.ID)
	h.put("/l.m3u", m3u(streamBase, 39, nil))
	held := h.runImport(src.ID)
	if held.Outcome != "held" {
		t.Fatalf("not held: %+v", held)
	}
	var between model.LiveImport
	h.svc.beforeHeldStart = func() {
		h.put("/l.m3u", full)
		between = h.runImport(src.ID)
	}
	if _, err := h.svc.applyHeld(h.ctx, src.ID, held.ID); conflictReason(err) != model.LiveConflictNotHeld {
		t.Fatalf("apply_held after another run: %v", err)
	}
	if last := h.lastRun(src.ID); last.ID != between.ID || between.Outcome == "failed" {
		t.Errorf("newest run %+v, the run in between %+v", last, between)
	}
	if n := h.count(`SELECT count(*) FROM live_source_imports WHERE source_id = ? AND trigger = ?`, src.ID, triggerApplyHeld); n != 0 {
		t.Errorf("%d runs apply_held", n)
	}
	if s, _ := h.svc.Source(h.ctx, src.ID); s.ImportState != between.Outcome || s.ImportError != "" {
		t.Errorf("source %s %q, want %s", s.ImportState, s.ImportError, between.Outcome)
	}
}

// TestShorterIntervalPullsForward: a refresh of the planner that waits for a later time is brought
// forward when the source is due sooner, and saving an interval whose next run is due queues the
// refresh at once instead of at the next run of the planner (review of stage 1b, finding 6).
func TestShorterIntervalPullsForward(t *testing.T) {
	t0 := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	clk := &testClock{t: t0}
	h := newHarness(t, withClock(clk))
	q := h.reg.Queue()
	src := h.createURLSource("Liste", h.put("/l.m3u", m3u(streamBase, 3, nil)))
	h.exec(`DELETE FROM jobs`)
	h.runImport(src.ID)
	waiting := func() []jobs.Job {
		t.Helper()
		js, err := q.ListActive(h.ctx, JobRefresh)
		if err != nil {
			t.Fatal(err)
		}
		return js
	}

	// Queued for the end of the look-ahead, then due a minute after now.
	due := t0.Add(24 * time.Hour)
	clk.set(due.Add(-pollAhead + time.Second))
	if _, err := h.svc.runPoll(h.ctx, q, pollPriority); err != nil {
		t.Fatal(err)
	}
	if js := waiting(); len(js) != 1 || !js[0].RunAfter.Equal(due) {
		t.Fatalf("planned %+v", js)
	}
	sooner := clk.now().Add(time.Minute)
	h.exec(`UPDATE live_sources SET next_refresh_at = ? WHERE id = ?`, sooner.UnixMilli(), src.ID)
	if _, err := h.svc.runPoll(h.ctx, q, pollPriority); err != nil {
		t.Fatal(err)
	}
	if js := waiting(); len(js) != 1 || !js[0].RunAfter.Equal(sooner) {
		t.Errorf("after the source was due sooner: %+v, want %s", js, sooner)
	}

	// An interval of an hour saved three hours after the last run: due at once.
	h.exec(`DELETE FROM jobs`)
	clk.set(t0.Add(3 * time.Hour))
	if _, err := h.svc.UpdateSource(h.ctx, src.ID, model.LiveSourceWrite{RefreshEveryMinutes: ptr(60)}, nil); err != nil {
		t.Fatal(err)
	}
	if js := waiting(); len(js) != 1 || js[0].RunAfter.After(clk.now()) {
		t.Fatalf("after saving a due interval: %+v", js)
	}
	if h.runJob() == nil || h.lastRun(src.ID).Trigger != triggerSchedule {
		t.Errorf("the due refresh did not run: %+v", h.lastRun(src.ID))
	}
}
