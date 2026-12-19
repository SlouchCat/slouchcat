package api

import (
	"net/http"
	"testing"
	"time"
)

// The findings of the review of package 3b part 1 that reach the contract.

// While a recording runs, the folder does not change (section 6.7): 409 recording_active, and
// nothing is stored.
func TestRecordingFolderLockedWhileARecordingRuns(t *testing.T) {
	t.Parallel()
	e := newRecordingEnv(t)
	e.setFolder()
	rec := e.mustOrder("p18", instantOrder(e.open))
	e.exec(`UPDATE recordings SET state = 'recording', reason = NULL, started_at = ?,
		store_id = (SELECT value FROM settings WHERE key = 'recording.store') WHERE public_id = ?`, time.Now().UnixMilli(), rec.ID)
	root := func() string {
		var v string
		if err := e.pf.f.DB.Read.QueryRow(`SELECT value FROM settings WHERE key = 'recording.root'`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	before := root()
	const settings = BasePath + "/admin/live/recordings/settings"
	res := send(t, e.h, http.MethodPut, settings, "p18", `{"folder":{"rootId":"c0","rel":"tv2"}}`, nil)
	wantProblem(t, "another folder while a recording runs", res, http.StatusConflict, "recording_active")
	if after := root(); after != before {
		t.Errorf("the folder after the refusal: %q, want %q", after, before)
	}
}

// A failure of the marks costs only the marks (section 13): the channel list and the guide answer
// 200 without them, as before the recordings.
func TestLiveGuideWithoutMarksOnAFailure(t *testing.T) {
	t.Parallel()
	e := newRecordingEnv(t)
	e.setFolder()
	e.mustOrder("p18", singleOrder(e.open, e.next))
	if guide, _, next := e.marks(recHome, "p18"); len(guide[e.open]) != 1 || next[e.open] == "" {
		t.Fatalf("marks before the failure: %v, %v", guide, next)
	}
	e.exec(`DROP VIEW visible_recordings`)
	guide, now, next := e.marks(recHome, "p18") // fails the test on a status other than 200
	if len(guide[e.open]) != 0 || len(now) != 0 || len(next) != 0 {
		t.Errorf("marks after the failure: %v, %v, %v; want none", guide, now, next)
	}
}
