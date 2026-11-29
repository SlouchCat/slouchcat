//go:build !linux

package hub

// allocRing falls back to the Go heap where anonymous mappings are not available (the server
// runs on Linux; this keeps the package building elsewhere).
func allocRing(n int) ([]byte, error) { return make([]byte, n), nil }

func freeRing([]byte) {}
