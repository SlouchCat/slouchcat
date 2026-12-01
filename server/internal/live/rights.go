package live

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The right «Live-TV» in package live (concept 28 stage 1a, 07-datenmodell.md 4 and 10; ADR 0046
// points 3 and 8; 08 3.1): the one check every viewer operation and every live start makes first,
// the lock against new starts while a profile or an account is being deleted (RD-01 step 1), and
// the event «Recht entzogen» the live sessions subscribe to (check list (5): taking the right away
// ends the running playback). The decision itself is model.LiveRightsOf; nothing here looks at an
// age (LTV-015.01, A-5). Since stage 5 it also hands the right «Aufnahmen» and the deletions to the
// recordings (WithRecordings): a switch that goes off lets the appointments rest and ends a running
// recording, and a deletion waits for the writers of the profile before its transaction (RD-01).

// Reasons of a Revocation.
const (
	RevokedRight  = "right"  // a switch «Live-TV» went off
	RevokedDelete = "delete" // the profile or account is about to be deleted
	// RevokedTimeshift: only a switch «Timeshift» went off (stage 4): the session buffers go, the
	// playback stays (04 9, AK-L-029).
	RevokedTimeshift = "timeshift"
)

// prepareTimeout bounds how long a deletion waits for the live subscribers (07 10.1: 10 s).
const prepareTimeout = 10 * time.Second

// Revocation names what lost live TV: one profile, or with ProfileID 0 every profile of the
// account.
type Revocation struct {
	AccountID int64
	ProfileID int64
	Reason    string // RevokedRight or RevokedDelete
}

// Rights is the right check of live TV for one server. The zero value is not usable; NewRights.
type Rights struct {
	log *slog.Logger

	mu       sync.Mutex
	profiles map[int64]int // profiles being deleted, with the number of open deletions
	accounts map[int64]int
	subs     []func(context.Context, Revocation) error
	rec      RecordingRights
}

// RecordingRights is what the recordings (package live/dvr, dvr.Service) do for the rights (stage
// 5): RecordChanged applies the effective right «Aufnahmen» of an account (profileID 0) or a
// profile (E-28-41 (a): appointments rest or wake, a running recording ends); EndRecordings ends
// the running recordings of a profile or (profileID 0) an account before its deletion and waits
// for their writers (07 10.1 step 1).
type RecordingRights interface {
	RecordChanged(ctx context.Context, accountID, profileID int64) error
	EndRecordings(ctx context.Context, accountID, profileID int64) error
}

// NewRights returns the right check.
func NewRights(log *slog.Logger) *Rights {
	if log == nil {
		log = slog.Default()
	}
	return &Rights{log: log, profiles: map[int64]int{}, accounts: map[int64]int{}}
}

// Check is the first check of every live operation of a viewer (08 3.1 step 3): nil only for a
// session with an active profile whose account and profile both have the switch «Live-TV» and
// that no deletion blocks; otherwise model.ErrNotFound, never a 403 (rule 2, 07 5.3).
func (r *Rights) Check(session model.Session) error {
	if !session.LiveRights().TV || r.Blocked(session.Account.ID, session.Profile.ID) {
		return model.ErrNotFound
	}
	return nil
}

// Blocked reports whether a deletion of the profile or of its account blocks new live starts.
func (r *Rights) Blocked(accountID, profileID int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.accounts[accountID] > 0 || r.profiles[profileID] > 0
}

// OnRevoked subscribes fn to the event «Recht entzogen» (the live sessions end what the revocation
// covers). fn runs synchronously, all subscribers together at most 10 seconds; a deletion stops
// on an error, a switch that went off only logs it.
func (r *Rights) OnRevoked(fn func(ctx context.Context, rv Revocation) error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.subs = append(r.subs, fn)
}

// WithRecordings hands the right «Aufnahmen» and the deletions to the recordings; it returns the
// receiver.
func (r *Rights) WithRecordings(rec RecordingRights) *Rights {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rec = rec
	return r
}

// RecordChanged is the hook of auth.Service.WithLiveRecordChanged (stage 5, AK-L-029): «Live-TV» and
// «Aufnahmen» of an account (profileID 0) or a profile together went on or off. The recordings
// apply it within 10 seconds; an error is logged.
func (r *Rights) RecordChanged(ctx context.Context, accountID, profileID int64) {
	r.mu.Lock()
	rec := r.rec
	r.mu.Unlock()
	if rec == nil {
		return
	}
	nctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), prepareTimeout)
	defer cancel()
	if err := rec.RecordChanged(nctx, accountID, profileID); err != nil {
		r.log.WarnContext(ctx, "live record right changed: applying it to the recordings failed", "account_id", accountID,
			"profile_id", profileID, "err", err)
	}
}

// Revoked is the hook of auth.Service.WithLiveRightRevoked: a switch «Live-TV» of an account
// (profileID 0) or of a profile went off. Every subscriber runs, together at most 10 seconds;
// their errors are logged.
func (r *Rights) Revoked(ctx context.Context, accountID, profileID int64) {
	rv := Revocation{AccountID: accountID, ProfileID: profileID, Reason: RevokedRight}
	nctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), prepareTimeout)
	defer cancel()
	if err := r.notify(nctx, rv); err != nil {
		r.log.WarnContext(ctx, "live right revoked: ending live playback failed", "account_id", accountID,
			"profile_id", profileID, "err", err)
	}
}

// TimeshiftRevoked is the hook of auth.Service.WithLiveTimeshiftRevoked: only the switch
// «Timeshift» of an account (profileID 0) or of a profile went off. Every subscriber runs with
// RevokedTimeshift, together at most 10 seconds; their errors are logged.
func (r *Rights) TimeshiftRevoked(ctx context.Context, accountID, profileID int64) {
	rv := Revocation{AccountID: accountID, ProfileID: profileID, Reason: RevokedTimeshift}
	nctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), prepareTimeout)
	defer cancel()
	if err := r.notify(nctx, rv); err != nil {
		r.log.WarnContext(ctx, "live timeshift revoked: ending session buffers failed", "account_id", accountID,
			"profile_id", profileID, "err", err)
	}
}

// PrepareProfileDelete is the hook of auth.Service.WithProfileDeletePrepare (RD-01 step 1, 07
// 10.1): it blocks new live starts of the profile, then lets every subscriber end what the profile
// runs and the recordings end its running recordings and wait for their writers (stage 5), within
// 10 seconds. On an error the block falls and the deletion stops; otherwise release
// lifts the block after the deletion.
func (r *Rights) PrepareProfileDelete(ctx context.Context, accountID, profileID int64) (release func(), err error) {
	return r.prepare(ctx, Revocation{AccountID: accountID, ProfileID: profileID, Reason: RevokedDelete}, r.profiles, profileID)
}

// PrepareAccountDelete is PrepareProfileDelete for every profile of an account (07 10.2; the
// hook of auth.Service.WithAccountDeletePrepare).
func (r *Rights) PrepareAccountDelete(ctx context.Context, accountID int64) (release func(), err error) {
	return r.prepare(ctx, Revocation{AccountID: accountID, Reason: RevokedDelete}, r.accounts, accountID)
}

func (r *Rights) prepare(ctx context.Context, rv Revocation, blocks map[int64]int, id int64) (func(), error) {
	r.mu.Lock()
	blocks[id]++
	r.mu.Unlock()
	var once sync.Once
	release := func() {
		once.Do(func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			if blocks[id]--; blocks[id] <= 0 {
				delete(blocks, id)
			}
		})
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), prepareTimeout)
	defer cancel()
	if err := r.notify(ctx, rv); err != nil {
		release()
		return nil, fmt.Errorf("end live TV before the deletion: %w", err)
	}
	r.mu.Lock()
	rec := r.rec
	r.mu.Unlock()
	if rec != nil {
		if err := rec.EndRecordings(ctx, rv.AccountID, rv.ProfileID); err != nil {
			release()
			return nil, fmt.Errorf("end the live recordings before the deletion: %w", err)
		}
	}
	return release, nil
}

// notify runs every subscriber in the order of subscription and joins their errors.
func (r *Rights) notify(ctx context.Context, rv Revocation) error {
	r.mu.Lock()
	subs := append([]func(context.Context, Revocation) error(nil), r.subs...)
	r.mu.Unlock()
	var errs []error
	for _, fn := range subs {
		if err := fn(ctx, rv); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
