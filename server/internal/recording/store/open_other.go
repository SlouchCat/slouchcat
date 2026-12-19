//go:build !unix

package store

import "os"

// markerOpenFlags: a platform without FIFOs and O_NOFOLLOW opens the marker for reading only; the
// lstat before and the comparison after the open still refuse anything but the regular file seen.
const markerOpenFlags = os.O_RDONLY
