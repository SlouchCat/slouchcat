//go:build livetest

package livetest

import (
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// GuideConfig is what /epg/<alias>.<ext> serves (and, under the alias "xtream", xmltv.php).
type GuideConfig struct {
	Guide Guide
	// Base is the first day of a guide with relative dates (zero: today, UTC).
	Base time.Time
	// Pack overrides the packing the extension asks for (a wrong extension, AK-L-104).
	Pack string
	// Cut ends the connection after this many body bytes (a break in the middle of reading).
	Cut int64
	// Status answers with this status instead of the guide.
	Status int
	// Channels and Days size GuideLarge.
	Channels, Days int
}

// XtreamGuide is the alias whose configuration xmltv.php follows (status, cut, packing, base).
const XtreamGuide = "xtream"

type guideAlias struct {
	cfg      GuideConfig
	modified time.Time
}

// SetGuide makes /epg/<alias>.<ext> serve c, as a new version: its Last-Modified moves on, so a
// conditional request sees the change ("Schrumpfen auf Befehl": GuideSmall, then GuideShrunk).
func (s *Sim) SetGuide(alias string, c GuideConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.guides == nil {
		s.guides = map[string]guideAlias{}
	}
	mod := time.Now().UTC().Truncate(time.Second)
	if old, ok := s.guides[alias]; ok && !mod.After(old.modified) {
		mod = old.modified.Add(time.Second)
	}
	s.guides[alias] = guideAlias{cfg: c, modified: mod}
}

func (s *Sim) guideConfig(name string) (GuideConfig, time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a, ok := s.guides[name]; ok {
		return a.cfg, a.modified, true
	}
	mod := s.start.UTC().Truncate(time.Second)
	if name == XtreamGuide {
		return GuideConfig{}, mod, true
	}
	if slices.Contains(Guides, Guide(name)) {
		return GuideConfig{Guide: Guide(name)}, mod, true
	}
	return GuideConfig{}, time.Time{}, false
}

// guideFile splits "<name>.<ext>" into the name and the packing of the extension.
func guideFile(file string) (name, pack string, ok bool) {
	for _, e := range []struct{ ext, pack string }{
		{".xml.gz", PackGzip}, {".xml.bz2", PackBzip2}, {".xml", PackRaw}, {".gz", PackGzip}, {".zip", PackZip}, {".bz2", PackBzip2},
	} {
		if n, found := strings.CutSuffix(file, e.ext); found && n != "" {
			return n, e.pack, true
		}
	}
	return "", "", false
}

var guideTypes = map[string]string{
	PackRaw: "application/xml", PackGzip: "application/gzip", PackZip: "application/zip",
	PackBzip2: "application/x-bzip2", "xz": "application/x-xz",
}

// serveGuide answers /epg/<alias or guide>.<ext>.
func (s *Sim) serveGuide(c *conn, r *http.Request, file string) {
	name, pack, ok := guideFile(file)
	if !ok {
		s.reject(c, http.StatusNotFound, "no such guide")
		return
	}
	cfg, mod, ok := s.guideConfig(name)
	if !ok || name == XtreamGuide {
		s.reject(c, http.StatusNotFound, "no such guide")
		return
	}
	s.answerGuide(c, r, cfg, mod, pack, GuideOptions{})
}

// serveXtreamXMLTV answers xmltv.php?username=…&password=… with a guide of the simulator's own
// channels (ids <name>.livetest, as epg_channel_id of get_live_streams).
func (s *Sim) serveXtreamXMLTV(c *conn, r *http.Request) {
	q := r.URL.Query()
	s.mu.Lock()
	x := s.xtream
	var names []NamedChannel
	for _, n := range s.order {
		names = append(names, NamedChannel{ID: n + ".livetest", Name: s.channels[n].Title})
	}
	s.mu.Unlock()
	if q.Get("username") != x.User || q.Get("password") != x.Pass {
		s.reject(c, http.StatusUnauthorized, "unauthorized")
		return
	}
	cfg, mod, _ := s.guideConfig(XtreamGuide)
	pack := cfg.Pack
	if pack == "" {
		pack = PackRaw
	}
	s.answerGuide(c, r, cfg, mod, pack, GuideOptions{Names: names})
}

func (s *Sim) answerGuide(c *conn, r *http.Request, cfg GuideConfig, mod time.Time, pack string, o GuideOptions) {
	q := r.URL.Query()
	if v := q.Get("pack"); v != "" {
		cfg.Pack = v
	}
	if cfg.Pack != "" {
		pack = cfg.Pack
	}
	if v, err := strconv.ParseInt(q.Get("cut"), 10, 64); err == nil {
		cfg.Cut = v
	}
	if v, err := strconv.Atoi(q.Get("channels")); err == nil {
		cfg.Channels = v
	}
	if v, err := strconv.Atoi(q.Get("days")); err == nil {
		cfg.Days = v
	}
	if cfg.Status != 0 {
		s.reject(c, cfg.Status, http.StatusText(cfg.Status))
		return
	}
	if p := cfg.Guide.packed(); p != "" {
		pack = p // hostile guides are packed as they are
	}
	if _, ok := guideTypes[pack]; !ok {
		s.reject(c, http.StatusBadRequest, "no such packing")
		return
	}
	o.Base, o.URL, o.Channels, o.Days = cfg.Base, "http://"+s.Addr(), cfg.Channels, cfg.Days
	write := func(w io.Writer) error {
		if o.Names != nil {
			return writeXtreamGuide(w, o)
		}
		return WriteGuide(w, cfg.Guide, o)
	}
	extra := "Last-Modified: " + mod.Format(http.TimeFormat) + "\r\n"
	if ce := q.Get("ce"); ce != "" {
		extra += "Content-Encoding: " + ce + "\r\n" // a header the client must not follow (09 2.2)
	}
	if cfg.Guide == GuideLarge && o.Names == nil {
		s.streamGuide(c, r, cfg, mod, pack, extra, write)
		return
	}
	var raw, b bytes.Buffer
	if err := write(&raw); err != nil {
		s.reject(c, http.StatusInternalServerError, "guide")
		return
	}
	if cfg.Guide.packed() != "" {
		b = raw
	} else if err := Pack(&b, pack, raw.Bytes()); err != nil {
		s.reject(c, http.StatusInternalServerError, "pack")
		return
	}
	sum := sha256.Sum256(b.Bytes())
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	extra += "ETag: " + etag + "\r\n"
	if notModified(r, etag, mod) {
		_ = head(c, http.StatusNotModified, "", -1, extra)
		return
	}
	if head(c, http.StatusOK, guideTypes[pack], b.Len(), extra) != nil || r.Method == http.MethodHead {
		return
	}
	body := b.Bytes()
	if cfg.Cut > 0 && cfg.Cut < int64(len(body)) {
		body = body[:cfg.Cut]
	}
	_ = writeAll(c, body)
	if cfg.Cut > 0 {
		s.countReject(c)
	}
}

// streamGuide sends GuideLarge without holding it: the ETag names the parameters, the length is
// unknown (the end of the connection ends the body).
func (s *Sim) streamGuide(c *conn, r *http.Request, cfg GuideConfig, mod time.Time, pack, extra string, write func(io.Writer) error) {
	base := cfg.Base
	if base.IsZero() {
		base = time.Now().UTC().Truncate(24 * time.Hour)
	}
	etag := fmt.Sprintf(`"large-%d-%d-%d-%s"`, cfg.Channels, cfg.Days, base.Unix(), pack)
	extra += "ETag: " + etag + "\r\n"
	if notModified(r, etag, mod) {
		_ = head(c, http.StatusNotModified, "", -1, extra)
		return
	}
	if pack == PackBzip2 {
		s.reject(c, http.StatusBadRequest, "bzip2 only for the small guides")
		return
	}
	if head(c, http.StatusOK, guideTypes[pack], -1, extra) != nil || r.Method == http.MethodHead {
		return
	}
	var w io.Writer = c
	if cfg.Cut > 0 {
		w = &cutWriter{w: c, left: cfg.Cut}
	}
	pr, pw := io.Pipe()
	go func() { _ = pw.CloseWithError(write(pw)) }()
	var err error
	if pack == PackRaw {
		_, err = io.Copy(w, pr)
	} else {
		err = packStream(w, pack, pr)
	}
	_ = pr.CloseWithError(errClosed)
	if err != nil || cfg.Cut > 0 {
		s.countReject(c)
	}
}

// packStream packs the stream r into w (gzip or zip; bzip2 has no streaming encoder here).
func packStream(w io.Writer, pack string, r io.Reader) error {
	switch pack {
	case PackGzip:
		zw := gzip.NewWriter(w)
		if _, err := io.Copy(zw, r); err != nil {
			return err
		}
		return zw.Close()
	case PackZip:
		zw := zip.NewWriter(w)
		f, err := zw.Create("guide.xml")
		if err != nil {
			return err
		}
		if _, err = io.Copy(f, r); err != nil {
			return err
		}
		return zw.Close()
	}
	return fmt.Errorf("livetest: no stream packing %q", pack)
}

type cutWriter struct {
	w    io.Writer
	left int64
}

func (c *cutWriter) Write(b []byte) (int, error) {
	if c.left <= 0 {
		return 0, errClosed
	}
	if int64(len(b)) > c.left {
		n, _ := c.w.Write(b[:c.left])
		c.left = 0
		return n, errClosed
	}
	n, err := c.w.Write(b)
	c.left -= int64(n)
	return n, err
}

func notModified(r *http.Request, etag string, mod time.Time) bool {
	if inm := r.Header.Get("If-None-Match"); inm != "" {
		for _, t := range strings.Split(inm, ",") {
			if t = strings.TrimSpace(t); t == etag || t == "*" || strings.TrimPrefix(t, "W/") == etag {
				return true
			}
		}
		return false
	}
	if ims, err := http.ParseTime(r.Header.Get("If-Modified-Since")); err == nil {
		return !mod.After(ims)
	}
	return false
}

// writeXtreamGuide writes the guide of xmltv.php: the channels of the simulator, two days from
// the base, one programme an hour.
func writeXtreamGuide(w io.Writer, o GuideOptions) error {
	x := &xw{w: bufio.NewWriterSize(w, 64<<10)}
	x.head()
	for _, n := range o.Names {
		x.channel(n.ID, xmlEscape(n.Name), "")
	}
	base := o.base()
	for _, n := range o.Names {
		for h := range 48 {
			t := base.Add(time.Duration(h) * time.Hour)
			x.prog(n.ID, t, t.Add(time.Hour), "+0000", fmt.Sprintf("<title>%s Sendung %d</title>", xmlEscape(n.Name), h+1))
		}
	}
	x.s("</tv>\n")
	if x.err != nil {
		return x.err
	}
	return x.w.Flush()
}

// parseGuideConfig reads the parameters of POST /_sim/epg/<alias>.
func parseGuideConfig(q url.Values) (GuideConfig, error) {
	c := GuideConfig{Guide: Guide(q.Get("guide")), Pack: q.Get("pack")}
	if c.Guide == "" {
		c.Guide = GuideSmall
	}
	if !slices.Contains(Guides, c.Guide) {
		return c, fmt.Errorf("unknown guide")
	}
	if c.Pack != "" {
		if _, ok := guideTypes[c.Pack]; !ok || c.Pack == "xz" {
			return c, fmt.Errorf("pack is raw, gzip, zip or bzip2")
		}
	}
	var err error
	num := func(k string) int64 {
		if err != nil || q.Get(k) == "" {
			return 0
		}
		var n int64
		n, err = strconv.ParseInt(q.Get(k), 10, 64)
		return n
	}
	c.Cut, c.Status = num("cut"), int(num("status"))
	c.Channels, c.Days = int(num("channels")), int(num("days"))
	if v := q.Get("base"); v != "" && err == nil {
		c.Base, err = time.Parse(time.RFC3339, v)
	}
	return c, err
}

// controlGuides adds the guide commands to the control API.
func (s *Sim) controlGuides(mux *http.ServeMux) {
	mux.HandleFunc("POST /_sim/epg/{alias}", func(w http.ResponseWriter, r *http.Request) {
		c, err := parseGuideConfig(r.URL.Query())
		if err == nil {
			s.SetGuide(r.PathValue("alias"), c)
		}
		answer(w, err)
	})
	mux.HandleFunc("GET /_sim/guides", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, Guides)
	})
}
