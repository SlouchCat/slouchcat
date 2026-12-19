package library

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Concept 32, K32-S-01 check 3, the library side: a new library folder equal to, inside or above
// the recording folder is refused (also through a symlink), a folder beside it is fine, and
// without a recording folder nothing changes.
func TestValidateNewRootRefusesTheRecordingFolder(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	media := t.TempDir()
	recordings := filepath.Join(media, "recordings")
	for _, d := range []string{filepath.Join(recordings, "accounts"), filepath.Join(media, "Filme")} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(recordings, filepath.Join(media, "aufnahmen")); err != nil {
		t.Fatal(err)
	}
	WithBrowseRoots([]string{media})(e.svc)
	set := true
	WithRecordingFolder(func(context.Context) (string, bool, error) { return recordings, set, nil })(e.svc)

	for _, path := range []string{recordings, filepath.Join(recordings, "accounts"), media, filepath.Join(media, "aufnahmen")} {
		err := e.svc.ValidateNewRoot(e.ctx, path)
		if !errors.Is(err, ErrRecordingFolder) || !errors.Is(err, model.ErrLibraryPathInvalid) {
			t.Errorf("ValidateNewRoot(%q) = %v, want ErrRecordingFolder", path, err)
		}
	}
	if err := e.svc.ValidateNewRoot(e.ctx, filepath.Join(media, "Filme")); err != nil {
		t.Errorf("a folder beside the recording folder = %v, want nil", err)
	}
	set = false
	if err := e.svc.ValidateNewRoot(e.ctx, media); err != nil {
		t.Errorf("without a recording folder = %v, want nil", err)
	}
}
