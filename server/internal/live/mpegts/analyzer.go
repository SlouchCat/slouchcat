package mpegts

import "bytes"

// Tables is the PAT and PMT of the selected program as canonical packets (pointer field 0,
// stuffed), ready to be inserted for a new reader with StampTables. Immutable once built.
type Tables struct {
	PMTPID  uint16
	Packets []byte
}

// ccState is the continuity state of one PID.
type ccState struct {
	last uint8
	seen bool
	dup  bool // the last packet repeated its predecessor's counter once already
}

// Analyzer follows one program of a stream packet by packet: PAT and PMT, the clock, the
// continuity counters and the pictures of the indexed track. It changes nothing; the callbacks
// report what it found. Not safe for concurrent use.
type Analyzer struct {
	// ProgramNumber selects the program; 0 takes the first one of the PAT.
	ProgramNumber uint16

	// OnProgram is called for every PMT of the selected program whose section differs from the
	// previous one (also a new version with the same composition: compare with
	// Program.SameComposition).
	OnProgram func(Program)
	// OnPicture is called once per access unit of the indexed track, when it is classified.
	OnPicture func(Picture)
	// OnPCR is called for each PCR of the program's PCR PID, with the discontinuity indicator
	// of its packet.
	OnPCR func(pcr int64, discontinuity bool)

	n         int64
	patAsm    sectionAssembler
	pmtAsm    sectionAssembler
	patSec    []byte
	pmtSec    []byte
	tsid      uint16
	patVer    uint8
	program   uint16 // selected program number
	pmtPID    uint16
	havePMT   bool
	prog      Program
	tables    *Tables
	cc        [int(MaxPID) + 1]ccState
	ccErrors  map[uint16]int64
	indexed   *scanner
	indexPID  uint16
	emitFn    func(Picture)
	tableErrs int64
}

// NewAnalyzer returns an analyzer for the program number (0 = first).
func NewAnalyzer(program uint16) *Analyzer {
	a := &Analyzer{ProgramNumber: program, ccErrors: map[uint16]int64{}}
	a.emitFn = a.emit
	return a
}

// Packets returns how many packets were fed.
func (a *Analyzer) Packets() int64 { return a.n }

// Program returns the current PMT of the selected program.
func (a *Analyzer) Program() (Program, bool) { return a.prog, a.havePMT }

// TableErrors returns how many PAT and PMT sections were rejected (CRC, form, limits).
func (a *Analyzer) TableErrors() int64 { return a.tableErrs }

// Tables returns the current table packets, or nil before the first PMT.
func (a *Analyzer) Tables() *Tables { return a.tables }

// CCErrors returns the continuity errors counted per PID (a copy).
func (a *Analyzer) CCErrors() map[uint16]int64 {
	out := make(map[uint16]int64, len(a.ccErrors))
	for k, v := range a.ccErrors {
		out[k] = v
	}
	return out
}

// Pending returns the packet index where the open, undecided picture of the indexed track
// starts: packets from there on may still become an entry point.
func (a *Analyzer) Pending() (int64, bool) {
	if a.indexed != nil && a.indexed.active {
		return a.indexed.pic.Packet, true
	}
	return 0, false
}

// Boundary tells the analyzer that the next packet of every PID may not continue the previous
// one (segment edge of an HLS source, a new connection): no continuity error is counted there
// (architecture 3.2 point 5).
func (a *Analyzer) Boundary() {
	for i := range a.cc {
		a.cc[i].seen = false
	}
}

// LastCC returns the continuity counter of the last packet with payload on pid.
func (a *Analyzer) LastCC(pid uint16) (uint8, bool) {
	if pid > MaxPID || !a.cc[pid].seen {
		return 0, false
	}
	return a.cc[pid].last, true
}

// Feed analyzes the next packet (188 bytes) and returns its header. A packet with a broken
// header is counted and skipped.
func (a *Analyzer) Feed(pkt []byte) (Header, error) {
	idx := a.n
	a.n++
	h, err := ParseHeader(pkt)
	if err != nil {
		return h, err
	}
	if h.TEI || h.PID == NullPID {
		return h, nil
	}
	a.continuity(h)
	payload := Payload(pkt, h)
	switch {
	case h.PID == PATPID:
		a.patAsm.feed(payload, h.PUSI, a.onPAT)
	case a.program != 0 && h.PID == a.pmtPID:
		a.pmtAsm.feed(payload, h.PUSI, a.onPMT)
	}
	if !a.havePMT {
		return h, nil
	}
	if h.HasPCR && h.PID == a.prog.PCRPID && a.OnPCR != nil {
		a.OnPCR(h.PCR, h.Discontinuity)
	}
	if a.indexed != nil && h.PID == a.indexPID && h.Scrambling == 0 {
		if h.PUSI {
			a.indexed.start(idx, h.RandomAccess, a.emitFn)
			a.indexed.pic.PID = h.PID
			a.indexed.pic.Tables = a.tables
			a.indexed.pic.PATCC = a.ccBefore(PATPID)
			a.indexed.pic.PMTCC = a.ccBefore(a.pmtPID)
		}
		if payload != nil {
			a.indexed.feed(payload, a.emitFn)
		}
	}
	return h, nil
}

func (a *Analyzer) ccBefore(pid uint16) int16 {
	if cc, ok := a.LastCC(pid); ok {
		return int16(cc)
	}
	return -1
}

func (a *Analyzer) emit(p Picture) {
	if a.OnPicture != nil {
		a.OnPicture(p)
	}
}

// continuity checks the counter of a packet (ISO/IEC 13818-1 2.4.3.3): packets without
// payload keep it, one repetition is a duplicate, the discontinuity indicator restarts it.
func (a *Analyzer) continuity(h Header) {
	st := &a.cc[h.PID]
	if !h.HasPayload {
		return
	}
	if !st.seen || h.Discontinuity {
		*st = ccState{last: h.CC, seen: true}
		return
	}
	switch {
	case h.CC == (st.last+1)&0x0F:
		st.dup = false
	case h.CC == st.last && !st.dup:
		st.dup = true
	default:
		if len(a.ccErrors) < MaxStreams*2 || a.ccErrors[h.PID] > 0 {
			a.ccErrors[h.PID]++
		}
		st.dup = false
	}
	st.last = h.CC
}

func (a *Analyzer) onPAT(sec []byte) {
	if bytes.Equal(sec, a.patSec) {
		return
	}
	pat, err := ParsePAT(sec)
	if err != nil {
		a.tableErrs++
		return
	}
	a.patSec = append(a.patSec[:0], sec...)
	var pick PATEntry
	for _, e := range pat.Programs {
		if a.ProgramNumber == 0 || e.Number == a.ProgramNumber {
			pick = e
			break
		}
	}
	if pick.Number == 0 {
		return // the selected program is not (or no longer) listed: keep what we have
	}
	a.tsid, a.patVer = pat.TransportStreamID, pat.Version
	if pick.Number != a.program || pick.PMTPID != a.pmtPID {
		a.program, a.pmtPID = pick.Number, pick.PMTPID
		a.pmtAsm.reset()
		a.pmtSec = a.pmtSec[:0]
	}
	if a.havePMT {
		a.buildTables()
	}
}

func (a *Analyzer) onPMT(sec []byte) {
	if bytes.Equal(sec, a.pmtSec) {
		return
	}
	p, err := ParsePMT(sec)
	if err != nil {
		a.tableErrs++
		return
	}
	if p.Number != a.program {
		return // a PMT PID may carry several programs
	}
	a.pmtSec = append(a.pmtSec[:0], sec...)
	prev, had := a.prog, a.havePMT
	a.prog, a.havePMT = p, true
	a.buildTables()
	a.selectIndexed(prev, had)
	if a.OnProgram != nil {
		a.OnProgram(p)
	}
}

func (a *Analyzer) buildTables() {
	pkts, _ := PacketizeSection(nil, PATPID, 0, BuildPAT(a.tsid, a.patVer, a.program, a.pmtPID))
	pkts, _ = PacketizeSection(pkts, a.pmtPID, 0, a.pmtSec)
	a.tables = &Tables{PMTPID: a.pmtPID, Packets: pkts}
}

// selectIndexed picks the track whose access units are classified: the first video stream, or
// the first audio stream of a program without video.
func (a *Analyzer) selectIndexed(prev Program, had bool) {
	s, ok := a.prog.Video()
	audio := false
	if !ok {
		s, ok = a.prog.Audio()
		audio = true
	}
	if !ok {
		a.indexed, a.indexPID = nil, 0
		return
	}
	if had && a.indexed != nil && a.indexPID == s.PID {
		if old, ok := streamOf(prev, s.PID); ok && old.Codec == s.Codec {
			return
		}
	}
	a.indexed, a.indexPID = newScanner(s.Codec, audio), s.PID
}

func streamOf(p Program, pid uint16) (Stream, bool) {
	for _, s := range p.Streams {
		if s.PID == pid {
			return s, true
		}
	}
	return Stream{}, false
}
