//go:build livetest

package live

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The playlist and the seek of a tune with a session buffer against the simulator (concept 28
// stage 4, P6): the environment of the session buffers (tssEnv) and a parser of the media playlist
// with its header, its dates and its durations.

// tspList is a parsed media playlist.
type tspList struct {
	raw     string
	seq     int64 // EXT-X-MEDIA-SEQUENCE
	disc    int64 // EXT-X-DISCONTINUITY-SEQUENCE
	start   float64
	hasSt   bool
	skipped int
	segs    []tspSeg
}

// tspSeg is one listed segment: its address, its list number, its date and duration.
type tspSeg struct {
	listed
	num  int64 // the media sequence number in the list
	at   time.Time
	dur  time.Duration
	disc bool
}

var (
	tspSeqRe   = regexp.MustCompile(`(?m)^#EXT-X-MEDIA-SEQUENCE:(\d+)$`)
	tspDiscRe  = regexp.MustCompile(`(?m)^#EXT-X-DISCONTINUITY-SEQUENCE:(\d+)$`)
	tspStartRe = regexp.MustCompile(`(?m)^#EXT-X-START:TIME-OFFSET=([0-9.]+),PRECISE=YES$`)
	tspSkipRe  = regexp.MustCompile(`(?m)^#EXT-X-SKIP:SKIPPED-SEGMENTS=(\d+)$`)
)

func tspParse(raw string) tspList {
	l := tspList{raw: raw}
	if m := tspSeqRe.FindStringSubmatch(raw); m != nil {
		l.seq, _ = strconv.ParseInt(m[1], 10, 64)
	}
	if m := tspDiscRe.FindStringSubmatch(raw); m != nil {
		l.disc, _ = strconv.ParseInt(m[1], 10, 64)
	}
	if m := tspStartRe.FindStringSubmatch(raw); m != nil {
		l.start, _ = strconv.ParseFloat(m[1], 64)
		l.hasSt = true
	}
	if m := tspSkipRe.FindStringSubmatch(raw); m != nil {
		l.skipped, _ = strconv.Atoi(m[1])
	}
	num := l.seq + int64(l.skipped)
	var cur tspSeg
	for _, line := range strings.Split(raw, "\n") {
		switch {
		case line == "#EXT-X-DISCONTINUITY":
			cur.disc = true
		case strings.HasPrefix(line, "#EXT-X-PROGRAM-DATE-TIME:"):
			cur.at, _ = time.Parse("2006-01-02T15:04:05.000Z07:00", strings.TrimPrefix(line, "#EXT-X-PROGRAM-DATE-TIME:"))
		case strings.HasPrefix(line, "#EXTINF:"):
			f, _ := strconv.ParseFloat(strings.TrimSuffix(strings.TrimPrefix(line, "#EXTINF:"), ","), 64)
			cur.dur = time.Duration(f * float64(time.Second))
		default:
			if m := segRe.FindStringSubmatch(line); m != nil {
				cur.gen, _ = strconv.Atoi(m[1])
				cur.seq, _ = strconv.ParseInt(m[2], 10, 64)
				cur.num = num
				num++
				l.segs = append(l.segs, cur)
				cur = tspSeg{}
			}
		}
	}
	return l
}

// list reads the media playlist of the viewer (skip: a delta update).
func (v *viewer) list(skip bool) (tspList, error) {
	g, err := v.grant(true)
	if err != nil {
		return tspList{}, err
	}
	g.Skip = skip
	b, err := v.se.sess.Media(context.Background(), g)
	if err != nil {
		return tspList{}, err
	}
	return tspParse(string(b)), nil
}

// waitList waits until the playlist holds at least n segments of a buffer and returns it.
func (v *viewer) waitList(n int, within time.Duration) tspList {
	v.se.t.Helper()
	deadline := time.Now().Add(within)
	for {
		l, err := v.list(false)
		if err == nil && len(l.segs) >= n && l.segs[0].gen >= bufferGenBase {
			return l
		}
		if time.Now().After(deadline) {
			v.se.t.Fatalf("session %s: fewer than %d buffer segments listed within %v (%v):\n%s", v.ls.ID, n, within, err, l.raw)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// fetch reads one listed segment.
func (v *viewer) fetch(s tspSeg) ([]byte, error) { return v.segment(s.listed) }

// seek is seekLiveSession of the viewer.
func (v *viewer) seek(at time.Time) (model.LiveSession, error) {
	return v.se.sess.Seek(context.Background(), v.login, v.ls.ID, at)
}

// tspWaitSegments waits until buffer b holds at least n segments.
func tspWaitSegments(t *testing.T, b *timeshift.Buffer, n int, within time.Duration) []timeshift.Segment {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		if segs := b.Segments(); len(segs) >= n {
			return segs
		}
		if time.Now().After(deadline) {
			t.Fatalf("fewer than %d segments in the buffer within %v", n, within)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
