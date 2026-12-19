package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/auth"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/appq"
)

// endRecorder is the recording service as far as the dispatcher of the ends uses it: it records
// every end of playbacks and of an account (W-5 of the review of package 5b). Every other method
// belongs to the embedded nil interface and is never called by these handlers.
type endRecorder struct {
	RecordingService
	mu    sync.Mutex
	calls []string
}

func (r *endRecorder) add(format string, id int64) {
	r.mu.Lock()
	r.calls = append(r.calls, fmt.Sprintf(format, id))
	r.mu.Unlock()
}

func (r *endRecorder) EndLoginPlayback(_ context.Context, id int64)   { r.add("login %d", id) }
func (r *endRecorder) EndProfilePlayback(_ context.Context, id int64) { r.add("profile %d", id) }
func (r *endRecorder) EndAccountPlayback(_ context.Context, id int64) { r.add("account %d", id) }
func (r *endRecorder) EndAccount(_ context.Context, id int64) error {
	r.add("delete account %d", id)
	return nil
}

// take returns the calls so far and forgets them.
func (r *endRecorder) take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.calls
	r.calls = nil
	return out
}

// W-5: every place of the dispatcher ends the playbacks of recordings with the expected login,
// profile or account, each exactly once: a logout, a profile switch, a deleted profile, the TV right
// of a profile and of an account switched off, the end of a profile in the library (its daily limit,
// with the hook wired as in main) and the sessions auth and admin revoke. A device signed out and a
// deleted account end twice by design of auth: once before the transaction and once more after its
// commit, for a playback that started in between (auth/devices.go, code review m-2;
// auth/accounts.go); both ends are the same call.
func TestRecordingPlaybackEndsAtEveryPlace(t *testing.T) {
	pf := newProfileFixture(t)
	rec := &endRecorder{}
	o := pf.opts
	o.Recording = rec
	h := NewHandler(o)
	pf.pb.OnProfileEnd(SessionEnds{Radio: o.Radio, Recording: rec}.ProfileEnded)
	want := func(what string, calls ...string) {
		t.Helper()
		if got := rec.take(); !slices.Equal(got, calls) {
			t.Errorf("%s: calls %v, want %v", what, got, calls)
		}
	}
	ok := func(what string, r *httptest.ResponseRecorder, status int) {
		t.Helper()
		if r.Code != status {
			t.Fatalf("%s: status %d, want %d: %s", what, r.Code, status, r.Body.String())
		}
	}

	ok("logout", send(t, h, http.MethodPost, BasePath+"/auth/logout", "p16", "", nil), http.StatusNoContent)
	want("logout", fmt.Sprintf("login %d", pf.sessions["p16"].ID))

	ok("profile switch", send(t, h, http.MethodPost, fmt.Sprintf("%s/auth/profiles/%d/select", BasePath, pf.f.P12.ID), "p18", `{}`, nil), http.StatusOK)
	want("profile switch", fmt.Sprintf("login %d", pf.sessions["p18"].ID))
	pf.newSession(t, "owner", pf.f.P18)

	phone := pf.newBearerSession(t, "phone", pf.f.P18, auth.AppDevicePhone)
	ok("device signed out", send(t, h, http.MethodDelete, BasePath+"/account/devices/"+phone.DeviceID, "owner", "", nil), http.StatusNoContent)
	want("device signed out", fmt.Sprintf("login %d", phone.ID), fmt.Sprintf("login %d", phone.ID))

	ok("TV right of a profile off", send(t, h, http.MethodPatch, fmt.Sprintf("%s/profiles/%d", BasePath, pf.f.P12.ID), "owner",
		`{"liveTv":false}`, nil), http.StatusOK)
	want("TV right of a profile off", fmt.Sprintf("profile %d", pf.f.P12.ID))

	ok("TV right of an account off", send(t, h, http.MethodPatch, fmt.Sprintf("%s/admin/accounts/%d", BasePath, pf.f.Guest.ID), "owner",
		`{"liveTv":false}`, nil), http.StatusNoContent)
	want("TV right of an account off", fmt.Sprintf("account %d", pf.f.Guest.ID))

	row, err := appq.New(pf.f.DB.Write).InsertProfile(context.Background(), appq.InsertProfileParams{
		AccountID: pf.f.Account.ID, Name: "Aufnahme Kind", MaxRating: 6, Language: "de", AllLibraries: 1, AudioLanguages: "[]",
		SubtitleMode: "forced", SubtitleLanguages: "[]", Now: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	ok("profile deleted", send(t, h, http.MethodDelete, fmt.Sprintf("%s/profiles/%d", BasePath, row.ID), "owner", "", nil), http.StatusNoContent)
	want("profile deleted", fmt.Sprintf("profile %d", row.ID))

	ok("account deleted", send(t, h, http.MethodDelete, fmt.Sprintf("%s/admin/accounts/%d", BasePath, pf.f.Guest.ID), "owner", "", nil), http.StatusNoContent)
	want("account deleted", fmt.Sprintf("delete account %d", pf.f.Guest.ID), fmt.Sprintf("delete account %d", pf.f.Guest.ID))

	ends := SessionEnds{Recording: rec}
	if err := ends.ProfileEnded(context.Background(), pf.f.P16.ID, model.StoppedByLimit); err != nil {
		t.Fatal(err)
	}
	want("daily limit in the library", fmt.Sprintf("profile %d", pf.f.P16.ID))
	if err := ends.ProfileEnded(context.Background(), pf.f.P16.ID, model.StoppedByRevoked); err != nil {
		t.Fatal(err)
	}
	want("the library's end before a deletion (DeletedProfile ends it)")
	ends.Revoked(context.Background(), []int64{41, 42})
	want("revoked by auth or admin", "login 41", "login 42")
}
