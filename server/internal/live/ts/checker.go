package ts

import "slices"

// Drop is why the checker drops a packet; DropNone passes it.
type Drop uint8

// Reasons to drop a packet.
const (
	DropNone Drop = iota
	// DropBroken: wrong sync byte, impossible lengths, a pointer field beyond the payload, a
	// scrambled table (K31-S-14).
	DropBroken
	// DropTransportError: the transport_error_indicator is set.
	DropTransportError
	// DropNull: a stuffing packet (5.4: «Füllpakete lässt er weg»).
	DropNull
	// DropOtherPID: a PID outside the forwarded program, or any but the tables before its PMT.
	DropOtherPID
	// DropScrambled: a packet of the program with scrambling bits (K31-S-14).
	DropScrambled
)

// Result is the checker's decision on one packet.
type Result struct {
	Drop Drop
	// HasPCR and PCR: the packet carries the program clock (27 MHz).
	HasPCR bool
	PCR    uint64
	// RAP is set on the packet that decides a random access point; the access point itself is the
	// first packet of its PES, RAPBack passed packets before this one (0: this packet).
	RAP     RAP
	RAPBack uint64
	// FormatChange: the PMT names another set of elementary streams (PID or type) than before.
	// A new version of the same set is none (5.7).
	FormatChange bool
	// TablesChanged: Tables returns new bytes.
	TablesChanged bool
	// Encrypted: the program is protected by conditional access, by a CA descriptor in its PMT or
	// by scrambled packets (K31-S-14). It stays set for every later packet.
	Encrypted bool
	// Gap: the continuity counter of the PID skipped (a packet was lost upstream).
	Gap bool
	// RAPEnd: the access unit of the last decided access point ended on this packet of the video
	// PID: intact (RAPEndIntact, the next video PES began without a loss) or damaged (RAPEndDamaged,
	// packets of the video PID were lost before the next video PES began). The first packet of its
	// PES is RAPEndBack passed packets before this one. On a packet that starts the next PES, RAP
	// may decide a new access point as well; RAPEnd belongs to the earlier one.
	RAPEnd     RAPEnd
	RAPEndBack uint64
}

// RAPEnd is how the access unit of an access point ended; RAPEndNone: it did not end yet.
type RAPEnd uint8

// Ends of an access unit.
const (
	RAPEndNone RAPEnd = iota
	RAPEndIntact
	RAPEndDamaged
)

// Pass reports whether the packet goes on to the viewers.
func (r Result) Pass() bool { return r.Drop == DropNone }

// tablesMax bounds the table prefix: the packets of one PAT and one PMT section.
const tablesMax = 2 * psiMaxPackets * PacketSize

// Checker follows one program of a transport stream: the first in the PAT with a program number
// other than 0 (5.4). It passes the PAT, the program's PMT and the PIDs the PMT names, and drops
// everything else, broken and scrambled packets included. Use one Checker per connection; it is
// not safe for concurrent use.
type Checker struct {
	program  uint16
	pmtPID   uint16 // 0: no program chosen yet
	pmt      pmt
	havePMT  bool
	pids     map[uint16]uint8 // PIDs of the program → last continuity counter (0x10: none yet)
	video    uint16
	scanner  rapScanner
	pesStart uint64 // passed-packet number of the current video PES
	passed   uint64
	// rapOpen: the access unit of the last decided access point has not ended yet; rapStart is the
	// passed-packet number of the first packet of its PES. It survives a reset of the tables: the
	// next video PES ends it (a new set of streams starts a new generation without it anyway).
	rapOpen   bool
	rapStart  uint64
	videoGaps uint64 // gaps of the video PID seen so far
	encrypted bool
	interlace spsScan // what the last SPS of the picture stream said

	pat, pmtSec section
	patPkts     [][PacketSize]byte
	pmtPkts     [][PacketSize]byte
	tables      []byte
}

// NewChecker returns a checker that has seen nothing yet.
func NewChecker() *Checker {
	return &Checker{pids: map[uint16]uint8{}}
}

// Tables returns the PAT and PMT packets last seen complete, for the start of a new viewer; nil
// before both are known. The slice changes only on a result with TablesChanged.
func (c *Checker) Tables() []byte { return c.tables }

// Formats returns the formats of the program's streams as the contract names them (LiveCodecs),
// the picture first, each once; nil before the PMT is known. It changes only on a result with
// TablesChanged.
func (c *Checker) Formats() []string {
	if !c.havePMT {
		return nil
	}
	var video, sound []string
	for _, es := range c.pmt.streams {
		switch {
		case es.Codec == "" || slices.Contains(video, es.Codec) || slices.Contains(sound, es.Codec):
		case codecOf(es.StreamType) != codecNone:
			video = append(video, es.Codec)
		default:
			sound = append(sound, es.Codec)
		}
	}
	return append(append([]string{}, video...), sound...)
}

// Streams returns the streams of the program's PMT in table order; nil before the PMT is known.
// The playback of a recording maps its picture and sound by PID from them (concept 32 section 11.4).
func (c *Checker) Streams() []ES {
	if !c.havePMT {
		return nil
	}
	return slices.Clone(c.pmt.streams)
}

// Interlaced reports whether the H.264 picture stream may carry interlaced pictures, by the
// frame_mbs_only_flag of its last SPS (0: field pictures or MBAFF are possible). known is false
// before an SPS was read, after the formats changed, for an SPS that ends before the flag within the
// bytes the scanner keeps or is invalid, and for HEVC and MPEG-2 pictures.
func (c *Checker) Interlaced() (interlaced, known bool) {
	switch c.interlace {
	case spsInterlaced:
		return true, true
	case spsProgressive:
		return false, true
	}
	return false, false
}

// VideoGaps returns how many times the continuity counter of the video PID skipped so far.
func (c *Checker) VideoGaps() uint64 { return c.videoGaps }

// Feed decides on one packet of exactly PacketSize bytes.
func (c *Checker) Feed(pkt []byte) Result {
	r := c.feed(pkt)
	r.Encrypted = c.encrypted
	if r.Pass() {
		c.passed++
	}
	return r
}

func (c *Checker) feed(pkt []byte) Result {
	p, err := ParsePacket(pkt)
	if err != nil {
		return Result{Drop: DropBroken}
	}
	if p.TEI {
		return Result{Drop: DropTransportError}
	}
	switch {
	case p.PID == NullPID:
		return Result{Drop: DropNull}
	case p.PID == patPID:
		return c.table(&c.pat, pkt, p)
	case c.pmtPID != 0 && p.PID == c.pmtPID:
		return c.table(&c.pmtSec, pkt, p)
	}
	last, ok := c.pids[p.PID]
	if !ok {
		return Result{Drop: DropOtherPID}
	}
	if p.Scrambling != 0 {
		c.encrypted = true
		if p.PID == c.video {
			c.scanner.stop()
		}
		return Result{Drop: DropScrambled}
	}
	var r Result
	r.HasPCR, r.PCR = p.HasPCR && p.PID == c.pmt.pcrPID, p.PCR
	if p.HasPayload {
		next := p.CC
		if last <= 0x0F && !p.Discontinuity && p.CC != (last+1)&0x0F && p.CC != last {
			r.Gap = true
		}
		c.pids[p.PID] = next
	}
	if p.PID == c.video && p.HasPayload {
		c.scanVideo(p, &r)
	}
	return r
}

// scanVideo feeds the payload of a video packet to the access point scanner. This packet passes,
// so its passed-packet number is c.passed.
func (c *Checker) scanVideo(p Packet, r *Result) {
	es := p.Payload
	if r.Gap {
		c.videoGaps++
		c.scanner.stop()
	}
	// The access unit of an open access point ends at the first packet of the next video PES. A
	// gap seen here, on that packet or before it, means its packets were lost: the lost packets lie
	// after the last packet that arrived, which still belonged to the open unit.
	if c.rapOpen && (r.Gap || p.PUSI) {
		r.RAPEnd, r.RAPEndBack = RAPEndIntact, c.passed-c.rapStart
		if r.Gap {
			r.RAPEnd = RAPEndDamaged
		}
		c.rapOpen = false
	}
	if p.PUSI {
		c.scanner.start()
		c.pesStart = c.passed
		es = pesData(es)
		if es == nil {
			c.scanner.stop()
			return
		}
	}
	k, ok := c.scanner.feed(es)
	if c.scanner.sps != spsNone {
		c.interlace, c.scanner.sps = c.scanner.sps, spsNone
	}
	if ok && k != RAPNone {
		r.RAP, r.RAPBack = k, c.passed-c.pesStart
		c.rapOpen, c.rapStart = true, c.pesStart
	}
}

// pesData returns the elementary stream bytes after the PES header at the start of payload; nil if
// the header is not a PES header or does not end in this packet.
func pesData(payload []byte) []byte {
	if len(payload) < 9 || payload[0] != 0 || payload[1] != 0 || payload[2] != 1 {
		return nil
	}
	// Video streams (stream_id 0xE0 to 0xEF) always have the optional header.
	if payload[3]&0xF0 != 0xE0 {
		return nil
	}
	end := 9 + int(payload[8])
	if end > len(payload) {
		return nil
	}
	return payload[end:]
}

// table feeds a PAT or PMT packet.
func (c *Checker) table(s *section, pkt []byte, p Packet) Result {
	if p.Scrambling != 0 || !p.HasPayload {
		if p.Scrambling != 0 {
			return Result{Drop: DropBroken}
		}
		return Result{} // adaptation field only: passes, carries no section bytes
	}
	var r Result
	ok := s.feed(pkt, p.Payload, p.PUSI, func(sec []byte, pkts [][PacketSize]byte) {
		if s == &c.pat {
			c.onPAT(sec, pkts, &r)
		} else {
			c.onPMT(sec, pkts, &r)
		}
	})
	if !ok {
		return Result{Drop: DropBroken}
	}
	return r
}

func (c *Checker) onPAT(sec []byte, pkts [][PacketSize]byte, r *Result) {
	program, pmtPID, ok := parsePAT(sec)
	if !ok {
		return
	}
	if program != c.program || pmtPID != c.pmtPID {
		// Another program or another PMT PID: forget the old PMT; the new one decides whether the
		// streams changed (its PIDs may be the same).
		c.program, c.pmtPID = program, pmtPID
		c.pmtSec.reset()
		c.pmtPkts, c.tables = nil, nil
		clear(c.pids)
		c.video = 0
		c.scanner = rapScanner{}
		c.interlace = spsNone
	}
	c.patPkts = append(c.patPkts[:0], pkts...)
	c.updateTables(r)
}

func (c *Checker) onPMT(sec []byte, pkts [][PacketSize]byte, r *Result) {
	m, ok := parsePMT(sec, c.program)
	if !ok {
		return
	}
	if m.ca {
		c.encrypted = true
	}
	if c.havePMT && !sameStreams(c.pmt.streams, m.streams) {
		r.FormatChange = true
	}
	changed := !c.havePMT || r.FormatChange || len(c.pids) == 0
	c.havePMT = true
	c.pmt = m
	if changed {
		clear(c.pids)
		c.video = 0
		c.scanner = rapScanner{}
		c.interlace = spsNone
		for _, es := range m.streams {
			c.pids[es.PID] = 0x10
			if c.video == 0 {
				if k := codecOf(es.StreamType); k != codecNone {
					c.video, c.scanner.codec = es.PID, k
				}
			}
		}
	}
	if _, ok := c.pids[m.pcrPID]; !ok && m.pcrPID != NullPID {
		c.pids[m.pcrPID] = 0x10
	}
	c.pmtPkts = append(c.pmtPkts[:0], pkts...)
	c.updateTables(r)
}

func (c *Checker) updateTables(r *Result) {
	if len(c.patPkts) == 0 || len(c.pmtPkts) == 0 {
		return
	}
	t := c.tables[:0]
	if cap(t) < tablesMax {
		t = make([]byte, 0, tablesMax)
	}
	for _, p := range c.patPkts {
		t = append(t, p[:]...)
	}
	for _, p := range c.pmtPkts {
		t = append(t, p[:]...)
	}
	c.tables = t
	r.TablesChanged = true
}
