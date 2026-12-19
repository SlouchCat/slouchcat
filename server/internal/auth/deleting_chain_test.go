package auth

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestDeletingHooksChain (concept 32 section 9.4, S-18): the hooks for a deleted account and a deleted
// profile form a chain. Every hook runs in the order it was set, in the transaction of the deletion;
// every function a hook returns runs after the commit; an error of any hook stops the deletion and
// leaves the rows as they were, and then nothing runs after it.
func TestDeletingHooksChain(t *testing.T) {
	t.Parallel()
	s, _ := newService(t)
	ownerSess, _ := owner(t, s)
	ctx := ctxOn(deviceA)
	lib := addLibrary(t, s, "A")

	var calls []string
	var fail error
	account := func(name string) func(context.Context, int64, *sql.Tx) (func(context.Context), error) {
		return func(_ context.Context, _ int64, tx *sql.Tx) (func(context.Context), error) {
			if tx == nil {
				t.Errorf("%s ran without the transaction", name)
			}
			calls = append(calls, name)
			if name == "second" && fail != nil {
				return nil, fail
			}
			return func(context.Context) { calls = append(calls, name+" after") }, nil
		}
	}
	profile := func(name string) func(context.Context, int64, int64, *sql.Tx) error {
		return func(_ context.Context, _, _ int64, tx *sql.Tx) error {
			if tx == nil {
				t.Errorf("%s ran without the transaction", name)
			}
			calls = append(calls, name)
			if name == "second" {
				return fail
			}
			return nil
		}
	}
	s.WithAccountDeleting(account("first")).WithAccountDeleting(account("second"))
	s.WithProfileDeleting(profile("first")).WithProfileDeleting(profile("second"))

	// A profile: both hooks; an error of the second stops the deletion.
	p, err := s.CreateProfile(ctx, ownerSess, model.ProfileInput{Name: str("Kind")})
	if err != nil {
		t.Fatal(err)
	}
	fail = errors.New("refused")
	if err := s.DeleteProfile(ctx, ownerSess, p.ID, nil); !errors.Is(err, fail) {
		t.Fatalf("delete with a refusing hook: %v", err)
	}
	if listed, _ := s.ListProfiles(ctx, ownerSess); !slices.ContainsFunc(listed, func(x model.Profile) bool { return x.ID == p.ID }) {
		t.Error("a refused deletion deleted the profile")
	}
	fail = nil
	if err := s.DeleteProfile(ctx, ownerSess, p.ID, nil); err != nil {
		t.Fatal(err)
	}
	if want := []string{"first", "second", "first", "second"}; !slices.Equal(calls, want) {
		t.Errorf("profile hooks = %v, want %v", calls, want)
	}

	// An account: both hooks in the transaction, both after-functions after the commit.
	inv, err := s.CreateInvitation(ctx, ownerSess.Account, model.InvitationRequest{Note: "Oma", MaxRating: 12, LibraryIDs: []int64{lib}})
	if err != nil {
		t.Fatal(err)
	}
	guest, _, err := s.AcceptInvitation(fresh(), model.AcceptInvitation{Token: inv.Token, Email: "oma@example.ch", Password: "oma-password-1", ProfileName: "Oma"}, "ua")
	if err != nil {
		t.Fatal(err)
	}
	calls = nil
	fail = errors.New("refused")
	if err := s.DeleteAccount(ctx, guest.Account.ID, nil); !errors.Is(err, fail) {
		t.Fatalf("delete with a refusing hook: %v", err)
	}
	if want := []string{"first", "second"}; !slices.Equal(calls, want) {
		t.Errorf("refused account deletion ran %v, want %v and nothing after", calls, want)
	}
	if n, err := s.read.CountProfilesByAccount(ctx, guest.Account.ID); err != nil || n != 1 {
		t.Errorf("a refused deletion deleted the account: %d profiles, %v", n, err)
	}
	calls, fail = nil, nil
	if err := s.DeleteAccount(ctx, guest.Account.ID, nil); err != nil {
		t.Fatal(err)
	}
	if want := []string{"first", "second", "first after", "second after"}; !slices.Equal(calls, want) {
		t.Errorf("account hooks = %v, want %v", calls, want)
	}
}
