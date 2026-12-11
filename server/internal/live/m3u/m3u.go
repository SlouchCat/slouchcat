// Package m3u reads M3U channel lists of live TV (concept 31 section 9.2) within the limits of
// K31-S-05: at most model.MaxLiveListBytes, at most MaxEntries entries, long lines and names cut,
// control and direction characters removed. It reads only; it never fetches an address it finds.
package m3u

import (
	"bufio"
	"errors"
	"io"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Limits of a list (K31-S-05).
const (
	// MaxBytes caps the list after unpacking.
	MaxBytes = model.MaxLiveListBytes
	// MaxEntries caps the channels of one list.
	MaxEntries = 50_000
	// MaxLineBytes caps one line; the rest of a longer line is dropped.
	MaxLineBytes = 8 << 10
	// MaxNameRunes caps a name and a group (the columns allow 100 characters).
	MaxNameRunes = 100
	// MaxValueBytes caps an identifier from the list (tvg-id, tvg-name).
	MaxValueBytes = 256
	// MaxURLBytes caps a stream or logo address; an entry with a longer stream address is dropped.
	MaxURLBytes = 2048
	// MaxGuideURLs caps the programme addresses of the header.
	MaxGuideURLs = 8
	// MaxNumber is the highest channel number (the column allows 1 to 99999).
	MaxNumber = 99_999
)

// Errors of Read.
var (
	// ErrTooLarge: the list is longer than MaxBytes.
	ErrTooLarge = errors.New("m3u: list larger than the limit")
	// ErrTooManyEntries: the list has more than MaxEntries entries.
	ErrTooManyEntries = errors.New("m3u: list has too many entries")
)

// List is a read list.
type List struct {
	// Header reports a #EXTM3U line; a list without it is read as well.
	Header bool
	// GuideURLs are the programme addresses of the header (url-tvg, x-tvg-url), as written.
	GuideURLs []string
	Entries   []Entry
	// Truncated: the list ends in the middle of an entry (a #EXTINF without its address).
	Truncated bool
	// Dropped counts entries left out: an address that is too long or not readable.
	Dropped int
}

// Entry is one channel of a list. Every text is cleaned; URL is the stream address as written
// (a secret: never logged).
type Entry struct {
	Name    string
	TvgID   string
	TvgName string
	Logo    string // tvg-logo, "" when absent or too long
	Group   string // the first of group-title, else #EXTGRP
	Number  int    // tvg-chno or channel-number, 0 when absent or out of range
	URL     string
	// UserAgent and Referrer come from #EXTVLCOPT (http-user-agent, http-referrer), the only
	// options read.
	UserAgent, Referrer string
	// HLS: the address names a .m3u8 playlist; the channel is an HLS source, the list stays a list.
	HLS bool
	// DRM: the entry carries DRM or licence details; the channel cannot play here and comes in off.
	DRM bool
}

// Read reads a list from r. It returns ErrTooLarge or ErrTooManyEntries when a limit is passed,
// and a read error of r as it is. A list without a single entry is no error.
func Read(r io.Reader) (*List, error) {
	lr := &io.LimitedReader{R: r, N: MaxBytes + 1}
	br := bufio.NewReaderSize(lr, MaxLineBytes)
	l := &List{}
	var cur *Entry // the entry of the last #EXTINF, waiting for its address
	first := true
	for {
		line, err := readLine(br)
		if lr.N <= 0 {
			return nil, ErrTooLarge
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		if first {
			line = strings.TrimPrefix(line, "\ufeff")
			first = false
		}
		line = strings.TrimSpace(line)
		switch {
		case line == "":
		case hasPrefixFold(line, "#EXTM3U"):
			l.Header = true
			l.readHeader(line[len("#EXTM3U"):])
		case hasPrefixFold(line, "#EXTINF:"):
			e := parseExtinf(line[len("#EXTINF:"):])
			cur = &e
		case hasPrefixFold(line, "#EXTGRP:"):
			if cur != nil && cur.Group == "" {
				cur.Group = cleanName(line[len("#EXTGRP:"):])
			}
		case hasPrefixFold(line, "#EXTVLCOPT:"):
			if cur != nil {
				readVLCOpt(cur, line[len("#EXTVLCOPT:"):])
			}
		case hasPrefixFold(line, "#KODIPROP:"):
			// Not evaluated (9.2); only a licence or DRM detail marks the entry.
			if cur != nil && drmKey(strings.SplitN(line[len("#KODIPROP:"):], "=", 2)[0]) {
				cur.DRM = true
			}
		case strings.HasPrefix(line, "#"):
			// Other directives and comments (catch-up attributes, EXTHTTP, …) are not read.
		default:
			if cur == nil {
				cur = &Entry{}
			}
			if l.add(cur, line) && len(l.Entries) > MaxEntries {
				return nil, ErrTooManyEntries
			}
			cur = nil
		}
		if errors.Is(err, io.EOF) {
			break
		}
	}
	l.Truncated = cur != nil
	return l, nil
}

// add completes e with its address and appends it; false when the entry is dropped.
func (l *List) add(e *Entry, address string) bool {
	if len(address) > MaxURLBytes {
		l.Dropped++
		return false
	}
	u, err := url.Parse(address)
	if err != nil || u.Scheme == "" {
		l.Dropped++
		return false
	}
	e.URL = address
	e.HLS = strings.HasSuffix(strings.ToLower(u.Path), ".m3u8")
	if e.Name == "" {
		e.Name = cleanName(path.Base(u.Path))
	}
	if e.Name == "" || e.Name == "/" || e.Name == "." {
		e.Name = cleanName(u.Hostname())
	}
	if e.Name == "" {
		l.Dropped++
		return false
	}
	l.Entries = append(l.Entries, *e)
	return true
}

// readHeader reads the programme addresses of the #EXTM3U line.
func (l *List) readHeader(rest string) {
	attrs, _ := splitAttrs(rest)
	for _, key := range []string{"url-tvg", "x-tvg-url"} {
		for v := range strings.SplitSeq(attrs[key], ",") {
			v = strings.TrimSpace(v)
			if v == "" || len(v) > MaxURLBytes || len(l.GuideURLs) >= MaxGuideURLs || slices.Contains(l.GuideURLs, v) {
				continue
			}
			l.GuideURLs = append(l.GuideURLs, v)
		}
	}
}

// parseExtinf reads «<duration> key="value" …,<name>».
func parseExtinf(rest string) Entry {
	attrs, name := splitAttrs(rest)
	e := Entry{Name: cleanName(name), TvgID: cleanValue(attrs["tvg-id"]), TvgName: cleanValue(attrs["tvg-name"])}
	if logo := strings.TrimSpace(attrs["tvg-logo"]); len(logo) <= MaxURLBytes {
		e.Logo = logo
	}
	if g := attrs["group-title"]; g != "" {
		e.Group = cleanName(strings.SplitN(g, ";", 2)[0])
	}
	for _, key := range []string{"tvg-chno", "channel-number"} {
		if n, err := strconv.Atoi(strings.TrimSpace(attrs[key])); err == nil && n >= 1 && n <= MaxNumber {
			e.Number = n
			break
		}
	}
	for k := range attrs {
		if drmKey(k) {
			e.DRM = true
		}
	}
	if e.Name == "" && e.TvgName != "" {
		e.Name = cleanName(e.TvgName)
	}
	return e
}

// splitAttrs splits «<duration> key="value" key='value' key=value,<name>» at the first comma
// outside quotes: the attributes by lower-case key (the first of a key wins) and the name.
func splitAttrs(s string) (map[string]string, string) {
	attrs := map[string]string{}
	var quote byte
	end := len(s)
scan:
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == ',':
			end = i
			break scan
		}
	}
	name := ""
	if end < len(s) {
		name = s[end+1:]
	}
	a := s[:end]
	for i := 0; i < len(a); {
		for i < len(a) && (a[i] == ' ' || a[i] == '\t') {
			i++
		}
		start := i
		for i < len(a) && a[i] != '=' && a[i] != ' ' && a[i] != '\t' {
			i++
		}
		key := strings.ToLower(a[start:i])
		if i >= len(a) || a[i] != '=' {
			continue // the duration or a bare word
		}
		i++
		var val string
		if i < len(a) && (a[i] == '"' || a[i] == '\'') {
			q := a[i]
			i++
			vs := i
			for i < len(a) && a[i] != q {
				i++
			}
			val = a[vs:i]
			if i < len(a) {
				i++
			}
		} else {
			vs := i
			for i < len(a) && a[i] != ' ' && a[i] != '\t' {
				i++
			}
			val = a[vs:i]
		}
		if _, seen := attrs[key]; !seen && key != "" {
			attrs[key] = val
		}
	}
	return attrs, name
}

// readVLCOpt keeps only http-user-agent and http-referrer.
func readVLCOpt(e *Entry, opt string) {
	k, v, ok := strings.Cut(opt, "=")
	if !ok {
		return
	}
	v = cleanValue(v)
	switch strings.ToLower(strings.TrimSpace(k)) {
	case "http-user-agent":
		e.UserAgent = v
	case "http-referrer", "http-referer":
		e.Referrer = v
	}
}

// drmKey reports a key that names DRM or a licence (KODIPROP inputstream.adaptive.license_*,
// attributes drm, drm-type, license-key, …).
func drmKey(k string) bool {
	k = strings.ToLower(k)
	return strings.Contains(k, "drm") || strings.Contains(k, "license") || strings.Contains(k, "licence")
}

// readLine returns the next line without its end; the part of a line beyond MaxLineBytes is
// dropped.
func readLine(br *bufio.Reader) (string, error) {
	b, err := br.ReadSlice('\n')
	line := string(b)
	for errors.Is(err, bufio.ErrBufferFull) {
		_, err = br.ReadSlice('\n') // the rest of an overlong line goes
	}
	if !utf8.ValidString(line) {
		line = strings.ToValidUTF8(line, "")
	}
	return strings.TrimRight(line, "\r\n"), err
}

// cleanName removes control, format and direction characters and cuts to MaxNameRunes.
func cleanName(s string) string { return model.CleanDeviceName(s, MaxNameRunes) }

// cleanValue cleans an identifier and cuts it to MaxValueBytes (at a character boundary).
func cleanValue(s string) string {
	s = model.CleanDeviceName(s, 0)
	if len(s) <= MaxValueBytes {
		return s
	}
	cut := MaxValueBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}
