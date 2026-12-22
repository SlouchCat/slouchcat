package recording

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The statistics of the recordings (concept 32 package 8, section 16, DVR-019) on one fixed data set.
// The server's zone is Europe/Zurich and «now» is Saturday 19 December 2026, 12:00 there (11:00 UTC,
// on a quarter hour); the period of d days is [now - d·24 h, now], as admin.Stats computes it.

// statsZone is the zone of the statistics in these tests.
func statsZone(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// statsPeriod returns the bounds admin.Stats passes for a period of days days ending at now.
func statsPeriod(now time.Time, days int) (fromMs, toMs int64) {
	return now.Add(-time.Duration(days) * 24 * time.Hour).UnixMilli(), now.UnixMilli() + 1
}

// historyRow adds a row of the history as the planner writes it (a NULL outcome is a running
// recording), with no recording behind it: the statistics never read the recording of a row.
func (e *planEnv) historyRow(account int64, channel any, name, outcome string, ended time.Time, duration, played int64, deleted bool) {
	e.t.Helper()
	var out, end, del any
	if outcome != "" {
		out, end = outcome, ended.UnixMilli()
	}
	if deleted {
		del = ended.Add(time.Hour).UnixMilli()
	}
	e.exec(`INSERT INTO recording_history (account_id, channel_id, channel_name, kind, outcome, reason, started_at, ended_at,
		duration_ms, bytes, played_ms, deleted_at, created_at, updated_at) VALUES (?, ?, ?, 'single', ?, NULL, 1, ?, ?, 0, ?, ?, 1, 1)`,
		account, channel, name, out, end, duration, played, del)
}

// watchTime adds played time of a profile to the quarter hour that begins at start.
func (e *planEnv) watchTime(profile int64, start time.Time, played int64) {
	e.t.Helper()
	if start.UnixMilli()%quarterMs != 0 {
		e.t.Fatalf("%v is no quarter hour", start)
	}
	e.exec(`INSERT INTO recording_watch_time (profile_id, quarter, played_ms) VALUES (?, ?, ?)`, profile, start.UnixMilli()/quarterMs, played)
}

// seedStats writes the fixed data set. Account 3 (third@example.test, profile 30) has a recording, a
// row of the history 100 days ago and played time two days ago, so its deletion shows in the stock,
// the year and the week.
func seedStats(e *planEnv, now time.Time) {
	e.exec(`INSERT INTO accounts (id, email, password_hash, role, is_owner, live_tv, max_rating, created_at, updated_at)
		VALUES (3, 'third@example.test', 'x', 'user', 0, 1, 18, 1, 1)`)
	e.exec(`INSERT INTO profiles (id, account_id, name, max_rating, is_default, live_tv, created_at, updated_at) VALUES (30, 3, 'Dritt', 18, 1, 1, 1, 1)`)
	e.exec(`UPDATE accounts SET recording_quota_gb = 1 WHERE id = 2`)
	other := newKey(e.t)

	// The stock: what is on the disk of the store set now.
	ws, we := now.Add(-2*time.Hour), now.Add(-time.Hour)
	at := func(n int, state string, set map[string]any) {
		if _, ok := set["store_id"]; !ok {
			set["store_id"] = e.store
		}
		e.insert(n, state, ws, we, set)
	}
	at(1, model.RecordingCompleted, map[string]any{"bytes": 1000})
	at(2, model.RecordingIncomplete, map[string]any{"bytes": 2000, "reason": model.RecordingGap})
	at(3, model.RecordingCancelled, map[string]any{"bytes": 300, "reason": model.RecordingStoppedByUser, "account_id": 2, "profile_id": pGuest})
	at(4, model.RecordingRunning, map[string]any{"bytes": 400})
	at(5, model.RecordingFailed, map[string]any{"bytes": 50, "reason": model.RecordingSourceFailed})                                              // failed: no data
	at(6, model.RecordingCompleted, map[string]any{"bytes": 5000, "file_missing": 1})                                                             // «Datei fehlt»
	at(7, model.RecordingCompleted, map[string]any{"bytes": 7000, "deleting": 1})                                                                 // being deleted
	at(8, model.RecordingCancelled, map[string]any{"store_id": nil, "reason": model.RecordingStoppedByUser, "cancelled_marker": 1, "rule_id": 1}) // marker «abgesagt»
	at(9, model.RecordingPlanned, map[string]any{"store_id": nil})
	at(10, model.RecordingCompleted, map[string]any{"bytes": 9000, "store_id": other}) // an earlier store
	at(11, model.RecordingCompleted, map[string]any{"bytes": 10000, "account_id": 3, "profile_id": 30})
	for i, a := range []int64{1, 2} {
		e.exec(`INSERT INTO recording_rules (public_id, account_id, profile_id, sandbox_origin, channel_id, channel_name, title, series_key, created_at, updated_at)
			VALUES (?, ?, NULL, 0, 1, 'Eins', 'Serie', ?, 1, 1)`, fmt.Sprintf("01JRULE%019d", i), a, fmt.Sprintf("%032d", i))
	}

	// The history.
	midnight := time.Date(2026, 12, 19, 0, 0, 0, 0, now.Location())
	week := now.Add(-7 * 24 * time.Hour)
	e.historyRow(1, chOne, "Eins", model.RecordingCompleted, now, 3_600_000, 120_000, false)                         // now itself; two minutes: watched
	e.historyRow(1, chOne, "Eins", model.RecordingCompleted, now.Add(-2*time.Hour), 3_600_000, 119_999, false)       // just under two minutes
	e.historyRow(1, chTwo, "Zwei", model.RecordingIncomplete, midnight, 200_000, 100_000, false)                     // midnight; half: watched
	e.historyRow(2, chTwo, "Zwei", model.RecordingCancelled, midnight.Add(-time.Millisecond), 200_000, 99_999, true) // the day before; deleted
	e.historyRow(1, chOne, "Eins", model.RecordingFailed, now.Add(-3*time.Hour), 0, 0, false)
	e.historyRow(2, chHome, "Daheim", model.RecordingCompleted, week, 1000, 0, false)                            // first millisecond of the week
	e.historyRow(1, chOne, "Eins", model.RecordingCompleted, week.Add(-time.Millisecond), 60_000, 30_000, false) // just before the week
	e.historyRow(2, nil, "Weg", model.RecordingCompleted, now.Add(-20*24*time.Hour), 1000, 600, false)           // a deleted channel
	e.historyRow(1, chTwo, "Zwei", model.RecordingFailed, now.Add(-60*24*time.Hour), 0, 0, false)
	e.historyRow(3, chOne, "Eins", model.RecordingCompleted, now.Add(-100*24*time.Hour), 1000, 0, false)
	e.historyRow(1, chOne, "Eins", model.RecordingIncomplete, now.Add(-200*24*time.Hour), 5000, 0, false)
	e.historyRow(1, chOne, "Eins", model.RecordingCompleted, now.Add(-366*24*time.Hour), 1000, 1000, false) // older than a year
	e.historyRow(1, chOne, "Eins", "", time.Time{}, 0, 50_000, false)                                       // running: no end yet

	// The played time per profile and quarter hour.
	e.watchTime(pPrimary, now.Add(-time.Hour), 300_000)
	e.watchTime(pPrimary, now, 1000) // the quarter hour that begins now
	e.watchTime(pSecond, week, 100_000)
	e.watchTime(pSecond, week.Add(-15*time.Minute), 200_000) // begins before the week
	e.watchTime(pGuest, now.Add(-10*24*time.Hour), 500_000)
	e.watchTime(30, now.Add(-2*24*time.Hour), 50_000) // account 3 played, but no recording of it ended this week
}

// days returns the calendar days from first to last (YYYY-MM-DD) with the counts given by date.
func days(t *testing.T, first, last string, set map[string]model.RecordingStatsDay) []model.RecordingStatsDay {
	t.Helper()
	d, err := time.Parse(time.DateOnly, first)
	if err != nil {
		t.Fatal(err)
	}
	var out []model.RecordingStatsDay
	for ; d.Format(time.DateOnly) <= last; d = d.AddDate(0, 0, 1) {
		day := set[d.Format(time.DateOnly)]
		day.Date = d.Format(time.DateOnly)
		out = append(out, day)
	}
	return out
}

// Every value of section 16.3 on the fixed data set, for the four periods.
func TestStatsEveryValue(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	loc := statsZone(t)
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, loc)
	seedStats(e, now)

	gb := int64(1) << 30
	stock := model.RecordingStatsStock{
		// Completed, incomplete, cancelled with data, running and account 3's: not failed, not «Datei
		// fehlt», not being deleted, not the marker, not the planned one, not the earlier store.
		Recordings: 5, Bytes: 1000 + 2000 + 300 + 400 + 10000,
		// Of them the running one (V-5 of section 13.4); not the earlier store's, not a planned one.
		Running:   1,
		FreeBytes: 100 * gb, TotalBytes: 500 * gb,
		// As listLiveRecordingAccounts, by e-mail address: what the quota counts (a failed recording's
		// bytes too).
		Accounts: []model.RecordingStatsAccount{
			{AccountID: 2, Email: "guest@example.test", UsedBytes: 300, QuotaBytes: gb, Share: 300 / float64(gb)},
			{AccountID: 1, Email: "owner@example.test", UsedBytes: 3450, QuotaBytes: 50 * gb, Share: 3450 / float64(50*gb)},
			{AccountID: 3, Email: "third@example.test", UsedBytes: 10000, QuotaBytes: 50 * gb, Share: 10000 / float64(50*gb)},
		},
		SeriesRules: 2,
	}
	week := model.RecordingStatsPeriod{
		Days: days(t, "2026-12-12", "2026-12-19", map[string]model.RecordingStatsDay{
			"2026-12-12": {Completed: 1},
			"2026-12-18": {Cancelled: 1},
			"2026-12-19": {Completed: 2, Incomplete: 1, Failed: 1},
		}),
		ActiveAccounts: 3, // 1 and 2 by the history, 3 by its played time alone
		RecordedMs:     3_600_000 + 3_600_000 + 200_000 + 200_000 + 1000,
		PlayedMs:       300_000 + 1000 + 100_000 + 50_000,
		WithData:       5, Watched: 2, WatchedShare: 2.0 / 5,
		Completed: 3, Incomplete: 1, Failed: 1, Cancelled: 1,
		CompletedShare: 3.0 / 5, IncompleteShare: 1.0 / 5, FailedShare: 1.0 / 5,
		Channels: []model.RecordingStatsChannel{{Name: "Eins", Recordings: 2}, {Name: "Zwei", Recordings: 2}, {Name: "Daheim", Recordings: 1}},
	}
	month := model.RecordingStatsPeriod{
		Days: days(t, "2026-11-19", "2026-12-19", map[string]model.RecordingStatsDay{
			"2026-11-29": {Completed: 1},
			"2026-12-12": {Completed: 2},
			"2026-12-18": {Cancelled: 1},
			"2026-12-19": {Completed: 2, Incomplete: 1, Failed: 1},
		}),
		ActiveAccounts: 3,
		RecordedMs:     7_601_000 + 60_000 + 1000,
		PlayedMs:       451_000 + 200_000 + 500_000,
		WithData:       7, Watched: 4, WatchedShare: 4.0 / 7,
		Completed: 5, Incomplete: 1, Failed: 1, Cancelled: 1,
		CompletedShare: 5.0 / 7, IncompleteShare: 1.0 / 7, FailedShare: 1.0 / 7,
		Channels: []model.RecordingStatsChannel{{Name: "Eins", Recordings: 3}, {Name: "Zwei", Recordings: 2}, {Name: "Daheim", Recordings: 1}, {Name: "Weg", Recordings: 1}},
	}
	quarter := month
	quarter.Days = days(t, "2026-09-20", "2026-12-19", map[string]model.RecordingStatsDay{
		"2026-10-20": {Failed: 1},
		"2026-11-29": {Completed: 1},
		"2026-12-12": {Completed: 2},
		"2026-12-18": {Cancelled: 1},
		"2026-12-19": {Completed: 2, Incomplete: 1, Failed: 1},
	})
	quarter.Failed = 2
	quarter.CompletedShare, quarter.IncompleteShare, quarter.FailedShare = 5.0/8, 1.0/8, 2.0/8
	year := quarter
	year.Days = days(t, "2025-12-19", "2026-12-19", map[string]model.RecordingStatsDay{
		"2026-06-02": {Incomplete: 1},
		"2026-09-10": {Completed: 1},
		"2026-10-20": {Failed: 1},
		"2026-11-29": {Completed: 1},
		"2026-12-12": {Completed: 2},
		"2026-12-18": {Cancelled: 1},
		"2026-12-19": {Completed: 2, Incomplete: 1, Failed: 1},
	})
	year.RecordedMs += 1000 + 5000
	year.WithData, year.WatchedShare = 9, 4.0/9
	year.Completed, year.Incomplete = 6, 2
	year.CompletedShare, year.IncompleteShare, year.FailedShare = 6.0/10, 2.0/10, 2.0/10
	year.Channels = []model.RecordingStatsChannel{{Name: "Eins", Recordings: 5}, {Name: "Zwei", Recordings: 2}, {Name: "Daheim", Recordings: 1}, {Name: "Weg", Recordings: 1}}

	for _, c := range []struct {
		days int
		want model.RecordingStatsPeriod
	}{{7, week}, {30, month}, {90, quarter}, {365, year}} {
		from, to := statsPeriod(now, c.days)
		got, err := e.svc.Stats(e.ctx, from, to, loc)
		if err != nil {
			t.Fatal(err)
		}
		// The stock is the same in every period.
		if !reflect.DeepEqual(got.Stock, stock) {
			t.Errorf("%d days: stock\n got %+v\nwant %+v", c.days, got.Stock, stock)
		}
		if !reflect.DeepEqual(got.Period, c.want) {
			t.Errorf("%d days: period\n got %+v\nwant %+v", c.days, got.Period, c.want)
		}
		// The days add up to the outcomes.
		var sum model.RecordingStatsDay
		for _, d := range got.Period.Days {
			sum.Completed, sum.Incomplete, sum.Failed, sum.Cancelled = sum.Completed+d.Completed, sum.Incomplete+d.Incomplete,
				sum.Failed+d.Failed, sum.Cancelled+d.Cancelled
		}
		if sum.Completed != got.Period.Completed || sum.Incomplete != got.Period.Incomplete || sum.Failed != got.Period.Failed ||
			sum.Cancelled != got.Period.Cancelled || len(got.Period.Days) != c.days+1 {
			t.Errorf("%d days: %d days add up to %+v, want %d days and the outcomes", c.days, len(got.Period.Days), sum, c.days+1)
		}
	}
}

// A recording that is deleted leaves the stock and stays in the history with the played time it had,
// before and after its files and its row are gone.
func TestStatsDeletedRecording(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	loc := statsZone(t)
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, loc) // e.stored ends on 1 December
	id, _ := e.stored(1, pPrimary, 4000, map[string]any{"duration_ms": 600_000})
	e.exec(`UPDATE recording_history SET duration_ms = 600000, bytes = 4000, played_ms = 300000 WHERE recording_id = ?`, e.row(id).id)
	from, to := statsPeriod(now, 7)
	check := func(when string, stock int) {
		t.Helper()
		st, err := e.svc.Stats(e.ctx, from, to, loc)
		if err != nil {
			t.Fatal(err)
		}
		if st.Stock.Recordings != stock || st.Stock.Bytes != int64(stock)*4000 {
			t.Errorf("%s: stock %+v, want %d recordings", when, st.Stock, stock)
		}
		p := st.Period
		if p.Completed != 1 || p.WithData != 1 || p.Watched != 1 || p.RecordedMs != 600_000 || len(p.Channels) != 1 || p.ActiveAccounts != 1 {
			t.Errorf("%s: period %+v, want the recording in the history, watched with its value at the deletion", when, p)
		}
	}
	check("before the deletion", 1)
	if err := e.svc.DeleteRecording(e.ctx, nil, session(pPrimary), id); err != nil {
		t.Fatal(err)
	}
	check("deleted", 0)
	if err := e.sweep(); err != nil {
		t.Fatal(err)
	}
	if e.row(id).found || e.count(`SELECT count(*) FROM recording_history WHERE recording_id IS NULL AND deleted_at IS NOT NULL`) != 1 {
		t.Fatal("the row of the recording stayed or the history lost its row")
	}
	check("files and row gone", 0)
}

// An account that is deleted takes its rows with it; the answer stays whole.
func TestStatsDeletedAccount(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	loc := statsZone(t)
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, loc)
	seedStats(e, now)
	e.exec(`DELETE FROM accounts WHERE id = 3`)
	for days, want := range map[int][4]int64{
		// recordings in the stock, accounts, active accounts, completed
		7:   {4, 2, 2, 3},
		365: {4, 2, 2, 5},
	} {
		from, to := statsPeriod(now, days)
		st, err := e.svc.Stats(e.ctx, from, to, loc)
		if err != nil {
			t.Fatal(err)
		}
		got := [4]int64{int64(st.Stock.Recordings), int64(len(st.Stock.Accounts)), int64(st.Period.ActiveAccounts), int64(st.Period.Completed)}
		if got != want || st.Stock.Bytes != 3700 {
			t.Errorf("%d days without account 3: %v (bytes %d), want %v (bytes 3700)", days, got, st.Stock.Bytes, want)
		}
		if days == 7 && st.Period.PlayedMs != 401_000 {
			t.Errorf("played time without account 3: %d, want 401000", st.Period.PlayedMs)
		}
		if days == 365 && (st.Period.RecordedMs != 7_667_000 || st.Period.WithData != 8) {
			t.Errorf("year without account 3: recorded %d, with data %d; want 7667000 and 8", st.Period.RecordedMs, st.Period.WithData)
		}
	}
}

// Without any recording every value is zero: no error, no division by zero, the days of the period
// all there and empty lists. Without a folder the space is unknown.
func TestStatsEmpty(t *testing.T) {
	t.Parallel()
	loc := statsZone(t)
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, loc)
	for _, folder := range []bool{true, false} {
		var e *planEnv
		if folder {
			e = newPlanEnv(t, false)
		} else {
			env := newEnv(t, false)
			e = &planEnv{env: env, t: t}
		}
		from, to := statsPeriod(now, 30)
		st, err := e.svc.Stats(e.ctx, from, to, loc)
		if err != nil {
			t.Fatal(err)
		}
		p := st.Period
		if st.Stock.Recordings != 0 || st.Stock.Bytes != 0 || st.Stock.SeriesRules != 0 || len(st.Stock.Accounts) != 2 ||
			st.Stock.Accounts[0].UsedBytes != 0 || st.Stock.Accounts[0].Share != 0 {
			t.Errorf("folder %v: stock %+v", folder, st.Stock)
		}
		if free := st.Stock.FreeBytes; (folder && free != 100<<30) || (!folder && (free != -1 || st.Stock.TotalBytes != -1)) {
			t.Errorf("folder %v: space %d of %d", folder, free, st.Stock.TotalBytes)
		}
		if len(p.Days) != 31 || p.Channels == nil || len(p.Channels) != 0 || p.ActiveAccounts+p.WithData+p.Watched+p.Completed+p.Incomplete+p.Failed+p.Cancelled != 0 ||
			p.RecordedMs+p.PlayedMs != 0 || p.WatchedShare != 0 || p.CompletedShare != 0 || p.IncompleteShare != 0 || p.FailedShare != 0 {
			t.Errorf("folder %v: period %+v", folder, p)
		}
	}
}

// The ten channels with the most recordings with data: no more than ten, a tie ordered by name, a
// failed recording does not count, a renamed channel counts once under its newest name.
func TestStatsChannels(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	loc := statsZone(t)
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, loc)
	for id := int64(4); id <= 13; id++ {
		e.exec(`INSERT INTO live_channels (id, source_id, source_key, name, stream_url_enc, created_at) VALUES (?, 1, ?, ?, 'enc', 1)`,
			id, fmt.Sprintf("k%d", id), fmt.Sprintf("S%02d", id))
	}
	// Channels 4 to 13 one recording each, named S13 down to S04 so the name orders the tie.
	for id := int64(4); id <= 13; id++ {
		e.historyRow(1, id, fmt.Sprintf("S%02d", 17-id), model.RecordingCompleted, now.Add(-time.Hour), 1000, 0, false)
	}
	// Channel 1: three, under an old and a new name; channel 2: two failed and one cancelled with data.
	e.historyRow(1, chOne, "Alt", model.RecordingCompleted, now.Add(-3*time.Hour), 1000, 0, false)
	e.historyRow(1, chOne, "Alt", model.RecordingIncomplete, now.Add(-2*time.Hour), 1000, 0, false)
	e.historyRow(1, chOne, "Neu", model.RecordingCompleted, now.Add(-time.Hour), 1000, 0, false)
	e.historyRow(1, chTwo, "Zwei", model.RecordingFailed, now.Add(-time.Hour), 0, 0, false)
	e.historyRow(1, chTwo, "Zwei", model.RecordingFailed, now.Add(-time.Hour), 0, 0, false)
	e.historyRow(1, chTwo, "Zwei", model.RecordingCancelled, now.Add(-time.Hour), 1000, 0, false)
	from, to := statsPeriod(now, 7)
	st, err := e.svc.Stats(e.ctx, from, to, loc)
	if err != nil {
		t.Fatal(err)
	}
	want := []model.RecordingStatsChannel{{Name: "Neu", Recordings: 3}}
	for _, name := range []string{"S04", "S05", "S06", "S07", "S08", "S09", "S10", "S11", "S12"} {
		want = append(want, model.RecordingStatsChannel{Name: name, Recordings: 1})
	}
	if !reflect.DeepEqual(st.Period.Channels, want) {
		t.Errorf("channels\n got %+v\nwant %+v", st.Period.Channels, want)
	}
}

// The threshold of «angesehen» on its own: two minutes or half the duration, whichever is less, over
// every profile together (the sum in the history row), never without played time.
func TestStatsWatchedThreshold(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	loc := statsZone(t)
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, loc)
	for _, r := range []struct {
		duration, played int64
	}{
		{3_600_000, 120_000},       // two minutes: watched
		{3_600_000, 119_999},       // just under
		{3_600_000, 120_001},       // just over: watched
		{100_000, 50_000},          // half of a short one: watched
		{100_000, 49_999},          // just under half
		{100_001, 50_001},          // half rounded up: watched
		{100_001, 50_000},          // just under half of an odd duration
		{0, 0},                     // with data, no duration, never played
		{200_000, 60_000 + 40_000}, // two profiles together reach half
	} {
		e.historyRow(1, chOne, "Eins", model.RecordingCompleted, now.Add(-time.Hour), r.duration, r.played, false)
	}
	from, to := statsPeriod(now, 7)
	st, err := e.svc.Stats(e.ctx, from, to, loc)
	if err != nil {
		t.Fatal(err)
	}
	if st.Period.WithData != 9 || st.Period.Watched != 5 || st.Period.WatchedShare != 5.0/9 {
		t.Errorf("watched %d of %d (%v), want 5 of 9", st.Period.Watched, st.Period.WithData, st.Period.WatchedShare)
	}
}

// The day of an end is the calendar day in the server's zone: across the switch to summer time and
// back the days stay whole (UTC midnight would put these ends on the day before).
func TestStatsDaysInTheZone(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	loc := statsZone(t)
	now := time.Date(2026, 4, 10, 12, 0, 0, 0, loc)
	e.historyRow(1, chOne, "Eins", model.RecordingCompleted, time.Date(2026, 3, 29, 0, 30, 0, 0, loc), 1000, 0, false) // 28 March 23:30 UTC
	e.historyRow(1, chOne, "Eins", model.RecordingCompleted, time.Date(2026, 3, 30, 1, 30, 0, 0, loc), 1000, 0, false) // 29 March 23:30 UTC
	from, to := statsPeriod(now, 30)
	st, err := e.svc.Stats(e.ctx, from, to, loc)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, d := range st.Period.Days {
		if d.Completed != 0 {
			got[d.Date] = d.Completed
		}
	}
	if !reflect.DeepEqual(got, map[string]int{"2026-03-29": 1, "2026-03-30": 1}) || st.Period.Days[0].Date != "2026-03-11" ||
		st.Period.Days[len(st.Period.Days)-1].Date != "2026-04-10" || len(st.Period.Days) != 31 {
		t.Errorf("days %v, from %s to %s (%d)", got, st.Period.Days[0].Date, st.Period.Days[len(st.Period.Days)-1].Date, len(st.Period.Days))
	}
}

// Zones with an offset of 45 and 30 minutes, and one that is no whole number of quarter hours: an end
// 1 ms before local midnight counts on the day before, one exactly at local midnight on the day of it.
// For +5:37 the UTC quarter hour of an end just after midnight begins on the day before; the day comes
// from the end itself, not from that quarter hour and never silently from the first day.
func TestStatsDaysAtMidnightOfOddZones(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"Asia/Kathmandu", "Asia/Kolkata", "+05:37"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			loc := time.FixedZone(name, 5*3600+37*60)
			if name[0] != '+' {
				var err error
				if loc, err = time.LoadLocation(name); err != nil {
					t.Fatal(err)
				}
			}
			e := newPlanEnv(t, false)
			now := time.Date(2026, 12, 19, 12, 0, 0, 0, loc)
			midnight := time.Date(2026, 12, 15, 0, 0, 0, 0, loc)
			e.historyRow(1, chOne, "Eins", model.RecordingCompleted, midnight.Add(-time.Millisecond), 1000, 0, false)
			e.historyRow(1, chOne, "Eins", model.RecordingIncomplete, midnight, 1000, 0, false)
			e.historyRow(1, chOne, "Eins", model.RecordingFailed, midnight.Add(5*time.Minute), 0, 0, false)
			from, to := statsPeriod(now, 7)
			st, err := e.svc.Stats(e.ctx, from, to, loc)
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]model.RecordingStatsDay{}
			for _, d := range st.Period.Days {
				if d.Completed+d.Incomplete+d.Failed+d.Cancelled != 0 {
					got[d.Date] = d
				}
			}
			want := map[string]model.RecordingStatsDay{
				"2026-12-14": {Date: "2026-12-14", Completed: 1},
				"2026-12-15": {Date: "2026-12-15", Incomplete: 1, Failed: 1},
			}
			if !reflect.DeepEqual(got, want) || st.Period.Days[0].Date != "2026-12-12" || len(st.Period.Days) != 8 {
				t.Errorf("days %v, first %s of %d; want %v", got, st.Period.Days[0].Date, len(st.Period.Days), want)
			}
		})
	}
}

// The queries of the history and of the played time read the period through an index (section 16,
// the effort): no plain scan of recording_history or recording_watch_time. The stock reads the rows
// of recordings with data, which are most of that table by nature; it is not checked here.
func TestStatsQueriesUseIndexes(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	raw, err := os.ReadFile(filepath.Join("..", "..", "queries", "recordings", "stats.sql"))
	if err != nil {
		t.Fatal(err)
	}
	name := regexp.MustCompile(`(?m)^-- name: (\w+) :\w+$`)
	param := regexp.MustCompile(`@\w+`)
	marks := name.FindAllSubmatchIndex(raw, -1)
	if len(marks) != 5 {
		t.Fatalf("%d queries in stats.sql, want 5", len(marks))
	}
	for i, m := range marks {
		query := string(raw[m[2]:m[3]])
		end := len(raw)
		if i+1 < len(marks) {
			end = marks[i+1][0]
		}
		var lines []string
		for _, line := range strings.Split(string(raw[m[1]:end]), "\n") {
			if !strings.HasPrefix(strings.TrimSpace(line), "--") {
				lines = append(lines, line)
			}
		}
		text := param.ReplaceAllString(strings.TrimSuffix(strings.TrimSpace(strings.Join(lines, "\n")), ";"), "?")
		args := make([]any, strings.Count(text, "?"))
		for j := range args {
			args[j] = 0
		}
		plan := e.queryPlan(query, text, args)
		t.Logf("%s: %v", query, plan)
		if query == "RecordingStatsStock" {
			continue
		}
		// Every query of the history and the played time searches its index over the period; no table
		// of them is scanned, not under an alias and not through an index (which reads it whole too).
		ended := "SEARCH recording_history USING INDEX recording_history_ended (ended_at>? AND ended_at<?)"
		want := map[string][]string{
			"RecordingStatsEnded":    {ended},
			"RecordingStatsChannels": {ended},
			"RecordingStatsPlayed":   {"SEARCH recording_watch_time USING COVERING INDEX recording_watch_time_quarter (quarter>? AND quarter<?)"},
			"RecordingStatsActiveAccounts": {ended,
				"SEARCH w USING COVERING INDEX recording_watch_time_quarter (quarter>? AND quarter<?)"},
		}[query]
		if want == nil {
			t.Errorf("%s: no expected plan", query)
		}
		for _, w := range want {
			if !slices.Contains(plan, w) {
				t.Errorf("%s: plan %v lacks %q", query, plan, w)
			}
		}
		for _, d := range plan {
			if strings.HasPrefix(d, "SCAN ") && !strings.HasPrefix(d, "SCAN (subquery") {
				t.Errorf("%s scans a table: %q", query, d)
			}
		}
	}
}

// queryPlan returns the details of EXPLAIN QUERY PLAN for the query text.
func (e *planEnv) queryPlan(query, text string, args []any) []string {
	e.t.Helper()
	rows, err := e.db.Read.QueryContext(e.ctx, "EXPLAIN QUERY PLAN "+text, args...)
	if err != nil {
		e.t.Fatalf("%s: %v", query, err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			e.t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	if err := rows.Err(); err != nil {
		e.t.Fatal(err)
	}
	return plan
}
