package catalog

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// previewForCreate tests a list of 12 entries as the wizard does before a create and returns the
// write that creates the source from that preview.
func previewForCreate(h *harness) model.LiveSourceWrite {
	h.t.Helper()
	u := h.put("/once.m3u", m3u(streamBase, 12, nil))
	res, err := h.svc.TestSource(h.ctx, 0, model.LiveSourceWrite{Kind: ptr(kindURL), URL: ptr(u)})
	if err != nil || res.PreviewImportID == 0 {
		h.t.Fatalf("test %+v %v", res, err)
	}
	return model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("Einmal"), URL: ptr(u), PreviewImportID: ptr(res.PreviewImportID)}
}

func isPreviewNotFound(err error) bool {
	var verr *model.ValidationError
	if !errors.As(err, &verr) || len(verr.Fields) != 1 {
		return false
	}
	return verr.Fields[0].Field == "previewImportId" && verr.Fields[0].Code == "not_found"
}

// TestCreateWithPreviewOnce: a create with a preview is all or nothing (LA-03 step 6). An expired
// preview adds no source; a preview serves one create, also when two arrive at once; a preview
// that fails after the commit leaves no source behind.
func TestCreateWithPreviewOnce(t *testing.T) {
	t.Run("expired", func(t *testing.T) {
		h := newHarness(t)
		w := previewForCreate(h)
		h.exec(`UPDATE live_source_imports SET started_at = started_at - ? WHERE id = ?`,
			previewTTL.Milliseconds()+1000, *w.PreviewImportID)
		if _, err := h.svc.CreateSource(h.ctx, w); !isPreviewNotFound(err) {
			t.Fatalf("create from an expired preview: %v", err)
		}
		if n := h.count(`SELECT count(*) FROM live_sources`); n != 0 {
			t.Errorf("%d sources after an expired preview, want 0", n)
		}
	})
	t.Run("twice in a row", func(t *testing.T) {
		h := newHarness(t)
		w := previewForCreate(h)
		a, err := h.svc.CreateSource(h.ctx, w)
		if err != nil || a.Channels != 12 {
			t.Fatalf("first create %+v %v", a, err)
		}
		if _, err := h.svc.CreateSource(h.ctx, w); !isPreviewNotFound(err) {
			t.Fatalf("second create from the same preview: %v", err)
		}
		if n := h.count(`SELECT count(*) FROM live_sources`); n != 1 {
			t.Errorf("%d sources, want 1", n)
		}
		if n := h.count(`SELECT count(*) FROM live_channels`); n != 12 {
			t.Errorf("%d channels, want 12", n)
		}
	})
	t.Run("at once", func(t *testing.T) {
		h := newHarness(t)
		w := previewForCreate(h)
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i := range errs {
			wg.Go(func() { _, errs[i] = h.svc.CreateSource(h.ctx, w) })
		}
		wg.Wait()
		ok := 0
		for _, err := range errs {
			switch {
			case err == nil:
				ok++
			case !isPreviewNotFound(err):
				t.Errorf("create: %v", err)
			}
		}
		if ok != 1 {
			t.Errorf("%d creates succeeded, want 1", ok)
		}
		if n := h.count(`SELECT count(*) FROM live_sources`); n != 1 {
			t.Errorf("%d sources, want 1", n)
		}
		if n := h.count(`SELECT count(*) FROM live_channels`); n != 12 {
			t.Errorf("%d channels, want 12", n)
		}
	})
	t.Run("apply fails after the commit", func(t *testing.T) {
		h := newHarness(t)
		w := previewForCreate(h)
		if err := os.Remove(filepath.Join(h.cache, "live", "previews", previewFile(*w.PreviewImportID))); err != nil {
			t.Fatal(err)
		}
		if _, err := h.svc.CreateSource(h.ctx, w); !isPreviewNotFound(err) {
			t.Fatalf("create without the preview file: %v", err)
		}
		for _, table := range []string{"live_sources", "live_channels", "live_source_imports"} {
			if n := h.count(`SELECT count(*) FROM ` + table); n != 0 {
				t.Errorf("%d rows in %s after the failed create, want 0", n, table)
			}
		}
	})
}
