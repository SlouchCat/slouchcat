package notify

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/logging"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/notify/push"
	"github.com/slouchcat/slouchcat/server/internal/store/systemq"
)

const (
	// pushTTL is how long a push service keeps a message for an offline browser; a test message
	// is only worth a minute.
	pushTTL     = 24 * time.Hour
	pushTestTTL = time.Minute
	maxError    = 500
	// testFailedDetail is the detail of a failed test message: any account may send one, so the
	// cause (the mail server's name and address, its answer) stays in the log.
	testFailedDetail = "The service refused the message or did not answer; the server log names the cause."
)

// Reasons a delivery is skipped instead of sent: the channel has nowhere to send. Not an error of
// the job; the delivery ends skipped with the reason.
var (
	errChannelOff    = errors.New("channel switched off")
	errNotConfigured = errors.New("channel not configured on the server")
	errNoRecipient   = errors.New("no recipient (not linked or no subscription)")
)

// sandboxReason is deliveries.last_error of a delivery that sandbox mode skipped (concept 29 8.1,
// ADR 0057): the history of the notifications names it like the other reasons.
const sandboxReason = "sandbox"

// RegisterTypes registers notify.deliver on r (concept 09, ADR 0017): an event type of the group
// delivery in the pool notify; main gives that pool a worker of its own, so a slow mail server
// never holds up scans.
func (s *Service) RegisterTypes(r *jobs.Registry) {
	r.Register(jobs.Type{Name: JobDeliver, Group: jobs.GroupDelivery, Pool: jobs.PoolNotify, Trigger: jobs.TriggerEvent, Priority: deliverPriority, Handler: s.deliver})
}

// deliver sends one delivery. A delivery that is no longer queued is done (the job may run twice),
// except a failed one whose job the admin queued again (Retry starts its attempts over, so this is
// its first): it is sent again. A channel without recipient ends skipped; an error is recorded and
// returned, so the queue retries it (5 attempts) and the delivery ends failed with the last
// attempt. A failed delivery raises no event errors (no loop). In sandbox mode a claimed delivery
// ends skipped with sandboxReason and the run is marked skipped (skipSandboxed); nothing is sent,
// also for the queued and failed rows of a copied database.
func (s *Service) deliver(ctx context.Context, j *jobs.Job) error {
	var p deliverPayload
	if err := json.Unmarshal(j.Payload, &p); err != nil || p.DeliveryID == 0 {
		return fmt.Errorf("notify.deliver payload: %w", errors.Join(err, errors.New("no delivery id")))
	}
	d, err := s.write.DeliveryGet(ctx, p.DeliveryID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // the account was deleted
	}
	if err != nil {
		return fmt.Errorf("load delivery %d: %w", p.DeliveryID, err)
	}
	if d.State == "failed" && j.Attempts == 1 {
		n, err := s.write.DeliveryRequeue(ctx, d.ID)
		if err != nil {
			return fmt.Errorf("queue delivery %d again: %w", d.ID, err)
		}
		if n == 1 {
			d.State = "queued"
		}
	}
	if d.State != "queued" {
		return nil
	}
	if n, err := s.write.DeliveryClaim(ctx, d.ID); err != nil || n == 0 {
		return err
	}
	if s.sandbox {
		return s.skipSandboxed(ctx, d.ID)
	}
	row, err := s.channelRow(ctx, d.AccountID, d.Channel)
	if err != nil {
		return err
	}
	m := message{Subject: d.Subject, Body: d.Body, Link: d.Link.String, Security: d.Event == model.EventDeviceLinked}
	if d.Channel == model.ChannelPush {
		m.pushed = &pushProgress{done: parsePushed(d.PushedTo.String)}
	}
	if d.Channel == model.ChannelEmail {
		// Best effort: a mail without lang is still a mail.
		if lang, err := s.write.DeliveryLanguage(ctx, d.ID); err == nil {
			m.Lang = lang
		}
	}
	if row.Enabled != 1 && !m.Security {
		// A switched-off channel stays quiet, except for the security message device_linked, which
		// goes to every channel the account set up (security review M-1 of concept 27 stage 1).
		err = errChannelOff
	} else {
		err = s.sendOn(ctx, d.AccountID, row, m, pushTTL)
	}
	if m.pushed != nil && m.pushed.changed {
		if perr := s.write.DeliveryPushed(context.WithoutCancel(ctx), systemq.DeliveryPushedParams{
			PushedTo: sql.NullString{String: m.pushed.json(), Valid: true}, ID: d.ID,
		}); perr != nil {
			err = errors.Join(err, fmt.Errorf("store push progress: %w", perr))
		}
	}
	switch {
	case err == nil:
		return s.write.DeliverySent(ctx, systemq.DeliverySentParams{Now: sql.NullInt64{Int64: s.now().UnixMilli(), Valid: true}, ID: d.ID})
	case errors.Is(err, model.ErrSandbox):
		// A second layer: in sandbox mode the early return after the claim skips the delivery
		// before anything is sent, so this case is normally unreachable. It stays for a sender that
		// refuses on its own (sendOn's guard, a sandboxed sender): never a failed attempt.
		return s.skipSandboxed(ctx, d.ID)
	case errors.Is(err, errChannelOff), errors.Is(err, errNotConfigured), errors.Is(err, errNoRecipient):
		return s.write.DeliverySkipped(ctx, systemq.DeliverySkippedParams{Reason: sql.NullString{String: err.Error(), Valid: true}, ID: d.ID})
	default:
		state := "queued"
		if j.Attempts >= j.MaxAttempts {
			state = "failed"
		}
		if ferr := s.write.DeliveryFailed(context.WithoutCancel(ctx), systemq.DeliveryFailedParams{
			State: state, LastError: sql.NullString{String: errorText(err), Valid: true}, ID: d.ID,
		}); ferr != nil {
			return errors.Join(err, ferr)
		}
		return err
	}
}

// skipSandboxed ends a claimed delivery skipped with sandboxReason and marks the run of the job
// skipped (sandbox mode): no retry and no failure, so a copied queue does not try again and again.
func (s *Service) skipSandboxed(ctx context.Context, id int64) error {
	if err := s.write.DeliverySkipped(ctx, systemq.DeliverySkippedParams{Reason: sql.NullString{String: sandboxReason, Valid: true}, ID: id}); err != nil {
		return fmt.Errorf("skip delivery %d in sandbox mode: %w", id, err)
	}
	jobs.Skip(ctx)
	return nil
}

// errorText is an error for deliveries.last_error and problem details: redacted like a log line
// and cut.
func errorText(err error) string {
	return truncate(logging.RedactString(err.Error()), maxError)
}

// sendOn sends m on one channel of an account: errNotConfigured when the server lacks the channel,
// errNoRecipient without a linked chat or a subscription, else the sender's error. Push goes to
// every subscription of the account; a subscription the push service no longer knows is deleted.
// m.pushed (deliveries) remembers the subscriptions that took the message, so a retry goes to the
// others only. A security message (device_linked) goes by e-mail to the account's own address,
// not to an address set for the channel, which a stolen session could have changed. In sandbox
// mode it sends nothing and returns model.ErrSandbox.
func (s *Service) sendOn(ctx context.Context, accountID int64, row systemq.AccountChannel, m message, ttl time.Duration) error {
	if s.sandbox {
		return model.ErrSandbox
	}
	srv := s.serverState(ctx)
	if !srv.available(row.Channel) {
		return errNotConfigured
	}
	cfg := parseConfig(row.Config)
	switch row.Channel {
	case model.ChannelEmail:
		to := cfg.Address
		if to == "" || m.Security {
			acc, err := s.write.NotifyAccount(ctx, accountID)
			if err != nil {
				return fmt.Errorf("account of the delivery: %w", err)
			}
			to = acc.Email
		}
		plain, html := emailBodies(m, srv.publicURL)
		return s.mailer.Mail(ctx, srv.smtp, to, m.Subject, plain, html)
	case model.ChannelTelegram:
		if cfg.ChatID == 0 {
			return errNoRecipient
		}
		return s.telegram.SendMessage(ctx, srv.token, cfg.ChatID, telegramText(m, srv.publicURL))
	case model.ChannelPush:
		return s.sendPush(ctx, accountID, m, srv.publicURL, ttl)
	}
	return errNotConfigured
}

func (s *Service) sendPush(ctx context.Context, accountID int64, m message, publicURL string, ttl time.Duration) error {
	subs, err := s.write.PushSubscriptionsByAccount(ctx, accountID)
	if err != nil {
		return fmt.Errorf("push subscriptions: %w", err)
	}
	if len(subs) == 0 {
		return errNoRecipient
	}
	vapid, err := s.vapid(ctx)
	if err != nil {
		return err
	}
	link := m.Link
	if abs := absolute(m.Link, publicURL); abs != "" {
		link = abs
	}
	if link == "" {
		link = "/"
	}
	payload := pushPayload(m.Subject, m.Body, link)
	var relayed []byte // the shorter payload of the push relay, made once when needed
	progress := m.pushed
	if progress == nil {
		progress = &pushProgress{}
	}
	sent, earlier := 0, len(progress.done)
	var errs, relayErrs []error
	for _, sub := range subs {
		if progress.done[sub.ID] {
			continue // took the message on an earlier attempt
		}
		relay := push.IsRelay(sub.Endpoint, s.relay)
		body := payload
		if relay {
			if relayed == nil {
				relayed = relayPayload(m.Subject, m.Body, link)
			}
			body = relayed
		}
		err := s.pusher.Push(ctx, vapid, push.Subscription{Endpoint: sub.Endpoint, P256dh: sub.P256dh, Auth: sub.Auth}, body, ttl)
		switch {
		case err == nil:
			sent++
			progress.add(sub.ID)
			if err := s.write.PushSubscriptionUsed(ctx, systemq.PushSubscriptionUsedParams{Now: sql.NullInt64{Int64: s.now().UnixMilli(), Valid: true}, ID: sub.ID}); err != nil {
				s.log.WarnContext(ctx, "mark push subscription used", "subscription_id", sub.ID, "err", err)
			}
		case errors.Is(err, push.ErrSubscriptionGone):
			s.log.InfoContext(ctx, "push subscription gone, deleted", "subscription_id", sub.ID, "account_id", accountID)
			if err := s.write.PushSubscriptionDeleteByID(ctx, sub.ID); err != nil {
				errs = append(errs, fmt.Errorf("delete push subscription: %w", err))
			}
		case relay:
			// The push relay answers 503 for every failure of its own (D-10): try this subscription
			// again, also when another one took the message (code review M-2 of stage 1).
			relayErrs = append(relayErrs, err)
		default:
			errs = append(errs, err)
		}
	}
	switch {
	case len(relayErrs) > 0:
		return errors.Join(append(relayErrs, errs...)...)
	case sent > 0 || earlier > 0:
		if len(errs) > 0 {
			s.log.WarnContext(ctx, "push reached only some subscriptions", "account_id", accountID, "sent", sent, "err", errors.Join(errs...))
		}
		return nil
	case len(errs) > 0:
		return errors.Join(errs...)
	default:
		return errNoRecipient // every subscription was gone
	}
}

// pushProgress is the set of push subscriptions a delivery reached (deliveries.pushed_to).
type pushProgress struct {
	done    map[int64]bool
	changed bool
}

func (p *pushProgress) add(id int64) {
	if p.done == nil {
		p.done = map[int64]bool{}
	}
	p.done[id], p.changed = true, true
}

func (p *pushProgress) json() string {
	ids := make([]int64, 0, len(p.done))
	for id := range p.done {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	raw, _ := json.Marshal(ids)
	return string(raw)
}

// parsePushed reads deliveries.pushed_to; empty or unreadable is none.
func parsePushed(raw string) map[int64]bool {
	var ids []int64
	_ = json.Unmarshal([]byte(raw), &ids)
	out := make(map[int64]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}

// Limits of a message to the push relay (concept 27 7.3, stage 0): at most relayMaxBody characters
// of body, a link of at most relayMaxURL bytes, and the JSON at most push.RelayMaxPayload bytes.
const (
	relayMaxBody = 350
	relayMaxURL  = 256
)

// pushPayload is the JSON a browser's service worker and the app read: {title, body, url}.
func pushPayload(title, body, link string) []byte {
	payload, _ := json.Marshal(struct {
		Title string `json:"title"`
		Body  string `json:"body"`
		URL   string `json:"url"`
	}{title, body, link})
	return payload
}

// relayPayload is pushPayload cut for the push relay: the body to relayMaxBody characters, a link
// longer than relayMaxURL bytes to its path (to "/" when the path is longer too), then body and, if
// that is not enough, title shortened character by character (with "…" like truncate) until the
// JSON has at most push.RelayMaxPayload bytes. The bytes count, not the characters: json.Marshal
// writes <, >, & and some others as six-byte escapes.
func relayPayload(title, body, link string) []byte {
	if len(link) > relayMaxURL {
		short := "/"
		if u, err := url.Parse(link); err == nil && u.EscapedPath() != "" && len(u.EscapedPath()) <= relayMaxURL {
			short = u.EscapedPath() // still a valid URL path (code review m-11)
		}
		link = short
	}
	body = truncate(body, relayMaxBody)
	payload := pushPayload(title, body, link)
	for _, field := range []*string{&body, &title} {
		for len(payload) > push.RelayMaxPayload && *field != "" {
			if n := utf8.RuneCountInString(*field); n > 1 {
				*field = truncate(*field, n-1)
			} else {
				*field = ""
			}
			payload = pushPayload(title, body, link)
		}
	}
	return payload
}

// TestChannel sends a test message on a channel of the session's account, right away and not
// through the queue; every call counts against the client's attempt limit (WithAttemptLimit), as
// any account may send it to an address it chose. Errors: model.ErrPrimaryProfileRequired
// (requireManager), model.ErrTooManyAttempts, model.ErrNotFound (unknown channel),
// model.ErrChannelUnavailable, model.ErrChannelDisabled (switched off, not linked or without
// subscription), *model.SendError with model.ErrSendFailed and a generic detail (the log has the
// cause, which may name the mail server). In sandbox mode model.ErrSandbox right after the
// authorisation (requireManager), before anything is counted or read.
func (s *Service) TestChannel(ctx context.Context, session model.Session, channel string) error {
	if err := requireManager(session); err != nil {
		return err
	}
	if s.sandbox {
		return model.ErrSandbox
	}
	if s.attempt != nil {
		if err := s.attempt(ctx); err != nil {
			return err
		}
	}
	row, err := s.channelRow(ctx, session.Account.ID, channel)
	if err != nil {
		return err
	}
	if !s.serverState(ctx).available(channel) {
		return model.ErrChannelUnavailable
	}
	if row.Enabled != 1 {
		return model.ErrChannelDisabled
	}
	lang := session.Profile.Language
	if lang == "" {
		acc, err := s.write.NotifyAccount(ctx, session.Account.ID)
		if err != nil {
			return fmt.Errorf("account: %w", err)
		}
		lang = acc.Language
	}
	m := message{Subject: text(lang, "test_subject"), Body: text(lang, "test_body", vars{"channel": text(lang, "channel_"+channel)}), Link: "/", Lang: lang}
	err = s.sendOn(ctx, session.Account.ID, row, m, pushTestTTL)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errNotConfigured):
		return model.ErrChannelUnavailable
	case errors.Is(err, errNoRecipient):
		return model.ErrChannelDisabled
	case ctx.Err() != nil:
		return ctx.Err()
	default:
		s.log.WarnContext(ctx, "test message failed", "channel", channel, "account_id", session.Account.ID, "err", err)
		return &model.SendError{Err: model.ErrSendFailed, Detail: testFailedDetail}
	}
}

// SendTestEmail sends a test mail through the configured server to to, or to the owner when empty
// (admin.EmailTester). A single recipient has to be a particular one, so it is the owner and not
// whichever administrator happens to sort first (ADR 0014). model.ErrEmailNotConfigured without a server; *model.SendError with
// model.ErrEmailSendFailed and a detail without secrets; model.ErrSandbox in sandbox mode, before
// anything is read.
func (s *Service) SendTestEmail(ctx context.Context, to string) error {
	if s.sandbox {
		return model.ErrSandbox
	}
	srv := s.serverState(ctx)
	if !srv.email {
		return model.ErrEmailNotConfigured
	}
	owner, err := s.write.NotifyOwner(ctx)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("owner account: %w", err)
	}
	lang := owner.Language
	if to = strings.TrimSpace(to); to == "" {
		to = owner.Email
	}
	if to == "" {
		return &model.SendError{Err: model.ErrEmailSendFailed, Detail: "no recipient"}
	}
	m := message{Subject: text(lang, "test_subject"), Body: text(lang, "test_body", vars{"channel": text(lang, "channel_email")}), Link: "/", Lang: lang}
	plain, html := emailBodies(m, srv.publicURL)
	if err := s.mailer.Mail(ctx, srv.smtp, to, m.Subject, plain, html); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		s.log.WarnContext(ctx, "test mail failed", "err", err)
		return &model.SendError{Err: model.ErrEmailSendFailed, Detail: errorText(err)}
	}
	return nil
}
