package catalog

import (
	"context"
	"net/netip"
	"net/url"
	"slices"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// «Quelle testen» for a single stream and «Senderquelle testen» (LA-03 step 3, LA-06, LA-13):
// one receive through a live/ingest client of its own (guarded dialer, secrets only to the fixed
// origins) into a small hub of its own, at most 15 s; then the contained ffprobe of transcode
// reads the ring through a pipe (T-14). Without containment the answer has what Go read from the
// tables and the parameter sets. The test is no viewer: it holds no ingest of a channel and ends
// its connection before it answers (AK-L-036: accepted == 1, then closed).

const (
	probeDeadline = 15 * time.Second
	probeRing     = 8 << 20
	probeBytes    = 2 << 20
)

// RingProber is the probe of transcode (transcode.Live).
type RingProber interface {
	Available() bool
	Probe(ctx context.Context, data []byte) (transcode.LiveProbe, error)
}

// StreamProber is the Prober of the server.
type StreamProber struct {
	// Ring may be nil: then the answer has only what Go read from the stream.
	Ring RingProber
	// client makes the ingest client (a seam for the tests; nil: ingest.NewClient).
	client func() *ingest.Client
}

// NewStreamProber returns the prober with the probe of transcode (nil allowed).
func NewStreamProber(ring RingProber) *StreamProber { return &StreamProber{Ring: ring} }

// Probe receives t once and reports reachability, times and the parameters of the stream. A
// failed receive is a LiveStreamTest with its stable code, not an error. The connections use the
// rules of the source (t.Rules): a stream in the home network is reached only at a fixed target.
// A udp or rtp entry is checked against the targets first (12 4.10: a group or sender that is
// no confirmed target is local_not_allowed, nothing is joined); a confirmed one is received by the
// UDP receiver of package ingest on the listening interface of the source.
func (p *StreamProber) Probe(ctx context.Context, t Target) (model.LiveStreamTest, error) {
	u, err := url.Parse(t.URL.Reveal())
	var tg ingest.Target
	switch {
	case t.UDP != nil || udpScheme(t.Scheme):
		if out, ok := probeUDP(t); !ok {
			return out, nil
		}
		if err != nil {
			return model.LiveStreamTest{Code: string(ingest.CodeInvalidTarget)}, nil
		}
		tg = ingest.Target{URL: u, Interface: t.ListenInterface}
	case err != nil || u.Host == "":
		return model.LiveStreamTest{Code: string(ingest.CodeInvalidTarget)}, nil
	default:
		tg = ingest.Target{URL: u, Origins: t.Origins, Secure: t.Secure, Header: t.Credentials.Header, UserAgent: t.Credentials.UserAgent}
		if t.SourceKind != kindXtream {
			tg.Username, tg.Password = t.Credentials.Username, t.Credentials.Password
		}
		if tg.UserAgent == "" {
			tg.UserAgent = t.ListUA
		}
	}
	newClient := p.client
	if newClient == nil {
		newClient = func() *ingest.Client { return ingest.NewClient(ingest.Config{Rules: t.Rules}) }
	}
	c := newClient()
	defer c.Close()
	h, err := hub.New(hub.Config{Bytes: probeRing})
	if err != nil {
		return model.LiveStreamTest{}, err
	}
	defer h.Close(nil)

	ctx, cancel := context.WithTimeout(ctx, probeDeadline)
	defer cancel()
	start := time.Now()
	var firstByte, running time.Duration
	runningCh := make(chan struct{})
	r, err := ingest.New(c, tg, ingest.Options{Events: ingest.Events{
		FirstByte: func() { firstByte = time.Since(start) },
		Running: func() {
			running = time.Since(start)
			close(runningCh)
		},
	}})
	if err != nil {
		return model.LiveStreamTest{Code: string(ingest.CodeOf(err))}, nil
	}
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx, h) }()
	var runErr error
	select {
	case runErr = <-done:
	case <-runningCh:
		// Two seconds more for the probe, at most until the deadline.
		select {
		case runErr = <-done:
		case <-time.After(2 * time.Second):
		case <-ctx.Done():
		}
		cancel()
		if runErr == nil {
			runErr = <-done
		}
	}
	out := model.LiveStreamTest{}
	if firstByte > 0 {
		out.Reachable = true
		out.ResponseMs = ptrInt(int(firstByte.Milliseconds()))
	}
	if running == 0 {
		code := ingest.CodeOf(runErr)
		if code == "" || code == ingest.CodeStopped {
			code = ingest.CodeTimeout
		}
		out.Code = string(code)
		return out, nil
	}
	out.FirstFrameMs = ptrInt(int(running.Milliseconds()))
	st := h.Stats()
	params := &model.LiveStreamParams{VideoCodec: st.Video.Codec, Width: st.Video.Width, Height: st.Video.Height,
		Interlaced: st.Video.Interlaced, BitrateKbps: int(st.Bitrate / 1000)}
	for _, s := range st.Program.Streams {
		switch s.Kind {
		case mpegts.KindVideo:
			if params.VideoCodec == "" {
				params.VideoCodec = s.Codec // the program table, when no parameter set was read
			}
		case mpegts.KindAudio:
			params.Audio = append(params.Audio, model.LiveAudioParams{Codec: s.Codec, Language: s.Language})
		case mpegts.KindSubtitle, mpegts.KindTeletext:
			params.Subtitles = append(params.Subtitles, s.Codec)
		}
	}
	if p.Ring != nil && p.Ring.Available() {
		p.ringProbe(context.WithoutCancel(ctx), h, params)
	}
	out.Params = params
	out.NoAudio = len(params.Audio) == 0
	if st.Scrambled || st.Program.ConditionalAccess {
		out.Code = string(ingest.CodeDRM)
	}
	return out, nil
}

// ringProbe adds what the contained ffprobe reads from the ring: frame rate, channels.
func (p *StreamProber) ringProbe(ctx context.Context, h *hub.Hub, params *model.LiveStreamParams) {
	buf := make([]byte, probeBytes)
	n, _ := h.ReadAt(0, buf)
	n -= n % mpegts.PacketSize
	if n <= 0 {
		return
	}
	pr, err := p.Ring.Probe(ctx, buf[:n])
	if err != nil {
		return
	}
	if v, ok := pr.Video(); ok {
		if params.VideoCodec == "" {
			params.VideoCodec = v.Codec
		}
		if params.Width == 0 {
			params.Width, params.Height = v.Width, v.Height
		}
		params.Interlaced = params.Interlaced || v.Interlaced
		if v.FrameRateDen > 0 {
			params.FPS = float64(v.FrameRateNum) / float64(v.FrameRateDen)
		}
	}
	i := 0
	for _, s := range pr.Streams {
		if s.Kind != "audio" {
			continue
		}
		if i < len(params.Audio) {
			params.Audio[i].Channels = s.Channels
			if params.Audio[i].Codec == "" {
				params.Audio[i].Codec = s.Codec
			}
		} else if !slices.ContainsFunc(params.Audio, func(a model.LiveAudioParams) bool { return a.Codec == s.Codec && a.Channels == s.Channels }) {
			params.Audio = append(params.Audio, model.LiveAudioParams{Codec: s.Codec, Channels: s.Channels})
		}
		i++
	}
}

// probeUDP checks a udp or rtp entry against the fixed targets of its source without a socket;
// ok false: the answer is out, nothing is received.
func probeUDP(t Target) (model.LiveStreamTest, bool) {
	if t.UDP == nil {
		return model.LiveStreamTest{Code: string(ingest.CodeInvalidTarget)}, false
	}
	g := netguard.NewGuard(t.Rules)
	var err error
	switch {
	case t.UDP.Group.IsValid():
		err = g.CheckGroup(netip.AddrPortFrom(t.UDP.Group, t.UDP.Port))
	case t.UDP.Sender.IsValid():
		if !inTargets(t.Rules.Targets, netguard.ProtoUDP, netip.AddrPortFrom(t.UDP.Sender, t.UDP.Port)) {
			err = netguard.ErrRefused
		}
	default:
		err = netguard.ErrRefused // a unicast stream from anyone: no target can allow it
	}
	if err != nil {
		return model.LiveStreamTest{Code: string(ingest.CodeLocalNotAllowed)}, false
	}
	return model.LiveStreamTest{}, true
}

func ptrInt(v int) *int { return &v }
