package notify

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/notify/push"
	"github.com/slouchcat/slouchcat/server/internal/notify/telegram"
	"github.com/slouchcat/slouchcat/server/internal/visibility"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// Guard tests of sandbox mode in notify (concept 29 8.1 and 8.4, ADR 0057): with the switch on no
// e-mail, push or Telegram message reaches the fake senders, a delivery ends skipped with the reason
// and its job run skipped; with the switch off the same call reaches them.

// restart builds the service of e again with the switch and extra options on the same database,
// queue, settings and fake senders, as a server that starts on a copy.
func (e *chanEnv) restart(sandbox bool, opts ...Option) {
	clock := func() time.Time { return e.now }
	e.svc = New(e.f.DB, visibility.New(e.f.DB, vistest.Logger()), vistest.Logger(), append([]Option{WithClock(clock), WithQueue(e.queue),
		WithSenders(Senders{Email: e.mailer, Push: e.pusher, Telegram: e.tg}), WithSandbox(sandbox)}, opts...)...)
	e.svc.SetConfig(e.cfg)
}

// drainRecorded is drain with the job's report: a run the handler marked skipped (jobs.Skip) is
// marked so in the queue, like the worker does. It returns the number of runs.
func (e *chanEnv) drainRecorded(t *testing.T) int {
	t.Helper()
	n := 0
	for {
		j, err := e.queue.Claim(context.Background(), "test", []string{JobDeliver})
		if err != nil {
			t.Fatal(err)
		}
		if j == nil {
			return n
		}
		n++
		rec := &jobs.Recorder{}
		ctx := jobs.WithRecorder(context.Background(), rec)
		if err := e.svc.deliver(ctx, j); err != nil {
			if ferr := e.queue.Fail(ctx, "test", j, err); ferr != nil {
				t.Fatal(ferr)
			}
			continue
		}
		if rec.Skipped {
			if err := e.queue.MarkSkipped(ctx, "test", j.ID); err != nil {
				t.Fatal(err)
			}
		}
		if err := e.queue.Complete(ctx, "test", j.ID); err != nil {
			t.Fatal(err)
		}
	}
}

// sentAnything is the number of calls that reached the fake senders.
func (e *chanEnv) sentAnything() int {
	e.tg.mu.Lock()
	polls := len(e.tg.offsets)
	e.tg.mu.Unlock()
	return len(e.mailer.sent()) + len(e.pusher.sent()) + len(e.tg.sent()) + polls
}

// assertSandboxSkipped checks that every delivery ended skipped with the reason, every run of
// notify.deliver was marked skipped and done, and no call reached a fake sender.
func (e *chanEnv) assertSandboxSkipped(t *testing.T, wantDeliveries int) {
	t.Helper()
	d := e.deliveries(t)
	if len(d) != wantDeliveries {
		t.Fatalf("deliveries = %+v, want %d", d, wantDeliveries)
	}
	for _, row := range d {
		if row.state != "skipped" || row.lastError.String != sandboxReason {
			t.Errorf("delivery %+v, want skipped with %q", row, sandboxReason)
		}
	}
	if n := e.sentAnything(); n != 0 {
		t.Errorf("%d calls reached the fake senders: mails %v, pushes %v, telegram %v", n, e.mailer.sent(), e.pusher.sent(), e.tg.sent())
	}
	if n := e.count(t, `SELECT count(*) FROM jobs WHERE type = ? AND NOT (state = 'done' AND skipped = 1)`, JobDeliver); n != 0 {
		t.Errorf("%d notify.deliver jobs not done and skipped", n)
	}
}

// Every channel and the events «invitation accepted», «device linked», «live reminder» (concept 28
// stage 2), the live reports «outage» and «zurückgestellt» (stage 3), «Speicher» (stage 4) and the
// messages of the recordings (stage 5): in
// sandbox mode the delivery ends skipped with the reason and nothing is sent; with the switch off
// the fake is called.
func TestSandboxDeliveriesSkipped(t *testing.T) {
	t.Parallel()
	channels := []struct {
		name  string
		setup func(t *testing.T, e *chanEnv)
		sent  func(e *chanEnv) int
	}{
		{"email", func(t *testing.T, e *chanEnv) {
			e.enable(t, e.owner(), model.ChannelEmail, model.EventInvitations, model.EventLiveReminder, model.EventErrors,
				model.EventLiveRecordingDone, model.EventLiveRecordingFailed)
		}, func(e *chanEnv) int { return len(e.mailer.sent()) }},
		{"push", func(t *testing.T, e *chanEnv) {
			e.enable(t, e.owner(), model.ChannelPush, model.EventInvitations, model.EventLiveReminder, model.EventErrors,
				model.EventLiveRecordingDone, model.EventLiveRecordingFailed)
			e.subscribe(t, e.owner(), "https://push.example.test/owner")
		}, func(e *chanEnv) int { return len(e.pusher.sent()) }},
		{"push relay", func(t *testing.T, e *chanEnv) {
			e.enable(t, e.owner(), model.ChannelPush, model.EventInvitations, model.EventLiveReminder, model.EventErrors,
				model.EventLiveRecordingDone, model.EventLiveRecordingFailed)
			e.subscribe(t, e.owner(), push.DefaultRelayOrigin+"/v1/push/1.phone")
		}, func(e *chanEnv) int { return len(e.pusher.sent()) }},
		{"telegram", func(t *testing.T, e *chanEnv) {
			e.cfg.set(func(c *fakeConfig) { c.token = testBotToken })
			e.enable(t, e.owner(), model.ChannelTelegram, model.EventInvitations, model.EventLiveReminder, model.EventErrors,
				model.EventLiveRecordingDone, model.EventLiveRecordingFailed)
			e.linkChat(t, e.f.Account.ID, 4242)
		}, func(e *chanEnv) int { return len(e.tg.sent()) }},
	}
	events := []struct {
		name string
		emit func(e *chanEnv) error
	}{
		{"invitation accepted", func(e *chanEnv) error {
			return e.svc.InvitationAccepted(context.Background(), e.f.Account.ID, "gast@example.test")
		}},
		{"device linked", func(e *chanEnv) error {
			return e.svc.DeviceLinked(context.Background(), e.f.Account.ID, "tv", "Wohnzimmer", "Android TV 14", e.now)
		}},
		// A live TV reminder (concept 28 stage 2): its bell entry is written in sandbox mode too.
		{"live reminder", func(e *chanEnv) error {
			if err := e.svc.LiveReminder(context.Background(), liveNotice(e, e.f.P18, e.now.Add(time.Hour))); err != nil {
				return err
			}
			var n int
			if err := e.f.DB.Read.QueryRow(`SELECT count(*) FROM notifications WHERE kind = 'live_reminder'`).Scan(&n); err != nil || n != 1 {
				return fmt.Errorf("%d bell entries of the reminder: %w", n, err)
			}
			return nil
		}},
		// The reports of the live reception to the administrators (concept 28 stage 3, E-28-32 (A)).
		{"live outage", func(e *chanEnv) error {
			e.svc.LiveOutage(context.Background(), 7, "Testsender A", 3, "Testquelle", e.now.Add(-11*time.Minute))
			return nil
		}},
		{"live deferred", func(e *chanEnv) error {
			e.svc.LiveDeferred(context.Background(), 7, "Testsender A", "yielded", e.now.Add(-11*time.Minute))
			e.svc.LiveDeferredAtStart(context.Background(), 2)
			return nil
		}},
		// The report «Speicher» of the location «Timeshift» (concept 28 stage 4, 04 10.2).
		{"live storage", func(e *chanEnv) error {
			e.svc.LiveStorageProblem(context.Background(), model.LiveStorageRoleTimeshift, model.LiveStorageFull, 1_000_000_000,
				5_000_000_000, e.now.Add(-time.Minute))
			return nil
		}},
		// The messages of the recordings (concept 28 stage 5, 11 11): «Aufnahme fertig» of a profile and
		// «Kontingent voll» to the primary profile, each with its bell entry also in sandbox mode; the
		// outage of the channel of a recording and the report «Speicher» of the location «Aufnahmen».
		{"live recording done", func(e *chanEnv) error {
			return e.svc.LiveRecording(context.Background(), recNote(e, dvr.NoteDone, e.f.P18, ""))
		}},
		{"live quota primary", func(e *chanEnv) error {
			if err := e.svc.LiveRecording(context.Background(), recNote(e, dvr.NoteQuotaRejected, e.f.P16, dvr.FailQuotaFull)); err != nil {
				return err
			}
			var n int
			if err := e.f.DB.Read.QueryRow(`SELECT count(*) FROM notifications WHERE kind = 'live_quota_rejected_profile'`).Scan(&n); err != nil || n != 1 {
				return fmt.Errorf("%d bell entries of the primary profile: %w", n, err)
			}
			return nil
		}},
		{"live recording outage", func(e *chanEnv) error {
			e.svc.LiveRecordingOutage(context.Background(), 7, e.now.Add(-11*time.Minute))
			return nil
		}},
		{"live storage recordings", func(e *chanEnv) error {
			e.svc.LiveStorageProblem(context.Background(), model.LiveStorageRoleRecordings, model.LiveStorageMissing, 0,
				20_000_000_000, e.now.Add(-time.Minute))
			return nil
		}},
	}
	for _, ch := range channels {
		for _, ev := range events {
			for _, sandbox := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/sandbox=%v", ch.name, ev.name, sandbox), func(t *testing.T) {
					t.Parallel()
					e := newChanEnv(t)
					ch.setup(t, e)
					e.restart(sandbox)
					if err := ev.emit(e); err != nil {
						t.Fatal(err)
					}
					n := len(e.deliveries(t))
					if n == 0 {
						t.Fatal("the event queued no delivery")
					}
					e.drainRecorded(t)
					if sandbox {
						e.assertSandboxSkipped(t, n)
						return
					}
					if ch.sent(e) == 0 {
						t.Errorf("switch off: the %s fake was not called; deliveries %+v", ch.name, e.deliveries(t))
					}
				})
			}
		}
	}
}

// The copied queue: a delivery queued before the start, one between two attempts and one that
// failed for good and whose job the admin queues again all end skipped in sandbox mode; with the
// switch off all three are sent.
func TestSandboxCopiedQueueSkipped(t *testing.T) {
	t.Parallel()
	for _, sandbox := range []bool{false, true} {
		t.Run(fmt.Sprintf("sandbox=%v", sandbox), func(t *testing.T) {
			t.Parallel()
			e := newChanEnv(t)
			ctx := context.Background()
			e.enable(t, e.owner(), model.ChannelEmail, model.EventInvitations)
			e.mailer.fail(errFake)
			// Failed for good.
			if err := e.svc.InvitationAccepted(ctx, e.f.Account.ID, "eins@example.test"); err != nil {
				t.Fatal(err)
			}
			for range 10 {
				e.drain(t)
				e.now = e.now.Add(10 * time.Minute)
			}
			// Failed once, waiting for the next attempt.
			if err := e.svc.InvitationAccepted(ctx, e.f.Account.ID, "zwei@example.test"); err != nil {
				t.Fatal(err)
			}
			e.drain(t)
			// Queued, never run.
			if err := e.svc.InvitationAccepted(ctx, e.f.Account.ID, "drei@example.test"); err != nil {
				t.Fatal(err)
			}
			d := e.deliveries(t)
			if len(d) != 3 || d[0].state != "failed" || d[1].state != "queued" || d[1].attempts != 1 || d[2].state != "queued" || d[2].attempts != 0 {
				t.Fatalf("before the start: %+v", d)
			}
			e.mailer.fail(nil) // from here every call of the fake is recorded
			e.restart(sandbox)
			var jobID int64
			if err := e.f.DB.Read.QueryRow(`SELECT id FROM jobs WHERE type = ? AND state = 'failed'`, JobDeliver).Scan(&jobID); err != nil {
				t.Fatal(err)
			}
			if _, err := e.queue.Retry(ctx, jobID); err != nil {
				t.Fatal(err)
			}
			e.now = e.now.Add(10 * time.Minute) // past the backoff of the second
			if n := e.drainRecorded(t); n != 3 {
				t.Errorf("ran %d jobs, want 3", n)
			}
			if sandbox {
				e.assertSandboxSkipped(t, 3)
				return
			}
			if d := e.deliveries(t); len(e.mailer.sent()) != 3 || d[0].state != "sent" || d[1].state != "sent" || d[2].state != "sent" {
				t.Errorf("switch off: mails %d, deliveries %+v", len(e.mailer.sent()), d)
			}
		})
	}
}

// A push subscription the service would report gone is kept in sandbox mode: the refusal is no
// answer of the push service. With the switch off it is deleted.
func TestSandboxPushKeepsSubscriptions(t *testing.T) {
	t.Parallel()
	for _, sandbox := range []bool{false, true} {
		t.Run(fmt.Sprintf("sandbox=%v", sandbox), func(t *testing.T) {
			t.Parallel()
			e := newChanEnv(t)
			e.enable(t, e.owner(), model.ChannelPush, model.EventInvitations)
			e.subscribe(t, e.owner(), "https://push.example.test/gone")
			e.pusher.errs["https://push.example.test/gone"] = fmt.Errorf("push: %w", push.ErrSubscriptionGone)
			e.restart(sandbox)
			if err := e.svc.InvitationAccepted(context.Background(), e.f.Account.ID, "gast@example.test"); err != nil {
				t.Fatal(err)
			}
			e.drainRecorded(t)
			want := 0
			if sandbox {
				want = 1
				e.assertSandboxSkipped(t, 1)
			}
			if n := e.count(t, `SELECT count(*) FROM push_subscriptions`); n != want {
				t.Errorf("subscriptions = %d, want %d", n, want)
			}
		})
	}
}

// Test messages are refused at the top: model.ErrSandbox, no fake call, and the attempt limit is
// not asked. With the switch off every channel and the test mail reach the fakes.
func TestSandboxTestMessagesRefused(t *testing.T) {
	t.Parallel()
	for _, sandbox := range []bool{false, true} {
		t.Run(fmt.Sprintf("sandbox=%v", sandbox), func(t *testing.T) {
			t.Parallel()
			e := newChanEnv(t)
			ctx := context.Background()
			e.cfg.set(func(c *fakeConfig) { c.token = testBotToken })
			e.enable(t, e.owner(), model.ChannelEmail)
			e.enable(t, e.owner(), model.ChannelPush)
			e.subscribe(t, e.owner(), "https://push.example.test/owner")
			e.enable(t, e.owner(), model.ChannelTelegram)
			e.linkChat(t, e.f.Account.ID, 4242)
			limited := 0
			e.restart(sandbox, WithAttemptLimit(func(context.Context) error {
				limited++
				return nil
			}))
			for _, channel := range []string{model.ChannelEmail, model.ChannelPush, model.ChannelTelegram} {
				err := e.svc.TestChannel(ctx, e.owner(), channel)
				if sandbox != errors.Is(err, model.ErrSandbox) || (!sandbox && err != nil) {
					t.Errorf("TestChannel %s: %v", channel, err)
				}
			}
			err := e.svc.SendTestEmail(ctx, "")
			if sandbox != errors.Is(err, model.ErrSandbox) || (!sandbox && err != nil) {
				t.Errorf("SendTestEmail: %v", err)
			}
			if sandbox {
				if n := e.sentAnything(); n != 0 || limited != 0 {
					t.Errorf("sandbox: %d sender calls, attempt limit asked %d times", n, limited)
				}
				return
			}
			if len(e.mailer.sent()) != 2 || len(e.pusher.sent()) != 1 || len(e.tg.sent()) != 1 || limited != 3 {
				t.Errorf("switch off: mails %d, pushes %d, telegram %d, attempt limit %d", len(e.mailer.sent()), len(e.pusher.sent()), len(e.tg.sent()), limited)
			}
		})
	}
}

// Authorisation comes first (review C-6): a profile other than the primary one gets
// model.ErrPrimaryProfileRequired for the test message and the Telegram link in sandbox mode too,
// and the attempt limit is not asked; the primary profile gets model.ErrSandbox.
func TestSandboxNonManagerKeepsItsError(t *testing.T) {
	t.Parallel()
	e := newChanEnv(t)
	ctx := context.Background()
	e.cfg.set(func(c *fakeConfig) { c.token = testBotToken })
	limited := 0
	e.restart(true, WithAttemptLimit(func(context.Context) error {
		limited++
		return nil
	}))
	child := session(e.f.Account, e.f.P6)
	if err := e.svc.TestChannel(ctx, child, model.ChannelEmail); !errors.Is(err, model.ErrPrimaryProfileRequired) {
		t.Errorf("TestChannel by a child profile: %v, want ErrPrimaryProfileRequired", err)
	}
	if _, err := e.svc.CreateTelegramLink(ctx, child); !errors.Is(err, model.ErrPrimaryProfileRequired) {
		t.Errorf("CreateTelegramLink by a child profile: %v, want ErrPrimaryProfileRequired", err)
	}
	if err := e.svc.TestChannel(ctx, e.owner(), model.ChannelEmail); !errors.Is(err, model.ErrSandbox) {
		t.Errorf("TestChannel by the primary profile: %v, want ErrSandbox", err)
	}
	if _, err := e.svc.CreateTelegramLink(ctx, e.owner()); !errors.Is(err, model.ErrSandbox) {
		t.Errorf("CreateTelegramLink by the primary profile: %v, want ErrSandbox", err)
	}
	if limited != 0 || e.sentAnything() != 0 {
		t.Errorf("attempt limit asked %d times, %d sender calls; want none", limited, e.sentAnything())
	}
	if n := e.count(t, `SELECT count(*) FROM telegram_links`); n != 0 {
		t.Errorf("%d link codes stored", n)
	}
}

// Telegram: with an open code and a token one poll round does not ask the bot, links nothing and
// confirms nothing; expired codes are still dropped; a new code is refused; the token check GetMe
// still reaches Telegram. With the switch off the round links the chat.
func TestSandboxTelegramNoPollNoLink(t *testing.T) {
	t.Parallel()
	for _, sandbox := range []bool{false, true} {
		t.Run(fmt.Sprintf("sandbox=%v", sandbox), func(t *testing.T) {
			t.Parallel()
			e := newChanEnv(t)
			ctx := context.Background()
			e.cfg.set(func(c *fakeConfig) { c.token = testBotToken })
			link, err := e.svc.CreateTelegramLink(ctx, e.owner()) // issued before the start, as in a copy
			if err != nil {
				t.Fatal(err)
			}
			e.tg.updates = []telegram.Update{{UpdateID: 1, Message: &telegram.Message{Text: "/start " + link.Telegram.LinkCode, Chat: telegram.Chat{ID: 4242, Type: "private"}}}}
			e.restart(sandbox)
			if err := e.svc.pollTelegramLinks(ctx); err != nil {
				t.Fatal(err)
			}
			list, err := e.svc.Channels(ctx, e.owner())
			if err != nil {
				t.Fatal(err)
			}
			linked := list[2].Telegram.Linked
			if !sandbox {
				if !linked || len(e.tg.offsets) != 1 || len(e.tg.sent()) != 1 {
					t.Errorf("switch off: linked %v, polls %v, messages %v", linked, e.tg.offsets, e.tg.sent())
				}
				return
			}
			if linked || e.sentAnything() != 0 {
				t.Errorf("sandbox: linked %v, polls %v, messages %v", linked, e.tg.offsets, e.tg.sent())
			}
			if err := e.svc.linkChat(ctx, testBotToken, link.Telegram.LinkCode, 4242); !errors.Is(err, model.ErrSandbox) {
				t.Errorf("linkChat: %v, want ErrSandbox", err)
			}
			if _, err := e.svc.CreateTelegramLink(ctx, e.owner()); !errors.Is(err, model.ErrSandbox) {
				t.Errorf("CreateTelegramLink: %v, want ErrSandbox", err)
			}
			e.tg.mu.Lock()
			before := e.tg.me
			e.tg.mu.Unlock()
			if name, err := e.svc.GetMe(ctx, testBotToken); err != nil || name != "slouchcat_bot" {
				t.Errorf("GetMe: %q, %v", name, err)
			}
			e.tg.mu.Lock()
			after := e.tg.me
			e.tg.mu.Unlock()
			if after != before+1 {
				t.Errorf("GetMe reached the fake %d times, want 1", after-before)
			}
			// Expired codes are local: still dropped, still without asking the bot.
			e.now = e.now.Add(16 * time.Minute)
			if err := e.svc.pollTelegramLinks(ctx); err != nil {
				t.Fatal(err)
			}
			if n := e.count(t, `SELECT count(*) FROM telegram_links`); n != 0 || e.sentAnything() != 0 {
				t.Errorf("links left %d, sender calls %d", n, e.sentAnything())
			}
		})
	}
}

// The second layer: in sandbox mode the senders the service ends up with refuse every send and
// poll without calling the sender behind them, whatever the order of the options and also for the
// production senders; GetMe passes through. With the switch off the fakes are called.
func TestSandboxSendersRefuse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	call := func(s *Service) []error {
		_, uerr := s.telegram.GetUpdates(ctx, testBotToken, 0)
		return []error{
			s.mailer.Mail(ctx, model.SMTPConfig{Host: "127.0.0.1", Port: 1}, "a@example.test", "s", "t", ""),
			s.pusher.Push(ctx, push.VAPID{}, push.Subscription{Endpoint: "https://push.example.test/x"}, []byte("{}"), time.Minute),
			s.telegram.SendMessage(ctx, testBotToken, 1, "x"),
			uerr,
		}
	}
	for _, tc := range []struct {
		name    string
		sandbox bool
		first   bool // WithSandbox before WithSenders
	}{{"off", false, false}, {"sandbox after senders", true, false}, {"sandbox before senders", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := newChanEnv(t)
			senders := WithSenders(Senders{Email: e.mailer, Push: e.pusher, Telegram: e.tg})
			opts := []Option{senders, WithSandbox(tc.sandbox)}
			if tc.first {
				opts = []Option{WithSandbox(tc.sandbox), senders}
			}
			s := New(e.f.DB, visibility.New(e.f.DB, vistest.Logger()), vistest.Logger(), opts...)
			for i, err := range call(s) {
				if tc.sandbox != errors.Is(err, model.ErrSandbox) {
					t.Errorf("call %d: %v", i, err)
				}
			}
			if name, err := s.telegram.GetMe(ctx, testBotToken); err != nil || name != "slouchcat_bot" || e.tg.me != 1 {
				t.Errorf("GetMe: %q, %v, %d calls", name, err, e.tg.me)
			}
			want := 0
			if !tc.sandbox {
				want = 4
			}
			if n := e.sentAnything(); n != want {
				t.Errorf("sender calls = %d, want %d", n, want)
			}
		})
	}
	t.Run("production senders", func(t *testing.T) {
		t.Parallel()
		e := newChanEnv(t)
		s := New(e.f.DB, visibility.New(e.f.DB, vistest.Logger()), vistest.Logger(), WithSandbox(true))
		for i, err := range call(s) {
			if !errors.Is(err, model.ErrSandbox) {
				t.Errorf("call %d: %v", i, err)
			}
		}
		if tg, ok := s.telegram.(sandboxTelegram); !ok {
			t.Errorf("telegram sender %T, want sandboxTelegram", s.telegram)
		} else if _, ok := tg.inner.(*telegram.Client); !ok {
			t.Errorf("GetMe goes to %T, want the Telegram client", tg.inner)
		}
	})
}
