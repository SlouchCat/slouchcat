package model

import "time"

// Fixed targets in the home network (concept 28 stage H, contract 1.47.0, 04 10.9, 12 4.5): a
// source reaches a device in the home network only at an address (or a network of at most 16
// addresses) and a port (or a range of at most 16 ports) the administrator confirmed for exactly
// this source, over one protocol (S4 of the security review of stage H): LiveNetProtoTCP allows
// HTTP and HTTPS connections, LiveNetProtoUDP the reception of UDP and RTP, where the target is
// the multicast group with its port, or the allowed sender of a unicast stream with the listening
// port.

// The protocols of a fixed target (contract LiveNetProtocol).
const (
	LiveNetProtoTCP = "tcp"
	// LiveNetOwnerSource and LiveNetOwnerEPGSource are the owners of fixed targets (stage 2).
	LiveNetOwnerSource    = "source"
	LiveNetOwnerEPGSource = "epg_source"
	LiveNetProtoUDP       = "udp"
)

// LiveNetTarget is a stored fixed target of a source.
type LiveNetTarget struct {
	ID               int64
	Protocol         string // LiveNetProtoTCP or LiveNetProtoUDP
	Address          string // normalised; for a network its network address
	PrefixLength     int    // 32 or 128 = one address
	PortFrom, PortTo int
	Wide             bool   // network or port range, confirmed a second time
	Hostname         string // the hostname the address was resolved from, if any
	ConfirmedAt      time.Time
}

// LiveNetTargetWrite is one entry of LiveSourceWrite.LocalTargets. ID alone keeps a stored target
// of the source; a new one names Address, PortFrom and ConfirmToken (from resolveLiveNetTarget).
type LiveNetTargetWrite struct {
	ID           *int64
	Protocol     *string // required for a new target
	Address      *string
	PrefixLength *int // nil = one address
	PortFrom     *int
	PortTo       *int // nil = PortFrom
	ConfirmToken *string
	WideConfirm  *string // «<addresses>,<ports>» as shown, for a network or a range
}

// LiveNetTargetResolve is the request of resolveLiveNetTarget. SourceID binds the token to the
// source the target is for; 0 is a new source.
type LiveNetTargetResolve struct {
	SourceID int64
	// Owner is LiveNetOwnerSource (the default) or LiveNetOwnerEPGSource (stage 2, contract
	// 1.49.0); with the latter EPGSourceID binds the token to the EPG source, 0 = a new one.
	Owner        string
	EPGSourceID  int64
	Protocol     string
	Host         string // an address or a hostname
	PrefixLength *int   // nil = one address
	PortFrom     int
	PortTo       *int // nil = PortFrom
}

// LiveNetTargetCandidate is one address (or network) of a resolution that may be confirmed.
type LiveNetTargetCandidate struct {
	Address                 string
	PrefixLength            int
	PortFrom, PortTo        int
	Wide                    bool
	AddressCount, PortCount int
}

// LiveNetTargetRefused is an address that can never be a fixed target, with a stable reason code
// (loopback, unspecified, link_local, own_address, own_network, host_address, gateway, too_wide,
// public, reserved, multicast, privileged_port).
type LiveNetTargetRefused struct {
	Address, Reason string
}

// LiveNetTargetResolution is the answer of resolveLiveNetTarget. ConfirmToken binds the addresses
// with their ports and the protocol to the administrator and the source until ExpiresAt; it is
// empty when none can be confirmed.
type LiveNetTargetResolution struct {
	Protocol     string
	Host         string
	Hostname     bool
	Addresses    []LiveNetTargetCandidate
	Refused      []LiveNetTargetRefused
	ConfirmToken string
	ExpiresAt    time.Time
}

// LiveLocalNotAllowed is one summary row of the entries of a list that point to the home network
// outside the fixed targets: counted per network (/28, /124 since contract 1.55.0) and port, never a
// single address.
type LiveLocalNotAllowed struct {
	Network string // CIDR, for example 10.0.0.0/28
	Port    int
	Scheme  string // http, https, udp, rtp; empty = unknown
	Entries int
}

// LiveNetTargetProposal is the answer of getLiveNetTargetProposal (contract 1.55.0, ninth addendum
// to question 37, 12 4.5): the networks /28 (/124) with one port each the server proposes for the
// blocked entries of a source, what they do not cover, and the token that binds the proposal to the
// administrator and the source; Token is empty when Targets is.
type LiveNetTargetProposal struct {
	Targets   []LiveNetProposedTarget
	Uncovered []LiveNetUncovered // at most 100 rows
	// Networks, Addresses and Entries count Targets; UncoveredEntries every uncovered network, also
	// beyond the 100 rows; WithoutNetwork the blocked entries without an address.
	Networks, Addresses, Entries     int
	UncoveredEntries, WithoutNetwork int
	ExistingTargets, MaxTargets      int
	ListFromInternet                 bool
	InterfaceMissing                 bool // after the acceptance: a udp target and no listening interface
	Token                            string
	ExpiresAt                        time.Time
}

// LiveNetProposedTarget is one network of a proposal with its port and the entries it covers.
type LiveNetProposedTarget struct {
	Protocol                string // LiveNetProtoTCP or LiveNetProtoUDP
	Address                 string // the first address of the network
	PrefixLength            int    // 28 or 124
	PortFrom, PortTo        int
	AddressCount, PortCount int
	Entries                 int
}

// LiveNetUncovered is a network of blocked entries a proposal does not cover: Reason is
// LiveNetReasonLimit or a code of LiveNetTargetRefused.
type LiveNetUncovered struct {
	Protocol, Network string
	Port, Entries     int
	Reason            string
}

// LiveNetReasonLimit: the network does not fit into the 16 fixed targets of a source.
const LiveNetReasonLimit = "limit"

// LiveNetTargetProposalAccept is the request of acceptLiveNetTargetProposal: the token of the
// proposal, optionally the listening interface (nil keeps the stored one), and the administrator.
type LiveNetTargetProposalAccept struct {
	Token           string
	ListenInterface *string
	AdminID         int64
}

// LiveLocalHint names the address in the home network that the administrator entered in a test
// request himself (12 O-10); nothing connects to it.
type LiveLocalHint struct {
	Address  string
	Port     int
	Scheme   string
	Hostname string
}

// LiveNetwork is the network mode of the container and the interfaces a source may listen on.
type LiveNetwork struct {
	Mode                    string // bridge, host, own
	Interfaces              []LiveNetInterface
	MulticastSuspectMissing bool
}

// LiveNetInterface is one network interface of the server.
type LiveNetInterface struct {
	Name      string
	Addresses []string
	Multicast bool
}
