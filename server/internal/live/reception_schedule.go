package live

import (
	"time"
)

// The strategy «zeitgesteuert» (architecture 6.1, LTV-002.04; 07 3.4): a named schedule with
// windows in the time zone of the schedule. A channel with the strategy holds its stream with the
// hold reason scheduled while a window runs; the end of the window ends it at once (5.3
// «Freigabe»). The reception clock evaluates the windows every second, so a window starts and
// ends to the minute (AK-L-007).

// Schedule is a named reception schedule (live_reception_schedules).
type Schedule struct {
	ID      int64
	Name    string
	Zone    *time.Location
	Windows []ScheduleWindow
}

// ScheduleWindow is one window of a schedule (live_reception_windows): the weekdays as bits
// (bit 0 = Monday), start and end as minute of the day in the zone of the schedule. An end before
// the start ends on the next day; 1440 is midnight.
type ScheduleWindow struct {
	Weekdays   uint8
	Start, End int
}

// minutesPerDay is the minute that ends a day (end_minute 1440 is midnight).
const minutesPerDay = 24 * 60

// weekdayBit returns the bit of the weekday of t (bit 0 = Monday).
func weekdayBit(d time.Weekday) uint8 { return 1 << ((int(d) + 6) % 7) }

// Active reports whether a window of the schedule runs at t. A schedule without a zone counts in
// UTC; a schedule without a window never runs.
func (sc Schedule) Active(t time.Time) bool {
	zone := sc.Zone
	if zone == nil {
		zone = time.UTC
	}
	lt := t.In(zone)
	minute := lt.Hour()*60 + lt.Minute()
	today := weekdayBit(lt.Weekday())
	yesterday := weekdayBit(lt.AddDate(0, 0, -1).Weekday())
	for _, w := range sc.Windows {
		if w.active(today, yesterday, minute) {
			return true
		}
	}
	return false
}

// NextStart returns the first start of a window of the schedule after t, zero without a window.
// A start that a change of the clock skips (summer time) counts where time.Date puts it.
func (sc Schedule) NextStart(t time.Time) time.Time {
	zone := sc.Zone
	if zone == nil {
		zone = time.UTC
	}
	lt := t.In(zone)
	var next time.Time
	for _, w := range sc.Windows {
		for d := 0; d <= 7; d++ {
			at := time.Date(lt.Year(), lt.Month(), lt.Day()+d, w.Start/60, w.Start%60, 0, 0, zone)
			if w.Weekdays&weekdayBit(at.Weekday()) == 0 || !at.After(t) {
				continue
			}
			if next.IsZero() || at.Before(next) {
				next = at
			}
			break
		}
	}
	return next
}

// active reports whether the window runs at minute of a day whose weekday bit is today (yesterday:
// the bit of the day before, for a window over midnight).
func (w ScheduleWindow) active(today, yesterday uint8, minute int) bool {
	if w.Start < w.End { // within one day; End 1440 is midnight
		return w.Weekdays&today != 0 && minute >= w.Start && minute < w.End
	}
	// Over midnight: from Start on the day of the window to End on the next day.
	return (w.Weekdays&today != 0 && minute >= w.Start) || (w.Weekdays&yesterday != 0 && minute < w.End)
}

// Valid reports a window as the table allows it (07 3.4).
func (w ScheduleWindow) Valid() bool {
	return w.Weekdays >= 1 && w.Weekdays <= 127 && w.Start >= 0 && w.Start < minutesPerDay &&
		w.End >= 1 && w.End <= minutesPerDay && w.End != w.Start
}

// loadZone returns the zone of an IANA name; an unknown name counts in fallback, the zone of the
// job windows of the server (the catalogue checks the name before it stores it, so this is a stale
// entry at most; review of stage 3, L6).
func loadZone(name string, fallback *time.Location) *time.Location {
	if z, err := time.LoadLocation(name); err == nil && name != "" {
		return z
	}
	return fallback
}
