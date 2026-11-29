package catalog

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"

	"github.com/slouchcat/slouchcat/server/internal/netguard"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The connection data of a channel for its receivers (package live, P6 with ingest, P4). Values
// are decrypted only here and only in memory (12 5.1); a Target logs and prints as its site.

// secretURL is an address that never shows itself: %v, %s and slog give its site.
type secretURL string

// String returns the site of the address.
func (u secretURL) String() string {
	p, err := url.Parse(string(u))
	if err != nil {
		return ""
	}
	return site(p)
}

// LogValue returns the site of the address.
func (u secretURL) LogValue() slog.Value { return slog.StringValue(u.String()) }

// Reveal returns the address for the dialer, never for a log or an answer.
func (u secretURL) Reveal() string { return string(u) }

// String hides the values.
func (c Credentials) String() string { return "credentials" }

// LogValue hides the values.
func (c Credentials) LogValue() slog.Value { return slog.StringValue("credentials") }

// Target is one present source entry of a channel, ready to connect.
type Target struct {
	StreamID, SourceID, ChannelID int64
	Rank                          int
	SourceKind                    string
	URL                           secretURL
	Site                          string
	// Origins receive Credentials (T-28); a stream address of a list at another origin gets only
	// the User-Agent and Referer of its list entry.
	Origins []string
	// Secure: the source's own address is https. Its secrets never go to an http origin, whatever
	// the order of Origins (RT-14, AK-L-348).
	Secure      bool
	Credentials Credentials
	ListUA      string
	ListReferer string
	RulesRev    int64
	State       string // live_channel_streams.state; local_not_allowed is never connected
	Enabled     bool   // the source is enabled
	// AccessMissing: the source holds the placeholder of a backup without secrets or values
	// another key wrote; it is not connected until the access is entered again (AK-L-329).
	AccessMissing bool
	// Stage H. Scheme of the entry: http, https, udp or rtp. UDP is the reception of a udp or rtp
	// entry (nil for http and https), received on ListenInterface, the interface of the source
	// ("" = none chosen: no UDP reception). Rules are the fixed targets of the source at RulesRev
	// for the guard of every connection and the group check of its receivers (netguard.NewGuard,
	// SM-01, SM-02, 12 4.10).
	Scheme          string
	UDP             *UDPTarget
	ListenInterface string
	Rules           netguard.Rules
}

// UDPTarget is the reception of a udp or rtp entry (stage H, interpretation A-3): a multicast
// group (with the sender of a source-specific join, if the entry names one) or a unicast stream
// from one sender, on Port of the listening interface.
type UDPTarget struct {
	Group  netip.Addr // invalid for unicast
	Sender netip.Addr // the SSM sender of a group or the allowed unicast sender; invalid: none
	Port   uint16
}

// LogValue gives the stream, source and site only.
func (t Target) LogValue() slog.Value {
	return slog.GroupValue(slog.Int64("stream", t.StreamID), slog.Int64("source", t.SourceID), slog.String("site", t.Site))
}

// String gives the site only.
func (t Target) String() string { return t.Site }

// Targets returns the present source entries of a channel in rank order (T-2: the identity of a
// stream is the channel, not the address).
func (s *Service) Targets(ctx context.Context, channelID int64) ([]Target, error) {
	rows, err := s.read.ListLiveChannelStreamTargets(ctx, channelID)
	if err != nil {
		return nil, fmt.Errorf("list live targets: %w", err)
	}
	out := make([]Target, 0, len(rows))
	for _, r := range rows {
		t, err := s.target(ctx, liveq.GetLiveChannelStreamTargetRow{
			ID: r.ID, ChannelID: channelID, SourceID: r.SourceID, Rank: r.Rank, XtreamStreamID: r.XtreamStreamID, UrlEnc: r.UrlEnc,
			Site: r.Site, Scheme: r.Scheme, State: r.State, ListUserAgentEnc: r.ListUserAgentEnc, ListRefererEnc: r.ListRefererEnc,
			SourceKind: r.SourceKind, SourceEnabled: r.SourceEnabled, SourceUrlEnc: r.SourceUrlEnc, UsernameEnc: r.UsernameEnc,
			PasswordEnc: r.PasswordEnc, UserAgentEnc: r.UserAgentEnc, RulesRev: r.RulesRev, AccessState: r.AccessState,
			ListenInterface: r.ListenInterface,
		})
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// StreamTarget returns one source entry (Senderquelle testen).
func (s *Service) StreamTarget(ctx context.Context, streamID int64) (Target, error) {
	r, err := s.read.GetLiveChannelStreamTarget(ctx, streamID)
	if err != nil {
		return Target{}, notFound(err)
	}
	return s.target(ctx, r)
}

func (s *Service) target(ctx context.Context, r liveq.GetLiveChannelStreamTargetRow) (Target, error) {
	t := Target{StreamID: r.ID, ChannelID: r.ChannelID, SourceID: r.SourceID, Rank: int(r.Rank), SourceKind: r.SourceKind,
		Site: r.Site.String, RulesRev: r.RulesRev, State: r.State, Enabled: r.SourceEnabled == 1, Scheme: r.Scheme,
		ListenInterface: r.ListenInterface.String}
	src, err := s.loadSource(ctx, s.read, r.SourceID)
	if err != nil {
		return Target{}, err
	}
	// The rules of the revision the row was read with; a change since then raised the revision,
	// which the receiver checks before every connection (T-29).
	t.Rules = s.rules(storedTargets(src.targets))
	t.AccessMissing = src.missing
	t.Origins = src.originList()
	t.Secure = src.secure()
	t.Credentials = src.credentials()
	open := func(v sql.NullString, column string) string {
		plain, err := s.open(v, tableStreams, column, r.ID)
		if err != nil {
			t.AccessMissing = true
		}
		return plain
	}
	t.ListUA = open(r.ListUserAgentEnc, "list_user_agent_enc")
	t.ListReferer = open(r.ListRefererEnc, "list_referer_enc")
	switch {
	case r.XtreamStreamID.Valid:
		a, err := newXtreamAccount(src.url, src.user, src.pass)
		if err == nil {
			t.URL = secretURL(a.streamURL(r.XtreamStreamID.Int64))
		}
	default:
		t.URL = secretURL(open(r.UrlEnc, "url_enc"))
	}
	if udpScheme(r.Scheme) {
		if u, err := url.Parse(t.URL.Reveal()); err == nil {
			if e, ok := parseUDP(u); ok {
				t.UDP = &UDPTarget{Group: e.group, Sender: e.sender, Port: e.port}
			}
		}
	}
	return t, nil
}
