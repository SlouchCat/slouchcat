//go:build livetest

package live

import (
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestPreloadSkippedForRoomCounted is the counter of AK-L-361 (X-3, eighth addendum to question 37):
// every place is taken, so the preload of the neighbours stays away silently, and the counter
// «Vorladen mangels Platz unterlassen» rises; the viewer plays; the overview shows the count since
// the start of the server, without a channel.
func TestPreloadSkippedForRoomCounted(t *testing.T) {
	se := newSessEnv(t, sessOpt{})
	preTen(se, 9, livetest.Channel{})
	se.preConfig(true, 1, 4)
	se.res.setConfig(func(c *model.LiveConfig) { c.MaxIngests = 1 })
	if n := se.svc.PreloadsSkippedForRoom(); n != 0 {
		t.Fatalf("counter %d at the start", n)
	}
	k := se.preloader().k
	a := se.mustCreate(se.login(se.profile("A", model.PlaybackLimits{})), 5)
	deadline := time.Now().Add(3*time.Second + 4*k.dwell)
	for se.svc.PreloadsSkippedForRoom() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the counter did not rise while the preloads found no room")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := se.preloaded(); len(got) != 0 {
		t.Fatalf("preloaded %v beside a viewer on the only place", got)
	}
	if hb, err := a.beat(true); err != nil || hb.State != stateLive {
		t.Fatalf("viewer: %+v %v", hb, err)
	}
	var ov model.LiveOverview
	se.svc.preloadOverview(&ov)
	if ov.PreloadsSkippedForRoom == nil || *ov.PreloadsSkippedForRoom != se.svc.PreloadsSkippedForRoom() {
		t.Fatalf("overview %v, counter %d", ov.PreloadsSkippedForRoom, se.svc.PreloadsSkippedForRoom())
	}
}
