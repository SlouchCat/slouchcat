package recording

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Place answers where a request comes from for the inbox as getLiveRecording decides it (section
// 9.5, H-2 of the review of package 4c): away with the channels home only today, at home, and the
// stricter answer without the TV right.
func TestPlaceAsTheRecordingsDecideIt(t *testing.T) {
	e := newPlanEnv(t, false)
	r := httptest.NewRequest(http.MethodGet, "/api/notifications", nil)
	if p, err := e.svc.Place(e.ctx, r, session(pPrimary)); err != nil || p.Away {
		t.Errorf("at home: %+v, %v", p, err)
	}
	e.live.setAway(true)
	if p, err := e.svc.Place(e.ctx, r, session(pPrimary)); err != nil || !p.Away || p.Hidden != "[3]" {
		t.Errorf("away: %+v, %v; want away with channel 3", p, err)
	}
	e.live.setAway(false)
	noTV := session(pPrimary)
	noTV.Profile.LiveTV = false
	if p, err := e.svc.Place(e.ctx, r, noTV); err != nil || p != (model.RecordingPlace{Away: true, Hidden: "[]"}) {
		t.Errorf("without the TV right: %+v, %v", p, err)
	}
}
