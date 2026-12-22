package api

import (
	"context"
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
	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/live/companion"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/updater"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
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

// answeringCompanion is a multicast companion that names its interfaces and joins nothing.
type answeringCompanion struct{}

func (answeringCompanion) Join(context.Context, companion.Join) (*os.File, error) {
	return nil, companion.ErrMissing
}

func (answeringCompanion) Interfaces(context.Context) ([]companion.Interface, error) {
	return []companion.Interface{{Name: "eth0", Default: true}}, nil
}

// Every row of the table in concept 33 section 7.1 as getLiveMulticast answers it: whether the
// multicast companion answers, whether it is in the compose project, and what the updater can do.
func TestMulticastStatesOverHTTP(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	ring, err := secrets.Load(t.TempDir(), vistest.Logger())
	if err != nil {
		t.Fatal(err)
	}
	svc := live.New(pf.f.DB, ring, vistest.Logger(), live.WithMulticast(answeringCompanion{}))
	if err := svc.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Stop)
	o := pf.opts
	o.Live = svc
	handlers := map[string]http.Handler{"missing": pf.h, "running": NewHandler(o)}

	const token = "updater-FAKE-token-0123456789abcdef"
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, updater.TokenFile), []byte(token), 0o600); err != nil {
		t.Fatal(err)
	}
	serve := func(status int, body string) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}))
		t.Cleanup(srv.Close)
		return srv.URL
	}
	const drift = `,"refusal":"env_drift","refusalMessage":"the image would change"}`
	offReady, offRefuses := serve(200, `{"configured":false}`), serve(200, `{"configured":false`+drift)
	onReady, onRefuses := serve(200, `{"configured":true}`), serve(200, `{"configured":true`+drift)
	unreadable, outdated := serve(200, `{"configured":false,"refusal":"no_compose_labels"}`), serve(404, `404 page not found`)

	for _, row := range []struct{ companion, url, configured, state, code string }{
		{"missing", offReady, "no", "ready", ""},
		{"missing", offRefuses, "no", "refuses", "env_drift"},
		{"missing", unreadable, "unknown", "refuses", "no_compose_labels"},
		{"missing", outdated, "unknown", "outdated", ""},
		{"missing", "", "unknown", "missing", ""},
		{"running", onReady, "yes", "ready", ""},
		{"running", onRefuses, "yes", "refuses", "env_drift"},
		{"running", unreadable, "unknown", "refuses", "no_compose_labels"},
		{"running", outdated, "unknown", "outdated", ""},
		{"running", "", "unknown", "missing", ""},
		{"running", offReady, "no", "ready", ""},
		{"running", offRefuses, "no", "refuses", "env_drift"},
		{"missing", onReady, "yes", "ready", ""},
		{"missing", onRefuses, "yes", "refuses", "env_drift"},
	} {
		pf.admin.WithUpdater(row.url, dir, nil)
		rec := send(t, handlers[row.companion], http.MethodGet, BasePath+"/admin/live/multicast", "p18", "", nil)
		var m gen.LiveMulticast
		decode(t, rec, &m)
		if rec.Code != http.StatusOK || string(m.Companion) != row.companion || string(m.Configured) != row.configured ||
			string(m.Switch.State) != row.state || deref(m.Switch.Code) != row.code || m.Order != nil ||
			(len(m.Interfaces) == 1) != (row.companion == "running") {
			t.Errorf("%+v: got %d %s", row, rec.Code, rec.Body.String())
		}
	}
}
