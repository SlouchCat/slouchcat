package recording

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// A deleted profile or account (concept 32 section 9.4, package 3b part 2). The hooks run in the
// transaction of package auth that deletes the row (auth.WithProfileDeleting and
// auth.WithAccountDeleting, a chain beside the hooks of package wishes).

// ProfileDeleting hands the recordings and the series rules of a profile that is deleted to the
// primary profile of its account, in the transaction that deletes the profile: they belong to the
// account, and the primary profile may change them (section 9.2).
func (s *Service) ProfileDeleting(ctx context.Context, accountID, profileID int64, tx *sql.Tx) error {
	q := recordingq.New(tx)
	primary, err := q.GetPrimaryRecordingProfile(ctx, accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // no primary profile: the reference empties with the profile
	}
	if err != nil {
		return fmt.Errorf("recording: primary profile: %w", err)
	}
	if primary == profileID {
		return nil
	}
	to, from, now := sql.NullInt64{Int64: primary, Valid: true}, sql.NullInt64{Int64: profileID, Valid: true}, s.now().UnixMilli()
	recs, err := q.HandRecordingsOver(ctx, recordingq.HandRecordingsOverParams{ToProfileID: to, Now: now, AccountID: accountID, FromProfileID: from})
	if err != nil {
		return fmt.Errorf("recording: hand recordings over: %w", err)
	}
	rules, err := q.HandRecordingRulesOver(ctx, recordingq.HandRecordingRulesOverParams{ToProfileID: to, Now: now, AccountID: accountID, FromProfileID: from})
	if err != nil {
		return fmt.Errorf("recording: hand rules over: %w", err)
	}
	if recs+rules > 0 {
		s.log.InfoContext(ctx, "recordings handed to the primary profile", "account_id", accountID, "profile_id", profileID,
			"recordings", recs, "rules", rules)
	}
	return nil
}

// EndAccount ends every recording of the account that runs on this server and waits until its end
// is stored (section 9.4), and its playbacks (package 5b): the deletion of an account calls it before its transaction, so no run
// writes for an account whose rows are gone, and once more after it for a run that began in between.
func (s *Service) EndAccount(ctx context.Context, accountID int64) error {
	s.EndAccountPlayback(ctx, accountID) // its playbacks first (package 5b)
	s.pmu.Lock()
	var ids []int64
	for id, ar := range s.runs {
		if ar.account == accountID {
			ids = append(ids, id)
		}
	}
	s.pmu.Unlock()
	slices.Sort(ids)
	for _, id := range ids {
		if err := s.stopRunning(ctx, id); err != nil {
			return fmt.Errorf("recording: end the recordings of an account: %w", err)
		}
	}
	return nil
}

// AccountDeleting is the hook of the deletion of an account. The rows of its recordings and rules
// go with the account in the same transaction (ON DELETE CASCADE), the planner finds nothing of it
// afterwards; its running recordings were ended before the transaction (EndAccount). In the
// transaction the places of its recordings and the folder of the account go on the delete list
// (section 9.4, K32-T-18), so the files go even across a restart. What it returns runs after the
// commit: it ends a run that began in between, wakes the planner and works off the delete list.
func (s *Service) AccountDeleting(ctx context.Context, accountID int64, tx *sql.Tx) (func(context.Context), error) {
	n := 0
	if tx != nil { // the transaction of package auth; a caller without one has nothing to put on the list
		q := recordingq.New(tx)
		st, err := readSettings(ctx, q)
		if err != nil {
			return nil, err
		}
		if n, err = deletionsAtAccount(ctx, q, accountID, st.store, flag(s.sandbox), s.now().UnixMilli()); err != nil {
			return nil, fmt.Errorf("recording: delete list of the account: %w", err)
		}
	}
	return func(ctx context.Context) {
		if err := s.EndAccount(ctx, accountID); err != nil && ctx.Err() == nil {
			s.log.WarnContext(ctx, "recordings of a deleted account not ended", "account_id", accountID, "err", err)
		}
		if n > 0 {
			s.log.InfoContext(ctx, "recordings of a deleted account on the delete list", "account_id", accountID, "recordings", n)
		}
		s.signal()
		s.kickSweep()
	}, nil
}
