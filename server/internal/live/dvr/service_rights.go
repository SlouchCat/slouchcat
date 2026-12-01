package dvr

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The hooks of the rights and of a deletion (07 10.1, 10.2, 10.6; 11 7; RD-01, E-28-41 (a)).
// package live (rights.go) calls RecordChanged when «Live-TV» and «Aufnahmen» of an account or a
// profile together went on or off, and EndRecordings before a deletion, outside every transaction;
// package auth calls ProfileDeleting and AccountDeleting in its deletion transaction (SQL only)
// and the function they return after the commit.

// RecordChanged applies the effective right «Aufnahmen» of every profile of the account (profileID
// 0) or of one profile (E-28-41 (a)): without it the appointments rest (suspended) and a running
// recording ends at once as «cancelled (right_revoked)» (AK-L-029: within 10 s); with it again the
// resting appointments are planned anew. The rules of the profile rest and become active again with
// the right, and expand then plans them (stage 6). The recordings stay stored.
func (s *Service) RecordChanged(ctx context.Context, accountID, profileID int64) error {
	rows, err := s.read.DvpProfilesOfAccount(ctx, liveq.DvpProfilesOfAccountParams{AccountID: accountID, ProfileID: profileID})
	if err != nil {
		return fmt.Errorf("list profiles for the right Aufnahmen: %w", err)
	}
	var (
		errs  []error
		woken []int64 // profiles whose rules are active again
	)
	for _, p := range rows {
		now := s.o.Clock.Now().UnixMilli()
		if model.LiveRecordOf(p.AccountTv == 1, p.ProfileTv == 1, p.AccountRecord == 1, p.ProfileRecord == 1) {
			if n, err := s.write.DvkWakeRules(ctx, liveq.DvkWakeRulesParams{Now: now, ProfileID: p.ID}); err != nil {
				errs = append(errs, err)
			} else if n > 0 {
				woken = append(woken, p.ID)
			}
			if _, err := s.write.DvpWake(ctx, liveq.DvpWakeParams{Now: now, ProfileID: nint(p.ID)}); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		// The rules rest first: an expand that runs meanwhile drops its run (M-6), and the appointments it
		// wrote before rest with the others.
		if _, err := s.write.DvkSuspendRules(ctx, liveq.DvkSuspendRulesParams{Now: now, ProfileID: p.ID}); err != nil {
			errs = append(errs, err)
		}
		if _, err := s.write.DvpSuspend(ctx, liveq.DvpSuspendParams{Now: now, ProfileID: nint(p.ID)}); err != nil {
			errs = append(errs, err)
		}
		errs = append(errs, s.stopOf(ctx, accountID, p.ID, CancelRightRevoked))
	}
	if err := s.load(ctx, nil, false); err != nil {
		errs = append(errs, err)
	}
	s.arm()
	// The rules that are active again plan what came up meanwhile (11 2.1); outside s.mu and every
	// transaction, ExpandProfile takes rulesMu itself.
	for _, id := range woken {
		errs = append(errs, s.ExpandProfile(ctx, accountID, id))
	}
	return errors.Join(errs...)
}

// EndRecordings is step 1 of a deletion (07 10.1, 10.2; RD-01): outside every transaction, after
// package live blocked new starts of the profile (profileID) or of every profile of the account
// (profileID 0), it ends their running recordings («cancelled», the profile is going) and waits for
// their writers to close the parts and write the stand; ctx bounds the wait (10 s). An error stops
// the deletion.
func (s *Service) EndRecordings(ctx context.Context, accountID, profileID int64) error {
	return s.stopOf(ctx, accountID, profileID, CancelProfile)
}

// stopOf ends the running recordings of a profile or (profileID 0) of an account with cancel.
func (s *Service) stopOf(ctx context.Context, accountID, profileID int64, cancel Reason) error {
	ids, err := s.read.DvpRunningOf(ctx, liveq.DvpRunningOfParams{AccountID: nint(accountID), ProfileID: profileID})
	if err != nil {
		return fmt.Errorf("list running live recordings: %w", err)
	}
	errs := make(chan error, len(ids))
	for _, id := range ids {
		go func() { errs <- s.stopRunning(ctx, id, cancel) }()
	}
	var out []error
	for range ids {
		out = append(out, <-errs)
	}
	if err := errors.Join(out...); err != nil {
		return err
	}
	if s.o.Recorder != nil {
		for _, id := range ids {
			if s.o.Recorder.Running(id) {
				return fmt.Errorf("dvr: the writer of recording %s still runs", id)
			}
		}
	}
	return nil
}

// ProfileDeleting is the hook of auth.Service.WithLiveProfileDeleting (07 10.1 step 2): in the
// deletion transaction, SQL only, every recording of the profile goes to deleting; a running one
// left over stops the deletion. The function it returns queues the purge after the commit.
func (s *Service) ProfileDeleting(ctx context.Context, accountID, profileID int64, tx *sql.Tx) (func(context.Context), error) {
	q := s.write.WithTx(tx)
	if _, err := q.DvpDeletingProfile(ctx, liveq.DvpDeletingProfileParams{Now: s.o.Clock.Now().UnixMilli(), ProfileID: nint(profileID)}); err != nil {
		return nil, fmt.Errorf("live recordings of the profile: %w", err)
	}
	n, err := q.DvpRunningCount(ctx, liveq.DvpRunningCountParams{ProfileID: nint(profileID), AccountID: sql.NullInt64{}})
	if err != nil {
		return nil, fmt.Errorf("live recordings of the profile: %w", err)
	}
	if n > 0 {
		return nil, fmt.Errorf("dvr: profile %d still has %d running recordings", profileID, n)
	}
	return s.afterDeletion, nil
}

// AccountDeleting is ProfileDeleting for every profile of an account (07 10.2): the rows lose
// their account too, so the quota goes with it.
func (s *Service) AccountDeleting(ctx context.Context, accountID int64, tx *sql.Tx) (func(context.Context), error) {
	q := s.write.WithTx(tx)
	if _, err := q.DvpDeletingAccount(ctx, liveq.DvpDeletingAccountParams{Now: s.o.Clock.Now().UnixMilli(), AccountID: nint(accountID)}); err != nil {
		return nil, fmt.Errorf("live recordings of the account: %w", err)
	}
	n, err := q.DvpRunningCount(ctx, liveq.DvpRunningCountParams{AccountID: nint(accountID)})
	if err != nil {
		return nil, fmt.Errorf("live recordings of the account: %w", err)
	}
	if n > 0 {
		return nil, fmt.Errorf("dvr: account %d still has %d running recordings", accountID, n)
	}
	return s.afterDeletion, nil
}

// afterDeletion runs after the commit of a deletion: the planner forgets the rows that went, and
// the purge removes their files (07 10.1 step 4).
func (s *Service) afterDeletion(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := s.load(ctx, nil, false); err != nil {
		s.o.Logger.WarnContext(ctx, "live recording planner after a deletion", "err", err)
	}
	s.arm()
	s.enqueuePurge(ctx)
}
