package live

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/companion"
	"github.com/slouchcat/slouchcat/server/internal/live/grants"
	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The network grants of the sources (concept 31 section 8.4, K31-S-02, K31-S-08, K31-S-12). Only
// the reception of live TV asks them: a local target is reached only with a grant of its source
// that names its scheme, address, port and path exactly, checked by the dial guard of every
// connection (source.WithGrants); a multicast group is joined only with a grant, on the interface
// the grant names. Proposals are computed from the catalog, never stored; decided grants are rows
// of live_grants, read at every reload.

// sourceGrants are the granted targets of one source.
type sourceGrants struct {
	set *grants.Set
	// key is the canonical form of the granted targets; a receiver built with another key is
	// closed at the reload (a grant revoked or added renews the connections, K31-S-12).
	key string
}

// noGrants is the grant set of a source without a granted target.
var noGrants = &sourceGrants{set: grants.NewSet(nil)}

// grantsOf returns the grants of a source in the catalog.
func (c *catalog) grantsOf(sourceID int64) *sourceGrants {
	if g := c.grants[sourceID]; g != nil {
		return g
	}
	return noGrants
}

// grantRow is a decided grant as reload and ListGrants read it.
type grantRow struct {
	row    liveq.ListLiveGrantsRow
	target grants.Target
}

// targetOfRow returns the target a row names; ok is false for a row that does not parse.
func targetOfRow(r liveq.ListLiveGrantsRow) (grants.Target, bool) {
	ip, err := netip.ParseAddr(r.Ip)
	if err != nil || r.Port < 1 || r.Port > 65535 {
		return grants.Target{}, false
	}
	t := grants.Target{Kind: r.Kind, Scheme: r.Scheme, IP: ip.Unmap(), Port: uint16(r.Port), Path: r.Path, Exact: r.Exact == 1, Interface: r.Interface}
	if r.SourceIp != "" {
		src, err := netip.ParseAddr(r.SourceIp)
		if err != nil {
			return grants.Target{}, false
		}
		t.SourceIP = src.Unmap()
	}
	return t, true
}

// targetKey is a target in one line, for the key of a grant set.
func targetKey(t grants.Target) string {
	src := ""
	if t.SourceIP.IsValid() {
		src = t.SourceIP.String()
	}
	path := t.Path
	if t.Exact {
		path += "|exact"
	}
	return strings.Join([]string{t.Kind, t.Scheme, t.IP.String(), strconv.Itoa(int(t.Port)), path, src, t.Interface}, "|")
}

// onInterface is t on the interface name.
func onInterface(t grants.Target, name string) grants.Target {
	t.Interface = name
	return t
}

// onDefault is t with the companion's default interface iface when it names none: a grant without an
// interface was given while the companion was off and joins on its default one (concept 34, 4.5).
func onDefault(t grants.Target, iface string) grants.Target {
	if t.Interface == "" && t.Kind == model.LiveGrantMulticast {
		t.Interface = iface
	}
	return t
}

// loadGrants reads the decided grants and returns the grant sets of the sources.
func loadGrants(ctx context.Context, q *liveq.Queries) ([]grantRow, map[int64]*sourceGrants, error) {
	rows, err := q.ListLiveGrants(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("live: list grants: %w", err)
	}
	out := make([]grantRow, 0, len(rows))
	granted := map[int64][]grants.Target{}
	for _, r := range rows {
		t, ok := targetOfRow(r)
		if !ok {
			continue
		}
		out = append(out, grantRow{row: r, target: t})
		if r.State == model.LiveGrantGranted {
			granted[r.SourceID] = append(granted[r.SourceID], t)
		}
	}
	sets := make(map[int64]*sourceGrants, len(granted))
	for id, ts := range granted {
		keys := make([]string, 0, len(ts))
		for _, t := range ts {
			keys = append(keys, targetKey(t))
		}
		sort.Strings(keys)
		sets[id] = &sourceGrants{set: grants.NewSet(ts), key: strings.Join(keys, "\n")}
	}
	return out, sets, nil
}

// refusedReceiver is the receiver of a channel that may not be received: every Open fails with
// err (a multicast group without a grant).
type refusedReceiver struct{ err error }

func (r refusedReceiver) Open(context.Context) (io.ReadCloser, error) { return nil, r.err }
func (refusedReceiver) CloseIdle()                                    {}
func (refusedReceiver) Close()                                        {}

// homePrefixes returns the global IPv6 prefixes of the home network the companion reported last
// (plan B.7); without a companion none.
func (s *Service) homePrefixes() []netip.Prefix {
	if p := s.home.Load(); p != nil {
		return *p
	}
	return nil
}

// refreshHome asks the companion for its interfaces and keeps the global IPv6 prefixes on them:
// the dial guard of live TV treats addresses in them as local (plan B.7). Without a companion the
// prefixes are gone, and it stays at the state of package 1 (named limit).
func (s *Service) refreshHome(ctx context.Context) {
	if s.o.companion == nil {
		return
	}
	ifaces, err := s.o.companion.Interfaces(ctx)
	var out []netip.Prefix
	if err == nil {
		for _, i := range ifaces {
			for _, p := range i.Prefixes {
				if p.Addr().Is6() && !p.Addr().Is4In6() && p.Addr().IsGlobalUnicast() {
					out = append(out, p.Masked())
				}
			}
		}
	}
	s.home.Store(&out)
}

// lookupMemo resolves each host name once per call of its user (a list names one host hundreds of
// times). A failure is kept as well: a host the resolver cannot answer would otherwise be asked
// again for every channel, each time waiting for the resolver, inside the request that added or
// synced the source.
func lookupMemo(lookup grants.Lookup) grants.Lookup {
	type answer struct {
		addrs []netip.Addr
		err   error
	}
	var mu sync.Mutex
	memo := map[string]answer{}
	return func(ctx context.Context, host string) ([]netip.Addr, error) {
		mu.Lock()
		defer mu.Unlock()
		if a, ok := memo[host]; ok {
			return a.addrs, a.err
		}
		a, err := lookup(ctx, host)
		memo[host] = answer{addrs: a, err: err}
		return a, err
	}
}

// isHLSAddress reports an address of an HLS playlist (its segment folder needs a grant as well).
func isHLSAddress(address string) bool {
	u, err := url.Parse(address)
	return err == nil && strings.HasSuffix(strings.ToLower(u.Path), ".m3u8")
}

// needed returns the targets the source needs: the address of a list and the stream of every
// channel, each local target once, without those that can never be granted (those channels end
// with local_address_refused). A needed multicast group names the companion's default interface. What
// only a draft would bring into television counts as d says (draftNeeds).
func (s *Service) needed(ctx context.Context, cat *catalog, d draftNeeds, sourceID int64, lookup grants.Lookup, home []netip.Prefix, iface string) []grants.Target {
	var entries []grants.Entry
	if a := cat.sourceAddr[sourceID]; a != "" && cat.sourceKind[sourceID] == model.LiveSourceList {
		entries = append(entries, grants.Entry{Address: a, HLS: isHLSAddress(a)})
	}
	for _, c := range cat.bySource[sourceID] {
		if d.sources[sourceID] && !c.enabled && !d.show {
			continue // the channel of a single address that is not saved yet
		}
		entries = append(entries, grants.Entry{Address: c.address, HLS: isHLSAddress(c.address), Interface: iface})
	}
	if d.show {
		for _, a := range d.addresses[sourceID] {
			entries = append(entries, grants.Entry{Address: a, HLS: isHLSAddress(a), Interface: iface})
		}
	}
	var out []grants.Target
	for _, t := range grants.Collect(ctx, lookup, entries, home...) {
		if grants.Check(t, s.own, home...) == nil {
			out = append(out, t)
		}
	}
	return out
}

// defaultInterface is the interface of the companion's default route, "" when unknown.
func (s *Service) defaultInterface(ctx context.Context) string {
	if s.o.companion == nil {
		return ""
	}
	ifaces, err := s.o.companion.Interfaces(ctx)
	if err != nil {
		return ""
	}
	for _, i := range ifaces {
		if i.Default {
			return i.Name
		}
	}
	return ""
}

// proposalOf is the open proposal of one source with the targets behind it.
type proposalOf struct {
	open  []model.LiveGrantProposal
	adopt []grants.Target
	// targets are the open targets per kind, as Propose saw them.
	targets map[string][]grants.Target
}

// propose compares what the source needs with its decided grants (granted and refused) and the
// granted multicast groups of the other sources (section 8.4). A group decided on any interface
// counts as decided: the interface is the administrator's choice at the grant.
func (s *Service) propose(ctx context.Context, cat *catalog, d draftNeeds, rows []grantRow, sourceID int64, lookup grants.Lookup, iface string) proposalOf {
	home := s.homePrefixes()
	need := s.needed(ctx, cat, d, sourceID, lookup, home, iface)
	var own, others []grants.Target
	for _, g := range rows {
		switch {
		case g.row.SourceID == sourceID:
			own = append(own, g.target)
		case g.row.State == model.LiveGrantGranted && g.target.Kind == model.LiveGrantMulticast:
			others = append(others, onDefault(g.target, iface))
		}
	}
	for i, t := range need {
		if t.Kind != model.LiveGrantMulticast {
			continue
		}
		for _, d := range own {
			if d.Kind == t.Kind && d.Scheme == t.Scheme && d.IP == t.IP && d.Port == t.Port && d.SourceIP == t.SourceIP {
				need[i].Interface = d.Interface
				break
			}
		}
	}
	p := grants.Propose(sourceID, need, own, others)
	out := proposalOf{open: p.Open, adopt: p.Adopt, targets: map[string][]grants.Target{}}
	decided := map[string]bool{}
	for _, t := range own {
		decided[targetKey(t)] = true
	}
	foreign := map[string]bool{}
	for _, t := range p.Adopt {
		foreign[targetKey(t)] = true
	}
	for _, t := range need {
		k := t
		k.Channels = 0
		if !decided[targetKey(k)] && !decided[targetKey(k.Folder())] && !foreign[targetKey(k)] {
			out.targets[t.Kind] = append(out.targets[t.Kind], k)
		}
	}
	return out
}

// sourceIDs returns the sources of the catalog in id order.
func (c *catalog) sourceIDs() []int64 {
	ids := make([]int64, 0, len(c.sourceLogin))
	for id := range c.sourceLogin {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// ListGrants answers listLiveGrants: the open proposal of every source per kind, and every decided
// grant. A proposal also names what a draft will need once it is saved (concept 34, section 4.5), with
// Draft then; nothing of that can be decided, adopted or received before.
func (s *Service) ListGrants(ctx context.Context) (model.LiveGrantOverview, error) {
	return s.listGrants(ctx, true)
}

// openGrants counts the open proposals that can be decided now.
func (s *Service) openGrants(ctx context.Context) (int, error) {
	ov, err := s.listGrants(ctx, false)
	return len(ov.Proposals), err
}

func (s *Service) listGrants(ctx context.Context, withDrafts bool) (model.LiveGrantOverview, error) {
	q := liveq.New(s.db.Read)
	rows, _, err := loadGrants(ctx, q)
	if err != nil {
		return model.LiveGrantOverview{}, err
	}
	drafts, err := s.loadDrafts(ctx, q, withDrafts)
	if err != nil {
		return model.LiveGrantOverview{}, err
	}
	cat := s.cat.Load()
	lookup := lookupMemo(s.lookup)
	iface := s.defaultInterface(ctx)
	out := model.LiveGrantOverview{Proposals: []model.LiveGrantProposal{}, Grants: make([]model.LiveGrant, 0, len(rows))}
	for _, id := range cat.sourceIDs() {
		p := s.propose(ctx, cat, drafts, rows, id, lookup, iface)
		if drafts.show && (drafts.sources[id] || len(drafts.addresses[id]) > 0) {
			now := s.propose(ctx, cat, drafts.saved(), rows, id, lookup, iface)
			for i, o := range p.open {
				p.open[i].Draft = len(p.targets[o.Kind]) > len(now.targets[o.Kind])
			}
		}
		out.Proposals = append(out.Proposals, p.open...)
	}
	for _, g := range rows {
		r := g.row
		out.Grants = append(out.Grants, model.LiveGrant{ID: r.ID, SourceID: r.SourceID, Kind: r.Kind, State: r.State,
			Target: g.target.IP.String(), Port: int(r.Port), Scheme: r.Scheme, Path: r.Path, SourceAddress: r.SourceIp,
			Interface: r.Interface, DecidedBy: r.DecidedBy.String, DecidedAt: time.UnixMilli(r.DecidedAt)})
	}
	return out, nil
}

// Decisions of decideLiveGrants.
const (
	decisionGrant  = "grant"
	decisionRefuse = "refuse"
)

// DecideGrants answers decideLiveGrants: the open proposal of the kind is granted or refused, each
// target with the administrator and the time (K31-S-08). Exactly the targets of the proposal are
// stored; a name was resolved when the proposal was made, and the addresses shown are granted.
// A multicast grant takes the named interface, which the companion must allow. What only a draft needs
// is not decided: without anything else it is no_proposal until saveLiveLists.
func (s *Service) DecideGrants(ctx context.Context, session model.Session, sourceID int64, d model.LiveGrantDecision) error {
	var verr *model.ValidationError
	if d.Kind != model.LiveGrantMulticast && d.Kind != model.LiveGrantLocal {
		verr = verr.Add("kind", "invalid_value")
	}
	if d.Decision != decisionGrant && d.Decision != decisionRefuse {
		verr = verr.Add("decision", "invalid_value")
	}
	if verr != nil {
		return verr
	}
	q := liveq.New(s.db.Read)
	drafts, err := s.loadDrafts(ctx, q, false)
	if err != nil {
		return err
	}
	cat := s.cat.Load()
	if _, ok := cat.sourceLogin[sourceID]; !ok {
		return model.ErrNotFound
	}
	rows, _, err := loadGrants(ctx, q)
	if err != nil {
		return err
	}
	iface := s.defaultInterface(ctx)
	p := s.propose(ctx, cat, drafts, rows, sourceID, lookupMemo(s.lookup), iface)
	targets := p.targets[d.Kind]
	if len(targets) == 0 {
		return (&model.ValidationError{}).Add("kind", "no_proposal")
	}
	if d.Kind == model.LiveGrantMulticast && d.Interface != "" {
		if !s.companionAllows(ctx, d.Interface) {
			return (&model.ValidationError{}).Add("interface", "unknown_interface")
		}
		iface = d.Interface
	}
	state := model.LiveGrantGranted
	if d.Decision == decisionRefuse {
		state = model.LiveGrantRefused
	}
	home := s.homePrefixes()
	now := s.now().UnixMilli()
	err = s.tx(ctx, func(q *liveq.Queries) error {
		for _, t := range targets {
			if d.Kind == model.LiveGrantMulticast {
				t.Interface = iface
			}
			// The path shown is the path granted: one ending in "/" is the folder, which a playlist without
			// an .m3u8 address needs for its segments.
			t = t.Folder()
			if state == model.LiveGrantGranted && grants.Check(t, s.own, home...) != nil {
				continue // never grantable: the form refuses it (K31-S-08)
			}
			if err := q.UpsertLiveGrant(ctx, upsertOf(sourceID, t, state, sql.NullInt64{Int64: session.Account.ID, Valid: session.Account.ID > 0}, now)); err != nil {
				return fmt.Errorf("store grant: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.log.InfoContext(ctx, "live grant decided", "account_id", session.Account.ID, "source_id", sourceID, "kind", d.Kind,
		"decision", d.Decision, "targets", len(targets))
	if err := s.reload(ctx); err != nil {
		return err
	}
	if d.Kind == model.LiveGrantMulticast && state == model.LiveGrantGranted {
		s.checkMulticast(sourceID)
	}
	return nil
}

// upsertOf returns the row of a decided target.
func upsertOf(sourceID int64, t grants.Target, state string, account sql.NullInt64, now int64) liveq.UpsertLiveGrantParams {
	src := ""
	if t.SourceIP.IsValid() {
		src = t.SourceIP.String()
	}
	return liveq.UpsertLiveGrantParams{SourceID: sourceID, Kind: t.Kind, State: state, Ip: t.IP.String(), Port: int64(t.Port),
		Scheme: t.Scheme, Path: t.Path, Exact: boolInt(t.Exact), SourceIp: src, Interface: t.Interface, AccountID: account, Now: now}
}

// companionAllows reports whether the companion allows the interface.
func (s *Service) companionAllows(ctx context.Context, name string) bool {
	if s.o.companion == nil {
		return false
	}
	ifaces, err := s.o.companion.Interfaces(ctx)
	return err == nil && slices.ContainsFunc(ifaces, func(i companion.Interface) bool { return i.Name == name })
}

// RevokeGrant answers revokeLiveGrant: the grant is deleted, the receptions that need it end and
// the idle connections of the source are closed (the reload renews its receivers, K31-S-12); a
// refused target is proposed again.
func (s *Service) RevokeGrant(ctx context.Context, grantID int64) error {
	if grantID < 1 {
		return model.ErrNotFound
	}
	sourceID, err := liveq.New(s.db.Write).DeleteLiveGrant(ctx, grantID)
	if errors.Is(err, sql.ErrNoRows) {
		return model.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("live: revoke grant: %w", err)
	}
	s.log.Info("live grant revoked", "grant_id", grantID, "source_id", sourceID)
	return s.reload(ctx)
}

// reloadAdopting reloads the catalog after a source changed and lets the source take over the
// multicast groups another source has granted on the same interface, a grant without an interface
// being one on the default interface (section 8.4: receiving a group acts on no device of the home
// network). The adopted grant names the administrator of the
// original one. A source with a draft adopts nothing for its channel before it is saved.
func (s *Service) reloadAdopting(ctx context.Context, sourceID int64) error {
	if err := s.reload(ctx); err != nil {
		return err
	}
	read := liveq.New(s.db.Read)
	rows, _, err := loadGrants(ctx, read)
	if err != nil {
		return err
	}
	drafts, err := s.loadDrafts(ctx, read, false)
	if err != nil {
		return err
	}
	iface := s.defaultInterface(ctx)
	p := s.propose(ctx, s.cat.Load(), drafts, rows, sourceID, lookupMemo(s.lookup), iface)
	if len(p.adopt) == 0 {
		return nil
	}
	now := s.now().UnixMilli()
	err = s.tx(ctx, func(q *liveq.Queries) error {
		for _, t := range p.adopt {
			account := sql.NullInt64{}
			for _, g := range rows {
				if g.row.State == model.LiveGrantGranted && targetKey(onDefault(g.target, iface)) == targetKey(t) {
					account, t.Interface = g.row.AccountID, g.row.Interface
					break
				}
			}
			if err := q.UpsertLiveGrant(ctx, upsertOf(sourceID, t, model.LiveGrantGranted, account, now)); err != nil {
				return fmt.Errorf("adopt grant: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.reload(ctx)
}

// localState tells what a stream or list address needs before it is fetched: refused when its host
// is or resolves to an address that can never be granted (loopback, link-local, unspecified, a
// network of the server's own interfaces; K31-S-08), needsGrant when it is local otherwise (the
// probe and the creation then fetch nothing: the target needs a grant first, K31-S-02).
func (s *Service) localState(ctx context.Context, address string) (needsGrant, refused bool) {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" {
		return false, false
	}
	var addrs []netip.Addr
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil {
		addrs = []netip.Addr{ip.Unmap()}
	} else if addrs, err = s.lookup(ctx, u.Hostname()); err != nil {
		return false, false // the fetch fails on its own
	}
	home := s.homePrefixes()
	for _, ip := range addrs {
		ip = ip.Unmap()
		switch {
		case netguard.NeverGrantable(ip) || slices.ContainsFunc(s.own, func(p netip.Prefix) bool { return p.Contains(ip) }):
			return false, true
		case netguard.Local(ip) || slices.ContainsFunc(home, func(p netip.Prefix) bool { return p.Contains(ip) }):
			needsGrant = true
		}
	}
	return needsGrant, false
}

// grantCounts counts the targets of entries that need a grant, by kind (LiveProbe.grantsNeeded).
func (s *Service) grantCounts(ctx context.Context, entries []grants.Entry) *model.LiveProbeGrants {
	home := s.homePrefixes()
	var n model.LiveProbeGrants
	for _, t := range grants.Collect(ctx, lookupMemo(s.lookup), entries, home...) {
		if grants.Check(t, s.own, home...) != nil {
			continue
		}
		if t.Kind == model.LiveGrantMulticast {
			n.Multicast++
		} else {
			n.Local++
		}
	}
	return &n
}

// testDial returns the test seams of the HTTP receivers: the dial guard of WithDialControl and the
// route of testRoute. Production sets neither.
func (s *Service) testDial() []source.Option {
	var opts []source.Option
	if s.o.dialControl != nil {
		opts = append(opts, source.WithDialControl(s.o.dialControl))
	}
	if s.testRoute != nil {
		opts = append(opts, source.WithTestDialer(s.testRoute))
	}
	return opts
}
