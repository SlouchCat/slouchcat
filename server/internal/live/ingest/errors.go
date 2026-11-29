package ingest

import (
	"errors"
	"fmt"
	"net/http"
)

// Code is the stable error code of a failed receive (security 5.3, AK-L-097): the text a viewer,
// the administration, the log and the API see is derived from the code, never from a raw error of
// the network, the source or FFmpeg. The codes of the contract (LiveSourceTest.error,
// LiveChannelStream.state, LiveStartError.code) are mapped from these by the callers.
type Code string

// The codes. Targets and schemes are checked before a connection is made.
const (
	// CodeLocalNotAllowed: the dialled address is not public (the home network, loopback,
	// link-local, a never public range, an own address of the server). One code for every such
	// target, without a connection attempt, so no answer tells whether something listens there
	// (security 4.5, AK-L-235).
	CodeLocalNotAllowed Code = "local_not_allowed"
	// CodeUnsupportedScheme: an address or a redirect with a scheme other than http and https
	// (file, data, ftp, rtp, ...).
	CodeUnsupportedScheme Code = "unsupported_scheme"
	// CodeHTTPSDowngrade: a redirect from https to http («Quelle leitet auf unverschlüsseltes HTTP
	// um»); it always ends the fetch (E-28-05 (a)).
	CodeHTTPSDowngrade Code = "https_downgrade"
	// CodeRedirectLimit: more than five hops (redirects and sublists together).
	CodeRedirectLimit Code = "redirect_limit"
	// CodeRedirectLoop: a redirect or a sublist leads back to an address of the same fetch.
	CodeRedirectLoop Code = "redirect_loop"
	// CodeUnreachable: no connection, or an answer other than 2xx, 401, 403 and 429.
	CodeUnreachable Code = "unreachable"
	// CodeCertificate: the TLS certificate of the source did not verify (never switched off,
	// E-28-06 (a)).
	CodeCertificate Code = "certificate"
	// CodeTimeout: no first byte of the stream within deadline 1 (15 s), or no answer head.
	CodeTimeout Code = "timeout"
	// CodeNoPicture: data came, but no tables and keyframe within deadline 2.
	CodeNoPicture Code = "no_picture"
	// CodeStalled: no data for the stall limit (10 s; HLS: the playlist does not advance).
	CodeStalled Code = "stalled"
	// CodeAuthRejected: the source answered 401 or 403.
	CodeAuthRejected Code = "auth_rejected"
	// CodeRateLimited: the source answered 429.
	CodeRateLimited Code = "rate_limited"
	// CodeClosedEarly: the source closed the connection before the first byte of the stream.
	CodeClosedEarly Code = "closed_early"
	// CodeDropped: the connection ended after the stream had delivered data.
	CodeDropped Code = "dropped"
	// CodeEnded: an HLS source ended its playlist (EXT-X-ENDLIST) and all of it was received.
	CodeEnded Code = "ended"
	// CodeNotAStream: the answer is neither MPEG-TS nor an HLS playlist (an HTML page, a page of
	// a video platform, a channel list; «kein Senderstrom», AK-L-355).
	CodeNotAStream Code = "not_a_stream"
	// CodeUnsupported: a stream of a later stage: HLS with fMP4 segments (EXT-X-MAP), a separate
	// audio playlist, AES-128 segments (stage W).
	CodeUnsupported Code = "unsupported"
	// CodeDRM: the playlist names DRM (SAMPLE-AES, a key format other than identity, a key at
	// skd: or data:, EXT-X-SESSION-KEY with those); nothing is fetched or played (05 2.5).
	CodeDRM Code = "drm"
	// CodeTooLarge: a playlist over 1 MiB or a segment over 64 MiB.
	CodeTooLarge Code = "too_large"
	// CodePlaylistInvalid: a playlist outside the limits (target duration 0 or over 60 s, more
	// than 32 variants or 10,000 segments, sublists deeper than 3, a line over 64 KiB).
	CodePlaylistInvalid Code = "playlist_invalid"
	// CodeInvalidData: the stream made the analysis fail (a programming error caught at the
	// receiver's root, or the hub's InvalidDataError); the caller quarantines the source.
	CodeInvalidData Code = "invalid_data"
	// CodeInvalidTarget: the target itself is unusable (no host, a forbidden or malformed
	// header); no connection is made.
	CodeInvalidTarget Code = "invalid_target"
	// CodePortInUse: the listening port of a UDP or RTP unicast source is held by another socket
	// on the same address (another program, or a socket bound to all addresses); the server's
	// own receivers on one address and port share their socket (udp_share.go).
	CodePortInUse Code = "port_in_use"
	// CodeSourceChanged: the source's rule revision is no longer current, or its client was
	// closed (source removed or changed, T-29): the receiver ends and drops its values.
	CodeSourceChanged Code = "source_changed"
	// CodeStopped: the caller ended the receive (its context, or it closed the hub).
	CodeStopped Code = "stopped"
)

// Error is a failed receive. Its text carries the code, the HTTP status and the site (scheme,
// host and port) only: never a path, a query, user info or a header value (CLAUDE.md rule 10,
// security 5.3). The cause stays reachable for errors.Is and errors.As and is never formatted.
type Error struct {
	Code   Code
	Status int    // HTTP status of the answer; 0 when there was none
	Site   string // scheme, host and port of the address that failed
	// AfterData: the connection had delivered stream data before it ended (pattern B looks
	// at such ends, architecture 5.3).
	AfterData bool
	// Stack is the call stack of CodeInvalidData, without any content of the stream.
	Stack []byte
	cause error
}

func (e *Error) Error() string {
	msg := "live ingest: " + string(e.Code)
	if e.Status != 0 {
		msg += fmt.Sprintf(" (HTTP %d)", e.Status)
	}
	if e.Site != "" {
		msg += " at " + e.Site
	}
	return msg
}

func (e *Error) Unwrap() error { return e.cause }

// Rejection reports whether the source refused the connection attempt: 401, 403, 429, or a
// close before the first byte. Together with another open connection of the same source this is
// pattern A of architecture 5.3; the stream management (live.Service) decides, not the receiver.
func (e *Error) Rejection() bool {
	switch e.Code {
	case CodeAuthRejected, CodeRateLimited, CodeClosedEarly:
		return true
	}
	return false
}

// CodeOf returns the code of err ("" when err is not an *Error).
func CodeOf(err error) Code {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// statusCode maps a non-2xx answer.
func statusCode(status int) Code {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return CodeAuthRejected
	case http.StatusTooManyRequests:
		return CodeRateLimited
	}
	return CodeUnreachable
}
