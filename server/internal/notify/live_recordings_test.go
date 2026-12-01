package notify

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The notify service writes the messages of the recordings (P9) and takes the report of an outage
// of the channel of a recording (live.NotifyAlerts).
var (
	_ dvr.Notifier                = (*Service)(nil)
	_ live.RecordingAlertNotifier = (*Service)(nil)
)

// Tests of the messages of the recordings (concept 28 stage 5, 11 11, 07 3.11): AK-L-350 and
// AK-L-271 for recordings, AK-L-328, AK-L-365 bell part, AK-L-366 bell part, RD-25.

const liveTestRecording = "01KBBBBBBBBBBBBBBBBBBBBBB1"

func recNote(e *chanEnv, kind dvr.NoteKind, p model.Profile, reason dvr.Reason) dvr.Note {
	return dvr.Note{Kind: kind, RecordingID: liveTestRecording, AccountID: e.f.Account.ID, ProfileID: p.ID, ChannelID: 7,
		ChannelName: liveTestChannel, Title: liveTestTitle, Start: time.Date(2026, 11, 30, 20, 15, 0, 0, time.UTC), Reason: reason}
}

// insertRecording stores the row of liveTestRecording of profile p, as dvr made it.
func (e *chanEnv) insertRecording(t *testing.T, p model.Profile, ageLimited bool) {
	t.Helper()
	e.exec(t, `INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited, channel_name, core_start, core_end,
	           pre_minutes, post_minutes, title, state, fail_reason, created_at, updated_at)
	           VALUES (?, 'manual', ?, ?, ?, ?, 1, 2, 0, 0, ?, 'failed', 'quota_full', 0, 0)`,
		liveTestRecording, p.ID, e.f.Account.ID, boolInt(ageLimited), liveTestChannel, liveTestTitle)
}

// AK-L-350 (a), (b), (c) and AK-L-271 for recordings: each end of a recording is one entry in the
// bell with title, channel, time and reason, and one message per channel of the account with the
// profile prefix, as live_recording_done or live_recording_failed; outside the bell title and
// channel appear only with liveTitles and never for a profile with a PIN, and no message names a
// time or the reason code (byte search over deliveries, job payloads and the fake senders).
func TestLiveRecordingMessages(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		titles, pin bool
		wantNamed   bool
	}{
		{"default without titles", false, false, false},
		{"liveTitles", true, false, true},
		{"liveTitles with a PIN", true, true, false},
	}
	kinds := []struct {
		kind   dvr.NoteKind
		reason dvr.Reason
		event  string
	}{
		{dvr.NoteDone, "", model.EventLiveRecordingDone},
		{dvr.NoteIncomplete, dvr.GapSourceInterrupted, model.EventLiveRecordingFailed},
		{dvr.NoteFailed, dvr.FailServerBusy, model.EventLiveRecordingFailed},
		{dvr.NoteRejected, dvr.FailQuotaFull, model.EventLiveRecordingFailed},
	}
	for _, tc := range cases {
		for _, k := range kinds {
			t.Run(tc.name+"/"+string(k.kind), func(t *testing.T) {
				t.Parallel()
				e := newChanEnv(t)
				e.liveRight(t)
				e.cfg.set(func(c *fakeConfig) { c.token = testBotToken })
				for _, ch := range []string{model.ChannelEmail, model.ChannelPush, model.ChannelTelegram} {
					e.enable(t, e.owner(), ch, model.EventLiveRecordingDone, model.EventLiveRecordingFailed)
				}
				e.subscribe(t, e.owner(), "https://push.example.test/owner")
				e.linkChat(t, e.f.Account.ID, 4242)
				e.exec(t, `UPDATE profiles SET live_notify_titles = ? WHERE id = ?`, boolInt(tc.titles), e.f.P18.ID)
				if tc.pin {
					e.exec(t, `UPDATE profiles SET pin_hash = 'x' WHERE id = ?`, e.f.P18.ID)
				}
				ctx := context.Background()
				n := recNote(e, k.kind, e.f.P18, k.reason)
				for range 2 { // the planner may report twice: one entry, one message per channel
					if err := e.svc.LiveRecording(ctx, n); err != nil {
						t.Fatal(err)
					}
				}
				if got := e.drain(t); got != 3 {
					t.Fatalf("%d deliveries ran, want 3: %+v", got, e.deliveries(t))
				}
				for _, d := range e.deliveries(t) {
					if d.state != "sent" || d.event != k.event || !strings.HasPrefix(d.subject, "[P18] ") {
						t.Errorf("delivery %+v", d)
					}
				}
				out := e.outward(t)
				named := strings.Contains(out, liveTestTitle) || strings.Contains(out, liveTestChannel)
				if named != tc.wantNamed {
					t.Errorf("title or channel outside the bell = %v, want %v:\n%s", named, tc.wantNamed, out)
				}
				link := "/live/recordings\n"
				if tc.wantNamed {
					link = "/live/recordings/" + liveTestRecording + "\n"
				}
				if !strings.Contains(out, link) || strings.Contains(out, "20:15") || (k.reason != "" && strings.Contains(out, string(k.reason))) {
					t.Errorf("link %q missing, or a time or the reason named:\n%s", link, out)
				}
				list, total, unread, err := e.svc.Notifications(ctx, e.f.P18, 0, 10)
				if err != nil {
					t.Fatal(err)
				}
				if total != 1 || unread != 1 || list[0].Kind != string(k.kind) || list[0].Live == nil {
					t.Fatalf("inbox %d/%d %+v", total, unread, list)
				}
				if l := list[0].Live; l.Ref != liveTestRecording || l.Title != liveTestTitle || l.ChannelName != liveTestChannel ||
					l.ChannelID != 7 || !l.At.Equal(n.Start) || l.Reason != string(k.reason) || l.ProfileName != "" {
					t.Errorf("bell entry %+v", l)
				}
			})
		}
	}
}

// AK-L-328: «Kontingent voll» goes to the profile and, in a kind of its own, to the primary profile,
// once per recording (dedupe key live:<id>:quota_primary). For (a) a profile without an age limit
// neither its bell entry nor any message to the primary profile names title, channel or time; for
// (b) a profile with an age limit the bell entry of the primary profile names them, the messages
// never.
func TestLiveRecordingQuotaPrimary(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		limited bool
	}{{"(a) without an age limit", false}, {"(b) with an age limit", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := newChanEnv(t)
			e.liveRight(t)
			e.enable(t, e.owner(), model.ChannelEmail, model.EventLiveRecordingFailed)
			child := e.f.P16
			if !tc.limited {
				e.exec(t, `UPDATE profiles SET max_rating = 18 WHERE id = ?`, child.ID)
			}
			e.exec(t, `UPDATE profiles SET live_notify_titles = 1 WHERE id = ?`, e.f.P18.ID)
			e.insertRecording(t, child, tc.limited)
			ctx := context.Background()
			for range 2 {
				if err := e.svc.LiveRecording(ctx, recNote(e, dvr.NoteQuotaRejected, child, dvr.FailQuotaFull)); err != nil {
					t.Fatal(err)
				}
			}
			if n := e.count(t, `SELECT count(*) FROM notifications WHERE profile_id = ? AND kind = 'live_quota_rejected_profile'
			                     AND dedupe_key = ? AND live_ref = ?`, e.f.P18.ID, quotaPrimaryKey(liveTestRecording), liveTestRecording); n != 1 {
				t.Fatalf("%d entries of the primary profile, want 1", n)
			}
			if n := e.count(t, `SELECT count(*) FROM notifications WHERE profile_id <> ?`, e.f.P18.ID); n != 0 {
				t.Errorf("%d entries of another profile", n)
			}
			d := e.deliveries(t)
			if len(d) != 1 || d[0].event != model.EventLiveRecordingFailed || d[0].profile.Int64 != e.f.P18.ID ||
				d[0].subject != "[P18] "+localeText(t, "de", "live_quota_rejected_profile_subject", nil) {
				t.Fatalf("deliveries %+v", d)
			}
			e.drain(t)
			out := e.outward(t)
			if strings.Contains(out, liveTestTitle) || strings.Contains(out, liveTestChannel) || strings.Contains(out, "20:15") ||
				!strings.Contains(out, localeText(t, "de", "live_quota_rejected_profile_body", vars{"profile": "P16"})) {
				t.Errorf("message to the primary profile:\n%s", out)
			}
			list, _, _, err := e.svc.Notifications(ctx, e.f.P18, 0, 10)
			if err != nil || len(list) != 1 {
				t.Fatalf("inbox %+v %v", list, err)
			}
			l := list[0].Live
			if l == nil || l.Ref != liveTestRecording || l.ProfileName != "P16" || l.Reason != "quota_full" {
				t.Fatalf("bell entry %+v", l)
			}
			named := l.Title != "" || l.ChannelName != "" || l.ChannelID != 0 || !l.At.IsZero()
			if named != tc.limited {
				t.Errorf("bell entry names the programme = %v, want %v: %+v", named, tc.limited, l)
			}
			if !tc.limited {
				if n := e.count(t, `SELECT count(*) FROM notifications WHERE instr(live_detail, ?) > 0 OR instr(live_detail, ?) > 0`,
					liveTestTitle, liveTestChannel); n != 0 {
					t.Errorf("%d bell entries with the title or the channel (byte search)", n)
				}
			}
		})
	}
}

// «Termin verschoben» and «Konflikt» replace their entry and make it unread again (RD-25, 07
// 3.11); «nicht eindeutig» and «gelöscht» are one entry each (AK-L-365 bell part); none of them
// goes to a channel.
func TestLiveRecordingBellOnly(t *testing.T) {
	t.Parallel()
	e := newChanEnv(t)
	e.liveRight(t)
	e.enable(t, e.owner(), model.ChannelEmail, model.EventLiveRecordingDone, model.EventLiveRecordingFailed)
	ctx := context.Background()
	moved := recNote(e, dvr.NoteScheduleMoved, e.f.P18, "")
	moved.PreviousStart = moved.Start.Add(-15 * time.Minute)
	steps := []dvr.Note{moved, recNote(e, dvr.NoteConflict, e.f.P18, ""), recNote(e, dvr.NoteScheduleUnclear, e.f.P18, ""),
		recNote(e, dvr.NoteDeleted, e.f.P18, "")}
	for _, n := range steps {
		if err := e.svc.LiveRecording(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.svc.MarkAllRead(ctx, e.f.P18); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(time.Minute)
	moved.PreviousStart, moved.Start = moved.Start, moved.Start.Add(30*time.Minute)
	for _, n := range []dvr.Note{moved, steps[1], steps[2], steps[3]} {
		if err := e.svc.LiveRecording(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	list, total, unread, err := e.svc.Notifications(ctx, e.f.P18, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if total != 4 || unread != 2 {
		t.Fatalf("inbox %d/%d, want 4 entries and moved and conflict unread again: %+v", total, unread, list)
	}
	byKind := map[string]model.Notification{}
	for _, n := range list {
		byKind[n.Kind] = n
	}
	if m := byKind[string(dvr.NoteScheduleMoved)]; m.ReadAt != nil || m.Live == nil || !m.Live.At.Equal(moved.Start) ||
		!m.Live.PreviousAt.Equal(moved.PreviousStart) || m.Live.Ref != liveTestRecording {
		t.Errorf("moved %+v", m.Live)
	}
	if c := byKind[string(dvr.NoteConflict)]; c.ReadAt != nil || !c.CreatedAt.Equal(e.now) {
		t.Errorf("conflict read %v created %v, want unread and new", c.ReadAt, c.CreatedAt)
	}
	for _, k := range []dvr.NoteKind{dvr.NoteScheduleUnclear, dvr.NoteDeleted} {
		if n := byKind[string(k)]; n.ReadAt == nil || n.Live == nil || n.Live.Title != liveTestTitle {
			t.Errorf("%s %+v", k, n)
		}
	}
	if n := len(e.deliveries(t)); n != 0 {
		t.Errorf("%d deliveries for bell-only entries", n)
	}
	if err := e.svc.LiveRecording(ctx, dvr.Note{Kind: "live_recording_strange", ProfileID: e.f.P18.ID}); err == nil {
		t.Error("an unknown kind was taken")
	}
}

// AK-L-366 bell part: the entry profile_pin_changed (written by auth without reference and detail)
// stands in the bell of the profile, also without the right «Live-TV», counts and can be marked read.
func TestProfilePinChangedInTheBell(t *testing.T) {
	t.Parallel()
	e := newChanEnv(t)
	e.exec(t, `INSERT INTO notifications (profile_id, kind, dedupe_key, created_at) VALUES (?, 'profile_pin_changed', 'pin:1', 1)`, e.f.P16.ID)
	ctx := context.Background()
	list, total, unread, err := e.svc.Notifications(ctx, e.f.P16, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || unread != 1 || len(list) != 1 || list[0].Kind != "profile_pin_changed" || list[0].Live != nil || list[0].Item.ID != "" {
		t.Fatalf("inbox %d/%d %+v", total, unread, list)
	}
	if err := e.svc.MarkRead(ctx, e.f.P16, list[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, _, unread, err := e.svc.Notifications(ctx, e.f.P16, 0, 10); err != nil || unread != 0 {
		t.Errorf("unread after marking %d, %v", unread, err)
	}
	if _, total, _, err := e.svc.Notifications(ctx, e.f.P18, 0, 10); err != nil || total != 0 {
		t.Errorf("another profile sees %d entries, %v", total, err)
	}
}

// The outage of the channel of a recording (11 11, F-4) goes to the administrators once per channel
// and hour and names no channel, programme, profile or account.
func TestLiveRecordingOutage(t *testing.T) {
	t.Parallel()
	e := newChanEnv(t)
	e.enable(t, e.owner(), model.ChannelEmail, model.EventErrors)
	e.restart(false, WithLocation(time.UTC))
	ctx := context.Background()
	since := e.now.Add(-11 * time.Minute)
	e.svc.LiveRecordingOutage(ctx, 7, since)
	e.svc.LiveRecordingOutage(ctx, 7, since)
	e.svc.LiveRecordingOutage(ctx, 8, since)
	d := e.wishDeliveries(t, model.EventErrors)
	if len(d) != 2 {
		t.Fatalf("deliveries = %+v, want one per channel", d)
	}
	v := vars{"time": "07:49"}
	if want := localeText(t, "de", "live_recording_outage_body", v); d[0].body != want {
		t.Errorf("body = %q, want %q", d[0].body, want)
	}
	if want := localeText(t, "de", "live_recording_outage_subject", v); d[0].subject != want || d[0].link != "/admin/live/streams" {
		t.Errorf("subject %q link %q", d[0].subject, d[0].link)
	}
	e.now = e.now.Add(61 * time.Minute)
	e.svc.LiveRecordingOutage(ctx, 7, since)
	if d := e.wishDeliveries(t, model.EventErrors); len(d) != 3 {
		t.Fatalf("after an hour: %d deliveries, want 3", len(d))
	}
}

// The report «Speicher» of the location «Aufnahmen» (11 11, 10.4): each health once per hour with
// the texts of the recordings, never a path.
func TestLiveStorageRecordings(t *testing.T) {
	t.Parallel()
	e := newChanEnv(t)
	e.enable(t, e.owner(), model.ChannelEmail, model.EventErrors)
	e.restart(false, WithLocation(time.UTC))
	ctx := context.Background()
	since := e.now.Add(-3 * time.Minute)
	rec := model.LiveStorageRoleRecordings
	healths := []string{model.LiveStorageLow, model.LiveStorageFull, model.LiveStorageMissing, model.LiveStorageUnwritable,
		model.LiveStorageReportMedia}
	for _, h := range healths {
		e.svc.LiveStorageProblem(ctx, rec, h, 9_400_000_000, 20_000_000_000, since)
	}
	e.svc.LiveStorageProblem(ctx, rec, model.LiveStorageFull, 0, 20_000_000_000, since) // within the hour
	e.svc.LiveStorageProblem(ctx, rec, model.LiveStorageReady, 90_000_000_000, 20_000_000_000, since)
	e.svc.LiveStorageProblem(ctx, model.LiveStorageRoleTimeshift, model.LiveStorageFull, 0, 5_000_000_000, since) // its own source
	d := e.wishDeliveries(t, model.EventErrors)
	if len(d) != 6 {
		t.Fatalf("deliveries = %+v, want five of the recordings and one of timeshift", d)
	}
	v := vars{"time": since.Format(liveTimeLayout), "free": "9 GB", "reserve": "20 GB"}
	for i, h := range healths {
		if want := localeText(t, "de", "live_storage_recordings_"+h+"_body", v); d[i].body != want {
			t.Errorf("%s body = %q, want %q", h, d[i].body, want)
		}
		if want := localeText(t, "de", "live_storage_recordings_"+h+"_subject", nil); d[i].subject != want ||
			d[i].link != "/admin/live/storage?tab=storage" {
			t.Errorf("%s subject %q link %q", h, d[i].subject, d[i].link)
		}
	}
	if d[5].subject != localeText(t, "de", "live_storage_full_subject", nil) {
		t.Errorf("timeshift subject %q", d[5].subject)
	}
	if out := e.outward(t); strings.Contains(out, "/cache") || strings.Contains(out, "recordings/") {
		t.Errorf("a path in a report: %s", out)
	}
}

// Eighth amendment to question 37: the bell entry live_channel_gone (written by the tombstone of a
// deleted channel, package catalog) shows the channel and the number of the cancelled appointments.
func TestLiveChannelGoneInTheBell(t *testing.T) {
	t.Parallel()
	e := newChanEnv(t)
	e.exec(t, `UPDATE accounts SET can_live_tv = 1 WHERE id = ?`, e.f.Account.ID)
	e.exec(t, `UPDATE profiles SET can_live_tv = 1 WHERE account_id = ?`, e.f.Account.ID)
	e.exec(t, `INSERT INTO notifications (profile_id, kind, live_ref, live_detail, dedupe_key, created_at)
		VALUES (?, 'live_channel_gone', '01KDVC00000000000000000GA1', '{"channelId":7,"channelName":"Fiktiv Sieben","count":2}',
		'live:channel:7:1', 1)`, e.f.P16.ID)
	list, total, _, err := e.svc.Notifications(context.Background(), e.f.P16, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(list) != 1 || list[0].Kind != "live_channel_gone" || list[0].Live == nil {
		t.Fatalf("inbox %d %+v", total, list)
	}
	if l := list[0].Live; l.Count != 2 || l.ChannelID != 7 || l.ChannelName != "Fiktiv Sieben" || l.Ref != "01KDVC00000000000000000GA1" {
		t.Fatalf("live part %+v", l)
	}
}
