package api

import (
	"context"
	"net/http"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Fixed targets in the home network (concept 28 stage H, contract 1.47.0, x-visibility admin):
// resolveLiveNetTarget through Options.LiveNetTargets (nil answers 501), and the mapping of the
// targets, the summary rows, the test hint and the network mode used by the source and overview
// handlers in live_admin_handlers.go.

// adminAccountID returns the account of the calling administrator; a confirmToken is bound to it.
func adminAccountID(ctx context.Context) int64 {
	session, _ := sessionFrom(ctx)
	return session.Account.ID
}

func (s *server) ResolveLiveNetTarget(ctx context.Context, req gen.ResolveLiveNetTargetRequestObject) (gen.ResolveLiveNetTargetResponseObject, error) {
	if s.opts.LiveNetTargets == nil {
		return s.liveProblem(ctx, model.ErrNotImplemented), nil
	}
	b := deref(req.Body)
	owner := model.LiveNetOwnerSource
	if b.Owner != nil {
		owner = string(*b.Owner)
	}
	res, err := s.opts.LiveNetTargets.Resolve(ctx, adminAccountID(ctx), model.LiveNetTargetResolve{SourceID: deref(b.SourceId),
		Owner: owner, EPGSourceID: deref(b.EpgSourceId), Protocol: string(b.Protocol), Host: b.Host, PrefixLength: b.PrefixLength,
		PortFrom: b.PortFrom, PortTo: b.PortTo})
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.ResolveLiveNetTarget200JSONResponse(toLiveNetTargetResolution(res)), nil
}

func toLiveNetTargetResolution(r model.LiveNetTargetResolution) gen.LiveNetTargetResolution {
	out := gen.LiveNetTargetResolution{Protocol: gen.LiveNetProtocol(r.Protocol), Host: r.Host, Hostname: optTrue(r.Hostname), ConfirmToken: optString(r.ConfirmToken),
		ExpiresAt: optMs(r.ExpiresAt), Addresses: make([]gen.LiveNetTargetCandidate, 0, len(r.Addresses)),
		Refused: make([]gen.LiveNetTargetRefused, 0, len(r.Refused))}
	for _, c := range r.Addresses {
		out.Addresses = append(out.Addresses, gen.LiveNetTargetCandidate{Address: c.Address, PrefixLength: c.PrefixLength,
			PortFrom: c.PortFrom, PortTo: c.PortTo, Wide: c.Wide, AddressCount: c.AddressCount, PortCount: c.PortCount})
	}
	for _, f := range r.Refused {
		out.Refused = append(out.Refused, gen.LiveNetTargetRefused{Address: f.Address, Reason: f.Reason})
	}
	return out
}

// toLiveNetTargets maps the fixed targets of a source; nil when it has none.
func toLiveNetTargets(list []model.LiveNetTarget) *[]gen.LiveNetTarget {
	if len(list) == 0 {
		return nil
	}
	out := make([]gen.LiveNetTarget, 0, len(list))
	for _, t := range list {
		out = append(out, gen.LiveNetTarget{Id: t.ID, Protocol: gen.LiveNetProtocol(t.Protocol), Address: t.Address, PrefixLength: t.PrefixLength, PortFrom: t.PortFrom,
			PortTo: t.PortTo, Wide: t.Wide, Hostname: optString(t.Hostname), ConfirmedAt: t.ConfirmedAt.UnixMilli()})
	}
	return &out
}

// toLiveLocalNotAllowed maps the summary rows of the entries outside the targets; nil when none.
func toLiveLocalNotAllowed(list []model.LiveLocalNotAllowed) *[]gen.LiveLocalNotAllowed {
	if len(list) == 0 {
		return nil
	}
	out := make([]gen.LiveLocalNotAllowed, 0, len(list))
	for _, r := range list {
		row := gen.LiveLocalNotAllowed{Network: r.Network, Port: r.Port, Entries: r.Entries}
		if r.Scheme != "" {
			scheme := gen.LiveLocalNotAllowedScheme(r.Scheme)
			row.Scheme = &scheme
		}
		out = append(out, row)
	}
	return &out
}

// fromLiveNetTargetWrites maps LiveSourceWrite.localTargets; nil (absent) keeps the stored list.
func fromLiveNetTargetWrites(list *[]gen.LiveNetTargetWrite) *[]model.LiveNetTargetWrite {
	if list == nil {
		return nil
	}
	out := make([]model.LiveNetTargetWrite, 0, len(*list))
	for _, t := range *list {
		var proto *string
		if t.Protocol != nil {
			p := string(*t.Protocol)
			proto = &p
		}
		out = append(out, model.LiveNetTargetWrite{ID: t.Id, Protocol: proto, Address: t.Address, PrefixLength: t.PrefixLength, PortFrom: t.PortFrom,
			PortTo: t.PortTo, ConfirmToken: t.ConfirmToken, WideConfirm: t.WideConfirm})
	}
	return &out
}

func toLiveLocalHint(h *model.LiveLocalHint) *gen.LiveLocalHint {
	if h == nil {
		return nil
	}
	out := &gen.LiveLocalHint{Address: h.Address, Port: optPositive(h.Port), Hostname: optString(h.Hostname)}
	if h.Scheme != "" {
		scheme := gen.LiveLocalHintScheme(h.Scheme)
		out.Scheme = &scheme
	}
	return out
}

func toLiveNetwork(n *model.LiveNetwork) *gen.LiveNetwork {
	if n == nil {
		return nil
	}
	out := &gen.LiveNetwork{Mode: gen.LiveNetworkMode(n.Mode), MulticastSuspectMissing: n.MulticastSuspectMissing,
		Interfaces: make([]gen.LiveNetInterface, 0, len(n.Interfaces))}
	for _, i := range n.Interfaces {
		out.Interfaces = append(out.Interfaces, gen.LiveNetInterface{Name: i.Name, Addresses: strings0(i.Addresses), Multicast: i.Multicast})
	}
	return out
}

func (e liveProblem) VisitResolveLiveNetTargetResponse(w http.ResponseWriter) error {
	return e.visit(w)
}

// toLiveUDPCounters maps the counters of a UDP or RTP receive (contract 1.47.0); nil without UDP.
func toLiveUDPCounters(u *model.LiveUDPCounters) *gen.LiveUdpCounters {
	if u == nil {
		return nil
	}
	return &gen.LiveUdpCounters{Datagrams: u.Datagrams, Lost: u.Lost, Late: u.Late, FloodDropped: u.Flood,
		ForeignDropped: u.Foreign, InvalidDropped: u.Invalid, ReceiveBuffer: u.ReceiveBuffer}
}
