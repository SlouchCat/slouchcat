package pause

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"sync"
	"time"
)

// Kind is the form a spool holds (D1): the form the device gets.
type Kind int

const (
	// KindTS holds raw MPEG-TS for the apps (the original stream or form (a)) in chunks of up to
	// ChunkBytes; AppendTS and SetTables write it.
	KindTS Kind = iota + 1
	// KindSegments holds the HLS segments of the browser, one file each, and one init per
	// generation; AppendSegment and PutInit write it.
	KindSegments
)

const (
	// PacketSize is the size of an MPEG-TS packet.
	PacketSize = 188
	// ChunkBytes is the most bytes of one TS chunk, programme tables included (D1: 8 MiB).
	ChunkBytes = 8 << 20
)

// Reason says why a spool stopped writing. Once stopped it stays stopped (D8): it keeps and
// serves what it holds, and every append answers ErrFull.
type Reason string

const (
	ReasonNone     Reason = ""         // still writing
	ReasonDuration Reason = "duration" // the stream time held would exceed maxStored
	ReasonBudget   Reason = "budget"   // the budget of the store is used up
	ReasonSpace    Reason = "space"    // less than MinFree would be free, or statfs failed
	ReasonWrite    Reason = "write"    // creating or writing a file failed (disk failure)
)

// Errors of the appends besides ErrFull and ErrClosed. Neither changes the state of the spool.
var (
	// ErrInput: the data is no whole number of packets, an access point lies outside its run, or
	// the call does not fit the kind of the spool.
	ErrInput = errors.New("pause: invalid append")
	// ErrGap: the packets do not continue the last append (a seam; D9 ends the pause there).
	ErrGap = errors.New("pause: packets do not continue the spool")
	// ErrNoEntry: no entry or init with that index or generation (dropped or never written).
	ErrNoEntry = errors.New("pause: no such entry")
)

// RAP is an access point: the packet number of the first packet of its PES and its stream time.
type RAP struct {
	Packet uint64
	At     time.Duration
}

// TSRun is a run of consecutive packets for AppendTS.
type TSRun struct {
	First uint64        // packet number of the first packet (numbers of the reception's ring)
	At    time.Duration // stream time of the first packet
	Data  []byte        // whole packets of PacketSize bytes
	RAPs  []RAP         // the access points among them, ascending, First <= Packet < First+packets
}

// Segment describes one HLS segment for AppendSegment.
type Segment struct {
	Seq      int64         // the segment's number in the browser's playlist
	Gen      int           // its generation; its init comes from PutInit(Gen, …)
	At       time.Duration // stream time of its first sample
	Duration time.Duration
}

// ChunkRAP is an access point of a TS chunk with its byte offset in the chunk's file.
type ChunkRAP struct {
	Packet uint64
	At     time.Duration
	Offset int64
}

// Entry is one file of a spool: a TS chunk (KindTS) or a segment (KindSegments). Index counts from
// 0 over the life of the spool and is never reused; dropped entries leave a gap at the front.
type Entry struct {
	Index  int64
	Bytes  int64         // bytes in the file so far
	Start  time.Duration // stream time of its first packet or sample
	End    time.Duration // TS: stream time of the last run written; segment: At + Duration
	Sealed bool          // nothing more is written to it (only the newest TS chunk can be open)

	// KindTS. The file is Tables bytes of programme tables (PAT, PMT; see SetTables), then
	// Packets packets from FirstPacket on: packet p starts at Tables + (p-FirstPacket)*PacketSize.
	// A reader starts with the tables, then reads from an access point's Offset.
	FirstPacket uint64
	Packets     uint64
	Tables      int64
	RAPs        []ChunkRAP

	// KindSegments.
	Seq      int64
	Gen      int
	Duration time.Duration
}

// Stats are the counters of a spool.
type Stats struct {
	Bytes   int64         // bytes held, inits included
	Stored  time.Duration // stream time held: End of the newest minus Start of the oldest entry
	Entries int
	First   int64 // Index of the oldest entry held (= Next when empty)
	Next    int64 // Index the next entry will get
	Reason  Reason
	// FullSince is when the spool stopped (the store's clock), zero while it writes; D8 drops a
	// stopped pause that stands longer than its maximum again.
	FullSince time.Time
	Closed    bool
}

type entry struct {
	Entry
	file string
}

type initFile struct {
	file  string
	bytes int64
}

// Spool is the store of one pause: one writer (the tap) and readers (the device) at the same
// time, safe for concurrent use. Close removes its folder.
type Spool struct {
	store     *Store
	kind      Kind
	name      string   // p-<16 hex>
	root      *os.Root // the pause folder
	maxStored time.Duration
	chunk     int64 // ChunkBytes; a test makes it smaller

	mu         sync.Mutex
	entries    []*entry
	nextIndex  int64
	nextFile   int64
	cur        *os.File // the open TS chunk, the last entry
	tables     []byte
	inits      map[int]initFile
	bytes      int64
	nextPacket uint64
	started    bool // a packet was appended, nextPacket is valid
	reason     Reason
	fullSince  time.Time
	closed     bool
}

// Kind returns the form the spool holds.
func (sp *Spool) Kind() Kind { return sp.kind }

// SetTables sets the programme tables (whole packets) that every new TS chunk starts with; the
// open chunk keeps the tables it started with.
func (sp *Spool) SetTables(tables []byte) {
	sp.mu.Lock()
	sp.tables = append(sp.tables[:0], tables...)
	sp.mu.Unlock()
}

// AppendTS appends a run of packets (KindTS). The first run sets where the spool starts; every
// later one must continue it (ErrGap otherwise). A run is split over chunks at packet bounds; a new
// chunk starts with the tables of SetTables. Errors: ErrFull (stopped, now or earlier: Stats.Reason),
// ErrClosed, ErrGap, ErrInput.
func (sp *Spool) AppendTS(r TSRun) error {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if err := sp.writableLocked(KindTS); err != nil {
		return err
	}
	if len(r.Data)%PacketSize != 0 {
		return fmt.Errorf("%w: %d bytes are no whole number of packets", ErrInput, len(r.Data))
	}
	packets := uint64(len(r.Data) / PacketSize)
	if packets == 0 {
		return nil
	}
	for i, p := range r.RAPs {
		if p.Packet < r.First || p.Packet >= r.First+packets || i > 0 && p.Packet <= r.RAPs[i-1].Packet {
			return fmt.Errorf("%w: access point outside its run or out of order", ErrInput)
		}
	}
	if sp.started && r.First != sp.nextPacket {
		return ErrGap
	}
	if sp.exceedsLocked(r.At) {
		return sp.stopLocked(ReasonDuration)
	}
	data, first, raps := r.Data, r.First, r.RAPs
	for len(data) > 0 {
		e := sp.openChunkLocked()
		if e == nil {
			return fmt.Errorf("%w: %s", ErrFull, sp.reason)
		}
		room := max(1, (sp.chunk-e.Bytes)/PacketSize)
		n := min(uint64(room), uint64(len(data)/PacketSize))
		part := data[:n*PacketSize]
		if !sp.store.reserve(int64(len(part))) {
			return sp.stopLocked(ReasonBudget)
		}
		w, err := sp.cur.Write(part)
		sp.store.release(int64(len(part) - w))
		sp.bytes += int64(w)
		e.Bytes += int64(w)
		if err != nil {
			return sp.stopLocked(ReasonWrite)
		}
		if e.Packets == 0 {
			e.FirstPacket, e.Start = first, r.At
		}
		for len(raps) > 0 && raps[0].Packet < first+n {
			off := e.Tables + int64(raps[0].Packet-e.FirstPacket)*PacketSize //nolint:gosec // G115: below ChunkBytes
			e.RAPs = append(e.RAPs, ChunkRAP{Packet: raps[0].Packet, At: raps[0].At, Offset: off})
			raps = raps[1:]
		}
		e.Packets += n
		e.End = r.At
		data, first = data[len(part):], first+n
	}
	sp.nextPacket, sp.started = r.First+packets, true
	return nil
}

// PutInit stores the init part of generation gen (KindSegments). The first init of a generation
// wins; a second call for it changes nothing. Errors as AppendSegment.
func (sp *Spool) PutInit(gen int, data []byte) error {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if err := sp.writableLocked(KindSegments); err != nil {
		return err
	}
	if _, ok := sp.inits[gen]; ok {
		return nil
	}
	file, n, err := sp.writeFileLocked(data)
	if err != nil {
		return err
	}
	sp.inits[gen] = initFile{file: file, bytes: n}
	return nil
}

// AppendSegment appends one segment as its own file (KindSegments). Errors: ErrFull (stopped, now
// or earlier: Stats.Reason), ErrClosed, ErrInput.
func (sp *Spool) AppendSegment(seg Segment, data []byte) error {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if err := sp.writableLocked(KindSegments); err != nil {
		return err
	}
	if sp.exceedsLocked(seg.At + seg.Duration) {
		return sp.stopLocked(ReasonDuration)
	}
	file, n, err := sp.writeFileLocked(data)
	if err != nil {
		return err
	}
	e := &entry{file: file, Entry: Entry{Index: sp.nextIndex, Bytes: n, Start: seg.At, End: seg.At + seg.Duration,
		Sealed: true, Seq: seg.Seq, Gen: seg.Gen, Duration: seg.Duration}}
	sp.nextIndex++
	sp.entries = append(sp.entries, e)
	return nil
}

// Entry returns a copy of the entry index.
func (sp *Spool) Entry(index int64) (Entry, bool) {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if e := sp.findLocked(index); e != nil {
		return e.copy(), true
	}
	return Entry{}, false
}

// Entries returns copies of all entries held, oldest first.
func (sp *Spool) Entries() []Entry {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	out := make([]Entry, len(sp.entries))
	for i, e := range sp.entries {
		out[i] = e.copy()
	}
	return out
}

// Open opens the file of entry index for reading. The newest TS chunk may still grow: read at
// most the Bytes of a fresh Entry. The file stays readable after DropFront or Close removed it.
func (sp *Spool) Open(index int64) (*os.File, error) {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if sp.closed {
		return nil, ErrClosed
	}
	e := sp.findLocked(index)
	if e == nil {
		return nil, ErrNoEntry
	}
	return sp.root.Open(e.file)
}

// OpenInit opens the init part of generation gen (KindSegments) for reading.
func (sp *Spool) OpenInit(gen int) (*os.File, error) {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if sp.closed {
		return nil, ErrClosed
	}
	in, ok := sp.inits[gen]
	if !ok {
		return nil, ErrNoEntry
	}
	return sp.root.Open(in.file)
}

// DropFront removes the entries before index, oldest first, and frees their bytes in the budget;
// the open TS chunk stays. Inits go with the last segment of their generation once a newer
// generation exists. A spool that stopped stays stopped.
func (sp *Spool) DropFront(index int64) {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if sp.closed {
		return
	}
	for len(sp.entries) > 0 && sp.entries[0].Index < index && sp.entries[0].Sealed {
		e := sp.entries[0]
		sp.entries = sp.entries[1:]
		sp.removeLocked(e.file, e.Bytes)
	}
	if sp.kind != KindSegments || len(sp.inits) == 0 {
		return
	}
	keep := 0
	if len(sp.entries) > 0 {
		keep = sp.entries[0].Gen
	} else {
		for g := range sp.inits {
			keep = max(keep, g)
		}
	}
	for g, in := range sp.inits {
		if g < keep {
			delete(sp.inits, g)
			sp.removeLocked(in.file, in.bytes)
		}
	}
}

// Stats returns the counters of the spool.
func (sp *Spool) Stats() Stats {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	st := Stats{Bytes: sp.bytes, Entries: len(sp.entries), First: sp.nextIndex, Next: sp.nextIndex,
		Reason: sp.reason, FullSince: sp.fullSince, Closed: sp.closed}
	if n := len(sp.entries); n > 0 {
		st.First = sp.entries[0].Index
		st.Stored = sp.entries[n-1].End - sp.entries[0].Start
	}
	return st
}

// Close ends the spool: it frees its bytes in the budget and removes its folder (D7). It waits for
// the removal; a caller that must not wait runs it in its own goroutine. Later calls do nothing.
func (sp *Spool) Close() error {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if sp.closed {
		return nil
	}
	sp.closed = true
	if sp.cur != nil {
		_ = sp.cur.Close()
		sp.cur = nil
	}
	_ = sp.root.Close()
	sp.entries, sp.inits = nil, nil
	s := sp.store
	s.mu.Lock()
	defer s.mu.Unlock()
	s.used -= sp.bytes
	sp.bytes = 0
	delete(s.spools, sp)
	if s.root == nil {
		return nil
	}
	return s.root.RemoveAll(sp.name) //nolint:forbidigo // the folder of one pause in the pause folder, never a library root (D11)
}

// writableLocked checks that an append of kind may write.
func (sp *Spool) writableLocked(kind Kind) error {
	switch {
	case sp.closed:
		return ErrClosed
	case sp.kind != kind:
		return fmt.Errorf("%w: wrong kind of spool", ErrInput)
	case sp.reason != ReasonNone:
		return fmt.Errorf("%w: %s", ErrFull, sp.reason)
	}
	return nil
}

// exceedsLocked reports whether holding stream time up to end would exceed maxStored.
func (sp *Spool) exceedsLocked(end time.Duration) bool {
	return len(sp.entries) > 0 && end-sp.entries[0].Start > sp.maxStored
}

// stopLocked stops the spool for reason (it keeps what it holds) and returns ErrFull.
func (sp *Spool) stopLocked(reason Reason) error {
	sp.reason, sp.fullSince = reason, sp.store.now()
	if sp.cur != nil {
		_ = sp.cur.Close()
		sp.cur = nil
		sp.entries[len(sp.entries)-1].Sealed = true
	}
	return fmt.Errorf("%w: %s", ErrFull, reason)
}

// openChunkLocked returns the open TS chunk with room for a packet, sealing a full one and
// starting the next with the tables. It returns nil after stopping the spool.
func (sp *Spool) openChunkLocked() *entry {
	if sp.cur != nil {
		e := sp.entries[len(sp.entries)-1]
		if e.Bytes+PacketSize <= sp.chunk {
			return e
		}
		e.Sealed = true
		if err := sp.cur.Close(); err != nil {
			_ = sp.stopLocked(ReasonWrite)
			return nil
		}
		sp.cur = nil
	}
	if !sp.spaceLocked(sp.chunk) {
		_ = sp.stopLocked(ReasonSpace)
		return nil
	}
	if !sp.store.reserve(int64(len(sp.tables))) {
		_ = sp.stopLocked(ReasonBudget)
		return nil
	}
	name := sp.fileNameLocked()
	f, err := sp.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		sp.store.release(int64(len(sp.tables)))
		_ = sp.stopLocked(ReasonWrite)
		return nil
	}
	e := &entry{file: name, Entry: Entry{Index: sp.nextIndex}}
	sp.nextIndex++
	sp.entries = append(sp.entries, e)
	sp.cur = f
	w, err := f.Write(sp.tables)
	sp.store.release(int64(len(sp.tables) - w))
	sp.bytes += int64(w)
	e.Bytes, e.Tables = int64(w), int64(w)
	if err != nil {
		_ = sp.stopLocked(ReasonWrite)
		return nil
	}
	return e
}

// writeFileLocked writes data as a new file after the checks of space and budget; on failure it
// stops the spool and returns ErrFull.
func (sp *Spool) writeFileLocked(data []byte) (string, int64, error) {
	if !sp.spaceLocked(int64(len(data))) {
		return "", 0, sp.stopLocked(ReasonSpace)
	}
	if !sp.store.reserve(int64(len(data))) {
		return "", 0, sp.stopLocked(ReasonBudget)
	}
	name := sp.fileNameLocked()
	f, err := sp.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		sp.store.release(int64(len(data)))
		return "", 0, sp.stopLocked(ReasonWrite)
	}
	w, err := f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		sp.store.release(int64(len(data)))
		_ = sp.root.Remove(name) //nolint:forbidigo // a file of this pause in the pause folder, never a library root (D11)
		return "", 0, sp.stopLocked(ReasonWrite)
	}
	sp.bytes += int64(w)
	return name, int64(w), nil
}

// spaceLocked reports whether a file of want bytes leaves MinFree free.
func (sp *Spool) spaceLocked(want int64) bool {
	free, err := sp.store.free(sp.root)
	return err == nil && free-want >= MinFree
}

// fileNameLocked returns the next file name: a counter.
func (sp *Spool) fileNameLocked() string {
	name := strconv.FormatInt(sp.nextFile, 10)
	sp.nextFile++
	return name
}

// removeLocked removes a file of the spool and frees its bytes.
func (sp *Spool) removeLocked(file string, n int64) {
	_ = sp.root.Remove(file) //nolint:forbidigo // a file of this pause in the pause folder, never a library root (D11)
	sp.bytes -= n
	sp.store.release(n)
}

// findLocked returns the entry index or nil.
func (sp *Spool) findLocked(index int64) *entry {
	if len(sp.entries) == 0 {
		return nil
	}
	i := index - sp.entries[0].Index
	if i < 0 || i >= int64(len(sp.entries)) {
		return nil
	}
	return sp.entries[i]
}

func (e *entry) copy() Entry {
	c := e.Entry
	c.RAPs = slices.Clone(e.RAPs)
	return c
}

// reserve adds n bytes to the use of the store unless that would exceed the budget.
func (s *Store) reserve(n int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.used+n > s.budget {
		return false
	}
	s.used += n
	return true
}

// release frees n bytes of the use of the store.
func (s *Store) release(n int64) {
	s.mu.Lock()
	s.used -= n
	s.mu.Unlock()
}
