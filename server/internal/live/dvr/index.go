package dvr

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"time"
)

// The index of a part (11 5.2, interpretation of the build session Z-8): the file <seq:06>.idx
// beside the part, appended while the part is written. A header with its magic, version and record
// size, then records of a fixed length, each with its own checksum. A record that is short, has
// another checksum or goes back in the part ends what is readable; the rest is rebuilt from the TS
// (recover.go). No record per segment: segments follow from the keyframes (PartReader).
//
//	header  0  8  magic "SCDVRIDX"
//	        8  2  version (1), big endian
//	       10  2  record size (40)
//	       12  4  CRC-32 (IEEE) of bytes 0 to 11
//	record  0  1  kind: 1 keyframe, 2 discontinuity, 3 wrap of the 33-bit time, 4 end of the part
//	        1  1  flags: bit 0 an open entry point
//	        2  1  continuity counter of the last PAT packet before it (0xFF unknown)
//	        3  1  the same of the PMT
//	        4  8  byte offset in the part
//	       12  8  unfolded 90-kHz time
//	       20  8  raw 33-bit time
//	       28  8  arrival, Unix nanoseconds
//	       36  4  CRC-32 (IEEE) of bytes 0 to 35
const (
	indexMagic   = "SCDVRIDX"
	indexVersion = 1
	headerSize   = 16
	recordSize   = 40
)

// entryKind is the kind of an index record.
type entryKind uint8

const (
	// entryKeyframe: an entry point at Offset; PTS and Raw are its time.
	entryKeyframe entryKind = 1
	// entryDiscontinuity: the data from Offset is not continuous with the data before it (a jump
	// of the source's clock, a reconnection to the same source). PTS is the time of the last
	// picture before it. No segment runs across it.
	entryDiscontinuity entryKind = 2
	// entryWrap: the 33-bit time wrapped before the keyframe at Offset (about every 26.5 hours);
	// the packets are unchanged, the playback sets a discontinuity there (11 5.5).
	entryWrap entryKind = 3
	// entryEnd: the part ends at Offset; PTS is the time of its last picture.
	entryEnd entryKind = 4
)

// entry is one record of the index.
type entry struct {
	Kind   entryKind
	Open   bool
	PATCC  int8 // −1 unknown
	PMTCC  int8
	Offset int64
	PTS    int64
	Raw    int64
	At     time.Time
}

var errIndex = errors.New("dvr: index unreadable")

func indexHeader() []byte {
	b := make([]byte, headerSize)
	copy(b, indexMagic)
	binary.BigEndian.PutUint16(b[8:], indexVersion)
	binary.BigEndian.PutUint16(b[10:], recordSize)
	binary.BigEndian.PutUint32(b[12:], crc32.ChecksumIEEE(b[:12]))
	return b
}

func ccByte(cc int8) byte {
	if cc < 0 {
		return 0xFF
	}
	return byte(cc & 0x0F)
}

func ccOf(b byte) int8 {
	if b == 0xFF {
		return -1
	}
	return int8(b & 0x0F)
}

// appendRecord appends the record of e to dst.
func appendRecord(dst []byte, e entry) []byte {
	var r [recordSize]byte
	r[0] = byte(e.Kind)
	if e.Open {
		r[1] = 1
	}
	r[2], r[3] = ccByte(e.PATCC), ccByte(e.PMTCC)
	var at int64
	if !e.At.IsZero() {
		at = e.At.UnixNano()
	}
	for i, v := range []int64{e.Offset, e.PTS, e.Raw, at} {
		binary.BigEndian.PutUint64(r[4+8*i:], uint64(v)) //nolint:gosec // G115: the bits of the value, decoded the same way
	}
	binary.BigEndian.PutUint32(r[36:], crc32.ChecksumIEEE(r[:36]))
	return append(dst, r[:]...)
}

// decodeRecord reads one record; false for a broken one.
func decodeRecord(r []byte) (entry, bool) {
	if len(r) < recordSize || binary.BigEndian.Uint32(r[36:]) != crc32.ChecksumIEEE(r[:36]) {
		return entry{}, false
	}
	var v [4]int64
	for i := range v {
		v[i] = int64(binary.BigEndian.Uint64(r[4+8*i:])) //nolint:gosec // G115: the bits written by appendRecord
	}
	e := entry{Kind: entryKind(r[0]), Open: r[1]&1 != 0, PATCC: ccOf(r[2]), PMTCC: ccOf(r[3]), Offset: v[0], PTS: v[1],
		Raw: v[2]}
	if at := v[3]; at != 0 {
		e.At = time.Unix(0, at).UTC()
	}
	if e.Kind < entryKeyframe || e.Kind > entryEnd || e.Offset < 0 {
		return entry{}, false
	}
	return e, true
}

// readIndex reads the records of an index up to the first that is broken, short, after an end
// record or before the offset of the one before it. complete reports that the whole file was read
// that way; size is the length of the readable start (header and good records), from which a
// rebuild appends.
func readIndex(r io.Reader) (entries []entry, size int64, complete bool, err error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, 0, false, err
	}
	if len(data) < headerSize || string(data[:8]) != indexMagic ||
		binary.BigEndian.Uint32(data[12:]) != crc32.ChecksumIEEE(data[:12]) {
		return nil, 0, false, errIndex
	}
	if v := binary.BigEndian.Uint16(data[8:]); v != indexVersion || binary.BigEndian.Uint16(data[10:]) != recordSize {
		return nil, 0, false, errIndex
	}
	size = headerSize
	var last int64
	for off := headerSize; off+recordSize <= len(data); off += recordSize {
		e, ok := decodeRecord(data[off : off+recordSize])
		if !ok || e.Offset < last || len(entries) > 0 && entries[len(entries)-1].Kind == entryEnd {
			return entries, size, false, nil
		}
		entries, last, size = append(entries, e), e.Offset, size+recordSize
	}
	return entries, size, size == int64(len(data)), nil
}
