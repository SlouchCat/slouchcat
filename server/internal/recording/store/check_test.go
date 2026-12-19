package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// fixture is a configured root with the server's folders beside it and a library inside it.
type fixture struct {
	base, media, recordings string
	env                     Env
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	base := t.TempDir()
	fx := fixture{base: base, media: filepath.Join(base, "media"), recordings: filepath.Join(base, "media", "recordings")}
	for _, d := range []string{"config", "cache", "cache/live-pause", "media/films", "media/recordings", "outside"} {
		mkdir(t, filepath.Join(base, d))
	}
	fx.env = Env{
		BrowseRoots: []string{fx.media}, ConfigDir: filepath.Join(base, "config"), CacheDir: filepath.Join(base, "cache"),
		PauseDir: filepath.Join(base, "cache", "live-pause"), LibraryRoots: []string{filepath.Join(base, "media", "films")},
	}
	return fx
}

// mustKey draws a store id for CreateMarker.
func mustKey(t *testing.T) string {
	t.Helper()
	k, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func mkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o700); err != nil { // past the umask
		t.Fatal(err)
	}
}

// snapshot lists every entry below dir with type, mode, size, time and content, so a test sees
// any write.
func snapshot(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := os.Lstat(p)
		if err != nil {
			return err
		}
		line := fmt.Sprintf("%s %v %d %d", p, fi.Mode(), fi.Size(), fi.ModTime().UnixNano())
		if fi.Mode().IsRegular() {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(b)
			line += " " + hex.EncodeToString(sum[:])
		}
		out = append(out, line)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func wantOnly(t *testing.T, r Report, failed ...Check) {
	t.Helper()
	if got := r.Failed(); !slices.Equal(got, failed) {
		t.Errorf("failed checks %v, want %v", got, failed)
	}
}

// An empty folder below the configured root passes all six checks.
func TestInspectEmptyFolderPassesEveryCheck(t *testing.T) {
	t.Parallel()
	fx := newFixture(t)
	r := Inspect(Folder{Root: fx.media, Rel: "recordings"}, fx.env)
	if !r.Accepts() || !r.Empty || r.MarkerStatus != MarkerMissing {
		t.Fatalf("report %+v, failed %v", r, r.Failed())
	}
}

// Check 1: below a configured root, lexically and with symlinks resolved: a root that is not
// configured, a ".." in the path and a symlink that leads out of the root are refused.
func TestInspectBelowRoot(t *testing.T) {
	t.Parallel()
	fx := newFixture(t)
	if err := os.Symlink(filepath.Join(fx.base, "outside"), filepath.Join(fx.media, "out")); err != nil {
		t.Fatal(err)
	}
	for name, f := range map[string]Folder{
		"root not configured": {Root: filepath.Join(fx.base, "outside")},
		"dot-dot":             {Root: fx.media, Rel: "../outside"},
		"dot-dot inside":      {Root: fx.media, Rel: "recordings/../../outside"},
		"symlink out":         {Root: fx.media, Rel: "out"},
		"relative root":       {Root: "media", Rel: "recordings"},
	} {
		t.Run(name, func(t *testing.T) { wantOnly(t, Inspect(f, fx.env), CheckBelowRoot) })
	}
	// A path from a request is checked before it is stored: no "..", no absolute path, no NUL.
	for _, rel := range []string{"../outside", "a/../../b", "/etc", "/", "a\x00b"} {
		if _, err := CleanRel(rel); err == nil {
			t.Errorf("CleanRel(%q) accepted it", rel)
		}
	}
	for rel, want := range map[string]string{"": "", ".": "", "tv/": "tv", "tv//neu": "tv/neu"} {
		if got, err := CleanRel(rel); err != nil || got != want {
			t.Errorf("CleanRel(%q) = %q, %v; want %q", rel, got, err, want)
		}
	}
}

// Check 2: not "/", neither equal to, inside nor above the config folder, the cache or the pause
// folder.
func TestInspectNotReserved(t *testing.T) {
	t.Parallel()
	fx := newFixture(t)
	env := fx.env
	env.BrowseRoots = []string{fx.base, "/"}
	for name, f := range map[string]Folder{
		"config itself":    {Root: fx.base, Rel: "config"},
		"inside config":    {Root: fx.base, Rel: "config/rec"},
		"above cache":      {Root: fx.base, Rel: ""},
		"pause folder":     {Root: fx.base, Rel: "cache/live-pause"},
		"file system /":    {Root: "/"},
		"inside pause":     {Root: fx.base, Rel: "cache/live-pause/x"},
		"inside the cache": {Root: fx.base, Rel: "cache/rec"},
	} {
		r := Inspect(f, env)
		if r.Result(CheckNotReserved) != Failed {
			t.Errorf("%s: not_reserved %s, want failed", name, r.Result(CheckNotReserved))
		}
		if r.Result(CheckDirectory) != Skipped {
			t.Errorf("%s: the folder was looked at after a failed check", name)
		}
	}
	// A symlink into the config folder is refused by its target.
	if err := os.Symlink(filepath.Join(fx.base, "config"), filepath.Join(fx.media, "conf")); err != nil {
		t.Fatal(err)
	}
	env.BrowseRoots = []string{fx.media, filepath.Join(fx.base, "config")}
	if r := Inspect(Folder{Root: fx.media, Rel: "conf"}, env); r.Result(CheckNotReserved) != Failed {
		t.Errorf("symlink into config: not_reserved %s, want failed", r.Result(CheckNotReserved))
	}
}

// Check 3: neither equal to, inside nor above a library root, no library root inside it.
func TestInspectNotLibrary(t *testing.T) {
	t.Parallel()
	fx := newFixture(t)
	mkdir(t, filepath.Join(fx.media, "films", "rec"))
	for name, f := range map[string]Folder{
		"library itself":  {Root: fx.media, Rel: "films"},
		"inside library":  {Root: fx.media, Rel: "films/rec"},
		"above a library": {Root: fx.media},
	} {
		t.Run(name, func(t *testing.T) { wantOnly(t, Inspect(f, fx.env), CheckNotLibrary) })
	}
	// A library reached through a symlink is the same library.
	if err := os.Symlink(filepath.Join(fx.media, "films"), filepath.Join(fx.media, "kino")); err != nil {
		t.Fatal(err)
	}
	wantOnly(t, Inspect(Folder{Root: fx.media, Rel: "kino"}, fx.env), CheckNotLibrary)
}

// Check 4: exists and is a real directory: a missing folder, a file and a symlink inside the root
// are refused, and checks 5 and 6 do not run.
func TestInspectDirectory(t *testing.T) {
	t.Parallel()
	fx := newFixture(t)
	if err := os.WriteFile(filepath.Join(fx.media, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("recordings", filepath.Join(fx.media, "rec-link")); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"missing", "file", "rec-link"} {
		r := Inspect(Folder{Root: fx.media, Rel: rel}, fx.env)
		wantOnly(t, r, CheckDirectory)
		if r.Result(CheckEmptyOrMarked) != Skipped || r.Result(CheckWritable) != Skipped {
			t.Errorf("%s: checks 5 and 6 ran on no directory", rel)
		}
	}
	if _, err := os.Stat(filepath.Join(fx.media, "missing")); err == nil {
		t.Error("the check created the missing folder")
	}
}

// Check 5: empty or a matching marker: a folder with an entry but no marker, and a folder with
// the marker of another store, are refused; a matching marker passes.
func TestInspectEmptyOrMarked(t *testing.T) {
	t.Parallel()
	fx := newFixture(t)
	if err := os.WriteFile(filepath.Join(fx.recordings, "film.ts"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f := Folder{Root: fx.media, Rel: "recordings"}
	r := Inspect(f, fx.env)
	wantOnly(t, r, CheckEmptyOrMarked)
	if r.Empty || r.MarkerStatus != MarkerMissing {
		t.Errorf("empty %v, marker %s", r.Empty, r.MarkerStatus)
	}
	store := writeMarker(t, fx.recordings, ModeProduction)
	if r := Inspect(f, fx.env); r.MarkerStatus != MarkerOtherStore || r.Result(CheckEmptyOrMarked) != Failed {
		t.Errorf("marker of another store: %s, %s", r.MarkerStatus, r.Result(CheckEmptyOrMarked))
	}
	fx.env.Store = store
	if r := Inspect(f, fx.env); !r.Accepts() || r.MarkerStatus != MarkerMatch {
		t.Errorf("matching marker: failed %v, marker %s", r.Failed(), r.MarkerStatus)
	}
}

// Check 6: the server may write in the folder; checked without writing.
func TestInspectWritable(t *testing.T) {
	t.Parallel()
	fx := newFixture(t)
	if err := os.Chmod(fx.recordings, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(fx.recordings, 0o700) })
	r := Inspect(Folder{Root: fx.media, Rel: "recordings"}, fx.env)
	if os.Geteuid() == 0 { // root may write anywhere
		wantOnly(t, r)
		return
	}
	wantOnly(t, r, CheckWritable)
}

// No check writes: the tree is the same before and after, also for a folder that is read-only,
// one with entries and one with a foreign marker, and also when the folder is missing.
func TestInspectNeverWrites(t *testing.T) {
	t.Parallel()
	fx := newFixture(t)
	mkdir(t, filepath.Join(fx.media, "full"))
	if err := os.WriteFile(filepath.Join(fx.media, "full", "x"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	mkdir(t, filepath.Join(fx.media, "foreign"))
	writeMarker(t, filepath.Join(fx.media, "foreign"), ModeProduction)
	mkdir(t, filepath.Join(fx.media, "locked"))
	if err := os.Chmod(filepath.Join(fx.media, "locked"), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(fx.media, "locked"), 0o700) })
	before := snapshot(t, fx.base)
	time.Sleep(10 * time.Millisecond) // a write would move a time stamp past the snapshot
	for _, rel := range []string{"recordings", "full", "foreign", "locked", "missing", "films", "../config"} {
		f := Folder{Root: fx.media, Rel: rel}
		r := Inspect(f, fx.env)
		_ = StateOf(f, r)
		_, _, _ = Space(f, fx.env)
	}
	if after := snapshot(t, fx.base); !slices.Equal(before, after) {
		t.Errorf("a check wrote:\nbefore %v\nafter  %v", before, after)
	}
}

// The two warnings: writable for group or others, and the file system of config or cache.
func TestInspectWarnings(t *testing.T) {
	t.Parallel()
	fx := newFixture(t)
	f := Folder{Root: fx.media, Rel: "recordings"}
	if r := Inspect(f, fx.env); !slices.Equal(r.Warnings, []Warning{WarnSameFilesystem}) {
		t.Errorf("warnings %v, want same_filesystem (one temporary folder)", r.Warnings)
	}
	if err := os.Chmod(fx.recordings, 0o770); err != nil {
		t.Fatal(err)
	}
	r := Inspect(f, fx.env)
	if !slices.Equal(r.Warnings, []Warning{WarnSharedWritable, WarnSameFilesystem}) || !r.Accepts() {
		t.Errorf("warnings %v, failed %v; a warning must not stop the folder", r.Warnings, r.Failed())
	}
	env := fx.env
	env.ConfigDir, env.CacheDir = "", ""
	if r := Inspect(f, env); slices.Contains(r.Warnings, WarnSameFilesystem) {
		t.Errorf("same_filesystem without config and cache: %v", r.Warnings)
	}
}

// Related is the library side of check 3: equal, inside, above, and through a symlink.
func TestRelated(t *testing.T) {
	t.Parallel()
	fx := newFixture(t)
	if err := os.Symlink(fx.recordings, filepath.Join(fx.base, "rec")); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{fx.recordings, fx.recordings, true},
		{filepath.Join(fx.recordings, "x"), fx.recordings, true},
		{fx.media, fx.recordings, true},
		{filepath.Join(fx.base, "rec", "y"), fx.recordings, true},
		{filepath.Join(fx.media, "films"), fx.recordings, false},
		{fx.recordings + "2", fx.recordings, false},
		{"relative", fx.recordings, false},
	} {
		if got := Related(tc.a, tc.b); got != tc.want {
			t.Errorf("Related(%s, %s) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

// openFolder opens only the folder the check saw (security review S-N1): swapped since the lstat
// for a symlink to another folder of the root, or for another real folder, it answers
// paths.ErrChanged and leaves nothing open.
func TestOpenFolderRefusesASwappedFolder(t *testing.T) {
	t.Parallel()
	fx := newFixture(t)
	f := Folder{Root: fx.media, Rel: "recordings"}
	seen, err := os.Lstat(fx.recordings)
	if err != nil {
		t.Fatal(err)
	}
	if dir, err := openFolder(f, fx.env, seen); err != nil {
		t.Fatalf("the folder as seen: %v", err)
	} else {
		_ = dir.Close()
	}
	mkdir(t, filepath.Join(fx.media, "other"))
	if err := os.Rename(fx.recordings, filepath.Join(fx.media, "old")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("other", fx.recordings); err != nil {
		t.Fatal(err)
	}
	if dir, err := openFolder(f, fx.env, seen); !errors.Is(err, paths.ErrChanged) {
		if dir != nil {
			_ = dir.Close()
		}
		t.Errorf("swapped for a symlink: %v, want paths.ErrChanged", err)
	}
	if err := os.Remove(fx.recordings); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(fx.media, "other"), fx.recordings); err != nil {
		t.Fatal(err)
	}
	if dir, err := openFolder(f, fx.env, seen); !errors.Is(err, paths.ErrChanged) {
		if dir != nil {
			_ = dir.Close()
		}
		t.Errorf("swapped for another folder: %v, want paths.ErrChanged", err)
	}
}

// relatedByID connects two paths of one folder by device and inode (security review S-N5): here
// through a symlink, which stands in for a bind mount or another spelling that the lexical
// comparison cannot see. A folder inside, the folder itself and one above it are related; a folder
// beside it and a missing one are not.
func TestRelatedByID(t *testing.T) {
	t.Parallel()
	fx := newFixture(t)
	alias := filepath.Join(fx.base, "alias")
	if err := os.Symlink(fx.recordings, alias); err != nil {
		t.Fatal(err)
	}
	mkdir(t, filepath.Join(fx.recordings, "tv"))
	for _, tc := range []struct {
		child, parent string
		want          bool
	}{
		{filepath.Join(alias, "tv"), fx.recordings, true},
		{filepath.Join(fx.recordings, "tv"), alias, true},
		{alias, fx.recordings, true},
		{filepath.Join(alias, "tv", "missing"), fx.recordings, true},
		{fx.media, alias, false},
		{filepath.Join(fx.media, "films"), alias, false},
		{filepath.Join(alias, "tv"), filepath.Join(fx.base, "missing"), false},
	} {
		if got := relatedByID(tc.child, tc.parent); got != tc.want {
			t.Errorf("relatedByID(%s, %s) = %v, want %v", tc.child, tc.parent, got, tc.want)
		}
	}
}
