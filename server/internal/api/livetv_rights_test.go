package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// recordingLive is a LiveService that answers Enabled from the rights the session carries and
// records the session hooks; the rest is not reached by these tests.
type recordingLive struct {
	LiveService // nil: a call outside the hooks panics, so a test notices it
	mu          sync.Mutex
	sessions    []int64
	accounts    []int64
	profiles    []int64
}

func (l *recordingLive) Enabled(_ *http.Request, s model.Session) bool {
	return s.Account.LiveTV && s.Profile.LiveTV
}

func (l *recordingLive) EndSession(_ context.Context, id int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sessions = append(l.sessions, id)
}

func (l *recordingLive) EndAccount(_ context.Context, id int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.accounts = append(l.accounts, id)
}

func (l *recordingLive) EndProfile(_ context.Context, id int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.profiles = append(l.profiles, id)
}

// newLiveRightsEnv is newAuthEnv with a recording live service, after the setup wizard: it returns
// the owner's cookie.
func newLiveRightsEnv(t *testing.T) (*authEnv, *recordingLive, *http.Cookie) {
	t.Helper()
	e := newAuthEnv(t)
	live := &recordingLive{}
	e.h = NewHandler(Options{
		Version: "test", Started: time.Now(), Logger: slog.New(slog.DiscardHandler), Web: http.NotFoundHandler(),
		Auth: e.auth, Profiles: e.auth, Access: e.auth, Admin: e.adm, Live: live,
	})
	rec := e.call(t, http.MethodPost, "/api/v1/setup", setupBody(), nil)
	wantStatus(t, rec, http.StatusCreated)
	var info gen.SessionInfo
	decodeJSON(t, rec.Body.Bytes(), &info)
	if info.LiveTv == nil || !*info.LiveTv || info.Profile == nil || info.Profile.LiveTv == nil || !*info.Profile.LiveTv {
		t.Fatalf("setup answer liveTv = %v, profile %+v; want both on (the owner watches TV)", info.LiveTv, info.Profile)
	}
	return e, live, sessionCookie(t, rec)
}

func decodeJSON(t *testing.T, data []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("decode %s: %v", data, err)
	}
}

// K31-F-60 (concept 31 section 14): SessionInfo.liveTv comes from the live service (rule 12), and
// without it the answer is false; without an active profile the field is absent.
func TestLiveTVSessionInfo(t *testing.T) {
	t.Parallel()
	e, _, cookie := newLiveRightsEnv(t)
	session := func(h http.Handler) gen.SessionInfo {
		t.Helper()
		saved := e.h
		e.h = h
		defer func() { e.h = saved }()
		rec := e.call(t, http.MethodGet, "/api/v1/auth/session", nil, cookie)
		wantStatus(t, rec, http.StatusOK)
		var info gen.SessionInfo
		decodeJSON(t, rec.Body.Bytes(), &info)
		return info
	}
	if info := session(e.h); info.LiveTv == nil || !*info.LiveTv {
		t.Errorf("getSession with the service: liveTv = %v, want true", info.LiveTv)
	}
	without := NewHandler(Options{Version: "test", Started: time.Now(), Logger: slog.New(slog.DiscardHandler), Web: http.NotFoundHandler(),
		Auth: e.auth, Profiles: e.auth, Access: e.auth, Admin: e.adm})
	if info := session(without); info.LiveTv == nil || *info.LiveTv {
		t.Errorf("getSession without the service: liveTv = %v, want false", info.LiveTv)
	}
	if got := toSessionInfo(model.Session{Account: model.Account{ID: 1, LiveTV: true}}); got.LiveTv != nil {
		t.Errorf("session info without a profile carries liveTv %v", *got.LiveTv)
	}
}

// K31-F-60: the two steps through the contract: the account's right (administrator), the
// profile's switch (primary profile, also for a child), 422 liveTv account_not_allowed without the
// account's right, and the session hooks that end running TV streams.
func TestLiveTVRightsThroughTheContract(t *testing.T) {
	t.Parallel()
	e, live, cookie := newLiveRightsEnv(t)
	var me gen.SessionInfo
	decodeJSON(t, e.call(t, http.MethodGet, "/api/v1/auth/session", nil, cookie).Body.Bytes(), &me)
	accountID := me.Account.Id

	// A child profile with TV switched on by the primary profile.
	rec := e.call(t, http.MethodPost, "/api/v1/profiles", map[string]any{"name": "Kind", "maxRating": 6, "liveTv": true}, cookie)
	wantStatus(t, rec, http.StatusCreated)
	var child gen.Profile
	decodeJSON(t, rec.Body.Bytes(), &child)
	if child.LiveTv == nil || !*child.LiveTv {
		t.Fatalf("child profile = %+v; want liveTv on", child)
	}
	rec = e.call(t, http.MethodPost, "/api/v1/profiles", map[string]any{"name": "Teen", "maxRating": 12}, cookie)
	wantStatus(t, rec, http.StatusCreated)
	var teen gen.Profile
	decodeJSON(t, rec.Body.Bytes(), &teen)
	if teen.LiveTv == nil || *teen.LiveTv {
		t.Errorf("profile aged 12 without liveTv = %v; want off", teen.LiveTv)
	}

	// The administrator takes the right away from the own account: TV streams of the account end.
	rec = e.call(t, http.MethodPatch, fmt.Sprintf("/api/v1/admin/accounts/%d", accountID), map[string]any{"liveTv": false}, cookie)
	wantStatus(t, rec, http.StatusNoContent)
	if !slices.Contains(live.accounts, accountID) {
		t.Errorf("EndAccount calls = %v, want %d", live.accounts, accountID)
	}
	rec = e.call(t, http.MethodGet, "/api/v1/admin/accounts", nil, cookie)
	wantStatus(t, rec, http.StatusOK)
	var accounts []gen.AdminAccount
	decodeJSON(t, rec.Body.Bytes(), &accounts)
	if len(accounts) != 1 || accounts[0].LiveTv == nil || *accounts[0].LiveTv {
		t.Errorf("listAccounts = %+v; want the owner with liveTv off", accounts)
	}
	var after gen.SessionInfo
	decodeJSON(t, e.call(t, http.MethodGet, "/api/v1/auth/session", nil, cookie).Body.Bytes(), &after)
	if after.LiveTv == nil || *after.LiveTv {
		t.Errorf("session after the withdrawal: liveTv = %v, want false", after.LiveTv)
	}

	// Without the account's right a profile cannot switch it on; switching off works and ends the
	// profile's streams.
	path := fmt.Sprintf("/api/v1/profiles/%d", teen.Id)
	rec = e.call(t, http.MethodPatch, path, map[string]any{"liveTv": true}, cookie)
	wantStatus(t, rec, http.StatusUnprocessableEntity)
	if !slices.Contains(fieldErrors(t, rec), "liveTv account_not_allowed") {
		t.Errorf("switching on without the account's right = %s", rec.Body.String())
	}
	rec = e.call(t, http.MethodPatch, fmt.Sprintf("/api/v1/profiles/%d", child.Id), map[string]any{"liveTv": false}, cookie)
	wantStatus(t, rec, http.StatusOK)
	if !slices.Contains(live.profiles, child.Id) {
		t.Errorf("EndProfile calls = %v, want %d", live.profiles, child.Id)
	}
	// Back on for the account, an administrator account takes liveTv alone.
	rec = e.call(t, http.MethodPatch, fmt.Sprintf("/api/v1/admin/accounts/%d", accountID), map[string]any{"liveTv": true}, cookie)
	wantStatus(t, rec, http.StatusNoContent)
	rec = e.call(t, http.MethodPatch, path, map[string]any{"liveTv": true}, cookie)
	wantStatus(t, rec, http.StatusOK)

	// An invitation without liveTv hands out none, one with it does.
	for _, tc := range []struct {
		body map[string]any
		want bool
	}{
		{map[string]any{"maxRating": 18, "allLibraries": true}, false},
		{map[string]any{"maxRating": 12, "allLibraries": true, "liveTv": true}, true},
	} {
		rec = e.call(t, http.MethodPost, "/api/v1/admin/invitations", tc.body, cookie)
		wantStatus(t, rec, http.StatusCreated)
		var inv gen.InvitationCreated
		decodeJSON(t, rec.Body.Bytes(), &inv)
		if inv.LiveTv == nil || *inv.LiveTv != tc.want {
			t.Errorf("invitation %v: liveTv = %v, want %v", tc.body, inv.LiveTv, tc.want)
		}
	}
	rec = e.call(t, http.MethodGet, "/api/v1/admin/invitations", nil, cookie)
	wantStatus(t, rec, http.StatusOK)
	var invitations []gen.Invitation
	decodeJSON(t, rec.Body.Bytes(), &invitations)
	var on int
	for _, inv := range invitations {
		if inv.LiveTv != nil && *inv.LiveTv {
			on++
		}
	}
	if len(invitations) != 2 || on != 1 {
		t.Errorf("listInvitations = %d invitations, %d with liveTv; want 2 and 1", len(invitations), on)
	}

	// Switching the profile and logging out end the session's TV streams.
	rec = e.call(t, http.MethodPost, fmt.Sprintf("/api/v1/auth/profiles/%d/select", child.Id), map[string]any{}, cookie)
	wantStatus(t, rec, http.StatusOK)
	var switched gen.SessionInfo
	decodeJSON(t, rec.Body.Bytes(), &switched)
	if switched.LiveTv == nil || *switched.LiveTv {
		t.Errorf("selectProfile of the switched-off child: liveTv = %v, want false", switched.LiveTv)
	}
	rec = e.call(t, http.MethodPost, "/api/v1/auth/logout", nil, cookie)
	wantStatus(t, rec, http.StatusNoContent)
	if len(live.sessions) != 2 {
		t.Errorf("EndSession calls = %v; want one for the switch and one for the logout", live.sessions)
	}
}

// Deleting a profile ends its TV streams (review finding 17, concept 31 section 14).
func TestLiveTVDeleteProfileEndsStreams(t *testing.T) {
	e, live, cookie := newLiveRightsEnv(t)
	rec := e.call(t, http.MethodPost, "/api/v1/profiles", map[string]any{"name": "Gast", "maxRating": 12, "liveTv": true}, cookie)
	wantStatus(t, rec, http.StatusCreated)
	var guest gen.Profile
	decodeJSON(t, rec.Body.Bytes(), &guest)
	rec = e.call(t, http.MethodDelete, fmt.Sprintf("/api/v1/profiles/%d", guest.Id), nil, cookie)
	wantStatus(t, rec, http.StatusNoContent)
	live.mu.Lock()
	defer live.mu.Unlock()
	if !slices.Contains(live.profiles, guest.Id) {
		t.Errorf("EndProfile calls = %v, want %d", live.profiles, guest.Id)
	}
}

// Switching a profile's TV right off ends its TV streams even when the recheck of the open
// streams fails afterwards.
func TestLiveTVProfileOffEndsStreamsBeforeTheRecheck(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t)
	live := &recordingLive{}
	e.h = NewHandler(Options{
		Version: "test", Started: time.Now(), Logger: slog.New(slog.DiscardHandler), Web: http.NotFoundHandler(),
		Auth: e.auth, Profiles: e.auth, Access: e.auth, Admin: e.adm, Live: live, Playback: failingRecheck{},
	})
	rec := e.call(t, http.MethodPost, "/api/v1/setup", setupBody(), nil)
	wantStatus(t, rec, http.StatusCreated)
	cookie := sessionCookie(t, rec)
	rec = e.call(t, http.MethodPost, "/api/v1/profiles", map[string]any{"name": "Kind", "maxRating": 6, "liveTv": true}, cookie)
	wantStatus(t, rec, http.StatusCreated)
	var child gen.Profile
	decodeJSON(t, rec.Body.Bytes(), &child)
	e.call(t, http.MethodPatch, fmt.Sprintf("/api/v1/profiles/%d", child.Id), map[string]any{"liveTv": false}, cookie)
	live.mu.Lock()
	defer live.mu.Unlock()
	if !slices.Contains(live.profiles, child.Id) {
		t.Errorf("EndProfile calls = %v, want %d", live.profiles, child.Id)
	}
}
