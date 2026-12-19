//go:build !linux

package paths

import "os"

// unlinkIn deletes the entry name of dir. Without unlinkat of a fixed kind the kind seen by the
// lstat of the caller is not held to the delete on this platform; the server runs on Linux.
func unlinkIn(dir *os.Root, name string, _ bool) error { return dir.Remove(name) }
