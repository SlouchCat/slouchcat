package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/slouchcat/slouchcat/server/internal/admin"
	"github.com/slouchcat/slouchcat/server/internal/api"
	"github.com/slouchcat/slouchcat/server/internal/auth"
	"github.com/slouchcat/slouchcat/server/internal/config"
	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/epg"
	"github.com/slouchcat/slouchcat/server/internal/live/reminder"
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
// livetv.epg.reconcile) in the bell and on the channels of the account.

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
	// notify writes the reminders and tells the administrators of a failed EPG run (stage 2).
	notify *notify.Service
	// language is the language of the server, the preferred language of the titles of an EPG
	// source without one.
	language string
	log      *slog.Logger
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
	streams := live.New(live.Options{Resolver: live.NewCatalogResolver(cat, d.db), DB: d.db, Owners: sess, Logger: d.log})
	running.s = streams
	streams.Watch(cat)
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
		Network: liveNetworkMode(d.cfg.LiveNetwork), EPG: epgSvc,
		RemindersPaused: func(ctx context.Context) (bool, error) { return d.queue.TypePaused(ctx, reminder.JobFire) }})
	d.admin.WithLive(la)
	// The right «Live-TV» (RD-01, RD-05): a switch that goes off ends the playback at once, and a
	// deletion of a profile or an account ends its sessions and locks new starts before its
	// transaction.
	d.auth.WithLiveRightRevoked(rights.Revoked).WithProfileDeletePrepare(rights.PrepareProfileDelete).
		WithAccountDeletePrepare(rights.PrepareAccountDelete)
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
	return &liveTV{viewer: liveViewer{viewer, sess}, admin: la, netTargets: cat, manage: cat, programmes: guide, reminders: rem,
		epgSources: epgSvc, mappings: mapping, run: func(ctx context.Context) {
			defer removeTargets()
			done := make(chan struct{})
			go func() {
				defer close(done)
				if err := streams.Run(ctx); err != nil {
					d.log.Warn("live stream management stopped", "err", err)
				}
			}()
			if err := sess.Run(ctx); err != nil {
				d.log.Warn("live sessions stopped", "err", err)
			}
			<-done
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
