package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Every test helper package below internal (a folder named …test with Go files that are not
// _test.go: the simulator, the fake services, the stream generators) is kept out of the release
// binary twice: scripts/release-binary-check.sh looks for it in every built binary, and the
// depguard rule test-helpers refuses its import from shipped code (concept 28 SM-26, AK-L-255).
// A new helper without both entries fails here.
func TestTestHelpersKeptOutOfRelease(t *testing.T) {
	script, err := os.ReadFile("../../scripts/release-binary-check.sh")
	if err != nil {
		t.Fatal(err)
	}
	lint, err := os.ReadFile("../../.golangci.yml")
	if err != nil {
		t.Fatal(err)
	}
	var helpers []string
	err = filepath.WalkDir("../../internal", func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() || !strings.HasSuffix(d.Name(), "test") {
			return err
		}
		files, _ := filepath.Glob(filepath.Join(path, "*.go"))
		if slices.ContainsFunc(files, func(f string) bool { return !strings.HasSuffix(f, "_test.go") }) {
			helpers = append(helpers, strings.TrimPrefix(filepath.ToSlash(path), "../../"))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(helpers) < 7 {
		t.Fatalf("found only %v", helpers)
	}
	for _, h := range helpers {
		if !strings.Contains(string(script), h+" ") && !strings.Contains(string(script), h+";") && !strings.Contains(string(script), h+"\n") {
			t.Errorf("%s is missing in scripts/release-binary-check.sh", h)
		}
		if !strings.Contains(string(lint), "github.com/slouchcat/slouchcat/server/"+h+"\n") {
			t.Errorf("%s is missing in the depguard rule test-helpers of .golangci.yml", h)
		}
	}
}
