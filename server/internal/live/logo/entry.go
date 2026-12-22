package logo

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Logos of the entries of the channel lists (concept 34, section 4.2), which the administration shows
// before the choice. They lie in a folder of their own with an upper limit, one file per logo address,
// named by its SHA-256, so entries with one logo share the file and a new address is a new file.
// Nothing about them is in the database.

// entriesDir is the folder of the entry logos, relative to the cache directory.
var entriesDir = filepath.Join("images", "live-entries")

// staleTemp is the age at which a temporary file is a leftover of a server that stopped.
const staleTemp = time.Hour

// EntryFile is the logo of the logo address, relative to the cache directory (open it through package
// paths).
func EntryFile(address string) string {
	sum := sha256.Sum256([]byte(address))
	return filepath.Join(entriesDir, hex.EncodeToString(sum[:])+".webp")
}

// StoreEntry checks src, encodes it anew like the logo of a channel as the file of the logo address and
// returns the size of the file.
func StoreEntry(ctx context.Context, r Recoder, cacheDir, address string, src []byte) (int64, error) {
	if cacheDir == "" {
		return 0, errors.New("logo: no cache directory")
	}
	final := filepath.Join(cacheDir, EntryFile(address))
	if err := encode(ctx, r, final, src); err != nil {
		return 0, err
	}
	st, err := os.Stat(final)
	if err != nil {
		return 0, fmt.Errorf("logo: stat: %w", err)
	}
	return st.Size(), nil
}

// TrimEntries brings the folder of the entry logos below limit bytes: when it holds more, the oldest
// files go until a tenth of the limit is free. It returns the bytes left.
func TrimEntries(cacheDir string, limit int64) (int64, error) {
	dir := filepath.Join(cacheDir, entriesDir)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("logo: read folder: %w", err)
	}
	type file struct {
		name string
		size int64
		at   time.Time
	}
	var files []file
	var total int64
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue // gone meanwhile, or nothing of this package
		}
		if strings.HasSuffix(e.Name(), ".tmp") {
			if time.Since(info.ModTime()) > staleTemp {
				_ = os.Remove(filepath.Join(dir, e.Name()))
			}
			continue
		}
		files = append(files, file{name: e.Name(), size: info.Size(), at: info.ModTime()})
		total += info.Size()
	}
	if total <= limit {
		return total, nil
	}
	slices.SortFunc(files, func(a, b file) int { return cmp.Or(a.at.Compare(b.at), cmp.Compare(a.name, b.name)) })
	for _, f := range files {
		if total <= limit-limit/10 {
			break
		}
		if err := os.Remove(filepath.Join(dir, f.name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return total, fmt.Errorf("logo: remove: %w", err)
		}
		total -= f.size
	}
	return total, nil
}
