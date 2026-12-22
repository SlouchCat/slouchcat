package api

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// failingPlace is a recording service whose place cannot be decided.
type failingPlace struct{ RecordingService }

func (failingPlace) Place(context.Context, *http.Request, model.Session) (model.RecordingPlace, error) {
	return model.RecordingPlace{}, errors.New("place refused")
}

// A place that cannot be decided does not block the inbox (rest 7 of the review of package 4c): the
// list answers 200 without the entries about recordings, the other entries stay.
func TestInboxWithAPlaceThatFails(t *testing.T) {
	e := newRecordingEnv(t)
	e.setFolder()
	primary := e.mustOrder("p18", singleOrder(e.open, e.later))
	e.exec(`INSERT INTO notifications (profile_id, kind, recording_id, dedupe_key, created_at)
		SELECT ?, 'recording_failed', id, 'recording:' || id || ':recording_failed', 1 FROM recordings WHERE public_id = ?`, e.pf.f.P18.ID, primary.ID)
	inbox := func(h http.Handler) (code, n, total, unread int) {
		t.Helper()
		rec := send(t, h, http.MethodGet, BasePath+"/notifications", "p18", "", nil)
		var page struct {
			Notifications []struct{ Kind string }
			Total, Unread int
		}
		decodeJSON(t, rec.Body.Bytes(), &page)
		return rec.Code, len(page.Notifications), page.Total, page.Unread
	}
	if code, n, total, unread := inbox(e.h); code != http.StatusOK || n != 1 || total != 1 || unread != 1 {
		t.Fatalf("with its place: status %d, %d entries of %d, %d unread", code, n, total, unread)
	}
	o := e.pf.opts
	o.Recording = failingPlace{e.pf.opts.Recording}
	failing := NewHandler(o)
	if code, n, total, _ := inbox(failing); code != http.StatusOK || n != 0 || total != 0 {
		t.Errorf("place failed: status %d, %d entries of %d; want 200 without the entry", code, n, total)
	}
	if rec := send(t, failing, http.MethodPost, BasePath+"/notifications/read-all", "p18", "", nil); rec.Code != http.StatusNoContent {
		t.Errorf("mark all read: status %d (%s)", rec.Code, rec.Body.String())
	}
	if code, n, _, unread := inbox(e.h); code != http.StatusOK || n != 1 || unread != 1 {
		t.Errorf("after: status %d, %d entries, %d unread; want it still unread", code, n, unread)
	}
}
