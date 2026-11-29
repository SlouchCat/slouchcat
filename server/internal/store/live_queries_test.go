package store

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// No live TV query names items, media_files or tracks (concept 28, 07-datenmodell.md 1.2, rule 2):
// channels, programmes and recordings are no titles. The itemsaccess analyzer checks the generated
// package store/liveq; this test checks the sources in queries/live, comments included, so a
// reference cannot hide in a query the analyzer would only see after `task gen`.
func TestLiveQueriesNoTitleTables(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("..", "..", "queries", "live")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	title := regexp.MustCompile(`(?i)\b(items|media_files|tracks)\b`)
	files := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		files++
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(data), "\n") {
			if m := title.FindString(line); m != "" {
				t.Errorf("%s:%d names %s (rule 2)", e.Name(), i+1, m)
			}
		}
	}
	if files == 0 {
		t.Fatal("no live queries found in queries/live")
	}
}
