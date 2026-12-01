package timeshift

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// TestTimeshiftManyFiles: a listing of many files runs in many steps, so no step takes long, and
// a clean-up that a hang breaks off goes on later; nothing limits the clean-up as a whole.
func TestTimeshiftManyFiles(t *testing.T) {
	r := newRig(t, nil)
	dir := filepath.Join(r.dir, sessA+"-1")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	const n = 1000
	for i := range n {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%06d.ts", i)), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	steps, before := 0, 0
	r.space.set(func(s *fakeSpace) {
		s.onDo = func() {
			steps++
			if before == 0 && len(files(t, r.dir)) < n {
				before = steps
			}
		}
	})
	const breakAt = 400
	hang := r.space.onDo
	r.space.set(func(s *fakeSpace) {
		s.onDo = func() {
			hang()
			if steps == breakAt {
				r.space.set(func(s *fakeSpace) { s.hang = true })
			}
		}
	})
	first, err := r.pool.Sweep(context.Background())
	if err != nil || !first.NotResponding || first.Bytes == 0 || first.Bytes >= breakAt {
		t.Fatalf("broken off: %+v %v", first, err)
	}
	r.space.set(func(s *fakeSpace) { s.hang = false })
	res, err := r.pool.Sweep(context.Background())
	if err != nil || res.NotResponding || first.Bytes+res.Bytes != n || exists(dir) {
		t.Fatalf("after %+v: %+v %v", first, res, err)
	}
	if before-1 <= n/listStep {
		t.Fatalf("%d names were listed in %d steps", n, before-1)
	}
}

// A full quota is a full location for the buffers as for the location itself (review N3).
func TestTimeshiftQuotaIsFull(t *testing.T) {
	if !noSpace(syscall.EDQUOT) || !noSpace(syscall.ENOSPC) || noSpace(syscall.EIO) {
		t.Fatal("quota, space or I/O judged wrong")
	}
	if ReasonOf(errors.Join(ErrStorageFull, syscall.EDQUOT)) != ReasonStorageFull {
		t.Fatal("reason")
	}
}
