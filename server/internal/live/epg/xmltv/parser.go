package xmltv

import (
	"bufio"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type parser struct {
	o        Options
	lim      Limits
	sink     Sink
	ctx      context.Context
	rep      Report
	unpacked *countReader
	failed   *Error // first error of a reader below the decoder
	utf16    bool
	span     *span
	dec      *xml.Decoder
	tokens   int

	shift    int64 // ms
	from, to int64 // window, ms
	lang     string

	channels map[string]*chanState
	order    []*chanState // in the order of first appearance, for a stable end of the parse
	elements int          // outside <programme>
	depth    int          // of the element being read
}

// chanState holds what the rules of 09 section 4 need from the programmes of one channel before:
// the programmes that wait for the next start (it may give them their end, it may overlap
// them), the previous programme in the file, and the counts per UTC day.
type chanState struct {
	declared  bool
	pending   []Programme // all with the same start
	hasPrev   bool
	prevStart int64 // ms
	prevEnd   int64 // ms; the start when the end is not known yet
	days      map[int64]int
}

const maxPending = 64 // programmes with the same start held at once

func newParser(o Options, sink Sink) *parser {
	p := &parser{o: o, lim: o.Limits.withDefaults(), sink: sink, channels: map[string]*chanState{}}
	p.shift = int64(min(max(o.ShiftMinutes, -maxShift), maxShift)) * 60_000
	now := o.Now
	if now.IsZero() {
		now = time.Now()
	}
	days := o.Days
	if days == 0 {
		days = 7
	}
	days = min(max(days, 1), 14)
	back := o.LookbackHours
	if back == 0 {
		back = 24
	}
	back = min(max(back, 6), 72)
	p.from = now.Add(-time.Duration(back) * time.Hour).UnixMilli()
	p.to = now.Add(time.Duration(days) * 24 * time.Hour).UnixMilli()
	p.lang = strings.ToLower(strings.TrimSpace(o.Lang))
	return p
}

// run is the token loop (09 3.3): only <channel> and <programme> below <tv> are read into
// values; everything else is passed over within the limits.
func (p *parser) run(r io.Reader) error {
	cf := &controlFilter{r: bufio.NewReaderSize(p.decodeBOM(r), 64<<10), p: p}
	p.span = &span{max: p.lim.MaxElementBytes}
	p.span.raw = &spanReader{s: p.span, r: bufio.NewReaderSize(cf, 64<<10), counting: true}
	d := xml.NewDecoder(p.span.raw)
	d.Strict = true
	d.Entity = xml.HTMLEntity
	d.CharsetReader = p.charsetReader
	p.dec = d
	if p.rep.Charset == "" {
		p.rep.Charset = "utf-8"
	}
	root, content := false, false
loop:
	for {
		if p.depth <= 1 {
			p.span.mark = p.span.n
		}
		tok, err := p.token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if cd, ok := tok.(xml.CharData); !ok || len(bytes.TrimSpace(cd)) > 0 {
			content = true
		}
		switch t := tok.(type) {
		case xml.StartElement:
			p.depth++
			if p.depth > p.lim.MaxDepth {
				return p.at(CodeTooDeep)
			}
			switch {
			case p.depth == 1:
				if t.Name.Local != "tv" {
					return p.at(CodeNotXMLTV)
				}
				root = true
			case p.depth == 2 && t.Name.Local == "programme":
				err = p.programme(t)
				p.depth--
			case p.depth == 2 && t.Name.Local == "channel":
				err = p.channel(t)
				p.depth--
			default:
				err = p.countElement()
			}
			if errors.Is(err, io.EOF) {
				break loop // only in Partial mode: the file ends inside the element, which is left out
			}
			if err != nil {
				return err
			}
		case xml.EndElement:
			p.depth--
			if p.depth == 0 {
				break loop // the end of <tv>: whatever follows is not read
			}
		case xml.Comment, xml.Directive, xml.ProcInst:
			if err = p.directive(); err != nil {
				return err
			}
		}
	}
	switch {
	case !content:
		return fail(CodeEmpty)
	case !root && p.rep.Cut:
		return nil
	case !root:
		return p.at(CodeNotXMLTV)
	}
	return p.flushAll()
}

// token reads the next token and turns its errors into codes; io.EOF is the end of the input
// (in Partial mode also an early end).
func (p *parser) token() (xml.Token, error) {
	p.tokens++
	if p.tokens&1023 == 0 {
		if err := ctxErr(p.ctx); err != nil {
			return nil, err
		}
	}
	t, err := p.dec.Token()
	if err == nil {
		return t, nil
	}
	if errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, io.EOF
	}
	off := p.dec.InputOffset()
	var e *Error
	switch {
	case errors.As(err, &e):
	case p.failed != nil:
		e = p.failed
	default:
		var se *xml.SyntaxError
		if errors.As(err, &se) && strings.HasPrefix(se.Msg, "unexpected EOF") {
			if p.o.Partial {
				p.rep.Cut = true
				return nil, io.EOF
			}
			return nil, &Error{Code: CodeTruncated, Offset: off}
		}
		return nil, &Error{Code: CodeXMLInvalid, Offset: off}
	}
	c := *e
	if c.Offset < 0 && c.Code != CodeTimeout && c.Code != CodeCancelled {
		c.Offset = off
	}
	return nil, &c
}

func (p *parser) at(code string) error { return &Error{Code: code, Offset: p.dec.InputOffset()} }

func (p *parser) directive() error {
	p.rep.Counts.Directives++
	if p.rep.Counts.Directives > p.lim.MaxDirectives {
		return p.at(CodeTooManyDirectives)
	}
	return nil
}

func (p *parser) countElement() error {
	p.elements++
	if p.elements > p.lim.MaxElements {
		return p.at(CodeTooManyElements)
	}
	return nil
}

// children reads the content of the element just started (at depth p.depth) and calls child for
// every direct child element; child must read that child to its end (p.text or p.skip).
func (p *parser) children(child func(xml.StartElement) error) error {
	for {
		tok, err := p.token()
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			p.depth++
			if p.depth > p.lim.MaxDepth {
				return p.at(CodeTooDeep)
			}
			err = child(t)
			p.depth--
			if err != nil {
				return err
			}
		case xml.EndElement:
			return nil
		case xml.Comment, xml.Directive, xml.ProcInst:
			if err = p.directive(); err != nil {
				return err
			}
		}
	}
}

// text reads the element just started to its end and returns its direct character data;
// nested elements are passed over. countAll counts every nested element against MaxElements.
func (p *parser) text(countAll bool) (string, error) {
	var b strings.Builder
	level := 0
	for {
		tok, err := p.token()
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			level++
			if p.depth+level > p.lim.MaxDepth {
				return "", p.at(CodeTooDeep)
			}
			if countAll {
				if err = p.countElement(); err != nil {
					return "", err
				}
			}
		case xml.EndElement:
			if level == 0 {
				return b.String(), nil
			}
			level--
		case xml.CharData:
			if level == 0 {
				b.Write(t)
			}
		case xml.Comment, xml.Directive, xml.ProcInst:
			if err = p.directive(); err != nil {
				return "", err
			}
		}
	}
}

func (p *parser) skip(countAll bool) error {
	_, err := p.text(countAll)
	return err
}

func attr(t xml.StartElement, name string) (string, bool) {
	for _, a := range t.Attr {
		if a.Name.Local == name && a.Name.Space == "" {
			return a.Value, true
		}
	}
	return "", false
}

// channel reads a <channel> element.
func (p *parser) channel(t xml.StartElement) error {
	if err := p.countElement(); err != nil {
		return err
	}
	id, _ := attr(t, "id")
	id = strings.TrimSpace(id)
	c := Channel{ID: id}
	err := p.children(func(ch xml.StartElement) error {
		if err := p.countElement(); err != nil {
			return err
		}
		switch ch.Name.Local {
		case "display-name":
			s, err := p.text(true)
			if err != nil {
				return err
			}
			if n := p.clean(s, MaxTitle, true); n != "" && len(c.Names) < MaxNames {
				c.Names = append(c.Names, n)
			}
			return nil
		case "icon":
			if src, ok := attr(ch, "src"); ok && c.Icon == "" {
				c.Icon = p.url(src)
			}
		}
		return p.skip(true)
	})
	if err != nil {
		return err
	}
	switch st := p.channels[id]; {
	case id == "" || len(id) > MaxChannelID || !utf8.ValidString(id):
		p.rep.Counts.BadChannels++
		return nil
	case st != nil && st.declared:
		p.rep.Counts.DuplicateChannels++
		return nil
	case st != nil:
		st.declared = true
	default:
		p.newChannel(id).declared = true
	}
	p.rep.Channels++
	if p.sink.Channel != nil {
		return p.sink.Channel(c)
	}
	return nil
}

// texts are the language variants of one field.
type texts []struct{ lang, text string }

func (ts *texts) add(t xml.StartElement, s string) {
	if len(*ts) < 32 {
		l, _ := attr(t, "lang")
		*ts = append(*ts, struct{ lang, text string }{strings.ToLower(strings.TrimSpace(l)), s})
	}
}

// pick returns the variant in the preferred language, else the first (09 section 4).
func (ts texts) pick(lang string) string {
	if len(ts) == 0 {
		return ""
	}
	if lang != "" {
		for _, t := range ts {
			if sameLang(t.lang, lang) {
				return t.text
			}
		}
	}
	return ts[0].text
}

func sameLang(a, b string) bool {
	pa, _, _ := strings.Cut(a, "-")
	pb, _, _ := strings.Cut(b, "-")
	return a == b || pa != "" && pa == pb
}

// raw is a <programme> as read, before the rules.
type raw struct {
	start, stop, channel string
	hasStop              bool
	title, sub, desc     texts
	cats                 texts
	ns, onscreen, progID string
	icon                 string
	isNew, rerun         bool
	date                 string
}

// programme reads a <programme> element and applies the rules of 09 section 4.
func (p *parser) programme(t xml.StartElement) error {
	id, _ := attr(t, "channel")
	id = strings.TrimSpace(id)
	st := p.channels[id]
	declared := st != nil && st.declared
	switch {
	case p.sink.Wanted != nil && (id == "" || !p.sink.Wanted(id)):
		if declared {
			p.rep.Counts.Unmapped++
		} else {
			p.rep.Counts.UnknownChannel++
		}
		return p.skip(false)
	case p.sink.Wanted == nil && !declared:
		p.rep.Counts.UnknownChannel++
		return p.skip(false)
	}
	var r raw
	r.channel = id
	r.start, _ = attr(t, "start")
	r.stop, r.hasStop = attr(t, "stop")
	err := p.children(func(ch xml.StartElement) error {
		var dst *texts
		switch ch.Name.Local {
		case "title":
			dst = &r.title
		case "sub-title":
			dst = &r.sub
		case "desc":
			dst = &r.desc
		case "category":
			dst = &r.cats
		case "episode-num":
			sys, _ := attr(ch, "system")
			s, err := p.text(false)
			if err != nil {
				return err
			}
			switch strings.ToLower(strings.TrimSpace(sys)) {
			case "xmltv_ns":
				r.ns = first(r.ns, s)
			case "onscreen":
				r.onscreen = first(r.onscreen, s)
			case "dd_progid":
				r.progID = first(r.progID, s)
			}
			return nil
		case "icon":
			if src, ok := attr(ch, "src"); ok && r.icon == "" {
				r.icon = src
			}
		case "new":
			r.isNew = true
		case "previously-shown":
			r.rerun = true
		case "date":
			s, err := p.text(false)
			r.date = s
			return err
		}
		if dst == nil {
			return p.skip(false)
		}
		s, err := p.text(false)
		if err == nil {
			dst.add(ch, s)
		}
		return err
	})
	if err != nil {
		return err
	}
	if st == nil {
		st = p.newChannel(id)
	}
	return p.rules(st, &r)
}

func (p *parser) newChannel(id string) *chanState {
	st := &chanState{}
	p.channels[id] = st
	p.order = append(p.order, st)
	return st
}

func first(have, s string) string {
	if have != "" {
		return have
	}
	return s
}

// rules turns a raw programme into a Programme (09 section 4) and hands it to the channel's
// queue.
func (p *parser) rules(st *chanState, r *raw) error {
	c := &p.rep.Counts
	pr := Programme{Channel: r.channel}
	pr.Title = p.clean(r.title.pick(p.lang), MaxTitle, true)
	if pr.Title == "" {
		c.NoTitle++
		return nil
	}
	sw, err := parseWall(r.start)
	if err != nil {
		c.BadStart++
		return nil
	}
	first, second, res := resolve(sw, p.o.Zone)
	start := first
	switch res {
	case resGap:
		pr.Flags |= FlagTimeDerived
	case resAmbiguous:
		pr.Flags |= FlagTimeAmbiguous
		// The first reading, unless it starts before the end of the programme before it on the
		// channel; then the second.
		if st.hasPrev && first*1000+p.shift < st.prevEnd {
			start = second
		}
	}
	start = start*1000 + p.shift
	stop := int64(0)
	hasStop := false
	if r.hasStop {
		if ew, werr := parseWall(r.stop); werr != nil {
			c.BadStop++
		} else {
			f, s, eres := resolve(ew, p.o.Zone)
			e := f
			switch eres {
			case resGap:
				pr.Flags |= FlagTimeDerived
			case resAmbiguous:
				pr.Flags |= FlagTimeAmbiguous
				if f*1000+p.shift <= start {
					e = s
				}
			}
			stop, hasStop = e*1000+p.shift, true
		}
	}
	if p.shift != 0 {
		pr.Flags |= FlagShifted
	}
	if hasStop {
		switch d := stop - start; {
		case d <= 0:
			c.StopNotAfterStart++
			return nil
		case d > MaxProgramme.Milliseconds():
			c.TooLong++
			return nil
		}
		pr.Stop = time.UnixMilli(stop).UTC()
	}
	pr.Start = time.UnixMilli(start).UTC()
	pr.TitleNorm = NormTitle(pr.Title)
	pr.Subtitle = p.clean(r.sub.pick(p.lang), MaxTitle, true)
	pr.Description = p.clean(r.desc.pick(p.lang), MaxDescription, false)
	pr.Categories = p.categories(r.cats)
	pr.EpisodeNS = p.clean(r.ns, MaxTitle, true)
	pr.EpisodeOnscreen = p.clean(r.onscreen, MaxTitle, true)
	pr.ExtProgID = p.clean(r.progID, MaxTitle, true)
	pr.Icon = p.url(r.icon)
	pr.New, pr.Rerun = r.isNew, r.rerun
	pr.Year = year(r.date)
	return p.queue(st, pr)
}

// categories keeps the genres in the preferred language (or in the language of the first),
// trimmed, at most 10 (09 8.5).
func (p *parser) categories(ts texts) []string {
	if len(ts) == 0 {
		return nil
	}
	lang := ts[0].lang
	if p.lang != "" {
		for _, t := range ts {
			if sameLang(t.lang, p.lang) {
				lang = t.lang
				break
			}
		}
	}
	var out []string
	for _, t := range ts {
		if t.lang != lang {
			continue
		}
		s := p.clean(t.text, MaxTitle, true)
		if s == "" {
			continue
		}
		if len(out) == MaxCategories {
			p.rep.Counts.DroppedCategories++
			continue
		}
		out = append(out, s)
	}
	return out
}

func year(s string) int {
	s = strings.TrimSpace(s)
	if len(s) < 4 {
		return 0
	}
	y, err := strconv.Atoi(s[:4])
	if err != nil || y < 1800 || y > 2200 {
		return 0
	}
	return y
}

// clean removes control characters but tab and line feed (single lines also lose those), trims
// and cuts to max runes, counting both.
func (p *parser) clean(s string, maxRunes int, line bool) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "�")
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			if line {
				r = ' '
			} else if r == '\r' {
				continue
			}
		case unicode.IsControl(r):
			p.rep.Counts.ControlChars++
			continue
		}
		b.WriteRune(r)
	}
	s = strings.TrimSpace(b.String())
	if line {
		s = strings.Join(strings.Fields(s), " ")
	}
	if utf8.RuneCountInString(s) > maxRunes {
		p.rep.Counts.TruncatedFields++
		s = strings.TrimSpace(string([]rune(s)[:maxRunes]))
	}
	return s
}

// url keeps an http(s) address of at most MaxURL bytes; anything else is dropped and counted.
func (p *parser) url(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if len(s) > MaxURL || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		p.rep.Counts.DroppedURLs++
		return ""
	}
	return s
}

// queue holds pr until the next start of its channel is known (09 section 4): that start gives a
// missing end ("Ende = Start der nächsten Sendung", at most 24 h later) and shows overlaps; exact
// duplicates among programmes with the same start are dropped. A programme that comes before
// the held ones in time (a file not in order) is checked against them and passes on at once.
func (p *parser) queue(st *chanState, pr Programme) error {
	start := pr.Start.UnixMilli()
	end := start
	if !pr.Stop.IsZero() {
		end = pr.Stop.UnixMilli()
	}
	st.hasPrev, st.prevStart, st.prevEnd = true, start, end
	if len(st.pending) == 0 {
		st.pending = append(st.pending, pr)
		return nil
	}
	held := st.pending[0].Start.UnixMilli()
	switch {
	case start == held:
		for i := range st.pending {
			q := &st.pending[i]
			if q.Stop.Equal(pr.Stop) && q.Title == pr.Title {
				p.rep.Counts.Duplicate++
				return nil
			}
		}
		pr.Flags |= FlagOverlap
		for i := range st.pending {
			st.pending[i].Flags |= FlagOverlap
		}
		if len(st.pending) < maxPending {
			st.pending = append(st.pending, pr)
			return nil
		}
		return p.emit(st, pr)
	case start > held:
		if err := p.resolvePending(st, start, &pr); err != nil {
			return err
		}
		st.pending = append(st.pending[:0], pr)
		return nil
	}
	// Before the held programmes in time.
	if pr.Stop.IsZero() && held-start <= MaxProgramme.Milliseconds() {
		pr.Stop = time.UnixMilli(held).UTC()
		pr.Flags |= FlagEndDerived
	}
	if !pr.Stop.IsZero() && pr.Stop.UnixMilli() > held {
		pr.Flags |= FlagOverlap
		for i := range st.pending {
			st.pending[i].Flags |= FlagOverlap
		}
	}
	return p.emit(st, pr)
}

// resolvePending gives the held programmes their end from next (the start of the next one) and
// passes them on.
func (p *parser) resolvePending(st *chanState, next int64, nextPr *Programme) error {
	for i := range st.pending {
		q := st.pending[i]
		s := q.Start.UnixMilli()
		if q.Stop.IsZero() && next-s <= MaxProgramme.Milliseconds() {
			q.Stop = time.UnixMilli(next).UTC()
			q.Flags |= FlagEndDerived
		}
		if !q.Stop.IsZero() && q.Stop.UnixMilli() > next {
			q.Flags |= FlagOverlap
			if nextPr != nil {
				nextPr.Flags |= FlagOverlap
			}
		}
		if err := p.emit(st, q); err != nil {
			return err
		}
	}
	st.pending = st.pending[:0]
	return nil
}

// flushAll passes on what still waits at the end of the file: without a stop the end is
// unknown.
func (p *parser) flushAll() error {
	for _, st := range p.order {
		if err := p.resolvePending(st, 1<<62, nil); err != nil {
			return err
		}
	}
	return nil
}

// emit applies the window and the caps and hands pr to the Sink.
func (p *parser) emit(st *chanState, pr Programme) error {
	c := &p.rep.Counts
	start := pr.Start.UnixMilli()
	end := start
	if pr.Stop.IsZero() {
		pr.Flags |= FlagEndUnknown
	} else {
		end = pr.Stop.UnixMilli()
	}
	if start >= p.to || end <= p.from {
		c.OutOfWindow++
		return nil
	}
	day := floorDiv(start, 86_400_000)
	if st.days == nil {
		st.days = map[int64]int{}
	}
	if st.days[day] >= p.lim.MaxPerChannelDay {
		c.OverDayLimit++
		return nil
	}
	if p.o.MaxProgrammes > 0 && p.rep.Programmes >= p.o.MaxProgrammes {
		c.OverTotalLimit++
		return nil
	}
	st.days[day]++
	p.rep.Programmes++
	f := pr.Flags
	count := func(flag Flags, n *int) {
		if f&flag != 0 {
			*n++
		}
	}
	count(FlagEndDerived, &c.EndDerived)
	count(FlagEndUnknown, &c.EndUnknown)
	count(FlagTimeDerived, &c.TimeDerived)
	count(FlagTimeAmbiguous, &c.TimeAmbiguous)
	count(FlagShifted, &c.Shifted)
	count(FlagOverlap, &c.Overlap)
	if !pr.Stop.IsZero() && end-start < shortProgramme.Milliseconds() {
		c.VeryShort++
	}
	if p.sink.Programme != nil {
		return p.sink.Programme(pr)
	}
	return nil
}

func floorDiv(a, b int64) int64 {
	q := a / b
	if a%b != 0 && a < 0 {
		q--
	}
	return q
}
