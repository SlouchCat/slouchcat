package dvr

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The operations that create, change, stop and delete recordings (08 2.10, 3.5; 11 1, 2.5, 3.6,
// 7, 8; 07 10.5). Every one checks the right and the ownership first (RT-12), then the values.

// planned is a request resolved to the row it makes.
type planned struct {
	kind                         string
	channel                      chanInfo
	coreStart, coreEnd, maxEnd   time.Time
	pre, post                    int
	title, subtitle, description string
	prog                         *ProgrammeTarget // single only
	retention                    sql.NullInt64
}

// chanInfo is a channel as a recording copies it.
type chanInfo struct {
	ID          int64
	Name        string
	Number      int
	BitrateKbps int64
}

func (p planned) writeStart() time.Time { return p.coreStart.Add(-time.Duration(p.pre) * time.Minute) }

func (p planned) writeEnd() time.Time {
	if p.coreEnd.IsZero() {
		return p.maxEnd
	}
	return p.coreEnd.Add(time.Duration(p.post) * time.Minute)
}

func (p planned) expected() int64 {
	return Expected(p.channel.BitrateKbps, p.writeEnd().Sub(p.writeStart()))
}

// channelInfo is the channel id the session sees, with its stored bitrate.
func (s *Service) channelInfo(ctx context.Context, session model.Session, id int64) (chanInfo, error) {
	c, err := s.o.Channels.Channel(ctx, session, id)
	if err != nil {
		return chanInfo{}, err
	}
	out := chanInfo{ID: c.ID, Name: c.Name, Number: c.Number}
	if row, err := s.read.DvpChannel(ctx, id); err == nil {
		out.BitrateKbps = row.BitrateKbps.Int64
	}
	return out, nil
}

// current is the programme of a channel that runs at now, if the guide has one.
func (s *Service) current(ctx context.Context, channelID int64, now time.Time) (Programme, bool) {
	if s.o.Programmes == nil {
		return Programme{}, false
	}
	progs, ok, err := s.o.Programmes.Window(ctx, channelID, now.Add(-24*time.Hour), now)
	if err != nil || !ok {
		return Programme{}, false
	}
	for i := len(progs) - 1; i >= 0; i-- {
		p := progs[i]
		if !p.Start.After(now) && p.Stop.After(now) {
			return p, true
		}
	}
	return Programme{}, false
}

// resolve turns a valid request into the row it makes (11 1): instant from now at the live edge
// (E-28-37 (a)) to the end of the running programme plus post-roll or «bis ich stoppe» up to the
// maximum; single from the programme of the guide; manual with the times given. The pre- and
// post-roll without a value are the defaults of the administration at this moment, for manual 0
// (interpretation Z-7).
func (s *Service) resolve(ctx context.Context, session model.Session, c model.LiveRecordingCreate, cfg config, now time.Time) (planned, error) {
	or := func(v *int, d int) int {
		if v != nil {
			return *v
		}
		return d
	}
	p := planned{kind: c.Kind}
	if c.RetentionDays != nil && *c.RetentionDays != 0 {
		p.retention = nint(int64(*c.RetentionDays))
	}
	switch c.Kind {
	case model.LiveRecordingInstant:
		ch, err := s.channelInfo(ctx, session, c.ChannelID)
		if err != nil {
			return planned{}, err
		}
		p.channel, p.coreStart, p.title = ch, now, ch.Name
		prog, ok := s.current(ctx, ch.ID, now)
		if ok {
			p.title, p.subtitle = prog.Title, prog.Subtitle
		}
		until := c.Until
		if until == "" {
			until = model.LiveUntilStopped
			if ok {
				until = model.LiveUntilProgrammeEnd
			}
		}
		if until == model.LiveUntilProgrammeEnd {
			if !ok {
				return planned{}, model.ErrLiveNoEPG
			}
			p.coreEnd, p.post = prog.Stop, or(c.PostMinutes, cfg.post)
		} else {
			p.maxEnd = now.Add(cfg.instantMax)
		}
	case model.LiveRecordingSingle:
		t, err := s.o.Programmes.Target(ctx, session, c.ProgrammeRef)
		if err != nil {
			return planned{}, err
		}
		if t.Stop.IsZero() {
			return planned{}, (&model.ValidationError{}).Add("programmeRef", "invalid_value")
		}
		if !t.Stop.After(now) {
			return planned{}, model.ErrLiveProgrammePast
		}
		ch, err := s.channelInfo(ctx, session, t.ChannelID)
		if err != nil {
			return planned{}, err
		}
		p.channel, p.coreStart, p.coreEnd, p.title, p.subtitle = ch, t.Start, t.Stop, t.Title, t.Subtitle
		p.pre, p.post, p.prog = or(c.PreMinutes, cfg.pre), or(c.PostMinutes, cfg.post), &t
	case model.LiveRecordingManual:
		ch, err := s.channelInfo(ctx, session, c.ChannelID)
		if err != nil {
			return planned{}, err
		}
		if !c.End.After(now) {
			return planned{}, model.ErrLiveProgrammePast
		}
		p.channel, p.coreStart, p.coreEnd, p.title = ch, c.Start.UTC(), c.End.UTC(), c.Name
		p.pre, p.post = or(c.PreMinutes, 0), or(c.PostMinutes, 0)
	}
	return p, nil
}

// Preview implements api.LiveRecordingService: the times, the forecast and the warnings of a
// request; nothing is stored.
func (s *Service) Preview(ctx context.Context, session model.Session, c model.LiveRecordingCreate) (model.LiveRecordingPreview, error) {
	if err := s.checkOwn(session); err != nil {
		return model.LiveRecordingPreview{}, err
	}
	if err := c.Validate(); err != nil {
		return model.LiveRecordingPreview{}, err
	}
	cfg, err := s.config(ctx)
	if err != nil {
		return model.LiveRecordingPreview{}, err
	}
	now := s.o.Clock.Now()
	p, err := s.resolve(ctx, session, c, cfg, now)
	if err != nil {
		return model.LiveRecordingPreview{}, err
	}
	exp := p.expected()
	ws, _, err := s.warnings(ctx, candidate{accountID: session.Account.ID, profileID: session.Profile.ID, channelID: p.channel.ID,
		writeStart: p.writeStart(), writeEnd: p.writeEnd(), expected: exp, titleNorm: progNorm(p), subtitle: p.subtitle})
	if err != nil {
		return model.LiveRecordingPreview{}, err
	}
	return model.LiveRecordingPreview{Start: p.writeStart(), End: p.writeEnd(), StartsNow: !p.writeStart().After(now), ExpectedBytes: &exp,
		Warnings: ws, Defaults: model.LiveRecordingDefaults{PreMinutes: cfg.pre, PostMinutes: cfg.post, RetentionDays: cfg.retention}}, nil
}

func progNorm(p planned) string {
	if p.prog == nil {
		return ""
	}
	return p.prog.TitleNorm
}

// Create implements api.LiveRecordingService. An equal request answers the existing row (RD-10,
// 11 2.5). An instant recording starts at once and answers 507 for a full quota or location, 503
// without a location, 429/503 (LiveCapacityError) for the server cap; an appointment is stored
// with its warnings (E-4: saving works anyway) and the planner takes it.
func (s *Service) Create(ctx context.Context, session model.Session, c model.LiveRecordingCreate) (model.LiveRecordingCreated, error) {
	if err := s.checkOwn(session); err != nil {
		return model.LiveRecordingCreated{}, err
	}
	if err := c.Validate(); err != nil {
		return model.LiveRecordingCreated{}, err
	}
	cfg, err := s.config(ctx)
	if err != nil {
		return model.LiveRecordingCreated{}, err
	}
	now := s.o.Clock.Now()
	p, err := s.resolve(ctx, session, c, cfg, now)
	if err != nil {
		return model.LiveRecordingCreated{}, err
	}
	if id, ok, err := s.same(ctx, session, p); err != nil {
		return model.LiveRecordingCreated{}, err
	} else if ok {
		return s.created(ctx, session, id, false)
	}
	if p.kind == model.LiveRecordingInstant {
		if err := s.checkPlace(); err != nil {
			return model.LiveRecordingCreated{}, err
		}
	}
	id := newID(now)
	if err := s.insert(ctx, session, id, p, now); err != nil {
		if existing, ok, serr := s.same(ctx, session, p); serr == nil && ok { // a concurrent equal create won
			return s.created(ctx, session, existing, false)
		}
		return model.LiveRecordingCreated{}, err
	}
	if p.kind == model.LiveRecordingInstant {
		if err := s.startInstant(ctx, id, cfg); err != nil {
			s.discard(ctx, id)
			return model.LiveRecordingCreated{}, err
		}
	} else {
		_, bits, err := s.warnings(ctx, candidate{id: id, accountID: session.Account.ID, profileID: session.Profile.ID,
			channelID: p.channel.ID, writeStart: p.writeStart(), writeEnd: p.writeEnd(), expected: p.expected(), titleNorm: progNorm(p),
			subtitle: p.subtitle})
		if err == nil && bits != 0 {
			_ = s.write.DvpConflicts(ctx, liveq.DvpConflictsParams{Conflicts: bits, ID: id})
		}
		if err := s.Replan(ctx, id); err != nil {
			s.o.Logger.WarnContext(ctx, "plan live recording", "recording_id", id, "err", err)
		}
	}
	return s.created(ctx, session, id, true)
}

// same finds the row an equal create meets (11 2.5).
func (s *Service) same(ctx context.Context, session model.Session, p planned) (string, bool, error) {
	arg := liveq.DvpSameParams{ProfileID: nint(session.Profile.ID), ChannelID: nint(p.channel.ID), Kind: p.kind,
		CoreStart: p.coreStart.UnixMilli(), CoreEnd: ntime(p.coreEnd)}
	if p.prog != nil {
		arg.ProgStartUtc, arg.ProgTitleNorm = nint(p.prog.Start.UnixMilli()), nstr(p.prog.TitleNorm)
	}
	id, err := s.read.DvpSame(ctx, arg)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("find live recording: %w", err)
	}
	return id, true, nil
}

// created answers a stored row with its warnings.
func (s *Service) created(ctx context.Context, session model.Session, id string, isNew bool) (model.LiveRecordingCreated, error) {
	a, err := s.rowFor(ctx, session, id)
	if err != nil {
		return model.LiveRecordingCreated{}, err
	}
	d, err := s.detail(ctx, session, a)
	if err != nil {
		return model.LiveRecordingCreated{}, err
	}
	out := model.LiveRecordingCreated{Recording: d, Created: isNew}
	if isAppointment(a.row.State) {
		ws, _, err := s.warnings(ctx, candidateOf(a.row))
		if err != nil {
			return model.LiveRecordingCreated{}, err
		}
		out.Warnings = ws
	}
	return out, nil
}

// insert stores the row of p as an appointment of the session's profile.
func (s *Service) insert(ctx context.Context, session model.Session, id string, p planned, now time.Time) error {
	exp := p.expected()
	arg := liveq.DvpInsertParams{ID: id, Kind: p.kind, ProfileID: nint(session.Profile.ID), AccountID: nint(session.Account.ID),
		ChannelID: nint(p.channel.ID), ChannelName: p.channel.Name, CoreStart: p.coreStart.UnixMilli(), CoreEnd: ntime(p.coreEnd),
		MaxEnd: ntime(p.maxEnd), PreMinutes: int64(p.pre), PostMinutes: int64(p.post), Title: p.title, Subtitle: nstr(p.subtitle),
		Description: nstr(p.description), State: StateScheduled, ExpectedBytes: nint(exp), RetentionDays: p.retention,
		Now: now.UnixMilli()}
	if model.AgeLimited(session.Profile.MaxRating, session.Account.MaxRating) {
		arg.OwnerAgeLimited = 1
	}
	if p.channel.Number > 0 {
		arg.ChannelNumber = nint(int64(p.channel.Number))
	}
	if t := p.prog; t != nil {
		arg.EpgSourceID, arg.EpgXmltvID = nint(t.EPGSourceID), nstr(t.XMLTVID)
		arg.ProgStartUtc, arg.ProgStopUtc, arg.ProgTitle = nint(t.Start.UnixMilli()), ntime(t.Stop), nstr(t.Title)
		arg.ProgTitleNorm, arg.ProgSubtitle, arg.ProgEpisodeNs = nstr(t.TitleNorm), nstr(t.Subtitle), nstr(t.EpisodeNS)
		arg.ProgEpisodeOnscreen, arg.ProgExtID, arg.ProgMatchState = nstr(t.Onscreen), nstr(t.ExtID), nstr(model.LiveRecMatchExact)
	}
	if err := s.write.DvpInsert(ctx, arg); err != nil {
		return fmt.Errorf("insert live recording: %w", err)
	}
	return nil
}

// checkPlace is the location check of an instant recording (08 3.5): 503 without one, 507 at its
// reserve.
func (s *Service) checkPlace() error {
	p, err := s.o.Space.Place()
	if err != nil {
		return model.ErrLiveStorageUnavailable
	}
	if err := s.o.Space.Room(p, 0); err != nil {
		if errors.Is(err, ErrStorageFull) {
			return model.ErrLiveStorageFull
		}
		return model.ErrLiveStorageUnavailable
	}
	return nil
}

// startInstant opens the reception and begins writing of a stored instant recording at once.
func (s *Service) startInstant(ctx context.Context, id string, cfg config) error {
	row, err := s.read.DvpGet(ctx, id)
	if err != nil {
		return err
	}
	r := recordingOf(row)
	if ch, err := s.read.DvpChannel(ctx, r.ChannelID); err != nil || ch.Usable != 1 {
		return model.ErrNotFound
	}
	st, err := s.o.Streams.Hold(ctx, id, r.ChannelID)
	switch {
	case errors.Is(err, ErrServerBusy), errors.Is(err, ErrSourceRejected):
		return &model.LiveCapacityError{Limit: cfg.maxIngests}
	case errors.Is(err, ErrChannelUnavailable):
		return model.ErrNotFound
	case err != nil:
		return fmt.Errorf("hold live recording: %w", err)
	}
	reason, err := s.transition(ctx, id, r.Rev)
	if err != nil || reason != "" {
		st.Release()
		switch {
		case err != nil:
			return err
		case reason == FailQuotaFull:
			return model.ErrLiveQuotaFull
		default:
			return &model.LiveCapacityError{Limit: cfg.maxConcurrent}
		}
	}
	e := s.entryOf(r, cfg)
	e.stream, e.phase, e.reserved, e.checked = st, phaseHeld, true, true
	// An instant recording begins at the live edge with the first keyframe (11 1): the time the
	// reception takes to connect is no gap, so a stopped instant recording with data is «fertig»
	// (11 3.6), not «unvollständig».
	w, err := s.o.Recorder.Start(ctx, Job{RecordingID: id, Stream: st})
	if err != nil {
		st.Release()
		if errors.Is(err, ErrStorageMissing) {
			return model.ErrLiveStorageUnavailable
		}
		return fmt.Errorf("start live recording: %w", err)
	}
	s.attach(e, w)
	s.arm()
	return nil
}

// attach puts a running writer into the planner with its watcher.
func (s *Service) attach(e *planEntry, w *Writer) {
	s.mu.Lock()
	e.writer, e.phase, e.stopped = w, phaseWriting, make(chan struct{})
	s.entries[e.rec.ID] = e
	stopped := e.stopped
	s.wg.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.wg.Done()
		s.watch(e, w, stopped)
	}()
}

// discard removes a row that never became a recording (an instant recording refused at its start).
func (s *Service) discard(ctx context.Context, id string) {
	if _, err := s.write.DvpMarkDeleting(ctx, liveq.DvpMarkDeletingParams{Now: s.o.Clock.Now().UnixMilli(), ID: id}); err == nil {
		_, _ = s.write.DvpPurgeRow(ctx, id)
	}
	_, _ = s.write.DvpDeleteAppointment(ctx, id)
	s.forget(id)
}

// Update implements api.LiveRecordingService. Only the own profile changes a row (the primary
// profile reads the appointments of its profiles only, E-28-43 (B)). An appointment takes new
// pre- and post-roll, a manual one also new times and channel; a running recording a later end
// only (a change acts on the future only, AK-L-135); every row its retention, the mark «behalten»
// and the acknowledged notes. New times raise rev and replan (RD-15).
func (s *Service) Update(ctx context.Context, session model.Session, recordingID string, u model.LiveRecordingUpdate) (model.LiveRecording, error) {
	a, err := s.rowFor(ctx, session, recordingID)
	if err != nil {
		return model.LiveRecording{}, err
	}
	if !a.own {
		return model.LiveRecording{}, model.ErrNotFound
	}
	r := a.row
	if u.Rev != nil && int64(*u.Rev) != r.Rev {
		return model.LiveRecording{}, &model.LiveRecordingConflictError{Reason: model.LiveConflictRecordingChanged, Rev: int(r.Rev)}
	}
	if err := s.validateUpdate(r, u); err != nil {
		return model.LiveRecording{}, err
	}
	now := s.o.Clock.Now()
	if timesChanged(u) {
		if err := s.updateTimes(ctx, session, r, u, now); err != nil {
			return model.LiveRecording{}, err
		}
	}
	if u.ChooseCandidate != "" {
		if err := s.choose(ctx, session, r, u.ChooseCandidate, now); err != nil {
			return model.LiveRecording{}, err
		}
	}
	if u.RetentionDays != nil || u.Keep != nil || len(u.Acknowledge) > 0 {
		arg := liveq.DvpUpdateKeepParams{RetentionDays: r.RetentionDays, Keep: r.Keep, AckedWarnings: r.AckedWarnings, Now: now.UnixMilli(),
			ID: r.ID}
		if d := u.RetentionDays; d != nil {
			arg.RetentionDays = sql.NullInt64{Int64: int64(*d), Valid: *d != 0}
		}
		if u.Keep != nil {
			arg.Keep = 0
			if *u.Keep {
				arg.Keep = 1
			}
		}
		for _, k := range u.Acknowledge {
			arg.AckedWarnings |= ackBits[k]
		}
		if _, err := s.write.DvpUpdateKeep(ctx, arg); err != nil {
			return model.LiveRecording{}, fmt.Errorf("update live recording: %w", err)
		}
	}
	if timesChanged(u) || u.ChooseCandidate != "" || len(u.Acknowledge) > 0 {
		if err := s.Replan(ctx, r.ID); err != nil {
			s.o.Logger.WarnContext(ctx, "plan live recording", "recording_id", r.ID, "err", err)
		}
		s.storeConflicts(ctx, r.ID)
	}
	return s.Recording(ctx, session, recordingID)
}

func timesChanged(u model.LiveRecordingUpdate) bool {
	return u.PreMinutes != nil || u.PostMinutes != nil || u.Start != nil || u.End != nil || u.ChannelID != nil || u.ExtendToProgrammeEnd
}

// validateUpdate checks the values of u against the state and kind of r.
func (s *Service) validateUpdate(r liveq.LiveRecording, u model.LiveRecordingUpdate) error {
	var v *model.ValidationError
	appointment := r.State == StateScheduled || r.State == StateSuspended
	running := isRunning(r.State)
	if u.PreMinutes != nil && (*u.PreMinutes < 0 || *u.PreMinutes > 30) {
		v = v.Add("preMinutes", "out_of_range")
	}
	if u.PostMinutes != nil && (*u.PostMinutes < 0 || *u.PostMinutes > 60) {
		v = v.Add("postMinutes", "out_of_range")
	}
	if d := u.RetentionDays; d != nil && *d != 0 && !slices.Contains(model.LiveRetentionChoices, *d) {
		v = v.Add("retentionDays", "invalid_value")
	}
	for _, k := range u.Acknowledge {
		if _, ok := ackBits[k]; !ok {
			v = v.Add("acknowledge", "invalid_value")
			break
		}
	}
	if u.PreMinutes != nil && !appointment {
		v = v.Add("preMinutes", "not_allowed")
	}
	if u.PostMinutes != nil && !appointment && !running {
		v = v.Add("postMinutes", "not_allowed")
	}
	manualAppointment := appointment && r.Kind == KindManual
	if (u.Start != nil || u.ChannelID != nil) && !manualAppointment {
		if u.Start != nil {
			v = v.Add("start", "not_allowed")
		}
		if u.ChannelID != nil {
			v = v.Add("channelId", "not_allowed")
		}
	}
	// A new end only for a manual recording, planned or running, within its 24 hours (Z-9); an
	// instant recording extends only to the end of its programme, a single one only by its
	// post-roll (at most 60 minutes), so no running recording grows without a bound (M-3).
	if u.End != nil && r.Kind != KindManual {
		v = v.Add("end", "not_allowed")
	} else if u.End != nil && !manualAppointment && !running {
		v = v.Add("end", "not_allowed")
	}
	if u.ExtendToProgrammeEnd && (!running || r.Kind != KindInstant) {
		v = v.Add("extendToProgrammeEnd", "not_allowed")
	}
	if u.ChooseCandidate != "" && (!appointment || r.ProgMatchState.String != model.LiveRecMatchAmbiguous) {
		v = v.Add("chooseCandidate", "not_allowed")
	}
	if v != nil {
		return v
	}
	return nil
}

// updateTimes stores new times of r; a running one only ends later (never earlier than now).
func (s *Service) updateTimes(ctx context.Context, session model.Session, r liveq.LiveRecording, u model.LiveRecordingUpdate, now time.Time) error {
	arg := liveq.DvpUpdateTimesParams{CoreStart: r.CoreStart, CoreEnd: r.CoreEnd, MaxEnd: r.MaxEnd, PreMinutes: r.PreMinutes,
		PostMinutes: r.PostMinutes, ChannelID: r.ChannelID, ChannelName: r.ChannelName, ChannelNumber: r.ChannelNumber,
		ExpectedBytes: r.ExpectedBytes, Now: now.UnixMilli(), ID: r.ID, Rev: r.Rev}
	if u.PreMinutes != nil {
		arg.PreMinutes = int64(*u.PreMinutes)
	}
	if u.PostMinutes != nil {
		arg.PostMinutes = int64(*u.PostMinutes)
	}
	if u.Start != nil {
		arg.CoreStart = u.Start.UnixMilli()
	}
	if u.End != nil {
		arg.CoreEnd = nint(u.End.UnixMilli())
	}
	if u.ChannelID != nil {
		ch, err := s.channelInfo(ctx, session, *u.ChannelID)
		if err != nil {
			return err
		}
		arg.ChannelID, arg.ChannelName = nint(ch.ID), ch.Name
		arg.ChannelNumber = sql.NullInt64{Int64: int64(ch.Number), Valid: ch.Number > 0}
	}
	if u.ExtendToProgrammeEnd {
		prog, ok := s.current(ctx, r.ChannelID.Int64, now)
		if !ok {
			return model.ErrLiveNoEPG
		}
		cfg, err := s.config(ctx)
		if err != nil {
			return err
		}
		arg.CoreEnd, arg.PostMinutes = nint(prog.Stop.UnixMilli()), int64(cfg.post)
	}
	nr := recordingOf(liveq.LiveRecording{CoreStart: arg.CoreStart, CoreEnd: arg.CoreEnd, MaxEnd: arg.MaxEnd, PreMinutes: arg.PreMinutes,
		PostMinutes: arg.PostMinutes})
	var v *model.ValidationError
	switch {
	case arg.CoreEnd.Valid && arg.CoreEnd.Int64 <= arg.CoreStart:
		v = v.Add("end", "before_start")
	case arg.CoreEnd.Valid && r.Kind == KindManual && ms(arg.CoreEnd.Int64).Sub(ms(arg.CoreStart)) > model.MaxLiveManualRecording:
		v = v.Add("end", "too_long")
	case !nr.WriteEnd().After(now):
		v = v.Add("end", "past")
	case isRunning(r.State) && nr.WriteEnd().Before(recordingOf(r).WriteEnd()):
		v = v.Add("end", "not_allowed") // a running recording is never shortened (LA-14 «verlängert, nie gekürzt»)
	}
	if v != nil {
		return v
	}
	if r.ChannelID.Valid {
		if ch, err := s.read.DvpChannel(ctx, arg.ChannelID.Int64); err == nil {
			arg.ExpectedBytes = nint(Expected(ch.BitrateKbps.Int64, nr.WriteEnd().Sub(nr.WriteStart())))
		}
	}
	n, err := s.write.DvpUpdateTimes(ctx, arg)
	if err != nil {
		return fmt.Errorf("update live recording: %w", err)
	}
	if n == 0 {
		return s.changed(ctx, r.ID)
	}
	return nil
}

// choose takes a candidate of an ambiguous appointment (11 2.3, LS-11).
func (s *Service) choose(ctx context.Context, session model.Session, r liveq.LiveRecording, ref string, now time.Time) error {
	t, err := s.o.Programmes.Target(ctx, session, ref)
	if err != nil {
		return err
	}
	if t.ChannelID != r.ChannelID.Int64 || t.Stop.IsZero() {
		return (&model.ValidationError{}).Add("chooseCandidate", "invalid_value")
	}
	if !t.Stop.After(now) {
		return model.ErrLiveProgrammePast
	}
	row, err := s.read.DvpGet(ctx, r.ID)
	if err != nil {
		return fmt.Errorf("get live recording: %w", err)
	}
	var bitrate int64
	if ch, err := s.read.DvpChannel(ctx, t.ChannelID); err == nil {
		bitrate = ch.BitrateKbps.Int64
	}
	d := t.Stop.Sub(t.Start) + time.Duration(row.PreMinutes+row.PostMinutes)*time.Minute
	n, err := s.write.DvpChooseCandidate(ctx, liveq.DvpChooseCandidateParams{CoreStart: t.Start.UnixMilli(), CoreEnd: nint(t.Stop.UnixMilli()),
		Now: nint(now.UnixMilli()), ProgTitle: nstr(t.Title), ProgTitleNorm: nstr(t.TitleNorm), ProgSubtitle: nstr(t.Subtitle),
		ProgEpisodeNs: nstr(t.EpisodeNS), ProgEpisodeOnscreen: nstr(t.Onscreen), ProgExtID: nstr(t.ExtID),
		ExpectedBytes: nint(Expected(bitrate, d)), ID: r.ID, Rev: row.Rev})
	if err != nil {
		return fmt.Errorf("choose live recording candidate: %w", err)
	}
	if n == 0 {
		return s.changed(ctx, r.ID)
	}
	return nil
}

// changed is the conflict of an update that met another rev.
func (s *Service) changed(ctx context.Context, id string) error {
	row, err := s.read.DvpGet(ctx, id)
	if err != nil {
		return model.ErrNotFound
	}
	return &model.LiveRecordingConflictError{Reason: model.LiveConflictRecordingChanged, Rev: int(row.Rev)}
}

// storeConflicts stores the conflicts of an appointment the profile changed itself (no bell: it
// sees them in the answer).
func (s *Service) storeConflicts(ctx context.Context, id string) {
	row, err := s.read.DvpGet(ctx, id)
	if err != nil || row.State != StateScheduled {
		return
	}
	if _, bits, err := s.warnings(ctx, candidateOf(row)); err == nil && bits != row.Conflicts {
		_ = s.write.DvpConflicts(ctx, liveq.DvpConflictsParams{Conflicts: bits, ID: id})
	}
}

// Stop implements api.LiveRecordingService: a running recording ends now and stays (a stopped
// instant recording with data is «completed», another one «cancelled» by the profile, 11 3.6); an
// ended one is answered as it is; an appointment is 409 changed (interpretation of P2, J).
func (s *Service) Stop(ctx context.Context, session model.Session, recordingID string) (model.LiveRecording, error) {
	a, err := s.rowFor(ctx, session, recordingID)
	if err != nil {
		return model.LiveRecording{}, err
	}
	if !a.own {
		return model.LiveRecording{}, model.ErrNotFound
	}
	switch {
	case a.row.State == StateScheduled || a.row.State == StateSuspended:
		return model.LiveRecording{}, &model.LiveRecordingConflictError{Reason: model.LiveConflictRecordingChanged, Rev: int(a.row.Rev)}
	case isRunning(a.row.State):
		if err := s.stopRunning(ctx, recordingID, stopByProfile); err != nil {
			return model.LiveRecording{}, err
		}
	}
	return s.Recording(ctx, session, recordingID)
}

// stopRunning ends the running recording id now with cancel and waits for its writer.
func (s *Service) stopRunning(ctx context.Context, id string, cancel Reason) error {
	deadline := time.Now().Add(stopTimeout)
	for {
		s.mu.Lock()
		e, ok := s.entries[id]
		if ok && !e.busy && e.phase == phaseWriting {
			e.busy = true
			s.mu.Unlock()
			s.end(ctx, e, s.o.Clock.Now(), cancel)
			return nil
		}
		s.mu.Unlock()
		if !ok {
			// No writer runs (the planner lost it): the row ends as it stands.
			s.finish(ctx, id, s.o.Clock.Now(), Result{}, cancel)
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("dvr: recording %s did not stop in time", id)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// Delete implements api.LiveRecordingService (07 10.5): an own appointment goes at once (no data,
// 11 3.6), an own appointment of a rule is left out (Z-7); a running recording is 409 running; an ended one goes to deleting and its files with
// the purge. When the primary profile deletes the recording of a profile with an age limit, the
// same transaction writes the bell entry of that profile (E-28-43 (B)). The sessions that play it
// end afterwards (ended_by revoked, Z-22).
func (s *Service) Delete(ctx context.Context, session model.Session, recordingID string) error {
	a, err := s.rowFor(ctx, session, recordingID)
	if err != nil {
		return err
	}
	r := a.row
	switch {
	case r.State == StateScheduled || r.State == StateSuspended:
		if !a.own {
			return model.ErrNotFound // appointments of the profiles are read only (E-28-43 (B), AK-L-364)
		}
		var n int64
		if r.Kind == KindRule {
			// Z-7: an appointment of a rule is left out, with or without skip (older apps): it stays as
			// cancelled (skipped) until its end, so expand does not plan it again (07 9, W-17).
			n, err = s.write.DvpSkipAppointment(ctx, liveq.DvpSkipAppointmentParams{Now: s.o.Clock.Now().UnixMilli(), ID: r.ID})
		} else {
			n, err = s.write.DvpDeleteAppointment(ctx, r.ID)
		}
		if err != nil {
			return fmt.Errorf("delete live recording: %w", err)
		} else if n == 0 {
			return s.runningOrGone(ctx, r.ID)
		}
		s.forget(r.ID)
		return nil
	case isRunning(r.State):
		return &model.LiveRecordingConflictError{Reason: model.LiveConflictRunning, Rev: int(r.Rev)}
	}
	now := s.o.Clock.Now()
	err = s.tx(ctx, func(q *liveq.Queries) error {
		n, err := q.DvpMarkDeleting(ctx, liveq.DvpMarkDeletingParams{Now: now.UnixMilli(), ID: r.ID})
		if err != nil {
			return err
		}
		if n == 0 {
			return errGone
		}
		if a.own {
			return nil
		}
		detail, _ := json.Marshal(struct {
			Title       string `json:"title,omitempty"`
			ChannelID   int64  `json:"channelId,omitempty"`
			ChannelName string `json:"channelName,omitempty"`
			At          int64  `json:"at,omitempty"`
		}{r.Title, r.ChannelID.Int64, r.ChannelName, r.CoreStart})
		return q.DvpBellDeleted(ctx, liveq.DvpBellDeletedParams{ProfileID: r.ProfileID.Int64, ID: nstr(r.ID),
			LiveDetail: nstr(string(detail)), Now: now.UnixMilli()})
	})
	if errors.Is(err, errGone) {
		return s.runningOrGone(ctx, r.ID)
	}
	if err != nil {
		return fmt.Errorf("delete live recording: %w", err)
	}
	if s.o.EndPlayback != nil {
		s.o.EndPlayback(r.ID)
	}
	s.enqueuePurge(ctx)
	return nil
}

var errGone = errors.New("dvr: recording gone")

func (s *Service) runningOrGone(ctx context.Context, id string) error {
	row, err := s.read.DvpGet(ctx, id)
	if err == nil && isRunning(row.State) {
		return &model.LiveRecordingConflictError{Reason: model.LiveConflictRunning, Rev: int(row.Rev)}
	}
	return model.ErrNotFound
}

// DeleteMany implements api.LiveRecordingService: each like Delete, the others named.
func (s *Service) DeleteMany(ctx context.Context, session model.Session, recordingIDs []string) (model.LiveRecordingsDeleted, error) {
	// RT-12, 08 3.1: the right first. Without «Aufnahmen» and without the recordings of other
	// profiles (A-12) the request is the same 404 as every other one, never a list of skipped ids.
	if r := session.LiveRights(); !session.HasProfile() || (!r.Recordings && !r.ProfileRecordings) ||
		s.blocked(session.Account.ID, session.Profile.ID) {
		return model.LiveRecordingsDeleted{}, model.ErrNotFound
	}
	var out model.LiveRecordingsDeleted
	for _, id := range recordingIDs {
		err := s.Delete(ctx, session, id)
		var c *model.LiveRecordingConflictError
		switch {
		case err == nil:
			out.Deleted++
		case errors.Is(err, model.ErrNotFound):
			out.Skipped = append(out.Skipped, model.LiveRecordingSkipped{ID: id, Reason: "not_found"})
		case errors.As(err, &c):
			out.Skipped = append(out.Skipped, model.LiveRecordingSkipped{ID: id, Reason: model.LiveConflictRunning})
		default:
			return model.LiveRecordingsDeleted{}, err
		}
	}
	return out, nil
}
