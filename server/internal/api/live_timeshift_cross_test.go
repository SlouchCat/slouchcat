package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Cross-cutting tests of the personal timeshift (concept 28 stage 4, contract 1.51.0) over the
// services as main wires them (contract_live_fixture_test.go): the location «Timeshift»
// (storage.Manager) and the pool of session buffers. The administration of the location is the
// administration's (W-9: 403 AdminOnly, not 404) and a refused call changes nothing; the seek of a
// session follows the access rule of SM-37 (12 9.3): every cell that is not the own session with a
// running buffer answers the same 404. The cell with a buffer, and the seek that plays from it,
// need the source simulator: TestLiveTimeshiftSim (live_timeshift_sim_livetest_test.go).

// liveTimeshiftAdminCalls are the 7 operations of the location «Timeshift» (18 4.7 and M9), each
// with a body that would change the location if it got through.
func liveTimeshiftAdminCalls(other string) []liveCall {
	return []liveCall{
		{http.MethodGet, "/admin/live/storage", ""},
		{http.MethodGet, "/admin/live/storage/candidates", ""},
		{http.MethodPost, "/admin/live/storage/timeshift/validate", `{"path":"` + other + `"}`},
		{http.MethodPut, "/admin/live/storage/timeshift", `{"path":"` + other + `"}`},
		{http.MethodPatch, "/admin/live/storage/timeshift", `{"reserve":{"bytes":0,"pct":0}}`},
		{http.MethodPost, "/admin/live/storage/timeshift/check", ""},
		{http.MethodPost, "/admin/live/storage/cleanup", ""},
	}
}

// W-9 (Festlegung in the list for Marco): every profile that is not the primary profile of an
// administrator gets 403 forbidden with the same body at all 7 operations, also with the right
// «Timeshift»; the body names no folder; the location, its reserve and the other folder stay as
// they were. The owner reaches every one.
func TestLiveTimeshiftAdminOnly(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	h := pf.h
	grantTimeshift(t, pf)
	other := pf.live.storageOther
	before, beforeOrphans := liveStorageNow(t, h)
	calls := liveTimeshiftAdminCalls(other)
	var want string
	for _, c := range calls {
		for _, token := range []string{"pg", "pg18", "p6", "p12", "p0", "pa2k", "none"} {
			rec := send(t, h, c.method, BasePath+c.path, token, c.body, nil)
			if rec.Code != http.StatusForbidden || problemCode(t, rec) != "forbidden" {
				t.Errorf("%s %s as %s: %d %s, want 403 forbidden", c.method, c.path, token, rec.Code, rec.Body.String())
				continue
			}
			body := liveProblemBody(t, rec.Body.Bytes())
			if want == "" {
				want = body
			}
			if body != want {
				t.Errorf("%s %s as %s: body %s, want %s", c.method, c.path, token, body, want)
			}
			if strings.Contains(rec.Body.String(), other) || strings.Contains(rec.Body.String(), before.Path) {
				t.Errorf("%s %s as %s names a folder: %s", c.method, c.path, token, rec.Body.String())
			}
		}
		if rec := send(t, h, c.method, BasePath+c.path, "", c.body, nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a session: %d, want 401", c.method, c.path, rec.Code)
		}
	}
	after, afterOrphans := liveStorageNow(t, h)
	if after.Path != before.Path || *after.Reserve != *before.Reserve || deref(afterOrphans.LastCleanup) != deref(beforeOrphans.LastCleanup) {
		t.Errorf("a refused call changed the location: before %+v, after %+v", before, after)
	}
	if entries, err := os.ReadDir(other); err != nil || len(entries) != 0 {
		t.Errorf("a refused call wrote into %s: %v %v", other, entries, err)
	}
	// The owner reaches every operation with 200, the check of a candidate too, and no answer
	// carries a secret of a source (AK-L-245; the registry checks a folder outside the candidates,
	// review L-4); the move comes last, it changes the location.
	for _, c := range calls {
		rec := send(t, h, c.method, BasePath+c.path, "p18", c.body, nil)
		if rec.Code != http.StatusOK {
			t.Errorf("%s %s as the owner: %d %s", c.method, c.path, rec.Code, rec.Body.String())
		}
		for _, secret := range liveSecrets {
			if strings.Contains(rec.Body.String(), secret) {
				t.Errorf("%s %s as the owner carries %q", c.method, c.path, secret)
			}
		}
	}
	if got, _ := liveStorageNow(t, h); got.Path != other {
		t.Errorf("the owner's move: location %s, want %s", got.Path, other)
	}
}

// SM-37 (12 9.3) for seekLiveSession without a running buffer: the own session of a profile with
// both rights whose start failed, the same session asked by another profile of the account, by a
// profile of another account and by the second administrator, an unknown id, a malformed id and a
// profile without the right «Timeshift» all answer the 404 of an unknown session, byte for byte
// (except instance); an own ended session is 410 as at the heartbeat. Nothing of the answer names
// a buffer or a folder.
func TestLiveTimeshiftSeekMatrix(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	h := pf.h
	grantTimeshift(t, pf)
	rec := send(t, h, http.MethodPost, BasePath+"/live/sessions", "p18", `{"channelId":`+liveCh1+`}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("createLiveSession: %d %s", rec.Code, rec.Body.String())
	}
	var ls gen.LiveSession
	decode(t, rec, &ls)
	seek := func(token, id string) *httpResult {
		r := send(t, h, http.MethodPost, BasePath+"/live/sessions/"+id+"/seek", token, `{"positionDateTime":1764500000000}`, nil)
		return &httpResult{code: r.Code, body: r.Body.String(), problem: liveProblemBody(t, r.Body.Bytes())}
	}
	want := seek("p18", liveUnknownSession)
	if want.code != http.StatusNotFound || !strings.Contains(want.body, `"not_found"`) {
		t.Fatalf("unknown session: %d %s, want 404", want.code, want.body)
	}
	for name, c := range map[string]struct{ token, id string }{
		"own, no buffer (start failed)": {"p18", ls.Id},
		"other profile of the account":  {"p16", ls.Id},
		"profile without live TV":       {"p12", ls.Id},
		"other account":                 {"pg18", ls.Id},
		"second administrator":          {"pa2", ls.Id},
		"malformed id":                  {"p18", strings.ToLower(ls.Id) + "x"},
		"other profile, unknown id":     {"pg18", liveUnknownSession},
	} {
		got := seek(c.token, c.id)
		if got.code != http.StatusNotFound || got.problem != want.problem {
			t.Errorf("%s: %d %s, want the 404 of an unknown session %s", name, got.code, got.body, want.body)
		}
	}
	// Without the right «Timeshift» on the profile the own session is the same 404 (P7: only the
	// switch of the profile goes off, live TV stays).
	if _, err := pf.f.DB.Write.ExecContext(context.Background(), `UPDATE profiles SET can_live_timeshift = 0 WHERE id = ?`, pf.f.P18.ID); err != nil {
		t.Fatal(err)
	}
	if got := seek("p18", ls.Id); got.code != http.StatusNotFound || got.problem != want.problem {
		t.Errorf("own session without the right Timeshift: %d %s, want the 404 of an unknown session", got.code, got.body)
	}
	if _, err := pf.f.DB.Write.ExecContext(context.Background(), `UPDATE profiles SET can_live_timeshift = 1 WHERE id = ?`, pf.f.P18.ID); err != nil {
		t.Fatal(err)
	}
	// The own ended session: 410 as at the heartbeat.
	if rec := send(t, h, http.MethodDelete, BasePath+"/live/sessions/"+ls.Id, "p18", "", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("endLiveSession: %d %s", rec.Code, rec.Body.String())
	}
	if got := seek("p18", ls.Id); got.code != http.StatusGone {
		t.Errorf("own ended session: %d %s, want 410", got.code, got.body)
	}
	if got := seek("pg18", ls.Id); got.code != http.StatusNotFound || got.problem != want.problem {
		t.Errorf("another account's ended session: %d %s, want the 404 of an unknown session", got.code, got.body)
	}
}

// httpResult is an answer of the handler: status, body and the problem without its instance.
type httpResult struct {
	code          int
	body, problem string
}

// grantTimeshift gives the right «Timeshift» to every account and profile of the fixture that has
// «Live-TV» (grantLive: P18, PG18, PA2), as the factory setting does for an administrator and an
// adult profile (Z-4).
func grantTimeshift(t testing.TB, pf profileFixture) {
	t.Helper()
	f := pf.f
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE accounts SET can_live_timeshift = 0`, nil},
		{`UPDATE profiles SET can_live_timeshift = 0`, nil},
		{`UPDATE accounts SET can_live_timeshift = 1 WHERE id IN (?, ?, ?)`, []any{f.Account.ID, f.Guest.ID, f.Admin2.ID}},
		{`UPDATE profiles SET can_live_timeshift = 1 WHERE id IN (?, ?, ?)`, []any{f.P18.ID, f.PG18.ID, f.PA2.ID}},
	} {
		if _, err := f.DB.Write.ExecContext(context.Background(), q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
}

// liveStorageNow is the location «Timeshift» as the owner reads it, with the orphans.
func liveStorageNow(t *testing.T, h http.Handler) (gen.LiveStorageLocation, gen.LiveStorageOrphans) {
	t.Helper()
	var st gen.LiveStorage
	rec := send(t, h, http.MethodGet, BasePath+"/admin/live/storage", "p18", "", nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || rec.Code != http.StatusOK || len(st.Locations) != 1 ||
		st.Locations[0].Reserve == nil {
		t.Fatalf("getLiveStorage: %d %s %v", rec.Code, rec.Body.String(), err)
	}
	return st.Locations[0], st.Orphans
}

// segmentStub is the live service of the fixture whose every token is valid and whose segments
// answer err: what the sessions answer for a segment of a buffer whose location does not answer
// (live.Sessions.bufferSegment wraps timeshift.ErrNotResponding in it).
type segmentStub struct {
	LiveService
	err error
}

func (segmentStub) AuthorizePlay(_ context.Context, id string, tune int, _ string, _ bool) (model.LiveGrant, error) {
	return model.LiveGrant{SessionID: id, Tune: tune}, nil
}

func (s segmentStub) Segment(context.Context, model.LiveGrant, int, int64) ([]byte, <-chan struct{}, error) {
	return nil, nil, s.err
}

// A segment of a session buffer whose location «Timeshift» does not answer is still in the window:
// 503 live_storage_unavailable with Retry-After and no-store (contract 1.51.0, 08 3.1), never a
// 500 and never the 404 of a segment that is gone; a gone segment stays 404 (review L-6 of P6).
func TestLiveTimeshiftSegmentStorageUnavailable(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	path := BasePath + "/live/play/" + liveUnknownSession + "/1/seg/1073741824/3?lt=x"
	for _, c := range []struct {
		err    error
		status int
		code   string
	}{
		{fmt.Errorf("read a segment of the session buffer: %w: %w", model.ErrLiveStorageUnavailable, errors.New("timeshift: storage not responding")),
			http.StatusServiceUnavailable, "live_storage_unavailable"},
		{model.ErrNotFound, http.StatusNotFound, "not_found"},
	} {
		o := pf.opts
		o.Live = segmentStub{LiveService: pf.opts.Live, err: c.err}
		rec := sendPlain(t, NewHandler(o), path, nil)
		if rec.Code != c.status || problemCode(t, rec) != c.code {
			t.Errorf("%v: %d %s, want %d %s", c.err, rec.Code, rec.Body.String(), c.status, c.code)
		}
		if c.status == http.StatusServiceUnavailable &&
			(rec.Header().Get("Retry-After") != "5" || rec.Header().Get("Cache-Control") != "no-store") {
			t.Errorf("503 headers %v, want Retry-After 5 and no-store", rec.Header())
		}
	}
}
