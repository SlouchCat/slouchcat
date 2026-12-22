//go:build unix

package store

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A FIFO in place of the marker is no marker and never blocks the check (security review S-N2):
// Inspect returns at once with MarkerInvalid, and the folder is foreign.
func TestMarkerFIFODoesNotBlock(t *testing.T) {
	t.Parallel()
	fx := newFixture(t)
	if err := syscall.Mkfifo(filepath.Join(fx.recordings, MarkerName), 0o600); err != nil {
		t.Fatal(err)
	}
	f := Folder{Root: fx.media, Rel: "recordings"}
	done := make(chan Report, 1)
	go func() { done <- Inspect(f, fx.env) }()
	select {
	case r := <-done:
		if r.MarkerStatus != MarkerInvalid || StateOf(f, r) != StateForeign {
			t.Errorf("FIFO marker: %s, state %s; want invalid and foreign", r.MarkerStatus, StateOf(f, r))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reading a FIFO marker blocked")
	}
}
