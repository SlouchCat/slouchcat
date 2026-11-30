package xmltv

import (
	"bufio"
	"bytes"
	"io"
	"strconv"
	"strings"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

// decodeBOM reads the byte order mark: UTF-8 is dropped, UTF-16 (little or big endian) is turned
// into UTF-8 here, streaming, because encoding/xml reads only byte-oriented charsets.
func (p *parser) decodeBOM(r io.Reader) io.Reader {
	br := bufio.NewReaderSize(r, 64<<10)
	head, _ := br.Peek(3)
	switch {
	case bytes.HasPrefix(head, []byte{0xEF, 0xBB, 0xBF}):
		_, _ = br.Discard(3)
	case bytes.HasPrefix(head, []byte{0xFF, 0xFE}):
		p.utf16, p.rep.Charset = true, "utf-16le"
		return transform.NewReader(br, unicode.UTF16(unicode.LittleEndian, unicode.ExpectBOM).NewDecoder())
	case bytes.HasPrefix(head, []byte{0xFE, 0xFF}):
		p.utf16, p.rep.Charset = true, "utf-16be"
		return transform.NewReader(br, unicode.UTF16(unicode.BigEndian, unicode.ExpectBOM).NewDecoder())
	}
	return br
}

// charsets lists the allowed charsets besides UTF-8 (09 section 4): ISO-8859-1 to -16 (there is
// no -12) and Windows-1250 to -1258. Any other label ends the parse.
var charsets = func() map[string]encoding.Encoding {
	m := map[string]encoding.Encoding{}
	iso := []encoding.Encoding{
		charmap.ISO8859_1, charmap.ISO8859_2, charmap.ISO8859_3, charmap.ISO8859_4, charmap.ISO8859_5,
		charmap.ISO8859_6, charmap.ISO8859_7, charmap.ISO8859_8, charmap.ISO8859_9, charmap.ISO8859_10,
		nil, nil, charmap.ISO8859_13, charmap.ISO8859_14, charmap.ISO8859_15, charmap.ISO8859_16,
	}
	for i, e := range iso {
		if e == nil {
			continue
		}
		n := strconv.Itoa(i + 1)
		for _, l := range []string{"iso-8859-", "iso8859-", "iso_8859-", "iso8859_"} {
			m[l+n] = e
		}
	}
	m["latin1"], m["l1"] = charmap.ISO8859_1, charmap.ISO8859_1
	win := []encoding.Encoding{
		charmap.Windows1250, charmap.Windows1251, charmap.Windows1252, charmap.Windows1253, charmap.Windows1254,
		charmap.Windows1255, charmap.Windows1256, charmap.Windows1257, charmap.Windows1258,
	}
	for i, e := range win {
		n := strconv.Itoa(1250 + i)
		m["windows-"+n], m["cp"+n], m["x-cp"+n] = e, e, e
	}
	return m
}()

// charsetReader is Decoder.CharsetReader: it is called with the label of the XML declaration
// when that is not UTF-8. The decoded text is counted against the element limit from here on.
func (p *parser) charsetReader(label string, input io.Reader) (io.Reader, error) {
	l := strings.ToLower(strings.TrimSpace(label))
	switch l {
	case "utf-16", "utf-16le", "utf-16be":
		if !p.utf16 {
			return nil, fail(CodeCharsetUnknown) // UTF-16 without byte order mark
		}
		return input, nil
	case "us-ascii", "ascii", "utf8":
		return input, nil
	}
	e, ok := charsets[l]
	if !ok {
		return nil, fail(CodeCharsetUnknown)
	}
	p.rep.Charset = canonicalCharset(l)
	p.span.raw.counting = false
	dec := &spanReader{s: p.span, r: bufio.NewReaderSize(transform.NewReader(input, e.NewDecoder()), 64<<10), counting: true}
	return dec, nil
}

func canonicalCharset(l string) string {
	switch {
	case l == "latin1" || l == "l1":
		return "iso-8859-1"
	case strings.HasPrefix(l, "iso"):
		return "iso-8859-" + l[strings.LastIndexAny(l, "-_")+1:]
	case strings.HasPrefix(l, "x-cp"):
		return "windows-" + l[4:]
	case strings.HasPrefix(l, "cp"):
		return "windows-" + l[2:]
	}
	return l
}

// controlFilter removes the control characters XML 1.0 forbids (all below 0x20 but tab, LF and
// CR) before the decoder and counts them (09 section 4). Below 0x20 every allowed charset is
// ASCII, so the filter works on the bytes.
type controlFilter struct {
	r *bufio.Reader
	p *parser
}

func (c *controlFilter) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	out := b[:0]
	for _, x := range b[:n] {
		if x < 0x20 && x != '\t' && x != '\n' && x != '\r' {
			c.p.rep.Counts.ControlChars++
			continue
		}
		out = append(out, x)
	}
	if len(out) == 0 && n > 0 && err == nil {
		return c.Read(b)
	}
	return len(out), err
}

// span counts the bytes the decoder took since the start of the current element of the top
// level (or the end of the last one): more than MaxElementBytes end the parse (12 7.1 point 2),
// so no single token, comment or directive can grow without bound.
type span struct {
	n, mark, max int64
	raw          *spanReader
}

// spanReader feeds the decoder byte by byte (it is an io.ByteReader, so encoding/xml adds no
// buffer of its own and the count is exact).
type spanReader struct {
	s        *span
	r        *bufio.Reader
	counting bool
}

func (s *spanReader) ReadByte() (byte, error) {
	b, err := s.r.ReadByte()
	if err == nil && s.counting {
		s.s.n++
		if s.s.n-s.s.mark > s.s.max {
			return 0, fail(CodeElementTooLarge)
		}
	}
	return b, err
}

func (s *spanReader) Read(b []byte) (int, error) {
	if !s.counting {
		return s.r.Read(b)
	}
	rest := s.s.max - (s.s.n - s.s.mark)
	if rest <= 0 {
		return 0, fail(CodeElementTooLarge)
	}
	if int64(len(b)) > rest {
		b = b[:rest]
	}
	n, err := s.r.Read(b)
	s.s.n += int64(n)
	return n, err
}
