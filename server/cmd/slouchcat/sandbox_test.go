package main

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/config"
)

// startEnv points run at temporary directories and a free port, so a test never touches /config
// or binds 8096 or 8097.
func startEnv(t *testing.T) (configDir string) {
	t.Helper()
	configDir = filepath.Join(t.TempDir(), "config")
	if err := os.Mkdir(configDir, 0o750); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SLOUCHCAT_CONFIG_DIR", configDir)
	t.Setenv("SLOUCHCAT_CACHE_DIR", filepath.Join(t.TempDir(), "cache"))
	t.Setenv("SLOUCHCAT_RADIO_DIR", filepath.Join(t.TempDir(), "radio"))
	t.Setenv("SLOUCHCAT_LISTEN", "127.0.0.1:0")
	t.Setenv("SLOUCHCAT_SANDBOX", "")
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

// A typo never means off: SLOUCHCAT_SANDBOX=true is a configuration error.
func TestServeRejectsInvalidSandboxValue(t *testing.T) {
	startEnv(t)
	t.Setenv("SLOUCHCAT_SANDBOX", "true")
	if code := runQuickly(t, "serve"); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
}

func TestCheckSandbox(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	if !checkSandbox(config.Config{ConfigDir: dir}, log) || buf.Len() != 0 {
		t.Fatalf("no marker, sandbox off: refused or logged %q", buf.String())
	}
	if !checkSandbox(config.Config{ConfigDir: dir, Sandbox: true}, log) {
		t.Fatal("sandbox on: refused")
	}
	if line := buf.String(); !strings.Contains(line, "level=WARN") || !strings.Contains(line, "sandbox=on") {
		t.Errorf("sandbox on: log %q, want a WARN line with sandbox=on", line)
	}
	if err := os.WriteFile(filepath.Join(dir, config.SandboxMarkerFile), nil, 0o600); err != nil {
		t.Fatal(err)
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
}
