//go:build !(linux && amd64)

package contain

import (
	"errors"
	"os"
)

// Supported reports whether this build can contain ffmpeg. Only linux/amd64 can (Landlock and the
// seccomp allow list); everywhere else live ffmpeg does not start.
const Supported = false

// Run is the launcher subcommand. On this platform it always aborts with part platform.
func Run(_ []string) int {
	_, _ = os.Stderr.WriteString(abortMessage(PartPlatform, errors.New("containment needs linux/amd64")))
	return ExitAbort
}
