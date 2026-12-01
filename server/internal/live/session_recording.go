package live

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/live/spool"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// The playback of a recording in a live session (concept 28 stage 5, 11-dvr.md 6, T-9, variant
// (A)): the same session type as live TV, with the parts of the recording instead of the ring as
// its source. createLiveSession with recordingId opens it after the right «Live-TV» and the access
// rule of the recordings (package dvr: the own recording with «Aufnahmen», or for the primary
// profile one of a profile with an age limit; everything else is the same 404). The session has no
// channel, no hold and no tune after the first (tuneLiveSession answers 409 session_kind).
//
// The direct path lists the segments of the parts (dvr.PartReader): byte ranges from a keyframe
// with PAT and PMT before them, never across a part, a discontinuity at every part, gap and wrap,
// each with its program date-time. A recording that has ended is a VOD list with EXT-X-ENDLIST; a
// running one an EVENT list that grows and gets EXT-X-ENDLIST at its end (state recording_live, then
// recording_done). The first playback starts at the core (the start of the programme), a later
// one at the own progress (EXT-X-START, startPosition).
//
// The path is decided per section: from the stream parameters of each part (its PAT and PMT, its
// first keyframe and the parameters stored when it was written), the capabilities of the device
// and the limits of account and profile, with the function of T-14. Interpretation of the build
// session: when one part needs a transcode the whole session transcodes (a VOD list cannot change
// its source later); each part then gets its own target, and a part that would play directly is
// encoded with the video ladder too (ffmpeg cannot copy picture and sound at once). A running
// recording that plays directly and grows a part that needs a transcode goes on with the
// transcode from that part: its list loses the type EVENT then (a list after the change of the
// source, like the session buffer of stage 4). Only with containment (E-28-04 (b), Z-19): without
// it a recording that needs a transcode does not play («start_failed», containment_unavailable).
//
// The transcode reads the parts from a segment on (recInput): a new run of ffmpeg at every part, at
// a discontinuity and wrap of the source time, and before 24 hours (04 7.5, 14.7), at most two
// restarts in 10 seconds per session; it runs at most aheadSegments ahead of what the client
// fetched. A seek (seekLiveSession, also without «Timeshift») is a new start position on the direct
// path and a new output from the segment of the time with a transcode (05 4.5).
//
// Ends: the heartbeat checks right, sign-in and the access rule at most 30 seconds old (11 6.2,
// SM-36, BD-63: a VOD list is loaded once); the deletion of the recording (EndRecording, RT-10) and
// the replaced PIN (EndProfile) end the session with ended_by revoked, the client hears 410
// (interpretation Z-22). A pause does not end it (the recording is its own buffer, Z-10), 15
// minutes without a segment do. The playback counts to the stream, bandwidth and height limits and
// to the watch time like live TV (T-26, every delivered distinct segment). The progress belongs to
// the profile that owns the recording: written at most once a minute and at the end, never by the
// primary profile on the recording of another profile (DR-21, 11 6.3); «gesehen» from the
// threshold of file playback (completed, Z-11).

// progressEvery is how often the progress of a recording is written at most (T-22).
const progressEvery = time.Minute

// accessFailures is how many checks of the access rule in a row may fail on an error of the
// database before the session ends: a recording whose access cannot be checked does not play on.
const accessFailures = 3

// completed reports whether a position completes a recording: the threshold of file playback,
// 90 % of the duration (playback.Completed, interpretation Z-11). Package live does not import
// playback, which reaches the age check of the libraries (AK-L-179); a test keeps both equal.
func completed(positionMs, durationMs int64) bool {
	return durationMs > 0 && positionMs*10 >= durationMs*9
}

// RecordingSource is what a live session needs to play a recording (package dvr: the access rule
// of the service, the parts of the recorder; NewRecordingSource).
type RecordingSource interface {
	// Recording returns the recording as the profile of the session may see it, with its actions
	// (Actions.Play). A recording the profile may not see is model.ErrNotFound (404, never 403).
	Recording(ctx context.Context, session model.Session, recordingID string) (model.LiveRecording, error)
	// Parts opens the parts of a recording; model.ErrNotFound while it is deleted.
	Parts(ctx context.Context, recordingID string) (RecordingParts, error)
}

// RecordingParts reads the parts of one recording (dvr.PartReader).
type RecordingParts interface {
	// List returns the playlist: complete once the recording ended, growing while it runs.
	List(ctx context.Context) (dvr.Listing, error)
	// Read returns the bytes of a segment of the listing with PAT and PMT before it.
	Read(ctx context.Context, seg dvr.Segment) ([]byte, error)
	// Changed is closed when the playlist of the running recording grew or the recording ended.
	Changed() <-chan struct{}
}

// NewRecordingSource joins the access of the recording service and the parts of its recorder.
func NewRecordingSource(svc *dvr.Service, rec *dvr.Recorder) RecordingSource {
	return dvrSource{svc: svc, rec: rec}
}

type dvrSource struct {
	svc *dvr.Service
	rec *dvr.Recorder
}

func (d dvrSource) Recording(ctx context.Context, session model.Session, id string) (model.LiveRecording, error) {
	return d.svc.Recording(ctx, session, id)
}

func (d dvrSource) Parts(ctx context.Context, id string) (RecordingParts, error) {
	p, err := d.rec.Parts(ctx, id)
	if errors.Is(err, dvr.ErrNotFound) {
		return nil, model.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return p, nil
}

// recPart is what a session knows of one part: the parameters of its section (nil while it was
// not read).
type recPart struct {
	params ChannelParams
}

// recStart is where an output of a transcode starts: the segment and the place in it (EXT-X-START).
type recStart struct {
	seg dvr.Segment
	off time.Duration
}

// recDirect is the list of the direct path: the listed segments in list numbers from base on.
type recDirect struct {
	gen  int
	base int64
	src  []dvr.Segment
	segs []spool.Segment
	// stop is the key of the first segment that needs a transcode (a running recording grew a part
	// the device cannot play directly): the list ends before it.
	stop bool
}

// recPlay is the playback of a recording in one live session.
type recPlay struct {
	s     *Sessions
	ss    *liveSession
	id    string
	own   bool // the profile owns the recording: its progress counts
	parts RecordingParts
	ctx   context.Context
	stop  context.CancelFunc
	wg    sync.WaitGroup // the run loop of a transcode
	// restart hands the run loop the start of the next output (a seek, SetOutput, a switch).
	restart chan recStart

	mu        sync.Mutex
	rec       model.LiveRecording
	token     string
	issued    time.Time
	known     map[int]*recPart
	last      dvr.Listing // the listing read last
	vod       bool        // complete when the session opened: a VOD list
	complete  bool
	nextGen   int
	direct    *recDirect // the list of the direct path; nil while a transcode lists
	out       *output    // the transcode; nil on the direct path
	outHub    *hub.Hub   // its output ring (it outlives an output that reached the end)
	running   bool       // the run loop of a transcode runs
	outEnded  bool       // the transcode reached the end of the recording
	trans     bool       // a transcode listed once: the list has no type any more
	listed    bool
	lastSeq   int64
	lastDisc  int64
	startSec  float64 // EXT-X-START of the direct list
	seekOut   *output // the output a seek or start began, its first number and the place in it
	seekOff   float64
	outFirst  int64
	newFirst  int64 // the first number of the output startOutput began
	fetched   int64 // the newest number of the output the client fetched (-1 none)
	dec       Decision
	haveDec   bool
	params    ChannelParams
	failed    string              // a start error code: the session cannot play
	seen      map[segKey]struct{} // the delivered segments (watch time once)
	installed chan struct{}
	runStop   context.CancelFunc // ends the run loop of the transcode
	// The progress: the place the client reported (list time), when it was written, and «gesehen».
	position time.Duration
	havePos  bool
	saved    time.Duration
	savedAt  time.Time
	watched  bool
	checked  time.Time // the last check of the access rule
	failures int       // checks of the access rule that failed in a row on an error
}

// createRecording opens a session that plays a recording (createLiveSession with recordingId):
// the right «Live-TV», the recording as the profile may see it and play it (else 404), the
// throttle, then the admission like a live session.
func (s *Sessions) createRecording(ctx context.Context, session model.Session, req model.LiveSessionRequest) (model.LiveSession, error) {
	if err := s.rights.Check(session); err != nil {
		return model.LiveSession{}, err
	}
	if s.recs == nil {
		return model.LiveSession{}, model.ErrNotFound
	}
	rec, err := s.recs.Recording(ctx, session, req.RecordingID)
	if err != nil {
		return model.LiveSession{}, err
	}
	if !rec.Actions.Play {
		return model.LiveSession{}, model.ErrNotFound
	}
	parts, err := s.recs.Parts(ctx, rec.ID)
	if err != nil {
		return model.LiveSession{}, err
	}
	if !s.allowProfileTune(session.Profile.ID) {
		return model.LiveSession{}, tooFast()
	}
	ss, err := s.admit(ctx, session, req, rec.ID)
	if err != nil {
		return model.LiveSession{}, err
	}
	now := s.now()
	if s.write != nil {
		err := s.write.InsertLiveRecordingSession(context.WithoutCancel(ctx), liveq.InsertLiveRecordingSessionParams{ID: ss.id,
			SessionID: nullInt(session.ID), AccountID: session.Account.ID, ProfileID: session.Profile.ID,
			DeviceID: nullStr(session.DeviceID), RecordingID: nullStr(rec.ID), Now: now.UnixMilli()})
		if err != nil {
			s.finish(ss, endedByClient, EndOther)
			return model.LiveSession{}, fmt.Errorf("insert live session: %w", err)
		}
	}
	rp := s.newRecPlay(ss, rec, parts, now)
	ss.mu.Lock()
	if ss.closed {
		ss.mu.Unlock()
		rp.halt()
		return model.LiveSession{}, model.ErrLiveSessionGone
	}
	ss.seq, ss.rec = 1, rp
	ss.mu.Unlock()
	if err := rp.begin(ctx); err != nil {
		s.finish(ss, endedByClient, EndOther)
		return model.LiveSession{}, err
	}
	return rp.view(), nil
}

func (s *Sessions) newRecPlay(ss *liveSession, rec model.LiveRecording, parts RecordingParts, now time.Time) *recPlay {
	ctx, cancel := context.WithCancel(context.Background())
	tok, _ := signToken(s.key, ss.id, 1, now)
	rp := &recPlay{s: s, ss: ss, id: rec.ID, own: rec.OwnedBy == nil, parts: parts, ctx: ctx, stop: cancel,
		restart: make(chan recStart, 1), rec: rec, token: tok, issued: time.Unix(now.Unix(), 0),
		known: map[int]*recPart{}, fetched: -1, seen: map[segKey]struct{}{}, installed: make(chan struct{}), checked: now}
	if p := rec.Progress; p != nil && rp.own {
		rp.saved, rp.position, rp.watched = p.Position, p.Position, p.Watched
	}
	return rp
}

// begin reads the playlist, decides the path and starts it: the direct list, or the transcode from
// the start place, whose first segment the answer waits for (like a tune, at most the tune wait).
func (rp *recPlay) begin(ctx context.Context) error {
	l, err := rp.list(ctx)
	if err != nil {
		return err
	}
	rp.mu.Lock()
	rp.vod = l.Complete
	rp.mu.Unlock()
	start := rp.startPlace(l)
	direct, d := rp.decideAll(ctx, l)
	if direct {
		parts := rp.directParts(l)
		rp.mu.Lock()
		rp.dec, rp.haveDec = d, true
		rp.direct = &recDirect{gen: rp.nextGen}
		rp.nextGen++
		rp.extend(l, parts)
		rp.startSec = start.Seconds()
		rp.mu.Unlock()
		return nil
	}
	rp.mu.Lock()
	rp.dec, rp.haveDec = d, true
	rp.mu.Unlock()
	if !d.Playable {
		rp.setFailed(transcodeBusy)
		return nil
	}
	from, _ := placeSegment(l.Segments, start) // none yet: the first segment that comes
	installed := rp.installedCh()
	rp.mu.Lock()
	rp.trans = true
	rp.startRun(from)
	rp.mu.Unlock()
	rp.waitFirst(ctx, installed, rp.s.tm.tuneWait)
	return nil
}

// halt ends the playback: the transcode stops, the progress is written.
func (rp *recPlay) halt() {
	rp.stop()
	rp.wg.Wait()
	rp.mu.Lock()
	out, h := rp.out, rp.outHub
	rp.mu.Unlock()
	if out != nil {
		out.stop()
	}
	if h != nil {
		h.Close(nil)
	}
}

// list reads the playlist of the recording and learns the parameters of new parts.
func (rp *recPlay) list(ctx context.Context) (dvr.Listing, error) {
	l, err := rp.parts.List(ctx)
	if errors.Is(err, dvr.ErrNotFound) {
		return dvr.Listing{}, model.ErrNotFound
	}
	if err != nil {
		return dvr.Listing{}, err
	}
	rp.learn(ctx, l)
	rp.mu.Lock()
	rp.last, rp.complete = l, l.Complete
	rp.mu.Unlock()
	return l, nil
}

// learn reads the parameters of each part of l it does not know yet: the PAT and PMT and the first
// keyframe of its first segment, with the parameters stored when the part was written.
func (rp *recPlay) learn(ctx context.Context, l dvr.Listing) {
	var stored map[int64]string
	for i, seg := range l.Segments {
		rp.mu.Lock()
		_, ok := rp.known[seg.Part]
		rp.mu.Unlock()
		if ok || (i > 0 && l.Segments[i-1].Part == seg.Part) {
			continue
		}
		if stored == nil {
			stored = rp.storedParams(ctx)
		}
		data, err := rp.parts.Read(ctx, seg)
		if err != nil {
			continue
		}
		p := partParams(data, stored[int64(seg.Part)])
		if p.Segment == 0 {
			p.Segment = seg.Duration
		}
		rp.mu.Lock()
		rp.known[seg.Part] = &recPart{params: p}
		rp.mu.Unlock()
	}
}

// storedParams are the parameters the writer stored per part (JSON of dvr.PartParams).
func (rp *recPlay) storedParams(ctx context.Context) map[int64]string {
	out := map[int64]string{}
	if rp.s.read == nil {
		return out
	}
	rows, err := rp.s.read.RcpPartParams(ctx, rp.id)
	if err != nil {
		rp.s.log.WarnContext(ctx, "read the parameters of a recording", "recording_id", rp.id, "err", err)
		return out
	}
	for _, r := range rows {
		if r.Params.Valid {
			out[r.Seq] = r.Params.String
		}
	}
	return out
}

// partParams reads the parameters of a section from the start of its first segment: the tracks
// with their PIDs, codecs and languages from the PMT, the picture from the parameter sets of the
// keyframe, the channels of the sound and the bit rate from the stored parameters.
func partParams(data []byte, stored string) ChannelParams {
	var p ChannelParams
	an := mpegts.NewAnalyzer(0)
	var pic mpegts.VideoParams
	an.OnPicture = func(pc mpegts.Picture) {
		if pc.Keyframe && !pic.Known() {
			pic = pc.Params
		}
	}
	for i := 0; i+mpegts.PacketSize <= len(data) && !pic.Known(); i += mpegts.PacketSize {
		_, _ = an.Feed(data[i : i+mpegts.PacketSize])
	}
	prog, ok := an.Program()
	if ok {
		for _, es := range prog.Streams {
			switch es.Kind {
			case mpegts.KindVideo:
				if p.VideoPID == 0 {
					p.VideoPID, p.Video.Codec = es.PID, es.Codec
				}
			case mpegts.KindAudio:
				p.Audio = append(p.Audio, ChannelAudio{PID: es.PID, Codec: es.Codec, Language: es.Language})
			case mpegts.KindSubtitle, mpegts.KindTeletext:
				p.Subtitles = append(p.Subtitles, ChannelSubtitle{PID: es.PID, Codec: es.Codec, Language: es.Language})
			}
		}
	}
	if pic.Known() {
		p.Video.Width, p.Video.Height, p.Video.Interlaced = pic.Width, pic.Height, pic.Interlaced
		if p.Video.Codec == "" {
			p.Video.Codec = pic.Codec
		}
	}
	var pp dvr.PartParams
	if stored == "" || json.Unmarshal([]byte(stored), &pp) != nil || pp.Stream == nil {
		return p
	}
	st := pp.Stream
	if !pic.Known() {
		p.Video.Width, p.Video.Height, p.Video.Interlaced = st.Width, st.Height, st.Interlaced
	}
	for i := range p.Audio {
		if i < len(st.Audio) {
			p.Audio[i].Channels = st.Audio[i].Channels
		}
	}
	p.Bitrate = int64(st.BitrateKbps) * 1000
	p.Segment = time.Duration(st.SegmentSeconds * float64(time.Second))
	return p
}

// request is the decision request of the session for the parameters of one part.
func (rp *recPlay) request(p ChannelParams) DecideRequest {
	ss := rp.ss
	ss.mu.Lock()
	out := ss.output
	ss.mu.Unlock()
	s := rp.s
	return DecideRequest{Channel: p, Caps: ss.caps, InterlacedOK: ss.interlaced, Player: ss.player, Limits: ss.login.Profile.Effective,
		Quality: out.Quality, AudioTrack: out.AudioTrack, SubtitleTrack: out.SubtitleTrack,
		// The recording is its own buffer: a long group of pictures plays directly (T-7 is the ring's).
		SessionBuffer: true,
		Transcode:     Host{Available: s.tc != nil && s.budget != nil && s.tc.Available(), Caps: s.host}}
}

// decidePart decides the path of a part; with transcode a part that would play directly gets the
// video ladder too (the whole session transcodes).
func (rp *recPlay) decidePart(part int, transcoding bool) (Decision, ChannelParams) {
	rp.mu.Lock()
	kp := rp.known[part]
	rp.mu.Unlock()
	var p ChannelParams
	if kp != nil {
		p = kp.params
	}
	req := rp.request(p)
	var d Decision
	if p.VideoPID == 0 {
		// Without picture the sound plays as it comes (as a channel without picture).
		d = Decision{Path: PathOriginal, Playable: true, Audio: -1, Subtitle: -1}
		if len(p.Audio) > 0 {
			d.Audio = 0
			if a := req.AudioTrack; a != nil && *a >= 0 && *a < len(p.Audio) {
				d.Audio = *a
			}
		}
		d.Drop = dropList(p, d, effectiveCaps(req))
		return d, p
	}
	d = Decide(req)
	if transcoding && d.Target == nil {
		d = forceTranscode(req, d)
	}
	return d, p
}

// forceTranscode turns the direct decision d into a video transcode at the source's height (a part
// that plays directly inside a session that transcodes).
func forceTranscode(req DecideRequest, d Decision) Decision {
	e := effectiveCaps(req)
	audio := d.Audio
	if audio < 0 && len(req.Channel.Audio) > 0 && d.AudioOmitted == "" {
		audio = 0
	}
	audioOK := audio < 0 || slices.Contains(e.audio, req.Channel.Audio[audio].Codec)
	t := videoTarget(req, e, audio, audioOK)
	out := Decision{Path: PathVideoTranscode, Reason: d.Reason, Playable: true, Audio: audio, Subtitle: -1, Target: &t,
		Hardware: req.Transcode.Caps.Backend != transcode.BackendSoftware && req.Transcode.Caps.Backend != ""}
	if out.Reason == "" {
		out.Reason = ReasonVideoCodec
	}
	out.Cost = transcode.LiveCost(req.Transcode.Caps, t)
	if !req.Transcode.Available {
		out.Playable, out.Refusal, out.Cost = false, ReasonContainment, 0
	}
	out.Drop = dropList(req.Channel, out, e)
	return out
}

// decideAll decides the session: direct when every part of l plays directly; the decision returned
// is that of the part where the playback starts (its tracks and reason for the answer).
func (rp *recPlay) decideAll(ctx context.Context, l dvr.Listing) (bool, Decision) {
	start, _ := placeSegment(l.Segments, rp.startPlace(l))
	first := start.seg.Part
	direct := true
	seen := map[int]bool{}
	for _, seg := range l.Segments {
		if seen[seg.Part] {
			continue
		}
		seen[seg.Part] = true
		if d, _ := rp.decidePart(seg.Part, false); d.Target != nil {
			direct = false
		}
	}
	d, p := rp.decidePart(first, !direct)
	rp.mu.Lock()
	rp.params = p
	rp.mu.Unlock()
	_ = ctx
	return direct, d
}

// startPlace is where the playback starts in list time: the own progress (not after «gesehen»),
// else the core, the start of the programme (11 6.2: not the start of the pre-roll).
func (rp *recPlay) startPlace(l dvr.Listing) time.Duration {
	rp.mu.Lock()
	pos, watched, core := rp.saved, rp.watched, rp.rec.Start
	rp.mu.Unlock()
	if rp.own && pos > 0 && !watched {
		return pos
	}
	return listTimeAt(l.Segments, core)
}

// listTimeAt is the place of the wall time at in list time: the start for a time before the list,
// inside the segment that holds it, the start of the next segment for a time in a gap.
func listTimeAt(segs []dvr.Segment, at time.Time) time.Duration {
	var off time.Duration
	for _, sg := range segs {
		if at.Before(sg.At) {
			return off
		}
		if at.Before(sg.At.Add(sg.Duration)) {
			return off + at.Sub(sg.At)
		}
		off += sg.Duration
	}
	return off
}

// placeSegment is the segment that holds the list time pos and the place in it (the last segment
// for a place at or after the end).
func placeSegment(segs []dvr.Segment, pos time.Duration) (recStart, bool) {
	if len(segs) == 0 {
		return recStart{}, false
	}
	var off time.Duration
	for _, sg := range segs {
		if pos < off+sg.Duration {
			return recStart{seg: sg, off: max(pos-off, 0)}, true
		}
		off += sg.Duration
	}
	return recStart{seg: segs[len(segs)-1]}, true
}

// segmentAt is the segment that holds the wall time at and the place in it.
func segmentAt(segs []dvr.Segment, at time.Time) (recStart, bool) {
	if len(segs) == 0 {
		return recStart{}, false
	}
	i := 0
	for i+1 < len(segs) && !segs[i+1].At.After(at) {
		i++
	}
	off := at.Sub(segs[i].At)
	if off < 0 || off >= segs[i].Duration {
		off = 0
	}
	return recStart{seg: segs[i], off: off}, true
}

// after reports whether segment a lies after b in the recording.
func after(a, b dvr.Segment) bool {
	return a.Part > b.Part || a.Part == b.Part && a.Offset > b.Offset
}

// directParts decides for each part of l whether it plays directly (outside the lock of the
// playback: the decision reads the session).
func (rp *recPlay) directParts(l dvr.Listing) map[int]bool {
	out := map[int]bool{}
	for _, seg := range l.Segments {
		if _, ok := out[seg.Part]; !ok {
			d, _ := rp.decidePart(seg.Part, false)
			out[seg.Part] = d.Target == nil
		}
	}
	return out
}

// extend appends the segments of l after the last listed one to the direct list (under mu); it stops
// before the first part that does not play directly (direct) and reports it.
func (rp *recPlay) extend(l dvr.Listing, direct map[int]bool) (dvr.Segment, bool) {
	dl := rp.direct
	for _, seg := range l.Segments {
		if n := len(dl.src); n > 0 && !after(seg, dl.src[n-1]) {
			continue
		}
		if dl.stop {
			return dvr.Segment{}, false
		}
		if !direct[seg.Part] {
			dl.stop = true
			return seg, true
		}
		num := dl.base + int64(len(dl.segs))
		disc := rp.lastDisc
		first := !rp.listed && len(dl.segs) == 0
		if n := len(dl.segs); n > 0 {
			disc = dl.segs[n-1].DiscSeq
		}
		mark := seg.Discontinuity || (len(dl.segs) == 0 && rp.listed)
		if mark && !first {
			disc++
		}
		dl.src = append(dl.src, seg)
		dl.segs = append(dl.segs, spool.Segment{Seq: num, Gen: dl.gen, DiscSeq: disc, Duration: seg.Duration, PTS: seg.PTS,
			At: seg.At, Discontinuity: mark && !first})
	}
	return dvr.Segment{}, false
}

// media writes the playlist of the session (Media of a recording session).
func (rp *recPlay) media(ctx context.Context, skip bool) ([]byte, error) {
	_ = skip // no delta updates for a recording (the list is not a session buffer)
	l, err := rp.list(ctx)
	if err != nil {
		return nil, err
	}
	parts := rp.directParts(l)
	rp.mu.Lock()
	token := rp.token
	uri := func(seg spool.Segment) string {
		return "seg/" + strconv.Itoa(seg.Gen) + "/" + strconv.FormatInt(seg.Seq, 10) + "?lt=" + url.QueryEscape(token)
	}
	if dl := rp.direct; dl != nil && rp.failed == "" {
		at, grow := rp.extend(l, parts)
		ml := spool.MediaList{Segments: append([]spool.Segment(nil), dl.segs...), Target: max(l.Target, spool.MinTarget),
			Start: rp.startSec, URI: uri, NextSeq: dl.base, DiscSeq: rp.lastDisc}
		switch {
		case rp.trans:
		case rp.vod:
			ml.Type, ml.Ended = spool.TypeVOD, true
		default:
			ml.Type, ml.Ended = spool.TypeEvent, l.Complete && !dl.stop
		}
		if rp.trans {
			ml.Ended = l.Complete && !dl.stop
		}
		if n := len(dl.segs); n > 0 {
			rp.listed, rp.lastSeq, rp.lastDisc = true, dl.segs[n-1].Seq, dl.segs[n-1].DiscSeq
		}
		rp.mu.Unlock()
		if grow {
			// A running recording grew a part this device cannot play directly: the transcode goes
			// on from it.
			rp.switchTo(recStart{seg: at})
		}
		return spool.Media(ml), nil
	}
	out := rp.out
	ended := rp.outEnded && rp.complete
	rp.mu.Unlock()
	if out == nil {
		return spool.Media(spool.MediaList{Target: spool.MinTarget, Start: -1, URI: uri, NextSeq: rp.lastSeq + 1, DiscSeq: rp.lastDisc}), nil
	}
	// The segments the output keeps (spool.DefaultKeep): it runs at most aheadSegments ahead of the
	// client, so none falls out of the list before the client had it (a seek starts at the first).
	segs := out.seg.Segments()
	next, _, dsn := out.seg.Next()
	ml := spool.MediaList{Segments: segs, NextSeq: next, DiscSeq: dsn, Target: out.seg.Target(), Start: 0, URI: uri, Ended: ended}
	rp.mu.Lock()
	if rp.seekOut == out && len(segs) > 0 && segs[0].Seq == rp.outFirst {
		ml.Start = rp.seekOff
	}
	if len(segs) > 0 {
		rp.listed, rp.lastSeq, rp.lastDisc = true, segs[len(segs)-1].Seq, segs[len(segs)-1].DiscSeq
	}
	rp.mu.Unlock()
	return spool.Media(ml), nil
}

// segment serves segment n of generation gen: a listed segment of the direct list, or one of the
// window of the transcode. The same 404 for everything else.
func (rp *recPlay) segment(ctx context.Context, gen int, n int64, now time.Time) ([]byte, error) {
	rp.mu.Lock()
	dl, out := rp.direct, rp.out
	var src dvr.Segment
	var listed spool.Segment
	found := false
	if dl != nil && gen == dl.gen && n >= dl.base && n < dl.base+int64(len(dl.segs)) {
		src, listed, found = dl.src[n-dl.base], dl.segs[n-dl.base], true
	}
	rp.mu.Unlock()
	if found {
		data, err := rp.parts.Read(ctx, src)
		if err != nil {
			return nil, readErr(err)
		}
		d, _ := rp.decidePart(src.Part, false)
		if len(d.Drop) > 0 {
			data = filterPackets(data, d.Drop)
		}
		rp.delivered(listed, now)
		return data, nil
	}
	if out == nil {
		return nil, model.ErrNotFound
	}
	seg, ok := out.seg.Lookup(gen, n)
	if !ok {
		return nil, model.ErrNotFound
	}
	data, err := out.seg.Read(seg, nil)
	if err != nil {
		return nil, model.ErrNotFound
	}
	rp.mu.Lock()
	if rp.out == out {
		rp.fetched = max(rp.fetched, seg.Seq)
	}
	rp.mu.Unlock()
	rp.delivered(seg, now)
	return data, nil
}

// readErr is the answer to a segment the parts cannot give: 404 for a part that is gone, else the
// error (a location that does not answer is no 404, the client tries again).
func readErr(err error) error {
	if errors.Is(err, dvr.ErrNotFound) || errors.Is(err, model.ErrNotFound) {
		return model.ErrNotFound
	}
	return fmt.Errorf("read a segment of a recording: %w: %w", model.ErrLiveStorageUnavailable, err)
}

func filterPackets(data []byte, drop []uint16) []byte {
	f := mpegts.NewFilter(drop...)
	out := make([]byte, 0, len(data))
	for i := 0; i+mpegts.PacketSize <= len(data); i += mpegts.PacketSize {
		out = f.Filter(out, data[i:i+mpegts.PacketSize])
	}
	return out
}

// delivered counts a delivered distinct segment into the watch time of the profile (T-26).
func (rp *recPlay) delivered(seg spool.Segment, now time.Time) {
	k := segKey{gen: seg.Gen, seq: seg.Seq}
	rp.mu.Lock()
	_, dup := rp.seen[k]
	rp.seen[k] = struct{}{}
	rp.mu.Unlock()
	ss := rp.ss
	ss.mu.Lock()
	ss.lastSegment = now
	ss.mu.Unlock()
	if !dup {
		rp.s.addWatch(ss.profileID, now, seg.Duration)
	}
}

// switchTo moves the session to a transcode that starts at from (a running recording grew a part
// that needs one, or SetOutput chose a quality below the source).
func (rp *recPlay) switchTo(from recStart) {
	d, p := rp.decidePart(from.seg.Part, true)
	rp.mu.Lock()
	if rp.failed != "" || rp.ctx.Err() != nil {
		rp.mu.Unlock()
		return
	}
	if !d.Playable {
		rp.mu.Unlock()
		rp.setFailed(transcodeBusy)
		return
	}
	rp.direct, rp.trans = nil, true
	rp.dec, rp.params = d, p
	if !rp.running {
		rp.startRun(from)
		rp.mu.Unlock()
		return
	}
	rp.mu.Unlock()
	rp.askRestart(from)
}

// startRun starts the run loop of the transcode at from (under mu).
func (rp *recPlay) startRun(from recStart) {
	ctx, cancel := context.WithCancel(rp.ctx)
	rp.running, rp.runStop = true, cancel
	rp.wg.Go(func() { rp.run(ctx, from) })
}

// askRestart hands the run loop the next start, replacing one that waits.
func (rp *recPlay) askRestart(from recStart) {
	for {
		select {
		case rp.restart <- from:
			return
		default:
		}
		select {
		case <-rp.restart:
		default:
		}
	}
}

// run is the loop of the transcode of a recording: one output at a time, a new one for each start
// (a seek, SetOutput), until the session ends. An output that reached the end of the recording
// stays listed (EXT-X-ENDLIST) until a seek starts another. A programming error ends this playback
// only (T-27).
func (rp *recPlay) run(ctx context.Context, from recStart) {
	defer func() {
		if v := recover(); v != nil {
			rp.s.log.Error("live recording playback panicked", "session", rp.ss.id, "panic", fmt.Sprint(v))
			rp.setFailed(CodeNoPicture)
		}
	}()
	for ctx.Err() == nil {
		out, code := rp.startOutput(ctx, from)
		if code != "" {
			if ctx.Err() == nil {
				rp.setFailed(code)
			}
			return
		}
		rp.install(out, from)
		next, ok := rp.follow(ctx, out)
		if !ok {
			return
		}
		from = next
	}
}

// follow waits for the end of out or the next start; ok is false when the playback ends.
func (rp *recPlay) follow(ctx context.Context, out *output) (recStart, bool) {
	select {
	case <-ctx.Done():
		out.stop()
		return recStart{}, false
	case next := <-rp.restart:
		out.stop()
		return next, true
	case <-out.done:
	}
	if ctx.Err() != nil {
		return recStart{}, false
	}
	if err := out.failure(); !errors.Is(err, io.EOF) {
		rp.setFailed(outputCode(err))
		return recStart{}, false
	}
	rp.mu.Lock()
	rp.outEnded = true
	rp.mu.Unlock()
	select {
	case <-ctx.Done():
		return recStart{}, false
	case next := <-rp.restart:
		return next, true
	}
}

// install makes out the listed output.
func (rp *recPlay) install(out *output, from recStart) {
	rp.mu.Lock()
	old := rp.outHub
	rp.out, rp.outHub, rp.outEnded, rp.fetched = out, out.seg.Hub(), false, -1
	rp.seekOut, rp.seekOff, rp.outFirst = out, from.off.Seconds(), rp.newFirst
	close(rp.installed)
	rp.installed = make(chan struct{})
	rp.mu.Unlock()
	if old != nil {
		old.Close(nil)
	}
}

// installedCh is closed when the next output is installed.
func (rp *recPlay) installedCh() chan struct{} {
	rp.mu.Lock()
	defer rp.mu.Unlock()
	return rp.installed
}

// waitFirst waits until the output installed after installed has its first segment, at most
// within.
func (rp *recPlay) waitFirst(ctx context.Context, installed chan struct{}, within time.Duration) {
	tm := time.NewTimer(within)
	defer tm.Stop()
	select {
	case <-installed:
	case <-tm.C:
		return
	case <-ctx.Done():
		return
	case <-rp.ctx.Done():
		return
	}
	rp.mu.Lock()
	out := rp.out
	rp.mu.Unlock()
	if out == nil {
		return
	}
	select {
	case <-out.seg.First():
	case <-out.done:
	case <-tm.C:
	case <-ctx.Done():
	}
}

// setFailed ends the playback with a start error: the transcode units go back, the session stays
// until the client ends it (start_failed).
func (rp *recPlay) setFailed(code string) {
	rp.mu.Lock()
	if rp.failed == "" {
		rp.failed = liveStartCode(code)
	}
	rp.mu.Unlock()
	rp.s.releaseRecTranscode(rp.ss)
	// The recording only, no session: lines with the session name its profile (15 «Protokolle»).
	rp.s.log.Info("live recording playback failed", "recording_id", rp.id, "code", code)
}

// startOutput starts a transcode that reads the recording from from.
func (rp *recPlay) startOutput(ctx context.Context, from recStart) (*output, string) {
	d, p := rp.decidePart(from.seg.Part, true)
	if !d.Playable || d.Target == nil {
		return nil, transcodeBusy
	}
	if code := rp.s.reserveRecTranscode(ctx, rp.ss, d.Cost); code != "" {
		return nil, code
	}
	rp.mu.Lock()
	rp.dec, rp.params = d, p
	seq, gen, dsn, disc := int64(0), rp.nextGen, int64(0), false
	if prev := rp.out; prev != nil {
		seq, gen, dsn = prev.seg.Next()
		disc = true
	}
	if rp.listed && seq <= rp.lastSeq {
		seq, dsn, disc = rp.lastSeq+1, rp.lastDisc, true
	}
	gen = max(gen, rp.nextGen)
	rp.nextGen, rp.newFirst = gen+1, seq
	rp.mu.Unlock()
	octx, cancel := context.WithCancel(ctx)
	out := &output{dec: d, cancel: cancel, done: make(chan struct{})}
	outHub, err := hub.New(hub.Config{Bytes: TranscodeOutputBytes, Length: hub.MaxLength})
	if err != nil {
		cancel()
		return nil, CodeCapacity
	}
	or, err := outHub.NewReader(hub.ReaderOptions{})
	if err != nil {
		cancel()
		outHub.Close(nil)
		return nil, CodeCapacity
	}
	out.seg = spool.New(outHub, spool.Options{Target: spool.MinDuration, FirstSeq: seq, Gen: gen, DiscSeq: dsn, StartDisc: disc})
	in := &recInput{rp: rp, out: out, start: from.seg, filter: mpegts.NewFilter(d.Drop...)}
	var wg sync.WaitGroup
	wg.Go(func() {
		defer func() {
			if v := recover(); v != nil {
				out.setErr(&hub.InvalidDataError{})
				out.cancel()
			}
		}()
		_ = out.seg.Run(octx, or)
	})
	wg.Go(func() {
		defer func() {
			if v := recover(); v != nil {
				rp.s.log.Error("live recording transcode panicked", "session", rp.ss.id, "panic", fmt.Sprint(v))
				out.setErr(&hub.InvalidDataError{})
				out.cancel()
			}
		}()
		err := rp.pump(octx, in, *d.Target, outHub)
		out.setErr(err)
		if errors.Is(err, io.EOF) {
			// The end of the recording: the output stays readable until the next output or the
			// end of the session replaces it (install, halt); only its segmenter ends.
			in.drain(octx)
			out.cancel()
			return
		}
		outHub.Close(nil)
	})
	go func() {
		wg.Wait()
		or.Close()
		close(out.done)
	}()
	return out, ""
}

// pump runs ffmpeg on the parts and writes its TS into the output ring: a new run at a new part
// (decided anew from its parameters), at a discontinuity or wrap of the source time and before 24
// hours, at most RestartsPer in RestartWindow. io.EOF: the recording is played to its end.
func (rp *recPlay) pump(ctx context.Context, in *recInput, target transcode.LiveTarget, out *hub.Hub) error {
	var al mpegts.Aligner
	buf := make([]byte, 64<<10)
	var pkts []byte
	for {
		in.rebase() // before the run: its input reads from another goroutine
		p, err := rp.s.tc.Start(rp.ss.id, target, in)
		if err != nil {
			return err
		}
		stopped := make(chan struct{})
		go func() {
			select {
			case <-ctx.Done():
				p.Stop()
			case <-stopped:
			}
		}()
		var werr error
		for {
			n, err := p.Read(buf)
			if n > 0 {
				if pkts = al.Align(pkts[:0], buf[:n]); len(pkts) > 0 {
					werr = in.write(out, pkts)
				}
			}
			if werr != nil {
				p.Stop()
				break
			}
			if err != nil {
				break
			}
		}
		_ = p.Wait()
		close(stopped)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if werr != nil {
			return werr
		}
		if err := in.failure(); err != nil {
			return err
		}
		reason := p.Reason()
		switch {
		case errors.Is(reason, transcode.ErrNewSection):
			d, _ := rp.decidePart(in.cur.Part, true)
			if !d.Playable || d.Target == nil {
				return transcode.ErrBusy
			}
			if code := rp.s.reserveRecTranscode(ctx, rp.ss, d.Cost); code != "" {
				return transcode.ErrBusy
			}
			in.SetDrop(d.Drop...)
			target = *d.Target
			rp.mu.Lock()
			rp.dec = d
			rp.mu.Unlock()
		case errors.Is(reason, transcode.ErrSourceWrap), errors.Is(reason, transcode.ErrRunRenewal):
		case reason == nil:
			return io.EOF // ffmpeg drained the end of the recording
		default:
			return reason
		}
		if err := rp.waitRestart(ctx); err != nil {
			return err
		}
		al.Reset()
		out.Discontinuity()
	}
}

// waitRestart keeps the restarts of ffmpeg of the session at RestartsPer in RestartWindow.
func (rp *recPlay) waitRestart(ctx context.Context) error {
	wait, _ := rp.ss.bookRestart(rp.s.now(), false)
	if wait <= 0 {
		return nil
	}
	tm := time.NewTimer(wait)
	defer tm.Stop()
	select {
	case <-tm.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// recInput is the transcode.LiveInput of a recording: the segments of the parts in order from a
// start segment, with PAT and PMT before each, without the tracks ffmpeg does not need. It hands
// over (a new run) at a new part (ErrNewSection: decide again), at a discontinuity or a wrap of the
// source time (ErrSourceWrap) and when the run must renew (ErrRunRenewal); it stays at most
// aheadSegments segments ahead of what the client fetched and ends with io.EOF after the last
// segment of a recording that has ended. It waits while a running recording grows.
type recInput struct {
	rp     *recPlay
	out    *output
	start  dvr.Segment
	filter *mpegts.Filter
	cur    dvr.Segment
	have   bool

	pending []byte
	resume  bool
	data    []byte
	err     error
	mu      sync.Mutex

	// the clock of stamp: base is the program date-time of the first segment of the run, pcr0 the
	// first output clock of the run.
	runAt     time.Time
	written   int64 // the bytes of the output (the pump's)
	base      time.Time
	pcr0      int64
	havePCR0  bool
	lastStamp time.Time
}

// SetDrop implements pumpInput.
func (in *recInput) SetDrop(drop ...uint16) { in.filter = mpegts.NewFilter(drop...) }

// Next implements transcode.LiveInput.
func (in *recInput) Next(ctx context.Context, cut bool) ([]byte, error) {
	var data []byte
	if in.resume {
		in.resume = false
		data, in.pending = in.pending, nil // it starts with its tables and a keyframe
	} else {
		if err := in.throttle(ctx); err != nil {
			return nil, err
		}
		seg, err := in.following(ctx)
		if err != nil {
			return nil, in.fail(ctx, err)
		}
		b, err := in.rp.parts.Read(ctx, seg)
		if err != nil {
			return nil, in.fail(ctx, err)
		}
		var reason error
		switch {
		case !in.have:
		case seg.Part != in.cur.Part:
			reason = transcode.ErrNewSection
		case seg.Discontinuity:
			reason = transcode.ErrSourceWrap
		case cut:
			reason = transcode.ErrRunRenewal
		}
		first := !in.have
		in.cur, in.have = seg, true
		if first {
			in.runAt = seg.At
		}
		if reason != nil {
			in.pending, in.resume, in.runAt = b, true, seg.At
			return nil, &transcode.HandoverError{Reason: reason}
		}
		data = b
	}
	in.data = in.data[:0]
	for i := 0; i+mpegts.PacketSize <= len(data); i += mpegts.PacketSize {
		in.data = in.filter.Filter(in.data, data[i:i+mpegts.PacketSize])
	}
	return in.data, nil
}

// fail notes why the input cannot go on; io.EOF is the end of the recording.
func (in *recInput) fail(ctx context.Context, err error) error {
	if ctx.Err() != nil || errors.Is(err, io.EOF) {
		return err
	}
	in.mu.Lock()
	if in.err == nil {
		in.err = err
	}
	in.mu.Unlock()
	return err
}

// failure is why the input stopped before the end, nil while it reads or after the end.
func (in *recInput) failure() error {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.err
}

// following returns the segment after the one read last (the start segment first); it waits while
// a running recording has none yet, and returns io.EOF after the last one of an ended recording.
func (in *recInput) following(ctx context.Context) (dvr.Segment, error) {
	for {
		l, err := in.rp.list(ctx)
		if err != nil {
			return dvr.Segment{}, err
		}
		for _, sg := range l.Segments {
			if (in.have && after(sg, in.cur)) || (!in.have && !after(in.start, sg)) {
				return sg, nil
			}
		}
		if l.Complete {
			return dvr.Segment{}, io.EOF
		}
		tm := time.NewTimer(time.Second)
		select {
		case <-in.rp.parts.Changed():
		case <-tm.C:
		case <-ctx.Done():
			tm.Stop()
			return dvr.Segment{}, ctx.Err()
		}
		tm.Stop()
	}
}

// throttle waits while the output runs aheadSegments ahead of the client.
func (in *recInput) throttle(ctx context.Context) error {
	for in.ahead() >= aheadSegments {
		tm := time.NewTimer(aheadPoll)
		select {
		case <-ctx.Done():
			tm.Stop()
			return ctx.Err()
		case <-tm.C:
		}
	}
	return nil
}

// ahead counts the segments of the output after the newest one the client fetched.
func (in *recInput) ahead() int {
	if in.out.seg == nil {
		return 0
	}
	in.rp.mu.Lock()
	last := in.rp.fetched
	if in.rp.out != in.out {
		last = -1
	}
	in.rp.mu.Unlock()
	n := 0
	for _, sg := range in.out.seg.Segments() {
		if sg.Seq > last {
			n++
		}
	}
	return n
}

// drain lets the segmenter read the whole output and completes its last segment at the end of the
// recording (no keyframe follows it), before the output ring closes.
func (in *recInput) drain(ctx context.Context) {
	deadline := time.NewTimer(restartWait)
	defer deadline.Stop()
	for in.out.seg.Drained() < in.written {
		tm := time.NewTimer(aheadPoll / 5)
		select {
		case <-ctx.Done():
			tm.Stop()
			return
		case <-deadline.C:
			tm.Stop()
			return
		case <-tm.C:
		}
	}
	if in.have {
		in.out.seg.Finish(in.cur.At.Add(in.cur.Duration))
	}
}

// rebase starts the clock of stamp at the segment the run begins with.
func (in *recInput) rebase() {
	in.base, in.havePCR0, in.lastStamp = in.runAt, false, time.Time{}
	if in.base.IsZero() {
		in.base = in.start.At
	}
}

// write writes output packets into the output ring, each piece with the program date-time of its
// clock: the time of the first segment of the run plus the media time of the output clock (PCR)
// since the run began (as the transcode of a buffer, but cut at every PCR, so a keyframe gets the
// time of its own clock and not that of a later packet of the same read).
func (in *recInput) write(out *hub.Hub, pkts []byte) error {
	from := 0
	for i := 0; i+mpegts.PacketSize <= len(pkts); i += mpegts.PacketSize {
		h, err := mpegts.ParseHeader(pkts[i : i+mpegts.PacketSize])
		if err != nil || !h.HasPCR {
			continue
		}
		if i > from {
			if err := out.Write(pkts[from:i], in.at()); err != nil {
				return err
			}
			in.written += int64(i - from)
			from = i
		}
		if !in.havePCR0 {
			in.pcr0, in.havePCR0 = h.PCR, true
		}
		d := h.PCR - in.pcr0
		if d < 0 {
			d += 1 << 33
		}
		in.lastStamp = in.base.Add(time.Duration(d * int64(time.Second) / 90_000))
	}
	if from < len(pkts) {
		if err := out.Write(pkts[from:], in.at()); err != nil {
			return err
		}
		in.written += int64(len(pkts) - from)
	}
	return nil
}

// at is the time of the output clock now: the newest stamp, at least the start of the run.
func (in *recInput) at() time.Time {
	if in.lastStamp.Before(in.base) {
		return in.base
	}
	return in.lastStamp
}

// reserveRecTranscode gives the recording session ss cost units and the buffers of one transcode
// (as reserveTranscode for a tune).
func (s *Sessions) reserveRecTranscode(ctx context.Context, ss *liveSession, cost float64) string {
	ss.mu.Lock()
	if ss.closed {
		ss.mu.Unlock()
		return CodeCapacity
	}
	res, buf := ss.res, ss.resBuf
	ss.mu.Unlock()
	if s.budget == nil {
		return transcodeBusy
	}
	newRes, newBuf := false, false
	if res == nil {
		r, err := s.budget.ReserveLive(ctx, ss.id, cost)
		if err != nil {
			return transcodeBusy
		}
		res, newRes = r, true
	} else if err := res.Rebook(ctx, cost); err != nil {
		return transcodeBusy
	}
	if buf == nil && s.streams != nil {
		b, err := s.streams.ReserveBuffer(ctx)
		if err != nil {
			if newRes {
				res.Release()
			}
			return CodeCapacity
		}
		buf, newBuf = b, true
	}
	ss.mu.Lock()
	if ss.closed {
		ss.mu.Unlock()
		if newRes {
			res.Release()
		}
		if newBuf {
			buf()
		}
		return CodeCapacity
	}
	ss.res, ss.resBuf = res, buf
	ss.mu.Unlock()
	return ""
}

// releaseRecTranscode gives the units and buffers of a recording session back.
func (s *Sessions) releaseRecTranscode(ss *liveSession) {
	ss.mu.Lock()
	res, buf := ss.res, ss.resBuf
	ss.res, ss.resBuf = nil, nil
	ss.mu.Unlock()
	if res != nil {
		res.Release()
	}
	if buf != nil {
		buf()
	}
}

// state is the state of the playback (LiveSessionState).
func (rp *recPlay) state() (state, reason, startErr string) {
	rp.mu.Lock()
	defer rp.mu.Unlock()
	switch {
	case rp.failed != "":
		return stateFailed, "", rp.failed
	case rp.direct == nil && (rp.out == nil || len(rp.out.seg.Segments()) == 0) && !rp.outEnded:
		r := reasonFirstSegment
		if rp.out == nil {
			r = reasonWaitingTranscode
		}
		return stateStarting, r, ""
	case rp.complete:
		return model.LiveStateRecordingDone, "", ""
	}
	return model.LiveStateRecordingLive, "", ""
}

// view is the LiveSession answer of the playback.
func (rp *recPlay) view() model.LiveSession {
	s, ss := rp.s, rp.ss
	ls := model.LiveSession{ID: ss.id, Kind: model.LiveSessionKindRecording, Tune: 1, HeartbeatSeconds: int(HeartbeatInterval / time.Second),
		Audio: []model.LiveTrack{}, Subtitles: []model.LiveTrack{}, Qualities: []string{model.QualityAuto}}
	ls.State, ls.StartingReason, ls.StartError = rp.state()
	rp.mu.Lock()
	defer rp.mu.Unlock()
	brief := rp.rec.LiveRecordingBrief
	ls.Recording, ls.OutOfStreamTracks, ls.Token = &brief, rp.rec.OutOfStreamTracks, rp.token
	if rp.direct != nil {
		ls.StartPosition = rp.startSec
	} else if rp.seekOut != nil && rp.seekOut == rp.out {
		ls.StartPosition = rp.seekOff
	}
	d, p := rp.dec, rp.params
	ls.Decision = model.LiveDecision{Path: d.Path, Reason: d.Reason, Hardware: d.Hardware, CappedTo: d.CappedTo, AudioOmitted: d.AudioOmitted}
	if !rp.haveDec {
		ls.Decision.Path = PathOriginal
	}
	if !d.Playable && rp.haveDec {
		ls.Decision.Reason = d.Refusal
	}
	for i, a := range p.Audio {
		ls.Audio = append(ls.Audio, model.LiveTrack{Index: i, Language: a.Language, Codec: a.Codec, Channels: a.Channels})
	}
	if ss.player == PlayerMedia3 && ss.caps != nil && slices.Contains(ss.caps.Subtitles, mpegts.CodecDVBSubtitle) {
		for i, sub := range p.Subtitles {
			if sub.Codec == mpegts.CodecDVBSubtitle {
				ls.Subtitles = append(ls.Subtitles, model.LiveTrack{Index: i, Language: sub.Language, Codec: sub.Codec})
			}
		}
	}
	if s.tc != nil && s.budget != nil && s.tc.Available() {
		for _, r := range transcode.Rungs(p.Video.Height) {
			if slices.Contains([]string{model.Quality1080, model.Quality720, model.Quality480, model.Quality360}, r.Quality) {
				ls.Qualities = append(ls.Qualities, r.Quality)
			}
		}
	}
	return ls
}

// path is the path of the playback ("" before its decision).
func (rp *recPlay) path() string {
	rp.mu.Lock()
	defer rp.mu.Unlock()
	if !rp.haveDec {
		return ""
	}
	return rp.dec.Path
}

// master is the master playlist of the playback.
func (rp *recPlay) master() []byte {
	rp.mu.Lock()
	p, d, token := rp.params, rp.dec, rp.token
	rp.mu.Unlock()
	return spool.Master(variantOf(p, d, true, "media.m3u8?lt="+url.QueryEscape(token)))
}

// seek moves the playback to the wall time at (seekLiveSession on a recording session): a new start
// position of the direct list, or a new output from the segment that holds at. It returns the place
// in the next playlist in seconds.
func (rp *recPlay) seek(ctx context.Context, at time.Time) (float64, error) {
	rp.mu.Lock()
	dl, failed := rp.direct, rp.failed
	rp.mu.Unlock()
	if failed != "" {
		return 0, model.ErrNotFound
	}
	if dl != nil {
		rp.mu.Lock()
		defer rp.mu.Unlock()
		pos := listTimeAt(dl.src, at).Seconds()
		rp.startSec = pos
		return pos, nil
	}
	l, err := rp.list(ctx)
	if err != nil {
		return 0, err
	}
	from, ok := segmentAt(l.Segments, at)
	if !ok {
		return 0, model.ErrNotFound
	}
	if wait, ok := rp.ss.bookRestart(rp.s.now(), true); !ok {
		return 0, &model.LiveTooFastError{RetryAfter: wait}
	}
	installed := rp.installedCh()
	rp.askRestart(from)
	rp.waitFirst(ctx, installed, restartWait)
	return from.off.Seconds(), nil
}

// place is where the viewer is: the program date-time it reported last, else the newest segment
// it fetched, else the start place; in list time of the recording.
func (rp *recPlay) place() time.Duration {
	rp.mu.Lock()
	defer rp.mu.Unlock()
	if rp.havePos {
		return rp.position
	}
	return time.Duration(rp.startSec * float64(time.Second))
}

// setOutput applies a changed output request (SetOutput): the path is decided anew over the parts;
// a change between the paths and a new target start at the place of the viewer. It returns the
// place in the next playlist.
func (rp *recPlay) setOutput(ctx context.Context) (float64, error) {
	l, err := rp.list(ctx)
	if err != nil {
		return 0, err
	}
	pos := rp.place()
	direct, d := rp.decideAll(ctx, l)
	rp.mu.Lock()
	wasDirect, failed := rp.direct != nil, rp.failed
	rp.mu.Unlock()
	if failed != "" {
		return 0, nil
	}
	switch {
	case direct && wasDirect:
		rp.mu.Lock()
		rp.dec, rp.startSec = d, pos.Seconds()
		rp.mu.Unlock()
		return pos.Seconds(), nil
	case direct:
		// Back to the direct path: the whole recording again, after the last listed number.
		rp.mu.Lock()
		out := rp.out
		rp.mu.Unlock()
		rp.stopRun()
		if out != nil {
			out.stop()
		}
		parts := rp.directParts(l)
		rp.mu.Lock()
		base := int64(0)
		if rp.listed {
			base = rp.lastSeq + 1
		}
		if rp.outHub != nil {
			rp.outHub.Close(nil)
		}
		rp.direct, rp.out, rp.outHub, rp.dec, rp.startSec = &recDirect{gen: rp.nextGen, base: base}, nil, nil, d, pos.Seconds()
		rp.nextGen++
		rp.extend(l, parts)
		rp.mu.Unlock()
		s := rp.s
		s.releaseRecTranscode(rp.ss)
		return pos.Seconds(), nil
	}
	from, ok := placeSegment(l.Segments, pos)
	if !ok {
		return 0, nil
	}
	rp.ss.bookRestart(rp.s.now(), false) // a new ffmpeg counts with the seeks and handovers
	installed := rp.installedCh()
	rp.switchTo(from)
	rp.waitFirst(ctx, installed, restartWait)
	return from.off.Seconds(), nil
}

// stopRun ends the run loop of a transcode; a later switch starts it anew.
func (rp *recPlay) stopRun() {
	rp.mu.Lock()
	stop := rp.runStop
	rp.running, rp.runStop = false, nil
	rp.mu.Unlock()
	if stop != nil {
		stop()
	}
	rp.wg.Wait()
}

// beat takes a heartbeat of the playback: the place of the viewer (positionMs on the direct path,
// else the program date-time), the progress, the state and a new token after 11 hours.
func (rp *recPlay) beat(ctx context.Context, hb model.LiveHeartbeatRequest, now time.Time, out *model.LiveHeartbeat) {
	rp.mu.Lock()
	direct := rp.direct != nil
	segs := rp.last.Segments
	switch {
	case direct && hb.Position != nil:
		rp.position, rp.havePos = max(*hb.Position, 0), true
	case !hb.PositionDateTime.IsZero() && len(segs) > 0:
		rp.position, rp.havePos = listTimeAt(segs, hb.PositionDateTime), true
	}
	if n := len(segs); n > 0 {
		last := segs[n-1]
		out.LiveEdge = last.At.Add(last.Duration)
	}
	renew := now.Sub(rp.issued) >= rp.s.tm.renewAfter
	audioOmitted := rp.haveDec && rp.dec.AudioOmitted != ""
	rp.mu.Unlock()
	out.State, out.StartingReason, out.StartError = rp.state()
	out.Tune = 1
	if audioOmitted {
		out.Notices = append(out.Notices, noticeAudioOmitted)
	}
	if renew && out.State != stateFailed {
		if tok, ok := signToken(rp.s.key, rp.ss.id, 1, now); ok {
			rp.mu.Lock()
			rp.token, rp.issued = tok, time.Unix(now.Unix(), 0)
			rp.mu.Unlock()
			out.Token = tok
		}
	}
	rp.saveProgress(ctx, now, false)
}

// saveProgress writes the progress of the owning profile at most once a minute (always with final),
// never for another profile's recording (DR-21).
func (rp *recPlay) saveProgress(ctx context.Context, now time.Time, final bool) {
	if !rp.own || rp.s.write == nil {
		return
	}
	rp.mu.Lock()
	pos, have := rp.position, rp.havePos
	due := have && pos != rp.saved && (final || now.Sub(rp.savedAt) >= progressEvery)
	watched := rp.watched
	if due && rp.complete {
		var total time.Duration
		for _, sg := range rp.last.Segments {
			total += sg.Duration
		}
		watched = completed(pos.Milliseconds(), total.Milliseconds())
	}
	if due {
		rp.saved, rp.savedAt, rp.watched = pos, now, watched
	}
	profileID := rp.ss.profileID
	rp.mu.Unlock()
	if !due {
		return
	}
	w := int64(0)
	if watched {
		w = 1
	}
	if _, err := rp.s.write.RcpSaveProgress(context.WithoutCancel(ctx), liveq.RcpSaveProgressParams{PositionMs: nullInt(pos.Milliseconds()),
		Watched: w, Now: nullInt(now.UnixMilli()), ID: rp.id, ProfileID: nullInt(profileID)}); err != nil {
		rp.s.log.WarnContext(ctx, "save the progress of a recording", "recording_id", rp.id, "err", err)
	}
}

// checkAccess checks the access rule of the recording with the session of the request at most 30
// seconds old (11 6.2); false when the profile may no longer play it.
func (rp *recPlay) checkAccess(ctx context.Context, session model.Session, now time.Time) bool {
	rp.mu.Lock()
	due := now.Sub(rp.checked) >= rp.s.tm.recheck
	if due {
		rp.checked = now
	}
	rp.mu.Unlock()
	if !due {
		return true
	}
	rec, err := rp.s.recs.Recording(ctx, session, rp.id)
	switch {
	case errors.Is(err, model.ErrNotFound):
		return false
	case err != nil:
		// Checked again at the next heartbeat; after accessFailures in a row the session ends.
		rp.mu.Lock()
		rp.failures++
		n := rp.failures
		rp.checked = time.Time{}
		rp.mu.Unlock()
		rp.s.log.WarnContext(ctx, "check the access to a recording", "recording_id", rp.id, "failures", n, "err", err)
		return n < accessFailures
	case !rec.Actions.Play:
		return false
	}
	rp.mu.Lock()
	rp.rec, rp.failures = rec, 0
	rp.mu.Unlock()
	return true
}

// expired reports whether the newest token of the playback ran out.
func (rp *recPlay) expired(now time.Time, lifetime time.Duration) bool {
	rp.mu.Lock()
	defer rp.mu.Unlock()
	return !now.Before(rp.issued.Add(lifetime))
}

// EndRecording ends the sessions that play a recording at once (its deletion, 07 10.5, RT-10):
// ended_by revoked, the client hears 410 (interpretation Z-22). dvr.ServiceOptions.EndPlayback.
func (s *Sessions) EndRecording(recordingID string) {
	s.endWhere(func(ss *liveSession) bool { return ss.recording == recordingID }, endedByRevoked, EndOther)
}

// currentRec returns the open session id that plays a recording, when seq is its tune.
func (s *Sessions) currentRec(id string, seq int) (*liveSession, *recPlay) {
	s.mu.Lock()
	ss := s.sessions[id]
	s.mu.Unlock()
	if ss == nil {
		return nil, nil
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if ss.ended || ss.rec == nil || seq != 1 {
		return nil, nil
	}
	return ss, ss.rec
}
