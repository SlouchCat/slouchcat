package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/admin"
	"github.com/slouchcat/slouchcat/server/internal/auth"
	"github.com/slouchcat/slouchcat/server/internal/config"
	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/library"
	"github.com/slouchcat/slouchcat/server/internal/notify"
	"github.com/slouchcat/slouchcat/server/internal/playback"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/storetest"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
	"github.com/slouchcat/slouchcat/server/internal/transcode/contain"
	"github.com/slouchcat/slouchcat/server/internal/visibility"
)

// The wiring of stage 4 in newLiveTV (concept 28, ADR 0052), which the contract fixture of
// internal/api only copies (review of P8/P9, M-1): built twice on one database and one cache, as
// two server starts. Each of the five places shows its effect: the sweep before the first tune
// (a leftover buffer folder of the first run is gone when newLiveTV returns), the location and the
// buffers in the administration (the overview names the health, the location the cap of the
// settings, which ApplyTimeshift handed to the pool), the notices of the location to notify, the
// hook of the right «Timeshift» in auth and the pool in the sessions.
func TestNewLiveTVWiresTheTimeshift(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Config{ConfigDir: filepath.Join(dir, "config"), CacheDir: filepath.Join(dir, "cache"), FFmpeg: "ffmpeg",
		FFprobe: "ffprobe"}
	for _, d := range []string{cfg.ConfigDir, cfg.CacheDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	log := slog.New(slog.DiscardHandler)
	ctx := context.Background()
	db, err := storetest.Open(ctx, store.Options{ConfigDir: cfg.ConfigDir, Version: "test", Logger: log})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	keyring, err := secrets.Load(cfg.ConfigDir, log)
	if err != nil {
		t.Fatal(err)
	}
	// The stored settings of P8: a cap of 7 GB that the pool takes at the start.
	if _, err := db.Write.ExecContext(ctx, `UPDATE live_config SET timeshift_cap_bytes = 7000000000`); err != nil {
		t.Fatal(err)
	}
	start := func() (*liveTV, *auth.Service) {
		t.Helper()
		queue := jobs.NewQueue(db.Write, nil)
		authSvc := auth.New(db, log)
		lib := library.New(db, queue, transcode.Runner{FFmpegPath: cfg.FFmpeg, FFprobePath: cfg.FFprobe}, log)
		lt, err := newLiveTV(ctx, liveDeps{cfg: cfg, db: db, keyring: keyring, queue: queue, registry: jobs.NewRegistry(queue, log),
			playback: playback.New(db, log), auth: authSvc, admin: admin.New(db, authSvc, lib, keyring, nil, os.Getenv, log),
			notify: notify.New(db, visibility.New(db, log), log), language: "de", library: lib, log: log}, contain.Status{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = lt.close() })
		return lt, authSvc
	}
	first, _ := start()
	loc, err := first.storage.Storage(ctx)
	if err != nil || len(loc.Locations) != 1 {
		t.Fatalf("location: %+v %v", loc, err)
	}
	place := loc.Locations[0].Path
	if place != filepath.Join(cfg.CacheDir, "live", "timeshift") {
		t.Fatalf("location %s, want the folder of the factory", place)
	}
	// A buffer of the first run that a crash left behind: own pattern, below the own marker.
	left := filepath.Join(place, "01JDZ8Q4A0AAAAAAAAAAAAAAAA-1")
	if err := os.Mkdir(left, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(left, "000000.ts"), []byte{0x47}, 0o600); err != nil {
		t.Fatal(err)
	}

	second, authSvc := start()
	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Errorf("the sweep at the start left %s: %v", left, err)
	}
	ov, err := second.admin.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if health, _ := second.storage.Health(); ov.TimeshiftStorage == "" || ov.TimeshiftStorage != health {
		t.Errorf("overview names the location %q, the location is %q", ov.TimeshiftStorage, health)
	}
	loc, err = second.storage.Storage(ctx)
	if err != nil || loc.Locations[0].CapBytes != 7_000_000_000 {
		t.Errorf("cap of the location %+v %v, want the stored 7 GB", loc.Locations, err)
	}
	// The hook and the notifier are no request of their own: their fields must be set.
	if reflect.ValueOf(authSvc).Elem().FieldByName("liveTimeshiftRevoked").IsNil() {
		t.Error("auth has no hook for the right «Timeshift» (WithLiveTimeshiftRevoked)")
	}
	if reflect.ValueOf(second.storage).Elem().FieldByName("o").FieldByName("Notifier").IsNil() {
		t.Error("the location has no notifier (storage.Options.Notifier)")
	}
	// Without the pool no tune gets a buffer (review of P9, N-1).
	if reflect.ValueOf(second.seek).Elem().FieldByName("pool").IsNil() {
		t.Error("the sessions have no pool of session buffers (Sessions.WithTimeshift)")
	}
}
