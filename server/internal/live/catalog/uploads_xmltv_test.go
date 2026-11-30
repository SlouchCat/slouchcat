package catalog

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestUploadXMLTV (stage 2, uploadLiveFile kind xmltv): an XMLTV upload is stored as it came for
// package live/epg, apart from the M3U uploads, and expires after an hour like them.
func TestUploadXMLTV(t *testing.T) {
	h := newHarness(t)
	body := `<?xml version="1.0"?><tv><channel id="a.invalid"><display-name>A</display-name></channel></tv>`
	up, err := h.svc.Upload(h.ctx, "xmltv", strings.NewReader(body))
	if err != nil || up.Bytes != int64(len(body)) || len(up.SHA256) != 64 {
		t.Fatalf("upload %+v %v", up, err)
	}
	p, err := h.svc.XMLTVUpload(up.ID)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != body {
		t.Error("the upload changed its content")
	}
	if _, err := h.svc.uploadPath(up.ID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("an XMLTV upload is an M3U upload: %v", err)
	}
	if _, err := h.svc.XMLTVUpload("../" + up.ID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("a path as id: %v", err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.XMLTVUpload(up.ID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("expired upload: %v", err)
	}
	if n, err := h.svc.Sweep(h.ctx); err != nil || n != 1 {
		t.Errorf("sweep %d %v", n, err)
	}
	if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
		t.Error("the expired upload is still there")
	}
	if _, err := h.svc.Upload(h.ctx, "xz", strings.NewReader(body)); err == nil {
		t.Error("an unknown kind was stored")
	}
}

// S2 of the review: an upload that would end below the reserve of the cache volume is refused
// before a byte is written (disk_reserve), an XMLTV file with room for its 1 GiB limit, an M3U
// list with room for its 200 MiB.
func TestUploadBelowReserve(t *testing.T) {
	var free uint64
	h := newHarness(t, func(_ *harness, o *Options) {
		o.Free = func(string) (uint64, uint64, error) { return free, 1 << 40, nil }
	})
	var reserve uint64 = max(reserveMin, (1<<40)/100*reservePercent)
	body := `<?xml version="1.0"?><tv/>`
	for _, c := range []struct {
		kind  string
		free  uint64
		valid bool
	}{
		{"xmltv", reserve + model.MaxLiveXMLTVUploadBytes - 1, false},
		{"xmltv", reserve + model.MaxLiveXMLTVUploadBytes, true},
		{"m3u", reserve + maxListBytes - 1, false},
		{"m3u", 0, false},
	} {
		free = c.free
		_, err := h.svc.Upload(h.ctx, c.kind, strings.NewReader(body))
		var verr *model.ValidationError
		if got := errors.As(err, &verr); got == c.valid {
			t.Errorf("%s with %d free: %v", c.kind, c.free, err)
		}
		if !c.valid && (verr == nil || !strings.Contains(verr.Error(), "disk_reserve")) {
			t.Errorf("%s: not disk_reserve: %v", c.kind, err)
		}
	}
	entries, _ := os.ReadDir(h.svc.cacheDir + "/uploads")
	if len(entries) != 1 {
		t.Errorf("%d files in the uploads, want the one accepted", len(entries))
	}
}
