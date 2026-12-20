package store

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// Reader is the folder of one account opened for the playback of its recordings (concept 32
// section 11, package 5b). It only reads: it creates nothing, writes nothing and deletes nothing, so
// it is no site of internal/sandboxguard/sites.txt. OpenReader is its only constructor.
type Reader struct {
	root *os.Root
}

// Close closes the account folder.
func (r *Reader) Close() error { return r.root.Close() }

// OpenReader opens the folder of the account with key for reading. The recording folder must be in
// the state ok, or readonly (a copy in sandbox mode that has the folder of this installation's
// production: it can play there, section 17.2, K32-S-18); its marker, read again on the opened
// folder, must carry the store id of the setting. A folder of the account that does not exist is
// fs.ErrNotExist, every other state ErrNotUsable. Nothing below the folder is created.
func OpenReader(f Folder, env Env, key string) (*Reader, error) {
	if !ValidKey(key) {
		return nil, ErrBadKey
	}
	rep := Inspect(f, env)
	switch st := StateOf(f, rep); st {
	case StateOK, StateReadonly:
	default:
		return nil, fmt.Errorf("%w: state %s", ErrNotUsable, st)
	}
	dir, err := openFolder(f, env, rep.dir)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	m, err := readMarker(dir)
	if err != nil || env.Store == "" || m.Store != env.Store {
		return nil, fmt.Errorf("%w: marker", ErrNotUsable)
	}
	accounts, err := paths.OpenDirIn(dir, AccountsDir)
	if err != nil {
		return nil, fmt.Errorf("recording store: accounts: %w", err)
	}
	defer accounts.Close()
	root, err := paths.OpenDirIn(accounts, key)
	if err != nil {
		return nil, fmt.Errorf("recording store: account folder: %w", err)
	}
	return &Reader{root: root}, nil
}

// Index reads the entries of the index of the recording with key that OpenRecording would keep and
// the bytes of its file up to its last whole packet, as (*Account).ReadRecording does.
func (r *Reader) Index(key string) ([]IndexEntry, int64, error) {
	return readRecording(r.root, key)
}

// IndexAfter reads the index of the recording with key on from where an earlier read stopped
// (H-8 of the review of package 5b): the entries after the first n, which the caller holds (last
// is the last of them; with n 0 the header is read and checked, last is not used), with the checks
// of Index. size is the bytes of the file up to its last whole packet, read the bytes of the index
// this call read. An entry the tail check drops is read again by the next call.
func (r *Reader) IndexAfter(key string, n int, last IndexEntry) (entries []IndexEntry, size int64, read int, err error) {
	if !ValidKey(key) {
		return nil, 0, 0, ErrBadKey
	}
	dir, err := paths.OpenDirIn(r.root, key)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("recording store: recording folder: %w", err)
	}
	defer dir.Close()
	file, err := openRegular(dir, FileName)
	if err != nil {
		return nil, 0, 0, err
	}
	defer file.Close()
	fi, err := file.Stat()
	if err != nil {
		return nil, 0, 0, fmt.Errorf("recording store: %w", err)
	}
	size = fi.Size() - fi.Size()%PacketSize
	index, err := openRegular(dir, IndexName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, size, 0, nil
	}
	if err != nil {
		return nil, 0, 0, err
	}
	defer index.Close()
	if n <= 0 {
		raw, err := readIndex(index)
		if err != nil {
			return nil, 0, 0, err
		}
		entries, _ = parseIndex(raw)
		read = len(raw)
	} else {
		raw, err := readIndexFrom(index, int64(headerSize+n*entrySize))
		if err != nil {
			return nil, 0, 0, err
		}
		entries, read = parseEntries(raw, &last), len(raw)
	}
	entries, err = checkTail(file, size, entries)
	if err != nil {
		return nil, 0, 0, err
	}
	return entries, size, read, nil
}

// Section opens n bytes of the file of the recording with key from off on. The bytes must lie in
// the file (a section that reaches beyond its end is fs.ErrNotExist): the caller names only bytes
// its index named. The file is the regular file the lstat saw, opened without following a symlink.
func (r *Reader) Section(key string, off, n int64) (SectionReader, error) {
	if !ValidKey(key) {
		return nil, ErrBadKey
	}
	if off < 0 || n <= 0 {
		return nil, fs.ErrNotExist
	}
	dir, err := paths.OpenDirIn(r.root, key)
	if err != nil {
		return nil, fmt.Errorf("recording store: recording folder: %w", err)
	}
	defer dir.Close()
	f, err := openRegular(dir, FileName)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("recording store: %w", err)
	}
	if off+n > fi.Size() {
		_ = f.Close()
		return nil, fs.ErrNotExist
	}
	return section{io.NewSectionReader(f, off, n), f}, nil
}

// SectionReader is a section of a recording's file: read in order or at a place within it (ReadAt
// counts from the section's start and never reads beyond its end).
type SectionReader interface {
	io.Reader
	io.ReaderAt
	io.Closer
}

type section struct {
	*io.SectionReader
	f *os.File
}

func (s section) Close() error { return s.f.Close() }

// openRegular opens the regular file name of dir for reading only: never through a symlink, never
// blocking on a FIFO, and only the file the lstat saw.
func openRegular(dir *os.Root, name string) (*os.File, error) {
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

// readRecording reads the index and the size of the file of the recording with key below root.
func readRecording(root *os.Root, key string) ([]IndexEntry, int64, error) {
	if !ValidKey(key) {
		return nil, 0, ErrBadKey
	}
	dir, err := paths.OpenDirIn(root, key)
	if err != nil {
		return nil, 0, fmt.Errorf("recording store: recording folder: %w", err)
	}
	defer dir.Close()
	file, err := openRegular(dir, FileName)
	if err != nil {
		return nil, 0, err
	}
	defer file.Close()
	fi, err := file.Stat()
	if err != nil {
		return nil, 0, fmt.Errorf("recording store: %w", err)
	}
	size := fi.Size() - fi.Size()%PacketSize
	index, err := openRegular(dir, IndexName)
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
