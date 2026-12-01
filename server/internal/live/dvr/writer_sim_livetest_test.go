//go:build livetest

package dvr_test

import (
	"log/slog"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/dvr/dvrtest"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
)

// AK-L-014, AK-L-015 (writing part), AK-L-081 (file part) against the simulator: a channel with
// three sound tracks (AAC, MP2, AC-3, like Q-I) received over HTTP-TS; the recording holds every
// track in the PMT and in the packets, without data errors and without a gap, and no process ran.
func TestDvrWriterSimulatorAllTracks(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	h := dvwSimChannel(t, 4, livetest.SynthOptions{Duration: 8 * time.Second, GOP: time.Second,
		Audio: []byte{livetest.TypeAAC, livetest.TypeMP2Audio, livetest.TypeAC3}})
	dvwWaitStream(t, h, 2*time.Second)
	rec := dvr.NewRecorder(dvr.Options{DB: r.db, Space: r.space, Budget: r.budget, Logger: slog.New(slog.DiscardHandler),
		SyncEvery: time.Second})
	r.recording(dvwRecA)
	w, err := rec.Start(t.Context(), dvr.Job{RecordingID: dvwRecA, Stream: dvrtest.NewStream(h, dvr.StreamParams{})})
	if err != nil {
		t.Fatal(err)
	}
	dvwWaitStream(t, h, 12*time.Second)
	res, err := w.Stop(t.Context(), time.Now())
	if err != nil || res.Parts != 1 || res.Gaps != 0 {
		t.Fatalf("result %+v, %v", res, err)
	}
	part := r.partFile(dvwRecA, 1)
	an := mpegts.NewAnalyzer(0)
	seen := map[uint16]int{}
	for i := 0; i+mpegts.PacketSize <= len(part); i += mpegts.PacketSize {
		if _, err := an.Feed(part[i : i+mpegts.PacketSize]); err != nil {
			t.Fatalf("packet %d: %v", i/mpegts.PacketSize, err)
		}
		seen[mpegts.PID(part[i:])]++
	}
	prog, ok := an.Program()
	if !ok || len(prog.Streams) != 4 {
		t.Fatalf("PMT of the recording: %+v, want a picture and three sound tracks", prog)
	}
	for _, s := range prog.Streams {
		if seen[s.PID] < 10 {
			t.Fatalf("track %d (type %#x) has %d packets in the recording", s.PID, s.Type, seen[s.PID])
		}
	}
	p := r.parts(dvwRecA)
	if len(p) != 1 || p[0].DataErrors != 0 || p[0].Bytes != int64(len(part)) || int64(len(part)) < h.Stats().Bitrate/8*8 {
		t.Fatalf("part %+v, file %d", p, len(part))
	}
}
