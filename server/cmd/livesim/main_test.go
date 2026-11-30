//go:build livetest

package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
)

// syncBuffer is a bytes.Buffer safe for the logger and the test at once.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestParseFlags(t *testing.T) {
	c, err := parse([]string{"-listen", "0.0.0.0:9000", "-media", "/m", "-speed", "2", "-segment", "6s", "-burst"})
	if err != nil {
		t.Fatal(err)
	}
	if c.listen != "0.0.0.0:9000" || c.media != "/m" || c.speed != 2 || c.segment != 6*time.Second || !c.burst || !c.synthetic {
		t.Errorf("config %+v", c)
	}
	if _, err := parse([]string{"stray"}); err == nil {
		t.Error("stray argument accepted")
	}
}

// The program loads the *.ts files of -media, adds the synthetic channels, serves them and the
// control API, and stops on cancel.
func TestRunServesMediaFolder(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "q-b.ts"), livetest.Synthetic(livetest.SynthOptions{}), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	out := &syncBuffer{}
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"-listen", "127.0.0.1:0", "-media", dir, "-dns-answers", "203.0.113.1,10.0.0.1"}, out)
	}()
	re := regexp.MustCompile(`msg=listening addr=(http://\S+)`)
	var base string
	for range 300 {
		if m := re.FindStringSubmatch(out.String()); m != nil {
			base = m[1]
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if base == "" {
		t.Fatalf("no listening line:\n%s", out)
	}
	if !strings.Contains(out.String(), "channels=q-b,syn-h264,syn-hevc,syn-mpeg2,syn-noaudio") || !strings.Contains(out.String(), "msg=\"dns listening\"") {
		t.Errorf("log:\n%s", out)
	}
	for _, path := range []string{"/hls/q-b/index.m3u8", "/_sim/channels", "/m3u/valid-100.m3u"} {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s: %d", path, resp.StatusCode)
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not stop")
	}
}

func TestWriteCorpora(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "m3u")
	if err := run(t.Context(), []string{"-write-corpora", dir, "-base", "http://127.0.0.1:8190"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, c := range []livetest.Corpus{livetest.CorpusValid100, livetest.CorpusHostile, livetest.CorpusEmpty} {
		b, err := os.ReadFile(filepath.Join(dir, string(c)+".m3u"))
		if err != nil {
			t.Fatal(err)
		}
		if c == livetest.CorpusValid100 && !strings.Contains(string(b), "http://127.0.0.1:8190/ts/syn-h264/1.ts") {
			t.Errorf("%s: %.200s", c, b)
		}
	}
	for _, g := range []livetest.Guide{livetest.GuideSmall, livetest.GuideGzipBomb, livetest.GuideZipTwo, livetest.GuideEmpty} {
		b, err := os.ReadFile(filepath.Join(dir, g.FileName()))
		if err != nil {
			t.Fatal(err)
		}
		if g == livetest.GuideSmall && !strings.Contains(string(b), `<icon src="http://127.0.0.1:8190/logo/1.png"/>`) {
			t.Errorf("%s: %.200s", g, b)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, livetest.GuideLarge.FileName())); err == nil {
		t.Error("the large guide was written as a file")
	}
	if err := run(t.Context(), []string{"-synthetic=false", "-write-corpora", dir}, io.Discard); err == nil {
		t.Error("no channel accepted")
	}
}

// -udp, -rtp and -multicast send the channel as UDP datagrams (stage H): plain TS, RTP and to a
// group on loopback with TTL 0; a group flag with a unicast address is refused.
func TestRunSendsUDP(t *testing.T) {
	plain, rtp := udpSink(t), udpSink(t)
	lo, err := net.InterfaceByName("lo")
	if err != nil {
		t.Fatal(err)
	}
	free := udpSink(t)
	port := free.LocalAddr().(*net.UDPAddr).Port
	_ = free.Close()
	group := &net.UDPAddr{IP: net.IPv4(239, 255, 79, 1), Port: port}
	mc, err := net.ListenMulticastUDP("udp4", lo, group)
	if err != nil {
		t.Fatal(err)
	}
	defer mc.Close()
	ctx, cancel := context.WithCancel(t.Context())
	out := &syncBuffer{}
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"-listen", "127.0.0.1:0", "-udp", plain.LocalAddr().String(), "-rtp", rtp.LocalAddr().String(),
			"-multicast", group.String(), "-udp-channel", "syn-hevc", "-udp-loss", "100"}, out)
	}()
	for name, c := range map[string]*net.UDPConn{"udp": plain, "rtp": rtp, "multicast": mc} {
		buf := make([]byte, 2048)
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		n, _, err := c.ReadFromUDP(buf)
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, out)
		}
		first := buf[0]
		if name == "rtp" {
			first = buf[12]
		}
		if first != 0x47 || n < 188 {
			t.Errorf("%s: datagram of %d bytes starting %#x", name, n, buf[0])
		}
	}
	if got := strings.Count(out.String(), "msg=\"udp sending\""); got != 3 || !strings.Contains(out.String(), "channel=syn-hevc") {
		t.Errorf("log:\n%s", out)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), []string{"-listen", "127.0.0.1:0", "-multicast", "127.0.0.1:5000"}, io.Discard); err == nil {
		t.Error("-multicast with a unicast address accepted")
	}
	if err := run(t.Context(), []string{"-listen", "127.0.0.1:0", "-udp", "nowhere"}, io.Discard); err == nil {
		t.Error("-udp without a port accepted")
	}
}

func udpSink(t *testing.T) *net.UDPConn {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}
