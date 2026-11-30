package itemsaccess

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"
)

func TestViolations(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), Analyzer, "example.com/app/internal/discover")
}

// The live packages are not on the allow list, and store/liveq and store/epgq are checked although
// the rest of internal/store is allowed (concept 28, architecture T-24, ADR 0049).
func TestLiveViolations(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), Analyzer,
		"example.com/app/internal/live", "example.com/app/internal/store/liveq",
		"example.com/app/internal/store/epgq")
}

func TestAllowedPackages(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), Analyzer,
		"example.com/app/internal/library", "example.com/app/internal/visibility",
		"example.com/app/internal/store/systemq")
}

func TestAllowedFlagOverride(t *testing.T) {
	// Package reports contains title SQL and no want comments: it passes only when allowed.
	if err := Analyzer.Flags.Set("allowed", "reports"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Analyzer.Flags.Set("allowed", DefaultAllowed) })
	analysistest.Run(t, analysistest.TestData(), Analyzer, "example.com/app/internal/reports")
}

func TestIsAllowed(t *testing.T) {
	names := []string{"store", "jobs"}
	for path, want := range map[string]bool{
		"m/internal/store":          true,
		"m/internal/store/systemq":  true,
		"m/internal/jobs_test":      true,
		"m/internal/storefront":     false,
		"m/internal/discover":       false,
		"m/cmd/slouchcat":           false,
		"m/internal/discover/store": false,
		"m/internal/api/gen":        false,
		"m/internal/live":           false,
		"m/internal/live/guide":     false,
		"m/internal/store/liveq":    false,
		"m/internal/store/liveqx":   true,
		"m/internal/store/epgq":     false,
		"m/internal/live/epg":       false,
	} {
		if got := isAllowed(path, names); got != want {
			t.Errorf("isAllowed(%q) = %v, want %v", path, got, want)
		}
	}
}
