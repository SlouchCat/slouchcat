package playback

import (
	"context"
	"errors"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// Concept 31 section 14 (K31-F-61): a TV stream counts as one stream toward «gleichzeitige Ströme».
// With maxStreams 1 a running TV stream refuses a film start (through the OnExtraStreams hook), and
// a running film shows in CountStreams, which the live service checks a TV start against.
func TestExtraStreamsLimitBothWays(t *testing.T) {
	t.Parallel()
	f := vistest.New(t)
	s := New(f.DB, vistest.Logger(), WithTokenKey(testKey))
	ctx := context.Background()
	one := f.AddLimitedProfile(t, "One", model.PlaybackLimits{MaxStreams: 1})
	session := browserSession(t, f, one)
	m6, m12 := f.Rated(6), f.Rated(12)

	// TV first: the film is refused with the TV stream counted.
	tv := map[int64]int{one.ID: 1}
	s.OnExtraStreams(func(profileID, _ int64) (int, int) { return tv[profileID], 0 })
	_, err := s.Start(ctx, session, m6.ID, model.PlaybackRequest{})
	var sl *model.StreamLimitError
	if !errors.As(err, &sl) || *sl != (model.StreamLimitError{MaxStreams: 1, ActiveStreams: 1}) {
		t.Fatalf("film while TV runs: %v; want StreamLimitError 1/1", err)
	}
	// Another profile of the account is not touched by this profile's TV stream.
	if _, err := s.Start(ctx, browserSession(t, f, f.P18), m6.ID, model.PlaybackRequest{}); err != nil {
		t.Errorf("other profile while TV runs: %v", err)
	}

	// Film first: TV ends, the film starts, CountStreams reports it for the TV check.
	tv[one.ID] = 0
	if _, err := s.Start(ctx, session, m12.ID, model.PlaybackRequest{}); err != nil {
		t.Fatalf("film after TV ended: %v", err)
	}
	profile, account, err := s.CountStreams(ctx, session, s.now())
	if err != nil {
		t.Fatal(err)
	}
	if profile != 1 || account != 0 {
		t.Errorf("CountStreams = %d, %d; want 1 for the profile, 0 for the account without a cap", profile, account)
	}
}

// The guest cap counts the TV streams of all the account's profiles through the hook as well.
func TestExtraStreamsGuestAccountCap(t *testing.T) {
	t.Parallel()
	f := vistest.New(t)
	f.AddGuest(t)
	if _, err := f.DB.Write.Exec(`UPDATE accounts SET max_streams = 1 WHERE id = ?`, f.Guest.ID); err != nil {
		t.Fatal(err)
	}
	f.Guest.Limits = model.PlaybackLimits{MaxStreams: 1}
	pg := f.PG
	pg.Effective = pg.Limits.Cap(f.Guest.Limits)
	s := New(f.DB, vistest.Logger(), WithTokenKey(testKey))
	ctx := context.Background()
	session := browserSession(t, f, pg)

	s.OnExtraStreams(func(_, accountID int64) (int, int) {
		if accountID == f.Guest.ID {
			return 0, 1 // a TV stream on another profile of the guest
		}
		return 0, 0
	})
	_, err := s.Start(ctx, session, f.Rated(0).ID, model.PlaybackRequest{})
	var sl *model.StreamLimitError
	if !errors.As(err, &sl) || *sl != (model.StreamLimitError{MaxStreams: 1, ActiveStreams: 1}) {
		t.Fatalf("guest film while TV runs on the account: %v", err)
	}
	s.OnExtraStreams(nil)
	if _, err := s.Start(ctx, session, f.Rated(0).ID, model.PlaybackRequest{}); err != nil {
		t.Fatalf("guest film without TV: %v", err)
	}
	profile, account, err := s.CountStreams(ctx, session, s.now())
	if err != nil {
		t.Fatal(err)
	}
	if account != 1 {
		t.Errorf("CountStreams account = %d, want 1 (profile %d)", account, profile)
	}
}

// K31-N-09: without a hook, or with one that reports nothing, the limits count as before: one
// stream allowed, the second refused; and a profile without limits never calls the hook.
func TestExtraStreamsWithoutHookUnchanged(t *testing.T) {
	t.Parallel()
	f := vistest.New(t)
	ctx := context.Background()
	m6, m12 := f.Rated(6), f.Rated(12)
	for _, hook := range []bool{false, true} {
		s := New(f.DB, vistest.Logger(), WithTokenKey(testKey))
		calls := 0
		if hook {
			s.OnExtraStreams(func(int64, int64) (int, int) { calls++; return 0, 0 })
		}
		one := f.AddLimitedProfile(t, "One", model.PlaybackLimits{MaxStreams: 1})
		if _, err := s.Start(ctx, browserSession(t, f, one), m6.ID, model.PlaybackRequest{}); err != nil {
			t.Fatalf("hook %v, first stream: %v", hook, err)
		}
		if _, err := s.Start(ctx, browserSession(t, f, one), m12.ID, model.PlaybackRequest{}); !errors.Is(err, model.ErrStreamLimit) {
			t.Errorf("hook %v, second stream: %v; want the stream limit", hook, err)
		}
		before := calls
		if _, err := s.Start(ctx, browserSession(t, f, f.P18), m6.ID, model.PlaybackRequest{}); err != nil {
			t.Errorf("hook %v, profile without limits: %v", hook, err)
		}
		if calls != before {
			t.Errorf("hook called %d times for a profile without limits", calls-before)
		}
		profile, account, err := s.CountStreams(ctx, browserSession(t, f, f.P18), s.now())
		if err != nil || profile != 0 || account != 0 {
			t.Errorf("CountStreams without limits = %d, %d, %v; want zeros", profile, account, err)
		}
	}
}
