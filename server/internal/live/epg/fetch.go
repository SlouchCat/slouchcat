package epg

import (
	"bufio"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/epg/xmltv"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The fetch of the file of a source (09 2.3, 3.2): a url source through the dialer of its own
// fixed targets, an xtream source through its input source (catalog.EPGDialer), both with
// Accept-Encoding identity (the packing is read from the bytes, 09 2.2) and conditional with
// If-None-Match and If-Modified-Since. The body goes as it comes into source-<id>.bin.part; the
// import renames it to source-<id>.bin once it is applied (or to .held), so a broken file never
// replaces the file of the current programme data.

const (
	maxPacked    = 1 << 30 // as it comes, the limit of xmltv.DefaultLimits.MaxPacked (09 12)
	testReadMax  = 5 << 20 // «Quelle testen» reads the first 5 MiB
	maxSamples   = 5
	maxOffsets   = 10
	offsetWindow = 64 << 20 // unpacked bytes the test scans for offsets
	// The test shows the widest window of the guide settings (09 2.6, 2.7).
	xmltvMaxDays     = 14
	xmltvMaxLookback = 72
)

// Codes of a run besides those of the fetcher and the parser (live_epg_imports.error, a-z0-9_).
const (
	codeAccessMissing = "access_missing"
	codeFileMissing   = "file_missing"
	codeInterrupted   = "interrupted"
	codeReserve       = "disk_reserve"
	codeZone          = "zone_unknown"
	codeUnreachable   = "unreachable"
	codeInternal      = "internal"
)

// fetched is a fetch: a 304 (notModified) or a complete file in part with its checksum.
type fetched struct {
	notModified bool
	part        string
	sha         string
	bytes       int64
	etag, lm    string
}

// fetchCode is the stable code of a failed fetch.
func fetchCode(err error) string {
	var fe *catalog.FetchError
	switch {
	case errors.As(err, &fe):
		return fe.Code
	case errors.Is(err, errAccessMissing):
		return codeAccessMissing
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	}
	return codeUnreachable
}

var errAccessMissing = errors.New("live epg: access missing")

// sourceURL decrypts the address of a url source; errAccessMissing for the placeholder of a
// backup without secrets (RD-08) or a value this key cannot read.
func (s *Service) sourceURL(r liveq.LiveEpgSource) (string, error) {
	if !r.UrlEnc.Valid {
		return "", errAccessMissing
	}
	plain, err := s.keys.DecryptBound(r.UrlEnc.String, secrets.Binding{Table: tableSources, Column: "url_enc", Row: r.ID})
	if err != nil {
		return "", errAccessMissing
	}
	return plain, nil
}

// fetch gets the file of a url or xtream source into source-<id>.bin.part; conditional sends the
// stored validators.
func (s *Service) fetch(ctx context.Context, r liveq.LiveEpgSource, conditional bool) (*fetched, error) {
	req := catalog.EPGFetch{MaxBytes: maxPacked}
	if conditional {
		req.ETag, req.LastModified = r.Etag.String, r.LastModified.String
	}
	var resp *catalog.Response
	var err error
	switch r.Kind {
	case kindURL:
		if req.URL, err = s.sourceURL(r); err != nil {
			return nil, err
		}
		resp, err = s.targets.FetchEPG(ctx, r.ID, req)
	case kindXtream:
		resp, err = s.targets.FetchXtreamEPG(ctx, r.InputSourceID.Int64, req)
		if errors.Is(err, model.ErrNotFound) {
			err = errAccessMissing
		}
	default:
		return nil, fmt.Errorf("live epg: source %d of kind %s is not fetched", r.ID, r.Kind)
	}
	if err != nil {
		return nil, err
	}
	if resp.NotModified {
		return &fetched{notModified: true, etag: resp.ETag, lm: resp.LastModified}, nil
	}
	defer func() { _ = resp.Body.Close() }()
	part := s.sourceFile(r.ID) + ".part"
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) //nolint:gosec // G304: below <cache>/live/epg, the name is the id
	if err != nil {
		return nil, fmt.Errorf("live epg: cache file: %w", err)
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), &ctxReader{ctx: ctx, r: resp.Body})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(part)
		return nil, err
	}
	return &fetched{part: part, sha: hex.EncodeToString(h.Sum(nil)), bytes: n, etag: resp.ETag, lm: resp.LastModified}, nil
}

// ctxReader ends a copy when ctx ends (an import whose targets changed, a pause).
type ctxReader struct {
	ctx context.Context //nolint:containedctx // the context of the one copy
	r   io.Reader
}

func (c *ctxReader) Read(b []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(b)
}

// TestEPGSource reads at most the first 5 MiB of a new (epgSourceID 0) or an existing source with
// the fields of w over the stored ones, and stores nothing (testLiveEpgSource). The result names
// the packing, the numbers, the time span, the offsets the file writes and «laut dieser Quelle
// läuft jetzt …» for up to five channels with the time zone and the shift of the request.
func (s *Service) TestEPGSource(ctx context.Context, epgSourceID int64, w model.LiveEPGSourceWrite) (model.LiveEPGSourceTest, error) {
	var cur *liveq.LiveEpgSource
	if epgSourceID != 0 {
		r, err := s.read.GetLiveEPGSource(ctx, epgSourceID)
		if err != nil {
			return model.LiveEPGSourceTest{}, notFound(err)
		}
		cur = &r
	}
	in, err := s.resolveWrite(ctx, epgSourceID, w, cur)
	if err != nil {
		return model.LiveEPGSourceTest{}, err
	}
	if err := s.testSlot(); err != nil {
		return model.LiveEPGSourceTest{}, err
	}
	defer s.testDone()
	data, truncated, res := s.testRead(ctx, in, cur)
	if res != nil {
		return *res, nil
	}
	return s.testParse(ctx, in, data, truncated), nil
}

// testRead reads the first 5 MiB of the source; res is the result of a failure.
func (s *Service) testRead(ctx context.Context, in *sourceInput, cur *liveq.LiveEpgSource) (data []byte, truncated bool, res *model.LiveEPGSourceTest) {
	fail := func(code string, hint *model.LiveLocalHint) ([]byte, bool, *model.LiveEPGSourceTest) {
		return nil, false, &model.LiveEPGSourceTest{Result: "error", Error: testCode(code), LocalHint: hint}
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var body io.ReadCloser
	switch in.kind {
	case kindFile:
		p := ""
		if in.uploadID != "" {
			p, _ = s.uploadFile(in.uploadID)
		} else if cur != nil {
			p = s.sourceFile(cur.ID)
		}
		f, err := os.Open(p)
		if p == "" || err != nil {
			return fail(codeFileMissing, nil)
		}
		body = f
	case kindURL:
		raw := ""
		if in.url != nil {
			raw = in.url.String()
		} else if cur != nil {
			var err error
			if raw, err = s.sourceURL(*cur); err != nil {
				return fail(codeAccessMissing, nil)
			}
		}
		u, err := url.Parse(raw)
		if err != nil {
			return fail("unsupported_scheme", nil)
		}
		if blocked, hint := s.targets.BlockedEPGURL(in.plan, u); blocked {
			return fail("local_not_allowed", hint)
		}
		resp, err := s.targets.TestEPG(ctx, in.plan, catalog.EPGFetch{URL: raw, MaxBytes: maxPacked})
		if err != nil {
			return fail(fetchCode(err), nil)
		}
		body = resp.Body
	case kindXtream:
		resp, err := s.targets.FetchXtreamEPG(ctx, in.inputSourceID, catalog.EPGFetch{MaxBytes: maxPacked})
		if errors.Is(err, model.ErrNotFound) {
			return fail(codeAccessMissing, nil)
		}
		if err != nil {
			return fail(fetchCode(err), nil)
		}
		body = resp.Body
	}
	defer func() { _ = body.Close() }()
	data, err := io.ReadAll(io.LimitReader(body, testReadMax+1))
	if err != nil {
		var fe *catalog.FetchError
		if errors.As(err, &fe) || ctx.Err() != nil {
			return fail(fetchCode(err), nil)
		}
		return fail(codeUnreachable, nil)
	}
	if len(data) > testReadMax {
		return data[:testReadMax], true, nil
	}
	return data, false, nil
}

// testCode maps a code of the fetcher or the parser to the codes of LiveEpgSourceTest.error.
func testCode(code string) string {
	switch code {
	case "unreachable", "timeout", "too_large", "local_not_allowed", "unsupported_scheme", "redirect_downgrade",
		"too_many_redirects", "format_unknown", "nested_compression", "zip_entries", "charset_unknown", "not_xmltv",
		codeFileMissing, codeAccessMissing:
		return code
	case xmltv.CodeEmpty, xmltv.CodeFormatUnsupported:
		return "format_unknown"
	case xmltv.CodeTooLargePacked, xmltv.CodeTooLargeUnpacked, xmltv.CodeRatio,
		// a zip needs the whole file, the test reads only its start (interpretation of the build session)
		xmltv.CodeZipPartial:
		return "too_large"
	case xmltv.CodeZipName, xmltv.CodeZipMethod, xmltv.CodeZipEncrypted, xmltv.CodeZipHeader, xmltv.CodeZipInvalid:
		return "zip_entries"
	case "http_status", "auth_rejected", "invalid_response", codeInterrupted:
		return "unreachable"
	}
	return "not_xmltv" // the XML itself is broken: element too large, too deep, invalid
}

// testParse parses the bytes read and reports what the source would give.
func (s *Service) testParse(ctx context.Context, in *sourceInput, data []byte, truncated bool) model.LiveEPGSourceTest {
	out := model.LiveEPGSourceTest{Result: "ok", BytesRead: int64(len(data)), Truncated: truncated}
	zone, err := zoneOf(in.zone)
	if err != nil {
		return model.LiveEPGSourceTest{Result: "error", Error: "not_xmltv"}
	}
	now := s.now()
	type sample struct {
		id, name string
		now      *model.LiveEPGProgrammePreview
	}
	var order []*sample
	byID := map[string]*sample{}
	var from, to time.Time
	rep, err := xmltv.Parse(ctx, bytes.NewReader(data), int64(len(data)), xmltv.Options{Zone: zone, ShiftMinutes: in.shift,
		Lang: s.lang(in.lang), Now: now, Days: xmltvMaxDays, LookbackHours: xmltvMaxLookback, Partial: truncated},
		xmltv.Sink{
			Channel: func(c xmltv.Channel) error {
				if _, ok := byID[c.ID]; !ok {
					name := c.ID
					if len(c.Names) > 0 {
						name = c.Names[0]
					}
					smp := &sample{id: c.ID, name: name}
					byID[c.ID] = smp
					order = append(order, smp)
				}
				return nil
			},
			Programme: func(p xmltv.Programme) error {
				if from.IsZero() || p.Start.Before(from) {
					from = p.Start
				}
				end := p.Stop
				if end.IsZero() {
					end = p.Start
				}
				if end.After(to) {
					to = end
				}
				if smp := byID[p.Channel]; smp != nil && smp.now == nil && !p.Start.After(now) && (p.Stop.IsZero() || p.Stop.After(now)) {
					smp.now = &model.LiveEPGProgrammePreview{Title: p.Title, Start: p.Start, Stop: p.Stop}
				}
				return nil
			},
		})
	out.Compression = compressionOf(rep.Format)
	out.Channels, out.Programmes = rep.Channels, rep.Programmes
	if err != nil {
		out.Result, out.Error = "error", testCode(xmltv.CodeOf(err))
		var pe *xmltv.Error
		if errors.As(err, &pe) && pe.Offset >= 0 {
			out.ErrorOffset = &pe.Offset
		}
		return out
	}
	out.From, out.To = from, to
	out.Offsets = scanOffsets(rep.Format, data)
	// Channels with a programme now first, in the order of the file.
	slices.SortStableFunc(order, func(a, b *sample) int {
		switch {
		case (a.now != nil) == (b.now != nil):
			return 0
		case a.now != nil:
			return -1
		}
		return 1
	})
	for _, smp := range order[:min(len(order), maxSamples)] {
		out.NowSamples = append(out.NowSamples, model.LiveEPGNowSample{XMLTVID: smp.id, DisplayName: smp.name, Now: smp.now})
	}
	return out
}

// compressionOf is LiveEpgSourceTest.compression of a format of the parser.
func compressionOf(format string) string {
	switch format {
	case "":
		return ""
	case "xml":
		return "none"
	}
	return format
}

// offsetRE finds the UTC offset of a start or stop attribute of a programme (09 2.4: the test
// shows the offsets a file writes, so the administrator sees a wrong one).
var offsetRE = regexp.MustCompile(`(?:start|stop)\s*=\s*["']\s*\d{12,14}\s*([+-]\d{4}|Z)?`)

// scanOffsets returns up to ten distinct offsets of the first unpacked bytes of data; a zip,
// which needs the whole file, is scanned only when it is whole.
func scanOffsets(format string, data []byte) []string {
	var r io.Reader = bytes.NewReader(data)
	switch format {
	case "gzip":
		zr, err := gzip.NewReader(r)
		if err != nil {
			return nil
		}
		r = zr
	case "bzip2":
		r = bzip2.NewReader(r)
	case "xml":
	default:
		return nil // zip: the parser read it already; offsets stay unknown
	}
	var seen []string
	sc := bufio.NewScanner(io.LimitReader(r, offsetWindow))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() && len(seen) < maxOffsets {
		for _, m := range offsetRE.FindAllSubmatch(sc.Bytes(), -1) {
			off := string(m[1])
			if off == "" {
				continue
			}
			if off == "Z" {
				off = "+0000"
			}
			if !slices.Contains(seen, off) && len(seen) < maxOffsets {
				seen = append(seen, off)
			}
		}
	}
	slices.Sort(seen)
	return seen
}

// testSlot allows one test at a time and at most one per second (429 live_too_fast).
func (s *Service) testSlot() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if wait := testInterval - now.Sub(s.lastTest); s.testing || wait > 0 {
		return &model.LiveTooFastError{RetryAfter: max(wait, testInterval)}
	}
	s.testing, s.lastTest = true, now
	return nil
}

func (s *Service) testDone() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.testing = false
}

// lang is the preferred language of a source, else the language of the server.
func (s *Service) lang(l string) string {
	if l != "" {
		return l
	}
	l, _, _ = strings.Cut(s.o.Language, "-")
	return strings.ToLower(l)
}
