package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The programme guide of the viewers (concept 28 stage 2, contract 1.49.0, 09 8): the guide, the
// programme of a channel per day, the details of a programme, the search and the programme images,
// through Options.LiveProgrammes (nil answers 501). The service decides the right, the visibility
// of the channel and the window (rule 12); the handlers check only the bounds of the contract, and
// answer the 404 of a missing right before any 422 (08 3.1, AK-L-346).

// Bounds of the contract (getLiveGuide, searchLiveProgrammes).
const (
	defaultLiveGuidePage  = 50
	maxLiveGuidePage      = 100
	maxLiveGuideWindow    = 6 * time.Hour
	defaultLiveSearchPage = 50
	maxLiveSearchPage     = 100
	maxLiveSearchOffset   = 99 // at most 100 hits in all (09 8.4)
	minLiveSearchQ        = 2
	maxLiveSearchQ        = 100
	maxLiveSearchGenres   = 10
)

// liveProgrammeImageSizes are the widths of a programme image (contract getLiveProgrammeImage).
var liveProgrammeImageSizes = map[string]bool{"w320": true, "w640": true, "w1280": true}

// liveProgrammes returns the session of a programme operation, or model.ErrNotImplemented on a
// server without the programme service (501).
func (s *server) liveProgrammes(ctx context.Context) (model.Session, error) {
	session, ok := sessionFrom(ctx)
	switch {
	case !ok:
		return model.Session{}, errNoSession
	case s.opts.LiveProgrammes == nil:
		return model.Session{}, model.ErrNotImplemented
	}
	return session, nil
}

// liveRightFirst turns a validation error into the 404 of every live operation when the active
// profile has no right «Live-TV» (the right comes before the values, 08 3.1).
func liveRightFirst(session model.Session, err error) error {
	if err != nil && !session.LiveRights().TV {
		return model.ErrNotFound
	}
	return err
}

func toLiveProgrammeFlags(v []string) *[]gen.LiveProgrammeFlag {
	if len(v) == 0 {
		return nil
	}
	out := make([]gen.LiveProgrammeFlag, 0, len(v))
	for _, f := range v {
		out = append(out, gen.LiveProgrammeFlag(f))
	}
	return &out
}

func toLiveProgrammeBrief(p model.LiveProgrammeBrief) gen.LiveProgrammeBrief {
	return gen.LiveProgrammeBrief{Ref: p.Ref, Title: p.Title, Subtitle: optString(p.Subtitle), Start: p.Start.UnixMilli(),
		Stop: optMs(p.Stop), Flags: toLiveProgrammeFlags(p.Flags)}
}

func optLiveProgrammeBrief(p *model.LiveProgrammeBrief) *gen.LiveProgrammeBrief {
	if p == nil {
		return nil
	}
	out := toLiveProgrammeBrief(*p)
	return &out
}

func toLiveProgrammeBriefs(list []model.LiveProgrammeBrief) []gen.LiveProgrammeBrief {
	out := make([]gen.LiveProgrammeBrief, 0, len(list))
	for _, p := range list {
		out = append(out, toLiveProgrammeBrief(p))
	}
	return out
}

// liveProgrammeImage is the image reference of a programme: the URL of getLiveProgrammeImage in
// w640 with the content key; nil without an image.
func liveProgrammeImage(key string) *gen.LiveImageRef {
	if key == "" {
		return nil
	}
	return &gen.LiveImageRef{Url: fmt.Sprintf("%s/live/images/programme/%s/w640", BasePath, url.PathEscape(key)), Hash: &key}
}

func toLiveProgrammeCard(c model.LiveProgrammeCard) gen.LiveProgrammeCard {
	b := toLiveProgrammeBrief(c.LiveProgrammeBrief)
	return gen.LiveProgrammeCard{Ref: b.Ref, Title: b.Title, Subtitle: b.Subtitle, Start: b.Start, Stop: b.Stop, Flags: b.Flags,
		Channel: toLiveChannel(c.Channel), Genres: optStrings(c.Genres), Image: liveProgrammeImage(c.ImageKey)}
}

func toLiveProgrammeCards(list []model.LiveProgrammeCard) []gen.LiveProgrammeCard {
	out := make([]gen.LiveProgrammeCard, 0, len(list))
	for _, c := range list {
		out = append(out, toLiveProgrammeCard(c))
	}
	return out
}

func toLiveGenreCounts(list []model.LiveGenreCount) []gen.LiveGenreCount {
	out := make([]gen.LiveGenreCount, 0, len(list))
	for _, g := range list {
		out = append(out, gen.LiveGenreCount{Name: g.Name, Count: g.Count})
	}
	return out
}

func toLiveProgramme(p model.LiveProgramme) gen.LiveProgramme {
	b := toLiveProgrammeBrief(p.LiveProgrammeBrief)
	out := gen.LiveProgramme{Ref: b.Ref, Title: b.Title, Subtitle: b.Subtitle, Start: b.Start, Stop: b.Stop, Flags: b.Flags,
		Channel: toLiveChannel(p.Channel), Description: optString(p.Description), Genres: optStrings(p.Genres),
		Year: optPositive(p.Year), Image: liveProgrammeImage(p.ImageKey), EpgAsOf: optMs(p.EPGAsOf), EpgStale: optTrue(p.EPGStale),
		State: gen.LiveProgrammeState(p.State)}
	out.Actions.Watch, out.Actions.Remind = p.CanWatch, p.CanRemind
	if p.CanRecord { // stage 5 (contract 1.52.0); absent = false
		out.Actions.Record = &p.CanRecord
	}
	if p.CanRecordSeries { // stage 6 (contract 1.53.0); absent = false
		out.Actions.RecordSeries = &p.CanRecordSeries
	}
	if e := p.Episode; e != nil {
		out.Episode = &struct {
			Number   *int    `json:"number,omitempty"`
			Onscreen *string `json:"onscreen,omitempty"`
			Reliable *bool   `json:"reliable,omitempty"`
			Season   *int    `json:"season,omitempty"`
		}{Number: optPositive(e.Number), Onscreen: optString(e.Onscreen), Reliable: &e.Reliable, Season: optPositive(e.Season)}
	}
	if p.ReminderID != "" || p.RecordingID != "" || p.RuleID != "" {
		out.Mine = &struct {
			RecordingId    *string                 `json:"recordingId,omitempty"`
			RecordingState *gen.LiveRecordingState `json:"recordingState,omitempty"`
			ReminderId     *string                 `json:"reminderId,omitempty"`
			RuleId         *string                 `json:"ruleId,omitempty"`
		}{ReminderId: optString(p.ReminderID), RecordingId: optString(p.RecordingID), RuleId: optString(p.RuleID)}
		if p.RecordingID != "" && p.RecordingState != "" {
			st := gen.LiveRecordingState(p.RecordingState)
			out.Mine.RecordingState = &st
		}
	}
	if len(p.MoreAirings) > 0 {
		more := toLiveProgrammeCards(p.MoreAirings)
		out.MoreAirings = &more
	}
	return out
}

func (s *server) GetLiveGuide(ctx context.Context, req gen.GetLiveGuideRequestObject) (gen.GetLiveGuideResponseObject, error) {
	session, err := s.liveProgrammes(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	pr := req.Params
	offset, limit, err := radioPage(pr.Offset, pr.Limit, defaultLiveGuidePage, maxLiveGuidePage)
	from, to := time.UnixMilli(pr.From), time.UnixMilli(pr.To)
	if err == nil && (!to.After(from) || to.Sub(from) > maxLiveGuideWindow) {
		err = (&model.ValidationError{}).Add("to", "invalid_value")
	}
	if err == nil && len(deref(pr.Group)) > maxLiveGroupFilter {
		err = (&model.ValidationError{}).Add("group", "too_many")
	}
	if err != nil {
		return s.liveProblem(ctx, liveRightFirst(session, err)), nil
	}
	g, err := s.opts.LiveProgrammes.Guide(ctx, session, model.LiveGuideQuery{From: from, To: to, Favorites: deref(pr.Favorites),
		Groups: deref(pr.Group), Offset: offset, Limit: limit})
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := gen.GetLiveGuide200JSONResponse{From: g.From.UnixMilli(), To: g.To.UnixMilli(), Rows: make([]gen.LiveGuideRow, 0, len(g.Rows)),
		Total: g.Total, Offset: g.Offset}
	for _, r := range g.Rows {
		out.Rows = append(out.Rows, gen.LiveGuideRow{Channel: toLiveChannel(r.Channel), Programmes: toLiveProgrammeBriefs(r.Programmes),
			EpgAsOf: optMs(r.EPGAsOf), EpgStale: optTrue(r.EPGStale)})
	}
	return out, nil
}

func (s *server) ListLiveChannelProgrammes(ctx context.Context, req gen.ListLiveChannelProgrammesRequestObject) (gen.ListLiveChannelProgrammesResponseObject, error) {
	session, err := s.liveProgrammes(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	tz := strings.TrimSpace(req.Params.Tz)
	if tz == "" {
		err := error((&model.ValidationError{}).Add("tz", "required"))
		return s.liveProblem(ctx, liveRightFirst(session, err)), nil
	}
	day := req.Params.Day.Format(time.DateOnly)
	d, err := s.opts.LiveProgrammes.ChannelProgrammes(ctx, session, req.ChannelId, day, tz)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := gen.ListLiveChannelProgrammes200JSONResponse{Channel: toLiveChannel(d.Channel), Tz: d.TZ, HasEpg: d.HasEPG,
		Entries: make([]gen.LiveDayEntry, 0, len(d.Entries)), EpgAsOf: optMs(d.EPGAsOf), EpgStale: optTrue(d.EPGStale)}
	out.Day = req.Params.Day
	for _, e := range d.Entries {
		out.Entries = append(out.Entries, gen.LiveDayEntry{Programme: optLiveProgrammeBrief(e.Programme), GapFrom: optMs(e.GapFrom),
			GapTo: optMs(e.GapTo)})
	}
	return out, nil
}

func (s *server) GetLiveProgramme(ctx context.Context, req gen.GetLiveProgrammeRequestObject) (gen.GetLiveProgrammeResponseObject, error) {
	session, err := s.liveProgrammes(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	p, err := s.opts.LiveProgrammes.Programme(ctx, session, req.ProgrammeRef)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.GetLiveProgramme200JSONResponse(toLiveProgramme(p)), nil
}

func (s *server) SearchLiveProgrammes(ctx context.Context, req gen.SearchLiveProgrammesRequestObject) (gen.SearchLiveProgrammesResponseObject, error) {
	session, err := s.liveProgrammes(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	pr := req.Params
	offset, limit, err := radioPage(pr.Offset, pr.Limit, defaultLiveSearchPage, maxLiveSearchPage)
	q, genres := strings.TrimSpace(deref(pr.Q)), deref(pr.Genre)
	var verr *model.ValidationError
	switch n := utf8.RuneCountInString(q); {
	case q == "" && len(genres) == 0:
		verr = verr.Add("q", "required")
	case q != "" && n < minLiveSearchQ:
		verr = verr.Add("q", "too_short")
	case n > maxLiveSearchQ:
		verr = verr.Add("q", "too_long")
	}
	if len(genres) > maxLiveSearchGenres {
		verr = verr.Add("genre", "too_many")
	}
	if offset > maxLiveSearchOffset {
		verr = verr.Add("offset", "invalid_value")
	}
	if len(deref(pr.Group)) > maxLiveGroupFilter {
		verr = verr.Add("group", "too_many")
	}
	if err == nil && verr != nil {
		err = verr
	}
	if err != nil {
		return s.liveProblem(ctx, liveRightFirst(session, err)), nil
	}
	when := "week"
	if pr.When != nil {
		when = string(*pr.When)
	}
	page, err := s.opts.LiveProgrammes.SearchProgrammes(ctx, session, model.LiveProgrammeSearch{Q: q, Genres: genres, When: when,
		TZ: deref(pr.Tz), Favorites: deref(pr.Favorites), Groups: deref(pr.Group), Offset: offset, Limit: limit})
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.SearchLiveProgrammes200JSONResponse{Items: toLiveProgrammeCards(page.Items), Total: page.Total, Offset: page.Offset,
		Genres: toLiveGenreCounts(page.Genres), MissingEpgChannels: page.MissingEPGChannels}, nil
}

// getLiveProgrammeImage serves a programme image for the active profile (x-visibility scoped);
// the service answers 404 without the right, for an unknown key and with images off.
func (s *server) getLiveProgrammeImage(w http.ResponseWriter, r *http.Request) {
	session, ok := sessionFrom(r.Context())
	if s.opts.LiveProgrammes == nil || !ok {
		s.p.mapError(w, r, model.ErrNotImplemented)
		return
	}
	key, size := chi.URLParam(r, "id"), chi.URLParam(r, "size")
	if !liveImageKey(key) || !liveProgrammeImageSizes[size] {
		s.p.write(w, r, http.StatusNotFound, "not_found", "")
		return
	}
	w.Header().Add("Vary", "Accept")
	src, err := s.opts.LiveProgrammes.ProgrammeImage(r.Context(), session, key, size, acceptsWebP(r.Header.Values("Accept")))
	if err != nil {
		s.p.mapLiveError(w, r, err)
		return
	}
	defer src.File.Close()
	w.Header().Set("Content-Type", src.MediaType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeContent(w, r, "", src.ModTime, src.File)
}

// liveImageKey reports whether key has the form of the contract: 16 to 64 lower-case hex digits.
func liveImageKey(key string) bool {
	if len(key) < 16 || len(key) > 64 {
		return false
	}
	for _, c := range key {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func (e liveProblem) VisitGetLiveGuideResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitListLiveChannelProgrammesResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitGetLiveProgrammeResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitSearchLiveProgrammesResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
