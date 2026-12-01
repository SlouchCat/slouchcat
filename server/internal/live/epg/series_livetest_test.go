//go:build livetest

package epg

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store"
)

// TestGuideSeriesSim (stage 6, Z-20, the data of AK-L-363): the set "serien" of the simulator,
// imported over HTTP from a base that crosses the autumn clock change of 2026, gives the series its
// airings: the same local time before and after the change, the night programme over midnight, the
// reruns the source marks, the programme on the second channel, and neither «Testserie Delta» nor
// the similar title «Testserie Beta (Wh.)».
func TestGuideSeriesSim(t *testing.T) {
	base := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)
	sim := impSim(t)
	sim.SetGuide("serien", livetest.GuideConfig{Guide: livetest.GuideSeries, Base: base})
	h := newImpHarness(t, func(h *impHarness) { h.now = base })
	src, err := h.svc.CreateEPGSource(h.ctx, model.LiveEPGSourceWrite{Kind: impPtr(kindURL), Name: impPtr("Serien"),
		URL: impPtr(sim.URL("/epg/serien.xml"))})
	if err != nil {
		t.Fatal(err)
	}
	one := h.channel("Serienkanal 1", src.ID, livetest.SeriesChannels[0].ID)
	two := h.channel("Serienkanal 2", src.ID, livetest.SeriesChannels[1].ID)
	h.importNow(src.ID, payload{Trigger: triggerManual})
	if r := h.lastRun(src.ID); r.Outcome != outcomeOK {
		t.Fatalf("import %+v", r)
	}
	g := NewGuide(GuideOptions{DB: h.db, EPG: func() (*store.EPGDB, error) { return h.svc.epg, nil }, Log: impLog()}).
		WithClock(func() time.Time { return base })
	t.Cleanup(g.Close)
	rs := RecordingSeries{Guide: g}

	airings, err := rs.Airings(h.ctx, "testserie beta", []int64{one, two}, base, base.AddDate(0, 0, 6))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, a := range airings {
		ch := map[int64]string{one: "1", two: "2"}[a.ChannelID]
		got = append(got, fmt.Sprintf("%s %s-%s %s rerun=%v", ch, a.Start.Format("01-02T15:04Z"), a.Stop.Format("15:04Z"), a.EpisodeNS, a.Rerun))
	}
	var want []string
	for d := range livetest.SeriesDays {
		// 20:15 in Zurich: 18:15 UTC in summer time (22 to 24 October), 19:15 UTC from 25 October.
		off := 2
		if d >= 3 {
			off = 1
		}
		day := base.AddDate(0, 0, d)
		at := func(h, m int) time.Time {
			return day.Add(time.Duration(h-off)*time.Hour + time.Duration(m)*time.Minute)
		}
		want = append(want, fmt.Sprintf("1 %s-%s 0.%d. rerun=false", at(20, 15).Format("01-02T15:04Z"), at(21, 0).Format("15:04Z"), d),
			fmt.Sprintf("2 %s-%s  rerun=false", at(20, 15).Format("01-02T15:04Z"), at(21, 0).Format("15:04Z")))
		night := fmt.Sprintf("1 %s-%s ", at(23, 30).Format("01-02T15:04Z"), at(24, 15).Format("15:04Z"))
		if d == 0 {
			want = append(want, night+" rerun=false")
		} else {
			want = append(want, night+fmt.Sprintf("0.%d. rerun=true", d-1))
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("airings\n%v\nwant\n%v", got, want)
	}
	reruns, err := rs.MarksReruns(h.ctx, []int64{one, two})
	if err != nil || !reruns[one] || reruns[two] {
		t.Fatalf("channels marking reruns %v, %v", reruns, err)
	}
}
