// Package auth owns accounts, passwords and sessions (plan 3.1 auth, 3.8 points 2 and 7, ADR 0040).
//
// Passwords are stored as argon2id PHC strings. A session token is 256 random bits, handed to the
// client exactly once (the cookie, or the answer of appLogin); the database keeps only its SHA-256.
// Browser sessions expire 30 days after the last use; Resolve extends them at most once per
// touchInterval so a busy client does not write on every request. App and device sessions (the
// Android apps, Authorization: Bearer) never expire.
package auth

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/appq"
)

const (
	// SessionLifetime is the sliding expiry of a session.
	SessionLifetime = 30 * 24 * time.Hour
	// touchInterval limits how often Resolve writes last_seen_at/expires_at.
	touchInterval = 5 * time.Minute
	// revokedRetention keeps revoked sessions for a day before DeleteExpiredSessions removes them.
	revokedRetention = 24 * time.Hour

	tokenBytes       = 32
	maxEmailLen      = 254
	minPasswordLen   = 10
	maxPasswordLen   = 256
	maxProfileName   = 60
	maxUserAgentLen  = 512
	defaultMaxRating = 18
)

// NeverExpires is the expiry of app and device sessions, which do not expire (ADR 0040): a date far
// in the future rather than NULL, so every query that checks expires_at > @now keeps working.
var NeverExpires = time.Date(9999, time.December, 31, 0, 0, 0, 0, time.UTC)

// Service implements api.AuthService and creates the owner account for the setup wizard.
type Service struct {
	db    *sql.DB // writer, for transactions
	write *appq.Queries
	read  *appq.Queries
	log   *slog.Logger
	now   func() time.Time
	// argonRuns counts the argon2id runs this service started (tests read it).
	argonRuns atomic.Int64
	params    argonParams

	attempts Limiter
	pinMu    sync.Mutex // serialises PIN checks (pin.go)

	dummyOnce sync.Once
	dummyHash string

	// Hooks of package notify (M8), set before the service runs; nil = none.
	accountCreated     func(ctx context.Context, accountID int64) error
	invitationAccepted func(ctx context.Context, inviterAccountID int64, guestEmail string) error
	// accountDeleting runs before an account is deleted, in the transaction that deletes it (package
	// wishes, concept 25 K-2), and returns what runs after the commit; nil = none.
	accountDeleting func(ctx context.Context, accountID int64, tx *sql.Tx) (func(context.Context), error)
	// profileDeleting runs before a profile is deleted (package wishes: its wishes go to the primary
	// profile, concept 25); an error stops the deletion.
	profileDeleting func(ctx context.Context, accountID, profileID int64, tx *sql.Tx) error
	// passwordSeen gets the password in the three moments the server sees it in clear text (package
	// wishes, concept 25 architecture 18.3); it must return at once. nil = none.
	passwordSeen func(ctx context.Context, accountID int64, email, password, moment string)
	// requestRightChanged runs after an administrator changed the request right of an account
	// (package wishes: the rights of a Seerr user Slouchcat opened follow it, N-110). nil = none.
	requestRightChanged func(ctx context.Context, accountID int64)
	// liveRightRevoked runs after a switch «Live-TV» went off (concept 28, check list (5)): of an
	// account (profileID 0) or of one profile. Package live ends the playback it covered. nil = none.
	liveRightRevoked func(ctx context.Context, accountID, profileID int64)
	// liveTimeshiftRevoked runs after only the switch «Timeshift» went off (stage 4, AK-L-029): of an
	// account (profileID 0) or of one profile, while «Live-TV» stays. Package live deletes the
	// session buffers it covered; the playback goes on from the ring. nil = none.
	liveTimeshiftRevoked func(ctx context.Context, accountID, profileID int64)
	// profileDeletePrepare and accountDeletePrepare run before a deletion, outside every
	// transaction (RD-01 step 1, 07 10.1 and 10.2: package live blocks new starts and ends the
	// live sessions); an error stops the deletion, release runs after it either way. nil = none.
	profileDeletePrepare func(ctx context.Context, accountID, profileID int64) (release func(), err error)
	accountDeletePrepare func(ctx context.Context, accountID int64) (release func(), err error)
	// liveRecordChanged runs after the effective pair «Live-TV» and «Aufnahmen» of an account
	// (profileID 0) or of one profile changed (stage 5, AK-L-029): package live lets the planned
	// recordings rest or wake and ends a running one. nil = none.
	liveRecordChanged func(ctx context.Context, accountID, profileID int64)
	// liveProfileDeleting and liveAccountDeleting run in the deleting transaction after the hook of
	// package wishes (RD-13: wishes, then live; 07 10.6): only SQL, an error stops the deletion; the
	// function they return runs after the commit, after the one of wishes. nil = none.
	liveProfileDeleting func(ctx context.Context, accountID, profileID int64, tx *sql.Tx) (func(context.Context), error)
	liveAccountDeleting func(ctx context.Context, accountID int64, tx *sql.Tx) (func(context.Context), error)
	// profilePinReplaced runs after the primary profile replaced or removed the PIN of a profile
	// without an age limit (stage 5, E-28-63 (b), NF-5): package live ends the live playback of the
	// profile (interpretation Z-21). nil = none.
	profilePinReplaced func(ctx context.Context, accountID, profileID int64)

	// metadataLanguages names the metadata languages a profile may choose (package metadata,
	// ADR 0018, ADR 0036: the union of the server's and every folder's own list); nil = de and en.
	metadataLanguages func(ctx context.Context) ([]string, error)

	// identity is the server's Ed25519 key of proveServer (F-38, pairing.go); nil = none.
	identity ed25519.PrivateKey
	// deviceLinked runs after a TV was paired (notify.DeviceLinked, K-7); nil = none.
	deviceLinked func(ctx context.Context, accountID int64, kind, name, system string, at time.Time) error
	pairing      pairingLimits
}

// New returns the service on db.
func New(db *store.DB, log *slog.Logger) *Service {
	return &Service{
		db:      db.Write,
		write:   appq.New(db.Write),
		read:    appq.New(db.Read),
		log:     log,
		now:     time.Now,
		params:  defaultParams,
		pairing: newPairingLimits(),
	}
}

// WithClock replaces the clock (tests) and returns the receiver.
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// WithMetadataLanguages sets the source of the metadata languages a profile may choose
// (metadata.Service.AvailableMetadataLanguages, ADR 0018) and returns the receiver.
func (s *Service) WithMetadataLanguages(fn func(ctx context.Context) ([]string, error)) *Service {
	s.metadataLanguages = fn
	return s
}

// AvailableMetadataLanguages returns the metadata languages a profile may choose, in the
// server's order (SessionInfo.availableMetadataLanguages); de and en without a source.
func (s *Service) AvailableMetadataLanguages(ctx context.Context) ([]string, error) {
	if s.metadataLanguages == nil {
		return []string{"de", "en"}, nil
	}
	langs, err := s.metadataLanguages(ctx)
	if err != nil {
		return nil, fmt.Errorf("available metadata languages: %w", err)
	}
	return langs, nil
}

// WithAccountCreated runs fn after CreateOwner or AcceptInvitation committed a new account
// (notify.EnsureDefaults: the default channels of plan 5.2) and returns the receiver. An error is
// logged; the account stays.
func (s *Service) WithAccountCreated(fn func(ctx context.Context, accountID int64) error) *Service {
	s.accountCreated = fn
	return s
}

// WithInvitationAccepted runs fn after a guest accepted an invitation, with the account that
// created it and the guest's e-mail (notify.InvitationAccepted, M8 A-6), and returns the receiver.
// An error is logged.
func (s *Service) WithInvitationAccepted(fn func(ctx context.Context, inviterAccountID int64, guestEmail string) error) *Service {
	s.invitationAccepted = fn
	return s
}

// WithAccountDeleting runs fn before DeleteAccount deletes an account, while its rows still exist
// and in the same transaction (review Minor 1: a failed deletion leaves the wishes as they were),
// and the function it returns after the commit (wishes.AccountDeleting: the wishes are handed over
// or closed, the Seerr user Slouchcat opened loses its rights, concept 25 K-2). An error of fn
// stops the deletion. It returns the receiver.
func (s *Service) WithAccountDeleting(fn func(ctx context.Context, accountID int64, tx *sql.Tx) (func(context.Context), error)) *Service {
	s.accountDeleting = fn
	return s
}

// WithProfileDeleting runs fn before DeleteProfile deletes a profile, while its rows still exist
// and in the same transaction (review m-6: a failed deletion leaves the wishes as they were;
// wishes.ProfileDeleting: its wishes go to the primary profile, concept 25). An error of fn stops
// the deletion. It returns the receiver.
func (s *Service) WithProfileDeleting(fn func(ctx context.Context, accountID, profileID int64, tx *sql.Tx) error) *Service {
	s.profileDeleting = fn
	return s
}

// Moments of WithPasswordSeen.
const (
	PasswordMomentInvitation     = "invitation"      // an invitation was accepted
	PasswordMomentLogin          = "login"           // the password was checked at a sign-in
	PasswordMomentPasswordChange = "password_change" // the account set a new password
	PasswordMomentEmailChange    = "email_change"    // the account changed its email (with a new password or the current one)
)

// WithPasswordSeen runs fn with the clear-text password after AcceptInvitation and UpdateAccount
// committed and after Login checked it (wishes.PasswordSeen hands it to Seerr in the background,
// concept 25 architecture 18.3). fn must not block: the answer to the browser waits for it. The
// password goes nowhere else. It returns the receiver.
func (s *Service) WithPasswordSeen(fn func(ctx context.Context, accountID int64, email, password, moment string)) *Service {
	s.passwordSeen = fn
	return s
}

// WithRequestRightChanged runs fn after UpdateAccountAccess changed the request right of an account
// (wishes.RequestRightChanged) and returns the receiver.
func (s *Service) WithRequestRightChanged(fn func(ctx context.Context, accountID int64)) *Service {
	s.requestRightChanged = fn
	return s
}

// WithLiveRightRevoked runs fn after UpdateAccountAccess turned the switch «Live-TV» of an account
// off (profileID 0) or UpdateProfile the one of a profile (concept 28, check list (5): taking the
// right away ends the running live playback; live.Rights.Revoked) and returns the receiver. fn
// runs after the commit, and the answer waits for it.
func (s *Service) WithLiveRightRevoked(fn func(ctx context.Context, accountID, profileID int64)) *Service {
	s.liveRightRevoked = fn
	return s
}

// WithLiveTimeshiftRevoked runs fn after UpdateAccountAccess turned only the switch «Timeshift» of
// an account off (profileID 0) or UpdateProfile only the one of a profile (stage 4, AK-L-029: the
// session buffers it covered go within 10 seconds, the playback goes on) and returns the receiver.
// When «Live-TV» goes off in the same change, only the hook of WithLiveRightRevoked runs: it ends
// the playback and with it every buffer. fn runs after the commit, and the answer waits for it.
func (s *Service) WithLiveTimeshiftRevoked(fn func(ctx context.Context, accountID, profileID int64)) *Service {
	s.liveTimeshiftRevoked = fn
	return s
}

// WithProfileDeletePrepare runs fn before DeleteProfile deletes a profile, after its checks and
// outside every transaction (RD-01 step 1: live.Rights.PrepareProfileDelete blocks new live starts
// of the profile and ends its live sessions). An error of fn stops the deletion; the release it
// returns runs when the deletion is over, whatever its outcome. It returns the receiver.
func (s *Service) WithProfileDeletePrepare(fn func(ctx context.Context, accountID, profileID int64) (release func(), err error)) *Service {
	s.profileDeletePrepare = fn
	return s
}

// WithAccountDeletePrepare is WithProfileDeletePrepare for DeleteAccount: every profile of the
// account at once (07 10.2; live.Rights.PrepareAccountDelete).
func (s *Service) WithAccountDeletePrepare(fn func(ctx context.Context, accountID int64) (release func(), err error)) *Service {
	s.accountDeletePrepare = fn
	return s
}

// WithLiveRecordChanged runs fn after UpdateAccountAccess or UpdateProfile changed the switches
// «Live-TV» or «Aufnahmen» of an account (profileID 0) or of a profile so that both together went on
// or off (stage 5, AK-L-029, E-28-41 (a): taking the right away lets the planned recordings rest and
// ends a running one, giving it back wakes them; live.Rights decides with the account's and the
// profile's switches). It runs after the hooks of WithLiveRightRevoked and WithLiveTimeshiftRevoked,
// after the commit, and the answer waits for it. It returns the receiver.
func (s *Service) WithLiveRecordChanged(fn func(ctx context.Context, accountID, profileID int64)) *Service {
	s.liveRecordChanged = fn
	return s
}

// WithLiveProfileDeleting runs fn in the transaction that deletes a profile, after the hook of
// WithProfileDeleting (RD-13: wishes, then live; 07 10.1 step 2: the recordings of the profile go to
// deleting, an error stops the deletion), and the function it returns after the commit (07 10.1
// step 4: the purge). fn runs SQL only; everything that waits belongs to WithProfileDeletePrepare.
// It returns the receiver.
func (s *Service) WithLiveProfileDeleting(fn func(ctx context.Context, accountID, profileID int64, tx *sql.Tx) (func(context.Context), error)) *Service {
	s.liveProfileDeleting = fn
	return s
}

// WithLiveAccountDeleting is WithLiveProfileDeleting for DeleteAccount, after the hook of
// WithAccountDeleting and its function after the commit (07 10.2).
func (s *Service) WithLiveAccountDeleting(fn func(ctx context.Context, accountID int64, tx *sql.Tx) (func(context.Context), error)) *Service {
	s.liveAccountDeleting = fn
	return s
}

// WithProfilePinReplaced runs fn after SetProfilePIN or RemoveProfilePIN replaced or removed the PIN
// of a profile without an age limit (stage 5, E-28-63 (b), NF-5, SM-57): the profile is no longer
// chosen in any session of the account and has the bell entry; fn ends its live playback
// (live.Sessions.EndProfile, interpretation Z-21: films and radio go on). fn runs after the commit,
// and the answer waits for it. It returns the receiver.
func (s *Service) WithProfilePinReplaced(fn func(ctx context.Context, accountID, profileID int64)) *Service {
	s.profilePinReplaced = fn
	return s
}

// liveRevoked runs the hook of WithLiveRightRevoked.
func (s *Service) liveRevoked(ctx context.Context, accountID, profileID int64) {
	if s.liveRightRevoked != nil {
		s.liveRightRevoked(ctx, accountID, profileID)
	}
}

// liveSwitches are the three stored live switches of an account or a profile (0 or 1).
type liveSwitches struct{ tv, timeshift, record int64 }

// liveSwitchesChanged logs a change of the switches «Live-TV», «Timeshift» and «Aufnahmen» of an
// account (profileID 0) or a profile and runs the revocation hook of the kind that went off:
// «Live-TV» (WithLiveRightRevoked, also when «Timeshift» went with it) or only «Timeshift»
// (WithLiveTimeshiftRevoked). The hook of WithLiveRecordChanged runs after them when «Live-TV» and
// «Aufnahmen» together went on or off. Before and after are the stored switches.
func (s *Service) liveSwitchesChanged(ctx context.Context, accountID, profileID int64, before, after liveSwitches) {
	tvBefore, tvAfter, tsBefore, tsAfter := before.tv, after.tv, before.timeshift, after.timeshift
	who, ids := "account", []any{"account_id", accountID}
	if profileID != 0 {
		who, ids = "profile", append(ids, "profile_id", profileID)
	}
	// Warn and not Info: the project keeps no audit table, these lines are the trace (SM-41).
	if tvBefore != tvAfter {
		s.log.WarnContext(ctx, who+" live tv right changed", slices.Concat(ids, []any{"can_live_tv", tvAfter == 1})...)
	}
	if tsBefore != tsAfter {
		s.log.WarnContext(ctx, who+" live timeshift right changed", slices.Concat(ids, []any{"can_live_timeshift", tsAfter == 1})...)
	}
	if before.record != after.record {
		s.log.WarnContext(ctx, who+" live record right changed", slices.Concat(ids, []any{"can_live_record", after.record == 1})...)
	}
	switch {
	case tvBefore == 1 && tvAfter == 0:
		s.liveRevoked(ctx, accountID, profileID)
	case tsBefore == 1 && tsAfter == 0 && s.liveTimeshiftRevoked != nil:
		s.liveTimeshiftRevoked(ctx, accountID, profileID)
	}
	if (before.tv&before.record) != (after.tv&after.record) && s.liveRecordChanged != nil {
		s.liveRecordChanged(ctx, accountID, profileID)
	}
}

func (s *Service) seen(ctx context.Context, accountID int64, email, password, moment string) {
	if s.passwordSeen != nil {
		s.passwordSeen(ctx, accountID, email, password, moment)
	}
}

// created runs the account hook.
func (s *Service) created(ctx context.Context, accountID int64) {
	if s.accountCreated == nil {
		return
	}
	if err := s.accountCreated(ctx, accountID); err != nil {
		s.log.WarnContext(ctx, "account created hook failed", "account_id", accountID, "err", err)
	}
}

// SetupRequired reports whether no account exists yet.
func (s *Service) SetupRequired(ctx context.Context) (bool, error) {
	n, err := s.read.CountAccounts(ctx)
	if err != nil {
		return false, fmt.Errorf("count accounts: %w", err)
	}
	return n == 0, nil
}

// ValidateOwner checks the e-mail and password of a new owner account and returns the normalised
// e-mail (trimmed, lower-cased). The returned error is nil or a *model.ValidationError with the
// fields "email" and "password".
func ValidateOwner(email, password string) (string, *model.ValidationError) {
	var verr *model.ValidationError
	email = NormalizeEmail(email)
	switch {
	case email == "":
		verr = verr.Add("email", "required")
	case !validEmail(email):
		verr = verr.Add("email", "invalid_email")
	}
	n := utf8.RuneCountInString(password)
	switch {
	case password == "":
		verr = verr.Add("password", "required")
	case n < minPasswordLen:
		verr = verr.Add("password", "too_short")
	case n > maxPasswordLen:
		verr = verr.Add("password", "too_long")
	}
	return email, verr
}

// NormalizeEmail trims and lower-cases an e-mail address.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// reservedDomain is the domain of Slouchcat's own Seerr user «slouchcat-gaeste» (concept 25, N-101):
// no account may carry an address of it, or it would be linked to that user (security review L-4).
const reservedDomain = "slouchcat.invalid"

// validEmail is the one check of an account's e-mail: the owner, an invitation and an e-mail
// change all pass here.
func validEmail(email string) bool {
	if len(email) > maxEmailLen || strings.Count(email, "@") != 1 || strings.ContainsAny(email, " \t\r\n") {
		return false
	}
	local, domain, _ := strings.Cut(email, "@")
	if d := strings.ToLower(domain); d == reservedDomain || strings.HasSuffix(d, "."+reservedDomain) {
		return false
	}
	return local != "" && strings.Contains(domain, ".") &&
		!strings.HasPrefix(domain, ".") && !strings.HasSuffix(domain, ".") && !strings.Contains(domain, "..")
}

// CreateOwner creates the owner's account and its default profile in one transaction. The setup
// wizard runs once, so it returns model.ErrSetupDone when any account exists; the check runs
// inside the write transaction, so two concurrent wizards cannot both succeed. Every further
// account comes from an invitation, and further administrators only from an appointment by the
// owner (ADR 0014).
func (s *Service) CreateOwner(ctx context.Context, email, password, language string) (model.Account, model.Profile, error) {
	return s.CreateOwnerProfile(ctx, email, password, language, "", "")
}

// CreateOwnerProfile is CreateOwner with the name and the accent of the first profile (the guided
// wizard, concept 22 step 2): an empty name takes the part of the e-mail before the @, an empty
// accent none. *model.ValidationError also for profileName (required, too_long) and accent.
func (s *Service) CreateOwnerProfile(ctx context.Context, email, password, language, name, accent string) (model.Account, model.Profile, error) {
	email, verr := ValidateOwner(email, password)
	if language == "" {
		language = model.DefaultUILanguage
	}
	if !model.IsUILanguage(language) {
		verr = verr.Add("language", "invalid_value")
	}
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > maxProfileName {
		verr = verr.Add("profileName", "too_long")
	}
	if accent != "" && !slices.Contains(Accents, accent) {
		verr = verr.Add("accent", "invalid_value")
	}
	if name == "" {
		name = profileName(email)
	}
	if verr != nil {
		return model.Account{}, model.Profile{}, verr
	}
	release, err := s.acquireArgon(ctx)
	if err != nil {
		return model.Account{}, model.Profile{}, err
	}
	hash, err := hashPassword(password, s.params)
	release()
	if err != nil {
		return model.Account{}, model.Profile{}, err
	}
	now := s.now().UnixMilli()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.Account{}, model.Profile{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := s.write.WithTx(tx)
	n, err := q.CountAccounts(ctx)
	if err != nil {
		return model.Account{}, model.Profile{}, fmt.Errorf("count accounts: %w", err)
	}
	if n > 0 {
		return model.Account{}, model.Profile{}, model.ErrSetupDone
	}
	// The owner is an administrator: like every administrator at the introduction of live TV it
	// starts with the switches «Live-TV», «Timeshift» and «Aufnahmen» on (E-28-09 (a) with (i); stage
	// 4 Z-4, stage 5 RD-05).
	acc, err := q.InsertAccount(ctx, appq.InsertAccountParams{
		Email: email, PasswordHash: hash, Role: model.RoleAdmin, IsOwner: 1, CanLiveTv: 1, CanLiveTimeshift: 1, CanLiveRecord: 1, Now: now,
	})
	if err != nil {
		return model.Account{}, model.Profile{}, fmt.Errorf("insert account: %w", err)
	}
	audio, mode, subs := prefColumns(initialPrefs(language))
	prof, err := q.InsertProfile(ctx, appq.InsertProfileParams{
		AccountID: acc.ID, Name: name, MaxRating: defaultMaxRating, Language: language,
		Accent: sql.NullString{String: accent, Valid: accent != ""}, AllLibraries: 1, IsDefault: 1, AudioLanguages: audio, SubtitleMode: mode, SubtitleLanguages: subs,
		CanLiveTv:        boolInt(model.LiveTVDefault(defaultMaxRating, int(acc.MaxRating))),
		CanLiveTimeshift: boolInt(model.LiveTVDefault(defaultMaxRating, int(acc.MaxRating))),
		CanLiveRecord:    boolInt(model.LiveTVDefault(defaultMaxRating, int(acc.MaxRating))), Now: now,
	})
	if err != nil {
		return model.Account{}, model.Profile{}, fmt.Errorf("insert profile: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return model.Account{}, model.Profile{}, fmt.Errorf("commit: %w", err)
	}
	s.log.InfoContext(ctx, "owner account created", "account_id", acc.ID, "profile_id", prof.ID)
	s.created(ctx, acc.ID)
	account := toAccount(acc, nil)
	return account, toProfile(prof, nil, account), nil
}

// profileName is the local part of the e-mail, cut to the column limit.
func profileName(email string) string {
	local, _, _ := strings.Cut(email, "@")
	if utf8.RuneCountInString(local) > maxProfileName {
		local = string([]rune(local)[:maxProfileName])
	}
	return local
}

// Login checks the credentials and starts a session. Unknown e-mail and wrong password take the
// same time and both return model.ErrInvalidCredentials. Over-long input is refused before any
// hashing; a client over the attempt limit gets model.ErrTooManyAttempts.
func (s *Service) Login(ctx context.Context, email, password, userAgent string) (model.Session, string, error) {
	acc, err := s.checkCredentials(ctx, email, password)
	if err != nil {
		return model.Session{}, "", err
	}
	account, profile, err := s.signInProfile(ctx, acc)
	if err != nil {
		return model.Session{}, "", err
	}
	sess, token, err := s.StartSession(ctx, account, profile, userAgent)
	if err != nil {
		return model.Session{}, "", err
	}
	s.seen(ctx, acc.ID, acc.Email, password, PasswordMomentLogin)
	return sess, token, nil
}

// checkCredentials validates e-mail and password, counts the attempt (the pot of every sign-in,
// AllowAttempt) and returns the account. Unknown e-mail and wrong password take the same time and
// both return model.ErrInvalidCredentials. After a match it cleans up expired sessions.
func (s *Service) checkCredentials(ctx context.Context, email, password string) (appq.Account, error) {
	email, verr := s.checkCredentialsShape(email, password)
	if verr != nil {
		return appq.Account{}, verr
	}
	if err := s.AllowAttempt(ctx); err != nil {
		return appq.Account{}, err
	}
	acc, err := s.read.GetAccountByEmail(ctx, email)
	if errors.Is(err, sql.ErrNoRows) {
		// Spend the same time as a real verification so the answer does not reveal whether the
		// account exists.
		if _, err := s.verify(ctx, password, ""); err != nil && ctx.Err() != nil {
			return appq.Account{}, err
		}
		return appq.Account{}, model.ErrInvalidCredentials
	}
	if err != nil {
		return appq.Account{}, fmt.Errorf("get account: %w", err)
	}
	ok, err := s.verify(ctx, password, acc.PasswordHash)
	if err != nil {
		return appq.Account{}, fmt.Errorf("account %d: %w", acc.ID, err)
	}
	if !ok {
		return appq.Account{}, model.ErrInvalidCredentials
	}
	if _, err := s.DeleteExpiredSessions(ctx); err != nil {
		s.log.WarnContext(ctx, "delete expired sessions", "err", err)
	}
	return acc, nil
}

// signInProfile returns the account of a sign-in with the profile its session starts with: exactly
// one profile without PIN is chosen right away; otherwise none, and the client shows the picker.
func (s *Service) signInProfile(ctx context.Context, acc appq.Account) (model.Account, model.Profile, error) {
	profiles, err := s.read.ListProfilesByAccount(ctx, acc.ID)
	if err != nil {
		return model.Account{}, model.Profile{}, fmt.Errorf("profiles of account %d: %w", acc.ID, err)
	}
	var active appq.Profile
	if len(profiles) == 1 && !profiles[0].PinHash.Valid {
		active = profiles[0]
	}
	account, err := s.accountModel(ctx, s.read, acc)
	if err != nil {
		return model.Account{}, model.Profile{}, err
	}
	var profile model.Profile
	if active.ID != 0 {
		if profile, err = s.profileModel(ctx, s.read, active, account); err != nil {
			return model.Account{}, model.Profile{}, err
		}
	}
	return account, profile, nil
}

// verify checks password against encoded (the dummy hash when encoded is empty) in an argon2id
// slot.
func (s *Service) verify(ctx context.Context, password, encoded string) (bool, error) {
	release, err := s.acquireArgon(ctx)
	if err != nil {
		return false, err
	}
	defer release()
	if encoded == "" {
		encoded = s.dummy()
	}
	return verifyPassword(password, encoded)
}

// dummy returns a hash of a random password with the service's parameters, computed once.
func (s *Service) dummy() string {
	s.dummyOnce.Do(func() {
		h, err := hashPassword(rand.Text(), s.params)
		if err != nil {
			panic(err) // crypto/rand never fails on supported platforms
		}
		s.dummyHash = h
	})
	return s.dummyHash
}

// StartSession creates a browser session for account and returns it with the plain token. A zero
// profile starts the session without an active profile (the client shows the picker). The device of
// the request (model.DeviceID) is remembered with the session.
func (s *Service) StartSession(ctx context.Context, account model.Account, profile model.Profile, userAgent string) (model.Session, string, error) {
	device, err := s.sessionDevice(ctx, userAgent)
	if err != nil {
		return model.Session{}, "", err
	}
	return s.insertSession(ctx, s.write, account, profile, userAgent, device, model.SessionBrowser)
}

// insertSession stores a session of kind on device and returns it with its plain token: 256 random
// bits, of which the store keeps only the hash. A browser session expires after SessionLifetime; an
// app or device session gets NeverExpires.
func (s *Service) insertSession(ctx context.Context, q *appq.Queries, account model.Account, profile model.Profile, userAgent, device, kind string) (model.Session, string, error) {
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return model.Session{}, "", fmt.Errorf("session token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	now := s.now()
	expires := now.Add(SessionLifetime)
	if kind != model.SessionBrowser {
		expires = NeverExpires
	}
	ua := sql.NullString{String: truncate(userAgent, maxUserAgentLen), Valid: userAgent != ""}
	row, err := q.InsertSession(ctx, appq.InsertSessionParams{
		TokenHash: hashToken(token), AccountID: account.ID,
		ProfileID: sql.NullInt64{Int64: profile.ID, Valid: profile.ID != 0},
		DeviceID:  sql.NullString{String: device, Valid: true},
		UserAgent: ua, Now: now.UnixMilli(), ExpiresAt: expires.UnixMilli(), Kind: kind,
	})
	if err != nil {
		return model.Session{}, "", fmt.Errorf("insert session: %w", err)
	}
	return model.Session{ID: row.ID, Account: account, Profile: profile, DeviceID: device,
		ExpiresAt: time.UnixMilli(row.ExpiresAt), Kind: row.Kind}, token, nil
}

// Resolve returns the session of a plain token, extending it when it was last touched more than
// touchInterval ago; extended reports whether the expiry moved, so the caller can re-issue the
// cookie (only ever for a browser session). Unknown, expired and revoked tokens return
// model.ErrNotFound. The caller checks that the carrier of the token fits Session.Kind.
func (s *Service) Resolve(ctx context.Context, token string) (session model.Session, extended bool, err error) {
	if token == "" || len(token) > 2*tokenBytes {
		return model.Session{}, false, model.ErrNotFound
	}
	now := s.now()
	row, err := s.read.GetSessionByTokenHash(ctx, appq.GetSessionByTokenHashParams{TokenHash: hashToken(token), Now: now.UnixMilli()})
	if errors.Is(err, sql.ErrNoRows) {
		return model.Session{}, false, model.ErrNotFound
	}
	if err != nil {
		return model.Session{}, false, fmt.Errorf("get session: %w", err)
	}
	// A token on the wrong carrier is no session, and it must not keep its session alive either.
	if bearer, known := model.Carrier(ctx); known && bearer != (row.Kind != model.SessionBrowser) {
		return model.Session{}, false, model.ErrNotFound
	}
	session, err = s.loadSession(ctx, s.read, row)
	if err != nil {
		return model.Session{}, false, err
	}
	if now.Sub(time.UnixMilli(row.LastSeenAt)) >= touchInterval {
		// Only a browser session slides; an app or device session keeps its expiry far in the future
		// and records the contact only (ADR 0040).
		next, browser := now.Add(SessionLifetime), row.Kind == model.SessionBrowser
		if !browser {
			next = time.UnixMilli(row.ExpiresAt)
		}
		if err := s.write.TouchSession(ctx, appq.TouchSessionParams{ID: row.ID, Now: now.UnixMilli(), ExpiresAt: next.UnixMilli()}); err != nil {
			// The session stays valid until its old expiry; a failed touch must not log the user out.
			s.log.WarnContext(ctx, "touch session", "session_id", row.ID, "err", err)
		} else {
			session.ExpiresAt, extended = next, browser
			if err := s.write.TouchAccount(ctx, appq.TouchAccountParams{ID: row.AccountID, Now: sql.NullInt64{Int64: now.UnixMilli(), Valid: true}}); err != nil {
				s.log.WarnContext(ctx, "touch account", "account_id", row.AccountID, "err", err)
			}
			if err := s.write.UpsertDevice(ctx, appq.UpsertDeviceParams{ID: session.DeviceID, Now: now.UnixMilli()}); err != nil {
				s.log.WarnContext(ctx, "touch device", "session_id", row.ID, "err", err)
			}
		}
	}
	return session, extended, nil
}

// loadSession builds the model session of a session row: account and profile with their library
// rights (loaded only for restricted accounts and profiles).
func (s *Service) loadSession(ctx context.Context, q *appq.Queries, row appq.Session) (model.Session, error) {
	acc, err := q.GetAccount(ctx, row.AccountID)
	if err != nil {
		return model.Session{}, notFoundOr(err, "get account")
	}
	account, err := s.accountModel(ctx, q, acc)
	if err != nil {
		return model.Session{}, err
	}
	session := model.Session{ID: row.ID, Account: account, DeviceID: row.DeviceID.String, ExpiresAt: time.UnixMilli(row.ExpiresAt), Kind: row.Kind}
	if !row.DeviceID.Valid && session.IsBearer() {
		// The device of an app or device session is gone (forgotten or cleaned up). A fresh id would
		// hide the revocation list of the old one from the app (ADR 0040), so the session ends and
		// the app signs in again.
		if _, err := s.write.RevokeSession(ctx, appq.RevokeSessionParams{ID: row.ID, Now: nullInt(s.now().UnixMilli())}); err != nil {
			return model.Session{}, fmt.Errorf("revoke session without device: %w", err)
		}
		s.log.InfoContext(ctx, "session revoked: its device is gone", "session_id", row.ID, "kind", row.Kind)
		return model.Session{}, model.ErrNotFound
	}
	if !row.DeviceID.Valid {
		// A session from before migration 00007 gets its device now, fixed for its lifetime.
		var err error
		if session.DeviceID, err = s.assignDevice(ctx, row.ID); err != nil {
			return model.Session{}, err
		}
	}
	if row.ProfileID.Valid {
		prof, err := q.GetProfile(ctx, row.ProfileID.Int64)
		if err != nil {
			return model.Session{}, notFoundOr(err, "get profile")
		}
		if session.Profile, err = s.profileModel(ctx, q, prof, account); err != nil {
			return model.Session{}, err
		}
	}
	return session, nil
}

// accountModel maps an account row; guests get their library rights, and the account learns whether
// it has a profile with an age limit today (Account.HasAgeLimitedProfile, LS-14).
func (s *Service) accountModel(ctx context.Context, q *appq.Queries, a appq.Account) (model.Account, error) {
	var libs []int64
	if a.AllLibraries != 1 {
		var err error
		if libs, err = q.ListAccountLibraries(ctx, a.ID); err != nil {
			return model.Account{}, fmt.Errorf("account libraries: %w", err)
		}
	}
	account := toAccount(a, libs)
	limited, err := q.AccountHasAgeLimitedProfile(ctx, a.ID)
	if err != nil {
		return model.Account{}, fmt.Errorf("age limited profile: %w", err)
	}
	account.HasAgeLimitedProfile = limited == 1
	return account, nil
}

// profileModel maps a profile row of account; a profile with restricted libraries gets them.
func (s *Service) profileModel(ctx context.Context, q *appq.Queries, p appq.Profile, account model.Account) (model.Profile, error) {
	var libs []int64
	if p.AllLibraries != 1 {
		var err error
		if libs, err = q.ListProfileLibraries(ctx, p.ID); err != nil {
			return model.Profile{}, fmt.Errorf("profile libraries: %w", err)
		}
	}
	return toProfile(p, libs, account), nil
}

// Logout revokes the session and, in the same transaction, every playback session it started, so
// their stream tokens answer 401 from the next request on (plan 5.4); revoking an already revoked
// or unknown session is not an error. The API stops the HLS output through the playback service.
func (s *Service) Logout(ctx context.Context, sessionID int64) error {
	now := sql.NullInt64{Int64: s.now().UnixMilli(), Valid: true}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin logout: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := s.write.WithTx(tx)
	if _, err := q.RevokeSession(ctx, appq.RevokeSessionParams{ID: sessionID, Now: now}); err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	// An app or device session takes the account's push subscriptions of its device along (concept
	// 27, 4.5): the app subscribes again at its next sign-in. A browser keeps its own (F-40).
	if _, err := q.DeleteSessionPushSubscriptions(ctx, sessionID); err != nil {
		return fmt.Errorf("delete push subscriptions: %w", err)
	}
	if _, err := q.RevokePlaybackSessionsBySession(ctx, appq.RevokePlaybackSessionsBySessionParams{
		SessionID: sessionID, Now: now, StoppedBy: sql.NullString{String: model.StoppedByLogout, Valid: true},
	}); err != nil {
		return fmt.Errorf("revoke playback sessions: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit logout: %w", err)
	}
	return nil
}

// deviceRetention is how long a device (and its PIN counters) is kept without use.
const deviceRetention = 400 * 24 * time.Hour

// DeleteExpiredSessions removes expired sessions and sessions revoked more than a day ago, except
// those a playback session still refers to (package playback keeps them for the statistics), and
// devices and PIN counters unused for 400 days (the lifetime of the device cookie). A device with a
// living app or device session stays (ADR 0040).
func (s *Service) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	now := s.now()
	n, err := s.write.DeleteExpiredSessions(ctx, appq.DeleteExpiredSessionsParams{
		Now: now.UnixMilli(), Before: sql.NullInt64{Int64: now.Add(-revokedRetention).UnixMilli(), Valid: true},
	})
	if err != nil {
		return 0, fmt.Errorf("delete expired sessions: %w", err)
	}
	cutoff := now.Add(-deviceRetention).UnixMilli()
	if _, err := s.write.DeleteStalePinAttempts(ctx, cutoff); err != nil {
		return n, fmt.Errorf("delete stale pin attempts: %w", err)
	}
	if _, err := s.write.DeleteStaleDevices(ctx, appq.DeleteStaleDevicesParams{Before: cutoff, Now: now.UnixMilli()}); err != nil {
		return n, fmt.Errorf("delete stale devices: %w", err)
	}
	if _, err := s.write.DeleteExpiredPairingVouchers(ctx, now.UnixMilli()); err != nil {
		return n, fmt.Errorf("delete expired pairing vouchers: %w", err)
	}
	return n, nil
}

func nullInt(v int64) sql.NullInt64 { return sql.NullInt64{Int64: v, Valid: true} }

func notFoundOr(err error, what string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return model.ErrNotFound
	}
	return fmt.Errorf("%s: %w", what, err)
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

func toAccount(a appq.Account, libs []int64) model.Account {
	if libs == nil {
		libs = []int64{}
	}
	return model.Account{
		ID: a.ID, Email: a.Email, Role: a.Role, IsOwner: a.IsOwner == 1, MaxRating: int(a.MaxRating),
		AllLibraries: a.AllLibraries == 1, LibraryIDs: libs, Limits: AccountLimits(a), CanRequest: a.CanRequest == 1,
		CanLiveTV: a.CanLiveTv == 1, CanLiveTimeshift: a.CanLiveTimeshift == 1, CanLiveRecord: a.CanLiveRecord == 1,
	}
}

// toProfile maps a profile row of account: the account's caps (Account.Limits) bound the
// effective limits, and its switches «Live-TV», «Timeshift» and «Aufnahmen» cap the profile's
// (LiveCapped).
func toProfile(p appq.Profile, libs []int64, account model.Account) model.Profile {
	if libs == nil {
		libs = []int64{}
	}
	limits := ProfileLimits(p)
	return model.Profile{
		ID: p.ID, AccountID: p.AccountID, Name: p.Name, MaxRating: int(p.MaxRating), Language: p.Language,
		MetadataLanguage: p.MetadataLanguage.String,
		AllLibraries:     p.AllLibraries == 1, LibraryIDs: libs, Accent: p.Accent.String,
		HasPin: p.PinHash.Valid, HasOfflinePin: p.OfflinePin.Valid, IsPrimary: p.IsDefault == 1, CanRequest: p.CanRequest == 1,
		Limits: limits, Effective: limits.Cap(account.Limits), Prefs: prefsOf(p),
		CanLiveTV: p.CanLiveTv == 1, CanLiveTimeshift: p.CanLiveTimeshift == 1, CanLiveRecord: p.CanLiveRecord == 1,
		LiveCapped: liveCapped(account),
	}
}

// liveCapped names the live switches account does not allow (Profile.LiveCapped).
func liveCapped(account model.Account) []string {
	var capped []string
	if !account.CanLiveTV {
		capped = append(capped, model.LiveCappedTV)
	}
	if !account.CanLiveTimeshift {
		capped = append(capped, model.LiveCappedTimeshift)
	}
	if !account.CanLiveRecord {
		capped = append(capped, model.LiveCappedRecordings)
	}
	return capped
}

// AccountLimits are the W-8 caps of an account row (guests); the watch-time limit is a profile
// setting and stays zero.
func AccountLimits(a appq.Account) model.PlaybackLimits {
	return model.PlaybackLimits{
		MaxBitrateKbps: int(a.MaxBitrateKbps.Int64), MaxHeight: int(a.MaxHeight.Int64), MaxStreams: int(a.MaxStreams.Int64),
	}
}

// ProfileLimits are the W-8 and K-5 limits of a profile row (zero = none).
func ProfileLimits(p appq.Profile) model.PlaybackLimits {
	return model.PlaybackLimits{
		MaxBitrateKbps: int(p.MaxBitrateKbps.Int64), MaxHeight: int(p.MaxHeight.Int64), MaxStreams: int(p.MaxStreams.Int64),
		WatchLimitMinutes: int(p.WatchLimitMinutes.Int64),
	}
}
