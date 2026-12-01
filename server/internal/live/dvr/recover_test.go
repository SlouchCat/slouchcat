package dvr_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
)

// 12, 11 13.4: the shutdown closes the parts and keeps the recording «recording»; the start
// continues from the saved stand.
func TestDvrWriterShutdownAndRecover(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(12 * time.Second)
	r.settle(w)
	r.rec.Shutdown(t.Context())
	select {
	case <-w.Done():
		t.Fatal("the shutdown is no end of the hold")
	default:
	}
	p := r.parts(dvwRecA)
	if len(p) != 1 || p[0].State != dvr.PartClosed || r.state(dvwRecA) != dvr.StateRecording {
		t.Fatalf("parts %+v, state %s", p, r.state(dvwRecA))
	}
	next := dvr.NewRecorder(dvr.Options{DB: r.db, Space: r.space, Clock: r.clock})
	got, err := next.Recover(t.Context())
	if err != nil || len(got) != 1 || got[0].RecordingID != dvwRecA || got[0].PlaceID != 1 || got[0].Parts != 1 ||
		!got[0].From.Equal(time.UnixMilli(p[0].EndedAt.Int64).UTC()) {
		t.Fatalf("recovered %+v, %v", got, err)
	}
	if _, err := r.rec.Start(t.Context(), dvr.Job{RecordingID: dvwRecB, Stream: r.st}); err == nil {
		t.Fatal("a recorder that shut down starts a writer")
	}
}

// AK-L-144 (recovery part), 11 5.7: after a hard end in the middle of a part, the start closes it:
// the length is the last whole packet (the rest stays in the file), the index is rebuilt after its
// last good record, the row has the real length, and the TS is unchanged.
func TestDvrWriterRecoverOpenPart(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(25 * time.Second)
	r.settle(w)
	r.stop(w)
	whole := r.index(dvwRecA, 1)
	ts := r.partFile(dvwRecA, 1)
	// The state a SIGKILL leaves: the folder of a recording that was running, an index with five good
	// records and half a sixth, a TS with half a packet at its end, a row open with an old stand.
	dirB := filepath.Join(r.dir, dvwRecB)
	if err := os.Mkdir(dirB, 0o700); err != nil {
		t.Fatal(err)
	}
	crashed := append(append([]byte(nil), ts...), make([]byte, 100)...)
	if err := os.WriteFile(filepath.Join(dirB, "000001.ts"), crashed, 0o600); err != nil {
		t.Fatal(err)
	}
	idx := dvr.IndexHeader()
	for _, e := range whole[:5] {
		idx = dvr.AppendRecord(idx, e)
	}
	idx = append(idx, dvr.AppendRecord(nil, whole[5])[:13]...)
	if err := os.WriteFile(filepath.Join(dirB, "000001.idx"), idx, 0o600); err != nil {
		t.Fatal(err)
	}
	r.recording(dvwRecB)
	r.exec(`UPDATE live_recordings SET state = 'recording' WHERE id = ?`, dvwRecB)
	r.exec(`INSERT INTO live_recording_parts (recording_id, seq, storage_id, started_at, bytes, state) VALUES (?, 1, 1, ?, ?, 'open')`,
		dvwRecB, r.parts(dvwRecA)[0].StartedAt, len(ts)/2)
	next := dvr.NewRecorder(dvr.Options{DB: r.db, Space: r.space, Clock: r.clock})
	got, err := next.Recover(t.Context())
	if err != nil || len(got) != 2 {
		t.Fatalf("recovered %+v, %v", got, err)
	}
	p := r.parts(dvwRecB)
	if len(p) != 1 || p[0].State != dvr.PartClosed || p[0].Bytes != int64(len(ts)) {
		t.Fatalf("part %+v, want closed with %d bytes", p, len(ts))
	}
	rebuilt := r.index(dvwRecB, 1)
	var want, have []int64
	for _, e := range whole {
		want = append(want, e.Offset)
	}
	for _, e := range rebuilt {
		have = append(have, e.Offset)
	}
	if len(want) != len(have) {
		t.Fatalf("rebuilt index %v, want %v", have, want)
	}
	for i := range want {
		if want[i] != have[i] || whole[i].Kind != rebuilt[i].Kind || whole[i].PTS != rebuilt[i].PTS {
			t.Fatalf("record %d: %+v, want %+v", i, rebuilt[i], whole[i])
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dirB, "000001.ts")); string(b) != string(crashed) {
		t.Fatal("the recovery changed the TS")
	}
	var lastKey time.Time
	for _, e := range rebuilt {
		if e.Kind == dvr.EntryKeyframe {
			lastKey = e.At
		}
	}
	for _, v := range got {
		if v.RecordingID == dvwRecB && (!v.From.Equal(lastKey.Truncate(time.Millisecond)) || v.Parts != 1) {
			t.Fatalf("recovered %+v, want from the last keyframe %v", v, lastKey)
		}
	}
	// A second start finds nothing open any more.
	if again, err := next.Recover(t.Context()); err != nil || len(again) != 2 {
		t.Fatalf("second recovery %+v, %v", again, err)
	}
	if p := r.parts(dvwRecB); p[0].Bytes != int64(len(ts)) {
		t.Fatalf("second recovery changed the part: %+v", p)
	}
}

// 11 5.7, 10.6: an open part whose file is gone is «missing», and the recording says so.
func TestDvrWriterRecoverMissingFile(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.recording(dvwRecB)
	r.exec(`UPDATE live_recordings SET state = 'recording' WHERE id = ?`, dvwRecB)
	r.exec(`INSERT INTO live_recording_parts (recording_id, seq, storage_id, started_at, bytes, state) VALUES (?, 1, 1, 1, 5000, 'open')`, dvwRecB)
	got, err := r.rec.Recover(t.Context())
	if err != nil || len(got) != 1 || got[0].Parts != 0 {
		t.Fatalf("recovered %+v, %v", got, err)
	}
	var missing int
	if err := r.db.Read.QueryRowContext(t.Context(), `SELECT files_missing FROM live_recordings WHERE id = ?`, dvwRecB).Scan(&missing); err != nil {
		t.Fatal(err)
	}
	if p := r.parts(dvwRecB); len(p) != 1 || p[0].State != dvr.PartMissing || missing != 1 || r.recordingBytes(dvwRecB) != 0 {
		t.Fatalf("parts %+v, files_missing %d", p, missing)
	}
}

// Rule 13, interpretation Z-2: the recovery repairs a part only below the folder the location
// opened; a part at a place it refuses to open (sandbox mode, outside the cache) stays open and
// untouched for the next start.
func TestSandboxRecordingRecoveryOnlyBelowOpenedRoot(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.space.Refuse(1, true)
	r.recording(dvwRecB)
	r.exec(`UPDATE live_recordings SET state = 'recording' WHERE id = ?`, dvwRecB)
	r.exec(`INSERT INTO live_recording_parts (recording_id, seq, storage_id, started_at, bytes, state) VALUES (?, 1, 1, 1, 0, 'open')`, dvwRecB)
	if _, err := r.rec.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if p := r.parts(dvwRecB); len(p) != 1 || p[0].State != dvr.PartOpen {
		t.Fatalf("parts %+v: the recovery touched a part it could not open", p)
	}
	if files := dvwFiles(t, r.dir); len(files) != 0 {
		t.Fatalf("the recovery wrote %v", files)
	}
}
