package epg

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
)

// fieldLimiter sits before the XML decoder and keeps every text field below the limit without
// loading the rest (K31-S-06): encoding/xml would buffer a whole text node, so after max bytes of
// text the limiter drops bytes up to the next tag. It cuts on a character boundary and never inside
// an entity reference, so the decoder still reads valid text. Comments are dropped whole; a CDATA
// section is cut like text; a tag longer than maxTag is ErrSyntax.
type fieldLimiter struct {
	r   *bufio.Reader
	max int

	state    int
	n        int  // bytes of the current text, CDATA section or tag
	dropping bool // the rest of the current text or CDATA section is skipped
	entity   int  // length of an open entity reference, 0 when none
	quote    byte // the open quote inside a tag, 0 when none
	tail     [3]byte

	out []byte
	err error
}

const (
	inText = iota
	inTag
	inComment
	inCDATA
)

var (
	commentOpen = []byte("<!--")
	cdataOpen   = []byte("<![CDATA[")
)

func newFieldLimiter(r io.Reader, max int) *fieldLimiter {
	return &fieldLimiter{r: bufio.NewReaderSize(r, 64<<10), max: max}
}

func (l *fieldLimiter) Read(p []byte) (int, error) {
	for len(l.out) == 0 && l.err == nil {
		l.fill(len(p))
	}
	if len(l.out) > 0 {
		n := copy(p, l.out)
		l.out = l.out[n:]
		return n, nil
	}
	return 0, l.err
}

// fill processes input until about want bytes of output are ready or the input ends.
func (l *fieldLimiter) fill(want int) {
	l.out = l.out[:0]
	for len(l.out) < want {
		b, err := l.r.ReadByte()
		if err != nil {
			l.err = err
			return
		}
		l.tail = [3]byte{l.tail[1], l.tail[2], b}
		switch l.state {
		case inText:
			if b == '<' {
				if l.open(commentOpen) {
					l.state = inComment
					continue
				}
				if l.open(cdataOpen) {
					l.state, l.n, l.dropping = inCDATA, 0, false
					l.out = append(l.out, cdataOpen...)
					continue
				}
				l.state, l.n, l.dropping, l.entity, l.quote = inTag, 1, false, 0, 0
				l.out = append(l.out, b)
				continue
			}
			l.text(b)
		case inTag:
			l.n++
			if l.n > maxTag {
				l.err = fmt.Errorf("%w (tag over the limit)", ErrSyntax)
				return
			}
			l.out = append(l.out, b)
			switch {
			case l.quote != 0:
				if b == l.quote {
					l.quote = 0
				}
			case b == '"' || b == '\'':
				l.quote = b
			case b == '>':
				l.state, l.n = inText, 0
			}
		case inComment:
			if l.tail == [3]byte{'-', '-', '>'} {
				l.state, l.n = inText, 0
				l.tail = [3]byte{}
			}
		case inCDATA:
			if l.tail == [3]byte{']', ']', '>'} {
				if l.dropping {
					l.out = append(l.out, "]]>"...)
				} else {
					l.out = append(l.out, b)
				}
				l.state, l.n, l.dropping = inText, 0, false
				l.tail = [3]byte{}
				continue
			}
			l.n++
			if l.n > l.max && b&0xC0 != 0x80 && b != ']' {
				l.dropping = true
			}
			if !l.dropping {
				l.out = append(l.out, b)
			}
		}
	}
}

// open says the input after the '<' just read continues with the rest of tag, and consumes it.
func (l *fieldLimiter) open(tag []byte) bool {
	rest := tag[1:]
	next, err := l.r.Peek(len(rest))
	if err != nil || !bytes.Equal(next, rest) {
		return false
	}
	_, _ = l.r.Discard(len(rest))
	return true
}

// text handles one byte of text: it passes until the limit, then up to a character boundary
// outside an entity reference, then drops until the next tag.
func (l *fieldLimiter) text(b byte) {
	if l.dropping {
		return
	}
	l.n++
	switch {
	case b == '&':
		l.entity = 1
	case l.entity > 0 && (b == ';' || l.entity >= maxEntity || b == ' ' || b == '\n'):
		l.entity = 0
		l.out = append(l.out, b)
		return
	case l.entity > 0:
		l.entity++
	}
	if l.n > l.max && l.entity == 0 && b&0xC0 != 0x80 {
		l.dropping = true
		return
	}
	if l.n > l.max && b == '&' {
		l.entity = 0
		l.dropping = true
		return
	}
	l.out = append(l.out, b)
}
