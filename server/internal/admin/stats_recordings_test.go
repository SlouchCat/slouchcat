package admin

import (
	"context"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// fakeRecordingStats stands for package recording: it notes the period it was asked for and answers
// a fixed section.
type fakeRecordingStats struct {
	from, to int64
	loc      *time.Location
	answer   model.RecordingStats
}

func (f *fakeRecordingStats) Stats(_ context.Context, fromMs, toMs int64, loc *time.Location) (model.RecordingStats, error) {
	f.from, f.to, f.loc = fromMs, toMs, loc
	return f.answer, nil
}

// The section «Aufnahmen» (concept 32 section 16) comes from package recording for exactly the period
// and the zone of the other sections. The played and recorded time of the recordings never shows
// under the titles, profiles, devices or the grid of the library (section 16.5): with their rows in
// the database, every other section is what the library alone gives.
func TestStatsRecordingsSection(t *testing.T) {
	ctx := context.Background()
	st := newStack(t, "0.9.0")
	st.svc.now = func() time.Time { return statsNow }
	st.svc.WithLocation(zurich)
	seedStats(t, st.db.Write)
	exec(t, st.db.Write,
		`INSERT INTO recording_history (account_id, channel_name, kind, outcome, started_at, ended_at, duration_ms, bytes, played_ms, created_at, updated_at)
		   VALUES (1, 'Eins', 'single', 'completed', 1, `+strconv.FormatInt(ago(day), 10)+`, 3600000, 1880, 1200000, 1, 1)`,
		`INSERT INTO recording_watch_time (profile_id, quarter, played_ms) VALUES (1, `+strconv.FormatInt(ago(day)/900000, 10)+`, 900000), (2, `+strconv.FormatInt(ago(2*day)/900000, 10)+`, 300000)`,
	)
	fake := &fakeRecordingStats{answer: model.RecordingStats{Stock: model.RecordingStatsStock{Recordings: 1, Bytes: 1880}}}

	want := expectedStats(t, st.db.Read, 30, zurich)
	without, err := st.svc.Stats(ctx, 30)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(without, want) || without.Recordings != nil {
		t.Errorf("without the recording service:\n got %+v\nwant %+v", without, want)
	}

	st.svc.WithRecordings(fake)
	got, err := st.svc.Stats(ctx, 30)
	if err != nil {
		t.Fatal(err)
	}
	if got.Recordings == nil || !reflect.DeepEqual(*got.Recordings, fake.answer) {
		t.Fatalf("section %+v, want the answer of package recording", got.Recordings)
	}
	got.Recordings = nil
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the other sections changed with the recordings:\n got %+v\nwant %+v", got, want)
	}
	if fake.from != statsNow.Add(-30*day).UnixMilli() || fake.to != statsNow.UnixMilli()+1 || fake.loc != zurich {
		t.Errorf("asked for [%d, %d) in %v, want [%d, %d) in %v", fake.from, fake.to, fake.loc,
			statsNow.Add(-30*day).UnixMilli(), statsNow.UnixMilli()+1, zurich)
	}
}
