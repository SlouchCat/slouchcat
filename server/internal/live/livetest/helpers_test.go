//go:build livetest

package livetest

import (
	"bufio"
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// startSim starts a simulator with the given channels (name -> synthetic options) at speed.
func startSim(t *testing.T, speed float64, chans map[string]SynthOptions) *Sim {
	t.Helper()
	s, err := Start(Options{Speed: speed, TLSAddr: "127.0.0.1:0", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	for _, name := range slices.Sorted(maps.Keys(chans)) {
		l, err := ParseLoop(name, Synthetic(chans[name]))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AddChannel(Channel{Name: name, Loop: l}); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// client never reuses connections and follows no redirects.
func client() *http.Client {
	return &http.Client{
		Transport:     &http.Transport{DisableKeepAlives: true, DisableCompression: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// reply is what get keeps of a response (the body is read and closed).
type reply struct {
	StatusCode int
	Header     http.Header
}

func get(t *testing.T, url string) (reply, []byte) {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	resp, err := client().Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("GET %s body: %v", url, err)
	}
	return reply{resp.StatusCode, resp.Header}, b
}

// stream reads an endless stream for d (real time) and returns the status and what arrived.
func stream(t *testing.T, url string, d time.Duration) (int, []byte, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), d)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	resp, err := client().Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if errors.Is(err, context.DeadlineExceeded) {
		err = nil
	}
	return resp.StatusCode, b, err
}

// tsScan summarises a transport stream.
type tsScan struct {
	packets   int
	badSync   int
	byPID     map[uint16]int
	ccErrors  int
	pcrs      []int64 // PCR base, 90 kHz, in order
	types     [][]ES  // PMT stream lists in order of change
	disc      int     // packets with the discontinuity indicator
	firstPIDs []uint16
}

func scanTS(b []byte) tsScan {
	sc := tsScan{byPID: map[uint16]int{}}
	cc := map[uint16]byte{}
	for i := 0; i+PacketSize <= len(b); i += PacketSize {
		p := b[i : i+PacketSize]
		sc.packets++
		if p[0] != 0x47 {
			sc.badSync++
			continue
		}
		pid := packetPID(p)
		sc.byPID[pid]++
		if len(sc.firstPIDs) < 4 {
			sc.firstPIDs = append(sc.firstPIDs, pid)
		}
		if pid != PIDNull && p[3]&0x10 != 0 {
			if prev, ok := cc[pid]; ok && (prev+1)&0x0F != p[3]&0x0F && (!hasAdaptation(p) || p[5]&0x80 == 0) {
				sc.ccErrors++
			}
			cc[pid] = p[3] & 0x0F
		}
		if hasAdaptation(p) && p[5]&0x80 != 0 {
			sc.disc++
		}
		if pcr, ok := packetPCR(p); ok {
			sc.pcrs = append(sc.pcrs, pcr/300)
		}
		if pid == SynthPMTPID && p[1]&0x40 != 0 {
			if _, es, ok := parsePMT(packetPayload(p)); ok {
				if n := len(sc.types); n == 0 || !sameES(sc.types[n-1], es) {
					sc.types = append(sc.types, es)
				}
			}
		}
	}
	return sc
}

func sameES(a, b []ES) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// playlist parses a media playlist into its tags and segment URIs.
type playlist struct {
	target, seq int
	uris        []string
	durations   []string
	disc        int
	text        string
}

func parsePlaylist(t *testing.T, text string) playlist {
	t.Helper()
	pl := playlist{text: text}
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		l := sc.Text()
		switch {
		case strings.HasPrefix(l, "#EXT-X-TARGETDURATION:"):
			pl.target = atoi(t, strings.TrimPrefix(l, "#EXT-X-TARGETDURATION:"))
		case strings.HasPrefix(l, "#EXT-X-MEDIA-SEQUENCE:"):
			pl.seq = atoi(t, strings.TrimPrefix(l, "#EXT-X-MEDIA-SEQUENCE:"))
		case strings.HasPrefix(l, "#EXTINF:"):
			pl.durations = append(pl.durations, strings.TrimSuffix(strings.TrimPrefix(l, "#EXTINF:"), ","))
		case l == "#EXT-X-DISCONTINUITY":
			pl.disc++
		case l != "" && !strings.HasPrefix(l, "#"):
			pl.uris = append(pl.uris, l)
		}
	}
	return pl
}

func atoi(t *testing.T, s string) int {
	t.Helper()
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			t.Fatalf("not a number: %q", s)
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// eventually polls cond for up to 3 s.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for range 300 {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}
