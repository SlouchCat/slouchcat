package notify

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/systemq"
)

// The channels in the order of the settings and the event types (contract enums Channel and
// EventType).
var (
	channelNames = []string{model.ChannelEmail, model.ChannelPush, model.ChannelTelegram}
	eventNames   = []string{model.EventNewContent, model.EventErrors, model.EventInvitations, model.EventAnnouncements,
		model.EventWishAvailable, model.EventWishStatus, model.EventWishReview, model.EventLiveReminder,
		model.EventLiveRecordingDone, model.EventLiveRecordingFailed}
)

const maxEmailLen = 254

// channelConfig is account_channels.config: the recipient of the e-mail channel (empty = the
// account's e-mail) and the linked Telegram chat. Neither is a secret.
type channelConfig struct {
	Address string `json:"address,omitempty"`
	ChatID  int64  `json:"chat_id,omitempty"`
}

func parseConfig(raw string) channelConfig {
	var c channelConfig
	_ = json.Unmarshal([]byte(raw), &c) // the column is checked JSON; unknown fields are ignored
	return c
}

func (c channelConfig) json() string {
	b, _ := json.Marshal(c)
	return string(b)
}

func parseEvents(raw string) []string {
	var out []string
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

// EnsureDefaults creates the three channel rows of a new account with the defaults of plan 5.2:
// e-mail on with announcements for a guest, everything off for the main account (with new content,
// errors, invitations and announcements chosen); every account chooses wish available, an
// administrator also wish review (concept 25 F-14). Existing rows stay. auth calls it after CreateOwner
// and AcceptInvitation.
func (s *Service) EnsureDefaults(ctx context.Context, accountID int64) error {
	if err := s.write.ChannelEnsureDefaults(ctx, systemq.ChannelEnsureDefaultsParams{Now: s.now().UnixMilli(), AccountID: accountID}); err != nil {
		return fmt.Errorf("default channels of account %d: %w", accountID, err)
	}
	return nil
}

// channelRows returns the three channel rows of an account, creating missing ones with the
// defaults first (an account of an older fixture or whose creation hook failed).
func (s *Service) channelRows(ctx context.Context, accountID int64) ([]systemq.AccountChannel, error) {
	rows, err := s.read.ChannelsByAccount(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("channels: %w", err)
	}
	if len(rows) == len(channelNames) {
		return rows, nil
	}
	if err := s.EnsureDefaults(ctx, accountID); err != nil {
		return nil, err
	}
	rows, err = s.read.ChannelsByAccount(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("channels: %w", err)
	}
	return rows, nil
}

// channelRow returns one channel row of an account (model.ErrNotFound for an unknown channel).
func (s *Service) channelRow(ctx context.Context, accountID int64, channel string) (systemq.AccountChannel, error) {
	if !slices.Contains(channelNames, channel) {
		return systemq.AccountChannel{}, model.ErrNotFound
	}
	rows, err := s.channelRows(ctx, accountID)
	if err != nil {
		return systemq.AccountChannel{}, err
	}
	for _, r := range rows {
		if r.Channel == channel {
			return r, nil
		}
	}
	return systemq.AccountChannel{}, model.ErrNotFound
}

// requireManager lets a session change the channels of its account when it has no active profile
// or the account's primary profile (ADR 0005): the channels belong to the account and carry the
// messages of every profile, so another profile may read them but not reroute them
// (model.ErrPrimaryProfileRequired).
func requireManager(session model.Session) error {
	if session.HasProfile() && !session.IsPrimary() {
		return model.ErrPrimaryProfileRequired
	}
	return nil
}

// Channels returns the e-mail, push and Telegram channels of the session's account, in this order.
func (s *Service) Channels(ctx context.Context, session model.Session) ([]model.ChannelSetting, error) {
	rows, err := s.channelRows(ctx, session.Account.ID)
	if err != nil {
		return nil, err
	}
	srv := s.serverState(ctx)
	out := make([]model.ChannelSetting, 0, len(rows))
	for _, r := range rows {
		c, err := s.setting(ctx, session, r, srv)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// setting builds one channel of the account with its part: the recipient, the Telegram link or
// the push subscriptions.
func (s *Service) setting(ctx context.Context, session model.Session, r systemq.AccountChannel, srv server) (model.ChannelSetting, error) {
	cfg := parseConfig(r.Config)
	c := model.ChannelSetting{Channel: r.Channel, Enabled: r.Enabled == 1, Events: parseEvents(r.Events), Available: srv.available(r.Channel)}
	if c.Events == nil {
		c.Events = []string{}
	}
	switch r.Channel {
	case model.ChannelEmail:
		address := cfg.Address
		if address == "" {
			address = session.Account.Email
		}
		c.Email = &model.EmailChannel{Address: address}
	case model.ChannelTelegram:
		t := &model.TelegramChannel{Linked: cfg.ChatID != 0}
		if cfg.ChatID != 0 {
			t.ChatID = strconv.FormatInt(cfg.ChatID, 10)
		}
		link, err := s.read.TelegramLinkGet(ctx, session.Account.ID)
		switch {
		case err == nil && link.ExpiresAt > s.now().UnixMilli():
			t.LinkCode = link.Code
			at := time.UnixMilli(link.ExpiresAt).UTC()
			t.LinkExpiresAt = &at
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			return model.ChannelSetting{}, fmt.Errorf("telegram link: %w", err)
		}
		if srv.token != "" {
			t.BotUsername = s.botUsername(ctx, srv.token)
		}
		c.Telegram = t
	case model.ChannelPush:
		subs, err := s.pushSubscriptions(ctx, session)
		if err != nil {
			return model.ChannelSetting{}, err
		}
		c.Push = &model.PushChannel{Subscriptions: subs}
	}
	return c, nil
}

// UpdateChannel switches a channel of the session's account and stores its events and, for
// e-mail, the recipient (nil or the account's own address = the account's e-mail, also after it
// changes). Errors: model.ErrPrimaryProfileRequired
// (requireManager), model.ErrNotFound (unknown channel), *model.ValidationError (unknown event,
// invalid address), model.ErrEventNotAllowed (errors or wish_review on a guest account),
// model.ErrChannelUnavailable (switching on a channel the server lacks; switching off is always
// allowed).
//
// upd.LiveTitles is the switch of the active profile for titles in reminders (concept 28 stage 2,
// SM-56; nil = unchanged): a profile that is not the primary one may send it only with the channel
// as stored (updateLiveTitles); without an active profile it is a *model.ValidationError
// (liveTitles profile_required), without the right «Live-TV» too (not_allowed).
func (s *Service) UpdateChannel(ctx context.Context, session model.Session, channel string, upd model.ChannelSettingUpdate) (model.ChannelSetting, error) {
	if upd.LiveTitles != nil && session.HasProfile() && !session.IsPrimary() {
		return s.updateLiveTitles(ctx, session, channel, upd)
	}
	if err := requireManager(session); err != nil {
		return model.ChannelSetting{}, err
	}
	if !slices.Contains(channelNames, channel) {
		return model.ChannelSetting{}, model.ErrNotFound
	}
	var verr *model.ValidationError
	events := make([]string, 0, len(upd.Events))
	for _, e := range upd.Events {
		switch {
		case !slices.Contains(eventNames, e):
			verr = verr.Add("events", "invalid_value")
		case !slices.Contains(events, e):
			events = append(events, e)
		}
	}
	var address string
	if channel == model.ChannelEmail && upd.EmailAddress != nil {
		address = strings.ToLower(strings.TrimSpace(*upd.EmailAddress))
		if !validAddress(address) {
			verr = verr.Add("email.address", "invalid_email")
		}
	}
	if upd.LiveTitles != nil {
		if err := s.liveTitlesAllowed(ctx, session); err != nil {
			return model.ChannelSetting{}, err
		}
	}
	if verr != nil {
		return model.ChannelSetting{}, verr
	}
	if (slices.Contains(events, model.EventErrors) || slices.Contains(events, model.EventWishReview)) && !session.IsAdmin() {
		return model.ChannelSetting{}, model.ErrEventNotAllowed
	}
	srv := s.serverState(ctx)
	if upd.Enabled && !srv.available(channel) {
		return model.ChannelSetting{}, model.ErrChannelUnavailable
	}
	row, err := s.channelRow(ctx, session.Account.ID, channel)
	if err != nil {
		return model.ChannelSetting{}, err
	}
	cfg := parseConfig(row.Config)
	if channel == model.ChannelEmail {
		// The account's own address is stored as "the account's e-mail", so the channel follows a
		// later change of it.
		if strings.EqualFold(address, session.Account.Email) {
			address = ""
		}
		cfg.Address = address
	}
	slices.SortFunc(events, func(a, b string) int { return slices.Index(eventNames, a) - slices.Index(eventNames, b) })
	raw, _ := json.Marshal(events)
	row.Enabled, row.Events, row.Config = boolInt(upd.Enabled), string(raw), cfg.json()
	if err := s.write.ChannelUpsert(ctx, systemq.ChannelUpsertParams{
		AccountID: row.AccountID, Channel: row.Channel, Enabled: row.Enabled, Events: row.Events, Config: row.Config,
		Now: s.now().UnixMilli(),
	}); err != nil {
		return model.ChannelSetting{}, fmt.Errorf("store channel: %w", err)
	}
	if upd.LiveTitles != nil {
		if err := s.storeLiveTitles(ctx, session, *upd.LiveTitles); err != nil {
			return model.ChannelSetting{}, err
		}
	}
	return s.setting(ctx, session, row, srv)
}

// updateLiveTitles stores the switch liveTitles of a profile that is not the primary one: the
// channel itself must come as stored (enabled, the same events and, for e-mail, no other address),
// else model.ErrPrimaryProfileRequired (ADR 0005: the channels belong to the account).
func (s *Service) updateLiveTitles(ctx context.Context, session model.Session, channel string, upd model.ChannelSettingUpdate) (model.ChannelSetting, error) {
	if !slices.Contains(channelNames, channel) {
		return model.ChannelSetting{}, model.ErrNotFound
	}
	row, err := s.channelRow(ctx, session.Account.ID, channel)
	if err != nil {
		return model.ChannelSetting{}, err
	}
	stored := parseEvents(row.Events)
	same := upd.Enabled == (row.Enabled == 1)
	for _, e := range upd.Events {
		same = same && slices.Contains(stored, e)
	}
	for _, e := range stored {
		same = same && slices.Contains(upd.Events, e)
	}
	if channel == model.ChannelEmail && upd.EmailAddress != nil {
		address := parseConfig(row.Config).Address
		if address == "" {
			address = session.Account.Email
		}
		same = same && strings.EqualFold(strings.TrimSpace(*upd.EmailAddress), address)
	}
	if !same {
		return model.ChannelSetting{}, model.ErrPrimaryProfileRequired
	}
	if err := s.liveTitlesAllowed(ctx, session); err != nil {
		return model.ChannelSetting{}, err
	}
	if err := s.storeLiveTitles(ctx, session, *upd.LiveTitles); err != nil {
		return model.ChannelSetting{}, err
	}
	return s.setting(ctx, session, row, s.serverState(ctx))
}

// validAddress accepts a bare e-mail address (no display name) of at most 254 characters.
func validAddress(address string) bool {
	if address == "" || len(address) > maxEmailLen {
		return false
	}
	a, err := mail.ParseAddress(address)
	return err == nil && a.Address == address && a.Name == "" && strings.Contains(address[strings.LastIndex(address, "@"):], ".")
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
