package live

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/logging"
)

// Made-up test credentials (K31-S-01: test data are invented).
const (
	scrubAddress = "http://user42:secretpw@tv.example.org:8080/live/user42/secretpw/7.ts?token=tok123&q=9"
	scrubOrigin  = "http://tv.example.org:8080"
)

var scrubSecrets = []string{"user42", "secretpw", "tok123", "/live/user42/secretpw/7.ts"}

// TestScrub is the table test of the scrubber (K31-S-01 b) with error texts as net/http, the
// dialer, TLS and a redirect write them.
func TestScrub(t *testing.T) {
	u, _ := url.Parse(scrubAddress)
	texts := []string{
		`Get "` + u.Redacted() + `": dial tcp 203.0.113.7:8080: connect: connection refused`,
		`Get "` + scrubAddress + `": net/http: TLS handshake timeout`,
		`Get "` + scrubAddress + `": tls: failed to verify certificate: x509: certificate is valid for cdn.example.net, not tv.example.org`,
		`Get "http://cdn.example.net/live/user42/secretpw/7.ts?token=tok123": stopped after 5 redirects`,
		`Get "` + url.QueryEscape(scrubAddress) + `": unexpected EOF`,
		`parse "` + scrubAddress + "\x7f" + `": net/url: invalid control character in URL`,
		"source answered HTTP 401 for user user42 with password secretpw",
	}
	s := newScrubber(scrubAddress)
	for _, in := range texts {
		out := s.text(in)
		for _, secret := range scrubSecrets {
			if strings.Contains(out, secret) {
				t.Errorf("%q kept %q:\n%s", in, secret, out)
			}
		}
	}
	if got := s.text(`Get "` + scrubAddress + `": EOF`); got != `Get "`+scrubOrigin+`": EOF` {
		t.Errorf("full address: %q", got)
	}
	if got := s.text("source answered HTTP 502"); got != "source answered HTTP 502" {
		t.Errorf("harmless text changed: %q", got)
	}
}

// TestScrubLogAndState: the log of a reception and the state the administration reads carry no
// credential of the address, whatever the error text holds (K31-S-01).
func TestScrubLogAndState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var buf bytes.Buffer
		log := slog.New(logging.NewRedactingHandler(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
		fail := func(context.Context) (io.ReadCloser, error) {
			return nil, fmt.Errorf("Get %q: %w", scrubAddress, source.ErrAuthRejected)
		}
		ended := make(chan problem, 1)
		rc := newReception(fail, log, newScrubber(scrubAddress).text, func(p problem) { ended <- p })
		v, ok := rc.attach() // before the start: this source fails at once, and an ended reception takes no viewer
		if !ok {
			t.Fatal("a prepared reception took no viewer")
		}
		rc.start()
		err := v.waitStart(context.Background())
		v.close()
		if !errors.Is(err, source.ErrAuthRejected) {
			t.Fatalf("WaitStart: %v", err)
		}
		p := <-ended
		st, sp := rc.status()
		state := fmt.Sprint(st, sp, p)
		if buf.Len() == 0 {
			t.Fatal("nothing logged")
		}
		for _, secret := range append(scrubSecrets, "secretpw@") {
			if strings.Contains(buf.String(), secret) || strings.Contains(state, secret) {
				t.Fatalf("%q in the log or state:\n%s\n%s", secret, buf.String(), state)
			}
		}
		if !strings.Contains(buf.String(), scrubOrigin) {
			t.Fatalf("the log should name the origin:\n%s", buf.String())
		}
	})
}

// TestScrubWholeTokens (review finding 10): secrets are replaced only as whole tokens, a short user
// name only inside a URL, and a lower-case path segment that holds no credential stays readable.
func TestScrubWholeTokens(t *testing.T) {
	short := newScrubber("http://a:pw-FAKE-9@tv.example.org/live/stream/7.ts")
	if got := short.text("a source answered after a while"); got != "a source answered after a while" {
		t.Errorf("short user name replaced in plain text: %q", got)
	}
	if got := short.text(`Get "http://a@cdn.example.net/x": EOF`); strings.Contains(got, "a@") {
		t.Errorf("short user name kept inside a URL: %q", got)
	}
	plain := newScrubber("http://tv.example.org/hls/channel/index.m3u8")
	if got := plain.text("live: hls channel index broken"); got != "live: hls channel index broken" {
		t.Errorf("lower-case path segments replaced: %q", got)
	}
	xt := newScrubber("http://tv.example.org/live/alice/secret/7.ts")
	if got := xt.text("live: alice with secret, alicex"); got != "live: [redacted] with [redacted], alicex" {
		t.Errorf("Xtream credentials: %q", got)
	}
	word := newScrubber(scrubAddress)
	if got := word.text("user42x and xsecretpw stay, user42 goes"); got != "user42x and xsecretpw stay, [redacted] goes" {
		t.Errorf("not whole tokens: %q", got)
	}
}
