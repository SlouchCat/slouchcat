package store

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// The file and the index of one recording (concept 32 sections 6.2 to 6.5):
//
//	accounts/<account key>/<recording key>/
//	  aufnahme.ts   the MPEG-TS packets as the ring holds them, the tables before every entry point
//	  index         one entry per completed entry point, after a header
//
// The file only grows: it is created at its final place (no temporary file, no rename), and a resume
// cuts nothing but an unfinished packet at its end. The index points only at bytes that were
// written: the writer appends an entry after the data it names.
//
// Readers tolerate the end of a file that a run left behind (an abandoned run, a crash): an
// unfinished packet, and data after the last entry point that no entry names yet.

// Names of the two files of a recording; the server creates and later deletes these two only.
const (
	FileName  = "aufnahme.ts"
	IndexName = "index"
)

// PacketSize is the size of an MPEG-TS packet; every entry point begins with its sync byte.
const PacketSize = 188

const syncByte = 0x47

// The index format, version 1, big endian: a header of 16 bytes (magic, version, entry size, zero)
// and entries of 32 bytes: offset u64, received (Unix ms, UTC) i64, time (ms since the start of the
// recording) u32, gap (ms) u32, kind u8, flags u8, zero u16, CRC-32 (IEEE) of the 28 bytes before.
const (
	indexMagic   = "SCTIDX"
	indexVersion = 1
	headerSize   = 16
	entrySize    = 32
	// indexMax bounds what is read of an index: a 12-hour recording with an entry point every
	// half second needs 2.8 MB.
	indexMax = 64 << 20

	flagSeam   = 1
	flagTables = 2
	maxKind    = 15
)

// IndexEntry is one entry of the index (K32-T-15).
type IndexEntry struct {
	// Offset is where in aufnahme.ts the tables before the entry point begin (the entry point
	// itself when there are no tables).
	Offset int64
	// Received is the time of the server when the data arrived (UTC, milliseconds).
	Received time.Time
	// Time is the recording time: milliseconds since the start of the recording, continued across
	// the seams.
	Time time.Duration
	// Kind is the kind of the entry point (ts.RAP, never 0).
	Kind uint8
	// Seam: data is missing before this entry point, Gap long; Tables: the tables changed. Gap
	// means missing time only together with Seam: the first entry of a recording has no seam,
	// and its Gap is the excused way from the open of the tap to the first entry point (K32-T-20).
	Seam   bool
	Gap    time.Duration
	Tables bool
}

func indexHeader() []byte {
	h := make([]byte, headerSize)
	copy(h, indexMagic)
	binary.BigEndian.PutUint16(h[6:], indexVersion)
	binary.BigEndian.PutUint16(h[8:], entrySize)
	return h
}

func (e IndexEntry) encode() []byte {
	b := make([]byte, entrySize)
	binary.BigEndian.PutUint64(b[0:], uint64(max(e.Offset, 0)))
	binary.BigEndian.PutUint64(b[8:], uint64(e.Received.UnixMilli()))
	binary.BigEndian.PutUint32(b[16:], uint32(min(max(e.Time.Milliseconds(), 0), 1<<32-1)))
	binary.BigEndian.PutUint32(b[20:], uint32(min(max(e.Gap.Milliseconds(), 0), 1<<32-1)))
	b[24] = e.Kind
	if e.Seam {
		b[25] |= flagSeam
	}
	if e.Tables {
		b[25] |= flagTables
	}
	binary.BigEndian.PutUint32(b[28:], crc32.ChecksumIEEE(b[:28]))
	return b
}

// decodeEntry reads one entry and checks it alone: its checksum, the zero bytes, a kind and the
// known flags.
func decodeEntry(b []byte) (IndexEntry, bool) {
	if len(b) != entrySize || binary.BigEndian.Uint32(b[28:]) != crc32.ChecksumIEEE(b[:28]) ||
		b[26] != 0 || b[27] != 0 || b[24] == 0 || b[24] > maxKind || b[25]&^(flagSeam|flagTables) != 0 {
		return IndexEntry{}, false
	}
	off, recv := binary.BigEndian.Uint64(b[0:]), binary.BigEndian.Uint64(b[8:])
	if off > 1<<62 || recv == 0 || recv > 1<<62 {
		return IndexEntry{}, false
	}
	return IndexEntry{
		Offset:   int64(off),
		Received: time.UnixMilli(int64(recv)).UTC(),
		Time:     time.Duration(binary.BigEndian.Uint32(b[16:])) * time.Millisecond,
		Gap:      time.Duration(binary.BigEndian.Uint32(b[20:])) * time.Millisecond,
		Kind:     b[24],
		Seam:     b[25]&flagSeam != 0,
		Tables:   b[25]&flagTables != 0,
	}, true
}

// parseIndex reads the entries of an index with the length and plausibility checks of section 6.5:
// a header of this version, whole entries, each valid alone, the offsets growing by at least a
// packet and the times never falling. headerOK is false when the header is missing or wrong (then
// there are no entries). The entries stop before the first one that fails.
func parseIndex(raw []byte) (entries []IndexEntry, headerOK bool) {
	if len(raw) < headerSize || string(raw[:6]) != indexMagic || binary.BigEndian.Uint16(raw[6:]) != indexVersion ||
		binary.BigEndian.Uint16(raw[8:]) != entrySize {
		return nil, false
	}
	for i := headerSize; i+entrySize <= len(raw); i += entrySize {
		e, ok := decodeEntry(raw[i : i+entrySize])
		if !ok {
			break
		}
		if n := len(entries); n > 0 && (e.Offset < entries[n-1].Offset+PacketSize || e.Time < entries[n-1].Time) {
			break
		}
		entries = append(entries, e)
	}
	return entries, true
}

// checkTail drops entries from the back until the last one points into the file of size bytes at
// the start of a packet (sync byte 0x47); a crash can leave the index ahead of the file when the
// file system does not keep the order of the writes (section 6.5).
func checkTail(f *os.File, size int64, entries []IndexEntry) ([]IndexEntry, error) {
	var b [1]byte
	for len(entries) > 0 {
		e := entries[len(entries)-1]
		if e.Offset+PacketSize <= size {
			if _, err := f.ReadAt(b[:], e.Offset); err != nil {
				return nil, fmt.Errorf("recording store: read the file: %w", err)
			}
			if b[0] == syncByte {
				return entries, nil
			}
		}
		entries = entries[:len(entries)-1]
	}
	return entries, nil
}

// readIndex reads at most indexMax bytes of an open index.
func readIndex(f *os.File) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(io.NewSectionReader(f, 0, indexMax), indexMax))
	if err != nil {
		return nil, fmt.Errorf("recording store: read the index: %w", err)
	}
	return raw, nil
}

// Recording is the open file and index of one recording, opened for appending (OpenRecording).
// It is used by one goroutine.
type Recording struct {
	file, index *os.File
	size        int64
}

// Size returns the bytes of aufnahme.ts.
func (r *Recording) Size() int64 { return r.size }

// Write appends p to aufnahme.ts.
func (r *Recording) Write(p []byte) error {
	n, err := r.file.Write(p)
	r.size += int64(n)
	if err != nil {
		return fmt.Errorf("recording store: write the file: %w", err)
	}
	return nil
}

// Append appends an entry to the index. The caller has written the data it names.
func (r *Recording) Append(e IndexEntry) error {
	if _, err := r.index.Write(e.encode()); err != nil {
		return fmt.Errorf("recording store: write the index: %w", err)
	}
	return nil
}

// Sync forces the file, then the index, onto the disk.
func (r *Recording) Sync() error {
	if err := r.file.Sync(); err != nil {
		return fmt.Errorf("recording store: sync the file: %w", err)
	}
	if err := r.index.Sync(); err != nil {
		return fmt.Errorf("recording store: sync the index: %w", err)
	}
	return nil
}

// Close closes both files.
func (r *Recording) Close() error {
	return errors.Join(r.file.Close(), r.index.Close())
}

// openRace is a hook of the tests: when set, it runs between the Lstat of a file of a recording
// and its open.
var openRace func(name string)

// OpenRecording opens the file and the index of the recording with key (the public id, the form of
// K32-S-03) in the account folder, for appending (section 6.5). A missing folder is created with
// mode 0700, missing files with mode 0600; the folder must be a real directory and both files
// regular files (K32-S-04), anything else is refused with ErrNotUsable and nothing is written.
//
// An existing recording is continued: an unfinished packet at the end of the file is cut, nothing
// else of it; the index is checked (header, whole entries, each valid, offsets and times in order)
// and from the back against the file (the offset lies in the file and a packet begins there), and
// what fails is cut from the index. A broken header leaves an empty index with a new header. It
// returns the entries that remain: the caller appends a new section with a seam after them. The
// recording is never overwritten and never gets a second file. Class marked in
// internal/sandboxguard/sites.txt: an Account exists only behind the marker check of OpenAccount.
func (a *Account) OpenRecording(key string) (*Recording, []IndexEntry, error) {
	if !ValidKey(key) {
		return nil, nil, ErrBadKey
	}
	if _, err := a.root.Lstat(key); errors.Is(err, fs.ErrNotExist) {
		if err := a.root.Mkdir(key, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, nil, fmt.Errorf("recording store: create the recording folder: %w", err)
		}
	}
	dir, err := paths.OpenDirIn(a.root, key)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: recording folder: %w", ErrNotUsable, err)
	}
	defer dir.Close()
	// open opens a regular file of the recording folder for appending; a literal, so its write stays
	// a site of OpenRecording.
	open := func(name string) (*os.File, error) {
		before, err := dir.Lstat(name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			before = nil
		case err != nil:
			return nil, fmt.Errorf("recording store: %s: %w", name, err)
		case !before.Mode().IsRegular():
			return nil, fmt.Errorf("%w: %s is no regular file", ErrNotUsable, name)
		}
		flags := fileOpenFlags
		if before == nil {
			// A new file is created and never taken over: whatever appeared at its name since the
			// Lstat (a link to a file elsewhere, a symlink) is refused.
			flags |= os.O_EXCL
		}
		if openRace != nil {
			openRace(name)
		}
		f, err := dir.OpenFile(name, flags, 0o600)
		if errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("%w: %s appeared while it was opened", ErrNotUsable, name)
		}
		if err != nil {
			return nil, fmt.Errorf("recording store: open %s: %w", name, err)
		}
		fi, err := f.Stat()
		if err != nil || !fi.Mode().IsRegular() || (before != nil && !os.SameFile(before, fi)) {
			_ = f.Close()
			return nil, fmt.Errorf("%w: %s changed while it was opened", ErrNotUsable, name)
		}
		return f, nil
	}
	file, err := open(FileName)
	if err != nil {
		return nil, nil, err
	}
	index, err := open(IndexName)
	if err != nil {
		_ = file.Close()
		return nil, nil, err
	}
	r := &Recording{file: file, index: index}
	fail := func(err error) (*Recording, []IndexEntry, error) {
		_ = r.Close()
		return nil, nil, err
	}
	fi, err := file.Stat()
	if err != nil {
		return fail(fmt.Errorf("recording store: %w", err))
	}
	r.size = fi.Size()
	if rest := r.size % PacketSize; rest != 0 {
		if err := file.Truncate(r.size - rest); err != nil {
			return fail(fmt.Errorf("recording store: cut the unfinished packet: %w", err))
		}
		r.size -= rest
	}
	raw, err := readIndex(index)
	if err != nil {
		return fail(err)
	}
	entries, headerOK := parseIndex(raw)
	if entries, err = checkTail(file, r.size, entries); err != nil {
		return fail(err)
	}
	keep := int64(headerSize + len(entries)*entrySize)
	if !headerOK {
		keep = 0
	}
	if int64(len(raw)) != keep {
		if err := index.Truncate(keep); err != nil {
			return fail(fmt.Errorf("recording store: cut the index: %w", err))
		}
	}
	if keep == 0 {
		if _, err := index.Write(indexHeader()); err != nil {
			return fail(fmt.Errorf("recording store: write the index: %w", err))
		}
	}
	return r, entries, nil
}

// ReadRecording reads what is on disk of the recording with key without changing anything: the
// entries of its index that OpenRecording would keep and the bytes of its file up to its last whole
// packet. A recording without a folder or without a file has neither (fs.ErrNotExist).
func (a *Account) ReadRecording(key string) ([]IndexEntry, int64, error) {
	if !ValidKey(key) {
		return nil, 0, ErrBadKey
	}
	dir, err := paths.OpenDirIn(a.root, key)
	if err != nil {
		return nil, 0, fmt.Errorf("recording store: recording folder: %w", err)
	}
	defer dir.Close()
	open := func(name string) (*os.File, error) {
		before, err := dir.Lstat(name)
		if err != nil {
			return nil, fmt.Errorf("recording store: %s: %w", name, err)
		}
		if !before.Mode().IsRegular() {
			return nil, fmt.Errorf("%w: %s is no regular file", ErrNotUsable, name)
		}
		f, err := dir.OpenFile(name, fileReadFlags, 0)
		if err != nil {
			return nil, fmt.Errorf("recording store: open %s: %w", name, err)
		}
		if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() || !os.SameFile(before, fi) {
			_ = f.Close()
			return nil, fmt.Errorf("%w: %s changed while it was opened", ErrNotUsable, name)
		}
		return f, nil
	}
	file, err := open(FileName)
	if err != nil {
		return nil, 0, err
	}
	defer file.Close()
	fi, err := file.Stat()
	if err != nil {
		return nil, 0, fmt.Errorf("recording store: %w", err)
	}
	size := fi.Size() - fi.Size()%PacketSize
	index, err := open(IndexName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, size, nil
	}
	if err != nil {
		return nil, 0, err
	}
	defer index.Close()
	raw, err := readIndex(index)
	if err != nil {
		return nil, 0, err
	}
	entries, _ := parseIndex(raw)
	entries, err = checkTail(file, size, entries)
	if err != nil {
		return nil, 0, err
	}
	return entries, size, nil
}
