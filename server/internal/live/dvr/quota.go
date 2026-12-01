package dvr

import (
	"context"
	"fmt"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The quota of an account (11 8.1, E-28-39, E-28-46 (a); 07 5.1a, RD-14): every number here comes
// from the one query LiveAccountUsage. Nothing is deleted for a full quota; a running recording
// runs to its end above it, and the next start is refused.

const (
	// bitrateDefault is the bitrate of a channel without a stored one (11 4.2: 8 Mbit/s).
	bitrateDefault = 8_000_000
	// forecastWeek is the window of the forecast of the administration (LA-16).
	forecastWeek = 7 * 24 * time.Hour
	// impactWindow is the window of updateImpact (04 14.8: 15 minutes).
	impactWindow = 15 * time.Minute
	// quotaHigh is the share of the quota above which an account is «high» (LA-16).
	quotaHigh = 0.9
)

// Expected is the forecast of a recording (11 4.2): the bitrate ÷ 8 × the duration of writing ×
// 1.05; without a stored bitrate 8 Mbit/s.
func Expected(bitrateKbps int64, d time.Duration) int64 {
	bps := bitrateKbps * 1000
	if bps <= 0 {
		bps = bitrateDefault
	}
	return int64(float64(bps) / 8 * d.Seconds() * 1.05)
}

// AccountRecordings answers the use of every account for the administration (LA-22,
// Account.live): its own quota (nil = the default), bytes, number and whether it is above.
func (s *Service) AccountRecordings(ctx context.Context) (map[int64]model.AccountLiveRecordings, error) {
	accounts, err := s.read.DvpAccounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("list accounts for live recordings: %w", err)
	}
	out := make(map[int64]model.AccountLiveRecordings, len(accounts))
	for _, a := range accounts {
		use, err := s.read.LiveAccountUsage(ctx, liveq.LiveAccountUsageParams{AccountID: nint(a.ID)})
		if err != nil {
			return nil, fmt.Errorf("live recording usage: %w", err)
		}
		r := model.AccountLiveRecordings{UsedBytes: use.UsedBytes, Count: int(use.Recordings), OverQuota: use.UsedBytes > a.QuotaBytes}
		if a.OwnQuota.Valid {
			q := a.OwnQuota.Int64
			r.QuotaBytes = &q
		}
		out[a.ID] = r
	}
	return out, nil
}

// StorageAccounts is the hook storage.Options.Accounts (LA-16): the use of the location per
// account with a recording or an appointment, sums only (07 5.1: no titles, profiles or channels).
func (s *Service) StorageAccounts(ctx context.Context) ([]model.LiveStorageAccount, error) {
	accounts, err := s.read.DvpAccounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("list accounts for live recordings: %w", err)
	}
	until := s.o.Clock.Now().Add(forecastWeek).UnixMilli()
	out := make([]model.LiveStorageAccount, 0, len(accounts))
	for _, a := range accounts {
		use, err := s.read.LiveAccountUsage(ctx, liveq.LiveAccountUsageParams{AccountID: nint(a.ID)})
		if err != nil {
			return nil, fmt.Errorf("live recording usage: %w", err)
		}
		f, err := s.read.DvpAccountForecast(ctx, liveq.DvpAccountForecastParams{AccountID: nint(a.ID), Until: until})
		if err != nil {
			return nil, fmt.Errorf("live recording forecast: %w", err)
		}
		if use.Recordings == 0 && f.N == 0 {
			continue
		}
		st := model.LiveQuotaOK
		switch {
		case use.UsedBytes >= a.QuotaBytes:
			st = model.LiveQuotaFull
		case float64(use.UsedBytes) >= quotaHigh*float64(a.QuotaBytes):
			st = model.LiveQuotaHigh
		}
		out = append(out, model.LiveStorageAccount{AccountID: a.ID, Email: a.Email, QuotaBytes: a.QuotaBytes, UsedBytes: use.UsedBytes,
			Recordings: int(use.Recordings), Forecast7dBytes: f.Bytes, State: st})
	}
	return out, nil
}

// UpdateImpact implements api.LiveRecordingAdmin (04 14.8, E-28-48 (a)): the running recordings
// and the appointments that begin writing within 15 minutes.
func (s *Service) UpdateImpact(ctx context.Context) (model.LiveUpdateImpact, error) {
	r, err := s.read.DvpImpact(ctx, s.o.Clock.Now().Add(impactWindow).UnixMilli())
	if err != nil {
		return model.LiveUpdateImpact{}, fmt.Errorf("live recording impact: %w", err)
	}
	return model.LiveUpdateImpact{Running: int(r.Running), StartingWithin15Min: int(r.Starting)}, nil
}

// HomeCounts answers the numbers of the start page (LS-01): running recordings, appointments and
// appointments with a warning of the own profile; nil without the right «Aufnahmen».
func (s *Service) HomeCounts(ctx context.Context, session model.Session) (*model.LiveHomeCounts, error) {
	if s.checkOwn(session) != nil {
		return nil, nil
	}
	rows, err := s.read.DvpOwnActive(ctx, nint(session.Profile.ID))
	if err != nil {
		return nil, fmt.Errorf("list own live recordings: %w", err)
	}
	var out model.LiveHomeCounts
	for _, r := range rows {
		if isRunning(r.State) {
			out.RecordingsRunning++
			continue
		}
		out.Scheduled++
		if len(s.warningKinds(ctx, r)) > 0 {
			out.Warnings++
		}
	}
	return &out, nil
}
