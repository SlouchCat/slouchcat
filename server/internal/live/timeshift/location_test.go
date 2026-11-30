package timeshift

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// TestTimeshiftOldFolderOnReturn: a share comes back with the folder of the tune on it, because it
// could not be deleted while the share was away. The tune gets its new buffer in a folder of its
// own making, nothing of the old one is left in it, and the location is not blamed.
func TestTimeshiftOldFolderOnReturn(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	b := r.open(sessA, 1)
	r.advance(40*time.Second, b)
	dir := filepath.Join(r.dir, b.dir)
	r.space.set(func(s *fakeSpace) { s.hang = true })
	b.Close()
	<-b.Deleted()
	if n := len(files(t, dir)); n < 3 {
		t.Fatalf("%d files left, the share was to keep them", n)
	}
	old := filepath.Join(dir, pieceName(1))
	if err := os.WriteFile(old, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.space.set(func(s *fakeSpace) { s.hang = false })

	n, err := r.pool.Open(b.owner, r.h, r.now)
	if err != nil {
		t.Fatalf("open after the return: %v, failed %v", err, r.space.failed)
	}
	if len(r.space.failed) != 0 {
		t.Fatalf("the location is blamed: %v", r.space.failed)
	}
	r.advance(6*time.Second, n)
	for _, f := range files(t, r.dir) {
		if data, err := os.ReadFile(filepath.Join(r.dir, f)); err != nil || string(data) == "old" {
			t.Fatalf("old file %s: %v", f, err)
		}
	}
	for _, s := range n.Segments() {
		if _, err := n.Read(s); err != nil {
			t.Fatal(err)
		}
	}
}

// TestTimeshiftForeignInOldFolder: a foreign file in the folder of the tune stays, so the tune
// gets no buffer; nothing is written beside the foreign file, and the location is not blamed.
func TestTimeshiftForeignInOldFolder(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	owner := Owner{Session: sessA, Tune: 1}
	foreign := filepath.Join(r.dir, owner.Dir(), "notes.txt")
	if err := os.Mkdir(filepath.Dir(foreign), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(foreign, []byte("foreign"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Open(owner, r.h, r.now); !errors.Is(err, ErrStorageMissing) {
		t.Fatalf("open: %v", err)
	}
	if len(r.space.failed) != 0 {
		t.Fatalf("the location is blamed: %v", r.space.failed)
	}
	if got := files(t, r.dir); len(got) != 1 || filepath.Base(got[0]) != "notes.txt" {
		t.Fatalf("files %v", got)
	}
	if _, err := r.pool.Open(Owner{Session: sessB, Tune: 1}, r.h, r.now); err != nil {
		t.Fatalf("another tune: %v", err)
	}
}

// TestTimeshiftOneOwner: while a sweep deletes the folder of a tune, its new buffer waits, so the
// sweep never deletes a new piece. Open gives up when the owner does not let go; that is not the
// fault of the location either.
func TestTimeshiftOneOwner(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	owner := Owner{Session: sessA, Tune: 1}
	dir := filepath.Join(r.dir, owner.Dir())
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for n := range 3 {
		if err := os.WriteFile(filepath.Join(dir, pieceName(n)), []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	in, gate, waiting := make(chan struct{}), make(chan struct{}), make(chan func(), 2)
	r.pool.after = func(d time.Duration, fn func()) func() bool {
		waiting <- fn
		return func() bool { return true }
	}
	var once sync.Once
	r.space.set(func(s *fakeSpace) {
		s.onDo = func() {
			if len(files(t, dir)) == 2 {
				once.Do(func() { close(in); <-gate })
			}
		}
	})
	swept := make(chan error, 1)
	go func() { _, err := r.pool.Cleanup(context.Background()); swept <- err }()
	<-in // one of three pieces is deleted
	type result struct {
		b   *Buffer
		err error
	}
	opened := make(chan result, 1)
	open := func() { b, err := r.pool.Open(owner, r.h, r.now); opened <- result{b, err} }
	go open()
	(<-waiting)() // the time is up
	if o := <-opened; !errors.Is(o.err, errOccupied) || !errors.Is(o.err, ErrStorageMissing) {
		t.Fatalf("open beside the sweep: %v", o.err)
	}
	go open()
	<-waiting
	close(gate)
	if err := <-swept; err != nil {
		t.Fatal(err)
	}
	o := <-opened
	if o.err != nil || len(r.space.failed) != 0 {
		t.Fatalf("open after the sweep: %v, failed %v", o.err, r.space.failed)
	}
	r.advance(25*time.Second, o.b)
	for _, s := range o.b.Segments() {
		if _, err := o.b.Read(s); err != nil {
			t.Fatalf("segment %d: %v", s.Seq, err)
		}
	}
}
