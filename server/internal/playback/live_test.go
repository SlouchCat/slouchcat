package playback

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// Live TV counts to the limits of file playback (concept 28, T-26, AK-L-076, AK-L-166, AK-L-283,
// AK-L-330): the open live sessions count to the stream limits of profile and account under the
// same start lock, the watch time of live TV adds to the daily limit and the report, and the end
// of a profile's playback ends its live sessions. Package live is a fake here; the live side of the
// coupling is tested in package live.

// fakeLive is live TV for the tests: open sessions per profile and account, watch time per
// quarter hour.
type fakeLive struct {
	mu      sync.Mutex
	profile map[int64]int
	account map[int64]int
	played  map[int64]map[int64]int64 // profile → quarter → ms
	ended   []int64
}

func newFakeLive() *fakeLive {
	return &fakeLive{profile: map[int64]int{}, account: map[int64]int{}, played: map[int64]map[int64]int64{}}
}

func (l *fakeLive) add(p model.Profile, delta int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.profile[p.ID] += delta
	l.account[p.AccountID] += delta
}

func (l *fakeLive) ActiveStreams(profileID, accountID int64) (int, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.profile[profileID], l.account[accountID]
}

func (l *fakeLive) PlayedMs(_ context.Context, profileID int64, from, to time.Time) (int64, error) {
	var ms int64
	for q, v := range l.quarters(profileID) {
		if q*900_000 >= from.UnixMilli()/900_000*900_000 && q*900_000 < to.UnixMilli() {
			ms += v
		}
	}
	return ms, nil
}

func (l *fakeLive) PlayedByQuarter(_ context.Context, profileID int64, from, to time.Time) (map[int64]int64, error) {
	out := map[int64]int64{}
	for q, v := range l.quarters(profileID) {
		if q*900_000 >= from.UnixMilli() && q*900_000 < to.UnixMilli() {
			out[q] = v
		}
	}
	return out, nil
}

func (l *fakeLive) quarters(profileID int64) map[int64]int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[int64]int64{}
	for q, v := range l.played[profileID] {
		out[q] = v
	}
	return out
}

func (l *fakeLive) EndProfile(_ context.Context, profileID int64, _ string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ended = append(l.ended, profileID)
	return nil
}

// AK-L-076, AK-L-166: live and file count together, for the profile and for the account; a
// refused start changes no running stream, and there is no live limit of its own.
func TestLiveCountsToStreamLimits(t *testing.T) {
	t.Parallel()
	f := vistest.New(t)
	s := New(f.DB, vistest.Logger(), WithTokenKey(testKey))
	live := newFakeLive()
	s.SetLiveTV(live)
	ctx := context.Background()
	two := f.AddLimitedProfile(t, "Zwei", model.PlaybackLimits{MaxStreams: 2})

	if _, err := s.Start(ctx, browserSession(t, f, two), f.Rated(0).ID, model.PlaybackRequest{}); err != nil {
		t.Fatal(err)
	}
	live.add(two, 1) // one live session
	if _, err := s.Start(ctx, browserSession(t, f, two), f.Rated(6).ID, model.PlaybackRequest{}); !errors.Is(err, model.ErrStreamLimit) {
		t.Fatalf("film beside a film and a live session at limit 2: %v", err)
	}
	if _, _, err := s.AdmitLive(ctx, browserSession(t, f, two), nil); !errors.Is(err, model.ErrStreamLimit) {
		t.Fatalf("live beside a film and a live session at limit 2: %v", err)
	}
	live.add(two, -1)
	commit, release, err := s.AdmitLive(ctx, browserSession(t, f, two), nil)
	if err != nil {
		t.Fatalf("live beside one film at limit 2: %v", err)
	}
	commit(func() { live.add(two, 1) })
	release() // after commit: nothing left to release
	if r, a := s.starts.reserved(two.ID, two.AccountID); r != 0 || a != 0 {
		t.Errorf("reservations after commit: %d %d", r, a)
	}

	// The account cap counts the streams of all its profiles, live ones included.
	f.AddGuest(t)
	if _, err := f.DB.Write.Exec(`UPDATE accounts SET max_streams = 2 WHERE id = ?`, f.Guest.ID); err != nil {
		t.Fatal(err)
	}
	f.Guest.Limits = model.PlaybackLimits{MaxStreams: 2}
	pg, pg18 := f.PG, f.PG18
	pg.Effective, pg18.Effective = pg.Limits.Cap(f.Guest.Limits), pg18.Limits.Cap(f.Guest.Limits)
	if _, err := s.Start(ctx, browserSession(t, f, pg18), f.Rated(6).ID, model.PlaybackRequest{}); err != nil {
		t.Fatal(err)
	}
	live.add(pg18, 1)
	var sl *model.StreamLimitError
	if _, _, err := s.AdmitLive(ctx, browserSession(t, f, pg), nil); !errors.As(err, &sl) || sl.ActiveStreams != 2 || sl.MaxStreams != 2 {
		t.Fatalf("third stream of the account (film + live, then live): %v", err)
	}
	if _, err := s.Start(ctx, browserSession(t, f, pg), f.Rated(0).ID, model.PlaybackRequest{}); !errors.Is(err, model.ErrStreamLimit) {
		t.Fatalf("third stream of the account (film + live, then film): %v", err)
	}
	if p, a := live.ActiveStreams(pg18.ID, pg18.AccountID); p != 1 || a != 1 {
		t.Errorf("the refusal changed the live streams: %d %d", p, a)
	}
}

// AK-L-283: 50 starts at once under an account cap of 1, half film and half live: exactly one
// gets the stream, the count runs both ways under the same start lock.
func TestLiveAndFileStartsShareTheStartLock(t *testing.T) {
	t.Parallel()
	f := vistest.New(t)
	f.AddGuest(t)
	if _, err := f.DB.Write.Exec(`UPDATE accounts SET max_streams = 1 WHERE id = ?`, f.Guest.ID); err != nil {
		t.Fatal(err)
	}
	f.Guest.Limits = model.PlaybackLimits{MaxStreams: 1}
	pg, pg18 := f.PG, f.PG18
	pg.Effective, pg18.Effective = pg.Limits.Cap(f.Guest.Limits), pg18.Limits.Cap(f.Guest.Limits)
	s := New(f.DB, vistest.Logger(), WithTokenKey(testKey))
	live := newFakeLive()
	s.SetLiveTV(live)
	ctx := context.Background()
	m := f.Rated(0)
	sessions := make([]model.Session, 50)
	for i := range sessions {
		p := pg
		if i%2 == 1 {
			p = pg18
		}
		sessions[i] = browserSession(t, f, p)
	}
	var ok, refused atomic.Int64
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			var err error
			if i%2 == 0 {
				_, err = s.Start(ctx, sessions[i], m.ID, model.PlaybackRequest{})
			} else {
				var commit func(func())
				var release func()
				commit, release, err = s.AdmitLive(ctx, sessions[i], nil)
				if err == nil {
					commit(func() { live.add(sessions[i].Profile, 1) })
					release()
				}
			}
			switch {
			case err == nil:
				ok.Add(1)
			case errors.Is(err, model.ErrStreamLimit):
				refused.Add(1)
			default:
				t.Errorf("start %d: %v", i, err)
			}
		})
	}
	wg.Wait()
	if ok.Load() != 1 || refused.Load() != 49 {
		t.Fatalf("admitted %d, refused %d; want 1 and 49", ok.Load(), refused.Load())
	}
}

// AK-L-330: a new live session of the same device and profile ends the open one under the start
// lock before the limit counts, so the viewer is not locked out.
func TestAdmitLiveReplacesBeforeCounting(t *testing.T) {
	t.Parallel()
	f := vistest.New(t)
	s := New(f.DB, vistest.Logger(), WithTokenKey(testKey))
	live := newFakeLive()
	s.SetLiveTV(live)
	one := f.AddLimitedProfile(t, "Eins", model.PlaybackLimits{MaxStreams: 1})
	live.add(one, 1)
	replaced := false
	commit, _, err := s.AdmitLive(context.Background(), browserSession(t, f, one), func() {
		replaced = true
		live.add(one, -1)
	})
	if err != nil || !replaced {
		t.Fatalf("admit with replace: %v (replaced %v)", err, replaced)
	}
	commit(func() { live.add(one, 1) })
	if p, _ := live.ActiveStreams(one.ID, one.AccountID); p != 1 {
		t.Errorf("live streams = %d", p)
	}
}

// AK-L-076, AK-L-168, AK-L-318: the watch time of live TV counts to the daily limit and to the
// report (without a channel); at the limit the live start is refused like a film, and the end of
// the profile's playback ends its live sessions.
func TestLiveWatchTimeCountsToTheLimit(t *testing.T) {
	t.Parallel()
	f := vistest.New(t)
	now := time.Date(2026, 11, 29, 20, 0, 0, 0, zurich)
	clock := &manualClock{now: now}
	s := New(f.DB, vistest.Logger(), WithClock(clock.Now), WithTokenKey(testKey))
	live := newFakeLive()
	s.SetLiveTV(live)
	ctx := context.Background()
	kid := f.AddLimitedProfile(t, "Kind", model.PlaybackLimits{WatchLimitMinutes: 30})
	q := now.UnixMilli() / 900_000
	live.played[kid.ID] = map[int64]int64{q - 1: 20 * 60_000, q: 9 * 60_000}

	wt, err := s.WatchTime(ctx, kid, now)
	if err != nil || wt == nil || wt.UsedMinutes != 29 || wt.RemainingMinutes != 1 {
		t.Fatalf("watch time = %+v, %v", wt, err)
	}
	live.played[kid.ID][q] += 60_000
	if _, _, err := s.AdmitLive(ctx, browserSession(t, f, kid), nil); !errors.Is(err, model.ErrWatchLimit) {
		t.Fatalf("live start at the limit: %v", err)
	}
	if _, err := s.Start(ctx, browserSession(t, f, kid), f.Rated(0).ID, model.PlaybackRequest{}); !errors.Is(err, model.ErrWatchLimit) {
		t.Fatalf("film start at the limit: %v", err)
	}
	rep, err := s.WatchReport(ctx, browserSession(t, f, f.P18), kid.ID, 1)
	if err != nil || len(rep.Days) != 1 || rep.Days[0].Minutes != 30 {
		t.Fatalf("report = %+v, %v", rep, err)
	}
	if _, err := s.checkWatchLimit(ctx, kid); err != nil {
		t.Fatal(err)
	}
	if len(live.ended) != 1 || live.ended[0] != kid.ID {
		t.Errorf("live sessions ended for %v", live.ended)
	}
}
