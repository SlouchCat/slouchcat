//go:build livetest

package livetest

import (
	"fmt"
	"net/http"
	"slices"
	"time"
)

// Channel is one stream of the simulator. It is offered as HTTP-TS at /ts/<Name> (any path
// below it too, so lists can give every entry its own path), as live HLS at
// /hls/<Name>/index.m3u8 with a master playlist at /hls/<Name>/master.m3u8, and through Xtream as
// /live/<user>/<pass>/<StreamID>.ts and .m3u8. All connections share one live timeline, as at a
// real source.
type Channel struct {
	Name     string // path segment, e.g. "q-b"
	Loop     *Loop
	Title    string        // display name in lists and Xtream, default "Testsender <Name>"
	Group    string        // group-title and Xtream category, default "Testgruppe"
	StreamID int           // Xtream stream id, default the position of the channel (1, 2, ...)
	Access   string        // access group ("" = none): see SetAccess
	Burst    bool          // HTTP-TS starts at the last keyframe with PAT and PMT and sends up to now at once
	Segment  time.Duration // HLS segment length, default 2 s (rounded to keyframes)
	Window   int           // segments in the HLS playlist, default 6
	// PTSOffset is added to every timestamp (Q-M: shortly before the 33-bit wrap).
	PTSOffset time.Duration
	// Variants are further channels the master playlist lists after this one.
	Variants []string
}

// Fault is what a channel does wrong right now. The zero value is a healthy channel. A fault
// applies to new requests (Status, Abort, Timeout, FirstByte, HTML, ContentType) or to every open
// stream at once (the rest).
type Fault struct {
	Status      int           // answer this status (401, 403, 429, 5xx) instead of the stream
	Abort       bool          // close the connection before the first byte
	Timeout     bool          // accept, read the request, never answer
	FirstByte   time.Duration // wait this long before the first byte ("langer Anlauf": 14 s)
	HTML        bool          // answer 200 with an HTML login page instead of the stream
	ContentType string        // label the stream with this content type (default video/mp2t)

	Stall          bool          // send nothing, keep the connection open; resumes behind live
	Freeze         bool          // send stuffing packets at the stream's rate: bytes flow, the clock stands
	Rate           float64       // 0 < Rate < 1 throttles the stream to that share of its rate
	NoAudio        bool          // drop every packet of the sound PIDs (the PMT still lists them)
	LossEvery      int           // drop every n-th packet (continuity counter jumps)
	CorruptEvery   int           // destroy the sync byte of every n-th packet
	CutAfter       time.Duration // close every stream that long after it started
	FreezePlaylist bool          // HLS: the media playlist stops advancing

	// The faults of the monitoring (stage 3, streaming 9.1 and 9.2), on HTTP-TS and UDP only.
	// NoVideo drops the payload of the picture PID (the PMT still lists it); the PCR it carries
	// stays as an adaptation field alone, so the clock goes on.
	NoVideo bool
	// VideoShare, 0 < VideoShare < 1, keeps that share of the picture packets that continue a
	// PES (the first packet of every picture stays, the counters stay continuous): the bitrate
	// falls, and below 5 % the picture packets look like a still picture.
	VideoShare float64
	// StripAudio takes the sound tracks out of the PMT (a new version) and drops their packets:
	// «Ton-PID verschwindet aus der PMT», a change of the parameters, no outage.
	StripAudio bool
}

type channel struct {
	Channel
	eras  []era
	fault Fault
	stats PathStats
	conns map[*conn]struct{}
	// frozenAt is the time the media playlist stands at while FreezePlaylist is on.
	frozenAt *time.Duration
}

// era is a stretch of a channel's timeline with one loop and one timestamp shift. A parameter
// change (Switch) or a time jump (Jump) starts a new era at the current time.
type era struct {
	loop  *Loop
	start time.Duration // simulator time at which pass 0, packet 0 is due
	shift int64         // 90 kHz added to the loop's timestamps in pass 0
	first int64         // HLS media sequence number of the era's first segment
	disc  bool          // mark the start with the discontinuity indicator
}

// SeqStart is the media sequence number of a channel's first HLS segment.
const SeqStart = 1000

// AddChannel registers a channel. Its timeline starts in the past, so the HLS playlist is full and
// a burst has a keyframe from the first request on.
func (s *Sim) AddChannel(c Channel) error {
	if c.Name == "" || c.Loop == nil {
		return fmt.Errorf("livetest: channel needs a name and a loop")
	}
	if c.Segment <= 0 {
		c.Segment = 2 * time.Second
	}
	if c.Window <= 0 {
		c.Window = 6
	}
	if c.Title == "" {
		c.Title = "Testsender " + c.Name
	}
	if c.Group == "" {
		c.Group = "Testgruppe"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, dup := s.channels[c.Name]; dup {
		return fmt.Errorf("livetest: channel %q exists", c.Name)
	}
	if c.StreamID == 0 {
		c.StreamID = len(s.order) + 1
	}
	back := max(c.Loop.duration, time.Duration(c.Window+2)*c.Segment*2)
	start := s.Now() - back
	ch := &channel{Channel: c, conns: map[*conn]struct{}{}}
	ch.eras = []era{{loop: c.Loop, start: start, shift: int64(c.PTSOffset.Seconds() * clock90), first: SeqStart}}
	s.channels[c.Name] = ch
	s.order = append(s.order, c.Name)
	return nil
}

// Channels returns the names of the channels in the order they were added.
func (s *Sim) Channels() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.order)
}

// SetFault replaces the fault state of a channel; Fault{} heals it.
func (s *Sim) SetFault(name string, f Fault) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := s.channels[name]
	if ch == nil {
		return fmt.Errorf("livetest: no channel %q", name)
	}
	ch.fault = f
	return nil
}

// SetBurst turns the burst from the last keyframe on or off for new connections.
func (s *Sim) SetBurst(name string, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := s.channels[name]
	if ch == nil {
		return fmt.Errorf("livetest: no channel %q", name)
	}
	ch.Burst = on
	return nil
}

// Drop closes every open connection of a channel now (a cut at the source) and returns how many.
func (s *Sim) Drop(name string) int {
	s.mu.Lock()
	ch := s.channels[name]
	var cs []*conn
	if ch != nil {
		for c := range ch.conns {
			cs = append(cs, c)
		}
	}
	s.mu.Unlock()
	for _, c := range cs {
		_ = c.Close()
	}
	return len(cs)
}

// Switch changes the parameters of a running channel: from now on it plays loop l (another
// resolution, codec or set of PIDs, Q-L), with timestamps that go on from where they were. HLS
// marks the change with EXT-X-DISCONTINUITY.
func (s *Sim) Switch(name string, l *Loop) error { return s.newEra(name, l, 0, false) }

// SwitchTo is Switch with the loop of another channel.
func (s *Sim) SwitchTo(name, other string) error {
	s.mu.Lock()
	o := s.channels[other]
	s.mu.Unlock()
	if o == nil {
		return fmt.Errorf("livetest: no channel %q", other)
	}
	return s.Switch(name, o.Loop)
}

// Jump makes the timestamps of a channel jump by d (a time jump at the source, d may be
// negative); the first packets after it carry the discontinuity indicator, and HLS marks it with
// EXT-X-DISCONTINUITY.
func (s *Sim) Jump(name string, d time.Duration) error { return s.newEra(name, nil, d, true) }

func (s *Sim) newEra(name string, l *Loop, jump time.Duration, disc bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := s.channels[name]
	if ch == nil {
		return fmt.Errorf("livetest: no channel %q", name)
	}
	now := s.Now()
	old := ch.eras[len(ch.eras)-1]
	if l == nil {
		l = old.loop
	}
	cur := old.loop.ref90 + old.shift + int64((now-old.start).Seconds()*clock90)
	e := era{
		loop:  l,
		start: now,
		shift: mod33(cur - l.ref90 + int64(jump.Seconds()*clock90)),
		first: old.first + completed(old, ch.Segment, now),
		disc:  disc,
	}
	ch.eras = append(ch.eras, e)
	return nil
}

// completed counts the HLS segments of era e that are complete at simulator time t.
func completed(e era, target, t time.Duration) int64 {
	if t <= e.start {
		return 0
	}
	segs := e.loop.segments(target)
	local := t - e.start
	pass := int64(local / e.loop.duration)
	rem := local % e.loop.duration
	n := pass * int64(len(segs))
	for _, sg := range segs {
		if sg.start+sg.dur <= rem {
			n++
		}
	}
	return n
}

// cursor is a position in a channel's timeline: era, pass and packet.
type cursor struct {
	era, pass, pkt int
	firstInEra     bool
}

// due returns when the packet at the cursor is due.
func (k cursor) due(eras []era) time.Duration {
	e := eras[k.era]
	return e.start + time.Duration(k.pass)*e.loop.duration + e.loop.times[k.pkt]
}

// advance moves the cursor to the next packet, into the next pass or the next era.
func (k *cursor) advance(eras []era) {
	k.firstInEra = false
	k.pkt++
	if k.pkt == len(eras[k.era].loop.times) {
		k.pkt = 0
		k.pass++
	}
	if k.era+1 < len(eras) && k.due(eras) >= eras[k.era+1].start {
		k.era++
		k.pass, k.pkt, k.firstInEra = 0, 0, true
	}
}

// startCursor is where a new stream starts at simulator time t: at the last keyframe (burst) or
// at the first packet due at or after t.
func startCursor(eras []era, t time.Duration, burst bool) cursor {
	i := len(eras) - 1
	for i > 0 && eras[i].start > t {
		i--
	}
	e := eras[i]
	l := e.loop
	local := max(t-e.start, 0)
	pass := int(local / l.duration)
	within := local % l.duration
	if burst {
		k := l.keyframeAtOrBefore(within)
		if k < 0 && pass > 0 {
			pass--
			k = l.keyframes[len(l.keyframes)-1]
		}
		return cursor{era: i, pass: pass, pkt: max(k, 0)}
	}
	p := l.packetAtOrAfter(within)
	if p == len(l.times) {
		p, pass = 0, pass+1
	}
	return cursor{era: i, pass: pass, pkt: p}
}

// tsReader renders the packets of one HTTP-TS stream: timestamps moved per pass and era,
// continuity counters numbered on per PID, faults applied.
type tsReader struct {
	k     cursor
	cc    map[uint16]byte
	disc  map[uint16]bool // PIDs still waiting for their discontinuity indicator
	count int
	share float64 // VideoShare: the share of the picture packets owed so far
}

func (r *tsReader) packet(eras []era, f Fault, dst []byte) []byte {
	e := eras[r.k.era]
	l := e.loop
	if r.k.firstInEra && e.disc {
		r.disc = map[uint16]bool{}
		for _, es := range l.streams {
			r.disc[es.PID] = true
		}
	}
	idx, pass := r.k.pkt, r.k.pass
	src := l.data[idx*PacketSize : (idx+1)*PacketSize]
	r.k.advance(eras)
	if l.skip[idx] {
		return dst
	}
	r.count++
	pid := packetPID(src)
	if (f.NoAudio || f.StripAudio) && slices.Contains(l.audioPIDs, pid) {
		return dst
	}
	if f.StripAudio && pid == l.pmtPID {
		src = l.pmtNoAudio
	}
	if pid == l.videoPID && l.videoPID != 0 {
		switch {
		case f.NoVideo:
			return r.clockOnly(dst, src, e.shift+int64(pass)*l.dur90)
		case f.VideoShare > 0 && f.VideoShare < 1 && src[1]&0x40 == 0:
			if r.share += f.VideoShare; r.share < 1 {
				return dst
			}
			r.share--
		}
	}
	if f.Freeze {
		return append(dst, nullPacket...)
	}
	start := len(dst)
	dst = append(dst, src...)
	p := dst[start:]
	shiftTimestamps(p, e.shift+int64(pass)*l.dur90)
	if p[3]&0x10 != 0 {
		cc, seen := r.cc[pid]
		if !seen {
			cc = p[3] & 0x0F
		}
		p[3] = p[3]&0xF0 | cc
		r.cc[pid] = (cc + 1) & 0x0F
	}
	if r.disc[pid] && setDiscontinuity(p) {
		delete(r.disc, pid)
	}
	if f.LossEvery > 0 && r.count%f.LossEvery == 0 {
		return dst[:start]
	}
	if f.CorruptEvery > 0 && r.count%f.CorruptEvery == 0 {
		p[0] = 0x00
	}
	return dst
}

// clockOnly appends the PCR of a picture packet as an adaptation field alone (NoVideo): no payload,
// no random access indicator, the continuity counter does not count it. Without a PCR it appends
// nothing.
func (r *tsReader) clockOnly(dst, src []byte, shift int64) []byte {
	if _, ok := packetPCR(src); !ok {
		return dst
	}
	p := fill(PacketSize, 0xFF)
	p[0], p[1], p[2] = 0x47, src[1]&0x1F, src[2]
	cc, seen := r.cc[packetPID(src)]
	if !seen {
		cc = src[3] & 0x0F
	}
	p[3] = 0x20 | (cc-1)&0x0F // adaptation field only: the counter stays on the last payload packet
	p[4], p[5] = PacketSize-5, 0x10
	copy(p[6:12], src[6:12])
	shiftTimestamps(p, shift)
	return append(dst, p...)
}

// serveTS plays a channel as HTTP-TS. access overrides the channel's access group (Xtream).
func (s *Sim) serveTS(c *conn, _ *http.Request, name, access string) {
	s.mu.Lock()
	ch := s.channels[name]
	s.mu.Unlock()
	if ch == nil {
		s.reject(c, http.StatusNotFound, "no such channel")
		return
	}
	s.attach(c, ch)
	if !s.prelude(c, ch) {
		return
	}
	if access == "" {
		access = ch.Access
	}
	release, ok := s.admit(c, access)
	if !ok {
		return
	}
	defer release()
	s.mu.Lock()
	f, burst, eras := ch.fault, ch.Burst, ch.eras
	now := s.Now()
	s.mu.Unlock()
	ct := "video/mp2t"
	if f.ContentType != "" {
		ct = f.ContentType
	}
	if head(c, http.StatusOK, ct, -1, "") != nil {
		return
	}
	r := &tsReader{k: startCursor(eras, now, burst), cc: map[uint16]byte{}}
	buf := make([]byte, 0, 256*PacketSize)
	if burst {
		l := eras[r.k.era].loop
		buf = append(buf, l.pat...)
		if f.StripAudio {
			buf = append(buf, l.pmtNoAudio...)
		} else {
			buf = append(buf, l.pmt...)
		}
		r.cc[PIDPAT] = (l.pat[3] + 1) & 0x0F
		r.cc[l.pmtPID] = (l.pmt[3] + 1) & 0x0F
	}
	connStart := now
	clock := now // the stream's own clock: behind live after a stall or while throttled
	last := time.Now()
	for c.ctx.Err() == nil {
		s.mu.Lock()
		f, eras = ch.fault, ch.eras
		simNow := s.Now()
		s.mu.Unlock()
		wall := time.Now()
		dt := time.Duration(float64(wall.Sub(last)) * s.opts.Speed)
		last = wall
		if f.CutAfter > 0 && simNow-connStart >= f.CutAfter {
			return
		}
		if f.Stall {
			if !s.sleep(c.ctx, 20*time.Millisecond) {
				return
			}
			continue
		}
		rate := 1.0
		if f.Rate > 0 && f.Rate < 1 {
			rate = f.Rate
		}
		clock = min(clock+time.Duration(float64(dt)*rate), simNow)
		for len(buf) < cap(buf)-PacketSize && r.k.due(eras) <= clock {
			buf = r.packet(eras, f, buf)
		}
		if len(buf) == 0 {
			wait := min(r.k.due(eras)-clock, 20*time.Millisecond)
			if !s.sleep(c.ctx, max(wait, time.Millisecond)) {
				return
			}
			continue
		}
		if writeAll(c, buf) != nil {
			return
		}
		buf = buf[:0]
	}
}

// prelude applies the faults that decide the answer before any data: false when the request is
// answered (or never will be).
func (s *Sim) prelude(c *conn, ch *channel) bool {
	s.mu.Lock()
	f := ch.fault
	s.mu.Unlock()
	if f.FirstByte > 0 && !s.sleep(c.ctx, f.FirstByte) {
		return false
	}
	switch {
	case f.Timeout:
		s.countReject(c)
		waitClosed(c)
		return false
	case f.Abort:
		s.countReject(c)
		return false
	case f.Status != 0:
		s.reject(c, f.Status, http.StatusText(f.Status))
		return false
	case f.HTML:
		body(c, http.StatusOK, "text/html; charset=utf-8", []byte(loginPage), "")
		return false
	}
	return true
}
