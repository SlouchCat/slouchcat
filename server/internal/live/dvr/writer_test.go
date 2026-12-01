package dvr_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
	"github.com/slouchcat/slouchcat/server/internal/live/spool"
)

// AK-L-014 (writing), AK-L-182: the part holds the packets of the ring unchanged from a keyframe
// on, with PAT and PMT before them; every track is there; no second file; the size in the
// database is the file's.
func TestDvrWriterOriginalBytes(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{Audio: 3, Languages: []string{"deu", "eng", "fra"}}, nil)
	r.write(4 * time.Second) // the ring before the start
	w := r.start(dvwRecA, nil)
	r.write(30 * time.Second)
	r.settle(w)
	res := r.stop(w)
	if res.Parts != 1 || res.Gaps != 0 {
		t.Fatalf("result %+v, want one part, no gap", res)
	}
	if got := dvwFiles(t, r.dir); len(got) != 2 || got[0] != dvr.IndexPath(dvwRecA, 1) || got[1] != dvr.PartPath(dvwRecA, 1) {
		t.Fatalf("files %v, want only the part and its index", got)
	}
	part := r.partFile(dvwRecA, 1)
	idx := r.index(dvwRecA, 1)
	first := idx[0]
	if first.Kind != dvr.EntryKeyframe || first.Offset == 0 || first.Offset%mpegts.PacketSize != 0 {
		t.Fatalf("first record %+v, want a keyframe after the tables", first)
	}
	if mpegts.PID(part) != mpegts.PATPID {
		t.Fatalf("the part starts with PID %d, want the PAT", mpegts.PID(part))
	}
	body := part[first.Offset:]
	r.mu.Lock()
	k := bytes.Index(r.stream, body[:4*mpegts.PacketSize])
	src := r.stream
	r.mu.Unlock()
	if k < 0 || k+len(body) > len(src) || sha256.Sum256(body) != sha256.Sum256(src[k:k+len(body)]) {
		t.Fatalf("the part after its tables is no unchanged piece of the source (at %d)", k)
	}
	pids := func(b []byte) map[uint16]bool {
		m := map[uint16]bool{}
		for i := 0; i+mpegts.PacketSize <= len(b); i += mpegts.PacketSize {
			m[mpegts.PID(b[i:])] = true
		}
		return m
	}
	if want, got := pids(src[k:]), pids(body); len(got) != len(want) || len(got) < 5 {
		t.Fatalf("PIDs of the part %v, of the source %v (PAT, PMT, video, three audio tracks)", got, want)
	}
	parts := r.parts(dvwRecA)
	if len(parts) != 1 || parts[0].State != dvr.PartClosed || parts[0].Bytes != int64(len(part)) ||
		r.recordingBytes(dvwRecA) != int64(len(part)) || parts[0].DataErrors != 0 {
		t.Fatalf("rows %+v, recording %d, file %d", parts, r.recordingBytes(dvwRecA), len(part))
	}
	if idx[len(idx)-1].Kind != dvr.EntryEnd || idx[len(idx)-1].Offset != int64(len(part)) {
		t.Fatalf("the index ends with %+v, want the end at %d", idx[len(idx)-1], len(part))
	}
	if r.state(dvwRecA) != dvr.StateRecording {
		t.Fatalf("state %s: the writer moves waiting to recording", r.state(dvwRecA))
	}
	_, _, joined := r.budget.Taken()
	if taken, _, _ := r.budget.Taken(); taken != 0 || joined != 0 {
		t.Fatalf("budget after the stop: %d bytes taken, %d writers", taken, joined)
	}
}

// 11 5.3: fdatasync every 10 s, and only then the saved stand goes to the database.
func TestDvrWriterSyncSavesStand(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.write(4 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(5 * time.Second)
	r.settle(w)
	if p := r.parts(dvwRecA); len(p) != 1 || p[0].Bytes != 0 || p[0].State != dvr.PartOpen {
		t.Fatalf("before the first sync: %+v, want an open part with nothing saved", p)
	}
	r.write(11 * time.Second) // past 10 s since the writer began the part
	r.settle(w)
	p := r.parts(dvwRecA)
	if len(p) != 1 || p[0].Bytes == 0 || p[0].Bytes%mpegts.PacketSize != 0 || p[0].Bytes > int64(len(r.partFile(dvwRecA, 1))) {
		t.Fatalf("after the sync: %+v (file %d)", p, len(r.partFile(dvwRecA, 1)))
	}
	if r.recordingBytes(dvwRecA) != p[0].Bytes {
		t.Fatalf("recording %d, part %d", r.recordingBytes(dvwRecA), p[0].Bytes)
	}
	r.stop(w)
}

// The playlist: segments from keyframes of at least 2 s, contiguous in the part, each read back
// with PAT and PMT before it.
func TestDvrWriterSegments(t *testing.T) {
	// About 200 kB/s: a block of 1 MiB is full every 5 s, so the growing list has segments.
	r := newDvwRig(t, mpegtstest.Config{GOP: time.Second, KeyBytes: 60000, FrameBytes: 20000, AudioBytes: 400}, nil)
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(21 * time.Second)
	r.settle(w)
	pr, err := r.rec.Parts(t.Context(), dvwRecA)
	if err != nil {
		t.Fatal(err)
	}
	l, err := pr.List(t.Context())
	if err != nil || l.Complete || len(l.Segments) < 5 {
		t.Fatalf("growing list: %d segments, complete %v, %v", len(l.Segments), l.Complete, err)
	}
	grown := len(l.Segments)
	changed := pr.Changed()
	r.write(10 * time.Second)
	r.settle(w)
	select {
	case <-changed:
	default:
		t.Fatal("no change signalled while the part grew")
	}
	r.stop(w)
	r.exec(`UPDATE live_recordings SET state = 'completed' WHERE id = ?`, dvwRecA)
	l, err = pr.List(t.Context())
	if err != nil || !l.Complete || len(l.Segments) <= grown {
		t.Fatalf("final list: %d segments (before %d), complete %v, %v", len(l.Segments), grown, l.Complete, err)
	}
	part := r.partFile(dvwRecA, 1)
	var total time.Duration
	for i, s := range l.Segments {
		if s.Part != 1 || i > 0 && s.Discontinuity {
			t.Fatalf("segment %d: %+v", i, s)
		}
		if s.Duration < spool.MinDuration { // the last one too: a short tail joins the segment before it
			t.Fatalf("segment %d: %+v shorter than %v", i, s, spool.MinDuration)
		}
		if i < len(l.Segments)-1 {
			if s.Offset+s.Length != l.Segments[i+1].Offset {
				t.Fatalf("segment %d: %+v, next at %d", i, s, l.Segments[i+1].Offset)
			}
		}
		b, err := pr.Read(t.Context(), s)
		if err != nil {
			t.Fatal(err)
		}
		if mpegts.PID(b) != mpegts.PATPID || !bytes.HasSuffix(b, part[s.Offset:s.Offset+s.Length]) {
			t.Fatalf("segment %d read back wrong", i)
		}
		total += s.Duration
	}
	if last := l.Segments[len(l.Segments)-1]; last.Offset+last.Length != int64(len(part)) {
		t.Fatalf("the last segment ends at %d, the part at %d", last.Offset+last.Length, len(part))
	}
	// 31 s written after the start, and the reader began at the last complete GOP before it.
	if total < 30*time.Second || total > 34*time.Second {
		t.Fatalf("the segments last %v for 31 s of stream and up to two GOPs of run-up", total)
	}
	if l.Target < 2 {
		t.Fatalf("target %d", l.Target)
	}
}

// U-16, interpretation Z-17: the tracks outside the TS are noted at the part (not recorded).
func TestDvrWriterOutOfStreamTracks(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.st.SetParams(dvr.StreamParams{StreamID: 0, OutOfStream: []dvr.Track{{Kind: "subtitles", Language: "deu"}}})
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(4 * time.Second)
	r.settle(w)
	r.stop(w)
	p := r.parts(dvwRecA)
	var params dvr.PartParams
	if len(p) != 1 || !p[0].Params.Valid || json.Unmarshal([]byte(p[0].Params.String), &params) != nil ||
		len(params.OutOfStream) != 1 || params.OutOfStream[0] != (dvr.Track{Kind: "subtitles", Language: "deu"}) {
		t.Fatalf("params %+v", p)
	}
}
