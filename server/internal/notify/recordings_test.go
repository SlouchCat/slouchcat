package notify

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The messages about the TV recordings (concept 32 section 15, K32-S-08).

// addRecording adds a failed TV recording of the owner's account, ordered by profile, with the age
// rating given, and gives account and profiles the TV right.
func (e *chanEnv) addRecording(t *testing.T, id, profile int64, rating int) {
	t.Helper()
	e.exec(t, `UPDATE accounts SET live_tv = 1`)
	e.exec(t, `UPDATE profiles SET live_tv = 1`)
	e.exec(t, `INSERT INTO recordings (id, public_id, account_id, profile_id, kind, sandbox_origin, channel_name, home_only, title,
		air_start, air_end, window_start, window_end, state, reason, age_rating, created_at, updated_at)
		VALUES (?, printf('01KR%022d', ?), ?, ?, 'instant', 0, 'Eins', 0, 'Geheimer Titel', 1, 2, 1, 2, 'failed', 'missed', ?, 1, 1)`,
		id, id, e.f.Account.ID, profile, rating)
}

func (e *chanEnv) recordingInbox(t *testing.T, p model.Profile) []model.Notification {
	t.Helper()
	list, total, _, err := e.svc.Notifications(context.Background(), p, 0, 50)
	if err != nil || total != len(list) {
		t.Fatalf("inbox: %d of %d, %v", len(list), total, err)
	}
	return list
}

// Both kinds land in the inbox of the profile given, once per recording and kind, with the public
// id of the recording; the external message names no title.
func TestRecordingProblemInboxAndChannels(t *testing.T) {
	t.Parallel()
	e := newChanEnv(t)
	ctx := context.Background()
	e.enable(t, e.owner(), model.ChannelEmail, model.EventRecordingFailed, model.EventRecordingIncomplete)
	e.addRecording(t, 1, e.f.P18.ID, 6)
	e.addRecording(t, 2, e.f.P18.ID, 6)
	for range 2 {
		if err := e.svc.RecordingProblem(ctx, e.f.Account.ID, e.f.P18.ID, 1, model.EventRecordingFailed); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.svc.RecordingProblem(ctx, e.f.Account.ID, e.f.P18.ID, 2, model.EventRecordingIncomplete); err != nil {
		t.Fatal(err)
	}
	list := e.recordingInbox(t, e.f.P18)
	if len(list) != 2 {
		t.Fatalf("inbox %+v", list)
	}
	kinds := map[string]string{}
	for _, n := range list {
		kinds[n.Kind] = n.RecordingID
	}
	if !strings.HasPrefix(kinds[model.EventRecordingFailed], "01KR") || !strings.HasPrefix(kinds[model.EventRecordingIncomplete], "01KR") {
		t.Errorf("kinds %v", kinds)
	}
	e.drain(t)
	mails := e.mailer.sent()
	if len(mails) != 2 {
		t.Fatalf("mails %+v, want one per recording", mails)
	}
	for _, m := range mails {
		if strings.Contains(m.subject+m.text, "Geheimer Titel") {
			t.Errorf("an external message names the title: %+v", m)
		}
	}
	if want := localeText(t, "de", "recording_failed_body", nil); !strings.Contains(mails[0].text+mails[1].text, want) {
		t.Errorf("no mail carries %q", want)
	}
	if err := e.svc.RecordingProblem(ctx, e.f.Account.ID, e.f.P18.ID, 1, "recording_completed"); err == nil {
		t.Error("a kind without a message was stored")
	}
}

// A profile never sees an entry about a recording it may not see, also after a later change of the
// rating: the inbox checks visible_recordings at every read, and marking it read fails.
func TestRecordingEntryFollowsTheVisibility(t *testing.T) {
	t.Parallel()
	e := newChanEnv(t)
	ctx := context.Background()
	e.addRecording(t, 1, e.f.P12.ID, 6)
	if err := e.svc.RecordingProblem(ctx, e.f.Account.ID, e.f.P12.ID, 1, model.EventRecordingFailed); err != nil {
		t.Fatal(err)
	}
	if n := len(e.recordingInbox(t, e.f.P12)); n != 1 {
		t.Fatalf("visible: %d entries", n)
	}
	id := e.recordingInbox(t, e.f.P12)[0].ID
	e.exec(t, `UPDATE recordings SET age_rating = 16 WHERE id = 1`)
	if n := len(e.recordingInbox(t, e.f.P12)); n != 0 {
		t.Errorf("hidden: %d entries", n)
	}
	if err := e.svc.MarkRead(ctx, e.f.P12, id); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("mark a hidden entry read: %v", err)
	}
	e.exec(t, `UPDATE recordings SET age_rating = 6 WHERE id = 1`)
	if n := len(e.recordingInbox(t, e.f.P12)); n != 1 {
		t.Errorf("visible again: %d entries", n)
	}
	e.exec(t, `UPDATE recordings SET deleting = 1 WHERE id = 1`)
	if n := len(e.recordingInbox(t, e.f.P12)); n != 0 {
		t.Errorf("being deleted: %d entries", n)
	}
	// Another profile never sees it.
	if n := len(e.recordingInbox(t, e.f.P18)); n != 0 {
		t.Errorf("another profile: %d entries", n)
	}
	// The entry goes with the recording.
	e.exec(t, `DELETE FROM recordings WHERE id = 1`)
	if n := e.count(t, `SELECT count(*) FROM notifications WHERE recording_id IS NOT NULL`); n != 0 {
		t.Errorf("entries of a deleted recording: %d", n)
	}
}

// A storage problem goes to the administrators as errors, once an hour per cause.
func TestRecordingStorageProblemOncePerHourAndCause(t *testing.T) {
	t.Parallel()
	e := newChanEnv(t)
	ctx := context.Background()
	e.enable(t, e.owner(), model.ChannelEmail, model.EventErrors)
	for _, cause := range []string{model.RecordingDiskFull, model.RecordingDiskFull, model.RecordingStorageUnavailable} {
		if err := e.svc.RecordingStorageProblem(ctx, cause); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.svc.RecordingStorageProblem(ctx, "title"); err == nil {
		t.Error("an unknown cause was sent")
	}
	e.drain(t)
	if n := len(e.mailer.sent()); n != 2 {
		t.Fatalf("mails %d, want 2 (one per cause)", n)
	}
	e.now = e.now.Add(61 * time.Minute)
	if err := e.svc.RecordingStorageProblem(ctx, model.RecordingDiskFull); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	mails := e.mailer.sent()
	if len(mails) != 3 {
		t.Fatalf("mails after an hour %d, want 3", len(mails))
	}
	if mails[0].subject != localeText(t, "de", "recording_storage_subject", nil) {
		t.Errorf("subject %q", mails[0].subject)
	}
	for _, d := range e.deliveries(t) {
		if d.event != model.EventErrors {
			t.Errorf("delivery %+v", d)
		}
	}
}

// In sandbox mode the messages about recordings are stored and skipped like every other delivery
// (ADR 0057): nothing reaches a sender.
func TestSandboxRecordingMessagesSkipped(t *testing.T) {
	t.Parallel()
	e := newChanEnv(t)
	ctx := context.Background()
	e.restart(true)
	e.enable(t, e.owner(), model.ChannelEmail, model.EventRecordingFailed, model.EventErrors)
	e.addRecording(t, 1, e.f.P18.ID, 6)
	if err := e.svc.RecordingProblem(ctx, e.f.Account.ID, e.f.P18.ID, 1, model.EventRecordingFailed); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.RecordingStorageProblem(ctx, model.RecordingWriteError); err != nil {
		t.Fatal(err)
	}
	e.drainRecorded(t)
	e.assertSandboxSkipped(t, 2)
}
