package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The settings of live TV in live_config (04 14, 07 3.1): getLiveConfig and updateLiveConfig.

const (
	ringAutoDivisor = 8   // an eighth of the memory (04 14.3)
	ringAutoMaxMB   = 512 // at most 512 MB
	ringMinMB       = 64
	ringMaxMB       = 8192
)

var alertMinutes = []int{5, 10, 15, 30, 60}

// timeshiftMinutes are the choices of the longest time shift (04 14.6, 15 LA-15).
var timeshiftMinutes = []int{15, 30, 60, 120, 240}

// retentionSuggestions are the choices of the suggested retention in days (07 3.1, E-28-47 (a)); 0 is
// «bis ich lösche» (NULL).
var retentionSuggestions = []int{0, 7, 14, 30, 90}

// defaultStrategies are the values of LiveConfig.DefaultStrategy: «Standard» is no default itself.
var defaultStrategies = []string{model.LiveStrategyOnDemand, model.LiveStrategyPermanent, model.LiveStrategyAutomatic,
	model.LiveStrategyScheduled}

// Config returns the settings.
func (s *Service) Config(ctx context.Context) (model.LiveConfig, error) {
	c, err := s.read.GetLiveConfig(ctx)
	if err != nil {
		return model.LiveConfig{}, fmt.Errorf("get live config: %w", err)
	}
	out := s.configModel(c)
	if out.EffectiveTimeshiftCapBytes, err = s.timeshiftCap(ctx, out.TimeshiftCapBytes); err != nil {
		return model.LiveConfig{}, err
	}
	return out, nil
}

// timeshiftCap is the cap over all session buffers in force: the setting, else the factory cap the
// location «Timeshift» computed when it was set up (live_storage.cap_bytes, W-7); 0 while the
// location has no row or no factory cap.
func (s *Service) timeshiftCap(ctx context.Context, setting int64) (int64, error) {
	if setting > 0 {
		return setting, nil
	}
	loc, err := s.read.GetLiveStorageActive(ctx, model.LiveStorageRoleTimeshift)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("get live storage timeshift: %w", err)
	}
	return loc.CapBytes.Int64, nil
}

func (s *Service) configModel(c liveq.LiveConfig) model.LiveConfig {
	out := model.LiveConfig{
		GraceSeconds: int(c.GraceSeconds), MaxIngests: int(c.MaxIngests), MaxSessions: int(c.MaxSessions),
		TranscodeSharePct: int(c.TranscodeSharePct), AlertAfterMinutes: int(c.AlertAfterMinutes),
		AlertUsedOnly: c.AlertUsedOnly == 1,
		// Stage 2 (contract 1.49.0, 09 2.6, 2.7, 9): the guide window and the programme images.
		EPGDays: int(c.EpgDays), EPGLookbackHours: int(c.EpgLookbackHours), EPGImages: c.EpgImages == 1,
		// Stage 3 (contract 1.50.0, 07 3.1, LA-09): the reception and the checks of idle channels.
		DefaultStrategy: c.DefaultStrategy, DefaultScheduleID: c.DefaultScheduleID.Int64, Preload: c.PreloadGlobal == 1,
		PreloadPerDirection: int(c.PreloadPerDirection), PreloadMax: int(c.PreloadMax), AutomaticKeep: int(c.AutomaticKeep),
		AutomaticFavorites: c.AutomaticFavorites == 1, IdleCheckHours: int(c.IdleCheckHours.Int64), CheckOthers: c.IdleCheckOthers == 1,
		// Stage 4 (contract 1.51.0, 07 3.1, LA-15): the longest time shift and the own cap (0 = the
		// factory cap of the location).
		TimeshiftMaxMinutes: int(c.TimeshiftMaxMinutes), TimeshiftCapBytes: c.TimeshiftCapBytes.Int64,
		// Stage 5 (contract 1.52.0, 07 3.1, LA-14): the recording section; the time zone of the
		// server comes from the caller (live.Admin).
		Recordings: &model.LiveRecordingConfig{PreMinutes: int(c.DvrPreMinutes), PostMinutes: int(c.DvrPostMinutes),
			RetentionSuggestionDays: int(c.DvrRetentionSuggestion.Int64), InstantMaxHours: int(c.DvrInstantMaxHours),
			FollowEPG: c.DvrFollowEpg == 1, WarmupSeconds: int(c.DvrWarmupSeconds), MaxConcurrent: int(c.DvrMaxConcurrent.Int64),
			DefaultQuotaBytes: c.DefaultQuotaBytes},
	}
	if c.RingBudgetMb.Valid {
		out.RingBudgetMB = int(c.RingBudgetMb.Int64)
		out.EffectiveRingBudgetMB = out.RingBudgetMB
	} else {
		out.EffectiveRingBudgetMB = s.autoRingMB()
	}
	return out
}

// autoRingMB is the automatic ring budget: an eighth of the memory, at most 512 MB, at least 64.
func (s *Service) autoRingMB() int {
	mb := int(s.memTotal() >> 20 / ringAutoDivisor)
	return max(ringMinMB, min(mb, ringAutoMaxMB))
}

// UpdateConfig changes the given settings; a value out of range is a *model.ValidationError
// (the field name of the contract, code out_of_range). RingBudgetMB 0 means automatic. Stage 5:
// the recording section (fields recordings.*), RetentionSuggestionDays 0 and MaxConcurrent 0 stored
// as NULL; the planner takes it through the caller (live.Admin). Stage 3:
// the default strategy scheduled needs a schedule (defaultScheduleId required or not_found), any
// other default drops it; IdleCheckHours 0 turns the checks off. Stage 4: TimeshiftMaxMinutes one
// of 15, 30, 60, 120, 240 and TimeshiftCapBytes any number of bytes, 0 for the factory cap (fields
// timeshift.maxMinutes and timeshift.capBytes); a cap above the free space is stored, the page warns.
// The session buffers take them through the caller (live.Admin). Every change is told to the live
// service (ReceptionChange for every channel), which applies it within 5 s and ends no playback.
func (s *Service) UpdateConfig(ctx context.Context, u model.LiveConfigUpdate) (model.LiveConfig, error) {
	err := s.inTx(ctx, func(q *liveq.Queries) error {
		cur, err := q.GetLiveConfig(ctx)
		if err != nil {
			return fmt.Errorf("get live config: %w", err)
		}
		p, err := configUpdate(ctx, q, cur, u)
		if err != nil {
			return err
		}
		p.Now = s.nowMs()
		if err := q.UpdateLiveConfig(ctx, p); err != nil {
			return fmt.Errorf("update live config: %w", err)
		}
		return nil
	})
	if err != nil {
		return model.LiveConfig{}, err
	}
	s.tellReception(ReceptionChange{All: true})
	return s.Config(ctx)
}

// configUpdate merges u into cur. The schedule of the default is looked up in the transaction of
// the write, so a schedule deleted in between answers not_found and never the foreign key.
func configUpdate(ctx context.Context, q *liveq.Queries, cur liveq.LiveConfig, u model.LiveConfigUpdate) (liveq.UpdateLiveConfigParams, error) {
	p := liveq.UpdateLiveConfigParams{
		MaxIngests: cur.MaxIngests, RingBudgetMb: cur.RingBudgetMb, GraceSeconds: cur.GraceSeconds,
		MaxSessions: cur.MaxSessions, TranscodeSharePct: cur.TranscodeSharePct,
		AlertAfterMinutes: cur.AlertAfterMinutes, AlertUsedOnly: cur.AlertUsedOnly, EpgDays: cur.EpgDays,
		EpgLookbackHours: cur.EpgLookbackHours, EpgImages: cur.EpgImages,
		DefaultStrategy: cur.DefaultStrategy, DefaultScheduleID: cur.DefaultScheduleID, PreloadGlobal: cur.PreloadGlobal,
		PreloadPerDirection: cur.PreloadPerDirection, PreloadMax: cur.PreloadMax, AutomaticKeep: cur.AutomaticKeep,
		AutomaticFavorites: cur.AutomaticFavorites, IdleCheckHours: cur.IdleCheckHours, IdleCheckOthers: cur.IdleCheckOthers,
		TimeshiftMaxMinutes: cur.TimeshiftMaxMinutes, TimeshiftCapBytes: cur.TimeshiftCapBytes,
		DvrPreMinutes: cur.DvrPreMinutes, DvrPostMinutes: cur.DvrPostMinutes, DvrRetentionSuggestion: cur.DvrRetentionSuggestion,
		DvrInstantMaxHours: cur.DvrInstantMaxHours, DvrFollowEpg: cur.DvrFollowEpg, DvrWarmupSeconds: cur.DvrWarmupSeconds,
		DvrMaxConcurrent: cur.DvrMaxConcurrent, DefaultQuotaBytes: cur.DefaultQuotaBytes,
	}
	var verr *model.ValidationError
	set := func(field string, v *int, lo, hi int, dst *int64) {
		if v == nil {
			return
		}
		if *v < lo || *v > hi {
			verr = verr.Add(field, "out_of_range")
			return
		}
		*dst = int64(*v)
	}
	set("graceSeconds", u.GraceSeconds, 15, 300, &p.GraceSeconds)
	set("maxIngests", u.MaxIngests, 1, 200, &p.MaxIngests)
	set("maxSessions", u.MaxSessions, 1, 200, &p.MaxSessions)
	set("transcodeSharePct", u.TranscodeSharePct, 0, 100, &p.TranscodeSharePct)
	set("epg.days", u.EPGDays, 1, 14, &p.EpgDays)
	set("epg.lookbackHours", u.EPGLookbackHours, 6, 72, &p.EpgLookbackHours)
	if u.EPGImages != nil {
		p.EpgImages = boolInt(*u.EPGImages)
	}
	if u.AlertAfterMinutes != nil {
		if !slices.Contains(alertMinutes, *u.AlertAfterMinutes) {
			verr = verr.Add("alertAfterMinutes", "out_of_range")
		} else {
			p.AlertAfterMinutes = int64(*u.AlertAfterMinutes)
		}
	}
	if u.RingBudgetMB != nil {
		switch v := *u.RingBudgetMB; {
		case v == 0:
			p.RingBudgetMb = sql.NullInt64{}
		case v < ringMinMB || v > ringMaxMB:
			verr = verr.Add("ringBudgetMb", "out_of_range")
		default:
			p.RingBudgetMb = sql.NullInt64{Int64: int64(v), Valid: true}
		}
	}
	if u.AlertUsedOnly != nil {
		p.AlertUsedOnly = boolInt(*u.AlertUsedOnly)
	}
	set("preloadPerDirection", u.PreloadPerDirection, 0, 2, &p.PreloadPerDirection)
	set("preloadMax", u.PreloadMax, 0, 16, &p.PreloadMax)
	set("automaticKeep", u.AutomaticKeep, 0, 10, &p.AutomaticKeep)
	for _, b := range []struct {
		v   *bool
		dst *int64
	}{{u.Preload, &p.PreloadGlobal}, {u.AutomaticFavorites, &p.AutomaticFavorites}, {u.CheckOthers, &p.IdleCheckOthers}} {
		if b.v != nil {
			*b.dst = boolInt(*b.v)
		}
	}
	if u.IdleCheckHours != nil {
		switch h := *u.IdleCheckHours; h {
		case 0:
			p.IdleCheckHours = sql.NullInt64{}
		case 6, 24:
			p.IdleCheckHours = sql.NullInt64{Int64: int64(h), Valid: true}
		default:
			verr = verr.Add("idleCheckHours", "out_of_range")
		}
	}
	verr = timeshiftUpdate(&p, u, verr)
	verr = recordingsUpdate(&p, u.Recordings, verr)
	verr, err := defaultReception(ctx, q, &p, u, verr)
	if err != nil {
		return p, err
	}
	if verr != nil {
		return p, verr
	}
	return p, nil
}

// timeshiftUpdate sets the longest time shift and the cap of u in p (stage 4, CHECK of migration
// 00098: a cap NULL or above 0).
func timeshiftUpdate(p *liveq.UpdateLiveConfigParams, u model.LiveConfigUpdate, verr *model.ValidationError) *model.ValidationError {
	if m := u.TimeshiftMaxMinutes; m != nil {
		if !slices.Contains(timeshiftMinutes, *m) {
			verr = verr.Add("timeshift.maxMinutes", "out_of_range")
		} else {
			p.TimeshiftMaxMinutes = int64(*m)
		}
	}
	if c := u.TimeshiftCapBytes; c != nil {
		switch {
		case *c < 0:
			verr = verr.Add("timeshift.capBytes", "out_of_range")
		case *c == 0:
			p.TimeshiftCapBytes = sql.NullInt64{}
		default:
			p.TimeshiftCapBytes = sql.NullInt64{Int64: *c, Valid: true}
		}
	}
	return verr
}

// recordingsUpdate sets the recording section of u in p (stage 5, CHECKs of migration 00099): pre-
// roll 0 to 30 minutes, post-roll 0 to 60, the suggested retention one of 0 (NULL, «bis ich
// lösche»), 7, 14, 30, 90 days, the longest instant recording 1 to 12 hours, the warm-up 10 to 120
// seconds, the most at a time 0 (NULL, no limit) or 1 to 100, the default quota any number of bytes
// from 0.
func recordingsUpdate(p *liveq.UpdateLiveConfigParams, r *model.LiveRecordingConfigUpdate, verr *model.ValidationError) *model.ValidationError {
	if r == nil {
		return verr
	}
	set := func(field string, v *int, lo, hi int, dst *int64) {
		if v == nil {
			return
		}
		if *v < lo || *v > hi {
			verr = verr.Add(field, "out_of_range")
			return
		}
		*dst = int64(*v)
	}
	set("recordings.preMinutes", r.PreMinutes, 0, 30, &p.DvrPreMinutes)
	set("recordings.postMinutes", r.PostMinutes, 0, 60, &p.DvrPostMinutes)
	set("recordings.instantMaxHours", r.InstantMaxHours, 1, 12, &p.DvrInstantMaxHours)
	set("recordings.warmupSeconds", r.WarmupSeconds, 10, 120, &p.DvrWarmupSeconds)
	if d := r.RetentionSuggestionDays; d != nil {
		switch {
		case !slices.Contains(retentionSuggestions, *d):
			verr = verr.Add("recordings.retentionSuggestionDays", "out_of_range")
		case *d == 0:
			p.DvrRetentionSuggestion = sql.NullInt64{}
		default:
			p.DvrRetentionSuggestion = sql.NullInt64{Int64: int64(*d), Valid: true}
		}
	}
	if m := r.MaxConcurrent; m != nil {
		switch {
		case *m < 0 || *m > 100:
			verr = verr.Add("recordings.maxConcurrent", "out_of_range")
		case *m == 0:
			p.DvrMaxConcurrent = sql.NullInt64{}
		default:
			p.DvrMaxConcurrent = sql.NullInt64{Int64: int64(*m), Valid: true}
		}
	}
	if r.FollowEPG != nil {
		p.DvrFollowEpg = boolInt(*r.FollowEPG)
	}
	if q := r.DefaultQuotaBytes; q != nil {
		if *q < 0 {
			verr = verr.Add("recordings.defaultQuotaBytes", "out_of_range")
		} else {
			p.DefaultQuotaBytes = *q
		}
	}
	return verr
}

// defaultReception sets the default strategy and its schedule of u in p (CHECK of migration
// 00096: a schedule exactly with scheduled).
func defaultReception(ctx context.Context, q *liveq.Queries, p *liveq.UpdateLiveConfigParams, u model.LiveConfigUpdate,
	verr *model.ValidationError) (*model.ValidationError, error) {
	if u.DefaultStrategy != nil {
		if !slices.Contains(defaultStrategies, *u.DefaultStrategy) {
			return verr.Add("defaultStrategy", "invalid_value"), nil
		}
		p.DefaultStrategy = *u.DefaultStrategy
	}
	if p.DefaultStrategy != model.LiveStrategyScheduled {
		p.DefaultScheduleID = sql.NullInt64{} // any other default drops the schedule
		return verr, nil
	}
	id := p.DefaultScheduleID.Int64
	if u.DefaultScheduleID != nil {
		id = *u.DefaultScheduleID
	}
	if id <= 0 {
		return verr.Add("defaultScheduleId", "required"), nil
	}
	if _, err := q.GetLiveSchedule(ctx, id); errors.Is(err, sql.ErrNoRows) {
		return verr.Add("defaultScheduleId", "not_found"), nil
	} else if err != nil {
		return verr, fmt.Errorf("read live schedule: %w", err)
	}
	p.DefaultScheduleID = sql.NullInt64{Int64: id, Valid: true}
	return verr, nil
}
