package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/live/pause"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// TestLivePauseRefusal: a refused pause is 409 live_pause_unavailable with its reason (D13).
func TestLivePauseRefusal(t *testing.T) {
	t.Parallel()
	p := problems{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for _, reason := range []string{model.LivePauseOff, model.LivePauseFull, model.LivePauseUnusable, model.LivePauseLimit} {
		rec := httptest.NewRecorder()
		p.mapError(rec, httptest.NewRequest(http.MethodPost, "/api/v1/live/channels/1/pause", nil), &model.LivePauseUnavailableError{Reason: reason})
		var body struct {
			Code   string `json:"code"`
			Reason string `json:"reason"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if rec.Code != http.StatusConflict || body.Code != "live_pause_unavailable" || body.Reason != reason {
			t.Errorf("%s: status %d, body %s", reason, rec.Code, rec.Body.String())
		}
	}
}

// TestLivePauseSettingsThroughTheContract (package 11): the settings carry the minutes, the
// budget and the pause store (read-only, the folder from the environment); the bounds are checked;
// setLivePause without a running stream is 404.
func TestLivePauseSettingsThroughTheContract(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	ring, err := secrets.Load(t.TempDir(), vistest.Logger())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "live-pause")
	st := pause.Open(pause.Config{Dir: dir, ConfigDir: t.TempDir(), Budget: 1 << 30, Log: vistest.Logger()}, nil)
	t.Cleanup(func() { _ = st.Close() })
	svc := live.New(pf.f.DB, ring, vistest.Logger(), live.WithWatch(pf.pb), live.WithPauseStore(st, nil),
		live.WithDialControl(func(string, string, syscall.RawConn) error { return syscall.ECONNREFUSED }))
	if err := svc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Stop)
	o := pf.opts
	o.Live = svc
	h := NewHandler(o)
	type settings struct {
		PauseMinutes  int `json:"pauseMinutes"`
		PauseBudgetGb int `json:"pauseBudgetGb"`
		PauseStore    struct {
			Dir       string `json:"dir"`
			State     string `json:"state"`
			UsedBytes *int64 `json:"usedBytes"`
			FreeBytes *int64 `json:"freeBytes"`
			Active    *int   `json:"active"`
		} `json:"pauseStore"`
	}
	var got settings
	rec := send(t, h, http.MethodGet, BasePath+"/admin/live/settings", "p18", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
	}
	decodeJSON(t, rec.Body.Bytes(), &got)
	if got.PauseMinutes != 30 || got.PauseBudgetGb != 10 || got.PauseStore.Dir != dir || got.PauseStore.State != "ok" ||
		got.PauseStore.UsedBytes == nil || got.PauseStore.Active == nil || got.PauseStore.FreeBytes == nil {
		t.Fatalf("defaults: %s", rec.Body.String())
	}
	for _, body := range []string{`{"pauseMinutes":241}`, `{"pauseBudgetGb":0}`, `{"pauseBudgetGb":2001}`} {
		if rec := send(t, h, http.MethodPatch, BasePath+"/admin/live/settings", "p18", body, nil); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body.String())
		}
	}
	rec = send(t, h, http.MethodPatch, BasePath+"/admin/live/settings", "p18", `{"pauseMinutes":0,"pauseBudgetGb":20}`, nil)
	decodeJSON(t, rec.Body.Bytes(), &got)
	if rec.Code != http.StatusOK || got.PauseMinutes != 0 || got.PauseBudgetGb != 20 || got.PauseStore.State != "off" {
		t.Fatalf("update: %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodPost, BasePath+"/live/channels/1/pause", "p18", `{"state":"paused"}`, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("pause without a stream: %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodPost, BasePath+"/live/channels/1/pause", "p18", `{"state":"rewind"}`, nil); rec.Code != http.StatusBadRequest && rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown state: %d %s", rec.Code, rec.Body.String())
	}
}
