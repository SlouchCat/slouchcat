package live

import (
	"context"
	"testing"
	"time"
)

// fakeRecordingAlertNotifier is a fakeAlertNotifier that also takes the report of a recording.
type fakeRecordingAlertNotifier struct{ fakeAlertNotifier }

func (f *fakeRecordingAlertNotifier) LiveRecordingOutage(_ context.Context, ch int64, since time.Time) {
	f.add(alertCall{kind: "recording", channelID: ch, since: since})
}

// The outage of the channel of a recording (11 11, F-4) goes to the notifier without names when it
// takes such reports, and as an ordinary outage with the names otherwise.
func TestNotifyAlertsRecordingOutage(t *testing.T) {
	db := openDB(t)
	seedLive(t, db)
	since := time.UnixMilli(1_800_000_000_000)
	rec := &fakeRecordingAlertNotifier{}
	a := NewNotifyAlerts(db, rec, nil)
	if !a.RecordingOutage(t.Context(), 1, 1, since) {
		t.Fatal("report not taken")
	}
	a.Wait()
	if got := rec.list(); len(got) != 1 || got[0].kind != "recording" || got[0].channelID != 1 || got[0].channel != "" ||
		got[0].source != "" || !got[0].since.Equal(since) {
		t.Errorf("calls %+v, want one recording outage without names", got)
	}
	plain := &fakeAlertNotifier{}
	a = NewNotifyAlerts(db, plain, nil)
	a.RecordingOutage(t.Context(), 1, 1, since)
	a.Wait()
	if got := plain.list(); len(got) != 1 || got[0].kind != "outage" || got[0].channel != "Testsender A" {
		t.Errorf("calls %+v, want the ordinary outage", got)
	}
}
