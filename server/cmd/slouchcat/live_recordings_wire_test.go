package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/admin"
	"github.com/slouchcat/slouchcat/server/internal/auth"
	"github.com/slouchcat/slouchcat/server/internal/config"
	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/library"
	"github.com/slouchcat/slouchcat/server/internal/live/epg"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/notify"
	"github.com/slouchcat/slouchcat/server/internal/playback"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/storetest"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
	"github.com/slouchcat/slouchcat/server/internal/transcode/contain"
	"github.com/slouchcat/slouchcat/server/internal/visibility"
)

// The wiring of stage 5 in newLiveTV (concept 28, ADR 0053; pattern of TestNewLiveTVWiresTheTimeshift,
// M-1 of the review of the stage 4 wiring): every place where newLiveTV hands a piece of the
// recordings to another one is checked here, by its effect where a call shows it and by the field
// it sets where it is a hook. A place left out turns this test red. The handler options of main and
// the hook of the library in main are checked against the real server by the e2e spec
// web/e2e/live-recordings-server.spec.ts.
func TestNewLiveTVWiresTheRecordings(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Config{ConfigDir: filepath.Join(dir, "config"), CacheDir: filepath.Join(dir, "cache"), FFmpeg: "ffmpeg",
		FFprobe: "ffprobe", Sandbox: true}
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
	zone, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		t.Fatal(err)
	}
	queue := jobs.NewQueue(db.Write, nil)
	registry := jobs.NewRegistry(queue, log)
	authSvc := auth.New(db, log)
	roots := &liveRecordingRoots{}
	lib := library.New(db, queue, transcode.Runner{FFmpegPath: cfg.FFmpeg, FFprobePath: cfg.FFprobe}, log,
		library.WithLiveRecordingRoots(roots.Roots))
	lt, err := newLiveTV(ctx, liveDeps{cfg: cfg, db: db, keyring: keyring, queue: queue, registry: registry,
		playback: playback.New(db, log), auth: authSvc, admin: admin.New(db, authSvc, lib, keyring, nil, os.Getenv, log),
		notify: notify.New(db, visibility.New(db, log), log), language: "de", library: lib, zone: zone, zoneName: "Europe/Zurich",
		recordingRoots: roots, log: log}, contain.Status{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lt.close() })
	if lt.recordings == nil || lt.recordingStorage == nil {
		t.Fatal("liveTV hands main no recordings or no location «Aufnahmen» (the handler options)")
	}

	// The location «Aufnahmen» (Z-2, Z-3): no row until one is chosen; the administration reports it
	// (not_set_up), and the library refuses the folder once it is set (AK-L-148).
	ov, err := lt.admin.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(ov.Attention, func(a model.LiveAttention) bool {
		return a.Role == model.LiveStorageRoleRecordings && a.Code == "not_set_up"
	}) {
		t.Errorf("the overview %+v does not say that no location «Aufnahmen» is set up (AdminOptions.RecordingStorage)", ov.Attention)
	}
	if ov.Recordings == nil {
		t.Error("the overview counts no recordings (AdminOptions.Recordings)")
	}
	// A change of the settings reaches the planner at once, the account list shows the use (LA-14,
	// LA-22), and the overview sums the write queues: hooks without a call of their own here.
	la := reflect.ValueOf(lt.admin).Elem()
	for _, f := range []string{"recordings", "recorder"} {
		if la.FieldByName(f).IsNil() {
			t.Errorf("the administration has no %s (AdminOptions)", f)
		}
	}
	conf, err := lt.admin.Config(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if conf.Recordings == nil || conf.Recordings.ServerTimeZone != "Europe/Zurich" {
		t.Errorf("settings of the recordings %+v, want the zone of the server (AdminOptions.TimeZone)", conf.Recordings)
	}
	place := filepath.Join(cfg.CacheDir, "live", "recordings")
	if _, err := lt.recordingStorage.SetLocation(ctx, place, ""); err != nil {
		t.Fatalf("set the location «Aufnahmen» in sandbox mode: %v", err)
	}
	got, err := roots.Roots(ctx)
	if err != nil || !slices.Contains(got, place) {
		t.Errorf("the library hook answers %v %v, want the location %s", got, err, place)
	}
	st := reflect.ValueOf(lt.recordingStorage).Elem().FieldByName("m").Elem().FieldByName("o")
	for _, f := range []string{"Notifier", "Accounts", "MediaRoots"} {
		if st.FieldByName(f).IsNil() {
			t.Errorf("the location «Aufnahmen» has no %s (storage.Options)", f)
		}
	}
	if n := st.FieldByName("Notifier"); !n.IsNil() && n.Elem().IsNil() {
		t.Error("the location «Aufnahmen» has a nil notifier in its interface (storage.Options.Notifier)")
	}
	// The use per account comes from the recording service (LA-16): a finished recording of the owner
	// shows at the location.
	owner, profile, err := authSvc.CreateOwner(ctx, "aufnahmen@example.test", "aufnahmen-0815", "de")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Write.ExecContext(ctx, `INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited,
		channel_name, core_start, core_end, pre_minutes, post_minutes, title, state, bytes, created_at, updated_at, ended_at)
		VALUES ('01KBWIRE0REC00000000000001', 'manual', ?, ?, 0, 'Fiktiv Eins', 1, 3600001, 0, 0, 'Testsendung Alpha', 'completed',
		3000000, 1, 1, 3600001)`, profile.ID, owner.ID); err != nil {
		t.Fatal(err)
	}
	if used, err := lt.recordingStorage.Storage(ctx); err != nil || len(used.Accounts) != 1 || used.Accounts[0].AccountID != owner.ID ||
		used.Accounts[0].UsedBytes != 3000000 {
		t.Errorf("use per account at the location: %+v %v, want the owner with 3 MB (storage.Options.Accounts)", used.Accounts, err)
	}

	// The planner, quota and access: started, with every option of main.
	svc := reflect.ValueOf(lt.recordings).Elem()
	if !svc.FieldByName("started").Bool() {
		t.Error("the recording service did not start (dvr.Service.Start)")
	}
	o := svc.FieldByName("o")
	for _, f := range []string{"Recorder", "Streams", "Space", "Notifier", "Channels", "Programmes", "Queue", "Blocked",
		"EndPlayback", "SingleStream", "GOP"} {
		if o.FieldByName(f).IsNil() {
			t.Errorf("the recording service has no %s (dvr.ServiceOptions)", f)
		}
	}
	if loc := o.FieldByName("Location"); loc.IsNil() || loc.Pointer() != reflect.ValueOf(zone).Pointer() {
		t.Error("the planner does not plan in the zone of the server (dvr.ServiceOptions.Location)")
	}
	if !o.FieldByName("Sandbox").Bool() {
		t.Error("the purge does not know sandbox mode (dvr.ServiceOptions.Sandbox)")
	}
	if o.FieldByName("Programmes").Elem().Type() != reflect.TypeFor[epg.RecordingProgrammes]() {
		t.Error("the programmes of the recordings are not the guide (epg.RecordingProgrammes)")
	}
	rec := o.FieldByName("Recorder").Elem().FieldByName("o")
	if b := rec.FieldByName("Budget"); b.IsNil() || b.Elem().Type().Name() == "noBudget" {
		t.Error("the writers count against no byte budget (dvr.Options.Budget)")
	}
	if rec.FieldByName("Space").IsNil() {
		t.Error("the writers have no location (dvr.Options.Space)")
	}
	var types []string
	for _, ty := range registry.Types() {
		types = append(types, ty.Name)
	}
	for _, want := range []string{model.JobLiveDVRRetention, model.JobLiveDVRPurge} {
		if !slices.Contains(types, want) {
			t.Errorf("job type %s not registered (dvr.Service.RegisterJobs)", want)
		}
	}

	// The hooks: the stream management closes the parts at the shutdown, the sessions play
	// recordings, the start page counts them, the rights reach them, the EPG reconcile and the
	// tombstones of the catalogue reach them, auth reaches them.
	if reflect.ValueOf(lt.sourceSwitch).Elem().FieldByName("recorder").IsNil() {
		t.Error("the stream management has no recorder (live.Service.SetRecorder)")
	}
	if reflect.ValueOf(lt.viewer.Sessions).Elem().FieldByName("recs").IsNil() {
		t.Error("the sessions play no recording (Sessions.WithRecordings)")
	}
	viewer := reflect.ValueOf(lt.viewer.Viewer).Elem()
	if viewer.FieldByName("homeCounts").IsNil() {
		t.Error("the start page counts no recordings (Viewer.WithHomeCounts)")
	}
	if viewer.FieldByName("rights").Elem().FieldByName("rec").IsNil() {
		t.Error("the rights do not reach the recordings (Rights.WithRecordings)")
	}
	// The hooks are exactly the functions whose effect their tests show (review of the wiring, M-A):
	// the code of a method value or a closure is the same for every receiver, so a stand-in differs.
	same := func(v reflect.Value, want any) bool {
		return v.Kind() == reflect.Func && !v.IsNil() && v.Pointer() == reflect.ValueOf(want).Pointer()
	}
	if rc := reflect.ValueOf(lt.reminders).Elem().FieldByName("reconciled"); rc.Len() != 1 || !same(rc.Index(0), lt.recordings.Reconcile) {
		t.Error("livetv.epg.reconcile does not reconcile the recordings (reminder.Service.OnReconcile(dvr.Service.Reconcile))")
	}
	if !same(o.FieldByName("EndPlayback"), lt.viewer.EndRecording) {
		t.Error("a deleted recording does not end its sessions (dvr.ServiceOptions.EndPlayback = Sessions.EndRecording)")
	}
	if n := o.FieldByName("Notifier"); !n.IsNil() && n.Elem().IsNil() {
		t.Error("the recording service has a nil notifier in its interface (dvr.ServiceOptions.Notifier)")
	}
	// The stream management, the mapping of the guide, the recordings and (stage 6) the rules hear a
	// channel change.
	fns := reflect.ValueOf(lt.manage).Elem().FieldByName("chanFns")
	gone, returned := false, false
	for i := range fns.Len() {
		gone = gone || same(fns.Index(i), liveChannelGone(nil))
		returned = returned || same(fns.Index(i), liveChannelReturned(nil, nil))
	}
	if fns.Len() != 4 || !gone || !returned {
		t.Errorf("%d listeners of a channel change, want 4 with liveChannelGone and liveChannelReturned", fns.Len())
	}
	a := reflect.ValueOf(authSvc).Elem()
	for _, f := range []string{"liveRecordChanged", "liveProfileDeleting", "liveAccountDeleting", "profilePinReplaced"} {
		if a.FieldByName(f).IsNil() {
			t.Errorf("auth has no hook %s", f)
		}
	}
	if !same(a.FieldByName("profilePinReplaced"), livePinReplaced(nil, nil)) {
		t.Error("a replaced PIN does not end the live playback (auth.WithProfilePinReplaced(livePinReplaced))")
	}

	// The shutdown: the planner stops, then the streams end and run returns (11 12).
	runCtx, cancel := context.WithCancel(ctx)
	ran := make(chan struct{})
	go func() {
		defer close(ran)
		lt.run(runCtx)
	}()
	cancel()
	select {
	case <-ran:
	case <-time.After(20 * time.Second):
		t.Fatal("run did not return after the signal")
	}
	if !svc.FieldByName("closed").Bool() {
		t.Error("the planner was not closed at the shutdown (dvr.Service.Close)")
	}
	if !reflect.ValueOf(lt.recordingStorage).Elem().FieldByName("m").Elem().FieldByName("closed").Bool() {
		t.Error("the location «Aufnahmen» was not closed at the shutdown (storage.Recordings.Close)")
	}

	// The media folders reach the location (10 10.2, 11 10.1): a second start whose folder browser
	// opens the cache finds the location «Aufnahmen» in a media folder and writes nothing there.
	cfg.BrowseRoots = []string{cfg.CacheDir}
	second, err := newLiveTV(ctx, liveDeps{cfg: cfg, db: db, keyring: keyring, queue: queue, registry: jobs.NewRegistry(queue, log),
		playback: playback.New(db, log), auth: authSvc, admin: admin.New(db, authSvc, lib, keyring, nil, os.Getenv, log),
		notify: notify.New(db, visibility.New(db, log), log), language: "de", library: lib, zone: zone, zoneName: "Europe/Zurich",
		recordingRoots: roots, log: log}, contain.Status{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = second.close() })
	if health, _ := second.recordingStorage.Health(); health != "unwritable" {
		t.Errorf("the location «Aufnahmen» below a media folder is %q, want unwritable (storage.Options.MediaRoots)", health)
	}
}
