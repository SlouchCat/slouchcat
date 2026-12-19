package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// The file and the index of a recording (concept 32 sections 6.2 to 6.5).

// openAccount is a store with its marker and the folder of one account.
func openAccount(t *testing.T) (fixture, *Account, string) {
	t.Helper()
	fx := newFixture(t)
	f := Folder{Root: fx.media, Rel: "recordings"}
	m, err := CreateMarker(f, fx.env, mustKey(t), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	fx.env.Store = m.Store
	key := mustKey(t)
	a, err := OpenAccount(f, fx.env, key)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	return fx, a, filepath.Join(fx.recordings, AccountsDir, key)
}

// packets returns n packets whose first byte is the sync byte and whose second carries seed.
func packets(n int, seed byte) []byte {
	b := make([]byte, n*PacketSize)
	for i := range n {
		b[i*PacketSize], b[i*PacketSize+1], b[i*PacketSize+2] = syncByte, seed, byte(i)
	}
	return b
}

var t0 = time.Date(2026, 12, 19, 20, 0, 0, 0, time.UTC)

// write appends sections of three entry points of ten packets each.
func write(t *testing.T, r *Recording, sections int) []IndexEntry {
	t.Helper()
	var out []IndexEntry
	for s := range sections {
		for i := range 3 {
			e := IndexEntry{Offset: r.Size(), Received: t0.Add(time.Duration(s*10+i) * time.Second), Time: time.Duration(s*3+i) * time.Second,
				Kind: 1, Seam: s > 0 && i == 0, Gap: time.Duration(s) * 1500 * time.Millisecond, Tables: s == 0 && i == 0}
			if !e.Seam {
				e.Gap = 0
			}
			if err := r.Write(packets(10, byte(s*3+i))); err != nil {
				t.Fatal(err)
			}
			if err := r.Append(e); err != nil {
				t.Fatal(err)
			}
			out = append(out, e)
		}
	}
	if err := r.Sync(); err != nil {
		t.Fatal(err)
	}
	return out
}

// A new recording: a real folder with mode 0700, two regular files with mode 0600, the index with
// its header and the entries as written; the entries come back as they went in.
func TestRecordingFiles(t *testing.T) {
	t.Parallel()
	_, a, dir := openAccount(t)
	key := mustKey(t)
	r, entries, err := a.OpenRecording(key)
	if err != nil || len(entries) != 0 || r.Size() != 0 {
		t.Fatalf("new recording: %d entries, size %d, %v", len(entries), r.Size(), err)
	}
	want := write(t, r, 2)
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	for name, mode := range map[string]os.FileMode{key: os.ModeDir | 0o700, filepath.Join(key, FileName): 0o600, filepath.Join(key, IndexName): 0o600} {
		fi, err := os.Lstat(filepath.Join(dir, name))
		if err != nil || fi.Mode() != mode {
			t.Errorf("%s: %v, %v; want %v", name, fi.Mode(), err, mode)
		}
	}
	raw := readFile(t, filepath.Join(dir, key, IndexName))
	if len(raw) != headerSize+6*entrySize || string(raw[:6]) != indexMagic {
		t.Fatalf("index of %d bytes", len(raw))
	}
	got, size, err := a.ReadRecording(key)
	if err != nil || size != 60*PacketSize || !slices.Equal(got, want) {
		t.Fatalf("read back: %v, %d, %v\nwant %v", got, size, err, want)
	}
	// Opened again, it continues: nothing is cut, nothing overwritten.
	before := readFile(t, filepath.Join(dir, key, FileName))
	r, entries, err = a.OpenRecording(key)
	if err != nil || !slices.Equal(entries, want) || r.Size() != int64(len(before)) {
		t.Fatalf("continued: %d entries, size %d, %v", len(entries), r.Size(), err)
	}
	write(t, r, 1)
	_ = r.Close()
	if after := readFile(t, filepath.Join(dir, key, FileName)); !bytes.HasPrefix(after, before) || len(after) != len(before)+30*PacketSize {
		t.Fatal("the file was not continued at its end")
	}
}

// A resume after a crash (section 6.5, A-20): an unfinished packet at the end of the file is cut and
// nothing else; entries the file does not reach are cut from the index; entries that fail the
// checks of the index and every entry after them are cut; a broken header leaves an empty index.
func TestRecordingResumeChecksTheIndex(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		harm  func(t *testing.T, file, index string)
		keep  int   // entries that remain
		size  int64 // bytes of the file that remain
		equal bool  // the file is unchanged
	}{
		{name: "an unfinished packet", keep: 6, size: 60 * PacketSize, harm: func(t *testing.T, file, _ string) {
			appendTo(t, file, packets(1, 9)[:100])
		}},
		{name: "the index ahead of the file", keep: 4, size: 35 * PacketSize, harm: func(t *testing.T, file, _ string) {
			// The file lost its end, the last packet only in part: the last two entries point past it.
			if err := os.Truncate(file, 35*PacketSize+50); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "an entry that points at no packet", keep: 5, size: 60 * PacketSize, equal: true, harm: func(t *testing.T, file, _ string) {
			f, err := os.OpenFile(file, os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = f.WriteAt([]byte{0}, 50*PacketSize) // the sixth entry point loses its sync byte
			_ = f.Close()
		}},
		{name: "an entry with a broken checksum", keep: 2, size: 60 * PacketSize, equal: true, harm: func(t *testing.T, _, index string) {
			flip(t, index, headerSize+2*entrySize+5)
		}},
		{name: "an unfinished entry", keep: 6, size: 60 * PacketSize, equal: true, harm: func(t *testing.T, _, index string) {
			appendTo(t, index, make([]byte, 7))
		}},
		{name: "a broken header", keep: 0, size: 60 * PacketSize, equal: true, harm: func(t *testing.T, _, index string) {
			flip(t, index, 2)
		}},
		{name: "garbage", keep: 0, size: 60 * PacketSize, equal: true, harm: func(t *testing.T, _, index string) {
			if err := os.WriteFile(index, bytes.Repeat([]byte{0xAB}, 300), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, a, dir := openAccount(t)
			key := mustKey(t)
			r, _, err := a.OpenRecording(key)
			if err != nil {
				t.Fatal(err)
			}
			want := write(t, r, 2)
			_ = r.Close()
			file, index := filepath.Join(dir, key, FileName), filepath.Join(dir, key, IndexName)
			tc.harm(t, file, index)
			before := readFile(t, file)
			// ReadRecording reads what a resume would keep and changes nothing.
			snap := snapshot(t, dir)
			if got, size, err := a.ReadRecording(key); err != nil || !slices.Equal(got, want[:tc.keep]) || size != tc.size {
				t.Fatalf("read: %d entries, size %d, %v; want %d, %d", len(got), size, err, tc.keep, tc.size)
			}
			if after := snapshot(t, dir); !slices.Equal(snap, after) {
				t.Fatal("ReadRecording changed the recording")
			}
			r, entries, err := a.OpenRecording(key)
			if err != nil || !slices.Equal(entries, want[:tc.keep]) || r.Size() != tc.size {
				t.Fatalf("resume: %d entries, size %d, %v; want %d, %d", len(entries), r.Size(), err, tc.keep, tc.size)
			}
			_ = r.Close()
			after := readFile(t, file)
			if int64(len(after)) != tc.size || !bytes.Equal(after, before[:tc.size]) || (tc.equal && !bytes.Equal(after, before)) {
				t.Fatalf("the file: %d bytes, want the first %d of %d unchanged", len(after), tc.size, len(before))
			}
			raw := readFile(t, index)
			if len(raw) != headerSize+tc.keep*entrySize || string(raw[:6]) != indexMagic {
				t.Fatalf("index of %d bytes, want %d", len(raw), headerSize+tc.keep*entrySize)
			}
		})
	}
}

func appendTo(t *testing.T, path string, b []byte) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(b); err != nil {
		t.Fatal(err)
	}
}

func flip(t *testing.T, path string, at int) {
	t.Helper()
	b := readFile(t, path)
	b[at] ^= 0xFF
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// refusal is something in place of the folder or a file of a recording that is never opened.
type refusal struct {
	name string
	make func(t *testing.T, dir, outside string)
}

// refusals are the cases on every platform; file_unix_test.go adds a FIFO.
var refusals = []refusal{
	{name: "folder is a symlink", make: func(t *testing.T, dir, outside string) {
		if err := os.Symlink(outside, dir); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "file is a symlink", make: func(t *testing.T, dir, outside string) {
		mkdir(t, dir)
		if err := os.Symlink(filepath.Join(outside, "x.ts"), filepath.Join(dir, FileName)); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "index is a symlink", make: func(t *testing.T, dir, outside string) {
		mkdir(t, dir)
		if err := os.Symlink(filepath.Join(outside, "x.idx"), filepath.Join(dir, IndexName)); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "file is a folder", make: func(t *testing.T, dir, _ string) {
		mkdir(t, filepath.Join(dir, FileName))
	}},
}

// Only a real folder and regular files are opened (K32-S-04): a symlink in place of the folder or
// a file, or anything else, is refused with ErrNotUsable, and nothing is written through it.
func TestRecordingRefusesWhatIsNoRegularFile(t *testing.T) {
	t.Parallel()
	testRefusals(t, refusals)
}

func testRefusals(t *testing.T, cases []refusal) {
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fx, a, dir := openAccount(t)
			key := mustKey(t)
			outside := filepath.Join(fx.base, "outside")
			tc.make(t, filepath.Join(dir, key), outside)
			before := snapshot(t, outside)
			r, _, err := a.OpenRecording(key)
			if err == nil {
				_ = r.Close()
			}
			if !errors.Is(err, ErrNotUsable) {
				t.Fatalf("open: %v, want ErrNotUsable", err)
			}
			if after := snapshot(t, outside); !slices.Equal(before, after) {
				t.Fatal("something was written outside the account folder")
			}
		})
	}
}
