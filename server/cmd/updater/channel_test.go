package main

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/config"
	"github.com/slouchcat/slouchcat/server/internal/logging"
)

// Concept 29 section 7: the channel picks one of two fixed manifests; an invalid one, or a channel
// next to an explicit address, keeps the updater from starting.
func TestLoadConfigChannel(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct {
		channel, manifest      string
		wantChannel, wantURL   string
		wantErr, wantBothNamed bool
	}{
		{"", "", config.UpdateChannelStable, config.DefaultUpdateManifestURL, false, false},
		{"stable", "", config.UpdateChannelStable, config.DefaultUpdateManifestURL, false, false},
		{"candidate", "", config.UpdateChannelCandidate, config.CandidateUpdateManifestURL, false, false},
		{"", "https://mirror.test/m.json", config.UpdateChannelStable, "https://mirror.test/m.json", false, false},
		{"Candidate", "", "", "", true, false},
		{"beta", "", "", "", true, false},
		{"candidate", "https://mirror.test/m.json", "", "", true, true},
		{"stable", "https://mirror.test/m.json", "", "", true, true},
	} {
		env := map[string]string{"SLOUCHCAT_DEPLOY_DIR": dir, "SLOUCHCAT_UPDATE_CHANNEL": c.channel, "SLOUCHCAT_UPDATE_MANIFEST_URL": c.manifest}
		got, err := loadConfig(func(k string) string { return env[k] })
		if c.wantErr {
			if err == nil {
				t.Errorf("channel %q, address %q: accepted", c.channel, c.manifest)
			} else if c.wantBothNamed && (!strings.Contains(err.Error(), "SLOUCHCAT_UPDATE_CHANNEL") || !strings.Contains(err.Error(), "SLOUCHCAT_UPDATE_MANIFEST_URL")) {
				t.Errorf("channel %q, address %q: error %q does not name both variables", c.channel, c.manifest, err)
			}
			continue
		}
		if err != nil || got.channel != c.wantChannel || got.manifestURL != c.wantURL {
			t.Errorf("channel %q, address %q: channel %q manifest %q, err %v; want %q %q",
				c.channel, c.manifest, got.channel, got.manifestURL, err, c.wantChannel, c.wantURL)
		}
	}
}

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

// An updater started with SLOUCHCAT_UPDATE_CHANNEL=candidate reads exactly the manifest of the
// candidate pointer, the same one the server's update check reads (fake counterpart).
func TestCandidateChannelReadsCandidateManifest(t *testing.T) {
	h := newHarness(t)
	env := map[string]string{"SLOUCHCAT_DEPLOY_DIR": h.deploy, "SLOUCHCAT_UPDATE_CHANNEL": "candidate"}
	cfg, err := loadConfig(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	cfg.uid, cfg.gid = os.Getuid(), os.Getgid()
	log, err := logging.New(&bytes.Buffer{}, logging.FormatJSON, slog.LevelDebug)
	if err != nil {
		t.Fatal(err)
	}
	u, _, err := newUpdater(t.Context(), cfg, h.fake, log)
	if err != nil {
		t.Fatal(err)
	}
	rt := &recordingTransport{body: h.manifest}
	u.client.Transport = rt
	m, err := u.fetchManifest(t.Context())
	if err != nil {
		t.Fatalf("fetch manifest: %v", err)
	}
	if m.Version != "1.16.0" {
		t.Errorf("manifest version %q, want 1.16.0", m.Version)
	}
	if len(rt.urls) != 1 || rt.urls[0] != "https://github.com/SlouchCat/slouchcat/releases/download/candidate/manifest.json" {
		t.Errorf("requested %v, want exactly the candidate manifest", rt.urls)
	}
}
