//go:build livetest

// Command livesim runs the live TV source simulator (internal/live/livetest) as a process of its
// own, for Playwright, device runs and acceptance tests on the dev instance (`task live:sim`). It
// plays every *.ts file of -media (made by `task testdata:live`) as a channel named after the
// file, adds synthetic channels so it works without them, and serves the control API below
// /_sim/. With -udp, -rtp and -multicast it also sends a channel as UDP datagrams (stage H; a
// group with TTL 0, so nothing leaves the machine). The XMLTV guides (stage 2) are below /epg/ and
// /xmltv.php. With -write-corpora it writes the M3U corpora and the XMLTV guides (all but the
// large one, which is only a stream) to a folder and exits.
//
// Test code behind the build tag livetest: never part of the release image.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/logging"
)

type config struct {
	listen, tlsListen, media, writeCorpora, base, dnsAnswers string
	speed                                                    float64
	segment                                                  time.Duration
	window                                                   int
	burst, synthetic                                         bool
	// UDP senders (stage H): destinations of plain UDP, RTP and a multicast group.
	udp, rtp, multicast, multicastIf, udpChannel string
	multicastRTP                                 bool
	udpLoss                                      int
}

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "livesim:", err)
		os.Exit(1)
	}
}

func parse(args []string) (config, error) {
	var c config
	fs := flag.NewFlagSet("livesim", flag.ContinueOnError)
	fs.StringVar(&c.listen, "listen", "127.0.0.1:8190", "HTTP listen address (0.0.0.0:8190 to serve a container on another host)")
	fs.StringVar(&c.tlsListen, "tls-listen", "", "HTTPS listen address with a self-signed certificate (empty: none)")
	fs.StringVar(&c.media, "media", "", "folder of *.ts loops (task testdata:live writes testdata/media/live)")
	fs.Float64Var(&c.speed, "speed", 1, "clock speed of the simulator")
	fs.DurationVar(&c.segment, "segment", 2*time.Second, "HLS segment length")
	fs.IntVar(&c.window, "window", 6, "segments per HLS playlist")
	fs.BoolVar(&c.burst, "burst", false, "HTTP-TS starts at the last keyframe and sends up to now at once")
	fs.BoolVar(&c.synthetic, "synthetic", true, "add the synthetic channels syn-h264, syn-hevc, syn-mpeg2 and syn-noaudio")
	fs.StringVar(&c.dnsAnswers, "dns-answers", "", "start the rebinding resolver on 127.0.0.1 with these comma-separated addresses")
	fs.StringVar(&c.writeCorpora, "write-corpora", "", "write every M3U corpus and XMLTV guide into this folder and exit")
	fs.StringVar(&c.base, "base", "http://127.0.0.1:8190", "simulator URL the written corpora point at")
	fs.StringVar(&c.udp, "udp", "", "send -udp-channel as plain UDP (MPEG-TS) to this address:port")
	fs.StringVar(&c.rtp, "rtp", "", "send -udp-channel as RTP (MPEG-TS, payload type 33) to this address:port")
	fs.StringVar(&c.multicast, "multicast", "", "send -udp-channel to this group:port with TTL 0 and loopback on")
	fs.StringVar(&c.multicastIf, "multicast-if", "lo", "outgoing interface of -multicast")
	fs.BoolVar(&c.multicastRTP, "multicast-rtp", false, "-multicast sends RTP instead of plain UDP")
	fs.StringVar(&c.udpChannel, "udp-channel", "", "channel of the UDP senders (default: the first)")
	fs.IntVar(&c.udpLoss, "udp-loss", 0, "the UDP senders leave out every n-th TS packet (RTP: datagram)")
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	if fs.NArg() > 0 {
		return c, fmt.Errorf("unexpected arguments %q", fs.Args())
	}
	return c, nil
}

// synthetics are the channels that need no file.
var synthetics = []struct {
	name string
	opts livetest.SynthOptions
}{
	{"syn-h264", livetest.SynthOptions{Duration: 12 * time.Second, GOP: 2 * time.Second}},
	{"syn-hevc", livetest.SynthOptions{Duration: 12 * time.Second, GOP: 2 * time.Second, Video: livetest.TypeHEVC, Audio: []byte{livetest.TypeEAC3}, Mark: 0x33}},
	{"syn-mpeg2", livetest.SynthOptions{Duration: 12 * time.Second, GOP: 500 * time.Millisecond, Video: livetest.TypeMPEG2Video, Audio: []byte{livetest.TypeMP2Audio}, Mark: 0x44}},
	{"syn-noaudio", livetest.SynthOptions{Duration: 12 * time.Second, GOP: 2 * time.Second, NoAudio: true, Mark: 0x55}},
}

// loops reads the channels: the files of dir in name order, then the synthetic ones.
func loops(dir string, synthetic bool) ([]*livetest.Loop, error) {
	var out []*livetest.Loop
	if dir != "" {
		files, err := filepath.Glob(filepath.Join(dir, "*.ts"))
		if err != nil {
			return nil, err
		}
		slices.Sort(files)
		for _, f := range files {
			b, err := os.ReadFile(f) //nolint:gosec // G304: a test tool reads the folder it is given
			if err != nil {
				return nil, err
			}
			l, err := livetest.ParseLoop(strings.TrimSuffix(filepath.Base(f), ".ts"), b)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", f, err)
			}
			out = append(out, l)
		}
	}
	if synthetic {
		for _, s := range synthetics {
			l, err := livetest.ParseLoop(s.name, livetest.Synthetic(s.opts))
			if err != nil {
				return nil, err
			}
			out = append(out, l)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no channel: no *.ts in -media and -synthetic=false")
	}
	return out, nil
}

func writeCorpora(dir, base string, channels []string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	for _, c := range livetest.Corpora {
		f, err := os.Create(filepath.Join(dir, string(c)+".m3u")) //nolint:gosec // G304: the folder the caller names
		if err != nil {
			return err
		}
		err = livetest.WriteCorpus(f, c, base, channels)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
	for _, g := range livetest.Guides {
		if g == livetest.GuideLarge {
			continue // a stream of over 1 GB, never a file (17 2.3)
		}
		f, err := os.Create(filepath.Join(dir, g.FileName())) //nolint:gosec // G304: the folder the caller names
		if err != nil {
			return err
		}
		err = livetest.WriteGuide(f, g, livetest.GuideOptions{URL: base})
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func run(ctx context.Context, args []string, out io.Writer) error {
	c, err := parse(args)
	if err != nil {
		return err
	}
	log, err := logging.New(out, logging.FormatText, slog.LevelInfo)
	if err != nil {
		return err
	}
	ls, err := loops(c.media, c.synthetic)
	if err != nil {
		return err
	}
	if c.writeCorpora != "" {
		var names []string
		for _, l := range ls {
			names = append(names, l.Name)
		}
		if err := writeCorpora(c.writeCorpora, c.base, names); err != nil {
			return err
		}
		log.Info("corpora written", "dir", c.writeCorpora, "count", len(livetest.Corpora), "guides", len(livetest.Guides)-1)
		return nil
	}
	sim, err := livetest.Start(livetest.Options{Addr: c.listen, TLSAddr: c.tlsListen, Speed: c.speed, Control: true})
	if err != nil {
		return err
	}
	defer sim.Close()
	for _, l := range ls {
		if err := sim.AddChannel(livetest.Channel{Name: l.Name, Loop: l, Burst: c.burst, Segment: c.segment, Window: c.window}); err != nil {
			return err
		}
	}
	senders, err := startUDP(sim, c, ls[0].Name, log)
	if err != nil {
		return err
	}
	defer func() {
		for _, u := range senders {
			u.Close()
		}
	}()
	if c.dnsAnswers != "" {
		var addrs []netip.Addr
		for _, a := range strings.Split(c.dnsAnswers, ",") {
			ip, err := netip.ParseAddr(strings.TrimSpace(a))
			if err != nil {
				return fmt.Errorf("-dns-answers: %w", err)
			}
			addrs = append(addrs, ip)
		}
		d, err := livetest.StartDNS(addrs...)
		if err != nil {
			return err
		}
		defer d.Close()
		log.Info("dns listening", "addr", d.Addr())
	}
	log.Info("listening", "addr", sim.URL(""), "tls", sim.TLSURL(""), "channels", strings.Join(sim.Channels(), ","))
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	log.Info("stopping")
	return nil
}

// startUDP starts the senders of -udp, -rtp and -multicast (stage H).
func startUDP(sim *livetest.Sim, c config, first string, log *slog.Logger) ([]*livetest.UDPSender, error) {
	channel := c.udpChannel
	if channel == "" {
		channel = first
	}
	var out []*livetest.UDPSender
	for _, d := range []struct {
		flag, to, ifc string
		rtp           bool
	}{{"-udp", c.udp, "", false}, {"-rtp", c.rtp, "", true}, {"-multicast", c.multicast, c.multicastIf, c.multicastRTP}} {
		if d.to == "" {
			continue
		}
		ap, err := netip.ParseAddrPort(d.to)
		if err == nil && d.flag == "-multicast" && !ap.Addr().IsMulticast() {
			err = errors.New("not a multicast group")
		}
		if err != nil {
			for _, u := range out {
				u.Close()
			}
			return nil, fmt.Errorf("%s: %w", d.flag, err)
		}
		u, err := sim.StartUDP(livetest.UDPOptions{Channel: channel, To: ap, Interface: d.ifc, RTP: d.rtp})
		if err != nil {
			for _, u := range out {
				u.Close()
			}
			return nil, fmt.Errorf("%s: %w", d.flag, err)
		}
		u.SetLoss(c.udpLoss)
		out = append(out, u)
		log.Info("udp sending", "flag", d.flag, "to", ap.String(), "from", u.Addr().String(), "channel", channel, "rtp", d.rtp)
	}
	return out, nil
}
