package catalog

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The named reception schedules of stage 3 (LA-09 «Zeitpläne», 07 3.4, 04 6.1): a schedule has a
// name, an IANA zone and weekly windows. The methods satisfy api.LiveScheduleService. A change of
// the reception is told to the live service (OnReceptionChange), which applies it within 5 s.

const (
	maxScheduleName    = 100
	maxScheduleZone    = 64
	maxScheduleWindows = 28 // contract LiveScheduleWrite.windows
	minutesPerDay      = 1440
)

// ReceptionChange is told after the commit of a change that touches the reception (stage 3): a
// strategy or schedule of channels, a schedule, the default, the switch of a source or the
// settings of preloading and monitoring. The live service reconciles Channels (every channel with
// All) and, with SourceID, forgets what patterns A and B taught it about that source, so its
// resting period starts again at 30 minutes (04 5.3: the administrator changed or tested it).
type ReceptionChange struct {
	Channels []int64
	All      bool
	SourceID int64
}

// OnReceptionChange adds a listener of ReceptionChange (same rules as OnSourceChange).
func (s *Service) OnReceptionChange(fn func(ReceptionChange)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.receptionFns = append(s.receptionFns, fn)
}

func (s *Service) tellReception(c ReceptionChange) {
	if !c.All && len(c.Channels) == 0 && c.SourceID == 0 {
		return
	}
	s.mu.Lock()
	fns := slices.Clone(s.receptionFns)
	s.mu.Unlock()
	for _, fn := range fns {
		fn(c)
	}
}

// Schedules lists every schedule by name with its windows and the number of its channels
// (listLiveSchedules).
func (s *Service) Schedules(ctx context.Context) ([]model.LiveSchedule, error) {
	rows, err := s.read.ListLiveSchedules(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live schedules: %w", err)
	}
	wins, err := s.read.ListLiveScheduleWindows(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live schedule windows: %w", err)
	}
	def, err := s.defaultScheduleID(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64][]model.LiveScheduleWindow, len(rows))
	for _, w := range wins {
		byID[w.ScheduleID] = append(byID[w.ScheduleID], windowModel(w))
	}
	out := make([]model.LiveSchedule, 0, len(rows))
	for _, r := range rows {
		out = append(out, scheduleModel(r.ID, r.Name, r.Tz, r.Channels, byID[r.ID], def))
	}
	return out, nil
}

// Schedule returns one schedule; model.ErrNotFound.
func (s *Service) Schedule(ctx context.Context, id int64) (model.LiveSchedule, error) {
	r, err := s.read.GetLiveSchedule(ctx, id)
	if err != nil {
		return model.LiveSchedule{}, notFound(err)
	}
	wins, err := s.read.ListLiveScheduleWindowsOf(ctx, id)
	if err != nil {
		return model.LiveSchedule{}, fmt.Errorf("list live schedule windows: %w", err)
	}
	def, err := s.defaultScheduleID(ctx)
	if err != nil {
		return model.LiveSchedule{}, err
	}
	var ws []model.LiveScheduleWindow
	for _, w := range wins {
		ws = append(ws, windowModel(w))
	}
	return scheduleModel(r.ID, r.Name, r.Tz, r.Channels, ws, def), nil
}

func (s *Service) defaultScheduleID(ctx context.Context) (int64, error) {
	c, err := s.read.GetLiveConfig(ctx)
	if err != nil {
		return 0, fmt.Errorf("get live config: %w", err)
	}
	return c.DefaultScheduleID.Int64, nil
}

func scheduleModel(id int64, name, tz string, channels int64, ws []model.LiveScheduleWindow, def int64) model.LiveSchedule {
	if ws == nil {
		ws = []model.LiveScheduleWindow{}
	}
	return model.LiveSchedule{ID: id, Name: name, TimeZone: tz, Windows: ws, Channels: int(channels), IsDefault: id == def}
}

// windowModel turns the weekday bits (bit 0 = Monday) into the days 1 (Monday) to 7 (Sunday).
func windowModel(w liveq.LiveReceptionWindow) model.LiveScheduleWindow {
	m := model.LiveScheduleWindow{StartMinute: int(w.StartMinute), EndMinute: int(w.EndMinute)}
	for d := 1; d <= 7; d++ {
		if w.Weekdays&(1<<(d-1)) != 0 {
			m.Weekdays = append(m.Weekdays, d)
		}
	}
	return m
}

// scheduleInput is a checked LiveScheduleWrite merged with the stored schedule.
type scheduleInput struct {
	name, tz string
	windows  []liveq.InsertLiveScheduleWindowParams // ScheduleID set on write
	setWins  bool
}

// resolveSchedule checks w for the schedule id (0 for a new one, cur its stored row): the name (1
// to 100 characters, none of another schedule regardless of case), the zone (an IANA name; absent
// on create = the zone of the server) and the windows (1 to 28, days 1 to 7, a start that is not
// the end). Errors are a *model.ValidationError.
func (s *Service) resolveSchedule(ctx context.Context, id int64, cur *liveq.GetLiveScheduleRow, w model.LiveScheduleWrite) (scheduleInput, error) {
	var verr *model.ValidationError
	var in scheduleInput
	if cur != nil {
		in.name, in.tz = cur.Name, cur.Tz
	} else {
		in.tz = s.serverZone()
	}
	switch {
	case w.Name != nil:
		n := strings.TrimSpace(*w.Name)
		if l := utf8.RuneCountInString(n); l < 1 || l > maxScheduleName || strings.ContainsFunc(n, isControl) {
			verr = verr.Add("name", "invalid")
			break
		}
		taken, err := s.read.LiveScheduleNameTaken(ctx, liveq.LiveScheduleNameTakenParams{Name: n, ID: id})
		if err != nil {
			return in, fmt.Errorf("check live schedule name: %w", err)
		}
		if taken {
			verr = verr.Add("name", "taken")
		}
		in.name = n
	case cur == nil:
		verr = verr.Add("name", "required")
	}
	if w.TimeZone != nil {
		if tz := strings.TrimSpace(*w.TimeZone); validZone(tz) {
			in.tz = tz
		} else {
			verr = verr.Add("timeZone", "invalid")
		}
	}
	switch {
	case w.Windows != nil:
		in.setWins = true
		var code string
		in.windows, code = checkWindows(*w.Windows)
		if code != "" {
			verr = verr.Add("windows", code)
		}
	case cur == nil:
		verr = verr.Add("windows", "required")
	}
	if verr != nil {
		return in, verr
	}
	return in, nil
}

// checkWindows returns the rows of ws or the code of the first fault: required (none), too_many
// or invalid (a day outside 1 to 7, none, a minute out of range or a start equal to the end).
func checkWindows(ws []model.LiveScheduleWindow) ([]liveq.InsertLiveScheduleWindowParams, string) {
	switch {
	case len(ws) == 0:
		return nil, "required" // a schedule without a window (W-5)
	case len(ws) > maxScheduleWindows:
		return nil, "too_many"
	}
	out := make([]liveq.InsertLiveScheduleWindowParams, 0, len(ws))
	for _, w := range ws {
		var bits int64
		for _, d := range w.Weekdays {
			if d < 1 || d > 7 {
				return nil, "invalid"
			}
			bits |= 1 << (d - 1)
		}
		if bits == 0 || w.StartMinute < 0 || w.StartMinute >= minutesPerDay || w.EndMinute < 1 ||
			w.EndMinute > minutesPerDay || w.EndMinute == w.StartMinute {
			return nil, "invalid"
		}
		out = append(out, liveq.InsertLiveScheduleWindowParams{Weekdays: bits, StartMinute: int64(w.StartMinute), EndMinute: int64(w.EndMinute)})
	}
	return out, ""
}

// validZone reports whether tz is an IANA zone the server knows: "Local" and an empty name are
// refused (the server never guesses a zone), "UTC" is one.
func validZone(tz string) bool {
	if tz == "" || tz == "Local" || len(tz) > maxScheduleZone {
		return false
	}
	_, err := time.LoadLocation(tz)
	return err == nil
}

// serverZone is the zone of a new schedule without one: the zone of the job windows by its IANA
// name, UTC when it has none.
func (s *Service) serverZone() string {
	if tz := s.location().String(); validZone(tz) {
		return tz
	}
	return "UTC"
}

func writeWindows(ctx context.Context, q *liveq.Queries, id int64, ws []liveq.InsertLiveScheduleWindowParams) error {
	if err := q.DeleteLiveScheduleWindows(ctx, id); err != nil {
		return fmt.Errorf("replace live schedule windows: %w", err)
	}
	for _, w := range ws {
		w.ScheduleID = id
		if err := q.InsertLiveScheduleWindow(ctx, w); err != nil {
			return fmt.Errorf("replace live schedule windows: %w", err)
		}
	}
	return nil
}

// CreateSchedule adds a schedule (createLiveSchedule). A new schedule has no channel yet, so the
// reception does not change.
func (s *Service) CreateSchedule(ctx context.Context, w model.LiveScheduleWrite) (model.LiveSchedule, error) {
	in, err := s.resolveSchedule(ctx, 0, nil, w)
	if err != nil {
		return model.LiveSchedule{}, err
	}
	var id int64
	err = s.inTx(ctx, func(q *liveq.Queries) error {
		var err error
		if id, err = q.InsertLiveSchedule(ctx, liveq.InsertLiveScheduleParams{Name: in.name, Tz: in.tz, Now: s.nowMs()}); err != nil {
			return fmt.Errorf("insert live schedule: %w", err)
		}
		return writeWindows(ctx, q, id, in.windows)
	})
	if err != nil {
		return model.LiveSchedule{}, err
	}
	s.log.WarnContext(ctx, "live schedule created", "schedule_id", id, "windows", len(in.windows), "time_zone", in.tz)
	return s.Schedule(ctx, id)
}

// UpdateSchedule renames a schedule, moves it to another zone or replaces its windows
// (updateLiveSchedule); model.ErrNotFound. Every channel is reconciled: the channels on the
// schedule and, for the default schedule, every channel that follows the default.
func (s *Service) UpdateSchedule(ctx context.Context, id int64, w model.LiveScheduleWrite) (model.LiveSchedule, error) {
	cur, err := s.read.GetLiveSchedule(ctx, id)
	if err != nil {
		return model.LiveSchedule{}, notFound(err)
	}
	in, err := s.resolveSchedule(ctx, id, &cur, w)
	if err != nil {
		return model.LiveSchedule{}, err
	}
	err = s.inTx(ctx, func(q *liveq.Queries) error {
		n, err := q.UpdateLiveSchedule(ctx, liveq.UpdateLiveScheduleParams{ID: id, Name: in.name, Tz: in.tz, Now: s.nowMs()})
		if err != nil {
			return fmt.Errorf("update live schedule: %w", err)
		}
		if n == 0 {
			return model.ErrNotFound // deleted in between
		}
		if in.setWins {
			return writeWindows(ctx, q, id, in.windows)
		}
		return nil
	})
	if err != nil {
		return model.LiveSchedule{}, err
	}
	s.log.WarnContext(ctx, "live schedule changed", "schedule_id", id, "windows_replaced", in.setWins,
		"windows", len(in.windows), "time_zone", in.tz)
	if in.setWins || in.tz != cur.Tz {
		s.tellReception(ReceptionChange{All: true})
	}
	return s.Schedule(ctx, id)
}

// DeleteSchedule sets the channels of the schedule back to «Standard» and deletes it with its
// windows in one transaction (deleteLiveSchedule, 07 3.4) and returns the number of those
// channels; the default schedule is a *model.LiveConflictError default_schedule and nothing
// changes (W-6); model.ErrNotFound.
func (s *Service) DeleteSchedule(ctx context.Context, id int64) (int, error) {
	var reset []int64
	n := 0
	err := s.inTx(ctx, func(q *liveq.Queries) error {
		c, err := q.GetLiveConfig(ctx)
		if err != nil {
			return fmt.Errorf("get live config: %w", err)
		}
		if _, err := q.GetLiveSchedule(ctx, id); err != nil {
			return notFound(err)
		}
		if c.DefaultScheduleID.Valid && c.DefaultScheduleID.Int64 == id {
			return &model.LiveConflictError{Reason: model.LiveConflictDefaultSchedule}
		}
		rows, err := q.ResetLiveScheduleChannels(ctx, liveq.ResetLiveScheduleChannelsParams{ScheduleID: sql.NullInt64{Int64: id, Valid: true}, Now: s.nowMs()})
		if err != nil {
			return fmt.Errorf("reset live schedule channels: %w", err)
		}
		for _, r := range rows {
			if !r.DeletedAt.Valid {
				reset = append(reset, r.ID)
				n++
			}
		}
		if _, err := q.DeleteLiveSchedule(ctx, id); err != nil {
			return fmt.Errorf("delete live schedule: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	s.log.WarnContext(ctx, "live schedule deleted", "schedule_id", id, "channels_reset", n)
	s.tellReception(ReceptionChange{Channels: reset})
	return n, nil
}
