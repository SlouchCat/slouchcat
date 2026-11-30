//go:build livetest

package livetest

import (
	"bufio"
	"bytes"
	"container/heap"
	"io"
	"slices"
)

// writeBzip2 compresses b into a bzip2 stream. The Go standard library only decompresses
// bzip2, and the simulator must serve guides in it (09 2.2), so this is a small encoder for test
// files: blocks of 100'000 bytes, the Burrows-Wheeler transform by sorting the rotations, one
// Huffman table (written twice, the format wants two). Slow on large inputs; the simulator uses
// it only for the small guides. compress/bzip2 reads it back in the tests.
func writeBzip2(w io.Writer, b []byte) error {
	bw := &bitWriter{w: bufio.NewWriter(w)}
	for _, c := range []byte("BZh9") {
		bw.bits(8, uint64(c))
	}
	var combined uint32
	for len(b) > 0 {
		n := min(len(b), 100_000)
		crc := bzCRC(b[:n])
		combined = (combined<<1 | combined>>31) ^ crc
		bzBlock(bw, b[:n], crc)
		b = b[n:]
	}
	bw.bits(48, 0x177245385090)
	bw.bits(32, uint64(combined))
	return bw.flush()
}

var bzTable = func() (t [256]uint32) {
	for i := range t {
		c := uint32(i) << 24
		for range 8 {
			if c&0x80000000 != 0 {
				c = c<<1 ^ 0x04C11DB7
			} else {
				c <<= 1
			}
		}
		t[i] = c
	}
	return t
}()

func bzCRC(b []byte) uint32 {
	crc := uint32(0xFFFFFFFF)
	for _, x := range b {
		crc = crc<<8 ^ bzTable[byte(crc>>24)^x]
	}
	return ^crc
}

func bzBlock(bw *bitWriter, block []byte, crc uint32) {
	// Run-length step 1: four equal bytes, then the count of further repeats (0 to 251).
	var data []byte
	for i := 0; i < len(block); {
		c, run := block[i], 1
		for i+run < len(block) && block[i+run] == c && run < 255 {
			run++
		}
		if run >= 4 {
			data = append(data, c, c, c, c, byte(run-4))
		} else {
			for range run {
				data = append(data, c)
			}
		}
		i += run
	}
	// Burrows-Wheeler transform over the rotations of data.
	n := len(data)
	dbl := append(slices.Clone(data), data...)
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}
	slices.SortStableFunc(idx, func(a, b int) int { return bytes.Compare(dbl[a:a+n], dbl[b:b+n]) })
	last := make([]byte, n)
	orig := 0
	for k, i := range idx {
		last[k] = data[(i+n-1)%n]
		if i == 0 {
			orig = k
		}
	}
	// Move to front and run-length step 2 (RUNA = 0, RUNB = 1, value v as v+1, end nInUse+1).
	var inUse [256]bool
	for _, c := range last {
		inUse[c] = true
	}
	var seq []byte
	for c := range 256 {
		if inUse[c] {
			seq = append(seq, byte(c))
		}
	}
	list := slices.Clone(seq)
	var syms []int
	zeros := 0
	flush := func() {
		if zeros == 0 {
			return
		}
		z := zeros - 1
		for {
			syms = append(syms, z&1)
			if z < 2 {
				break
			}
			z = (z - 2) / 2
		}
		zeros = 0
	}
	for _, c := range last {
		j := slices.Index(list, c)
		copy(list[1:j+1], list[:j])
		list[0] = c
		if j == 0 {
			zeros++
			continue
		}
		flush()
		syms = append(syms, j+1)
	}
	flush()
	alpha := len(seq) + 2
	syms = append(syms, alpha-1)
	freq := make([]int, alpha)
	for _, s := range syms {
		freq[s]++
	}
	lens := huffLengths(freq, 17)
	codes := canonical(lens)

	bw.bits(48, 0x314159265359)
	bw.bits(32, uint64(crc))
	bw.bits(1, 0) // not randomised
	bw.bits(24, uint64(orig))
	var used16 uint64
	for i := range 16 {
		if slices.Contains(inUse[i*16:i*16+16], true) {
			used16 |= 1 << (15 - i)
		}
	}
	bw.bits(16, used16)
	for i := range 16 {
		if used16&(1<<(15-i)) == 0 {
			continue
		}
		var m uint64
		for j := range 16 {
			if inUse[i*16+j] {
				m |= 1 << (15 - j)
			}
		}
		bw.bits(16, m)
	}
	bw.bits(3, 2) // two tables, both the same
	selectors := (len(syms) + 49) / 50
	bw.bits(15, uint64(selectors))
	for range selectors {
		bw.bits(1, 0) // table 0, after move to front
	}
	for range 2 {
		cur := lens[0]
		bw.bits(5, uint64(cur))
		for _, l := range lens {
			for cur < l {
				bw.bits(2, 2)
				cur++
			}
			for cur > l {
				bw.bits(2, 3)
				cur--
			}
			bw.bits(1, 0)
		}
	}
	for _, s := range syms {
		bw.bits(uint(lens[s]), uint64(codes[s]))
	}
}

// huffLengths gives every symbol a code length of at most maxLen; like bzip2 it flattens the
// frequencies and tries again when a code gets too long.
func huffLengths(freq []int, maxLen uint8) []uint8 {
	f := make([]int, len(freq))
	for i, v := range freq {
		f[i] = v + 1
	}
	for {
		lens := huffman(f)
		if slices.Max(lens) <= maxLen {
			return lens
		}
		for i := range f {
			f[i] = f[i]/2 + 1
		}
	}
}

type hnode struct {
	w           int
	left, right int // -1 for a leaf
}

type hheap struct {
	nodes []hnode
	ids   []int
}

func (h hheap) Len() int           { return len(h.ids) }
func (h hheap) Less(i, j int) bool { return h.nodes[h.ids[i]].w < h.nodes[h.ids[j]].w }
func (h hheap) Swap(i, j int)      { h.ids[i], h.ids[j] = h.ids[j], h.ids[i] }
func (h *hheap) Push(x any)        { h.ids = append(h.ids, x.(int)) }
func (h *hheap) Pop() any {
	x := h.ids[len(h.ids)-1]
	h.ids = h.ids[:len(h.ids)-1]
	return x
}

func huffman(f []int) []uint8 {
	h := &hheap{}
	for i, w := range f {
		h.nodes = append(h.nodes, hnode{w: w, left: -1, right: -1})
		h.ids = append(h.ids, i)
	}
	heap.Init(h)
	for h.Len() > 1 {
		a, b := heap.Pop(h).(int), heap.Pop(h).(int)
		h.nodes = append(h.nodes, hnode{w: h.nodes[a].w + h.nodes[b].w, left: a, right: b})
		heap.Push(h, len(h.nodes)-1)
	}
	lens := make([]uint8, len(f))
	var walk func(n int, d uint8)
	walk = func(n int, d uint8) {
		if nd := h.nodes[n]; nd.left < 0 {
			lens[n] = max(d, 1)
		} else {
			walk(nd.left, d+1)
			walk(nd.right, d+1)
		}
	}
	walk(h.ids[0], 0)
	return lens
}

// canonical assigns the codes as bzip2 does: by length, then by symbol.
func canonical(lens []uint8) []uint32 {
	codes := make([]uint32, len(lens))
	code := uint32(0)
	for l := slices.Min(lens); l <= slices.Max(lens); l++ {
		for s, sl := range lens {
			if sl == l {
				codes[s] = code
				code++
			}
		}
		code <<= 1
	}
	return codes
}

type bitWriter struct {
	w   *bufio.Writer
	acc uint64
	n   uint
	err error
}

func (b *bitWriter) bits(n uint, v uint64) {
	for n > 0 {
		k := min(n, 32)
		n -= k
		b.acc = b.acc<<k | (v>>n)&(1<<k-1)
		b.n += k
		for b.n >= 8 {
			b.n -= 8
			if err := b.w.WriteByte(byte(b.acc >> b.n & 0xFF)); err != nil && b.err == nil {
				b.err = err
			}
		}
	}
}

func (b *bitWriter) flush() error {
	if b.n > 0 {
		b.bits(8-b.n, 0)
	}
	if err := b.w.Flush(); err != nil {
		return err
	}
	return b.err
}
