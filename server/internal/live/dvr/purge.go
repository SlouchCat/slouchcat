package dvr

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// The purge of deleted recordings (07 10.1 step 4, 10.5 steps 3 and 4; 11 7, 8.2): for every row
// in deleting, file by file through paths (the .ts and .idx of each part, then the empty folder of
// the recording), each only after the location checked its marker, file system and mount
// (Space.OpenRoot), then the row with its parts and gaps. A part whose location is missing stays
// with its row until the location is back. Every step may run again (a file already gone counts as
// removed), so a crash leaves rows in deleting that the next run finishes (AK-L-141). In sandbox
// mode a location outside the cache is never touched: the run ends with model.ErrSandbox
// «übersprungen» and the rows stay deleting (R13-1, interpretation Z-2).

// purgeBatch bounds one run.
const purgeBatch = 200

// Purge removes the files and rows of the recordings in deleting; it answers how many rows went.
func (s *Service) Purge(ctx context.Context) (int, error) {
	ids, err := s.read.DvpDeleting(ctx, purgeBatch)
	if err != nil {
		return 0, fmt.Errorf("list deleted live recordings: %w", err)
	}
	done, sandboxed := 0, false
	var errs []error
	for _, id := range ids {
		if s.o.Recorder != nil && s.o.Recorder.Running(id) {
			continue
		}
		ok, sb, err := s.purgeOne(ctx, id)
		sandboxed = sandboxed || sb
		if err != nil {
			errs = append(errs, err)
		}
		if ok {
			done++
		}
	}
	if err := errors.Join(errs...); err != nil {
		return done, err
	}
	if sandboxed {
		return done, fmt.Errorf("live recording purge outside the cache: %w", model.ErrSandbox)
	}
	return done, nil
}

// purgeOne removes the files of one recording and then its row. ok: the row went; sandboxed: a
// part lies at a location sandbox mode does not open.
func (s *Service) purgeOne(ctx context.Context, id string) (ok, sandboxed bool, err error) {
	parts, err := s.read.DvpPartRows(ctx, id)
	if err != nil {
		return false, false, fmt.Errorf("list parts of a deleted live recording: %w", err)
	}
	places := map[int64]Place{}
	for _, p := range parts {
		place, known := places[p.StorageID]
		if !known {
			pl, perr := s.o.Space.Lookup(p.StorageID)
			if perr == nil {
				perr = s.openable(pl)
			}
			if perr != nil {
				// The location is missing (the part waits for it) or, in sandbox mode, not opened
				// for this run (storage answers Lookup and OpenRoot with model.ErrSandbox).
				return false, s.sandboxRefused(perr), nil
			}
			places[p.StorageID], place = pl, pl
		}
		if p.State == PartMissing {
			continue
		}
		for _, rel := range []string{PartPath(id, int(p.Seq)), IndexPath(id, int(p.Seq))} {
			if err := paths.Remove(place.Root, rel); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return false, false, fmt.Errorf("remove %s of a deleted live recording: %w", rel, err)
			}
		}
	}
	for _, place := range places {
		if err := paths.RemoveEmptyDir(place.Root, id); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false, false, fmt.Errorf("remove the folder of a deleted live recording: %w", err)
		}
	}
	// The files went by their paths: the locations are checked once more before the row goes, so
	// a share that went away meanwhile (an empty mount point answers «not there» for every file)
	// keeps the row in deleting for the next run instead of leaving its files behind (N-6).
	for _, place := range places {
		if err := s.openable(place); err != nil {
			return false, s.sandboxRefused(err), nil
		}
	}
	n, err := s.write.DvpPurgeRow(ctx, id)
	if err != nil {
		return false, false, fmt.Errorf("delete live recording row: %w", err)
	}
	return n == 1, false, nil
}

// openable checks marker, file system and mount of a location (Space.OpenRoot).
func (s *Service) openable(p Place) error {
	root, err := s.o.Space.OpenRoot(p)
	if err != nil {
		return err
	}
	return root.Close()
}

// sandboxRefused reports whether a location error is the refusal of sandbox mode (model.ErrSandbox
// from Lookup or OpenRoot, or any missing location while the sandbox is on, Z-2).
func (s *Service) sandboxRefused(err error) bool {
	return errors.Is(err, model.ErrSandbox) || (s.o.Sandbox && errors.Is(err, ErrStorageMissing))
}
