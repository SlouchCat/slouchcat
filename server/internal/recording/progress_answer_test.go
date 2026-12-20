package recording

import (
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// K32-T-49: getLiveRecording and the lists carry the progress of the profile, of no other profile.
func TestPlaybackProgressInAnswers(t *testing.T) {
	e := newPlayEnv(t)
	id, _ := e.recorded(1, model.RecordingCompleted, 13)
	s := login(pPrimary, 1)
	sid := e.mustStart(s, id).SessionID
	e.advance(10 * time.Second)
	if err := e.report(s, sid, 1, 12_000, 10_000); err != nil {
		t.Fatal(err)
	}
	rec, err := e.svc.Recording(e.ctx, nil, s, id)
	if err != nil {
		t.Fatal(err)
	}
	if p := rec.Progress; p == nil || p.PositionMs != 12_000 || p.DurationMs != 13_000 || !p.Watched {
		t.Fatalf("getLiveRecording: %+v", p)
	}
	list, err := e.svc.FindRecordings(e.ctx, nil, s, model.RecordingListQuery{View: "library", Limit: 10})
	if err != nil || len(list.Items) != 1 || list.Items[0].Progress == nil || list.Items[0].Progress.PositionMs != 12_000 {
		t.Fatalf("list: %+v, %v", list.Items, err)
	}
	other, err := e.svc.Recording(e.ctx, nil, login(pSecond, 2), id)
	if err != nil || other.Progress != nil {
		t.Errorf("another profile: %+v, %v", other.Progress, err)
	}
}
