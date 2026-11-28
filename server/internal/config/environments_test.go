package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Concept 29 section 7: the channel is a choice between two fixed manifests; any other value keeps
// the server from starting.
func TestUpdateChannel(t *testing.T) {
	for _, c := range []struct {
		value, want, manifest string
		wantErr               bool
	}{
		{"", UpdateChannelStable, DefaultUpdateManifestURL, false},
		{"stable", UpdateChannelStable, DefaultUpdateManifestURL, false},
		{"candidate", UpdateChannelCandidate, CandidateUpdateManifestURL, false},
		{"Candidate", "", "", true},
		{" candidate", "", "", true},
		{"beta", "", "", true},
		{"https://example.test/manifest.json", "", "", true},
	} {
		cfg, err := Load(nil, envMap(map[string]string{"SLOUCHCAT_UPDATE_CHANNEL": c.value}))
		if c.wantErr {
			if err == nil || !strings.Contains(err.Error(), "SLOUCHCAT_UPDATE_CHANNEL") {
				t.Errorf("%q: err %v, want an error naming SLOUCHCAT_UPDATE_CHANNEL", c.value, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%q: %v", c.value, err)
		}
		if cfg.UpdateChannel != c.want || cfg.ManifestURL() != c.manifest {
			t.Errorf("%q: channel %q manifest %q, want %q and %q", c.value, cfg.UpdateChannel, cfg.ManifestURL(), c.want, c.manifest)
		}
		if got, err := ParseUpdateChannel(c.value); err != nil || got != c.want {
			t.Errorf("ParseUpdateChannel(%q) = %q, %v", c.value, got, err)
		}
	}
	if ChannelManifestURL(UpdateChannelStable) != DefaultUpdateManifestURL || ChannelManifestURL(UpdateChannelCandidate) != CandidateUpdateManifestURL {
		t.Error("ChannelManifestURL does not map the two channels to their fixed manifests")
	}
}

// An explicit manifest address wins in development mode only (mocks and the e2e suite); outside it
// the channel decides.
func TestManifestURLChannelAndDevMode(t *testing.T) {
	const mock = "http://127.0.0.1:9/manifest.json"
	for _, c := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{"stable", nil, DefaultUpdateManifestURL},
		{"candidate", map[string]string{"SLOUCHCAT_UPDATE_CHANNEL": "candidate"}, CandidateUpdateManifestURL},
		{"dev with explicit address", map[string]string{"SLOUCHCAT_DEV": "true", "SLOUCHCAT_UPDATE_MANIFEST_URL": mock}, mock},
		{"dev candidate with explicit address", map[string]string{"SLOUCHCAT_DEV": "true", "SLOUCHCAT_UPDATE_CHANNEL": "candidate", "SLOUCHCAT_UPDATE_MANIFEST_URL": mock}, mock},
		{"dev candidate without address", map[string]string{"SLOUCHCAT_DEV": "true", "SLOUCHCAT_UPDATE_CHANNEL": "candidate"}, CandidateUpdateManifestURL},
		{"dev candidate with the default address", map[string]string{"SLOUCHCAT_DEV": "true", "SLOUCHCAT_UPDATE_CHANNEL": "candidate", "SLOUCHCAT_UPDATE_MANIFEST_URL": DefaultUpdateManifestURL}, CandidateUpdateManifestURL},
		{"not dev with explicit address", map[string]string{"SLOUCHCAT_UPDATE_MANIFEST_URL": mock}, DefaultUpdateManifestURL},
		{"not dev candidate with explicit address", map[string]string{"SLOUCHCAT_UPDATE_CHANNEL": "candidate", "SLOUCHCAT_UPDATE_MANIFEST_URL": mock}, CandidateUpdateManifestURL},
	} {
		cfg, err := Load(nil, envMap(c.env))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := cfg.ManifestURL(); got != c.want {
			t.Errorf("%s: manifest %q, want %q", c.name, got, c.want)
		}
	}
}

// Concept 29 section 8: exactly on or off (or empty); every other spelling is a configuration error,
// so a typo never means off.
func TestSandboxValues(t *testing.T) {
	for value, want := range map[string]bool{"": false, "off": false, "on": true} {
		cfg, err := Load(nil, envMap(map[string]string{"SLOUCHCAT_SANDBOX": value}))
		if err != nil || cfg.Sandbox != want {
			t.Errorf("%q: sandbox %v, err %v; want %v", value, cfg.Sandbox, err, want)
		}
	}
	for _, value := range []string{"true", "1", "On", "ON", " on", "on ", "yes", "false", "0", "Off"} {
		_, err := Load(nil, envMap(map[string]string{"SLOUCHCAT_SANDBOX": value}))
		if err == nil || !strings.Contains(err.Error(), "SLOUCHCAT_SANDBOX") || !strings.Contains(err.Error(), `"`+value+`"`) {
			t.Errorf("%q: err %v, want an error naming the variable and quoting the value", value, err)
		}
	}
}

func TestInstanceName(t *testing.T) {
	for value, want := range map[string]string{
		"":                     "",
		"   ":                  "",
		"test":                 "test",
		"  dev  ":              "dev",
		"Testumgebung Zürich":  "Testumgebung Zürich",
		"12345678901234567890": "12345678901234567890",
		"äöüäöüäöüäöüäöüäöüäö":   "äöüäöüäöüäöüäöüäöüäö",
		" 12345678901234567890 ": "12345678901234567890",
	} {
		cfg, err := Load(nil, envMap(map[string]string{"SLOUCHCAT_INSTANCE_NAME": value}))
		if err != nil || cfg.InstanceName != want {
			t.Errorf("%q: name %q, err %v; want %q", value, cfg.InstanceName, err, want)
		}
	}
	for _, value := range []string{"123456789012345678901", "a\tb", "a\nb", "test\x00", "a\u200bb", "\xff\xfe"} {
		_, err := Load(nil, envMap(map[string]string{"SLOUCHCAT_INSTANCE_NAME": value}))
		if err == nil || !strings.Contains(err.Error(), "SLOUCHCAT_INSTANCE_NAME") {
			t.Errorf("%q: err %v, want an error naming SLOUCHCAT_INSTANCE_NAME", value, err)
		}
	}
}

func TestEnvironmentSettingsLogged(t *testing.T) {
	cfg, err := Load(nil, envMap(map[string]string{
		"SLOUCHCAT_UPDATE_CHANNEL": "candidate", "SLOUCHCAT_SANDBOX": "on", "SLOUCHCAT_INSTANCE_NAME": "test",
	}))
	if err != nil {
		t.Fatal(err)
	}
	logged := cfg.LogValue().String()
	for _, want := range []string{"update_channel=candidate", "sandbox=true", "instance_name=test"} {
		if !strings.Contains(logged, want) {
			t.Errorf("LogValue lacks %s: %s", want, logged)
		}
	}
}

// The marker of a copy: with it the server starts only in sandbox mode, whatever kind of file it is.
func TestCheckSandboxMarker(t *testing.T) {
	setups := map[string]func(t *testing.T, path string){
		"absent": func(*testing.T, string) {},
		"file": func(t *testing.T, path string) {
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"directory": func(t *testing.T, path string) {
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
		},
		"dangling symlink": func(t *testing.T, path string) {
			if err := os.Symlink(filepath.Join(filepath.Dir(path), "missing"), path); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, setup := range setups {
		for _, sandbox := range []bool{false, true} {
			dir := t.TempDir()
			marker := filepath.Join(dir, SandboxMarkerFile)
			setup(t, marker)
			err := Config{ConfigDir: dir, Sandbox: sandbox}.CheckSandboxMarker()
			wantErr := name != "absent" && !sandbox
			if wantErr {
				if err == nil || !strings.Contains(err.Error(), marker) || !strings.Contains(err.Error(), "SLOUCHCAT_SANDBOX=on") {
					t.Errorf("%s, sandbox %v: err %v, want an error naming %s and SLOUCHCAT_SANDBOX=on", name, sandbox, err, marker)
				}
			} else if err != nil {
				t.Errorf("%s, sandbox %v: %v", name, sandbox, err)
			}
		}
	}
}

// A marker that cannot be looked at keeps the server from starting (fail closed).
func TestCheckSandboxMarkerStatError(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "config")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// <file>/sandbox-required fails with ENOTDIR, not with "does not exist".
	if err := (Config{ConfigDir: blocker}).CheckSandboxMarker(); err == nil {
		t.Error("stat error: nil, want an error")
	}
}
