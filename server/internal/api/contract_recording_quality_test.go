package api

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// recordingPlayback are the operations that play a recording back (concept 32 section 11): the
// server decides the form of the playback for the device (its capabilities in the request) and
// says in the response what is played. They choose nothing of the recording itself, which is the
// file as it was received, so they are not checked for words of the encoding. Every other operation
// under /live/recordings and /admin/live/recordings is.
var recordingPlayback = []string{
	"/live/recordings/{recordingId}/play",
	"/live/recordings/sessions/{sessionId}",
	"/live/recordings/sessions/{sessionId}/progress",
	"/live/recordings/sessions/{sessionId}/index.m3u8",
	"/live/recordings/sessions/{sessionId}/seg/{n}",
	"/live/recordings/sessions/{sessionId}/init/{section}",
}

// encodingWords name what a setting of the quality or the compression of a recording would be
// called in the contract (English, as the contract is written): its quality, its compression, the
// bit rate, the codec, the resolution or frame rate of the picture, the encoder and its profile or
// preset. A name holds one of them when its lower-case form contains it.
var encodingWords = []string{
	"quality", "compress", "bitrate", "codec", "resolution", "framerate", "fps",
	"encod", "transcod", "preset", "crf", "videoprofile", "audioprofile",
}

// recordingNames collects the names of what an operation's requests and responses carry: the
// segments of its path, its parameters and the properties of its schemas, through every $ref.
func recordingNames(doc map[string]any, node any, seen map[string]bool, add func(string)) {
	switch n := node.(type) {
	case map[string]any:
		if ref, ok := n["$ref"].(string); ok {
			if seen[ref] {
				return
			}
			seen[ref] = true
			recordingNames(doc, resolve(doc, ref), seen, add)
			return
		}
		if props, ok := n["properties"].(map[string]any); ok {
			for name := range props {
				add(name)
			}
		}
		if name, ok := n["name"].(string); ok && n["in"] != nil {
			add(name) // a parameter
		}
		for key, v := range n {
			if _, text := v.(string); text || key == "example" || key == "examples" {
				continue // prose and sample values, no names
			}
			recordingNames(doc, v, seen, add)
		}
	case []any:
		for _, v := range n {
			recordingNames(doc, v, seen, add)
		}
	}
}

// concept 32 section 18, DVR-007: «Es gibt keine Operation und keine Einstellung für Qualität oder
// Komprimierung». No operation of the recordings and of their settings in the administration (but
// the playback, recordingPlayback) has a path segment, a parameter or a property, through every
// schema it references, that names a quality, a compression or an encoding of the recording.
func TestRecordingContractHasNoQualityKnob(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	doc := parseYAML(t, data)
	paths, _ := doc["paths"].(map[string]any)
	checked := 0
	var playback []string
	for path, item := range paths {
		if !strings.HasPrefix(path, "/live/recordings") && !strings.HasPrefix(path, "/admin/live/recordings") {
			continue
		}
		if slices.Contains(recordingPlayback, path) {
			playback = append(playback, path)
			continue
		}
		var names []string
		add := func(name string) { names = append(names, name) }
		for _, segment := range strings.Split(path, "/") {
			add(segment)
		}
		recordingNames(doc, item, map[string]bool{}, add)
		for _, name := range names {
			lower := strings.ToLower(name)
			for _, w := range encodingWords {
				if strings.Contains(lower, w) {
					t.Errorf("%s carries %q: no operation of the recordings sets a quality or a compression", path, name)
				}
			}
		}
		checked++
	}
	// The settings of the recordings are among the operations checked, and every named playback
	// operation exists, so the exception does not outlive it.
	if paths["/admin/live/recordings/settings"] == nil || checked < 10 {
		t.Fatalf("%d operations of the recordings checked, the settings among them: %v", checked, paths["/admin/live/recordings/settings"] != nil)
	}
	slices.Sort(playback)
	want := slices.Clone(recordingPlayback)
	slices.Sort(want)
	if !slices.Equal(playback, want) {
		t.Fatalf("playback operations %v, want %v", playback, want)
	}
	t.Logf("%d paths of the recordings checked", checked)
}
