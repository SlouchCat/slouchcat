package api

import (
	"net/http"
	"testing"
)

// deleteLiveRecording (contract 1.60.0, concept 32 package 4c, sections 6.6 and 9.2): the profile
// that ordered the recording and the primary profile delete it, another profile of the account gets
// 403 recording_not_yours, another account 404; a planned recording answers 409 recording_active and
// one of the other mode 409 sandbox. The flag «Datei fehlt», the unknown files of the settings and
// the inbox entry of a recording come with it.
func TestRecordingDeleteViewers(t *testing.T) {
	e := newRecordingEnv(t)
	e.setFolder()
	second := e.mustOrder("px", singleOrder(e.open, e.next))
	primary := e.mustOrder("p18", singleOrder(e.open, e.later))
	del := func(h http.Handler, token, id string) int {
		t.Helper()
		rec := send(t, h, http.MethodDelete, recordingsPath+"/"+id, token, "", nil)
		if rec.Code == http.StatusNoContent && rec.Body.Len() != 0 {
			t.Errorf("delete %s: a body with 204: %s", id, rec.Body.String())
		}
		return rec.Code
	}
	wantProblem(t, "delete of a planned recording", send(t, e.h, http.MethodDelete, recordingsPath+"/"+primary.ID, "p18", "", nil),
		http.StatusConflict, "recording_active")

	// Both have run (what package 4b does) into the store of the folder.
	e.exec(`UPDATE accounts SET recording_key = '0123456789ABCDEFGHJKMNPQRS' WHERE id = ? AND recording_key IS NULL`, e.pf.f.Account.ID)
	e.exec(`UPDATE recordings SET state = 'completed', bytes = 100, started_at = air_start, ended_at = window_end, whole_programme = 1,
		store_id = (SELECT value FROM settings WHERE key = 'recording.store') WHERE public_id IN (?, ?)`, primary.ID, second.ID)

	// «Datei fehlt» on the details, absent while the file is there.
	fileMissing := func(id string) *bool {
		t.Helper()
		var got struct{ FileMissing *bool }
		rec := send(t, e.h, http.MethodGet, recordingsPath+"/"+id, "p18", "", nil)
		if decodeJSON(t, rec.Body.Bytes(), &got); rec.Code != http.StatusOK {
			t.Fatalf("details of %s: status %d", id, rec.Code)
		}
		return got.FileMissing
	}
	if fileMissing(primary.ID) != nil {
		t.Error("fileMissing on a recording with its file")
	}
	e.exec(`UPDATE recordings SET file_missing = 1 WHERE public_id = ?`, primary.ID)
	if m := fileMissing(primary.ID); m == nil || !*m {
		t.Errorf("fileMissing of a recording without its file: %v", m)
	}

	// The unknown files of the settings, 0 before the first comparison.
	rec := send(t, e.h, http.MethodGet, BasePath+"/admin/live/recordings/settings", "p18", "", nil)
	var settings struct{ UnknownFiles, UnknownBytes *int64 }
	if decodeJSON(t, rec.Body.Bytes(), &settings); rec.Code != http.StatusOK || settings.UnknownFiles == nil || *settings.UnknownFiles != 0 ||
		settings.UnknownBytes == nil || *settings.UnknownBytes != 0 {
		t.Errorf("settings: status %d (%s)", rec.Code, rec.Body.String())
	}

	// The inbox entry of a failed recording names the recording and no title.
	e.exec(`INSERT INTO notifications (profile_id, kind, recording_id, dedupe_key, created_at)
		SELECT ?, 'recording_failed', id, 'recording:' || id || ':recording_failed', 1 FROM recordings WHERE public_id = ?`, e.pf.f.P18.ID, primary.ID)
	rec = send(t, e.h, http.MethodGet, BasePath+"/notifications", "p18", "", nil)
	var inbox struct {
		Notifications []struct {
			Kind, RecordingID string
			Item              *struct{ ID string }
		}
	}
	if decodeJSON(t, rec.Body.Bytes(), &inbox); rec.Code != http.StatusOK || len(inbox.Notifications) != 1 ||
		inbox.Notifications[0].Kind != "recording_failed" || inbox.Notifications[0].RecordingID != primary.ID || inbox.Notifications[0].Item != nil {
		t.Errorf("inbox: status %d (%s)", rec.Code, rec.Body.String())
	}

	// The rights of section 9.2, after every check of the visibility.
	wantProblem(t, "the second profile deletes a recording of the primary", send(t, e.h, http.MethodDelete, recordingsPath+"/"+primary.ID, "px", "", nil),
		http.StatusForbidden, "recording_not_yours")
	for _, token := range []string{"pg", "p12"} {
		wantProblem(t, token+" deletes", send(t, e.h, http.MethodDelete, recordingsPath+"/"+primary.ID, token, "", nil), http.StatusNotFound, "not_found")
	}
	wantProblem(t, "delete in the sandbox", send(t, e.sandbox, http.MethodDelete, recordingsPath+"/"+primary.ID, "p18", "", nil),
		http.StatusConflict, "sandbox")
	wantProblem(t, "an unknown recording", send(t, e.h, http.MethodDelete, recordingsPath+"/01KD0000000000000000000009", "p18", "", nil),
		http.StatusNotFound, "not_found")

	// The second profile deletes its own, the primary profile the other one: gone at once, with its
	// inbox entry; a second delete finds nothing.
	if code := del(e.h, "px", second.ID); code != http.StatusNoContent {
		t.Fatalf("the second profile deletes its recording: status %d, want 204", code)
	}
	if code := del(e.h, "p18", primary.ID); code != http.StatusNoContent {
		t.Fatalf("the primary profile deletes a recording: status %d, want 204", code)
	}
	for _, id := range []string{second.ID, primary.ID} {
		wantProblem(t, "details after the delete", send(t, e.h, http.MethodGet, recordingsPath+"/"+id, "p18", "", nil), http.StatusNotFound, "not_found")
		wantProblem(t, "second delete", send(t, e.h, http.MethodDelete, recordingsPath+"/"+id, "p18", "", nil), http.StatusNotFound, "not_found")
	}
	if l := e.list("p18", "library"); l.Total != 0 || len(l.Items) != 0 {
		t.Errorf("library after the delete: %+v", l)
	}
	rec = send(t, e.h, http.MethodGet, BasePath+"/notifications", "p18", "", nil)
	if decodeJSON(t, rec.Body.Bytes(), &inbox); rec.Code != http.StatusOK || len(inbox.Notifications) != 0 {
		t.Errorf("inbox after the delete: status %d (%s)", rec.Code, rec.Body.String())
	}
}
