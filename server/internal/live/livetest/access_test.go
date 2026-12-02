//go:build livetest

package livetest

import (
	"io"
	"net/http"
	"testing"
	"time"
)

func status(t *testing.T, url string) int {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	resp, err := client().Do(req)
	if err != nil {
		return -1
	}
	resp.Body.Close()
	return resp.StatusCode
}

// Pattern A: one place; the next connection is refused while one is open, and with a release
// delay also shortly after it closed.
func TestAccessRejectNext(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {}, "b": {}})
	s.SetAccess("acc", Access{Mode: RejectNext, ReleaseDelay: 300 * time.Millisecond})
	_ = s.SetChannelAccess("a", "acc")
	_ = s.SetChannelAccess("b", "acc")
	first := openStream(t, s.URL("/ts/a"))
	if code := status(t, s.URL("/ts/b")); code != http.StatusForbidden {
		t.Errorf("second connection: %d, want 403", code)
	}
	first.Close()
	eventually(t, "the first stream to close", func() bool { return s.AccessStats("acc").Open == 0 })
	if code := status(t, s.URL("/ts/b")); code != http.StatusForbidden {
		t.Errorf("right after the close: %d, want 403 (release delay)", code)
	}
	time.Sleep(350 * time.Millisecond)
	second := openStream(t, s.URL("/ts/b"))
	second.Close()
	if st := s.AccessStats("acc"); st.Admitted != 2 || st.Rejected != 2 || st.MaxOpen != 1 {
		t.Errorf("access stats %+v", st)
	}
	// Another status, and a refusal by closing before the first byte. The server may free the
	// place of the second stream before or after the new rule: wait for it and its release delay.
	eventually(t, "the place to free", func() bool { return s.AccessStats("acc").Open == 0 })
	time.Sleep(350 * time.Millisecond)
	s.SetAccess("acc", Access{Mode: RejectNext, Code: http.StatusTooManyRequests})
	held := openStream(t, s.URL("/ts/a"))
	if code := status(t, s.URL("/ts/b")); code != http.StatusTooManyRequests {
		t.Errorf("code 429: got %d", code)
	}
	s.SetAccess("acc", Access{Mode: RejectNext, Code: -1})
	if code := status(t, s.URL("/ts/b")); code != -1 {
		t.Errorf("code -1: got %d, want the connection closed", code)
	}
	held.Close()
}

// Pattern B: the second connection is taken, the older one is cut.
func TestAccessDropOlder(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {}, "b": {}})
	s.SetAccess("acc", Access{Mode: DropOlder})
	_ = s.SetChannelAccess("a", "acc")
	_ = s.SetChannelAccess("b", "acc")
	older := openStream(t, s.URL("/ts/a"))
	done := make(chan struct{})
	go func() { _, _ = io.Copy(io.Discard, older); close(done) }()
	newer := openStream(t, s.URL("/ts/b"))
	defer newer.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the older stream was not cut")
	}
	if st := s.AccessStats("acc"); st.Evicted != 1 || st.Admitted != 2 {
		t.Errorf("access stats %+v", st)
	}
	if st := s.ChannelStats("a"); st.Evicted != 1 {
		t.Errorf("channel a stats %+v", st)
	}
	if b := newPump(newer).readFor(200 * time.Millisecond); len(b) == 0 {
		t.Error("the newer stream sends nothing")
	}
}

// Foreign use: every place is taken from outside, so even the first connection is refused.
func TestAccessForeignUse(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {}})
	s.SetAccess("acc", Access{Mode: RejectNext, Foreign: true, Code: http.StatusUnauthorized})
	_ = s.SetChannelAccess("a", "acc")
	if code := status(t, s.URL("/ts/a")); code != http.StatusUnauthorized {
		t.Errorf("foreign use: %d, want 401", code)
	}
	// HLS takes no place.
	if code := status(t, s.URL("/hls/a/index.m3u8")); code != http.StatusOK {
		t.Errorf("HLS under foreign use: %d", code)
	}
}
