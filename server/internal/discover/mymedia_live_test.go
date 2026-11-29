package discover

import (
	"context"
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
