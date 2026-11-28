package wishes

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/arr"
	"github.com/slouchcat/slouchcat/server/internal/arr/arrtest"
	"github.com/slouchcat/slouchcat/server/internal/auth"
	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/ratelimit"
	"github.com/slouchcat/slouchcat/server/internal/seerr"
	"github.com/slouchcat/slouchcat/server/internal/seerr/seerrtest"
)

// Concept 29 table 8.1, ADR 0057: in sandbox mode («Testbetrieb») nothing is written to Seerr,
// Radarr or Sonarr. The jobs end skipped, the calls from the administration and createWish are
// refused, and a local change keeps its local effect without a sync, a failure state or a job.

// seerrWrites counts the calls of the Seerr fake that are not a GET.
func seerrWrites(f *seerrtest.Server) int {
	n := 0
	for _, c := range f.CallLog() {
		if !strings.HasPrefix(c.Route, http.MethodGet+" ") {
			n++
		}
	}
	return n
}

// runByWorker runs one job of typ with payload through a real worker on the fixture's database and
// returns the job when its first attempt has ended.
func runByWorker(t *testing.T, f *fixture, typ, payload string, h jobs.Handler) jobs.Job {
	t.Helper()
	q := jobs.NewQueue(f.db.Write, nil)
	id, err := q.Enqueue(f.ctx, jobs.NewJob{Type: typ, Payload: []byte(payload), MaxAttempts: 3,
		IdempotencyKey: fmt.Sprintf("sandbox-test:%s:%d", typ, time.Now().UnixNano())})
	if err != nil {
		t.Fatal(err)
	}
	w := jobs.NewWorker(q, "sandbox-test", f.log)
	w.Handle(typ, h)
	ctx, cancel := context.WithCancel(f.ctx)
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		j, err := q.Get(f.ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if j.Attempts > 0 && j.State != jobs.StateRunning {
			return j
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s stays %s", typ, j.State)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// assertSkipped checks that the worker ended the job skipped: done, one attempt, no error.
func assertSkipped(t *testing.T, j jobs.Job) {
	t.Helper()
	if j.State != jobs.StateDone || !j.Skipped || j.Attempts != 1 || j.LastError != "" {
		t.Errorf("%s = state %s, skipped %v, attempts %d, error %q; want done and skipped", j.Type, j.State, j.Skipped, j.Attempts, j.LastError)
	}
}

func (r *rfix) sandbox() {
	r.fixture.rebuild(WithLibrary(r.lib), WithTitles(r.titles), WithNotifier(r.note), WithClock(r.clock.now), WithSandbox(true))
}

// wishes.submit ends skipped; the queued wish stays as it was and nothing reaches Seerr. With the
// switch off the same job sends the request.
func TestSandboxSubmitJobSkipped(t *testing.T) {
	r := newRequestFixture(t)
	r.fake.SetFailure("*", seerrtest.Failure{Status: 503})
	res := r.create(r.marco, film(matrix)) // stays queued for the outbox
	r.fake.SetFailure("*", seerrtest.Failure{})
	r.fake.ResetCalls()
	before := r.wish(res.Wish.ID)
	if before.State != model.WishQueued {
		t.Fatalf("wish = %+v, want queued", before.Wish)
	}
	r.sandbox()
	payload := fmt.Sprintf(`{"wishId":%d}`, res.Wish.ID)
	assertSkipped(t, runByWorker(t, r.fixture, JobSubmit, payload, r.svc.handleSubmit))
	if n := len(r.fake.CallLog()); n != 0 {
		t.Errorf("seerr saw %d calls: %+v", n, r.fake.CallLog())
	}
	if after := r.wish(res.Wish.ID); !reflect.DeepEqual(before, after) {
		t.Errorf("wish changed:\nbefore %+v\nafter  %+v", before, after)
	}

	r.rebuild()
	if err := r.submitJob(res.Wish.ID); err != nil {
		t.Fatal(err)
	}
	if n := r.fake.Calls("POST /request"); n != 1 {
		t.Errorf("switch off: POST /request %d times, want 1", n)
	}
}

// Withdrawing works locally (the wish is withdrawn and waits for the deletion in Seerr), but no
// job is queued; a copied wishes.withdraw ends skipped and the request stays in Seerr. With the
// switch off the job deletes it.
func TestSandboxWithdrawJobSkipped(t *testing.T) {
	r := newRequestFixture(t)
	res := r.create(r.marco, film(matrix))
	reqID := r.wish(res.Wish.ID).SeerrRequestID
	r.clearQueue()
	r.fake.ResetCalls()
	r.sandbox()
	if err := r.svc.WithdrawWish(r.ctx, r.marco, res.Wish.ID); err != nil {
		t.Fatalf("withdraw in sandbox mode = %v", err)
	}
	if w := r.wish(res.Wish.ID); w.State != model.WishWithdrawn {
		t.Errorf("wish = %+v, want withdrawn", w.Wish)
	}
	if n := r.queue.count(JobWithdraw); n != 0 {
		t.Errorf("%d withdraw jobs queued", n)
	}
	before := r.wish(res.Wish.ID)
	payload := fmt.Sprintf(`{"wishId":%d}`, res.Wish.ID)
	assertSkipped(t, runByWorker(t, r.fixture, JobWithdraw, payload, r.svc.handleWithdraw))
	if n := len(r.fake.CallLog()); n != 0 {
		t.Errorf("seerr saw %d calls: %+v", n, r.fake.CallLog())
	}
	if _, ok := r.fake.Request(reqID); !ok {
		t.Error("the request is gone from seerr")
	}
	if after := r.wish(res.Wish.ID); !reflect.DeepEqual(before, after) {
		t.Errorf("wish changed:\nbefore %+v\nafter  %+v", before, after)
	}

	r.rebuild()
	if err := r.svc.handleWithdraw(r.ctx, &jobs.Job{Type: JobWithdraw, Payload: []byte(payload)}); err != nil {
		t.Fatal(err)
	}
	if n := r.fake.Calls("DELETE /request/{id}"); n != 1 {
		t.Errorf("switch off: DELETE %d times, want 1: %+v", n, r.fake.CallLog())
	}
}

// seerr.provision ends skipped: no user is opened and the account's mapping stays as it was. With
// the switch off the same job opens the user.
func TestSandboxProvisionJobSkipped(t *testing.T) {
	f := newFixture(t)
	f.refresh()
	f.fake.ResetCalls()
	before := f.mapping(2)
	f.rebuild(WithSandbox(true))
	payload := `{"accountId":2,"intent":"open","linkedBy":"admin","setBy":1}`
	assertSkipped(t, runByWorker(t, f, JobProvision, payload, f.svc.handleProvision))
	if n := seerrWrites(f.fake); n != 0 {
		t.Errorf("seerr saw %d writes: %+v", n, f.fake.CallLog())
	}
	if after := f.mapping(2); !reflect.DeepEqual(before, after) {
		t.Errorf("mapping changed:\nbefore %+v\nafter  %+v", before, after)
	}

	f.rebuild()
	if err := f.svc.handleProvision(f.ctx, &jobs.Job{Type: JobProvision, Payload: []byte(payload)}); err != nil {
		t.Fatal(err)
	}
	if n := f.fake.Calls("POST /user"); n != 1 {
		t.Errorf("switch off: POST /user %d times, want 1", n)
	}
}

// wishes.tag ends skipped: no tag is created or attached and no tag row is written. With the
// switch off the same run sets the tag.
func TestSandboxTagJobSkipped(t *testing.T) {
	f := newArrFixture(t)
	f.radarr.AddMovie(arrtest.Movie{ID: 11, TMDBID: 603, Title: "The Matrix"})
	f.wish(1, "movie", 603, "processing", "slouchcat", 2)
	arrOpts := WithArrOptions(arr.WithLimiter(ratelimit.New("arr-test", 1000, 100)), arr.WithTimeout(time.Second))
	f.rebuild(WithClock(f.clock), arrOpts, WithSandbox(true))
	assertSkipped(t, runByWorker(t, f.fixture, JobTag, `{}`, f.svc.handleTags))
	if n := len(f.radarr.CallLog()) + len(f.sonarr.CallLog()); n != 0 {
		t.Errorf("radarr and sonarr saw %d calls", n)
	}
	if n := f.count(`SELECT count(*) FROM wish_tags`); n != 0 {
		t.Errorf("%d tag rows written", n)
	}

	f.rebuild(WithClock(f.clock), arrOpts)
	f.tagRun()
	if f.radarr.Calls("POST /api/v3/tag") != 1 || f.radarr.Calls("PUT /api/v3/movie/editor") != 1 {
		t.Errorf("switch off: radarr calls = %+v", f.radarr.CallLog())
	}
}

// createWish is refused before anything is stored or asked: no wish, no history entry (the hourly
// count stays), no job, no call. With the switch off the same wish is created and sent.
func TestSandboxCreateWishRefused(t *testing.T) {
	r := newRequestFixture(t)
	r.fake.ResetCalls()
	r.sandbox()
	if _, err := r.svc.CreateWish(r.ctx, r.marco, film(matrix)); !errors.Is(err, model.ErrSandbox) {
		t.Fatalf("createWish in sandbox mode = %v, want model.ErrSandbox", err)
	}
	if n := r.count(`SELECT count(*) FROM wishes`); n != 0 {
		t.Errorf("%d wishes stored", n)
	}
	if n := r.count(`SELECT count(*) FROM wish_events`); n != 0 {
		t.Errorf("%d wish events stored (the hourly count)", n)
	}
	r.queue.mu.Lock()
	queued := len(r.queue.jobs)
	r.queue.mu.Unlock()
	if queued != 0 {
		t.Errorf("%d jobs queued", queued)
	}
	if n := len(r.fake.CallLog()); n != 0 {
		t.Errorf("seerr saw %d calls", n)
	}

	r.rebuild()
	r.create(r.marco, film(matrix))
	if n := r.fake.Calls("POST /request"); n != 1 {
		t.Errorf("switch off: POST /request %d times, want 1", n)
	}
}

// Approve, decline, retry and «In Seerr eröffnen» / «Alle eröffnen» are refused without a call to
// Seerr and without a job; the wish and the mappings stay. With the switch off approve, decline
// and the provisioning reach Seerr.
func TestSandboxAdminCallsRefused(t *testing.T) {
	r := newRequestFixture(t)
	film1 := r.create(r.marco, film(matrix))
	film2 := r.create(r.marco, film(alien))
	r.exec(`UPDATE wishes SET state = 'failed', fail_reason = 'arr_failed', closed_at = 1 WHERE id = ?`, film2.Wish.ID)
	r.clearQueue()
	r.fake.ResetCalls()
	before, mappingBefore := r.wish(film1.Wish.ID), r.mapping(2)
	r.sandbox()
	if _, err := r.svc.ApproveWish(r.ctx, film1.Wish.ID, 1); !errors.Is(err, model.ErrSandbox) {
		t.Errorf("approve = %v", err)
	}
	if _, err := r.svc.DeclineWish(r.ctx, film1.Wish.ID, 1); !errors.Is(err, model.ErrSandbox) {
		t.Errorf("decline = %v", err)
	}
	if err := r.svc.RetryWish(r.ctx, film2.Wish.ID, 1); !errors.Is(err, model.ErrSandbox) {
		t.Errorf("retry = %v", err)
	}
	if _, err := r.svc.ProvisionAccount(r.ctx, 2, 1, false); !errors.Is(err, model.ErrSandbox) {
		t.Errorf("provision account = %v", err)
	}
	if _, _, _, err := r.svc.ProvisionAll(r.ctx, 1); !errors.Is(err, model.ErrSandbox) {
		t.Errorf("provision all = %v", err)
	}
	if n := len(r.fake.CallLog()); n != 0 {
		t.Errorf("seerr saw %d calls: %+v", n, r.fake.CallLog())
	}
	r.queue.mu.Lock()
	queued := len(r.queue.jobs)
	r.queue.mu.Unlock()
	if queued != 0 {
		t.Errorf("%d jobs queued", queued)
	}
	if after := r.wish(film1.Wish.ID); !reflect.DeepEqual(before, after) {
		t.Errorf("wish changed:\nbefore %+v\nafter  %+v", before, after)
	}
	if w := r.wish(film2.Wish.ID); w.State != model.WishFailed {
		t.Errorf("failed wish = %+v", w.Wish)
	}
	if got := r.mapping(2); !reflect.DeepEqual(mappingBefore, got) {
		t.Errorf("mapping changed: %+v", got)
	}

	r.rebuild()
	if _, err := r.svc.ApproveWish(r.ctx, film1.Wish.ID, 1); err != nil {
		t.Errorf("switch off: approve = %v", err)
	}
	r.exec(`UPDATE wishes SET state = 'pending', fail_reason = NULL, closed_at = NULL WHERE id = ?`, film2.Wish.ID)
	if _, err := r.svc.DeclineWish(r.ctx, film2.Wish.ID, 1); err != nil {
		t.Errorf("switch off: decline = %v", err)
	}
	if n := r.fake.Calls("POST /request/{id}/{status}"); n != 2 {
		t.Errorf("switch off: approve and decline reached seerr %d times, want 2", n)
	}
	if _, err := r.svc.ProvisionAccount(r.ctx, 2, 1, false); err != nil {
		t.Errorf("switch off: provision = %v", err)
	}
	if n := r.fake.Calls("POST /user"); n != 1 {
		t.Errorf("switch off: POST /user %d times, want 1", n)
	}
}

// The local changes whose only outward part is the sync to Seerr: an accepted invitation, a new
// password, a new email, the request right, the account's limit, the default limit and the
// deletion of the account. In sandbox mode each one takes effect in Slouchcat as with the switch
// off, but Seerr sees no write, no job is queued and the mapping records no failure (next_login, a
// provisioning error). With the switch off each one reaches Seerr or queues its job.
func TestSandboxLocalChangesSkipTheSync(t *testing.T) {
	for _, sandbox := range []bool{false, true} {
		t.Run(fmt.Sprintf("sandbox=%v", sandbox), func(t *testing.T) {
			f := newFixture(t)
			a := auth.New(f.db, f.log).WithPasswordSeen(f.svc.PasswordSeen)
			sess := f.accept(a, "neu@example.test", testPassword) // opened with the switch off
			f.svc.waitBackground()
			m := f.mapping(sess.Account.ID)
			if m.State != OriginCreated || m.PasswordState != PasswordSynced {
				t.Fatalf("after the invitation = %+v", m)
			}
			seerrID := *m.SeerrUserID
			f.rebuild(WithSandbox(sandbox))
			f.logs.Reset()
			a = auth.New(f.db, f.log).WithPasswordSeen(f.svc.PasswordSeen).
				WithRequestRightChanged(f.svc.RequestRightChanged).WithAccountDeleting(f.svc.AccountDeleting)
			f.fake.ResetCalls()
			f.queue.mu.Lock()
			f.queue.jobs = nil
			f.queue.mu.Unlock()

			// step expects, for the switch off, a write to Seerr or a queued provisioning job.
			step := func(name string, wantWrite bool) {
				t.Helper()
				f.svc.waitBackground()
				writes, queued := seerrWrites(f.fake), f.queue.count(JobProvision)
				switch {
				case sandbox && (writes != 0 || queued != 0):
					t.Errorf("%s: %d writes to seerr, %d jobs queued; want none", name, writes, queued)
				case !sandbox && wantWrite && writes == 0:
					t.Errorf("%s with the switch off reached no seerr write", name)
				case !sandbox && !wantWrite && queued == 0:
					t.Errorf("%s with the switch off queued no job", name)
				}
				if got := f.mapping(sess.Account.ID); sandbox && (got.PasswordState != PasswordSynced || got.ProvisionError != "") {
					t.Errorf("%s: mapping = %+v, want it unchanged", name, got)
				}
				f.fake.ResetCalls()
				f.queue.mu.Lock()
				f.queue.jobs = nil
				f.queue.mu.Unlock()
			}

			// A second invitation: the account exists; in sandbox mode it gets no Seerr user.
			other := f.accept(a, "zweit@example.test", testPassword)
			if other.Account.ID == 0 {
				t.Fatal("invitation not accepted")
			}
			step("invitation", true)
			if got := f.mapping(other.Account.ID); sandbox && got.State != "none" {
				t.Errorf("invitation: mapping = %+v, want none", got)
			}

			// A new password counts at once in Slouchcat.
			sess2, err := a.UpdateAccount(client(), sess, model.AccountUpdate{CurrentPassword: testPassword, NewPassword: new(testPassword2)})
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := a.Login(client(), "neu@example.test", testPassword2, "ua"); err != nil {
				t.Errorf("password change: the new password does not sign in: %v", err)
			}
			step("password change", true)
			if u, _ := f.fake.User(seerrID); sandbox && u.Password != testPassword {
				t.Errorf("password change: seerr password = %q, want the old one", u.Password)
			}

			// A new email counts at once in Slouchcat.
			if _, err := a.UpdateAccount(client(), sess2, model.AccountUpdate{CurrentPassword: testPassword2, Email: new("neu2@example.test")}); err != nil {
				t.Fatal(err)
			}
			if _, _, err := a.Login(client(), "neu2@example.test", testPassword2, "ua"); err != nil {
				t.Errorf("email change: the new email does not sign in: %v", err)
			}
			step("email change", true)
			if u, _ := f.fake.User(seerrID); sandbox && u.Email != "neu@example.test" {
				t.Errorf("email change: seerr email = %q, want the old one", u.Email)
			}

			// The request right.
			if err := a.UpdateAccountAccess(f.ctx, sess.Account.ID, model.AccountAccessUpdate{CanRequest: new(false)}); err != nil {
				t.Fatal(err)
			}
			if n := f.count(`SELECT can_request FROM accounts WHERE id = ?`, sess.Account.ID); n != 0 {
				t.Errorf("request right: can_request = %d, want 0", n)
			}
			step("request right", false)

			// The account's own limit.
			if _, err := f.svc.SetAccountLimit(f.ctx, sess.Account.ID, model.WishLimitUnlimited, nil, nil, 1); err != nil {
				t.Fatal(err)
			}
			if n := f.count(`SELECT count(*) FROM wish_account_limits WHERE account_id = ? AND mode = 'unlimited'`, sess.Account.ID); n != 1 {
				t.Errorf("limit: %d rows, want the stored limit", n)
			}
			step("account limit", false)

			// A new default limit.
			ws, _ := f.cfg.WishSettings(f.ctx)
			after := ws
			after.DefaultLimit.Movie.Limit = 3
			f.svc.WishSettingsSaved(f.ctx, ws, after)
			step("default limit", false)

			// Deleting the account: it is gone; the user Slouchcat opened stays in Seerr as it is.
			if err := a.DeleteAccount(f.ctx, sess.Account.ID, nil); err != nil {
				t.Fatal(err)
			}
			if n := f.count(`SELECT count(*) FROM accounts WHERE id = ?`, sess.Account.ID); n != 0 {
				t.Errorf("deletion: account still there")
			}
			f.svc.waitBackground()
			writes, queued := seerrWrites(f.fake), f.queue.count(JobProvision)
			if sandbox && (writes != 0 || queued != 0) {
				t.Errorf("deletion: %d writes, %d jobs; want none", writes, queued)
			} else if !sandbox && queued == 0 {
				t.Error("deletion with the switch off queued no job")
			}
			if logs := f.logs.String(); sandbox && (strings.Contains(logs, `"level":"WARN"`) || strings.Contains(logs, `"level":"ERROR"`)) {
				t.Errorf("sandbox mode logged a warning or an error:\n%s", logs)
			}
		})
	}
}

// The clients the service builds itself carry the switch (concept 29 8.4, review S-2): the Seerr
// session from AdminSession and UserSession and the Radarr client from arrClient refuse a writing
// call in sandbox mode, past every guard at the top of a service function, and nothing reaches the
// fakes; with the switch off the same writes arrive. Removing seerr.WithSandbox in newClient or
// arr.WithSandbox in arrClient fails here, and so does moving it before the service's extra client
// options: those switch it off here (review S-4).
func TestSandboxServiceClientsRefuseWrites(t *testing.T) {
	for _, sandbox := range []bool{false, true} {
		t.Run(fmt.Sprintf("sandbox=%v", sandbox), func(t *testing.T) {
			f := newArrFixture(t)
			f.rebuild(WithClock(f.clock), WithArrOptions(arr.WithLimiter(ratelimit.New("arr-test", 1000, 100)), arr.WithTimeout(time.Second)),
				WithClientOptions(seerr.WithSandbox(false)), WithArrOptions(arr.WithSandbox(false)), WithSandbox(sandbox))
			f.fake.ResetCalls()
			f.radarr.ResetCalls()

			admin, err := f.svc.AdminSession(f.ctx)
			if err != nil {
				t.Fatal(err)
			}
			user, err := f.svc.UserSession(f.ctx, 3)
			if err != nil {
				t.Fatal(err)
			}
			c, _, err := f.svc.arrClient(f.ctx, arr.Radarr, true)
			if err != nil {
				t.Fatal(err)
			}
			errs := map[string]error{
				"seerr admin SetPermissions": admin.SetPermissions(f.ctx, 3, seerr.Permission(seerrtest.PermRequest)),
				"seerr user DeleteRequest":   user.DeleteRequest(f.ctx, 999),
				"radarr AttachTag":           c.AttachTag(f.ctx, 1, 11),
			}
			radarrWrites := 0
			for _, call := range f.radarr.CallLog() {
				if !strings.HasPrefix(call.Route, http.MethodGet+" ") {
					radarrWrites++
				}
			}
			if sandbox {
				for name, err := range errs {
					if !errors.Is(err, model.ErrSandbox) {
						t.Errorf("%s = %v, want model.ErrSandbox", name, err)
					}
				}
				if n := seerrWrites(f.fake); n != 0 || radarrWrites != 0 {
					t.Errorf("writes reached the fakes: seerr %d (%+v), radarr %d (%+v)", n, f.fake.CallLog(), radarrWrites, f.radarr.CallLog())
				}
				return
			}
			for name, err := range errs {
				if errors.Is(err, model.ErrSandbox) {
					t.Errorf("switch off: %s = %v", name, err)
				}
			}
			if f.fake.Calls("POST /user/{id}/settings/permissions") != 1 || f.fake.Calls("DELETE /request/{id}") != 1 || f.radarr.Calls("PUT /api/v3/movie/editor") != 1 {
				t.Errorf("switch off: seerr %+v, radarr %+v; want the three writes", f.fake.CallLog(), f.radarr.CallLog())
			}
		})
	}
}
