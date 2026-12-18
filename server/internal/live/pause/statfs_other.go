//go:build !linux

package pause

import (
	"errors"
	"os"
)

// freeBytes is unknown on platforms without Linux statfs: no pause starts there (ReasonSpace,
// ErrFull). Slouchcat runs on Linux; this keeps the package buildable elsewhere.
func freeBytes(*os.Root) (int64, error) {
	return 0, errors.New("pause: free space unknown on this platform")
}
