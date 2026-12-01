package auth

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/appq"
)

// UpdateAccountAccess changes the rating ceiling, the library rights and the W-8 caps (bandwidth,
// output height, concurrent streams; they bound every profile of the account) of one account.
// The view visible_items applies the rights from the next request on, the caps apply from the
// next playback start.
//
// Only an account that administers nothing has access limits: an administrator is fixed at FSK 18
// and all libraries (ADR 0014, decision 12 f, and the table CHECK of migration 00022), because the
// administration views read system-wide and without a profile check. For an administrator this
// answers model.ErrAdminLimitsFixed unless only the request right, the switches «Live-TV»,
// «Timeshift» and «Aufnahmen» and the recording quota are sent; an unknown id is model.ErrNotFound.
//
// The switches «Live-TV» (concept 28), «Timeshift» (stage 4) and «Aufnahmen» (stage 5) are the caps
// of the account's profiles and independent of the rating (A-5); turning one off runs its revocation
// hook after the commit (WithLiveRightRevoked, WithLiveTimeshiftRevoked, WithLiveRecordChanged). The
// quota (LiveQuotaBytes, 0 = the default quota of the settings, E-28-39) bounds new recordings only:
// a lower one deletes nothing (E-28-46 (a)); a negative one is a *model.ValidationError
// live.quotaBytes.
func (s *Service) UpdateAccountAccess(ctx context.Context, id int64, in model.AccountAccessUpdate) error {
	// The account is read inside the write transaction, so the check of the request right below and
	// the write see the same rating (ADR 0045: the guards of migration 00086 would abort otherwise).
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := s.write.WithTx(tx)
	acc, err := q.GetAccount(ctx, id)
	if err != nil {
		return notFoundOr(err, "get account")
	}
	now := s.now().UnixMilli()
	if q := in.LiveQuotaBytes; q != nil && *q < 0 {
		return (&model.ValidationError{}).Add("live.quotaBytes", "invalid_value")
	}
	if acc.Role == model.RoleAdmin {
		// An administrator has no access limits; only the request right (block «Wünsche»), the
		// switches «Live-TV», «Timeshift» and «Aufnahmen» and the recording quota.
		if in.MaxRating != nil || in.AllLibraries != nil || in.LibraryIDs != nil || in.Limits != nil ||
			(in.CanRequest == nil && in.LiveTV == nil && in.LiveTimeshift == nil && in.LiveRecord == nil && in.LiveQuotaBytes == nil) {
			return model.ErrAdminLimitsFixed
		}
		if in.CanRequest != nil {
			if _, err := q.SetAccountCanRequest(ctx, appq.SetAccountCanRequestParams{CanRequest: boolInt(*in.CanRequest), Now: now, ID: acc.ID}); err != nil {
				return fmt.Errorf("set request right: %w", err)
			}
		}
		if err := s.setAccountLive(ctx, q, acc, in, now); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit: %w", err)
		}
		if in.CanRequest != nil && boolInt(*in.CanRequest) != acc.CanRequest {
			s.rightChanged(ctx, acc.ID)
		}
		s.accountLiveChanged(ctx, acc, in)
		return nil
	}
	var verr *model.ValidationError
	maxRating, all := acc.MaxRating, acc.AllLibraries
	if in.MaxRating != nil {
		rs, err := s.RatingSystem(ctx)
		if err != nil {
			return err
		}
		if !rs.Allows(*in.MaxRating, int(acc.MaxRating)) {
			verr = verr.Add("maxRating", "invalid_value")
		} else {
			maxRating = int64(*in.MaxRating)
		}
	}
	if in.AllLibraries != nil {
		all = boolInt(*in.AllLibraries)
	}
	bitrate, height, streams := acc.MaxBitrateKbps, acc.MaxHeight, acc.MaxStreams
	if in.Limits != nil {
		caps := *in.Limits
		caps.WatchLimitMinutes = 0 // a profile setting; ignored for accounts
		verr = validateLimits(caps, false, verr)
		bitrate, height, streams, _ = limitColumns(caps)
	}
	libs, err := s.read.ListAccountLibraries(ctx, acc.ID)
	if err != nil {
		return fmt.Errorf("account libraries: %w", err)
	}
	if all == 1 {
		libs = []int64{}
	} else if in.LibraryIDs != nil {
		if libs, verr, err = s.guestLibraries(ctx, s.read, false, *in.LibraryIDs, verr); err != nil {
			return err
		}
	}
	if all == 0 && len(libs) == 0 && !hasField(verr, "libraryIds") {
		verr = verr.Add("libraryIds", "required")
	}
	// The request right follows the rating (question 36, ADR 0045): a rating that crosses 18 sets it
	// (the trigger of migration 00086), and a canRequest sent with it is the form's old value; an
	// account with an age limit never gets it.
	canRequest := in.CanRequest
	crossed := (acc.MaxRating >= model.MaxRatingAge) != (maxRating >= model.MaxRatingAge)
	if crossed {
		canRequest = nil
	} else if canRequest != nil && *canRequest && maxRating < model.MaxRatingAge && !hasField(verr, "maxRating") {
		verr = verr.Add("canRequest", model.WishReasonAgeRestricted)
	}
	if verr != nil {
		return verr
	}

	// An age limit on the account gives every other profile one (07 4.4): what the PIN of a profile
	// guarded until now ends, like a replaced PIN (security review stage 5, M-1).
	var guardLost []int64
	if !model.AgeLimited(model.MaxRatingAge, int(acc.MaxRating)) && model.AgeLimited(model.MaxRatingAge, int(maxRating)) {
		profiles, err := q.ListProfilesByAccount(ctx, acc.ID)
		if err != nil {
			return fmt.Errorf("list profiles: %w", err)
		}
		for _, p := range profiles {
			if pinGuardLost(p, p.MaxRating, acc.MaxRating, p.MaxRating, maxRating) {
				if err := pinGuardEnds(ctx, q, p.ID, now); err != nil {
					return err
				}
				guardLost = append(guardLost, p.ID)
			}
		}
	}
	if err := q.UpdateAccountLimits(ctx, appq.UpdateAccountLimitsParams{
		ID: acc.ID, MaxRating: maxRating, AllLibraries: all, MaxBitrateKbps: bitrate, MaxHeight: height, MaxStreams: streams, Now: now,
	}); err != nil {
		return fmt.Errorf("update limits: %w", err)
	}
	// A lowered ceiling also lowers the account's profiles, so the profile list never shows a
	// level the account no longer allows (the view caps them in any case).
	if _, err := q.ClampProfileRatings(ctx, appq.ClampProfileRatingsParams{AccountID: acc.ID, MaxRating: maxRating, Now: now}); err != nil {
		return fmt.Errorf("clamp profile ratings: %w", err)
	}
	if err := q.DeleteAccountLibraries(ctx, acc.ID); err != nil {
		return fmt.Errorf("replace account libraries: %w", err)
	}
	for _, lib := range libs {
		if err := q.InsertAccountLibrary(ctx, appq.InsertAccountLibraryParams{AccountID: acc.ID, LibraryID: lib}); err != nil {
			return fmt.Errorf("insert account library: %w", err)
		}
	}
	after := acc.CanRequest
	switch {
	case crossed:
		after = boolInt(maxRating >= model.MaxRatingAge)
	case canRequest != nil:
		if _, err := q.SetAccountCanRequest(ctx, appq.SetAccountCanRequestParams{CanRequest: boolInt(*canRequest), Now: now, ID: acc.ID}); err != nil {
			return fmt.Errorf("set request right: %w", err)
		}
		after = boolInt(*canRequest)
	}
	if err := s.setAccountLive(ctx, q, acc, in, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	if after != acc.CanRequest {
		s.rightChanged(ctx, acc.ID)
	}
	s.pinGuardEnded(ctx, acc.ID, guardLost, "account age limit set")
	s.accountLiveChanged(ctx, acc, in)
	return nil
}

// setAccountLive writes the switches «Live-TV», «Timeshift» and «Aufnahmen» of acc inside the
// transaction when they are sent and differ, and the recording quota when it is sent (0 = NULL, the
// default quota). Each is stored on its own (07 4.1).
func (s *Service) setAccountLive(ctx context.Context, q *appq.Queries, acc appq.Account, in model.AccountAccessUpdate, now int64) error {
	if on := in.LiveTV; on != nil && boolInt(*on) != acc.CanLiveTv {
		if _, err := q.SetAccountCanLiveTv(ctx, appq.SetAccountCanLiveTvParams{CanLiveTv: boolInt(*on), Now: now, ID: acc.ID}); err != nil {
			return fmt.Errorf("set live right: %w", err)
		}
	}
	if on := in.LiveTimeshift; on != nil && boolInt(*on) != acc.CanLiveTimeshift {
		if _, err := q.SetAccountCanLiveTimeshift(ctx, appq.SetAccountCanLiveTimeshiftParams{CanLiveTimeshift: boolInt(*on), Now: now, ID: acc.ID}); err != nil {
			return fmt.Errorf("set live timeshift right: %w", err)
		}
	}
	if on := in.LiveRecord; on != nil && boolInt(*on) != acc.CanLiveRecord {
		if _, err := q.SetAccountCanLiveRecord(ctx, appq.SetAccountCanLiveRecordParams{CanLiveRecord: boolInt(*on), Now: now, ID: acc.ID}); err != nil {
			return fmt.Errorf("set live record right: %w", err)
		}
	}
	if quota := in.LiveQuotaBytes; quota != nil {
		if _, err := q.SetAccountLiveQuota(ctx, appq.SetAccountLiveQuotaParams{LiveQuotaBytes: quotaColumn(quota), Now: now, ID: acc.ID}); err != nil {
			return fmt.Errorf("set live quota: %w", err)
		}
	}
	return nil
}

// quotaColumn is the stored recording quota of an account or an invitation: nil and 0 are NULL, the
// default quota of the settings (live_config.default_quota_bytes, E-28-39).
func quotaColumn(quota *int64) sql.NullInt64 {
	if quota == nil || *quota == 0 {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *quota, Valid: true}
}

// accountLiveChanged logs the changed switches of acc after the commit and runs the revocation hook
// of the kind that went off.
func (s *Service) accountLiveChanged(ctx context.Context, acc appq.Account, in model.AccountAccessUpdate) {
	before := liveSwitches{tv: acc.CanLiveTv, timeshift: acc.CanLiveTimeshift, record: acc.CanLiveRecord}
	after := before
	if in.LiveTV != nil {
		after.tv = boolInt(*in.LiveTV)
	}
	if in.LiveTimeshift != nil {
		after.timeshift = boolInt(*in.LiveTimeshift)
	}
	if in.LiveRecord != nil {
		after.record = boolInt(*in.LiveRecord)
	}
	s.liveSwitchesChanged(ctx, acc.ID, 0, before, after)
}

func (s *Service) rightChanged(ctx context.Context, accountID int64) {
	if s.requestRightChanged != nil {
		s.requestRightChanged(ctx, accountID)
	}
}

// DeleteAccount deletes an account with its profiles and progress (K-7). The order is deliberate:
// first every session of the account is revoked (own committed statement, so the next request is a
// 401 and no new stream can be authorised), then end runs (the API ends the account's playback:
// open streams, HLS output), then one transaction deletes the account, and end runs once more for
// a stream that a request already past its checks opened in between. From the next request on
// cookies and stream tokens answer 401.
//
// Two conflicts come first (ADR 0014): the owner is never deleted (model.ErrOwnerProtected), and
// neither is the last administrator (model.ErrLastAdmin). The second cannot normally be reached -
// the owner is an administrator and cannot be deleted or demoted, so an administrator is always
// left - and that is exactly why the check is cheap to keep: it is the guard for a database that
// somehow has no owner. Because that invariant holds, reading it before the chain is enough; no
// concurrent demotion can take the last administrator away behind our back.
func (s *Service) DeleteAccount(ctx context.Context, accountID int64, end func(ctx context.Context, accountID int64) error) error {
	acc, err := s.read.GetAccount(ctx, accountID)
	if err != nil {
		return notFoundOr(err, "get account")
	}
	if acc.IsOwner == 1 {
		return model.ErrOwnerProtected
	}
	if acc.Role == model.RoleAdmin {
		others, err := s.read.CountOtherAdmins(ctx, acc.ID)
		if err != nil {
			return fmt.Errorf("count other admins: %w", err)
		}
		if others == 0 {
			return model.ErrLastAdmin
		}
	}
	// Live TV first, outside every transaction (RD-01 step 1, 07 10.2): new starts of every profile
	// of the account are blocked and its live sessions end before anything is revoked or deleted.
	if s.accountDeletePrepare != nil {
		release, err := s.accountDeletePrepare(ctx, acc.ID)
		if err != nil {
			return err
		}
		if release != nil {
			defer release()
		}
	}
	if _, err := s.write.RevokeAccountSessions(ctx, appq.RevokeAccountSessionsParams{AccountID: acc.ID, Now: nullInt(s.now().UnixMilli())}); err != nil {
		return fmt.Errorf("revoke sessions: %w", err)
	}
	if end != nil {
		if err := end(ctx, acc.ID); err != nil {
			return err
		}
	}
	// In the transaction: first wishes, then live (RD-13, 07 10.6); their functions after the commit
	// in the same order.
	var after, liveAfter func(context.Context)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if s.accountDeleting != nil {
		if after, err = s.accountDeleting(ctx, acc.ID, tx); err != nil {
			return err
		}
	}
	if s.liveAccountDeleting != nil {
		if liveAfter, err = s.liveAccountDeleting(ctx, acc.ID, tx); err != nil {
			return err
		}
	}
	if _, err := s.write.WithTx(tx).DeleteAccount(ctx, acc.ID); err != nil {
		return fmt.Errorf("delete account: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	if after != nil {
		after(ctx)
	}
	if liveAfter != nil {
		liveAfter(ctx)
	}
	// The activity log keeps nothing of the account (concept 11): the trigger of migration 00031
	// deletes its rows in the same statement, and an event written after it finds no account and is
	// dropped (admin.RecordActivity).
	if end != nil {
		if err := end(ctx, acc.ID); err != nil {
			return err
		}
	}
	s.log.InfoContext(ctx, "account deleted", "account_id", acc.ID, "role", acc.Role)
	return nil
}
