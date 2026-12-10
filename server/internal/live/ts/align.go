package ts

import "errors"

// Alignment limits.
const (
	// lockSyncs is how many sync bytes in a row, each PacketSize apart, the aligner needs to lock on
	// the packet grid (concept 31 section 5.3: «dreimal 0x47 im 188er-Raster»).
	lockSyncs = 3
	// lockSearchMax bounds the bytes a connection may deliver before its first lock. A source that
	// answers with HTML or JSON never locks and is given up after this much (K31-S-03).
	lockSearchMax = 64 << 10
	// alignCarry is the most the aligner keeps between two writes: less than the bytes one lock
	// attempt looks at.
	alignCarry = lockSyncs*PacketSize - 1
)

// ErrNotMPEGTS is the error of a connection whose first lockSearchMax bytes hold no packet grid.
var ErrNotMPEGTS = errors.New("source does not send MPEG-TS")

// Aligner cuts a byte stream into transport packets. It locks on the grid only where lockSyncs sync
// bytes follow each other at PacketSize distance, drops bytes outside the grid and locks again after
// a lost sync. Use one Aligner per connection.
type Aligner struct {
	carry    [alignCarry]byte
	n        int // bytes in carry
	locked   bool
	ever     bool // locked at least once on this connection
	searched int  // bytes dropped before the first lock
	dropped  int  // bytes dropped outside the grid, in total
	scratch  []byte
}

// Locked reports whether the aligner has locked at least once on this connection.
func (a *Aligner) Locked() bool { return a.ever }

// Dropped returns how many bytes the aligner dropped outside the packet grid.
func (a *Aligner) Dropped() int { return a.dropped }

// Feed cuts p (with the bytes carried from earlier calls) into packets and calls emit for each.
// The slice emit gets is valid only during the call. Feed returns ErrNotMPEGTS once more than
// lockSearchMax bytes went by without a first lock.
func (a *Aligner) Feed(p []byte, emit func(pkt []byte)) error {
	d := p
	if a.n > 0 {
		a.scratch = append(append(a.scratch[:0], a.carry[:a.n]...), p...)
		d = a.scratch
		a.n = 0
	}
	i := 0
	for {
		if a.locked {
			if len(d)-i < PacketSize {
				break
			}
			if d[i] == SyncByte {
				emit(d[i : i+PacketSize])
				i += PacketSize
				continue
			}
			a.locked = false
		}
		j, ok := lockAt(d, i)
		a.drop(j - i)
		i = j
		if !ok {
			break
		}
		a.locked, a.ever = true, true
	}
	rest := d[i:]
	if len(rest) > alignCarry {
		// Unlocked and searching: only the tail can still start a lock.
		a.drop(len(rest) - alignCarry)
		rest = rest[len(rest)-alignCarry:]
	}
	a.n = copy(a.carry[:], rest)
	if !a.ever && a.searched > lockSearchMax {
		return ErrNotMPEGTS
	}
	return nil
}

func (a *Aligner) drop(n int) {
	a.dropped += n
	if !a.ever {
		a.searched += n
	}
}

// lockAt returns the first offset from i where lockSyncs sync bytes sit PacketSize apart, with
// true; or, with false, the offset from which a later call must search again (bytes before it can
// never start a lock).
func lockAt(d []byte, i int) (int, bool) {
	span := (lockSyncs-1)*PacketSize + 1
	for ; len(d)-i >= span; i++ {
		ok := true
		for k := range lockSyncs {
			if d[i+k*PacketSize] != SyncByte {
				ok = false
				break
			}
		}
		if ok {
			return i, true
		}
	}
	return i, false
}
