package live

import (
	"reflect"
	"testing"
	"time"
)

// TestRecordingProgrammesFallBackToTheCopy (concept 32 section 7.4, package 3b part 2): a recording
// finds its programme through the mapping its channel has now; only when the channel has no mapping
// (or is gone) through the programme channel the recording remembers.
func TestRecordingProgrammesFallBackToTheCopy(t *testing.T) {
	e, _, id, start := episodeEnv(t)
	ctx := t.Context()
	if err := e.s.LoadGuides(ctx, false); err != nil {
		t.Fatal(err)
	}
	from, until := start.Add(-time.Hour), start.Add(6*time.Hour)
	var source int64
	if err := e.db.Read.QueryRow(`SELECT epg_source_id FROM live_channels WHERE id = ?`, id).Scan(&source); err != nil {
		t.Fatal(err)
	}
	mapped, err := e.s.ChannelProgrammes(ctx, id, from, until)
	if err != nil || len(mapped) != 2 {
		t.Fatalf("programmes of «Eins»: %d, %v", len(mapped), err)
	}
	// The mapping of today wins over a copy that names another programme channel.
	got, err := e.s.RecordingProgrammes(ctx, id, source, "zwei.de", from, until)
	if err != nil || !reflect.DeepEqual(got, mapped) {
		t.Fatalf("with a mapping: %+v, %v", got, err)
	}
	// Without a mapping the copy decides.
	if _, err := e.db.Write.Exec(`UPDATE live_channels SET epg_mode = 'none' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	got, err = e.s.RecordingProgrammes(ctx, id, source, "eins.de", from, until)
	if err != nil || !reflect.DeepEqual(got, mapped) {
		t.Fatalf("by the copy: %+v, %v", got, err)
	}
	if got, err := e.s.RecordingProgrammes(ctx, id, 0, "", from, until); err != nil || len(got) != 0 {
		t.Fatalf("without a mapping and without a copy: %+v, %v", got, err)
	}
	// A channel that is gone finds its programmes by the copy too.
	got, err = e.s.RecordingProgrammes(ctx, 99999, source, "eins.de", from, until)
	if err != nil || !reflect.DeepEqual(got, mapped) {
		t.Fatalf("channel gone: %+v, %v", got, err)
	}
	// The window counts: nothing after the programme data.
	if got, err := e.s.RecordingProgrammes(ctx, id, source, "eins.de", until, until.Add(time.Hour)); err != nil || len(got) != 0 {
		t.Fatalf("after the programme data: %+v, %v", got, err)
	}
}
