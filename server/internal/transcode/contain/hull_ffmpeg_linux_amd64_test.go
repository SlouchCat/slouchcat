package contain

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// These tests run the real ffmpeg inside the containment (skipped when it is missing, like the
// other ffmpeg tests of package transcode).

func requireFFmpeg(t *testing.T) string {
	t.Helper()
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	return ff
}

func TestCheckReportsContainmentAvailable(t *testing.T) {
	requireLandlock(t)
	ff := requireFFmpeg(t)
	f := newFixture(t)
	st := Check(context.Background(), CheckOptions{Self: f.self, FFmpeg: ff, DenyProbe: f.secret})
	if !st.Available {
		t.Fatalf("Check = %+v, want available", st)
	}
	if st := Check(context.Background(), CheckOptions{Self: f.self, FFmpeg: "no-such-ffmpeg", DenyProbe: f.secret}); st.Available || st.Reason != PartFFmpeg {
		t.Fatalf("Check without ffmpeg = %+v, want reason ffmpeg", st)
	}
}

func TestContainedFFmpegTranscodesAPipeButCannotOpenSecrets(t *testing.T) {
	requireLandlock(t)
	ff := requireFFmpeg(t)
	f := newFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// A short MPEG-TS made outside the containment is the pipe input, as a live session gets it.
	ts, err := exec.CommandContext(ctx, ff, "-nostdin", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=size=160x120:rate=10", "-t", "1", "-c:v", "mpeg2video", "-f", "mpegts", "pipe:1").Output()
	if err != nil || len(ts) == 0 {
		t.Fatalf("make test stream: %v", err)
	}
	run := func(args ...string) (string, error) {
		cmd, err := Command(ctx, f.self, Spec{Profile: ProfileTranscode, FFmpeg: ff, Args: args, DenyProbe: f.secret})
		if err != nil {
			t.Fatal(err)
		}
		var stderr bytes.Buffer
		cmd.Stdin, cmd.Stderr = bytes.NewReader(ts), &stderr
		err = cmd.Run()
		return stderr.String(), err
	}
	if out, err := run("-nostdin", "-hide_banner", "-loglevel", "error", "-protocol_whitelist", "pipe",
		"-f", "mpegts", "-i", "pipe:0", "-c:v", "mpeg4", "-f", "null", "-"); err != nil {
		t.Fatalf("contained transcode of the pipe: %v\n%s", err, out)
	}
	out, err := run("-nostdin", "-hide_banner", "-loglevel", "error", "-i", f.secret, "-f", "null", "-")
	if err == nil || !strings.Contains(out, "Permission denied") {
		t.Fatalf("contained ffmpeg opening secret.key: err %v, stderr %q; want Permission denied", err, out)
	}
}
