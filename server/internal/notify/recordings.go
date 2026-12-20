package notify

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/systemq"
)

// The messages about the TV recordings (concept 32 section 15). Package recording decides who
// gets them; this package stores the inbox entry and sends the events.

// RecordingProblem stores the entry of kind (model.EventRecordingFailed,
// model.EventRecordingIncomplete) about the recording with row id recordingID in the inbox of
// profileID (none for 0), once per recording and kind, and sends the event of the same name to the
// channels of the account that chose it (K32-S-08); without a profile the deliveries of the event
// with the source recording:<public id> keep it to once (H-7 of the review of package 4c). The inbox lists the entry only while the profile
// may see the recording; the external text names no title, since it may show on a device a child
// uses. A second call for the same recording and kind sends nothing.
func (s *Service) RecordingProblem(ctx context.Context, accountID, profileID, recordingID int64, kind string) error {
	if kind != model.EventRecordingFailed && kind != model.EventRecordingIncomplete {
		return fmt.Errorf("unknown recording message %q", kind)
	}
	// The source names the public id: a row id of a deleted recording is handed out again (no
	// AUTOINCREMENT), a public id never (rest 5 of the review of package 4c).
	publicID, err := s.write.NotifyRecordingPublicID(ctx, recordingID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // the recording is gone
	}
	if err != nil {
		return fmt.Errorf("recording of the message: %w", err)
	}
	source := "recording:" + publicID
	if profileID == 0 {
		// No inbox entry holds the second call back: the deliveries of the recording do.
		s.errorsMu.Lock()
		defer s.errorsMu.Unlock()
		sent, err := s.write.DeliveryRecentExists(ctx, systemq.DeliveryRecentExistsParams{
			Event: kind, Source: sql.NullString{String: source, Valid: true}, Since: 0})
		if err != nil {
			return fmt.Errorf("dedupe recording message: %w", err)
		}
		if sent {
			return nil
		}
	} else {
		res, err := s.write.NotifyRecordingInsert(ctx, systemq.NotifyRecordingInsertParams{
			ProfileID: profileID, Kind: kind, RecordingID: sql.NullInt64{Int64: recordingID, Valid: true}, Now: s.now().UnixMilli()})
		if err != nil {
			return fmt.Errorf("store notification: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err // notified before
		}
	}
	acc, err := s.write.NotifyAccount(ctx, accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // the account is gone
	}
	if err != nil {
		return fmt.Errorf("account of the recording: %w", err)
	}
	return s.Emit(ctx, model.Event{Type: kind, AccountID: acc.ID, Source: source, Subject: text(acc.Language, kind+"_subject"),
		Body: text(acc.Language, kind+"_body"), Link: "/tv/recordings"}) // the page of the recordings (L-1 of concept 32 section 13.4)
}

// RecordingStorageProblem tells the administrators that the recording folder is not available, its
// disk is full or a recording could not be written (event errors, at most once an hour per cause:
// the source is recording:<cause>). It names no recording, no account and no path.
func (s *Service) RecordingStorageProblem(ctx context.Context, cause string) error {
	switch cause {
	case model.RecordingStorageUnavailable, model.RecordingDiskFull, model.RecordingWriteError:
	default:
		return fmt.Errorf("unknown recording storage problem %q", cause)
	}
	lang := s.ownerLanguage(ctx)
	return s.Emit(ctx, model.Event{Type: model.EventErrors, Source: "recording:" + cause,
		Subject: text(lang, "recording_storage_subject"), Body: text(lang, "recording_storage_"+cause), Link: "/admin"})
}
