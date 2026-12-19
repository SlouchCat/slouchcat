//go:build unix

package store

import (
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
