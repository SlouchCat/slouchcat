//go:build unix

package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// A FIFO in place of the file of a recording is refused without blocking (K32-S-04).
func TestRecordingRefusesAFIFO(t *testing.T) {
	t.Parallel()
	testRefusals(t, []refusal{{name: "file is a fifo", make: func(t *testing.T, dir, _ string) {
		mkdir(t, dir)
		if err := syscall.Mkfifo(filepath.Join(dir, FileName), 0o600); err != nil {
			t.Fatal(err)
		}
	}}})
}

// A file that appears at the name of a new file of a recording between its check and its open (a
// hard link to a file elsewhere) is refused: new files are created with O_EXCL, and the file
// elsewhere stays as it was (K32-S-04).
func TestRecordingRefusesAFileThatAppears(t *testing.T) {
	fx, a, dir := openAccount(t)
	key := mustKey(t)
	outside := filepath.Join(fx.base, "outside", "victim")
	if err := os.WriteFile(outside, []byte("unchanged"), 0o600); err != nil {
		t.Fatal(err)
	}
	openRace = func(name string) {
		if name == FileName {
			if err := os.Link(outside, filepath.Join(dir, key, name)); err != nil {
				t.Error(err)
			}
		}
	}
	t.Cleanup(func() { openRace = nil })
	r, _, err := a.OpenRecording(key)
	if err == nil {
		_ = r.Write(packets(1, 1))
		_ = r.Close()
	}
	if !errors.Is(err, ErrNotUsable) {
		t.Fatalf("open: %v, want ErrNotUsable", err)
	}
	if b := readFile(t, outside); !bytes.Equal(b, []byte("unchanged")) {
		t.Fatal("the file elsewhere was written")
	}
}
