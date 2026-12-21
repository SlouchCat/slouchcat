package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/updater"
)

// Concept 33 (contract 1.61.0) over HTTP: the two orders against a fake updater (202 with the
// order, 409, 422 with its code, 503 for one that is down or outdated), getLiveMulticast with
// configured, switch and order, and companion_switching of the operations an order excludes.
func TestMulticastCompanionOverHTTP(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	h := pf.h
	const enable, disable, state = BasePath + "/admin/live/multicast/enable", BasePath + "/admin/live/multicast/disable", BasePath + "/admin/live/multicast"

	// Without an updater nothing is known, and there was no order.
	rec := send(t, h, http.MethodGet, state, "p18", "", nil)
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil || rec.Code != http.StatusOK || raw["companion"] != "missing" ||
		raw["configured"] != "unknown" || raw["order"] != nil {
		t.Errorf("state without an updater = %d %s", rec.Code, rec.Body.String())
	}
	if sw, _ := raw["switch"].(map[string]any); len(sw) != 1 || sw["state"] != "missing" {
		t.Errorf("switch without an updater = %v", raw["switch"])
	}

	dir := t.TempDir()
	const token = "updater-FAKE-token-0123456789abcdef"
	if err := os.WriteFile(filepath.Join(dir, updater.TokenFile), []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	status, body := http.StatusAccepted, `{"direction":"on","phase":"preparing","startedAt":"2026-12-22T10:00:00Z","rollingBack":true,"envBackup":".env.bak-vor-multicast-an"}`
	companion := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET " + updater.PathStatus:
			_, _ = w.Write([]byte(`{"phase":"idle","updater":"1.61.0"}`))
		case "GET " + updater.PathMulticast:
			_, _ = w.Write([]byte(`{"configured":true,"refusal":"env_drift","refusalMessage":"the image would change","order":{"phase":"idle"}}`))
		case "POST " + updater.PathMulticastOn:
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		case "POST " + updater.PathMulticastOff:
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"direction":"off","phase":"preparing"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(companion.Close)
	pf.admin.WithUpdater(companion.URL, dir, nil)

	rec = send(t, h, http.MethodPost, enable, "p18", "", nil)
	var o gen.LiveMulticastOrder
	decode(t, rec, &o)
	if rec.Code != http.StatusAccepted || o.Direction != gen.LiveMulticastOrderDirectionOn || o.Phase != gen.LiveMulticastOrderPhasePreparing ||
		o.StartedAt == nil || !o.StartedAt.Equal(time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)) ||
		strings.Contains(rec.Body.String(), "ollingBack") || strings.Contains(rec.Body.String(), "bak-vor") {
		t.Errorf("enable = %d %s", rec.Code, rec.Body.String())
	}
	rec = send(t, h, http.MethodPost, disable, "p18", "", nil)
	decode(t, rec, &o)
	if rec.Code != http.StatusAccepted || o.Direction != gen.LiveMulticastOrderDirectionOff {
		t.Errorf("disable = %d %s", rec.Code, rec.Body.String())
	}
	for _, tc := range []struct {
		status    int
		body      string
		want      int
		code      string
		inProblem string
	}{
		{http.StatusConflict, `{"phase":"idle","code":"busy"}`, http.StatusConflict, "update_running", ""},
		{http.StatusUnprocessableEntity, `{"direction":"on","phase":"failed","code":"compose_file_mismatch","message":"the lists differ"}`,
			http.StatusUnprocessableEntity, "compose_file_mismatch", "the lists differ"},
		{http.StatusUnprocessableEntity, `{"code":"Bad Code"}`, http.StatusUnprocessableEntity, "companion_refused", ""},
		{http.StatusNotFound, `404 page not found`, http.StatusServiceUnavailable, "updater_outdated", ""},
		{http.StatusInternalServerError, `oops`, http.StatusServiceUnavailable, "updater_unavailable", ""},
	} {
		mu.Lock()
		status, body = tc.status, tc.body
		mu.Unlock()
		rec = send(t, h, http.MethodPost, enable, "p18", "", nil)
		if rec.Code != tc.want || problemCode(t, rec) != tc.code || !strings.Contains(rec.Body.String(), tc.inProblem) {
			t.Errorf("updater %d %s: got %d %s, want %d %s", tc.status, tc.body, rec.Code, rec.Body.String(), tc.want, tc.code)
		}
	}

	order := updater.CompanionOrder{Direction: updater.CompanionOn, Phase: updater.CompanionWaiting, StartedAt: time.Now().UTC(),
		EnvBackup: ".env.bak-vor-multicast-an"}
	if err := updater.WriteJSON(filepath.Join(dir, updater.MulticastFile), order, 0o644); err != nil {
		t.Fatal(err)
	}
	rec = send(t, h, http.MethodGet, state, "p18", "", nil)
	var m gen.LiveMulticast
	decode(t, rec, &m)
	if rec.Code != http.StatusOK || m.Configured != gen.LiveMulticastConfiguredYes || m.Switch.State != gen.LiveMulticastSwitchStateRefuses ||
		deref(m.Switch.Code) != "env_drift" || deref(m.Switch.Message) != "the image would change" || m.Order == nil ||
		m.Order.Phase != gen.LiveMulticastOrderPhaseWaiting || strings.Contains(rec.Body.String(), "bak-vor") {
		t.Errorf("state during the order = %d %s", rec.Code, rec.Body.String())
	}
	// What the order excludes, itself included.
	for _, path := range []string{enable, disable, BasePath + "/admin/update/install", BasePath + "/admin/server/restart"} {
		rec = send(t, h, http.MethodPost, path, "p18", "", nil)
		if rec.Code != http.StatusConflict || problemCode(t, rec) != "companion_switching" {
			t.Errorf("%s during the order = %d %s", path, rec.Code, rec.Body.String())
		}
	}
	rec = send(t, h, http.MethodPost, BasePath+"/admin/backups", "p18", `{"includeSecrets":false}`, nil)
	if rec.Code != http.StatusConflict || problemCode(t, rec) != "companion_switching" {
		t.Errorf("backup during the order = %d %s", rec.Code, rec.Body.String())
	}

	// A guest administers nothing.
	for _, path := range []string{enable, disable} {
		if rec = send(t, h, http.MethodPost, path, "pg", "", nil); rec.Code != http.StatusForbidden {
			t.Errorf("guest %s = %d", path, rec.Code)
		}
	}
}
