package live

import (
	"database/sql"
	"errors"
	"net/http"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The guard tests of the sandbox mode for live TV (K31-S-09, concept 31 section 5.11, ADR 0057
// addendum, sandboxguard sites.txt kind live, row 11 of table 8.1). They run the real HTTP
// receiver (source.(*HTTP).Open) against a counting fake provider on loopback.

// sandboxEnv is a service whose sources are the given fake providers, reached through their real
// HTTP receivers.
func sandboxEnv(t *testing.T, slots int, upstreams ...*livetest.Upstream) (*env, []model.LiveSource) {
	t.Helper()
	allowed := map[string]bool{}
	for _, u := range upstreams {
		allowed[u.Listener.Addr().String()] = true
	}
	e := newEnv(t, true, WithSandbox(true), WithSandboxLiveSlots(slots), WithDialControl(allowOnly(allowed)))
	e.start()
	var srcs []model.LiveSource
	for i, u := range upstreams {
		srcs = append(srcs, e.insertSource("Sender "+string(rune('A'+i)), u.URL+testAddressPath))
	}
	return e, srcs
}

// publicURL is a public address of the documentation range that the test route of a test takes to
// its fake provider.
const publicURL = "http://198.51.100.50:8080"

// allowOnly is the dial guard of these tests: the fake providers pass, everything else local is
// refused as in production.
func allowOnly(allowed map[string]bool) source.DialControl {
	return func(network, address string, c syscall.RawConn) error {
		if allowed[address] {
			return nil
		}
		return netguard.RefuseLocal(network, address, c)
	}
}

// requests sums the requests the providers received.
func requests(us ...*livetest.Upstream) int64 {
	var n int64
	for _, u := range us {
		n += u.Requests()
	}
	return n
}

// waitIdle waits briefly (real time) until the service holds no reception and no slot and the
// providers have no open request.
func waitIdle(t *testing.T, e *env, us ...*livetest.Upstream) {
	t.Helper()
	for range 1000 {
		open := int64(0)
		for _, u := range us {
			open += u.Open()
		}
		e.s.mu.Lock()
		recs := len(e.s.recs)
		e.s.mu.Unlock()
		if recs == 0 && e.s.slots.inUse() == 0 && open == 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("receptions, slots or provider requests left")
}

// TestSandboxLiveNoSlotsNoReception: in sandbox mode without SLOUCHCAT_SANDBOX_LIVE_SLOTS a fetch
// with every right is refused with model.ErrSandbox (409 sandbox) before a connection opens; the
// provider counts no request, also after a second try.
func TestSandboxLiveNoSlotsNoReception(t *testing.T) {
	u, _ := streamingUpstream(t)
	e, srcs := sandboxEnv(t, 0, u)
	for range 2 {
		if err := e.refused(viewerSession(1, 1, 10), srcs[0].ChannelID); !errors.Is(err, model.ErrSandbox) {
			t.Fatalf("fetch: %v, want sandbox", err)
		}
	}
	if requests(u) != 0 || u.Connections() != 0 || e.s.slots.inUse() != 0 {
		t.Fatalf("provider: %d requests, %d connections; %d slots", requests(u), u.Connections(), e.s.slots.inUse())
	}
}

// TestSandboxLiveCapHolds: with SLOUCHCAT_SANDBOX_LIVE_SLOTS=1 one channel is received; a second
// viewer of it joins the same reception, a second channel is refused with
// model.ErrLiveSlotsBusy (409 live_slots_busy) and its provider sees no request.
func TestSandboxLiveCapHolds(t *testing.T) {
	a, _ := streamingUpstream(t)
	b, _ := streamingUpstream(t)
	e, srcs := sandboxEnv(t, 1, a, b)
	first := e.fetch(viewerSession(1, 1, 10), srcs[0].ChannelID)
	first.waitData(t)
	second := e.fetch(viewerSession(2, 2, 20), srcs[0].ChannelID)
	second.waitData(t)
	if err := e.refused(viewerSession(3, 3, 30), srcs[1].ChannelID); !errors.Is(err, model.ErrLiveSlotsBusy) {
		t.Fatalf("second channel: %v, want live_slots_busy", err)
	}
	if a.Requests() != 1 || b.Requests() != 0 || e.s.slots.inUse() != 1 {
		t.Fatalf("providers: %d and %d requests; %d slots", a.Requests(), b.Requests(), e.s.slots.inUse())
	}
	first.stop(t)
	second.stop(t)
	waitIdle(t, e, a, b)
	// The slot is free again: now the second channel is received.
	third := e.fetch(viewerSession(3, 3, 30), srcs[1].ChannelID)
	third.waitData(t)
	third.stop(t)
	waitIdle(t, e, a, b)
}

// TestSandboxLiveNothingWithoutViewer (5.11 point 1): a started service with sources and free
// slots receives nothing without a viewer, also with a channel kept warm on a login with three
// slots and with neighbours of a multicast channel asked for; when the last viewer leaves, the
// reception, its connection and its slot end at once (no keep-warm, no linger, no grace time).
func TestSandboxLiveNothingWithoutViewer(t *testing.T) {
	u, _ := streamingUpstream(t)
	e, srcs := sandboxEnv(t, 2, u)
	if _, err := e.db.Write.Exec(`UPDATE live_channels SET keep_warm = 1; UPDATE live_sources SET slots = 3`); err != nil {
		t.Fatal(err)
	}
	if err := e.s.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	mc := e.insertChannels(model.LiveSourceMulticast, 0, 3, 50)
	release := e.s.holdNeighbours(e.s.channelOf(mc[1]), mc[0], mc[2])
	defer release()
	if _, err := e.s.ListSources(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.s.keepWarm()
	e.s.recheck(t.Context())
	e.s.flush(t.Context())
	e.s.mu.Lock()
	recs := len(e.s.recs)
	e.s.mu.Unlock()
	if recs != 0 {
		t.Fatalf("%d receptions without a viewer", recs)
	}
	if requests(u) != 0 || e.s.slots.inUse() != 0 {
		t.Fatalf("without a viewer: %d requests, %d slots", requests(u), e.s.slots.inUse())
	}
	f := e.fetch(viewerSession(1, 1, 10), srcs[0].ChannelID)
	f.waitData(t)
	e.s.mu.Lock()
	rc := e.s.recs[srcs[0].ChannelID]
	e.s.mu.Unlock()
	f.stop(t)
	<-rc.done // ends because the viewer left, not after a wait
	waitIdle(t, e, u)
	if requests(u) != 1 {
		t.Fatalf("%d requests for one viewer", requests(u))
	}
}

// TestSandboxLiveProbeNeedsSlot (B.17): the probe of an address takes a slot like a reception: in
// sandbox mode without slots it is refused with model.ErrSandbox and the provider sees nothing;
// with a slot it fetches once and gives the slot back; with the slot watched it is busy.
func TestSandboxLiveProbeNeedsSlot(t *testing.T) {
	admin := model.Session{ID: 9, Account: model.Account{ID: 9}}
	u, _ := streamingUpstream(t)
	e, _ := sandboxEnv(t, 0, u)
	e.s.probeOpen = nil
	// The probe refuses a loopback address before a fetch (K31-S-08), so it names a public one and
	// the test route takes the connection to the fake provider.
	e.s.testRoute = func(address string) (string, string) { return address, u.Listener.Addr().String() }
	if _, err := e.s.Probe(t.Context(), admin, publicURL+testAddressPath); !errors.Is(err, model.ErrSandbox) {
		t.Fatalf("probe without slots: %v", err)
	}
	if requests(u) != 0 {
		t.Fatalf("%d provider requests", requests(u))
	}

	v, _ := streamingUpstream(t)
	e, srcs := sandboxEnv(t, 1, v)
	e.s.probeOpen = nil
	e.s.testRoute = func(address string) (string, string) { return address, v.Listener.Addr().String() }
	if p, err := e.s.Probe(t.Context(), admin, publicURL+testAddressPath); err != nil || p.Kind != model.LiveProbeStream {
		t.Fatalf("probe with a slot: %+v %v", p, err)
	}
	waitIdle(t, e, v)
	if requests(v) != 1 {
		t.Fatalf("%d provider requests for one probe", requests(v))
	}
	f := e.fetch(viewerSession(1, 1, 10), srcs[0].ChannelID)
	f.waitData(t)
	if _, err := e.s.Probe(t.Context(), admin, publicURL+testAddressPath); !errors.Is(err, model.ErrLiveSlotsBusy) {
		t.Fatalf("probe with the slot watched: %v", err)
	}
	f.stop(t)
	waitIdle(t, e, v)
}

// TestSandboxLiveNoRejoinWait (review finding 8, 5.11 point 1): in sandbox mode a reception whose
// last fetch the server ended (a new generation) does not wait rejoinWait for the device; it ends
// at once.
func TestSandboxLiveNoRejoinWait(t *testing.T) {
	for _, sandbox := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			e := newEnv(t, false, WithSandbox(sandbox), WithSandboxLiveSlots(1))
			e.start()
			ch := e.addSource("Eins", testAddress(1)).ChannelID
			f := e.fetch(viewerSession(1, 1, 10), ch)
			w := <-e.pipe.conns
			s := livetest.NewStream()
			feedPaced(t, w, s, 2*s.GOP)
			f.waitData(t)
			e.s.mu.Lock()
			rc := e.s.recs[ch]
			e.s.mu.Unlock()
			_ = w.Close() // the connection breaks; the reconnect is a new generation
			w2 := <-e.pipe.conns
			go feedUntilClosed(t.Context(), w2)
			if err := <-f.done; err != nil {
				t.Fatal(err)
			}
			endedAt := time.Now()
			<-rc.done
			want := rejoinWait
			if sandbox {
				want = 0
			}
			if waited := time.Since(endedAt); waited != want {
				t.Fatalf("sandbox %v: reception ended %v after the server ended the fetch, want %v", sandbox, waited, want)
			}
		})
	}
}

// TestSandboxLiveXtreamOnlyByHand is plan B.20 (concept 31 section 5.11 point 3): in sandbox mode
// every player_api.php call counts as a login and runs only on the administrator's button
// (refreshLiveSource, and since ca281ddaf also creating a login and saving new login fields, which
// log in); the scheduled sync ends with model.ErrSandbox. What starts by itself asks no
// player_api.php: the probe of an Xtream address is decided by its first bytes, and a refused
// stream does not ask the panel by itself.
func TestSandboxLiveXtreamOnlyByHand(t *testing.T) {
	e, p, _ := panelEnv(t, WithSandbox(true), WithSandboxLiveSlots(1))
	name := "Panel"
	// What starts by itself: the probe of an address with Xtream marks asks no player_api.php.
	address := xtreamServer + "/player_api.php?username=" + xtreamUser + "&password=" + xtreamPass
	if pr, err := e.s.Probe(t.Context(), viewerSession(1, 1, 10), address); err != nil || pr.Kind == model.LiveProbeXtream {
		t.Fatalf("probe: %+v %v", pr, err)
	}
	if n := p.apiCalls(); n != 0 {
		t.Fatalf("%d player_api.php calls without the button", n)
	}
	id := e.insertXtream(name)
	// The scheduled sync (live.sources.sync) skips the login and ends «übersprungen».
	if err := e.s.handleSourcesSync(t.Context(), nil); !errors.Is(err, model.ErrSandbox) || p.apiCalls() != 0 {
		t.Fatalf("scheduled sync: %v, %d calls", err, p.apiCalls())
	}
	// The buttons log in: «Anmeldung prüfen», «Speichern» with new login fields, «Hinzufügen».
	if res, err := e.s.RefreshSource(t.Context(), id, false); err != nil || res.Added != 2 || p.apiCalls() != 3 {
		t.Fatalf("the button: %+v %v, %d calls", res, err, p.apiCalls())
	}
	if _, err := e.s.UpdateSource(t.Context(), id, model.LiveSourceInput{Xtream: xtreamFields(xtreamPass)}); err != nil || p.apiCalls() != 6 {
		t.Fatalf("new login fields: %v, %d calls", err, p.apiCalls())
	}
	other := "Panel 2"
	if _, err := e.s.CreateSource(t.Context(), model.LiveSourceInput{Name: &other, Xtream: xtreamFields(xtreamPass)}); err != nil || p.apiCalls() != 9 {
		t.Fatalf("create: %v, %d calls", err, p.apiCalls())
	}
	if err := e.s.handleSourcesSync(t.Context(), nil); !errors.Is(err, model.ErrSandbox) || p.apiCalls() != 9 {
		t.Fatalf("scheduled sync after the buttons: %v, %d calls", err, p.apiCalls())
	}
	p.mu.Lock()
	p.status = http.StatusUnauthorized
	p.mu.Unlock()
	if err := e.refused(viewerSession(1, 1, 10), e.channelsOf(id)["Eins"].id); !errors.Is(err, model.ErrLiveNoSignal) {
		t.Fatalf("refused stream: %v", err)
	}
	time.Sleep(50 * time.Millisecond) // a login after the fault would start in the background now
	e.s.bg.Wait()
	if n := p.apiCalls(); n != 9 {
		t.Fatalf("%d player_api.php calls after the fault", n-9)
	}
}

// insertXtream stores an Xtream login of the fake panel without logging in (as a copy of a
// production database brings it into sandbox mode) and returns its id.
func (e *env) insertXtream(name string) int64 {
	e.t.Helper()
	seal := func(v string) string {
		enc, err := e.s.keys.Encrypt(v)
		if err != nil {
			e.t.Fatal(err)
		}
		return enc
	}
	id, err := liveq.New(e.db.Write).InsertLiveXtreamSource(e.t.Context(), liveq.InsertLiveXtreamSourceParams{Name: name,
		AddressEnc: sql.NullString{String: seal(xtreamServer), Valid: true}, Origin: originOf(xtreamServer),
		XtreamUserEnc: sql.NullString{String: seal(xtreamUser), Valid: true}, XtreamPassEnc: sql.NullString{String: seal(xtreamPass), Valid: true},
		DisabledGroups: "[]", Now: e.s.now().UnixMilli()})
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.s.reload(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
	return id
}

// TestSandboxLiveGuideXtreamByHand is plan B.20 for programme data: the xmltv.php of an Xtream
// login carries the credentials and runs in sandbox mode only when the administrator starts the
// load; the scheduled load skips it and ends with model.ErrSandbox.
func TestSandboxLiveGuideXtreamByHand(t *testing.T) {
	e, p, _ := panelEnv(t, WithSandbox(true), WithSandboxLiveSlots(1), WithCacheDir(t.TempDir()))
	id := e.insertXtream("Panel")
	if _, err := e.s.RefreshSource(t.Context(), id, false); err != nil { // the button brings the derived guide
		t.Fatal(err)
	}
	if err := e.s.handleEpgLoad(t.Context(), nil); !errors.Is(err, model.ErrSandbox) {
		t.Fatalf("scheduled load: %v", err)
	}
	p.mu.Lock()
	n := p.xmltv
	p.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d xmltv.php calls without the button", n)
	}
	if err := e.s.LoadGuides(t.Context(), true); err != nil {
		t.Fatalf("load by hand: %v", err)
	}
	p.mu.Lock()
	n = p.xmltv
	p.mu.Unlock()
	if n != 1 {
		t.Fatalf("%d xmltv.php calls by hand", n)
	}
}
