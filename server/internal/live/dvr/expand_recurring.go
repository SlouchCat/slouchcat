package dvr

import (
	"time"

	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The appointments of a recurring rule (11 3.5, DR-09; interpretations Z-1, Z-10, Z-15, Z-16): each
// chosen weekday at the local start in the zone of the rule, with the duration (not an end time),
// 14 days ahead, without programme data. In the gap of the spring change the appointment starts at
// the first valid time after it (03:00 in Zurich) with the warning dst_gap; of the doubled hour in
// autumn it takes the first.

// localStart is the start of a recurring appointment on the local date of day at minute in loc, and
// whether it fell into the gap of the spring change and moved to its end.
func localStart(day time.Time, minute int, loc *time.Location) (time.Time, bool) {
	y, m, d := day.Date()
	h, mi := minute/60, minute%60
	t := time.Date(y, m, d, h, mi, 0, 0, loc)
	if t.Hour() != h || t.Minute() != mi || t.Day() != d {
		// The wall time does not exist: Go gave an instant on one side of the change; the change itself
		// is the first valid time after the gap.
		start, end := t.ZoneBounds()
		if time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, time.UTC).After(time.Date(y, m, d, h, mi, 0, 0, time.UTC)) {
			return start, true
		}
		return end, true
	}
	// The wall time may exist twice: take the earlier instant.
	if start, _ := t.ZoneBounds(); !start.IsZero() {
		_, before := start.Add(-time.Second).Zone()
		if _, off := t.Zone(); before > off {
			if e := t.Add(-time.Duration(before-off) * time.Second); e.Before(start) {
				if el := e.In(loc); el.Hour() == h && el.Minute() == mi && el.Day() == d {
					return e, false
				}
			}
		}
	}
	return t, false
}

// planRecurring plans a recurring rule: an appointment per chosen weekday within RecurringHorizon
// whose pre-roll has not begun; a row with the key of a day keeps its id and takes changed times; a
// scheduled row whose day the rule no longer has, or on another channel, goes. On a channel that is
// not visible (DR-16) the rule plans nothing new and its rows stay.
func planRecurring(r Rule, in ruleIn, rows []liveq.LiveRecording, now time.Time) (RulePlan, ruleWrites) {
	var (
		p RulePlan
		w ruleWrites
	)
	byKey := map[string]liveq.LiveRecording{}
	for _, row := range rows {
		if row.RuleKey.Valid {
			byKey[row.RuleKey.String] = row
		}
	}
	ch, visible := in.channels[r.ChannelID]
	dur := time.Duration(r.DurationMinutes) * time.Minute
	pre := time.Duration(r.PreMinutes) * time.Minute
	wanted := map[string]bool{}
	var (
		kept  []RuleAppointment
		fresh []newAppointment
	)
	local := now.In(in.loc)
	for day := time.Date(local.Year(), local.Month(), local.Day(), 12, 0, 0, 0, in.loc); ; day = day.AddDate(0, 0, 1) {
		start, gap := localStart(day, r.StartMinute, in.loc)
		start = start.UTC()
		if !start.Before(now.Add(RecurringHorizon)) {
			break
		}
		if r.Weekdays&weekdayBit(day.Weekday()) == 0 {
			continue
		}
		key := ruleKey(RuleRecurring, in.loc, 0, Programme{}, start)
		appt := RuleAppointment{Key: key, ChannelID: r.ChannelID, CoreStart: start, CoreEnd: start.Add(dur), DSTGap: gap}
		newStart := start.Add(-pre).After(now) // the pre-roll of the appointment as the rule plans it now lies ahead
		row, ok := byKey[key]
		switch {
		case ok && (row.State == StateScheduled || row.State == StateSuspended):
			// The row of the day stays the appointment of the day (H-1); it takes a change of the rule
			// only while its own pre-roll and the new one both lie ahead (11 2.1, RD-15).
			wanted[key] = true
			change := changeable(row, r, start, now)
			if change && visible && row.ChannelID.Int64 != r.ChannelID {
				// the rule moved to another channel: the row goes below, a new one takes its key
				wanted[key] = false
				fresh = append(fresh, newAppointment{RuleAppointment: appt, channel: ch, title: r.Name})
				continue
			}
			if change && (row.CoreStart != start.UnixMilli() || row.CoreEnd.Int64 != appt.CoreEnd.UnixMilli() ||
				int(row.PreMinutes) != r.PreMinutes || int(row.PostMinutes) != r.PostMinutes || row.Title != r.Name) {
				w.retime = append(w.retime, retimed{id: row.ID, coreStart: start, coreEnd: appt.CoreEnd, pre: r.PreMinutes, post: r.PostMinutes,
					expected: Expected(ch.BitrateKbps, dur+pre+time.Duration(r.PostMinutes)*time.Minute), title: r.Name})
			} else if !change {
				appt.CoreStart, appt.CoreEnd, appt.DSTGap = ms(row.CoreStart), nms(row.CoreEnd), false
			}
			kept = append(kept, appt)
			continue
		case ok && isRunning(row.State):
			wanted[key] = true
			continue
		case ok && row.State == StateCancelled && Reason(row.CancelReason.String) == CancelSkipped:
			p.Skipped = append(p.Skipped, RuleSkip{Airing: SeriesAiring{ChannelID: r.ChannelID,
				Programme: Programme{Start: start, Stop: start.Add(dur), Title: r.Name}}, Reason: SkipByProfile})
			continue
		case ok && recorded(row), !newStart:
			continue // it holds the day, or the pre-roll began (Z-1)
		}
		free := ""
		if ok {
			free = row.ID // failed, incomplete or cancelled without data: no bar (review M-2)
		}
		if visible {
			fresh = append(fresh, newAppointment{RuleAppointment: appt, channel: ch, title: r.Name, free: free})
		}
	}
	for _, row := range rows {
		if row.State != StateScheduled && row.State != StateSuspended {
			continue
		}
		if wanted[row.RuleKey.String] {
			continue
		}
		if row.State == StateScheduled && recordingOf(row).WriteStart().After(now) {
			w.remove = append(w.remove, row.ID)
			continue
		}
		kept = append(kept, RuleAppointment{Key: row.RuleKey.String, ChannelID: row.ChannelID.Int64, CoreStart: ms(row.CoreStart),
			CoreEnd: nms(row.CoreEnd)})
	}
	limit(&p, &w, kept, fresh, func(n newAppointment) SeriesAiring {
		return SeriesAiring{ChannelID: n.ChannelID, Programme: Programme{Start: n.CoreStart, Stop: n.CoreEnd, Title: r.Name}}
	})
	return p, w
}
