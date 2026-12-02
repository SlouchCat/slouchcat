package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
)

// The proposal of fixed targets through the handler with the catalogue of the fixture (contract
// 1.55.0, ninth addendum to question 37). The three streams of the fixture source are made to
// point to invented groups of MCAST-TEST-NET (233.252.0.0/24, RFC 5771) outside its targets, so
// they wait in one network /28.
func TestLiveNetTargetProposalHandler(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	h := pf.h
	if _, err := pf.f.DB.Write.Exec(`UPDATE live_channel_streams SET state = 'local_not_allowed', scheme = 'udp',
		site = 'udp://233.252.0.' || id || ':5000' WHERE source_id = ?`, liveSource); err != nil {
		t.Fatal(err)
	}
	waiting := countRows(t, pf, `SELECT count(*) FROM live_channel_streams WHERE source_id = ? AND state = 'local_not_allowed'
		AND missing_since IS NULL`, liveSource)
	if waiting == 0 {
		t.Fatal("the fixture source has no stream")
	}
	path := fmt.Sprintf("%s/admin/live/sources/%d/net-target-proposal", BasePath, liveSource)
	propose := func() gen.LiveNetTargetProposal {
		t.Helper()
		rec := send(t, h, http.MethodGet, path, "p18", "", nil)
		var p gen.LiveNetTargetProposal
		decode(t, rec, &p)
		if rec.Code != http.StatusOK || p.Token == nil || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("proposal: %d %v %s, want 200 with no-store", rec.Code, rec.Header(), rec.Body.String())
		}
		return p
	}
	accept := func(token, query, extra string) *httptest.ResponseRecorder {
		return send(t, h, http.MethodPost, path+"/accept"+query, "p18", fmt.Sprintf(`{"token":%q%s}`, token, extra), nil)
	}

	p := propose()
	if len(p.Targets) != 1 || p.Targets[0].Protocol != gen.LiveNetProtocolUdp || p.Targets[0].Address != "233.252.0.0" ||
		p.Targets[0].PrefixLength != 28 || p.Targets[0].PortFrom != 5000 || p.Targets[0].PortTo != 5000 || p.Targets[0].AddressCount != 16 ||
		p.Targets[0].Entries != waiting || p.Totals.Networks != 1 || p.Totals.Addresses != 16 || p.Totals.Entries != waiting ||
		len(p.Uncovered) != 0 || p.MaxTargets != 16 || p.ExpiresAt == nil || !p.InterfaceMissing {
		t.Fatalf("proposal %+v", p)
	}

	// Only the administrator with the primary profile: every other caller gets the same refusal,
	// nothing is stored.
	var want string
	for _, c := range []liveCall{{http.MethodGet, path, ""}, {http.MethodPost, path + "/accept?confirm=0", fmt.Sprintf(`{"token":%q}`, *p.Token)}} {
		for _, token := range []string{"none", "pg", "pg18", "p6", "pa2k"} {
			rec := send(t, h, c.method, c.path, token, c.body, nil)
			body := liveProblemBody(t, rec.Body.Bytes())
			if want == "" {
				want = body
			}
			if rec.Code != netTargetRefused || problemCode(t, rec) != "forbidden" || body != want {
				t.Errorf("%s %s as %s: %d %s, want %d with the same body", c.method, c.path, token, rec.Code, rec.Body.String(), netTargetRefused)
			}
		}
		if rec := send(t, h, c.method, c.path, "", c.body, nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a session: %d, want 401", c.method, c.path, rec.Code)
		}
	}
	if n := countRows(t, pf, `SELECT count(*) FROM live_net_targets`); n != 0 {
		t.Fatalf("%d targets after the refused calls", n)
	}

	// The fixture source is on: a udp target without an interface is 422 (Z-8b).
	rec := accept(*p.Token, "?confirm=0", "")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "interface_missing") {
		t.Fatalf("accept for a source that is on: %d %s, want 422 interface_missing", rec.Code, rec.Body.String())
	}
	if rec := accept("kein-token", "?confirm=0", ""); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"token"`) {
		t.Errorf("a malformed token: %d %s, want 422 on token", rec.Code, rec.Body.String())
	}
	// Turned off, the source takes the targets; a second proposal of the same state is stale then.
	if rec := send(t, h, http.MethodPatch, fmt.Sprintf("%s/admin/live/sources/%d?confirm=0", BasePath, liveSource), "p18",
		`{"enabled":false}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("turn off: %d %s", rec.Code, rec.Body.String())
	}
	first, second := propose(), propose()
	if rec := accept(*first.Token, "", ""); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "confirm_running") {
		t.Errorf("without confirm: %d %s, want 409 confirm_running", rec.Code, rec.Body.String())
	}
	rec = accept(*first.Token, "?confirm=0", "")
	var src gen.LiveSource
	decode(t, rec, &src)
	if rec.Code != http.StatusOK || src.LocalTargets == nil || len(*src.LocalTargets) != 1 || (*src.LocalTargets)[0].Address != "233.252.0.0" ||
		(*src.LocalTargets)[0].PrefixLength != 28 || !(*src.LocalTargets)[0].Wide || src.LocalNotAllowed != nil {
		t.Fatalf("accept: %d %s", rec.Code, rec.Body.String())
	}
	if n := countRows(t, pf, `SELECT count(*) FROM live_stream_events WHERE kind = 'net_target_confirmed' AND source_id = ?
		AND detail LIKE '%"host":"233.252.0.0/28"%'`, liveSource); n != 1 {
		t.Errorf("%d log entries of the acceptance, want 1", n)
	}
	if rec := send(t, h, http.MethodPost, BasePath+"/admin/live/sources/9999/net-target-proposal/accept?confirm=0", "p18",
		fmt.Sprintf(`{"token":%q}`, *second.Token), nil); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"token"`) {
		t.Errorf("an unknown source: %d %s, want 422 on token", rec.Code, rec.Body.String())
	}
	if rec := accept(*second.Token, "?confirm=0", ""); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"changed"`) {
		t.Errorf("a stale proposal: %d %s, want 409 changed", rec.Code, rec.Body.String())
	}
	if n := countRows(t, pf, `SELECT count(*) FROM live_net_targets`); n != 1 {
		t.Errorf("%d targets, want 1", n)
	}
	// Nothing left to propose: no token.
	rec = send(t, h, http.MethodGet, path, "p18", "", nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"token"`) || !strings.Contains(rec.Body.String(), `"targets":[]`) {
		t.Errorf("proposal after the acceptance: %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodGet, BasePath+"/admin/live/sources/9999/net-target-proposal", "p18", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown source: %d, want 404", rec.Code)
	}

	o := pf.opts
	o.LiveNetTargets = nil
	if rec := send(t, NewHandler(o), http.MethodGet, path, "p18", "", nil); rec.Code != http.StatusNotImplemented {
		t.Errorf("without the service: %d, want 501", rec.Code)
	}
}
