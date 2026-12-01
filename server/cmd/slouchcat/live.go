package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/admin"
	"github.com/slouchcat/slouchcat/server/internal/api"
	"github.com/slouchcat/slouchcat/server/internal/auth"
	"github.com/slouchcat/slouchcat/server/internal/config"
	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/library"
	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/epg"
	"github.com/slouchcat/slouchcat/server/internal/live/reminder"
	"github.com/slouchcat/slouchcat/server/internal/live/storage"
	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/notify"
	"github.com/slouchcat/slouchcat/server/internal/playback"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
	"github.com/slouchcat/slouchcat/server/internal/transcode/contain"
)

// Live TV (concept 28 stage 1a, ADR 0046 to 0048): the catalogue of sources and channels, the
// stream management, the live sessions, the right «Live-TV» and the contained live ffmpeg, wired
// to playback (one limit system, T-26), to auth (the hooks of RD-01 and of the right) and to the
// administration (statistics, stream overview, dashboard). Stage 1b adds the channel management of
// the catalogue (groups, bulk changes, duplicates, merge and split, own logos, the held back list)
// and the refresh on a schedule (job type livetv.sources.poll). Stage 2 (ADR 0049) adds the
// programme guide: the EPG sources with their import into epg.db (job types livetv.epg.poll and
// livetv.epg.import in the pool epg), the mapping of channels to EPG channels, the guide of the
// viewers with the programme images, and the reminders of the profiles (livetv.reminder.fire,
// livetv.epg.reconcile) in the bell and on the channels of the account. Stage 3 (ADR 0050) adds the
// reception: the strategies per channel and the named schedules of the catalogue, the clock of the
// reception in the stream management (permanent, scheduled and automatic channels, deferral,
// preloading of the neighbours, fallback sources, monitoring and checks of resting channels) and
// its reports to the administrators over notify. Stage 4 (ADR 0052) adds the personal timeshift: the
// location «Timeshift» (storage.Manager), the pool of session buffers (timeshift.Pool) that the live
// sessions fill and play from, the seek of a session and the right «Timeshift».

var (
	_ api.LiveService          = liveViewer{}
	_ api.LiveAdminService     = (*live.Admin)(nil)
	_ api.LiveNetTargetService = (*catalog.Service)(nil)
	// Stage 1b (contract 1.48.0): the channel management of the catalogue.
	_ api.LiveGroupService      = (*catalog.Service)(nil)
	_ api.LiveBulkService       = (*catalog.Service)(nil)
	_ api.LiveMergeService      = (*catalog.Service)(nil)
	_ api.LiveLogoUploadService = (*catalog.Service)(nil)
	_ api.LiveHeldImportService = (*catalog.Service)(nil)
	_ catalog.StreamRunning     = (*liveRunning)(nil)
	// Stage 2 (contract 1.49.0): the programme guide, the reminders and the EPG sources.
	_ api.LiveProgrammeService    = (*epg.Guide)(nil)
	_ api.LiveReminderService     = (*reminder.Service)(nil)
	_ api.LiveNotifyTitlesService = (*notify.Service)(nil)
	_ api.LiveEPGSourceService    = (*epg.Service)(nil)
	_ api.LiveEPGMappingService   = (*epg.Mapping)(nil)
	_ live.AdminEPG               = (*epg.Service)(nil)
	// Stage 3 (contract 1.50.0): the reception schedules and the switch to the next source.
	_ api.LiveScheduleService     = (*catalog.Service)(nil)
	_ api.LiveSourceSwitchService = (*live.Service)(nil)
	_ live.AlertNotifier          = (*notify.Service)(nil)
	// Stage 4 (contract 1.51.0): the seek of a session, the location «Timeshift» and its buffers.
	_ api.LiveSeekService    = (*live.Sessions)(nil)
	_ api.LiveStorageService = (*storage.Manager)(nil)
	_ storage.Notifier       = (*notify.Service)(nil)
	_ storage.Buffers        = (*timeshift.Pool)(nil)
	_ timeshift.Budget       = (*live.Service)(nil)
	_ live.TimeshiftPool     = (*timeshift.Pool)(nil)
	_ live.AdminTimeshift    = (*timeshift.Pool)(nil)
	_ live.AdminStorage      = (*storage.Manager)(nil)
)

// liveViewer is api.LiveService: the channels and favourites of the Viewer and the sessions.
type liveViewer struct {
	*live.Viewer
	*live.Sessions
}

// liveTV is what serve needs of live TV.
type liveTV struct {
	viewer liveViewer
	admin  *live.Admin
	// netTargets resolves fixed targets in the home network (stage H, resolveLiveNetTarget).
	netTargets *catalog.Service
	// manage is the channel management of stage 1b: groups, bulk changes, duplicates with merge
	// and split, the own logo and the held back list (the catalogue serves all five services).
	manage *catalog.Service
	// Stage 2: the guide of the viewers, the reminders, the EPG sources and the mappings.
	programmes *epg.Guide
	reminders  *reminder.Service
	epgSources *epg.Service
	mappings   *epg.Mapping
	// Stage 3: the reception schedules of the catalogue (LA-09) and the switch of a receiver to its
	// next source in the stream management (LA-12).
	schedules    *catalog.Service
	sourceSwitch *live.Service
	// Stage 4: the seek of a session in its buffer and the location «Timeshift» (LA-16).
	seek    *live.Sessions
	storage *storage.Manager
	// run does the background work until ctx ends and returns when the streams and sessions are
	// down; serve closes the transcode manager and the database only afterwards.
	run func(ctx context.Context)
	// close closes epg.db; serve calls it after the workers stopped (no import writes any more)
	// and before the database closes.
	close func() error
}

// liveDeps are the services live TV is wired to.
type liveDeps struct {
	cfg      config.Config
	db       *store.DB
	keyring  *secrets.Keyring
	queue    *jobs.Queue
	registry *jobs.Registry
	playback *playback.Service
	mgr      *transcode.Manager // nil without a transcode backend
	caps     transcode.Capabilities
	auth     *auth.Service
	admin    *admin.Service
	// notify writes the reminders and tells the administrators of a failed EPG run (stage 2), of an
	// outage of a permanent or scheduled channel and of a deferred permanent channel (stage 3).
	notify *notify.Service
	// language is the language of the server, the preferred language of the titles of an EPG
	// source without one.
	language string
	// library names the media folders, which are never the location «Timeshift» (10 10.2).
	library *library.Service
	log     *slog.Logger
}

// liveMediaRoots returns the folders that are never the location «Timeshift» (10 10.2, P3): every
// root of a library and the folders of the folder browser (the read-only media mount of
// deploy/compose.yaml) except «/», which would exclude every folder.
func liveMediaRoots(lib *library.Service, browse []string) func(ctx context.Context) ([]string, error) {
	return func(ctx context.Context) ([]string, error) {
		var out []string
		for _, b := range browse {
			if filepath.Clean(b) != "/" {
				out = append(out, b)
			}
		}
		if lib == nil {
			return out, nil
		}
		libs, err := lib.ListRoots(ctx)
		if err != nil {
			return nil, err
		}
		for _, l := range libs {
			for _, r := range l.Roots {
				out = append(out, r.Path)
			}
		}
		return out, nil
	}
}

// checkContainment checks once whether live ffmpeg runs contained on this host (T-27) and logs
// the result; without containment no live ffmpeg starts (E-28-04 (b)), the direct path stays.
func checkContainment(ctx context.Context, cfg config.Config, log *slog.Logger) contain.Status {
	self, err := os.Executable()
	if err != nil {
		log.Warn("live ffmpeg containment not available: live transcoding off", "reason", "start", "err", err)
		return contain.Status{Reason: "start", Detail: err.Error()}
	}
	st := contain.Check(ctx, contain.CheckOptions{Self: self, FFmpeg: cfg.FFmpeg,
		DenyProbe: filepath.Join(cfg.ConfigDir, secrets.KeyFile)})
	if st.Available {
		log.Info("live ffmpeg containment available")
	} else {
		log.Warn("live ffmpeg containment not available: live transcoding off", "reason", string(st.Reason), "detail", st.Detail)
	}
	return st
}

// newLiveTV builds live TV on the result of the containment check. Without a transcode backend
// (mgr nil) live sessions play the original only: Budget and Transcoder stay a true nil, never a
// typed nil.
func newLiveTV(ctx context.Context, d liveDeps, st contain.Status) (*liveTV, error) {
	self, _ := os.Executable() // checkContainment logged a failure; Start then refuses
	liveTC := transcode.NewLive(transcode.LiveOptions{Self: self, FFmpeg: d.cfg.FFmpeg, FFprobe: d.cfg.FFprobe,
		DenyProbe: filepath.Join(d.cfg.ConfigDir, secrets.KeyFile), Caps: d.caps, Containment: st, Log: d.log})
	var (
		budget live.Budget
		tc     live.Transcoder
		share  func(int) error
	)
	if d.mgr != nil {
		budget, tc, share = d.mgr, live.NewTranscoder(liveTC), d.mgr.SetLiveShare
	}
	running := &liveRunning{}
	local, removeTargets := liveTestTargets(d.log)
	// Network mode «host» or «own» (stage H, SM-11): the guard of every source and of the logos
	// treats the IPv6 prefixes of the household as local, so they are reached only as fixed
	// targets.
	cat := catalog.New(d.db, d.keyring, catalog.Options{CacheDir: d.cfg.CacheDir, Queue: d.queue, Running: running,
		Prober: catalog.NewStreamProber(liveTC), LocalTarget: local, Logger: d.log,
		HostNetwork: liveHostNetwork(d.cfg.LiveNetwork)})
	rights := live.NewRights(d.log)
	viewer := live.NewViewer(d.db, rights, cat, d.log)
	sess := live.NewSessions(live.SessionOptions{DB: d.db, Key: d.keyring.Derive(live.TokenKeyLabel), Rights: rights,
		Channels: viewer, Playback: d.playback, Budget: budget, Transcoder: tc, Host: d.caps, Logger: d.log})
	// Stage 3: with DB the reception runs on its clock inside Run; its reports reach the
	// administrators over notify (debounced there per source, channel and hour).
	alerts := live.NewNotifyAlerts(d.db, d.notify, d.log)
	// The night window of the checks and the fallback zone of a schedule follow the job windows.
	jobZone := func() *time.Location {
		if d.queue == nil {
			return nil
		}
		return d.queue.Location()
	}
	streams := live.New(live.Options{Resolver: live.NewCatalogResolver(cat, d.db), DB: d.db, Owners: sess, Alerts: alerts,
		Location: jobZone, Logger: d.log})
	running.s = streams
	streams.Watch(cat)
	// Stage 4 (ADR 0052): the location «Timeshift» with its row, marker and checks, then the pool of
	// session buffers on it. The backlog of a buffer counts against the byte budget of the stream
	// management; a buffer whose tune ended goes, and once the location is in order again for 60 s
	// every running tune with the right gets a new one (10 10.3). Its notice «Speicher» reaches the
	// administrators over notify.
	space := storage.New(d.db, storage.Options{CacheDir: d.cfg.CacheDir, ConfigDir: d.cfg.ConfigDir, Sandbox: d.cfg.Sandbox,
		MediaRoots: liveMediaRoots(d.library, d.cfg.BrowseRoots), Notifier: d.notify, Free: liveTestFree(d.log), Logger: d.log})
	if err := space.Start(ctx); err != nil {
		return nil, fmt.Errorf("start live storage: %w", err)
	}
	pool := timeshift.NewPool(timeshift.Options{Space: space, Budget: streams, Logger: d.log, Alive: sess.BufferAlive,
		OnRecover: sess.RecoverBuffers})
	space.SetBuffers(pool)
	sess.WithTimeshift(pool)
	// The sweep at the start (T-10, LTV-019.19): before any tune is admitted, the location in use
	// loses every buffer folder of an earlier run, only under the own marker and only of the own
	// pattern; earlier locations follow in the background. A missing location does not stop the
	// start, it is a state of the location (10 10.3).
	switch c, err := pool.Sweep(ctx); {
	case err != nil:
		d.log.Warn("live timeshift: sweep at the start", "err", err)
	case c.NotResponding: // the cleanup is not complete; the minute sweep tries again
		d.log.Warn("live timeshift: sweep at the start incomplete, the location does not respond", "buffers", c.Buffers, "bytes", c.Bytes)
	case c.Buffers > 0:
		d.log.Info("live timeshift: sweep at the start", "buffers", c.Buffers, "bytes", c.Bytes)
	}
	// A change of a strategy, a schedule, the default, the switch of a source or the settings of
	// preloading and monitoring takes effect within 5 s; a changed or tested source forgets what
	// patterns A and B taught (04 5.3). The hint single_connection of a source comes from the
	// stream management.
	cat.OnReceptionChange(func(c catalog.ReceptionChange) {
		if c.SourceID != 0 {
			streams.SourceTouched(c.SourceID)
		}
		if c.All {
			streams.Reconcile(nil)
		} else if len(c.Channels) > 0 {
			streams.Reconcile(c.Channels)
		}
	})
	cat.SetSourceHints(streams.SourceHint)
	sess.Bind(streams)
	// One limit system with file playback (T-26) and the watch time in the statistics.
	d.playback.SetLiveTV(sess)
	d.admin.WithLiveWatch(sess)
	// Stage 2: the programme data in epg.db, opened (and rebuilt after a change of its version)
	// before anything reads it, so the guide always gets the open file.
	mapping := &epg.Mapping{}
	epgSvc, err := epg.Open(ctx, d.db, d.keyring, epg.Options{CacheDir: d.cfg.CacheDir, ConfigDir: d.cfg.ConfigDir, Targets: cat,
		Queue: d.queue, AutoMap: mapping.AutoMap, Failed: d.notify.LiveEPGFailed, EPGOffer: cat.EPGOfferURL, Language: d.language,
		Logger: d.log})
	if err != nil {
		return nil, fmt.Errorf("open live epg: %w", err)
	}
	mapping.Attach(epgSvc)
	mapping.Watch(cat)
	// The programme images come only from public addresses (SM-13): a fetcher of no source.
	guide := epg.NewGuide(epg.GuideOptions{DB: d.db, EPG: epgSvc.File, Channels: viewer,
		Fetch:    catalog.NewHTTPFetcher(catalog.FetcherOptions{HostNetwork: liveHostNetwork(d.cfg.LiveNetwork)}),
		CacheDir: d.cfg.CacheDir, Log: d.log})
	viewer.WithProgrammes(guide)
	rem := reminder.New(reminder.Options{DB: d.db, Channels: viewer, Programmes: guide, Notifier: d.notify, Queue: d.queue, Log: d.log})
	containment := model.LiveContainment{Available: st.Available, Reason: transcode.ContainmentReason(st)}
	la := live.NewAdmin(live.AdminOptions{Catalog: cat, Streams: streams, Sessions: sess, DB: d.db, Containment: containment, Share: share,
		Network: liveNetworkMode(d.cfg.LiveNetwork), EPG: epgSvc, Timeshift: pool, Storage: space,
		RemindersPaused: func(ctx context.Context) (bool, error) { return d.queue.TypePaused(ctx, reminder.JobFire) }})
	d.admin.WithLive(la)
	// The right «Live-TV» (RD-01, RD-05): a switch that goes off ends the playback at once, and a
	// deletion of a profile or an account ends its sessions and locks new starts before its
	// transaction. When only «Timeshift» goes off, the session buffers it covered go within 10
	// seconds and the playback goes on from the ring (stage 4, AK-L-029).
	d.auth.WithLiveRightRevoked(rights.Revoked).WithProfileDeletePrepare(rights.PrepareProfileDelete).
		WithAccountDeletePrepare(rights.PrepareAccountDelete).WithLiveTimeshiftRevoked(rights.TimeshiftRevoked)
	// The job types livetv.sources.refresh, livetv.sources.poll (the planner of the refresh on a
	// schedule, stage 1b) and livetv.logo.fetch.
	cat.RegisterJobs(d.registry)
	// Stage 2: livetv.epg.poll and livetv.epg.import with the cleanup of epg.db, then
	// livetv.reminder.fire, livetv.epg.reconcile (after every import that changed programme data)
	// with the cleanup of the reminders, and the cleanup of the programme images.
	epgSvc.RegisterJobs(d.registry)
	rem.RegisterJobs(d.registry)
	epgSvc.OnImported(rem.Imported)
	epgSvc.OnMappingChanged(rem.Imported) // a shift moves the reminders (C3 of the review of stage 2)
	d.queue.AddPruneTask(func(ctx context.Context) (int64, error) {
		n, err := guide.PruneImages(ctx)
		return int64(n), err
	})
	if err := cat.Recover(ctx); err != nil {
		return nil, errors.Join(err, epgSvc.Close())
	}
	if err := la.ApplyShare(ctx); err != nil {
		d.log.Warn("live transcode share not applied", "err", err)
	}
	// The stored longest time shift and cap of the settings (P8); a later change acts at once.
	if err := la.ApplyTimeshift(ctx); err != nil {
		d.log.Warn("live timeshift settings not applied", "err", err)
	}
	return &liveTV{viewer: liveViewer{viewer, sess}, admin: la, netTargets: cat, manage: cat, programmes: guide, reminders: rem,
		epgSources: epgSvc, mappings: mapping, schedules: cat, sourceSwitch: streams, seek: sess, storage: space,
		run: func(ctx context.Context) {
			defer removeTargets()
			done := make(chan struct{}, 3)
			go func() {
				defer func() { done <- struct{}{} }()
				if err := streams.Run(ctx); err != nil {
					d.log.Warn("live stream management stopped", "err", err)
				}
			}()
			// Stage 4: the minute check of the location and the clock of the pool (recovery, the
			// owners, the orphan sweep; Z-2, no job type).
			go func() {
				defer func() { done <- struct{}{} }()
				space.Run(ctx)
			}()
			go func() {
				defer func() { done <- struct{}{} }()
				if err := pool.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
					d.log.Warn("live timeshift stopped", "err", err)
				}
			}()
			if err := sess.Run(ctx); err != nil {
				d.log.Warn("live sessions stopped", "err", err)
			}
			<-done
			<-done
			<-done
			// Every buffer ends with the server; its files go within 5 s, the next start's sweep
			// deletes the rest. The location then waits for its reports and writes no row any more,
			// so nothing reaches the database after serve closed it.
			pool.Close()
			space.Close()
			// The reception clock stopped with streams.Run; the reports under way reach notify
			// before the database closes.
			alerts.Wait()
			liveTC.Close()
		}, close: func() error {
			guide.Close() // the image fetches write into epg.db (C9 of the review of stage 2)
			return epgSvc.Close()
		}}, nil
}

// liveHostNetwork reports whether the server sits in the household's network with an interface
// of its own: network mode «host» and «own» (macvlan, ipvlan) both, so the household's IPv6
// prefixes are local in either (netguard.Rules.HostNetwork; S2 of the review of stage H). Only the
// bridge network (empty) is not.
func liveHostNetwork(mode string) bool { return mode != "" }

// liveNetworkMode is the network mode of LiveOverview.network for SLOUCHCAT_LIVE_NETWORK.
func liveNetworkMode(v string) string {
	switch v {
	case config.LiveNetworkHost:
		return live.NetworkHost
	case config.LiveNetworkOwn:
		return live.NetworkOwn
	}
	return live.NetworkBridge
}

// liveRunning hands the stream management to the catalogue, which is built before it (the
// catalogue asks for the running viewers, the stream management resolves its channels through
// the catalogue).
type liveRunning struct{ s *live.Service }

func (r *liveRunning) SourceViewers(sourceID int64) int {
	if r.s == nil {
		return 0
	}
	return r.s.SourceViewers(sourceID)
}

func (r *liveRunning) ChannelViewers(channelID int64) int {
	if r.s == nil {
		return 0
	}
	return r.s.ChannelViewers(channelID)
}

// StreamViewers forwards catalog.StreamRunning: a split asks the confirmation only of the viewers
// whose receiver runs on the split source entry (interpretation B-9).
func (r *liveRunning) StreamViewers(channelID, streamID int64) int {
	if r.s == nil {
		return 0
	}
	return r.s.StreamViewers(channelID, streamID)
}
