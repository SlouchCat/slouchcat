package live

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/logo"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// pngLogo is the source the test's logo server answers with.
func pngLogo(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 8, 2))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// TestLogoSquareEncodedAnew is package 13: a logo stored padded to a square before (plain SHA-256
// as logo_hash, file logo-w256.webp) is served as it was until the logo job has fetched its
// unchanged source again and encoded it in its own proportion; then its version towards the
// clients changes and the square file is gone. A fetch that fails keeps the square logo.
func TestLogoSquareEncodedAnew(t *testing.T) {
	src := pngLogo(t)
	var requests atomic.Int32
	var fail atomic.Bool
	lu := livetest.NewUpstream(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		if fail.Load() {
			http.NotFound(w, nil)
			return
		}
		_, _ = w.Write(src)
	}))
	t.Cleanup(lu.Close)
	rec := &fakeRecoder{}
	cache := t.TempDir()
	e, r := grantEnv(t, WithCacheDir(cache), WithLogoRecoder(rec))
	r.set(logoHost, logoHost, lu)
	e.answer().set(listAddress, "#EXTM3U\n#EXTINF:-1 tvg-logo=\"http://198.51.100.21/eins.png\",Eins\nhttp://198.51.100.7/1.ts\n")
	list := e.createList("Liste", listAddress, model.LiveSourceInput{})
	e.s.bg.Wait()
	id := e.channelsOf(list.ID)["Eins"].id
	if requests.Load() != 1 || rec.calls != 1 {
		t.Fatalf("%d requests, %d encodings after the sync", requests.Load(), rec.calls)
	}

	// The state of an installation before package 13: the plain hash and the square file.
	sum := sha256.Sum256(src)
	plain := hex.EncodeToString(sum[:])
	if err := liveq.New(e.s.db.Write).SetLiveChannelLogo(t.Context(), liveq.SetLiveChannelLogoParams{LogoState: logoOK,
		LogoHash: sql.NullString{String: plain, Valid: true}, ID: id}); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(cache, logo.Dir(id))); err != nil {
		t.Fatal(err)
	}
	square := filepath.Join(cache, logo.Dir(id), "logo-w256.webp")
	if err := os.MkdirAll(filepath.Dir(square), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(square, []byte("RIFF-square"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.s.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	viewer := viewerSession(1, 1, 10)
	version := func() string {
		chs, err := e.channels(t.Context(), nil, viewer)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range chs {
			if c.ID == id {
				return c.LogoVersion
			}
		}
		t.Fatal("channel not listed")
		return ""
	}
	serve := func(v string) string {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/live/channels/"+strconv.FormatInt(id, 10)+"/logo?v="+v, nil)
		if err := e.s.ServeLogo(w, req, viewer, id); err != nil || w.Code != http.StatusOK || w.Header().Get("ETag") != `"`+v+`"` {
			t.Fatalf("logo %q: %d %v %v", v, w.Code, w.Header(), err)
		}
		return w.Body.String()
	}
	if v := version(); v != plain {
		t.Fatalf("version before the run %q, want the plain hash", v)
	}
	if got := serve(plain); got != "RIFF-square" {
		t.Fatalf("square logo served as %q", got)
	}

	// The source cannot be fetched: the square logo stays, under its version.
	fail.Store(true)
	if err := e.s.FetchLogos(t.Context()); err == nil {
		t.Fatal("a failed fetch counts as failed")
	}
	if requests.Load() != 2 || rec.calls != 1 {
		t.Fatalf("%d requests, %d encodings after the failed run", requests.Load(), rec.calls)
	}
	if err := e.s.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	if v := version(); v != plain || serve(plain) != "RIFF-square" {
		t.Fatalf("after the failed run: version %q", v)
	}

	// The unchanged source is fetched again and encoded in its own proportion.
	fail.Store(false)
	if err := e.s.FetchLogos(t.Context()); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 3 || rec.calls != 2 {
		t.Fatalf("%d requests, %d encodings; the square logo was not encoded anew", requests.Load(), rec.calls)
	}
	v := version()
	if v != logo.Hash(src) || !strings.HasPrefix(v, "fit-") || v == plain {
		t.Fatalf("version after the run %q, want %q", v, logo.Hash(src))
	}
	if got := serve(v); got != "RIFF-webp" {
		t.Fatalf("new logo served as %q", got)
	}
	if _, err := os.Stat(square); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("square file left: %v", err)
	}
	// The old version names a file that is gone: 404, never the new picture under the old version.
	w := httptest.NewRecorder()
	if err := e.s.serveLogo(w, httptest.NewRequest(http.MethodGet, "/", nil), id, plain); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("old version: %v", err)
	}

	// A logo in the current form is not due again.
	if err := e.s.FetchLogos(t.Context()); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 3 || rec.calls != 2 {
		t.Fatalf("%d requests, %d encodings; a current logo was fetched again", requests.Load(), rec.calls)
	}
}
