package admin

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
	"github.com/slouchcat/slouchcat/server/internal/updater"
)

// answer sets what the fake updater says on every path of the multicast companion.
func (u *fakeUpdater) answer(code int, body string) {
	u.handle(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	})
}

func (u *fakeUpdater) handle(h http.HandlerFunc) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.multicast = h
}

func writeOrder(t *testing.T, dir string, o updater.CompanionOrder) {
	t.Helper()
	if err := updater.WriteJSON(filepath.Join(dir, updater.MulticastFile), o, 0o644); err != nil {
		t.Fatal(err)
	}
}

// What the updater says (concept 33 section 6.2): configured and the switch from GET /multicast (a
// 404 is an updater from before concept 33), without an updater unknown and missing. The rows of the
// table in section 7.1, with the state of the multicast companion itself, are
// TestMulticastStatesOverHTTP in package api.
func TestMulticastControl(t *testing.T) {
	ctx := context.Background()
	refusing := `{"configured":%s,"refusal":"env_drift","refusalMessage":"the image would change"}`
	for name, tc := range map[string]struct {
		code int
		body string
		want model.LiveMulticastControl
	}{
		"not configured, ready": {200, `{"configured":false,"order":{"phase":"idle"}}`, model.LiveMulticastControl{Configured: "no", Switch: "ready"}},
		"not configured, refuses": {200, strings.Replace(refusing, "%s", "false", 1),
			model.LiveMulticastControl{Configured: "no", Switch: "refuses", Code: "env_drift", Message: "the image would change"}},
		"configured, ready": {200, `{"configured":true}`, model.LiveMulticastControl{Configured: "yes", Switch: "ready"}},
		"configured, refuses": {200, strings.Replace(refusing, "%s", "true", 1),
			model.LiveMulticastControl{Configured: "yes", Switch: "refuses", Code: "env_drift", Message: "the image would change"}},
		"no compose labels: the updater cannot know": {200, `{"configured":false,"refusal":"no_compose_labels"}`,
			model.LiveMulticastControl{Configured: "unknown", Switch: "refuses", Code: "no_compose_labels"}},
		"outside the deploy folder: the labels still say it": {200, `{"configured":true,"refusal":"outside_deploy_dir"}`,
			model.LiveMulticastControl{Configured: "yes", Switch: "refuses", Code: "outside_deploy_dir"}},
		"a refusal that does not read": {200, `{"configured":true,"refusal":"Bad Code"}`,
			model.LiveMulticastControl{Configured: "yes", Switch: "refuses", Code: "companion_refused"}},
		"an updater before concept 33":  {404, `404 page not found`, model.LiveMulticastControl{Configured: "unknown", Switch: "outdated"}},
		"an updater that fails":         {500, `oops`, model.LiveMulticastControl{Configured: "unknown", Switch: "missing"}},
		"an answer that does not read":  {200, `not json`, model.LiveMulticastControl{Configured: "unknown", Switch: "missing"}},
		"an answer beyond the file cap": {200, `{"refusal":"` + strings.Repeat("a", updater.MaxFileBytes) + `"}`, model.LiveMulticastControl{Configured: "unknown", Switch: "missing"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			fu := newFakeUpdater(t)
			fu.answer(tc.code, tc.body)
			f.svc.WithUpdater(fu.URL, updaterDir(t, fakeUpdaterToken), nil)
			if got := f.svc.MulticastControl(ctx); got != tc.want {
				t.Errorf("control = %+v, want %+v", got, tc.want)
			}
		})
	}

	missing := model.LiveMulticastControl{Configured: "unknown", Switch: "missing"}
	f := newFixture(t)
	if got := f.svc.MulticastControl(ctx); got != missing {
		t.Errorf("without an updater: %+v", got)
	}
	fu := newFakeUpdater(t)
	fu.answer(200, `{"configured":true}`)
	f.svc.WithUpdater(fu.URL, updaterDir(t, "updater-FAKE-other-token"), nil)
	if got := f.svc.MulticastControl(ctx); got != missing {
		t.Errorf("with a refused token: %+v", got)
	}
	fu.Close()
	f.svc.WithUpdater(fu.URL, updaterDir(t, fakeUpdaterToken), nil)
	if got := f.svc.MulticastControl(ctx); got != missing {
		t.Errorf("with an updater that is down: %+v", got)
	}
}

// getLiveMulticast is polled: many reads ask the updater once per updaterProbeTTL, and a slow
// updater, which is busy and not missing, holds only the first read, for companionProbeWait; its
// answer is there for a later one.
func TestMulticastControlDoesNotHoldThePage(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	fu := newFakeUpdater(t)
	var calls atomic.Int32
	gate := make(chan struct{})
	fu.handle(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		<-gate
		_, _ = w.Write([]byte(`{"configured":true}`))
	})
	f.svc.WithUpdater(fu.URL, updaterDir(t, fakeUpdaterToken), nil)
	for i, limit := range []time.Duration{companionProbeWait + 2*time.Second, time.Second} {
		start := time.Now()
		if got := f.svc.MulticastControl(ctx); got != slowUpdater {
			t.Errorf("read %d before the first answer: %+v", i, got)
		}
		if d := time.Since(start); d > limit {
			t.Errorf("read %d with a hanging updater took %v", i, d)
		}
	}
	close(gate)
	waitForProbe(t, f.svc)
	for range 5 {
		if got := f.svc.MulticastControl(ctx); got.Switch != "ready" || got.Configured != "yes" {
			t.Errorf("after the answer: %+v", got)
		}
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("GET /multicast calls = %d, want one shared probe", n)
	}
}

// slowUpdater is a reachable updater that has not answered GET /multicast yet.
var slowUpdater = model.LiveMulticastControl{Configured: "unknown", Switch: "refuses", Code: "busy"}

// waitForProbe waits until the running probe of GET /multicast ended.
func waitForProbe(t *testing.T, s *Service) {
	t.Helper()
	c := &s.ops.updater.companion
	c.probeMu.Lock()
	done := c.probing
	c.probeMu.Unlock()
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the probe did not end")
	}
}

// A probe that ran out of time is no answer: an earlier one stays as long as the updater is
// reachable at all, without one the updater is busy; only an updater that is down is missing.
func TestMulticastControlTimeout(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	f.svc.now = func() time.Time { return now }
	fu := newFakeUpdater(t)
	hang := func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }
	fu.handle(hang)
	f.svc.WithUpdater(fu.URL, updaterDir(t, fakeUpdaterToken), nil)
	c := &f.svc.ops.updater.companion
	c.probeTimeout, c.probeWait = 50*time.Millisecond, 5*time.Second
	if got := f.svc.MulticastControl(ctx); got != slowUpdater {
		t.Errorf("no answer in time: %+v", got)
	}
	c.probeTimeout = 5 * time.Second
	fu.answer(200, `{"configured":true}`)
	good := model.LiveMulticastControl{Configured: "yes", Switch: "ready"}
	if got := f.svc.MulticastControl(ctx); got != good { // the timeout was not cached
		t.Errorf("after the timeout: %+v", got)
	}
	now = now.Add(updaterProbeTTL)
	c.probeTimeout = 50 * time.Millisecond
	fu.handle(hang)
	if got := f.svc.MulticastControl(ctx); got != good {
		t.Errorf("a timeout after a good answer: %+v", got)
	}
	// A slow body is a timeout as well.
	fu.handle(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	if got := f.svc.MulticastControl(ctx); got != good {
		t.Errorf("a body that does not come: %+v", got)
	}
	now = now.Add(updaterProbeTTL)
	fu.Close()
	if got := f.svc.MulticastControl(ctx); got.Switch != "missing" || got.Configured != "unknown" {
		t.Errorf("updater down: %+v", got)
	}
}

// What the updater said before an order ended, or before the next one began, is not shown with it,
// even within updaterProbeTTL.
func TestMulticastControlAfterAnOrder(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	f.svc.now = func() time.Time { return now }
	fu := newFakeUpdater(t)
	dir := updaterDir(t, fakeUpdaterToken)
	f.svc.WithUpdater(fu.URL, dir, nil)
	o := updater.CompanionOrder{Direction: updater.CompanionOff, Phase: updater.CompanionRemoving, StartedAt: now.Add(-time.Minute)}
	writeOrder(t, dir, o)
	fu.answer(200, `{"configured":true,"refusal":"busy"}`)
	if got := f.svc.MulticastControl(ctx); got.Configured != "yes" || got.Code != "busy" || got.Order.Phase != "removing" {
		t.Errorf("during the order: %+v", got)
	}
	o.Phase, o.FinishedAt = updater.CompanionDone, now
	writeOrder(t, dir, o)
	fu.answer(200, `{"configured":false}`)
	if got := f.svc.MulticastControl(ctx); got.Configured != "no" || got.Switch != "ready" || got.Order.Phase != "done" {
		t.Errorf("after the order: %+v", got)
	}
	writeOrder(t, dir, updater.CompanionOrder{Direction: updater.CompanionOn, Phase: updater.CompanionChecking, StartedAt: now.Add(time.Second)})
	fu.answer(200, `{"configured":false,"refusal":"busy"}`)
	if got := f.svc.MulticastControl(ctx); got.Code != "busy" {
		t.Errorf("during the next order: %+v", got)
	}
}

// A probe that runs when the answer is forgotten stores nothing: the next read asks again.
func TestForgottenMulticastProbeStoresNothing(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	fu := newFakeUpdater(t)
	entered, gate := make(chan struct{}), make(chan struct{})
	fu.handle(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-gate
		_, _ = w.Write([]byte(`{"configured":true}`))
	})
	f.svc.WithUpdater(fu.URL, updaterDir(t, fakeUpdaterToken), nil)
	c := &f.svc.ops.updater.companion
	c.probeWait = 10 * time.Millisecond
	f.svc.MulticastControl(ctx)
	<-entered
	c.probeMu.Lock()
	old := c.probing
	c.probeMu.Unlock()
	f.svc.forgetCompanionProbe()
	fu.answer(200, `{"configured":false}`)
	c.probeWait = 5 * time.Second
	want := model.LiveMulticastControl{Configured: "no", Switch: "ready"}
	if got := f.svc.MulticastControl(ctx); got != want {
		t.Errorf("after forgetting: %+v", got)
	}
	close(gate)
	<-old
	if got := f.svc.MulticastControl(ctx); got != want {
		t.Errorf("after the old probe ended: %+v", got)
	}
}

// The last order comes from multicast.json, not from the updater, and without the fields only the
// updater reads. A running one older than companionStaleAfter counts as failed while the updater
// does not answer, and still runs while it does.
func TestMulticastOrderFromTheSharedFolder(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	f.svc.now = func() time.Time { return now }
	fu := newFakeUpdater(t)
	fu.Close() // down
	dir := updaterDir(t, fakeUpdaterToken)
	f.svc.WithUpdater(fu.URL, dir, nil)
	order := func() *model.LiveMulticastOrder { t.Helper(); return f.svc.MulticastControl(ctx).Order }

	if o := order(); o != nil {
		t.Errorf("without multicast.json: %+v", o)
	}
	started, finished := now.Add(-time.Hour), now.Add(-50*time.Minute)
	writeOrder(t, dir, updater.CompanionOrder{Direction: updater.CompanionOff, Phase: updater.CompanionRolledBack,
		StartedAt: started, FinishedAt: finished, Code: updater.CodeUnhealthy, Message: "not healthy", EnvBackup: ".env.bak-vor-multicast-aus"})
	if o := order(); o == nil || o.Direction != "off" || o.Phase != "rolled_back" || o.Code != "unhealthy" || o.Message != "not healthy" ||
		!o.StartedAt.Equal(started) || !o.FinishedAt.Equal(finished) {
		t.Errorf("rolled back order: %+v", o)
	}
	for name, o := range map[string]updater.CompanionOrder{
		"idle":              {Phase: updater.CompanionIdle},
		"unknown phase":     {Direction: updater.CompanionOn, Phase: "dancing"},
		"unknown direction": {Direction: "sideways", Phase: updater.CompanionDone},
	} {
		writeOrder(t, dir, o)
		if got := order(); got != nil {
			t.Errorf("%s: %+v, want no order", name, got)
		}
	}

	running := updater.CompanionOrder{Direction: updater.CompanionOn, Phase: updater.CompanionWaiting, StartedAt: now.Add(-companionStaleAfter + time.Minute)}
	writeOrder(t, dir, running)
	if o := order(); o == nil || o.Phase != "waiting" || !errors.Is(f.svc.updaterRunning(ctx), model.ErrCompanionSwitching) {
		t.Errorf("running order, updater down: %+v", o)
	}
	running.StartedAt = now.Add(-companionStaleAfter)
	writeOrder(t, dir, running)
	if o := order(); o == nil || o.Phase != "failed" || o.Code != "" || !strings.Contains(o.Message, "waiting") || f.svc.updaterRunning(ctx) != nil {
		t.Errorf("stale running order, updater down: %+v", o)
	}
	up := newFakeUpdater(t)
	f.svc.WithUpdater(up.URL, dir, nil)
	if o := order(); o == nil || o.Phase != "waiting" || !errors.Is(f.svc.updaterRunning(ctx), model.ErrCompanionSwitching) {
		t.Errorf("stale running order, updater answers: %+v", o)
	}
}

// SwitchMulticast sends the direction without any parameter and maps the answers of the updater.
func TestSwitchMulticast(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	f.svc.now = func() time.Time { return now }
	if _, err := f.svc.SwitchMulticast(ctx, true); !errors.Is(err, model.ErrUpdaterUnavailable) {
		t.Errorf("without an updater: %v", err)
	}
	fu := newFakeUpdater(t)
	dir := updaterDir(t, fakeUpdaterToken)
	f.svc.WithUpdater(fu.URL, dir, nil)

	var got []string
	fu.handle(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.String())
		if r.ContentLength != 0 {
			t.Errorf("%s carries a body", r.URL.Path)
		}
		w.WriteHeader(http.StatusAccepted)
		direction := strings.TrimPrefix(r.URL.Path, updater.PathMulticast+"/")
		_, _ = w.Write([]byte(`{"direction":"` + direction + `","phase":"preparing","startedAt":"2026-12-22T12:00:00Z","envBackup":".env.bak"}`))
	})
	for _, on := range []bool{true, false} {
		want := map[bool]string{true: "on", false: "off"}[on]
		o, err := f.svc.SwitchMulticast(ctx, on)
		if err != nil || o.Direction != want || o.Phase != "preparing" || o.StartedAt == nil || !o.StartedAt.Equal(now) {
			t.Errorf("%s: %+v, %v", want, o, err)
		}
	}
	if strings.Join(got, ",") != "POST /multicast/on,POST /multicast/off" {
		t.Errorf("requests = %v", got)
	}

	// An accepted order whose answer does not read is still a running order.
	for _, body := range []string{`not json`, `{"phase":"idle"}`, `{"direction":"off","phase":"checking"}`} {
		fu.answer(http.StatusAccepted, body)
		if o, err := f.svc.SwitchMulticast(ctx, true); err != nil || o != (model.LiveMulticastOrder{Direction: "on", Phase: "checking"}) {
			t.Errorf("202 %s: %+v, %v", body, o, err)
		}
	}

	fu.answer(http.StatusUnprocessableEntity, `{"direction":"on","phase":"failed","code":"already_on","message":"already in the project"}`)
	var refused *model.UpdateRefusedError
	if _, err := f.svc.SwitchMulticast(ctx, true); !errors.As(err, &refused) || refused.Code != "already_on" || refused.Message != "already in the project" {
		t.Errorf("422: %v", err)
	}
	fu.answer(http.StatusUnprocessableEntity, `oops`)
	if _, err := f.svc.SwitchMulticast(ctx, true); !errors.As(err, &refused) || refused.Code != "companion_refused" {
		t.Errorf("422 without a code: %v", err)
	}
	fu.answer(http.StatusNotFound, `404 page not found`)
	if _, err := f.svc.SwitchMulticast(ctx, true); !errors.Is(err, model.ErrUpdaterOutdated) {
		t.Errorf("404: %v", err)
	}
	fu.answer(http.StatusInternalServerError, `oops`)
	if _, err := f.svc.SwitchMulticast(ctx, true); !errors.Is(err, model.ErrUpdaterUnavailable) {
		t.Errorf("500: %v", err)
	}

	// 409: the updater runs its own update, or paused after an order that just ended.
	fu.answer(http.StatusConflict, `{"phase":"idle","code":"busy"}`)
	if _, err := f.svc.SwitchMulticast(ctx, true); !errors.Is(err, model.ErrUpdateRunning) {
		t.Errorf("409 without an order: %v", err)
	}
	ended := updater.CompanionOrder{Direction: updater.CompanionOff, Phase: updater.CompanionDone, StartedAt: now.Add(-time.Minute), FinishedAt: now.Add(-30 * time.Second)}
	writeOrder(t, dir, ended)
	if _, err := f.svc.SwitchMulticast(ctx, true); !errors.Is(err, model.ErrCompanionSwitching) {
		t.Errorf("409 in the pause: %v", err)
	}
	ended.FinishedAt = now.Add(-10 * time.Minute)
	writeOrder(t, dir, ended)
	if _, err := f.svc.SwitchMulticast(ctx, true); !errors.Is(err, model.ErrUpdateRunning) {
		t.Errorf("409 long after an order: %v", err)
	}

	// A caller that leaves does not take the order back.
	fu.answer(http.StatusAccepted, `{"direction":"on","phase":"preparing"}`)
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if o, err := f.svc.SwitchMulticast(gone, true); err != nil || o.Phase != "preparing" {
		t.Errorf("caller left: %+v, %v", o, err)
	}
	fu.Close()
	if _, err := f.svc.SwitchMulticast(ctx, true); !errors.Is(err, model.ErrUpdaterUnavailable) {
		t.Errorf("updater down: %v", err)
	}
}

// An order for the multicast companion excludes an install, a restart, a restore and a backup, and
// each of them excludes the order (concept 33 section 4.3), without a gap between the answer of the
// updater and the first read of multicast.json.
func TestSwitchMulticastExclusion(t *testing.T) {
	a := newActivityFixture(t)
	a.svc.WithBackups(t.TempDir(), "test").WithSystem(SystemSource{Version: "1.15.0"})
	a.svc.WithRestart(func() {})
	backup, err := a.svc.CreateBackup(a.ctx, model.BackupRequest{})
	if err != nil {
		t.Fatal(err)
	}
	fu := newFakeUpdater(t)
	dir := updaterDir(t, fakeUpdaterToken)
	a.svc.WithUpdater(fu.URL, dir, nil)
	var orders atomic.Int32
	entered, gate := make(chan struct{}), make(chan struct{})
	running := updater.CompanionOrder{Direction: updater.CompanionOn, Phase: updater.CompanionPreparing, StartedAt: a.now}
	fu.handle(func(w http.ResponseWriter, _ *http.Request) {
		orders.Add(1)
		close(entered)
		<-gate
		writeOrder(t, dir, running) // the updater writes the order before it answers
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"direction":"on","phase":"preparing"}`))
	})

	refusedOrder := func(when string, want error) {
		t.Helper()
		if _, err := a.svc.SwitchMulticast(a.ctx, true); !errors.Is(err, want) {
			t.Errorf("order %s = %v, want %v", when, err, want)
		}
	}
	a.svc.backups.mu.Lock()
	refusedOrder("during a backup", model.ErrBackupBusy)
	a.svc.ops.updater.starting.Store(true)
	refusedOrder("while an install starts", model.ErrUpdateRunning)
	a.svc.ops.updater.starting.Store(false)
	a.svc.backups.mu.Unlock()
	a.svc.backups.restartPending.Store(true)
	refusedOrder("with a restart pending", model.ErrRestartPending)
	a.svc.backups.restartPending.Store(false)
	writeState(t, dir, updater.State{Phase: updater.PhasePulling, From: "1.15.0", To: "1.16.0", StartedAt: a.now.Add(-time.Minute)})
	refusedOrder("during an install", model.ErrUpdateRunning)
	if err := os.Remove(filepath.Join(dir, updater.StateFile)); err != nil {
		t.Fatal(err)
	}
	if n := orders.Load(); n != 0 {
		t.Fatalf("a refused order reached the updater %d times", n)
	}

	others := func(when string) {
		t.Helper()
		_, install := a.svc.InstallUpdate(a.ctx)
		_, restart := a.svc.RestartServer(a.ctx, a.f.Account.ID)
		_, create := a.svc.CreateBackup(a.ctx, model.BackupRequest{})
		_, restore := a.svc.RestoreBackup(a.ctx, backup.Name, "")
		_, upload := a.svc.RestoreBackupUpload(a.ctx, strings.NewReader("no archive"), "")
		_, order := a.svc.SwitchMulticast(a.ctx, false)
		for name, err := range map[string]error{"install": install, "restart": restart, "backup": create,
			"restore": restore, "restore of an upload": upload, "second order": order} {
			if !errors.Is(err, model.ErrCompanionSwitching) {
				t.Errorf("%s %s = %v, want ErrCompanionSwitching", name, when, err)
			}
		}
	}
	done := make(chan error, 1)
	go func() {
		_, err := a.svc.SwitchMulticast(a.ctx, true)
		done <- err
	}()
	<-entered
	others("while the order starts")
	close(gate)
	if err := <-done; err != nil {
		t.Fatalf("order: %v", err)
	}
	others("during the order")
	if _, install := fu.calls(); install != 0 || orders.Load() != 1 {
		t.Errorf("installs %d, orders %d reached the updater", install, orders.Load())
	}

	// Once it ended, all goes through again.
	running.Phase, running.FinishedAt = updater.CompanionFailed, a.now
	writeOrder(t, dir, running)
	if _, err := a.svc.CreateBackup(a.ctx, model.BackupRequest{}); err != nil {
		t.Errorf("backup after the order: %v", err)
	}
	if _, err := a.svc.InstallUpdate(a.ctx); err != nil {
		t.Errorf("install after the order: %v", err)
	}
}

// A failed order raises no event (concept 33 section 4.4): neither the watch nor a read sends one.
func TestFailedMulticastOrderRaisesNoEvent(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	fu := newFakeUpdater(t)
	dir := updaterDir(t, fakeUpdaterToken)
	var sent atomic.Int32
	f.svc.WithUpdater(fu.URL, dir, func(context.Context, model.UpdateInstall) error {
		sent.Add(1)
		return nil
	})
	f.svc.ops.updater.watchEvery = 5 * time.Millisecond
	at := time.Now().UTC()
	writeOrder(t, dir, updater.CompanionOrder{Direction: updater.CompanionOn, Phase: updater.CompanionRolledBack,
		StartedAt: at, FinishedAt: at.Add(time.Second), Code: updater.CodeUnhealthy})
	if o := f.svc.MulticastControl(ctx).Order; o == nil || o.Phase != "rolled_back" {
		t.Errorf("order = %+v", o)
	}
	if _, err := f.svc.UpdateState(ctx); err != nil {
		t.Error(err)
	}
	// The time is for the watch alone, not for the database of the fixture.
	watchCtx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	f.svc.WatchUpdateInstall(watchCtx)
	if n := sent.Load(); n != 0 {
		t.Errorf("events = %d, want none", n)
	}
}

// The wizard treats a running order like an install: it is finished, the restart is left to the
// administration.
func TestFinishSetupDuringAMulticastOrder(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.svc.WithBackups(t.TempDir(), "test").WithRestart(func() { t.Error("restarted during the order") })
	f.svc.WithSystem(SystemSource{HWChoice: "auto", Caps: transcode.Capabilities{Backend: transcode.BackendSoftware}})
	owner := guidedSetup(t, f)
	if _, err := f.svc.CreateLibrary(ctx, *setupRequest().Library); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.UpdateSettings(ctx, model.AdminSettingsUpdate{TranscodeHW: new("qsv")}); err != nil {
		t.Fatal(err)
	}
	dir := updaterDir(t, fakeUpdaterToken)
	f.svc.WithUpdater(newFakeUpdater(t).URL, dir, nil)
	writeOrder(t, dir, updater.CompanionOrder{Direction: updater.CompanionOn, Phase: updater.CompanionWaiting, StartedAt: f.svc.now()})
	done, err := f.svc.FinishSetup(ctx, owner)
	if err != nil || done.Restart != model.SetupRestartBusy {
		t.Errorf("finish = %+v, %v", done, err)
	}
	if pending, _ := f.svc.SetupPending(ctx); pending {
		t.Error("still pending after finish")
	}
}
