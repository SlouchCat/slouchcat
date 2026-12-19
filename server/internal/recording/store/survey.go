package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
)

// Survey is what the comparison of K32-T-19 found in the recording folder. It only reads.
type Survey struct {
	// Recordings are the folders accounts/<account key>/<recording key> by their path, with the
	// size of their file (whole packets; -1 without a regular file aufnahme.ts) and the bytes of
	// every regular file in them (for a folder the database does not know).
	Recordings map[string]Found
	// Unknown counts the entries the server did not create, each where it was found (a folder counts
	// once), and their bytes: entries beside the marker and accounts, entries in accounts and in an
	// account folder that are no folder with the form of a key. The entries in a recording folder are
	// counted with the folder (Found).
	Unknown      int
	UnknownBytes int64
}

// Found is one recording folder of a Survey: the size of its file, the bytes of every regular file
// in it (only for a folder outside known, SurveyFolderKnowing), and its entries but its file and its
// index with their bytes. Unreadable: the folder could not be read; nothing else of it is known.
type Found struct {
	Size         int64
	Bytes        int64
	Unknown      int
	UnknownBytes int64
	Unreadable   bool
}

// SurveyFolder is SurveyFolderKnowing with the bytes of every recording folder.
func SurveyFolder(f Folder, env Env) (Survey, error) {
	return SurveyFolderKnowing(context.Background(), f, env, nil)
}

// SurveyFolderKnowing reads the recording folder f (the state ok, the marker of the setting and the
// running mode, as for every write) and lists the recording folders and the unknown entries. The
// bytes of all files of a recording folder are summed only for one that known does not hold (H-5).
// A folder that cannot be read is counted and the survey goes on. It deletes and writes nothing and
// follows no symlink. It stops with the error of ctx before each account folder, so a hanging folder
// does not hold the shutdown past its deadline (rest 8 of the review of package 4c).
func SurveyFolderKnowing(ctx context.Context, f Folder, env Env, known map[string]bool) (Survey, error) {
	dir, err := openMarked(f, env)
	if err != nil {
		return Survey{}, err
	}
	defer dir.Close()
	out := Survey{Recordings: map[string]Found{}}
	tree := dir.FS()
	unknown := func(name string, d fs.DirEntry) {
		out.Unknown++
		out.UnknownBytes += bytesOf(tree, name, d)
	}
	top, err := fs.ReadDir(tree, ".")
	if err != nil {
		return Survey{}, fmt.Errorf("recording store: read the folder: %w", errClassOnly(err))
	}
	for _, e := range top {
		switch {
		case e.Name() == MarkerName:
		case e.Name() == AccountsDir && e.IsDir():
		default:
			unknown(e.Name(), e)
		}
	}
	accounts, err := readDirs(tree, AccountsDir, unknown)
	if err != nil {
		return Survey{}, err
	}
	for _, a := range accounts {
		if err := ctx.Err(); err != nil {
			return Survey{}, err
		}
		recs, err := readDirs(tree, a, unknown)
		if err != nil {
			out.Unknown++ // an account folder that cannot be read counts once (H-5)
			continue
		}
		for _, r := range recs {
			found := Found{Size: -1}
			entries, err := fs.ReadDir(tree, r)
			if err != nil {
				out.Recordings[r] = Found{Size: -1, Unreadable: true}
				continue
			}
			for _, e := range entries {
				name := path.Join(r, e.Name())
				switch {
				case e.Name() == FileName && e.Type().IsRegular():
					if fi, err := e.Info(); err == nil {
						found.Size = fi.Size() - fi.Size()%PacketSize
					}
				case e.Name() == IndexName && e.Type().IsRegular():
				default:
					found.Unknown++
					found.UnknownBytes += bytesOf(tree, name, e)
				}
			}
			if !known[r] {
				found.Bytes = bytesBelow(tree, r)
			}
			out.Recordings[r] = found
		}
	}
	return out, nil
}

// readDirs lists the folders with the form of a key in the folder rel of tree; every other entry is
// unknown. A missing folder has none.
func readDirs(tree fs.FS, rel string, unknown func(string, fs.DirEntry)) ([]string, error) {
	entries, err := fs.ReadDir(tree, rel)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("recording store: read a folder: %w", errClassOnly(err))
	}
	var out []string
	for _, e := range entries {
		name := path.Join(rel, e.Name())
		if e.IsDir() && ValidKey(e.Name()) {
			out = append(out, name)
			continue
		}
		unknown(name, e)
	}
	return out, nil
}

// bytesOf is the size of the entry d at rel: a regular file its size, a real folder the regular
// files below it, anything else (a symlink, a device) nothing.
func bytesOf(tree fs.FS, rel string, d fs.DirEntry) int64 {
	switch {
	case d.Type().IsRegular():
		if fi, err := d.Info(); err == nil {
			return fi.Size()
		}
	case d.IsDir():
		return bytesBelow(tree, rel)
	}
	return 0
}

// bytesBelow sums the regular files below the real folder rel (the caller saw it by lstat); it
// follows no symlink inside it (fs.WalkDir) and skips what it cannot read.
func bytesBelow(tree fs.FS, rel string) int64 {
	var n int64
	_ = fs.WalkDir(tree, rel, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // what cannot be read is not counted
		}
		if d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}
