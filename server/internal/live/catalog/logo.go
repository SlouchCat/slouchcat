package catalog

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
	"image/draw"
	_ "image/gif" // logo decoders: GIF, JPEG and PNG, in Go before anything else (SM-13)
	_ "image/jpeg"
	"image/png"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Channel logos (LTV-006.07, SM-13, AK-L-056, AK-L-242): only the server fetches them, from public
// addresses, without credentials, at most 10 MiB, 4096 pixels a side and 16 megapixels, 8 bits a
// channel; the Go decoders read the image completely, and only a re-encoded PNG lands in
// <cache>/live/logos/<channel>/, in the widths 96, 256 and 512. The bounds keep one logo at about
// 64 MB of decoded pixels (review of stage 1a, S3: 50 megapixels in 16 bits were about 600 MB). A broken image never reaches FFmpeg. WebP derivatives would need the
// contained image FFmpeg of transcode (P7) and are not made here.

const (
	maxLogoBytes  = 10 << 20
	maxLogoSide   = 4096
	maxLogoPixels = 16_000_000
	logoTimeout   = 20 * time.Second
	logoBatch     = 50
	logoPace      = 100 * time.Millisecond // between two logos of one host
)

// LogoSizes are the stored widths.
var LogoSizes = []int{96, 256, 512}

// LogoFile returns the stored PNG of a channel logo in width w (one of LogoSizes) for the hash in
// live_channels.logo_hash; package live serves it (getLiveChannelLogo).
func (s *Service) LogoFile(channelID int64, hash string, w int) (string, error) {
	if len(hash) != 16 || !validLogoWidth(w) {
		return "", errors.New("live catalog: no such logo")
	}
	if _, err := hex.DecodeString(hash); err != nil {
		return "", errors.New("live catalog: no such logo")
	}
	return filepath.Join(s.cacheDir, "logos", strconv.FormatInt(channelID, 10), hash+"-w"+strconv.Itoa(w)+".png"), nil
}

func validLogoWidth(w int) bool {
	for _, v := range LogoSizes {
		if v == w {
			return true
		}
	}
	return false
}

// handleLogos loads every queued logo, a batch at a time.
func (s *Service) handleLogos(ctx context.Context, _ *jobs.Job) error {
	wq := liveq.New(s.db.Write)
	last := map[string]time.Time{}
	done := int64(0)
	for {
		rows, err := s.read.ListQueuedLiveLogos(ctx, logoBatch)
		if err != nil {
			return fmt.Errorf("list live logos: %w", err)
		}
		if len(rows) == 0 {
			return nil
		}
		total, _ := s.read.CountQueuedLiveLogos(ctx)
		jobs.Progress(ctx, done, done+total, "")
		for _, r := range rows {
			if err := ctx.Err(); err != nil {
				return err
			}
			raw := s.logoAddress(ctx, r)
			var img image.Image
			state := "failed"
			if raw != "" {
				if u, err := url.Parse(raw); err == nil {
					if wait := logoPace - time.Since(last[u.Host]); wait > 0 {
						time.Sleep(wait)
					}
					last[u.Host] = time.Now()
				}
				var err error
				if img, err = s.fetchLogo(ctx, raw); err != nil {
					s.log.Info("live logo not stored", "channel", r.ID, "code", fetchCode(err))
				}
			} else if r.LogoMode == "source" {
				state = "none"
			}
			if err := s.setQueuedLogo(ctx, wq, r, img, state); err != nil {
				return err
			}
			done++
		}
	}
}

// setQueuedLogo stores the fetched image of a queued logo (img nil: the state alone) unless the
// administrator uploaded an own logo meanwhile: logoMu orders it with UploadLogo, so an upload
// is never replaced by a fetch that began before it.
func (s *Service) setQueuedLogo(ctx context.Context, wq *liveq.Queries, r liveq.ListQueuedLiveLogosRow, img image.Image, state string) error {
	s.logoMu.Lock()
	defer s.logoMu.Unlock()
	if cur, err := s.read.GetLiveChannel(ctx, r.ID); err == nil && cur.LogoMode == "upload" && r.LogoMode != "upload" {
		return nil
	}
	hash := ""
	if img != nil {
		h, err := s.storeLogo(r.ID, img)
		if err != nil {
			s.log.Info("live logo not stored", "channel", r.ID, "code", fetchCode(err))
		} else {
			state, hash = "ok", h
		}
	}
	if err := wq.SetLiveChannelLogo(ctx, liveq.SetLiveChannelLogoParams{ID: r.ID, LogoState: state, LogoHash: nullString(hash),
		Now: sql.NullInt64{Int64: s.nowMs(), Valid: true}}); err != nil {
		return fmt.Errorf("store live logo state: %w", err)
	}
	if hash != "" {
		s.pruneLogos(r.ID, hash)
	}
	return nil
}

// logoAddress is the own address of the administrator or the logo of the first source entry.
func (s *Service) logoAddress(ctx context.Context, r liveq.ListQueuedLiveLogosRow) string {
	if r.LogoMode == "url" {
		v, _ := s.open(r.LogoUrlEnc, tableChannel, "logo_url_enc", r.ID)
		return v
	}
	if r.StreamID == 0 {
		return ""
	}
	enc, err := s.read.GetLiveChannelStreamLogo(ctx, r.StreamID)
	if err != nil {
		return ""
	}
	v, _ := s.open(enc, tableStreams, "logo_url_enc", r.StreamID)
	return v
}

// fetchLogo loads and checks one logo and returns the decoded image.
func (s *Service) fetchLogo(ctx context.Context, raw string) (image.Image, error) {
	pu, fault := parseStreamURL(raw)
	if fault != "" {
		return nil, &FetchError{Code: codeUnsupportedScheme}
	}
	if s.local(pu.u.Hostname()) {
		return nil, &FetchError{Code: codeLocalNotAllowed}
	}
	ctx, cancel := context.WithTimeout(ctx, logoTimeout)
	defer cancel()
	resp, err := s.fetch.Get(ctx, Request{URL: pu.u.String(), Accept: acceptImage, MaxBytes: maxLogoBytes})
	if err != nil {
		return nil, err
	}
	if resp.Body == nil {
		return nil, &FetchError{Code: codeInvalidResponse}
	}
	data, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	release, err := s.decodeSlot(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	return decodeLogo(data)
}

// decodeLogo checks the header first (size, format), then decodes the whole image in Go.
func decodeLogo(data []byte) (image.Image, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, &FetchError{Code: codeInvalidResponse}
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxLogoSide || cfg.Height > maxLogoSide ||
		int64(cfg.Width)*int64(cfg.Height) > maxLogoPixels {
		return nil, &FetchError{Code: codeTooLarge}
	}
	switch cfg.ColorModel {
	case color.RGBA64Model, color.NRGBA64Model, color.Gray16Model:
		return nil, &FetchError{Code: codeTooLarge} // 16 bits a channel: twice the memory, no use for a logo
	}
	switch format {
	case "png", "jpeg", "gif":
	default:
		return nil, &FetchError{Code: codeInvalidResponse}
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, &FetchError{Code: codeInvalidResponse}
	}
	return img, nil
}

// storeLogo writes the PNG widths of the logo; the older logos of the channel stay until
// pruneLogos after the commit that names the new hash, so a failed write keeps the logo the row
// still names. The largest width is scaled from the decoded image itself, without a full copy of
// it; the smaller ones from that.
func (s *Service) storeLogo(channelID int64, img image.Image) (string, error) {
	src := largestLogo(img, LogoSizes[len(LogoSizes)-1])
	var full bytes.Buffer
	if err := png.Encode(&full, src); err != nil {
		return "", err
	}
	sum := sha256.Sum256(full.Bytes())
	hash := hex.EncodeToString(sum[:8])
	dir, err := s.cachePath(filepath.Join("logos", strconv.FormatInt(channelID, 10)), "")
	if err != nil {
		return "", err
	}
	for _, w := range LogoSizes {
		var b bytes.Buffer
		if err := png.Encode(&b, scaleBox(src, w)); err != nil {
			return "", err
		}
		p := filepath.Join(dir, hash+"-w"+strconv.Itoa(w)+".png")
		if err := os.WriteFile(p+".part", b.Bytes(), 0o600); err != nil {
			return "", fmt.Errorf("store live logo: %w", err)
		}
		if err := os.Rename(p+".part", p); err != nil {
			return "", fmt.Errorf("store live logo: %w", err)
		}
	}
	return hash, nil
}

// pruneLogos removes every logo file of the channel but those of hash, after the commit that
// stored hash (review of stage 1b, finding 4).
func (s *Service) pruneLogos(channelID int64, hash string) {
	dir, err := s.cachePath(filepath.Join("logos", strconv.FormatInt(channelID, 10)), "")
	if err != nil {
		return
	}
	old, _ := os.ReadDir(dir)
	for _, e := range old {
		if len(e.Name()) < 16 || e.Name()[:16] != hash {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// decodeSlots bounds the logos decoded and encoded at once (uploads and the logo job): each may
// take up to 16 megapixels in memory (security review of stage 1b, finding 4).
const decodeSlots = 2

// decodeSlot waits for a free slot of logoSem; release frees it.
func (s *Service) decodeSlot(ctx context.Context) (release func(), err error) {
	select {
	case s.logoSem <- struct{}{}:
		return func() { <-s.logoSem }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// largestLogo returns img as NRGBA within a square of w pixels: a small image is copied (at most
// w × w pixels), a larger one shrunk by averaging straight from the decoded image.
func largestLogo(img image.Image, w int) *image.NRGBA {
	b := img.Bounds()
	if n, ok := img.(*image.NRGBA); ok && b.Min == (image.Point{}) {
		return scaleBox(n, w)
	}
	if b.Dx() <= w && b.Dy() <= w {
		dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
		return dst
	}
	sw, sh := b.Dx(), b.Dy()
	f := float64(max(sw, sh)) / float64(w)
	dw, dh := max(1, int(float64(sw)/f+0.5)), max(1, int(float64(sh)/f+0.5))
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		y0, y1 := y*sh/dh, max((y+1)*sh/dh, y*sh/dh+1)
		for x := range dw {
			x0, x1 := x*sw/dw, max((x+1)*sw/dw, x*sw/dw+1)
			var r, g, bl, a, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					c := color.NRGBAModel.Convert(img.At(b.Min.X+sx, b.Min.Y+sy)).(color.NRGBA) //nolint:forcetypeassert // NRGBAModel converts to NRGBA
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

// scaleBox shrinks src to fit a square of w pixels by averaging the covered source pixels; it
// never enlarges.
func scaleBox(src *image.NRGBA, w int) *image.NRGBA {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	if sw <= w && sh <= w {
		return src
	}
	f := float64(max(sw, sh)) / float64(w)
	dw, dh := max(1, int(float64(sw)/f+0.5)), max(1, int(float64(sh)/f+0.5))
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		y0, y1 := y*sh/dh, max((y+1)*sh/dh, y*sh/dh+1)
		for x := range dw {
			x0, x1 := x*sw/dw, max((x+1)*sw/dw, x*sw/dw+1)
			var r, g, b, a, n int
			for sy := y0; sy < y1; sy++ {
				row := src.Pix[sy*src.Stride:]
				for sx := x0; sx < x1; sx++ {
					p := row[sx*4 : sx*4+4]
					r += int(p[0])
					g += int(p[1])
					b += int(p[2])
					a += int(p[3])
					n++
				}
			}
			o := dst.Pix[y*dst.Stride+x*4:]
			o[0], o[1], o[2], o[3] = uint8(r/n), uint8(g/n), uint8(b/n), uint8(a/n) //nolint:gosec // G115: averages of bytes stay below 256
		}
	}
	return dst
}
