//go:build !linux

package paths

import "errors"

// SpaceAt is unknown on platforms without Linux statfs; Slouchcat runs on Linux.
func SpaceAt(Root, string) (free, total int64, err error) {
	return 0, 0, errors.New("free space unknown on this platform")
}
