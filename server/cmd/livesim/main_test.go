//go:build livetest

package main

import (
	"bytes"
	"context"
	"io"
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
	if err := run(t.Context(), []string{"-synthetic=false", "-write-corpora", dir}, io.Discard); err == nil {
		t.Error("no channel accepted")
	}
}
