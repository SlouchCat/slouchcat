package epg

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// impChannelStarts are the starts of the programmes of one EPG channel in one statement: one
// snapshot of epg.db, as a page of the guide reads it.
func (h *impHarness) impChannelStarts(xmltvID string) string {
	return strings.Join(h.impStrings(`SELECT p.start_utc FROM epg_programmes p JOIN epg_channels c ON c.id = p.epg_channel_id
		WHERE c.xmltv_id = ? ORDER BY p.start_utc`, xmltvID), ",")
}

// impStrings reads one column of a query of epg.db as text.
func (h *impHarness) impStrings(q string, args ...any) []string {
	rows, err := h.svc.epg.Read.QueryContext(h.ctx, q, args...)
	if err != nil {
		h.t.Error(err)
		return nil
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			h.t.Error(err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		h.t.Error(err)
	}
	return out
}

// TestImpReadersSeeOldOrNew (AK-L-023): 1'000 reads of the programmes of a channel while an import
// swaps in a file whose times moved: every read sees the old or the new state of the channel,
// never a mix; the new time is there after the run.
func TestImpReadersSeeOldOrNew(t *testing.T) {
	h := newImpHarness(t)
	g := impGuide{channels: 30, base: impNow.Add(-time.Hour), hours: 72, step: 20 * time.Minute}
	id := h.urlSource("Programm", h.put("/g.xml", g.bytes()))
	for c := 1; c <= 30; c++ {
		h.channel(fmt.Sprintf("K%d", c), id, fmt.Sprintf("ch-%03d.invalid", c))
	}
	h.importNow(id, payload{Trigger: triggerManual})
	watch := []string{"ch-001.invalid", "ch-015.invalid", "ch-030.invalid"}
	old := map[string]string{}
	for _, x := range watch {
		old[x] = h.impChannelStarts(x)
	}
	g.base = g.base.Add(5 * time.Minute) // the time of every programme changes
	h.put("/g.xml", g.bytes())
	h.svc.o.Pause = time.Millisecond
	var reads atomic.Int64
	seen := map[string][]string{}
	var mu sync.Mutex
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-done:
				if reads.Load() >= 1000 {
					return
				}
			default:
			}
			x := watch[i%len(watch)]
			v := h.impChannelStarts(x)
			mu.Lock()
			seen[x] = append(seen[x], v)
			mu.Unlock()
			reads.Add(1)
		}
	}()
	h.importNow(id, payload{Trigger: triggerManual})
	close(done)
	wg.Wait()
	if r := h.lastRun(id); r.Outcome != outcomeOK {
		t.Fatalf("run %+v", r)
	}
	mixed := 0
	for _, x := range watch {
		now := h.impChannelStarts(x)
		if now == old[x] {
			t.Errorf("%s: the new times are not there", x)
		}
		for _, v := range seen[x] {
			if v != old[x] && v != now {
				mixed++
			}
		}
	}
	if mixed > 0 || reads.Load() < 1000 {
		t.Errorf("%d of %d reads saw a mix", mixed, reads.Load())
	}
}

// TestImpRestartIdempotent (AK-L-116, 09 3.6): a stop while the stage fills leaves the old state,
// the start ends the run «interrupted» and empties the stage, the job runs again and ends ok; a
// stop during the swap leaves every channel old or new, and the run again gives the same result
// as a run without a stop.
func TestImpRestartIdempotent(t *testing.T) {
	h := newImpHarness(t)
	g := impGuide{channels: 6, base: impNow.Add(-time.Hour), hours: 72, step: 15 * time.Minute}
	id := h.urlSource("Programm", h.put("/g.xml", g.bytes()))
	for c := 1; c <= 6; c++ {
		h.channel(fmt.Sprintf("K%d", c), id, fmt.Sprintf("ch-%03d.invalid", c))
	}
	h.importNow(id, payload{Trigger: triggerManual})
	hash := h.programmeHash()

	// A stop while the stage fills: the state the process left behind.
	h.exec(`UPDATE live_epg_sources SET state = 'running' WHERE id = ?`, id)
	h.exec(`INSERT INTO live_epg_imports (source_id, started_at, outcome) VALUES (?, ?, 'running')`, id, h.clock().UnixMilli())
	if _, err := h.svc.epg.Write.ExecContext(h.ctx, `INSERT INTO epg_stage (source_id, epg_channel_id, start_utc, flags, title, title_norm, is_new, is_rerun)
		VALUES (?, 1, 1, 0, 'Halb', 'halb', 0, 0)`, id); err != nil {
		t.Fatal(err)
	}
	_ = h.svc.Close()
	h.open()
	if src := h.source(id); src.State != outcomeFailed || src.StateReason != codeInterrupted {
		t.Errorf("after the start %s %s", src.State, src.StateReason)
	}
	if h.epgCount(`SELECT count(*) FROM epg_stage`) != 0 || h.programmeHash() != hash {
		t.Error("the start left the stage or changed the programmes")
	}
	if r := h.lastRun(id); r.Outcome != outcomeFailed || r.Error != codeInterrupted {
		t.Errorf("the stopped run %+v", r)
	}

	// A new file, stopped after the first swap transaction.
	g.prefix = "Neu"
	h.put("/g.xml", g.bytes())
	h.svc.afterSwap = func(n int) {
		if n == 1 {
			h.svc.interrupt(id)
		}
	}
	h.importNow(id, payload{Trigger: triggerManual})
	h.svc.afterSwap = nil
	if r := h.lastRun(id); r.Outcome != outcomeFailed || r.Error != codeInterrupted {
		t.Fatalf("stopped swap %+v", r)
	}
	for c := 1; c <= 6; c++ {
		titles := h.impStrings(`SELECT DISTINCT substr(t.text, 1, 3) FROM epg_programmes p JOIN epg_channels c ON c.id = p.epg_channel_id
			JOIN epg_titles t ON t.id = p.title_id WHERE c.xmltv_id = ?`, fmt.Sprintf("ch-%03d.invalid", c))
		if len(titles) != 1 {
			t.Errorf("channel %d mixes %v", c, titles)
		}
	}
	// The job again (as after its lease): ok, and the same as an uninterrupted run.
	h.importNow(id, payload{Trigger: triggerManual})
	if r := h.lastRun(id); r.Outcome != outcomeOK {
		t.Fatalf("again %+v", r)
	}
	again := h.programmeHash()
	h.importNow(id, payload{Trigger: TriggerMapping, Reread: true})
	if h.programmeHash() != again || again == hash {
		t.Error("the run again is not idempotent")
	}
}

// TestImpSchedule (AK-L-116, 09 2.5, 11): an interval of 1 hour and one of 12 hours with a set
// clock: the planner queues an import only when it is due before its next run, delayed up to the
// time; after a run the next one counts from its end.
func TestImpSchedule(t *testing.T) {
	h := newImpHarness(t)
	body := impGuide{channels: 1, base: impNow, hours: 2}.bytes()
	hourly, err := h.svc.CreateEPGSource(h.ctx, model.LiveEPGSourceWrite{Kind: impPtr(kindURL), Name: impPtr("Stündlich"),
		URL: impPtr(h.put("/a.xml", body)), EveryMinutes: impPtr(60)})
	if err != nil {
		t.Fatal(err)
	}
	twelve, err := h.svc.CreateEPGSource(h.ctx, model.LiveEPGSourceWrite{Kind: impPtr(kindURL), Name: impPtr("Halbtags"),
		URL: impPtr(h.put("/b.xml", body)), EveryMinutes: impPtr(720)})
	if err != nil {
		t.Fatal(err)
	}
	h.importNow(hourly.ID, payload{Trigger: triggerCreate})
	h.importNow(twelve.ID, payload{Trigger: triggerCreate})
	if next := h.source(hourly.ID).NextFetchAt; !next.Equal(impNow.Add(time.Hour)) {
		t.Errorf("next of the hourly source %v", next)
	}
	if next := h.source(twelve.ID).NextFetchAt; !next.Equal(impNow.Add(12 * time.Hour)) {
		t.Errorf("next of the 12 h source %v", next)
	}
	q := h.reg.Queue()
	clearJobs := func() { h.exec(`DELETE FROM jobs`) }
	clearJobs()
	ids, err := h.svc.runPoll(h.ctx, q, pollPriority)
	if err != nil || len(ids) != 0 {
		t.Fatalf("nothing due: %v %v", ids, err)
	}
	h.advance(50 * time.Minute)
	ids, err = h.svc.runPoll(h.ctx, q, pollPriority)
	if err != nil || len(ids) != 1 {
		t.Fatalf("the hourly one due: %v %v", ids, err)
	}
	j, err := q.Get(h.ctx, ids[0])
	if err != nil || j.Type != JobImport || j.IdempotencyKey != importKey(hourly.ID) || j.MaxAttempts != importAttempts ||
		j.RunAfter.Sub(j.CreatedAt).Round(time.Second) != 10*time.Minute { // the queue has its own clock: the delay up to the time
		t.Fatalf("job %+v %v", j, err)
	}
	// Early: the handler of the planner's run skips it.
	if err := h.svc.handleImport(h.ctx, &j); err != nil {
		t.Fatal(err)
	}
	if n := len(h.mustImports(hourly.ID)); n != 1 {
		t.Errorf("an early run ran: %d runs", n)
	}
	h.advance(10 * time.Minute)
	if err := h.svc.handleImport(h.ctx, &j); err != nil {
		t.Fatal(err)
	}
	if n := len(h.mustImports(hourly.ID)); n != 2 {
		t.Errorf("the due run did not run: %d runs", n)
	}
	if next := h.source(hourly.ID).NextFetchAt; !next.Equal(impNow.Add(2 * time.Hour)) {
		t.Errorf("next after the run %v", next)
	}
	// Twelve hours on: both due; a run by hand in between is one job with the planner's.
	clearJobs()
	h.advance(11 * time.Hour)
	ids, err = h.svc.runPoll(h.ctx, q, pollPriority)
	if err != nil || len(ids) != 2 {
		t.Fatalf("both due: %v %v", ids, err)
	}
	h.advance(time.Minute)
	manual, err := h.svc.RefreshEPGSource(h.ctx, twelve.ID)
	if err != nil || !slices.Contains(ids, manual) {
		t.Errorf("by hand %d %v, planned %v", manual, err, ids)
	}
	if j, _ := q.Get(h.ctx, manual); j.Priority != jobs.ManualPriority || !strings.Contains(string(j.Payload), triggerManual) {
		t.Errorf("merged job %+v %s", j, j.Payload)
	}
	if _, err := h.svc.RefreshEPGSource(h.ctx, 99); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown source %v", err)
	}
	h.exec(`UPDATE live_epg_sources SET last_attempt_at = ? WHERE id = ?`, h.clock().UnixMilli(), twelve.ID)
	var tf *model.LiveTooFastError
	if _, err := h.svc.RefreshEPGSource(h.ctx, twelve.ID); !errors.As(err, &tf) {
		t.Errorf("twice at once %v", err)
	}
}

func (h *impHarness) mustImports(id int64) []model.LiveEPGImport {
	h.t.Helper()
	runs, err := h.svc.EPGImports(h.ctx, id)
	if err != nil {
		h.t.Fatal(err)
	}
	return runs
}

// TestImpPreviewAndLookback (AK-L-112, 09 2.6, 2.7): with 3, 7 and 14 days the programmes reach
// exactly as far as set; a change of the setting takes effect at the next import; programmes that
// ended more than 24 hours ago go with the cleanup.
func TestImpPreviewAndLookback(t *testing.T) {
	h := newImpHarness(t)
	day := impNow.Truncate(24 * time.Hour)
	g := impGuide{channels: 1, base: day.Add(-3 * 24 * time.Hour), hours: 20 * 24, step: time.Hour}
	id := h.urlSource("Programm", h.put("/g.xml", g.bytes()))
	h.channel("Eins", id, "ch-001.invalid")
	for _, days := range []int{3, 7, 14} {
		h.exec(`UPDATE live_config SET epg_days = ?, epg_lookback_hours = 24`, days)
		h.importNow(id, payload{Trigger: TriggerMapping, Reread: true})
		var last, first int64
		if err := h.svc.epg.Read.QueryRowContext(h.ctx, `SELECT max(start_utc), min(stop_utc) FROM epg_programmes`).Scan(&last, &first); err != nil {
			t.Fatal(err)
		}
		limit := h.clock().Add(time.Duration(days) * 24 * time.Hour)
		if time.UnixMilli(last).After(limit) || limit.Sub(time.UnixMilli(last)) > time.Hour {
			t.Errorf("%d days: last start %v, limit %v", days, time.UnixMilli(last), limit)
		}
		if first < h.clock().Add(-24*time.Hour).UnixMilli() {
			t.Errorf("%d days: a programme ended before the lookback", days)
		}
	}
	// Seven days shorter: the window of the new run only replaces its own range; the cleanup
	// removes what ended before the lookback as time goes on.
	h.advance(48 * time.Hour)
	if _, err := h.svc.Prune(h.ctx); err != nil {
		t.Fatal(err)
	}
	if n := h.epgCount(`SELECT count(*) FROM epg_programmes WHERE stop_utc < ?`, h.clock().Add(-24*time.Hour).UnixMilli()); n != 0 {
		t.Errorf("%d programmes older than the lookback", n)
	}
	if n := h.epgCount(`SELECT count(*) FROM epg_titles t WHERE NOT EXISTS (SELECT 1 FROM epg_programmes p WHERE p.title_id = t.id OR p.subtitle_id = t.id)`); n != 0 {
		t.Errorf("%d titles without a programme", n)
	}
	if n := h.epgCount(`SELECT count(*) FROM epg_programmes`); n == 0 {
		t.Error("the cleanup removed everything")
	}
}

// TestImpStaleAfterOutage (AK-L-113 part, 09 3.6): a source that fails keeps its last data;
// after twice the interval the source and Stale say «Programmdaten vom …».
func TestImpStaleAfterOutage(t *testing.T) {
	h := newImpHarness(t)
	src, err := h.svc.CreateEPGSource(h.ctx, model.LiveEPGSourceWrite{Kind: impPtr(kindURL), Name: impPtr("P"),
		URL: impPtr(h.put("/g.xml", impGuide{channels: 1, base: impNow.Add(-time.Hour), hours: 48}.bytes())), EveryMinutes: impPtr(60)})
	if err != nil {
		t.Fatal(err)
	}
	h.channel("Eins", src.ID, "ch-001.invalid")
	h.importNow(src.ID, payload{Trigger: triggerManual})
	n := h.epgCount(`SELECT count(*) FROM epg_programmes`)
	h.mu.Lock()
	delete(h.files, "/g.xml")
	h.mu.Unlock()
	h.advance(90 * time.Minute)
	h.importNow(src.ID, payload{Trigger: triggerManual})
	if asOf, stale, err := h.svc.Stale(h.ctx, src.ID); err != nil || stale || !asOf.Equal(impNow) {
		t.Errorf("1.5 intervals: %v %v %v", asOf, stale, err)
	}
	h.advance(31 * time.Minute)
	if asOf, stale, _ := h.svc.Stale(h.ctx, src.ID); !stale || !asOf.Equal(impNow) || !h.source(src.ID).Stale {
		t.Errorf("twice the interval: %v %v", asOf, stale)
	}
	if h.epgCount(`SELECT count(*) FROM epg_programmes`) != n {
		t.Error("the outage removed programmes")
	}
}

// impClaim claims the queued import of a source as the worker of the pool epg would.
func (h *impHarness) impClaim(id int64) *jobs.Job {
	h.t.Helper()
	j, err := h.reg.Queue().Claim(h.ctx, "epg-test", []string{JobImport})
	if err != nil || j == nil {
		h.t.Fatalf("claim: %v %v", j, err)
	}
	var p payload
	if err := json.Unmarshal(j.Payload, &p); err != nil || p.EPGSourceID != id {
		h.t.Fatalf("claimed %s", j.Payload)
	}
	return j
}

// C1 of the review of stage 2: a new import asked for while an import of the source runs (a
// change of the mapping during the run) is a queued job of its own, not lost on the running one.
func TestImpReimportDuringRunIsQueued(t *testing.T) {
	var during func(ctx context.Context)
	h := newImpHarness(t, func(h *impHarness) {
		h.options = func(o *Options) {
			o.AutoMap = func(ctx context.Context, _ int64) error {
				if during != nil {
					during(ctx)
				}
				return nil
			}
		}
	})
	id := h.urlSource("Programm", h.put("/g.xml", impGuide{channels: 2, base: impNow, hours: 4}.bytes()))
	h.channel("Eins", id, "ch-001.invalid")
	h.exec(`DELETE FROM jobs`)
	if _, err := h.svc.RefreshEPGSource(h.ctx, id); err != nil {
		t.Fatal(err)
	}
	j := h.impClaim(id)
	var asked int64
	during = func(ctx context.Context) {
		during = nil
		var err error
		if asked, err = h.svc.enqueue(ctx, id, payload{Trigger: TriggerMapping, Reread: true}, importPriority); err != nil {
			t.Error(err)
		}
	}
	if err := h.svc.handleImport(h.ctx, j); err != nil {
		t.Fatal(err)
	}
	if asked == 0 || asked == j.ID {
		t.Fatalf("the wish during the run landed on the running job %d (got %d)", j.ID, asked)
	}
	next, err := h.reg.Queue().Get(h.ctx, asked)
	if err != nil || next.State != jobs.StateQueued || !strings.Contains(string(next.Payload), TriggerMapping) {
		t.Fatalf("queued after the run: %+v %s %v", next, next.Payload, err)
	}
}

// C2 of the review of stage 2 (AK-L-116, a real cancellation): a shutdown or a pause in the
// middle of an import keeps the old state, ends the run interrupted without moving the next
// fetch and without a message to the administrators, and hands the job back; run again, the
// planner's job is still due and ends successfully.
func TestImpStopDuringRunRunsAgain(t *testing.T) {
	var during func()
	h := newImpHarness(t, func(h *impHarness) {
		h.options = func(o *Options) {
			o.AutoMap = func(context.Context, int64) error {
				if during != nil {
					during()
				}
				return nil
			}
		}
	})
	g := impGuide{channels: 2, base: impNow, hours: 30}
	id := h.urlSource("Programm", h.put("/g.xml", g.bytes()))
	h.channel("Eins", id, "ch-001.invalid")
	h.importNow(id, payload{Trigger: triggerCreate})
	hash, due := h.programmeHash(), h.source(id).NextFetchAt
	g.prefix = "Neu"
	h.put("/g.xml", g.bytes())
	h.advance(due.Sub(h.clock()) + time.Minute)
	h.exec(`DELETE FROM jobs`)
	if ids, err := h.svc.runPoll(h.ctx, h.reg.Queue(), pollPriority); err != nil || len(ids) != 1 {
		t.Fatalf("poll %v %v", ids, err)
	}
	j := h.impClaim(id)
	ctx, stop := context.WithCancel(h.ctx)
	during = func() { during = nil; stop() }
	err := h.svc.handleImport(ctx, j)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("a stopped import returned %v", err)
	}
	if r := h.lastRun(id); r.Outcome != outcomeFailed || r.Error != codeInterrupted {
		t.Errorf("stopped run %+v", r)
	}
	if h.programmeHash() != hash {
		t.Error("the old state did not stay")
	}
	if next := h.source(id).NextFetchAt; !next.Equal(due) {
		t.Errorf("next fetch moved from %v to %v", due, next)
	}
	if len(h.failed) != 0 {
		t.Errorf("messages to the administrators %v", h.failed)
	}
	if _, err := os.Stat(h.svc.sourceFile(id) + ".part"); !errors.Is(err, os.ErrNotExist) {
		t.Error("the fetched part file stayed")
	}
	// The worker hands the job back; it runs again and is still due.
	if err := h.reg.Queue().Release(h.ctx, "epg-test", j.ID); err != nil {
		t.Fatal(err)
	}
	j = h.impClaim(id)
	if err := h.svc.handleImport(h.ctx, j); err != nil {
		t.Fatal(err)
	}
	if r := h.lastRun(id); r.Outcome != outcomeOK || h.programmeHash() == hash {
		t.Errorf("run again %+v", r)
	}
}

// C4 of the review of stage 2: an open that fails for another reason than a wrong version or a
// damaged file (here a directory stands where epg.db belongs, SQLITE_CANTOPEN) removes nothing;
// the service is degraded (ErrLiveEPGRebuilding) and opens the file again after a minute, with
// its programmes.
func TestImpOpenErrorKeepsFile(t *testing.T) {
	h := newImpHarness(t)
	id := h.urlSource("Programm", h.put("/g.xml", impGuide{channels: 2, base: impNow, hours: 4}.bytes()))
	h.channel("Eins", id, "ch-001.invalid")
	h.importNow(id, payload{Trigger: triggerManual})
	programmes := h.epgCount(`SELECT count(*) FROM epg_programmes`)
	if programmes == 0 {
		t.Fatal("no programmes")
	}
	path := h.svc.epgPath
	_ = h.svc.Close()
	if err := os.Rename(path, path+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	h.open()
	if _, err := h.svc.File(); !errors.Is(err, model.ErrLiveEPGRebuilding) {
		t.Fatalf("degraded File() = %v", err)
	}
	if err := h.svc.RunImport(h.ctx, id, payload{Trigger: triggerManual, Reread: true}); !errors.Is(err, model.ErrLiveEPGRebuilding) {
		t.Errorf("import while degraded = %v", err)
	}
	if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
		t.Fatalf("what stood at the path was removed: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".aside", path); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.File(); !errors.Is(err, model.ErrLiveEPGRebuilding) {
		t.Errorf("opened again within a minute: %v", err)
	}
	h.advance(epgRetry)
	if _, err := h.svc.File(); err != nil {
		t.Fatalf("after a minute: %v", err)
	}
	if h.svc.rebuilt || h.epgCount(`SELECT count(*) FROM epg_programmes`) != programmes {
		t.Error("the programmes did not survive the failed open")
	}
}

// TestImpRebuildAndReconcile (AK-L-118 part, R-8, RD-23): a file that is no database and a file of
// another version are rebuilt at the start, every source reads its file again; the rows of a
// source deleted meanwhile go at the start; deleting a source removes its data and files.
func TestImpRebuildAndReconcile(t *testing.T) {
	h := newImpHarness(t)
	id := h.urlSource("Programm", h.put("/g.xml", impGuide{channels: 2, base: impNow, hours: 4}.bytes()))
	h.channel("Eins", id, "ch-001.invalid")
	h.importNow(id, payload{Trigger: triggerManual})
	path := h.svc.epgPath
	for _, broken := range []func(){
		func() {
			_ = h.svc.Close()
			_ = os.WriteFile(path, bytes.Repeat([]byte("kein sqlite "), 4096), 0o600)
			for _, p := range []string{path + "-wal", path + "-shm"} {
				_ = os.Remove(p)
			}
		},
		func() {
			if _, err := h.svc.epg.Write.ExecContext(h.ctx, `PRAGMA user_version = 99`); err != nil {
				t.Fatal(err)
			}
			_ = h.svc.Close()
		},
	} {
		h.exec(`DELETE FROM jobs`)
		broken()
		h.open()
		if !h.svc.rebuilt || h.epgCount(`SELECT count(*) FROM epg_programmes`) != 0 {
			t.Fatalf("not rebuilt")
		}
		if h.count(`SELECT count(*) FROM live_epg_sources WHERE content_sha256 IS NOT NULL OR etag IS NOT NULL`) != 0 {
			t.Error("validators kept after the rebuild")
		}
		if h.count(`SELECT count(*) FROM jobs WHERE type = ? AND idempotency_key = ?`, JobImport, importKey(id)) != 1 {
			t.Error("no import queued after the rebuild")
		}
		h.importNow(id, payload{Trigger: triggerRebuild, Reread: true})
		if h.epgCount(`SELECT count(*) FROM epg_programmes`) == 0 {
			t.Error("the rebuild import stored nothing")
		}
	}
	// Rows of a source that is gone: removed at the start.
	if _, err := h.svc.epg.Write.ExecContext(h.ctx, `INSERT INTO epg_channels (source_id, xmltv_id, display_names, name_norm, last_seen_at) VALUES (777, 'x', '[]', '', 1)`); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(h.svc.sourceFile(777), []byte("x"), 0o600)
	old := time.Now().Add(-2 * time.Hour)
	_ = os.Chtimes(h.svc.sourceFile(777), old, old)
	_ = h.svc.Close()
	h.open()
	if h.epgCount(`SELECT count(*) FROM epg_channels WHERE source_id = 777`) != 0 {
		t.Error("rows of a deleted source kept")
	}
	if _, err := os.Stat(h.svc.sourceFile(777)); !errors.Is(err, os.ErrNotExist) {
		t.Error("file of a deleted source kept")
	}
	// And by the cleanup, when the source went with its Xtream source while the server ran.
	if _, err := h.svc.epg.Write.ExecContext(h.ctx, `INSERT INTO epg_channels (source_id, xmltv_id, display_names, name_norm, last_seen_at) VALUES (778, 'x', '[]', '', 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Prune(h.ctx); err != nil || h.epgCount(`SELECT count(*) FROM epg_channels WHERE source_id = 778`) != 0 {
		t.Errorf("cleanup left rows of a deleted source: %v", err)
	}
	if err := h.svc.DeleteEPGSource(h.ctx, id); err != nil {
		t.Fatal(err)
	}
	if h.epgCount(`SELECT count(*) FROM epg_channels`) != 0 || h.epgCount(`SELECT count(*) FROM epg_programmes`) != 0 ||
		h.count(`SELECT count(*) FROM live_channel_epg`) != 0 || h.count(`SELECT count(*) FROM live_epg_imports`) != 0 {
		t.Error("delete left data")
	}
	if _, err := os.Stat(h.svc.sourceFile(id)); !errors.Is(err, os.ErrNotExist) {
		t.Error("delete left the file")
	}
	if err := h.svc.DeleteEPGSource(h.ctx, id); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("delete again %v", err)
	}
}

// TestImpUploadSource (09 2.1, uploadLiveFile kind xmltv): an uploaded file becomes the cached
// file of a file source, imports, is «unchanged» until a new upload, and «Datei fehlt» when the
// cache lost it.
func TestImpUploadSource(t *testing.T) {
	h := newImpHarness(t)
	up, err := h.cat.Upload(h.ctx, "xmltv", bytes.NewReader(impGuide{channels: 2, base: impNow, hours: 6}.bytes()))
	if err != nil {
		t.Fatal(err)
	}
	src, err := h.svc.CreateEPGSource(h.ctx, model.LiveEPGSourceWrite{Kind: impPtr(kindFile), Name: impPtr("Datei"), UploadID: &up.ID})
	if err != nil {
		t.Fatal(err)
	}
	if src.EveryMinutes != nil || src.FileMissing {
		t.Errorf("file source %+v", src)
	}
	h.channel("Eins", src.ID, "ch-001.invalid")
	h.importNow(src.ID, payload{Trigger: triggerCreate})
	if r := h.lastRun(src.ID); r.Outcome != outcomeOK || h.epgCount(`SELECT count(*) FROM epg_programmes`) != 12 {
		t.Fatalf("upload run %+v", r)
	}
	h.importNow(src.ID, payload{Trigger: triggerManual})
	if r := h.lastRun(src.ID); r.Outcome != outcomeUnchanged {
		t.Errorf("same file %+v", r)
	}
	up2, err := h.cat.Upload(h.ctx, "xmltv", bytes.NewReader(impGuide{channels: 2, base: impNow, hours: 8, prefix: "Neu"}.bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.UpdateEPGSource(h.ctx, src.ID, model.LiveEPGSourceWrite{UploadID: &up2.ID}); err != nil {
		t.Fatal(err)
	}
	h.importNow(src.ID, payload{Trigger: triggerSettings})
	if r := h.lastRun(src.ID); r.Outcome != outcomeOK || h.epgCount(`SELECT count(*) FROM epg_programmes`) != 16 {
		t.Errorf("new upload %+v", r)
	}
	if _, err := h.svc.UpdateEPGSource(h.ctx, src.ID, model.LiveEPGSourceWrite{UploadID: &up.ID}); impFieldCodes(err)["uploadId"] != "not_found" {
		t.Errorf("a taken upload again: %v", err)
	}
	_ = os.Remove(h.svc.sourceFile(src.ID))
	if !h.source(src.ID).FileMissing {
		t.Error("file missing not shown")
	}
	if _, err := h.svc.RefreshEPGSource(h.ctx, src.ID); impFieldCodes(err)["uploadId"] != "file_missing" {
		t.Errorf("refresh without file %v", err)
	}
	if _, err := h.cat.Upload(h.ctx, "srt", strings.NewReader("x")); impFieldCodes(err)["kind"] != "invalid" {
		t.Errorf("unknown kind %v", err)
	}
}

// TestImpTestSource («Quelle testen», 09 2.4): the first 5 MiB, the packing, the numbers, the
// offsets the file writes and «laut dieser Quelle läuft jetzt …» with the zone and the shift of
// the request; nothing is stored.
func TestImpTestSource(t *testing.T) {
	h := newImpHarness(t)
	naive := impGuide{channels: 3, base: impNow.Add(-2 * time.Hour), hours: 6, offset: "-"}.bytes()
	addr := h.put("/naive.xml", naive)
	res, err := h.svc.TestEPGSource(h.ctx, 0, model.LiveEPGSourceWrite{Kind: impPtr(kindURL), Name: impPtr("T"), URL: &addr})
	if err != nil || res.Result != "ok" || res.Compression != "none" || res.Channels != 3 || res.Programmes != 36 || len(res.Offsets) != 0 {
		t.Fatalf("utc %+v %v", res, err)
	}
	if len(res.NowSamples) != 3 || res.NowSamples[0].Now == nil || !strings.HasPrefix(res.NowSamples[0].Now.Title, "Sendung 4") {
		t.Fatalf("samples %+v", res.NowSamples)
	}
	// The same file read as Zurich time and shifted by 30 minutes: another programme runs now.
	h.advance(time.Second)
	res, err = h.svc.TestEPGSource(h.ctx, 0, model.LiveEPGSourceWrite{Kind: impPtr(kindURL), Name: impPtr("T"), URL: &addr,
		NaiveTZ: impPtr("Europe/Zurich"), ShiftMinutes: impPtr(30)})
	if err != nil || res.NowSamples[0].Now == nil {
		t.Fatalf("zurich %+v %v", res, err)
	}
	// 07:10 without offset is 06:10 UTC in Zurich, 06:40 with the shift: at 09:10 UTC the
	// sixth programme starts (in UTC the fifth).
	if now := res.NowSamples[0].Now; now.Title != "Sendung 5" || !now.Start.Equal(impNow) {
		t.Errorf("the zone and the shift did not apply: %+v", now)
	}
	offsets := impGuide{channels: 1, base: impNow, hours: 2, offset: "+0100"}.bytes()
	h.advance(time.Second)
	res, _ = h.svc.TestEPGSource(h.ctx, 0, model.LiveEPGSourceWrite{Kind: impPtr(kindURL), Name: impPtr("T"), URL: impPtr(h.put("/o.xml", offsets))})
	if impJSON(t, res.Offsets) != `["+0100"]` {
		t.Errorf("offsets %v", res.Offsets)
	}
	// Over 5 MiB: read in part.
	big := impGuide{channels: 40, base: impNow.Add(-24 * time.Hour), hours: 14 * 24, step: 15 * time.Minute}.bytes()
	if len(big) <= testReadMax {
		t.Fatalf("big guide only %d bytes", len(big))
	}
	h.advance(time.Second)
	res, err = h.svc.TestEPGSource(h.ctx, 0, model.LiveEPGSourceWrite{Kind: impPtr(kindURL), Name: impPtr("T"), URL: impPtr(h.put("/big.xml", big))})
	if err != nil || res.Result != "ok" || !res.Truncated || res.BytesRead != testReadMax || res.Programmes == 0 {
		t.Errorf("big %+v %v", res, err)
	}
	h.advance(time.Second)
	res, _ = h.svc.TestEPGSource(h.ctx, 0, model.LiveEPGSourceWrite{Kind: impPtr(kindURL), Name: impPtr("T"), URL: impPtr(h.put("/bad.xml", []byte("plain text")))})
	if res.Result != "error" || res.Error != "format_unknown" {
		t.Errorf("not xml %+v", res)
	}
	var tf *model.LiveTooFastError
	if _, err := h.svc.TestEPGSource(h.ctx, 0, model.LiveEPGSourceWrite{Kind: impPtr(kindURL), Name: impPtr("T"), URL: &addr}); !errors.As(err, &tf) {
		t.Errorf("twice in a second %v", err)
	}
	if h.count(`SELECT count(*) FROM live_epg_sources`) != 0 || h.epgCount(`SELECT count(*) FROM epg_channels`) != 0 {
		t.Error("the test stored something")
	}
}

// TestImpJobTypes (AK-L-224 part, 09 11): the two job types in the group «Live-TV», the import in
// the pool epg with a time window; the cleanup is a task of jobs.prune.
func TestImpJobTypes(t *testing.T) {
	h := newImpHarness(t)
	h.svc.RegisterJobs(h.reg)
	types := map[string]jobs.Type{}
	for _, ty := range h.reg.Types() {
		types[ty.Name] = ty
	}
	poll, imp := types[JobPoll], types[JobImport]
	if poll.Group != "livetv" || poll.Trigger != jobs.TriggerSchedule || poll.Every != 15*time.Minute || poll.Pool != jobs.PoolGeneral {
		t.Errorf("poll %+v", poll)
	}
	if imp.Group != "livetv" || imp.Pool != jobs.PoolEPG || !imp.Windowable || imp.Handler == nil {
		t.Errorf("import %+v", imp)
	}
	// A payload of a deleted source is skipped, a bad one fails.
	b, _ := json.Marshal(payload{EPGSourceID: 42, Trigger: triggerManual})
	if err := h.svc.handleImport(h.ctx, &jobs.Job{Payload: b}); err != nil {
		t.Errorf("deleted source %v", err)
	}
	if err := h.svc.handleImport(h.ctx, &jobs.Job{Payload: []byte(`{}`)}); err == nil {
		t.Error("bad payload")
	}
}

// TestImpMergePayload: two wishes for one run.
func TestImpMergePayload(t *testing.T) {
	cases := []struct{ old, p, want payload }{
		{payload{Trigger: triggerSchedule}, payload{Trigger: TriggerMapping, Reread: true}, payload{Trigger: TriggerMapping}},
		{payload{Trigger: TriggerMapping, Reread: true}, payload{Trigger: TriggerMapping, Reread: true}, payload{Trigger: TriggerMapping, Reread: true}},
		{payload{Trigger: triggerManual}, payload{Trigger: triggerSchedule}, payload{Trigger: triggerManual}},
		{payload{Trigger: triggerApplyHeld, Force: true, HeldImportID: 3}, payload{Trigger: triggerManual}, payload{Trigger: triggerApplyHeld, Force: true, HeldImportID: 3}},
	}
	for i, c := range cases {
		if got := mergePayload(c.old, c.p); got != c.want {
			t.Errorf("%d: %+v", i, got)
		}
	}
}

// TestImpEndRunKeepsImports: at most 10 runs per source (07 3.5).
func TestImpEndRunKeepsImports(t *testing.T) {
	h := newImpHarness(t)
	id := h.urlSource("P", h.put("/g.xml", impGuide{channels: 1, base: impNow, hours: 1}.bytes()))
	for range 13 {
		h.advance(time.Minute)
		h.importNow(id, payload{Trigger: triggerManual})
	}
	if n := h.count(`SELECT count(*) FROM live_epg_imports WHERE source_id = ?`, id); n != keptImports {
		t.Errorf("%d runs kept", n)
	}
}
