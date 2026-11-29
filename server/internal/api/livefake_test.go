package api

// TEST DOUBLE OF THE LIVE SERVICES – replaced by the real services in P10b, must not survive the PR.
//
// Concept 28 stage 1a builds the contract (P2) before the live services exist (P5 to P9). The
// contract tests run against the services of the fixture, so contractLive stands in for
// LiveService and LiveAdminService with answers that follow api/openapi.yaml: the same 404 for a
// missing right, an invisible channel and another profile's session, the conflicts and the
// validation errors of 08 3.1. It decides nothing the real services decide (no import, no stream,
// no rights in the database): the profiles with the right «Live-TV» are a fixed set. Work package
// P10b wires the real services into the fixture and deletes this file; the reviewer before the
// pull request checks that it is gone (plan stage 1a, R-1).

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// Fixed ids of the fake. The channel with liveFakeHidden is disabled: viewers never see it, the
// administration does. Every address of the fake uses a host below .invalid.
const (
	liveFakeChannel1 int64 = 9101 // «Fiktiv Eins», number 1, with a logo
	liveFakeChannel2 int64 = 9102 // «Fiktiv Zwei», number 2, without a logo
	liveFakeHidden   int64 = 9103 // «Fiktiv Aus», disabled, with a logo
	liveFakeSource   int64 = 9201
	liveFakeImport   int64 = 9301
	liveFakeStream   int64 = 9401
	// liveFakeSession is a live session of the owner's primary profile that the fake holds from the
	// start, with the live token liveFakeToken for tune 1 (the registry's lt routes).
	liveFakeSession = "01J9FAKE00000000000000000S"
	liveFakeToken   = "fake-live-token-tune-1"
	// liveFakeUnknownSession is a well-formed session id the fake never holds.
	liveFakeUnknownSession = "01J9FAKE00000000000000000X"
)

// liveFakeLogo is the stored logo of the fake (PNG signature only; the handler serves bytes).
var liveFakeLogo = []byte("\x89PNG\r\n\x1a\nfake live logo")

type fakeLiveSession struct {
	profileID, sessionID, accountID int64
	tune                            int
	channelID                       int64
	token                           string
	ended                           bool
	done                            chan struct{}
}

// contractLive is the test double of LiveService and LiveAdminService.
type contractLive struct {
	mu        sync.Mutex
	allowed   map[int64]bool // profiles with the effective right «Live-TV»
	channels  map[int64]*model.AdminLiveChannel
	favorites map[int64][]int64 // profile → channel ids in order
	recent    map[int64][]int64
	sessions  map[string]*fakeLiveSession
	config    model.LiveConfig
	seq       atomic.Int64
	uploads   map[string]model.LiveUpload
}

var (
	_ LiveService      = (*contractLive)(nil)
	_ LiveAdminService = (*contractLive)(nil)
)

// newContractLive returns the fake with the right «Live-TV» for the owner's primary profile, the
// guest's adult profile and the second administrator's primary profile; every other profile of the
// fixture lacks it.
func newContractLive(f *vistest.Fixture) *contractLive {
	c := &contractLive{allowed: map[int64]bool{f.P18.ID: true, f.PG18.ID: true, f.PA2.ID: true},
		channels: map[int64]*model.AdminLiveChannel{}, favorites: map[int64][]int64{}, recent: map[int64][]int64{},
		sessions: map[string]*fakeLiveSession{}, uploads: map[string]model.LiveUpload{},
		config: model.LiveConfig{GraceSeconds: 30, MaxIngests: 8, EffectiveRingBudgetMB: 512, MaxSessions: 20, TranscodeSharePct: 50,
			AlertAfterMinutes: 10, AlertUsedOnly: true}}
	since := time.UnixMilli(1_790_000_000_000)
	stream := model.AdminLiveStream{ID: liveFakeStream, Rank: 1, SourceID: liveFakeSource, SourceName: "Testliste",
		NameInSource: "Fiktiv Eins HD", Site: "https://iptv.invalid:443", Scheme: "https", Format: "ts", State: "ok", StateSince: since}
	for _, ch := range []model.AdminLiveChannel{
		{LiveChannel: model.LiveChannel{ID: liveFakeChannel1, Number: 1, Name: "Fiktiv Eins", Country: "CH", Language: "de",
			Categories: []string{"news"}, State: "ok", LogoHash: "f1a2b3"}, Enabled: true, Status: "available",
			SourceName: "Fiktiv Eins HD", Streams: []model.AdminLiveStream{stream}, Locks: []string{}},
		{LiveChannel: model.LiveChannel{ID: liveFakeChannel2, Number: 2, Name: "Fiktiv Zwei", Country: "DE", Language: "de",
			Categories: []string{"sports"}, State: "disturbed"}, Enabled: true, Status: "disturbed", DisturbedSince: since, Locks: []string{}},
		{LiveChannel: model.LiveChannel{ID: liveFakeHidden, Name: "Fiktiv Aus", State: "unknown", LogoHash: "c0ffee"},
			Status: "no_source", DisabledAt: since, Locks: []string{"name"}},
	} {
		c.channels[ch.ID] = &ch
	}
	c.favorites[f.P18.ID] = []int64{liveFakeChannel2}
	c.sessions[liveFakeSession] = &fakeLiveSession{profileID: f.P18.ID, tune: 1, channelID: liveFakeChannel1, token: liveFakeToken,
		done: make(chan struct{})}
	return c
}

// right checks the fake's right «Live-TV» of the active profile: the same 404 as for any
// invisible object.
func (c *contractLive) right(session model.Session) error {
	if !c.allowed[session.Profile.ID] {
		return model.ErrNotFound
	}
	return nil
}

// visible returns a channel the viewers see (enabled), or model.ErrNotFound.
func (c *contractLive) visible(session model.Session, id int64) (model.LiveChannel, error) {
	ch, ok := c.channels[id]
	if !ok || !ch.Enabled {
		return model.LiveChannel{}, model.ErrNotFound
	}
	out := ch.LiveChannel
	out.Favorite = slices.Contains(c.favorites[session.Profile.ID], id)
	return out, nil
}

func (c *contractLive) visibleList(session model.Session, ids []int64) []model.LiveChannel {
	out := []model.LiveChannel{}
	for _, id := range ids {
		if ch, err := c.visible(session, id); err == nil {
			out = append(out, ch)
		}
	}
	return out
}

func (c *contractLive) Home(_ context.Context, session model.Session) (model.LiveHome, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.right(session); err != nil {
		return model.LiveHome{}, err
	}
	return model.LiveHome{Recent: c.visibleList(session, c.recent[session.Profile.ID]),
		Favorites: c.visibleList(session, c.favorites[session.Profile.ID])}, nil
}

func (c *contractLive) matching(session model.Session, q model.LiveChannelQuery) []model.LiveChannel {
	var out []model.LiveChannel
	for _, id := range []int64{liveFakeChannel1, liveFakeChannel2, liveFakeHidden} {
		ch, err := c.visible(session, id)
		switch {
		case err != nil,
			q.Q != "" && !strings.Contains(strings.ToLower(ch.Name), strings.ToLower(q.Q)),
			len(q.Countries) > 0 && !slices.Contains(q.Countries, ch.Country),
			len(q.Languages) > 0 && !slices.Contains(q.Languages, ch.Language),
			len(q.Categories) > 0 && !slices.ContainsFunc(ch.Categories, func(v string) bool { return slices.Contains(q.Categories, v) }),
			q.Favorites && !ch.Favorite,
			len(q.IDs) > 0 && !slices.Contains(q.IDs, ch.ID):
			continue
		}
		out = append(out, ch)
	}
	return out
}

func (c *contractLive) ListChannels(_ context.Context, session model.Session, q model.LiveChannelQuery) (model.LiveChannelPage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.right(session); err != nil {
		return model.LiveChannelPage{}, err
	}
	all := c.matching(session, q)
	page := all[min(q.Offset, len(all)):]
	page = page[:min(q.Limit, len(page))]
	return model.LiveChannelPage{Items: page, Total: len(all), Offset: q.Offset}, nil
}

func (c *contractLive) ChannelFacets(_ context.Context, session model.Session, q model.LiveChannelQuery) (model.LiveChannelFacets, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.right(session); err != nil {
		return model.LiveChannelFacets{}, err
	}
	count := func(list []model.LiveChannel, value func(model.LiveChannel) []string) []model.LiveFacetCount {
		n := map[string]int{}
		var order []string
		for _, ch := range list {
			for _, v := range value(ch) {
				if n[v] == 0 {
					order = append(order, v)
				}
				n[v]++
			}
		}
		out := []model.LiveFacetCount{}
		for _, v := range order {
			out = append(out, model.LiveFacetCount{Value: v, Count: n[v]})
		}
		return out
	}
	without := func(clear func(*model.LiveChannelQuery)) []model.LiveChannel {
		q2 := q
		clear(&q2)
		return c.matching(session, q2)
	}
	return model.LiveChannelFacets{
		Country: count(without(func(x *model.LiveChannelQuery) { x.Countries = nil }),
			func(ch model.LiveChannel) []string { return []string{ch.Country} }),
		Language: count(without(func(x *model.LiveChannelQuery) { x.Languages = nil }),
			func(ch model.LiveChannel) []string { return []string{ch.Language} }),
		Category: count(without(func(x *model.LiveChannelQuery) { x.Categories = nil }),
			func(ch model.LiveChannel) []string { return ch.Categories }),
	}, nil
}

func (c *contractLive) Channel(_ context.Context, session model.Session, id int64) (model.LiveChannel, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.right(session); err != nil {
		return model.LiveChannel{}, err
	}
	return c.visible(session, id)
}

func (c *contractLive) Favorites(_ context.Context, session model.Session) ([]model.LiveChannel, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.right(session); err != nil {
		return nil, err
	}
	return c.visibleList(session, c.favorites[session.Profile.ID]), nil
}

func (c *contractLive) SetFavoriteOrder(_ context.Context, session model.Session, ids []int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.right(session); err != nil {
		return err
	}
	have := slices.Clone(c.favorites[session.Profile.ID])
	want := slices.Clone(ids)
	slices.Sort(have)
	slices.Sort(want)
	if !slices.Equal(have, want) {
		return (&model.ValidationError{}).Add("channelIds", "invalid_value")
	}
	c.favorites[session.Profile.ID] = slices.Clone(ids)
	return nil
}

func (c *contractLive) AddFavorite(_ context.Context, session model.Session, id int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.right(session); err != nil {
		return err
	}
	if _, err := c.visible(session, id); err != nil {
		return err
	}
	if !slices.Contains(c.favorites[session.Profile.ID], id) {
		c.favorites[session.Profile.ID] = append(c.favorites[session.Profile.ID], id)
	}
	return nil
}

func (c *contractLive) RemoveFavorite(_ context.Context, session model.Session, id int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.right(session); err != nil {
		return err
	}
	c.favorites[session.Profile.ID] = slices.DeleteFunc(c.favorites[session.Profile.ID], func(v int64) bool { return v == id })
	return nil
}

func (c *contractLive) Recent(_ context.Context, session model.Session) ([]model.LiveChannel, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.right(session); err != nil {
		return nil, err
	}
	return c.visibleList(session, c.recent[session.Profile.ID]), nil
}

func (c *contractLive) ClearRecent(_ context.Context, session model.Session) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.right(session); err != nil {
		return err
	}
	delete(c.recent, session.Profile.ID)
	return nil
}

// nopSeekCloser makes a bytes.Reader an io.ReadSeekCloser.
type nopSeekCloser struct{ *bytes.Reader }

func (nopSeekCloser) Close() error { return nil }

func (c *contractLive) ChannelLogo(_ context.Context, session model.Session, id int64, _ string, webp bool) (model.StreamSource, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.right(session); err != nil {
		return model.StreamSource{}, err
	}
	ch, ok := c.channels[id]
	admin := session.IsAdmin() && session.IsPrimary()
	if !ok || (!ch.Enabled && !admin) || ch.LogoHash == "" {
		return model.StreamSource{}, model.ErrNotFound
	}
	media := "image/png"
	if webp {
		media = "image/webp"
	}
	return model.StreamSource{File: nopSeekCloser{bytes.NewReader(liveFakeLogo)}, MediaType: media, Size: int64(len(liveFakeLogo)),
		ModTime: time.UnixMilli(1_790_000_000_000), Name: "fake live logo"}, nil
}

func (c *contractLive) sessionOf(ls *fakeLiveSession) model.LiveSession {
	ch := c.channels[ls.channelID].LiveChannel
	return model.LiveSession{ID: c.idOf(ls), Tune: ls.tune, Token: ls.token, HeartbeatSeconds: 10, State: "live", Channel: &ch,
		Decision: model.LiveDecision{Path: "original", Reason: "direct"}, Audio: []model.LiveTrack{{Index: 0, Language: "de", Codec: "aac", Channels: 2}},
		Subtitles: []model.LiveTrack{}, Qualities: []string{"auto", "original"}}
}

func (c *contractLive) idOf(ls *fakeLiveSession) string {
	for id, x := range c.sessions {
		if x == ls {
			return id
		}
	}
	return ""
}

func (c *contractLive) CreateSession(_ context.Context, session model.Session, req model.LiveSessionRequest) (model.LiveSession, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.right(session); err != nil {
		return model.LiveSession{}, err
	}
	if req.ChannelID < 1 {
		return model.LiveSession{}, (&model.ValidationError{}).Add("channelId", "required")
	}
	if _, err := c.visible(session, req.ChannelID); err != nil {
		return model.LiveSession{}, err
	}
	if t := req.Output.AudioTrack; t != nil && *t != 0 {
		return model.LiveSession{}, (&model.ValidationError{}).Add("output.audioTrack", "invalid_value")
	}
	id := fmt.Sprintf("01J9FAKE%018d", c.seq.Add(1))
	ls := &fakeLiveSession{profileID: session.Profile.ID, sessionID: session.ID, accountID: session.Account.ID, tune: 1,
		channelID: req.ChannelID, token: fmt.Sprintf("fake-%s-1", id), done: make(chan struct{})}
	c.sessions[id] = ls
	c.recent[session.Profile.ID] = append([]int64{req.ChannelID},
		slices.DeleteFunc(c.recent[session.Profile.ID], func(v int64) bool { return v == req.ChannelID })...)
	return c.sessionOf(ls), nil
}

// own returns a live session of the active profile: another profile's or an unknown one is
// model.ErrNotFound, an ended one model.ErrLiveSessionGone.
func (c *contractLive) own(session model.Session, id string) (*fakeLiveSession, error) {
	if err := c.right(session); err != nil {
		return nil, err
	}
	ls, ok := c.sessions[id]
	if !ok || ls.profileID != session.Profile.ID {
		return nil, model.ErrNotFound
	}
	if ls.ended {
		return nil, model.ErrLiveSessionGone
	}
	return ls, nil
}

func (c *contractLive) Tune(_ context.Context, session model.Session, id string, channelID int64) (model.LiveSession, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ls, err := c.own(session, id)
	if err != nil {
		return model.LiveSession{}, err
	}
	if _, err := c.visible(session, channelID); err != nil {
		return model.LiveSession{}, err
	}
	ls.tune++
	ls.channelID, ls.token = channelID, fmt.Sprintf("fake-%s-%d", id, ls.tune)
	return c.sessionOf(ls), nil
}

func (c *contractLive) Heartbeat(_ context.Context, session model.Session, id string, _ model.LiveHeartbeatRequest) (model.LiveHeartbeat, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, err := c.own(session, id); err != nil {
		return model.LiveHeartbeat{}, err
	}
	return model.LiveHeartbeat{State: "live", ExpiresInSeconds: 60, LiveEdge: time.UnixMilli(1_790_000_000_000)}, nil
}

func (c *contractLive) SetOutput(_ context.Context, session model.Session, id string, out model.LiveOutput) (model.LiveSession, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ls, err := c.own(session, id)
	if err != nil {
		return model.LiveSession{}, err
	}
	if t := out.AudioTrack; t != nil && *t != 0 {
		return model.LiveSession{}, (&model.ValidationError{}).Add("audioTrack", "invalid_value")
	}
	return c.sessionOf(ls), nil
}

func (c *contractLive) EndSession(_ context.Context, session model.Session, id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.right(session); err != nil {
		return err
	}
	ls, ok := c.sessions[id]
	if !ok || ls.profileID != session.Profile.ID {
		return model.ErrNotFound
	}
	if !ls.ended {
		ls.ended = true
		close(ls.done)
	}
	return nil
}

func (c *contractLive) AuthorizePlay(_ context.Context, id string, tune int, token string, _ bool) (model.LiveGrant, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ls, ok := c.sessions[id]
	if !ok || ls.ended || ls.tune != tune || token == "" || token != ls.token {
		return model.LiveGrant{}, model.ErrNotFound
	}
	return model.LiveGrant{SessionID: id, Tune: tune, ProfileID: ls.profileID}, nil
}

func (c *contractLive) Master(_ context.Context, g model.LiveGrant) ([]byte, error) {
	c.mu.Lock()
	token := c.sessions[g.SessionID].token
	c.mu.Unlock()
	return fmt.Appendf(nil, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-STREAM-INF:BANDWIDTH=3000000,CODECS=\"avc1.64001f,mp4a.40.2\","+
		"RESOLUTION=1280x720,FRAME-RATE=25.000\nmedia.m3u8?lt=%s\n", url.QueryEscape(token)), nil
}

func (c *contractLive) Media(_ context.Context, g model.LiveGrant) ([]byte, error) {
	c.mu.Lock()
	token := c.sessions[g.SessionID].token
	c.mu.Unlock()
	b := []byte("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:4\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-DISCONTINUITY-SEQUENCE:0\n")
	for n := range 3 {
		at := time.UnixMilli(1_790_000_000_000 + int64(n)*4000).UTC().Format("2006-01-02T15:04:05.000Z")
		b = fmt.Appendf(b, "#EXT-X-PROGRAM-DATE-TIME:%s\n#EXTINF:4.000,\nseg/0/%d?lt=%s\n", at, n, url.QueryEscape(token))
	}
	return b, nil
}

// liveFakeSegment is one MPEG-TS packet of the fake segment (sync byte 0x47).
var liveFakeSegment = append([]byte{0x47}, make([]byte, 187)...)

func (c *contractLive) Segment(_ context.Context, g model.LiveGrant, gen int, n int64) ([]byte, <-chan struct{}, error) {
	if gen != 0 || n < 0 || n > 2 {
		return nil, nil, model.ErrNotFound
	}
	c.mu.Lock()
	done := c.sessions[g.SessionID].done
	c.mu.Unlock()
	return liveFakeSegment, done, nil
}

// Administration.

func (c *contractLive) Overview(context.Context) (model.LiveOverview, error) {
	return model.LiveOverview{Sources: 1, Channels: 3, ActiveChannels: 2, Disturbed: 1, HasSource: true, HasChannels: true,
		AccountsEnabled: 1, Containment: model.LiveContainment{Available: false, Reason: "landlock_missing"},
		Attention: []model.LiveAttention{{Kind: "channel_disturbed", ChannelID: liveFakeChannel2, ChannelName: "Fiktiv Zwei",
			Since: time.UnixMilli(1_790_000_000_000)}}}, nil
}

func (c *contractLive) Ingests(context.Context, model.LiveIngestQuery) ([]model.LiveIngest, error) {
	return []model.LiveIngest{{ChannelID: liveFakeChannel1, ChannelName: "Fiktiv Eins", Number: 1, SourceName: "Testliste", SourceRank: 1,
		SourceSite: "https://iptv.invalid:443", State: "running", Reasons: []string{"viewer"}, Since: time.UnixMilli(1_790_000_000_000),
		Viewers: 1, Direct: 1, RingBytes: 4 << 20,
		ViewersDetail: []model.LiveIngestViewer{{AccountEmail: "zuschauer@example.invalid", ProfileName: "Fiktiv", Mode: "original"}}}}, nil
}

func (c *contractLive) ReconnectIngest(_ context.Context, channelID int64) error {
	if channelID != liveFakeChannel1 {
		return model.ErrNotFound
	}
	return nil
}

func (c *contractLive) StopIngest(_ context.Context, channelID int64) error {
	return c.ReconnectIngest(context.Background(), channelID)
}

func (c *contractLive) Diagnostics(context.Context) (model.LiveDiagnostics, error) {
	since := time.UnixMilli(1_790_000_000_000)
	return model.LiveDiagnostics{Now: []model.LiveDisturbance{{ChannelID: liveFakeChannel2, Name: "Fiktiv Zwei", Kind: "unreachable", Since: since}},
		Sources: []model.LiveSourceDiagnosis{{SourceID: liveFakeSource, Name: "Testliste", AccessState: "ok",
			Runtime: &model.LiveSourceRuntime{SingleSince: since, SingleUntil: since.Add(30 * time.Minute)}}},
		Outages: 1, Heat: [][]int{}, PerChannel: []model.LiveChannelDiagnosis{{ChannelID: liveFakeChannel2, Name: "Fiktiv Zwei", Outages7d: 1}}}, nil
}

func (c *contractLive) Events(_ context.Context, q model.LiveEventQuery) (model.LiveEventPage, error) {
	all := []model.LiveEvent{{ID: 1, At: time.UnixMilli(1_790_000_000_000), Kind: "disturbed", ChannelID: liveFakeChannel2,
		ChannelName: "Fiktiv Zwei", Code: "unreachable", Host: "iptv.invalid"}}
	return model.LiveEventPage{Items: all[min(q.Offset, len(all)):], Total: len(all), Offset: q.Offset}, nil
}

func (c *contractLive) source() model.LiveSource {
	viewers := 0
	return model.LiveSource{ID: liveFakeSource, Kind: "m3u_url", Name: "Testliste", Enabled: true, Site: "https://iptv.invalid:443",
		HasCredentials: true, HeaderNames: []string{"X-Fake"}, Origins: []string{"https://iptv.invalid"}, NewChannelsEnabled: true,
		TakeGroups: true, TakeNumbers: true, ImportState: "ok", LastImportAt: time.UnixMilli(1_790_000_000_000), AccessState: "ok",
		RunningViewers: &viewers, Channels: 1, Active: 1, Groups: 1}
}

func (c *contractLive) Sources(context.Context) ([]model.LiveSource, error) {
	return []model.LiveSource{c.source()}, nil
}

// liveFakeScheme checks the scheme of an address like the real import: http and https only.
func liveFakeScheme(raw *string) error {
	if raw == nil {
		return nil
	}
	if u, err := url.Parse(*raw); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return (&model.ValidationError{}).Add("url", "unsupported_scheme")
	}
	return nil
}

func (c *contractLive) TestSource(_ context.Context, sourceID int64, w model.LiveSourceWrite) (model.LiveSourceTest, error) {
	if sourceID != 0 && sourceID != liveFakeSource {
		return model.LiveSourceTest{}, model.ErrNotFound
	}
	if sourceID == 0 && w.URL == nil && w.UploadID == nil {
		return model.LiveSourceTest{}, (&model.ValidationError{}).Add("url", "required")
	}
	if liveFakeScheme(w.URL) != nil {
		return model.LiveSourceTest{Result: "error", Error: "unsupported_scheme"}, nil
	}
	entries, groups := 2, 1
	return model.LiveSourceTest{Result: "playlist", Entries: &entries, Groups: &groups, PreviewImportID: liveFakeImport}, nil
}

func (c *contractLive) CreateSource(_ context.Context, w model.LiveSourceWrite) (model.LiveSource, error) {
	var verr *model.ValidationError
	if w.Kind == nil {
		verr = verr.Add("kind", "required")
	}
	if w.Name == nil || *w.Name == "" {
		verr = verr.Add("name", "required")
	}
	if liveFakeScheme(w.URL) != nil {
		verr = verr.Add("url", "unsupported_scheme")
	}
	if verr != nil {
		return model.LiveSource{}, verr
	}
	src := c.source()
	src.ID, src.Kind, src.Name = c.seq.Add(1)+9500, *w.Kind, *w.Name
	return src, nil
}

func (c *contractLive) Source(_ context.Context, id int64) (model.LiveSource, error) {
	if id != liveFakeSource {
		return model.LiveSource{}, model.ErrNotFound
	}
	return c.source(), nil
}

// confirmed applies the confirmation rule of 08 3.7: a change of the rules of the source needs the
// current number of viewers.
func confirmed(confirm *int, viewers int) error {
	if confirm == nil || *confirm != viewers {
		return &model.LiveConflictError{Reason: model.LiveConflictConfirmRunning, Viewers: viewers}
	}
	return nil
}

func (c *contractLive) UpdateSource(_ context.Context, id int64, w model.LiveSourceWrite, confirm *int) (model.LiveSource, error) {
	if id != liveFakeSource {
		return model.LiveSource{}, model.ErrNotFound
	}
	if err := liveFakeScheme(w.URL); err != nil {
		return model.LiveSource{}, err
	}
	if w.URL != nil || w.Username != nil || w.Password != nil || w.Headers != nil || w.Origins != nil {
		if err := confirmed(confirm, 0); err != nil {
			return model.LiveSource{}, err
		}
	}
	src := c.source()
	if w.Name != nil {
		src.Name = *w.Name
	}
	return src, nil
}

func (c *contractLive) DeleteSource(_ context.Context, id int64, _ bool, confirm *int) error {
	if id != liveFakeSource {
		return model.ErrNotFound
	}
	return confirmed(confirm, 0)
}

func (c *contractLive) RefreshSource(_ context.Context, id int64) (int64, error) {
	if id != liveFakeSource {
		return 0, model.ErrNotFound
	}
	return 4711, nil
}

func (c *contractLive) liveImport() model.LiveImport {
	return model.LiveImport{ID: liveFakeImport, Trigger: "manual", Outcome: "ok", StartedAt: time.UnixMilli(1_790_000_000_000),
		FinishedAt: time.UnixMilli(1_790_000_001_000), Counts: map[string]int{"new": 2, "faulty": 1}}
}

func (c *contractLive) SourceImports(_ context.Context, id int64) ([]model.LiveImport, error) {
	if id != liveFakeSource {
		return nil, model.ErrNotFound
	}
	return []model.LiveImport{c.liveImport()}, nil
}

func (c *contractLive) Import(_ context.Context, id int64) (model.LiveImport, error) {
	if id != liveFakeImport {
		return model.LiveImport{}, model.ErrNotFound
	}
	return c.liveImport(), nil
}

func (c *contractLive) ImportItems(_ context.Context, id int64, q model.LiveImportItemQuery) (model.LiveImportItemPage, error) {
	if id != liveFakeImport {
		return model.LiveImportItemPage{}, model.ErrNotFound
	}
	all := []model.LiveImportItem{{Seq: 1, Kind: "new", ChannelID: liveFakeChannel1, EntryName: "Fiktiv Eins HD", Line: 2},
		{Seq: 2, Kind: "faulty", EntryName: "Kaputt", Line: 4, Reason: "no_address"}}
	var items []model.LiveImportItem
	for _, it := range all {
		if len(q.Kinds) == 0 || slices.Contains(q.Kinds, it.Kind) {
			items = append(items, it)
		}
	}
	return model.LiveImportItemPage{Items: items[min(q.Offset, len(items)):], Total: len(items), Offset: q.Offset}, nil
}

func (c *contractLive) Upload(_ context.Context, _ string, r io.Reader) (model.LiveUpload, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return model.LiveUpload{}, err
	}
	if len(data) > model.MaxLiveUploadBytes {
		return model.LiveUpload{}, model.ErrLiveUploadTooLarge
	}
	if !bytes.HasPrefix(data, []byte("#EXTM3U")) {
		return model.LiveUpload{}, (&model.ValidationError{}).Add("file", "not_a_playlist")
	}
	sum := sha256.Sum256(data)
	up := model.LiveUpload{ID: fmt.Sprintf("up%d", c.seq.Add(1)), Bytes: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
	c.mu.Lock()
	c.uploads[up.ID] = up
	c.mu.Unlock()
	return up, nil
}

func (c *contractLive) AdminChannels(_ context.Context, q model.AdminLiveChannelQuery) (model.AdminLiveChannelPage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	page := model.AdminLiveChannelPage{Offset: q.Offset, ByStatus: map[string]int{}}
	for _, id := range []int64{liveFakeChannel1, liveFakeChannel2, liveFakeHidden} {
		ch := c.channels[id]
		page.All++
		page.ByStatus[ch.Status]++
		if ch.Enabled {
			page.Active++
		}
		if len(q.Statuses) > 0 && !slices.Contains(q.Statuses, ch.Status) {
			continue
		}
		page.Items = append(page.Items, model.AdminLiveChannelRow{ID: ch.ID, Number: ch.Number, Name: ch.Name, SourceName: ch.SourceName,
			LogoHash: ch.LogoHash, Country: ch.Country, Language: ch.Language, Categories: ch.Categories, StreamCount: len(ch.Streams),
			Enabled: ch.Enabled, Status: ch.Status})
	}
	page.Total = len(page.Items)
	page.Items = page.Items[min(q.Offset, len(page.Items)):]
	return page, nil
}

func (c *contractLive) adminChannel(id int64) (model.AdminLiveChannel, error) {
	ch, ok := c.channels[id]
	if !ok {
		return model.AdminLiveChannel{}, model.ErrNotFound
	}
	out := *ch
	viewers, favorites := 0, 0
	for _, ls := range c.sessions {
		if !ls.ended && ls.channelID == id {
			viewers++
		}
	}
	for _, list := range c.favorites {
		if slices.Contains(list, id) {
			favorites++
		}
	}
	out.RunningViewers, out.Favorites = &viewers, &favorites
	return out, nil
}

func (c *contractLive) AdminChannel(_ context.Context, id int64) (model.AdminLiveChannel, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.adminChannel(id)
}

func (c *contractLive) UpdateChannel(_ context.Context, id int64, u model.LiveChannelUpdate) (model.AdminLiveChannel, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch, ok := c.channels[id]
	if !ok {
		return model.AdminLiveChannel{}, model.ErrNotFound
	}
	if u.Number != nil && *u.Number > 0 {
		for other, o := range c.channels {
			if other != id && o.Number == *u.Number {
				return model.AdminLiveChannel{}, (&model.ValidationError{}).Add("number", "number_taken")
			}
		}
	}
	if u.Name != nil {
		ch.Name = *u.Name
	}
	if u.Number != nil {
		ch.Number = *u.Number
	}
	if u.Enabled != nil {
		ch.Enabled = *u.Enabled
	}
	return c.adminChannel(id)
}

func (c *contractLive) EndChannelNow(_ context.Context, id int64, confirm *int) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch, err := c.adminChannel(id)
	switch {
	case err != nil:
		return 0, err
	case ch.Enabled:
		return 0, &model.LiveConflictError{Reason: model.LiveConflictActive}
	case confirm == nil || *confirm != *ch.RunningViewers:
		return 0, &model.LiveConflictError{Reason: model.LiveConflictChanged, Viewers: *ch.RunningViewers}
	}
	return *ch.RunningViewers, nil
}

func (c *contractLive) DeleteChannel(_ context.Context, id int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch, ok := c.channels[id]
	switch {
	case !ok:
		return model.ErrNotFound
	case len(ch.Streams) > 0:
		return &model.LiveConflictError{Reason: model.LiveConflictHasSource}
	}
	return nil
}

func (c *contractLive) SetChannelStreams(_ context.Context, id int64, streamIDs []int64) (model.AdminLiveChannel, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch, ok := c.channels[id]
	if !ok {
		return model.AdminLiveChannel{}, model.ErrNotFound
	}
	var have []int64
	for _, st := range ch.Streams {
		have = append(have, st.ID)
	}
	want := slices.Clone(streamIDs)
	slices.Sort(want)
	if !slices.Equal(have, want) {
		return model.AdminLiveChannel{}, (&model.ValidationError{}).Add("streamIds", "invalid_value")
	}
	return c.adminChannel(id)
}

func (c *contractLive) TestStream(_ context.Context, id int64) (model.LiveStreamTest, error) {
	if id != liveFakeStream {
		return model.LiveStreamTest{}, model.ErrNotFound
	}
	ms := 120
	return model.LiveStreamTest{Reachable: true, ResponseMs: &ms, FirstFrameMs: &ms,
		Params: &model.LiveStreamParams{VideoCodec: "h264", Width: 1280, Height: 720, FPS: 25, BitrateKbps: 3000,
			Audio: []model.LiveAudioParams{{Codec: "aac", Channels: 2, Language: "de"}}}}, nil
}

func (c *contractLive) Config(context.Context) (model.LiveConfig, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.config, nil
}

func (c *contractLive) UpdateConfig(_ context.Context, u model.LiveConfigUpdate) (model.LiveConfig, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var verr *model.ValidationError
	check := func(field string, v *int, lo, hi int) {
		if v != nil && (*v < lo || *v > hi) {
			verr = verr.Add(field, "invalid_value")
		}
	}
	check("reception.graceSeconds", u.GraceSeconds, 15, 300)
	check("reception.maxIngests", u.MaxIngests, 1, 200)
	check("reception.maxSessions", u.MaxSessions, 1, 200)
	check("reception.transcodeSharePct", u.TranscodeSharePct, 0, 100)
	if v := u.RingBudgetMB; v != nil && *v != 0 && (*v < 64 || *v > 8192) {
		verr = verr.Add("reception.ringBudgetMb", "invalid_value")
	}
	if v := u.AlertAfterMinutes; v != nil && !slices.Contains([]int{5, 10, 15, 30, 60}, *v) {
		verr = verr.Add("monitoring.alertAfterMinutes", "invalid_value")
	}
	if verr != nil {
		return model.LiveConfig{}, verr
	}
	set := func(dst *int, v *int) {
		if v != nil {
			*dst = *v
		}
	}
	set(&c.config.GraceSeconds, u.GraceSeconds)
	set(&c.config.MaxIngests, u.MaxIngests)
	set(&c.config.RingBudgetMB, u.RingBudgetMB)
	set(&c.config.MaxSessions, u.MaxSessions)
	set(&c.config.TranscodeSharePct, u.TranscodeSharePct)
	set(&c.config.AlertAfterMinutes, u.AlertAfterMinutes)
	if u.AlertUsedOnly != nil {
		c.config.AlertUsedOnly = *u.AlertUsedOnly
	}
	return c.config, nil
}
