package sandboxguard

import (
	"strconv"
	"strings"
	"testing"
)

// tableRows is the number of rows of table 8.1 of docs/planning/29-drei-umgebungen.md. The test
// does not read docs/ (it lies outside the module), so a new row of table 8.1 has to be counted
// here and listed in rows.txt by hand.
const tableRows = 10

// TestSandboxHasATestPerRow keeps the index of guard 1 (concept 29, section 8.4): every row of
// table 8.1 names at least one guard test, and every named test exists in the module.
func TestSandboxHasATestPerRow(t *testing.T) {
	tests, err := sandboxTests()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int]bool{}
	for i, raw := range readList(t, "rows.txt") {
		n := i + 1
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 3 {
			t.Errorf("rows.txt:%d: want <row> <guard tests> <label>", n)
			continue
		}
		row, err := strconv.Atoi(f[0])
		if err != nil || row < 1 || row > tableRows {
			t.Errorf("rows.txt:%d: row %q is not a number from 1 to %d", n, f[0], tableRows)
			continue
		}
		if seen[row] {
			t.Errorf("rows.txt:%d: row %d is listed twice", n, row)
		}
		seen[row] = true
		for _, name := range strings.Split(f[1], ",") {
			if !strings.HasPrefix(name, "TestSandbox") || !tests[name] {
				t.Errorf("rows.txt:%d: row %d names guard test %q, which does not exist under server/", n, row, name)
			}
		}
	}
	for row := 1; row <= tableRows; row++ {
		if !seen[row] {
			t.Errorf("rows.txt: row %d of table 8.1 names no guard test; write one (concept 29 8.4) and list it", row)
		}
	}
}
