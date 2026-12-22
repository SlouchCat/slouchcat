//go:build linux

package paths

import (
	"fmt"
	"math"

	"golang.org/x/sys/unix"
)

// SpaceAt returns the bytes of the file system of the directory rel below root that the server may
// still use (statfs f_bavail × f_bsize) and its size (f_blocks × f_bsize), read through the
// directory's own descriptor. It writes nothing.
func SpaceAt(root Root, rel string) (free, total int64, err error) {
	dir, err := openDir(root, rel)
	if err != nil {
		return 0, 0, err
	}
	defer dir.Close()
	var st unix.Statfs_t
	if err := unix.Fstatfs(int(dir.Fd()), &st); err != nil {
		return 0, 0, fmt.Errorf("fstatfs %s: %w", rel, err)
	}
	bsize := uint64(st.Bsize) //nolint:gosec // G115: a block size is positive
	return bytesOf(st.Bavail, bsize), bytesOf(st.Blocks, bsize), nil
}

// bytesOf is blocks × bsize, capped at MaxInt64.
func bytesOf(blocks, bsize uint64) int64 {
	if bsize != 0 && blocks > math.MaxInt64/bsize {
		return math.MaxInt64
	}
	return int64(blocks * bsize) //nolint:gosec // G115: checked against MaxInt64 above
}
