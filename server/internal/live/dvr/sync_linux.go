//go:build linux

package dvr

import (
	"os"
	"syscall"
)

// datasync writes the data of f to the disk without metadata that is not needed (11 5.3).
func datasync(f *os.File) error { return syscall.Fdatasync(int(f.Fd())) }
