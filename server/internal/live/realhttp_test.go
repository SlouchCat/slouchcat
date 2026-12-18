package live

import (
	"database/sql"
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

// Tests with the real HTTP receiver (source.(*HTTP).Open) against a counting fake provider on
// loopback. Until 14 December 2026 they were the guard tests of the sandbox mode for live TV;
// since that decision live TV runs in sandbox mode as in production (ADR 0057, addendum of that
// day), and they keep what holds in production.

// httpEnv is a service whose sources are the given fake providers, reached through their real
// HTTP receivers.
func httpEnv(t *testing.T, upstreams ...*livetest.Upstream) (*env, []model.LiveSource) {
	t.Helper()
	allowed := map[string]bool{}
	for _, u := range upstreams {
		allowed[u.Listener.Addr().String()] = true
	}
	e := newEnv(t, true, WithDialControl(allowOnly(allowed)))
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

// TestProbeRealReceiverTakesASlot (B.17): the probe of an address takes a slot like a reception:
// it fetches once over the real receiver and gives the slot back (busy: TestProbeTakesASlot).
func TestProbeRealReceiverTakesASlot(t *testing.T) {
	admin := model.Session{ID: 9, Account: model.Account{ID: 9}}
	v, _ := streamingUpstream(t)
	e, _ := httpEnv(t, v)
	e.s.probeOpen = nil
	// The probe refuses a loopback address before a fetch (K31-S-08), so it names a public one and
	// the test route takes the connection to the fake provider.
	e.s.testRoute = func(address string) (string, string) { return address, v.Listener.Addr().String() }
	if p, err := e.s.Probe(t.Context(), admin, publicURL+testAddressPath); err != nil || p.Kind != model.LiveProbeStream {
		t.Fatalf("probe: %+v %v", p, err)
	}
	waitIdle(t, e, v)
	if requests(v) != 1 {
		t.Fatalf("%d provider requests for one probe", requests(v))
	}
}

// TestRejoinWaitAfterNewGeneration (review finding 8): a reception whose last fetch the server
// ended (a new generation) waits rejoinWait for the device, then ends.
func TestRejoinWaitAfterNewGeneration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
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
		if waited := time.Since(endedAt); waited != rejoinWait {
			t.Fatalf("reception ended %v after the server ended the fetch, want %v", waited, rejoinWait)
		}
	})
}

// TestXtreamScheduledSync (10.2): the scheduled sync live.sources.sync logs in to a login whose
// last state is not a failed login or an ended account (player_api.php: login, categories, live
// channels), also in sandbox mode since the decision of 14 December 2026.
func TestXtreamScheduledSync(t *testing.T) {
	e, p, _ := panelEnv(t)
	id := e.insertXtream("Panel")
	if err := e.s.handleSourcesSync(t.Context(), nil); err != nil || p.apiCalls() != 3 {
		t.Fatalf("scheduled sync: %v, %d calls", err, p.apiCalls())
	}
	// A login stored without its first read has no group chosen: the sync writes the channel list
	// and brings nothing into the offer (20.3.4).
	var entries int
	if err := e.db.Read.QueryRow(`SELECT count(*) FROM live_source_entries WHERE source_id = ?`, id).Scan(&entries); err != nil || entries != 2 {
		t.Fatalf("entries after the sync: %d %v", entries, err)
	}
	if len(e.channelsOf(id)) != 0 {
		t.Fatalf("channels after the sync: %v", e.channelsOf(id))
	}
}

// insertXtream stores an Xtream login of the fake panel without logging in (as a copy of a
// production database brings it) and returns its id.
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
		Now: e.s.now().UnixMilli()})
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.s.reload(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
	return id
}

// TestGuideXtreamScheduled (13.2): the scheduled load live.epg.load fetches the xmltv.php of an
// Xtream login, also in sandbox mode since the decision of 14 December 2026.
func TestGuideXtreamScheduled(t *testing.T) {
	e, p, _ := panelEnv(t, WithCacheDir(t.TempDir()))
	id := e.insertXtream("Panel")
	if _, err := e.s.RefreshSource(t.Context(), id, false); err != nil { // brings the derived guide
		t.Fatal(err)
	}
	if err := e.s.handleEpgLoad(t.Context(), nil); err != nil {
		t.Fatalf("scheduled load: %v", err)
	}
	p.mu.Lock()
	n := p.xmltv
	p.mu.Unlock()
	if n != 1 {
		t.Fatalf("%d xmltv.php calls", n)
	}
}
