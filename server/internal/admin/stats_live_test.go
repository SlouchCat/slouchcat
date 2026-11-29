package admin

import (
	"context"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The statistics count the watch time of live TV per profile, without a channel (concept 28,
// 03 DR-12, LTV-Q-12.16, AK-L-168): it adds to the played time and the plays of the profile and to
// the watch-time grid; the titles, modes and devices stay those of the titles.

type fakeLiveWatch struct {
	profiles []model.StatProfile
	quarters map[int64]int64
}

func (f fakeLiveWatch) WatchByProfile(context.Context, int64, int64) ([]model.StatProfile, error) {
	return f.profiles, nil
}

func (f fakeLiveWatch) WatchByQuarter(context.Context, int64, int64) (map[int64]int64, error) {
	return f.quarters, nil
}

func TestStatsAddLiveWatchTime(t *testing.T) {
	ctx := context.Background()
	st := newStack(t, "0.9.0")
	st.svc.now = func() time.Time { return statsNow }
	st.svc.WithLocation(time.UTC)
	seedStats(t, st.db.Write)
	before, err := st.svc.Stats(ctx, 30)
	if err != nil {
		t.Fatal(err)
	}
	q := statsNow.Add(-time.Hour).UnixMilli() / quarterMs
	st.svc.WithLiveWatch(fakeLiveWatch{
		profiles: []model.StatProfile{
			{ProfileID: 2, ProfileName: "Kind", AccountEmail: "owner@example.test", WatchedMs: 10_000_000, Plays: 2},
			{ProfileID: 99, ProfileName: "Nur Live", AccountEmail: "live@example.test", WatchedMs: 5, Plays: 1},
		},
		quarters: map[int64]int64{q: 600_000},
	})
	got, err := st.svc.Stats(ctx, 30)
	if err != nil {
		t.Fatal(err)
	}
	if got.WatchTime[0].ProfileID != 2 {
		t.Fatalf("the profile with live TV is not first: %+v", got.WatchTime)
	}
	var kidBefore model.StatProfile
	for _, p := range before.WatchTime {
		if p.ProfileID == 2 {
			kidBefore = p
		}
	}
	if k := got.WatchTime[0]; k.WatchedMs != kidBefore.WatchedMs+10_000_000 || k.Plays != kidBefore.Plays+2 {
		t.Errorf("profile 2: %+v, before %+v", k, kidBefore)
	}
	if last := got.WatchTime[len(got.WatchTime)-1]; last.ProfileID != 99 || last.WatchedMs != 5 {
		t.Errorf("a profile with live TV only: %+v", got.WatchTime)
	}
	var sumBefore, sumAfter int64
	for i := range got.WatchTimeByQuarterHour {
		sumBefore += before.WatchTimeByQuarterHour[i]
		sumAfter += got.WatchTimeByQuarterHour[i]
	}
	if sumAfter != sumBefore+600_000 {
		t.Errorf("grid: %d before, %d after", sumBefore, sumAfter)
	}
	if len(got.TopTitles) != len(before.TopTitles) || got.Playback != before.Playback || len(got.Devices) != len(before.Devices) {
		t.Error("live TV changed the titles, modes or devices")
	}
}
