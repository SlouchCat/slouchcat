package recording

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// Stats answers the section «Aufnahmen» of the statistics (concept 32 package 8, section 16) for
// the period [fromMs, toMs) in Unix milliseconds, with the calendar days in loc (the zone of the
// statistics, admin.ResolveZone). The stock is the state now and does not depend on the period;
// the history counts the rows of recording_history whose recording ended in the period, and the
// played time of the quarter hours that begin in it. Nothing names a title or a profile.
func (s *Service) Stats(ctx context.Context, fromMs, toMs int64, loc *time.Location) (model.RecordingStats, error) {
	stock, err := s.statsStock(ctx)
	if err != nil {
		return model.RecordingStats{}, err
	}
	period, err := s.statsPeriod(ctx, fromMs, toMs, loc)
	if err != nil {
		return model.RecordingStats{}, err
	}
	return model.RecordingStats{Stock: stock, Period: period}, nil
}

// statsStock is the stock: the recordings with data in the store set now and how many of them run,
// the space of the disk of the folder (the checks of the folder first, as the planner reads it),
// every account with what it uses of its quota (as listLiveRecordingAccounts) and the number of
// series rules.
func (s *Service) statsStock(ctx context.Context) (model.RecordingStatsStock, error) {
	st, err := s.storage(ctx)
	if err != nil {
		return model.RecordingStatsStock{}, err
	}
	out := model.RecordingStatsStock{FreeBytes: st.free, TotalBytes: st.total, Accounts: []model.RecordingStatsAccount{}}
	q := recordingq.New(s.db.Read)
	if st.settings.store != "" {
		row, err := q.RecordingStatsStock(ctx, sql.NullString{String: st.settings.store, Valid: true})
		if err != nil {
			return model.RecordingStatsStock{}, fmt.Errorf("recording: stats stock: %w", err)
		}
		out.Recordings, out.Bytes, out.Running = int(row.Recordings), row.Bytes, int(row.Running)
	}
	accounts, err := q.ListRecordingAccounts(ctx)
	if err != nil {
		return model.RecordingStatsStock{}, fmt.Errorf("recording: stats accounts: %w", err)
	}
	usage, err := s.usage(ctx, q, st.settings)
	if err != nil {
		return model.RecordingStatsStock{}, err
	}
	for _, a := range accounts {
		quota := account(a.ID, a.Email, a.RecordingQuotaGb, st.settings.quota).QuotaGb
		used, bytes := usage[a.ID].Used, int64(quota)*quotaUnit
		out.Accounts = append(out.Accounts, model.RecordingStatsAccount{AccountID: a.ID, Email: a.Email,
			UsedBytes: used, QuotaBytes: bytes, Share: float64(used) / float64(bytes)})
	}
	rules, err := s.ruleCounts(ctx, q)
	if err != nil {
		return model.RecordingStatsStock{}, err
	}
	for _, n := range rules {
		out.SeriesRules += n
	}
	return out, nil
}

// statsPeriod is the history of the period.
func (s *Service) statsPeriod(ctx context.Context, fromMs, toMs int64, loc *time.Location) (model.RecordingStatsPeriod, error) {
	q := recordingq.New(s.db.Read)
	from, to := sql.NullInt64{Int64: fromMs, Valid: true}, sql.NullInt64{Int64: toMs, Valid: true}
	// The quarter hours that begin in [fromMs, toMs).
	fromQuarter, toQuarter := ceilDiv(fromMs, quarterMs), ceilDiv(toMs, quarterMs)

	ended, err := q.RecordingStatsEnded(ctx, recordingq.RecordingStatsEndedParams{FromMs: from, ToMs: to})
	if err != nil {
		return model.RecordingStatsPeriod{}, fmt.Errorf("recording: stats ended: %w", err)
	}
	channels, err := q.RecordingStatsChannels(ctx, recordingq.RecordingStatsChannelsParams{FromMs: from, ToMs: to,
		LimitCount: model.RecordingStatsChannels})
	if err != nil {
		return model.RecordingStatsPeriod{}, fmt.Errorf("recording: stats channels: %w", err)
	}
	played, err := q.RecordingStatsPlayed(ctx, recordingq.RecordingStatsPlayedParams{FromQuarter: fromQuarter, ToQuarter: toQuarter})
	if err != nil {
		return model.RecordingStatsPeriod{}, fmt.Errorf("recording: stats played: %w", err)
	}
	active, err := q.RecordingStatsActiveAccounts(ctx, recordingq.RecordingStatsActiveAccountsParams{FromMs: from, ToMs: to,
		FromQuarter: fromQuarter, ToQuarter: toQuarter})
	if err != nil {
		return model.RecordingStatsPeriod{}, fmt.Errorf("recording: stats active accounts: %w", err)
	}

	out := model.RecordingStatsPeriod{ActiveAccounts: int(active), PlayedMs: played,
		Channels: make([]model.RecordingStatsChannel, 0, len(channels))}
	days := calendarDays(fromMs, toMs, loc)
	index := make(map[string]int, len(days))
	for i, d := range days {
		index[d.Date] = i
	}
	for _, e := range ended {
		n := int(e.Total)
		// The calendar day of the end in the server's zone. An end whose day is not in the series
		// (it cannot be: every end lies in the period) counts in the totals and on no day, never
		// silently on the first one.
		day := &model.RecordingStatsDay{}
		if i, ok := index[time.UnixMilli(e.EndedAt).In(loc).Format(time.DateOnly)]; ok {
			day = &days[i]
		}
		switch e.Outcome.String {
		case model.RecordingCompleted:
			day.Completed += n
			out.Completed += n
		case model.RecordingIncomplete:
			day.Incomplete += n
			out.Incomplete += n
		case model.RecordingFailed:
			day.Failed += n
			out.Failed += n
		case model.RecordingCancelled:
			day.Cancelled += n
			out.Cancelled += n
		}
		if e.Outcome.String != model.RecordingFailed {
			out.WithData += n
		}
		out.Watched += int(e.Watched)
		out.RecordedMs += e.DurationMs
	}
	out.Days = days
	out.WatchedShare = ratio(out.Watched, out.WithData)
	judged := out.Completed + out.Incomplete + out.Failed
	out.CompletedShare, out.IncompleteShare, out.FailedShare = ratio(out.Completed, judged), ratio(out.Incomplete, judged), ratio(out.Failed, judged)
	for _, c := range channels {
		out.Channels = append(out.Channels, model.RecordingStatsChannel{Name: c.ChannelName, Recordings: int(c.Total)})
	}
	return out, nil
}

// calendarDays returns one empty day for every calendar day in loc from the day of fromMs to the
// day of the last millisecond before toMs, oldest first.
func calendarDays(fromMs, toMs int64, loc *time.Location) []model.RecordingStatsDay {
	first, last := time.UnixMilli(fromMs).In(loc), time.UnixMilli(toMs-1).In(loc)
	// Noon keeps a day switch of daylight saving time away from the step of one day.
	d := time.Date(first.Year(), first.Month(), first.Day(), 12, 0, 0, 0, loc)
	end := time.Date(last.Year(), last.Month(), last.Day(), 12, 0, 0, 0, loc)
	var out []model.RecordingStatsDay
	for ; !d.After(end); d = d.AddDate(0, 0, 1) {
		out = append(out, model.RecordingStatsDay{Date: d.Format(time.DateOnly)})
	}
	return out
}

// ceilDiv is a/b rounded up, for a, b > 0.
func ceilDiv(a, b int64) int64 { return (a + b - 1) / b }

// ratio is part/whole, 0 without a whole.
func ratio(part, whole int) float64 {
	if whole == 0 {
		return 0
	}
	return float64(part) / float64(whole)
}
