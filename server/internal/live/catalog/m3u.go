package catalog

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Limits of the parsers (04 14.9, 12 7.4; values are assumptions until measured).
const (
	maxListBytes      = 200 << 20 // a list, fetched or uploaded
	maxLineBytes      = 64 << 10
	maxAttrBytes      = 4 << 10
	maxEntries        = 200_000
	maxListHeaderLen  = 256 // User-Agent and Referer from a list (04 10.5)
	maxChannelName    = 200 // live_channels.name
	maxSourceName     = 500 // live_channel_streams.name_in_source and group_in_source
	maxTvgID          = 200
	maxShiftHours     = 12
	maxChannelNumber  = 9999
	sniffHLSTagPrefix = "#EXT-X-"
)

// Entry is one channel entry of a list (M3U line pair or Xtream live stream). URL, UserAgent,
// Referer and Logo are secrets of the source (T-28): they go encrypted into the database and never
// into a log, an answer or an import item.
type Entry struct {
	Line      int // line of #EXTINF in the list; the position for Xtream
	Name      string
	TvgID     string
	Group     string
	Number    int  // tvg-chno or Xtream num; 0 = none
	ShiftMin  *int // tvg-shift in minutes
	URL       string
	UserAgent string
	Referer   string
	Logo      string
	XtreamID  int64 // Xtream stream_id; 0 for M3U
}

// Faulty is an entry the import leaves out, with its line and a stable reason.
type Faulty struct {
	Line   int
	Name   string
	Reason string
}

// List is a parsed list.
type List struct {
	Entries        []Entry
	Faulty         []Faulty
	VODSkipped     int    // films and series episodes left out (rule 11, AK-L-177)
	DroppedHeaders int    // request headers of the list other than User-Agent and Referer (04 10.5)
	Charset        string // utf-8 or windows-1252 (legacy lists, ISO-8859-1 included)
	EPGURL         bool   // the header names a programme guide (url-tvg)
	// EPGAddress is the first address of url-tvg or x-tvg-url (a list of them separated by
	// commas): only offered as an EPG source, never fetched on its own (stage 2, Z-6).
	EPGAddress string
}

// ParseError is a list that cannot be read at all: nothing of it is applied (LTV-018.20).
type ParseError struct {
	Code string
	Line int
}

func (e *ParseError) Error() string {
	if e.Line > 0 {
		return "live list: " + e.Code + " at line " + strconv.Itoa(e.Line)
	}
	return "live list: " + e.Code
}

// ParseM3U reads an M3U or M3U8 channel list line by line within the limits (12 7.3): the first
// line that is not empty must be #EXTM3U (or an #EXTINF of a list without header); an HLS media
// or master playlist is recognised by its tags, not its name (LTV-003, AK-L-035), and refused
// with hls_manifest_not_list. Invalid UTF-8 is read as Windows-1252 when the list never had valid
// UTF-8 before, otherwise replaced; control characters are removed.
func ParseM3U(r io.Reader) (*List, error) {
	lr := newLineReader(io.LimitReader(r, maxListBytes+1), maxLineBytes)
	p := m3uParser{list: &List{}}
	for {
		raw, err := lr.next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if lr.read > maxListBytes {
			return nil, &ParseError{Code: codeTooLarge}
		}
		if err := p.line(lr.line, p.decode(raw)); err != nil {
			return nil, err
		}
	}
	if lr.read > maxListBytes {
		return nil, &ParseError{Code: codeTooLarge}
	}
	if !p.started {
		return nil, &ParseError{Code: codeNotAPlaylist, Line: 1}
	}
	if p.pending != nil {
		if !lr.endedWithNewline {
			return nil, &ParseError{Code: codeTruncated, Line: p.pending.Line}
		}
		p.fault(p.pending.Line, p.pending.Name, faultURLMissing)
	}
	if p.list.Charset == "" {
		p.list.Charset = "utf-8"
	}
	return p.list, nil
}

type m3uParser struct {
	list    *List
	started bool
	pending *Entry
	group   string // #EXTGRP of the pending entry
	entries int
}

func (p *m3uParser) fault(line int, name, reason string) {
	p.list.Faulty = append(p.list.Faulty, Faulty{Line: line, Name: truncateRunes(name, maxSourceName), Reason: reason})
}

// decode turns a raw line into UTF-8 text (see ParseM3U) without control characters.
func (p *m3uParser) decode(raw []byte) string {
	raw = bytes.TrimPrefix(raw, []byte("\xEF\xBB\xBF"))
	if utf8.Valid(raw) {
		if p.list.Charset == "" && !ascii(raw) {
			p.list.Charset = "utf-8"
		}
		return cleanText(string(raw))
	}
	if p.list.Charset == "" {
		p.list.Charset = "windows-1252"
	}
	if p.list.Charset == "windows-1252" {
		return cleanText(decodeWindows1252(raw))
	}
	return cleanText(strings.ToValidUTF8(string(raw), "�"))
}

func ascii(b []byte) bool {
	for _, c := range b {
		if c >= 0x80 {
			return false
		}
	}
	return true
}

func (p *m3uParser) line(n int, s string) error {
	if s == "" {
		return nil
	}
	if !p.started {
		switch {
		case strings.HasPrefix(s, "#EXTM3U"):
			p.started = true
			attrs := parseAttrs(strings.TrimPrefix(s, "#EXTM3U"))
			p.list.EPGURL = attrs["url-tvg"] != "" || attrs["x-tvg-url"] != ""
			for _, v := range []string{attrs["url-tvg"], attrs["x-tvg-url"]} {
				if first, _, _ := strings.Cut(v, ","); p.list.EPGAddress == "" && strings.TrimSpace(first) != "" {
					p.list.EPGAddress = strings.TrimSpace(first)
				}
			}
			return nil
		case strings.HasPrefix(s, "#EXTINF"):
			p.started = true // a list without its header line (Auslegung, 12 7.3)
		default:
			return &ParseError{Code: codeNotAPlaylist, Line: n}
		}
	}
	if strings.HasPrefix(s, "#") {
		return p.tag(n, s)
	}
	return p.address(n, s)
}

func (p *m3uParser) tag(n int, s string) error {
	switch {
	case strings.HasPrefix(s, sniffHLSTagPrefix):
		return &ParseError{Code: codeHLSManifest, Line: n}
	case strings.HasPrefix(s, "#EXTINF:"):
		if p.pending != nil {
			p.fault(p.pending.Line, p.pending.Name, faultURLMissing)
		}
		p.entries++
		if p.entries > maxEntries {
			return &ParseError{Code: codeTooManyEntries, Line: n}
		}
		p.pending = extinf(n, strings.TrimPrefix(s, "#EXTINF:"))
		p.group = ""
	case strings.HasPrefix(s, "#EXTVLCOPT:"):
		if p.pending == nil {
			return nil
		}
		key, val, _ := strings.Cut(strings.TrimPrefix(s, "#EXTVLCOPT:"), "=")
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "http-user-agent":
			p.listHeader(&p.pending.UserAgent, val)
		case "http-referrer", "http-referer":
			p.listHeader(&p.pending.Referer, val)
		default:
			p.list.DroppedHeaders++
		}
	case strings.HasPrefix(s, "#EXTHTTP:"):
		if p.pending == nil {
			return nil
		}
		var hdr map[string]any
		if json.Unmarshal([]byte(strings.TrimPrefix(s, "#EXTHTTP:")), &hdr) != nil {
			p.list.DroppedHeaders++
			return nil
		}
		for k, v := range hdr {
			text, _ := v.(string)
			switch strings.ToLower(k) {
			case "user-agent":
				p.listHeader(&p.pending.UserAgent, text)
			case "referer", "referrer":
				p.listHeader(&p.pending.Referer, text)
			default:
				p.list.DroppedHeaders++
			}
		}
	case strings.HasPrefix(s, "#EXTGRP:"):
		p.group = truncateRunes(strings.TrimSpace(strings.TrimPrefix(s, "#EXTGRP:")), maxSourceName)
	}
	return nil
}

// listHeader keeps a User-Agent or Referer of the list: at most 256 characters, no control
// characters (04 10.5); anything else is dropped and counted.
func (p *m3uParser) listHeader(dst *string, v string) {
	v = strings.TrimSpace(v)
	if v == "" || len(v) > maxListHeaderLen || strings.ContainsFunc(v, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		p.list.DroppedHeaders++
		return
	}
	*dst = v
}

func (p *m3uParser) address(n int, s string) error {
	e := p.pending
	p.pending = nil
	if e == nil {
		p.entries++
		if p.entries > maxEntries {
			return &ParseError{Code: codeTooManyEntries, Line: n}
		}
		p.fault(n, "", faultNameMissing)
		return nil
	}
	if e.Group == "" {
		e.Group = p.group
	}
	raw := s
	if i := strings.IndexByte(raw, '|'); i >= 0 {
		p.pipeHeaders(e, raw[i+1:])
		raw = strings.TrimSpace(raw[:i])
	}
	pu, fault := parseEntryURL(raw)
	if fault != "" {
		p.fault(e.Line, e.Name, fault)
		return nil
	}
	if vodPath(pu.u.Path) {
		p.list.VODSkipped++
		return nil
	}
	if e.Name == "" {
		p.fault(e.Line, "", faultNameMissing)
		return nil
	}
	e.URL = raw
	p.list.Entries = append(p.list.Entries, *e)
	return nil
}

// pipeHeaders reads the Kodi form url|User-Agent=…&Referer=….
func (p *m3uParser) pipeHeaders(e *Entry, s string) {
	for _, kv := range strings.Split(s, "&") {
		k, v, _ := strings.Cut(kv, "=")
		if dec, err := url.QueryUnescape(v); err == nil {
			v = dec
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "user-agent":
			p.listHeader(&e.UserAgent, v)
		case "referer", "referrer":
			p.listHeader(&e.Referer, v)
		case "":
		default:
			p.list.DroppedHeaders++
		}
	}
}

// extinf reads "<duration> key="value" …,<title>".
func extinf(line int, s string) *Entry {
	i := strings.IndexAny(s, " ,")
	if i < 0 {
		i = len(s)
	}
	attrs, title := parseAttrsTitle(s[i:])
	e := &Entry{Line: line}
	name := title
	if name == "" {
		name = attrs["tvg-name"]
	}
	if name == "" {
		name = attrs["tvg-id"]
	}
	e.Name = truncateRunes(name, maxSourceName)
	if id := attrs["tvg-id"]; utf8.RuneCountInString(id) <= maxTvgID {
		e.TvgID = id
	}
	e.Group = truncateRunes(attrs["group-title"], maxSourceName)
	e.Logo = attrs["tvg-logo"]
	if n, err := strconv.Atoi(attrs["tvg-chno"]); err == nil && n >= 1 && n <= maxChannelNumber {
		e.Number = n
	}
	if h, err := strconv.ParseFloat(attrs["tvg-shift"], 64); err == nil && !math.IsNaN(h) && math.Abs(h) <= maxShiftHours {
		m := int(math.Round(h * 60))
		e.ShiftMin = &m
	}
	return e
}

func parseAttrs(s string) map[string]string {
	attrs, _ := parseAttrsTitle(s)
	return attrs
}

// parseAttrsTitle reads key=value pairs (double, single or no quotes, spaces around '=') up to
// the first comma outside quotes; the rest is the title. The first of a doubled key wins; a value
// over 4 KiB is dropped (12 7.3). Every step consumes input, so a broken line ends.
func parseAttrsTitle(s string) (map[string]string, string) {
	attrs := map[string]string{}
	for len(s) > 0 {
		s = strings.TrimLeft(s, " ")
		if s == "" {
			break
		}
		if s[0] == ',' {
			return attrs, strings.TrimSpace(s[1:])
		}
		end := strings.IndexAny(s, "= ,")
		if end < 0 {
			break
		}
		key := strings.ToLower(s[:end])
		rest := strings.TrimLeft(s[end:], " ")
		if rest == "" || rest[0] != '=' {
			if end == 0 {
				s = s[1:]
			} else {
				s = s[end:]
			}
			continue
		}
		rest = strings.TrimLeft(rest[1:], " ")
		var val string
		if rest != "" && (rest[0] == '"' || rest[0] == '\'') {
			q := rest[0]
			if j := strings.IndexByte(rest[1:], q); j >= 0 {
				val, s = rest[1:1+j], rest[2+j:]
			} else {
				val, s = rest[1:], ""
			}
		} else {
			j := strings.IndexAny(rest, " ,")
			if j < 0 {
				j = len(rest)
			}
			val, s = rest[:j], rest[j:]
		}
		if _, dup := attrs[key]; !dup && key != "" && len(val) <= maxAttrBytes {
			attrs[key] = strings.TrimSpace(val)
		}
	}
	return attrs, ""
}

// lineReader splits on LF, CRLF and a lone CR (12 7.3: an own line limit, counted, never more
// than the limit in memory).
type lineReader struct {
	r                *bufio.Reader
	max              int
	line             int
	read             int64
	buf              []byte
	endedWithNewline bool
}

func newLineReader(r io.Reader, maxLine int) *lineReader {
	return &lineReader{r: bufio.NewReaderSize(r, 64<<10), max: maxLine, endedWithNewline: true}
}

func (l *lineReader) next() ([]byte, error) {
	l.buf = l.buf[:0]
	got := false
	for {
		if _, err := l.r.Peek(1); err != nil {
			if errors.Is(err, io.EOF) {
				if !got {
					return nil, io.EOF
				}
				l.line++
				l.endedWithNewline = false
				return l.buf, nil
			}
			return nil, err
		}
		got = true
		chunk, _ := l.r.Peek(l.r.Buffered())
		i := bytes.IndexAny(chunk, "\r\n")
		take := chunk
		if i >= 0 {
			take = chunk[:i]
		}
		if len(l.buf)+len(take) > l.max {
			return nil, &ParseError{Code: codeLineTooLong, Line: l.line + 1}
		}
		l.buf = append(l.buf, take...)
		if i < 0 {
			n, _ := l.r.Discard(len(take))
			l.read += int64(n)
			continue
		}
		nl := chunk[i]
		n, _ := l.r.Discard(i + 1)
		l.read += int64(n)
		if nl == '\r' {
			if b, err := l.r.Peek(1); err == nil && b[0] == '\n' {
				_, _ = l.r.Discard(1)
				l.read++
			}
		}
		l.line++
		l.endedWithNewline = true
		return l.buf, nil
	}
}

// windows1252 maps the bytes 0x80 to 0x9F; the others are ISO-8859-1.
var windows1252 = [32]rune{
	'€', 0x81, '‚', 'ƒ', '„', '…', '†', '‡', 'ˆ', '‰', 'Š', '‹', 'Œ', 0x8d, 'Ž', 0x8f,
	0x90, '‘', '’', '“', '”', '•', '–', '—', '˜', '™', 'š', '›', 'œ', 0x9d, 'ž', 'Ÿ',
}

func decodeWindows1252(b []byte) string {
	var s strings.Builder
	s.Grow(len(b) + len(b)/4)
	for _, c := range b {
		switch {
		case c < 0x80:
			s.WriteByte(c)
		case c < 0xa0:
			s.WriteRune(windows1252[c-0x80])
		default:
			s.WriteRune(rune(c))
		}
	}
	return s.String()
}
