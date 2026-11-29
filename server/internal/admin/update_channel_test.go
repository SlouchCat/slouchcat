package admin

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/config"
)

// recordingTransport answers every request with one manifest and records the requested URLs.
type recordingTransport struct {
	mu   sync.Mutex
	urls []string
	body string
}

func (rt *recordingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	rt.mu.Lock()
	rt.urls = append(rt.urls, r.URL.String())
	rt.mu.Unlock()
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(rt.body)), Request: r}, nil
}

// Concept 29 section 7: a server started with SLOUCHCAT_UPDATE_CHANNEL=candidate (no development
// mode) reads exactly the manifest of the candidate pointer and reports the channel; without the
// variable it reads latest and reports stable. Wired the way main wires the administration.
func TestUpdateCheckChannel(t *testing.T) {
	for _, c := range []struct {
		env              map[string]string
		wantURL, channel string
	}{
		{map[string]string{"SLOUCHCAT_UPDATE_CHANNEL": "candidate"}, "https://github.com/SlouchCat/slouchcat/releases/download/candidate/manifest.json", "candidate"},
		// Outside development mode an explicit address is ignored, also next to the channel.
		{map[string]string{"SLOUCHCAT_UPDATE_CHANNEL": "candidate", "SLOUCHCAT_UPDATE_MANIFEST_URL": "https://evil.test/m.json"},
			"https://github.com/SlouchCat/slouchcat/releases/download/candidate/manifest.json", "candidate"},
		{nil, "https://github.com/SlouchCat/slouchcat/releases/latest/download/manifest.json", "stable"},
	} {
		cfg, err := config.Load(nil, func(k string) string { return c.env[k] })
		if err != nil {
			t.Fatal(err)
		}
		f := newFixture(t)
		rt := &recordingTransport{body: `{"version":"1.45.0","url":"https://github.com/SlouchCat/slouchcat/releases/tag/v1.45.0"}`}
		f.svc.WithSystem(SystemSource{Version: "1.44.0"}).
			WithUpdateCheck(cfg.ManifestURL(), &http.Client{Transport: rt}).WithUpdateChannel(cfg.UpdateChannel)
		st, err := f.svc.CheckForUpdate(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(rt.urls) != 1 || rt.urls[0] != c.wantURL {
			t.Errorf("%v: requested %v, want exactly %s", c.env, rt.urls, c.wantURL)
		}
		if st.Channel != c.channel || st.LatestVersion != "1.45.0" || st.Error != "" {
			t.Errorf("%v: state channel %q latest %q error %q, want %s and 1.45.0", c.env, st.Channel, st.LatestVersion, st.Error, c.channel)
		}
	}
}

// Without WithUpdateChannel the state reports the stable channel; the channel is always set.
func TestUpdateStateChannelDefault(t *testing.T) {
	f := newFixture(t)
	st, err := f.svc.UpdateState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Channel != "stable" {
		t.Errorf("channel %q, want stable", st.Channel)
	}
}
