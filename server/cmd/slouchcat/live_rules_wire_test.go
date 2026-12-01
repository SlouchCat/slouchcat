package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/admin"
	"github.com/slouchcat/slouchcat/server/internal/auth"
	"github.com/slouchcat/slouchcat/server/internal/config"
	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/library"
	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/epg"
	"github.com/slouchcat/slouchcat/server/internal/live/epg/xmltv"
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

// The wiring of stage 6 in newLiveTV and main (concept 28, plan of stage 6 P7): checked by its effect.
// A series created through the rule service of main plans its airings from the real guide
// (dvr.ServiceOptions.Series = epg.RecordingSeries), the job livetv.dvr.expand plans them again, a
// channel that is enabled again has its rules plan again (liveChannelReturned on
// catalog.OnChannelChange), and the right «Aufnahmen» coming back has the rules of the profile plan
// again (auth → live.Rights → dvr.Service.RecordChanged → ExpandProfile).
func TestNewLiveTVWiresTheRules(t *testing.T) {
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
	t.Cleanup(func() {
		lt.recordings.Close()
		_ = lt.close()
	})

	// The guide of the series rules is the guide of main, and the job type is registered.
	o := reflect.ValueOf(lt.recordings).Elem().FieldByName("o")
	if s := o.FieldByName("Series"); s.IsNil() || s.Elem().Type() != reflect.TypeFor[epg.RecordingSeries]() {
		t.Fatal("the series rules have no guide (dvr.ServiceOptions.Series = epg.RecordingSeries)")
	}
	if !slices.ContainsFunc(registry.Types(), func(ty jobs.Type) bool { return ty.Name == model.JobLiveDVRExpand }) {
		t.Errorf("job type %s not registered (dvr.Service.RegisterJobs)", model.JobLiveDVRExpand)
	}

	// The owner with «Live-TV» and «Aufnahmen» on the account and the profile.
	owner, profile, err := authSvc.CreateOwner(ctx, "regeln@example.test", "regeln-0815", "de")
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`UPDATE accounts SET can_live_tv = 1, can_live_record = 1 WHERE id = ?`,
		`UPDATE profiles SET can_live_tv = 1, can_live_record = 1 WHERE id = ?`} {
		id := owner.ID
		if strings.Contains(q, "profiles") {
			id = profile.ID
		}
		if _, err := db.Write.ExecContext(ctx, q, id); err != nil {
			t.Fatal(err)
		}
	}
	owner.CanLiveTV, owner.CanLiveRecord, profile.CanLiveTV, profile.CanLiveRecord = true, true, true, true
	session := model.Session{Account: owner, Profile: profile}

	// One channel from an uploaded list, and programme data from an uploaded XMLTV file that the
	// automatic mapping finds by the tvg-id: «Testserie Beta» on three later days.
	up, err := lt.manage.Upload(ctx, "m3u", strings.NewReader("#EXTM3U\n#EXTINF:-1 tvg-id=\"eins.regeln\" tvg-chno=\"1\",Fiktiv Eins\n"+
		"http://strom.invalid/eins.ts\n"))
	if err != nil {
		t.Fatal(err)
	}
	kind, name := "m3u_file", "Fiktivliste"
	src, err := lt.manage.CreateSource(ctx, model.LiveSourceWrite{Kind: &kind, Name: &name, UploadID: &up.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lt.manage.RunImport(ctx, src.ID, "manual"); err != nil {
		t.Fatal(err)
	}
	var channel int64
	if err := db.Read.QueryRowContext(ctx, `SELECT id FROM live_channels WHERE name = 'Fiktiv Eins'`).Scan(&channel); err != nil {
		t.Fatalf("the channel of the list: %v", err)
	}
	day := time.Now().UTC().Truncate(time.Hour).Add(48 * time.Hour)
	var airings []time.Time
	var xml strings.Builder
	xml.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<tv>\n<channel id=\"eins.regeln\"><display-name>Fiktiv Eins</display-name></channel>\n")
	for d := range 3 {
		start := day.Add(time.Duration(d) * 24 * time.Hour)
		airings = append(airings, start)
		fmt.Fprintf(&xml, `<programme channel="eins.regeln" start="%s +0000" stop="%s +0000"><title>Testserie Beta</title>`+
			`<episode-num system="xmltv_ns">0.%d.</episode-num></programme>`+"\n", start.Format("20060102150405"),
			start.Add(45*time.Minute).Format("20060102150405"), d)
	}
	xml.WriteString("</tv>\n")
	upx, err := lt.manage.Upload(ctx, "xmltv", strings.NewReader(xml.String()))
	if err != nil {
		t.Fatal(err)
	}
	ekind, ename, ezone := "file", "Fiktiv-XMLTV", "UTC"
	esrc, err := lt.epgSources.CreateEPGSource(ctx, model.LiveEPGSourceWrite{Kind: &ekind, Name: &ename, UploadID: &upx.ID, NaiveTZ: &ezone,
		AdminID: owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	runWorker := func(pool jobs.Pool, until func() bool, what string) {
		t.Helper()
		wctx, cancel := context.WithCancel(ctx)
		w := jobs.NewWorker(queue, "wire-"+string(pool), log)
		registry.Attach(w, pool)
		done := make(chan struct{})
		go func() {
			defer close(done)
			w.Run(wctx)
		}()
		defer func() {
			cancel()
			<-done
		}()
		waitFor(t, 20*time.Second, what, until)
	}
	runWorker(jobs.PoolEPG, func() bool {
		list, err := lt.epgSources.EPGSources(ctx)
		return err == nil && slices.ContainsFunc(list, func(s model.LiveEPGSource) bool { return s.ID == esrc.ID && s.State == "ok" })
	}, "the import of the programme data")

	// A series from the first airing plans every airing from the guide in its request.
	sum := sha256.Sum256([]byte(xmltv.NormTitle("Testserie Beta")))
	ref := fmt.Sprintf("%d-%d-%s", channel, airings[0].UnixMilli(), hex.EncodeToString(sum[:])[:8])
	rules := lt.recordings.Rules()
	created, err := rules.Create(ctx, session, model.LiveRuleCreate{Kind: model.LiveRuleSeries, ProgrammeRef: ref})
	if err != nil {
		t.Fatalf("create the series: %v", err)
	}
	series := created.Rule.ID
	planned := func(rule string) []int64 {
		t.Helper()
		rows, err := db.Read.QueryContext(ctx, `SELECT core_start FROM live_recordings WHERE rule_id = ? AND state = 'scheduled'
			ORDER BY core_start`, rule)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		var out []int64
		for rows.Next() {
			var v int64
			if err := rows.Scan(&v); err != nil {
				t.Fatal(err)
			}
			out = append(out, v)
		}
		return out
	}
	want := []int64{airings[0].UnixMilli(), airings[1].UnixMilli(), airings[2].UnixMilli()}
	if got := planned(series); !slices.Equal(got, want) {
		t.Fatalf("the series planned %v, want the three airings of the guide %v", got, want)
	}

	// The job livetv.dvr.expand plans them again from the guide.
	if _, err := db.Write.ExecContext(ctx, `DELETE FROM live_recordings WHERE rule_id = ?`, series); err != nil {
		t.Fatal(err)
	}
	lt.recordings.EnqueueExpand(ctx)
	runWorker(jobs.PoolGeneral, func() bool { return slices.Equal(planned(series), want) }, "the job livetv.dvr.expand")

	// A recurring rule on the channel; while the channel is disabled nothing plans on it, enabled
	// again (Returned) its rules plan again.
	rec, err := rules.Create(ctx, session, model.LiveRuleCreate{Kind: model.LiveRuleRecurring, ChannelID: channel,
		Weekdays: []int{1, 2, 3, 4, 5, 6, 7}, StartLocal: "06:10", DurationMinutes: 20, Name: "Fiktiv Eins, täglich 06:10"})
	if err != nil {
		t.Fatalf("create the recurring rule: %v", err)
	}
	recurring := rec.Rule.ID
	if len(planned(recurring)) < 13 {
		t.Fatalf("the recurring rule planned %d appointments, want 14 days", len(planned(recurring)))
	}
	off, on := false, true
	if _, err := lt.manage.UpdateChannel(ctx, channel, model.LiveChannelUpdate{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Write.ExecContext(ctx, `DELETE FROM live_recordings WHERE rule_id IN (?, ?)`, series, recurring); err != nil {
		t.Fatal(err)
	}
	if _, err := lt.manage.UpdateChannel(ctx, channel, model.LiveChannelUpdate{Enabled: &on}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 10*time.Second, "the rules of a channel enabled again", func() bool {
		return len(planned(recurring)) >= 13 && slices.Equal(planned(series), want)
	})

	// The right «Aufnahmen» goes off (the rules rest) and comes back: the rules plan again.
	if err := authSvc.UpdateAccountAccess(ctx, owner.ID, model.AccountAccessUpdate{LiveRecord: &off}); err != nil {
		t.Fatal(err)
	}
	var states []string
	rows, err := db.Read.QueryContext(ctx, `SELECT state FROM live_recording_rules WHERE profile_id = ?`, profile.ID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		states = append(states, s)
	}
	_ = rows.Close()
	if !slices.Equal(states, []string{"suspended", "suspended"}) {
		t.Fatalf("rules after the right went off: %v, want both suspended", states)
	}
	if _, err := db.Write.ExecContext(ctx, `DELETE FROM live_recordings WHERE rule_id IN (?, ?)`, series, recurring); err != nil {
		t.Fatal(err)
	}
	if err := authSvc.UpdateAccountAccess(ctx, owner.ID, model.AccountAccessUpdate{LiveRecord: &on}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 10*time.Second, "the rules after the right came back", func() bool {
		return len(planned(recurring)) >= 13 && slices.Equal(planned(series), want)
	})
}

// liveChannelReturned plans the rules of a channel that is visible again, in a goroutine of its own,
// and nothing for any other change.
func TestLiveChannelReturned(t *testing.T) {
	got := make(chan int64, 4)
	fn := liveChannelReturned(expander(got), slog.New(slog.DiscardHandler))
	fn(catalog.ChannelChange{ChannelID: 4, Enabled: true})
	fn(catalog.ChannelChange{ChannelID: 5, Deleted: true})
	fn(catalog.ChannelChange{ChannelID: 6, Enabled: true, Returned: true})
	select {
	case id := <-got:
		if id != 6 {
			t.Errorf("ExpandChannel for %d, want 6", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no ExpandChannel for the channel visible again")
	}
	select {
	case id := <-got:
		t.Errorf("ExpandChannel also for %d", id)
	case <-time.After(100 * time.Millisecond):
	}
}

type expander chan int64

func (e expander) ExpandChannel(_ context.Context, channelID int64) error {
	e <- channelID
	return nil
}

// waitFor polls cond every 20 ms until it holds or within passed.
func waitFor(t *testing.T, within time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("%s: not within %v", what, within)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
