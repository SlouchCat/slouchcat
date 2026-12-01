package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Cross-cutting tests of the private recordings (concept 28 stage 5, contract 1.52.0) over the
// services as main wires them (contract_live_fixture_test.go, wireRecordings): the administration
// of the location «Aufnahmen» is the administration's (403 AdminOnly, nothing changes), every
// recording follows the access rule of SM-37 and A-12 (12 9.3, 11 7) with the same 404 for every
// cell that is not allowed, and no answer of the administration names a recording (07 5.1, RD-06,
// SM-45). The recording that runs and plays needs the source simulator: TestLiveRecordingsSim.

// liveRecordingAdminCalls are the operations of the location «Aufnahmen» and its orphan files, each
// with a body that would change something if it got through.
func liveRecordingAdminCalls(other string) []liveCall {
	return []liveCall{
		{http.MethodGet, "/admin/live/storage/candidates?role=recordings", ""},
		{http.MethodPost, "/admin/live/storage/recordings/validate", `{"path":"` + other + `"}`},
		{http.MethodPut, "/admin/live/storage/recordings", `{"path":"` + other + `"}`},
		{http.MethodPatch, "/admin/live/storage/recordings", `{"capBytes":1}`},
		{http.MethodPost, "/admin/live/storage/recordings/check", ""},
		{http.MethodDelete, "/admin/live/storage/orphans?confirm=1", ""},
		{http.MethodPatch, "/admin/live/config", `{"recordings":{"maxConcurrent":1}}`},
	}
}

// Every profile that is not the primary profile of an administrator gets 403 forbidden with the same
// body at the operations of the location «Aufnahmen», also with the rights «Live-TV» and «Aufnahmen»;
// no location is set up, the orphan folder and the settings stay.
func TestLiveRecordingsAdminOnly(t *testing.T) {
	t.Parallel()
	pf, h := recordingFixture(t)
	other := pf.live.storageOther
	orphan := filepath.Join(other, "01JFAKEREC00000000000000ZY")
	if err := os.MkdirAll(orphan, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(orphan, "000000.ts"), []byte{0x47}, 0o600); err != nil {
		t.Fatal(err)
	}
	var want string
	for _, c := range liveRecordingAdminCalls(other) {
		for _, token := range []string{"pg", "pg18", "p6", "p12", "p0", "px", "pa2k", "none"} {
			rec := send(t, h, c.method, BasePath+c.path, token, c.body, nil)
			if rec.Code != http.StatusForbidden || problemCode(t, rec) != "forbidden" {
				t.Errorf("%s %s as %s: %d %s, want 403 forbidden", c.method, c.path, token, rec.Code, rec.Body.String())
				continue
			}
			body := liveProblemBody(t, rec.Body.Bytes())
			if want == "" {
				want = body
			}
			if body != want || strings.Contains(rec.Body.String(), other) {
				t.Errorf("%s %s as %s: body %s, want %s without the folder", c.method, c.path, token, body, want)
			}
		}
	}
	var rows, maxConcurrent int
	if err := pf.f.DB.Read.QueryRow(`SELECT count(*) FROM live_storage WHERE role = 'recordings'`).Scan(&rows); err != nil || rows != 0 {
		t.Errorf("rows of the location «Aufnahmen» after the refused calls: %d %v, want 0 (Z-3)", rows, err)
	}
	if err := pf.f.DB.Read.QueryRow(`SELECT coalesce(dvr_max_concurrent, 0) FROM live_config`).Scan(&maxConcurrent); err != nil || maxConcurrent != 0 {
		t.Errorf("highest number after the refused change: %d %v", maxConcurrent, err)
	}
	if _, err := os.Stat(filepath.Join(orphan, "000000.ts")); err != nil {
		t.Errorf("the orphan file went: %v", err)
	}
}

// TestLiveRecordingsAccessMatrix is SM-37 for the recordings (12 9.3, 11 7, A-12, E-28-07,
// E-28-43 (B)): per object (a recording and an appointment of the own profile, of a profile of the
// account with an age limit, of an adult profile of the account and of another account) and per
// requester the operations on one recording answer as the rule says; every refused cell is the same
// 404, never 403, and changes nothing.
func TestLiveRecordingsAccessMatrix(t *testing.T) {
	t.Parallel()
	pf, h := recordingFixture(t)
	past, future := time.Now().Add(-48*time.Hour), time.Now().Add(48*time.Hour)
	type object struct {
		id      string
		owner   model.Profile
		planned bool
	}
	objects := []object{
		{"01JFAKEREC0000000000000601", pf.f.P18, false}, {"01JFAKEREC0000000000000602", pf.f.P18, true},
		{"01JFAKEREC0000000000000603", pf.f.P12, false}, {"01JFAKEREC0000000000000604", pf.f.P12, true},
		{"01JFAKEREC0000000000000605", pf.f.PX, false}, {"01JFAKEREC0000000000000606", pf.f.PA2, false},
	}
	for _, o := range objects {
		start, state, size := past, model.LiveRecStateCompleted, int64(3<<20)
		if o.planned {
			start, state, size = future, model.LiveRecStateScheduled, 0
		}
		seedRecording(t, pf, o.id, o.owner, state, size, start)
	}
	tokens := map[string]model.Profile{"p18": pf.f.P18, "pa2": pf.f.PA2, "pg18": pf.f.PG18, "p12": pf.f.P12, "px": pf.f.PX}
	// read: what GET answers; write: PATCH, stop and DELETE of the own row only (the primary profile
	// deletes a recording of A-12, which the last step checks, never an appointment).
	read := func(token string, o object) bool {
		me := tokens[token]
		switch {
		case me.ID == o.owner.ID:
			return liveRecordAllowed(pf.f, me)
		case me.ID == pf.f.P18.ID && o.owner.ID == pf.f.P12.ID:
			return !o.planned || liveAllowed(pf.f, me)
		}
		return false
	}
	var bodies []string
	refused := func(what string, code int, body []byte) {
		if code != http.StatusNotFound {
			t.Errorf("%s: %d %s, want 404", what, code, body)
			return
		}
		bodies = append(bodies, liveProblemBody(t, body))
	}
	for token, me := range tokens {
		for _, o := range objects {
			what := fmt.Sprintf("%s on %s of %s", token, o.id, o.owner.Name)
			rec := send(t, h, http.MethodGet, BasePath+"/live/recordings/"+o.id, token, "", nil)
			if read(token, o) {
				if rec.Code != http.StatusOK {
					t.Errorf("GET %s: %d %s, want 200", what, rec.Code, rec.Body.String())
				}
			} else {
				refused("GET "+what, rec.Code, rec.Body.Bytes())
			}
			own := me.ID == o.owner.ID && liveRecordAllowed(pf.f, me)
			for _, c := range []liveCall{{http.MethodPatch, "/live/recordings/" + o.id, `{"keep":true}`},
				{http.MethodPost, "/live/recordings/" + o.id + "/stop", ""}} {
				rec := send(t, h, c.method, BasePath+c.path, token, c.body, nil)
				switch {
				case own && c.method == http.MethodPatch:
					if rec.Code != http.StatusOK {
						t.Errorf("%s %s: %d %s, want 200", c.method, what, rec.Code, rec.Body.String())
					}
				case own: // the own row: the stop answers by its state (409 for an appointment), never 404
					if rec.Code == http.StatusNotFound || rec.Code >= 500 {
						t.Errorf("%s %s: %d %s, want an answer about the own row", c.method, what, rec.Code, rec.Body.String())
					}
				default:
					refused(c.method+" "+what, rec.Code, rec.Body.Bytes())
				}
			}
			if !own {
				// A recording plays only for the owner and, with its own «Live-TV», for the primary
				// profile (A-12); an appointment never. The fixture streams never play, so the
				// allowed cells are left to the simulator test.
				if !read(token, o) || o.planned {
					rec := send(t, h, http.MethodPost, BasePath+"/live/sessions", token, `{"recordingId":"`+o.id+`"}`, nil)
					refused("session "+what, rec.Code, rec.Body.Bytes())
				}
				if !read(token, o) || o.planned {
					rec := send(t, h, http.MethodDelete, BasePath+"/live/recordings/"+o.id, token, "", nil)
					refused("DELETE "+what, rec.Code, rec.Body.Bytes())
				}
			}
		}
		// The library and the use of another profile: only the primary profile for a profile of its
		// account with an age limit (LS-14).
		for _, p := range []model.Profile{pf.f.P12, pf.f.PX, pf.f.PA2, pf.f.PG} {
			for _, path := range []string{fmt.Sprintf("/live/recordings?profileId=%d", p.ID), fmt.Sprintf("/live/recordings/usage?profileId=%d", p.ID)} {
				rec := send(t, h, http.MethodGet, BasePath+path, token, "", nil)
				if me.ID == pf.f.P18.ID && p.ID == pf.f.P12.ID {
					if rec.Code != http.StatusOK {
						t.Errorf("%s as %s: %d %s, want 200 (A-12)", path, token, rec.Code, rec.Body.String())
					}
					continue
				}
				if me.ID != p.ID {
					refused(path+" as "+token, rec.Code, rec.Body.Bytes())
				}
			}
		}
	}
	if len(slices.Compact(slices.Clone(bodies))) != 1 {
		t.Errorf("the 404 bodies differ: %v", slices.Compact(bodies))
	}
	var unchanged int
	// The rows of P12 and PX, which no requester but the owner's own calls may change (PA2 changes
	// its own row 606, P18 its rows 601 and 602).
	if err := pf.f.DB.Read.QueryRow(`SELECT count(*) FROM live_recordings WHERE keep = 0 AND state IN ('completed', 'scheduled')
		AND id IN ('01JFAKEREC0000000000000603', '01JFAKEREC0000000000000604', '01JFAKEREC0000000000000605')`).Scan(&unchanged); err != nil ||
		unchanged != 3 {
		t.Errorf("rows of P12 and PX after the refused calls: %d %v, want 3 unchanged", unchanged, err)
	}
	// The primary profile deletes the recording of P12 (A-12) and P12 gets its bell entry.
	if rec := send(t, h, http.MethodDelete, BasePath+"/live/recordings/01JFAKEREC0000000000000603", "p18", "", nil); rec.Code != http.StatusNoContent {
		t.Errorf("delete of the recording of P12 by the primary profile: %d %s", rec.Code, rec.Body.String())
	}
	var bell int
	if err := pf.f.DB.Read.QueryRow(`SELECT count(*) FROM notifications WHERE profile_id = ? AND kind = 'live_recording_deleted'
		AND live_ref = '01JFAKEREC0000000000000603'`, pf.f.P12.ID).Scan(&bell); err != nil || bell != 1 {
		t.Errorf("bell entries live_recording_deleted of P12: %d %v, want 1 (E-28-43 (B))", bell, err)
	}
}

// No answer of the administration names a recording (07 5.1, 15 LA-16, RD-06, SM-45, AK-L-165,
// AK-L-222): with recordings of two profiles, the overview, the dashboard, the account list, the
// active streams, the jobs and the location carry neither a title nor a profile name of them.
func TestLiveRecordingsAdministrationNamesNone(t *testing.T) {
	t.Parallel()
	pf, h := recordingFixture(t)
	recordingLocation(t, pf)
	seedRecording(t, pf, "01JFAKEREC0000000000000701", pf.f.P12, model.LiveRecStateCompleted, 2<<20, time.Now().Add(-24*time.Hour))
	seedRecording(t, pf, "01JFAKEREC0000000000000702", pf.f.P18, model.LiveRecStateScheduled, 0, time.Now().Add(24*time.Hour))
	if _, err := pf.f.DB.Write.Exec(`UPDATE live_recordings SET title = 'Testsendung Geheimtitel', subtitle = 'Folge Geheim'`); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/admin/live/overview", "/admin/live/storage", "/admin/accounts", "/admin/streams", "/admin/dashboard",
		"/admin/live/config", "/admin/job-types", "/admin/live/ingests"} {
		rec := send(t, h, http.MethodGet, BasePath+path, "p18", "", nil)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body.String())
			continue
		}
		secrets := [][]byte{[]byte("Geheimtitel"), []byte("Folge Geheim")}
		if path != "/admin/accounts" { // the account list names its profiles, never with a recording
			secrets = append(secrets, []byte(`"`+pf.f.P12.Name+`"`))
		}
		for _, secret := range secrets {
			if bytes.Contains(rec.Body.Bytes(), secret) {
				t.Errorf("%s names %q: %s", path, secret, rec.Body.String())
			}
		}
	}
}

// SM-45 at LiveRunning (11 12): a channel with one running recording says only recordingsActive, the
// number comes from two on; a source keeps its number for the confirmation before it is removed.
func TestLiveRunningRecordings(t *testing.T) {
	t.Parallel()
	js := func(r *gen.LiveRunning) string {
		b, _ := json.Marshal(r)
		return string(b)
	}
	n := func(v int) *int { return &v }
	for _, c := range []struct {
		viewers, recordings *int
		channel             bool
		want                string
	}{
		{n(2), nil, true, `{"viewers":2}`},
		{n(2), n(0), true, `{"viewers":2}`},
		{n(0), n(1), true, `{"recordingsActive":true,"viewers":0}`},
		{n(0), n(3), true, `{"recordings":3,"recordingsActive":true,"viewers":0}`},
		{n(1), n(1), false, `{"recordings":1,"recordingsActive":true,"viewers":1}`},
		{n(1), n(0), false, `{"recordings":0,"viewers":1}`},
		{nil, n(1), true, `null`},
	} {
		if got := js(toLiveRunning(c.viewers, c.recordings, c.channel)); got != c.want {
			t.Errorf("viewers %v, recordings %v, channel %v: %s, want %s", deref(c.viewers), deref(c.recordings), c.channel, got, c.want)
		}
	}
}

// The StorageMeter of the location «Aufnahmen» in LA-01 (15 3.1 point 7): the overview names the
// bytes of the recordings and the limit «insgesamt höchstens», else the size of the volume; nothing
// while no location is set up (Z-3).
func TestLiveRecordingsOverviewMeter(t *testing.T) {
	t.Parallel()
	pf, h := recordingFixture(t)
	read := func() gen.LiveResources {
		t.Helper()
		var o gen.LiveOverview
		decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/overview", "p18", "", nil), &o)
		if o.Resources == nil {
			return gen.LiveResources{}
		}
		return *o.Resources
	}
	if r := read(); r.RecordingStorageBytes != nil || r.RecordingStorageLimitBytes != nil {
		t.Errorf("meter without a location: %v of %v, want none", deref(r.RecordingStorageBytes), deref(r.RecordingStorageLimitBytes))
	}
	recordingLocation(t, pf)
	seedRecording(t, pf, "01JFAKEREC0000000000000801", pf.f.P18, model.LiveRecStateCompleted, 3<<20, time.Now().Add(-time.Hour))
	if _, err := pf.f.DB.Write.Exec(`INSERT INTO live_recording_parts (recording_id, seq, storage_id, started_at, ended_at, bytes, state)
		SELECT '01JFAKEREC0000000000000801', 1, id, 1, 2, ?, 'closed' FROM live_storage WHERE role = 'recordings'`, 3<<20); err != nil {
		t.Fatal(err)
	}
	if r := read(); deref(r.RecordingStorageBytes) != 3<<20 || deref(r.RecordingStorageLimitBytes) != liveStorageTotal {
		t.Errorf("meter: %v of %v, want %d of the volume %d", deref(r.RecordingStorageBytes), deref(r.RecordingStorageLimitBytes),
			3<<20, liveStorageTotal)
	}
	if rec := send(t, h, http.MethodPatch, BasePath+"/admin/live/storage/recordings", "p18", `{"capBytes":400000000000}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("cap: %d %s", rec.Code, rec.Body.String())
	}
	if r := read(); deref(r.RecordingStorageLimitBytes) != 400_000_000_000 {
		t.Errorf("meter with a limit: %v, want the limit 400 GB", deref(r.RecordingStorageLimitBytes))
	}
}
