package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// netTargetAdmin wraps the live administration of the fixture: it records the writes of the
// source operations and answers sources, tests and the overview with the fields of stage H.
type netTargetAdmin struct {
	LiveAdminService
	mu     sync.Mutex
	writes []model.LiveSourceWrite
}

var errNetTargetRecorded = errors.New("recorded")

func (a *netTargetAdmin) record(w model.LiveSourceWrite) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.writes = append(a.writes, w)
}

func (a *netTargetAdmin) TestSource(_ context.Context, _ int64, w model.LiveSourceWrite) (model.LiveSourceTest, error) {
	a.record(w)
	return model.LiveSourceTest{Result: "error", Error: "local_not_allowed",
		LocalHint: &model.LiveLocalHint{Address: "192.168.1.20", Port: 9981, Scheme: "http", Hostname: "box.home.invalid"}}, nil
}

func (a *netTargetAdmin) CreateSource(_ context.Context, w model.LiveSourceWrite) (model.LiveSource, error) {
	a.record(w)
	return model.LiveSource{}, errNetTargetRecorded
}

func (a *netTargetAdmin) UpdateSource(_ context.Context, _ int64, w model.LiveSourceWrite, _ *int) (model.LiveSource, error) {
	a.record(w)
	return model.LiveSource{}, errNetTargetRecorded
}

func (a *netTargetAdmin) Source(context.Context, int64) (model.LiveSource, error) {
	return model.LiveSource{ID: 7, Kind: "m3u_url", Name: "Heimnetz", Enabled: true, ImportState: "ok", AccessState: "ok",
		ListenInterface: "eth0",
		LocalTargets: []model.LiveNetTarget{{ID: 3, Protocol: "tcp", Address: "192.168.1.20", PrefixLength: 32, PortFrom: 9981, PortTo: 9981,
			Hostname: "box.home.invalid", ConfirmedAt: time.UnixMilli(1_700_000_000_000)},
			{ID: 4, Protocol: "udp", Address: "239.10.0.0", PrefixLength: 28, PortFrom: 5000, PortTo: 5000, Wide: true, ConfirmedAt: time.UnixMilli(1_700_000_000_001)}},
		LocalNotAllowed: []model.LiveLocalNotAllowed{{Network: "10.0.0.0/24", Port: 1, Scheme: "http", Entries: 250}, {Network: "10.0.0.0/24", Port: 2, Entries: 250}}}, nil
}

func (a *netTargetAdmin) Overview(context.Context) (model.LiveOverview, error) {
	return model.LiveOverview{LocalTargets: 2, LocalTargetSources: 1, Network: &model.LiveNetwork{Mode: "host", MulticastSuspectMissing: true,
		Interfaces: []model.LiveNetInterface{{Name: "eth0", Addresses: []string{"192.168.1.5"}, Multicast: true}}},
		Containment: model.LiveContainment{Available: true}}, nil
}

func (a *netTargetAdmin) Events(context.Context, model.LiveEventQuery) (model.LiveEventPage, error) {
	return model.LiveEventPage{Items: []model.LiveEvent{{ID: 1, At: time.UnixMilli(1), Kind: "net_target_confirmed", SourceID: 7,
		Host: "192.168.1.20", Port: 9981, PortTo: 9982, Hostname: "box.home.invalid", AccountEmail: "admin@example.invalid"},
		{ID: 2, At: time.UnixMilli(2), Kind: "ingest_ended", ChannelID: 4, Code: "stalled",
			UDP: &model.LiveUDPCounters{Datagrams: 900, Lost: 9, Late: 2, Flood: 3, Foreign: 4, Invalid: 5, ReceiveBuffer: 425984}}}, Total: 2}, nil
}

func (a *netTargetAdmin) Ingests(context.Context, model.LiveIngestQuery) ([]model.LiveIngest, error) {
	return []model.LiveIngest{{ChannelID: 4, State: "running", Since: time.UnixMilli(3), Reasons: []string{},
		UDP: &model.LiveUDPCounters{Datagrams: 100, Lost: 1, ReceiveBuffer: 4 << 20}},
		{ChannelID: 5, State: "running", Since: time.UnixMilli(3), Reasons: []string{}}}, nil
}

// The source, test, overview, log and ingest operations map the fields of contract 1.47.0: the
// targets with the administrator of the request into the write, targets, interface and summary
// rows out of the source, the test hint, the network mode, the ports, hostname and administrator
// of a log entry and the UDP counters of a log entry and of a running receiver.
func TestLiveNetTargetMapping(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	rec := &netTargetAdmin{LiveAdminService: pf.opts.LiveAdmin}
	o := pf.opts
	o.LiveAdmin = rec
	h := NewHandler(o)
	admin := pf.sessions["p18"].Account.ID

	targets := `"localTargets":[{"id":3},{"protocol":"udp","address":"192.168.1.16","prefixLength":28,"portFrom":9981,"portTo":9982,` +
		`"confirmToken":"tok","wideConfirm":"16,2"}],"listenInterface":"eth0"`
	send(t, h, http.MethodPost, BasePath+"/admin/live/sources", "p18", `{"kind":"m3u_url","name":"H",`+targets+`}`, nil)
	send(t, h, http.MethodPatch, BasePath+"/admin/live/sources/7?confirm=0", "p18", `{`+targets+`}`, nil)
	test := send(t, h, http.MethodPost, BasePath+"/admin/live/source-tests", "p18", `{"kind":"m3u_url","name":"H",`+targets+`}`, nil)
	send(t, h, http.MethodPatch, BasePath+"/admin/live/sources/7?confirm=0", "p18", `{"name":"ohne Ziele"}`, nil)
	if len(rec.writes) != 4 {
		t.Fatalf("%d writes, want 4", len(rec.writes))
	}
	for i, w := range rec.writes[:3] {
		if w.AdminID != admin || w.LocalTargets == nil || len(*w.LocalTargets) != 2 || w.ListenInterface == nil || *w.ListenInterface != "eth0" {
			t.Fatalf("write %d: admin %d (want %d), targets %v, interface %v", i, w.AdminID, admin, w.LocalTargets, w.ListenInterface)
		}
		kept, added := (*w.LocalTargets)[0], (*w.LocalTargets)[1]
		if kept.ID == nil || *kept.ID != 3 || kept.Protocol != nil || kept.Address != nil || kept.ConfirmToken != nil {
			t.Errorf("write %d: kept target %+v", i, kept)
		}
		if added.ID != nil || added.Protocol == nil || *added.Protocol != "udp" || *added.Address != "192.168.1.16" || *added.PrefixLength != 28 || *added.PortFrom != 9981 || *added.PortTo != 9982 ||
			*added.ConfirmToken != "tok" || *added.WideConfirm != "16,2" {
			t.Errorf("write %d: new target %+v", i, added)
		}
	}
	if w := rec.writes[3]; w.LocalTargets != nil || w.ListenInterface != nil {
		t.Errorf("a write without targets changes them: %v %v", w.LocalTargets, w.ListenInterface)
	}
	if test.Code != http.StatusOK || !strings.Contains(test.Body.String(),
		`"localHint":{"address":"192.168.1.20","hostname":"box.home.invalid","port":9981,"scheme":"http"}`) {
		t.Errorf("test: %d %s", test.Code, test.Body.String())
	}

	src := send(t, h, http.MethodGet, BasePath+"/admin/live/sources/7", "p18", "", nil)
	var got struct {
		ListenInterface string           `json:"listenInterface"`
		LocalTargets    []map[string]any `json:"localTargets"`
		LocalNotAllowed []map[string]any `json:"localNotAllowed"`
	}
	if err := json.Unmarshal(src.Body.Bytes(), &got); err != nil || src.Code != http.StatusOK {
		t.Fatalf("source: %d %s", src.Code, src.Body.String())
	}
	if got.ListenInterface != "eth0" || len(got.LocalTargets) != 2 || got.LocalTargets[0]["hostname"] != "box.home.invalid" ||
		got.LocalTargets[0]["wide"] != false || got.LocalTargets[1]["wide"] != true || got.LocalTargets[1]["prefixLength"] != float64(28) ||
		got.LocalTargets[0]["confirmedAt"] != float64(1_700_000_000_000) || got.LocalTargets[0]["protocol"] != "tcp" ||
		got.LocalTargets[1]["protocol"] != "udp" {
		t.Errorf("source targets: %s", src.Body.String())
	}
	if len(got.LocalNotAllowed) != 2 || got.LocalNotAllowed[0]["network"] != "10.0.0.0/24" || got.LocalNotAllowed[0]["entries"] != float64(250) ||
		got.LocalNotAllowed[0]["scheme"] != "http" || got.LocalNotAllowed[1]["scheme"] != nil {
		t.Errorf("source summary rows: %s", src.Body.String())
	}
	if strings.Contains(src.Body.String(), "10.0.0.1") {
		t.Errorf("a summary row names a single address: %s", src.Body.String())
	}

	ov := send(t, h, http.MethodGet, BasePath+"/admin/live/overview", "p18", "", nil)
	if ov.Code != http.StatusOK || !strings.Contains(ov.Body.String(), `"localTargetSources":1,"localTargets":2`) ||
		!strings.Contains(ov.Body.String(), `"network":{"interfaces":[{"addresses":["192.168.1.5"],"multicast":true,"name":"eth0"}],"mode":"host","multicastSuspectMissing":true}`) {
		t.Errorf("overview: %d %s", ov.Code, ov.Body.String())
	}
	ev := send(t, h, http.MethodGet, BasePath+"/admin/live/events", "p18", "", nil)
	if ev.Code != http.StatusOK || !strings.Contains(ev.Body.String(), `"accountEmail":"admin@example.invalid"`) ||
		!strings.Contains(ev.Body.String(), `"hostname":"box.home.invalid"`) || !strings.Contains(ev.Body.String(), `"port":9981,"portTo":9982`) ||
		!strings.Contains(ev.Body.String(), `"udp":{"datagrams":900,"floodDropped":3,"foreignDropped":4,"invalidDropped":5,"late":2,"lost":9,"receiveBuffer":425984}`) {
		t.Errorf("events: %d %s", ev.Code, ev.Body.String())
	}
	if strings.Count(ev.Body.String(), `"udp"`) != 1 || strings.Count(ev.Body.String(), `"portTo"`) != 1 {
		t.Errorf("events without a range or UDP carry the fields: %s", ev.Body.String())
	}
	in := send(t, h, http.MethodGet, BasePath+"/admin/live/ingests", "p18", "", nil)
	if in.Code != http.StatusOK || strings.Count(in.Body.String(), `"udp"`) != 1 ||
		!strings.Contains(in.Body.String(), `"udp":{"datagrams":100,"floodDropped":0,"foreignDropped":0,"invalidDropped":0,"late":0,"lost":1,"receiveBuffer":4194304}`) {
		t.Errorf("ingests: %d %s", in.Code, in.Body.String())
	}
}

// resolveNetSpy records the requests of resolveLiveNetTarget; the other operations are not called.
type resolveNetSpy struct {
	LiveNetTargetService
	mu   sync.Mutex
	reqs []model.LiveNetTargetResolve
}

func (s *resolveNetSpy) Resolve(_ context.Context, _ int64, req model.LiveNetTargetResolve) (model.LiveNetTargetResolution, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reqs = append(s.reqs, req)
	return model.LiveNetTargetResolution{Protocol: req.Protocol, Host: req.Host, Addresses: []model.LiveNetTargetCandidate{},
		Refused: []model.LiveNetTargetRefused{}}, nil
}

// resolveLiveNetTarget hands the protocol and the source to the catalogue (S4, S6 of the security
// review of stage H) and answers the protocol; an absent sourceId is 0, a new source.
func TestLiveNetTargetResolveMapping(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	spy := &resolveNetSpy{}
	o := pf.opts
	o.LiveNetTargets = spy
	h := NewHandler(o)
	const path = BasePath + "/admin/live/net-targets/resolve"
	for body, want := range map[string]model.LiveNetTargetResolve{
		`{"protocol":"udp","host":"192.168.1.50","portFrom":5000,"sourceId":7}`: {SourceID: 7, Protocol: "udp", Host: "192.168.1.50", PortFrom: 5000},
		`{"protocol":"tcp","host":"192.168.1.20","portFrom":9981}`:              {Protocol: "tcp", Host: "192.168.1.20", PortFrom: 9981},
	} {
		rec := send(t, h, http.MethodPost, path, "p18", body, nil)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"protocol":"`+want.Protocol+`"`) {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body.String())
		}
		spy.mu.Lock()
		got := spy.reqs[len(spy.reqs)-1]
		spy.mu.Unlock()
		if got.SourceID != want.SourceID || got.Protocol != want.Protocol || got.Host != want.Host || got.PortFrom != want.PortFrom {
			t.Errorf("%s: request %+v, want %+v", body, got, want)
		}
	}
}
