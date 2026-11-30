package epg

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // programme image decoders: GIF, JPEG and PNG, in Go before anything else (SM-13)
	"image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/epgq"
)

// Programme images (09 9, SM-13, AK-L-119, AK-L-242): only the server fetches them, on the first
// call of the details of a programme (never at the import, never for a card), through the zero
// catalog.Scope, which reaches public addresses only and never a fixed target in the home
// network, even when the EPG source itself is there (A-3). At most 10 MiB, 4096 pixels a side,
// 16 megapixels and 8 bits a channel, like the channel logos of stage 1a (Z-7); the Go decoders
// read the image completely, and only a JPEG encoded anew in Go lands in
// <cache>/images/live/epg/<key[:2]>/, cut to 16:9 in the widths of the contract. No image
// reaches FFmpeg. At most 4 fetches at once, one per address (the SHA-256 of the address is the
// key); a failed one is tried again after 7 days at the earliest, and the client shows no image
// meanwhile. The guide has no WebP encoder: a request that accepts WebP gets the JPEG (like the
// PNG logos of stage 1a).

const (
	maxGuideImageBytes  = 10 << 20
	maxGuideImageSide   = 4096
	maxGuideImagePixels = 16_000_000
	guideImageTimeout   = 20 * time.Second
	guideImageSlots     = 4
	guideImageRetry     = 7 * 24 * time.Hour
	// guideImageWait is how long the details wait for a fetch they started; a slower image comes
	// with the next call.
	guideImageWait = 3 * time.Second
	guideImageJPEG = 85
	maxGuideURL    = 2048
	// guideImageCap bounds the folder of the programme images (09 9: 2 GiB, the oldest go first).
	guideImageCap = 2 << 30
)

// guideImageWidths are the stored widths (contract getLiveProgrammeImage); the height is 9/16.
var guideImageWidths = map[string]int{"w320": 320, "w640": 640, "w1280": 1280}

// imageStore fetches, checks and stores programme images.
type imageStore struct {
	fetch catalog.Fetcher
	dir   string // <cache>/images/live/epg; "" stores nothing
	log   *slog.Logger
	now   func() time.Time
	slots chan struct{}
	// ctx ends the fetches in the background when the guide closes; wg waits for them.
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu       sync.Mutex
	closed   bool
	inflight map[string]chan struct{}
}

func newImageStore(fetch catalog.Fetcher, cacheDir string, log *slog.Logger, now func() time.Time) *imageStore {
	ctx, cancel := context.WithCancel(context.Background())
	s := &imageStore{fetch: fetch, log: log, now: now, slots: make(chan struct{}, guideImageSlots), inflight: map[string]chan struct{}{},
		ctx: ctx, cancel: cancel}
	if cacheDir != "" {
		s.dir = filepath.Join(cacheDir, "images", "live", "epg")
	}
	return s
}

// imageKey is the content key of a programme image: the SHA-256 of its address in hex.
func imageKey(address string) string {
	sum := sha256.Sum256([]byte(address))
	return hex.EncodeToString(sum[:])
}

// path is the file of key in width w.
func (s *imageStore) path(key, w string) string {
	return filepath.Join(s.dir, key[:2], key+"-"+w+".jpg")
}

// keyFor returns the key of the image at address when it is stored, after starting its fetch when
// it is neither stored nor failed within the last 7 days and waiting up to guideImageWait for it;
// "" when there is no image to show.
func (s *imageStore) keyFor(ctx context.Context, address string, file EPGFile) string {
	if s.fetch == nil || s.dir == "" || !guidePublicURL(address) {
		return ""
	}
	db, err := file()
	if err != nil {
		return ""
	}
	key := imageKey(address)
	st, err := epgq.New(db.Read).GuideImage(ctx, key)
	switch {
	case err == nil && st.State == "ok":
		return key
	case err == nil && st.RetryAfter.Valid && s.now().UnixMilli() < st.RetryAfter.Int64:
		return ""
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		s.log.Warn("live programme image state not read", "error", err)
		return ""
	}
	done := s.start(key, address, epgq.New(db.Write))
	timer := time.NewTimer(guideImageWait)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		return ""
	case <-ctx.Done():
		return ""
	}
	if st, err := epgq.New(db.Read).GuideImage(ctx, key); err == nil && st.State == "ok" {
		return key
	}
	return ""
}

// guidePublicURL reports whether address is an http(s) address of at most 2048 bytes; whether
// the host is public decides the guard of the fetcher when it dials.
func guidePublicURL(address string) bool {
	if len(address) > maxGuideURL {
		return false
	}
	u, err := url.Parse(address)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// start fetches key in the background, once per key at a time; the channel closes when it is done
// (at once after close).
func (s *imageStore) start(key, address string, w *epgq.Queries) <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if done, ok := s.inflight[key]; ok {
		return done
	}
	done := make(chan struct{})
	if s.closed {
		close(done)
		return done
	}
	s.inflight[key] = done
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer func() {
			s.mu.Lock()
			delete(s.inflight, key)
			s.mu.Unlock()
			close(done)
		}()
		select {
		case s.slots <- struct{}{}:
		case <-s.ctx.Done():
			return
		}
		defer func() { <-s.slots }()
		ctx, cancel := context.WithTimeout(s.ctx, guideImageTimeout)
		defer cancel()
		s.load(ctx, key, address, w)
	}()
	return done
}

// close ends the fetches in the background and waits for them (C9 of the review): none writes
// into epg.db or the cache after the guide closed.
func (s *imageStore) close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.cancel()
	s.wg.Wait()
}

// load fetches, checks and stores one image and records the outcome in epg_images. A fetch the
// closing guide ended records nothing, so the image is tried again at the next start.
func (s *imageStore) load(ctx context.Context, key, address string, w *epgq.Queries) {
	n, err := s.fetchSafe(ctx, key, address)
	if s.ctx.Err() != nil {
		return
	}
	now := s.now().UnixMilli()
	arg := epgq.GuideSetImageParams{UrlSha256: key, Url: address, State: "ok", Bytes: sql.NullInt64{Int64: n, Valid: true}, FetchedAt: now}
	if err != nil {
		s.log.Info("live programme image not stored", "code", guideImageCode(err))
		arg = epgq.GuideSetImageParams{UrlSha256: key, Url: address, State: "failed", FetchedAt: now,
			RetryAfter: sql.NullInt64{Int64: now + guideImageRetry.Milliseconds(), Valid: true}}
	}
	if err := w.GuideSetImage(ctx, arg); err != nil {
		s.log.Warn("live programme image state not stored", "error", err)
	}
}

// fetchSafe is fetchAndStore that turns a panic (a decoder on a hostile image) into the code
// panic: the server keeps running, the image counts as failed, and the log names only the code
// (S4 of the review).
func (s *imageStore) fetchSafe(ctx context.Context, key, address string) (n int64, err error) {
	defer func() {
		if recover() != nil {
			n, err = 0, &guideImageError{code: "panic"}
		}
	}()
	return s.fetchAndStore(ctx, key, address)
}

// guideImageError is a failed image with a stable code for the log (never the address).
type guideImageError struct{ code string }

func (e *guideImageError) Error() string { return "live programme image: " + e.code }

func guideImageCode(err error) string {
	var ie *guideImageError
	var fe *catalog.FetchError
	switch {
	case errors.As(err, &ie):
		return ie.code
	case errors.As(err, &fe):
		return fe.Code
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	}
	return "unreachable"
}

// fetchAndStore loads the image, decodes it in Go and writes its widths; it returns the bytes
// written.
func (s *imageStore) fetchAndStore(ctx context.Context, key, address string) (int64, error) {
	resp, err := s.fetch.Get(ctx, catalog.Request{URL: address, Accept: "image/jpeg, image/png, image/gif", MaxBytes: maxGuideImageBytes})
	if err != nil {
		return 0, err
	}
	if resp.Body == nil {
		return 0, &guideImageError{code: "invalid_response"}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxGuideImageBytes+1))
	_ = resp.Body.Close()
	if err != nil {
		return 0, err
	}
	if len(data) > maxGuideImageBytes {
		return 0, &guideImageError{code: "too_large"}
	}
	img, err := decodeGuideImage(data)
	if err != nil {
		return 0, err
	}
	return s.store(key, img)
}

// decodeGuideImage checks the header first (size, depth, format), then decodes the whole image in
// Go; the Content-Type of the answer is not trusted.
func decodeGuideImage(data []byte) (image.Image, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, &guideImageError{code: "invalid_image"}
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxGuideImageSide || cfg.Height > maxGuideImageSide ||
		int64(cfg.Width)*int64(cfg.Height) > maxGuideImagePixels {
		return nil, &guideImageError{code: "too_large"}
	}
	switch cfg.ColorModel {
	case color.RGBA64Model, color.NRGBA64Model, color.Gray16Model:
		return nil, &guideImageError{code: "too_large"}
	}
	switch format {
	case "png", "jpeg", "gif":
	default:
		return nil, &guideImageError{code: "invalid_image"}
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, &guideImageError{code: "invalid_image"}
	}
	return img, nil
}

// store writes the JPEG widths of img, cut to 16:9 around its centre; every file is written as a
// part file and renamed, so a reader sees a whole file or none.
func (s *imageStore) store(key string, img image.Image) (int64, error) {
	dir := filepath.Join(s.dir, key[:2])
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, fmt.Errorf("store programme image: %w", err)
	}
	largest := guideScale(img, 1280)
	var total int64
	for name, w := range guideImageWidths {
		src := largest
		if w < largest.Bounds().Dx() {
			src = guideScale(largest, w)
		}
		var b bytes.Buffer
		if err := jpeg.Encode(&b, src, &jpeg.Options{Quality: guideImageJPEG}); err != nil {
			return 0, fmt.Errorf("store programme image: %w", err)
		}
		p := s.path(key, name)
		if err := os.WriteFile(p+".part", b.Bytes(), 0o600); err != nil {
			return 0, fmt.Errorf("store programme image: %w", err)
		}
		if err := os.Rename(p+".part", p); err != nil {
			return 0, fmt.Errorf("store programme image: %w", err)
		}
		total += int64(b.Len())
	}
	return total, nil
}

// guideScale cuts img to 16:9 around its centre and shrinks it to at most w pixels wide by
// averaging the covered pixels; it never enlarges.
func guideScale(img image.Image, w int) *image.NRGBA {
	b := img.Bounds()
	cw, ch := b.Dx(), b.Dx()*9/16
	if ch > b.Dy() {
		cw, ch = b.Dy()*16/9, b.Dy()
	}
	cw, ch = max(cw, 1), max(ch, 1)
	x0, y0 := b.Min.X+(b.Dx()-cw)/2, b.Min.Y+(b.Dy()-ch)/2
	dw := min(w, cw)
	dh := max(1, dw*9/16)
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	src, fast := img.(*image.NRGBA)
	for y := range dh {
		sy0, sy1 := y0+y*ch/dh, y0+max((y+1)*ch/dh, y*ch/dh+1)
		for x := range dw {
			sx0, sx1 := x0+x*cw/dw, x0+max((x+1)*cw/dw, x*cw/dw+1)
			var r, g, bl, a, n uint64
			for sy := sy0; sy < sy1; sy++ {
				for sx := sx0; sx < sx1; sx++ {
					var c color.NRGBA
					if fast {
						c = src.NRGBAAt(sx, sy)
					} else {
						c = color.NRGBAModel.Convert(img.At(sx, sy)).(color.NRGBA) //nolint:forcetypeassert // NRGBAModel converts to NRGBA
					}
					r += uint64(c.R)
					g += uint64(c.G)
					bl += uint64(c.B)
					a += uint64(c.A)
					n++
				}
			}
			o := dst.Pix[y*dst.Stride+x*4:]
			o[0], o[1], o[2], o[3] = uint8(r/n), uint8(g/n), uint8(bl/n), uint8(a/n) //nolint:gosec // G115: averages of bytes stay below 256
		}
	}
	return dst
}

// ProgrammeImage opens the stored image of key in width size (09 9). Without the right, for an
// unknown key, with programme images switched off and after a failed fetch the answer is
// model.ErrNotFound (the client shows no image). The key is the SHA-256 of an address that only
// the details of a programme on a visible channel hand out, and the image is served only while a
// programme on a channel the profile sees names it: a key of another profile's channel, or one
// no programme names any more, is model.ErrNotFound as well.
func (g *Guide) ProgrammeImage(ctx context.Context, session model.Session, key, size string, _ bool) (model.StreamSource, error) {
	if err := g.channels.CheckRight(session); err != nil {
		return model.StreamSource{}, err
	}
	if _, ok := guideImageWidths[size]; !ok || len(key) != 64 || strings.Trim(key, "0123456789abcdef") != "" || g.images.dir == "" {
		return model.StreamSource{}, model.ErrNotFound
	}
	set, err := g.guideSettings(ctx)
	if err != nil {
		return model.StreamSource{}, err
	}
	if !set.images {
		return model.StreamSource{}, model.ErrNotFound
	}
	db, err := g.epg()
	if err != nil {
		return model.StreamSource{}, err
	}
	st, err := epgq.New(db.Read).GuideImage(ctx, key)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && st.State != "ok") {
		return model.StreamSource{}, model.ErrNotFound
	}
	if err != nil {
		return model.StreamSource{}, fmt.Errorf("get programme image: %w", err)
	}
	if err := g.imageVisible(ctx, session, epgq.New(db.Read), key); err != nil {
		return model.StreamSource{}, err
	}
	f, err := os.Open(g.images.path(key, size))
	if errors.Is(err, fs.ErrNotExist) {
		return model.StreamSource{}, model.ErrNotFound
	}
	if err != nil {
		return model.StreamSource{}, err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return model.StreamSource{}, err
	}
	return model.StreamSource{File: f, MediaType: "image/jpeg", Size: fi.Size(), ModTime: fi.ModTime(), Name: "live programme image",
		ETag: `"` + key[:16] + "-" + size + `"`}, nil
}

// imageVisible is nil when a programme that names the image of key lies on an EPG channel that is
// the programme data of a channel the profile sees, else model.ErrNotFound.
func (g *Guide) imageVisible(ctx context.Context, session model.Session, q *epgq.Queries, key string) error {
	named, err := q.GuideImageChannels(ctx, key)
	if err != nil {
		return fmt.Errorf("list programme image channels: %w", err)
	}
	if len(named) == 0 {
		return model.ErrNotFound
	}
	type epgKey struct {
		source int64
		xmltv  string
	}
	want := make(map[epgKey]bool, len(named))
	for _, n := range named {
		want[epgKey{n.SourceID, n.XmltvID}] = true
	}
	rows, err := g.read.GuideListChannelEPG(ctx)
	if err != nil {
		return fmt.Errorf("list live channel mappings: %w", err)
	}
	for _, r := range rows {
		if !want[epgKey{r.SourceID.Int64, r.XmltvID.String}] {
			continue
		}
		_, err := g.channels.Channel(ctx, session, r.ChannelID)
		switch {
		case err == nil:
			return nil
		case !errors.Is(err, model.ErrNotFound):
			return err
		}
	}
	return model.ErrNotFound
}

// PruneImages is the cleanup of the programme images (09 9, called by the cleanup of the
// programme data): it removes every image no programme names any more, with its state, and then
// the oldest images while the folder holds more than 2 GiB. It returns the number of images
// removed. A failed state no programme names goes too, so the address is tried again when it
// comes back.
func (g *Guide) PruneImages(ctx context.Context) (int, error) {
	db, err := g.epg()
	if err != nil {
		return 0, err
	}
	r, w := epgq.New(db.Read), epgq.New(db.Write)
	icons, err := r.GuideIconURLs(ctx)
	if err != nil {
		return 0, fmt.Errorf("list programme image addresses: %w", err)
	}
	named := make(map[string]bool, len(icons))
	for _, u := range icons {
		named[imageKey(u.String)] = true
	}
	states, err := r.GuideImageStates(ctx)
	if err != nil {
		return 0, fmt.Errorf("list programme images: %w", err)
	}
	var total int64
	for _, st := range states {
		if named[st.UrlSha256] {
			total += st.Bytes.Int64
		}
	}
	removed := 0
	for _, st := range states { // oldest first
		if named[st.UrlSha256] && total <= guideImageCap {
			continue
		}
		if err := ctx.Err(); err != nil {
			return removed, err
		}
		if named[st.UrlSha256] {
			total -= st.Bytes.Int64
		}
		if err := w.GuideDeleteImage(ctx, st.UrlSha256); err != nil {
			return removed, fmt.Errorf("delete programme image: %w", err)
		}
		g.images.remove(st.UrlSha256)
		removed++
	}
	return removed, nil
}

// remove deletes the files of key; a missing file is no error.
func (s *imageStore) remove(key string) {
	if s.dir == "" || len(key) != 64 {
		return
	}
	for size := range guideImageWidths {
		if err := os.Remove(s.path(key, size)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			s.log.Warn("live programme image not removed", "error", err)
		}
	}
}
