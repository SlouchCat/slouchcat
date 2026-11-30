package api

import (
	"context"
	"net/http"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The reminders of the active profile (concept 28 stage 2, contract 1.49.0, 09 10), through
// Options.LiveReminders (nil answers 501). The service checks the right and the ownership first: a
// reminder of another profile is the same 404 as an unknown one (AK-L-266).

// Page bounds of the contract (listLiveReminders) and the lead time by default (03 DR-08).
const (
	defaultLiveReminderPage = 50
	maxLiveReminderPage     = 200
	defaultLiveReminderLead = 5
)

// liveReminders returns the session of a reminder operation, or model.ErrNotImplemented on a
// server without the reminder service (501).
func (s *server) liveReminders(ctx context.Context) (model.Session, error) {
	session, ok := sessionFrom(ctx)
	switch {
	case !ok:
		return model.Session{}, errNoSession
	case s.opts.LiveReminders == nil:
		return model.Session{}, model.ErrNotImplemented
	}
	return session, nil
}

// validLiveReminderLead reports whether lead is one of the lead times of the contract.
func validLiveReminderLead(lead int) bool {
	return lead == 0 || lead == 5 || lead == 15 || lead == 30
}

func toLiveReminder(r model.LiveReminder) gen.LiveReminder {
	return gen.LiveReminder{Id: r.ID, LeadMinutes: gen.LiveReminderLead(r.LeadMinutes), RemindAt: r.RemindAt.UnixMilli(),
		State: gen.LiveReminderState(r.State), MatchState: gen.LiveReminderMatchState(r.MatchState),
		Programme: toLiveProgrammeBrief(r.Programme), Channel: toLiveChannel(r.Channel)}
}

func (s *server) ListLiveReminders(ctx context.Context, req gen.ListLiveRemindersRequestObject) (gen.ListLiveRemindersResponseObject, error) {
	session, err := s.liveReminders(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	offset, limit, err := radioPage(req.Params.Offset, req.Params.Limit, defaultLiveReminderPage, maxLiveReminderPage)
	if err != nil {
		return s.liveProblem(ctx, liveRightFirst(session, err)), nil
	}
	page, err := s.opts.LiveReminders.Reminders(ctx, session, offset, limit)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := gen.ListLiveReminders200JSONResponse{Items: make([]gen.LiveReminder, 0, len(page.Items)), Total: page.Total, Offset: page.Offset}
	for _, r := range page.Items {
		out.Items = append(out.Items, toLiveReminder(r))
	}
	return out, nil
}

func (s *server) CreateLiveReminder(ctx context.Context, req gen.CreateLiveReminderRequestObject) (gen.CreateLiveReminderResponseObject, error) {
	session, err := s.liveReminders(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	b := deref(req.Body)
	lead := defaultLiveReminderLead
	if b.LeadMinutes != nil {
		lead = int(*b.LeadMinutes)
	}
	if !validLiveReminderLead(lead) {
		err := error((&model.ValidationError{}).Add("leadMinutes", "invalid_value"))
		return s.liveProblem(ctx, liveRightFirst(session, err)), nil
	}
	r, created, err := s.opts.LiveReminders.CreateReminder(ctx, session, b.ProgrammeRef, lead)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	if !created {
		return gen.CreateLiveReminder200JSONResponse(toLiveReminder(r)), nil
	}
	return gen.CreateLiveReminder201JSONResponse(toLiveReminder(r)), nil
}

func (s *server) UpdateLiveReminder(ctx context.Context, req gen.UpdateLiveReminderRequestObject) (gen.UpdateLiveReminderResponseObject, error) {
	session, err := s.liveReminders(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	lead := int(deref(req.Body).LeadMinutes)
	if !validLiveReminderLead(lead) {
		err := error((&model.ValidationError{}).Add("leadMinutes", "invalid_value"))
		return s.liveProblem(ctx, liveRightFirst(session, err)), nil
	}
	r, err := s.opts.LiveReminders.UpdateReminder(ctx, session, req.ReminderId, lead)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.UpdateLiveReminder200JSONResponse(toLiveReminder(r)), nil
}

func (s *server) DeleteLiveReminder(ctx context.Context, req gen.DeleteLiveReminderRequestObject) (gen.DeleteLiveReminderResponseObject, error) {
	session, err := s.liveReminders(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	if err := s.opts.LiveReminders.DeleteReminder(ctx, session, req.ReminderId); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.DeleteLiveReminder204Response{}, nil
}

func (e liveProblem) VisitListLiveRemindersResponse(w http.ResponseWriter) error  { return e.visit(w) }
func (e liveProblem) VisitCreateLiveReminderResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitUpdateLiveReminderResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitDeleteLiveReminderResponse(w http.ResponseWriter) error { return e.visit(w) }
