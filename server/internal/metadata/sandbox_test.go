package metadata

import (
	"context"
	"fmt"
	"testing"
)

// Guard test of sandbox mode in metadata (concept 29 8.1 and 8.4, ADR 0057): trailer.find leaves the
// YouTube search out in sandbox mode, as without a key: no search reaches the fake YouTube, the
// quota stays untouched, TMDB is still asked and the title is not left pending for the quota. With
// the switch off the same run searches.
func TestSandboxTrailerFindSkipsYouTube(t *testing.T) {
	t.Parallel()
	for _, sandbox := range []bool{false, true} {
		t.Run(fmt.Sprintf("sandbox=%v", sandbox), func(t *testing.T) {
			t.Parallel()
			e := newEnvWith(t, testKeys{tmdb: goodToken, youtube: ytKey})
			e.svc.sandbox = sandbox
			ctx := context.Background()
			e.addItem(t, itemSeed{id: idBySearch, title: "Searched Film", year: 2002})
			if err := e.svc.match(ctx, idBySearch); err != nil {
				t.Fatal(err)
			}
			tmdbBefore := e.tmdb.total()
			if err := e.svc.findTrailers(ctx, idBySearch); err != nil {
				t.Fatal(err)
			}
			if e.tmdb.total() == tmdbBefore {
				t.Error("the TMDB step was not asked")
			}
			searches := len(e.yt.searches())
			state, _ := e.trailerState(t, idBySearch)
			if sandbox {
				if searches != 0 || e.quota.Remaining() != youtubeDailyUnits {
					t.Errorf("sandbox: %d YouTube searches, quota %d; want 0 and untouched", searches, e.quota.Remaining())
				}
				if state == "pending" {
					t.Error("sandbox: the title stays pending for the quota")
				}
				return
			}
			if searches == 0 || state != "found" {
				t.Errorf("%d YouTube searches, state %s; want searches and found", searches, state)
			}
		})
	}
}
