package playback

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// TestAdmitStreamCountsEverySource is K32-S-07 from the side of the library: AdmitStream sees the
// playback sessions and the streams of the hook (live TV and the recordings), and a film start sees
// a stream that AdmitStream registered through the hook.
func TestAdmitStreamCountsEverySource(t *testing.T) {
	t.Parallel()
	f := vistest.New(t)
	ctx := context.Background()
	s := New(f.DB, vistest.Logger(), WithTokenKey(testKey))
	one := f.AddLimitedProfile(t, "One", model.PlaybackLimits{MaxStreams: 1})
	session := browserSession(t, f, one)

	var mu sync.Mutex
	registered := map[int64]int{}
	s.OnExtraStreams(func(profileID, _ int64) (int, int) {
		mu.Lock()
		defer mu.Unlock()
		return registered[profileID], 0
	})
	admit := func(profile, _ int) error {
		if profile >= 1 {
			return &model.StreamLimitError{MaxStreams: 1, ActiveStreams: profile}
		}
		mu.Lock()
		registered[one.ID]++
		mu.Unlock()
		return nil
	}
	if err := s.AdmitStream(ctx, session, s.now(), admit); err != nil {
		t.Fatalf("first recording: %v", err)
	}
	if _, err := s.Start(ctx, session, f.Rated(0).ID, model.PlaybackRequest{}); !errors.Is(err, model.ErrStreamLimit) {
		t.Fatalf("film while a recording plays: %v, want the stream limit", err)
	}
	if err := s.AdmitStream(ctx, session, s.now(), admit); !errors.Is(err, model.ErrStreamLimit) {
		t.Fatalf("second recording: %v, want the stream limit", err)
	}
	mu.Lock()
	registered[one.ID] = 0
	mu.Unlock()
	if _, err := s.Start(ctx, session, f.Rated(0).ID, model.PlaybackRequest{}); err != nil {
		t.Fatalf("film alone: %v", err)
	}
	var seen int
	if err := s.AdmitStream(ctx, session, s.now(), func(profile, _ int) error { seen = profile; return nil }); err != nil || seen != 1 {
		t.Fatalf("AdmitStream with a film: %d, %v; want 1", seen, err)
	}
}

// Two starts at once under one limit: exactly one registers (the start lock), run with -race.
func TestAdmitStreamRace(t *testing.T) {
	t.Parallel()
	f := vistest.New(t)
	ctx := context.Background()
	s := New(f.DB, vistest.Logger(), WithTokenKey(testKey))
	one := f.AddLimitedProfile(t, "One", model.PlaybackLimits{MaxStreams: 1})
	session := browserSession(t, f, one)
	var running atomic.Int32
	s.OnExtraStreams(func(int64, int64) (int, int) { return int(running.Load()), 0 })
	var wg sync.WaitGroup
	var admitted atomic.Int32
	for range 8 {
		wg.Go(func() {
			err := s.AdmitStream(ctx, session, s.now(), func(profile, _ int) error {
				if profile >= 1 {
					return &model.StreamLimitError{MaxStreams: 1, ActiveStreams: profile}
				}
				running.Add(1)
				return nil
			})
			if err == nil {
				admitted.Add(1)
			}
		})
	}
	wg.Wait()
	if admitted.Load() != 1 {
		t.Fatalf("%d starts admitted, want 1", admitted.Load())
	}
}

// Without a limit AdmitStream runs with zeros and never asks the hook.
func TestAdmitStreamWithoutLimit(t *testing.T) {
	t.Parallel()
	f := vistest.New(t)
	s := New(f.DB, vistest.Logger(), WithTokenKey(testKey))
	calls := 0
	s.OnExtraStreams(func(int64, int64) (int, int) { calls++; return 5, 5 })
	free := f.AddLimitedProfile(t, "Free", model.PlaybackLimits{})
	var p, a int
	if err := s.AdmitStream(context.Background(), browserSession(t, f, free), s.now(), func(profile, account int) error {
		p, a = profile, account
		return nil
	}); err != nil || p != 0 || a != 0 || calls != 0 {
		t.Fatalf("AdmitStream = %d, %d, %v; %d hook calls", p, a, err, calls)
	}
}
