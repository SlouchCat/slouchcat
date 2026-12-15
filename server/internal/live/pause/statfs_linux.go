//go:build linux

package pause

import (
	"fmt"
	"math"
	"os"

	"golang.org/x/sys/unix"
)

// freeBytes returns the bytes of the file system of dir that the server may still use (statfs
// f_bavail × f_bsize), read through the folder's own descriptor.
func freeBytes(dir *os.Root) (int64, error) {
	f, err := dir.Open(".")
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var st unix.Statfs_t
	if err := unix.Fstatfs(int(f.Fd()), &st); err != nil {
		return 0, fmt.Errorf("fstatfs: %w", err)
	}
	bsize := uint64(st.Bsize) //nolint:gosec // G115: a block size is positive
	if bsize != 0 && st.Bavail > math.MaxInt64/bsize {
		return math.MaxInt64, nil
	}
	return int64(st.Bavail * bsize), nil //nolint:gosec // G115: checked against MaxInt64 above
}
