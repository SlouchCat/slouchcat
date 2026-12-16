package logo_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/logo"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

func img() image.Image {
	m := image.NewNRGBA(image.Rect(0, 0, 4, 2))
	m.Set(1, 1, color.NRGBA{R: 200, A: 255})
	return m
}

func encoded(t *testing.T, enc func(*bytes.Buffer) error) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := enc(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// pngHeader is a PNG signature and an IHDR chunk claiming w x h, without picture data.
func pngHeader(w, h uint32) []byte {
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr, w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8], ihdr[9] = 8, 6 // 8 bit RGBA
	chunk := append([]byte("IHDR"), ihdr...)
	out := []byte("\x89PNG\r\n\x1a\n")
	out = binary.BigEndian.AppendUint32(out, 13)
	out = append(out, chunk...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(chunk))
}

// webpX is a WebP file with a VP8X header claiming a canvas of w x h.
func webpX(w, h int) []byte {
	b := make([]byte, 30)
	copy(b, "RIFF")
	copy(b[8:], "WEBPVP8X")
	w, h = w-1, h-1
	b[24], b[25], b[26] = byte(w), byte(w>>8), byte(w>>16)
	b[27], b[28], b[29] = byte(h), byte(h>>8), byte(h>>16)
	return b
}

func TestCheck(t *testing.T) {
	cases := []struct {
		name    string
		data    []byte
		demuxer string
		err     error
	}{
		{"png", encoded(t, func(b *bytes.Buffer) error { return png.Encode(b, img()) }), "png_pipe", nil},
		{"jpeg", encoded(t, func(b *bytes.Buffer) error { return jpeg.Encode(b, img(), nil) }), "jpeg_pipe", nil},
		{"gif", encoded(t, func(b *bytes.Buffer) error { return gif.Encode(b, img(), nil) }), "gif", nil},
		{"webp", webpX(400, 200), "webp_pipe", nil},
		{"huge png", pngHeader(100_000, 100_000), "", logo.ErrTooLarge},
		{"huge webp", webpX(16384, 16384), "", logo.ErrTooLarge},
		{"svg with script", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), "", logo.ErrFormat},
		{"html", []byte(`<!DOCTYPE html><html></html>`), "", logo.ErrFormat},
		{"broken png", []byte("\x89PNG\r\n\x1a\nbroken"), "", logo.ErrFormat},
		{"short webp", []byte("RIFF\x00\x00\x00\x00WEBPVP8 "), "", logo.ErrFormat},
		{"empty", nil, "", logo.ErrFormat},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, err := logo.Check(tc.data)
			if d != tc.demuxer || !errors.Is(err, tc.err) {
				t.Errorf("Check = %q, %v, want %q, %v", d, err, tc.demuxer, tc.err)
			}
		})
	}
}

// guarded is the plain guarded client of live TV, except that loopback addresses in allow pass.
func guarded(allow ...string) *http.Client {
	d := &net.Dialer{Control: func(network, address string, c syscall.RawConn) error {
		for _, a := range allow {
			if a == address {
				return nil
			}
		}
		return netguard.RefuseLocal(network, address, c)
	}}
	return &http.Client{Transport: &http.Transport{DialContext: d.DialContext}}
}

func TestFetch(t *testing.T) {
	logoPNG := encoded(t, func(b *bytes.Buffer) error { return png.Encode(b, img()) })
	var calls atomic.Int64
	var referer atomic.Value
	referer.Store("")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if ref := r.Header.Get("Referer"); ref != "" {
			referer.Store(ref)
		}
		switch r.URL.Path {
		case "/logo.png":
			w.Header().Set("Content-Type", "image/svg+xml") // the declared type does not count
			_, _ = w.Write(logoPNG)
		case "/moved":
			http.Redirect(w, r, "/logo.png", http.StatusFound)
		case "/to-userinfo":
			http.Redirect(w, r, "http://u:p@"+r.Host+"/logo.png", http.StatusFound)
		case "/logo.svg":
			_, _ = w.Write([]byte(`<svg><script>alert(1)</script></svg>`))
		case "/big.png":
			_, _ = w.Write(append(append([]byte(nil), logoPNG...), make([]byte, logo.MaxBytes)...))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	host := srv.Listener.Addr().String()
	ok := guarded(host)
	ctx := context.Background()

	b, err := logo.Fetch(ctx, ok, srv.URL+"/logo.png", "Slouchcat/test", "user-FAKE", "pw-FAKE")
	if err != nil || !bytes.Equal(b, logoPNG) {
		t.Fatalf("Fetch = %d bytes, %v", len(b), err)
	}
	if _, err := logo.Fetch(ctx, ok, srv.URL+"/moved", ""); err != nil {
		t.Errorf("redirect: %v", err)
	}
	if r := referer.Load().(string); r != "" {
		t.Errorf("referer sent: %s", r)
	}
	cases := []struct {
		url  string
		err  error
		zero bool // the fake must not be asked
	}{
		{srv.URL + "/logo.svg", logo.ErrFormat, false},
		{srv.URL + "/big.png", logo.ErrTooLarge, false},
		{srv.URL + "/to-userinfo", logo.ErrCredentials, false},
		{"http://u:p@" + host + "/logo.png", logo.ErrCredentials, true},
		{srv.URL + "/live/user-FAKE/pw-FAKE/logo.png", logo.ErrCredentials, true},
		{srv.URL + "/logo.png?password=pw-FAKE", logo.ErrCredentials, true},
		{srv.URL + "/logo.png?pw=pw%2DFAKE", logo.ErrCredentials, true},
		{"file:///etc/passwd", logo.ErrAddress, true},
		{"javascript:alert(1)", logo.ErrAddress, true},
	}
	for _, tc := range cases {
		before := calls.Load()
		_, err := logo.Fetch(ctx, ok, tc.url, "", "user-FAKE", "pw-FAKE")
		if !errors.Is(err, tc.err) {
			t.Errorf("%s: err = %v, want %v", tc.url, err, tc.err)
		}
		if tc.zero && calls.Load() != before {
			t.Errorf("%s: the fake was asked", tc.url)
		}
	}
	var se *logo.StatusError
	if _, err := logo.Fetch(ctx, ok, srv.URL+"/gone.png", ""); !errors.As(err, &se) || se.Code != http.StatusNotFound {
		t.Errorf("404: %v", err)
	}
	// A logo address on a local target: the plain guard refuses it, grants do not count for logos.
	before := calls.Load()
	if _, err := logo.Fetch(ctx, guarded(), srv.URL+"/logo.png", ""); !errors.Is(err, netguard.ErrRefused) {
		t.Errorf("local target: %v", err)
	}
	if calls.Load() != before {
		t.Error("the local target was asked")
	}
}

// fakeRecoder writes a small file at the output path and records the call.
type fakeRecoder struct {
	inFormat string
	outs     []transcode.ImageOutput
	sawInput bool
	fail     bool
}

func (f *fakeRecoder) FitImage(_ context.Context, inPath, inFormat string, outs []transcode.ImageOutput) error {
	f.inFormat, f.outs = inFormat, outs
	_, err := os.Stat(inPath)
	f.sawInput = err == nil
	if f.fail {
		_ = os.WriteFile(outs[0].Path, []byte("half"), 0o600)
		return errors.New("ffmpeg exited 1")
	}
	return os.WriteFile(outs[0].Path, []byte("RIFF-webp"), 0o600)
}

func TestLogoStore(t *testing.T) {
	cache := t.TempDir()
	src := encoded(t, func(b *bytes.Buffer) error { return gif.Encode(b, img(), nil) })
	// A logo of the square form of before package 13 lies in the folder: Store replaces it.
	legacy := filepath.Join(cache, logo.Dir(42), "logo-w256.webp")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, []byte("square"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := &fakeRecoder{}
	hash, err := logo.Store(context.Background(), r, cache, 42, src)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(src)
	if hash != "fit-"+hex.EncodeToString(sum[:]) || hash != logo.Hash(src) {
		t.Errorf("hash %q", hash)
	}
	if r.inFormat != "gif" || len(r.outs) != 1 || r.outs[0].Width != logo.Width || r.outs[0].Format != transcode.ImageWebP || !r.sawInput {
		t.Errorf("recoder call %+v", r)
	}
	if got, err := os.ReadFile(filepath.Join(cache, logo.File(42, hash))); err != nil || string(got) != "RIFF-webp" {
		t.Errorf("stored %q, %v", got, err)
	}
	if want := filepath.Join("images", "live", "42", "logo-fit256.webp"); logo.File(42, hash) != want {
		t.Errorf("file %s, want %s", logo.File(42, hash), want)
	}
	// The plain hash of a square logo names the old file until it is encoded anew.
	if want := filepath.Join("images", "live", "42", "logo-w256.webp"); logo.File(42, hex.EncodeToString(sum[:])) != want {
		t.Errorf("square file %s, want %s", logo.File(42, hex.EncodeToString(sum[:])), want)
	}
	if !logo.Stored(cache, 42, hash) || logo.Stored(cache, 42, hex.EncodeToString(sum[:])) {
		t.Error("Stored does not follow the files")
	}
	entries, _ := os.ReadDir(filepath.Join(cache, logo.Dir(42)))
	if len(entries) != 1 || entries[0].Name() != "logo-fit256.webp" {
		t.Errorf("folder holds %v, want only the new logo (the square one removed)", entries)
	}

	// A failed recode leaves the old logo and no temporary file.
	if _, err := logo.Store(context.Background(), &fakeRecoder{fail: true}, cache, 42, src); err == nil {
		t.Error("failed recode stored")
	}
	if entries, _ := os.ReadDir(filepath.Join(cache, logo.Dir(42))); len(entries) != 1 {
		t.Errorf("folder after failure holds %v", entries)
	}
	if _, err := logo.Store(context.Background(), r, cache, 43, []byte("<svg/>")); !errors.Is(err, logo.ErrFormat) {
		t.Errorf("svg: %v", err)
	}
	if err := logo.Remove(cache, 42); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cache, logo.Dir(42))); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("folder left: %v", err)
	}
}

// webpSize reads the canvas of a WebP file (VP8, VP8L or VP8X) for the test.
func webpSize(t *testing.T, b []byte) (int, int) {
	t.Helper()
	if len(b) < 30 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		t.Fatalf("no WebP: % x", b[:min(len(b), 16)])
	}
	switch string(b[12:16]) {
	case "VP8 ":
		return int(binary.LittleEndian.Uint16(b[26:]) & 0x3FFF), int(binary.LittleEndian.Uint16(b[28:]) & 0x3FFF)
	case "VP8L":
		v := binary.LittleEndian.Uint32(b[21:])
		return int(v&0x3FFF) + 1, int(v>>14&0x3FFF) + 1
	case "VP8X":
		return (int(b[24]) | int(b[25])<<8 | int(b[26])<<16) + 1, (int(b[27]) | int(b[28])<<8 | int(b[29])<<16) + 1
	}
	t.Fatalf("unknown WebP chunk %q", b[12:16])
	return 0, 0
}

// TestLogoStoreOwnProportion runs ffmpeg through transcode.Runner: a wide, a square, a tall and an
// extreme logo are stored in their own proportion, the longer side logo.Width, the shorter side at
// least 1 px, without padding to a square.
func TestLogoStoreOwnProportion(t *testing.T) {
	r := transcode.Runner{FFmpegPath: "ffmpeg", FFprobePath: "ffprobe"}
	if _, err := r.Version(context.Background()); err != nil { // ffmpeg and ffprobe come together
		t.Skipf("ffmpeg not available: %v", err)
	}
	for i, c := range []struct{ w, h, wantW, wantH int }{
		{400, 100, 256, 64},  // wide: a broadcaster's wordmark
		{120, 120, 256, 256}, // square
		{90, 180, 128, 256},  // tall
		{2000, 1, 256, 1},    // 2000:1, rounds to 0 px
		{1, 2000, 1, 256},    // 1:2000
	} {
		m := image.NewNRGBA(image.Rect(0, 0, c.w, c.h))
		for y := range c.h {
			for x := range c.w {
				m.SetNRGBA(x, y, color.NRGBA{R: 200, G: 40, B: 40, A: 255})
			}
		}
		src := encoded(t, func(b *bytes.Buffer) error { return png.Encode(b, m) })
		cache := t.TempDir()
		id := int64(100 + i)
		hash, err := logo.Store(context.Background(), r, cache, id, src)
		if err != nil {
			t.Fatalf("%dx%d: %v", c.w, c.h, err)
		}
		b, err := os.ReadFile(filepath.Join(cache, logo.File(id, hash)))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := logo.Check(b); err != nil {
			t.Fatalf("%dx%d: stored file unusable: %v", c.w, c.h, err)
		}
		if w, h := webpSize(t, b); w != c.wantW || h != c.wantH {
			t.Fatalf("%dx%d: stored %dx%d, want %dx%d", c.w, c.h, w, h, c.wantW, c.wantH)
		}
	}
}
