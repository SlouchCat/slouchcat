package auth

import (
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The list of invitations shows what each hands to its account: the request right and a custom
// wish limit as stored (concept 25), not the zero values of the row it was built from.
func TestListInvitationsCarriesTheWishSettings(t *testing.T) {
	t.Parallel()
	s, _ := newService(t)
	sess, _ := owner(t, s)
	on := true
	created, err := s.CreateInvitation(ctxOn(deviceA), sess.Account, model.InvitationRequest{
		MaxRating: 18, AllLibraries: true, CanRequest: &on,
		WishLimit: &model.InvitationWishLimit{Mode: model.WishLimitCustom,
			Movie: &model.WishLimit{Limit: 3, Days: 7}, TV: &model.WishLimit{Limit: 2, Days: 14}},
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.ListInvitations(ctxOn(deviceA))
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != created.ID {
		t.Fatalf("list = %+v", list)
	}
	got := list[0]
	if !got.CanRequest || got.WishLimit.Mode != model.WishLimitCustom ||
		got.WishLimit.Movie == nil || *got.WishLimit.Movie != (model.WishLimit{Limit: 3, Days: 7}) ||
		got.WishLimit.TV == nil || *got.WishLimit.TV != (model.WishLimit{Limit: 2, Days: 14}) {
		t.Errorf("listed invitation = canRequest %v, wish limit %+v (movie %v, tv %v)",
			got.CanRequest, got.WishLimit, got.WishLimit.Movie, got.WishLimit.TV)
	}
}
