package catalog

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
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

// committedSources is the last id SQLite handed out for live_sources (AUTOINCREMENT): a create
// rolled back leaves it, one committed and removed again does not.
func committedSources(h *harness) int {
	h.t.Helper()
	return h.count(`SELECT COALESCE((SELECT seq FROM sqlite_sequence WHERE name = 'live_sources'), 0)`)
}

// visibleChannels counts the channels that are no tombstones.
func visibleChannels(h *harness) int {
	h.t.Helper()
	return h.count(`SELECT count(*) FROM live_channels WHERE deleted_at IS NULL`)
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
		// Refused in the transaction, not created and removed again.
		if n := committedSources(h); n != 0 {
			t.Errorf("an expired preview committed %d sources, want 0", n)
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
		if n := committedSources(h); n != 1 {
			t.Errorf("%d sources committed, want 1: the used preview is refused in the transaction", n)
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
		if n := committedSources(h); n != 1 {
			t.Errorf("%d sources committed, want 1", n)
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
	t.Run("preview kept after the apply", func(t *testing.T) {
		// The channels are in when the preview row cannot be deleted (a cancelled request): the
		// create succeeds, the sweep removes the preview later.
		h := newHarness(t)
		w := previewForCreate(h)
		h.exec(`CREATE TRIGGER keep_preview BEFORE DELETE ON live_source_imports WHEN old.outcome = 'preview'
			BEGIN SELECT RAISE(ABORT, 'kept'); END`)
		a, err := h.svc.CreateSource(h.ctx, w)
		if err != nil || a.Channels != 12 {
			t.Fatalf("create %+v %v", a, err)
		}
		if n := h.count(`SELECT count(*) FROM live_sources`); n != 1 {
			t.Errorf("%d sources, want 1", n)
		}
		if n := visibleChannels(h); n != 12 {
			t.Errorf("%d channels, want 12", n)
		}
	})
	for name, failApply := range map[string]bool{"upload not adopted": false, "file source, apply fails": true} {
		t.Run(name, func(t *testing.T) {
			// Either the preview applied and the upload cannot become the list of the source, or the
			// apply fails: the source goes, its channels become tombstones, the upload stays for the
			// next test.
			h := newHarness(t)
			up, err := h.svc.Upload(h.ctx, "m3u", strings.NewReader(m3u(streamBase, 12, nil)))
			if err != nil {
				t.Fatal(err)
			}
			res, err := h.svc.TestSource(h.ctx, 0, model.LiveSourceWrite{Kind: ptr(kindFile), UploadID: ptr(up.ID)})
			if err != nil || res.PreviewImportID == 0 {
				t.Fatalf("test %+v %v", res, err)
			}
			if failApply {
				if err := os.Remove(filepath.Join(h.cache, "live", "previews", previewFile(res.PreviewImportID))); err != nil {
					t.Fatal(err)
				}
			} else {
				sources := filepath.Join(h.cache, "live", "sources")
				if err := os.RemoveAll(sources); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(sources, nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			_, err = h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindFile), Name: ptr("Datei"), UploadID: ptr(up.ID),
				PreviewImportID: ptr(res.PreviewImportID)})
			// The step that failed: the apply refuses the preview, or the preview applied and
			// its 12 channels became tombstones when the upload could not be adopted.
			if failApply {
				if !isPreviewNotFound(err) {
					t.Fatalf("create without the preview file: %v", err)
				}
			} else {
				if err == nil || isPreviewNotFound(err) {
					t.Fatalf("create without a place for the list: %v", err)
				}
				if n := h.count(`SELECT count(*) FROM live_channels WHERE deleted_at IS NOT NULL`); n != 12 {
					t.Errorf("%d tombstones, want the 12 channels of the applied preview", n)
				}
			}
			if n := h.count(`SELECT count(*) FROM live_sources`); n != 0 {
				t.Errorf("%d sources after the failed create, want 0", n)
			}
			if n := visibleChannels(h); n != 0 {
				t.Errorf("%d channels after the failed create, want 0", n)
			}
			p, err := h.svc.uploadPath(up.ID)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(p); err != nil {
				t.Errorf("the upload is gone after the failed create: %v", err)
			}
		})
	}
}

// TestCreateUndoneFreesConfirmTokens: a create removed again after its commit gives the
// confirmTokens of its targets back, so the retry with a new preview may use them.
func TestCreateUndoneFreesConfirmTokens(t *testing.T) {
	n := newNetHarness(t)
	res, err := n.resolve("192.168.1.20", nil, 9981, nil)
	if err != nil || res.ConfirmToken == "" {
		t.Fatalf("resolve %+v %v", res, err)
	}
	u := n.put("/tokens.m3u", m3u(streamBase, 12, nil))
	attempt := func() model.LiveSourceWrite {
		n.advance(testInterval)
		test, err := n.svc.TestSource(n.ctx, 0, model.LiveSourceWrite{Kind: ptr(kindURL), URL: ptr(u)})
		if err != nil || test.PreviewImportID == 0 {
			t.Fatalf("test %+v %v", test, err)
		}
		list := []model.LiveNetTargetWrite{write(res, 0, "")}
		return model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("Ziele"), URL: ptr(u), AdminID: n.admin, LocalTargets: &list,
			PreviewImportID: ptr(test.PreviewImportID)}
	}
	// The first create fails after its commit: its preview file is gone.
	w := attempt()
	if err := os.Remove(filepath.Join(n.cache, "live", "previews", previewFile(*w.PreviewImportID))); err != nil {
		t.Fatal(err)
	}
	if _, err := n.svc.CreateSource(n.ctx, w); !isPreviewNotFound(err) {
		t.Fatalf("create without the preview file: %v", err)
	}
	if c := n.count(`SELECT count(*) FROM live_net_targets`) + n.count(`SELECT count(*) FROM live_sources`); c != 0 {
		t.Fatalf("%d targets and sources after the failed create, want 0", c)
	}
	src, err := n.svc.CreateSource(n.ctx, attempt())
	if err != nil {
		t.Fatalf("retry with the same confirmToken: %s", firstCode(err))
	}
	if src.Channels != 12 || n.count(`SELECT count(*) FROM live_net_targets`) != 1 {
		t.Errorf("retry %+v", src)
	}
}
