package live

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/slouchcat/slouchcat/server/internal/logging"
)

// TestNotTSContent: a connection that ends as not_mpegts logs the class of what the source sent
// and how many bytes arrived, and no byte of the answer (K31-S-01, rule 10).
func TestNotTSContent(t *testing.T) {
	const marker = "MARK7f3a"
	big := "<!DOCTYPE html><html><body>" + marker + strings.Repeat(" Wartung", 10<<10) + "</body></html>"
	for _, tc := range []struct {
		name, body, content string
	}{
		{"empty", "", contentEmpty},
		{"playlist", "\xef\xbb\xbf\n#EXTM3U\n#EXTINF:-1," + marker + "\nhttp://198.51.100.7/" + marker + ".ts\n", contentHLSPlaylist},
		{"html", "  <!doctype HTML><title>" + marker + "</title>", contentHTML},
		{"html over the lock search", big, contentHTML},
		{"xml", "<?xml version=\"1.0\"?><error>" + marker + "</error>", contentXML},
		{"json", `{"error":"` + marker + `"}`, contentJSON},
		{"text", "Forbidden " + marker + " grüezi\n", contentText},
		{"binary", "\x00\x01\x02" + marker + "\xff\xfe", contentBinary},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var buf bytes.Buffer
				log := slog.New(logging.NewRedactingHandler(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
				open := func(context.Context) (io.ReadCloser, error) {
					return io.NopCloser(strings.NewReader(tc.body)), nil
				}
				ended := make(chan problem, 1)
				rc := newReception(open, log, newScrubber(scrubAddress).text, func(p problem) { ended <- p })
				rc.start()
				if p := <-ended; p != problemNotMPEGTS {
					t.Fatalf("problem %q", p)
				}
				var line struct {
					Msg      string `json:"msg"`
					Content  string `json:"content"`
					Received int64  `json:"received_bytes"`
				}
				found := false
				for l := range strings.Lines(buf.String()) {
					if err := json.Unmarshal([]byte(l), &line); err == nil && line.Msg == "live reception disturbed" {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("no line of the end:\n%s", buf.String())
				}
				if line.Content != tc.content || line.Received != int64(len(tc.body)) {
					t.Fatalf("content %q, %d bytes; want %q, %d", line.Content, line.Received, tc.content, len(tc.body))
				}
				if strings.Contains(buf.String(), marker) || strings.Contains(buf.String(), "Wartung") {
					t.Fatalf("bytes of the answer in the log:\n%s", buf.String())
				}
			})
		})
	}
}

// TestContentClassCut: a text cut inside a character at the end of the kept head is still text;
// an invalid sequence inside it is not.
func TestContentClassCut(t *testing.T) {
	head := []byte(strings.Repeat("a", contentHead-1) + "\xc3")
	if got := contentClass(head, 4096); got != contentText {
		t.Errorf("cut text: %q", got)
	}
	head[10] = 0xc3
	if got := contentClass(head, 4096); got != contentBinary {
		t.Errorf("invalid sequence: %q", got)
	}
}
