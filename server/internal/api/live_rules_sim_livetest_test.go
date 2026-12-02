//go:build livetest

package api

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/reminder"
	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// The series rules from end to end against the source simulator (concept 28 stage 6, P7; Marco's list
// of 18 4.9 at the HTTP of the contract): the set «serien» of the simulator as an EPG source through
// the API, its import on the worker of the pool epg, the manual mapping of the simulator channel to
// serien-1, a series rule from an airing, an import followed by livetv.epg.reconcile and
// livetv.dvr.expand that plan what is missing, an appointment of the rule that records on its own,
// «Behalte die letzten N» after it and the memory of its episode. Runs with
// `go test -tags livetest ./internal/api -run RulesSim`.

// newSimRules is newSimRecordings with the reminders (and so livetv.epg.reconcile after an import)
// and the EPG operations of the administration, as main wires them.
func newSimRules(t *testing.T) *simLive {
	t.Helper()
	base := newSimLive(t)
	simHost := netip.MustParseAddrPort(base.sim.Addr()).Addr().String()
	ls := newLiveServices(t, base.pf.f, base.pf.ring, base.pf.queue, base.pf.pb, base.pf.admin, base.pf.a, liveOptions{
		local:      func(host string) bool { return host != simHost && catalog.LocalHost(host) },
		timeshift:  &timeshift.Options{PieceDuration: 2 * time.Second, Tick: 50 * time.Millisecond, OrphanTick: time.Hour},
		recordings: true, notify: base.pf.notifySvc})
	s := &simLive{pf: base.pf, sim: base.sim, ls: ls, ch1: base.ch1, ch2: base.ch2}
	for _, q := range []string{`UPDATE accounts SET can_live_tv = 1, can_live_record = 1 WHERE id = ?`,
		`UPDATE profiles SET can_live_tv = 1, can_live_record = 1 WHERE id = ?`} {
		id := s.pf.f.Account.ID
		if strings.Contains(q, "profiles") {
			id = s.pf.f.P18.ID
		}
		if _, err := s.pf.f.DB.Write.Exec(q, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ls.recStorage.SetLocation(context.Background(), ls.storageOther, ""); err != nil {
		t.Fatalf("set the location «Aufnahmen»: %v", err)
	}
	o := s.pf.opts
	o.Live, o.LiveAdmin = ls.api()
	ls.wireManage(&o)
	ls.wireEPG(&o, s.pf.notifySvc)
	ls.wireTimeshift(&o)
	ls.wireRecordings(&o)
	s.h = NewHandler(o)
	return s
}

// ruleRow is an appointment or a recording of a rule as the database holds it.
type ruleRow struct {
	id, key, state string
	start          int64
}

// ruleRows reads the rows of rule in the given states, by start.
func (s *simLive) ruleRows(t *testing.T, rule string, states ...string) []ruleRow {
	t.Helper()
	rows, err := s.pf.f.DB.Read.Query(`SELECT id, rule_key, state, core_start FROM live_recordings WHERE rule_id = ? ORDER BY core_start, id`,
		rule)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []ruleRow
	for rows.Next() {
		var r ruleRow
		if err := rows.Scan(&r.id, &r.key, &r.state, &r.start); err != nil {
			t.Fatal(err)
		}
		if len(states) == 0 || slices.Contains(states, r.state) {
			out = append(out, r)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// seriesPlan is what a series on serien-1 plans from the set «serien» with base (09 7.1, 11 2.1,
// E-28-52 (a)): every airing whose pre-roll has not begun, one appointment per episode (the rerun of
// an episode that is planned already is skipped), the airing without an episode as it comes.
func seriesPlan(base time.Time, pre time.Duration, now time.Time) []int64 {
	zurich := liveZurich()
	b := base.In(zurich)
	at := func(d, h, m int) time.Time { return time.Date(b.Year(), b.Month(), b.Day()+d, h, m, 0, 0, zurich) }
	seen := map[string]bool{}
	var out []int64
	for d := range livetest.SeriesDays {
		for _, a := range []struct {
			start time.Time
			key   string
		}{{at(d, 20, 15), fmt.Sprintf("0.%d.", d)}, {at(d, 23, 30), fmt.Sprintf("0.%d.", d-1)}} {
			if d == 0 && a.start.Hour() == 23 {
				a.key = "" // the first night has no episode: no memory, no key to share
			}
			if !a.start.Add(-pre).After(now) || (a.key != "" && seen[a.key]) {
				continue
			}
			seen[a.key] = a.key != ""
			out = append(out, a.start.UnixMilli())
		}
	}
	return out
}

func TestLiveRulesSim(t *testing.T) {
	s := newSimRules(t)
	ctx := context.Background()
	registry := jobs.NewRegistry(s.pf.queue, vistest.Logger())
	s.ls.registerEPGJobs(registry)
	s.ls.recordings.RegisterJobs(registry)
	// Workers of the pools general (reconcile, expand, retention, purge) and epg (the imports).
	wctx, cancel := context.WithCancel(ctx)
	stopped := make(chan struct{}, 2)
	for _, pool := range []jobs.Pool{jobs.PoolGeneral, jobs.PoolEPG} {
		w := jobs.NewWorker(s.pf.queue, "rules-"+string(pool), vistest.Logger())
		registry.Attach(w, pool)
		go func() {
			defer func() { stopped <- struct{}{} }()
			w.Run(wctx)
		}()
	}
	t.Cleanup(func() {
		cancel()
		<-stopped
		<-stopped
	})
	imported := func(id int64, after time.Time) {
		t.Helper()
		tsWait(t, 30*time.Second, "the import of «serien»", func() bool {
			list, err := s.ls.epg.EPGSources(ctx)
			return err == nil && slices.ContainsFunc(list, func(src model.LiveEPGSource) bool {
				return src.ID == id && src.State == "ok" && src.LastSuccessAt.After(after)
			})
		})
	}

	// The set «serien» from today as an EPG source of the simulator, imported, serien-1 mapped by hand
	// to the first simulator channel.
	base := time.Now().UTC().Truncate(24 * time.Hour)
	s.sim.SetGuide("serien", livetest.GuideConfig{Guide: livetest.GuideSeries, Base: base})
	rec := send(t, s.h, http.MethodPost, BasePath+"/admin/live/epg/sources", "p18",
		`{"kind":"url","name":"Simulator serien","url":"`+s.sim.URL("/epg/serien.xml")+`"}`, nil)
	var es gen.LiveEpgSource
	decode(t, rec, &es)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create epg source: %d %s", rec.Code, rec.Body.String())
	}
	imported(es.Id, time.Time{})
	rec = send(t, s.h, http.MethodPut, fmt.Sprintf("%s/admin/live/epg/mappings/%d", BasePath, s.ch1), "p18",
		fmt.Sprintf(`{"mode":"manual","epgSourceId":%d,"xmltvId":"%s"}`, es.Id, livetest.SeriesChannels[0].ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("map serien-1: %d %s", rec.Code, rec.Body.String())
	}
	// The mapping reads the cached file again (Reimport): the programmes of serien-1 arrive.
	zurich := liveZurich()
	b := base.In(zurich)
	third := time.Date(b.Year(), b.Month(), b.Day()+2, 20, 15, 0, 0, zurich)
	ref := liveEPGRef(s.ch1, third, "Testserie Beta")
	tsWait(t, 30*time.Second, "the programmes of serien-1", func() bool {
		return send(t, s.h, http.MethodGet, BasePath+"/live/programmes/"+ref, "p18", "", nil).Code == http.StatusOK
	})

	// (1) A series from the airing of the third evening plans every episode once, with its key.
	rec = send(t, s.h, http.MethodPost, BasePath+"/live/rules", "p18", `{"kind":"series","programmeRef":"`+ref+`"}`, nil)
	var rule gen.LiveRule
	decode(t, rec, &rule)
	if rec.Code != http.StatusCreated || !rule.EpisodesDetectable || !rule.FirstRunDetectable {
		t.Fatalf("create the series: %d %s, want episodes and first runs detectable", rec.Code, rec.Body.String())
	}
	pre := time.Duration(rule.PreMinutes) * time.Minute
	starts := func() []int64 {
		var out []int64
		keys := map[string]bool{}
		for _, r := range s.ruleRows(t, rule.Id, "scheduled") {
			if keys[r.key] {
				t.Errorf("two appointments with the key %s", r.key)
			}
			keys[r.key] = true
			out = append(out, r.start)
		}
		return out
	}
	if got, want := starts(), seriesPlan(base, pre, time.Now()); !slices.Equal(got, want) {
		t.Fatalf("the series planned %v, want %v", got, want)
	}

	// (2) An import of the programme data (here the one that reads the file again, as a changed
	// mapping has it) is followed by livetv.epg.reconcile and livetv.dvr.expand, which plan what is
	// missing: the test removes the appointments, the chain plans them again.
	if _, err := s.pf.f.DB.Write.Exec(`DELETE FROM live_recordings WHERE rule_id = ?`, rule.Id); err != nil {
		t.Fatal(err)
	}
	reread := time.Now()
	if err := s.ls.epg.Reimport(ctx, es.Id); err != nil {
		t.Fatal(err)
	}
	imported(es.Id, reread)
	want := seriesPlan(base, pre, time.Now())
	tsWait(t, 30*time.Second, "the plan through reconcile and expand", func() bool {
		return slices.Equal(starts(), want)
	})

	// (3) «Behalte die letzten 1» and an older recording of the rule.
	rec = send(t, s.h, http.MethodPatch, BasePath+"/live/rules/"+rule.Id, "p18", `{"keepLast":1}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("keepLast 1: %d %s", rec.Code, rec.Body.String())
	}
	const older = "01JFAKEREC00000000000RULE0"
	past := time.Now().Add(-72 * time.Hour)
	if _, err := s.pf.f.DB.Write.Exec(`INSERT INTO live_recordings (id, kind, rule_id, rule_key, profile_id, account_id,
		owner_age_limited, channel_id, channel_name, core_start, core_end, pre_minutes, post_minutes, title, state, bytes,
		created_at, updated_at, started_at, ended_at)
		VALUES (?, 'rule', ?, ?, ?, ?, 0, ?, 'Sim sim-eins', ?, ?, 0, 0, 'Testserie Beta', 'completed', 1000, 1, 1, ?, ?)`,
		older, rule.Id, "r:"+older, s.pf.f.P18.ID, s.pf.f.Account.ID, s.ch1, past.UnixMilli(), past.Add(45*time.Minute).UnixMilli(),
		past.UnixMilli(), past.Add(45*time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}

	// (4) The first appointment of an episode records on its own: the test brings it forward to now
	// (without pre- and post-roll) and has the planner read it again. It waits until reconcile and
	// expand are idle first: a reconcile after the move would put the appointment back to the time of
	// its airing (RD-09).
	tsWait(t, 30*time.Second, "reconcile and expand idle", func() bool {
		var n int
		err := s.pf.f.DB.Read.QueryRow(`SELECT count(*) FROM jobs WHERE type IN (?, ?) AND (state = 'running'
			OR (state = 'queued' AND run_after <= ?))`, reminder.JobReconcile, model.JobLiveDVRExpand,
			time.Now().Add(10*time.Second).UnixMilli()).Scan(&n)
		return err == nil && n == 0
	})
	var first ruleRow
	for _, r := range s.ruleRows(t, rule.Id, "scheduled") {
		if strings.HasPrefix(r.key, "ns:") {
			first = r
			break
		}
	}
	if first.id == "" {
		t.Fatal("no appointment with an episode key")
	}
	start := time.Now().Add(3 * time.Second).Truncate(time.Second)
	if _, err := s.pf.f.DB.Write.Exec(`UPDATE live_recordings SET core_start = ?, core_end = ?, pre_minutes = 0, post_minutes = 0,
		rev = rev + 1 WHERE id = ?`, start.UnixMilli(), start.Add(10*time.Second).UnixMilli(), first.id); err != nil {
		t.Fatal(err)
	}
	if err := s.ls.recordings.Replan(ctx, first.id); err != nil {
		t.Fatal(err)
	}
	done := s.waitRecording(t, first.id, 60*time.Second, "the end of the appointment of the rule", func(r gen.LiveRecording) bool {
		return r.State == gen.LiveRecordingStateCompleted || r.State == gen.LiveRecordingStateIncomplete ||
			r.State == gen.LiveRecordingStateFailed
	})
	if done.State != gen.LiveRecordingStateCompleted || deref(done.Bytes) == 0 || deref(done.RuleId) != rule.Id {
		t.Fatalf("the appointment of the rule ended %s with %d bytes (rule %s), want completed with bytes", done.State,
			deref(done.Bytes), deref(done.RuleId))
	}
	// «Behalte die letzten 1» right after the recording of the rule (11 8.2): the older one goes.
	tsWait(t, 10*time.Second, "the older recording beyond N", func() bool {
		var state string
		err := s.pf.f.DB.Read.QueryRow(`SELECT state FROM live_recordings WHERE id = ?`, older).Scan(&state)
		return err != nil || state == "deleting"
	})
	// The memory holds the episode (11 2.4, Z-4).
	episode := strings.TrimPrefix(first.key, "ns:")
	var remembered int
	if err := s.pf.f.DB.Read.QueryRow(`SELECT count(*) FROM live_rule_episodes WHERE rule_id = ?`, rule.Id).Scan(&remembered); err != nil ||
		remembered != 1 {
		t.Fatalf("memory of the rule: %d %v, want the recorded episode %s", remembered, err, episode)
	}

	// (5) The recording goes; the memory alone keeps the episode from being planned again.
	if rec := send(t, s.h, http.MethodDelete, BasePath+"/live/recordings/"+first.id, "p18", "", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete the recording: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := s.ls.recordings.Purge(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.ls.recordings.Expand(ctx); err != nil { // the daily run
		t.Fatal(err)
	}
	if slices.ContainsFunc(s.ruleRows(t, rule.Id), func(r ruleRow) bool { return r.key == first.key }) {
		t.Fatalf("the remembered episode %s is planned again", episode)
	}
	rec = send(t, s.h, http.MethodGet, BasePath+"/live/rules/"+rule.Id, "p18", "", nil)
	decode(t, rec, &rule)
	if rule.Skipped == nil || !slices.ContainsFunc(*rule.Skipped, func(sk gen.LiveRuleSkipped) bool {
		return sk.Reason == gen.AlreadyRecorded
	}) {
		t.Errorf("the rule names no airing skipped as already recorded: %s", rec.Body.String())
	}

	// (6) «Gedächtnis leeren»: the next run plans the episode again.
	if rec := send(t, s.h, http.MethodDelete, BasePath+"/live/rules/"+rule.Id+"/episodes", "p18", "", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("clear the memory: %d %s", rec.Code, rec.Body.String())
	}
	if err := s.ls.recordings.Expand(ctx); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(s.ruleRows(t, rule.Id, "scheduled"), func(r ruleRow) bool { return r.key == first.key }) {
		t.Errorf("after «Gedächtnis leeren» the episode %s is not planned again", episode)
	}
}
