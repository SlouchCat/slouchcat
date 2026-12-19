package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// sweepFixture is a folder of the running mode (production) with one account and one recording
// with its two files.
type sweepFixture struct {
	fixture
	f        Folder
	env      Env
	acct     string
	rec      string
	recDir   string
	acctDir  string
	recPath  string
	markerOf []byte
}

func newSweepFixture(t *testing.T) sweepFixture {
	t.Helper()
	fx := newFixture(t)
	f := Folder{Root: fx.media, Rel: "recordings"}
	m, err := CreateMarker(f, fx.env, mustKey(t), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	env := fx.env
	env.Store = m.Store
	sf := sweepFixture{fixture: fx, f: f, env: env, acct: mustKey(t), rec: mustKey(t)}
	a, err := OpenAccount(f, env, sf.acct)
	if err != nil {
		t.Fatal(err)
	}
	r, _, err := a.OpenRecording(sf.rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Write(bytes.Repeat([]byte{0x47}, PacketSize)); err != nil {
		t.Fatal(err)
	}
	_ = r.Close()
	_ = a.Close()
	sf.acctDir = filepath.Join(fx.recordings, AccountsDir, sf.acct)
	sf.recDir = filepath.Join(sf.acctDir, sf.rec)
	sf.recPath = RecordingPath(sf.acct, sf.rec)
	sf.markerOf = readFile(t, filepath.Join(fx.recordings, MarkerName))
	return sf
}

func exists(t *testing.T, p string) bool {
	t.Helper()
	_, err := os.Lstat(p)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
}

// RemoveRecording deletes exactly aufnahme.ts and index and then the empty folder; the account
// folder and the marker stay. A second run finds nothing and is no error.
func TestSweeperRemovesExactlyTheTwoFilesAndTheFolder(t *testing.T) {
	t.Parallel()
	sf := newSweepFixture(t)
	if !exists(t, filepath.Join(sf.recDir, FileName)) || !exists(t, filepath.Join(sf.recDir, IndexName)) {
		t.Fatal("the fixture has no file and index")
	}
	got, err := NewSweeper(sf.f, sf.env).RemoveRecording(sf.recPath)
	if err != nil || got.Kept {
		t.Fatalf("RemoveRecording = %+v, %v", got, err)
	}
	if exists(t, sf.recDir) || !exists(t, sf.acctDir) {
		t.Errorf("recording folder there %v, account folder there %v", exists(t, sf.recDir), exists(t, sf.acctDir))
	}
	if !bytes.Equal(sf.markerOf, readFile(t, filepath.Join(sf.recordings, MarkerName))) {
		t.Error("the marker changed")
	}
	if got, err := NewSweeper(sf.f, sf.env).RemoveRecording(sf.recPath); err != nil || got.Kept {
		t.Errorf("again: %+v, %v", got, err)
	}
	got, err = NewSweeper(sf.f, sf.env).RemoveAccount(AccountPath(sf.acct))
	if err != nil || got.Kept || exists(t, sf.acctDir) {
		t.Errorf("RemoveAccount = %+v, %v; folder there %v", got, err, exists(t, sf.acctDir))
	}
}

// A file the server did not create stays with the folder (Kept); so does the target of a symlink
// in the place of the file, which is never followed, and the symlink itself.
func TestSweeperKeepsForeignEntriesAndFollowsNoSymlink(t *testing.T) {
	t.Parallel()
	sf := newSweepFixture(t)
	outside := filepath.Join(sf.base, "outside", "precious")
	if err := os.WriteFile(outside, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(sf.recDir, IndexName)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(sf.recDir, IndexName)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sf.recDir, "notes.txt"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := NewSweeper(sf.f, sf.env).RemoveRecording(sf.recPath)
	if err != nil || !got.Kept {
		t.Fatalf("RemoveRecording = %+v, %v", got, err)
	}
	if exists(t, filepath.Join(sf.recDir, FileName)) {
		t.Error("the file of the recording stayed")
	}
	for _, p := range []string{filepath.Join(sf.recDir, "notes.txt"), filepath.Join(sf.recDir, IndexName), outside} {
		if !exists(t, p) {
			t.Errorf("%s was deleted", p)
		}
	}
	if string(readFile(t, outside)) != "keep" {
		t.Error("the target of the symlink changed")
	}
	if got, err := NewSweeper(sf.f, sf.env).RemoveAccount(AccountPath(sf.acct)); err != nil || !got.Kept || !exists(t, sf.recDir) {
		t.Errorf("RemoveAccount = %+v, %v", got, err)
	}
}

// A symlink in the place of the recording folder or of the account folder is never followed: the
// folder it points at keeps its files.
func TestSweeperFollowsNoSymlinkedFolder(t *testing.T) {
	t.Parallel()
	sf := newSweepFixture(t)
	other := filepath.Join(sf.base, "outside", "other")
	mkdir(t, other)
	for _, n := range []string{FileName, IndexName} {
		if err := os.WriteFile(filepath.Join(other, n), []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(sf.recDir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, sf.recDir); err != nil {
		t.Fatal(err)
	}
	if got, err := NewSweeper(sf.f, sf.env).RemoveRecording(sf.recPath); err != nil || !got.Kept {
		t.Errorf("RemoveRecording = %+v, %v", got, err)
	}
	if got, err := NewSweeper(sf.f, sf.env).RemoveAccount(AccountPath(sf.acct)); err != nil || !got.Kept {
		t.Errorf("RemoveAccount = %+v, %v", got, err)
	}
	for _, n := range []string{FileName, IndexName} {
		if !exists(t, filepath.Join(other, n)) {
			t.Errorf("%s behind the symlink was deleted", n)
		}
	}
	if !exists(t, sf.recDir) {
		t.Error("the symlink was deleted")
	}
}

// Without the folder (not mounted) nothing is deleted and the caller keeps its entry: an error.
// A path that is not of the form of the delete list is refused.
func TestSweeperNeedsTheFolderAndAPathOfTheList(t *testing.T) {
	t.Parallel()
	sf := newSweepFixture(t)
	moved := filepath.Join(sf.base, "moved")
	if err := os.Rename(sf.recordings, moved); err != nil {
		t.Fatal(err)
	}
	if _, err := NewSweeper(sf.f, sf.env).RemoveRecording(sf.recPath); !errors.Is(err, ErrNotUsable) {
		t.Errorf("folder missing: %v, want ErrNotUsable", err)
	}
	if err := os.Rename(moved, sf.recordings); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"", AccountsDir, sf.acct + "/" + sf.rec, AccountsDir + "/" + sf.acct + "/../" + sf.rec,
		AccountsDir + "/" + sf.acct + "/" + sf.rec + "/" + FileName, AccountsDir + "/x/" + sf.rec} {
		if _, err := NewSweeper(sf.f, sf.env).RemoveRecording(rel); !errors.Is(err, ErrBadKey) {
			t.Errorf("RemoveRecording(%q) = %v, want ErrBadKey", rel, err)
		}
	}
	if _, err := NewSweeper(sf.f, sf.env).RemoveAccount(sf.recPath); !errors.Is(err, ErrBadKey) {
		t.Errorf("RemoveAccount of a recording path: %v", err)
	}
	if !exists(t, filepath.Join(sf.recDir, FileName)) {
		t.Error("a refused path deleted the file")
	}
}

// TestSandboxRecordingSweeperKeepsOutOfProduction: the wrong counterpart of the class marked. A
// sweeper in sandbox mode on the folder of production (the marker of the store id, mode production),
// a sweeper of another store, and one on a folder whose marker is missing or of the other mode
// delete nothing; the folder and the marker stay byte for byte the same.
func TestSandboxRecordingSweeperKeepsOutOfProduction(t *testing.T) {
	t.Parallel()
	fx, f, env, marker := sandboxOnProduction(t)
	names, err := os.ReadDir(filepath.Join(fx.recordings, AccountsDir))
	if err != nil || len(names) != 1 {
		t.Fatalf("fixture: %v %v", names, err)
	}
	acct := names[0].Name()
	rec := mustKey(t)
	mkdir(t, filepath.Join(fx.recordings, AccountsDir, acct, rec))
	for _, n := range []string{FileName, IndexName} {
		if err := os.WriteFile(filepath.Join(fx.recordings, AccountsDir, acct, rec, n), []byte("prod"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	before := snapshot(t, fx.recordings)
	other := env
	other.Store = mustKey(t)
	for name, e := range map[string]Env{"sandbox on production": env, "another store": other} {
		if _, err := NewSweeper(f, e).RemoveRecording(RecordingPath(acct, rec)); err == nil {
			t.Errorf("%s: RemoveRecording deleted", name)
		}
		if _, err := NewSweeper(f, e).RemoveAccount(AccountPath(acct)); err == nil {
			t.Errorf("%s: RemoveAccount deleted", name)
		}
	}
	if _, err := NewSweeper(f, env).RemoveRecording(RecordingPath(acct, rec)); !errors.Is(err, model.ErrSandbox) {
		t.Errorf("sandbox on production: %v, want ErrSandbox", err)
	}
	if after := snapshot(t, fx.recordings); !slices.Equal(before, after) {
		t.Errorf("the folder of production changed:\nbefore %v\nafter  %v", before, after)
	}
	if !bytes.Equal(marker, readFile(t, filepath.Join(fx.recordings, MarkerName))) {
		t.Error("the marker of production changed")
	}
	// Without its marker the folder is not ok: nothing is deleted.
	if err := os.Rename(filepath.Join(fx.recordings, MarkerName), filepath.Join(fx.base, "marker")); err != nil {
		t.Fatal(err)
	}
	prodEnv := env
	prodEnv.Sandbox = false
	if _, err := NewSweeper(f, prodEnv).RemoveRecording(RecordingPath(acct, rec)); !errors.Is(err, ErrNotUsable) {
		t.Errorf("no marker: %v, want ErrNotUsable", err)
	}
	if !exists(t, filepath.Join(fx.recordings, AccountsDir, acct, rec, FileName)) {
		t.Error("a folder without marker lost the file")
	}
}

// SurveyFolder lists the recording folders with the size of their file and counts every entry the
// server did not create, with its bytes; it changes nothing.
func TestSurveyFolderFindsRecordingsAndUnknownEntries(t *testing.T) {
	t.Parallel()
	sf := newSweepFixture(t)
	write := func(p string, n int) {
		t.Helper()
		if err := os.WriteFile(p, bytes.Repeat([]byte("x"), n), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(sf.recordings, "readme.txt"), 10)                              // beside the marker
	write(filepath.Join(sf.recordings, AccountsDir, "stray"), 20)                      // in accounts
	write(filepath.Join(sf.acctDir, "stray"), 30)                                      // in the account folder
	write(filepath.Join(sf.recDir, "notes"), 40)                                       // in the recording folder
	mkdir(t, filepath.Join(sf.acctDir, "not-a-key"))                                   // a folder without the form of a key
	write(filepath.Join(sf.acctDir, "not-a-key", "inner"), 50)                         // counted with its folder
	if err := os.Symlink(sf.base, filepath.Join(sf.acctDir, mustKey(t))); err != nil { // never followed
		t.Fatal(err)
	}
	before := snapshot(t, sf.recordings)
	got, err := SurveyFolder(sf.f, sf.env)
	if err != nil {
		t.Fatal(err)
	}
	found, ok := got.Recordings[sf.recPath]
	if !ok || len(got.Recordings) != 1 || found.Size != PacketSize {
		t.Errorf("recordings %+v", got.Recordings)
	}
	if got.Unknown != 5 || got.UnknownBytes != 110 || found.Unknown != 1 || found.UnknownBytes != 40 {
		t.Errorf("unknown %d with %d bytes, in the recording %d with %d; want 5 with 110, 1 with 40",
			got.Unknown, got.UnknownBytes, found.Unknown, found.UnknownBytes)
	}
	if after := snapshot(t, sf.recordings); !slices.Equal(before, after) {
		t.Error("the survey changed the folder")
	}
}

// An error of the sweeper names the class of the failure, never the key of the account or of the
// recording (they are part of the path; S-3 of the security review of package 4c).
func TestSweeperErrorsNameNoKey(t *testing.T) {
	t.Parallel()
	sf := newSweepFixture(t)
	noKey := func(what string, err error) {
		t.Helper()
		for _, key := range []string{sf.acct, sf.rec} {
			if err != nil && bytes.Contains([]byte(err.Error()), []byte(key)) {
				t.Errorf("%s names a key: %v", what, err)
			}
		}
	}
	// The class of every error of paths stays, without its text.
	for _, cause := range []error{paths.ErrNotDir, paths.ErrNotRegular, paths.ErrChanged, paths.ErrOutsideRoot, syscall.EACCES} {
		err := errClassOnly(fmt.Errorf("open directory %s/%s: %w", sf.acct, sf.rec, cause))
		if !errors.Is(err, cause) {
			t.Errorf("errClassOnly lost %v: %v", cause, err)
		}
		noKey("errClassOnly", err)
	}
	if err := os.Chmod(sf.acctDir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(sf.acctDir, 0o700) })
	_, err := NewSweeper(sf.f, sf.env).RemoveRecording(sf.recPath)
	if os.Geteuid() == 0 { // root reads a folder of mode 0000 and deletes
		if err != nil {
			t.Errorf("RemoveRecording as root = %v", err)
		}
		return
	}
	if !errors.Is(err, fs.ErrPermission) {
		t.Errorf("RemoveRecording in an unreadable account folder = %v, want a permission error", err)
	}
	noKey("RemoveRecording", err)
	if !exists(t, sf.acctDir) {
		t.Error("the account folder is gone")
	}
}

// An entry swapped for the other kind between the check and the unlinkat of paths (S-1: EISDIR,
// ENOTDIR from the fixed kind) stays as unknown, as a foreign file does; the entry of the delete list
// is done and nothing more is deleted (rest 3 of the review of package 4c). Other errors stay errors.
func TestSweeperKeepsAnEntrySwappedForTheOtherKind(t *testing.T) {
	swapped := func(e syscall.Errno) error {
		return fmt.Errorf("remove x: %w", fmt.Errorf("unlinkat: %w", e))
	}
	for _, e := range []syscall.Errno{syscall.EISDIR, syscall.ENOTDIR} {
		if out, err := fileRemoved(swapped(e), Swept{}); err != nil || !out.Kept {
			t.Errorf("file, %v: %+v, %v; want kept", e, out, err)
		}
		if out, err := dirRemoved(swapped(e), Swept{}); err != nil || !out.Kept {
			t.Errorf("folder, %v: %+v, %v; want kept", e, out, err)
		}
	}
	for _, f := range []func(error, Swept) (Swept, error){fileRemoved, dirRemoved} {
		if _, err := f(swapped(syscall.EIO), Swept{}); !errors.Is(err, syscall.EIO) {
			t.Errorf("EIO: %v, want an error", err)
		}
		if out, err := f(nil, Swept{}); err != nil || out.Kept {
			t.Errorf("deleted: %+v, %v", out, err)
		}
	}
}

// The survey stops before the account folders once its context ends, so a hanging folder does not
// hold the shutdown (rest 8 of the review of package 4c); with a live context it reads them.
func TestSurveyFolderStopsWithItsContext(t *testing.T) {
	t.Parallel()
	sf := newSweepFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := SurveyFolderKnowing(ctx, sf.f, sf.env, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("survey with an ended context: %v, want context.Canceled", err)
	}
	got, err := SurveyFolderKnowing(context.Background(), sf.f, sf.env, nil)
	if _, ok := got.Recordings[sf.recPath]; err != nil || !ok {
		t.Errorf("survey with a live context: %+v, %v", got, err)
	}
}
