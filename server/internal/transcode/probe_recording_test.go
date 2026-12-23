package transcode

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeProbe is a ffprobe that notes its arguments, environment, folder, limits and the bytes it got
// in report, then prints a probe with a title, tags and a size. It reads its input first: the data come
// once the limits are set, so it sees them.
func fakeProbe(t *testing.T, report string) Runner {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ffprobe")
	script := `#!/bin/sh
bytes=$(wc -c | tr -d ' ')
{
echo "args=$*"
export -p
echo "dir=$(pwd)"
set -- * .[!.]*
echo "entries=$*"
echo "nofile=$(ulimit -n)"
echo "as=$(ulimit -v)"
echo "bytes=$bytes"
} > ` + report + `
cat <<'JSON'
{"format":{"filename":"pipe:0","format_name":"mpegts","duration":"6.0","size":"125396","tags":{"title":"Geheim"}},
 "streams":[{"index":0,"codec_type":"video","codec_name":"h264","width":320,"height":240},
            {"index":1,"codec_type":"audio","codec_name":"aac","tags":{"language":"deu","title":"Kommentar"}}]}
JSON
`
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return Runner{FFprobePath: path}
}

// TestProbeRecordingConfinement is concept 32 section 11.2 and K32-S-12: the probe of a recording
// gets its data over the pipe, with a fixed input format and pipe as the only protocol, no path and
// no address among its arguments; it runs with an empty environment in a new empty folder below the
// cache (removed afterwards) and with the limits of the live calls, so it is not the library's
// ffprobe call (which takes a path and inherits the server's environment). The stored probe keeps
// no title, tag or size.
func TestProbeRecordingConfinement(t *testing.T) {
	t.Setenv("SLOUCHCAT_TMDB_API_KEY", "key-FAKE")
	report := filepath.Join(t.TempDir(), "report")
	r := fakeProbe(t, report)
	root := t.TempDir()
	data := bytes.Repeat([]byte{0x47, 0x00}, 1000)
	p, err := r.ProbeRecording(context.Background(), root, data)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	got := string(raw)
	for _, want := range []string{
		"args=" + strings.Join(ProbeRecordingArgs(), " ") + "\n",
		"entries=* .[!.]*\n", // the folder was empty
		"nofile=64\n",
		"as=1048576\n", // KiB
		"bytes=2000\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "SLOUCHCAT") || strings.Contains(got, "key-FAKE") {
		t.Errorf("ffprobe saw the server's environment:\n%s", got)
	}
	dir := ""
	for line := range strings.Lines(got) {
		if d, ok := strings.CutPrefix(strings.TrimSpace(line), "dir="); ok {
			dir = d
		}
	}
	if filepath.Dir(dir) != root || !strings.HasPrefix(filepath.Base(dir), "probe-") {
		t.Errorf("working folder %q, want a new folder below %s", dir, root)
	}
	if entries, _ := os.ReadDir(root); len(entries) != 0 {
		t.Errorf("working folder left behind: %v", entries)
	}
	if p.Format.Name != "mpegts" || len(p.Streams) != 2 || p.Streams[1].Language != "deu" {
		t.Fatalf("probe %+v", p)
	}
	if p.Format.Tags != nil || p.Format.Size != 0 || p.Streams[1].Title != "" {
		t.Errorf("the probe keeps a name or size: %+v", p)
	}
}

// The arguments name no path and no address: the only input is pipe:0, and pipe the only protocol.
func TestProbeRecordingArgsNoPathNoAddress(t *testing.T) {
	t.Parallel()
	args := ProbeRecordingArgs()
	for _, a := range args {
		if strings.ContainsAny(a, "/\\") || strings.Contains(a, "://") || strings.Contains(a, "http") || strings.Contains(a, "udp") {
			t.Errorf("argument %q names a path or an address", a)
		}
	}
	i := slices.Index(args, "-i")
	if i < 0 || i != len(args)-2 || args[i+1] != "pipe:0" || slices.Index(args, "pipe:0") != i+1 {
		t.Errorf("input is not pipe:0 alone: %v", args)
	}
	if j := slices.Index(args, "-f"); j < 0 || args[j+1] != "mpegts" || j > i {
		t.Errorf("no fixed input format before the input: %v", args)
	}
	if j := slices.Index(args, "-protocol_whitelist"); j < 0 || args[j+1] != "pipe" {
		t.Errorf("protocols not limited to pipe: %v", args)
	}
}

// More data than RecordingProbeBytes is cut; a failing ffprobe gives an error without its output.
func TestProbeRecordingCutsAndFails(t *testing.T) {
	report := filepath.Join(t.TempDir(), "report")
	r := fakeProbe(t, report)
	if _, err := r.ProbeRecording(context.Background(), t.TempDir(), make([]byte, RecordingProbeBytes+4096)); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(report)
	if !strings.Contains(string(raw), "bytes=2097152\n") {
		t.Errorf("ffprobe got more than RecordingProbeBytes:\n%s", raw)
	}
	path := filepath.Join(t.TempDir(), "ffprobe")
	if err := os.WriteFile(path, []byte("#!/bin/sh\ncat >/dev/null\necho 'Geheim: invalid data' >&2\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	_, err := Runner{FFprobePath: path}.ProbeRecording(context.Background(), t.TempDir(), []byte{0x47})
	if err == nil || strings.Contains(err.Error(), "Geheim") {
		t.Errorf("failing ffprobe: %v", err)
	}
}

// W-4 of the review of package 5b: what ffprobe tells of an MPEG-TS stream over the pipe. The output
// below is the one of ffprobe 6 for the first 2 MiB of an H.264/AAC transport stream fed through
// pipe:0 with ProbeRecordingArgs (fields trimmed, values unchanged): the format has neither a size
// nor a duration nor a bit rate, and the video stream no bit rate. The playback therefore measures
// the bit rate of a recording from its index.
func TestProbeRecordingOfTSHasNoBitRate(t *testing.T) {
	t.Parallel()
	out := `{"streams": [{"index": 0, "codec_name": "h264", "codec_type": "video", "profile": "High", "width": 1280, "height": 720,
		"pix_fmt": "yuv420p", "r_frame_rate": "25/1"}, {"index": 1, "codec_name": "aac", "codec_type": "audio", "profile": "LC",
		"sample_rate": "44100", "channels": 1, "bit_rate": "71765", "r_frame_rate": "0/0"}],
		"format": {"nb_streams": 2, "format_name": "mpegts", "start_time": "1.456778", "probe_score": 0}}`
	p, err := ParseProbe([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if p.Format.BitRate != 0 || p.Format.Size != 0 || len(p.Streams) != 2 || p.Streams[0].BitRate != 0 || p.Streams[0].Codec != "h264" {
		t.Errorf("probe of a transport stream: %+v", p)
	}
}
