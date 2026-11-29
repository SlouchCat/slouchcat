package discover

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// AK-L-018, E-28-16 (B): «Live-TV» is an entry of «Meine Medien» only for a profile with the
// effective right (its switch and its account's); the hiding of the place still applies.
func TestMyMediaLiveTVFollowsTheRight(t *testing.T) {
	t.Parallel()
	f := discoverFixture(t)
	s := New(f.DB, f.CacheDir, vistest.Logger())
	ctx := context.Background()
	exec(t, f, `UPDATE my_media SET hide_home = 0 WHERE key = 'livetv'`)
	exec(t, f, `UPDATE home_rows SET hidden = 0 WHERE id = 'libraries'`)
	has := func(p model.Profile) (side, home bool) {
		t.Helper()
		entries, err := s.MyMedia(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		page, err := s.Home(ctx, p, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range page.Rows {
			if r.Key == RowLibraries {
				home = slices.Contains(tileIDs(r.Media), model.MyMediaLiveTV)
			}
		}
		return slices.Contains(entryIDs(entries), model.MyMediaLiveTV), home
	}
	with := f.P18
	with.CanLiveTV = true
	capped := with
	capped.LiveCapped = []string{model.LiveCappedTV}
	for name, c := range map[string]struct {
		p    model.Profile
		want bool
	}{"without the right": {f.P18, false}, "with the right": {with, true}, "capped by the account": {capped, false}} {
		if side, home := has(c.p); side != c.want || home != c.want {
			t.Errorf("%s: side navigation %v, start page %v; want %v", name, side, home, c.want)
		}
	}
	exec(t, f, `UPDATE my_media SET hide_sidebar = 1, hide_home = 1 WHERE key = 'livetv'`)
	if side, home := has(with); side || home {
		t.Errorf("hidden entry: side navigation %v, start page %v", side, home)
	}
}

// liveCount is a LiveChannels with a fixed number of visible channels.
type liveCount struct {
	n   int
	err error
}

func (c liveCount) VisibleChannelCount(_ context.Context, p model.Profile) (int, error) {
	if !p.LiveTV() {
		return 0, nil
	}
	return c.n, c.err
}

// The entry «Live-TV» counts the visible channels in the side navigation and on the start page
// (before, it always said «0 Sender»); without the right there is no entry, on an error of the
// source the count is 0 like the radio's.
func TestMyMediaLiveTVCountsTheVisibleChannels(t *testing.T) {
	t.Parallel()
	f := discoverFixture(t)
	ctx := context.Background()
	exec(t, f, `UPDATE my_media SET hide_home = 0 WHERE key = 'livetv'`)
	exec(t, f, `UPDATE home_rows SET hidden = 0 WHERE id = 'libraries'`)
	with := f.P18
	with.CanLiveTV = true
	count := func(s *Service, p model.Profile) (side, home int, found bool) {
		t.Helper()
		entries, err := s.MyMedia(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		side, home = -1, -1
		for _, e := range entries {
			if e.Key == model.MyMediaLiveTV {
				side, found = e.Count, true
			}
		}
		page, err := s.Home(ctx, p, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range page.Rows {
			if r.Key != RowLibraries {
				continue
			}
			for _, m := range r.Media {
				if m.Key == model.MyMediaLiveTV {
					home = m.Count
				}
			}
		}
		return side, home, found
	}
	s := New(f.DB, f.CacheDir, vistest.Logger(), WithLiveChannels(liveCount{n: 106}))
	if side, home, _ := count(s, with); side != 106 || home != 106 {
		t.Errorf("with the right: side navigation %d, start page %d, want 106", side, home)
	}
	if _, _, found := count(s, f.P18); found {
		t.Error("without the right: an entry «Live-TV»")
	}
	failing := New(f.DB, f.CacheDir, vistest.Logger(), WithLiveChannels(liveCount{n: 106, err: errors.New("read failed")}))
	if side, home, _ := count(failing, with); side != 0 || home != 0 {
		t.Errorf("on an error of the source: %d, %d, want 0", side, home)
	}
}
