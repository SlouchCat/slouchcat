//go:build !linux

package dvr

import "os"

// datasync writes the data of f to the disk (fsync where fdatasync is missing).
func datasync(f *os.File) error { return f.Sync() }
