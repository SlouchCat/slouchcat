package live

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/companion"
	"github.com/slouchcat/slouchcat/server/internal/live/grants"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Companion is what the service needs of the multicast companion (*companion.Client satisfies it,
// concept 31 section 8.2): it joins a group and hands over the joined UDP socket, and it names the
// interfaces it allows.
type Companion interface {
	Join(ctx context.Context, j companion.Join) (*os.File, error)
	Interfaces(ctx context.Context) ([]companion.Interface, error)
}

// WithMulticast sets the client of the multicast companion; without it every multicast reception
// ends with «Begleiter fehlt» (companion_missing).
func WithMulticast(c Companion) Option { return func(o *options) { o.companion = c } }

// errMulticastAddress: a udp:// or rtp:// address that names no group with a port the companion
// would join (section 8.2).
var errMulticastAddress = errors.New("live: not a multicast group address")

// multicastTarget returns the group an address udp://[source@]group:port or rtp://… names, checked
// by the rules the companion applies as well: a multicast group outside the control ranges of the
// home network, a port from 1024, a unicast source (section 8.2).
func multicastTarget(address string) (grants.Target, error) {
	ts, err := grants.Parse(context.Background(), nil, grants.Entry{Address: address})
	if err != nil || len(ts) != 1 {
		return grants.Target{}, errMulticastAddress
	}
	t := ts[0]
	if grants.Check(t, nil) != nil {
		return grants.Target{}, errMulticastAddress
	}
	return t, nil
}

// join asks the companion to join j; without a companion it is companion.ErrMissing.
func (s *Service) join(ctx context.Context, j companion.Join) (*os.File, error) {
	if s.o.companion == nil {
		return nil, companion.ErrMissing
	}
	return s.o.companion.Join(ctx, j)
}

// checkHold is how long the check after a multicast grant holds its reception (8.5): two periods
// of the 5 s silence of source.Multicast, so a group that delivers and stops is told apart from
// one that never delivers.
const checkHold = 10 * time.Second

// checkMulticast receives the first watchable channel of a multicast source after its grant, over a
// reception slot taken like a probe, without a viewer (8.5, 5.6), so the administration names a fault of 8.5 without
// anyone watching. The reception is held for checkHold, then it lingers and ends like a neighbour.
// SlouchCat changes nothing at the router, firewall or host (K31-F-33).
func (s *Service) checkMulticast(sourceID int64) {
	cat := s.cat.Load()
	var ch *channel
	for _, c := range cat.order {
		if c.sourceID == sourceID && c.enabled && c.unplayable == "" && isMulticastAddress(c.address) {
			ch = c
			break
		}
	}
	if ch == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || s.recs[ch.id] != nil {
		return
	}
	rt := s.receiverLocked(ch)
	rc, err := s.startLocked(ch, rt, forProbe) // a check like a probe: no restart hold of warm channels
	if err != nil {
		s.log.Debug("live multicast check not started", "channel_id", ch.id, "err", rt.sc.text(err.Error()))
		return
	}
	rc.hold()
	rc.start()
	time.AfterFunc(checkHold, rc.unhold)
}

// isMulticastAddress reports whether a channel's address is a multicast group (udp:// or rtp://).
func isMulticastAddress(address string) bool {
	return strings.HasPrefix(address, "udp://") || strings.HasPrefix(address, "rtp://")
}

// Multicast answers getLiveMulticast: whether the companion answers and the interfaces it allows
// (8.2, 8.3). Without a companion, or when it does not answer, Running is false.
func (s *Service) Multicast(ctx context.Context) (model.LiveMulticast, error) {
	out := model.LiveMulticast{Interfaces: []model.LiveMulticastInterface{}}
	if s.o.companion == nil {
		return out, nil
	}
	ifaces, err := s.o.companion.Interfaces(ctx)
	if err != nil {
		// The administration asks again and again while its page is open: one line per change.
		if !s.silent.Swap(true) {
			s.log.InfoContext(ctx, "live multicast companion not answering", "err", err)
		}
		return out, nil
	}
	if s.silent.Swap(false) {
		s.log.InfoContext(ctx, "live multicast companion answers again")
	}
	out.Running = true
	for _, i := range ifaces {
		out.Interfaces = append(out.Interfaces, model.LiveMulticastInterface{Name: i.Name, IsDefault: i.Default})
	}
	return out, nil
}
