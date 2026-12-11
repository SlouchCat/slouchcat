package live

import (
	"context"
	"errors"
	"os"

	"github.com/slouchcat/slouchcat/server/internal/live/companion"
	"github.com/slouchcat/slouchcat/server/internal/live/grants"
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

// multicastJoin returns the join request of a multicast address on the companion's default
// interface.
func multicastJoin(address string) (companion.Join, error) {
	t, err := multicastTarget(address)
	if err != nil {
		return companion.Join{}, err
	}
	return companion.Join{Group: t.IP, Source: t.SourceIP, Port: t.Port, Interface: t.Interface}, nil
}

// join asks the companion to join j; without a companion it is companion.ErrMissing.
func (s *Service) join(ctx context.Context, j companion.Join) (*os.File, error) {
	if s.o.companion == nil {
		return nil, companion.ErrMissing
	}
	return s.o.companion.Join(ctx, j)
}
