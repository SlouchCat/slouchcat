package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/visibility"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
	"github.com/slouchcat/slouchcat/server/internal/wishes"
)

// Concept 29 table 8.1, ADR 0057: in sandbox mode («Testbetrieb») a wish, the review of a wish, its
// retry and the opening of Seerr users are refused with 409 sandbox, before anything is stored or
// sent to Seerr.

// sandboxed rebuilds the handler of the wish contract with the wishes in sandbox mode.
func (c *wishContract) sandboxed(on bool) {
	log := vistest.Logger()
	o := c.pf.opts
	o.Wishes = wishes.New(c.f.DB, c.pf.admin, c.pf.queue, log, wishes.WithLibrary(visibility.New(c.f.DB, log)),
		wishes.WithTitles(c.titles), wishes.WithSandbox(on))
	o.now = c.now
	c.h = NewHandler(o)
}

// seerrWritesOf counts the calls of the Seerr fake that are not a GET.
func (c wishContract) seerrWritesOf() int {
	n := 0
	for _, call := range c.fake.CallLog() {
		if !strings.HasPrefix(call.Route, http.MethodGet+" ") {
			n++
		}
	}
	return n
}

func TestSandboxWishesRefused(t *testing.T) {
	c := newWishContract(t)
	f := c.f
	c.exec(`INSERT INTO wishes (id, media, tmdb_id, title, origin, state, seerr_user_id, seerr_request_id, created_at, updated_at)
	        VALUES (7101, 'movie', ?, 'Wunsch Zwoelf', 'slouchcat', 'pending', ?, 51, 1, 2)`, tmdbMissing12, contractSharedID)
	c.exec(`INSERT INTO wishes (id, media, tmdb_id, title, origin, state, fail_reason, seerr_user_id, created_at, updated_at, closed_at)
	        VALUES (7102, 'movie', 9016, 'Wunsch Sechzehn', 'slouchcat', 'failed', 'quota', ?, 1, 2, 2)`, contractSharedID)
	// Both belong to P12, so the list of P18 below holds only what createWish would have stored.
	c.exec(`INSERT INTO wish_requesters (wish_id, profile_id, account_id, role, created_at) VALUES (7101, ?, ?, 'owner', 1), (7102, ?, ?, 'owner', 1)`,
		f.P12.ID, f.P12.AccountID, f.P12.ID, f.P12.AccountID)
	c.sandboxed(true)
	c.fake.ResetCalls()

	body := fmt.Sprintf(`{"media":"movie","tmdbId":%d}`, tmdbMissing0)
	c.expect("p18", http.MethodPost, "/wishes", body, http.StatusConflict, "sandbox")
	c.expect("p18", http.MethodPost, "/admin/wishes/7101/approve", "", http.StatusConflict, "sandbox")
	c.expect("p18", http.MethodPost, "/admin/wishes/7101/decline", "", http.StatusConflict, "sandbox")
	c.expect("p18", http.MethodPost, "/admin/wishes/7102/retry", "", http.StatusConflict, "sandbox")
	c.expect("p18", http.MethodPost, fmt.Sprintf("/admin/wishes/accounts/%d/provision", f.P12.AccountID), "", http.StatusConflict, "sandbox")
	c.expect("p18", http.MethodPost, "/admin/wishes/accounts/provision", "", http.StatusConflict, "sandbox")
	if n := c.seerrWritesOf(); n != 0 {
		t.Errorf("seerr saw %d writes: %+v", n, c.fake.CallLog())
	}

	// The refused wish was never stored: the title has no wish, the two wishes above are unchanged.
	var n int
	if err := f.DB.Read.QueryRow(`SELECT count(*) FROM wishes WHERE tmdb_id = ?`, tmdbMissing0).Scan(&n); err != nil || n != 0 {
		t.Errorf("wishes of the refused title = %d, %v", n, err)
	}
	if err := f.DB.Read.QueryRow(`SELECT count(*) FROM wishes WHERE (id = 7101 AND state = 'pending') OR (id = 7102 AND state = 'failed')`).Scan(&n); err != nil || n != 2 {
		t.Errorf("unchanged wishes = %d, %v", n, err)
	}
	list := c.expect("p18", http.MethodGet, "/wishes", "", http.StatusOK, "")
	if items, _ := list["items"].([]any); len(items) != 0 {
		t.Errorf("wishes after the refused createWish = %v", list)
	}

	// With the switch off the same wish is created and sent to Seerr.
	c.sandboxed(false)
	c.expect("p18", http.MethodPost, "/wishes", body, http.StatusCreated, "")
	if n := c.fake.Calls("POST /request"); n != 1 {
		t.Errorf("switch off: POST /request %d times, want 1", n)
	}
}
