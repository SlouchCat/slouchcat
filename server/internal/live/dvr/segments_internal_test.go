package dvr

import (
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
)

// N-6: a keyframe record at the readable end of a closed part has no bytes: the part ends before
// it, the segment before it is listed, and no segment has 0 bytes.
func TestDvrWriterSegmentsKeyframeAtEnd(t *testing.T) {
	sec := mpegts.Ticks(time.Second)
	end := int64(2000 * mpegts.PacketSize)
	entries := []entry{
		{Kind: entryKeyframe, Offset: mpegts.PacketSize * 2, PTS: 0},
		{Kind: entryKeyframe, Offset: 1000 * mpegts.PacketSize, PTS: 3 * sec},
		{Kind: entryKeyframe, Offset: end, PTS: 6 * sec},
	}
	segs := segmentsOf(1, entries, end, true)
	if len(segs) != 2 || segs[1].Offset+segs[1].Length != end || segs[1].Duration != 3*time.Second {
		t.Fatalf("segments %+v", segs)
	}
	for _, s := range segs {
		if s.Length <= 0 {
			t.Fatalf("segment of %d bytes", s.Length)
		}
	}
}
