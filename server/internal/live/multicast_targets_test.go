package live

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
)

// The multicast groups of these tests are invented, all in MCAST-TEST-NET (233.252.0.0/24, RFC 5771
// and RFC 6676, for documentation). Nothing joins them: the receivers connect nowhere.
const (
	mcNet    = "233.252.0."
	mcPort   = 5000
	mcGroups = 242
)

// mcEnv is a dayEnv with the notifications of the catalogue wired as in main, one source with a list
// of mcGroups udp groups and the administration and the viewers on top.
type mcEnv struct {
	*dayEnv
	viewer  *Viewer
	admin   *Admin
	adminID int64
}

// mcReceiver records its connection and ends like the real one when the rules of its source change.
type mcReceiver struct {
	e *mcEnv
	o ingest.Options
}

func (mcReceiver) Site() string { return "" }

func (r mcReceiver) Run(ctx context.Context, h *hub.Hub) error {
	r.o.Events.Connect()
	r.o.Events.FirstByte()
	r.o.Events.Running()
	s := r.e.s
	s.mu.Lock()
	var src *source
	var rev int64
	for id, st := range s.streams {
		if st.hub == h {
			src, rev = s.sourceLocked(st.cur.SourceID), st.cur.RulesRev
			r.e.mu.Lock()
			r.e.checks = append(r.e.checks, &dayConn{channel: id, source: src.id, from: r.e.now()})
			r.e.mu.Unlock()
		}
	}
	s.mu.Unlock()
	t := time.NewTicker(2 * time.Millisecond)
	defer t.Stop()
	for src != nil {
		select {
		case <-ctx.Done():
			return &ingest.Error{Code: ingest.CodeStopped}
		case <-t.C:
			if !src.current(rev) {
				return &ingest.Error{Code: ingest.CodeSourceChanged}
			}
		}
	}
	return &ingest.Error{Code: ingest.CodeStopped}
}

// connects returns the number of connections of a channel.
func (e *mcEnv) connects(channel int64) (n int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, c := range e.checks {
		if c.channel == channel {
			n++
		}
	}
	return n
}

// newMCEnv imports the list; iface is the listening interface of the source, "" for none.
func newMCEnv(t *testing.T, iface string) *mcEnv {
	t.Helper()
	e := &mcEnv{dayEnv: &dayEnv{t: t, db: openDB(t), hang: map[int64]bool{}}, adminID: 7}
	e.clock.Store(rcpStart.UnixNano())
	keys, err := secrets.Load(t.TempDir(), discardViewerLog())
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for i := range mcGroups {
		fmt.Fprintf(&b, "#EXTINF:-1,Fiktiv %d\nudp://@%s%d:%d\n", i, mcNet, i, mcPort)
	}
	const listURL = "http://liste.invalid/l.m3u"
	e.cat = catalog.New(e.db, keys, catalog.Options{CacheDir: t.TempDir(), Fetcher: dayLists{listURL: b.String()}, Now: e.now,
		Logger: discardViewerLog(), LocalTarget: func(string) bool { return false },
		Gateways: func() ([]netip.Addr, error) { return []netip.Addr{netip.MustParseAddr("192.168.1.1")}, nil },
		Interfaces: func() ([]netguard.Interface, error) {
			return []netguard.Interface{{Name: "eth-test", Up: true, Multicast: true, Prefixes: []netip.Prefix{netip.MustParsePrefix("172.31.255.2/30")}}}, nil
		}})
	k := defaultKnobs()
	e.s = New(Options{Resolver: NewCatalogResolver(e.cat, e.db), DB: e.db, Logger: slog.New(slog.DiscardHandler), knobs: &k, Now: e.now,
		newReceiver: func(_ *ingest.Client, _ ingest.Target, o ingest.Options) (ingest.Receiver, error) {
			return mcReceiver{e: e, o: o}, nil
		}})
	t.Cleanup(func() { e.stop() })
	e.s.Watch(e.cat)
	e.cat.OnReceptionChange(func(c catalog.ReceptionChange) {
		if c.SourceID != 0 {
			e.s.SourceTouched(c.SourceID)
		}
		if c.All {
			e.s.Reconcile(nil)
		} else if len(c.Channels) > 0 {
			e.s.Reconcile(c.Channels)
		}
	})
	e.viewer = NewViewer(e.db, NewRights(discardViewerLog()), e.cat, discardViewerLog())
	e.admin = NewAdmin(AdminOptions{Catalog: e.cat, Streams: e.s, DB: e.db})
	e.exec(`INSERT INTO accounts (id, email, password_hash, role, created_at, updated_at) VALUES (?, 'admin@example.invalid', 'x', 'admin', 0, 0)`, e.adminID)
	kind, name, u := "m3u_url", "Fiktivquelle", listURL
	w := model.LiveSourceWrite{Kind: &kind, Name: &name, URL: &u, AdminID: e.adminID}
	if iface != "" {
		w.ListenInterface = &iface
	}
	src, err := e.cat.CreateSource(t.Context(), w)
	if err != nil || src.ID != 1 {
		t.Fatalf("source %+v %v", src, err)
	}
	if _, err := e.cat.RunImport(t.Context(), 1, "manual"); err != nil {
		t.Fatal(err)
	}
	// No checks, so every connection is one of a permanent channel.
	zero := 0
	if _, err := e.cat.UpdateConfig(t.Context(), model.LiveConfigUpdate{IdleCheckHours: &zero, MaxIngests: ptrTo(20)}); err != nil {
		t.Fatal(err)
	}
	return e
}

func ptrTo[T any](v T) *T { return &v }

// group returns the channel of group n.
func (e *mcEnv) group(n int) int64 {
	e.t.Helper()
	var id int64
	if err := e.db.Read.QueryRowContext(e.t.Context(), `SELECT channel_id FROM live_channel_streams WHERE name_in_source = ?`,
		fmt.Sprintf("Fiktiv %d", n)).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

// confirm adds the /28 network of groups that starts at first with its second confirmation to the
// stored targets of the source, as the administrator does one after the other.
func (e *mcEnv) confirm(first, port int) error {
	e.t.Helper()
	e.clock.Add(int64(10 * time.Second)) // at most 10 resolutions a minute
	bits := 28
	res, err := e.cat.Resolve(e.t.Context(), e.adminID, model.LiveNetTargetResolve{SourceID: 1, Protocol: model.LiveNetProtoUDP,
		Host: fmt.Sprint(mcNet, first), PrefixLength: &bits, PortFrom: port})
	if err != nil || len(res.Addresses) != 1 {
		e.t.Fatalf("resolve %d: %+v %v", first, res, err)
	}
	src, err := e.cat.Source(e.t.Context(), 1)
	if err != nil {
		e.t.Fatal(err)
	}
	var list []model.LiveNetTargetWrite
	for _, tg := range src.LocalTargets {
		list = append(list, model.LiveNetTargetWrite{ID: &tg.ID})
	}
	a := res.Addresses[0]
	list = append(list, model.LiveNetTargetWrite{Protocol: &res.Protocol, Address: &a.Address, PrefixLength: &a.PrefixLength,
		PortFrom: &a.PortFrom, ConfirmToken: &res.ConfirmToken, WideConfirm: ptrTo(fmt.Sprintf("%d,%d", a.AddressCount, a.PortCount))})
	_, err = e.cat.UpdateSource(e.t.Context(), 1, model.LiveSourceWrite{LocalTargets: &list, AdminID: e.adminID},
		ptrTo(e.s.SourceViewers(1)))
	return err
}

// wantBlocked compares every count of the administration with what the viewers see: n channels wait.
func (e *mcEnv) wantBlocked(step string, n int) {
	e.t.Helper()
	list, err := e.viewer.entries(e.t.Context(), 0)
	if err != nil {
		e.t.Fatal(err)
	}
	seen := 0
	for _, c := range list {
		if c.State == model.LiveHealthNotPermitted {
			seen++
		}
	}
	src, err := e.cat.Source(e.t.Context(), 1)
	if err != nil {
		e.t.Fatal(err)
	}
	o, err := e.admin.Overview(e.t.Context())
	if err != nil {
		e.t.Fatal(err)
	}
	// The last n groups wait: one row per /28 (contract 1.55.0), never an address (12 4.5), the
	// fullest networks first.
	var rows []model.LiveLocalNotAllowed
	for first := 0; first < mcGroups; first += 16 {
		if waiting := min(first+16, mcGroups) - max(first, mcGroups-n); waiting > 0 {
			rows = append(rows, model.LiveLocalNotAllowed{Network: fmt.Sprint(mcNet, first, "/28"), Port: mcPort, Scheme: "udp", Entries: waiting})
		}
	}
	slices.SortStableFunc(rows, func(a, b model.LiveLocalNotAllowed) int { return b.Entries - a.Entries })
	attention := slices.ContainsFunc(o.Attention, func(a model.LiveAttention) bool { return a.Kind == "source_not_permitted" && *a.Count == n })
	if src.NotPermittedAttention() != attention {
		e.t.Fatalf("%s: the source says attention %v, the overview %v", step, src.NotPermittedAttention(), attention)
	}
	if seen != n || src.NotPermitted != n || o.NotPermitted == nil || *o.NotPermitted != n ||
		fmt.Sprint(src.LocalNotAllowed) != fmt.Sprint(rows) || attention != (n > 0 && 2*n >= mcGroups) {
		e.t.Fatalf("%s: the viewers see %d, the source says %d and %v, the overview %d, attention %v; want %d of %d", step, seen,
			src.NotPermitted, src.LocalNotAllowed, *o.NotPermitted, attention, n, mcGroups)
	}
}

// within runs the reception clock a second at a time, at most 5 times, until cond holds.
func (e *mcEnv) within(what string, cond func() bool) {
	e.t.Helper()
	for range 5 {
		e.clock.Add(int64(time.Second))
		e.s.clockTick(e.t.Context(), e.now())
		for end := time.Now().Add(500 * time.Millisecond); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
			if cond() {
				return
			}
		}
	}
	e.t.Fatalf("not within 5 s of the set clock: %s", what)
}

// TestMulticastTargetsOneByOne (second review of stage 3, finding 8) is a multicast list of 242
// groups whose 16 networks of 16 groups are confirmed one after the other, each with its second
// confirmation. After each one its streams leave not_permitted at once, every count is what the
// viewers see, and the permanent channel that waited in that network connects within 5 s, although
// nobody watches it.
//
// A permanent channel that is received already keeps its hold and is never deferred, but it connects
// again once, within 5 s: any change of the fixed targets of a source is a new rule revision that
// ends its receivers (04 5.1 and T-29 «feste Ziele … geändert», 12 SM-47), adding one included. A
// 17th target is refused and changes nothing.
func TestMulticastTargetsOneByOne(t *testing.T) {
	e := newMCEnv(t, "eth-test")
	e.wantBlocked("after the import", mcGroups)
	permanent := map[int]int64{} // by network
	for _, network := range []int{0, 5, 9, 15} {
		permanent[network] = e.group(network*16 + 1)
		e.exec(`UPDATE live_channels SET strategy = 'permanent' WHERE id = ?`, permanent[network])
	}
	e.s.Reconcile(nil)
	for end := e.now().Add(2 * time.Hour); e.now().Before(end); {
		e.clock.Add(int64(30 * time.Second))
		e.s.clockTick(t.Context(), e.now())
		rcpEventually(t, "the attempts end", func() bool {
			e.s.mu.Lock()
			defer e.s.mu.Unlock()
			return len(e.s.streams) == 0
		})
	}
	left := mcGroups
	holds := map[int64]*stream{}
	for network := range 16 {
		before := map[int64]int{}
		for id := range holds {
			before[id] = e.connects(id)
		}
		if err := e.confirm(network*16, mcPort); err != nil {
			t.Fatalf("network %d: %v", network, err)
		}
		left -= min(16, mcGroups-network*16)
		e.wantBlocked(fmt.Sprintf("%d networks confirmed", network+1), left)
		for n := network * 16; n < min((network+1)*16, mcGroups); n++ {
			if c, err := e.viewer.oneChannel(t.Context(), e.group(n)); err != nil || c.State != model.LiveHealthUnknown {
				t.Fatalf("group %d after its confirmation: %s %v", n, c.State, err)
			}
		}
		e.within("the received channels connect again, the one that waited connects", func() bool {
			for id, n := range before {
				if e.connects(id) != n+1 {
					return false
				}
			}
			id, waits := permanent[network]
			return !waits || e.connects(id) == 1
		})
		e.s.mu.Lock()
		for id, st := range holds {
			if e.s.streams[id] != st || st.ending || !st.durableLocked() || e.s.rcp.deferred[id] != nil || e.s.rcp.outage[id] != nil {
				t.Errorf("network %d: the permanent channel %d lost its stream", network, id)
			}
		}
		if id, ok := permanent[network]; ok {
			holds[id] = e.s.streams[id]
		}
		e.s.mu.Unlock()
	}
	if len(holds) != len(permanent) {
		t.Fatalf("%d permanent channels are received, want %d", len(holds), len(permanent))
	}

	if got := fmt.Sprint(e.confirm(0, mcPort+1)); !strings.Contains(got, "localTargets") || !strings.Contains(got, "too_many") {
		t.Fatalf("a 17th target: %s, want localTargets too_many", got)
	}
	src, err := e.cat.Source(t.Context(), 1)
	if err != nil || len(src.LocalTargets) != 16 {
		t.Fatalf("after the 17th target: %d targets, %v", len(src.LocalTargets), err)
	}
	e.wantBlocked("after the 17th target", 0)

	// A revocation of every target blocks all of them again at once, and the receivers end.
	if _, err := e.cat.UpdateSource(t.Context(), 1, model.LiveSourceWrite{LocalTargets: &[]model.LiveNetTargetWrite{}, AdminID: e.adminID},
		ptrTo(0)); err != nil {
		t.Fatal(err)
	}
	e.wantBlocked("after the revocation", mcGroups)
	e.within("no channel is received", func() bool {
		e.s.mu.Lock()
		defer e.s.mu.Unlock()
		return len(e.s.streams) == 0
	})
}

// TestMulticastWithoutInterface (S-13 of the design review of stage 3; seventh addendum to question
// 37, point 8, interpretations Z-8a and Z-8b of the build session, contract 1.54.0): a source with a
// confirmed multicast target and without a listening interface shows «Schnittstelle fehlt»
// (InterfaceMissing). A write that turns it on, or changes its targets or interface while it stays
// on, answers 422 enabled interface_missing; a source that is off takes the target. A source that is
// on from an older state stays on: its streams are skipped as invalid_target, so nothing is ever
// joined, and the viewers see unknown as before. Choosing the interface is a change of the source, so
// the permanent channel that waited connects within 5 s (04 5.3 «verbindet … sofort neu»).
func TestMulticastWithoutInterface(t *testing.T) {
	e := newMCEnv(t, "")
	wantMissing := func(step string, err error) {
		t.Helper()
		var verr *model.ValidationError
		if !errors.As(err, &verr) || !strings.Contains(fmt.Sprint(err), "enabled") || !strings.Contains(fmt.Sprint(err), "interface_missing") {
			t.Fatalf("%s: %v, want 422 enabled interface_missing", step, err)
		}
	}
	missing := func(step string, want bool) {
		t.Helper()
		src, err := e.cat.Source(t.Context(), 1)
		if err != nil || src.InterfaceMissing() != want {
			t.Errorf("%s: interface missing %v %v, want %v", step, src.InterfaceMissing(), err, want)
		}
	}
	missing("without targets", false)
	wantMissing("a target for a source that is on", e.confirm(0, mcPort))
	missing("after the refused target", false)
	if _, err := e.cat.UpdateSource(t.Context(), 1, model.LiveSourceWrite{Enabled: ptrTo(false), AdminID: e.adminID}, ptrTo(0)); err != nil {
		t.Fatal(err)
	}
	if err := e.confirm(0, mcPort); err != nil {
		t.Fatalf("a target for a source that is off: %v", err)
	}
	missing("a source that is off with the target", true)
	_, err := e.cat.UpdateSource(t.Context(), 1, model.LiveSourceWrite{Enabled: ptrTo(true), AdminID: e.adminID}, ptrTo(0))
	wantMissing("turning it on", err)
	// The older state: on with the target and without an interface. Other writes are not refused;
	// one that changes the targets is.
	e.exec(`UPDATE live_sources SET enabled = 1 WHERE id = 1`)
	missing("a source that is on from an older state", true)
	if _, err := e.cat.UpdateSource(t.Context(), 1, model.LiveSourceWrite{Name: ptrTo("Fiktivquelle neu"), AdminID: e.adminID}, ptrTo(0)); err != nil {
		t.Errorf("a new name for a source that is on from an older state: %v", err)
	}
	wantMissing("a second target for it", e.confirm(16, mcPort))
	e.wantBlocked("16 groups confirmed", mcGroups-16)
	watched, permanent := e.group(1), e.group(2)
	e.exec(`UPDATE live_channels SET strategy = 'permanent' WHERE id = ?`, permanent)

	entries, err := NewCatalogResolver(e.cat, e.db).Entries(t.Context(), watched)
	if err != nil || len(entries) != 1 || entries[0].Skip != "invalid_target" {
		t.Fatalf("entries %+v %v, want one skipped as invalid_target", entries, err)
	}
	c, err := e.viewer.oneChannel(t.Context(), watched)
	if err != nil || c.State != model.LiveHealthUnknown {
		t.Errorf("the viewers see %s %v, want unknown", c.State, err)
	}
	h, err := e.s.Acquire(t.Context(), watched, "viewer")
	if err != nil {
		t.Fatal(err)
	}
	rcpEventually(t, "the start ends", func() bool { return h.Err() != nil })
	code := codeOfErr(h.Err())
	if code != CodeUnavailable {
		t.Errorf("the stream of a viewer ends with %s, want %s", code, CodeUnavailable)
	}
	if got := liveStartCode(code); got != CodeUnreachable {
		t.Errorf("the viewer gets %s, want %s", got, CodeUnreachable)
	}
	d, err := e.cat.AdminChannel(t.Context(), watched)
	if err != nil || d.Status != "available" || len(d.Streams) != 1 || d.Streams[0].State != "unknown" {
		t.Errorf("LA-05 and LA-06: %s %+v %v, want available with an unknown stream", d.Status, d.Streams, err)
	}

	e.s.Reconcile(nil)
	var mark *outageMark
	e.within("the permanent channel waits", func() bool {
		e.s.mu.Lock()
		defer e.s.mu.Unlock()
		mark = e.s.rcp.outage[permanent]
		return mark != nil
	})
	ins, err := e.admin.Ingests(t.Context(), model.LiveIngestQuery{})
	if err != nil || len(ins) != 1 || ins[0].ChannelID != permanent || ins[0].State != StateDisturbed || ins[0].Error != CodeUnavailable {
		t.Errorf("LA-12: %+v %v, want disturbed with %s", ins, err, CodeUnavailable)
	}
	diag, err := e.admin.Diagnostics(t.Context())
	if err != nil || len(diag.Now) != 1 || diag.Now[0].ChannelID != permanent || diag.Now[0].Kind != disturbUnreachable {
		t.Errorf("LA-13: %+v %v, want %s", diag.Now, err, disturbUnreachable)
	}
	o, err := e.admin.Overview(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, a := range o.Attention {
		kinds = append(kinds, a.Kind+" "+a.Code)
	}
	slices.Sort(kinds)
	if want := []string{"channel_disturbed " + CodeUnavailable, "source_not_permitted "}; o.Disturbed != 1 || !slices.Equal(kinds, want) {
		t.Errorf("the overview: %d disturbed, attention %q, want 1 and %q", o.Disturbed, kinds, want)
	}
	e.mu.Lock()
	joined := len(e.checks)
	e.mu.Unlock()
	if joined != 0 {
		t.Errorf("%d groups were joined without an interface", joined)
	}

	if _, err := e.cat.UpdateSource(t.Context(), 1, model.LiveSourceWrite{ListenInterface: ptrTo("eth-test"), AdminID: e.adminID}, ptrTo(0)); err != nil {
		t.Fatal(err)
	}
	missing("with the interface", false)
	h, err = e.s.Acquire(t.Context(), watched, "viewer")
	if err != nil {
		t.Fatal(err)
	}
	rcpEventually(t, "the viewer is served with the interface", func() bool { return h.Err() != nil || h.st.isReady() })
	if h.Err() != nil {
		t.Errorf("with the interface: %v", h.Err())
	}
	e.within("the permanent channel connects", func() bool { return e.connects(permanent) == 1 })
}
