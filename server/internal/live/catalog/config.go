package catalog

import (
	"context"
	"database/sql"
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

// Config returns the settings.
func (s *Service) Config(ctx context.Context) (model.LiveConfig, error) {
	c, err := s.read.GetLiveConfig(ctx)
	if err != nil {
		return model.LiveConfig{}, fmt.Errorf("get live config: %w", err)
	}
	return s.configModel(c), nil
}

func (s *Service) configModel(c liveq.LiveConfig) model.LiveConfig {
	out := model.LiveConfig{
		GraceSeconds: int(c.GraceSeconds), MaxIngests: int(c.MaxIngests), MaxSessions: int(c.MaxSessions),
		TranscodeSharePct: int(c.TranscodeSharePct), AlertAfterMinutes: int(c.AlertAfterMinutes),
		AlertUsedOnly: c.AlertUsedOnly == 1,
		// Stage 2 (contract 1.49.0, 09 2.6, 2.7, 9): the guide window and the programme images.
		EPGDays: int(c.EpgDays), EPGLookbackHours: int(c.EpgLookbackHours), EPGImages: c.EpgImages == 1,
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
// (the field name of the contract, code out_of_range). RingBudgetMB 0 means automatic.
func (s *Service) UpdateConfig(ctx context.Context, u model.LiveConfigUpdate) (model.LiveConfig, error) {
	cur, err := s.read.GetLiveConfig(ctx)
	if err != nil {
		return model.LiveConfig{}, fmt.Errorf("get live config: %w", err)
	}
	p := liveq.UpdateLiveConfigParams{
		MaxIngests: cur.MaxIngests, RingBudgetMb: cur.RingBudgetMb, GraceSeconds: cur.GraceSeconds,
		MaxSessions: cur.MaxSessions, TranscodeSharePct: cur.TranscodeSharePct,
		AlertAfterMinutes: cur.AlertAfterMinutes, AlertUsedOnly: cur.AlertUsedOnly, EpgDays: cur.EpgDays,
		EpgLookbackHours: cur.EpgLookbackHours, EpgImages: cur.EpgImages, Now: s.nowMs(),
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
	if verr != nil {
		return model.LiveConfig{}, verr
	}
	if err := liveq.New(s.db.Write).UpdateLiveConfig(ctx, p); err != nil {
		return model.LiveConfig{}, fmt.Errorf("update live config: %w", err)
	}
	return s.Config(ctx)
}
