package admin

import (
	"context"
	"fmt"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/auth"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/appq"
)

// liveAccounts is the part of live TV behind the account list (live.Admin, stage 5): the use of every
// account in the location «Aufnahmen», sums only (LA-22). A nil map: the server records nothing.
type liveAccounts interface {
	AccountRecordings(ctx context.Context) (map[int64]model.AccountLiveRecordings, error)
}

// ListAccounts returns every account with its profiles, library rights, last use and the switch of
// each notification channel (A-2): the owner first, then the other administrators, then the
// accounts, newest first. Since stage 5 also the switch «Aufnahmen» and, with live TV behind the
// administration, the own quota, the use and whether it is above the quota (no title, LA-22).
func (s *Service) ListAccounts(ctx context.Context) ([]model.AdminAccount, error) {
	accounts, err := s.read.ListAccountsAdmin(ctx)
	if err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}
	profiles, err := s.read.ListProfilesAdmin(ctx)
	if err != nil {
		return nil, fmt.Errorf("list profiles: %w", err)
	}
	libraries, err := s.read.ListAccountLibrariesAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("list account libraries: %w", err)
	}
	channels, err := s.sys.ChannelSummaries(ctx)
	if err != nil {
		return nil, fmt.Errorf("list channels: %w", err)
	}
	byAccount := make(map[int64]*model.AdminAccount, len(accounts))
	out := make([]model.AdminAccount, len(accounts))
	for i, a := range accounts {
		out[i] = model.AdminAccount{
			ID: a.ID, Email: a.Email, Role: a.Role, IsOwner: a.IsOwner == 1, MaxRating: int(a.MaxRating), AllLibraries: a.AllLibraries == 1,
			LibraryIDs: []int64{}, Profiles: []model.ProfileRef{}, Channels: []model.ChannelSummary{},
			CreatedAt: time.UnixMilli(a.CreatedAt).UTC(), CanRequest: a.CanRequest == 1, LiveTV: a.CanLiveTv == 1, LiveTimeshift: a.CanLiveTimeshift == 1,
			LiveRecord: a.CanLiveRecord == 1,
			Limits: auth.AccountLimits(appq.Account{
				MaxBitrateKbps: a.MaxBitrateKbps, MaxHeight: a.MaxHeight, MaxStreams: a.MaxStreams,
			}),
		}
		if a.LastSeenAt.Valid {
			t := time.UnixMilli(a.LastSeenAt.Int64).UTC()
			out[i].LastSeenAt = &t
		}
		byAccount[a.ID] = &out[i]
	}
	for _, p := range profiles {
		if a := byAccount[p.AccountID]; a != nil {
			a.Profiles = append(a.Profiles, model.ProfileRef{ID: p.ID, Name: p.Name, MaxRating: int(p.MaxRating), IsPrimary: p.IsDefault == 1})
		}
	}
	for _, l := range libraries {
		if a := byAccount[l.AccountID]; a != nil && !a.AllLibraries {
			a.LibraryIDs = append(a.LibraryIDs, l.LibraryID)
		}
	}
	for _, c := range channels {
		if a := byAccount[c.AccountID]; a != nil {
			a.Channels = append(a.Channels, model.ChannelSummary{Channel: c.Channel, Enabled: c.Enabled == 1})
		}
	}
	if err := s.liveAccountRecordings(ctx, byAccount); err != nil {
		return nil, err
	}
	return out, nil
}

// liveAccountRecordings adds the recordings of every account (stage 5): its own quota, the bytes and
// the number of its recordings and whether the bytes are above the quota.
func (s *Service) liveAccountRecordings(ctx context.Context, byAccount map[int64]*model.AdminAccount) error {
	la, ok := s.live.(liveAccounts)
	if !ok {
		return nil
	}
	use, err := la.AccountRecordings(ctx)
	if err != nil || use == nil {
		return err
	}
	for id, a := range byAccount {
		r, ok := use[id]
		if !ok {
			continue
		}
		a.LiveRecordings = &r
	}
	return nil
}
