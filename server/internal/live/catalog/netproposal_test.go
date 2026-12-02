package catalog

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The addresses of these tests are invented: the groups in MCAST-TEST-NET (233.252.0.0/24, RFC
// 5771), a multicast group of organisation-local scope (ff15::/16), private devices in 10.77.0.0/16
// and a unique local IPv6 network (fd12:3456:789a::/48).

// proposalList is a list with 41 groups in three /28 (40 on one port, one of them over RTP), a
// group on another port, two devices over HTTP in one /28, one in a /28 with .1, one in the /28 of
// the gateway 10.77.7.20, one IPv6 device, one IPv6 group and a device in the home network named by
// a hostname.
func proposalList() string {
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for i := range 40 {
		fmt.Fprintf(&b, "#EXTINF:-1,Gruppe %d\nudp://@233.252.0.%d:5000\n", i, i)
	}
	b.WriteString("#EXTINF:-1,RTP\nrtp://@233.252.0.41:5000\n")
	b.WriteString("#EXTINF:-1,Anderer Port\nudp://@233.252.0.50:5002\n")
	b.WriteString("#EXTINF:-1,Geraet A\nhttp://10.77.5.20:8080/a.ts\n")
	b.WriteString("#EXTINF:-1,Geraet B\nhttp://10.77.5.21:8080/b.ts\n")
	b.WriteString("#EXTINF:-1,Neben Punkt Eins\nhttp://10.77.5.3:8080/c.ts\n")
	b.WriteString("#EXTINF:-1,Neben Gateway\nhttp://10.77.7.22:8080/d.ts\n")
	b.WriteString("#EXTINF:-1,Sechs\nhttp://[fd12:3456:789a::25]:8080/e.ts\n")
	b.WriteString("#EXTINF:-1,Sechs Gruppe\nudp://@[ff15::1:7]:5000\n")
	b.WriteString("#EXTINF:-1,Name im Heimnetz\nhttp://tuner.localhost:8080/f.ts\n")
	return b.String()
}

// newProposalSource is a harness with the gateway 10.77.7.20 and an imported source of
// proposalList that is on and has no listening interface.
func newProposalSource(t *testing.T) (*netHarness, model.LiveSource) {
	t.Helper()
	n := newNetHarness(t)
	n.gws = append(n.gws, netip.MustParseAddr("10.77.7.20"))
	list := proposalList()
	u := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, list) }))
	src := n.createURLSource("Vorschlag", u+"/l.m3u")
	if im := n.runImport(src.ID); im.Outcome != "ok" {
		t.Fatalf("import %+v", im)
	}
	return n, src
}

func (n *netHarness) blocked(sourceID int64) int {
	return n.count(`SELECT count(*) FROM live_channel_streams WHERE source_id = ? AND state = 'local_not_allowed'`, sourceID)
}

func wantCode(t *testing.T, step string, err error, field, code string) {
	t.Helper()
	var verr *model.ValidationError
	if !errors.As(err, &verr) || !strings.Contains(fmt.Sprint(err), field) || !strings.Contains(fmt.Sprint(err), code) {
		t.Fatalf("%s: %v, want 422 %s %s", step, err, field, code)
	}
}

func wantConflict(t *testing.T, step string, err error, reason string) {
	t.Helper()
	var c *model.LiveConflictError
	if !errors.As(err, &c) || c.Reason != reason {
		t.Fatalf("%s: %v, want 409 %s", step, err, reason)
	}
}

// TestNetTargetProposal (ninth addendum to question 37, contract 1.55.0, 12 4.5): the proposal
// covers the blocked entries with networks /28 (/124) and one port each, the most entries first;
// a network with .1 or the gateway in it is uncovered with its reason, an entry without an address
// only counted; never a single address. One acceptance stores every network as a confirmed target
// through the write of updateLiveSource: S-13 first (422 enabled interface_missing, the token stays
// usable), then with the interface; the entries leave local_not_allowed, every target has its event
// in the log of the administration, the rule revision rises. The token is then stale.
func TestNetTargetProposal(t *testing.T) {
	n, src := newProposalSource(t)
	if b := n.blocked(src.ID); b != 49 {
		t.Fatalf("%d entries blocked after the import, want 49", b)
	}
	p, err := n.svc.Proposal(n.ctx, n.admin, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := "[{udp 233.252.0.0 28 5000 5000 16 1 16} {udp 233.252.0.16 28 5000 5000 16 1 16} {udp 233.252.0.32 28 5000 5000 16 1 9} " +
		"{tcp 10.77.5.16 28 8080 8080 16 1 2} {tcp fd12:3456:789a::20 124 8080 8080 16 1 1} {udp 233.252.0.48 28 5002 5002 16 1 1} " +
		"{udp ff15::1:0 124 5000 5000 16 1 1}]"
	if got := fmt.Sprint(p.Targets); got != want {
		t.Errorf("targets %s, want %s", got, want)
	}
	if got, want := fmt.Sprint(p.Uncovered), "[{tcp 10.77.5.0/28 8080 1 gateway} {tcp 10.77.7.16/28 8080 1 gateway}]"; got != want {
		t.Errorf("uncovered %s, want %s", got, want)
	}
	if p.Networks != 7 || p.Addresses != 112 || p.Entries != 46 || p.UncoveredEntries != 2 || p.WithoutNetwork != 1 ||
		p.ExistingTargets != 0 || p.MaxTargets != 16 || !p.ListFromInternet || !p.InterfaceMissing || p.Token == "" ||
		!p.ExpiresAt.Equal(n.now.Add(10*time.Minute).Truncate(time.Second)) {
		t.Errorf("proposal %+v", p)
	}
	for _, s := range []string{"10.77.5.20", "10.77.5.21", "233.252.0.41", "fd12:3456:789a::25", "ff15::1:7"} {
		if strings.Contains(fmt.Sprintf("%+v", p), s+" ") || strings.Contains(fmt.Sprintf("%+v", p), s+"}") {
			t.Errorf("the proposal names the address %s", s)
		}
	}
	if c := n.count(`SELECT count(*) FROM live_net_targets`); c != 0 {
		t.Fatalf("a proposal stored %d targets", c)
	}

	accept := func(token string, iface *string, confirm *int) (model.LiveSource, error) {
		return n.svc.AcceptProposal(n.ctx, src.ID, model.LiveNetTargetProposalAccept{Token: token, ListenInterface: iface, AdminID: n.admin}, confirm)
	}
	_, err = accept(p.Token, nil, ptr(0))
	wantCode(t, "a source that is on without an interface", err, "enabled", "interface_missing")
	_, err = accept(p.Token, ptr("eth-test"), nil)
	wantConflict(t, "without confirm", err, model.LiveConflictConfirmRunning)
	rev := n.count(`SELECT rules_rev FROM live_sources WHERE id = ?`, src.ID)
	got, err := accept(p.Token, ptr("eth-test"), ptr(0))
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	if len(got.LocalTargets) != 7 || got.ListenInterface != "eth-test" || got.InterfaceMissing() {
		t.Fatalf("source after the acceptance: %+v", got)
	}
	for i, tg := range got.LocalTargets {
		if !tg.Wide || (tg.PrefixLength != 28 && tg.PrefixLength != 124) || tg.PortFrom != tg.PortTo || tg.Hostname != "" {
			t.Errorf("target %d: %+v", i, tg)
		}
	}
	if b := n.blocked(src.ID); b != 3 {
		t.Errorf("%d entries blocked after the acceptance, want 3 (two refused networks, one hostname)", b)
	}
	if got, want := fmt.Sprint(got.LocalNotAllowed), "[{10.77.5.0/28 8080 http 1} {10.77.7.16/28 8080 http 1}]"; got != want {
		t.Errorf("summary %s, want %s", got, want)
	}
	if c := n.count(`SELECT count(*) FROM live_stream_events WHERE kind = 'net_target_confirmed' AND source_id = ?`, src.ID); c != 7 {
		t.Errorf("%d log entries, want 7", c)
	}
	if c := n.count(`SELECT count(*) FROM live_stream_events WHERE kind = 'net_target_confirmed' AND detail LIKE '%"account_id":7%'`); c != 7 {
		t.Errorf("%d log entries name the administrator, want 7", c)
	}
	if r := n.count(`SELECT rules_rev FROM live_sources WHERE id = ?`, src.ID); r <= rev {
		t.Errorf("rule revision %d, want above %d", r, rev)
	}
	if !strings.Contains(n.log.String(), "live net target proposal accepted") {
		t.Error("no log line of the acceptance")
	}
	_, err = accept(p.Token, ptr("eth-test"), ptr(0))
	wantConflict(t, "the token again", err, model.LiveConflictChanged)

	// What is left: two networks the rules refuse, nothing to propose and no token.
	p, err = n.svc.Proposal(n.ctx, n.admin, src.ID)
	if err != nil || len(p.Targets) != 0 || p.Token != "" || len(p.Uncovered) != 2 || p.ExistingTargets != 7 || p.InterfaceMissing {
		t.Errorf("proposal after the acceptance %+v %v", p, err)
	}
	if _, err := n.svc.Proposal(n.ctx, n.admin, 999); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("an unknown source: %v, want not found", err)
	}
}

// TestNetTargetProposalLimit: the proposal fills the source up to 16 targets, the fullest networks
// first; the rest is uncovered with reason limit. A target the source holds already is no
// proposal again.
func TestNetTargetProposalLimit(t *testing.T) {
	n, src := newProposalSource(t)
	for i := range 13 {
		n.exec(`INSERT INTO live_net_targets (source_id, proto, family, address, prefix_len, port_from, port_to, confirmed_at)
			VALUES (?, 'tcp', 4, ?, 32, 9000, 9000, 0)`, src.ID, fmt.Sprintf("10.77.9.%d", i+2))
	}
	p, err := n.svc.Proposal(n.ctx, n.admin, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := "[{udp 233.252.0.0 28 5000 5000 16 1 16} {udp 233.252.0.16 28 5000 5000 16 1 16} {udp 233.252.0.32 28 5000 5000 16 1 9}]"
	if got := fmt.Sprint(p.Targets); got != want || p.ExistingTargets != 13 {
		t.Errorf("targets %s with %d existing, want %s with 13", got, p.ExistingTargets, want)
	}
	wantUncovered := "[{tcp 10.77.5.16/28 8080 2 limit} {tcp 10.77.5.0/28 8080 1 gateway} {tcp 10.77.7.16/28 8080 1 gateway} " +
		"{tcp fd12:3456:789a::20/124 8080 1 limit} {udp 233.252.0.48/28 5002 1 limit} {udp ff15::1:0/124 5000 1 limit}]"
	if got := fmt.Sprint(p.Uncovered); got != wantUncovered || p.UncoveredEntries != 7 {
		t.Errorf("uncovered %s (%d entries), want %s (7)", got, p.UncoveredEntries, wantUncovered)
	}
	if _, err := n.svc.UpdateSource(n.ctx, src.ID, model.LiveSourceWrite{Enabled: ptr(false), AdminID: n.admin}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	p, err = n.svc.Proposal(n.ctx, n.admin, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	// A source that is off takes udp targets without an interface (Z-8b) and shows it.
	s, err := n.svc.AcceptProposal(n.ctx, src.ID, model.LiveNetTargetProposalAccept{Token: p.Token, AdminID: n.admin}, ptr(0))
	if err != nil || len(s.LocalTargets) != 16 || !s.InterfaceMissing() {
		t.Fatalf("accept: %d targets, interface missing %v, %v", len(s.LocalTargets), s.InterfaceMissing(), err)
	}
	// The next proposal finds no room.
	p, err = n.svc.Proposal(n.ctx, n.admin, src.ID)
	if err != nil || len(p.Targets) != 0 || p.Token != "" || p.UncoveredEntries != 7 || p.Uncovered[0].Reason != model.LiveNetReasonLimit {
		t.Errorf("proposal of a full source %+v %v", p, err)
	}
}

// TestNetTargetProposalToken: the token holds only for the administrator and the source of the
// proposal, 10 minutes; it is 422 token invalid otherwise. A change of the targets or of the blocked
// entries since the proposal, also one between the check and the write, is 409 changed. A refused
// acceptance stores nothing.
func TestNetTargetProposalToken(t *testing.T) {
	n, src := newProposalSource(t)
	if _, err := n.svc.UpdateSource(n.ctx, src.ID, model.LiveSourceWrite{ListenInterface: ptr("eth-test"), AdminID: n.admin}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	other := n.createURLSource("Andere", "https://list.example.invalid/l.m3u")
	propose := func() string {
		t.Helper()
		p, err := n.svc.Proposal(n.ctx, n.admin, src.ID)
		if err != nil || p.Token == "" {
			t.Fatalf("proposal %+v %v", p, err)
		}
		return p.Token
	}
	accept := func(sourceID, adminID int64, token string) error {
		_, err := n.svc.AcceptProposal(n.ctx, sourceID, model.LiveNetTargetProposalAccept{Token: token, AdminID: adminID}, ptr(0))
		return err
	}
	token := propose()
	wantCode(t, "another administrator", accept(src.ID, 8, token), "token", "invalid")
	wantCode(t, "another source", accept(other.ID, n.admin, token), "token", "invalid")
	wantCode(t, "a malformed token", accept(src.ID, n.admin, token[:len(token)-2]), "token", "invalid")
	wantCode(t, "a changed token", accept(src.ID, n.admin, "B"+token[1:]), "token", "invalid")
	n.advance(10*time.Minute + time.Second)
	wantCode(t, "an expired token", accept(src.ID, n.admin, token), "token", "invalid")

	// Another save of the targets since the proposal.
	token = propose()
	n.exec(`INSERT INTO live_net_targets (source_id, proto, family, address, prefix_len, port_from, port_to, confirmed_at)
		VALUES (?, 'tcp', 4, '10.77.9.2', 32, 9000, 9000, 0)`, src.ID)
	wantConflict(t, "targets changed", accept(src.ID, n.admin, token), model.LiveConflictChanged)
	n.exec(`DELETE FROM live_net_targets`)
	// Blocked entries changed (an import took one away).
	token = propose()
	n.exec(`UPDATE live_channel_streams SET missing_since = 1 WHERE source_id = ? AND site = 'udp://233.252.0.3:5000'`, src.ID)
	wantConflict(t, "entries changed", accept(src.ID, n.admin, token), model.LiveConflictChanged)
	// A save between the check of the proposal and the write (C6 of the review of stage H).
	token = propose()
	n.svc.beforeSourceWrite = func() {
		n.svc.beforeSourceWrite = nil
		n.exec(`INSERT INTO live_net_targets (source_id, proto, family, address, prefix_len, port_from, port_to, confirmed_at)
			VALUES (?, 'tcp', 4, '10.77.9.3', 32, 9000, 9000, 0)`, src.ID)
	}
	wantConflict(t, "targets changed during the write", accept(src.ID, n.admin, token), model.LiveConflictChanged)
	if c := n.count(`SELECT count(*) FROM live_net_targets`); c != 1 {
		t.Errorf("%d targets after the refused acceptances, want the one of the other save", c)
	}
	if c := n.count(`SELECT count(*) FROM live_stream_events WHERE kind = 'net_target_confirmed'`); c != 0 {
		t.Errorf("%d log entries after the refused acceptances", c)
	}
	// An import between the check of the proposal and the write takes a blocked entry away.
	token = propose()
	n.svc.beforeSourceWrite = func() {
		n.svc.beforeSourceWrite = nil
		n.exec(`UPDATE live_channel_streams SET missing_since = 1 WHERE source_id = ? AND site = 'udp://233.252.0.4:5000'`, src.ID)
	}
	wantConflict(t, "entries changed during the write", accept(src.ID, n.admin, token), model.LiveConflictChanged)
	if c := n.count(`SELECT count(*) FROM live_net_targets`); c != 1 {
		t.Errorf("%d targets after the acceptance refused during the write, want 1", c)
	}
	// Read again, it is accepted shortly before the token expires, and only once.
	token = propose()
	n.advance(10*time.Minute - time.Second)
	if err := accept(src.ID, n.admin, token); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if err := accept(src.ID, n.admin, token); err == nil {
		t.Error("the token was accepted twice")
	}
}

// TestNetTargetProposalSpentOnce: the token of a proposal is spent with its targets; a second
// acceptance of the same state (as after a failed commit) is 422 token invalid.
func TestNetTargetProposalSpentOnce(t *testing.T) {
	n, src := newProposalSource(t)
	if _, err := n.svc.UpdateSource(n.ctx, src.ID, model.LiveSourceWrite{ListenInterface: ptr("eth-test"), AdminID: n.admin}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	p, err := n.svc.Proposal(n.ctx, n.admin, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	b, err := base64.RawURLEncoding.DecodeString(p.Token)
	if err != nil {
		t.Fatal(err)
	}
	if err := n.svc.spendTokens([]tokenUse{{key: sha256.Sum256(b), exp: p.ExpiresAt, field: "token"}}); err != nil {
		t.Fatal(err)
	}
	_, err = n.svc.AcceptProposal(n.ctx, src.ID, model.LiveNetTargetProposalAccept{Token: p.Token, AdminID: n.admin}, ptr(0))
	wantCode(t, "a spent token", err, "token", "invalid")
	if c := n.count(`SELECT count(*) FROM live_net_targets`); c != 0 {
		t.Errorf("%d targets stored with a spent token", c)
	}
}
