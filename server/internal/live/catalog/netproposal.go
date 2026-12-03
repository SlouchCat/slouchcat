package catalog

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The proposal of fixed targets (contract 1.55.0, ninth addendum to question 37, 12 4.5): Marco's
// word «Der Server soll die Vorschläge berechnen und die Freigabe vorschlagen und der
// Serverbetreiber soll dies einfach nur akzeptieren können.» Proposal groups the blocked entries of
// a source per protocol, network /28 (/124) and port and proposes one target per group, the most
// entries first, until the source would have 16 targets; a group netguard.Confirmable refuses and
// every group beyond the 16 is uncovered with its reason. Never a single address, never a port
// range (interpretation of the build session). The token binds exactly this proposal to the
// administrator and the source for 10 minutes; AcceptProposal spends it once and stores the
// targets through the write of updateLiveSource, so every rule, the log and the new connection of
// the receivers are the same as for a target confirmed by hand. Nothing here connects to a target.

const (
	proposalVersion = 1
	proposalTagLen  = 8
	proposalLen     = 1 + 4 + tokenNonceLen + 2*proposalTagLen // version, expiry, nonce, two tags
)

// proposalGroup is one protocol, network and port of blocked entries.
type proposalGroup struct {
	proto netguard.Proto
	net   netip.Prefix
	port  uint16
}

// proposal is a proposal computed from the stored state of a source.
type proposal struct {
	cur     []netTarget
	sites   [sha256.Size]byte     // the blocked sites with their entries as read (sitesDigest)
	groups  map[proposalGroup]int // blocked entries per group
	order   []proposalGroup       // the groups, the most entries first
	targets []netTarget           // the proposed targets, in the order of the groups
	out     model.LiveNetTargetProposal
}

// compareGroups orders the groups of p: the most entries first, then protocol, network and port.
func (p *proposal) compareGroups(a, b proposalGroup) int {
	if c := cmp.Compare(p.groups[b], p.groups[a]); c != 0 {
		return c
	}
	if c := strings.Compare(string(a.proto), string(b.proto)); c != 0 {
		return c
	}
	if c := a.net.Addr().Compare(b.net.Addr()); c != 0 {
		return c
	}
	return cmp.Compare(a.port, b.port)
}

// proposalOf computes the proposal of a source from its stored targets and blocked entries.
func (s *Service) proposalOf(ctx context.Context, sourceID int64) (*proposal, error) {
	src, err := s.loadSource(ctx, s.read, sourceID)
	if err != nil {
		return nil, err
	}
	rows, err := s.read.ListLiveSourceLocalSites(ctx, sourceID)
	if err != nil {
		return nil, fmt.Errorf("list live local sites: %w", err)
	}
	p := &proposal{cur: storedTargets(src.targets), sites: sitesDigest(rows), groups: map[proposalGroup]int{}}
	p.out = model.LiveNetTargetProposal{Targets: []model.LiveNetProposedTarget{}, Uncovered: []model.LiveNetUncovered{},
		ExistingTargets: len(p.cur), MaxTargets: maxNetTargets}
	for _, r := range rows {
		scheme, host, port, ok := siteTarget(r.Site.String)
		a, err := netip.ParseAddr(strings.Trim(host, "[]"))
		if !ok || err != nil || a.Zone() != "" || port == 0 {
			p.out.WithoutNetwork += int(r.Entries)
			continue
		}
		p.groups[proposalGroup{proto: schemeProto(scheme), net: summaryNet(a), port: port}] += int(r.Entries)
	}
	for g := range p.groups {
		p.order = append(p.order, g)
	}
	slices.SortFunc(p.order, p.compareGroups)
	env := s.confirmEnv()
	free := max(maxNetTargets-len(p.cur), 0)
	for _, g := range p.order {
		t := netTarget{proto: g.proto, prefix: g.net, ports: netguard.Ports{First: g.port, Last: g.port}, wide: true}
		if slices.ContainsFunc(p.cur, func(c netTarget) bool { return c.proto == t.proto && c.prefix == t.prefix && c.ports == t.ports }) {
			continue // held already; the entries are blocked from an older state
		}
		reason := string(netguard.Confirmable(t.proto, t.prefix, t.ports, env))
		if reason == "" && len(p.targets) >= free {
			reason = model.LiveNetReasonLimit
		}
		n := p.groups[g]
		if reason != "" {
			p.out.UncoveredEntries += n
			if len(p.out.Uncovered) < maxLocalRows {
				p.out.Uncovered = append(p.out.Uncovered, model.LiveNetUncovered{Protocol: string(g.proto), Network: g.net.String(),
					Port: int(g.port), Entries: n, Reason: reason})
			}
			continue
		}
		a, ports := countOf(t)
		p.targets = append(p.targets, t)
		p.out.Targets = append(p.out.Targets, model.LiveNetProposedTarget{Protocol: string(t.proto), Address: g.net.Addr().String(),
			PrefixLength: g.net.Bits(), PortFrom: int(g.port), PortTo: int(g.port), AddressCount: a, PortCount: ports, Entries: n})
		p.out.Networks++
		p.out.Addresses += a
		p.out.Entries += n
	}
	all := append(slices.Clone(p.cur), p.targets...)
	p.out.ListFromInternet = listFromInternet(src, all)
	p.out.InterfaceMissing = model.LiveInterfaceMissing(src.ListenInterface.String, targetProtocols(all))
	return p, nil
}

// sitesDigest is the digest of the blocked sites of a source with their entries, in the order of
// the sites, so the write can tell whether an import changed them since the proposal was read.
func sitesDigest(rows []liveq.ListLiveSourceLocalSitesRow) [sha256.Size]byte {
	lines := make([]string, len(rows))
	for i, r := range rows {
		lines[i] = fmt.Sprintf("%s|%s|%d", r.Site.String, r.Scheme, r.Entries)
	}
	slices.Sort(lines)
	return sha256.Sum256([]byte(strings.Join(lines, "\n")))
}

// digest is what the token of a proposal binds besides the administrator and the source: the
// stored targets, the blocked entries per group and the proposed targets. Another save of the
// targets, an import that changes the blocked entries, or a gateway or interface that changes what
// may be confirmed makes the proposal stale.
func (p *proposal) digest() []byte {
	h := sha256.New()
	for _, t := range p.cur {
		fmt.Fprintf(h, "t%d|", t.id)
	}
	for _, g := range p.order {
		fmt.Fprintf(h, "g%s|%s|%d|%d|", g.proto, g.net, g.port, p.groups[g])
	}
	for _, t := range p.targets {
		fmt.Fprintf(h, "p%s|%s|%d|", t.proto, t.prefix, t.ports.First)
	}
	return h.Sum(nil)
}

// listFromInternet reports whether the list of a source comes from the internet (12 4.5, the extra
// sentence of the confirmation): a list address or an Xtream panel whose host no tcp target of tg
// holds, by its address and port or by the hostname it was resolved from. An uploaded file and a
// single stream have no list.
func listFromInternet(src *sourceRow, tg []netTarget) bool {
	if src.Kind != kindURL && src.Kind != kindXtream {
		return false
	}
	u, err := url.Parse(src.url)
	if err != nil || u.Hostname() == "" {
		return true
	}
	if a, ok := parseTargetAddr(u.Hostname()); ok {
		return !inTargets(guardTargets(tg), netguard.ProtoTCP, netip.AddrPortFrom(a, urlPort(u)))
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	return !slices.ContainsFunc(tg, func(t netTarget) bool { return t.proto == netguard.ProtoTCP && t.hostname == host })
}

// Proposal answers getLiveNetTargetProposal (api.LiveNetTargetService): only reads.
func (s *Service) Proposal(ctx context.Context, adminID, sourceID int64) (model.LiveNetTargetProposal, error) {
	p, err := s.proposalOf(ctx, sourceID)
	if err != nil {
		return model.LiveNetTargetProposal{}, err
	}
	if len(p.targets) > 0 {
		exp := s.now().Add(confirmTTL).Truncate(time.Second)
		p.out.Token, p.out.ExpiresAt = s.proposalToken(adminID, sourceID, exp, []byte(rand.Text()[:tokenNonceLen]), p.digest()), exp
	}
	return p.out, nil
}

// proposalTag is a tag of a proposal token: part "auth" binds administrator, source, expiry and
// nonce, part "state" the digest of the proposal as well. The label keeps these tags apart from
// the tags of a confirmToken, which start with the 8 bytes of the administrator.
func (s *Service) proposalTag(part string, adminID, sourceID int64, exp time.Time, nonce, digest []byte) []byte {
	m := hmac.New(sha256.New, s.netKey)
	fmt.Fprintf(m, "net-target-proposal|%s|%d|%d|%d|%s|", part, adminID, sourceID, exp.Unix(), nonce)
	m.Write(digest)
	return m.Sum(nil)[:proposalTagLen]
}

// proposalToken is version, expiry (Unix seconds), nonce and the two tags, base64url.
func (s *Service) proposalToken(adminID, sourceID int64, exp time.Time, nonce, digest []byte) string {
	b := []byte{proposalVersion}
	b = binary.BigEndian.AppendUint32(b, uint32(exp.Unix())) //nolint:gosec // G115: Unix seconds of now + 10 min fit until 2106
	b = append(b, nonce...)
	b = append(b, s.proposalTag("auth", adminID, sourceID, exp, nonce, nil)...)
	b = append(b, s.proposalTag("state", adminID, sourceID, exp, nonce, digest)...)
	return base64.RawURLEncoding.EncodeToString(b)
}

// AcceptProposal answers acceptLiveNetTargetProposal (api.LiveNetTargetService): the token must be
// one of Proposal for this administrator and source, unexpired and unspent (else 422 token
// invalid), and the proposal computed now must be the one it binds (else 409 live_conflict
// changed). The targets are stored by updateSource with the stored ones kept, each with a
// confirmToken minted here and its second confirmation, so the checks of resolveTargets, S-13
// (422 enabled interface_missing), confirm (409 confirm_running), the log of the administration
// and the new rule revision are those of updateLiveSource. The token is spent with the targets.
func (s *Service) AcceptProposal(ctx context.Context, sourceID int64, a model.LiveNetTargetProposalAccept, confirm *int) (model.LiveSource, error) {
	var verr *model.ValidationError
	b, err := base64.RawURLEncoding.DecodeString(a.Token)
	if err != nil || len(b) != proposalLen || b[0] != proposalVersion {
		return model.LiveSource{}, verr.Add("token", "invalid")
	}
	exp := time.Unix(int64(binary.BigEndian.Uint32(b[1:5])), 0)
	nonce := b[5 : 5+tokenNonceLen]
	auth, state := b[5+tokenNonceLen:5+tokenNonceLen+proposalTagLen], b[5+tokenNonceLen+proposalTagLen:]
	if s.now().After(exp) || !hmac.Equal(auth, s.proposalTag("auth", a.AdminID, sourceID, exp, nonce, nil)) {
		return model.LiveSource{}, verr.Add("token", "invalid")
	}
	p, err := s.proposalOf(ctx, sourceID)
	if err != nil {
		return model.LiveSource{}, err
	}
	if len(p.targets) == 0 || !hmac.Equal(state, s.proposalTag("state", a.AdminID, sourceID, exp, nonce, p.digest())) {
		return model.LiveSource{}, &model.LiveConflictError{Reason: model.LiveConflictChanged}
	}
	// The confirmToken is minted here for this write only: one minute, not the rest of the
	// proposal's 10 minutes, which may run out before resolveTargets checks it.
	confirmToken := s.confirmToken(a.AdminID, Owner{ID: sourceID}, s.now().Add(time.Minute).Truncate(time.Second), "", p.targets)
	list := make([]model.LiveNetTargetWrite, 0, len(p.cur)+len(p.targets))
	ids := make([]int64, 0, len(p.cur))
	for _, t := range p.cur {
		list = append(list, model.LiveNetTargetWrite{ID: &t.id})
		ids = append(ids, t.id)
	}
	for _, t := range p.targets {
		proto, addr, bits, port, wide := string(t.proto), t.prefix.Addr().String(), t.prefix.Bits(), int(t.ports.First), wideConfirmation(t)
		list = append(list, model.LiveNetTargetWrite{Protocol: &proto, Address: &addr, PrefixLength: &bits, PortFrom: &port,
			ConfirmToken: &confirmToken, WideConfirm: &wide})
	}
	acc := &accepted{use: tokenUse{key: sha256.Sum256(b), exp: exp, field: "token"}, ids: ids, sourceID: sourceID, sites: p.sites}
	src, err := s.updateSource(ctx, sourceID, model.LiveSourceWrite{LocalTargets: &list, ListenInterface: a.ListenInterface,
		AdminID: a.AdminID}, confirm, acc)
	if err != nil {
		return model.LiveSource{}, err
	}
	s.log.WarnContext(ctx, "live net target proposal accepted", "source_id", sourceID, "account_id", a.AdminID,
		"net_targets_added", len(p.targets), "entries", p.out.Entries)
	return src, nil
}

// accepted is a proposal that updateSource stores: its token is spent with the targets, and the
// stored targets must still be ids and the blocked sites of the source still sites, the ones it was
// computed with (409 live_conflict changed).
type accepted struct {
	use      tokenUse
	ids      []int64
	sourceID int64
	sites    [sha256.Size]byte
}

// sameSites is a 409 live_conflict (reason changed) when the blocked sites of the source in the
// write's transaction are no longer the ones of the proposal: an import ran in between.
func (a *accepted) sameSites(ctx context.Context, q *liveq.Queries) error {
	rows, err := q.ListLiveSourceLocalSites(ctx, a.sourceID)
	if err != nil {
		return fmt.Errorf("list live local sites: %w", err)
	}
	if sitesDigest(rows) != a.sites {
		return &model.LiveConflictError{Reason: model.LiveConflictChanged}
	}
	return nil
}

// sameIDs reports whether the targets are exactly ids, in order.
func sameIDs(list []netTarget, ids []int64) bool {
	return slices.EqualFunc(list, ids, func(t netTarget, id int64) bool { return t.id == id })
}
