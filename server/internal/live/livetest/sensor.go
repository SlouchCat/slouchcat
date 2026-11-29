//go:build livetest

package livetest

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sync"
	"syscall"

	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// ErrForbiddenTarget is the dial error of a connection the Sensor stopped.
var ErrForbiddenTarget = errors.New("livetest: forbidden target")

// ControlFunc is the signature of net.Dialer.Control.
type ControlFunc func(network, address string, c syscall.RawConn) error

// Attempt is one connection the Sensor stopped.
type Attempt struct {
	Network string
	Address string
}

// Sensor is the target sensor (test plan 2.1): it sits in the dialer of the test build, sees the
// resolved address of every connection before it is made and records each attempt at a
// forbidden target, without connecting. So a test proves "no connection to 10.0.0.1" also for
// addresses the CI machine cannot reach or bind.
type Sensor struct {
	forbidden func(netip.AddrPort) bool
	mu        sync.Mutex
	attempts  []Attempt
}

// NewSensor returns a sensor; forbidden decides which targets it stops (nil: ForbiddenExceptLoopback).
func NewSensor(forbidden func(netip.AddrPort) bool) *Sensor {
	if forbidden == nil {
		forbidden = ForbiddenExceptLoopback
	}
	return &Sensor{forbidden: forbidden}
}

// ForbiddenExceptLoopback is the rule of the test build: every local address of
// netguard.Local is forbidden except loopback, where the simulator runs.
func ForbiddenExceptLoopback(ap netip.AddrPort) bool {
	a := ap.Addr().Unmap()
	return netguard.Local(a) && !a.IsLoopback()
}

// Control wraps next (may be nil): a forbidden target is recorded and refused with
// ErrForbiddenTarget, everything else goes on to next.
func (s *Sensor) Control(next ControlFunc) ControlFunc {
	return func(network, address string, c syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil || s.forbidden(ap) {
			s.mu.Lock()
			s.attempts = append(s.attempts, Attempt{Network: network, Address: address})
			s.mu.Unlock()
			return fmt.Errorf("%w: %s", ErrForbiddenTarget, address)
		}
		if next != nil {
			return next(network, address, c)
		}
		return nil
	}
}

// Dialer returns a dialer with the sensor as its Control.
func (s *Sensor) Dialer() *net.Dialer { return &net.Dialer{Control: s.Control(nil)} }

// Count is the number of stopped attempts.
func (s *Sensor) Count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.attempts)
}

// Attempts returns the stopped attempts, oldest first.
func (s *Sensor) Attempts() []Attempt {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.attempts)
}

// Reset forgets the attempts.
func (s *Sensor) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.attempts = nil
}
