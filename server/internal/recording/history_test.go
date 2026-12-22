package recording

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// fakeNotifier notes the messages of section 15.
type fakeNotifier struct {
	mu       sync.Mutex
	problems []notice
	storage  []string
}

type notice struct {
	account, profile, recording int64
	kind                        string
}

func (f *fakeNotifier) RecordingProblem(_ context.Context, accountID, profileID, recordingID int64, kind string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.problems = append(f.problems, notice{accountID, profileID, recordingID, kind})
	return nil
}

func (f *fakeNotifier) RecordingStorageProblem(_ context.Context, cause string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.storage = append(f.storage, cause)
	return nil
}

func (f *fakeNotifier) seen() ([]notice, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]notice(nil), f.problems...), append([]string(nil), f.storage...)
}

// withNotifier is a plan environment whose service sends its messages to a fake notifier.
func withNotifier(t *testing.T, sandbox bool) (*planEnv, *fakeNotifier) {
	e := newPlanEnv(t, sandbox)
	n := &fakeNotifier{}
	e.svc.notifier = n
	return e, n
}

// history is what a test reads of the row of the history of a recording.
type history struct {
	n                 int
	outcome, reason   string
	started, ended    int64
	bytes, duration   int64
	deleted           bool
	channel, kindName string
}

func (e *planEnv) history(id int64) history {
	e.t.Helper()
	var h history
	h.n = e.count(`SELECT count(*) FROM recording_history WHERE recording_id = ?`, id)
	if h.n == 0 {
		return h
	}
	h.outcome = e.text(`SELECT outcome FROM recording_history WHERE recording_id = ?`, id)
	h.reason = e.text(`SELECT reason FROM recording_history WHERE recording_id = ?`, id)
	h.channel = e.text(`SELECT channel_name FROM recording_history WHERE recording_id = ?`, id)
	h.kindName = e.text(`SELECT kind FROM recording_history WHERE recording_id = ?`, id)
	h.started = int64(e.count(`SELECT COALESCE(started_at, 0) FROM recording_history WHERE recording_id = ?`, id))
	h.ended = int64(e.count(`SELECT COALESCE(ended_at, 0) FROM recording_history WHERE recording_id = ?`, id))
	h.bytes = int64(e.count(`SELECT bytes FROM recording_history WHERE recording_id = ?`, id))
	h.duration = int64(e.count(`SELECT duration_ms FROM recording_history WHERE recording_id = ?`, id))
	h.deleted = e.count(`SELECT deleted_at IS NOT NULL FROM recording_history WHERE recording_id = ?`, id) == 1
	return h
}

func (e *planEnv) dbRow(publicID string) recordingq.Recording {
	e.t.Helper()
	r, err := recordingq.New(e.db.Read).GetRecording(e.ctx, e.row(publicID).id)
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

// The history (K32-T-51): a row when a recording begins, without an outcome while it runs; its end
// gives the outcome with duration and size.
func TestHistoryRowAtBeginAndOutcomeAtEnd(t *testing.T) {
	e, n := withNotifier(t, false)
	now := time.Now()
	id := e.insert(1, model.RecordingPlanned, now.Add(-time.Minute), now.Add(time.Hour), nil)
	rid := e.row(id).id
	if h := e.history(rid); h.n != 0 {
		t.Fatalf("a planned recording has a history row: %+v", h)
	}
	if ok, _, err := e.svc.admit(e.ctx, rid, 1, e.store); err != nil || !ok {
		t.Fatalf("admit %v %v", ok, err)
	}
	if h := e.history(rid); h.n != 1 || h.outcome != "" || h.started == 0 || h.channel != "Eins" || h.kindName != "single" {
		t.Fatalf("at the begin: %+v", h)
	}
	e.svc.conclude(e.ctx, rid, Result{Data: true, Bytes: 1880, Duration: time.Hour}, false, false)
	if h := e.history(rid); h.n != 1 || h.outcome != model.RecordingCompleted || h.ended == 0 || h.bytes != 1880 || h.duration != time.Hour.Milliseconds() {
		t.Errorf("at the end: %+v", h)
	}
	if p, s := n.seen(); len(p)+len(s) != 0 {
		t.Errorf("a completed recording sent messages: %v %v", p, s)
	}
}

// A recording that fails before it began gets a row with its outcome; the account gets the message
// recording_failed in the inbox of the profile that ordered it.
func TestHistoryAndMessageAtAFailure(t *testing.T) {
	e, n := withNotifier(t, false)
	now := time.Now()
	id := e.insert(1, model.RecordingPlanned, now.Add(-2*time.Hour), now.Add(-time.Hour), map[string]any{"profile_id": pSecond})
	e.svc.fail(e.ctx, e.dbRow(id), model.RecordingMissed)
	rid := e.row(id).id
	if h := e.history(rid); h.n != 1 || h.outcome != model.RecordingFailed || h.reason != model.RecordingMissed {
		t.Errorf("history: %+v", h)
	}
	p, s := n.seen()
	if len(p) != 1 || p[0] != (notice{1, pSecond, rid, NoticeFailed}) || len(s) != 0 {
		t.Errorf("messages %v %v", p, s)
	}
}

// An incomplete recording sends recording_incomplete; when the profile that ordered it may not see
// it, the inbox entry goes to the primary profile (K32-S-08). A write error is a storage problem for
// the administrators too.
func TestMessageGoesToTheProfileThatMaySeeIt(t *testing.T) {
	e, n := withNotifier(t, false)
	now := time.Now()
	id := e.insert(1, model.RecordingPlanned, now.Add(-time.Minute), now.Add(time.Hour),
		map[string]any{"profile_id": pTwelve, "age_rating": 16})
	rid := e.row(id).id
	if ok, _, err := e.svc.admit(e.ctx, rid, 1, e.store); err != nil || !ok {
		t.Fatalf("admit %v %v", ok, err)
	}
	e.svc.conclude(e.ctx, rid, Result{Data: true, Bytes: 188, Duration: time.Minute, Missing: time.Hour,
		Reason: model.RecordingWriteError}, false, false)
	p, s := n.seen()
	if len(p) != 1 || p[0] != (notice{1, pPrimary, rid, NoticeIncomplete}) {
		t.Errorf("messages %v", p)
	}
	if len(s) != 1 || s[0] != model.RecordingWriteError {
		t.Errorf("storage messages %v", s)
	}
	if h := e.history(rid); h.outcome != model.RecordingIncomplete {
		t.Errorf("history %+v", h)
	}
}

// A recording that waits for the folder or for space tells the administrators (section 15).
func TestWaitForStorageTellsTheAdministrators(t *testing.T) {
	e, n := withNotifier(t, false)
	now := time.Now()
	id := e.insert(1, model.RecordingPlanned, now.Add(-time.Minute), now.Add(time.Hour), nil)
	e.svc.wait(e.ctx, e.dbRow(id), model.RecordingDiskFull)
	e.svc.wait(e.ctx, e.dbRow(id), model.RecordingNoSlot)
	if _, s := n.seen(); len(s) != 1 || s[0] != model.RecordingDiskFull {
		t.Errorf("storage messages %v", s)
	}
}

// No row without recording activity (16.2): a recording that began and was cancelled without data
// loses its row, a marker «abgesagt» too; one of the other mode gets none, and no message.
func TestHistoryNoRowWithoutActivity(t *testing.T) {
	e, n := withNotifier(t, true)
	now := time.Now()
	id := e.insert(1, model.RecordingPlanned, now.Add(-time.Minute), now.Add(time.Hour), map[string]any{"sandbox_origin": 1})
	rid := e.row(id).id
	if ok, _, err := e.svc.admit(e.ctx, rid, 1, e.store); err != nil || !ok {
		t.Fatalf("admit %v %v", ok, err)
	}
	e.svc.conclude(e.ctx, rid, Result{}, true, false)
	if e.row(id).found || e.count(`SELECT count(*) FROM recording_history`) != 0 {
		t.Errorf("cancelled without data: row %v, history %d", e.row(id).found, e.count(`SELECT count(*) FROM recording_history`))
	}
	foreign := e.insert(2, model.RecordingRunning, now.Add(-2*time.Hour), now.Add(-time.Hour), map[string]any{"sandbox_origin": 0})
	e.svc.endForeign(e.ctx, e.dbRow(foreign))
	if e.count(`SELECT count(*) FROM recording_history`) != 0 {
		t.Error("a recording of the other mode got a history row")
	}
	if p, s := n.seen(); len(p)+len(s) != 0 {
		t.Errorf("messages %v %v", p, s)
	}
}

// The history is kept 400 days after the end (section 16.4); the same upkeep removes the expired
// markers «abgesagt» (section 7.1).
func TestHistoryRetentionAndExpiredMarkers(t *testing.T) {
	e := newPlanEnv(t, false)
	now := time.Now()
	for i, age := range []time.Duration{401 * 24 * time.Hour, 399 * 24 * time.Hour} {
		e.exec(`INSERT INTO recording_history (account_id, channel_name, kind, outcome, ended_at, created_at, updated_at)
			VALUES (1, 'Eins', 'single', 'completed', ?, ?, 1)`, now.Add(-age).UnixMilli(), i)
	}
	e.exec(`INSERT INTO recording_history (account_id, channel_name, kind, created_at, updated_at) VALUES (1, 'Eins', 'single', 1, 1)`)
	marker := e.insert(1, model.RecordingCancelled, now.Add(-3*time.Hour), now.Add(-2*time.Hour),
		map[string]any{"cancelled_marker": 1, "reason": model.RecordingStoppedByUser, "kind": "series"})
	if err := e.svc.Maintain(e.ctx); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM recording_history`); n != 2 {
		t.Errorf("history rows %d, want 2 (399 days and one without an end)", n)
	}
	if e.row(marker).found {
		t.Error("the expired marker stayed")
	}
}

// The history holds no title and no profile (K32-T-51).
func TestHistoryHasNoTitleAndNoProfile(t *testing.T) {
	e := newPlanEnv(t, false)
	rows, err := e.db.Read.QueryContext(e.ctx, `SELECT name FROM pragma_table_info('recording_history')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		cols = append(cols, c)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(cols) == 0 {
		t.Fatal("no columns")
	}
	for _, c := range cols {
		switch c {
		case "title", "subtitle", "description", "profile_id", "series_key", "episode_id", "series_id":
			t.Errorf("the history has the column %s", c)
		}
	}
}

// Many recordings that wait for the same cause tell the administrators once; again on a change of
// the cause or after an hour (H-4 of the review of package 4c).
func TestWaitForStorageTellsOncePerCause(t *testing.T) {
	e, n := withNotifier(t, false)
	now := time.Now()
	clock := now
	e.svc.now = func() time.Time { return clock }
	var r []string
	for i := range 6 {
		r = append(r, e.insert(i+1, model.RecordingPlanned, now.Add(-time.Minute), now.Add(time.Hour), nil))
	}
	wait := func(id, reason string) { e.svc.wait(e.ctx, e.dbRow(id), reason) }
	for _, id := range r[:3] {
		wait(id, model.RecordingDiskFull)
	}
	if _, s := n.seen(); len(s) != 1 {
		t.Fatalf("one cause, three recordings: %v", s)
	}
	wait(r[3], model.RecordingStorageUnavailable)
	wait(r[4], model.RecordingDiskFull) // the cause changed back
	clock = clock.Add(30 * time.Minute)
	wait(r[3], model.RecordingWriteError)
	wait(r[5], model.RecordingWriteError) // the same cause within the hour
	clock = clock.Add(61 * time.Minute)
	wait(r[0], model.RecordingWriteError) // the same cause after the hour
	wait(r[1], model.RecordingWriteError)
	want := []string{model.RecordingDiskFull, model.RecordingStorageUnavailable, model.RecordingDiskFull,
		model.RecordingWriteError, model.RecordingWriteError}
	if _, s := n.seen(); !slices.Equal(s, want) {
		t.Errorf("messages %v, want %v", s, want)
	}
}
