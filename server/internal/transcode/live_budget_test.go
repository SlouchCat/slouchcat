package transcode

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"
)

// The budget interface of live TV (AK-L-077, AK-L-033 regression part, AK-L-287, AK-L-030 budget
// part): reserve, rebook, release; live stays within its share, never preempts a film, preempts
// only download leases, waits at most the admission wait.

func TestLiveReservationReserveRebookRelease(t *testing.T) {
	m := newTestManager(t, "exec sleep 30\n", 8, time.Minute) // the QSV budget of the reference
	ctx := context.Background()
	r, err := m.ReserveLive(ctx, "L1", 2)
	if err != nil {
		t.Fatal(err)
	}
	if st := m.Stats(); st.LiveUsed != 2 || st.LiveReservations != 1 || st.LiveShare != 4 || st.Used != 0 {
		t.Fatalf("after reserve: %+v", st)
	}
	// Switching channels rebooks the same reservation: still one reservation.
	for _, c := range []float64{LiveCostAudio, 1.5, 2, LiveCostAudio} {
		if err := r.Rebook(ctx, c); err != nil {
			t.Fatalf("rebook to %v: %v", c, err)
		}
		if st := m.Stats(); st.LiveUsed != c || st.LiveReservations != 1 || r.Cost() != c {
			t.Fatalf("after rebook to %v: %+v", c, st)
		}
	}
	r.Release()
	r.Release() // idempotent
	if st := m.Stats(); st.LiveUsed != 0 || st.LiveReservations != 0 {
		t.Fatalf("after release: %+v", st)
	}
	if err := r.Rebook(ctx, 1); !errors.Is(err, ErrReservationReleased) {
		t.Fatalf("rebook after release: %v", err)
	}
	if _, err := m.ReserveLive(ctx, "../x", 1); err == nil {
		t.Error("unsafe owner accepted")
	}
	if _, err := m.ReserveLive(ctx, "L2", 0); err == nil {
		t.Error("zero cost accepted")
	}
}

func TestLiveStaysWithinItsShare(t *testing.T) {
	m := newTestManager(t, "exec sleep 30\n", 8, time.Minute)
	ctx := context.Background()
	a, err := m.ReserveLive(ctx, "A", 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ReserveLive(ctx, "B", 2); err != nil {
		t.Fatal(err)
	}
	// Two video transcodes fill the half of 8: the third waits the admission wait, then ErrBusy,
	// although the budget has 4 free units (no borrowing, E-28-14 (a)).
	start := time.Now()
	if _, err := m.ReserveLive(ctx, "C", 2); !errors.Is(err, ErrBusy) {
		t.Fatalf("third video transcode: %v, want ErrBusy", err)
	}
	if d := time.Since(start); d < 250*time.Millisecond || d > 5*time.Second {
		t.Errorf("ErrBusy after %v, want after the admission wait", d)
	}
	// An increase beyond the share fails and keeps the reservation.
	if err := a.Rebook(ctx, 3); !errors.Is(err, ErrBusy) {
		t.Fatalf("rebook beyond the share: %v", err)
	}
	if a.Cost() != 2 {
		t.Fatalf("failed rebook changed the reservation to %v", a.Cost())
	}
	// The share has no room left, so even an audio transcode (0.25) waits and is refused.
	if _, err := m.ReserveLive(ctx, "D", LiveCostAudio); !errors.Is(err, ErrBusy) {
		t.Fatalf("audio transcode over the share: %v", err)
	}
	// A waiting reservation is admitted as soon as another is released.
	m.admitWait = 5 * time.Second
	got := make(chan error, 1)
	go func() {
		_, err := m.ReserveLive(ctx, "E", 2)
		got <- err
	}()
	time.Sleep(100 * time.Millisecond)
	a.Release()
	if err := <-got; err != nil {
		t.Fatalf("waiting reservation: %v", err)
	}
	// A canceled context ends the wait.
	cctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if _, err := m.ReserveLive(cctx, "F", 2); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("canceled wait: %v", err)
	}
}

func TestLiveShareSetting(t *testing.T) {
	m := newTestManager(t, "exec sleep 30\n", 8, time.Minute)
	ctx := context.Background()
	for _, bad := range []int{-1, 101} {
		if err := m.SetLiveShare(bad); err == nil {
			t.Errorf("share %d accepted", bad)
		}
	}
	if err := m.SetLiveShare(0); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := m.ReserveLive(ctx, "A", LiveCostAudio); !errors.Is(err, ErrBusy) || time.Since(start) > 100*time.Millisecond {
		t.Fatalf("share 0: %v after %v, want ErrBusy at once", err, time.Since(start))
	}
	if err := m.SetLiveShare(100); err != nil {
		t.Fatal(err)
	}
	for i := range 4 {
		if _, err := m.ReserveLive(ctx, "V"+strconv.Itoa(i), 2); err != nil {
			t.Fatalf("share 100 %%, transcode %d: %v", i, err)
		}
	}
	if st := m.Stats(); st.LiveUsed != 8 || st.LiveShare != 8 {
		t.Fatalf("share 100 %%: %+v", st)
	}
}

func TestLiveNeverPreemptsAFilm(t *testing.T) {
	m := newTestManager(t, "exec sleep 30\n", 8, time.Minute)
	ctx := context.Background()
	src := videoSource("hevc", 1920, 1080, "", sec(20))
	p := testPlan(t, src) // cost 2
	for _, id := range []string{"F1", "F2", "F3"} {
		if _, err := m.Start(ctx, id, src, p, 0); err != nil {
			t.Fatal(err)
		}
	}
	// Films hold 6 of 8: live gets 2 although its share is 4 (the share is a cap, not a minimum).
	r, err := m.ReserveLive(ctx, "L1", 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ReserveLive(ctx, "L2", LiveCostAudio); !errors.Is(err, ErrBusy) {
		t.Fatalf("live beyond the free budget: %v, want ErrBusy", err)
	}
	st := m.Stats()
	if st.Used != 6 || st.Running != 3 || st.LiveUsed != 2 {
		t.Fatalf("a film was touched: %+v", st)
	}
	// A film still starts when live holds less than its share and the budget has room...
	r.Release()
	if _, err := m.Start(ctx, "F4", src, p, 0); err != nil {
		t.Fatalf("film next to live: %v", err)
	}
	// ...and with films holding the whole budget, live waits and is refused, films keep running.
	if _, err := m.ReserveLive(ctx, "L3", LiveCostAudio); !errors.Is(err, ErrBusy) {
		t.Fatalf("live with a full budget: %v", err)
	}
	if st := m.Stats(); st.Used != 8 || st.Running != 4 {
		t.Fatalf("films after a refused live reservation: %+v", st)
	}
}

func TestFilmStartCountsLiveUnitsAndGoesFirst(t *testing.T) {
	m := newTestManager(t, "exec sleep 30\n", 4, time.Minute)
	ctx := context.Background()
	src := videoSource("hevc", 1920, 1080, "", sec(20))
	p := testPlan(t, src)
	l, err := m.ReserveLive(ctx, "L1", 2) // the whole share of 4
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Start(ctx, "F1", src, p, 0); err != nil {
		t.Fatal(err)
	}
	// Budget full (2 film + 2 live): a film waits; a live reservation behind it waits too and the
	// film is admitted first when units come free.
	m.admitWait = 5 * time.Second
	film := make(chan error, 1)
	go func() {
		_, err := m.Start(ctx, "F2", src, p, 0)
		film <- err
	}()
	waitFor(t, "film waiting", func() bool { m.mu.Lock(); defer m.mu.Unlock(); return len(m.waiting) == 1 })
	live := make(chan error, 1)
	go func() {
		_, err := m.ReserveLive(ctx, "L2", 2)
		live <- err
	}()
	waitFor(t, "live waiting", func() bool { m.mu.Lock(); defer m.mu.Unlock(); return len(m.liveWaiting) == 1 })
	l.Release()
	if err := <-film; err != nil {
		t.Fatalf("waiting film: %v", err)
	}
	m.Stop("F1")
	if err := <-live; err != nil {
		t.Fatalf("waiting live after the film: %v", err)
	}
}

func TestLiveAloneOnASmallBudget(t *testing.T) {
	// The software backend on 2 cores: budget 1, share 0.5, one video transcode costs 2. It runs
	// when nothing else holds units, for live or for a film, never both (04 7.6).
	m := newTestManager(t, "exec sleep 30\n", 1, time.Minute)
	ctx := context.Background()
	r, err := m.ReserveLive(ctx, "L1", 2)
	if err != nil {
		t.Fatalf("oversized live transcode alone: %v", err)
	}
	src := videoSource("hevc", 1920, 1080, "", sec(20))
	if _, err := m.Start(ctx, "F1", src, testPlan(t, src), 0); !errors.Is(err, ErrBusy) {
		t.Fatalf("film next to the oversized live transcode: %v", err)
	}
	if _, err := m.ReserveLive(ctx, "L2", LiveCostAudio); !errors.Is(err, ErrBusy) {
		t.Fatalf("second live next to the oversized one: %v", err)
	}
	r.Release()
	if _, err := m.Start(ctx, "F2", src, testPlan(t, src), 0); err != nil {
		t.Fatalf("film after release: %v", err)
	}
	if _, err := m.ReserveLive(ctx, "L3", 2); !errors.Is(err, ErrBusy) {
		t.Fatalf("live next to a film on budget 1: %v", err)
	}
}

func TestLivePreemptsOnlyDownloads(t *testing.T) {
	m := newTestManager(t, "exec sleep 30\n", 4, time.Minute)
	ctx := context.Background()
	d1, err := m.AcquireDownload(ctx, "D1", 2)
	if err != nil {
		t.Fatal(err)
	}
	d2, err := m.AcquireDownload(ctx, "D2", 2)
	if err != nil {
		t.Fatal(err)
	}
	m.admitWait = 5 * time.Second
	got := make(chan error, 1)
	go func() {
		_, err := m.ReserveLive(ctx, "L1", 2)
		got <- err
	}()
	// The newest download is preempted (the existing rule), the older keeps running.
	select {
	case <-d2.Preempted():
	case <-time.After(3 * time.Second):
		t.Fatal("download not preempted for live")
	}
	select {
	case <-d1.Preempted():
		t.Fatal("older download preempted although one was enough")
	default:
	}
	d2.Release()
	if err := <-got; err != nil {
		t.Fatalf("live after the preemption: %v", err)
	}
	// A new download waits while live and the remaining download fill the budget.
	cctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	if _, err := m.AcquireDownload(cctx, "D3", 1); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("download over the budget: %v", err)
	}
}

func TestLiveReservationsUnderRace(t *testing.T) {
	// 100 switches of 20 sessions with mixed costs (AK-L-030 budget part): every unit comes back.
	m := newTestManager(t, "exec sleep 30\n", 8, time.Minute)
	ctx := context.Background()
	costs := []float64{LiveCostAudio, 1.5, 2}
	var wg sync.WaitGroup
	for s := range 20 {
		wg.Go(func() {
			r, err := m.ReserveLive(ctx, "S"+strconv.Itoa(s), LiveCostAudio)
			if err != nil {
				return // busy is allowed under load
			}
			defer r.Release()
			for i := range 5 {
				_ = r.Rebook(ctx, costs[(s+i)%len(costs)])
			}
		})
	}
	wg.Wait()
	if st := m.Stats(); st.LiveUsed != 0 || st.LiveReservations != 0 {
		t.Fatalf("budget not back at its start value: %+v", st)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.liveWaiting) != 0 {
		t.Fatalf("%d live waiters left", len(m.liveWaiting))
	}
}
