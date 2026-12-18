package transcode

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
)

// TestLiveRepack: the repack child sees no variable of the server, has the limits of S-11, its
// whole output is read after Close, and its working folder goes. The fake waits for a line on its
// input (written after StartLiveRepack returned, so the limits are set), then copies the rest.
func TestLiveRepack(t *testing.T) {
	t.Setenv("SLOUCHCAT_TMDB_API_KEY", "key-FAKE")
	r := fakeFFmpeg(t, `read line
export -p
echo "nofile=$(ulimit -n) as=$(ulimit -v) dir=$(pwd)"
cat
`)
	root := t.TempDir()
	p, err := r.StartLiveRepack(context.Background(), root, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan []byte)
	go func() {
		b, _ := io.ReadAll(p.TS())
		done <- b
	}()
	if _, err := p.Write([]byte("go\nfragment-1|fragment-2")); err != nil {
		t.Fatal(err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	s := string(<-done)
	for _, bad := range []string{"SLOUCHCAT", "key-FAKE", "HOME=", "PATH="} {
		if strings.Contains(s, bad) {
			t.Errorf("the child sees %q:\n%s", bad, s)
		}
	}
	if !strings.Contains(s, "nofile=64 as=1048576 dir="+root+"/live-") {
		t.Errorf("limits or folder missing:\n%s", s)
	}
	if !strings.HasSuffix(s, "fragment-1|fragment-2") {
		t.Errorf("output lost its end:\n%s", s)
	}
	if entries, _ := os.ReadDir(root); len(entries) != 0 {
		t.Errorf("working folder left behind: %v", entries)
	}
}

// A crash is reported by Close with the tail of the error output, and the output ends.
func TestLiveRepackCrash(t *testing.T) {
	r := fakeFFmpeg(t, "echo 'Invalid data found when processing input' >&2\nexit 1\n")
	p, err := r.StartLiveRepack(context.Background(), t.TempDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if b, err := io.ReadAll(p.TS()); err != nil || len(b) != 0 {
		t.Errorf("TS output %q, %v", b, err)
	}
	if err := p.Close(); err == nil || !strings.Contains(err.Error(), "Invalid data") {
		t.Errorf("Close = %v", err)
	}
}
