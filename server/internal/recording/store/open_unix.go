//go:build unix

package store

import (
	"os"
	"syscall"
)

// markerOpenFlags open the marker for reading without blocking on a FIFO, and with O_NOFOLLOW. An
// os.Root may still resolve a symlink that stays inside it; readMarker refuses that by comparing the
// opened file with the lstat of the entry.
const markerOpenFlags = os.O_RDONLY | syscall.O_NONBLOCK | syscall.O_NOFOLLOW
