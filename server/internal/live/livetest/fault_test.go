//go:build livetest

package livetest

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestFaultStatusCodes(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {}})
	for _, code := range []int{401, 403, 429, 500, 502, 503} {
		_ = s.SetFault("a", Fault{Status: code})
		for _, path := range []string{"/ts/a", "/hls/a/index.m3u8"} {
			if r, _ := get(t, s.URL(path)); r.StatusCode != code {
				t.Errorf("%s with status %d: got %d", path, code, r.StatusCode)
			}
		}
	}
	if st := s.Stats("/ts/a"); st.Rejected != 6 || st.Requests != 6 {
		t.Errorf("stats %+v, want 6 rejected of 6", st)
	}
}

// Abort closes before the first byte; Timeout never answers.
func TestFaultAbortAndTimeout(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {}})
	_ = s.SetFault("a", Fault{Abort: true})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, s.URL("/ts/a"), nil)
	if resp, err := client().Do(req); err == nil {
		resp.Body.Close()
		t.Fatalf("abort answered %d", resp.StatusCode)
	}
	_ = s.SetFault("a", Fault{Timeout: true})
	c := &http.Client{Transport: &http.Transport{ResponseHeaderTimeout: 200 * time.Millisecond}}
	req, _ = http.NewRequestWithContext(t.Context(), http.MethodGet, s.URL("/ts/a"), nil)
	start := time.Now()
	resp, err := c.Do(req)
	if err == nil {
		resp.Body.Close()
		t.Fatalf("timeout answered %d", resp.StatusCode)
	}
	if time.Since(start) < 200*time.Millisecond {
		t.Errorf("gave up after %v", time.Since(start))
	}
	eventually(t, "the hung connection to close", func() bool { return s.Stats("/ts/a").Open == 0 })
}

// FirstByte delays the answer ("langer Anlauf"); HTML and ContentType change what comes back.
func TestFaultFirstByteHTMLContentType(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {}})
	_ = s.SetFault("a", Fault{FirstByte: 300 * time.Millisecond})
	start := time.Now()
	code, _, _ := stream(t, s.URL("/ts/a"), 500*time.Millisecond)
	if code != http.StatusOK {
		t.Fatalf("code %d", code)
	}
	if d := time.Since(start); d < 300*time.Millisecond {
		t.Errorf("answered after %v", d)
	}
	_ = s.SetFault("a", Fault{HTML: true})
	resp, b := get(t, s.URL("/ts/a"))
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") || !strings.Contains(string(b), "password") {
		t.Errorf("html fault: %q %.60s", resp.Header.Get("Content-Type"), b)
	}
	_ = s.SetFault("a", Fault{ContentType: "text/plain"})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, s.URL("/ts/a"), nil)
	labelled, err := client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	labelled.Body.Close()
	if labelled.Header.Get("Content-Type") != "text/plain" {
		t.Errorf("content type %q", labelled.Header.Get("Content-Type"))
	}
}

// openStream starts a stream and returns its body reader.
func openStream(t *testing.T, url string) io.ReadCloser {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	resp, err := client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp.Body
}

// pump reads a stream in one goroutine for the whole test; readFor collects what it delivers.
type pump chan []byte

func newPump(r io.Reader) pump {
	p := make(pump, 1024)
	go func() {
		defer close(p)
		for {
			b := make([]byte, 32<<10)
			n, err := r.Read(b)
			if n > 0 {
				p <- b[:n]
			}
			if err != nil {
				return
			}
		}
	}()
	return p
}

// readFor returns what arrives within d (less if the stream ends).
func (p pump) readFor(d time.Duration) []byte {
	var out []byte
	timer := time.NewTimer(d)
	defer timer.Stop()
	for {
		select {
		case b, ok := <-p:
			if !ok {
				return out
			}
			out = append(out, b...)
		case <-timer.C:
			return out
		}
	}
}

// Stall: the connection stays open, no bytes; afterwards the stream resumes.
func TestFaultStall(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {}})
	p := newPump(openStream(t, s.URL("/ts/a")))
	if b := p.readFor(200 * time.Millisecond); len(b) == 0 {
		t.Fatal("no data before the stall")
	}
	_ = s.SetFault("a", Fault{Stall: true})
	time.Sleep(50 * time.Millisecond)
	_ = p.readFor(50 * time.Millisecond) // what was in flight
	if b := p.readFor(300 * time.Millisecond); len(b) != 0 {
		t.Errorf("%d bytes during the stall", len(b))
	}
	if s.Stats("/ts/a").Open != 1 {
		t.Error("stalled connection is not open")
	}
	_ = s.SetFault("a", Fault{})
	if b := p.readFor(300 * time.Millisecond); len(b) == 0 {
		t.Error("no data after the stall")
	}
}

func TestFaultPacketFaults(t *testing.T) {
	s := startSim(t, 4, map[string]SynthOptions{"a": {}})
	run := func(f Fault) tsScan {
		_ = s.SetFault("a", f)
		_, b, err := stream(t, s.URL("/ts/a"), 300*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		return scanTS(b)
	}
	if sc := run(Fault{Freeze: true}); sc.packets == 0 || sc.byPID[PIDNull] != sc.packets || len(sc.pcrs) != 0 {
		t.Errorf("freeze: %d packets, %d null, %d PCRs", sc.packets, sc.byPID[PIDNull], len(sc.pcrs))
	}
	if sc := run(Fault{NoAudio: true}); sc.byPID[SynthAudioPID] != 0 || sc.byPID[SynthVideoPID] == 0 || len(sc.types) == 0 || len(sc.types[0]) != 2 {
		t.Errorf("no audio: audio %d video %d, PMT %v", sc.byPID[SynthAudioPID], sc.byPID[SynthVideoPID], sc.types)
	}
	if sc := run(Fault{LossEvery: 20}); sc.ccErrors == 0 {
		t.Error("loss: no continuity errors")
	}
	if sc := run(Fault{CorruptEvery: 20}); sc.badSync == 0 {
		t.Error("corrupt: no bad sync bytes")
	}
	normal := run(Fault{}).packets
	if slow := run(Fault{Rate: 0.25}).packets; slow*2 > normal {
		t.Errorf("rate 0.25: %d packets against %d", slow, normal)
	}
}

// CutAfter and Drop end streams; the counters see it.
func TestFaultCutAndDrop(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {}})
	_ = s.SetFault("a", Fault{CutAfter: 200 * time.Millisecond})
	start := time.Now()
	_, _, err := stream(t, s.URL("/ts/a"), 2*time.Second)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("cut after %v", d)
	}
	_ = s.SetFault("a", Fault{})
	body := openStream(t, s.URL("/ts/a"))
	eventually(t, "the stream to open", func() bool { return s.ChannelStats("a").Open == 1 })
	if n := s.Drop("a"); n != 1 {
		t.Errorf("dropped %d", n)
	}
	done := make(chan struct{})
	go func() { _, _ = io.Copy(io.Discard, body); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("dropped stream still sends")
	}
	eventually(t, "the counters", func() bool { st := s.ChannelStats("a"); return st.Open == 0 && st.Closed == 2 })
}

// Counters per path and channel, with the request headers.
func TestCounters(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {}})
	for i, p := range []string{"/ts/a/1.ts", "/ts/a/2.ts", "/ts/a/2.ts"} {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, s.URL(p), nil)
		req.Header.Set("User-Agent", "LivetestClient/1.0")
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		resp, err := client().Do(req.WithContext(ctx))
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
		cancel()
		// One request after the other: the simulator notices a hang-up a moment after the
		// client, and under load the next request could otherwise overlap the last one
		// (MaxOpen 2).
		eventually(t, "closed connections", func() bool { return s.ChannelStats("a").Closed == i+1 })
	}
	if st := s.Stats("/ts/a/2.ts"); st.Requests != 2 || st.Bytes == 0 || st.MaxOpen != 1 {
		t.Errorf("path stats %+v", st)
	}
	if st := s.ChannelStats("a"); st.Requests != 3 {
		t.Errorf("channel stats %+v", st)
	}
	rs := s.Requests("/ts/a/1.ts")
	if len(rs) != 1 || rs[0].Header.Get("User-Agent") != "LivetestClient/1.0" || rs[0].Method != http.MethodGet {
		t.Errorf("requests %+v", rs)
	}
	if tcp := s.TCP(); tcp.Accepted < 3 {
		t.Errorf("tcp %+v", tcp)
	}
	s.ResetStats()
	if st := s.Stats("/ts/a/2.ts"); st.Requests != 0 || len(s.Requests("/ts/a/1.ts")) != 0 {
		t.Errorf("after reset: %+v", st)
	}
}

// A raw client that never reads: the simulator still notices the hang-up.
func TestHangUpIsSeen(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {}})
	var d net.Dialer
	c, err := d.DialContext(t.Context(), "tcp", s.Addr())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(c, "GET /ts/a HTTP/1.1\r\nHost: x\r\n\r\n")
	eventually(t, "the stream to open", func() bool { return s.Stats("/ts/a").Open == 1 })
	_ = c.Close()
	eventually(t, "the stream to close", func() bool { return s.Stats("/ts/a").Open == 0 })
}
