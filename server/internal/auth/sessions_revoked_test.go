package auth

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// revokedRecorder is the hook of WithSessionsRevoked in the tests: it records the ids it gets and
// whether each was already revoked in the store when the hook ran (after the commit).
type revokedRecorder struct {
	t   *testing.T
	s   *Service
	mu  sync.Mutex
	ids []int64
}

func (r *revokedRecorder) hook(ctx context.Context, ids []int64) {
	for _, id := range ids {
		var revoked bool
		if err := r.s.db.QueryRowContext(ctx, `SELECT revoked_at IS NOT NULL FROM sessions WHERE id = ?`, id).Scan(&revoked); err != nil {
			r.t.Errorf("session %d: %v", id, err)
		}
		if !revoked {
			r.t.Errorf("hook ran for session %d before its revocation was stored", id)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ids = append(r.ids, ids...)
}

func (r *revokedRecorder) got() []int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.ids)
}

// Concept 31 section 14: a path that revokes sessions without ending their streams hands their ids
// to the hook after the commit, so the live TV service ends their fetches at once.
func TestSessionsRevokedHook(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("password change", func(t *testing.T) {
		t.Parallel()
		s, _ := newService(t)
		rec := &revokedRecorder{t: t, s: s}
		s.WithSessionsRevoked(rec.hook)
		acc, prof, err := s.CreateOwner(ctx, testEmail, testPassword, "de")
		if err != nil {
			t.Fatal(err)
		}
		calling, _, err := s.StartSession(ctx, acc, prof, "calling")
		if err != nil {
			t.Fatal(err)
		}
		other, _, err := s.StartSession(ctx, acc, prof, "other")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.UpdateAccount(model.WithClientIP(ctx, "192.0.2.10"), calling, model.AccountUpdate{
			CurrentPassword: testPassword, NewPassword: ptr("a brand new password"),
		}); err != nil {
			t.Fatal(err)
		}
		if got := rec.got(); !slices.Contains(got, other.ID) || slices.Contains(got, calling.ID) {
			t.Errorf("revoked %v, want the other session %d and not the calling %d", got, other.ID, calling.ID)
		}
	})

	t.Run("demotion", func(t *testing.T) {
		t.Parallel()
		s, _ := newService(t)
		rec := &revokedRecorder{t: t, s: s}
		s.WithSessionsRevoked(rec.hook)
		owner(t, s)
		second := addGuestAccount(t, s, "zweiter@example.ch", 18, true, nil)
		if err := s.SetAccountRole(ctx, second.ID, model.RoleAdmin); err != nil {
			t.Fatal(err)
		}
		if got := rec.got(); len(got) != 0 {
			t.Fatalf("the appointment revoked %v, want nothing", got)
		}
		sess, _, err := s.StartSession(ctx, toAccount(roleOf(t, s, second.ID), nil), model.Profile{}, "browser")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetAccountRole(ctx, second.ID, model.RoleUser); err != nil {
			t.Fatal(err)
		}
		if got := rec.got(); !slices.Equal(got, []int64{sess.ID}) {
			t.Errorf("revoked %v, want [%d]", got, sess.ID)
		}
	})

	t.Run("app sign-in on the same device", func(t *testing.T) {
		t.Parallel()
		s, _, _ := appOwner(t)
		rec := &revokedRecorder{t: t, s: s}
		s.WithSessionsRevoked(rec.hook)
		first, _, err := s.AppLogin(ctx, testEmail, testPassword, "Wohnzimmer", AppDevicePhone, "", "okhttp/5")
		if err != nil {
			t.Fatal(err)
		}
		if got := rec.got(); len(got) != 0 {
			t.Fatalf("the first sign-in revoked %v, want nothing", got)
		}
		if _, _, err := s.AppLogin(ctx, testEmail, testPassword, "Wohnzimmer", AppDevicePhone, first.DeviceID, "okhttp/5"); err != nil {
			t.Fatal(err)
		}
		if got := rec.got(); !slices.Equal(got, []int64{first.ID}) {
			t.Errorf("revoked %v, want [%d]", got, first.ID)
		}
	})
}
