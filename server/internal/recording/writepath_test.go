package recording

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// playbackFiles are the files of package recording that play a recording back (concept 32 section
// 11): the library's transcoder converts a recording for a device that cannot play it as it is.
// They are the only files of the package that may import the transcoder; every other file is part
// of the write path (planner, writer, store, rules, following, deleting) or reads only rows.
var playbackFiles = []string{"playback.go"}

// concept 32 section 18, DVR-007: «Während der Aufnahme läuft kein ffmpeg». The write path of a
// recording cannot start the transcoder: no file of package recording but those of the playback, no
// file of recording/store and no file of the taps of package live (live/tap*.go) imports
// internal/transcode. The files are found by pattern, so a new file of the write path is checked
// without being named here. Only DIRECT imports are checked: package recording imports live, and
// live/convert.go imports transcode for the viewers' conversion. That a recording starts no
// conversion at run time proves TestRecordingStartsNoTranscoder (package live).
func TestRecordingWritePathImportsNoTranscoder(t *testing.T) {
	t.Parallel()
	const transcoder = "github.com/slouchcat/slouchcat/server/internal/transcode"
	var files []string
	for _, pattern := range []string{"*.go", filepath.Join("store", "*.go"), filepath.Join("..", "live", "tap*.go")} {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range matches {
			if strings.HasSuffix(f, "_test.go") || slices.Contains(playbackFiles, f) {
				continue
			}
			files = append(files, f)
		}
	}
	// The list holds what it must: the planner, the writer, the store and the taps; the named
	// files of the playback exist, so the exception does not outlive them.
	for _, want := range []string{"planner.go", "writer.go", "rules.go", "follow.go", filepath.Join("store", "file.go"), filepath.Join("..", "live", "tap.go")} {
		if !slices.Contains(files, want) {
			t.Fatalf("the write path misses %s: %v", want, files)
		}
	}
	for _, f := range playbackFiles {
		if matches, _ := filepath.Glob(f); len(matches) != 1 {
			t.Fatalf("the playback file %s is gone: drop it from playbackFiles", f)
		}
	}
	fset := token.NewFileSet()
	for _, f := range files {
		file, err := parser.ParseFile(fset, f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range file.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if path == transcoder || strings.HasPrefix(path, transcoder+"/") {
				t.Errorf("%s imports %s: the write path of a recording starts no transcoder", f, path)
			}
		}
	}
}
