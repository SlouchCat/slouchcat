//go:build linux

package paths

import (
	"fmt"
	"os"
	"runtime"

	"golang.org/x/sys/unix"
)

// unlinkIn deletes the entry name of dir with one unlinkat on the descriptor of dir and a fixed
// kind: a directory with AT_REMOVEDIR, anything else without. An entry of the other kind put in the
// place of name after the lstat of the caller stays (EISDIR or ENOTDIR); os.Root.Remove would try
// both kinds.
func unlinkIn(dir *os.Root, name string, isDir bool) error {
	d, err := dir.Open(".")
	if err != nil {
		return err
	}
	defer d.Close()
	flags := 0
	if isDir {
		flags = unix.AT_REMOVEDIR
	}
	err = unix.Unlinkat(int(d.Fd()), name, flags)
	runtime.KeepAlive(d)
	if err != nil {
		return fmt.Errorf("unlinkat: %w", err)
	}
	return nil
}
