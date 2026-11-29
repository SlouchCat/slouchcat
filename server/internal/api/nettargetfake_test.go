package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// netTargetFake stands in for the resolution of fixed targets (LiveNetTargetService) until the
// catalog of stage H implements it (package P5); package P9 replaces it with the real service and
// deletes this file (plan of stage H, R-H9). It resolves no hostname, refuses loopback,
// unspecified, link-local and public addresses, keeps 10 requests per minute per administrator and
// records the administrator of the last call.
type netTargetFake struct {
	mu      sync.Mutex
	calls   map[int64][]time.Time
	lastBy  int64
	lastReq model.LiveNetTargetResolve
}

func newNetTargetFake() *netTargetFake { return &netTargetFake{calls: map[int64][]time.Time{}} }

func (f *netTargetFake) Resolve(_ context.Context, adminID int64, req model.LiveNetTargetResolve) (model.LiveNetTargetResolution, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now()
	recent := f.calls[adminID][:0]
	for _, at := range f.calls[adminID] {
		if now.Sub(at) < time.Minute {
			recent = append(recent, at)
		}
	}
	if len(recent) >= 10 {
		f.calls[adminID] = recent
		return model.LiveNetTargetResolution{}, &model.LiveTooFastError{RetryAfter: time.Minute - now.Sub(recent[0])}
	}
	f.calls[adminID], f.lastBy, f.lastReq = append(recent, now), adminID, req

	addr, err := netip.ParseAddr(req.Host)
	if err != nil {
		return model.LiveNetTargetResolution{}, (&model.ValidationError{}).Add("host", "unresolvable")
	}
	portTo := req.PortFrom
	if req.PortTo != nil {
		portTo = *req.PortTo
	}
	bits := addr.BitLen()
	if req.PrefixLength != nil {
		bits = *req.PrefixLength
	}
	ports := portTo - req.PortFrom + 1
	if ports < 1 || ports > 16 || bits > addr.BitLen() || addr.BitLen()-bits > 4 {
		return model.LiveNetTargetResolution{}, (&model.ValidationError{}).Add("prefixLength", "too_wide")
	}
	hosts := 1 << (addr.BitLen() - bits)
	res := model.LiveNetTargetResolution{Host: addr.String()}
	switch {
	case addr.IsLoopback():
		res.Refused = append(res.Refused, model.LiveNetTargetRefused{Address: addr.String(), Reason: "loopback"})
	case addr.IsUnspecified():
		res.Refused = append(res.Refused, model.LiveNetTargetRefused{Address: addr.String(), Reason: "unspecified"})
	case addr.IsLinkLocalUnicast():
		res.Refused = append(res.Refused, model.LiveNetTargetRefused{Address: addr.String(), Reason: "link_local"})
	case !addr.IsPrivate() && !addr.IsMulticast():
		res.Refused = append(res.Refused, model.LiveNetTargetRefused{Address: addr.String(), Reason: "public"})
	default:
		prefix := netip.PrefixFrom(addr, bits).Masked()
		res.Addresses = append(res.Addresses, model.LiveNetTargetCandidate{Address: prefix.Addr().String(), PrefixLength: bits,
			PortFrom: req.PortFrom, PortTo: portTo, Wide: hosts > 1 || ports > 1, AddressCount: hosts, PortCount: ports})
		res.ConfirmToken, res.ExpiresAt = "fake-confirm-token", now.Add(10*time.Minute)
	}
	return res, nil
}

func (f *netTargetFake) last() (int64, model.LiveNetTargetResolve) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastBy, f.lastReq
}

// resolveLiveNetTarget through the handler: the calling administrator reaches the service, the
// answer maps candidates, refusals and the token; 422 for an invalid target, 429 with Retry-After
// after 10 requests a minute, 501 without the service.
func TestLiveNetTargetResolveHandler(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	fake := newNetTargetFake()
	o := pf.opts
	o.LiveNetTargets = fake
	h := NewHandler(o)
	const path = BasePath + "/admin/live/net-targets/resolve"

	rec := send(t, h, http.MethodPost, path, "p18", `{"host":"192.168.1.16","prefixLength":28,"portFrom":9981}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("resolve: %d %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Host      string `json:"host"`
		Addresses []struct {
			Address                 string
			PrefixLength            int
			PortFrom, PortTo        int
			Wide                    bool
			AddressCount, PortCount int
		} `json:"addresses"`
		Refused      []map[string]string `json:"refused"`
		ConfirmToken string              `json:"confirmToken"`
		ExpiresAt    int64               `json:"expiresAt"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Host != "192.168.1.16" || len(got.Addresses) != 1 || got.Addresses[0].PrefixLength != 28 || !got.Addresses[0].Wide ||
		got.Addresses[0].AddressCount != 16 || got.Addresses[0].PortCount != 1 || got.ConfirmToken == "" || got.ExpiresAt == 0 ||
		got.Refused == nil {
		t.Errorf("resolution %+v", got)
	}
	by, req := fake.last()
	if by == 0 || by != pf.sessions["p18"].Account.ID || req.PrefixLength == nil || *req.PrefixLength != 28 || req.PortFrom != 9981 || req.PortTo != nil {
		t.Errorf("service saw administrator %d (want %d) and %+v", by, pf.sessions["p18"].Account.ID, req)
	}

	rec = send(t, h, http.MethodPost, path, "p18", `{"host":"127.0.0.1","portFrom":8096}`, nil)
	if rec.Code != http.StatusOK || !json.Valid(rec.Body.Bytes()) {
		t.Fatalf("loopback: %d %s", rec.Code, rec.Body.String())
	}
	var refused struct {
		Addresses    []any               `json:"addresses"`
		Refused      []map[string]string `json:"refused"`
		ConfirmToken *string             `json:"confirmToken"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &refused)
	if refused.Addresses == nil || len(refused.Addresses) != 0 || len(refused.Refused) != 1 || refused.Refused[0]["reason"] != "loopback" ||
		refused.ConfirmToken != nil {
		t.Errorf("loopback: %s", rec.Body.String())
	}

	rec = send(t, h, http.MethodPost, path, "p18", `{"host":"192.168.1.0","prefixLength":24,"portFrom":9981}`, nil)
	if rec.Code != http.StatusUnprocessableEntity || problemCode(t, rec) != "validation_failed" {
		t.Errorf("/24: %d %s, want 422 validation_failed", rec.Code, rec.Body.String())
	}
	for i := 0; i < 7; i++ { // 3 calls so far, the 10th still passes
		if rec = send(t, h, http.MethodPost, path, "p18", `{"host":"192.168.1.20","portFrom":9981}`, nil); rec.Code != http.StatusOK {
			t.Fatalf("call %d: %d", i+4, rec.Code)
		}
	}
	rec = send(t, h, http.MethodPost, path, "p18", `{"host":"192.168.1.20","portFrom":9981}`, nil)
	if rec.Code != http.StatusTooManyRequests || problemCode(t, rec) != "live_too_fast" || rec.Header().Get("Retry-After") == "" {
		t.Errorf("11th call: %d %s Retry-After %q, want 429 live_too_fast", rec.Code, rec.Body.String(), rec.Header().Get("Retry-After"))
	}

	o.LiveNetTargets = nil
	if rec = send(t, NewHandler(o), http.MethodPost, path, "p18", `{"host":"192.168.1.20","portFrom":9981}`, nil); rec.Code != http.StatusNotImplemented {
		t.Errorf("without the service: %d, want 501", rec.Code)
	}
}
