package dvr

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// rollRule carries a change of a rule from cur to r to its scheduled appointments, in the transaction
// q of the change (Z-10, review N-1): a row that still carries what cur gave it (its pre- and
// post-roll, for a recurring rule also the time, the duration, the name and the channel of its day)
// takes what r gives it, while its own pre-roll and the new one lie ahead (H-1, RD-15); a row the
// profile changed itself stays as it is. It returns the rows it changed, for the planner. The new
// appointments and the ones that no longer fit are expand's, after the transaction.
func (s *Service) rollRule(ctx context.Context, q *liveq.Queries, cur, r Rule, now time.Time) ([]string, error) {
	if cur.PreMinutes == r.PreMinutes && cur.PostMinutes == r.PostMinutes && (r.Kind == RuleSeries ||
		(cur.StartMinute == r.StartMinute && cur.DurationMinutes == r.DurationMinutes && cur.Name == r.Name && cur.TZ == r.TZ)) {
		return nil, nil
	}
	oldLoc, err := s.location(cur)
	if err != nil {
		return nil, nil // no time of cur to compare with: the rows stay
	}
	newLoc, err := s.location(r)
	if err != nil {
		return nil, nil
	}
	rows, err := q.DvxRuleRows(ctx, nstr(r.ID))
	if err != nil {
		return nil, fmt.Errorf("list live recordings of a rule: %w", err)
	}
	chans, err := q.DvxChannels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live channels: %w", err)
	}
	bitrate := map[int64]int64{}
	for _, c := range chans {
		bitrate[c.ID] = c.BitrateKbps.Int64
	}
	pre, post := time.Duration(r.PreMinutes)*time.Minute, time.Duration(r.PostMinutes)*time.Minute
	var out []string
	for _, row := range rows {
		if row.State != StateScheduled || !recordingOf(row).WriteStart().After(now) ||
			int(row.PreMinutes) != cur.PreMinutes || int(row.PostMinutes) != cur.PostMinutes {
			continue
		}
		start, end, title := ms(row.CoreStart), nms(row.CoreEnd), ""
		if r.Kind == RuleRecurring {
			date, ok := strings.CutPrefix(row.RuleKey.String, "d:")
			day, err := time.Parse(time.DateOnly, date)
			if !ok || err != nil {
				continue
			}
			was, _ := localStart(time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, oldLoc), cur.StartMinute, oldLoc)
			if !start.Equal(was) || !end.Equal(was.Add(time.Duration(cur.DurationMinutes)*time.Minute)) || row.Title != cur.Name ||
				row.ChannelID.Int64 != cur.ChannelID {
				continue // the profile changed this appointment itself
			}
			start, _ = localStart(time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, newLoc), r.StartMinute, newLoc)
			start, end, title = start.UTC(), start.UTC().Add(time.Duration(r.DurationMinutes)*time.Minute), r.Name
		}
		if !start.Add(-pre).After(now) {
			continue // the new pre-roll began already: the appointment stays as it is (H-1)
		}
		n, err := q.DvxRetime(ctx, liveq.DvxRetimeParams{CoreStart: start.UnixMilli(), CoreEnd: nint(end.UnixMilli()),
			PreMinutes: int64(r.PreMinutes), PostMinutes: int64(r.PostMinutes), Title: nstr(title),
			ExpectedBytes: nint(Expected(bitrate[row.ChannelID.Int64], end.Sub(start)+pre+post)), Now: now.UnixMilli(), ID: row.ID,
			RuleID: nstr(r.ID)})
		if err != nil {
			return nil, fmt.Errorf("change live recording of a rule: %w", err)
		}
		if n > 0 {
			out = append(out, row.ID)
		}
	}
	return out, nil
}
