package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// composeFile is the part of a compose file this test reads: the environment map of each service.
type composeFile struct {
	Services map[string]struct {
		Environment map[string]string `yaml:"environment"`
	} `yaml:"services"`
}

func readCompose(t *testing.T, path string) composeFile {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var f composeFile
	if err := yaml.Unmarshal(raw, &f); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return f
}

// TestComposePassesEnvironmentSettings proves that the compose files pass the settings of concept 29
// stage 1 into the containers. A compose file is an allow list: a variable it does not name never
// reaches the container, whatever .env says.
func TestComposePassesEnvironmentSettings(t *testing.T) {
	settings := []string{"SLOUCHCAT_UPDATE_CHANNEL", "SLOUCHCAT_SANDBOX", "SLOUCHCAT_INSTANCE_NAME"}

	// Every file below is named in full: the map of affected CI jobs reads these paths
	// (.github/scripts/affected-jobs.test.sh), and a join on the folder alone would stand for all
	// of deploy/, the relay images included.
	mainPath := filepath.Join("..", "..", "..", "deploy", "compose.yaml")
	server, ok := readCompose(t, mainPath).Services["slouchcat"]
	if !ok {
		t.Fatalf("%s: no service slouchcat", mainPath)
	}
	for _, name := range settings {
		want := "${" + name + ":-}"
		got, ok := server.Environment[name]
		if !ok {
			t.Errorf("%s: service slouchcat does not pass %s", mainPath, name)
		} else if got != want {
			t.Errorf("%s: service slouchcat passes %s as %q, want %q", mainPath, name, got, want)
		}
	}

	updaterPath := filepath.Join("..", "..", "..", "deploy", "compose.updater.yaml")
	updater, ok := readCompose(t, updaterPath).Services["updater"]
	if !ok {
		t.Fatalf("%s: no service updater", updaterPath)
	}
	const channel = "SLOUCHCAT_UPDATE_CHANNEL"
	if got, ok := updater.Environment[channel]; !ok {
		t.Errorf("%s: service updater does not pass %s", updaterPath, channel)
	} else if want := "${" + channel + ":-}"; got != want {
		t.Errorf("%s: service updater passes %s as %q, want %q", updaterPath, channel, got, want)
	}
	// Channel and manifest address together stop the companion (concept 29 section 7).
	if _, ok := updater.Environment["SLOUCHCAT_UPDATE_MANIFEST_URL"]; ok {
		t.Errorf("%s: service updater passes SLOUCHCAT_UPDATE_MANIFEST_URL; together with %s it would not start",
			updaterPath, channel)
	}

	envPath := filepath.Join("..", "..", "..", "deploy", ".env.example")
	raw, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatalf("read %s: %v", envPath, err)
	}
	for _, name := range settings {
		if !strings.Contains(string(raw), "#"+name+"=") {
			t.Errorf("%s: does not name %s (as a commented-out #%s= entry)", envPath, name, name)
		}
	}
}

// TestComposePassesLivePauseDir proves that deploy/compose.yaml passes the pause folder of live TV
// (concept 31 package 11, D10) empty by default, so the server's default <cache>/live-pause holds,
// and that .env.example names it. The tmpfs for a pause in RAM stays an example: no mount of the
// default folder.
func TestComposePassesLivePauseDir(t *testing.T) {
	const name = "SLOUCHCAT_LIVE_PAUSE_DIR"
	mainPath := filepath.Join("..", "..", "..", "deploy", "compose.yaml")
	server, ok := readCompose(t, mainPath).Services["slouchcat"]
	if !ok {
		t.Fatalf("%s: no service slouchcat", mainPath)
	}
	if got, want := server.Environment[name], "${"+name+":-}"; got != want {
		t.Errorf("%s: service slouchcat passes %s as %q, want %q", mainPath, name, got, want)
	}
	raw, err := os.ReadFile(mainPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if l := strings.TrimSpace(line); strings.Contains(l, "live-pause:size=") && !strings.HasPrefix(l, "#") {
			t.Errorf("%s: the tmpfs for the pause is mounted, want only the commented example: %s", mainPath, l)
		}
	}
	envPath := filepath.Join("..", "..", "..", "deploy", ".env.example")
	env, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(env), "#"+name+"=") {
		t.Errorf("%s: does not name %s (as a commented-out #%s= entry)", envPath, name, name)
	}
}
