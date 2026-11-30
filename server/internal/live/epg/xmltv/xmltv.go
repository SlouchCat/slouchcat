// Package xmltv reads programme guides in the XMLTV format for live TV (concept 28,
// 09-epg.md sections 2.2, 3.3 and 4, 12-sicherheit.md 7.1, 7.2 and 7.4). It streams: the packed
// file is recognised by its first bytes (raw XML, gzip, zip with exactly one entry, bzip2; xz and
// zstd are refused), unpacked once with counters after the unpacking (4 GiB, ratio 100), turned
// into UTF-8 from the declared charset, and read token by token with its own limits on depth,
// bytes per element and directives. Every programme goes through the data quality rules of
// 09 section 4, each rule with its counter in the Report.
//
// The package writes nothing and opens no file: Parse reads from an io.ReaderAt (package
// live/epg hands it the cached file <cache>/live/epg/source-<id>.bin) and gives every channel and
// every programme to the callbacks of a Sink, in the order of the file (a programme a little
// later: it waits for the next programme of its channel, which may give it its end). A Parse that
// fails has still called the Sink for what came before the failure; the import throws its stage
// away then (09 3.6).
package xmltv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"time"
)

// Limits of one parse (12 7.4, line XMLTV; values are assumptions until measured, 09 M-1/M-11).
// A zero field takes the value of DefaultLimits.
type Limits struct {
	MaxPacked        int64         // packed bytes (fetch and upload)
	MaxUnpacked      int64         // unpacked bytes
	MaxRatio         int64         // unpacked bytes per packed byte
	RatioFloor       int64         // unpacked bytes the ratio never limits (small files compress well)
	MaxElementBytes  int64         // bytes per element of the top level (channel, programme) and per token between them
	MaxDepth         int           // element depth, counted in the token loop
	MaxElements      int           // elements outside <programme>
	MaxDirectives    int           // comments, directives and processing instructions
	MaxDuration      time.Duration // the whole parse
	MaxPerChannelDay int           // programmes per channel and UTC day (SM-53)
}

// DefaultLimits are the limits of 12 7.4. RatioFloor is an interpretation of the build session:
// a file that unpacks to at most 1 MiB is never a bomb, and a small, repetitive guide can pack
// better than 1:100.
var DefaultLimits = Limits{
	MaxPacked:        1 << 30,
	MaxUnpacked:      4 << 30,
	MaxRatio:         100,
	RatioFloor:       1 << 20,
	MaxElementBytes:  256 << 10,
	MaxDepth:         16,
	MaxElements:      100_000,
	MaxDirectives:    1000,
	MaxDuration:      30 * time.Minute,
	MaxPerChannelDay: 500,
}

func (l Limits) withDefaults() Limits {
	d := DefaultLimits
	set64 := func(v *int64, def int64) {
		if *v <= 0 {
			*v = def
		}
	}
	set := func(v *int, def int) {
		if *v <= 0 {
			*v = def
		}
	}
	set64(&l.MaxPacked, d.MaxPacked)
	set64(&l.MaxUnpacked, d.MaxUnpacked)
	set64(&l.MaxRatio, d.MaxRatio)
	set64(&l.RatioFloor, d.RatioFloor)
	set64(&l.MaxElementBytes, d.MaxElementBytes)
	set(&l.MaxDepth, d.MaxDepth)
	set(&l.MaxElements, d.MaxElements)
	set(&l.MaxDirectives, d.MaxDirectives)
	set(&l.MaxPerChannelDay, d.MaxPerChannelDay)
	if l.MaxDuration <= 0 {
		l.MaxDuration = d.MaxDuration
	}
	return l
}

// Field limits of 09 section 4 (as feed.MaxTitle, feed.MaxDescription and feed.MaxURL).
const (
	MaxTitle       = 500  // runes of title, sub-title, display name, category and episode texts
	MaxDescription = 4000 // runes
	MaxURL         = 2048 // bytes; a longer address is dropped, not cut
	MaxCategories  = 10
	MaxChannelID   = 500 // bytes, as live_channel_epg.xmltv_id
	MaxNames       = 10  // display names per channel
	MaxProgramme   = 24 * time.Hour
	shortProgramme = time.Minute
	maxShift       = 720 // minutes, as live_epg_sources.shift_minutes
)

// Options of one parse.
type Options struct {
	// Zone is the zone of times without offset ("Zeiten ohne Angabe gelten als", 09 2.4); nil is
	// UTC, as the XMLTV DTD says. The parser never guesses a zone and never reads time.Local.
	Zone *time.Location
	// ShiftMinutes moves every time of the source, with or without offset (-720 to 720).
	ShiftMinutes int
	// Lang is the preferred language of titles, descriptions and categories ("" or none of the
	// file: the first element).
	Lang string
	// Now, Days and LookbackHours give the window of kept programmes: a programme is kept when
	// it starts before Now + Days and ends (or, end unknown, starts) after Now - LookbackHours
	// (09 2.6, 2.7). Zero values: the current time, 7 days, 24 hours; Days is clamped to 1..14,
	// LookbackHours to 6..72.
	Now           time.Time
	Days          int
	LookbackHours int
	// MaxProgrammes caps the programmes of one parse (SM-53: channels x days x 100); 0 is no cap
	// beyond the cap per channel and day.
	MaxProgrammes int
	// Partial reads a file that may be cut (the first 5 MiB of "Quelle testen"): an early end
	// ends the parse without error and sets Report.Cut. A zip needs the whole file.
	Partial bool
	// Limits; zero fields are DefaultLimits.
	Limits Limits
}

// Sink receives what the parser reads. Wanted decides per EPG channel (xmltv id) whether its
// programmes are read at all (09 3.4: only channels mapped to an active channel); nil wants the
// programmes of every channel the file declares. A programme of a channel the file does not
// declare (yet) is read only when Wanted says so (the mapping from before the import, 09 3.3
// point 3). An error of a callback ends the parse with that error.
type Sink struct {
	Wanted    func(xmltvID string) bool
	Channel   func(Channel) error
	Programme func(Programme) error
}

// Channel is a <channel> element.
type Channel struct {
	ID    string   // xmltv id, 1 to 500 bytes
	Names []string // display names in the order of the file, at most 10
	Icon  string   // http(s) address of the logo, only a proposal (09 9); "" none
}

// Flags mark what the parser derived (09 section 4, epg_programmes.flags). The values are stored
// in epg.db; never renumber them.
type Flags int64

const (
	FlagEndDerived    Flags = 1 << 0 // stop missing: the start of the next programme of the channel
	FlagEndUnknown    Flags = 1 << 1 // stop missing and no next programme within 24 h
	FlagTimeDerived   Flags = 1 << 2 // a time without offset in the gap of a clock change: the first valid time
	FlagTimeAmbiguous Flags = 1 << 3 // a time without offset in the doubled hour of a clock change
	FlagShifted       Flags = 1 << 4 // the shift of the source is not 0
	FlagOverlap       Flags = 1 << 5 // overlaps the programme before or after it on the channel
)

// Programme is a <programme> element that passed the rules of 09 section 4. Empty fields stay
// empty: nothing is made up (R-0).
type Programme struct {
	Channel         string    // xmltv id
	Start           time.Time // UTC
	Stop            time.Time // UTC; zero: end unknown (FlagEndUnknown)
	Flags           Flags
	Title           string // never empty, at most MaxTitle runes
	TitleNorm       string // NormTitle(Title)
	Subtitle        string
	Description     string
	Categories      []string // genres as delivered, in the preferred language, at most 10
	EpisodeNS       string   // episode-num system="xmltv_ns", raw
	EpisodeOnscreen string   // episode-num system="onscreen", raw
	ExtProgID       string   // episode-num system="dd_progid", raw (a convention, 09 6.1)
	New             bool     // <new/>
	Rerun           bool     // <previously-shown/>
	Year            int      // <date>: the production year; 0 none
	Icon            string   // http(s) address of the programme image; "" none
}

// Counts are the counters of the rules of 09 section 4 for the import report
// (live_epg_imports.counters).
type Counts struct {
	NoTitle           int `json:"no_title"`             // dropped
	BadStart          int `json:"bad_start"`            // missing or unreadable, dropped
	BadStop           int `json:"bad_stop"`             // unreadable, read as missing
	StopNotAfterStart int `json:"stop_not_after_start"` // dropped
	TooLong           int `json:"too_long"`             // over 24 h, dropped
	VeryShort         int `json:"very_short"`           // under 1 min, kept
	EndDerived        int `json:"end_derived"`
	EndUnknown        int `json:"end_unknown"`
	TimeDerived       int `json:"time_derived"`
	TimeAmbiguous     int `json:"time_ambiguous"`
	Shifted           int `json:"shifted"`
	Overlap           int `json:"overlap"`
	Duplicate         int `json:"duplicate"`       // dropped
	UnknownChannel    int `json:"unknown_channel"` // skipped
	Unmapped          int `json:"unmapped"`        // skipped: Wanted said no
	OutOfWindow       int `json:"out_of_window"`   // outside preview and lookback
	OverDayLimit      int `json:"over_day_limit"`  // over MaxPerChannelDay, dropped
	OverTotalLimit    int `json:"over_total_limit"`
	ControlChars      int `json:"control_chars"`      // removed characters
	TruncatedFields   int `json:"truncated_fields"`   // cut to their limit
	DroppedURLs       int `json:"dropped_urls"`       // too long or not http(s)
	DroppedCategories int `json:"dropped_categories"` // over 10
	BadChannels       int `json:"bad_channels"`       // id missing or over 500 bytes
	DuplicateChannels int `json:"duplicate_channels"`
	Directives        int `json:"directives"` // comments, directives, processing instructions
}

// Report describes one parse; Parse returns it also with an error (the counters up to there).
type Report struct {
	Format        string // xml, gzip, zip, bzip2
	Charset       string // utf-8, utf-16le, utf-16be, iso-8859-n, windows-125n
	PackedBytes   int64
	UnpackedBytes int64
	Channels      int // <channel> elements read
	Programmes    int // programmes given to the Sink
	Cut           bool
	Counts        Counts
}

// Error codes (a-z0-9_, live_epg_imports.error).
const (
	CodeEmpty             = "empty"
	CodeFormatUnknown     = "format_unknown"
	CodeFormatUnsupported = "format_unsupported" // xz, zstd (09 O-1)
	CodeNestedCompression = "nested_compression"
	CodeTooLargePacked    = "too_large_packed"
	CodeTooLargeUnpacked  = "too_large_unpacked"
	CodeRatio             = "ratio"
	CodeGzipInvalid       = "gzip_invalid"
	CodeBzip2Invalid      = "bzip2_invalid"
	CodeZipInvalid        = "zip_invalid"
	CodeZipEntries        = "zip_entries"
	CodeZipName           = "zip_name"
	CodeZipMethod         = "zip_method"
	CodeZipEncrypted      = "zip_encrypted"
	CodeZipHeader         = "zip_header_mismatch"
	CodeZipPartial        = "zip_partial"
	CodeCharsetUnknown    = "charset_unknown"
	CodeElementTooLarge   = "element_too_large"
	CodeTooDeep           = "too_deep"
	CodeTooManyElements   = "too_many_elements"
	CodeTooManyDirectives = "too_many_directives"
	CodeNotXMLTV          = "not_xmltv"
	CodeXMLInvalid        = "xml_invalid"
	CodeTruncated         = "truncated"
	CodeTimeout           = "timeout"
	CodeCancelled         = "cancelled"
	CodeInternal          = "internal"
)

// Error is a parse that ended early: nothing of the file may replace the old state (09 3.6).
// Offset is the position in the unpacked bytes where the decoder stood (Decoder.InputOffset),
// -1 when it had not started. No text of the file is in it (rule 10).
type Error struct {
	Code   string
	Offset int64
	err    error
}

func (e *Error) Error() string {
	if e.Offset >= 0 {
		return "xmltv: " + e.Code + " at byte " + strconv.FormatInt(e.Offset, 10)
	}
	return "xmltv: " + e.Code
}

// Unwrap returns the context error of CodeTimeout and CodeCancelled.
func (e *Error) Unwrap() error { return e.err }

// CodeOf returns the code of an *Error in err, "" for other errors.
func CodeOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func fail(code string) *Error { return &Error{Code: code, Offset: -1} }

// Parse reads the XMLTV file of size bytes in src. The report is never nil. A panic inside the
// parser ends only this parse, with CodeInternal and without any content of the file (AK-L-254).
func Parse(ctx context.Context, src io.ReaderAt, size int64, o Options, sink Sink) (rep *Report, err error) {
	p := newParser(o, sink)
	rep = &p.rep
	defer func() {
		if v := recover(); v != nil { // the value is not kept: it may quote the file
			err = &Error{Code: CodeInternal, Offset: -1, err: fmt.Errorf("xmltv: panic of type %T", v)}
		}
		if p.unpacked != nil {
			rep.UnpackedBytes = p.unpacked.n
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, p.lim.MaxDuration)
	defer cancel()
	p.ctx = ctx
	r, err := p.open(src, size)
	if err != nil {
		return rep, err
	}
	return rep, p.run(r)
}
