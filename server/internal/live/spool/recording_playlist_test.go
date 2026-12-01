package spool

import (
	"strings"
	"testing"
	"time"
)

// The list of a recording (stage 5, 11 6.2, AK-L-140): a recording that ended is a VOD list with
// EXT-X-ENDLIST, a running one an EVENT list without it, which gets EXT-X-ENDLIST once it ended; a
// live list has neither.
func TestMediaPlaylistOfARecording(t *testing.T) {
	segs := []Segment{
		{Seq: 0, Duration: 2 * time.Second, At: t0},
		{Seq: 1, DiscSeq: 1, Duration: 2 * time.Second, At: t0.Add(30 * time.Second), Discontinuity: true},
	}
	uri := func(Segment) string { return "seg?lt=x" }
	vod := string(Media(MediaList{Segments: segs, Target: 2, Start: 0, URI: uri, Type: TypeVOD, Ended: true}))
	if !strings.Contains(vod, "#EXT-X-TARGETDURATION:2\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-MEDIA-SEQUENCE:0\n") ||
		!strings.HasSuffix(vod, "seg?lt=x\n#EXT-X-ENDLIST\n") || strings.Count(vod, "#EXT-X-DISCONTINUITY\n") != 1 {
		t.Errorf("VOD list:\n%s", vod)
	}
	event := string(Media(MediaList{Segments: segs, Target: 2, Start: 0, URI: uri, Type: TypeEvent}))
	if !strings.Contains(event, "#EXT-X-PLAYLIST-TYPE:EVENT\n") || strings.Contains(event, "ENDLIST") {
		t.Errorf("growing list:\n%s", event)
	}
	live := string(Media(MediaList{Segments: segs, Target: 2, Start: 0, URI: uri}))
	if strings.Contains(live, "PLAYLIST-TYPE") || strings.Contains(live, "ENDLIST") {
		t.Errorf("live list:\n%s", live)
	}
}
