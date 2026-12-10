package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
)

// Review of package 1 (failingRecheck: library_roots_handlers_test.go): a withdrawn TV right ends the account's TV streams even when the recheck of
// the playback streams that follows fails (concept 31 section 14).
func TestLiveTVEndAccountBeforeTheRecheck(t *testing.T) {
	t.Parallel()
	e, live, cookie := newLiveRightsEnv(t)
	e.h = NewHandler(Options{
		Version: "test", Started: time.Now(), Logger: slog.New(slog.DiscardHandler), Web: http.NotFoundHandler(),
		Auth: e.auth, Profiles: e.auth, Access: e.auth, Admin: e.adm, Live: live, Playback: failingRecheck{},
	})
	var me gen.SessionInfo
	decodeJSON(t, e.call(t, http.MethodGet, "/api/v1/auth/session", nil, cookie).Body.Bytes(), &me)
	rec := e.call(t, http.MethodPatch, fmt.Sprintf("/api/v1/admin/accounts/%d", me.Account.Id), map[string]any{"liveTv": false}, cookie)
	if rec.Code < http.StatusInternalServerError {
		t.Fatalf("status %d, want the recheck's failure", rec.Code)
	}
	if !slices.Contains(live.accounts, me.Account.Id) {
		t.Errorf("EndAccount calls = %v, want %d despite the failed recheck", live.accounts, me.Account.Id)
	}
}
