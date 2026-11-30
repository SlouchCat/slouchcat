//go:build linux

package storage

import (
	"errors"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// block makes the file system of dir hang until release.
func (r *rig) block(dir string) (release func()) {
	ch := make(chan struct{})
	r.set(func() { r.hang, r.hung = map[string]chan struct{}{dir: ch}, 0 })
	return func() {
		r.set(func() { r.hang = nil })
		close(ch)
		r.wait("the stuck step to return", func() bool { return r.m.worker(dir).since.Load() == 0 })
	}
}

// within fails the test when fn takes longer than a few steps may.
func (r *rig) within(what string, fn func()) {
	r.t.Helper()
	start := time.Now()
	fn()
	if d := time.Since(start); d > 5*r.m.stepTimeout {
		r.t.Fatalf("%s took %s with a bound of %s", what, d, r.m.stepTimeout)
	}
}

// A share that hangs stops no check and no call of the administration. One step is stuck however
// often they ask, the answers say so, another folder is not affected, and the location comes back.
func TestStorageHangs(t *testing.T) {
	r := newRig(t)
	r.m.stepTimeout, r.m.hangLimit = time.Second, 3*time.Second
	r.start()
	pool := timeshift.NewPool(timeshift.Options{Space: r.m, Now: r.m.o.Now, Logger: slog.New(slog.DiscardHandler)})
	t.Cleanup(pool.Close)
	r.m.SetBuffers(pool)
	p := r.place()
	dir := p.Root.Dir()
	release := r.block(dir)

	r.within("storage", func() {
		st, err := r.m.Storage(t.Context())
		must(t, err)
		if l := st.Locations[0]; !l.NotResponding || l.FreeBytes != 0 || l.Health != HealthReady {
			t.Errorf("location %+v", l)
		}
	})
	r.within("cleanup", func() {
		if c, err := r.m.Cleanup(t.Context()); err != nil || !c.NotResponding || c.Buffers != 0 {
			t.Errorf("cleanup %+v, %v", c, err)
		}
	})
	for range 20 {
		// O-2: shown at once, missing only after the hang limit.
		r.within("check", func() {
			if l := r.check(); !l.NotResponding || l.Health != HealthReady {
				t.Errorf("location %+v", l)
			}
		})
		err := r.room(p, 1)
		wantErr(t, err, timeshift.ErrStorageMissing)
		wantErr(t, err, timeshift.ErrNotResponding)
		if _, err := r.m.Place(); !errors.Is(err, timeshift.ErrNotResponding) {
			t.Errorf("place while it hangs: %v", err)
		}
		start := time.Now()
		if err := r.m.Do(p, func() error { t.Error("ran beside the stuck step"); return nil }); !errors.Is(err, timeshift.ErrNotResponding) {
			t.Errorf("step: %v", err)
		}
		if d := time.Since(start); d > r.m.stepTimeout/2 {
			t.Errorf("refused after %s, want at once", d)
		}
	}
	r.within("candidates", func() {
		list, err := r.m.Candidates(t.Context())
		must(t, err)
		if len(list) != 2 || !list[0].NotResponding || list[0].Path != dir || list[1].NotResponding || list[1].FSType == "" {
			t.Errorf("candidates %+v", list)
		}
	})
	r.within("validate", func() {
		v, err := r.m.Validate(t.Context(), dir)
		must(t, err)
		checks := checksOf(v)
		for _, name := range []string{model.LiveStorageCheckWritable, model.LiveStorageCheckSpace, model.LiveStorageCheckKind, model.LiveStorageCheckMounted} {
			if c := checks[name]; v.OK || c.OK || c.Code != codeNotResponding {
				t.Errorf("check %+v", c)
			}
		}
	})
	r.within("set", func() {
		_, err := r.m.SetLocation(t.Context(), dir, "")
		wantField(t, err, codeNotResponding)
	})
	r.set(func() {
		if r.hung != 1 {
			t.Errorf("%d steps hang, want 1", r.hung)
		}
	})
	r.wait("the location to turn missing after the hang limit", func() bool {
		h, _ := r.m.Health()
		return h == HealthMissing
	})

	release()
	if l := r.check(); l.NotResponding || l.Health != HealthReady {
		t.Fatalf("location %+v", l)
	}
	must(t, r.room(p, 1))
}

// A move away from a share that hangs works, and a set-up that hung writes nothing when its call
// returns after all.
func TestStorageHangsNoLateWrite(t *testing.T) {
	r := newRig(t)
	r.m.stepTimeout = time.Second
	r.start()
	before := files(t, r.base)
	check := untouched(t, r.other)
	release := r.block(r.other)
	_, err := r.m.prepare(r.other, "")
	wantErr(t, err, timeshift.ErrNotResponding)
	release()
	check()
	wantFiles(t, r.base, before...)

	release = r.block(r.row().Path)
	defer release()
	_, err = r.m.SetLocation(t.Context(), r.other, "")
	must(t, err)
	if got := r.place().Root.Dir(); got != r.other {
		t.Fatalf("place %s", got)
	}
}

// A slow file system within the bound (a disk that spins up) is no failure.
func TestStorageSlowIsNotStuck(t *testing.T) {
	r := newRig(t)
	r.m.stepTimeout = 10 * time.Second
	r.start()
	ch := make(chan struct{})
	r.set(func() { r.hang = map[string]chan struct{}{filepath.Join(r.cache, "live", "timeshift"): ch} })
	time.AfterFunc(300*time.Millisecond, func() {
		r.set(func() { r.hang = nil })
		close(ch)
	})
	if l := r.check(); l.NotResponding || l.Health != HealthReady {
		t.Fatalf("location %+v", l)
	}
}

// Review H3: a busy disk whose steps each return in time is no failure, however long the queue:
// only the run of one step counts.
func TestStorageBusyIsNotStuck(t *testing.T) {
	r := newRig(t)
	r.m.stepTimeout = time.Second
	r.start()
	p := r.place()
	r.set(func() { r.delay = 300 * time.Millisecond })
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Go(func() { errs <- r.room(p, 1) })
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("room on a busy disk: %v", err)
		}
	}
	r.wantHealth(HealthReady)
}
