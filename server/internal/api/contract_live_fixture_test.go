package api

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/admin"
	"github.com/slouchcat/slouchcat/server/internal/auth"
	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/epg"
	"github.com/slouchcat/slouchcat/server/internal/live/reminder"
	"github.com/slouchcat/slouchcat/server/internal/live/storage"
	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
	"github.com/slouchcat/slouchcat/server/internal/notify"
	"github.com/slouchcat/slouchcat/server/internal/playback"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// The real live services of the contract fixture (concept 28 stage 1a): catalogue, stream
// management, sessions, viewer service and administration, wired as in cmd/slouchcat (live.go),
// on the fixture's database. The fixture imports one list through a fetcher of the test (no
// network): three channels whose streams lie on loopback, which the catalogue stores as «Ziel im
// Heimnetz nicht freigegeben» and never connects. A live session therefore starts and fails at
// once (start_failed); the flow against a running stream is TestLiveSessionFlowSim, which needs the
// source simulator (tag livetest).

// The ids of the fixture's live rows: the first rows of a fresh database (newLiveFixture checks
// them). The channel liveHidden is disabled: viewers never see it, the administration does.
const (
	liveChannel1 int64 = 1 // «Fiktiv Eins», number 1, with a logo
	liveChannel2 int64 = 2 // «Fiktiv Zwei», number 2, without a logo
	liveHidden   int64 = 3 // «Fiktiv Aus», disabled, with a logo
	liveSource   int64 = 1 // «Fiktivquelle», M3U address with user, password and header X-Fake
	liveImport   int64 = 1
	liveStream   int64 = 1
	// The groups of the fixture list (stage 1b): «Nachrichten» with channel 1, «Sport» with
	// channel 2, both delivered by the fixture source.
	liveGroupNews  int64 = 1
	liveGroupSport int64 = 2
	// liveUnknownSession is a well-formed live session id that no session has.
	liveUnknownSession = "01J9FAKE00000000000000000X"
	// liveFixtureSecret is in the user, the password and the header value of the source; no
	// answer may carry it (AK-L-245).
	liveFixtureSecret = "geheim-fixture-7f3a"
	liveFixtureURL    = "https://iptv-fixture.invalid/list.m3u?token=" + liveFixtureSecret
)

// liveFixtureList is the list of the fixture source. Its addresses lie on loopback (no connection
// ever), each with the secret in the path.
var liveFixtureList = "#EXTM3U\n" +
	"#EXTINF:-1 tvg-id=\"eins.fiktiv\" tvg-chno=\"1\" group-title=\"Nachrichten\",Fiktiv Eins\n" +
	"http://127.0.0.1:9/" + liveFixtureSecret + "/eins.ts\n" +
	"#EXTINF:-1 tvg-chno=\"2\" group-title=\"Sport\",Fiktiv Zwei\n" +
	"http://127.0.0.1:9/" + liveFixtureSecret + "/zwei.ts\n" +
	"#EXTINF:-1 tvg-chno=\"3\",Fiktiv Aus\n" +
	"http://127.0.0.1:9/" + liveFixtureSecret + "/aus.ts\n"

// liveFixtureLogo is the stored logo of the fixture (PNG signature only; the handler serves bytes).
var liveFixtureLogo = []byte("\x89PNG\r\n\x1a\nfixture live logo")

// liveServices are the live services of a fixture.
type liveServices struct {
	cat     *catalog.Service
	streams *live.Service
	sess    *live.Sessions
	viewer  *live.Viewer
	admin   *live.Admin
	rights  *live.Rights
	// Stage 2: the EPG sources, the mapping, the guide and the reminders (nil without notify).
	epg     *epg.Service
	mapping *epg.Mapping
	guide   *epg.Guide
	rem     *reminder.Service
	// Stage 3: the reports of the reception to the administrators (nil without notify).
	alerts *live.NotifyAlerts
	// Stage 4 (nil without liveOptions.timeshift): the location «Timeshift» below the cache, the
	// pool of session buffers on it, the further mounted folder storageOther (a candidate on every
	// machine, through the mount table of the fixture) and the test free space of both (O-7).
	storage      *storage.Manager
	pool         *timeshift.Pool
	storageOther string
	storageBase  string
	free         *atomic.Int64
	// Stage 5 (nil without liveOptions.recordings): the location «Aufnahmen» on the same folders and
	// test free space as «Timeshift» (no row until a test chooses one, Z-3), the writers and the
	// recording service, wired as in main.
	recStorage *storage.Recordings
	recorder   *dvr.Recorder
	recordings *dvr.Service
}

// The volume of the test free space: 1000 GB, of which 400 GB are free at the start.
const (
	liveStorageTotal int64 = 1_000_000_000_000
	liveStorageFree  int64 = 400_000_000_000
)

// wireTimeshift sets the services of stage 4 in o as main does: the sessions seek in their
// buffer, the Manager keeps the location «Timeshift».
func (l *liveServices) wireTimeshift(o *Options) {
	o.LiveSeek, o.LiveStorage = l.sess, l.storage
}

// wireRecordings sets the services of stage 5 in o as main does: the recordings, the use of a
// profile, the update warning and the location «Aufnahmen»; stage 6: the rules.
func (l *liveServices) wireRecordings(o *Options) {
	if l.recordings == nil {
		return
	}
	o.LiveRecordings, o.ProfileLiveUsage, o.LiveRecordingAdmin, o.LiveRecordingStorage = l.recordings, l.recordings, l.recordings,
		l.recStorage
	o.LiveRules = l.recordings.Rules()
}

// newLiveStorage builds a Manager on the database of f with the folders below base: the cache, the
// config and a further folder fiktiv-ssd, which the mount table of the Manager names as a mount of
// its own beside «/». The media folders are those of f, the free space is the test free space free.
// In sandbox mode only the folder of the factory is a location (W-3).
func newLiveStorage(t testing.TB, f *vistest.Fixture, base string, free *atomic.Int64, sandbox bool) *storage.Manager {
	t.Helper()
	return storage.New(f.DB, liveStorageOptions(t, f, base, free, sandbox))
}

// liveStorageOptions are the options of both roles of newLiveStorage: the folders below base, the
// mount table with fiktiv-ssd, the media folders of f and the test free space.
func liveStorageOptions(t testing.TB, f *vistest.Fixture, base string, free *atomic.Int64, sandbox bool) storage.Options {
	t.Helper()
	cache, config, other := filepath.Join(base, "cache"), filepath.Join(base, "config"), filepath.Join(base, "fiktiv-ssd")
	for _, dir := range []string{cache, config, other} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	d, err := os.Open(other)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	mountID := fdMountID(t, d)
	return storage.Options{CacheDir: cache, ConfigDir: config, Sandbox: sandbox,
		MediaRoots: func(context.Context) ([]string, error) { return []string{f.MediaDir}, nil },
		Free: func(string) (uint64, uint64, error) {
			return uint64(max(free.Load(), 0)), uint64(liveStorageTotal), nil
		},
		Mounts: func() ([]storage.Mount, error) {
			return []storage.Mount{{ID: -1, Device: "0:1", Root: "/", Point: "/", FSType: "ext4"},
				{ID: mountID, Device: "0:2", Root: "/", Point: other, FSType: "ext4"}}, nil
		},
		Logger: vistest.Logger()}
}

// fdMountID is the id of the mount the open file f lies on (proc(5), fdinfo), as package storage
// reads it.
func fdMountID(t testing.TB, f *os.File) int {
	t.Helper()
	b, err := os.ReadFile("/proc/self/fdinfo/" + strconv.Itoa(int(f.Fd())))
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(line, "mnt_id:"); ok {
			id, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
	}
	t.Fatal("fdinfo: no mount id")
	return 0
}

// api returns the services as the API takes them.
func (l *liveServices) api() (LiveService, LiveAdminService) {
	return struct {
		*live.Viewer
		*live.Sessions
	}{l.viewer, l.sess}, l.admin
}

// wireManage sets the catalogue as the channel management of stage 1b in o (as main does).
func (l *liveServices) wireManage(o *Options) {
	o.LiveGroups, o.LiveBulk, o.LiveMerge, o.LiveLogoUpload, o.LiveHeldImports = l.cat, l.cat, l.cat, l.cat, l.cat
}

// wireEPG sets the services of stage 2 in o as main does: the guide, the reminders, the switch
// liveTitles of notify, the EPG sources and the mappings.
func (l *liveServices) wireEPG(o *Options, n *notify.Service) {
	o.LiveProgrammes, o.LiveEPGSources, o.LiveEPGMappings = l.guide, l.epg, l.mapping
	if l.rem != nil {
		o.LiveReminders = l.rem
	}
	if n != nil {
		o.LiveNotifyTitle = n
	}
}

// wireReception sets the services of stage 3 in o as main does: the reception schedules of the
// catalogue and the switch of a receiver to its next source in the stream management.
func (l *liveServices) wireReception(o *Options) {
	o.LiveSchedules, o.LiveSourceSwitch = l.cat, l.streams
}

// registerEPGJobs registers the job types of stage 2 on r as main does.
func (l *liveServices) registerEPGJobs(r *jobs.Registry) {
	l.epg.RegisterJobs(r)
	if l.rem != nil {
		l.rem.RegisterJobs(r)
		l.epg.OnImported(l.rem.Imported)
	}
}

// listFetcher serves the fixture list for every GET.
type listFetcher struct{ body string }

func (f listFetcher) Get(context.Context, catalog.Request) (*catalog.Response, error) {
	if f.body == "" {
		return nil, &catalog.FetchError{Code: "unreachable"}
	}
	return &catalog.Response{Body: io.NopCloser(strings.NewReader(f.body)), ContentType: "audio/x-mpegurl"}, nil
}

// liveOptions change the services of newLiveServices.
type liveOptions struct {
	fetcher catalog.Fetcher
	local   func(host string) bool
	lookup  func(ctx context.Context, host string) ([]netip.Addr, error)
	// notify writes the reminders and hears of failed EPG runs (stage 2); nil: no reminders.
	notify *notify.Service
	// images fetches the programme images (nil: none is fetched).
	images catalog.Fetcher
	// timeshift builds the location «Timeshift» and the pool of session buffers of stage 4 as in
	// main, with these test values of the pool (Z-1); nil leaves both out, as before stage 4.
	timeshift *timeshift.Options
	// recordings builds the location «Aufnahmen», the writers and the recording service of stage 5
	// as in main (needs timeshift: the same folders and test free space); false leaves them out.
	recordings bool
}

// liveFixtureLookup resolves the hostnames of fixed targets in the fixture without DNS: only
// box.home.invalid, a device in the home network (stage H).
func liveFixtureLookup(_ context.Context, host string) ([]netip.Addr, error) {
	if host == "box.home.invalid" {
		return []netip.Addr{netip.MustParseAddr("192.168.1.20")}, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}

// liveFixtureInterfaces are the interfaces of the fixture's server as in the bridge network of a
// container: the machine's loopback (the test build listens there, A-7) and eth0 in the container
// network 172.30.0.0/16, whose gateway is the Docker host. So which home network addresses may be
// confirmed does not depend on the network of the machine the test runs on.
func liveFixtureInterfaces() ([]netguard.Interface, error) {
	ifs, err := netguard.Interfaces()
	if err != nil {
		return nil, err
	}
	var out []netguard.Interface
	for _, i := range ifs {
		if i.Loopback {
			out = append(out, i)
		}
	}
	return append(out, netguard.Interface{Name: "eth0", Prefixes: []netip.Prefix{netip.MustParsePrefix("172.30.0.2/16")},
		Up: true, Multicast: true}), nil
}

func liveFixtureGateways() ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr("172.30.0.1")}, nil
}

// newLiveServices builds the live services on the fixture's database as main does and runs them
// until the test ends.
func newLiveServices(t testing.TB, f *vistest.Fixture, keys *secrets.Keyring, queue *jobs.Queue, pb *playback.Service,
	adm *admin.Service, a *auth.Service, o liveOptions) *liveServices {
	t.Helper()
	log := vistest.Logger()
	running := &fixtureRunning{}
	cat := catalog.New(f.DB, keys, catalog.Options{CacheDir: f.CacheDir, Queue: queue, Running: running, Fetcher: o.fetcher,
		LocalTarget: o.local, LookupHost: o.lookup, Interfaces: liveFixtureInterfaces, Gateways: liveFixtureGateways, Logger: log})
	rights := live.NewRights(log)
	viewer := live.NewViewer(f.DB, rights, cat, log)
	sess := live.NewSessions(live.SessionOptions{DB: f.DB, Key: keys.Derive(live.TokenKeyLabel), Rights: rights, Channels: viewer,
		Playback: pb, Logger: log})
	// Stage 3 as in main: the reception runs on the clock of Run (DB is set) and reports over notify.
	lo := live.Options{Resolver: live.NewCatalogResolver(cat, f.DB), DB: f.DB, Owners: sess, Logger: log}
	var alerts *live.NotifyAlerts
	if o.notify != nil {
		alerts = live.NewNotifyAlerts(f.DB, o.notify, log)
		lo.Alerts = alerts
	}
	streams := live.New(lo)
	running.s = streams
	streams.Watch(cat)
	// Stage 4 as in main: the location below a cache of its own (the base folder of the test),
	// then the pool on it with the sessions as owners and the stream management as byte budget.
	var (
		space *storage.Manager
		pool  *timeshift.Pool
		other string
		base  string
		free  *atomic.Int64
	)
	if o.timeshift != nil {
		var err error
		if base, err = filepath.EvalSymlinks(t.TempDir()); err != nil {
			t.Fatal(err)
		}
		other = filepath.Join(base, "fiktiv-ssd")
		free = &atomic.Int64{}
		free.Store(liveStorageFree)
		space = newLiveStorage(t, f, base, free, false)
		if err := space.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		po := *o.timeshift
		po.Space, po.Budget, po.Logger, po.Alive, po.OnRecover = space, streams, log, sess.BufferAlive, sess.RecoverBuffers
		pool = timeshift.NewPool(po)
		space.SetBuffers(pool)
		sess.WithTimeshift(pool)
		if _, err := pool.Sweep(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	// Stage 5 as in main: the location «Aufnahmen» without a row (Z-3), its use per account from the
	// recording service, the writers on the byte budget of the stream management.
	var (
		recStore *storage.Recordings
		recorder *dvr.Recorder
		dvrSvc   *dvr.Service
	)
	if o.recordings && o.timeshift != nil {
		ro := liveStorageOptions(t, f, base, free, false)
		ro.Accounts = func(ctx context.Context) ([]model.LiveStorageAccount, error) { return dvrSvc.StorageAccounts(ctx) }
		if o.notify != nil {
			ro.Notifier = o.notify
		}
		recStore = storage.NewRecordings(f.DB, ro)
		if err := recStore.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		recorder = dvr.NewRecorder(dvr.Options{DB: f.DB, Space: recStore, Budget: streams.RecordingBudget(), Logger: log})
		streams.SetRecorder(recorder)
	}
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
	pb.SetLiveTV(sess)
	// Stage 2 as in main, on a cache of its own: a second set of services on the same database
	// (the simulator tests) opens its own epg.db.
	mapping := &epg.Mapping{}
	eo := epg.Options{CacheDir: t.TempDir(), ConfigDir: t.TempDir(), Targets: cat, Queue: queue, AutoMap: mapping.AutoMap,
		EPGOffer: cat.EPGOfferURL, Language: "de", Pause: -1, Logger: log}
	if o.notify != nil {
		eo.Failed = o.notify.LiveEPGFailed
	}
	epgSvc, err := epg.Open(context.Background(), f.DB, keys, eo)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = epgSvc.Close() })
	mapping.Attach(epgSvc)
	mapping.Watch(cat)
	guide := epg.NewGuide(epg.GuideOptions{DB: f.DB, EPG: epgSvc.File, Channels: viewer, Fetch: o.images, CacheDir: eo.CacheDir, Log: log})
	viewer.WithProgrammes(guide)
	var rem *reminder.Service
	if o.notify != nil {
		rem = reminder.New(reminder.Options{DB: f.DB, Channels: viewer, Programmes: guide, Notifier: o.notify, Queue: queue, Log: log})
	}
	ao := live.AdminOptions{Catalog: cat, Streams: streams, Sessions: sess, DB: f.DB,
		Containment: model.LiveContainment{Reason: "landlock_missing"}, EPG: epgSvc, Timeshift: liveAdminTimeshift(pool),
		Storage:         liveAdminStorage(space),
		RemindersPaused: func(ctx context.Context) (bool, error) { return queue.TypePaused(ctx, reminder.JobFire) }}
	if recorder != nil {
		so := dvr.ServiceOptions{DB: f.DB, Recorder: recorder, Streams: streams.RecordingStreams(), Space: recStore, Channels: viewer,
			Programmes: epg.RecordingProgrammes{Guide: guide}, Series: epg.RecordingSeries{Guide: guide}, Queue: queue, Logger: log,
			Location: liveZurich(), Blocked: rights.Blocked,
			EndPlayback: sess.EndRecording, SingleStream: streams.SingleStream, GOP: streams.GOP}
		if o.notify != nil {
			so.Notifier = o.notify
		}
		dvrSvc = dvr.NewService(so)
		sess.WithRecordings(live.NewRecordingSource(dvrSvc, recorder))
		viewer.WithHomeCounts(dvrSvc.HomeCounts)
		rights.WithRecordings(dvrSvc)
		if rem != nil {
			rem.OnReconcile(dvrSvc.Reconcile)
		}
		cat.OnChannelChange(func(c catalog.ChannelChange) {
			if c.Deleted {
				dvrSvc.ChannelGone(context.Background(), c.ChannelID)
			}
			// Stage 6 as in main (liveChannelReturned): a channel visible again plans the rules.
			if c.Returned && !c.Deleted {
				go func() { _ = dvrSvc.ExpandChannel(context.Background(), c.ChannelID) }()
			}
		})
		ao.Recordings, ao.Recorder, ao.RecordingStorage, ao.TimeZone = dvrSvc, recorder, recStore, "Europe/Zurich"
	}
	la := live.NewAdmin(ao)
	if adm != nil {
		adm.WithLiveWatch(sess).WithLive(la)
	}
	if a != nil {
		a.WithLiveRightRevoked(rights.Revoked).WithProfileDeletePrepare(rights.PrepareProfileDelete).
			WithAccountDeletePrepare(rights.PrepareAccountDelete)
		if pool != nil {
			a.WithLiveTimeshiftRevoked(rights.TimeshiftRevoked)
		}
		if dvrSvc != nil {
			a.WithLiveRecordChanged(rights.RecordChanged).WithLiveProfileDeleting(dvrSvc.ProfileDeleting).
				WithLiveAccountDeleting(dvrSvc.AccountDeleting).WithProfilePinReplaced(func(ctx context.Context, _, profileID int64) {
				_ = sess.EndProfile(ctx, profileID, "")
			})
		}
	}
	if pool != nil {
		if err := la.ApplyTimeshift(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if dvrSvc != nil {
		if err := dvrSvc.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	runs := 2
	done := make(chan struct{}, 5)
	go func() { _ = streams.Run(ctx); done <- struct{}{} }()
	go func() { _ = sess.Run(ctx); done <- struct{}{} }()
	if pool != nil {
		runs += 2
		go func() { space.Run(ctx); done <- struct{}{} }()
		go func() { _ = pool.Run(ctx); done <- struct{}{} }()
	}
	if recStore != nil {
		runs++
		go func() { recStore.Run(ctx); done <- struct{}{} }()
	}
	t.Cleanup(func() {
		if dvrSvc != nil {
			dvrSvc.Close() // the planner first, as in main
		}
		cancel()
		for range runs {
			<-done
		}
		if pool != nil {
			pool.Close()
			space.Close()
		}
		if recStore != nil {
			recStore.Close()
		}
		if alerts != nil {
			alerts.Wait()
		}
	})
	return &liveServices{cat: cat, streams: streams, sess: sess, viewer: viewer, admin: la, rights: rights, epg: epgSvc, mapping: mapping,
		guide: guide, rem: rem, alerts: alerts, storage: space, pool: pool, storageOther: other, storageBase: base, free: free,
		recStorage: recStore, recorder: recorder, recordings: dvrSvc}
}

type fixtureRunning struct{ s *live.Service }

func (r *fixtureRunning) SourceViewers(id int64) int {
	if r.s == nil {
		return 0
	}
	return r.s.SourceViewers(id)
}

func (r *fixtureRunning) ChannelViewers(id int64) int {
	if r.s == nil {
		return 0
	}
	return r.s.ChannelViewers(id)
}

// StreamViewers is catalog.StreamRunning as in main: a split asks only the viewers of its entry.
func (r *fixtureRunning) StreamViewers(channelID, streamID int64) int {
	if r.s == nil {
		return 0
	}
	return r.s.StreamViewers(channelID, streamID)
}

// grantLive gives the right «Live-TV» to the owner's primary profile, the guest's adult profile
// and the second administrator's primary profile (and their accounts); every other profile of the
// fixture has it off.
func grantLive(t testing.TB, f *vistest.Fixture) {
	t.Helper()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE accounts SET can_live_tv = 0`, nil},
		{`UPDATE profiles SET can_live_tv = 0`, nil},
		{`UPDATE accounts SET can_live_tv = 1 WHERE id IN (?, ?, ?)`, []any{f.Account.ID, f.Guest.ID, f.Admin2.ID}},
		{`UPDATE profiles SET can_live_tv = 1 WHERE id IN (?, ?, ?)`, []any{f.P18.ID, f.PG18.ID, f.PA2.ID}},
	} {
		if _, err := f.DB.Write.ExecContext(context.Background(), q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
}

// liveAllowed reports whether a profile of the fixture has the right «Live-TV» (grantLive).
func liveAllowed(f *vistest.Fixture, p model.Profile) bool {
	return p.ID == f.P18.ID || p.ID == f.PG18.ID || p.ID == f.PA2.ID
}

// seedLive creates the fixture source through the catalogue, imports its list, disables the
// third channel, stores the logos of channels 1 and 3 and checks the ids of the constants.
func seedLive(t testing.TB, f *vistest.Fixture, l *liveServices) {
	t.Helper()
	ctx := context.Background()
	str := func(s string) *string { return &s }
	yes := true
	src, err := l.cat.CreateSource(ctx, model.LiveSourceWrite{Kind: str("m3u_url"), Name: str("Fiktivquelle"), URL: str(liveFixtureURL),
		Username: str("nutzer-" + liveFixtureSecret), Password: str(liveFixtureSecret), TakeNumbers: &yes, TakeGroups: &yes,
		Headers: &[]model.LiveSourceHeader{{Name: "X-Fake", Value: str(liveFixtureSecret)}}})
	if err != nil {
		t.Fatal(err)
	}
	imp, err := l.cat.RunImport(ctx, src.ID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if src.ID != liveSource || imp != liveImport {
		t.Fatalf("live fixture: source %d, import %d; want %d, %d", src.ID, imp, liveSource, liveImport)
	}
	page, err := l.cat.AdminChannels(ctx, model.AdminLiveChannelQuery{})
	if err != nil {
		t.Fatal(err)
	}
	names := map[int64]string{}
	for _, c := range page.Items {
		names[c.ID] = c.Name
	}
	if names[liveChannel1] != "Fiktiv Eins" || names[liveChannel2] != "Fiktiv Zwei" || names[liveHidden] != "Fiktiv Aus" {
		t.Fatalf("live fixture channels %v", names)
	}
	off := false
	if _, err := l.cat.UpdateChannel(ctx, liveHidden, model.LiveChannelUpdate{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{liveChannel1, liveHidden} {
		hash := fmt.Sprintf("%016x", 0xa0+id)
		if _, err := f.DB.Write.ExecContext(ctx, `UPDATE live_channels SET logo_state = 'ok', logo_hash = ? WHERE id = ?`, hash, id); err != nil {
			t.Fatal(err)
		}
		for _, w := range catalog.LogoSizes {
			p, err := l.cat.LogoFile(id, hash, w)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, liveFixtureLogo, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	streams, err := l.cat.AdminChannel(ctx, liveChannel1)
	if err != nil {
		t.Fatal(err)
	}
	if len(streams.Streams) != 1 || streams.Streams[0].ID != liveStream {
		t.Fatalf("live fixture streams %+v", streams.Streams)
	}
	groups, err := l.cat.Groups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 || groups[0].ID != liveGroupNews || groups[0].Name != "Nachrichten" || groups[1].ID != liveGroupSport ||
		groups[1].Name != "Sport" {
		t.Fatalf("live fixture groups %+v", groups)
	}
}

// liveAdminTimeshift and liveAdminStorage hand the services of stage 4 to live.AdminOptions as a true
// nil without them, never a typed nil.
func liveAdminTimeshift(p *timeshift.Pool) live.AdminTimeshift {
	if p == nil {
		return nil
	}
	return p
}

func liveAdminStorage(m *storage.Manager) live.AdminStorage {
	if m == nil {
		return nil
	}
	return m
}
