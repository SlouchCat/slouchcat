package live

import (
	"bytes"
	"unicode/utf8"
)

// contentHead is how many first bytes of a connection are kept to tell what a source sent
// instead of MPEG-TS; they are never logged or stored.
const contentHead = 512

// Classes of an answer that is no MPEG-TS (log field "content").
const (
	contentEmpty       = "empty"
	contentHLSPlaylist = "hls_playlist"
	contentHTML        = "html"
	contentXML         = "xml"
	contentJSON        = "json"
	contentText        = "text"
	contentBinary      = "binary"
)

// notTSError is the end of a connection that held no packet grid, with the class of its first
// bytes and how many bytes arrived before the end. The class is computed from the bytes, never
// copied from them (K31-S-01); Error is the text of the wrapped error only.
type notTSError struct {
	err      error
	content  string
	received int64
}

func (e *notTSError) Error() string { return e.err.Error() }
func (e *notTSError) Unwrap() error { return e.err }

// contentClass tells from the first bytes head of an answer of received bytes what it is.
func contentClass(head []byte, received int64) string {
	if received == 0 {
		return contentEmpty
	}
	b := bytes.TrimPrefix(head, []byte("\xef\xbb\xbf"))
	b = bytes.TrimLeft(b, " \t\r\n")
	lower := bytes.ToLower(b[:min(len(b), 16)])
	switch {
	case bytes.HasPrefix(b, []byte("#EXTM3U")):
		return contentHLSPlaylist
	case bytes.HasPrefix(lower, []byte("<!doctype html")), bytes.HasPrefix(lower, []byte("<html")),
		bytes.HasPrefix(lower, []byte("<head")), bytes.HasPrefix(lower, []byte("<body")):
		return contentHTML
	case bytes.HasPrefix(b, []byte("<")):
		return contentXML
	case bytes.HasPrefix(b, []byte("{")), bytes.HasPrefix(b, []byte("[")):
		return contentJSON
	case isText(b, len(head) == contentHead):
		return contentText
	}
	return contentBinary
}

// isText reports printable UTF-8 (white space allowed, no other control character); cut says b
// may end inside a character.
func isText(b []byte, cut bool) bool {
	for i := 0; i < len(b); {
		r, size := utf8.DecodeRune(b[i:])
		switch {
		case r == utf8.RuneError && size <= 1:
			return cut && !utf8.FullRune(b[i:])
		case r < 0x20 && r != '\t' && r != '\r' && r != '\n', r == 0x7f:
			return false
		}
		i += size
	}
	return true
}
