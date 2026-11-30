package api

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// liveReceptionFake stands in for the reception services of stage 3 (LiveScheduleService,
// LiveSourceSwitchService) until package P6 manages the schedules in the catalogue and package P5
// switches sources in the live service; package P8 wires the real services and deletes this file
// (plan of stage 3, R-8). It knows the schedule «Fiktiv-Abends», the default schedule with one
// channel on it, keeps further schedules in memory and checks a write as the contract describes.
// Channel 1 of the fixture has a running receiver without a further source; every other channel has
// none.
type liveReceptionFake struct {
	mu        sync.Mutex
	schedules []model.LiveSchedule
	nextID    int64
}

// liveFakeSchedule is the default schedule of the fake.
const liveFakeSchedule = int64(1)

func newLiveReceptionFake() *liveReceptionFake {
	return &liveReceptionFake{nextID: liveFakeSchedule + 1, schedules: []model.LiveSchedule{{ID: liveFakeSchedule, Name: "Fiktiv-Abends",
		TimeZone: "Europe/Zurich", Channels: 1, IsDefault: true,
		Windows: []model.LiveScheduleWindow{{Weekdays: []int{1, 2, 3, 4, 5}, StartMinute: 18 * 60, EndMinute: 23*60 + 30},
			{Weekdays: []int{6, 7}, StartMinute: 22 * 60, EndMinute: 2 * 60}}}}}
}

// wire sets the fake as the reception services of stage 3 in o.
func (f *liveReceptionFake) wire(o *Options) {
	o.LiveSchedules, o.LiveSourceSwitch = f, f
}

func (f *liveReceptionFake) Schedules(context.Context) ([]model.LiveSchedule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := slices.Clone(f.schedules)
	slices.SortFunc(out, func(a, b model.LiveSchedule) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// check applies w to sc and validates the result like the catalogue: a name of 1 to 100
// characters that no other schedule has, an IANA zone, at least one window with weekdays 1 to 7
// that does not start where it ends.
func (f *liveReceptionFake) check(sc *model.LiveSchedule, w model.LiveScheduleWrite) error {
	var v *model.ValidationError
	if w.Name != nil {
		sc.Name = strings.TrimSpace(*w.Name)
	}
	if w.TimeZone != nil {
		sc.TimeZone = *w.TimeZone
	}
	if w.Windows != nil {
		sc.Windows = slices.Clone(*w.Windows)
	}
	switch {
	case sc.Name == "" || len(sc.Name) > 100:
		v = v.Add("name", "required")
	case slices.ContainsFunc(f.schedules, func(o model.LiveSchedule) bool { return o.ID != sc.ID && o.Name == sc.Name }):
		v = v.Add("name", "taken")
	}
	if _, err := time.LoadLocation(sc.TimeZone); err != nil || sc.TimeZone == "" || sc.TimeZone == "Local" {
		v = v.Add("timeZone", "invalid_value")
	}
	if len(sc.Windows) == 0 {
		v = v.Add("windows", "required")
	}
	for _, win := range sc.Windows {
		if len(win.Weekdays) == 0 || slices.ContainsFunc(win.Weekdays, func(d int) bool { return d < 1 || d > 7 }) ||
			win.StartMinute == win.EndMinute%(24*60) {
			v = v.Add("windows", "invalid_value")
			break
		}
	}
	if v != nil {
		return v
	}
	return nil
}

func (f *liveReceptionFake) CreateSchedule(_ context.Context, w model.LiveScheduleWrite) (model.LiveSchedule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	sc := model.LiveSchedule{ID: f.nextID, TimeZone: "UTC"}
	if err := f.check(&sc, w); err != nil {
		return model.LiveSchedule{}, err
	}
	f.nextID++
	f.schedules = append(f.schedules, sc)
	return sc, nil
}

func (f *liveReceptionFake) UpdateSchedule(_ context.Context, scheduleID int64, w model.LiveScheduleWrite) (model.LiveSchedule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := slices.IndexFunc(f.schedules, func(sc model.LiveSchedule) bool { return sc.ID == scheduleID })
	if i < 0 {
		return model.LiveSchedule{}, model.ErrNotFound
	}
	sc := f.schedules[i]
	if err := f.check(&sc, w); err != nil {
		return model.LiveSchedule{}, err
	}
	f.schedules[i] = sc
	return sc, nil
}

func (f *liveReceptionFake) DeleteSchedule(_ context.Context, scheduleID int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := slices.IndexFunc(f.schedules, func(sc model.LiveSchedule) bool { return sc.ID == scheduleID })
	switch {
	case i < 0:
		return 0, model.ErrNotFound
	case f.schedules[i].IsDefault:
		return 0, &model.LiveConflictError{Reason: model.LiveConflictDefaultSchedule}
	}
	n := f.schedules[i].Channels
	f.schedules = slices.Delete(f.schedules, i, i+1)
	return n, nil
}

func (f *liveReceptionFake) SwitchIngestSource(_ context.Context, channelID int64) error {
	if channelID == liveChannel1 {
		return &model.LiveConflictError{Reason: model.LiveConflictNoOtherSource}
	}
	return model.ErrNotFound
}
