package notify

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/systemq"
)

// Tests of the live TV messages (concept 28 stage 2, 09 10, AK-L-350 part, AK-L-114 part): the
// bell of the profile, the event live_reminder on the channels without title and channel unless
// the profile chose them and has no PIN, «Sendung verschoben» and «nicht mehr im Programm» in the
// bell only, the switch liveTitles and the errors of an EPG source.

const (
	liveTestTitle   = "Geheimsache Testfilm"
	liveTestChannel = "Kanal Verborgen"
	liveTestRef     = "01KAAAAAAAAAAAAAAAAAAAAAA1"
)

// liveRight gives the owner account and its profiles the right «Live-TV».
func (e *chanEnv) liveRight(t *testing.T) {
	t.Helper()
	e.exec(t, `UPDATE accounts SET can_live_tv = 1 WHERE id = ?`, e.f.Account.ID)
	e.exec(t, `UPDATE profiles SET can_live_tv = 1 WHERE account_id = ?`, e.f.Account.ID)
}

func liveNotice(e *chanEnv, p model.Profile, start time.Time) model.LiveReminderNotice {
	return model.LiveReminderNotice{ReminderID: liveTestRef, AccountID: e.f.Account.ID, ProfileID: p.ID, ChannelID: 7,
		ChannelName: liveTestChannel, ProgrammeRef: "7-1797000000000-0123abcd", Title: liveTestTitle, Start: start, LeadMinutes: 5}
}

// outward is everything that left or would leave the server for an account: the stored
// deliveries, the job payloads and what the fake senders got.
func (e *chanEnv) outward(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	rows, err := e.f.DB.Read.Query(`SELECT subject || '|' || body || '|' || COALESCE(link, '') FROM deliveries
	                                UNION ALL SELECT payload FROM jobs`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		b.WriteString(s + "\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, m := range e.mailer.sent() {
		b.WriteString(m.subject + m.text + m.html + "\n")
	}
	for _, p := range e.pusher.sent() {
		b.WriteString(p.payload + "\n")
	}
	for _, m := range e.tg.sent() {
		b.WriteString(m.text + "\n")
	}
	return b.String()
}

// AK-L-350 part (a), (b), (c): a reminder goes to the bell with title and channel and on every
// channel of the account with the profile prefix; outside the bell title and channel appear only
// with liveTitles and never for a profile with a PIN (byte search over deliveries, job payloads
// and the fake senders). The time is written in the zone of WithLocation (Z-8), here across the
// change to summer time (2027-03-28 01:00 UTC is 03:00 in Zurich).
func TestLiveReminderMessages(t *testing.T) {
	t.Parallel()
	zurich, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2027, 3, 28, 1, 0, 0, 0, time.UTC)
	cases := []struct {
		name         string
		titles, pin  bool
		wantNamed    bool
		wantLinkPart string
	}{
		{"default without titles", false, false, false, "/live/reminders"},
		{"liveTitles", true, false, true, "/live/programs/7-1797000000000-0123abcd"},
		{"liveTitles with a PIN", true, true, false, "/live/reminders"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := newChanEnv(t)
			e.restart(false, WithLocation(zurich))
			e.liveRight(t)
			e.cfg.set(func(c *fakeConfig) { c.token = testBotToken })
			for _, ch := range []string{model.ChannelEmail, model.ChannelPush, model.ChannelTelegram} {
				e.enable(t, e.owner(), ch, model.EventLiveReminder)
			}
			e.subscribe(t, e.owner(), "https://push.example.test/owner")
			e.linkChat(t, e.f.Account.ID, 4242)
			e.exec(t, `UPDATE profiles SET live_notify_titles = ? WHERE id = ?`, boolInt(tc.titles), e.f.P18.ID)
			if tc.pin {
				e.exec(t, `UPDATE profiles SET pin_hash = 'x' WHERE id = ?`, e.f.P18.ID)
			}
			ctx := context.Background()
			n := liveNotice(e, e.f.P18, start)
			for range 2 { // the job may run twice: one entry, one message per channel
				if err := e.svc.LiveReminder(ctx, n); err != nil {
					t.Fatal(err)
				}
			}
			if got := e.drain(t); got != 3 {
				t.Fatalf("%d deliveries ran, want 3: %+v", got, e.deliveries(t))
			}
			for _, d := range e.deliveries(t) {
				if d.state != "sent" || d.event != model.EventLiveReminder || !strings.HasPrefix(d.subject, "[P18] ") {
					t.Errorf("delivery %+v", d)
				}
			}
			out := e.outward(t)
			named := strings.Contains(out, liveTestTitle) || strings.Contains(out, liveTestChannel)
			if named != tc.wantNamed {
				t.Errorf("title or channel outside the bell = %v, want %v:\n%s", named, tc.wantNamed, out)
			}
			if !strings.Contains(out, "03:00") || !strings.Contains(out, tc.wantLinkPart) {
				t.Errorf("time 03:00 (Zurich) or link %s missing:\n%s", tc.wantLinkPart, out)
			}
			list, total, unread, err := e.svc.Notifications(ctx, e.f.P18, 0, 10)
			if err != nil {
				t.Fatal(err)
			}
			if total != 1 || unread != 1 || list[0].Kind != KindLiveReminder || list[0].Live == nil {
				t.Fatalf("inbox %d/%d %+v", total, unread, list)
			}
			l := list[0].Live
			if l.Ref != liveTestRef || l.Title != liveTestTitle || l.ChannelName != liveTestChannel || l.ChannelID != 7 ||
				!l.At.Equal(start) || l.LeadMinutes == nil || *l.LeadMinutes != 5 {
				t.Errorf("bell entry %+v", l)
			}
		})
	}
}

// The texts of a late reminder (09 10.5), of a reminder at the start and of one by the earlier
// guide (09 6.3 ambiguous).
func TestLiveReminderTextVariants(t *testing.T) {
	t.Parallel()
	e := newChanEnv(t)
	e.restart(false, WithLocation(time.UTC))
	p := systemqProfile(e, true)
	start := time.Date(2026, 11, 30, 20, 15, 0, 0, time.UTC)
	n := liveNotice(e, e.f.P18, start)
	if ev := e.svc.liveReminderEvent(n, p); ev.Body != localeText(t, "de", "live_reminder_body", vars{"title": liveTestTitle, "time": "20:15", "channel": liveTestChannel}) {
		t.Errorf("body = %q", ev.Body)
	}
	n.LeadMinutes = 0
	if ev := e.svc.liveReminderEvent(n, p); ev.Body != localeText(t, "de", "live_reminder_now", vars{"title": liveTestTitle, "time": "20:15", "channel": liveTestChannel}) {
		t.Errorf("at the start = %q", ev.Body)
	}
	n.StartedMinutes, n.Earlier = 4, true
	ev := e.svc.liveReminderEvent(n, p)
	if want := localeText(t, "de", "live_reminder_started", vars{"title": liveTestTitle, "time": "20:15", "channel": liveTestChannel, "minutes": 4}) +
		"\n\n" + localeText(t, "de", "live_reminder_earlier", nil); ev.Body != want {
		t.Errorf("late and earlier = %q, want %q", ev.Body, want)
	}
	hidden := e.svc.liveReminderEvent(n, systemqProfile(e, false))
	if strings.Contains(hidden.Subject+hidden.Body+hidden.Link, liveTestTitle) || strings.Contains(hidden.Subject+hidden.Body+hidden.Link, liveTestChannel) {
		t.Errorf("hidden event names the programme: %+v", hidden)
	}
}

// «Sendung verschoben» (Z-3) replaces its entry and makes it unread again (RD-25); «nicht mehr im
// Programm» is one entry with reason missing; neither goes to a channel. Without the right
// «Live-TV» the live entries are hidden and come back with it.
func TestLiveBellOnlyEntries(t *testing.T) {
	t.Parallel()
	e := newChanEnv(t)
	e.liveRight(t)
	e.enable(t, e.owner(), model.ChannelEmail, model.EventLiveReminder)
	ctx := context.Background()
	start := time.Date(2026, 11, 30, 20, 15, 0, 0, time.UTC)
	n := liveNotice(e, e.f.P18, start.Add(15*time.Minute))
	n.PreviousStart = start
	if err := e.svc.LiveScheduleMoved(ctx, n); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.MarkAllRead(ctx, e.f.P18); err != nil {
		t.Fatal(err)
	}
	n.PreviousStart, n.Start = n.Start, start.Add(30*time.Minute)
	if err := e.svc.LiveScheduleMoved(ctx, n); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.LiveReminderDropped(ctx, n); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.LiveReminderDropped(ctx, n); err != nil {
		t.Fatal(err)
	}
	list, total, unread, err := e.svc.Notifications(ctx, e.f.P18, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || unread != 2 {
		t.Fatalf("inbox %d/%d %+v", total, unread, list)
	}
	byKind := map[string]*model.NotificationLive{}
	for _, l := range list {
		byKind[l.Kind] = l.Live
	}
	if m := byKind[KindLiveScheduleMoved]; m == nil || !m.At.Equal(start.Add(30*time.Minute)) || !m.PreviousAt.Equal(start.Add(15*time.Minute)) || m.Reason != "moved" {
		t.Errorf("moved = %+v", m)
	}
	if d := byKind[KindLiveReminderDropped]; d == nil || d.Reason != "missing" || d.Title != liveTestTitle {
		t.Errorf("dropped = %+v", d)
	}
	if n := len(e.deliveries(t)); n != 0 {
		t.Errorf("%d deliveries for bell-only entries", n)
	}
	e.exec(t, `UPDATE profiles SET can_live_tv = 0 WHERE id = ?`, e.f.P18.ID)
	if _, total, _, err := e.svc.Notifications(ctx, e.f.P18, 0, 10); err != nil || total != 0 {
		t.Errorf("without the right: %d entries, %v", total, err)
	}
	e.exec(t, `UPDATE profiles SET can_live_tv = 1 WHERE id = ?`, e.f.P18.ID)
	e.exec(t, `UPDATE accounts SET can_live_tv = 0 WHERE id = ?`, e.f.Account.ID)
	if _, total, _, err := e.svc.Notifications(ctx, e.f.P18, 0, 10); err != nil || total != 0 {
		t.Errorf("without the account's right: %d entries, %v", total, err)
	}
	e.exec(t, `UPDATE accounts SET can_live_tv = 1 WHERE id = ?`, e.f.Account.ID)
	if _, total, _, err := e.svc.Notifications(ctx, e.f.P18, 0, 10); err != nil || total != 2 {
		t.Errorf("with the right again: %d entries, %v", total, err)
	}
}

// The switch liveTitles (SM-56): read only with a profile and the right; the primary profile sets
// it with a channel change, another profile only with the channel as stored (else 403), a session
// without a profile and a profile without the right get a validation error.
func TestLiveTitlesSwitch(t *testing.T) {
	t.Parallel()
	e := newChanEnv(t)
	ctx := context.Background()
	on, off := true, false
	if _, ok, err := e.svc.LiveTitles(ctx, e.owner()); err != nil || ok {
		t.Fatalf("without the right ok = %v, %v", ok, err)
	}
	var verr *model.ValidationError
	if _, err := e.svc.UpdateChannel(ctx, e.owner(), model.ChannelPush, model.ChannelSettingUpdate{Events: []string{}, LiveTitles: &on}); !errors.As(err, &verr) || verr.Fields[0].Code != "not_allowed" {
		t.Errorf("without the right: %v", err)
	}
	e.liveRight(t)
	if _, err := e.svc.UpdateChannel(ctx, session(e.f.Account, model.Profile{}), model.ChannelPush, model.ChannelSettingUpdate{Events: []string{}, LiveTitles: &on}); !errors.As(err, &verr) || verr.Fields[0].Code != "profile_required" {
		t.Errorf("without a profile: %v", err)
	}
	if _, err := e.svc.UpdateChannel(ctx, e.owner(), model.ChannelPush, model.ChannelSettingUpdate{Enabled: true, Events: []string{model.EventLiveReminder}, LiveTitles: &on}); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := e.svc.LiveTitles(ctx, e.owner()); err != nil || !ok || !got.Enabled || got.PINLocked {
		t.Errorf("owner = %+v %v %v", got, ok, err)
	}
	child := session(e.f.Account, e.f.P16)
	e.exec(t, `UPDATE profiles SET pin_hash = 'x' WHERE id = ?`, e.f.P16.ID)
	if _, err := e.svc.UpdateChannel(ctx, child, model.ChannelPush, model.ChannelSettingUpdate{Enabled: false, Events: []string{model.EventLiveReminder}, LiveTitles: &on}); !errors.Is(err, model.ErrPrimaryProfileRequired) {
		t.Errorf("another profile changing the channel: %v", err)
	}
	if _, err := e.svc.UpdateChannel(ctx, child, model.ChannelPush, model.ChannelSettingUpdate{Enabled: true, Events: []string{model.EventLiveReminder}, LiveTitles: &on}); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := e.svc.LiveTitles(ctx, child); err != nil || !ok || !got.Enabled || !got.PINLocked {
		t.Errorf("child = %+v %v %v", got, ok, err)
	}
	if _, err := e.svc.UpdateChannel(ctx, child, model.ChannelPush, model.ChannelSettingUpdate{Enabled: true, Events: []string{model.EventLiveReminder}, LiveTitles: &off}); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := e.svc.LiveTitles(ctx, e.owner()); !got.Enabled {
		t.Error("the child's switch changed the owner's")
	}
	if _, err := e.svc.UpdateChannel(ctx, child, model.ChannelPush, model.ChannelSettingUpdate{Enabled: true, Events: []string{model.EventLiveReminder}}); !errors.Is(err, model.ErrPrimaryProfileRequired) {
		t.Errorf("another profile without liveTitles: %v", err)
	}
}

// A failed or held import tells the administrators once per source and hour (event errors,
// source epg:<id>); the text names the source and the code, never an address.
func TestLiveEPGFailed(t *testing.T) {
	t.Parallel()
	e := newChanEnv(t)
	e.enable(t, e.owner(), model.ChannelEmail, model.EventErrors)
	ctx := context.Background()
	e.svc.LiveEPGFailed(ctx, 3, "Programm Test", "unreachable")
	e.svc.LiveEPGFailed(ctx, 3, "Programm Test", "unreachable")
	e.svc.LiveEPGFailed(ctx, 4, "Andere Quelle", "shrunk")
	d := e.wishDeliveries(t, model.EventErrors)
	if len(d) != 2 {
		t.Fatalf("deliveries = %+v", d)
	}
	if want := localeText(t, "de", "live_epg_failed_body", vars{"source": "Programm Test", "code": "unreachable"}); d[0].body != want {
		t.Errorf("failed body = %q, want %q", d[0].body, want)
	}
	if want := localeText(t, "de", "live_epg_held_body", vars{"source": "Andere Quelle", "code": "shrunk"}); d[1].body != want {
		t.Errorf("held body = %q, want %q", d[1].body, want)
	}
}

// systemqProfile is the profile row of P18 as LiveReminder reads it.
func systemqProfile(e *chanEnv, titles bool) systemq.NotifyLiveProfileRow {
	return systemq.NotifyLiveProfileRow{ID: e.f.P18.ID, AccountID: e.f.Account.ID, Language: "de", LiveNotifyTitles: boolInt(titles), HasRight: 1}
}

// The reports of the live reception (concept 28 stage 3, AK-L-099, E-28-32 (A)): an outage once per
// source and hour, also after 100 outages of the same source; «Dauersender zurückgestellt» once per
// channel and hour with the text of its cause; the report after the start once with the number.
// They go to the administrators through the event errors, name channel and source and never a
// programme, an address or a credential.
func TestLiveAlerts(t *testing.T) {
	t.Parallel()
	e := newChanEnv(t)
	e.enable(t, e.owner(), model.ChannelEmail, model.EventErrors)
	e.restart(false, WithLocation(time.UTC))
	ctx := context.Background()
	since := e.now.Add(-20 * time.Minute)
	for range 100 {
		e.svc.LiveOutage(ctx, 7, "Testsender A", 3, "Testquelle", since)
	}
	e.svc.LiveOutage(ctx, 8, "Testsender B", 3, "Testquelle", since) // the same source within the hour
	e.svc.LiveOutage(ctx, 9, "Testsender C", 4, "", since)
	d := e.wishDeliveries(t, model.EventErrors)
	if len(d) != 2 {
		t.Fatalf("outage deliveries = %+v, want one per source", d)
	}
	v := vars{"channel": "Testsender A", "source": "Testquelle", "time": "07:40"}
	if want := localeText(t, "de", "live_outage_body", v); d[0].body != want {
		t.Errorf("outage body = %q, want %q", d[0].body, want)
	}
	if want := localeText(t, "de", "live_outage_subject", v); d[0].subject != want || d[0].link != "/admin/live/diagnostics?channel=7" {
		t.Errorf("outage subject %q link %q", d[0].subject, d[0].link)
	}
	if want := localeText(t, "de", "live_outage_body_channel", vars{"channel": "Testsender C", "time": "07:40"}); d[1].body != want {
		t.Errorf("outage body without a source = %q, want %q", d[1].body, want)
	}
	e.now = e.now.Add(61 * time.Minute)
	e.svc.LiveOutage(ctx, 7, "Testsender A", 3, "Testquelle", since)
	if d := e.wishDeliveries(t, model.EventErrors); len(d) != 3 {
		t.Fatalf("after an hour: %d deliveries, want 3", len(d))
	}

	since = e.now.Add(-12 * time.Minute)
	e.svc.LiveDeferred(ctx, 7, "Testsender A", "yielded", since)
	e.svc.LiveDeferred(ctx, 7, "Testsender A", "capacity", since) // the same channel within the hour
	e.svc.LiveDeferred(ctx, 8, "Testsender B", "source_rejected", since)
	e.svc.LiveDeferred(ctx, 9, "Testsender C", "unheard_of", since)
	d = e.wishDeliveries(t, model.EventErrors)[3:]
	if len(d) != 3 {
		t.Fatalf("deferral deliveries = %+v, want one per channel", d)
	}
	for i, c := range []struct{ channel, key string }{{"Testsender A", "live_deferred_yielded"},
		{"Testsender B", "live_deferred_source_rejected"}, {"Testsender C", "live_deferred_capacity"}} {
		v := vars{"channel": c.channel, "time": "08:49"}
		if want := localeText(t, "de", c.key, v); d[i].body != want {
			t.Errorf("deferral %d body = %q, want %q", i, d[i].body, want)
		}
		if want := localeText(t, "de", "live_deferred_subject", v); d[i].subject != want || d[i].link != "/admin/live/streams" {
			t.Errorf("deferral %d subject %q link %q", i, d[i].subject, d[i].link)
		}
	}

	e.svc.LiveDeferredAtStart(ctx, 0)
	e.svc.LiveDeferredAtStart(ctx, 3)
	e.svc.LiveDeferredAtStart(ctx, 3)
	d = e.wishDeliveries(t, model.EventErrors)[6:]
	if len(d) != 1 {
		t.Fatalf("deliveries after the start = %+v, want one", d)
	}
	if want := localeText(t, "de", "live_deferred_start_body", vars{"count": 3}); d[0].body != want {
		t.Errorf("start body = %q, want %q", d[0].body, want)
	}
}
