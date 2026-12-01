//go:build livetest

package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// Stage 3 end to end against the source simulator (concept 28, plan of stage 3 P8): the reception
// as main wires it, on the real clock of the stream management (1 s), through the HTTP of the
// contract. A permanent channel starts at boot without a viewer; a scheduled channel starts inside
// its window and stops after it; «automatisch» takes the favourite of a watching profile; a low cap
// of receivers defers a permanent channel, a viewer makes the other give way, and a raised cap
// brings both back; a broken source switches the viewer's stream to the fallback with the notice
// source_switched in the heartbeat; a neighbour is preloaded after the dwell only from a source
// with the switch on; the administrator switches a receiver to its next source. Runs with
// `go test -tags livetest ./internal/api -run Sim`.

// rcpSim is a fixture with one set of live services that reaches the simulator: the fixture's own
// set is shut down, so exactly one reception runs on the database.
type rcpSim struct {
	t   *testing.T
	pf  profileFixture
	sim *livetest.Sim
	ls  *liveServices
	h   http.Handler
	ch  map[string]int64 // simulator channel → live channel
	src map[string]int64 // simulator channel → source
	// local is the guard of the catalogue: the simulator's address is no home network target.
	local func(string) bool
}

// newReceptionSim starts the simulator with the channels names, each as a source of its own with a
// channel numbered 11, 12, … in that order.
func newReceptionSim(t *testing.T, names ...string) *rcpSim {
	t.Helper()
	sim, err := livetest.Start(livetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sim.Close)
	remove, err := netguard.AllowTestTarget(netip.MustParseAddrPort(sim.Addr()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
	for _, name := range names {
		l, err := livetest.ParseLoop(name, livetest.Synthetic(livetest.SynthOptions{GOP: time.Second, Duration: 8 * time.Second}))
		if err != nil {
			t.Fatal(err)
		}
		if err := sim.AddChannel(livetest.Channel{Name: name, Loop: l}); err != nil {
			t.Fatal(err)
		}
	}
	pf := newProfileFixture(t)
	// The fixture's own reception reads the same database: shut it down, so its clock starts
	// nothing (a start after the shutdown is refused without a word).
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pf.live.streams.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	simHost := netip.MustParseAddrPort(sim.Addr()).Addr().String()
	s := &rcpSim{t: t, pf: pf, sim: sim, ch: map[string]int64{}, src: map[string]int64{},
		local: func(host string) bool { return host != simHost && catalog.LocalHost(host) }}
	s.boot()
	str := func(v string) *string { return &v }
	for i, name := range names {
		n := 11 + i
		src, err := s.ls.cat.CreateSource(context.Background(), model.LiveSourceWrite{Kind: str("single"), Name: str("Simulator " + name),
			URL: str(sim.URL("/ts/" + name)), NewChannelName: str("Sim " + name), NewChannelNumber: &n})
		if err != nil {
			t.Fatal(err)
		}
		s.src[name] = src.ID
	}
	page, err := s.ls.cat.AdminChannels(context.Background(), model.AdminLiveChannelQuery{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range page.Items {
		if name, ok := strings.CutPrefix(c.Name, "Sim "); ok {
			s.ch[name] = c.ID
		}
	}
	for _, name := range names {
		if s.ch[name] == 0 {
			t.Fatalf("simulator channel %s missing in %+v", name, page.Items)
		}
	}
	return s
}

// boot builds the live services on the fixture's database as main does at a start of the server
// and the handler on them; a running set is shut down first (a restart).
func (s *rcpSim) boot() {
	t := s.t
	t.Helper()
	if s.ls != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.ls.streams.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}
	}
	s.ls = newLiveServices(t, s.pf.f, s.pf.ring, s.pf.queue, s.pf.pb, s.pf.admin, s.pf.a, liveOptions{local: s.local, notify: s.pf.notifySvc})
	o := s.pf.opts
	o.Live, o.LiveAdmin = s.ls.api()
	s.ls.wireManage(&o)
	s.ls.wireReception(&o)
	s.h = NewHandler(o)
}

// do sends a request as the owner and checks the status.
func (s *rcpSim) do(method, path, body string, want int) *gen.Problem {
	s.t.Helper()
	rec := send(s.t, s.h, method, BasePath+path, "p18", body, nil)
	if rec.Code != want {
		s.t.Fatalf("%s %s: %d %s, want %d", method, path, rec.Code, rec.Body.String(), want)
	}
	if rec.Code >= 400 {
		var p gen.Problem
		decode(s.t, rec, &p)
		return &p
	}
	return nil
}

// ingest returns the receiver of a channel in listLiveIngests, nil without one.
func (s *rcpSim) ingest(ch int64) *gen.LiveIngest {
	s.t.Helper()
	var list []gen.LiveIngest
	decode(s.t, send(s.t, s.h, http.MethodGet, BasePath+"/admin/live/ingests", "p18", "", nil), &list)
	for i := range list {
		if list[i].ChannelId == ch {
			return &list[i]
		}
	}
	return nil
}

// wait polls cond every 100 ms for up to within.
func (s *rcpSim) wait(within time.Duration, what string, cond func() bool) {
	s.t.Helper()
	waitUntil(s.t, within, what, cond)
}

// running reports whether ch has a running receiver held for reason.
func (s *rcpSim) running(ch int64, reason gen.LiveHoldReason) bool {
	in := s.ingest(ch)
	return in != nil && in.State == gen.LiveIngestStateRunning && slices.Contains(in.Reasons, reason)
}

// held reports whether ch has a receiver in any state held for reason.
func (s *rcpSim) held(ch int64, reason gen.LiveHoldReason) bool {
	in := s.ingest(ch)
	return in != nil && slices.Contains(in.Reasons, reason)
}

// deferred returns the cause of the deferral of ch, "" when it is not deferred.
func (s *rcpSim) deferred(ch int64) string {
	in := s.ingest(ch)
	if in == nil || in.State != gen.LiveIngestStateDeferred || in.Deferred == nil {
		return ""
	}
	return string(in.Deferred.Cause)
}

// session starts a live session of the profile of token on ch with the given zap list (JSON or "").
func (s *rcpSim) session(token string, ch int64, zapList string) gen.LiveSession {
	s.t.Helper()
	body := fmt.Sprintf(`{"channelId":%d,"capabilities":{"video":["h264"],"audio":["aac"],"hls":"mse"}`, ch)
	if zapList != "" {
		body += `,"zapList":` + zapList
	}
	rec := send(s.t, s.h, http.MethodPost, BasePath+"/live/sessions", token, body+"}", nil)
	if rec.Code != http.StatusCreated {
		s.t.Fatalf("createLiveSession %s on %d: %d %s", token, ch, rec.Code, rec.Body.String())
	}
	var ls gen.LiveSession
	decode(s.t, rec, &ls)
	return ls
}

// beat sends a heartbeat (the server allows one every 2 s on average) and returns it.
func (s *rcpSim) beat(token string, ls gen.LiveSession) gen.LiveHeartbeat {
	s.t.Helper()
	time.Sleep(2100 * time.Millisecond)
	rec := send(s.t, s.h, http.MethodPost, BasePath+"/live/sessions/"+ls.Id+"/heartbeat", token, `{"playing":true}`, nil)
	var hb gen.LiveHeartbeat
	if rec.Code != http.StatusOK {
		s.t.Fatalf("heartbeat: %d %s", rec.Code, rec.Body.String())
	}
	decode(s.t, rec, &hb)
	return hb
}

// waitPlaying beats until the session is live.
func (s *rcpSim) waitPlaying(token string, ls gen.LiveSession) {
	s.t.Helper()
	for range 10 {
		if s.beat(token, ls).State == gen.LiveSessionStateLive {
			return
		}
	}
	s.t.Fatalf("session %s not live within 21 s", ls.Id)
}

// keepWatching beats the session every 2.1 s in the background until the test ends, so a long
// wait does not end it (a session without a heartbeat ends after its timeout).
func (s *rcpSim) keepWatching(token string, ls gen.LiveSession) {
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(2100 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				req := httptest.NewRequest(http.MethodPost, BasePath+"/live/sessions/"+ls.Id+"/heartbeat", strings.NewReader(`{"playing":true}`))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set(CSRFHeader, CSRFHeaderValue)
				req.AddCookie(&http.Cookie{Name: SessionCookie, Value: token})
				s.h.ServeHTTP(httptest.NewRecorder(), req)
			}
		}
	}()
	s.t.Cleanup(func() {
		close(stop)
		<-done
	})
}

// events returns the log of the stream management (listLiveEvents) of kind on ch.
func (s *rcpSim) events(ch int64, kind string) []gen.LiveEvent {
	s.t.Helper()
	var page struct {
		Items []gen.LiveEvent `json:"items"`
	}
	decode(s.t, send(s.t, s.h, http.MethodGet, BasePath+"/admin/live/events?limit=200", "p18", "", nil), &page)
	var out []gen.LiveEvent
	for _, e := range page.Items {
		if e.Kind == kind && e.ChannelId != nil && *e.ChannelId == ch {
			out = append(out, e)
		}
	}
	return out
}

// open is the number of open simulator connections of the channel name.
func (s *rcpSim) open(name string) int { return s.sim.ChannelStats(name).Open }

// A permanent channel starts at the boot of the server without a viewer and without a request
// (LTV-002.12, AK-L-065 without recordings); another start of the server takes it up again.
func TestLiveReceptionPermanentAtBootSim(t *testing.T) {
	t.Parallel()
	s := newReceptionSim(t, "dauer", "bedarf")
	s.do(http.MethodPatch, fmt.Sprint("/admin/live/channels/", s.ch["dauer"]), `{"strategy":"permanent"}`, http.StatusOK)
	s.wait(5*time.Second, "permanent within 5 s of the change", func() bool { return s.running(s.ch["dauer"], gen.LiveHoldReasonPermanent) })
	s.boot()
	t0 := time.Now()
	s.wait(10*time.Second, "permanent after the boot", func() bool { return s.running(s.ch["dauer"], gen.LiveHoldReasonPermanent) })
	if in := s.ingest(s.ch["dauer"]); in.Viewers != 0 || len(in.Reasons) != 1 {
		t.Errorf("permanent receiver %+v, want no viewer and the one reason permanent", in)
	}
	t.Logf("permanent channel running %s after the boot", time.Since(t0).Round(time.Millisecond))
	if s.ingest(s.ch["bedarf"]) != nil || s.open("bedarf") != 0 {
		t.Errorf("the channel on demand has a receiver without a viewer")
	}
	s.wait(2*time.Second, "one connection of the permanent channel", func() bool { return s.open("dauer") == 1 })
}

// A scheduled channel starts inside its window (minutes in the zone of the schedule) and stops at
// its end without a grace time (AK-L-007, 04 5.3).
func TestLiveReceptionScheduledWindowSim(t *testing.T) {
	t.Parallel()
	s := newReceptionSim(t, "plan")
	now := time.Now().UTC()
	if left := time.Duration(60-now.Second()) * time.Second; left < 15*time.Second {
		time.Sleep(left + 100*time.Millisecond) // a full minute for the window
		now = time.Now().UTC()
	}
	clock := func(m int) string {
		if m == 24*60 {
			return "24:00"
		}
		return fmt.Sprintf("%02d:%02d", m/60, m%60)
	}
	start := now.Hour()*60 + now.Minute()
	weekday := int(now.Weekday()+6)%7 + 1 // ISO: Monday 1 … Sunday 7
	end := now.Truncate(time.Minute).Add(time.Minute)
	var sc gen.LiveSchedule
	rec := send(t, s.h, http.MethodPost, BasePath+"/admin/live/schedules", "p18", fmt.Sprintf(
		`{"name":"Fiktiv-Jetzt","timeZone":"UTC","windows":[{"weekdays":[%d],"from":"%s","to":"%s"}]}`, weekday, clock(start), clock(start+1)), nil)
	decode(t, rec, &sc)
	if rec.Code != http.StatusCreated {
		t.Fatalf("schedule: %d %s", rec.Code, rec.Body.String())
	}
	s.do(http.MethodPatch, fmt.Sprint("/admin/live/channels/", s.ch["plan"]), fmt.Sprintf(`{"strategy":"scheduled","scheduleId":%d}`, sc.Id), http.StatusOK)
	s.wait(5*time.Second, "scheduled inside its window", func() bool { return s.running(s.ch["plan"], gen.LiveHoldReasonScheduled) })
	if in := s.ingest(s.ch["plan"]); in.ScheduleName == nil || *in.ScheduleName != "Fiktiv-Jetzt" {
		t.Errorf("scheduled receiver %+v, want the schedule name", in)
	}
	time.Sleep(time.Until(end))
	s.wait(5*time.Second, "the receiver ends with its window", func() bool { return s.ingest(s.ch["plan"]) == nil })
	s.wait(2*time.Second, "no connection after the window", func() bool { return s.open("plan") == 0 })
}

// «Automatisch» keeps the favourite of a watching profile ready without a viewer (LTV-002.04,
// 04 6.2), from a source with the switch «Vorladen» on; a channel on demand is never taken.
func TestLiveReceptionAutomaticFavouriteSim(t *testing.T) {
	t.Parallel()
	s := newReceptionSim(t, "schauen", "auto", "andere")
	s.do(http.MethodPatch, "/admin/live/config", `{"reception":{"automaticKeep":1,"automaticFavorites":true}}`, http.StatusOK)
	s.do(http.MethodPatch, fmt.Sprint("/admin/live/channels/", s.ch["auto"]), `{"strategy":"automatic"}`, http.StatusOK)
	// «Automatisch» is precautionary: only from a source with the switch «Vorladen» on (NF-2).
	s.do(http.MethodPatch, fmt.Sprint("/admin/live/sources/", s.src["auto"]), `{"preloadEnabled":true}`, http.StatusOK)
	for _, name := range []string{"andere", "auto"} {
		if rec := send(t, s.h, http.MethodPut, fmt.Sprint(BasePath, "/live/favorites/", s.ch[name]), "pa2", "", nil); rec.Code != http.StatusNoContent {
			t.Fatalf("favourite %s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	// A check of a resting favourite (05 9.5) may hold it for a moment; «automatisch» does not.
	time.Sleep(1500 * time.Millisecond)
	if s.held(s.ch["auto"], gen.LiveHoldReasonAutomatic) {
		t.Fatal("«automatisch» runs while nobody watches")
	}
	ls := s.session("pa2", s.ch["schauen"], "")
	s.waitPlaying("pa2", ls)
	s.wait(5*time.Second, "the favourite «automatisch» of the watching profile", func() bool {
		return s.running(s.ch["auto"], gen.LiveHoldReasonAutomatic)
	})
	if in := s.ingest(s.ch["auto"]); in.Viewers != 0 {
		t.Errorf("automatic receiver %+v, want no viewer", in)
	}
	if s.held(s.ch["andere"], gen.LiveHoldReasonAutomatic) {
		t.Error("a favourite on demand is held «automatisch»")
	}
}

// With a cap of one receiver the second permanent channel is deferred (capacity); a viewer of a
// third channel makes the running permanent channel give way (yielded, E-28-30 (a)) and plays; a
// raised cap brings both back by themselves after 60 s of admission (AK-L-314, -334). The
// diagnosis and the overview show the deferred channels, the log names deferred and resumed.
func TestLiveReceptionDeferralSim(t *testing.T) {
	t.Parallel()
	s := newReceptionSim(t, "dauer-a", "dauer-b", "zuschauer")
	a, b, v := s.ch["dauer-a"], s.ch["dauer-b"], s.ch["zuschauer"]
	s.do(http.MethodPatch, "/admin/live/config", `{"reception":{"maxIngests":1}}`, http.StatusOK)
	for _, ch := range []int64{a, b} {
		s.do(http.MethodPatch, fmt.Sprint("/admin/live/channels/", ch), `{"strategy":"permanent"}`, http.StatusOK)
	}
	s.wait(5*time.Second, "the first permanent channel runs, the second is deferred", func() bool {
		return s.running(a, gen.LiveHoldReasonPermanent) && s.deferred(b) == model.LiveDeferredCapacity
	})
	ls := s.session("p18", v, "")
	s.waitPlaying("p18", ls)
	s.keepWatching("p18", ls)
	s.wait(5*time.Second, "the permanent channel gave way to the viewer", func() bool { return s.deferred(a) == model.LiveDeferredYielded })
	if in := s.ingest(v); in == nil || in.Viewers != 1 || s.open("dauer-a")+s.open("dauer-b") != 0 {
		t.Fatalf("viewer's receiver %+v, permanent connections %d", in, s.open("dauer-a")+s.open("dauer-b"))
	}
	var diag gen.LiveDiagnostics
	decode(t, send(t, s.h, http.MethodGet, BasePath+"/admin/live/diagnostics", "p18", "", nil), &diag)
	if diag.Deferred == nil || len(*diag.Deferred) != 2 {
		t.Errorf("diagnosis deferred %+v, want both permanent channels", diag.Deferred)
	}
	var ov gen.LiveOverview
	decode(t, send(t, s.h, http.MethodGet, BasePath+"/admin/live/overview", "p18", "", nil), &ov)
	if ov.DeferredPermanent == nil || ov.DeferredPermanent.Count != 2 {
		t.Errorf("overview deferredPermanent %+v, want 2", ov.DeferredPermanent)
	}
	s.do(http.MethodPatch, "/admin/live/config", `{"reception":{"maxIngests":3}}`, http.StatusOK)
	t0 := time.Now()
	s.wait(75*time.Second, "both permanent channels back", func() bool {
		return s.running(a, gen.LiveHoldReasonPermanent) && s.running(b, gen.LiveHoldReasonPermanent)
	})
	if d := time.Since(t0); d < 55*time.Second {
		t.Errorf("resumed after %s, want after 60 s of admission without a break", d)
	}
	if in := s.ingest(v); in == nil || in.Viewers != 1 {
		t.Errorf("the viewer's receiver after the resume: %+v", in)
	}
	s.wait(5*time.Second, "the log names the deferral and the resume", func() bool {
		return len(s.events(a, "deferred")) > 0 && len(s.events(a, "resumed")) > 0 && len(s.events(b, "resumed")) > 0
	})
}

// The source of rank 1 breaks off while a viewer watches: the stream goes on with the fallback in
// the same session, the heartbeat carries the notice source_switched, the log names the switch
// and the quarantine with the host only (AK-L-024 (a), -100, -102); while the first source rests in
// quarantine the administrator has no other source to switch to (409, W-2).
func TestLiveReceptionFallbackSim(t *testing.T) {
	t.Parallel()
	s := newReceptionSim(t, "haupt", "ersatz")
	ch := s.ch["haupt"]
	rec := send(t, s.h, http.MethodPost, BasePath+"/admin/live/channels/merge?confirm=0", "p18",
		fmt.Sprintf(`{"keepId":%d,"mergeIds":[%d]}`, ch, s.ch["ersatz"]), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("merge: %d %s", rec.Code, rec.Body.String())
	}
	ls := s.session("p18", ch, "")
	s.waitPlaying("p18", ls)
	if s.open("haupt") != 1 || s.open("ersatz") != 0 {
		t.Fatalf("connections haupt %d ersatz %d, want the first in rank", s.open("haupt"), s.open("ersatz"))
	}
	_ = s.sim.SetFault("haupt", livetest.Fault{Status: 503}) // haupt stays away
	s.sim.Drop("haupt")
	s.wait(5*time.Second, "the stream on the fallback", func() bool { return s.open("ersatz") == 1 && s.open("haupt") == 0 })
	notice := false
	for i := 0; i < 5 && !notice; i++ {
		hb := s.beat("p18", ls)
		notice = hb.Notices != nil && slices.Contains(*hb.Notices, gen.LiveHeartbeatNoticesSourceSwitched)
		if hb.State != gen.LiveSessionStateLive && hb.State != gen.LiveSessionStateStarting {
			t.Fatalf("session after the switch: %s", hb.State)
		}
	}
	if !notice {
		t.Error("no heartbeat named source_switched")
	}
	simHost := netip.MustParseAddrPort(s.sim.Addr()).Addr().String()
	s.wait(5*time.Second, "the log names the switch and the quarantine", func() bool {
		return len(s.events(ch, "source_switched")) > 0 && len(s.events(ch, "quarantine")) > 0
	})
	for _, kind := range []string{"source_switched", "quarantine"} {
		for _, e := range s.events(ch, kind) {
			if e.Host != nil && *e.Host != simHost {
				t.Errorf("event %s host %q, want only the host %s", kind, *e.Host, simHost)
			}
		}
	}
	body := send(t, s.h, http.MethodGet, BasePath+"/admin/live/events?limit=200", "p18", "", nil).Body.String()
	if strings.Contains(body, "/ts/") || strings.Contains(body, s.sim.Addr()+"/") {
		t.Errorf("the log carries a path of a source: %.400s", body)
	}
	p := s.do(http.MethodPost, fmt.Sprint("/admin/live/ingests/", ch, "/next-source"), "", http.StatusConflict)
	if p.Reason == nil || *p.Reason != model.LiveConflictNoOtherSource {
		t.Errorf("switch while the first source rests in quarantine: %+v, want no_other_source", p)
	}
	var diag gen.LiveDiagnostics
	decode(t, send(t, s.h, http.MethodGet, BasePath+"/admin/live/diagnostics", "p18", "", nil), &diag)
	if diag.Days7.Switches == nil || *diag.Days7.Switches < 1 {
		t.Errorf("diagnosis switches %v, want at least 1", diag.Days7.Switches)
	}
}

// The administrator switches a receiver with a viewer to its next source (LA-12): the viewer stays,
// the heartbeat names source_switched, one connection at a time; a channel without a further
// source answers 409 no_other_source and keeps its stream.
func TestLiveReceptionAdminSwitchSim(t *testing.T) {
	t.Parallel()
	s := newReceptionSim(t, "eins", "zwei", "allein")
	ch := s.ch["eins"]
	if rec := send(t, s.h, http.MethodPost, BasePath+"/admin/live/channels/merge?confirm=0", "p18",
		fmt.Sprintf(`{"keepId":%d,"mergeIds":[%d]}`, ch, s.ch["zwei"]), nil); rec.Code != http.StatusOK {
		t.Fatalf("merge: %d %s", rec.Code, rec.Body.String())
	}
	ls := s.session("p18", ch, "")
	s.waitPlaying("p18", ls)
	s.do(http.MethodPost, fmt.Sprint("/admin/live/ingests/", ch, "/next-source"), "", http.StatusNoContent)
	s.wait(5*time.Second, "the receiver on the next source", func() bool { return s.open("zwei") == 1 && s.open("eins") == 0 })
	notice := false
	for i := 0; i < 5 && !notice; i++ {
		hb := s.beat("p18", ls)
		notice = hb.Notices != nil && slices.Contains(*hb.Notices, gen.LiveHeartbeatNoticesSourceSwitched)
	}
	if !notice {
		t.Error("no heartbeat named source_switched after the switch by the administrator")
	}
	if in := s.ingest(ch); in == nil || in.Viewers != 1 {
		t.Errorf("receiver after the switch %+v, want the viewer kept", in)
	}
	s.wait(5*time.Second, "the log names the switch by the administrator", func() bool {
		for _, e := range s.events(ch, "source_switched") {
			if e.Code != nil && *e.Code == "admin" {
				return true
			}
		}
		return false
	})
	alone := s.session("pg18", s.ch["allein"], "")
	s.waitPlaying("pg18", alone)
	p := s.do(http.MethodPost, fmt.Sprint("/admin/live/ingests/", s.ch["allein"], "/next-source"), "", http.StatusConflict)
	if p.Reason == nil || *p.Reason != model.LiveConflictNoOtherSource || s.open("allein") != 1 {
		t.Errorf("switch without a further source: %+v, connections %d", p, s.open("allein"))
	}
}

// Preloading (E-28-02 (b), E-28-29 (b), NF-2): a session on a favourite list preloads its
// neighbour after the dwell of 2 s once its channel runs, only from a source with the switch
// «Vorladen» on; the neighbour from a source with the switch off gets nothing (AK-L-008 (a),
// -089, -316).
func TestLiveReceptionPreloadSim(t *testing.T) {
	t.Parallel()
	s := newReceptionSim(t, "mitte", "nachbar", "aus")
	for _, name := range []string{"mitte", "nachbar"} {
		s.do(http.MethodPatch, fmt.Sprint("/admin/live/sources/", s.src[name]), `{"preloadEnabled":true}`, http.StatusOK)
	}
	for _, name := range []string{"mitte", "nachbar", "aus"} {
		if rec := send(t, s.h, http.MethodPut, fmt.Sprint(BasePath, "/live/favorites/", s.ch[name]), "pa2", "", nil); rec.Code != http.StatusNoContent {
			t.Fatalf("favourite %s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	ls := s.session("pa2", s.ch["mitte"], `{"kind":"favorites"}`)
	t0 := time.Now()
	s.waitPlaying("pa2", ls)
	s.wait(10*time.Second, "the neighbour preloaded", func() bool { return s.running(s.ch["nachbar"], gen.LiveHoldReasonPreload) })
	if d := time.Since(t0); d < 2*time.Second {
		t.Errorf("preloaded %s after the start, want after the dwell of 2 s", d)
	}
	if in := s.ingest(s.ch["nachbar"]); in.Viewers != 0 {
		t.Errorf("preloaded receiver %+v, want no viewer", in)
	}
	time.Sleep(2 * time.Second)
	if s.held(s.ch["aus"], gen.LiveHoldReasonPreload) {
		t.Error("a neighbour from a source with the switch off was preloaded")
	}
	var ov gen.LiveOverview
	decode(t, send(t, s.h, http.MethodGet, BasePath+"/admin/live/overview", "pa2", "", nil), &ov)
	if ov.Counts.PrecautionIngests == nil || *ov.Counts.PrecautionIngests != 1 {
		t.Errorf("overview precautionIngests %v, want 1", ov.Counts.PrecautionIngests)
	}
}
