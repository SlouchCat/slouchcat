//go:build livetest

package api

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/reminder"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// The programme guide end to end against the source simulator (concept 28 stage 2, plan P10,
// test build livetest): a list of the simulator with tvg-ids, the EPG source «klein» of the
// simulator as a url source through the API, its import on the worker of the pool epg, the
// automatic mapping by tvg-id, the guide of a viewer, a reminder through the API, its job
// livetv.reminder.fire when its moment comes, and the entry in the bell of the profile. Runs with
// `go test -tags livetest ./internal/api -run Sim`.
func TestLiveEPGSimEndToEnd(t *testing.T) {
	ctx := context.Background()
	sim, err := livetest.Start(livetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sim.Close)
	remove, err := netguard.AllowTestTarget(netip.MustParseAddrPort(sim.Addr()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
	l, err := livetest.ParseLoop("sim-eins", livetest.Synthetic(livetest.SynthOptions{GOP: time.Second, Duration: 8 * time.Second}))
	if err != nil {
		t.Fatal(err)
	}
	if err := sim.AddChannel(livetest.Channel{Name: "sim-eins", Loop: l}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	sim.SetGuide("klein", livetest.GuideConfig{Guide: livetest.GuideSmall, Base: now.Truncate(24 * time.Hour)})

	pf := newProfileFixture(t)
	simHost := netip.MustParseAddrPort(sim.Addr()).Addr().String()
	ls := newLiveServices(t, pf.f, pf.ring, pf.queue, pf.pb, pf.admin, pf.a, liveOptions{notify: pf.notifySvc,
		local: func(host string) bool { return host != simHost && catalog.LocalHost(host) }})
	registry := jobs.NewRegistry(pf.queue, vistest.Logger())
	ls.registerEPGJobs(registry)
	o := pf.opts
	o.Live, o.LiveAdmin = ls.api()
	ls.wireManage(&o)
	ls.wireEPG(&o, pf.notifySvc)
	h := NewHandler(o)

	// The list of the simulator: channels «Testsender 001» and on with the tvg-ids of GuideSmall.
	str := func(v string) *string { return &v }
	src, err := ls.cat.CreateSource(ctx, model.LiveSourceWrite{Kind: str("m3u_url"), Name: str("Simulator"),
		URL: str(sim.URL("/m3u/" + string(livetest.CorpusValid100) + ".m3u"))})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ls.cat.RunImport(ctx, src.ID, "manual"); err != nil {
		t.Fatal(err)
	}
	page, err := ls.cat.AdminChannels(ctx, model.AdminLiveChannelQuery{Q: "Testsender 001"})
	if err != nil || len(page.Items) == 0 {
		t.Fatalf("channel of testsender-001: %+v %v", page, err)
	}
	ch := page.Items[0].ID
	on := true
	if _, err := ls.cat.UpdateChannel(ctx, ch, model.LiveChannelUpdate{Enabled: &on}); err != nil {
		t.Fatal(err)
	}

	// The EPG source through the API; its first import runs on the worker of the pool epg.
	rec := send(t, h, http.MethodPost, BasePath+"/admin/live/epg/sources", "p18",
		`{"kind":"url","name":"Simulator klein","url":"`+sim.URL("/epg/klein.xml.gz")+`"}`, nil)
	var es gen.LiveEpgSource
	decode(t, rec, &es)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create epg source: %d %s", rec.Code, rec.Body.String())
	}
	done := runLiveEPGImport(t, pf.queue, registry, ls.epg, es.Id)
	if done.Programmes == 0 || done.Mapped == 0 {
		t.Fatalf("import: %+v", done)
	}
	var mp gen.LiveEpgMappingPage
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/epg/mappings?mode=auto&limit=200", "p18", "", nil), &mp)
	mapped := false
	for _, m := range mp.Items {
		if m.ChannelId == ch {
			mapped = m.Mode == gen.LiveEpgMappingModeAuto && deref(m.XmltvId) == "testsender-001.livetest"
		}
	}
	if !mapped {
		t.Fatalf("channel %d is not mapped by its tvg-id: %+v", ch, mp)
	}

	// The guide of a viewer: the channel with its programmes of the next two hours.
	var next *gen.LiveProgrammeBrief
	for offset := 0; next == nil; offset += 50 {
		var g gen.LiveGuide
		rec = send(t, h, http.MethodGet, BasePath+fmt.Sprintf("/live/guide?from=%d&to=%d&limit=50&offset=%d", now.UnixMilli(),
			now.Add(2*time.Hour).UnixMilli(), offset), "p18", "", nil)
		decode(t, rec, &g)
		if rec.Code != http.StatusOK || len(g.Rows) == 0 {
			t.Fatalf("guide: %d, no programme ahead on channel %d: %s", rec.Code, ch, rec.Body.String())
		}
		for _, row := range g.Rows {
			if row.Channel.Id != ch {
				continue
			}
			for i, p := range row.Programmes {
				if p.Start > now.Add(6*time.Minute).UnixMilli() {
					next = &row.Programmes[i]
					break
				}
			}
		}
	}

	// A reminder five minutes ahead; its job waits for its moment, which the test brings forward.
	rec = send(t, h, http.MethodPost, BasePath+"/live/reminders", "p18", `{"programmeRef":"`+next.Ref+`","leadMinutes":5}`, nil)
	var r gen.LiveReminder
	decode(t, rec, &r)
	if rec.Code != http.StatusCreated || r.RemindAt != next.Start-5*int64(time.Minute/time.Millisecond) {
		t.Fatalf("reminder: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := pf.f.DB.Write.Exec(`UPDATE jobs SET run_after = 0 WHERE type = ? AND state = 'queued'`, reminder.JobFire); err != nil {
		t.Fatal(err)
	}
	wctx, cancel := context.WithCancel(ctx)
	w := jobs.NewWorker(pf.queue, "notify-1", vistest.Logger())
	registry.Attach(w, jobs.PoolNotify)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		w.Run(wctx)
	}()
	defer func() {
		cancel()
		<-stopped
	}()
	deadline := time.Now().Add(20 * time.Second)
	for {
		var bell gen.NotificationPage
		decode(t, send(t, h, http.MethodGet, BasePath+"/notifications", "p18", "", nil), &bell)
		for _, n := range bell.Notifications {
			if n.Kind == gen.NotificationKindLiveReminder && n.Live != nil && n.Live.Ref == r.Id {
				if deref(n.Live.Title) != next.Title || deref(n.Live.ChannelId) != ch || deref(n.Live.At) != next.Start ||
					!strings.HasPrefix(deref(n.Live.ChannelName), "Testsender 001") {
					t.Errorf("bell entry %+v, want %s on channel %d at %d", n.Live, next.Title, ch, next.Start)
				}
				var state string
				if err := pf.f.DB.Read.QueryRow(`SELECT state FROM live_reminders WHERE id = ?`, r.Id).Scan(&state); err != nil || state != "sent" {
					t.Errorf("reminder state %q %v, want sent", state, err)
				}
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no bell entry of the reminder %s: %+v", r.Id, bell)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
