package catalog

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Fixed targets in the home network (concept 28 stage H; 04 10.9, 12 4.5 and 4.10, 08 3.7, T-5,
// RT-05, SM-01, SM-06, SM-41): a source reaches a device in the home network only at an address
// (or a network of at most 16 addresses) with a port (or a range of at most 16 ports) the
// administrator confirmed for exactly this source, over the protocol of the target (S4 of the
// security review of stage H): a tcp target allows the HTTP and HTTPS connections, a udp target
// the reception of UDP and RTP, never the other. resolveLiveNetTarget resolves an address or a
// hostname once and binds the shown addresses with their ports and the protocol to the
// administrator and the source for 10 minutes (confirmToken); LiveSourceWrite.localTargets stores them only with that token, a network
// or a range only with the second confirmation wideConfirm, never with a gateway in it and never
// what netguard.Confirmable refuses. Every change raises the rule revision of the source in the
// same transaction, so its receivers end and connect again with the new rules (T-29), and writes
// the log of the administration: a warning line and an event net_target_confirmed or
// net_target_revoked with administrator, address and port. Nothing here connects to a target:
// the resolution is a DNS lookup, the import only compares addresses (no oracle, 12 4.5).

const (
	netTargetKeyLabel = "live-net-target"
	confirmTTL        = 10 * time.Minute
	resolvePerMinute  = 10
	maxNetTargets     = 16 // per source
	maxResolved       = 16 // addresses of one resolution
	lookupTimeout     = 5 * time.Second
	maxHostLen        = 253
	maxListenLen      = 64
	// maxLocalRows: at most 100 summary rows of LiveSource.localNotAllowed.
	maxLocalRows = 100

	tokenVersion = 1
	// tokenTagLen is the length of the tag of each address in a confirmToken. The token only
	// binds the shown resolution to the administrator, who may resolve any address himself; every
	// rule is checked again when the target is saved.
	tokenTagLen = 6
	// tokenNonceLen is the length of the random nonce of a confirmToken (base32 letters).
	tokenNonceLen = 12

	eventNetConfirmed = "net_target_confirmed"
	eventNetRevoked   = "net_target_revoked"
)

var (
	hostnameRe = regexp.MustCompile(`^(?i)[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*\.?$`)
	listenRe   = regexp.MustCompile(`^[A-Za-z0-9_.:@-]{1,64}$`)
)

// lookupHost is the default of Options.LookupHost.
func lookupHost(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// netTarget is a fixed target of a source as stored or about to be stored.
type netTarget struct {
	id       int64 // 0: new
	proto    netguard.Proto
	prefix   netip.Prefix
	ports    netguard.Ports
	hostname string
	wide     bool
}

func (t netTarget) guard() netguard.Target {
	return netguard.Target{Proto: t.proto, Prefix: t.prefix, Ports: t.ports}
}

// parseProto reads the protocol of a target (LiveNetProtocol); ok false for any other value.
func parseProto(raw string) (netguard.Proto, bool) {
	switch p := netguard.Proto(raw); p {
	case netguard.ProtoTCP, netguard.ProtoUDP:
		return p, true
	}
	return "", false
}

// schemeProto is the protocol a target needs for an entry of the scheme: udp for udp and rtp,
// tcp for http and https.
func schemeProto(scheme string) netguard.Proto {
	if udpScheme(scheme) {
		return netguard.ProtoUDP
	}
	return netguard.ProtoTCP
}

// display is the address of a log line and an event: the address, or the network with its
// length.
func (t netTarget) display() string {
	if t.prefix.IsSingleIP() {
		return t.prefix.Addr().String()
	}
	return t.prefix.String()
}

func storedTarget(r liveq.LiveNetTarget) (netTarget, bool) {
	a, err := netip.ParseAddr(r.Address)
	first, last := r.PortFrom, r.PortTo
	proto, ok := parseProto(r.Proto)
	if err != nil || !ok || first < 1 || first > 65535 || last < 1 || last > 65535 || last < first { // the CHECKs of the table
		return netTarget{}, false
	}
	return netTarget{id: r.ID, proto: proto, prefix: netip.PrefixFrom(a, int(r.PrefixLen)), ports: netguard.Ports{First: uint16(first),
		Last: uint16(last)}, hostname: r.Hostname.String, wide: r.WideConfirmedAt.Valid}, true
}

func storedTargets(rows []liveq.LiveNetTarget) []netTarget {
	out := make([]netTarget, 0, len(rows))
	for _, r := range rows {
		if t, ok := storedTarget(r); ok {
			out = append(out, t)
		}
	}
	return out
}

func targetModels(rows []liveq.LiveNetTarget) []model.LiveNetTarget {
	out := make([]model.LiveNetTarget, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.LiveNetTarget{ID: r.ID, Protocol: r.Proto, Address: r.Address, PrefixLength: int(r.PrefixLen),
			PortFrom: int(r.PortFrom), PortTo: int(r.PortTo), Wide: r.WideConfirmedAt.Valid, Hostname: r.Hostname.String,
			ConfirmedAt: time.UnixMilli(r.ConfirmedAt)})
	}
	return out
}

func guardTargets(list []netTarget) []netguard.Target {
	out := make([]netguard.Target, len(list))
	for i, t := range list {
		out[i] = t.guard()
	}
	return out
}

// rules are the rules of a source with these targets for its guards (netguard.NewGuard).
func (s *Service) rules(list []netTarget) netguard.Rules {
	return netguard.Rules{Targets: guardTargets(list), HostNetwork: s.hostNet}
}

// sourceTargets reads the stored targets of a source.
func (s *Service) sourceTargets(ctx context.Context, q *liveq.Queries, sourceID int64) ([]liveq.LiveNetTarget, error) {
	return s.ownerTargets(ctx, q, Owner{ID: sourceID})
}

// ownerTargets reads the stored targets of a live source or an EPG source (none for a new one).
func (s *Service) ownerTargets(ctx context.Context, q *liveq.Queries, o Owner) ([]liveq.LiveNetTarget, error) {
	if o.ID == 0 {
		return nil, nil
	}
	var rows []liveq.LiveNetTarget
	var err error
	if o.EPG {
		rows, err = q.ListLiveEPGNetTargets(ctx, nullInt(o.ID))
	} else {
		rows, err = q.ListLiveNetTargets(ctx, nullInt(o.ID))
	}
	if err != nil {
		return nil, fmt.Errorf("list live net targets: %w", err)
	}
	return rows, nil
}

// tag is the owner in a tag of a confirmToken: the id of a live source as before stage 2, e and
// the id for an EPG source, so a token of the one never confirms a target of the other.
func (o Owner) tag() string {
	if o.EPG {
		return "e" + strconv.FormatInt(o.ID, 10)
	}
	return strconv.FormatInt(o.ID, 10)
}

// logKey is the key of the owner in a log line.
func (o Owner) logKey() string {
	if o.EPG {
		return "epg_source_id"
	}
	return "source_id"
}

// SourceRules returns the rules of a source and their revision (the guard of its receivers,
// SM-01, SM-02).
func (s *Service) SourceRules(ctx context.Context, sourceID int64) (netguard.Rules, int64, error) {
	src, err := s.read.GetLiveSource(ctx, sourceID)
	if err != nil {
		return netguard.Rules{}, 0, notFound(err)
	}
	rows, err := s.sourceTargets(ctx, s.read, sourceID)
	if err != nil {
		return netguard.Rules{}, 0, err
	}
	return s.rules(storedTargets(rows)), src.RulesRev, nil
}

func inTargets(tg []netguard.Target, p netguard.Proto, ap netip.AddrPort) bool {
	return slices.ContainsFunc(tg, func(t netguard.Target) bool { return t.Contains(p, ap) })
}

// blockedAt reports an entry that is never connected («Ziel im Heimnetz nicht freigegeben»,
// 12 4.5): an http or https host in the home network (Options.LocalTarget) whose address and port
// no tcp target of the source holds, and every udp or rtp entry outside the udp targets, which
// are always local (04 10.9). A hostname is never inside a target: the guard decides on the
// address it resolves to when it connects.
func (s *Service) blockedAt(tg []netguard.Target, scheme, host string, port uint16) bool {
	a, err := netip.ParseAddr(strings.Trim(host, "[]"))
	in := err == nil && a.Zone() == "" && inTargets(tg, schemeProto(scheme), netip.AddrPortFrom(a.Unmap(), port))
	if udpScheme(scheme) {
		return !in
	}
	return s.local(host) && !in
}

// blockedURL is blockedAt for an address.
func (s *Service) blockedURL(tg []netguard.Target, u *url.URL) bool {
	if udpScheme(u.Scheme) {
		e, ok := parseUDP(u)
		return !ok || !e.addr().IsValid() || !inTargets(tg, netguard.ProtoUDP, netip.AddrPortFrom(e.addr(), e.port))
	}
	return s.blockedAt(tg, u.Scheme, u.Hostname(), urlPort(u))
}

// urlPort is the port of an http or https address, the default one when none is given.
func urlPort(u *url.URL) uint16 {
	p := u.Port()
	if p == "" {
		p = defaultPort(strings.ToLower(u.Scheme))
	}
	n, err := strconv.Atoi(p)
	if err != nil || n < 0 || n > 65535 {
		return 0
	}
	return uint16(n)
}

// siteTarget reads the address and port of a stored site (scheme://host[:port]).
func siteTarget(site string) (scheme, host string, port uint16, ok bool) {
	u, err := url.Parse(site)
	if err != nil || u.Scheme == "" {
		return "", "", 0, false
	}
	scheme = strings.ToLower(u.Scheme)
	if udpScheme(scheme) {
		n, err := strconv.Atoi(u.Port())
		if err != nil || n < 1 || n > 65535 {
			return "", "", 0, false
		}
		return scheme, u.Hostname(), uint16(n), true
	}
	return scheme, u.Hostname(), urlPort(u), true
}

// relocal sets local_not_allowed anew for every entry of a source after its targets changed, from
// the sites of the entries (no address is decrypted; an Xtream entry follows its panel, which the
// address check of the source covers).
func (s *Service) relocal(ctx context.Context, q *liveq.Queries, sourceID int64, tg []netguard.Target, now int64) error {
	rows, err := q.ListLiveSourceStreamSites(ctx, sourceID)
	if err != nil {
		return fmt.Errorf("list live stream sites: %w", err)
	}
	for _, r := range rows {
		if r.XtreamStreamID.Valid || !r.Site.Valid {
			continue
		}
		var blocked bool
		switch scheme, host, port, ok := siteTarget(r.Site.String); {
		case ok:
			blocked = s.blockedAt(tg, scheme, host, port)
		case udpScheme(r.Scheme):
			blocked = true
		default:
			continue
		}
		if blocked == (r.State == "local_not_allowed") {
			continue
		}
		if err := q.SetLiveChannelStreamLocal(ctx, liveq.SetLiveChannelStreamLocalParams{ID: r.ID,
			LocalNotAllowed: boolInt(blocked), Now: now}); err != nil {
			return fmt.Errorf("set live stream local: %w", err)
		}
	}
	return nil
}

// localNotAllowed counts the present entries of a source outside its targets per network (/28,
// /124 since contract 1.55.0, ninth addendum to question 37), port and scheme, the most entries first, at most 100 rows (LiveSource.localNotAllowed).
// An entry without an address in its site (a unicast udp entry without a sender) has no network
// and is not counted.
func (s *Service) localNotAllowed(ctx context.Context, sourceID int64) ([]model.LiveLocalNotAllowed, error) {
	rows, err := s.read.ListLiveSourceLocalSites(ctx, sourceID)
	if err != nil {
		return nil, fmt.Errorf("list live local sites: %w", err)
	}
	sites := make(map[string]int, len(rows))
	for _, r := range rows {
		sites[r.Site.String] += int(r.Entries)
	}
	return localRows(sites), nil
}

// localRows groups the blocked entries per site into the rows of localNotAllowed, for a source and
// for the preview of an import (LiveSourceTest): only networks of the size of the widest fixed target
// (/28, /124), never an address (12 4.5).
func localRows(sites map[string]int) []model.LiveLocalNotAllowed {
	type key struct {
		network netip.Prefix
		scheme  string
		port    int
	}
	sum := map[key]int{}
	for site, entries := range sites {
		scheme, host, port, ok := siteTarget(site)
		a, err := netip.ParseAddr(strings.Trim(host, "[]"))
		if !ok || err != nil {
			continue
		}
		sum[key{network: summaryNet(a), scheme: scheme, port: int(port)}] += entries
	}
	keys := make([]key, 0, len(sum))
	for k := range sum {
		keys = append(keys, k)
	}
	// The most entries first, then the networks in the order of their addresses.
	slices.SortFunc(keys, func(a, b key) int {
		if c := cmp.Compare(sum[b], sum[a]); c != 0 {
			return c
		}
		if c := a.network.Addr().Compare(b.network.Addr()); c != 0 {
			return c
		}
		if c := cmp.Compare(a.port, b.port); c != 0 {
			return c
		}
		return strings.Compare(a.scheme, b.scheme)
	})
	if len(keys) > maxLocalRows {
		keys = keys[:maxLocalRows]
	}
	out := make([]model.LiveLocalNotAllowed, 0, len(keys))
	for _, k := range keys {
		out = append(out, model.LiveLocalNotAllowed{Network: k.network.String(), Port: k.port, Scheme: k.scheme, Entries: sum[k]})
	}
	return out
}

// summaryNet is the network of a summary row and of a proposal: the widest network a fixed target
// may hold, /28 (IPv4) or /124 (IPv6).
func summaryNet(a netip.Addr) netip.Prefix {
	a = a.Unmap()
	bits := netguard.MinBits6
	if a.Is4() {
		bits = netguard.MinBits4
	}
	return netip.PrefixFrom(a, bits).Masked()
}

// targetPorts checks a port or a range of ports: "" or the code of the field.
func targetPorts(from int, to *int) (netguard.Ports, string) {
	last := from
	if to != nil {
		last = *to
	}
	switch {
	case from < 1 || from > 65535 || last < from || last > 65535:
		return netguard.Ports{}, "invalid"
	case last-from+1 > netguard.MaxPorts:
		return netguard.Ports{}, "too_wide"
	}
	return netguard.Ports{First: uint16(from), Last: uint16(last)}, ""
}

// targetPrefix is the network of a with the given length (nil: one address): "" or the code of
// the field.
func targetPrefix(a netip.Addr, bits *int) (netip.Prefix, string) {
	n := a.BitLen()
	if bits != nil {
		n = *bits
	}
	minBits := netguard.MinBits6
	if a.Is4() {
		minBits = netguard.MinBits4
	}
	switch {
	case n > a.BitLen() || n < 0:
		return netip.Prefix{}, "invalid"
	case n < minBits:
		return netip.Prefix{}, "too_wide"
	}
	return netip.PrefixFrom(a, n).Masked(), ""
}

// parseTargetAddr reads an address of a target (brackets allowed, no zone).
func parseTargetAddr(raw string) (netip.Addr, bool) {
	a, err := netip.ParseAddr(strings.Trim(strings.TrimSpace(raw), "[]"))
	if err != nil || a.Zone() != "" {
		return netip.Addr{}, false
	}
	return a.Unmap(), true
}

func countOf(t netTarget) (addresses, ports int) {
	return 1 << (t.prefix.Addr().BitLen() - t.prefix.Bits()), int(t.ports.Last) - int(t.ports.First) + 1
}

// wideConfirmation is the second confirmation of a network or range: «<addresses>,<ports>».
func wideConfirmation(t netTarget) string {
	a, p := countOf(t)
	return strconv.Itoa(a) + "," + strconv.Itoa(p)
}

// Resolve answers resolveLiveNetTarget (api.LiveNetTargetService): it looks the host up once
// (an address is taken as it is) and returns the addresses that may be confirmed with their ports
// and the refused ones with the reason of netguard.Confirmable (loopback, unspecified, reserved,
// link_local, multicast, public, too_wide, own_address, own_network, gateway, invalid). Nothing
// connects to a target. The token is bound to the protocol and to req.SourceID (0: a new source),
// with req.Owner epg_source to req.EPGSourceID instead (stage 2), for which only tcp holds (Z-5).
// A udp target listens on a port from 1024 (portFrom privileged_port); a multicast group over tcp
// is refused as multicast. 10 calls per minute per administrator.
func (s *Service) Resolve(ctx context.Context, adminID int64, req model.LiveNetTargetResolve) (model.LiveNetTargetResolution, error) {
	if err := s.resolveSlot(adminID); err != nil {
		return model.LiveNetTargetResolution{}, err
	}
	var verr *model.ValidationError
	proto, ok := parseProto(req.Protocol)
	switch {
	case req.Protocol == "":
		verr = verr.Add("protocol", "required")
	case !ok:
		verr = verr.Add("protocol", "invalid")
	}
	owner := Owner{ID: req.SourceID}
	switch req.Owner {
	case "", model.LiveNetOwnerSource:
		if req.SourceID < 0 {
			verr = verr.Add("sourceId", "invalid")
		}
	case model.LiveNetOwnerEPGSource:
		owner = Owner{EPG: true, ID: req.EPGSourceID}
		if req.EPGSourceID < 0 {
			verr = verr.Add("epgSourceId", "invalid")
		}
		if ok && proto != netguard.ProtoTCP {
			verr = verr.Add("protocol", "invalid") // an EPG file comes over HTTP (Z-5)
		}
	default:
		verr = verr.Add("owner", "invalid")
	}
	ports, code := targetPorts(req.PortFrom, req.PortTo)
	if code != "" {
		field := "portTo"
		if req.PortFrom < 1 || req.PortFrom > 65535 {
			field = "portFrom"
		}
		verr = verr.Add(field, code)
	} else if proto == netguard.ProtoUDP && ports.First < netguard.MinUDPPort {
		verr = verr.Add("portFrom", string(netguard.ReasonPrivileged))
	}
	host := strings.TrimSpace(req.Host)
	var prefixes []netip.Prefix
	hostname := ""
	if a, ok := parseTargetAddr(host); ok {
		p, code := targetPrefix(a, req.PrefixLength)
		if code != "" {
			verr = verr.Add("prefixLength", code)
		}
		host, prefixes = a.String(), []netip.Prefix{p}
	} else {
		switch {
		case len(host) > maxHostLen || !hostnameRe.MatchString(host) || numericHost(host):
			verr = verr.Add("host", "invalid")
		case req.PrefixLength != nil:
			verr = verr.Add("prefixLength", "invalid") // a network only with an address
		}
		if verr == nil {
			hostname = strings.ToLower(strings.TrimSuffix(host, "."))
			lctx, cancel := context.WithTimeout(ctx, lookupTimeout)
			addrs, err := s.lookup(lctx, hostname)
			cancel()
			for _, a := range addrs {
				if a = a.Unmap(); a.Zone() == "" && !slices.Contains(prefixes, netip.PrefixFrom(a, a.BitLen())) {
					prefixes = append(prefixes, netip.PrefixFrom(a, a.BitLen()))
				}
			}
			if err != nil || len(prefixes) == 0 {
				verr = verr.Add("host", "unresolvable")
			}
			host = hostname
		}
	}
	if verr != nil {
		return model.LiveNetTargetResolution{}, verr
	}
	slices.SortFunc(prefixes, func(a, b netip.Prefix) int { return a.Addr().Compare(b.Addr()) })
	if len(prefixes) > maxResolved {
		prefixes = prefixes[:maxResolved]
	}
	env := s.confirmEnv()
	res := model.LiveNetTargetResolution{Protocol: string(proto), Host: host, Hostname: hostname != "",
		Addresses: []model.LiveNetTargetCandidate{}, Refused: []model.LiveNetTargetRefused{}}
	var cands []netTarget
	for _, p := range prefixes {
		t := netTarget{proto: proto, prefix: p, ports: ports}
		if r := netguard.Confirmable(proto, p, ports, env); r != "" {
			res.Refused = append(res.Refused, model.LiveNetTargetRefused{Address: t.display(), Reason: string(r)})
			continue
		}
		a, n := countOf(t)
		res.Addresses = append(res.Addresses, model.LiveNetTargetCandidate{Address: p.Addr().String(), PrefixLength: p.Bits(),
			PortFrom: int(ports.First), PortTo: int(ports.Last), Wide: a > 1 || n > 1, AddressCount: a, PortCount: n})
		cands = append(cands, t)
	}
	if len(cands) > 0 {
		exp := s.now().Add(confirmTTL).Truncate(time.Second)
		res.ConfirmToken, res.ExpiresAt = s.confirmToken(adminID, owner, exp, hostname, cands), exp
	}
	return res, nil
}

// confirmEnv is what netguard.Confirmable decides on: the gateways (unreadable tables: the rule
// of .1 and .254 still holds, A-6), the interfaces of the server (Options.Interfaces, the same
// list the listening interface is chosen from) and the network mode.
func (s *Service) confirmEnv() netguard.Env {
	gws, _ := s.gateways()
	ifs, _ := s.interfaces()
	return netguard.Env{Gateways: gws, Interfaces: ifs, HostNetwork: s.hostNet}
}

// resolveSlot allows 10 resolutions per minute per administrator (429 live_too_fast).
func (s *Service) resolveSlot(adminID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	recent := s.resolves[adminID][:0]
	for _, at := range s.resolves[adminID] {
		if now.Sub(at) < time.Minute {
			recent = append(recent, at)
		}
	}
	if len(recent) >= resolvePerMinute {
		s.resolves[adminID] = recent
		return &model.LiveTooFastError{RetryAfter: max(time.Minute-now.Sub(recent[0]), time.Second)}
	}
	s.resolves[adminID] = append(recent, now)
	if len(s.resolves) > 256 { // forget administrators who stopped
		for id, at := range s.resolves {
			if len(at) == 0 || now.Sub(at[len(at)-1]) >= time.Minute {
				delete(s.resolves, id)
			}
		}
	}
	return nil
}

// confirmToken binds the candidates with their ports and protocol and the hostname to the
// administrator and the owner (ID 0: a new one; S6 of the security review of stage H) until exp:
// version, expiry (Unix seconds), a random nonce (each resolution its own token, so a save can
// spend it, spendTokens), the hostname and a tag per candidate, base64url. The source is in the
// tags only, so a save names it from its own path, never from the token.
func (s *Service) confirmToken(adminID int64, o Owner, exp time.Time, hostname string, cands []netTarget) string {
	b := []byte{tokenVersion}
	b = binary.BigEndian.AppendUint32(b, uint32(exp.Unix())) //nolint:gosec // G115: Unix seconds of now + 10 min fit until 2106
	b = append(b, rand.Text()[:tokenNonceLen]...)
	b = append(b, byte(len(hostname))) //nolint:gosec // G115: a hostname has at most 253 bytes (Resolve)
	b = append(b, hostname...)
	nonce := b[5 : 5+tokenNonceLen]
	for _, c := range cands {
		b = append(b, s.tokenTag(adminID, o, exp, nonce, hostname, c)...)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Service) tokenTag(adminID int64, o Owner, exp time.Time, nonce []byte, hostname string, t netTarget) []byte {
	m := hmac.New(sha256.New, s.netKey)
	var n [8]byte
	binary.BigEndian.PutUint64(n[:], uint64(adminID)) //nolint:gosec // G115: the bits of the id, its sign does not matter
	m.Write(n[:])
	fmt.Fprintf(m, "|%s|%d|%s|%s|%s|%s|%d|%d", o.tag(), exp.Unix(), nonce, hostname, t.proto, t.prefix.String(), t.ports.First, t.ports.Last)
	return m.Sum(nil)[:tokenTagLen]
}

// errToken: a confirmToken that is malformed, expired, of another administrator or owner or for
// another address, port or protocol.
var errToken = errors.New("live catalog: confirm token does not hold the target")

// checkToken verifies that token binds t to the administrator and the owner (ID 0: a new one)
// and returns its hostname and the key under which a save spends it (spendTokens).
func (s *Service) checkToken(token string, adminID int64, o Owner, t netTarget) (string, tokenUse, error) {
	b, err := base64.RawURLEncoding.DecodeString(token)
	const head = 5 + tokenNonceLen + 1 // version, expiry, nonce, length of the hostname
	if err != nil || len(b) < head || b[0] != tokenVersion {
		return "", tokenUse{}, errToken
	}
	exp := time.Unix(int64(binary.BigEndian.Uint32(b[1:5])), 0)
	nonce := b[5 : 5+tokenNonceLen]
	hl := int(b[head-1])
	rest := b[head:]
	if len(rest) < hl || (len(rest)-hl)%tokenTagLen != 0 || len(rest) == hl || s.now().After(exp) {
		return "", tokenUse{}, errToken
	}
	hostname, tags := string(rest[:hl]), rest[hl:]
	want := s.tokenTag(adminID, o, exp, nonce, hostname, t)
	for i := 0; i < len(tags); i += tokenTagLen {
		if subtle.ConstantTimeCompare(tags[i:i+tokenTagLen], want) == 1 {
			key := sha256.Sum256(append(b[:head-1:head-1], want...)) // version, expiry, nonce, the target's tag
			return hostname, tokenUse{key: key, exp: exp}, nil
		}
	}
	return "", tokenUse{}, errToken
}

// tokenUse is one target of a confirmToken that a save spends: a token confirms each of its
// targets once (S6 of the review of stage H), so a token seen in a request or a log cannot
// confirm the same target again. It is bound to the source of resolveLiveNetTarget.sourceId as
// well (0: a new source), so it never confirms a target of another source.
type tokenUse struct {
	key   [sha256.Size]byte
	exp   time.Time
	field string // the field of the error, localTargets[i].confirmToken
}

// spendTokens marks the targets of the tokens of a save as spent until the tokens expire, or
// refuses the save with 422 when one was spent before. It runs in the save's transaction, after
// every other check: a write refused for another reason spends nothing; a commit that fails
// after it spends them (a new resolution gives new tokens). The set lives in memory: a restart
// forgets it, and a token expires after 10 minutes anyway.
func (s *Service) spendTokens(uses []tokenUse) error {
	if len(uses) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for k, exp := range s.spent {
		if now.After(exp) {
			delete(s.spent, k)
		}
	}
	var verr *model.ValidationError
	for _, u := range uses {
		if _, ok := s.spent[u.key]; ok {
			verr = verr.Add(u.field, "invalid")
		}
	}
	if verr != nil {
		return verr
	}
	for _, u := range uses {
		s.spent[u.key] = u.exp
	}
	return nil
}

// releaseTokens gives back the tokens spendTokens marked, for a save undone after its commit.
func (s *Service) releaseTokens(uses []tokenUse) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range uses {
		delete(s.spent, u.key)
	}
}

// resolveTargets checks LiveSourceWrite.localTargets against the stored targets cur: an entry with
// id alone keeps a stored one, a new one needs the confirmToken of resolveLiveNetTarget for its
// address and ports and, for a network or a range, wideConfirm with the counts; netguard.Confirmable
// is asked again (an interface or a gateway may have changed since the resolution). The result is
// the whole new list; changed reports a difference from cur; uses are the tokens to spend
// (spendTokens) when the list is stored. sourceID is the source saved (0: a new one); a token
// resolved for another source is confirmToken invalid. A new entry names its protocol.
func (s *Service) resolveTargets(list []model.LiveNetTargetWrite, adminID, sourceID int64, cur []netTarget, verr *model.ValidationError) ([]netTarget, bool, []tokenUse, *model.ValidationError) {
	return s.resolveOwnerTargets(list, adminID, Owner{ID: sourceID}, cur, verr)
}

// resolveOwnerTargets is resolveTargets for a live source or an EPG source: the same rules, and
// an EPG source holds tcp targets only (stage 2, Z-5); a token resolved for another owner, of
// either kind, is confirmToken invalid.
func (s *Service) resolveOwnerTargets(list []model.LiveNetTargetWrite, adminID int64, o Owner, cur []netTarget, verr *model.ValidationError) ([]netTarget, bool, []tokenUse, *model.ValidationError) {
	if len(list) > maxNetTargets {
		return nil, false, nil, verr.Add("localTargets", "too_many")
	}
	var uses []tokenUse
	env := s.confirmEnv()
	out := make([]netTarget, 0, len(list))
	added := false
	for i, w := range list {
		field := fmt.Sprintf("localTargets[%d]", i)
		if w.ID != nil {
			j := slices.IndexFunc(cur, func(t netTarget) bool { return t.id == *w.ID })
			switch {
			case w.Protocol != nil || w.Address != nil || w.PrefixLength != nil || w.PortFrom != nil || w.PortTo != nil || w.ConfirmToken != nil || w.WideConfirm != nil:
				verr = verr.Add(field+".id", "invalid")
			case j < 0:
				verr = verr.Add(field+".id", "not_found")
			case slices.ContainsFunc(out, func(t netTarget) bool { return t.id == *w.ID }):
				verr = verr.Add(field+".id", "duplicate")
			default:
				out = append(out, cur[j])
			}
			continue
		}
		if w.Protocol == nil || w.Address == nil || w.PortFrom == nil || w.ConfirmToken == nil {
			verr = verr.Add(field, "required")
			continue
		}
		proto, ok := parseProto(*w.Protocol)
		if !ok || (o.EPG && proto != netguard.ProtoTCP) {
			verr = verr.Add(field+".protocol", "invalid")
			continue
		}
		a, ok := parseTargetAddr(*w.Address)
		if !ok {
			verr = verr.Add(field+".address", "invalid")
			continue
		}
		p, code := targetPrefix(a, w.PrefixLength)
		if code != "" {
			verr = verr.Add(field+".prefixLength", code)
			continue
		}
		ports, code := targetPorts(*w.PortFrom, w.PortTo)
		if code != "" {
			verr = verr.Add(field+".portTo", code)
			continue
		}
		t := netTarget{proto: proto, prefix: p, ports: ports}
		a1, n1 := countOf(t)
		t.wide = a1 > 1 || n1 > 1
		hostname, use, err := s.checkToken(*w.ConfirmToken, adminID, o, t)
		if err != nil {
			verr = verr.Add(field+".confirmToken", "invalid")
			continue
		}
		t.hostname = hostname
		use.field = field + ".confirmToken"
		if r := netguard.Confirmable(proto, p, ports, env); r != "" {
			verr = verr.Add(field, string(r))
			continue
		}
		if t.wide && (w.WideConfirm == nil || *w.WideConfirm != wideConfirmation(t)) {
			verr = verr.Add(field+".wideConfirm", "required")
			continue
		}
		if slices.ContainsFunc(out, func(o netTarget) bool { return o.proto == t.proto && o.prefix == t.prefix && o.ports == t.ports }) {
			verr = verr.Add(field, "duplicate")
			continue
		}
		out = append(out, t)
		uses = append(uses, use)
		added = true
	}
	changed := added || len(out) != len(cur)
	return out, changed, uses, verr
}

// resolveListen checks LiveSourceWrite.listenInterface: "" for none, else an interface of the
// server that a source may listen on (not loopback in the release build, A-7).
func (s *Service) resolveListen(name string, verr *model.ValidationError) (string, *model.ValidationError) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", verr
	}
	if len(name) > maxListenLen || !listenRe.MatchString(name) {
		return "", verr.Add("listenInterface", "invalid")
	}
	ifs, err := s.interfaces()
	if err != nil || !slices.ContainsFunc(ifs, func(i netguard.Interface) bool { return i.Name == name && listenable(i) }) {
		return "", verr.Add("listenInterface", "not_found")
	}
	return name, verr
}

// ListenInterfaces returns the interfaces a source may listen on (LiveOverview.network, A-4).
func (s *Service) ListenInterfaces() ([]netguard.Interface, error) {
	ifs, err := s.interfaces()
	if err != nil {
		return nil, err
	}
	out := make([]netguard.Interface, 0, len(ifs))
	for _, i := range ifs {
		if listenable(i) {
			out = append(out, i)
		}
	}
	return out, nil
}

// listenable reports an interface a source may listen on: every one that is up and has
// addresses, but loopback, which only the test build offers (listenLoopback, A-7). An interface
// that is down is not offered: the receiver would refuse it (C12 of the review of stage H).
func listenable(i netguard.Interface) bool {
	return i.Up && len(i.Prefixes) > 0 && (!i.Loopback || listenLoopback)
}

// netTargetEvent is one entry of the log of the administration about a fixed target.
type netTargetEvent struct {
	kind string
	t    netTarget
}

// writeTargets stores the new list of a source in the caller's transaction (removed ones deleted,
// new ones inserted, kept ones untouched), writes an event per change and sets local_not_allowed
// of its entries anew. It returns the events for the warning lines after the commit.
func (s *Service) writeTargets(ctx context.Context, q *liveq.Queries, sourceID int64, in *sourceInput, now int64) ([]netTargetEvent, error) {
	events, err := s.writeOwnerTargets(ctx, q, Owner{ID: sourceID}, in.curTargets, in.targets, in.adminID, now)
	if err != nil || len(events) == 0 {
		return nil, err
	}
	return events, s.relocal(ctx, q, sourceID, guardTargets(in.targets), now)
}

// writeOwnerTargets stores the list targets of a live source or an EPG source in place of cur in
// the caller's transaction (removed ones deleted, new ones inserted and given their id, kept ones
// untouched) and writes an event per change.
func (s *Service) writeOwnerTargets(ctx context.Context, q *liveq.Queries, o Owner, cur, targets []netTarget, adminID, now int64) ([]netTargetEvent, error) {
	var events []netTargetEvent
	for _, c := range cur {
		if slices.ContainsFunc(targets, func(t netTarget) bool { return t.id == c.id }) {
			continue
		}
		var err error
		if o.EPG {
			_, err = q.DeleteLiveEPGNetTarget(ctx, liveq.DeleteLiveEPGNetTargetParams{ID: c.id, EpgSourceID: nullInt(o.ID)})
		} else {
			_, err = q.DeleteLiveNetTarget(ctx, liveq.DeleteLiveNetTargetParams{ID: c.id, SourceID: nullInt(o.ID)})
		}
		if err != nil {
			return nil, fmt.Errorf("delete live net target: %w", err)
		}
		events = append(events, netTargetEvent{kind: eventNetRevoked, t: c})
	}
	for i, t := range targets {
		if t.id != 0 {
			continue
		}
		family := int64(6)
		if t.prefix.Addr().Is4() {
			family = 4
		}
		p := liveq.InsertLiveNetTargetParams{Proto: string(t.proto), Family: family, Address: t.prefix.Addr().String(),
			PrefixLen: int64(t.prefix.Bits()), PortFrom: int64(t.ports.First), PortTo: int64(t.ports.Last),
			Hostname: nullString(t.hostname), ConfirmedBy: nullInt(adminID), ConfirmedAt: now}
		if o.EPG {
			p.EpgSourceID = nullInt(o.ID)
		} else {
			p.SourceID = nullInt(o.ID)
		}
		if t.wide {
			p.WideConfirmedAt = sql.NullInt64{Int64: now, Valid: true}
		}
		id, err := q.InsertLiveNetTarget(ctx, p)
		if err != nil {
			return nil, fmt.Errorf("insert live net target: %w", err)
		}
		targets[i].id = id
		events = append(events, netTargetEvent{kind: eventNetConfirmed, t: targets[i]})
	}
	if len(events) == 0 {
		return nil, nil
	}
	email := ""
	if adminID != 0 {
		email, _ = q.GetLiveAccountEmail(ctx, adminID) // an account deleted meanwhile: no email
	}
	for _, e := range events {
		if err := s.netOwnerEvent(ctx, q, o, e, adminID, email, now); err != nil {
			return nil, err
		}
	}
	return events, nil
}

// netEvent writes an event of the log of the administration (LA-12, SM-41, AK-L-270): host is the
// address or network, port the first port; administrator, no password, no address of a source.
func (s *Service) netEvent(ctx context.Context, q *liveq.Queries, sourceID int64, e netTargetEvent, adminID int64, email string, now int64) error {
	return s.netOwnerEvent(ctx, q, Owner{ID: sourceID}, e, adminID, email, now)
}

// netOwnerEvent is netEvent for a live source or an EPG source: the event of an EPG source has no
// source_id and names its owner in the detail (epg_source_id).
func (s *Service) netOwnerEvent(ctx context.Context, q *liveq.Queries, o Owner, e netTargetEvent, adminID int64, email string, now int64) error {
	detail := map[string]any{"host": e.t.display(), "port": int(e.t.ports.First), "protocol": string(e.t.proto)}
	sourceID := o.ID
	if o.EPG {
		detail["epg_source_id"], sourceID = o.ID, 0
	}
	if e.t.ports.Last != e.t.ports.First {
		detail["port_to"] = int(e.t.ports.Last)
	}
	if e.t.hostname != "" {
		detail["hostname"] = e.t.hostname
	}
	if adminID != 0 {
		detail["account_id"] = adminID
	}
	if email != "" {
		detail["account_email"] = email
	}
	b, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	if err := q.InsertLiveStreamEvent(ctx, liveq.InsertLiveStreamEventParams{At: now, Kind: e.kind,
		SourceID: nullInt(sourceID), Detail: nullString(string(b))}); err != nil {
		return fmt.Errorf("log live net target: %w", err)
	}
	return nil
}

// logTargets writes the warning lines of the changes (the trace of the administration, SM-41).
func (s *Service) logTargets(ctx context.Context, sourceID, adminID int64, events []netTargetEvent) {
	s.logOwnerTargets(ctx, Owner{ID: sourceID}, adminID, events)
}

func (s *Service) logOwnerTargets(ctx context.Context, o Owner, adminID int64, events []netTargetEvent) {
	for _, e := range events {
		msg := "live net target confirmed"
		if e.kind == eventNetRevoked {
			msg = "live net target revoked"
		}
		s.log.WarnContext(ctx, msg, o.logKey(), o.ID, "account_id", adminID, "protocol", string(e.t.proto),
			"address", e.t.display(), "port", int(e.t.ports.First), "port_last", int(e.t.ports.Last), "wide", e.t.wide)
	}
}

// localHint is the hint of a test for an address in the home network the administrator entered
// himself outside the targets (12 O-10); nil for a hostname and for loopback, unspecified and
// link-local addresses, which are no device in the home network. Nothing connects to it. The
// caller asks only for an address blockedURL refused, which checks the protocol of the scheme: a
// udp or rtp address outside the udp targets, an http or https address outside the tcp ones.
func localHint(u *url.URL) *model.LiveLocalHint {
	var a netip.Addr
	var port uint16
	if udpScheme(u.Scheme) {
		e, ok := parseUDP(u)
		if !ok || !e.addr().IsValid() {
			return nil
		}
		a, port = e.addr(), e.port
	} else {
		var ok bool
		if a, ok = parseTargetAddr(u.Hostname()); !ok {
			return nil
		}
		port = urlPort(u)
	}
	if a.IsLoopback() || a.IsUnspecified() || a.IsLinkLocalUnicast() {
		return nil
	}
	return &model.LiveLocalHint{Address: a.String(), Port: int(port), Scheme: u.Scheme}
}
