package timeshift

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// TestTimeshiftSweepDoesNotWait: an earlier location that hangs holds up neither the sweep at the
// start, nor the cleanup of the administration, nor another earlier location, nor the shutdown
// beyond its limit; and it is swept once at a time.
func TestTimeshiftSweepDoesNotWait(t *testing.T) {
	r := newRig(t, nil)
	g := r.gate()
	leave := func(dir string) string {
		folder := filepath.Join(dir, sessD+"-1")
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "000001.ts"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		return folder
	}
	hanging := leave(r.dir)
	other := r.moveTo(2)
	here := r.moveTo(3)
	in, gate := make(chan struct{}, 16), make(chan struct{})
	open := sync.OnceFunc(func() { close(gate) })
	t.Cleanup(open)
	r.space.set(func(s *fakeSpace) { s.onCheckedOf = map[int64]func(){1: func() { in <- struct{}{}; <-gate }} })
	folder := leave(here)
	if c, err := r.pool.Sweep(context.Background()); err != nil || c.Buffers != 1 || exists(folder) {
		t.Fatalf("sweep %+v %v", c, err)
	}
	<-in
	waitFor(t, "the other earlier location", func() bool { return len(r.space.Earlier(t.Context())) == 1 })
	for range 5 {
		if _, err := r.pool.Cleanup(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if len(in) != 0 || !exists(hanging) || !exists(other) {
		t.Fatalf("%d more sweeps of the location that hangs", len(in))
	}
	closed := make(chan struct{})
	go func() { r.pool.Close(); close(closed) }()
	waitFor(t, "the limit of the shutdown", func() bool { return g.fire(closeLimit) == 1 })
	<-closed
	open()
	waitFor(t, "the sweep to end", r.pool.Idle)
}

// TestTimeshiftSweepKeepsOpening: a move while a buffer is being opened at the location before:
// that is not cleaned although it holds no folder yet, so a crash later still finds it.
func TestTimeshiftSweepKeepsOpening(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	in, gate := make(chan struct{}), make(chan struct{})
	open := sync.OnceFunc(func() { close(gate) })
	t.Cleanup(open)
	r.space.set(func(s *fakeSpace) { s.onRoomOf = map[int64]func(){1: sync.OnceFunc(func() { close(in); <-gate })} })
	opened := make(chan *Buffer, 1)
	go func() {
		b, err := r.pool.Open(Owner{Session: sessA, Tune: 1}, r.h, r.now)
		if err != nil {
			t.Error(err)
		}
		opened <- b
	}()
	<-in
	r.moveTo(2)
	sweep := func() {
		t.Helper()
		if _, err := r.pool.Sweep(context.Background()); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "the sweeps", r.pool.Idle)
	}
	sweep()
	if len(r.space.Earlier(t.Context())) != 1 {
		t.Fatal("cleaned while a buffer was being opened there")
	}
	open()
	b := <-opened
	if b == nil {
		return
	}
	sweep()
	if len(r.space.Earlier(t.Context())) != 1 || !exists(filepath.Join(r.dir, b.dir)) {
		t.Fatal("cleaned with a running buffer")
	}
	b.Close()
	<-b.Deleted()
	sweep()
	if len(r.space.Earlier(t.Context())) != 0 {
		t.Fatal("not cleaned after the end of the buffer")
	}
}
