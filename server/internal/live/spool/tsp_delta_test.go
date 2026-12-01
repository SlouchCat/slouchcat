package spool

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// The playlist of a session buffer (concept 28 stage 4, 05 4.4, 10 11, W-2): a long live list with
// EXT-X-SERVER-CONTROL:CAN-SKIP-UNTIL, and on _HLS_skip=YES a delta update after the pattern of the
// radio: the segments wholly before the skip boundary become EXT-X-SKIP, the headers stay those of
// the full list, a delta never skips a discontinuity.

// tspSegments are n segments of 2 s from t0, numbered from 100; disc marks a discontinuity.
func tspSegments(n int, disc ...int) []Segment {
	segs := make([]Segment, n)
	d := int64(4)
	for i := range segs {
		segs[i] = Segment{Seq: int64(100 + i), Gen: 1 << 30, DiscSeq: d, Duration: 2 * time.Second, At: t0.Add(time.Duration(2*i) * time.Second)}
		for _, k := range disc {
			if k == i {
				d++
				segs[i].Discontinuity, segs[i].DiscSeq = true, d
			}
		}
	}
	return segs
}

func tspURI(s Segment) string { return fmt.Sprintf("seg/%d/%d?lt=x", s.Gen, s.Seq) }

func TestTimeshiftPlayDeltaPlaylist(t *testing.T) {
	segs := tspSegments(30)
	full := string(Media(MediaList{Segments: segs, Target: 2, Start: 4, SkipUntil: 12 * time.Second, URI: tspURI}))
	head := "#EXTM3U\n#EXT-X-VERSION:9\n#EXT-X-TARGETDURATION:2\n#EXT-X-SERVER-CONTROL:CAN-SKIP-UNTIL=12.0\n" +
		"#EXT-X-MEDIA-SEQUENCE:100\n#EXT-X-DISCONTINUITY-SEQUENCE:4\n#EXT-X-INDEPENDENT-SEGMENTS\n" +
		"#EXT-X-START:TIME-OFFSET=4.000,PRECISE=YES\n"
	if !strings.HasPrefix(full, head) || strings.Count(full, "#EXTINF") != 30 || strings.Contains(full, "EXT-X-SKIP:") ||
		strings.Count(full, "#EXT-X-PROGRAM-DATE-TIME") != 30 || strings.Contains(full, "PLAYLIST-TYPE") {
		t.Fatalf("full list:\n%s", full)
	}
	// The end of the list is t0+60 s, the skip boundary t0+48 s: segments 0 to 23 end at or before it.
	delta := string(Media(MediaList{Segments: segs, Target: 2, Start: 4, SkipUntil: 12 * time.Second, Skip: true, URI: tspURI}))
	if !strings.HasPrefix(delta, head+"#EXT-X-SKIP:SKIPPED-SEGMENTS=24\n#EXT-X-PROGRAM-DATE-TIME:2026-11-29T20:00:48.000Z\n#EXTINF:2.000000,\nseg/1073741824/124?lt=x\n") ||
		strings.Count(delta, "#EXTINF") != 6 || strings.Contains(delta, "seg/1073741824/123?") {
		t.Errorf("delta:\n%s", delta)
	}
	// A delta stops before a discontinuity, which is written after EXT-X-SKIP.
	segs = tspSegments(30, 10)
	delta = string(Media(MediaList{Segments: segs, Target: 2, Start: -1, SkipUntil: 12 * time.Second, Skip: true, URI: tspURI}))
	if !strings.Contains(delta, "#EXT-X-SKIP:SKIPPED-SEGMENTS=10\n#EXT-X-DISCONTINUITY\n#EXT-X-PROGRAM-DATE-TIME:2026-11-29T20:00:20.000Z\n") ||
		strings.Count(delta, "#EXTINF") != 20 || strings.Contains(delta, "EXT-X-START") {
		t.Errorf("delta before a discontinuity:\n%s", delta)
	}
	// A short list skips nothing; without CAN-SKIP-UNTIL a skip request gets the full list of
	// version 6 (the ring).
	short := string(Media(MediaList{Segments: tspSegments(5), Target: 2, Start: 0, SkipUntil: 12 * time.Second, Skip: true, URI: tspURI}))
	if strings.Contains(short, "EXT-X-SKIP:") || strings.Count(short, "#EXTINF") != 5 {
		t.Errorf("short delta:\n%s", short)
	}
	ring := string(Media(MediaList{Segments: tspSegments(30), Target: 2, Start: 0, Skip: true, URI: tspURI}))
	if !strings.HasPrefix(ring, "#EXTM3U\n#EXT-X-VERSION:6\n") || strings.Contains(ring, "SERVER-CONTROL") ||
		strings.Contains(ring, "EXT-X-SKIP:") || strings.Count(ring, "#EXTINF") != 30 {
		t.Errorf("list without CAN-SKIP-UNTIL:\n%s", ring)
	}
}
