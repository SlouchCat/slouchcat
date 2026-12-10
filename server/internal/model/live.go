package model

import (
	"errors"
	"time"
)

// Live TV («Fernsehen»), package 1 of concept 31 (ADR 0059): channels a profile may watch and the
// sources of the kind «single address» of the administration. The contract schemas of the same
// names in api/openapi.yaml (contract 1.58.0) are the source; package live implements the service,
// package api maps these types to the contract. A zero time or an empty string is "absent".

// Errors of the live service (mapped in api/session.go).
var (
	// ErrLiveSlotsBusy: the channel is not received yet and no reception slot is free, of its source
	// or of the sandbox cap (409 live_slots_busy).
	ErrLiveSlotsBusy = errors.New("live reception slots busy")
	// ErrLiveNoSignal: the channel delivers no picture: no entry point within the cold start time,
	// the source is disturbed, refused the login, delivers no MPEG-TS or an encrypted programme
	// (503 live_no_signal).
	ErrLiveNoSignal = errors.New("live channel has no signal")
)

// LiveSourceStream is the one kind of source in package 1: a single address of an MPEG-TS stream
// over HTTP or HTTPS (contract LiveSource.kind).
const LiveSourceStream = "stream"

// Runtime states of a source (contract LiveSourceState).
const (
	LiveStateIdle       = "idle"
	LiveStateReceiving  = "receiving"
	LiveStateRecovering = "recovering"
	LiveStateDisturbed  = "disturbed"
)

// Failure classes of a disturbed source (contract LiveSourceProblem); never a text of the other side.
const (
	LiveProblemUnreachable         = "unreachable"
	LiveProblemLocalAddressRefused = "local_address_refused"
	LiveProblemNotMPEGTS           = "not_mpegts"
	LiveProblemAuthRejected        = "auth_rejected"
	LiveProblemHTTPStatus          = "http_status"
	LiveProblemNoData              = "no_data"
	LiveProblemEncrypted           = "encrypted"
)

// Field codes of an address the administration may not store (422 on field address).
const (
	LiveAddressInvalid            = "invalid_address"
	LiveAddressSchemeNotSupported = "scheme_not_supported"
	LiveAddressLocal              = "local_not_allowed"
)

// LiveChannel is a TV channel as a viewer sees it (contract LiveChannel).
type LiveChannel struct {
	ID   int64
	Name string
}

// LiveSource is a source as the administration sees it (contract LiveSource). The address never
// leaves package live; Origin is scheme://host[:port] without user, password, path and query.
type LiveSource struct {
	ID        int64
	Kind      string // LiveSourceStream
	Name      string
	Origin    string
	ChannelID int64  // the one channel of a single address
	State     string // LiveState*
	Problem   string // LiveProblem*, only with LiveStateDisturbed
	CreatedAt time.Time
}

// LiveSourceInput is the body of createLiveSource (both fields set) and of updateLiveSource (nil
// keeps the stored value). Address is a secret: never logged, never returned.
type LiveSourceInput struct {
	Name    *string
	Address *string
}
