package main

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/config"
)

// startEnv points run at temporary directories and a free port, so a test never touches /config
// or binds 8096 or 8097. Every SLOUCHCAT_* variable of the developer's or the CI's environment is
// unset first, so none of them decides a test.
func startEnv(t *testing.T) (configDir string) {
	t.Helper()
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, config.EnvPrefix) {
			t.Setenv(name, "") // restores the value after the test
			if err := os.Unsetenv(name); err != nil {
				t.Fatal(err)
			}
		}
	}
	configDir = filepath.Join(t.TempDir(), "config")
	if err := os.Mkdir(configDir, 0o750); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SLOUCHCAT_CONFIG_DIR", configDir)
	t.Setenv("SLOUCHCAT_CACHE_DIR", filepath.Join(t.TempDir(), "cache"))
	t.Setenv("SLOUCHCAT_RADIO_DIR", filepath.Join(t.TempDir(), "radio"))
	t.Setenv("SLOUCHCAT_LISTEN", "127.0.0.1:0")
	return configDir
}

// runQuickly runs the server and fails the test when it does not return within a few seconds.
func runQuickly(t *testing.T, args ...string) int {
	t.Helper()
	done := make(chan int, 1)
	go func() { done <- run(args) }()
	select {
	case code := <-done:
		return code
	case <-time.After(10 * time.Second):
		t.Fatal("run did not return: the server started")
		return 0
	}
}

// runCapturingStderr is runQuickly with the standard error of the process captured.
func runCapturingStderr(t *testing.T, args ...string) (int, string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stderr
	os.Stderr = w
	defer func() { os.Stderr = saved }()
	read := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		read <- string(b)
	}()
	code := runQuickly(t, args...)
	_ = w.Close()
	return code, <-read
}

// onlyMarker fails the test when the config directory holds anything but the marker.
func onlyMarker(t *testing.T, configDir string) {
	t.Helper()
	entries, err := os.ReadDir(configDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != config.SandboxMarkerFile {
			t.Errorf("the refused start left %s in the config directory", e.Name())
		}
	}
}

// A copy carries the marker; without SLOUCHCAT_SANDBOX=on the server refuses to start before it
// opens or creates the database (concept 29 section 8).
func TestServeRefusesCopyWithoutSandbox(t *testing.T) {
	configDir := startEnv(t)
	if err := os.WriteFile(filepath.Join(configDir, config.SandboxMarkerFile), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if code := runQuickly(t, "serve"); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	onlyMarker(t, configDir)
}

// The ratchet: a start in sandbox mode leaves the marker in the config directory, so the next start
// without SLOUCHCAT_SANDBOX=on returns 2 and opens no database. The first start ends early (its
// cache directory cannot be made), after the sandbox check and before the database.
func TestSandboxServeLeavesMarker(t *testing.T) {
	configDir := startEnv(t)
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SLOUCHCAT_CACHE_DIR", filepath.Join(blocker, "cache"))
	t.Setenv("SLOUCHCAT_SANDBOX", "on")
	if code := runQuickly(t, "serve"); code != 1 {
		t.Fatalf("start in sandbox mode: exit %d, want 1 (the cache directory)", code)
	}
	fi, err := os.Lstat(filepath.Join(configDir, config.SandboxMarkerFile))
	if err != nil {
		t.Fatalf("no marker after a start in sandbox mode: %v", err)
	}
	if !fi.Mode().IsRegular() || fi.Size() != 0 || fi.Mode().Perm() != 0o600 {
		t.Errorf("marker %v, size %d; want an empty file of mode 0600", fi.Mode(), fi.Size())
	}
	onlyMarker(t, configDir)

	t.Setenv("SLOUCHCAT_CACHE_DIR", filepath.Join(t.TempDir(), "cache"))
	t.Setenv("SLOUCHCAT_SANDBOX", "")
	if code := runQuickly(t, "serve"); code != 2 {
		t.Fatalf("start without sandbox mode after one with it: exit %d, want 2", code)
	}
	onlyMarker(t, configDir)
}

// The other commands write no marker: healthcheck and dump never run in sandbox mode's place.
func TestSandboxOnlyServeWritesMarker(t *testing.T) {
	configDir := startEnv(t)
	t.Setenv("SLOUCHCAT_SANDBOX", "on")
	t.Setenv("SLOUCHCAT_LISTEN", "127.0.0.1:1") // nothing listens there: the probe fails at once
	if code := runQuickly(t, "healthcheck"); code != 1 {
		t.Errorf("healthcheck: exit %d, want 1", code)
	}
	if _, err := os.Lstat(filepath.Join(configDir, config.SandboxMarkerFile)); !os.IsNotExist(err) {
		t.Errorf("healthcheck left a marker (%v)", err)
	}
}

// A config directory that does not take the marker keeps the server from starting in sandbox mode.
func TestSandboxServeRefusesUnwritableConfig(t *testing.T) {
	configDir := startEnv(t)
	if err := os.Chmod(configDir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(configDir, 0o700) })
	t.Setenv("SLOUCHCAT_SANDBOX", "on")
	if code := runQuickly(t, "serve"); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	entries, err := os.ReadDir(configDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("the refused start left %d entries in the config directory", len(entries))
	}
}

// A typo never means off: SLOUCHCAT_SANDBOX=true is a configuration error, and it is that error
// which ends the start.
func TestServeRejectsInvalidSandboxValue(t *testing.T) {
	startEnv(t)
	t.Setenv("SLOUCHCAT_SANDBOX", "true")
	code, stderr := runCapturingStderr(t, "serve")
	if code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	if want := `SLOUCHCAT_SANDBOX "true": want on or off`; !strings.Contains(stderr, want) {
		t.Errorf("stderr %q, want the reason %q", stderr, want)
	}
}

func TestCheckSandbox(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	if !checkSandbox(config.Config{ConfigDir: dir}, log) || buf.Len() != 0 {
		t.Fatalf("no marker, sandbox off: refused or logged %q", buf.String())
	}
	if _, err := os.Lstat(filepath.Join(dir, config.SandboxMarkerFile)); !os.IsNotExist(err) {
		t.Fatalf("sandbox off: a marker was written (%v)", err)
	}
	if !checkSandbox(config.Config{ConfigDir: dir, Sandbox: true}, log) {
		t.Fatal("sandbox on: refused")
	}
	if line := buf.String(); !strings.Contains(line, "level=WARN") || !strings.Contains(line, "sandbox=on") {
		t.Errorf("sandbox on: log %q, want a WARN line with sandbox=on", line)
	}
	if _, err := os.Lstat(filepath.Join(dir, config.SandboxMarkerFile)); err != nil {
		t.Fatalf("sandbox on: no marker (%v)", err)
	}
	buf.Reset()
	if checkSandbox(config.Config{ConfigDir: dir}, log) {
		t.Fatal("marker, sandbox off: started")
	}
	if !strings.Contains(buf.String(), "level=ERROR") {
		t.Errorf("marker, sandbox off: log %q, want an ERROR line", buf.String())
	}
	if !checkSandbox(config.Config{ConfigDir: dir, Sandbox: true}, log) {
		t.Fatal("marker, sandbox on: refused")
	}
	// The marker cannot be made: refused with an ERROR line naming it, before the WARN line.
	locked := filepath.Join(t.TempDir(), "config")
	if err := os.Mkdir(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	buf.Reset()
	if checkSandbox(config.Config{ConfigDir: locked, Sandbox: true}, log) {
		t.Fatal("unwritable config directory, sandbox on: started")
	}
	if line := buf.String(); !strings.Contains(line, "level=ERROR") || !strings.Contains(line, filepath.Join(locked, config.SandboxMarkerFile)) ||
		strings.Contains(line, "level=WARN") {
		t.Errorf("unwritable config directory: log %q, want only an ERROR line naming the marker", line)
	}
}

// An explicit manifest address beside the candidate channel is honoured in development mode only,
// and only then serve warns (the updater companion refuses the combination).
func TestManifestOverridesCandidate(t *testing.T) {
	const own = "http://127.0.0.1:9/manifest.json"
	for _, c := range []struct {
		cfg  config.Config
		want bool
	}{
		{config.Config{Dev: true, UpdateChannel: config.UpdateChannelCandidate, UpdateManifestURL: own}, true},
		{config.Config{UpdateChannel: config.UpdateChannelCandidate, UpdateManifestURL: own}, false},
		{config.Config{Dev: true, UpdateChannel: config.UpdateChannelCandidate}, false},
		{config.Config{Dev: true, UpdateChannel: config.UpdateChannelCandidate, UpdateManifestURL: config.DefaultUpdateManifestURL}, false},
		{config.Config{Dev: true, UpdateChannel: config.UpdateChannelStable, UpdateManifestURL: own}, false},
	} {
		if got := manifestOverridesCandidate(c.cfg); got != c.want {
			t.Errorf("dev %v, channel %s, manifest %q: %v, want %v", c.cfg.Dev, c.cfg.UpdateChannel, c.cfg.UpdateManifestURL, got, c.want)
		}
	}
}
