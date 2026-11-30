package main

import (
	"context"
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
	"github.com/slouchcat/slouchcat/server/internal/model"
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
// and the refresh on a schedule (job type livetv.sources.poll).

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
	// run does the background work until ctx ends and returns when the streams and sessions are
	// down; serve closes the transcode manager and the database only afterwards.
	run func(ctx context.Context)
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
	containment := model.LiveContainment{Available: st.Available, Reason: transcode.ContainmentReason(st)}
	la := live.NewAdmin(live.AdminOptions{Catalog: cat, Streams: streams, Sessions: sess, DB: d.db, Containment: containment, Share: share,
		Network: liveNetworkMode(d.cfg.LiveNetwork)})
	d.admin.WithLive(la)
	// The right «Live-TV» (RD-01, RD-05): a switch that goes off ends the playback at once, and a
	// deletion of a profile or an account ends its sessions and locks new starts before its
	// transaction.
	d.auth.WithLiveRightRevoked(rights.Revoked).WithProfileDeletePrepare(rights.PrepareProfileDelete).
		WithAccountDeletePrepare(rights.PrepareAccountDelete)
	// The job types livetv.sources.refresh, livetv.sources.poll (the planner of the refresh on a
	// schedule, stage 1b) and livetv.logo.fetch.
	cat.RegisterJobs(d.registry)
	if err := cat.Recover(ctx); err != nil {
		return nil, err
	}
	if err := la.ApplyShare(ctx); err != nil {
		d.log.Warn("live transcode share not applied", "err", err)
	}
	return &liveTV{viewer: liveViewer{viewer, sess}, admin: la, netTargets: cat, manage: cat, run: func(ctx context.Context) {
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
