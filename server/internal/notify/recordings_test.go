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
	list, total, _, err := e.svc.Notifications(model.WithRecordingPlace(context.Background(), model.RecordingPlace{}), p, 0, 50)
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

// L-1 (concept 32 section 13.4): the message leads to the page of the recordings; it carries no id
// and no title of the recording (K32-S-08, section 15).
func TestRecordingProblemLinksToTheRecordings(t *testing.T) {
	t.Parallel()
	e := newChanEnv(t)
	e.enable(t, e.owner(), model.ChannelEmail, model.EventRecordingFailed)
	e.addRecording(t, 1, e.f.P18.ID, 6)
	if err := e.svc.RecordingProblem(context.Background(), e.f.Account.ID, e.f.P18.ID, 1, model.EventRecordingFailed); err != nil {
		t.Fatal(err)
	}
	var link string
	if err := e.f.DB.Read.QueryRow(`SELECT link FROM deliveries WHERE event = ?`, model.EventRecordingFailed).Scan(&link); err != nil {
		t.Fatal(err)
	}
	if link != "/tv/recordings" {
		t.Errorf("link %q, want /tv/recordings", link)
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
	if err := e.svc.MarkRead(model.WithRecordingPlace(ctx, model.RecordingPlace{}), e.f.P12, id); !errors.Is(err, model.ErrNotFound) {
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

// An entry about a recording follows the place as getLiveRecording does (concept 32 section 9.5, H-2
// of the review of package 4c): away from home an entry of a recording that is home only is neither
// listed nor counted nor marked read; at home it is back. Without a known place the inbox takes the
// stricter answer.
func TestRecordingEntryFollowsThePlace(t *testing.T) {
	t.Parallel()
	e := newChanEnv(t)
	e.addRecording(t, 1, e.f.P18.ID, 6)
	e.exec(t, `UPDATE recordings SET home_only = 1 WHERE id = 1`)
	if err := e.svc.RecordingProblem(context.Background(), e.f.Account.ID, e.f.P18.ID, 1, model.EventRecordingFailed); err != nil {
		t.Fatal(err)
	}
	home := model.WithRecordingPlace(context.Background(), model.RecordingPlace{})
	away := model.WithRecordingPlace(context.Background(), model.RecordingPlace{Away: true})
	inbox := func(ctx context.Context) (int, int, int) {
		t.Helper()
		list, total, unread, err := e.svc.Notifications(ctx, e.f.P18, 0, 50)
		if err != nil {
			t.Fatal(err)
		}
		return len(list), total, unread
	}
	for name, ctx := range map[string]context.Context{"away": away, "unknown place": context.Background()} {
		if n, total, unread := inbox(ctx); n+total+unread != 0 {
			t.Errorf("%s: %d entries, total %d, unread %d", name, n, total, unread)
		}
	}
	if n, total, unread := inbox(home); n != 1 || total != 1 || unread != 1 {
		t.Fatalf("at home: %d entries, total %d, unread %d", n, total, unread)
	}
	list, _, _, err := e.svc.Notifications(home, e.f.P18, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.MarkRead(away, e.f.P18, list[0].ID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("mark read away from home: %v", err)
	}
	if err := e.svc.MarkAllRead(away, e.f.P18); err != nil {
		t.Fatal(err)
	}
	if _, _, unread := inbox(home); unread != 1 {
		t.Errorf("marked read away from home: unread %d", unread)
	}
	if err := e.svc.MarkRead(home, e.f.P18, list[0].ID); err != nil {
		t.Errorf("mark read at home: %v", err)
	}
	// The source of its channel carries the switch today: away from home hidden as well.
	e.exec(t, `UPDATE recordings SET home_only = 0 WHERE id = 1`)
	if n, _, _ := inbox(away); n != 1 {
		t.Fatalf("away, not home only: %d entries", n)
	}
	e.exec(t, `INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at) VALUES (41, 'stream', 'Daheim', 'enc', 'https://tv.example', 1, 1)`)
	e.exec(t, `INSERT INTO live_channels (id, source_id, source_key, name, stream_url_enc, enabled, created_at) VALUES (42, 41, 'daheim', 'Daheim', 'enc', 1, 1)`)
	e.exec(t, `UPDATE recordings SET channel_id = 42 WHERE id = 1`)
	today := model.WithRecordingPlace(context.Background(), model.RecordingPlace{Away: true, Hidden: "[42]"})
	if n, total, _ := inbox(today); n+total != 0 {
		t.Errorf("away, channel home only today: %d entries, total %d", n, total)
	}
	if n, _, _ := inbox(model.WithRecordingPlace(context.Background(), model.RecordingPlace{Hidden: "[42]"})); n != 1 {
		t.Errorf("at home, channel home only today: %d entries", n)
	}
}

// Without a profile (an account without a primary profile) a recording message goes out once per
// recording and kind as well (H-7 of the review of package 4c).
func TestRecordingProblemWithoutAProfileOnce(t *testing.T) {
	t.Parallel()
	e := newChanEnv(t)
	ctx := context.Background()
	e.enable(t, e.owner(), model.ChannelEmail, model.EventRecordingFailed, model.EventRecordingIncomplete)
	e.addRecording(t, 1, e.f.P18.ID, 6)
	for range 3 {
		if err := e.svc.RecordingProblem(ctx, e.f.Account.ID, 0, 1, model.EventRecordingFailed); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.svc.RecordingProblem(ctx, e.f.Account.ID, 0, 1, model.EventRecordingIncomplete); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	if n := len(e.mailer.sent()); n != 2 {
		t.Errorf("mails %d, want 2 (one per kind)", n)
	}
	if n := e.count(t, `SELECT count(*) FROM notifications`); n != 0 {
		t.Errorf("inbox entries without a profile: %d", n)
	}
}

// A row id of a deleted recording is handed out again (no AUTOINCREMENT); the message without a
// profile is held back by the public id, so the new recording on the same row id gets its own
// (rest 5 of the review of package 4c).
func TestRecordingProblemWithoutAProfileAfterARowIDCameBack(t *testing.T) {
	t.Parallel()
	e := newChanEnv(t)
	ctx := context.Background()
	e.enable(t, e.owner(), model.ChannelEmail, model.EventRecordingFailed)
	e.addRecording(t, 1, e.f.P18.ID, 6)
	if err := e.svc.RecordingProblem(ctx, e.f.Account.ID, 0, 1, model.EventRecordingFailed); err != nil {
		t.Fatal(err)
	}
	e.exec(t, `DELETE FROM recordings WHERE id = 1`)
	e.addRecording(t, 1, e.f.P18.ID, 6)
	e.exec(t, `UPDATE recordings SET public_id = '01KR9999999999999999999999' WHERE id = 1`)
	if err := e.svc.RecordingProblem(ctx, e.f.Account.ID, 0, 1, model.EventRecordingFailed); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	if n := len(e.mailer.sent()); n != 2 {
		t.Errorf("mails %d, want 2 (the new recording on the same row id gets its own)", n)
	}
	// A recording that is gone gets no message.
	e.exec(t, `DELETE FROM recordings WHERE id = 1`)
	if err := e.svc.RecordingProblem(ctx, e.f.Account.ID, 0, 1, model.EventRecordingFailed); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	if n := len(e.mailer.sent()); n != 2 {
		t.Errorf("mails after the recording went %d, want 2", n)
	}
}

// A place that could not be decided shows no entry about a recording, home only or not: neither
// listed, counted nor marked read (rest 1 of the review of package 4c).
func TestRecordingEntryWithAnUnknownPlace(t *testing.T) {
	t.Parallel()
	e := newChanEnv(t)
	e.addRecording(t, 1, e.f.P18.ID, 6)
	if err := e.svc.RecordingProblem(context.Background(), e.f.Account.ID, e.f.P18.ID, 1, model.EventRecordingFailed); err != nil {
		t.Fatal(err)
	}
	unknown := model.WithRecordingPlace(context.Background(), model.RecordingPlace{Unknown: true})
	home := model.WithRecordingPlace(context.Background(), model.RecordingPlace{})
	list, _, _, err := e.svc.Notifications(home, e.f.P18, 0, 50)
	if err != nil || len(list) != 1 {
		t.Fatalf("at home: %d entries, %v", len(list), err)
	}
	if got, total, unread, err := e.svc.Notifications(unknown, e.f.P18, 0, 50); err != nil || len(got)+total+unread != 0 {
		t.Errorf("unknown place: %d entries, total %d, unread %d, %v", len(got), total, unread, err)
	}
	if err := e.svc.MarkRead(unknown, e.f.P18, list[0].ID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("mark read with an unknown place: %v", err)
	}
	if err := e.svc.MarkAllRead(unknown, e.f.P18); err != nil {
		t.Fatal(err)
	}
	if _, _, unread, _ := e.svc.Notifications(home, e.f.P18, 0, 50); unread != 1 {
		t.Errorf("marked read with an unknown place: unread %d", unread)
	}

	// A context without any place is an unknown place; entries of other kinds stay.
	none := context.Background()
	e.addWish(t, 77, "movie", "Wunsch", e.f.P18)
	e.exec(t, `INSERT INTO notifications (profile_id, kind, wish_id, dedupe_key, created_at) VALUES (?, 'wish_approved', 77, 'wish:77', 2)`, e.f.P18.ID)
	got, total, unread, err := e.svc.Notifications(none, e.f.P18, 0, 50)
	if err != nil || len(got) != 1 || got[0].Kind != "wish_approved" || total != 1 || unread != 1 {
		t.Fatalf("no place: %+v, total %d, unread %d, %v; want only the wish", got, total, unread, err)
	}
	if err := e.svc.MarkRead(none, e.f.P18, list[0].ID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("mark read without a place: %v", err)
	}
	if err := e.svc.MarkAllRead(none, e.f.P18); err != nil {
		t.Fatal(err)
	}
	list, _, unread, _ = e.svc.Notifications(home, e.f.P18, 0, 50)
	for _, n := range list {
		if (n.ReadAt == nil) != (n.Kind == model.EventRecordingFailed) {
			t.Errorf("after mark all read without a place: %s read %v; want the wish read, the recording entry not", n.Kind, n.ReadAt)
		}
	}
	if unread != 1 {
		t.Errorf("after mark all read without a place: unread %d, want 1", unread)
	}
}
