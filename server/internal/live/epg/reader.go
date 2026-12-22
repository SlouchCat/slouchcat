// Package epg reads programme data of live TV (concept 31 section 13): XMLTV files from an own
// address, the url-tvg of a list or xmltv.php of an Xtream login, read as a stream within the
// limits of K31-S-06, and the mapping of their channels to the channels of the server (match.go).
// The package has no database, fetches nothing itself (the caller hands in the body of its guarded
// request) and does not log; errors are classes without text of the file.
package epg

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html/charset"
)

// Limits of a programme file (section 13.2, K31-S-06). Tests lower them through Limits.
type Limits struct {
	// Packed is the largest file as fetched (200 MB).
	Packed int64
	// Unpacked is the largest file after unpacking (1 GB).
	Unpacked int64
	// Field is the longest text field; the rest is skipped, not loaded (64 KiB).
	Field int
	// Channels is the most channels read; further ones are skipped (50 000).
	Channels int
	// Programmes is the most programmes kept per channel in the window (2 000).
	Programmes int
}

// DefaultLimits are the limits of section 13.2.
var DefaultLimits = Limits{Packed: 200 << 20, Unpacked: 1 << 30, Field: 64 << 10, Channels: 50_000, Programmes: 2_000}

const (
	// maxTag is the longest start or end tag (with its attributes); a longer one is an error.
	maxTag = 64 << 10
	// maxEntity is the longest entity reference the field limiter keeps whole.
	maxEntity = 32
	// maxID and maxName bound a channel id and a display name, in characters.
	maxID   = 256
	maxName = 256
	// maxNames is the most display names kept per channel.
	maxNames = 16
	// Episode data of a programme (concept 32 section 7.7, K32-T-33): maxCategory bounds a category in
	// characters, maxCategories how many are kept; maxProgID bounds a dd_progid; maxEpisodeNum is the
	// longest episode-num read at all; maxSeason and maxEpisode bound the numbers (one-based).
	maxCategory   = 128
	maxCategories = 16
	maxProgID     = 128
	maxEpisodeNum = 64
	maxSeason     = 9999
	maxEpisode    = 99999
	// Window: programmes from 3 hours back to WindowAhead are kept (section 13.2).
	windowBack = 3 * time.Hour
	// upcoming is the span of rule 1 of section 13.3: a programme in the next 24 hours.
	upcoming = 24 * time.Hour
	// tvEnd is the end tag the file must end with.
	tvEnd = "</tv>"
)

// WindowAhead is how far ahead programmes are kept: 7 days (decision E-M24 of 21 December 2026,
// before 48 hours). The programme guide takes the same reach (live.guideMaxAhead).
const WindowAhead = 7 * 24 * time.Hour

// Errors of the reader. None carries text of the file.
var (
	// ErrTooLarge: the file is over Limits.Packed or, unpacked, over Limits.Unpacked.
	ErrTooLarge = errors.New("epg: programme file too large")
	// ErrTruncated: the file does not end with </tv> (cut off or no XMLTV).
	ErrTruncated = errors.New("epg: programme file truncated")
	// ErrSyntax: the file is no readable XML (also an unknown or wrong encoding, a tag over the
	// limit).
	ErrSyntax = errors.New("epg: programme file unreadable")
	// ErrGzip: the file starts like gzip but does not unpack.
	ErrGzip = errors.New("epg: programme file gzip broken")
)

// File is a programme file spooled to a temporary file. Remove it with Close.
type File struct {
	path   string
	gzip   bool
	limits Limits
}

// Spool copies r into a new temporary file in dir (at most limits.Packed bytes), recognises gzip
// by its content and checks that the file, unpacked at most limits.Unpacked bytes, ends with
// </tv>. Only then can it be read; a failed spool leaves nothing behind.
func Spool(ctx context.Context, r io.Reader, dir string, limits Limits) (*File, error) {
	f, err := os.CreateTemp(dir, "epg-*.tmp")
	if err != nil {
		return nil, fmt.Errorf("epg: temporary file: %w", err)
	}
	out := &File{path: f.Name(), limits: limits}
	fail := func(err error) (*File, error) {
		_ = f.Close()
		_ = os.Remove(out.path)
		return nil, err
	}
	n, err := io.Copy(f, io.LimitReader(ctxReader{ctx, r}, limits.Packed+1))
	if err != nil {
		return fail(fmt.Errorf("epg: download: %w", err))
	}
	if n > limits.Packed {
		return fail(ErrTooLarge)
	}
	if err := f.Close(); err != nil {
		return fail(fmt.Errorf("epg: temporary file: %w", err))
	}
	rc, gz, err := out.open(ctx)
	if err != nil {
		return fail(err)
	}
	out.gzip = gz
	tail := &tailBuffer{}
	_, err = io.Copy(tail, rc)
	_ = rc.Close()
	if err != nil {
		return fail(err)
	}
	if !bytes.HasSuffix(bytes.TrimRight(tail.b, " \t\r\n\x00"), []byte(tvEnd)) {
		return fail(ErrTruncated)
	}
	return out, nil
}

// Close removes the temporary file.
func (f *File) Close() error { return os.Remove(f.path) }

// open opens the file, unpacked when it is gzip, counted against limits.Unpacked.
func (f *File) open(ctx context.Context) (io.ReadCloser, bool, error) {
	file, err := os.Open(f.path)
	if err != nil {
		return nil, false, fmt.Errorf("epg: temporary file: %w", err)
	}
	br := bufio.NewReaderSize(file, 64<<10)
	var r io.Reader = br
	head, _ := br.Peek(2)
	gz := len(head) == 2 && head[0] == 0x1f && head[1] == 0x8b
	if gz {
		zr, err := gzip.NewReader(br)
		if err != nil {
			_ = file.Close()
			return nil, false, ErrGzip
		}
		r = gzipErrors{zr}
	}
	return readCloser{Reader: &limitReader{r: ctxReader{ctx, r}, left: f.limits.Unpacked}, Closer: file}, gz, nil
}

// Options of a read.
type Options struct {
	// Now places the window (3 hours back to WindowAhead) and the current programme.
	Now time.Time
	// Zone is the substitute zone of times without a zone; nil is UTC (the DTD).
	Zone *time.Location
	// Want says whose programmes are kept; nil keeps none (only the channels and their summary).
	Want func(channelID string) bool
}

// Guide is what a read found.
type Guide struct {
	Channels []Channel // in the order of the file
	// Capped: the file had more channels than Limits.Channels; the rest was skipped.
	Capped bool
}

// Channel is a channel of the programme data.
type Channel struct {
	ID    string
	Names []string
	// Upcoming: a programme runs now or starts within the next 24 hours (section 13.3 rule 1).
	Upcoming bool
	// Current is the title of the programme running at Now, "" when none (the evidence of a
	// suggestion, section 13.3 rule 3).
	Current string
	// Near are the programme running at Now, if one does, and those that start next within 24 hours, at
	// most nearMax, by start, with times and title only (concept 34 section 4.4: what runs on a channel
	// whose programmes are not kept). A missing end is the next start.
	Near []Programme
	// Programmes are kept only for channels Want accepts: cleaned, in the window, by start.
	Programmes []Programme
}

// Programme is one programme; times are UTC.
type Programme struct {
	Start, Stop                  time.Time
	Title, Subtitle, Description string
	// Episode data (concept 32 section 7.7, K32-T-33); each is empty (0, "", nil) when the file has
	// none that reads safely. Season and Episode are one-based, from episode-num xmltv_ns or, without
	// it, onscreen. SeriesID and EpisodeID come from episode-num dd_progid. Categories are in the order
	// of the file, Year comes from date. Ratings and pictures of the file are not kept (9.3, 10.4).
	Season, Episode     int
	EpisodeID, SeriesID string
	Categories          []string
	Year                int
}

// raw is a programme as read: Stop zero when the file names none.
type raw struct {
	Programme
	order int
}

// summary is what the reader keeps of a channel whose programmes it does not keep.
type summary struct {
	upcoming     bool
	currentStart time.Time
	current      string
	currentSet   bool
	running      *Programme  // the programme of current, nil when none runs
	next         []Programme // the first to start after now, by start
}

// nearMax is the most programmes of Channel.Near.
const nearMax = 4

// Read reads the file element by element (encoding/xml; HTML entities and the encodings of
// golang.org/x/net/html/charset are accepted, external entities are not resolved) and returns its
// channels and the cleaned programmes of the wanted ones. ctx bounds the run time of a read.
func (f *File) Read(ctx context.Context, opts Options) (*Guide, error) {
	rc, _, err := f.open(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	d := xml.NewDecoder(newFieldLimiter(rc, f.limits.Field))
	d.Strict = false // an unknown entity stays text; declared ones are never expanded
	d.Entity = xml.HTMLEntity
	d.CharsetReader = charset.NewReaderLabel

	loc := opts.Zone
	if loc == nil {
		loc = time.UTC
	}
	now := opts.Now.UTC()
	from, to := now.Add(-windowBack), now.Add(WindowAhead)
	g := &Guide{}
	index := map[string]int{}
	progs := map[string][]raw{}
	sums := map[string]*summary{}
	channel := func(id string) (int, bool) {
		if i, ok := index[id]; ok {
			return i, true
		}
		if len(g.Channels) >= f.limits.Channels {
			g.Capped = true
			return 0, false
		}
		index[id] = len(g.Channels)
		g.Channels = append(g.Channels, Channel{ID: id})
		sums[id] = &summary{}
		return index[id], true
	}
	order := 0
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, readErr(ctx, err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "channel":
			var c struct {
				Names []string `xml:"display-name"`
			}
			if err := d.DecodeElement(&c, &se); err != nil {
				return nil, readErr(ctx, err)
			}
			id := cleanText(attr(se, "id"), maxID)
			if id == "" {
				continue
			}
			i, ok := channel(id)
			if !ok {
				continue
			}
			for _, n := range c.Names {
				if n = cleanText(n, maxName); n != "" && len(g.Channels[i].Names) < maxNames && !slices.Contains(g.Channels[i].Names, n) {
					g.Channels[i].Names = append(g.Channels[i].Names, n)
				}
			}
		case "programme":
			var p struct {
				Titles     []string     `xml:"title"`
				Subtitles  []string     `xml:"sub-title"`
				Descs      []string     `xml:"desc"`
				Episodes   []episodeNum `xml:"episode-num"`
				Categories []string     `xml:"category"`
				Dates      []string     `xml:"date"`
			}
			if err := d.DecodeElement(&p, &se); err != nil {
				return nil, readErr(ctx, err)
			}
			id := cleanText(attr(se, "channel"), maxID)
			start, ok := parseTime(attr(se, "start"), loc)
			if id == "" || !ok {
				continue
			}
			stop, _ := parseTime(attr(se, "stop"), loc)
			if !stop.IsZero() && !stop.After(start) {
				continue // end before start is dropped (section 13.2)
			}
			r := raw{Programme: Programme{Start: start, Stop: stop,
				Title:       first(p.Titles, f.limits.Field),
				Subtitle:    first(p.Subtitles, f.limits.Field),
				Description: first(p.Descs, f.limits.Field)}, order: order}
			order++
			if r.Title == "" {
				continue
			}
			if _, ok := channel(id); !ok {
				continue
			}
			sums[id].add(r, now)
			if opts.Want == nil || !opts.Want(id) {
				continue
			}
			// Keep what can touch the window; a programme without an end may reach into it from
			// up to a day before.
			if start.Before(to) && (stop.After(from) || (stop.IsZero() && start.After(from.Add(-upcoming)))) &&
				len(progs[id]) < 2*f.limits.Programmes {
				// The episode data only of a programme that is kept: the mapping run (Want nil) and
				// the programmes dropped above never pay for it.
				r.Season, r.Episode = episodeNumbers(p.Episodes)
				r.SeriesID, r.EpisodeID = progID(p.Episodes)
				r.Categories = categories(p.Categories)
				r.Year = year(p.Dates)
				progs[id] = append(progs[id], r)
			}
		}
	}
	for i := range g.Channels {
		c := &g.Channels[i]
		s := sums[c.ID]
		c.Upcoming = s.upcoming
		c.Current = s.current
		c.Near = s.near()
		if ps, ok := progs[c.ID]; ok {
			c.Programmes = clean(ps, from, to, f.limits.Programmes)
		}
	}
	return g, nil
}

// add takes a programme into the summary: whether one runs now or starts within 24 hours, and
// the title of the one that started last before now (on the same start the last entry wins).
func (s *summary) add(r raw, now time.Time) {
	running := !r.Start.After(now) && (r.Stop.IsZero() || r.Stop.After(now))
	if running || (r.Start.After(now) && r.Start.Before(now.Add(upcoming))) {
		s.upcoming = true
	}
	if r.Start.After(now) {
		s.addNext(r, now)
		return
	}
	if s.currentSet && r.Start.Before(s.currentStart) {
		return
	}
	s.currentSet, s.currentStart = true, r.Start
	s.current, s.running = "", nil
	if running {
		s.current = cleanText(r.Title, maxName)
		s.running = &Programme{Start: r.Start, Stop: r.Stop, Title: s.current}
	}
}

// addNext keeps r when it is one of the first to start after now (on the same start the last entry
// wins).
func (s *summary) addNext(r raw, now time.Time) {
	if !r.Start.Before(now.Add(upcoming)) || (len(s.next) == nearMax && !r.Start.Before(s.next[nearMax-1].Start)) {
		return
	}
	p := Programme{Start: r.Start, Stop: r.Stop, Title: cleanText(r.Title, maxName)}
	i, found := slices.BinarySearchFunc(s.next, p, func(a, b Programme) int { return a.Start.Compare(b.Start) })
	if found {
		s.next[i] = p
		return
	}
	s.next = slices.Insert(s.next, i, p)
	s.next = s.next[:min(len(s.next), nearMax)]
}

// near is Channel.Near: a missing end is the next start, an overlap is cut there; the last one without
// an end is left out.
func (s *summary) near() []Programme {
	ps := s.next
	if s.running != nil {
		ps = append([]Programme{*s.running}, ps...)
	}
	out := make([]Programme, 0, min(len(ps), nearMax))
	for i, p := range ps[:min(len(ps), nearMax)] {
		if i+1 < len(ps) && (p.Stop.IsZero() || p.Stop.After(ps[i+1].Start)) {
			p.Stop = ps[i+1].Start
		}
		if !p.Stop.IsZero() {
			out = append(out, p)
		}
	}
	return out
}

// clean applies the rules of section 13.2 to the programmes of one channel: on the same start the
// last entry wins, a missing end is the next start, an overlap is cut at the next start, gaps stay
// gaps; then the window and at most max programmes.
func clean(ps []raw, from, to time.Time, max int) []Programme {
	slices.SortStableFunc(ps, func(a, b raw) int {
		if c := a.Start.Compare(b.Start); c != 0 {
			return c
		}
		return a.order - b.order
	})
	var dedup []raw
	for _, p := range ps {
		if n := len(dedup); n > 0 && dedup[n-1].Start.Equal(p.Start) {
			dedup[n-1] = p
			continue
		}
		dedup = append(dedup, p)
	}
	out := make([]Programme, 0, len(dedup))
	for i, p := range dedup {
		if i+1 < len(dedup) {
			next := dedup[i+1].Start
			if p.Stop.IsZero() || p.Stop.After(next) {
				p.Stop = next
			}
		}
		if p.Stop.IsZero() || !p.Stop.After(from) || !p.Start.Before(to) {
			continue
		}
		out = append(out, p.Programme)
		if len(out) == max {
			break
		}
	}
	return out
}

// parseTime reads an XMLTV time: YYYYMMDDhhmmss (also without seconds, minutes or the time of day)
// with an optional zone «+hhmm», «-hhmm» or «Z»; without one the time is in loc.
func parseTime(s string, loc *time.Location) (time.Time, bool) {
	s = strings.TrimSpace(s)
	digits, zone := s, ""
	if i := strings.IndexAny(s, " +-Z"); i >= 0 {
		digits, zone = s[:i], strings.TrimSpace(s[i:])
	}
	if len(digits) < 8 || len(digits) > 14 || len(digits)%2 != 0 {
		return time.Time{}, false
	}
	var v [6]int // year, month, day, hour, minute, second
	for i, lo := 0, 0; lo < len(digits); i++ {
		hi := lo + 2
		if i == 0 {
			hi = 4
		}
		n, err := strconv.Atoi(digits[lo:hi])
		if err != nil || n < 0 {
			return time.Time{}, false
		}
		v[i], lo = n, hi
	}
	if v[1] < 1 || v[1] > 12 || v[2] < 1 || v[2] > 31 || v[3] > 23 || v[4] > 59 || v[5] > 59 {
		return time.Time{}, false
	}
	switch {
	case zone == "":
	case zone == "Z":
		loc = time.UTC
	case len(zone) == 5 && (zone[0] == '+' || zone[0] == '-'):
		h, err1 := strconv.Atoi(zone[1:3])
		m, err2 := strconv.Atoi(zone[3:5])
		if err1 != nil || err2 != nil || h > 14 || m > 59 {
			return time.Time{}, false
		}
		off := (h*60 + m) * 60
		if zone[0] == '-' {
			off = -off
		}
		loc = time.FixedZone("", off)
	default:
		return time.Time{}, false
	}
	return time.Date(v[0], time.Month(v[1]), v[2], v[3], v[4], v[5], 0, loc).UTC(), true
}

func attr(se xml.StartElement, name string) string {
	for _, a := range se.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// first is the first non-empty text, cleaned and cut to max bytes.
func first(ts []string, max int) string {
	for _, t := range ts {
		if t = cleanBlock(t, max); t != "" {
			return t
		}
	}
	return ""
}

// cleanText makes a one-line text plain (K31-S-05): control and format characters (among them the
// direction marks) go, white space runs become one space, at most max characters.
func cleanText(s string, max int) string {
	var b strings.Builder
	space := false
	n := 0
	for _, r := range s {
		switch {
		case r == utf8.RuneError, unicode.Is(unicode.Cf, r), unicode.Is(unicode.Co, r):
			continue
		case unicode.IsSpace(r) || unicode.IsControl(r):
			space = b.Len() > 0
			continue
		}
		if n >= max {
			break
		}
		if space {
			b.WriteByte(' ')
			n++
			space = false
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

// cleanBlock is cleanText for a text with lines (a description): line breaks stay (at most two in
// a row), other white space runs become one space, at most max bytes on a character boundary.
func cleanBlock(s string, max int) string {
	var b strings.Builder
	space, breaks := false, 0
	for _, r := range s {
		switch {
		case r == utf8.RuneError, unicode.Is(unicode.Cf, r), unicode.Is(unicode.Co, r):
			continue
		case r == '\n':
			if b.Len() > 0 {
				breaks++
			}
			space = false
			continue
		case unicode.IsSpace(r) || unicode.IsControl(r):
			space = b.Len() > 0 && breaks == 0
			continue
		}
		sep := ""
		switch {
		case breaks > 0:
			sep = strings.Repeat("\n", min(breaks, 2))
		case space:
			sep = " "
		}
		if b.Len()+len(sep)+utf8.RuneLen(r) > max {
			break
		}
		b.WriteString(sep)
		b.WriteRune(r)
		space, breaks = false, 0
	}
	return b.String()
}

// readErr is the class of a decoder error: the end of ctx, a limit, or ErrSyntax.
func readErr(ctx context.Context, err error) error {
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, ErrTooLarge), errors.Is(err, ErrGzip), errors.Is(err, ErrSyntax):
		return err
	}
	var se *xml.SyntaxError
	if errors.As(err, &se) {
		return fmt.Errorf("%w (line %d)", ErrSyntax, se.Line)
	}
	return ErrSyntax
}

// ctxReader ends a read when ctx ends (the run time limit of an import).
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// limitReader fails with ErrTooLarge after left bytes.
type limitReader struct {
	r    io.Reader
	left int64
}

func (l *limitReader) Read(p []byte) (int, error) {
	if l.left < 0 {
		return 0, ErrTooLarge
	}
	if int64(len(p)) > l.left+1 {
		p = p[:l.left+1]
	}
	n, err := l.r.Read(p)
	l.left -= int64(n)
	if l.left < 0 {
		return 0, ErrTooLarge
	}
	return n, err
}

// gzipErrors turns the errors of a broken gzip stream into ErrGzip.
type gzipErrors struct{ r io.Reader }

func (g gzipErrors) Read(p []byte) (int, error) {
	n, err := g.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		err = ErrGzip
	}
	return n, err
}

type readCloser struct {
	io.Reader
	io.Closer
}

// tailBuffer keeps the last bytes written to it.
type tailBuffer struct{ b []byte }

func (t *tailBuffer) Write(p []byte) (int, error) {
	const keep = 256
	t.b = append(t.b, p[max(0, len(p)-keep):]...)
	if len(t.b) > keep {
		t.b = t.b[len(t.b)-keep:]
	}
	return len(p), nil
}
