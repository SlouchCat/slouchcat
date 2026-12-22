package recording

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// The quota of an account (concept 32 section 8). It is an admission limit: a recording begins
// only while the account uses less than its quota (K32-T-38); nothing is reserved, and a recording
// that runs is never ended because of it.

// quotaUnit is one GB of a quota in bytes. The quota counts like the budget of the pause store
// and the reserve of the disk, in powers of two.
const quotaUnit = int64(1) << 30

// nearPercent is the share of the quota from which the hint «Speicher fast voll» applies (section
// 8.4).
const nearPercent = 90

// usageOf returns what the account uses in the store of st (K32-T-37) and its quota in bytes: its
// own value, else the default of st. q may be a transaction (the admission, K32-T-39).
func usageOf(ctx context.Context, q *recordingq.Queries, accountID int64, st settings) (used, quota int64, err error) {
	a, err := q.GetRecordingAccount(ctx, accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, model.ErrNotFound
	}
	if err != nil {
		return 0, 0, fmt.Errorf("recording: account: %w", err)
	}
	gb := int64(st.quota)
	if a.RecordingQuotaGb.Valid {
		gb = a.RecordingQuotaGb.Int64
	}
	if st.store != "" {
		used, err = q.GetRecordingUsage(ctx, recordingq.GetRecordingUsageParams{AccountID: accountID,
			StoreID: sql.NullString{String: st.store, Valid: true}})
		if err != nil {
			return 0, 0, fmt.Errorf("recording: usage: %w", err)
		}
	}
	return used, gb * quotaUnit, nil
}

// quotaLevel is the level of a quota: reached from the quota on, near from 90 % on.
func quotaLevel(used, quota int64) string {
	switch {
	case used >= quota:
		return model.RecordingLevelReached
	case used*100 >= quota*nearPercent:
		return model.RecordingLevelNear
	}
	return model.RecordingLevelOK
}

// Storage answers getLiveRecordingStorage: what the account uses, its quota and what is left, the
// level and the state of the recording folder. It is a sum over the account and names no
// recording, so it also counts what the profile may not see (section 9.3). model.ErrNotFound
// without the TV right.
func (s *Service) Storage(ctx context.Context, session model.Session) (model.RecordingStorage, error) {
	if s.live == nil || !mayWatch(session) {
		return model.RecordingStorage{}, model.ErrNotFound
	}
	st, err := s.storage(ctx)
	if err != nil {
		return model.RecordingStorage{}, err
	}
	used, quota, err := usageOf(ctx, recordingq.New(s.db.Read), session.Account.ID, st.settings)
	if err != nil {
		return model.RecordingStorage{}, err
	}
	return model.RecordingStorage{UsedBytes: used, QuotaBytes: quota, AvailableBytes: max(quota-used, 0),
		Level: quotaLevel(used, quota), State: string(st.state)}, nil
}
