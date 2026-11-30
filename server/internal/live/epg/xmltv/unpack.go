package xmltv

import (
	"archive/zip"
	"bufio"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"strings"
)

// Formats of Report.Format.
const (
	FormatXML   = "xml"
	FormatGzip  = "gzip"
	FormatZip   = "zip"
	FormatBzip2 = "bzip2"
)

var (
	magicGzip  = []byte{0x1F, 0x8B}
	magicZip   = []byte{0x50, 0x4B, 0x03, 0x04}
	magicBzip2 = []byte{0x42, 0x5A, 0x68}
	magicXZ    = []byte{0xFD, 0x37, 0x7A, 0x58, 0x5A, 0x00}
	magicZstd  = []byte{0x28, 0xB5, 0x2F, 0xFD}
)

// sniff names the format of the first bytes (09 2.2): never the name, Content-Type or
// Content-Encoding. "" with a code is a format that is refused.
func sniff(head []byte) (format, code string) {
	switch {
	case bytes.HasPrefix(head, magicGzip):
		return FormatGzip, ""
	case bytes.HasPrefix(head, magicZip):
		return FormatZip, ""
	case bytes.HasPrefix(head, magicBzip2):
		return FormatBzip2, ""
	case bytes.HasPrefix(head, magicXZ), bytes.HasPrefix(head, magicZstd):
		return "", CodeFormatUnsupported
	case looksLikeXML(head):
		return FormatXML, ""
	}
	return "", CodeFormatUnknown
}

// compressed reports whether head starts like any packed format, the refused ones included.
func compressed(head []byte) bool {
	for _, m := range [][]byte{magicGzip, magicZip, magicBzip2, magicXZ, magicZstd} {
		if bytes.HasPrefix(head, m) {
			return true
		}
	}
	return false
}

// looksLikeXML: an optional byte order mark, then white space or "<".
func looksLikeXML(head []byte) bool {
	switch {
	case bytes.HasPrefix(head, []byte{0xEF, 0xBB, 0xBF}):
		head = head[3:]
	case bytes.HasPrefix(head, []byte{0xFF, 0xFE}), bytes.HasPrefix(head, []byte{0xFE, 0xFF}):
		return true
	}
	if len(head) == 0 {
		return true
	}
	switch head[0] {
	case '<', ' ', '\t', '\r', '\n':
		return true
	}
	return false
}

// open recognises the format and returns the unpacked bytes behind the counters (12 7.2).
func (p *parser) open(src io.ReaderAt, size int64) (io.Reader, error) {
	p.rep.PackedBytes = size
	if size > p.lim.MaxPacked {
		return nil, fail(CodeTooLargePacked)
	}
	if size <= 0 {
		return nil, fail(CodeEmpty)
	}
	head := make([]byte, 8)
	n, err := src.ReadAt(head, 0)
	if n == 0 && err != nil {
		return nil, p.readErr(err, "")
	}
	format, code := sniff(head[:n])
	if code != "" {
		return nil, fail(code)
	}
	p.rep.Format = format
	packed := &ctxReader{ctx: p.ctx, r: io.NewSectionReader(src, 0, size)}
	p.unpacked = &countReader{max: p.lim.MaxUnpacked, code: CodeTooLargeUnpacked}
	if format == FormatXML {
		p.unpacked.r = packed
		return p.unpacked, nil
	}
	if r := max(p.lim.MaxRatio*size, p.lim.RatioFloor); r < p.unpacked.max {
		p.unpacked.max, p.unpacked.code = r, CodeRatio
	}
	var inner io.Reader
	switch format {
	case FormatGzip:
		zr, gerr := gzip.NewReader(bufio.NewReaderSize(packed, 64<<10))
		if gerr != nil {
			return nil, p.readErr(gerr, CodeGzipInvalid)
		}
		inner = &mapReader{r: zr, p: p, code: CodeGzipInvalid}
	case FormatBzip2:
		inner = &mapReader{r: bzip2.NewReader(bufio.NewReaderSize(packed, 64<<10)), p: p, code: CodeBzip2Invalid}
	case FormatZip:
		if p.o.Partial {
			return nil, fail(CodeZipPartial)
		}
		zr, zerr := p.openZip(src, size)
		if zerr != nil {
			return nil, zerr
		}
		inner = &mapReader{r: zr, p: p, code: CodeZipInvalid}
	}
	p.unpacked.r = inner
	// Exactly one layer (12 7.2): unpacked bytes that are packed again end the parse.
	br := bufio.NewReaderSize(p.unpacked, 64<<10)
	if peek, _ := br.Peek(8); compressed(peek) {
		return nil, fail(CodeNestedCompression)
	}
	if p.failed != nil {
		return nil, p.failed
	}
	return br, nil
}

// openZip checks the archive (12 7.2): exactly one entry in the central directory, named *.xml,
// Store or Deflate, not encrypted, and its local header at the start of the file agrees with the
// central directory. The sizes in the archive are never trusted: the entry is read through the
// counters, and archive/zip checks its size and CRC at the end.
func (p *parser) openZip(src io.ReaderAt, size int64) (io.Reader, error) {
	// archive/zip reads the whole central directory before anyone can count it, and it reads
	// headers until one is broken whatever the end record says: a small file of a million
	// entries costs gigabytes. The end record and the single entry are checked here first, and
	// the directory is read through a budget, so opening never reads more than zipDirBudget.
	if err := zipOneEntry(&ctxReaderAt{ctx: p.ctx, r: src}, size); err != nil {
		return nil, p.readErr(err, CodeZipInvalid)
	}
	budget := &budgetReaderAt{r: &ctxReaderAt{ctx: p.ctx, r: src}, left: zipDirBudget}
	zr, err := zip.NewReader(budget, size)
	budget.open()
	if err != nil {
		return nil, p.readErr(err, CodeZipInvalid)
	}
	if len(zr.File) != 1 {
		return nil, fail(CodeZipEntries)
	}
	f := zr.File[0]
	switch {
	case !strings.HasSuffix(strings.ToLower(f.Name), ".xml"):
		return nil, fail(CodeZipName)
	case f.Flags&0x1 != 0:
		return nil, fail(CodeZipEncrypted)
	case f.Method != zip.Store && f.Method != zip.Deflate:
		return nil, fail(CodeZipMethod)
	}
	var lh [30]byte
	if _, err = src.ReadAt(lh[:], 0); err != nil {
		return nil, fail(CodeZipInvalid)
	}
	le := binary.LittleEndian
	flags, method := le.Uint16(lh[6:]), le.Uint16(lh[8:])
	crc, csize, usize := le.Uint32(lh[14:]), le.Uint32(lh[18:]), le.Uint32(lh[22:])
	nameLen, extraLen := int64(le.Uint16(lh[26:])), int64(le.Uint16(lh[28:]))
	name := make([]byte, nameLen)
	if _, err = src.ReadAt(name, 30); err != nil {
		return nil, fail(CodeZipInvalid)
	}
	off, err := f.DataOffset()
	if err != nil {
		return nil, fail(CodeZipInvalid)
	}
	mismatch := string(name) != f.Name || method != f.Method || off != 30+nameLen+extraLen ||
		flags&0x1 != f.Flags&0x1
	if flags&0x8 == 0 {
		// Without a data descriptor the local header carries the sizes; 0xFFFFFFFF is zip64.
		mismatch = mismatch || crc != f.CRC32 ||
			(csize != 0xFFFFFFFF && uint64(csize) != f.CompressedSize64) ||
			(usize != 0xFFFFFFFF && uint64(usize) != f.UncompressedSize64)
	}
	if mismatch {
		return nil, fail(CodeZipHeader)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, p.readErr(err, CodeZipInvalid)
	}
	return rc, nil
}

// zipDirMax is the largest central directory of one entry (46 bytes and three fields of at most
// 64 KiB, rounded up); zipDirBudget adds the search for the end record (at most 65 KiB).
const (
	zipDirMax    = 1 << 20
	zipDirBudget = zipDirMax + 128<<10
)

var (
	sigDirEnd    = []byte{0x50, 0x4B, 0x05, 0x06}
	sigDir64End  = []byte{0x50, 0x4B, 0x06, 0x06}
	sigDir64Loc  = []byte{0x50, 0x4B, 0x06, 0x07}
	sigDirHeader = []byte{0x50, 0x4B, 0x01, 0x02}
)

// zipOneEntry reads the end of central directory record the way archive/zip finds it (last
// 1 KiB, then last 65 KiB, zip64 when a field is full) and the first directory header, and
// refuses an archive that is not exactly one entry directly in front of the end record before
// anything is allocated for its entries (12 7.2).
func zipOneEntry(r io.ReaderAt, size int64) error {
	var end []byte
	var endOff int64
	for i, n := range []int64{1024, 65 * 1024} {
		n = min(n, size)
		buf := make([]byte, n)
		if _, err := r.ReadAt(buf, size-n); err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if at := zipEndInBlock(buf); at >= 0 {
			end, endOff = buf[at:], size-n+int64(at)
			break
		}
		if i == 1 || n == size {
			return fail(CodeZipInvalid)
		}
	}
	le := binary.LittleEndian
	records, dirSize, dirOff := uint64(le.Uint16(end[10:])), uint64(le.Uint32(end[12:])), uint64(le.Uint32(end[16:]))
	if records == 0xFFFF || dirSize == 0xFFFFFFFF || dirOff == 0xFFFFFFFF {
		var loc [20]byte
		if endOff < 20 {
			return fail(CodeZipInvalid)
		}
		if _, err := r.ReadAt(loc[:], endOff-20); err != nil || !bytes.Equal(loc[:4], sigDir64Loc) {
			return fail(CodeZipInvalid)
		}
		off := le.Uint64(loc[8:])
		var e64 [56]byte
		if off > uint64(endOff) || uint64(endOff)-off < 56 {
			return fail(CodeZipInvalid)
		}
		at := int64(off) //nolint:gosec // G115: off lies below endOff, an int64
		if _, err := r.ReadAt(e64[:], at); err != nil || !bytes.Equal(e64[:4], sigDir64End) {
			return fail(CodeZipInvalid)
		}
		records, dirSize, dirOff, endOff = le.Uint64(e64[32:]), le.Uint64(e64[40:]), le.Uint64(e64[48:]), at
	}
	if records != 1 || dirSize > zipDirMax {
		return fail(CodeZipEntries)
	}
	// The directory lies directly in front of the end record (no base offset), so archive/zip
	// reads it from where it is checked here.
	if dirSize < 46 || dirOff > uint64(endOff) || dirOff+dirSize != uint64(endOff) {
		return fail(CodeZipInvalid)
	}
	var h [46]byte
	start := int64(dirOff) //nolint:gosec // G115: dirOff lies below endOff, an int64
	if _, err := r.ReadAt(h[:], start); err != nil || !bytes.Equal(h[:4], sigDirHeader) {
		return fail(CodeZipInvalid)
	}
	if n := 46 + uint64(le.Uint16(h[28:])) + uint64(le.Uint16(h[30:])) + uint64(le.Uint16(h[32:])); n != dirSize {
		return fail(CodeZipEntries)
	}
	return nil
}

// zipEndInBlock is findSignatureInBlock of archive/zip: the last end record whose comment fits.
func zipEndInBlock(b []byte) int {
	for i := len(b) - 22; i >= 0; i-- {
		if bytes.Equal(b[i:i+4], sigDirEnd) {
			if n := int(binary.LittleEndian.Uint16(b[i+20:])); n+22+i > len(b) {
				return -1
			}
			return i
		}
	}
	return -1
}

// budgetReaderAt hands out at most left bytes until open is called: archive/zip reads the end
// record and the directory through it, the entry itself afterwards without a budget.
type budgetReaderAt struct {
	r    io.ReaderAt
	left int64
	free bool
}

func (b *budgetReaderAt) open() { b.free = true }

func (b *budgetReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if b.free {
		return b.r.ReadAt(p, off)
	}
	if int64(len(p)) > b.left {
		return 0, fail(CodeZipEntries)
	}
	b.left -= int64(len(p))
	return b.r.ReadAt(p, off)
}

// readErr turns a read error into an *Error: limit and context errors as they are, an early end
// into CodeTruncated, anything else into code.
func (p *parser) readErr(err error, code string) error {
	var e *Error
	switch {
	case errors.As(err, &e):
		return e
	case p.failed != nil:
		return p.failed
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return fail(CodeTruncated)
	case code == "":
		return fail(CodeXMLInvalid)
	}
	return fail(code)
}

// ctxReader ends reading when the context ends (MaxDuration, or the import is cancelled).
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *ctxReader) Read(b []byte) (int, error) {
	if err := ctxErr(c.ctx); err != nil {
		return 0, err
	}
	return c.r.Read(b)
}

type ctxReaderAt struct {
	ctx context.Context
	r   io.ReaderAt
}

func (c *ctxReaderAt) ReadAt(b []byte, off int64) (int, error) {
	if err := ctxErr(c.ctx); err != nil {
		return 0, err
	}
	return c.r.ReadAt(b, off)
}

func ctxErr(ctx context.Context) error {
	err := ctx.Err()
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.DeadlineExceeded):
		return &Error{Code: CodeTimeout, Offset: -1, err: err}
	}
	return &Error{Code: CodeCancelled, Offset: -1, err: err}
}

// countReader counts the unpacked bytes and never hands out more than max+1 of them: the parse
// ends before more than the limit is unpacked (AK-L-104, AK-L-258).
type countReader struct {
	r    io.Reader
	n    int64
	max  int64
	code string
}

func (c *countReader) Read(b []byte) (int, error) {
	if c.n > c.max {
		return 0, fail(c.code)
	}
	if rest := c.max - c.n + 1; int64(len(b)) > rest {
		b = b[:rest]
	}
	n, err := c.r.Read(b)
	c.n += int64(n)
	if c.n > c.max {
		return n, fail(c.code)
	}
	return n, err
}

// mapReader turns the errors of a decompressor into codes and keeps the first one, so that the
// XML decoder, which passes read errors on, cannot hide it.
type mapReader struct {
	r    io.Reader
	p    *parser
	code string
}

func (m *mapReader) Read(b []byte) (int, error) {
	n, err := m.r.Read(b)
	if err == nil || errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return n, err
	}
	if m.p.o.Partial && errors.Is(err, io.ErrUnexpectedEOF) {
		m.p.rep.Cut = true
		return n, io.EOF
	}
	e := m.p.readErr(err, m.code)
	var pe *Error
	if errors.As(e, &pe) && m.p.failed == nil {
		m.p.failed = pe
	}
	return n, e
}
