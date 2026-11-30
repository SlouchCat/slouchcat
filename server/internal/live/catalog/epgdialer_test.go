package catalog

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// epgSource adds a url EPG source and returns its id.
func (n *netHarness) epgSource(name string) int64 {
	n.t.Helper()
	n.exec(`INSERT INTO live_epg_sources (kind, name, position, url_enc, created_at, updated_at) VALUES ('url', ?, 0, 'v1:x', 0, 0)`, name)
	return int64(n.count(`SELECT max(id) FROM live_epg_sources`))
}

// resolveEPG resolves a target of the protocol for the EPG source id (0: a new one).
func (n *netHarness) resolveEPG(id int64, proto, host string, prefix *int, from int) (model.LiveNetTargetResolution, error) {
	return n.svc.Resolve(n.ctx, n.admin, model.LiveNetTargetResolve{Owner: model.LiveNetOwnerEPGSource, EPGSourceID: id,
		Protocol: proto, Host: host, PrefixLength: prefix, PortFrom: from})
}

// saveEPG is a save of LiveEPGSourceWrite.localTargets as package live/epg does it: the check
// before the transaction, the write in it, the end of running fetches after the commit.
func (n *netHarness) saveEPG(id int64, list []model.LiveNetTargetWrite) error {
	n.t.Helper()
	p, verr, err := n.svc.CheckEPGTargets(n.ctx, id, n.admin, &list, nil)
	if err != nil {
		return err
	}
	if verr != nil {
		return verr
	}
	if err := n.svc.inTx(n.ctx, func(q *liveq.Queries) error {
		return n.svc.WriteEPGTargets(n.ctx, q, id, p, n.svc.nowMs())
	}); err != nil {
		return err
	}
	n.svc.EPGTargetsSaved(n.ctx, id, p)
	return nil
}

// TestEPGTargets (H part of AK-L-367, form and rules): the fixed targets of an EPG source follow
// the rules of the live sources, tcp only (Z-5); a confirmToken holds for its EPG source only,
// never for another one or a live source, and no token of a live source holds for an EPG source;
// a network needs the second confirmation; the log of the administration names the EPG source
// with the resolved address; a concurrent save is a conflict; deleting keeps a revoked event.
func TestEPGTargets(t *testing.T) {
	n := newNetHarness(t)
	a, b := n.epgSource("a"), n.epgSource("b")

	if _, err := n.resolveEPG(a, model.LiveNetProtoUDP, "192.168.1.20", nil, 5000); firstCode(err) != "protocol:invalid" {
		t.Errorf("udp for an EPG source: %s", firstCode(err))
	}
	if _, err := n.svc.Resolve(n.ctx, n.admin, model.LiveNetTargetResolve{Owner: "channel", Protocol: model.LiveNetProtoTCP,
		Host: "192.168.1.20", PortFrom: 80}); firstCode(err) != "owner:invalid" {
		t.Errorf("unknown owner: %s", firstCode(err))
	}
	if _, err := n.resolveEPG(-1, model.LiveNetProtoTCP, "192.168.1.20", nil, 80); firstCode(err) != "epgSourceId:invalid" {
		t.Errorf("negative EPG source: %s", firstCode(err))
	}
	res, err := n.resolveEPG(a, model.LiveNetProtoTCP, "tvheadend.home.invalid", nil, 9981)
	if err != nil || len(res.Addresses) != 1 || len(res.Refused) != 1 || res.Refused[0].Reason != "loopback" {
		t.Fatalf("resolve for a: %+v %v", res, err)
	}
	forSource, _ := n.resolveFor(0, model.LiveNetProtoTCP, "192.168.1.20", nil, 9981, nil)
	forNew, _ := n.resolveEPG(0, model.LiveNetProtoTCP, "192.168.1.20", nil, 9981)
	invalid := "localTargets[0].confirmToken:invalid"
	if err := n.saveEPG(b, []model.LiveNetTargetWrite{write(res, 0, "")}); firstCode(err) != invalid {
		t.Errorf("token of a for b: %s", firstCode(err))
	}
	if err := n.saveEPG(a, []model.LiveNetTargetWrite{write(forSource, 0, "")}); firstCode(err) != invalid {
		t.Errorf("token of a new live source for a: %s", firstCode(err))
	}
	if err := n.saveEPG(a, []model.LiveNetTargetWrite{write(forNew, 0, "")}); firstCode(err) != invalid {
		t.Errorf("token of a new EPG source for a: %s", firstCode(err))
	}
	list := []model.LiveNetTargetWrite{write(forNew, 0, "")}
	if _, err := n.svc.CreateSource(n.ctx, model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("Liste"), URL: ptr("https://list.example.invalid/a.m3u"),
		LocalTargets: &list, AdminID: n.admin}); firstCode(err) != invalid {
		t.Errorf("token of an EPG source for a live source: %s", firstCode(err))
	}
	udp := model.LiveNetProtoUDP
	w := write(res, 0, "")
	w.Protocol = &udp
	if err := n.saveEPG(a, []model.LiveNetTargetWrite{w}); firstCode(err) != "localTargets[0].protocol:invalid" {
		t.Errorf("udp entry: %s", firstCode(err))
	}
	n.advance(61_000_000_000)

	// A network of 16 addresses only with the second confirmation.
	wide, err := n.resolveEPG(a, model.LiveNetProtoTCP, "192.168.1.16", ptr(28), 80)
	if err != nil || len(wide.Addresses) != 1 || !wide.Addresses[0].Wide {
		t.Fatalf("resolve network: %+v %v", wide, err)
	}
	if err := n.saveEPG(a, []model.LiveNetTargetWrite{write(wide, 0, "")}); firstCode(err) != "localTargets[0].wideConfirm:required" {
		t.Errorf("network without the second confirmation: %s", firstCode(err))
	}
	if n.count(`SELECT count(*) FROM live_net_targets`) != 0 {
		t.Fatal("a refused save stored targets")
	}

	// Confirmed: a row of a, an event with the resolved address and the hostname, a warning line.
	if err := n.saveEPG(a, []model.LiveNetTargetWrite{write(res, 0, "")}); err != nil {
		t.Fatal(err)
	}
	if n.count(`SELECT count(*) FROM live_net_targets WHERE epg_source_id = ? AND source_id IS NULL AND address = '192.168.1.20' AND port_from = 9981`, a) != 1 {
		t.Error("stored target")
	}
	if n.count(`SELECT count(*) FROM live_stream_events WHERE kind = ? AND source_id IS NULL AND json_extract(detail, '$.epg_source_id') = ?
		AND json_extract(detail, '$.host') = '192.168.1.20' AND json_extract(detail, '$.hostname') = 'tvheadend.home.invalid'
		AND json_extract(detail, '$.account_id') = ?`, eventNetConfirmed, a, n.admin) != 1 {
		t.Error("event of the confirmation")
	}
	if l := n.log.String(); !strings.Contains(l, `"msg":"live net target confirmed","component":"live.catalog","epg_source_id":`) {
		t.Errorf("warning line: %s", l)
	}
	got, err := n.svc.EPGTargets(n.ctx, a)
	if err != nil || len(got) != 1 || got[0].Address != "192.168.1.20" || got[0].Hostname != "tvheadend.home.invalid" {
		t.Errorf("EPGTargets %+v %v", got, err)
	}
	if got, _ := n.svc.EPGTargets(n.ctx, b); len(got) != 0 {
		t.Errorf("targets of b %+v", got)
	}
	// Two saves checked against the same list: the second is a conflict.
	keep := []model.LiveNetTargetWrite{}
	p1, _, _ := n.svc.CheckEPGTargets(n.ctx, a, n.admin, &keep, nil)
	p2, _, _ := n.svc.CheckEPGTargets(n.ctx, a, n.admin, &keep, nil)
	for i, p := range []*EPGTargetPlan{p1, p2} {
		err := n.svc.inTx(n.ctx, func(q *liveq.Queries) error { return n.svc.WriteEPGTargets(n.ctx, q, a, p, n.svc.nowMs()) })
		var c *model.LiveConflictError
		if (i == 0) != (err == nil) || (i == 1 && !errors.As(err, &c)) {
			t.Errorf("save %d: %v", i, err)
		}
	}
	if n.count(`SELECT count(*) FROM live_stream_events WHERE kind = ? AND json_extract(detail, '$.epg_source_id') = ?`, eventNetRevoked, a) != 1 {
		t.Error("event of the revocation")
	}
	// The token of the revoked target again: spent.
	if err := n.saveEPG(a, []model.LiveNetTargetWrite{write(res, 0, "")}); firstCode(err) != invalid {
		t.Errorf("token spent: %s", firstCode(err))
	}

	// Deleting a source: the cascade takes its targets, the log keeps a revoked event.
	res, _ = n.resolveEPG(b, model.LiveNetProtoTCP, "192.168.1.21", nil, 80)
	if err := n.saveEPG(b, []model.LiveNetTargetWrite{write(res, 0, "")}); err != nil {
		t.Fatal(err)
	}
	var plan *EPGTargetPlan
	if err := n.svc.inTx(n.ctx, func(q *liveq.Queries) error {
		var err error
		plan, err = n.svc.RevokeEPGTargets(n.ctx, q, b, n.svc.nowMs()) // package live/epg deletes the source here
		return err
	}); err != nil {
		t.Fatal(err)
	}
	n.exec(`DELETE FROM live_epg_sources WHERE id = ?`, b)
	n.svc.EPGTargetsSaved(n.ctx, b, plan)
	if n.count(`SELECT count(*) FROM live_net_targets`) != 0 || n.count(`SELECT count(*) FROM live_stream_events WHERE kind = ? AND json_extract(detail, '$.epg_source_id') = ?`, eventNetRevoked, b) != 1 {
		t.Error("delete of an EPG source")
	}
}

// TestBlockedEPGURL: an address of a url EPG source in the home network outside its targets is
// refused without a connection and gives the hint of the test; inside them, at another port, a
// public address and a hostname.
func TestBlockedEPGURL(t *testing.T) {
	n := newNetHarness(t)
	id := n.epgSource("a")
	res, _ := n.resolveEPG(id, model.LiveNetProtoTCP, "192.168.1.20", nil, 9981)
	list := []model.LiveNetTargetWrite{write(res, 0, "")}
	plan, verr, err := n.svc.CheckEPGTargets(n.ctx, id, n.admin, &list, nil)
	if err != nil || verr != nil || !plan.Changed() || plan.Count() != 1 {
		t.Fatalf("check %v %v", verr, err)
	}
	for raw, want := range map[string]bool{
		"http://192.168.1.20:9981/xmltv.xml": false,
		"http://192.168.1.20:9982/xmltv.xml": true,
		"http://192.168.1.21:9981/xmltv.xml": true,
		"https://epg.example.invalid/a.xml":  false,
		"https://203.0.113.7/a.xml":          false,
	} {
		u, _ := url.Parse(raw)
		got, hint := n.svc.BlockedEPGURL(plan, u)
		if got != want || (hint != nil) != want {
			t.Errorf("%s: blocked %v hint %+v", raw, got, hint)
		}
	}
	u, _ := url.Parse("http://192.168.1.20:9981/xmltv.xml")
	if blocked, hint := n.svc.BlockedEPGURL(nil, u); !blocked || hint == nil || hint.Address != "192.168.1.20" || hint.Port != 9981 {
		t.Errorf("without targets: %v %+v", blocked, hint)
	}
}
