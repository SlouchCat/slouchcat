package api

import (
	"context"
	"fmt"
	"net/http"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Live TV reception of the administration (concept 28 stage 3, contract 1.50.0, x-visibility
// admin): the named reception schedules of LA-09 through Options.LiveSchedules and the switch of a
// receiver to its next source (LA-12) through Options.LiveSourceSwitch; a nil service answers 501.

// minutesPerDay is the end of a window at midnight («24:00»).
const minutesPerDay = 24 * 60

// parseLiveClock reads «HH:MM» as minute of the day; «24:00» is minutesPerDay. ok is false for any
// other form.
func parseLiveClock(v string) (int, bool) {
	if len(v) != 5 || v[2] != ':' {
		return 0, false
	}
	for _, i := range []int{0, 1, 3, 4} {
		if v[i] < '0' || v[i] > '9' {
			return 0, false
		}
	}
	h, m := int(v[0]-'0')*10+int(v[1]-'0'), int(v[3]-'0')*10+int(v[4]-'0')
	if h > 24 || m > 59 || (h == 24 && m != 0) {
		return 0, false
	}
	return h*60 + m, true
}

// formatLiveClock writes a minute of the day as «HH:MM» (minutesPerDay as «24:00»).
func formatLiveClock(minute int) string {
	return fmt.Sprintf("%02d:%02d", minute/60, minute%60)
}

func toLiveSchedule(sc model.LiveSchedule) gen.LiveSchedule {
	out := gen.LiveSchedule{Id: sc.ID, Name: sc.Name, TimeZone: sc.TimeZone, ChannelCount: sc.Channels, IsDefault: sc.IsDefault,
		Windows: make([]gen.LiveScheduleWindow, 0, len(sc.Windows))}
	for _, w := range sc.Windows {
		out.Windows = append(out.Windows, gen.LiveScheduleWindow{Weekdays: append([]int{}, w.Weekdays...),
			From: formatLiveClock(w.StartMinute), To: formatLiveClock(w.EndMinute)})
	}
	return out
}

// fromLiveScheduleWrite maps the body of createLiveSchedule and updateLiveSchedule; a time outside
// «HH:MM» (or a start at 24:00) is a *model.ValidationError on windows. The service checks the
// rest (name, zone, weekdays, a window that starts where it ends).
func fromLiveScheduleWrite(b gen.LiveScheduleWrite) (model.LiveScheduleWrite, error) {
	out := model.LiveScheduleWrite{Name: b.Name, TimeZone: b.TimeZone}
	if b.Windows == nil {
		return out, nil
	}
	windows := make([]model.LiveScheduleWindow, 0, len(*b.Windows))
	for _, w := range *b.Windows {
		start, okStart := parseLiveClock(w.From)
		end, okEnd := parseLiveClock(w.To)
		if !okStart || !okEnd || start == minutesPerDay || end == 0 {
			return model.LiveScheduleWrite{}, (&model.ValidationError{}).Add("windows", "invalid_value")
		}
		windows = append(windows, model.LiveScheduleWindow{Weekdays: append([]int{}, w.Weekdays...), StartMinute: start, EndMinute: end})
	}
	out.Windows = &windows
	return out, nil
}

func (s *server) ListLiveSchedules(ctx context.Context, _ gen.ListLiveSchedulesRequestObject) (gen.ListLiveSchedulesResponseObject, error) {
	if s.opts.LiveSchedules == nil {
		return s.liveProblem(ctx, model.ErrNotImplemented), nil
	}
	list, err := s.opts.LiveSchedules.Schedules(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := make(gen.ListLiveSchedules200JSONResponse, 0, len(list))
	for _, sc := range list {
		out = append(out, toLiveSchedule(sc))
	}
	return out, nil
}

func (s *server) CreateLiveSchedule(ctx context.Context, req gen.CreateLiveScheduleRequestObject) (gen.CreateLiveScheduleResponseObject, error) {
	if s.opts.LiveSchedules == nil {
		return s.liveProblem(ctx, model.ErrNotImplemented), nil
	}
	w, err := fromLiveScheduleWrite(deref(req.Body))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	sc, err := s.opts.LiveSchedules.CreateSchedule(ctx, w)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.CreateLiveSchedule201JSONResponse(toLiveSchedule(sc)), nil
}

func (s *server) UpdateLiveSchedule(ctx context.Context, req gen.UpdateLiveScheduleRequestObject) (gen.UpdateLiveScheduleResponseObject, error) {
	if s.opts.LiveSchedules == nil {
		return s.liveProblem(ctx, model.ErrNotImplemented), nil
	}
	w, err := fromLiveScheduleWrite(deref(req.Body))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	sc, err := s.opts.LiveSchedules.UpdateSchedule(ctx, req.ScheduleId, w)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.UpdateLiveSchedule200JSONResponse(toLiveSchedule(sc)), nil
}

func (s *server) DeleteLiveSchedule(ctx context.Context, req gen.DeleteLiveScheduleRequestObject) (gen.DeleteLiveScheduleResponseObject, error) {
	if s.opts.LiveSchedules == nil {
		return s.liveProblem(ctx, model.ErrNotImplemented), nil
	}
	n, err := s.opts.LiveSchedules.DeleteSchedule(ctx, req.ScheduleId)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.DeleteLiveSchedule200JSONResponse{ChannelsReset: n}, nil
}

func (s *server) SwitchLiveIngestSource(ctx context.Context, req gen.SwitchLiveIngestSourceRequestObject) (gen.SwitchLiveIngestSourceResponseObject, error) {
	if s.opts.LiveSourceSwitch == nil {
		return s.liveProblem(ctx, model.ErrNotImplemented), nil
	}
	if err := s.opts.LiveSourceSwitch.SwitchIngestSource(ctx, req.ChannelId); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.SwitchLiveIngestSource204Response{}, nil
}

// toLiveDeferral maps the deferral of a receiver; nil stays absent.
func toLiveDeferral(d *model.LiveDeferral) *gen.LiveDeferral {
	if d == nil {
		return nil
	}
	return &gen.LiveDeferral{Cause: gen.LiveDeferralCause(d.Cause), Since: d.Since.UnixMilli(), Attempts: d.Attempts,
		NextAttempt: optMs(d.NextAttempt)}
}

// toLiveChannelStrategy maps a channel strategy; empty (a service before stage 3) stays absent.
func toLiveChannelStrategy(v string) *gen.LiveChannelStrategy {
	if v == "" {
		return nil
	}
	st := gen.LiveChannelStrategy(v)
	return &st
}

// toLiveSourceHint maps the hint of a source; empty stays absent.
func toLiveSourceHint(v string) *gen.LiveSourceHint {
	if v == "" {
		return nil
	}
	h := gen.LiveSourceHint(v)
	return &h
}

// fromLiveStrategyFilter maps the filter strategy of the channel table and the bulk filter.
func fromLiveStrategyFilter(list *[]gen.LiveStrategyFilter) []string {
	var out []string
	for _, v := range deref(list) {
		out = append(out, string(v))
	}
	return out
}

func (e liveProblem) VisitListLiveSchedulesResponse(w http.ResponseWriter) error  { return e.visit(w) }
func (e liveProblem) VisitCreateLiveScheduleResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitUpdateLiveScheduleResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitDeleteLiveScheduleResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitSwitchLiveIngestSourceResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
