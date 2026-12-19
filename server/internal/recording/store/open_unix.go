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

// fileOpenFlags open the file or the index of a recording for appending (and reading back on a
// resume), created with mode 0600 when missing, never through a symlink and without blocking on a
// FIFO; fileReadFlags open them for reading only. OpenRecording and ReadRecording refuse anything
// but the regular file the lstat saw.
const (
	fileOpenFlags = os.O_RDWR | os.O_CREATE | os.O_APPEND | syscall.O_NONBLOCK | syscall.O_NOFOLLOW
	fileReadFlags = os.O_RDONLY | syscall.O_NONBLOCK | syscall.O_NOFOLLOW
)
