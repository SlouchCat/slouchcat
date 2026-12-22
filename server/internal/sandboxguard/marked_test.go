package sandboxguard

import (
	"fmt"
	"strings"
	"testing"
)

// TestSandboxMarkedClassNeedsAGuardTest: the class marked (concept 32, K32-S-20) is understood like
// blocked: a line names at least one TestSandbox… test that exists, and only a file site can be
// marked.
func TestSandboxMarkedClassNeedsAGuardTest(t *testing.T) {
	tests := map[string]bool{"TestSandboxRecordingX": true}
	for _, tc := range []struct {
		line, want string
	}{
		{"file internal/recording/store CreateMarker marked TestSandboxRecordingX writes the marker", ""},
		{"file internal/recording/store CreateMarker marked writes the marker", "names guard test \"writes\""},
		{"file internal/recording/store CreateMarker marked TestSandboxMissing writes the marker", "names guard test \"TestSandboxMissing\""},
		{"http internal/recording/store CreateMarker marked TestSandboxRecordingX sends", "only a file site can be marked"},
	} {
		var got []string
		entries := parseSiteLines(func(f string, a ...any) { got = append(got, fmt.Sprintf(f, a...)) }, tests, []string{tc.line})
		switch {
		case tc.want == "" && (len(got) != 0 || len(entries) != 1 || entries[0].class != "marked" || entries[0].tests[0] != "TestSandboxRecordingX"):
			t.Errorf("%q: errors %v, entries %+v", tc.line, got, entries)
		case tc.want != "" && !strings.Contains(strings.Join(got, "\n"), tc.want):
			t.Errorf("%q: errors %v, want one with %q", tc.line, got, tc.want)
		}
	}
}
