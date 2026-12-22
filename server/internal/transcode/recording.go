package transcode

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"time"
)

// Feeder opens n bytes of a recording's file from off on (concept 32 section 11.6). The session
// hands ffmpeg nothing else: no path, no address. The caller (package recording) reads them through
// its store; the returned reader is closed when the run ends. A run opens the feed once while it is
// prepared: its anchors and the times of its boundaries are read at their places in the same reader.
type Feeder func(ctx context.Context, off, n int64) (FeedReader, error)

// FeedReader is the section of a recording's file a Feeder hands: read in order from its start
// (Read) or at a place within it (ReadAt, counted from the section's start). It never reads beyond
// the section's n bytes.
type FeedReader interface {
	io.Reader
	io.ReaderAt
	io.Closer
}

// recordingInput is the input of a recording's session: the feed of its bytes and the environment
// of its encodes (recordingEnv).
type recordingInput struct {
	feed   Feeder
	getenv func(string) string // the server's environment, read only for hardwareEnv
	// sections holds the anchor of the first entry point of each section read so far; guarded by
	// the session's mu.
	sections map[int]sectionAnchor
	// cuts holds the picture at each boundary read so far (runCuts); guarded by the session's mu.
	cuts map[int]cutPoint
}

// RecordingSegment is one segment of a recording as the index cuts it (concept 32 sections 11.2
// and 11.6): the bytes of the file from the tables before an entry point up to where the next
// segment begins, the recording time it covers and whether a seam lies before it. The caller
// (package recording) cuts them from the same entry points as the form Original.
type RecordingSegment struct {
	Offset, End  int64
	At, Duration time.Duration
	Seam         bool
}

// recordingTargetDuration is EXT-X-TARGETDURATION of a recording's playlist: fixed, because a
// growing playlist must not change it (concept 32 section 11.2, assumption 13 of 19.3).
const recordingTargetDuration = 10

// NewRecordingPlan plans the form Wandlung of a recording (concept 32 section 11.6): the target is
// resolved as NewPlan does (rung, bit-rate cap, cost, size, bandwidth) from the recording's probe;
// the segments come from the index (segs), with a forced boundary at every seam, and carry their
// bytes. A recording burns in no subtitle. Audio that only the split layout carries (AC-3 and
// E-AC-3 copied, an AC-3 encode, delayedInit) is encoded as AAC instead. So is AAC itself, with the
// channels of the track: a transport stream carries it as ADTS, the mp4 muxer writes the head
// (+empty_moov) before the first packet gave it the AudioSpecificConfig, and the browser's MSE
// refuses a head without it. NewPlan stays as it is.
func NewRecordingPlan(p Probe, t Target, segs []RecordingSegment) (Plan, error) {
	if t.Mode != ModeRemux && t.Mode != ModeTranscode {
		return Plan{}, fmt.Errorf("unknown mode %q", t.Mode)
	}
	if (t.Mode == ModeRemux) != t.VideoCopy {
		return Plan{}, errors.New("remux copies the video, transcode encodes it")
	}
	t.SubtitleBurnIn, t.BurnInPath = -1, ""
	if a, ok := selectedAudio(p, t); ok && t.AudioCopy && !CopyableAudio(a.Codec) {
		t.AudioCopy = false
	}
	if delayedInit(p, t) {
		t.AudioCopy, t.AudioCodec = false, ""
	}
	if a, ok := selectedAudio(p, t); ok && t.AudioCopy && a.Codec == "aac" {
		t.AudioCopy, t.AudioCodec, t.AudioChannels, t.AudioRate = false, "", a.Channels, 0
	}
	v, hasVideo := videoStream(p)
	if _, hasAudio := audioStream(p); !hasVideo && !hasAudio {
		return Plan{}, errors.New("recording has neither video nor audio")
	}
	videoBitrate := 0
	if t.Mode == ModeTranscode && hasVideo {
		if !isHDR(v) {
			t.Tonemap = false
		}
		limit, err := heightLimit(t)
		if err != nil {
			return Plan{}, err
		}
		t.MaxHeight = limit
		h := limit
		if v.Height > 0 {
			h = min(h, v.Height)
		}
		r := rungFor(h)
		t.Quality, videoBitrate = r.Quality, r.Bitrate
		if t.MaxBitrate > 0 && t.MaxBitrate < videoBitrate {
			videoBitrate = t.MaxBitrate
		}
	}
	plan := Plan{Target: t, Cost: Cost(Source{Probe: p}, t), VideoBitrate: videoBitrate, Pieces: []RecordingPiece{}}
	plan.Width, plan.Height = outputSize(v, t)
	plan.Bandwidth = bandwidth(p, t, videoBitrate)
	if err := plan.appendRecording(segs); err != nil {
		return Plan{}, err
	}
	if len(plan.Segments) == 0 {
		return Plan{}, errors.New("recording plan has no segments")
	}
	return plan, nil
}

// appendRecording appends the next segments of a recording: each begins where the one before
// ended, in bytes and in recording time, and a seam opens the next section. The time of a segment
// follows the one before (W-3): the cutter of package recording lifts a segment without length to
// a millisecond, so the next one may begin a millisecond before the one before ended; it then
// begins where that ended and keeps at least a millisecond. So the segments of the plan are always
// the pieces of the form Original. A gap in the bytes or the time is refused. Known segments never
// change; on an error nothing is appended.
func (p *Plan) appendRecording(segs []RecordingSegment) error {
	n := len(p.Segments)
	end, at, section := int64(-1), time.Duration(-1), 0
	if n > 0 {
		end, at, section = p.Pieces[n-1].End, p.Segments[n-1].Start+p.Segments[n-1].Duration, p.Pieces[n-1].Section
	}
	segments, pieces := slices.Clone(p.Segments), slices.Clone(p.Pieces)
	for _, s := range segs {
		switch {
		case s.Offset < 0 || s.End <= s.Offset || s.Duration <= 0:
			return fmt.Errorf("recording segment %d: bytes %d..%d, duration %v", len(segments), s.Offset, s.End, s.Duration)
		case end >= 0 && s.Offset != end:
			return fmt.Errorf("recording segment %d begins at byte %d, the one before ended at %d", len(segments), s.Offset, end)
		case at >= 0 && s.At > at:
			return fmt.Errorf("recording segment %d begins at %v, the one before ended at %v", len(segments), s.At, at)
		}
		if s.Seam && len(segments) > 0 {
			section++
		}
		start, stop := s.At, s.At+s.Duration
		if at >= 0 {
			start, stop = at, max(stop, at+time.Millisecond)
		}
		segments = append(segments, Segment{Start: start, Duration: stop - start})
		pieces = append(pieces, RecordingPiece{Offset: s.Offset, End: s.End, Section: section})
		end, at = s.End, stop
	}
	p.Segments, p.Pieces = segments, pieces
	if k := len(segments); k > 0 {
		p.Duration = segments[k-1].Start + segments[k-1].Duration
	}
	return nil
}

// Extend appends the next segments of a growing recording to the session's plan (concept 32
// section 11.3): known segments never change. ended marks the recording's end: the playlist gets
// it. A session of a file cannot grow.
func (s *Session) Extend(segs []RecordingSegment, ended bool) error {
	if s.rec == nil {
		return errors.New("the plan of a file does not grow")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended && len(segs) > 0 {
		return errors.New("the recording has ended")
	}
	if err := s.plan.appendRecording(segs); err != nil {
		return err
	}
	s.done = append(s.done, make([]bool, len(s.plan.Segments)-len(s.done))...)
	s.ended = s.ended || ended
	s.broadcastLocked()
	return nil
}

// Sections returns the number of sections of the plan known now.
func (s *Session) Sections() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := len(s.plan.Pieces); n > 0 {
		return s.plan.Pieces[n-1].Section + 1
	}
	return 1
}

// RecordingPlaylist renders the media playlist of a recording (concept 32 sections 11.3 and 11.6):
// type EVENT from the start (EXT-X-START with offset 0), the fixed target duration, a
// discontinuity and the init segment of the section (EXT-X-MAP) at every seam, and the end only
// once the recording has ended.
func (s *Session) RecordingPlaylist(initURL func(section int) string, segmentURL func(i int) string) []byte {
	s.mu.Lock()
	p, ended := s.plan, s.ended
	s.mu.Unlock()
	return recordingPlaylist(p, ended, initURL, segmentURL)
}

func recordingPlaylist(p Plan, ended bool, initURL func(section int) string, segmentURL func(i int) string) []byte {
	var b bytes.Buffer
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:7\n")
	fmt.Fprintf(&b, "#EXT-X-TARGETDURATION:%d\n", recordingTargetDuration)
	b.WriteString("#EXT-X-PLAYLIST-TYPE:EVENT\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-START:TIME-OFFSET=0\n#EXT-X-INDEPENDENT-SEGMENTS\n")
	section := -1
	for i, seg := range p.Segments {
		if sec := p.Pieces[i].Section; sec != section {
			if section >= 0 {
				b.WriteString("#EXT-X-DISCONTINUITY\n")
			}
			fmt.Fprintf(&b, "#EXT-X-MAP:URI=%q\n", initURL(sec))
			section = sec
		}
		fmt.Fprintf(&b, "#EXTINF:%s,\n%s\n", strconv.FormatFloat(seg.Duration.Seconds(), 'f', 3, 64), segmentURL(i))
	}
	if ended {
		b.WriteString("#EXT-X-ENDLIST\n")
	}
	return b.Bytes()
}
