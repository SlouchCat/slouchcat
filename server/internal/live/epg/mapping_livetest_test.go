//go:build livetest

package epg

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestMapSim (AK-L-105, AK-L-106 against the simulator): the channel list of the simulator and
// its small guide share the tvg-ids testsender-001.livetest and on. After the list and the guide
// the five channels of the guide are mapped by tvg-id and have programmes; the other channels of
// the list have similar names in the guide and get suggestions only; the list offers its url-tvg
// without fetching it until an EPG source has its site (Z-6).
func TestMapSim(t *testing.T) {
	sim := impSim(t)
	sim.SetGuide("klein", livetest.GuideConfig{Guide: livetest.GuideSmall, Base: impNow.Truncate(24 * time.Hour)})
	h, m := newMapHarness(t)
	m.Watch(h.cat)
	src, err := h.cat.CreateSource(h.ctx, model.LiveSourceWrite{Kind: impPtr("m3u_url"), Name: impPtr("Simulator"),
		URL: impPtr(sim.URL("/m3u/valid-100.m3u"))})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.cat.RunImport(h.ctx, src.ID, "manual"); err != nil {
		t.Fatal(err)
	}
	site := strings.TrimSuffix(sim.URL("/"), "/")
	if got, err := h.cat.Source(h.ctx, src.ID); err != nil || got.EPGOffer != site {
		t.Fatalf("offer %q %v, want %q", got.EPGOffer, err, site)
	}
	a := h.urlSource("Simulator", sim.URL("/epg/klein.xml"))
	h.importNow(a, payload{Trigger: triggerManual})
	if r := h.lastRun(a); r.Outcome != outcomeOK {
		t.Fatalf("guide %+v", r)
	}
	for c := 1; c <= livetest.SmallChannels; c++ {
		id := fmt.Sprintf("testsender-%03d.livetest", c)
		if n := h.count(`SELECT count(*) FROM live_channel_epg e JOIN live_channel_streams s ON s.channel_id = e.channel_id
			WHERE s.source_id = ? AND s.tvg_id = ? AND e.mode = 'auto' AND e.reason = 'tvg_id' AND e.source_id = ? AND e.xmltv_id = ?`,
			src.ID, id, a, id); n != 1 {
			t.Errorf("%s: not mapped by its tvg-id", id)
		}
		if n := h.mapProgrammes(a, id); n == 0 {
			t.Errorf("%s: no programmes", id)
		}
	}
	p := mapPage(t, m, h)
	if p.Counts.Auto != livetest.SmallChannels || p.Counts.Manual != 0 || p.Counts.Auto+p.Counts.Suggested+p.Counts.Missing != p.Counts.All {
		t.Fatalf("counts %+v", p.Counts)
	}
	if p.Counts.Suggested == 0 {
		t.Error("no suggestion by a similar name")
	}
	if n := h.count(`SELECT count(*) FROM live_channel_epg WHERE mode <> 'auto' OR reason <> 'tvg_id'`); n != 0 {
		t.Errorf("%d mappings by a name", n)
	}
	// The guide source has the site of the offer now: the offer is taken.
	if got, err := h.cat.Source(h.ctx, src.ID); err != nil || got.EPGOffer != "" {
		t.Fatalf("offer %q %v after an EPG source of its site", got.EPGOffer, err)
	}
	if u, err := h.cat.EPGOfferURL(h.ctx, src.ID); err != nil || u != sim.URL("/epg/livetest.xml") {
		t.Errorf("address %q %v", u, err)
	}
	if n := len(sim.Requests("/epg/livetest.xml")); n != 0 {
		t.Errorf("the offer was fetched %d times", n)
	}
}
