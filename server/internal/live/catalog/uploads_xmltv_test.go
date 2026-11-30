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
