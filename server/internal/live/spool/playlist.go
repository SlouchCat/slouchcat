package spool

import (
	"fmt"
	"strings"
)

// The playlists of a live output (streaming 4.4, 08 4.1), built per request like the radio's
// (server/internal/radio/playlist.go). Without session buffer a live list holds the newest
// complete segments only: no EXT-X-PLAYLIST-TYPE, no EXT-X-ENDLIST, no delta updates. The
// discontinuity sequence counts every discontinuity up to the first listed segment, its own
// included (RFC 8216 6.2.2), so that segment carries no EXT-X-DISCONTINUITY; every later one
// with a discontinuity does.

// dateFormat is EXT-X-PROGRAM-DATE-TIME with milliseconds in UTC.
const dateFormat = "2006-01-02T15:04:05.000Z07:00"

// MediaList is what Media writes.
type MediaList struct {
	// Segments are the listed segments, oldest first.
	Segments []Segment
	// NextSeq and DiscSeq stand in the header of an empty list (the next segment to come).
	NextSeq int64
	DiscSeq int64
	// Target is the target duration in seconds.
	Target int
	// Start is EXT-X-START:TIME-OFFSET in seconds from the start of the list (the server sets the
	// start point, streaming 5.3); negative leaves the tag out.
	Start float64
	// URI is the address of a segment relative to the list.
	URI func(Segment) string
}

// Media writes the media playlist.
func Media(l MediaList) []byte {
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:6\n")
	fmt.Fprintf(&b, "#EXT-X-TARGETDURATION:%d\n", max(l.Target, MinTarget))
	seq, dsn := l.NextSeq, l.DiscSeq
	if len(l.Segments) > 0 {
		seq, dsn = l.Segments[0].Seq, l.Segments[0].DiscSeq
	}
	fmt.Fprintf(&b, "#EXT-X-MEDIA-SEQUENCE:%d\n", seq)
	fmt.Fprintf(&b, "#EXT-X-DISCONTINUITY-SEQUENCE:%d\n", dsn)
	b.WriteString("#EXT-X-INDEPENDENT-SEGMENTS\n")
	if l.Start >= 0 && len(l.Segments) > 0 {
		fmt.Fprintf(&b, "#EXT-X-START:TIME-OFFSET=%.3f,PRECISE=YES\n", l.Start)
	}
	for i, seg := range l.Segments {
		if seg.Discontinuity && i > 0 {
			b.WriteString("#EXT-X-DISCONTINUITY\n")
		}
		fmt.Fprintf(&b, "#EXT-X-PROGRAM-DATE-TIME:%s\n", seg.At.UTC().Format(dateFormat))
		fmt.Fprintf(&b, "#EXTINF:%.6f,\n%s\n", seg.Duration.Seconds(), l.URI(seg))
	}
	return []byte(b.String())
}

// Variant is the one variant of a master playlist, from the stored stream parameters (streaming
// 4.4 «Übergeordnete Liste»: Media3 prepares without looking into the first segment).
type Variant struct {
	Bandwidth     int64  // bit/s, at least 1
	Codecs        string // RFC 6381 codec list; empty leaves CODECS out
	Width, Height int    // 0 leaves RESOLUTION out
	FrameRate     float64
	URI           string
}

// Master writes the master playlist with one variant.
func Master(v Variant) []byte {
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:6\n#EXT-X-INDEPENDENT-SEGMENTS\n")
	fmt.Fprintf(&b, "#EXT-X-STREAM-INF:BANDWIDTH=%d", max(v.Bandwidth, 1))
	if v.Codecs != "" {
		fmt.Fprintf(&b, ",CODECS=\"%s\"", v.Codecs)
	}
	if v.Width > 0 && v.Height > 0 {
		fmt.Fprintf(&b, ",RESOLUTION=%dx%d", v.Width, v.Height)
	}
	if v.FrameRate > 0 {
		fmt.Fprintf(&b, ",FRAME-RATE=%.3f", v.FrameRate)
	}
	fmt.Fprintf(&b, "\n%s\n", v.URI)
	return []byte(b.String())
}

// Window returns the n newest segments of segs (oldest first) that keep reports true for.
func Window(segs []Segment, n int, keep func(Segment) bool) []Segment {
	out := make([]Segment, 0, n)
	for i := len(segs) - 1; i >= 0 && len(out) < n; i-- {
		if keep == nil || keep(segs[i]) {
			out = append(out, segs[i])
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// Codecs returns the RFC 6381 codec list of a picture and a sound codec (mpegts names), as far as
// it is known without the parameter sets: H.264 High at level 4.0, HEVC Main, AAC-LC, MP2 and
// AC-3. An unknown codec leaves the list empty, so a player looks at the segment instead.
func Codecs(video, audio string) string {
	var out []string
	switch video {
	case "h264":
		out = append(out, "avc1.640028")
	case "hevc":
		out = append(out, "hvc1.1.6.L120.90")
	case "mpeg2video":
		out = append(out, "mp2v.61")
	case "":
	default:
		return ""
	}
	switch audio {
	case "aac":
		out = append(out, "mp4a.40.2")
	case "mp2":
		out = append(out, "mp4a.40.34")
	case "ac3":
		out = append(out, "ac-3")
	case "eac3":
		out = append(out, "ec-3")
	case "":
	default:
		return ""
	}
	return strings.Join(out, ",")
}
