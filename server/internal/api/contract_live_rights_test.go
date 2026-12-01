package api

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
)

// Contract 1.46.0 (concept 28 stage 1a): the switch «Live-TV» of account, profile and invitation
// and the decision SessionInfo.live (rule 12). The server decides: effective only with both
// switches; a profile may keep its switch beyond the account's, then it is capped (liveCapped). Only
// the value tv counts here: since contract 1.51.0 liveCapped also names timeshift, which the
// fixture's accounts do not have.
func TestContractLiveRights(t *testing.T) {
	pf := newProfileFixture(t)
	f, h := pf.f, pf.h
	// The fixture grants live TV to three profiles (grantLive); this test starts from the factory
	// setting of the table instead.
	for _, q := range []string{`UPDATE accounts SET can_live_tv = 0`, `UPDATE profiles SET can_live_tv = 0`} {
		if _, err := f.DB.Write.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	type rights struct {
		Live *struct {
			TV     bool   `json:"tv"`
			Reason string `json:"reason"`
		} `json:"live"`
	}
	session := func(token string) (bool, string) {
		t.Helper()
		rec := send(t, h, http.MethodGet, BasePath+"/auth/session", token, "", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("session %s = %d %s", token, rec.Code, rec.Body.String())
		}
		var r rights
		decode(t, rec, &r)
		if r.Live == nil {
			t.Fatalf("session %s without live", token)
		}
		return r.Live.TV, r.Live.Reason
	}
	type profile struct {
		CanLiveTv  *bool    `json:"canLiveTv"`
		LiveCapped []string `json:"liveCapped"`
	}
	patchProfile := func(token string, id int64, body string) (int, profile) {
		t.Helper()
		rec := send(t, h, http.MethodPatch, BasePath+fmt.Sprintf("/profiles/%d", id), token, body, nil)
		var p profile
		if rec.Code == http.StatusOK {
			decode(t, rec, &p)
		}
		return rec.Code, p
	}
	// The fixture's accounts and profiles carry the factory setting of the table: everything off.
	if tv, reason := session("p18"); tv || reason != "account_not_allowed" {
		t.Errorf("owner before = %v %q", tv, reason)
	}
	if rec := send(t, h, http.MethodGet, BasePath+"/auth/session", "none", "", nil); rec.Code == http.StatusOK {
		var r rights
		decode(t, rec, &r)
		if r.Live != nil {
			t.Error("session without a profile carries live")
		}
	}
	// The administrator sets the cap, also on an administrator account (only that field).
	if rec := send(t, h, http.MethodPatch, BasePath+fmt.Sprintf("/admin/accounts/%d", f.Account.ID), "p18", `{"live":{"tv":true}}`, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("account live on = %d %s", rec.Code, rec.Body.String())
	}
	if tv, reason := session("p18"); tv || reason != "profile_not_allowed" {
		t.Errorf("owner with the account's switch = %v %q", tv, reason)
	}
	// The primary profile sets the profiles' switches; the rating stays out of it.
	if code, p := patchProfile("p18", f.P18.ID, `{"canLiveTv":true}`); code != http.StatusOK || p.CanLiveTv == nil || !*p.CanLiveTv || slices.Contains(p.LiveCapped, "tv") {
		t.Fatalf("own profile on = %d %+v", code, p)
	}
	if tv, reason := session("p18"); !tv || reason != "" {
		t.Errorf("owner with both switches = %v %q", tv, reason)
	}
	if code, p := patchProfile("p18", f.P6.ID, `{"canLiveTv":true,"maxRating":12}`); code != http.StatusOK || !*p.CanLiveTv {
		t.Errorf("profile aged 6 on = %d %+v", code, p)
	}
	if tv, _ := session("p6"); !tv {
		t.Error("profile with an age limit and both switches has no live TV")
	}
	// A profile that is not the primary one changes nothing (403 as today, 08 3.10).
	if code, _ := patchProfile("p6", f.P6.ID, `{"canLiveTv":false}`); code != http.StatusForbidden {
		t.Errorf("profile changes its own switch = %d", code)
	}
	// Beyond the cap: the guest account has no switch, its primary profile may store its own.
	if code, p := patchProfile("pg", f.PG.ID, `{"canLiveTv":true}`); code != http.StatusOK || !*p.CanLiveTv ||
		!slices.Contains(p.LiveCapped, "tv") {
		t.Errorf("guest profile beyond the cap = %d %+v", code, p)
	}
	if tv, reason := session("pg"); tv || reason != "account_not_allowed" {
		t.Errorf("guest = %v %q", tv, reason)
	}
	// The account list and the invitations carry the switch.
	rec := send(t, h, http.MethodGet, BasePath+"/admin/accounts", "p18", "", nil)
	var accounts []struct {
		ID   int64 `json:"id"`
		Live *struct {
			TV bool `json:"tv"`
		} `json:"live"`
	}
	decode(t, rec, &accounts)
	for _, a := range accounts {
		if a.Live == nil || a.Live.TV != (a.ID == f.Account.ID) {
			t.Errorf("account %d live = %+v", a.ID, a.Live)
		}
	}
	rec = send(t, h, http.MethodPost, BasePath+"/admin/invitations", "p18", `{"maxRating":18,"allLibraries":true,"live":{"tv":true}}`, nil)
	var inv struct {
		Live *struct {
			TV bool `json:"tv"`
		} `json:"live"`
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("invitation = %d %s", rec.Code, rec.Body.String())
	}
	decode(t, rec, &inv)
	if inv.Live == nil || !inv.Live.TV {
		t.Errorf("invitation live = %+v", inv.Live)
	}
	// Taking the account's switch away applies at the next request.
	if rec := send(t, h, http.MethodPatch, BasePath+fmt.Sprintf("/admin/accounts/%d", f.Account.ID), "p18", `{"live":{"tv":false}}`, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("account live off = %d %s", rec.Code, rec.Body.String())
	}
	if tv, reason := session("p6"); tv || reason != "account_not_allowed" {
		t.Errorf("profile after the account lost the switch = %v %q", tv, reason)
	}
}
