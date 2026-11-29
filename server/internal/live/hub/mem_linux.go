//go:build linux

package hub

import "syscall"

// allocRing maps n bytes of anonymous memory outside the Go heap (streaming 3.1): the ring counts
// exactly against the byte budget, and the garbage collector neither scans it nor plans for it.
func allocRing(n int) ([]byte, error) {
	return syscall.Mmap(-1, 0, n, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
}

func freeRing(b []byte) { _ = syscall.Munmap(b) }
