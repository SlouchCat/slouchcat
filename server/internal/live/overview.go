package live

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The administration of live TV as one service (api.LiveAdminService, concept 28 stage 1a): the
// catalogue (sources, imports, channels, settings), the stream management (receivers, diagnosis,
// log) and what neither has alone, the overview of LA-01, the tile of the dashboard (LA-20) and
// the live sessions in the stream overview (LA-26, stopStream with kind live). No value carries an
// address, a user, a password or a header value of a source (T-28).

// Catalog is the catalogue under its own name, so Admin can embed it next to the stream
// management (both packages name their type Service).
type Catalog = catalog.Service

// Admin is api.LiveAdminService. The zero value is not usable; NewAdmin.
type Admin struct {
	*Catalog
	*Service
	sess        *Sessions
	read        *liveq.Queries
	epg         AdminEPG
	paused      func(ctx context.Context) (bool, error)
	containment model.LiveContainment
	share       func(pct int) error
	now         func() time.Time
	network     string
	timeshift   AdminTimeshift
	storage     AdminStorage
	// Stage 5: the recordings, their writers, the location «Aufnahmen» and the zone of the server.
	recordings AdminRecordings
	recorder   AdminRecorder
	recStorage AdminStorage
	timeZone   string
	budgetMu   sync.Mutex
	budgetLow  time.Time // since when the byte budget holds not even the least parts; zero = it does
}

// AdminOptions configure NewAdmin.
type AdminOptions struct {
	Catalog  *catalog.Service
	Streams  *Service
	Sessions *Sessions
	DB       *store.DB
	// Containment is the result of contain.Check at the start (T-27).
	Containment model.LiveContainment
	// Share applies the setting «Anteil für Live-Umwandlung» to the transcode budget
	// (transcode.Manager.SetLiveShare); nil without a transcode manager.
	Share func(pct int) error
	Now   func() time.Time
	// Network is the network mode of the container (SLOUCHCAT_LIVE_NETWORK): NetworkBridge,
	// NetworkHost or NetworkOwn; empty is NetworkBridge.
	Network string
	// EPG is the programme data of stage 2 (package live/epg); nil without them.
	EPG AdminEPG
	// RemindersPaused reports whether the job type livetv.reminder.fire is paused (the warning
	// reminders_paused of LA-01); nil reports nothing.
	RemindersPaused func(ctx context.Context) (bool, error)
	// Timeshift are the session buffers of stage 4 (timeshift.Pool) and Storage the location
	// «Timeshift» (storage.Manager); nil without stage 4, then the overview reports neither.
	Timeshift AdminTimeshift
	Storage   AdminStorage
	// Stage 5 (contract 1.52.0): Recordings is the planner (dvr.Service), which takes changed
	// recording settings at once; Recorder the writers (dvr.Recorder), whose write queues the
	// overview sums; RecordingStorage the location «Aufnahmen» (storage.Recordings); TimeZone the
	// IANA name of the zone the server plans in (LiveRecordingConfig.serverTimeZone). nil or empty
	// without stage 5: the overview then reports no recording part.
	Recordings       AdminRecordings
	Recorder         AdminRecorder
	RecordingStorage AdminStorage
	TimeZone         string
}

// AdminRecordings is the part of the recordings the administration needs (dvr.Service): a change of
// the recording settings reaches the planner at once (LA-14), and the account list shows the use of
// every account (LA-22).
type AdminRecordings interface {
	ConfigChanged(ctx context.Context) error
	AccountRecordings(ctx context.Context) (map[int64]model.AccountLiveRecordings, error)
}

// AdminRecordingMeter is what the location «Aufnahmen» (storage.Recordings) may also report for the
// StorageMeter of LA-01 (15 3.1 point 7): the bytes of its recordings and its limit, else the size of
// its volume; known is false without a location or while it does not answer.
type AdminRecordingMeter interface {
	Meter(ctx context.Context) (used, limit int64, known bool)
}

// AdminRecorder is the part of the writers of the recordings the overview needs (dvr.Recorder): the
// bytes in their write queues.
type AdminRecorder interface {
	Backlog() int64
}

// AdminTimeshift is the part of the session buffers the administration needs (timeshift.Pool): the
// settings of LA-15, which act at once, and the sums of LA-01.
type AdminTimeshift interface {
	SetSettings(maxMinutes int, capBytes int64)
	Stats() timeshift.Stats
}

// AdminStorage is the health of the location «Timeshift» (storage.Manager, timeshift.Space). It
// reads no file system, so a share that hangs holds up no overview.
type AdminStorage interface {
	Health() (health string, since time.Time)
}

// AdminEPG is the part of the EPG sources the administration needs (epg.Service): the sources
// for the overview of LA-01, and a new read of every source after a change of the guide window.
type AdminEPG interface {
	EPGSources(ctx context.Context) ([]model.LiveEPGSource, error)
	// Reimport reads the cached file of every enabled source again (epgSourceID 0).
	Reimport(ctx context.Context, epgSourceID int64) error
}

// Network modes of LiveOverview.network (stage H, A-5).
const (
	NetworkBridge = "bridge"
	NetworkHost   = "host"
	NetworkOwn    = "own"
)

// NewAdmin returns the administration of live TV.
func NewAdmin(o AdminOptions) *Admin {
	a := &Admin{Catalog: o.Catalog, Service: o.Streams, sess: o.Sessions, containment: o.Containment, share: o.Share, now: o.Now,
		network: o.Network, epg: o.EPG, paused: o.RemindersPaused, timeshift: o.Timeshift, storage: o.Storage,
		recordings: o.Recordings, recorder: o.Recorder, recStorage: o.RecordingStorage, timeZone: o.TimeZone}
	if a.network == "" {
		a.network = NetworkBridge
	}
	if o.DB != nil {
		a.read = liveq.New(o.DB.Read)
	}
	if a.now == nil {
		a.now = time.Now
	}
	return a
}

// Config returns the settings with the time zone of the server in the recording section.
func (a *Admin) Config(ctx context.Context) (model.LiveConfig, error) {
	c, err := a.Catalog.Config(ctx)
	if err != nil {
		return c, err
	}
	a.withZone(&c)
	return c, nil
}

// withZone sets the time zone of the server in the recording section (read only, LA-14).
func (a *Admin) withZone(c *model.LiveConfig) {
	if c.Recordings != nil {
		c.Recordings.ServerTimeZone = a.timeZone
	}
}

// AccountRecordings answers the use of every account in the location «Aufnahmen» for the account
// list (admin.ListAccounts, LA-22): own quota, bytes, number, above the quota; nil without stage 5.
func (a *Admin) AccountRecordings(ctx context.Context) (map[int64]model.AccountLiveRecordings, error) {
	if a.recordings == nil {
		return nil, nil
	}
	return a.recordings.AccountRecordings(ctx)
}

// ApplyShare hands the stored transcode share to the budget (at the start).
func (a *Admin) ApplyShare(ctx context.Context) error {
	if a.share == nil {
		return nil
	}
	cfg, err := a.Config(ctx)
	if err != nil {
		return err
	}
	return a.share(cfg.TranscodeSharePct)
}

// ApplyTimeshift hands the stored longest time shift and cap to the session buffers (at the start).
func (a *Admin) ApplyTimeshift(ctx context.Context) error {
	if a.timeshift == nil {
		return nil
	}
	cfg, err := a.Config(ctx)
	if err != nil {
		return err
	}
	a.timeshift.SetSettings(cfg.TimeshiftMaxMinutes, cfg.TimeshiftCapBytes)
	return nil
}

// UpdateConfig changes the settings and applies the transcode share at once. A change of the
// guide window (days ahead, hours back) reads every EPG source again (09 2.3: the cached file,
// the source is not asked). A change of the longest time shift or of the cap acts on the running
// session buffers at once (AK-L-154, 10 3.3): SetSettings returns without waiting for the disk. A
// change of the recording settings reaches the planner at once (stage 5, LA-14): the warm-up of the
// appointments follows; their pre- and post-roll stay as stored.
func (a *Admin) UpdateConfig(ctx context.Context, u model.LiveConfigUpdate) (model.LiveConfig, error) {
	window := a.epg != nil && (u.EPGDays != nil || u.EPGLookbackHours != nil)
	var before model.LiveConfig
	if window {
		var err error
		if before, err = a.Config(ctx); err != nil {
			return model.LiveConfig{}, err
		}
	}
	cfg, err := a.Catalog.UpdateConfig(ctx, u)
	if err != nil {
		return cfg, err
	}
	a.withZone(&cfg)
	if a.timeshift != nil && (u.TimeshiftMaxMinutes != nil || u.TimeshiftCapBytes != nil) {
		a.timeshift.SetSettings(cfg.TimeshiftMaxMinutes, cfg.TimeshiftCapBytes)
	}
	if a.recordings != nil && u.Recordings != nil {
		if err := a.recordings.ConfigChanged(ctx); err != nil {
			return model.LiveConfig{}, fmt.Errorf("apply live recording settings: %w", err)
		}
	}
	if window && (cfg.EPGDays != before.EPGDays || cfg.EPGLookbackHours != before.EPGLookbackHours) {
		if err := a.epg.Reimport(ctx, 0); err != nil {
			return model.LiveConfig{}, fmt.Errorf("read the epg sources again: %w", err)
		}
	}
	if a.share == nil || u.TranscodeSharePct == nil {
		return cfg, nil
	}
	if err := a.share(cfg.TranscodeSharePct); err != nil {
		return model.LiveConfig{}, fmt.Errorf("apply live transcode share: %w", err)
	}
	return cfg, nil
}

// maxAttention is the most entries of «Braucht Aufmerksamkeit» besides cutAttention.
const maxAttention = 50

// attentionNotPermitted is the kind of the entry of a source that needs «Ziele im Heimnetz».
const attentionNotPermitted = "source_not_permitted"

// cutAttention keeps the newest entries of a sorted list, at most maxAttention, and every source that
// needs «Ziele im Heimnetz»: its channels wait for the administrator until he acts, however old the
// entry is (S-11). Only more than maxAttention such sources make the list longer.
func cutAttention(list []model.LiveAttention) []model.LiveAttention {
	room := maxAttention
	for _, a := range list {
		if a.Kind == attentionNotPermitted {
			room--
		}
	}
	out := make([]model.LiveAttention, 0, min(len(list), maxAttention))
	for _, a := range list {
		switch {
		case a.Kind == attentionNotPermitted:
		case room <= 0:
			continue
		default:
			room--
		}
		out = append(out, a)
	}
	return out
}

// Overview implements api.LiveAdminService (getLiveOverview, LA-01).
func (a *Admin) Overview(ctx context.Context) (model.LiveOverview, error) {
	sources, err := a.Sources(ctx)
	if err != nil {
		return model.LiveOverview{}, err
	}
	out := model.LiveOverview{Sources: len(sources), HasSource: len(sources) > 0, Containment: a.containment,
		Attention: []model.LiveAttention{}}
	if a.read != nil {
		c, err := a.read.CountLiveChannelsOverview(ctx)
		if err != nil {
			return model.LiveOverview{}, fmt.Errorf("count live channels: %w", err)
		}
		out.Channels, out.ActiveChannels, out.HasChannels = int(c.Channels), int(c.Active), c.Channels > 0
		n, err := a.read.CountLiveAccountsEnabled(ctx)
		if err != nil {
			return model.LiveOverview{}, fmt.Errorf("count live accounts: %w", err)
		}
		out.AccountsEnabled = int(n)
		if n, err = a.read.CountAllLiveNetTargets(ctx); err != nil {
			return model.LiveOverview{}, fmt.Errorf("count live net targets: %w", err)
		}
		out.LocalTargets = int(n)
	}
	if a.read != nil && a.Catalog != nil {
		rows, err := a.NotPermitted(ctx)
		if err != nil {
			return model.LiveOverview{}, err
		}
		channels := map[int64]bool{} // each once, also with several blocked sources
		for _, r := range rows {
			channels[r.ChannelID] = true
		}
		blocked := len(channels)
		out.NotPermitted = &blocked
	}
	if a.Catalog != nil {
		// The suggestions are computed per request (07 7.4); the overview takes the number the
		// catalogue keeps until its next write.
		n, err := a.DuplicateCount(ctx)
		if err != nil {
			return model.LiveOverview{}, err
		}
		out.Duplicates = &n
	}
	for _, src := range sources {
		if len(src.LocalTargets) > 0 {
			out.LocalTargetSources++
		}
	}
	ingests, err := a.Ingests(ctx, model.LiveIngestQuery{})
	if err != nil {
		return model.LiveOverview{}, err
	}
	now := a.Service.now() // the clock of the deferrals
	for _, in := range ingests {
		switch {
		case in.State == StateDisturbed:
			out.Disturbed++
			out.Attention = append(out.Attention, model.LiveAttention{Kind: "channel_disturbed", ChannelID: in.ChannelID,
				ChannelName: in.ChannelName, SourceName: in.SourceName, Code: in.Error, Since: in.Since})
		case in.State == StateDeferred && in.Deferred != nil && now.Sub(in.Deferred.Since) >= a.deferAttention():
			out.Attention = append(out.Attention, model.LiveAttention{Kind: "channel_deferred", ChannelID: in.ChannelID,
				ChannelName: in.ChannelName, Code: in.Deferred.Cause, Since: in.Deferred.Since})
		}
	}
	a.receptionOverview(&out)
	for _, src := range sources {
		since := src.LastImportAt
		if since.IsZero() {
			since = a.now()
		}
		if src.ImportState == "failed" {
			out.Attention = append(out.Attention, model.LiveAttention{Kind: "source_import_failed", SourceID: src.ID,
				SourceName: src.Name, Code: src.ImportError, Since: since})
		}
		if src.AccessState == "check" {
			out.Attention = append(out.Attention, model.LiveAttention{Kind: "source_access_check", SourceID: src.ID,
				SourceName: src.Name, Since: since})
		}
		if src.ImportState == "held" {
			// Stage 1b (07 7.3 step 3): the last list was held back and waits for «Liste trotzdem
			// so übernehmen» (applyHeldLiveSourceImport).
			out.Attention = append(out.Attention, model.LiveAttention{Kind: "source_held", SourceID: src.ID,
				SourceName: src.Name, Since: since})
		}
		if n := src.NotPermitted; src.NotPermittedAttention() {
			// At least half of the visible channels the source still delivers are not_permitted for
			// the viewers and wait for «Ziele im Heimnetz» of this source: a missing
			// confirmation, not an outage. From the database at every read, so it shows right after
			// the import and goes right after the confirmation.
			out.Attention = append(out.Attention, model.LiveAttention{Kind: attentionNotPermitted, SourceID: src.ID,
				SourceName: src.Name, Count: &n, Since: since})
		}
		if src.HostMismatch {
			out.Attention = append(out.Attention, model.LiveAttention{Kind: "source_host_mismatch", SourceID: src.ID,
				SourceName: src.Name, Since: since})
		}
	}
	if err := a.epgOverview(ctx, &out); err != nil {
		return model.LiveOverview{}, err
	}
	a.timeshiftOverview(&out)
	if err := a.recordingOverview(ctx, &out); err != nil {
		return model.LiveOverview{}, err
	}
	noPackets := a.NoPackets()
	out.Attention = append(out.Attention, noPackets...)
	out.Network = a.networkState(len(noPackets) > 0)
	slices.SortStableFunc(out.Attention, func(x, y model.LiveAttention) int { return y.Since.Compare(x.Since) })
	out.Attention = cutAttention(out.Attention)
	viewers, transcodes := a.viewers()
	out.Viewers, out.Transcodes = viewers, &transcodes
	a.mu.Lock()
	_, ring := a.usageLocked()
	a.mu.Unlock()
	out.RingBytes = &ring
	if rss, ok := residentBytes(); ok {
		out.RAMBytes = &rss
	}
	return out, nil
}

// receptionOverview adds the receivers and the reception of stage 3 to the overview (LA-01,
// contract 1.50.0): ingests counts the receivers (a deferred channel has none), precautionIngests
// those held only for preload, «automatisch» or a check, and deferredPermanent the deferred
// permanent and scheduled channels with overHalf: the channels the strategies want received
// durably are more than half of the cap of receivers (04 8.2, 15 LA-01). Without the reception
// (no database) the card is left out.
func (a *Admin) receptionOverview(out *model.LiveOverview) {
	a.mu.Lock()
	defer a.mu.Unlock()
	precaution := 0
	for _, st := range a.streams {
		if st.ending {
			continue
		}
		out.Ingests++
		if st.precautionOnlyLocked() {
			precaution++
		}
	}
	out.PrecautionIngests = &precaution
	a.preloadOverview(out)
	r := a.rcp
	if r == nil {
		return
	}
	card := &model.LiveDeferredPermanent{}
	for ch, d := range r.deferred {
		if !d.resuming && a.streams[ch] == nil {
			card.Count++
		}
	}
	durable := 0
	for _, kind := range r.want {
		if kind.durable() {
			durable++
		}
	}
	card.OverHalf = a.limits.maxIngests > 0 && 2*durable > a.limits.maxIngests
	out.DeferredPermanent = card
}

// timeshiftOverview adds the session buffers of stage 4 to the overview (LA-01, contract 1.51.0):
// the bytes on the location in use, which the cap counts, the running buffers and the health of the
// location «Timeshift»; a location that is not ready is storage_problem in «Braucht Aufmerksamkeit»
// with its health as code (the report to the administrators goes through notify,
// LiveStorageProblem). Sums only: no buffer per profile or channel (12, 15 4).
func (a *Admin) timeshiftOverview(out *model.LiveOverview) {
	if a.timeshift != nil {
		st := a.timeshift.Stats()
		out.TimeshiftBytes, out.TimeshiftBuffers = &st.PlaceBytes, &st.Buffers
	}
	if a.storage == nil {
		return
	}
	health, since := a.storage.Health()
	out.TimeshiftStorage = health
	if health != "" && health != model.LiveStorageReady {
		out.Attention = append(out.Attention, model.LiveAttention{Kind: "storage_problem", Code: health, Since: since})
	}
}

// Attention of the recordings (contract 1.52.0): the kind of a location that is not ready and its
// code while none is chosen (Z-3), and the hint «Byte-Budget knapp: Aufnahmen ohne Reserve».
const (
	attentionStorage         = "storage_problem"
	attentionNotSetUp        = "not_set_up"
	attentionBudgetLow       = "recording_budget_low"
	recordingsScheduleWindow = 24 * time.Hour // «geplant (nächste 24 h)», 15 LA-01
)

// recordingOverview adds the recordings of stage 5 to the overview (LA-01, contract 1.52.0): the
// running recordings and the appointments of the next 24 hours as numbers, the bytes in the write
// queues, the health of the location «Aufnahmen» and the attention entries storage_problem with
// role recordings (not_set_up while none is chosen, Z-3: nothing is recorded until then) and
// recording_budget_low. Numbers only: no title, account, profile or channel (DR-17, 15 4).
func (a *Admin) recordingOverview(ctx context.Context, out *model.LiveOverview) error {
	if a.read != nil {
		c, err := a.read.CountLiveRecordingsOverview(ctx, a.now().Add(recordingsScheduleWindow).UnixMilli())
		if err != nil {
			return fmt.Errorf("count live recordings: %w", err)
		}
		out.Recordings = &model.LiveOverviewRecordings{Running: int(c.Running), Scheduled: int(c.Scheduled)}
	}
	if a.recorder != nil {
		b := a.recorder.Backlog()
		out.RecordingBytes = &b
	}
	if a.recStorage != nil && a.read != nil {
		_, err := a.read.GetLiveStorageActive(ctx, model.LiveStorageRoleRecordings)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			out.Attention = append(out.Attention, model.LiveAttention{Kind: attentionStorage, Role: model.LiveStorageRoleRecordings,
				Code: attentionNotSetUp, Since: a.now()})
		case err != nil:
			return fmt.Errorf("get live storage recordings: %w", err)
		default:
			health, since := a.recStorage.Health()
			if since.IsZero() {
				since = a.now()
			}
			out.RecordingStorage = health
			if m, ok := a.recStorage.(AdminRecordingMeter); ok {
				if used, limit, known := m.Meter(ctx); known {
					out.RecordingStorageBytes, out.RecordingStorageLimitBytes = &used, &limit
				}
			}
			if health != "" && health != model.LiveStorageReady {
				out.Attention = append(out.Attention, model.LiveAttention{Kind: attentionStorage, Role: model.LiveStorageRoleRecordings,
					Code: health, Since: since})
			}
		}
	}
	if since := a.budgetLowSince(); !since.IsZero() {
		out.Attention = append(out.Attention, model.LiveAttention{Kind: attentionBudgetLow, Since: since})
	}
	return nil
}

// budgetLowSince is since when the byte budget holds not even the least parts of the running
// recordings (13 8.2, 04 8.1), zero while it does: the first overview that sees it keeps the time
// until one sees it no more.
func (a *Admin) budgetLowSince() time.Time {
	low := a.Service != nil && a.RecordingBudgetLow()
	a.budgetMu.Lock()
	defer a.budgetMu.Unlock()
	switch {
	case !low:
		a.budgetLow = time.Time{}
	case a.budgetLow.IsZero():
		a.budgetLow = a.now()
	}
	return a.budgetLow
}

// deferAttention is how long a channel is deferred before «Braucht Aufmerksamkeit» names it: the
// time after which the administrator gets a report (10 min, E-28-32 (A)).
func (a *Admin) deferAttention() time.Duration {
	if a.rcp != nil {
		return a.rcp.k.alertAfter
	}
	return defaultRcpKnobs().alertAfter
}

// epgOverview adds the programme data of stage 2 to the overview (LA-01, contract 1.49.0): the
// number of EPG sources and of enabled channels without programme data, the card
// «Programmdaten», and the warnings epg_import_failed, epg_held (the last run of a source),
// channels_without_epg (only while an EPG source exists) and reminders_paused. The fixed targets
// of the EPG sources are part of localTargets and localTargetSources («Ziele im Heimnetz» of all
// sources).
func (a *Admin) epgOverview(ctx context.Context, out *model.LiveOverview) error {
	if a.epg == nil {
		return nil
	}
	sources, err := a.epg.EPGSources(ctx)
	if err != nil {
		return err
	}
	n := len(sources)
	out.EPGSources, out.HasEPG = &n, n > 0
	card := &model.LiveOverviewEPG{Sources: n}
	for _, src := range sources {
		if src.LastSuccessAt.After(card.AsOf) {
			card.AsOf = src.LastSuccessAt
		}
		if src.Until.After(card.Until) {
			card.Until = src.Until
		}
		// localTargets counts the fixed targets of the EPG sources too (CountAllLiveNetTargets,
		// stage 2 P9), so the sources with one count them as well.
		if len(src.LocalTargets) > 0 {
			out.LocalTargetSources++
		}
		kind := ""
		switch src.State {
		case "failed":
			kind = "epg_import_failed"
		case "held":
			kind = "epg_held"
		}
		if kind == "" {
			continue
		}
		card.Warnings++
		since := src.LastAttemptAt
		if since.IsZero() {
			since = a.now()
		}
		out.Attention = append(out.Attention, model.LiveAttention{Kind: kind, EPGSourceID: src.ID, EPGSourceName: src.Name,
			Code: src.StateReason, Since: since})
	}
	if n > 0 {
		out.EPG = card
	}
	if a.read != nil {
		c, err := a.read.CountLiveChannelsWithoutEPG(ctx)
		if err != nil {
			return fmt.Errorf("count live channels without epg: %w", err)
		}
		without := int(c)
		out.ChannelsWithoutEPG = &without
		if n > 0 && without > 0 {
			out.Attention = append(out.Attention, model.LiveAttention{Kind: "channels_without_epg", Count: &without, Since: a.now()})
		}
	}
	if a.paused != nil {
		paused, err := a.paused(ctx)
		if err != nil {
			return fmt.Errorf("live reminders paused: %w", err)
		}
		if paused {
			out.Attention = append(out.Attention, model.LiveAttention{Kind: "reminders_paused", Since: a.now()})
		}
	}
	return nil
}

// Most interfaces and addresses of LiveOverview.network (contract maxItems).
const (
	maxNetInterfaces = 64
	maxNetAddresses  = 32
)

// networkState is LiveOverview.network: the network mode, the interfaces a source may listen on
// with their addresses and the flag MULTICAST, and whether a multicast channel received nothing.
func (a *Admin) networkState(noPackets bool) *model.LiveNetwork {
	n := &model.LiveNetwork{Mode: a.network, Interfaces: []model.LiveNetInterface{}, MulticastSuspectMissing: noPackets}
	if a.Catalog == nil {
		return n
	}
	ifs, err := a.ListenInterfaces()
	if err != nil {
		return n
	}
	for _, i := range ifs {
		if len(n.Interfaces) == maxNetInterfaces {
			break
		}
		ni := model.LiveNetInterface{Name: i.Name, Addresses: []string{}, Multicast: i.Multicast}
		for _, p := range i.Prefixes {
			if len(ni.Addresses) == maxNetAddresses {
				break
			}
			ni.Addresses = append(ni.Addresses, p.Addr().String())
		}
		n.Interfaces = append(n.Interfaces, ni)
	}
	return n
}

// viewers counts the open live sessions and those of them that transcode.
func (a *Admin) viewers() (viewers, transcodes int) {
	if a.sess == nil {
		return 0, 0
	}
	for _, s := range a.sess.ActiveSessions() {
		viewers++
		if s.Path != "" && s.Path != PathOriginal {
			transcodes++
		}
	}
	return viewers, transcodes
}

// DashboardLive returns the live tile of the dashboard (LA-20); nil while no source exists.
func (a *Admin) DashboardLive(ctx context.Context) (*model.DashboardLive, error) {
	sources, err := a.Sources(ctx)
	if err != nil {
		return nil, err
	}
	if len(sources) == 0 {
		return nil, nil
	}
	ingests, err := a.Ingests(ctx, model.LiveIngestQuery{})
	if err != nil {
		return nil, err
	}
	d := &model.DashboardLive{Containment: a.containment}
	a.mu.Lock()
	for _, st := range a.streams {
		if !st.ending {
			d.Ingests++ // a deferred channel (stage 3) has no receiver
		}
	}
	a.mu.Unlock()
	for _, in := range ingests {
		if in.State == StateDisturbed && in.Viewers > 0 {
			d.Disturbed++
		}
	}
	d.Viewers, _ = a.viewers()
	if a.read != nil { // stage 5: the running recordings as a number (LA-20)
		c, err := a.read.CountLiveRecordingsOverview(ctx, a.now().UnixMilli())
		if err != nil {
			return nil, fmt.Errorf("count live recordings: %w", err)
		}
		n := int(c.Running)
		d.Recordings = &n
	}
	return d, nil
}

// LiveStreams returns the open live sessions for the stream overview (listStreams, kind live):
// no title, the session id as item and media file, the channel name as title, source feed. The
// playback of a recording (stage 5, LA-21 «Private Aufnahme») is kind live_recording with account,
// profile, device and the coarse technique only (direct or transcode): no title, no channel, no
// parameters of the source (SM-45, RT-19).
func (a *Admin) LiveStreams(context.Context) ([]model.AdminStream, error) {
	if a.sess == nil {
		return []model.AdminStream{}, nil
	}
	list := a.sess.ActiveSessions()
	out := make([]model.AdminStream, 0, len(list))
	for _, s := range list {
		mode := "direct"
		if s.Path != "" && s.Path != PathOriginal {
			mode = "transcode"
		}
		last := s.Started
		for _, t := range []time.Time{s.LastSegment, s.Heartbeat} {
			if t.After(last) {
				last = t
			}
		}
		st := model.AdminStream{ID: s.ID, AccountEmail: s.AccountEmail, ProfileName: s.ProfileName, ItemID: s.ID, MediaFileID: s.ID,
			ItemTitle: s.ChannelName, Mode: mode, StartedAt: s.Started, LastActivityAt: last, Kind: model.StreamKindLive,
			Source: model.StreamSourceFeed}
		if s.DeviceID != "" {
			st.Device = &model.DeviceRef{ID: s.DeviceID, Name: s.DeviceName}
		}
		if s.Recording {
			st.Kind, st.ItemTitle = model.StreamKindLiveRecording, ""
			out = append(out, st)
			continue
		}
		if s.ChannelID != 0 {
			st.LiveChannel = &model.AdminStreamChannel{ID: s.ChannelID, Name: s.ChannelName, Number: s.ChannelNumber}
		}
		out = append(out, st)
	}
	return out, nil
}

// StopLiveStream ends a live session for the administration (stopStream); model.ErrNotFound
// for an id that is no open live session.
func (a *Admin) StopLiveStream(ctx context.Context, id string) error {
	if a.sess == nil {
		return model.ErrNotFound
	}
	return a.sess.StopSession(ctx, id)
}

// residentBytes reads the resident memory of the server process (Linux); false elsewhere.
func residentBytes() (int64, bool) {
	b, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		return 0, false
	}
	f := bytes.Fields(b)
	if len(f) < 2 {
		return 0, false
	}
	pages, err := strconv.ParseInt(string(f[1]), 10, 64)
	if err != nil {
		return 0, false
	}
	return pages * int64(os.Getpagesize()), true
}
