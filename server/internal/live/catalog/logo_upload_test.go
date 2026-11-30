package catalog

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// withIHDR returns a PNG whose header claims w × h pixels (with a correct checksum), so the size
// check can be proven without the memory of such an image.
func withIHDR(t testing.TB, data []byte, w, h uint32) []byte {
	t.Helper()
	out := slices.Clone(data)
	// signature (8), length (4), "IHDR" (4), width (4), height (4), 5 bytes, CRC (4)
	binary.BigEndian.PutUint32(out[16:], w)
	binary.BigEndian.PutUint32(out[20:], h)
	binary.BigEndian.PutUint32(out[29:], crc32.ChecksumIEEE(out[12:29]))
	return out
}

// withText adds a tEXt chunk after the header: a marker that must not reach the stored file.
func withText(data []byte, text string) []byte {
	chunk := append([]byte("tEXt"), []byte("Comment\x00"+text)...)
	var b bytes.Buffer
	b.Write(data[:33])
	_ = binary.Write(&b, binary.BigEndian, uint32(len(chunk)-4))
	b.Write(chunk)
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	b.Write(data[33:])
	return b.Bytes()
}

// TestUploadLogo is part of AK-L-055 (own logo, LTV-006.08) with SM-13: only PNG by its content,
// the bounds of 1a from the header, the decoder in Go; the stored file is a PNG encoded anew in
// the three widths, never the upload itself; the logo mode upload and the lock survive an import.
func TestUploadLogo(t *testing.T) {
	h := newHarness(t)
	src := h.createURLSource("L", h.put("/l.m3u", m3u(streamBase, 2, nil)))
	h.runImport(src.ID)
	ch := h.channelIDs(src.ID)["s001.invalid"]

	good := withText(testPNG(t, 700, 350), "SECRET-MARKER")
	got, err := h.svc.UploadLogo(h.ctx, ch, bytes.NewReader(good))
	if err != nil {
		t.Fatal(err)
	}
	if got.LogoHash == "" || !slices.Contains(got.Locks, "logo") {
		t.Fatalf("after the upload %+v", got)
	}
	var mode, state string
	_ = h.db.Read.QueryRow(`SELECT logo_mode, logo_state FROM live_channels WHERE id = ?`, ch).Scan(&mode, &state)
	if mode != "upload" || state != "ok" {
		t.Fatalf("mode %q, state %q", mode, state)
	}
	for _, w := range LogoSizes {
		p, err := h.svc.LogoFile(ch, got.LogoHash, w)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil || format != "png" || cfg.Width != min(w, 700) || bytes.Contains(b, []byte("SECRET-MARKER")) || bytes.Equal(b, good) {
			t.Errorf("width %d: %+v %s %v (stored as uploaded?)", w, cfg, format, err)
		}
	}
	// An import keeps the own logo: mode, state and hash stay, no fetch is queued.
	h.runImport(src.ID)
	if c, _ := h.svc.AdminChannel(h.ctx, ch); c.LogoHash != got.LogoHash {
		t.Errorf("the import replaced the logo: %q", c.LogoHash)
	}
	_ = h.db.Read.QueryRow(`SELECT logo_mode, logo_state FROM live_channels WHERE id = ?`, ch).Scan(&mode, &state)
	if mode != "upload" || state != "ok" {
		t.Errorf("after the import: mode %q, state %q", mode, state)
	}

	before := h.tableHash()
	field := func(err error) string {
		var verr *model.ValidationError
		if !errors.As(err, &verr) || len(verr.Fields) != 1 || verr.Fields[0].Field != "file" {
			return fmt.Sprint("no validation error: ", err)
		}
		return verr.Fields[0].Code
	}
	for name, c := range map[string]struct {
		data []byte
		code string
	}{
		"empty":        {nil, uploadRequired},
		"jpeg":         {encodeJPEG(t), uploadUnsupported},
		"gif":          {encodeGIF(t), uploadUnsupported},
		"svg":          {[]byte(`<svg xmlns="http://www.w3.org/2000/svg"><rect width="1" height="1"/></svg>`), uploadUnsupported},
		"webp":         {[]byte("RIFF\x24\x00\x00\x00WEBPVP8 "), uploadUnsupported},
		"wide":         {withIHDR(t, testPNG(t, 2, 2), maxLogoSide+1, 2), uploadTooLarge},
		"megapixels":   {withIHDR(t, testPNG(t, 2, 2), 4000, 4001), uploadTooLarge},
		"16 bits":      {encodePNG(t, image.NewNRGBA64(image.Rect(0, 0, 8, 8))), uploadUnsupported},
		"16-bit gray":  {encodePNG(t, image.NewGray16(image.Rect(0, 0, 8, 8))), uploadUnsupported},
		"truncated":    {good[:len(good)/2], uploadInvalid},
		"bad checksum": {append(slices.Clone(good[:29]), append([]byte{0, 0, 0, 0}, good[33:]...)...), uploadInvalid},
		"too long":     {append(slices.Clone(good), make([]byte, maxLogoBytes)...), uploadInvalid},
	} {
		if code := field(func() error { _, err := h.svc.UploadLogo(h.ctx, ch, bytes.NewReader(c.data)); return err }()); code != c.code {
			t.Errorf("%s: %s, want %s", name, code, c.code)
		}
	}
	if h.tableHash() != before {
		t.Error("a refused upload changed the tables")
	}
	if _, err := h.svc.UploadLogo(h.ctx, 99999, bytes.NewReader(good)); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown channel: %v", err)
	}
}

// TestUploadNotReplacedByFetch: a logo fetch that was queued before the upload never replaces the
// uploaded logo (logoMu and the check of the mode).
func TestUploadNotReplacedByFetch(t *testing.T) {
	h := newHarness(t)
	src := h.createURLSource("L", h.put("/l.m3u", m3u(streamBase, 1, nil)))
	h.runImport(src.ID)
	ch := h.channelIDs(src.ID)["s001.invalid"]
	rows, err := h.svc.read.ListQueuedLiveLogos(h.ctx, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("queued %v %v", rows, err)
	}
	up, err := h.svc.UploadLogo(h.ctx, ch, bytes.NewReader(testPNG(t, 40, 40)))
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 10, 10))
	if err := h.svc.setQueuedLogo(h.ctx, liveq.New(h.db.Write), rows[0], img, "failed"); err != nil {
		t.Fatal(err)
	}
	if c, _ := h.svc.AdminChannel(h.ctx, ch); c.LogoHash != up.LogoHash {
		t.Errorf("the fetch replaced the upload: %q, want %q", c.LogoHash, up.LogoHash)
	}
}

// TestUploadKeepsTheOldLogoOnAFailedWrite: the files of the logo the row names stay until the
// write that names the new one committed, and a full set of decoding slots makes an upload wait
// for its context instead of decoding a third image at once (review of stage 1b, finding 4).
func TestUploadKeepsTheOldLogoOnAFailedWrite(t *testing.T) {
	h := newHarness(t)
	src := h.createURLSource("L", h.put("/l.m3u", m3u(streamBase, 1, nil)))
	h.runImport(src.ID)
	ch := h.channelIDs(src.ID)["s001.invalid"]
	first, err := h.svc.UploadLogo(h.ctx, ch, bytes.NewReader(testPNG(t, 40, 40)))
	if err != nil {
		t.Fatal(err)
	}
	h.exec(`CREATE TRIGGER fail_logo BEFORE UPDATE OF logo_hash ON live_channels BEGIN SELECT RAISE(ABORT, 'refused'); END`)
	if _, err := h.svc.UploadLogo(h.ctx, ch, bytes.NewReader(testPNG(t, 60, 30))); err == nil {
		t.Fatal("the write did not fail")
	}
	if c, _ := h.svc.AdminChannel(h.ctx, ch); c.LogoHash != first.LogoHash {
		t.Fatalf("hash %q, want %q", c.LogoHash, first.LogoHash)
	}
	for _, w := range LogoSizes {
		p, err := h.svc.LogoFile(ch, first.LogoHash, w)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(p); err != nil {
			t.Errorf("width %d of the logo the row names: %v", w, err)
		}
	}
	h.exec(`DROP TRIGGER fail_logo`)
	second, err := h.svc.UploadLogo(h.ctx, ch, bytes.NewReader(testPNG(t, 60, 30)))
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := h.svc.LogoFile(ch, first.LogoHash, LogoSizes[0]); second.LogoHash == first.LogoHash || fileExists(p) {
		t.Errorf("the old logo stayed after the commit: %q", second.LogoHash)
	}

	for range decodeSlots {
		h.svc.logoSem <- struct{}{}
	}
	ctx, cancel := context.WithTimeout(h.ctx, 50*time.Millisecond)
	defer cancel()
	if _, err := h.svc.UploadLogo(ctx, ch, bytes.NewReader(testPNG(t, 20, 20))); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("with every slot taken: %v", err)
	}
	for range decodeSlots {
		<-h.svc.logoSem
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func encodePNG(t testing.TB, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func encodeJPEG(t testing.TB) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func encodeGIF(t testing.TB) []byte {
	t.Helper()
	var b bytes.Buffer
	p := image.NewPaletted(image.Rect(0, 0, 8, 8), color.Palette{color.Black, color.White})
	if err := gif.Encode(&b, p, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// FuzzDecodeUploadedLogo is the fuzz corpus of the upload (AK-L-055, SM-13): no input panics, and
// every accepted image is a PNG within the bounds of 1a whose decoded size is that of its header.
func FuzzDecodeUploadedLogo(f *testing.F) {
	small := encodePNG(f, image.NewNRGBA(image.Rect(0, 0, 3, 2)))
	for _, seed := range [][]byte{
		small,
		encodePNG(f, image.NewGray(image.Rect(0, 0, 1, 1))),
		encodePNG(f, image.NewPaletted(image.Rect(0, 0, 4, 4), color.Palette{color.Black, color.White})),
		encodePNG(f, image.NewNRGBA64(image.Rect(0, 0, 2, 2))),
		withIHDR(f, small, maxLogoSide+1, 1),
		withIHDR(f, small, 1, 0),
		withIHDR(f, small, 0xFFFFFFFF, 0xFFFFFFFF),
		withText(small, "x"),
		small[:20],
		pngSignature,
		encodeJPEG(f),
		[]byte("<svg/>"),
		{},
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		img, code := decodeUploadedLogo(data)
		if code != "" {
			if img != nil {
				t.Fatalf("code %s with an image", code)
			}
			return
		}
		if !bytes.HasPrefix(data, pngSignature) {
			t.Fatal("accepted without the PNG signature")
		}
		b := img.Bounds()
		if b.Dx() < 1 || b.Dy() < 1 || b.Dx() > maxLogoSide || b.Dy() > maxLogoSide || b.Dx()*b.Dy() > maxLogoPixels {
			t.Fatalf("accepted %v", b)
		}
		switch img.ColorModel() {
		case color.RGBA64Model, color.NRGBA64Model, color.Gray16Model:
			t.Fatal("accepted 16 bits a channel")
		}
	})
}
