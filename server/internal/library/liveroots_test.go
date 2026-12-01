package library

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestLibraryRefusesLiveRecordingRoots pins down the library part of AK-L-148: a location
// «Aufnahmen» of live TV is no library root, neither itself, nor a folder below it, nor one that
// holds it, also not under a symlink, and neither on create, add nor move. A folder beside it
// passes.
func TestLibraryRefusesLiveRecordingRoots(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rec, readOnly := filepath.Join(base, "recordings"), filepath.Join(base, "old-recordings")
	for _, d := range []string{filepath.Join(rec, "01JD0000000000000000000000"), readOnly} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(rec, link); err != nil {
		t.Fatal(err)
	}
	calls := 0
	WithLiveRecordingRoots(func(context.Context) ([]string, error) {
		calls++
		return []string{rec, readOnly}, nil
	})(e.svc)

	for name, dir := range map[string]string{
		"the location":          rec,
		"a read only location":  readOnly,
		"a folder below it":     filepath.Join(rec, "01JD0000000000000000000000"),
		"the folder that holds": base,
		"a symlink to it":       link,
	} {
		_, err := e.svc.Create(e.ctx, testRequest("Filme", dir))
		if !hasFieldError(err, "roots[0].path", "library_path_invalid") {
			t.Errorf("create on %s: err = %v, want roots[0].path library_path_invalid", name, err)
		}
		if err := e.svc.ValidateRoots(e.ctx, model.LibraryVideo, rootReq(dir, model.RootMovie), "library.roots"); !hasFieldError(err, "library.roots[0].path", "library_path_invalid") {
			t.Errorf("wizard check of %s: err = %v, want library_path_invalid", name, err)
		}
	}
	if calls == 0 {
		t.Fatal("the hook was never asked")
	}

	beside := tree(t, firstFolder)
	lib := e.create(beside)
	if _, err := e.svc.AddRoots(e.ctx, lib.ID, rootReq(rec, model.RootMovie)); !hasFieldError(err, "roots[0].path", "library_path_invalid") {
		t.Errorf("add the location: err = %v, want roots[0].path library_path_invalid", err)
	}
	if _, err := e.svc.UpdateRoot(e.ctx, lib.ID, rootIDOf(t, e, lib.ID, beside), model.LibraryRootUpdate{Path: &rec}); !hasFieldError(err, "path", "library_path_invalid") {
		t.Errorf("move a root to the location: err = %v, want path library_path_invalid", err)
	}
	if n := e.count(`SELECT count(*) FROM library_roots`); n != 1 {
		t.Fatalf("library roots = %d, want only the one beside", n)
	}
}

// TestLibraryLiveRecordingRootsUnreadable: a hook that cannot answer refuses the folder with its
// error instead of letting it in.
func TestLibraryLiveRecordingRootsUnreadable(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	broken := errors.New("database closed")
	WithLiveRecordingRoots(func(context.Context) ([]string, error) { return nil, broken })(e.svc)
	if _, err := e.svc.Create(e.ctx, testRequest("Filme", tree(t, firstFolder))); !errors.Is(err, broken) {
		t.Fatalf("create: err = %v, want the error of the hook", err)
	}
}
