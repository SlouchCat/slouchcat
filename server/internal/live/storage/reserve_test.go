//go:build linux

package storage

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// LTV-019.13, 04 10.10, AK-L-152: the administrator sets the reserve of the location; it is the
// larger of its bytes and its percent of the volume, it is stored, it holds at once for the next
// piece and the check, it survives a restart and a move, and a value out of range changes nothing.
func TestStorageSetReserve(t *testing.T) {
	r := newRig(t).start()
	p := r.place()
	if l := r.m.location(); l.Reserve == nil || *l.Reserve != (model.LiveStorageReserve{Bytes: 5 * gb, Pct: 5}) || l.ReserveBytes != 50*gb {
		t.Fatalf("factory reserve %+v, in force %d", l.Reserve, l.ReserveBytes)
	}

	l, err := r.setReserve(model.LiveStorageReserve{Bytes: 390 * gb})
	must(t, err)
	if *l.Reserve != (model.LiveStorageReserve{Bytes: 390 * gb}) || l.ReserveBytes != 390*gb || l.Health != HealthLow {
		t.Fatalf("location %+v, reserve %+v", l, l.Reserve)
	}
	if row := r.row(); row.ReserveBytes != 390*gb || row.ReservePct.Valid || row.Health != HealthLow {
		t.Fatalf("row %+v", row)
	}
	wantErr(t, r.room(p, 11*gb), timeshift.ErrStorageFull)
	r.wantHealth(HealthFull)
	must(t, r.room(p, 10*gb))

	// The percent of the volume wins when it is larger.
	_, err = r.setReserve(model.LiveStorageReserve{Bytes: gb, Pct: 50})
	must(t, err)
	wantErr(t, r.room(p, 1), timeshift.ErrStorageFull)
	r.set(func() { r.free = 600 * gb })
	must(t, r.room(p, 100*gb))
	wantErr(t, r.room(p, 100*gb+1), timeshift.ErrStorageFull)

	for _, c := range []struct {
		reserve model.LiveStorageReserve
		field   string
	}{
		{model.LiveStorageReserve{Bytes: -1, Pct: 5}, "reserve.bytes"},
		{model.LiveStorageReserve{Bytes: gb, Pct: 51}, "reserve.pct"},
		{model.LiveStorageReserve{Bytes: gb, Pct: -1}, "reserve.pct"},
	} {
		_, err := r.setReserve(c.reserve)
		wantFieldOf(t, err, c.field, "out_of_range")
	}
	// Nothing in range is refused: no reserve at all is the administrator's choice (07 3.1).
	_, err = r.setReserve(model.LiveStorageReserve{Bytes: gb, Pct: 50})
	must(t, err)

	r.m = r.manager(false)
	r.start()
	if l := r.m.location(); *l.Reserve != (model.LiveStorageReserve{Bytes: gb, Pct: 50}) || l.ReserveBytes != 500*gb {
		t.Fatalf("after the restart %+v, in force %d", l.Reserve, l.ReserveBytes)
	}

	// The checks of another folder judge its space against the reserve that it will get, and the
	// move keeps it.
	r.set(func() { r.free = 450 * gb })
	v, err := r.m.Validate(t.Context(), r.other)
	must(t, err)
	if s := checksOf(v)[model.LiveStorageCheckSpace]; s.OK || s.Code != codeBelowReserve || *s.ReserveBytes != 500*gb {
		t.Fatalf("space %+v", s)
	}
	_, err = r.setReserve(model.LiveStorageReserve{Bytes: 7 * gb, Pct: 2})
	must(t, err)
	moved, err := r.m.SetLocation(t.Context(), r.other, "")
	must(t, err)
	if *moved.Reserve != (model.LiveStorageReserve{Bytes: 7 * gb, Pct: 2}) || moved.ReserveBytes != 20*gb {
		t.Fatalf("moved %+v, reserve %+v", moved, moved.Reserve)
	}
	if row := r.row(); row.Path != r.other || row.ReserveBytes != 7*gb || row.ReservePct.Int64 != 2 {
		t.Fatalf("row %+v", row)
	}

	// The earlier location, where buffers may still run, follows the reserve as well.
	r.set(func() { r.free = 600 * gb })
	_, err = r.setReserve(model.LiveStorageReserve{Bytes: 599 * gb})
	must(t, err)
	wantErr(t, r.room(p, 2*gb), timeshift.ErrStorageFull)
	must(t, r.room(p, gb))
}

// setReserve sends both fields of the reserve.
func (r *rig) setReserve(v model.LiveStorageReserve) (model.LiveStorageLocation, error) {
	return r.m.SetReserve(r.t.Context(), model.LiveStorageReserveUpdate{Bytes: &v.Bytes, Pct: &v.Pct})
}

// A field that is not sent keeps its value.
func TestStorageSetReserveOneField(t *testing.T) {
	r := newRig(t).start()
	pct := 10
	l, err := r.m.SetReserve(t.Context(), model.LiveStorageReserveUpdate{Pct: &pct})
	must(t, err)
	if *l.Reserve != (model.LiveStorageReserve{Bytes: 5 * gb, Pct: 10}) {
		t.Fatalf("reserve %+v", l.Reserve)
	}
	bytes := int64(0)
	l, err = r.m.SetReserve(t.Context(), model.LiveStorageReserveUpdate{Bytes: &bytes})
	must(t, err)
	if *l.Reserve != (model.LiveStorageReserve{Pct: 10}) || l.ReserveBytes != 100*gb {
		t.Fatalf("reserve %+v, in force %d", l.Reserve, l.ReserveBytes)
	}
	l, err = r.m.SetReserve(t.Context(), model.LiveStorageReserveUpdate{})
	must(t, err)
	if *l.Reserve != (model.LiveStorageReserve{Pct: 10}) {
		t.Fatalf("reserve %+v after an empty change", l.Reserve)
	}
}

// A location whose set-up failed has no row to keep a reserve in: 409 no_location, nothing written.
func TestStorageSetReserveWithoutLocation(t *testing.T) {
	r := newRig(t)
	live := filepath.Join(r.cache, "live")
	must(t, os.WriteFile(live, nil, 0o600))
	r.start()
	if l := r.m.location(); l.Reserve != nil {
		t.Fatalf("reserve %+v without a row", l.Reserve)
	}
	_, err := r.setReserve(model.LiveStorageReserve{Bytes: gb})
	var conflict *model.LiveConflictError
	if !errors.As(err, &conflict) || conflict.Reason != model.LiveConflictNoLocation {
		t.Fatalf("error %v, want the conflict no_location", err)
	}
}

// The session buffers read the reserve through the location: a new buffer that would take the
// space below it is refused at once, and one fits again once it is lowered.
func TestStorageReserveHoldsForThePool(t *testing.T) {
	r := newRig(t).start()
	pool := timeshift.NewPool(timeshift.Options{Space: r.m, Now: r.m.o.Now, Logger: slog.New(slog.DiscardHandler)})
	t.Cleanup(pool.Close)
	r.m.SetBuffers(pool)
	h, err := hub.New(hub.Config{Bytes: 16 << 20, Length: hub.MaxLength})
	must(t, err)
	t.Cleanup(func() { h.Close(nil) })
	open := func() error {
		b, err := pool.Open(timeshift.Owner{Session: ulid.Make().String(), Tune: 1}, h, r.m.o.Now())
		if err == nil {
			b.Close()
		}
		return err
	}
	must(t, open())
	_, err = r.setReserve(model.LiveStorageReserve{Bytes: 400 * gb})
	must(t, err)
	wantErr(t, open(), timeshift.ErrStorageFull)
	_, err = r.setReserve(model.LiveStorageReserve{Bytes: 5 * gb, Pct: 5})
	must(t, err)
	must(t, open())
}

// Review N-j: the reserve is set at once; the free space against it is measured outside the lock of
// the administration, so a slow folder holds up no other call meanwhile.
func TestStorageReserveDoesNotHoldTheLock(t *testing.T) {
	r := newRig(t).start()
	r.m.stepTimeout = 10 * time.Second
	release := sync.OnceFunc(r.block(r.row().Path))
	defer release()
	pct := 7
	done := make(chan error, 1)
	go func() {
		_, err := r.m.SetReserve(t.Context(), model.LiveStorageReserveUpdate{Pct: &pct})
		done <- err
	}()
	r.wait("the measure to hang", func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.hung > 0
	})
	if !r.m.setMu.TryLock() {
		t.Fatal("SetReserve holds the lock of the administration while it measures")
	}
	r.m.setMu.Unlock()
	if row := r.row(); row.ReservePct.Int64 != 7 {
		t.Fatalf("reserve %d", row.ReservePct.Int64)
	}
	release()
	must(t, <-done)
}
