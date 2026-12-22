// Package logo fetches and recodes the logos of live TV channels (concept 31 section 10.3,
// K31-S-05), after the pattern of the webradio's station logos: the server fetches a logo itself, in
// the background job or, for an entry of a channel list the administration shows, on the
// administrator's request (entry.go; concept 34 section 4.2), never on a viewer's request; only raster images (PNG, JPEG, GIF,
// WebP) whose dimensions are checked before anything decodes them; always encoded anew through
// package transcode as one WebP in the logo's own proportion (longer side Width) below
// <cacheDir>/images/live/<channel>/, versioned by the SHA-256 of the source marked with the form of
// the file (logo_hash, plan B.27; Hash). Logos use no network grants (the caller hands in
// the plain guarded client) and no credentials go to a logo address. The package has no database
// and does not log; errors are classes without the address.
package logo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // DecodeConfig of GIF logos
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/netguard"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

const (
	// MaxBytes is the largest logo fetched.
	MaxBytes = 5 << 20
	// Width is the longer side of the stored logo; the shorter one follows its proportion.
	Width = 256
	// form marks a logo hash of the current form of the file (FitImage, own proportion); a hash
	// without it is the plain SHA-256 of a logo stored padded to a square under legacyName, which
	// the logo job encodes anew.
	form = "fit-"
	// legacyName is the file of a logo of the square form (before package 13).
	legacyName = "logo-w256.webp"
	// fetchTimeout bounds one fetch of a logo.
	fetchTimeout = 30 * time.Second
	// MediaType is the fixed type a logo is delivered with.
	MediaType = "image/webp"
)

// Errors of the package.
var (
	// ErrAddress: the logo address is no http(s) address with a host.
	ErrAddress = errors.New("logo: address unusable")
	// ErrCredentials: the logo address carries user info or a credential of the source; it is
	// never fetched (K31-S-01 c).
	ErrCredentials = errors.New("logo: address carries credentials")
	// ErrTooLarge: the logo is larger than MaxBytes or has more than transcode.MaxImagePixels.
	ErrTooLarge = errors.New("logo: image too large")
	// ErrFormat: the logo is no PNG, JPEG, GIF or WebP (an SVG, an HTML page, a broken header).
	ErrFormat = errors.New("logo: no raster image")
)

// StatusError is an HTTP status other than 2xx.
type StatusError struct{ Code int }

func (e *StatusError) Error() string { return "logo: answered HTTP " + strconv.Itoa(e.Code) }

// Recoder encodes an image anew: transcode.Runner (FitImage scales into a square in the image's
// own proportion, without padding, and reads only the local file with the named demuxer).
type Recoder interface {
	FitImage(ctx context.Context, inPath, inFormat string, outs []transcode.ImageOutput) error
}

// Fetch fetches the logo at rawURL through client, the plain guarded client of live TV (netguard,
// no grants of a source), with userAgent when not empty. An address with user info or one of
// secrets (the user name and the password of the source) in it is refused before any request.
// The answer is checked by its content (Check), not by its declared type.
func Fetch(ctx context.Context, client *http.Client, rawURL, userAgent string, secrets ...string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, ErrAddress
	}
	if u.User != nil {
		return nil, ErrCredentials
	}
	plain, _ := url.PathUnescape(rawURL)
	for _, s := range secrets {
		if s != "" && (strings.Contains(rawURL, s) || strings.Contains(plain, s) || strings.Contains(rawURL, url.QueryEscape(s))) {
			return nil, ErrCredentials
		}
	}
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, ErrAddress
	}
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	c := *client // the same transport; redirects follow the logo rules
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > 5 {
			return errors.New("logo: more than 5 redirects")
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return ErrAddress
		}
		if req.URL.User != nil {
			return ErrCredentials
		}
		req.Header.Del("Referer")
		return nil
	}
	resp, err := c.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) && ue.Err != nil && strings.Contains(ue.Err.Error(), "Location header") {
			ue.Err = errors.New("redirect target unusable")
		}
		return nil, netguard.Clean(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &StatusError{Code: resp.StatusCode}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, MaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("logo: read: %w", netguard.Clean(err))
	}
	if len(b) > MaxBytes {
		return nil, ErrTooLarge
	}
	if _, err := Check(b); err != nil {
		return nil, err
	}
	return b, nil
}

// Check returns the ffmpeg demuxer of a usable logo: PNG, JPEG, GIF or WebP by its signature,
// with its dimensions read from the header (nothing decodes the picture) and at most
// transcode.MaxImagePixels.
func Check(b []byte) (string, error) {
	var w, h int
	var demuxer string
	switch {
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		var ok bool
		if w, h, ok = webpSize(b); !ok {
			return "", ErrFormat
		}
		demuxer = "webp_pipe"
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")), bytes.HasPrefix(b, []byte{0xFF, 0xD8, 0xFF}),
		bytes.HasPrefix(b, []byte("GIF87a")), bytes.HasPrefix(b, []byte("GIF89a")):
		cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil {
			return "", ErrFormat
		}
		w, h, demuxer = cfg.Width, cfg.Height, transcode.ImageDemuxer(format)
	default:
		return "", ErrFormat
	}
	if w <= 0 || h <= 0 || demuxer == "" {
		return "", ErrFormat
	}
	if int64(w)*int64(h) > transcode.MaxImagePixels {
		return "", ErrTooLarge
	}
	return demuxer, nil
}

// webpSize reads the canvas of a WebP file (VP8, VP8L or VP8X).
func webpSize(b []byte) (int, int, bool) {
	if len(b) < 30 {
		return 0, 0, false
	}
	switch string(b[12:16]) {
	case "VP8 ":
		if b[23] == 0x9d && b[24] == 0x01 && b[25] == 0x2a {
			return int(binary.LittleEndian.Uint16(b[26:]) & 0x3FFF), int(binary.LittleEndian.Uint16(b[28:]) & 0x3FFF), true
		}
	case "VP8L":
		if b[20] == 0x2f {
			v := binary.LittleEndian.Uint32(b[21:])
			return int(v&0x3FFF) + 1, int(v>>14&0x3FFF) + 1, true
		}
	case "VP8X":
		return (int(b[24]) | int(b[25])<<8 | int(b[26])<<16) + 1, (int(b[27]) | int(b[28])<<8 | int(b[29])<<16) + 1, true
	}
	return 0, 0, false
}

// Dir is the folder of a channel's logo, relative to the cache directory.
func Dir(channelID int64) string {
	return filepath.Join("images", "live", strconv.FormatInt(channelID, 10))
}

// Hash is the logo hash of src in the current form: the SHA-256 of src in hex, marked with the form
// of the file, so that a logo stored in an older form never counts as unchanged and its version
// towards the clients changes with the form.
func Hash(src []byte) string {
	sum := sha256.Sum256(src)
	return form + hex.EncodeToString(sum[:])
}

// File is the logo of a channel with the logo hash hash, relative to the cache directory (open it
// through package paths): the file of the current form, or the square file of a hash without the
// mark of the form, until the logo job has encoded that logo anew.
func File(channelID int64, hash string) string {
	if !strings.HasPrefix(hash, form) {
		return filepath.Join(Dir(channelID), legacyName)
	}
	return filepath.Join(Dir(channelID), "logo-fit"+strconv.Itoa(Width)+".webp")
}

// Stored reports whether the file of the logo hash hash is in the cache below cacheDir.
func Stored(cacheDir string, channelID int64, hash string) bool {
	st, err := os.Stat(filepath.Join(cacheDir, File(channelID, hash)))
	return err == nil && st.Mode().IsRegular()
}

// Store checks src, encodes it anew as the WebP of the channel in its own proportion below cacheDir
// (written to a temporary name, then renamed, so a reader never sees half a file), removes the
// square file of the older form and returns the logo hash (Hash).
func Store(ctx context.Context, r Recoder, cacheDir string, channelID int64, src []byte) (string, error) {
	if cacheDir == "" {
		return "", errors.New("logo: no cache directory")
	}
	hash := Hash(src)
	if err := encode(ctx, r, filepath.Join(cacheDir, File(channelID, hash)), src); err != nil {
		return "", err
	}
	if err := os.Remove(filepath.Join(cacheDir, Dir(channelID), legacyName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("logo: remove the square logo: %w", err)
	}
	return hash, nil
}

// encode checks src and encodes it anew as the WebP final, in its own proportion, by a temporary name
// in the same folder.
func encode(ctx context.Context, r Recoder, final string, src []byte) error {
	demuxer, err := Check(src)
	if err != nil {
		return err
	}
	dir := filepath.Dir(final)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("logo: folder: %w", err)
	}
	in, err := os.CreateTemp(dir, "source-*.tmp")
	if err != nil {
		return fmt.Errorf("logo: source file: %w", err)
	}
	inPath := in.Name()
	defer func() { _ = os.Remove(inPath) }()
	if _, err := in.Write(src); err != nil {
		_ = in.Close()
		return fmt.Errorf("logo: source file: %w", err)
	}
	if err := in.Close(); err != nil {
		return fmt.Errorf("logo: source file: %w", err)
	}
	tmp := final + ".tmp"
	if err := r.FitImage(ctx, inPath, demuxer, []transcode.ImageOutput{{Path: tmp, Width: Width, Format: transcode.ImageWebP}}); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("logo: recode: %w", err)
	}
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("logo: store: %w", err)
	}
	return nil
}

// Remove deletes the logo folder of a channel (a channel removed, a logo gone from the source).
func Remove(cacheDir string, channelID int64) error {
	if cacheDir == "" {
		return nil
	}
	return os.RemoveAll(filepath.Join(cacheDir, Dir(channelID)))
}
