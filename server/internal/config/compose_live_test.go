package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"
)

// The compose files of the live TV recordings (concept 28 stage 5, 04 14.8, 11 12, AK-L-281 part
// «Stoppfrist»): the server gets 30 s to close the parts of running recordings, and the optional
// file compose.live.yaml mounts the location «Aufnahmen» writable at /recordings.
func TestComposeLiveRecordings(t *testing.T) {
	type service struct {
		StopGracePeriod string   `yaml:"stop_grace_period"`
		Volumes         []string `yaml:"volumes"`
	}
	// Each file is named in full, so the CI's map of readings sees deploy/compose*.yaml and not
	// the whole of deploy/ (.github/scripts/affected-jobs.test.sh).
	read := func(path string) service {
		t.Helper()
		name := filepath.Base(path)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var f struct {
			Services map[string]service `yaml:"services"`
		}
		if err := yaml.Unmarshal(raw, &f); err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		s, ok := f.Services["slouchcat"]
		if !ok {
			t.Fatalf("%s: no service slouchcat", name)
		}
		return s
	}
	if got := read(filepath.Join("..", "..", "..", "deploy", "compose.yaml")).StopGracePeriod; got != "30s" {
		t.Errorf("compose.yaml: stop_grace_period %q, want 30s (04 14.8)", got)
	}
	if v := read(filepath.Join("..", "..", "..", "deploy", "compose.live.yaml")).Volumes; !slices.Equal(v, []string{"${RECORDINGS_DIR:?}:/recordings"}) {
		t.Errorf("compose.live.yaml: volumes %v, want the writable location at /recordings", v)
	}
}
