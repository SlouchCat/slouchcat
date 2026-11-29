package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Cross-cutting tests of live TV stage H (concept 28, P9) against the real catalogue of the
// fixture (contract_live_fixture_test.go; hostnames through liveFixtureLookup, no DNS): only an
// administrator with the primary profile confirms a fixed target in the home network (AK-L-045,
// the part of AK-L-239 for a non-administrator), resolveLiveNetTarget through the handler, and no
// answer carries a secret of a source or the confirm token. The run against the simulator with
// the target sensor is live_nettargets_cross_sim_livetest_test.go.

// netTargetRefused is the answer to every other caller of a fixed-target operation. AK-L-045 and
// AK-L-239 say 404; the operations are x-visibility admin, and the gate of every administration
// operation answers 403 forbidden with the same body whatever the operation and the object
// (TestContractAdminOperations, and stage 1a for the live administration in
// TestLiveWithoutRightSame404InEveryState). The 404 «never 403» of the concept is the rule for
// objects of viewers (channels, sessions); an administration operation reveals no object to a
// non-administrator either way (interpretation of the build session, P9).
const netTargetRefused = http.StatusForbidden

// resolveSpy counts the calls that reach the resolution of fixed targets.
type resolveSpy struct {
	LiveNetTargetService
	calls atomic.Int32
}

func (s *resolveSpy) Resolve(ctx context.Context, adminID int64, req model.LiveNetTargetResolve) (model.LiveNetTargetResolution, error) {
	s.calls.Add(1)
	return s.LiveNetTargetService.Resolve(ctx, adminID, req)
}

// countRows counts rows of the fixture's database.
func countRows(t *testing.T, pf profileFixture, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pf.f.DB.Read.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// resolveTarget resolves a target as the owner and returns the token.
func resolveTarget(t *testing.T, h http.Handler, body string) gen.LiveNetTargetResolution {
	t.Helper()
	rec := send(t, h, http.MethodPost, BasePath+"/admin/live/net-targets/resolve", "p18", body, nil)
	var res gen.LiveNetTargetResolution
	decode(t, rec, &res)
	if rec.Code != http.StatusOK || res.ConfirmToken == nil || len(res.Addresses) != 1 {
		t.Fatalf("resolve %s: %d %s", body, rec.Code, rec.Body.String())
	}
	return res
}

// AK-L-045, AK-L-239 (only the administrator): an account without a chosen profile, the primary
// profile of an account without administration, its other profile, a child profile of the owner
// and of the second administrator get the same refusal from resolving, from creating a source
// with a target, from adding a target to a source and from reading a source; no request reaches
// the resolution, no target and no log entry is written. Without a session 401. The owner with
// the primary profile confirms the same target: one target, one entry in the log.
func TestLiveNetTargetsOnlyAdministrator(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	spy := &resolveSpy{LiveNetTargetService: pf.live.cat}
	o := pf.opts
	o.LiveNetTargets = spy
	h := NewHandler(o)

	res := resolveTarget(t, h, fmt.Sprintf(`{"protocol":"tcp","sourceId":%d,"host":"192.168.1.20","portFrom":9981}`, liveSource))
	target := fmt.Sprintf(`"localTargets":[{"protocol":"tcp","address":"192.168.1.20","portFrom":9981,"confirmToken":%q}]`, *res.ConfirmToken)
	calls := []liveCall{
		{http.MethodPost, "/admin/live/net-targets/resolve", `{"protocol":"tcp","host":"192.168.1.20","portFrom":9981}`},
		{http.MethodPost, "/admin/live/net-targets/resolve", `{"protocol":"tcp","host":"box.home.invalid","portFrom":9981}`},
		{http.MethodPost, "/admin/live/sources", `{"kind":"m3u_url","name":"Heimnetz","url":"http://192.168.1.20:9981/list.m3u",` + target + `}`},
		{http.MethodPatch, fmt.Sprintf("/admin/live/sources/%d?confirm=0", liveSource), `{` + target + `}`},
		{http.MethodGet, fmt.Sprintf("/admin/live/sources/%d", liveSource), ""},
		{http.MethodGet, "/admin/live/overview", ""},
	}
	var want string
	for _, c := range calls {
		for _, token := range []string{"none", "pg", "pg18", "p6", "pa2k"} {
			rec := send(t, h, c.method, BasePath+c.path, token, c.body, nil)
			body := liveProblemBody(t, rec.Body.Bytes())
			if want == "" {
				want = body
			}
			if rec.Code != netTargetRefused || problemCode(t, rec) != "forbidden" || body != want {
				t.Errorf("%s %s as %s: %d %s, want %d with the same body", c.method, c.path, token, rec.Code, rec.Body.String(), netTargetRefused)
			}
		}
		if rec := send(t, h, c.method, BasePath+c.path, "", c.body, nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a session: %d, want 401", c.method, c.path, rec.Code)
		}
	}
	if n := spy.calls.Load(); n != 1 {
		t.Errorf("%d calls reached the resolution, want only the owner's", n)
	}
	if n := countRows(t, pf, `SELECT count(*) FROM live_net_targets`); n != 0 {
		t.Errorf("%d fixed targets after the refused calls", n)
	}
	if n := countRows(t, pf, `SELECT count(*) FROM live_stream_events WHERE kind LIKE 'net_target_%'`); n != 0 {
		t.Errorf("%d log entries after the refused calls", n)
	}

	rec := send(t, h, http.MethodPatch, fmt.Sprintf("%s/admin/live/sources/%d?confirm=0", BasePath, liveSource), "p18", `{`+target+`}`, nil)
	var src gen.LiveSource
	decode(t, rec, &src)
	if rec.Code != http.StatusOK || src.LocalTargets == nil || len(*src.LocalTargets) != 1 || (*src.LocalTargets)[0].Address != "192.168.1.20" {
		t.Fatalf("owner confirms: %d %s", rec.Code, rec.Body.String())
	}
	if n := countRows(t, pf, `SELECT count(*) FROM live_stream_events WHERE kind = 'net_target_confirmed' AND detail LIKE '%"port":9981%'`); n != 1 {
		t.Errorf("%d log entries of the confirmation, want 1", n)
	}
}

// resolveLiveNetTarget through the handler with the catalogue: the calling administrator's
// resolution maps candidates, refusals and the token, a hostname resolves once (liveFixtureLookup);
// 422 for a network wider than 16 addresses and an unknown hostname, 429 with Retry-After after
// 10 requests a minute, 501 without the service.
func TestLiveNetTargetResolveHandler(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	h := pf.h
	const path = BasePath + "/admin/live/net-targets/resolve"
	calls := 0
	resolve := func(body string) *gen.LiveNetTargetResolution {
		t.Helper()
		calls++
		rec := send(t, h, http.MethodPost, path, "p18", body, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("resolve %s: %d %s", body, rec.Code, rec.Body.String())
		}
		var res gen.LiveNetTargetResolution
		decode(t, rec, &res)
		return &res
	}

	res := resolve(`{"protocol":"tcp","host":"192.168.1.16","prefixLength":28,"portFrom":9981}`)
	if res.Host != "192.168.1.16" || len(res.Addresses) != 1 || res.Addresses[0].PrefixLength != 28 || !res.Addresses[0].Wide ||
		res.Addresses[0].AddressCount != 16 || res.Addresses[0].PortCount != 1 || res.ConfirmToken == nil || res.ExpiresAt == nil ||
		res.Refused == nil || len(res.Refused) != 0 {
		b, _ := json.Marshal(res)
		t.Errorf("/28: %s", b)
	}
	res = resolve(`{"protocol":"tcp","host":"127.0.0.1","portFrom":8096}`)
	if len(res.Addresses) != 0 || len(res.Refused) != 1 || res.Refused[0].Reason != "loopback" || res.ConfirmToken != nil {
		b, _ := json.Marshal(res)
		t.Errorf("loopback: %s", b)
	}
	res = resolve(`{"protocol":"tcp","host":"box.home.invalid","portFrom":9981}`)
	if res.Host != "box.home.invalid" || res.Hostname == nil || !*res.Hostname || len(res.Addresses) != 1 ||
		res.Addresses[0].Address != "192.168.1.20" || res.ConfirmToken == nil {
		b, _ := json.Marshal(res)
		t.Errorf("hostname: %s", b)
	}

	for body, field := range map[string]string{
		`{"protocol":"tcp","host":"192.168.1.0","prefixLength":24,"portFrom":9981}`: "prefixLength",
		`{"protocol":"tcp","host":"unbekannt.home.invalid","portFrom":9981}`:        "host",
	} {
		calls++
		rec := send(t, h, http.MethodPost, path, "p18", body, nil)
		if rec.Code != http.StatusUnprocessableEntity || problemCode(t, rec) != "validation_failed" || !strings.Contains(rec.Body.String(), `"`+field+`"`) {
			t.Errorf("%s: %d %s, want 422 validation_failed on %s", body, rec.Code, rec.Body.String(), field)
		}
	}
	for calls < 10 {
		resolve(`{"protocol":"tcp","host":"192.168.1.20","portFrom":9981}`)
	}
	rec := send(t, h, http.MethodPost, path, "p18", `{"protocol":"tcp","host":"192.168.1.20","portFrom":9981}`, nil)
	if rec.Code != http.StatusTooManyRequests || problemCode(t, rec) != "live_too_fast" || rec.Header().Get("Retry-After") == "" {
		t.Errorf("11th call: %d %s Retry-After %q, want 429 live_too_fast", rec.Code, rec.Body.String(), rec.Header().Get("Retry-After"))
	}
	// The limit is the administrator's: the second administrator still resolves.
	if rec := send(t, h, http.MethodPost, path, "pa2", `{"protocol":"tcp","host":"192.168.1.20","portFrom":9981}`, nil); rec.Code != http.StatusOK {
		t.Errorf("second administrator: %d %s", rec.Code, rec.Body.String())
	}

	o := pf.opts
	o.LiveNetTargets = nil
	if rec := send(t, NewHandler(o), http.MethodPost, path, "p18", `{"protocol":"tcp","host":"192.168.1.20","portFrom":9981}`, nil); rec.Code != http.StatusNotImplemented {
		t.Errorf("without the service: %d, want 501", rec.Code)
	}
}

// AK-L-245 with stage H: the fixture source (user, password and header with a secret) gets a
// fixed target confirmed by hostname; the source, the list of sources, the log, the overview, the
// diagnosis, the ingests and the import items name the target, the hostname, the port and the
// administrator, never a secret of the source, the confirm token or the administrator's id.
func TestLiveNetTargetAnswersCarryNoSecret(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	h := pf.h
	res := resolveTarget(t, h, fmt.Sprintf(`{"protocol":"tcp","sourceId":%d,"host":"box.home.invalid","portFrom":9981,"portTo":9982}`, liveSource))
	body := fmt.Sprintf(`{"localTargets":[{"protocol":"tcp","address":"192.168.1.20","portFrom":9981,"portTo":9982,"confirmToken":%q,"wideConfirm":"1,2"}]}`,
		*res.ConfirmToken)
	rec := send(t, h, http.MethodPatch, fmt.Sprintf("%s/admin/live/sources/%d?confirm=0", BasePath, liveSource), "p18", body, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm: %d %s", rec.Code, rec.Body.String())
	}
	secrets := append([]string{*res.ConfirmToken, "confirmToken", "account_id", "accountId"}, liveSecrets...)
	for _, p := range []string{fmt.Sprintf("/admin/live/sources/%d", liveSource), "/admin/live/sources", "/admin/live/events?limit=100",
		"/admin/live/overview", "/admin/live/diagnostics", "/admin/live/ingests", fmt.Sprintf("/admin/live/imports/%d/items?limit=100", liveImport)} {
		rec := send(t, h, http.MethodGet, BasePath+p, "p18", "", nil)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: %d %s", p, rec.Code, rec.Body.String())
		}
		for _, s := range secrets {
			if strings.Contains(rec.Body.String(), s) {
				t.Errorf("%s carries %q: %.300s", p, s, rec.Body.String())
			}
		}
	}
	var src gen.LiveSource
	decode(t, send(t, h, http.MethodGet, fmt.Sprintf("%s/admin/live/sources/%d", BasePath, liveSource), "p18", "", nil), &src)
	if src.LocalTargets == nil || len(*src.LocalTargets) != 1 || (*src.LocalTargets)[0].Hostname == nil ||
		*(*src.LocalTargets)[0].Hostname != "box.home.invalid" || (*src.LocalTargets)[0].PortTo != 9982 || !src.HasCredentials {
		b, _ := json.Marshal(src)
		t.Errorf("source %s", b)
	}
	var evs gen.LiveEventPage
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/events?kind=net_target_confirmed", "p18", "", nil), &evs)
	if len(evs.Items) != 1 || evs.Items[0].Host == nil || *evs.Items[0].Host != "192.168.1.20" || evs.Items[0].Port == nil || *evs.Items[0].Port != 9981 ||
		evs.Items[0].PortTo == nil || *evs.Items[0].PortTo != 9982 || evs.Items[0].Hostname == nil || *evs.Items[0].Hostname != "box.home.invalid" ||
		evs.Items[0].AccountEmail == nil || *evs.Items[0].AccountEmail != pf.f.Account.Email {
		b, _ := json.Marshal(evs)
		t.Errorf("log %s", b)
	}
}

// S4 and S6 of the security review of stage H through the API: a udp target at the address and
// port of an http list is no target for it, a tcp target at the sender and port of a udp stream
// none for that, and a group over tcp is never a candidate; a token resolved for one source does
// not confirm a target of a new source. Every refused write stores no target and no log entry.
func TestLiveNetTargetProtocolAndSourceCross(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	h := pf.h
	create := func(what, body string, field, code string) {
		t.Helper()
		rec := send(t, h, http.MethodPost, BasePath+"/admin/live/sources", "p18", body, nil)
		want := fmt.Sprintf(`{"code":%q,"field":%q}`, code, field)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s: %d %s, want 422 with %s", what, rec.Code, rec.Body.String(), want)
		}
	}
	udp := resolveTarget(t, h, `{"protocol":"udp","host":"192.168.1.20","portFrom":9981}`)
	if udp.Protocol != gen.LiveNetProtocolUdp {
		t.Errorf("resolution protocol %q", udp.Protocol)
	}
	create("http list with a udp target", fmt.Sprintf(`{"kind":"m3u_url","name":"Heimnetz","url":"http://192.168.1.20:9981/list.m3u",`+
		`"localTargets":[{"protocol":"udp","address":"192.168.1.20","portFrom":9981,"confirmToken":%q}]}`, *udp.ConfirmToken), "url", "local_not_allowed")
	tcp := resolveTarget(t, h, `{"protocol":"tcp","host":"192.168.1.30","portFrom":5004}`)
	create("udp stream with a tcp target", fmt.Sprintf(`{"kind":"single","name":"Kamera","url":"udp://192.168.1.30@:5004",`+
		`"localTargets":[{"protocol":"tcp","address":"192.168.1.30","portFrom":5004,"confirmToken":%q}]}`, *tcp.ConfirmToken), "url", "local_not_allowed")
	create("the token of a tcp target as udp", fmt.Sprintf(`{"kind":"m3u_url","name":"Heimnetz","url":"https://list.example.invalid/l.m3u",`+
		`"localTargets":[{"protocol":"udp","address":"192.168.1.30","portFrom":5004,"confirmToken":%q}]}`, *tcp.ConfirmToken),
		"localTargets[0].confirmToken", "invalid")
	rec := send(t, h, http.MethodPost, BasePath+"/admin/live/net-targets/resolve", "p18", `{"protocol":"tcp","host":"239.1.1.1","portFrom":5000}`, nil)
	var g gen.LiveNetTargetResolution
	decode(t, rec, &g)
	if rec.Code != http.StatusOK || len(g.Addresses) != 0 || len(g.Refused) != 1 || g.Refused[0].Reason != "multicast" || g.ConfirmToken != nil {
		t.Errorf("group over tcp: %d %s", rec.Code, rec.Body.String())
	}
	rec = send(t, h, http.MethodPost, BasePath+"/admin/live/net-targets/resolve", "p18", `{"protocol":"udp","host":"192.168.1.20","portFrom":80}`, nil)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `{"code":"privileged_port","field":"portFrom"}`) {
		t.Errorf("udp below 1024: %d %s", rec.Code, rec.Body.String())
	}
	rec = send(t, h, http.MethodPost, BasePath+"/admin/live/net-targets/resolve", "p18", `{"host":"192.168.1.20","portFrom":9981}`, nil)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `{"code":"required","field":"protocol"}`) {
		t.Errorf("without a protocol: %d %s", rec.Code, rec.Body.String())
	}
	other := resolveTarget(t, h, fmt.Sprintf(`{"protocol":"tcp","sourceId":%d,"host":"192.168.1.20","portFrom":9981}`, liveSource))
	create("the token of another source", fmt.Sprintf(`{"kind":"m3u_url","name":"Heimnetz","url":"http://192.168.1.20:9981/list.m3u",`+
		`"localTargets":[{"protocol":"tcp","address":"192.168.1.20","portFrom":9981,"confirmToken":%q}]}`, *other.ConfirmToken),
		"localTargets[0].confirmToken", "invalid")
	if n := countRows(t, pf, `SELECT count(*) FROM live_net_targets`); n != 0 {
		t.Errorf("%d fixed targets after the refused writes", n)
	}
	if n := countRows(t, pf, `SELECT count(*) FROM live_stream_events WHERE kind LIKE 'net_target_%'`); n != 0 {
		t.Errorf("%d log entries after the refused writes", n)
	}
}
