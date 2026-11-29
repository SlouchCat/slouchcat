package mpegts

// confirmSyncs is how many sync bytes 188 bytes apart confirm a packet boundary (streaming 2.7
// point 1: three times).
const confirmSyncs = 3

// Aligner finds packet boundaries in a byte stream of arbitrary chunks (streaming 2.7 point 1):
// a boundary counts once three sync bytes 188 bytes apart confirm it; a lost sync byte drops the
// lock, and the search starts again. Bytes outside packets and half packets are dropped. It
// holds less than three packets between calls. Not safe for concurrent use.
type Aligner struct {
	buf    []byte
	locked bool

	// Resyncs counts how often the lock was lost after it was found.
	Resyncs int64
	// Dropped counts the bytes that were not part of a packet.
	Dropped int64
}

// Align appends to dst the whole packets found in data (after what an earlier call kept) and
// returns dst. A packet passes once the sync byte of the packet after it confirms its end, so
// a half packet is never passed; the last packet waits for the next call or Flush.
func (a *Aligner) Align(dst, data []byte) []byte {
	work := data
	if len(a.buf) > 0 {
		work = append(a.buf, data...)
	}
	i := 0
	for {
		if a.locked {
			if len(work)-i < 2*PacketSize {
				break
			}
			if work[i] == SyncByte && work[i+PacketSize] == SyncByte {
				dst = append(dst, work[i:i+PacketSize]...)
				i += PacketSize
				continue
			}
			a.locked = false
			a.Resyncs++
		}
		j, ok := findSync(work, i)
		a.Dropped += int64(j - i)
		i = j
		if !ok {
			break
		}
		a.locked = true
	}
	a.buf = append(a.buf[:0], work[i:]...)
	return dst
}

// Flush appends the packet the aligner still holds, if it is whole and in lock (end of the
// stream), and drops the rest.
func (a *Aligner) Flush(dst []byte) []byte {
	if a.locked && len(a.buf) >= PacketSize && a.buf[0] == SyncByte {
		dst = append(dst, a.buf[:PacketSize]...)
		a.buf = a.buf[PacketSize:]
	}
	a.Reset()
	return dst
}

// Reset drops what the aligner holds (a new connection) and its lock.
func (a *Aligner) Reset() {
	a.Dropped += int64(len(a.buf))
	a.buf = a.buf[:0]
	a.locked = false
}

// findSync returns the first position at or after from where confirmSyncs sync bytes follow
// 188 bytes apart (ok), or the first position whose candidate the data cannot refute yet (not
// ok; the caller keeps the bytes from there).
func findSync(b []byte, from int) (int, bool) {
	for j := from; j < len(b); j++ {
		if b[j] != SyncByte {
			continue
		}
		confirmed := true
		for k := 1; k < confirmSyncs; k++ {
			p := j + k*PacketSize
			if p >= len(b) {
				return j, false
			}
			if b[p] != SyncByte {
				confirmed = false
				break
			}
		}
		if confirmed {
			return j, true
		}
	}
	return len(b), false
}
