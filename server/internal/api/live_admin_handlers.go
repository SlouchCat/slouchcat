package api

import (
	"context"
	"net/http"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Live TV JSON operations of the administration (concept 28 stage 1a, contract 1.46.0,
// x-visibility admin): overview, receivers, diagnosis, log, sources and imports, channels and
// settings, through Options.LiveAdmin (nil answers 501). No response names an address, a user, a
// password or a header value of a source (T-28); the service returns none.

// Page bounds of the administration lists (contract listLiveEvents, listLiveSourceImportItems,
// listAdminLiveChannels).
const (
	defaultLiveAdminPage = 100
	maxLiveAdminPage     = 500
)

// liveAdmin answers model.ErrNotImplemented on a server without the live administration (501).
func (s *server) liveAdmin() error {
	if s.opts.LiveAdmin == nil {
		return model.ErrNotImplemented
	}
	return nil
}

func toLiveContainment(c model.LiveContainment) gen.LiveContainmentState {
	if c.Available {
		return gen.LiveContainmentState{State: gen.LiveContainmentStateStateAvailable}
	}
	consequence := gen.LiveContainmentStateConsequence("original_only")
	return gen.LiveContainmentState{State: gen.LiveContainmentStateStateUnavailable, Reason: optString(c.Reason), Consequence: &consequence}
}

func toLiveOverview(o model.LiveOverview) gen.LiveOverview {
	out := gen.LiveOverview{Attention: make([]gen.LiveAttention, 0, len(o.Attention)), Containment: toLiveContainment(o.Containment)}
	out.Counts.Sources, out.Counts.Channels, out.Counts.ActiveChannels = o.Sources, o.Channels, o.ActiveChannels
	out.Counts.Ingests, out.Counts.Viewers, out.Counts.Disturbed, out.Counts.Transcodes = o.Ingests, o.Viewers, o.Disturbed, o.Transcodes
	out.Setup.HasSource, out.Setup.HasChannels, out.Setup.AccountsEnabled = o.HasSource, o.HasChannels, o.AccountsEnabled
	out.Counts.LocalTargets, out.Counts.LocalTargetSources = &o.LocalTargets, &o.LocalTargetSources
	out.Counts.Duplicates = o.Duplicates
	out.Network = toLiveNetwork(o.Network)
	out.Counts.EpgSources, out.Counts.ChannelsWithoutEpg, out.Setup.HasEpg = o.EPGSources, o.ChannelsWithoutEPG, &o.HasEPG
	if e := o.EPG; e != nil {
		out.Epg = &gen.LiveOverviewEpg{AsOf: optMs(e.AsOf), Until: optMs(e.Until), Sources: e.Sources, Warnings: e.Warnings}
	}
	for _, a := range o.Attention {
		out.Attention = append(out.Attention, gen.LiveAttention{Kind: a.Kind, ChannelId: optInt64(a.ChannelID),
			ChannelName: optString(a.ChannelName), SourceId: optInt64(a.SourceID), SourceName: optString(a.SourceName),
			Code: optString(a.Code), Since: a.Since.UnixMilli(), EpgSourceId: optInt64(a.EPGSourceID),
			EpgSourceName: optString(a.EPGSourceName), Count: a.Count, Role: toLiveStorageRoleOpt(a.Role)})
	}
	if o.CPUPct != nil || o.GPUPct != nil || o.RAMBytes != nil || o.RingBytes != nil {
		out.Resources = &gen.LiveResources{CpuPct: o.CPUPct, GpuPct: o.GPUPct, RamBytes: o.RAMBytes, RingBytes: o.RingBytes}
	}
	out.Counts.PrecautionIngests, out.Counts.ChannelsNotPermitted = o.PrecautionIngests, o.NotPermitted
	out.Counts.PreloadsSkippedForRoom = o.PreloadsSkippedForRoom
	if d := o.DeferredPermanent; d != nil {
		out.DeferredPermanent = &gen.LiveDeferredPermanent{Count: d.Count, OverHalf: d.OverHalf}
	}
	toLiveOverviewTimeshift(o, &out)
	toLiveOverviewRecordings(o, &out)
	return out
}

func toLiveStreamParams(p *model.LiveStreamParams) *gen.LiveStreamParams {
	if p == nil {
		return nil
	}
	out := &gen.LiveStreamParams{BitrateKbps: optPositive(p.BitrateKbps), Subtitles: optStrings(p.Subtitles)}
	if p.VideoCodec != "" || p.Width > 0 {
		v := gen.LiveVideoParams{Codec: optString(p.VideoCodec), Width: optPositive(p.Width), Height: optPositive(p.Height),
			Interlaced: optTrue(p.Interlaced)}
		if p.FPS > 0 {
			fps := float32(p.FPS)
			v.Fps = &fps
		}
		out.Video = &v
	}
	if len(p.Audio) > 0 {
		audio := make([]gen.LiveAudioParams, 0, len(p.Audio))
		for _, a := range p.Audio {
			audio = append(audio, gen.LiveAudioParams{Codec: optString(a.Codec), Channels: optPositive(a.Channels), Language: optString(a.Language)})
		}
		out.Audio = &audio
	}
	if p.SegmentSeconds > 0 {
		seg := float32(p.SegmentSeconds)
		out.SegmentSeconds = &seg
	}
	return out
}

func toLiveIngest(in model.LiveIngest) gen.LiveIngest {
	out := gen.LiveIngest{ChannelId: in.ChannelID, ChannelName: optString(in.ChannelName), Number: optPositive(in.Number),
		State: gen.LiveIngestState(in.State), Reasons: make([]gen.LiveHoldReason, 0, len(in.Reasons)), Since: in.Since.UnixMilli(),
		Viewers: in.Viewers, Params: toLiveStreamParams(in.Params), Error: optString(in.Error)}
	for _, r := range in.Reasons {
		out.Reasons = append(out.Reasons, gen.LiveHoldReason(r))
	}
	if in.SourceName != "" || in.SourceSite != "" {
		out.Source = &gen.LiveIngestSource{SourceName: optString(in.SourceName), Rank: optPositive(in.SourceRank), Site: optString(in.SourceSite)}
	}
	if in.OfN > 0 {
		out.Attempt = &gen.LiveIngestAttempt{N: in.Attempt, Of: in.OfN}
	}
	if in.Direct > 0 || in.Transcoded > 0 || in.Hardware != "" {
		out.Transcodes = &gen.LiveIngestTranscodes{Direct: &in.Direct, Transcoded: &in.Transcoded, Hardware: optString(in.Hardware)}
	}
	if in.RingBytes > 0 {
		out.RingBytes = &in.RingBytes
	}
	out.Udp = toLiveUDPCounters(in.UDP)
	out.Deferred, out.ScheduleName = toLiveDeferral(in.Deferred), optString(in.ScheduleName)
	out.RecordingsActive, out.Recordings = toLiveIngestRecordings(in.Recordings)
	if len(in.ViewersDetail) > 0 {
		viewers := make([]gen.LiveIngestViewer, 0, len(in.ViewersDetail))
		for _, v := range in.ViewersDetail {
			gv := gen.LiveIngestViewer{AccountEmail: v.AccountEmail, ProfileName: v.ProfileName,
				DeviceName: optString(v.DeviceName), Mode: gen.LiveIngestViewerMode(v.Mode), Shifted: optTrue(v.Shifted)}
			if v.AudioOmitted != "" {
				a := gen.LiveIngestViewerAudioOmitted(v.AudioOmitted)
				gv.AudioOmitted = &a
			}
			viewers = append(viewers, gv)
		}
		out.ViewersDetail = &viewers
	}
	return out
}

func toLiveSourceRuntime(rt *model.LiveSourceRuntime) *gen.LiveSourceRuntime {
	if rt == nil {
		return nil
	}
	out := &gen.LiveSourceRuntime{}
	if rt.RestingPattern != "" {
		pattern := gen.LivePrecautionRestingPattern(rt.RestingPattern)
		out.PrecautionResting = &gen.LivePrecautionResting{Since: optMs(rt.RestingSince), Until: optMs(rt.RestingUntil), Pattern: &pattern}
	}
	if !rt.SingleSince.IsZero() {
		out.SingleStream = &gen.LiveSingleStream{Since: optMs(rt.SingleSince), Until: optMs(rt.SingleUntil)}
	}
	return out
}

func toLiveDiagnostics(d model.LiveDiagnostics) gen.LiveDiagnostics {
	out := gen.LiveDiagnostics{Now: make([]gen.LiveDisturbance, 0, len(d.Now)), Sources: make([]gen.LiveSourceDiagnosis, 0, len(d.Sources)),
		PerChannel: make([]gen.LiveChannelDiagnosis, 0, len(d.PerChannel))}
	for _, n := range d.Now {
		out.Now = append(out.Now, gen.LiveDisturbance{ChannelId: n.ChannelID, Name: n.Name, Kind: gen.LiveDisturbanceKind(n.Kind),
			Since: n.Since.UnixMilli(), NextAttempt: optMs(n.NextAttempt)})
	}
	for _, src := range d.Sources {
		out.Sources = append(out.Sources, gen.LiveSourceDiagnosis{SourceId: src.SourceID, Name: src.Name,
			AccessState: gen.LiveAccessState(src.AccessState), AccessRetryAt: optMs(src.AccessRetryAt), Runtime: toLiveSourceRuntime(src.Runtime),
			PreloadEnabled: &src.PreloadEnabled, Hint: toLiveSourceHint(src.Hint)})
	}
	if d.Deferred != nil {
		deferred := make([]gen.LiveDeferredChannel, 0, len(d.Deferred))
		for _, c := range d.Deferred {
			deferred = append(deferred, gen.LiveDeferredChannel{ChannelId: c.ChannelID, Name: c.Name, Cause: gen.LiveDeferralCause(c.Cause),
				Since: c.Since.UnixMilli(), Attempts: c.Attempts, NextAttempt: optMs(c.NextAttempt)})
		}
		out.Deferred = &deferred
	}
	for _, c := range d.PerChannel {
		out.PerChannel = append(out.PerChannel, gen.LiveChannelDiagnosis{ChannelId: c.ChannelID, Name: c.Name, Outages7d: c.Outages7d,
			Reconnects7d: c.Reconnects7, LastError: optString(c.LastError)})
	}
	out.Days7.Outages, out.Days7.Reconnects, out.Days7.Heat, out.Days7.Switches = d.Outages, d.Reconnects, d.Heat, d.Switches
	if out.Days7.Heat == nil {
		out.Days7.Heat = [][]int{}
	}
	return out
}

func toLiveSource(src model.LiveSource) gen.LiveSource {
	out := gen.LiveSource{Id: src.ID, Kind: gen.LiveSourceKind(src.Kind), Name: src.Name, Enabled: src.Enabled, Site: optString(src.Site),
		HasCredentials: src.HasCredentials, HeaderNames: strings0(src.HeaderNames), HasCustomUserAgent: optTrue(src.HasCustomUserAgent),
		Origins: strings0(src.Origins), NewChannelsEnabled: src.NewChannelsEnabled, TakeGroups: src.TakeGroups, TakeNumbers: src.TakeNumbers,
		ImportState: gen.LiveImportState(src.ImportState), ImportError: optString(src.ImportError), LastImportAt: optMs(src.LastImportAt),
		AccessState: gen.LiveAccessState(src.AccessState), AccessRetryAt: optMs(src.AccessRetryAt), HostMismatch: optTrue(src.HostMismatch),
		Runtime: toLiveSourceRuntime(src.Runtime), LocalTargets: toLiveNetTargets(src.LocalTargets),
		ListenInterface: optString(src.ListenInterface), LocalNotAllowed: toLiveLocalNotAllowed(src.LocalNotAllowed)}
	if src.Progress != nil {
		out.Progress = &gen.LiveProgress{Done: src.Progress.Done, Total: src.Progress.Total}
	}
	out.Running = toLiveRunning(src.RunningViewers, src.RunningRecordings, false)
	out.Counts.Channels, out.Counts.Active, out.Counts.Missing = src.Channels, src.Active, src.Missing
	out.Counts.Groups, out.Counts.Orphans, out.Counts.OrphanFavorites = src.Groups, src.Orphans, src.OrphanFavorites
	out.Counts.NotPermitted = &src.NotPermitted
	needsTargets, noInterface := src.NotPermittedAttention(), src.InterfaceMissing()
	out.NotPermittedAttention, out.InterfaceMissing = &needsTargets, &noInterface
	out.GuardIncomplete = optTrue(src.GuardIncomplete)
	if src.EPGOffer != "" {
		out.EpgOffer = &gen.LiveEpgOffer{Site: src.EPGOffer}
	}
	out.PreloadEnabled, out.Hint = &src.PreloadEnabled, toLiveSourceHint(src.Hint)
	// Every source with a list has a refresh, also by hand only (everyMinutes 0) with its kept
	// minute of the day; a single stream and an uploaded file have none (07 3.2).
	if src.RefreshEveryMinutes > 0 || src.RefreshAtMinute != nil || src.Kind == "m3u_url" || src.Kind == "xtream" {
		out.Refresh = &gen.LiveSourceRefresh{EveryMinutes: src.RefreshEveryMinutes, AtMinute: src.RefreshAtMinute, Next: optMs(src.NextRefreshAt)}
	}
	return out
}

// fromLiveSourceWrite maps the body of createLiveSource, updateLiveSource and testLiveSource;
// adminID is the calling administrator, to whom a confirmToken of a fixed target is bound.
func fromLiveSourceWrite(b gen.LiveSourceWrite, adminID int64) model.LiveSourceWrite {
	out := model.LiveSourceWrite{Name: b.Name, URL: b.Url, Username: b.Username, Password: b.Password, UserAgent: b.UserAgent,
		UploadID: b.UploadId, PreviewImportID: b.PreviewImportId, ExcludeEntries: deref(b.ExcludeEntries), Origins: b.Origins,
		NewChannelsEnabled: b.NewChannelsEnabled, TakeGroups: b.TakeGroups, TakeNumbers: b.TakeNumbers, Enabled: b.Enabled,
		LocalTargets: fromLiveNetTargetWrites(b.LocalTargets), ListenInterface: b.ListenInterface, AdminID: adminID,
		RefreshEveryMinutes: b.RefreshEveryMinutes, RefreshAtMinute: b.RefreshAtMinute, PreloadEnabled: b.PreloadEnabled}
	if b.Kind != nil {
		kind := string(*b.Kind)
		out.Kind = &kind
	}
	if b.Headers != nil {
		headers := make([]model.LiveSourceHeader, 0, len(*b.Headers))
		for _, h := range *b.Headers {
			headers = append(headers, model.LiveSourceHeader{Name: h.Name, Value: h.Value})
		}
		out.Headers = &headers
	}
	if b.Single != nil {
		out.AddToChannelID = b.Single.AddToChannelId
		if nc := b.Single.NewChannel; nc != nil {
			out.NewChannelName, out.NewChannelNumber = &nc.Name, nc.Number
		}
	}
	return out
}

func toLiveStreamTest(t model.LiveStreamTest) gen.LiveStreamTest {
	return gen.LiveStreamTest{Reachable: t.Reachable, ResponseMs: t.ResponseMs, FirstFrameMs: t.FirstFrameMs,
		Params: toLiveStreamParams(t.Params), NoAudio: optTrue(t.NoAudio), Code: optString(t.Code)}
}

func toLiveSourceTest(t model.LiveSourceTest) gen.LiveSourceTest {
	out := gen.LiveSourceTest{Result: gen.LiveSourceTestResult(t.Result), ErrorLine: optPositive(t.ErrorLine),
		PreviewImportId: optInt64(t.PreviewImportID), LocalHint: toLiveLocalHint(t.LocalHint),
		LocalNotAllowed: toLiveLocalNotAllowed(t.LocalNotAllowed)}
	if t.Error != "" {
		e := gen.LiveSourceTestError(t.Error)
		out.Error = &e
	}
	if t.Entries != nil || t.Groups != nil || t.WithLogo != nil {
		out.Playlist = &gen.LivePlaylistSummary{Entries: t.Entries, Groups: t.Groups, WithLogo: t.WithLogo}
	}
	if t.XtreamChannels != nil || t.XtreamGroups != nil {
		out.Xtream = &gen.LiveXtreamSummary{LiveChannels: t.XtreamChannels, Categories: t.XtreamGroups}
	}
	if t.Stream != nil {
		st := toLiveStreamTest(*t.Stream)
		out.Stream = &st
	}
	return out
}

func toLiveImport(im model.LiveImport) gen.LiveImport {
	out := gen.LiveImport{Id: im.ID, Trigger: gen.LiveImportTrigger(im.Trigger), Outcome: gen.LiveImportOutcome(im.Outcome),
		StartedAt: im.StartedAt.UnixMilli(), FinishedAt: optMs(im.FinishedAt), Error: optString(im.Error), ErrorLine: optPositive(im.ErrorLine)}
	count := func(key string) *int {
		if n, ok := im.Counts[key]; ok {
			return &n
		}
		return nil
	}
	c := &out.Counts
	c.New, c.Changed, c.Missing, c.Duplicates = count("new"), count("changed"), count("missing"), count("duplicates")
	c.Faulty, c.Unchanged, c.BlockedLocal, c.Drm = count("faulty"), count("unchanged"), count("blockedLocal"), count("drm")
	c.GroupsSkipped = count("groupsSkipped")
	if h := im.HeldReason; h != nil {
		out.HeldReason = &struct {
			After  int                          `json:"after"`
			Before int                          `json:"before"`
			Kind   gen.LiveImportHeldReasonKind `json:"kind"`
		}{After: h.After, Before: h.Before, Kind: gen.LiveImportHeldReasonKind(h.Kind)}
	}
	return out
}

func toLiveImports(list []model.LiveImport) []gen.LiveImport {
	out := make([]gen.LiveImport, 0, len(list))
	for _, im := range list {
		out = append(out, toLiveImport(im))
	}
	return out
}

func toLiveImportItem(it model.LiveImportItem) gen.LiveImportItem {
	out := gen.LiveImportItem{Seq: it.Seq, Kind: gen.LiveImportItemKind(it.Kind), ChannelId: optInt64(it.ChannelID),
		EntryName: optString(it.EntryName), Line: optPositive(it.Line), Excluded: optTrue(it.Excluded), Favorites: optPositive(it.Favorites),
		DuplicateOf: optInt64(it.DuplicateOf), Reason: optString(it.Reason)}
	if len(it.Changes) > 0 {
		changes := make([]gen.LiveImportItemChanges, 0, len(it.Changes))
		for _, c := range it.Changes {
			changes = append(changes, gen.LiveImportItemChanges(c))
		}
		out.Changes = &changes
	}
	if len(it.Kept) > 0 {
		kept := make([]gen.LiveImportItemKept, 0, len(it.Kept))
		for _, k := range it.Kept {
			kept = append(kept, gen.LiveImportItemKept(k))
		}
		out.Kept = &kept
	}
	return out
}

func toAdminLiveChannelRow(r model.AdminLiveChannelRow) gen.AdminLiveChannelRow {
	logo := liveLogo(r.ID, r.LogoHash)
	return gen.AdminLiveChannelRow{Id: r.ID, Number: optPositive(r.Number), Name: r.Name, SourceName: optString(r.SourceName),
		Logo: &logo, GroupNames: optStrings(r.GroupNames), Country: optString(r.Country), Language: optString(r.Language),
		Categories: toLiveCategories(r.Categories), StreamCount: r.StreamCount, ActiveSourceName: optString(r.ActiveSourceName),
		Enabled: r.Enabled, Status: gen.AdminLiveChannelStatus(r.Status), StatusSince: optMs(r.StatusSince), GroupIds: optIDs(r.GroupIDs),
		Strategy: toLiveChannelStrategy(r.Strategy), ScheduleId: optInt64(r.ScheduleID),
		NotPermittedStreams: optPositive(r.NotPermittedStreams)}
}

func toAdminLiveChannel(c model.AdminLiveChannel) gen.AdminLiveChannel {
	base := toLiveChannel(c.LiveChannel)
	out := gen.AdminLiveChannel{Id: base.Id, Number: base.Number, Name: base.Name, Country: base.Country, Language: base.Language,
		Categories: base.Categories, State: base.State, NoAudio: base.NoAudio, NoVideo: base.NoVideo, Favorite: base.Favorite, Logo: base.Logo,
		Enabled: c.Enabled, DisabledAt: optMs(c.DisabledAt), Status: gen.AdminLiveChannelStatus(c.Status), MissingSince: optMs(c.MissingSince),
		DisturbedSince: optMs(c.DisturbedSince), SourceName: optString(c.SourceName), GroupNames: optStrings(c.GroupNames),
		Locks: make([]gen.AdminLiveChannelLock, 0, len(c.Locks)), Streams: make([]gen.AdminLiveStream, 0, len(c.Streams)),
		Technical: toLiveStreamParams(c.Technical), GroupIds: base.GroupIds}
	out.Running = toLiveRunning(c.RunningViewers, c.RunningRecordings, true)
	if c.LogoMode != "" {
		mode := gen.AdminLiveChannelLogoMode(c.LogoMode)
		out.LogoMode = &mode
	}
	if len(c.Playability) > 0 {
		p := make([]gen.AdminLiveChannelPlayability, 0, len(c.Playability))
		for _, v := range c.Playability {
			p = append(p, gen.AdminLiveChannelPlayability(v))
		}
		out.Playability = &p
	}
	for _, l := range c.Locks {
		out.Locks = append(out.Locks, gen.AdminLiveChannelLock(l))
	}
	for _, st := range c.Streams {
		stream := gen.AdminLiveStream{Id: st.ID, Rank: st.Rank, SourceId: st.SourceID, SourceName: st.SourceName,
			NameInSource: optString(st.NameInSource), Site: optString(st.Site), State: gen.AdminLiveStreamState(st.State),
			StateSince: optMs(st.StateSince), LastError: optString(st.LastError), MissingSince: optMs(st.MissingSince),
			OutOfStreamTracks: toLiveOutOfStreamTracks(st.OutOfStreamTracks)}
		if st.Scheme != "" {
			scheme := gen.AdminLiveStreamScheme(st.Scheme)
			stream.Scheme = &scheme
		}
		if st.Format != "" {
			format := gen.AdminLiveStreamFormat(st.Format)
			stream.Format = &format
		}
		out.Streams = append(out.Streams, stream)
	}
	if c.Outages7d != nil || c.Reconnects7d != nil {
		out.Availability = &gen.LiveAvailability{Outages7d: c.Outages7d, Reconnects7d: c.Reconnects7d}
	}
	if c.Favorites != nil {
		out.Usage = &gen.LiveChannelUsage{Favorites: *c.Favorites, Rules: c.Rules}
	}
	out.HasEpg, out.Now, out.Next = base.HasEpg, base.Now, base.Next
	out.Epg = toLiveEPGMappingState(c.EPG)
	out.Strategy, out.ScheduleId = toLiveChannelStrategy(c.Strategy), optInt64(c.ScheduleID)
	return out
}

func fromLiveChannelUpdate(b gen.LiveChannelUpdate) model.LiveChannelUpdate {
	out := model.LiveChannelUpdate{Name: b.Name, ResetName: deref(b.ResetName), Number: b.Number, Country: b.Country,
		Language: b.Language, Enabled: b.Enabled, NoAudio: b.NoAudio, NoVideo: b.NoVideo, ScheduleID: b.ScheduleId}
	if b.Strategy != nil {
		strategy := string(*b.Strategy)
		out.Strategy = &strategy
	}
	if b.Categories != nil {
		categories := fromLiveCategories(b.Categories)
		out.Categories = &categories
	}
	if b.Logo != nil {
		mode := string(b.Logo.Mode)
		out.LogoMode, out.LogoURL = &mode, b.Logo.Url
	}
	if b.GroupIds != nil {
		groups := append([]int64{}, *b.GroupIds...)
		out.GroupIDs = &groups
	}
	return out
}

func toLiveConfig(c model.LiveConfig) gen.LiveConfig {
	var out gen.LiveConfig
	r := &out.Reception
	r.GraceSeconds, r.MaxIngests, r.RingBudgetMb, r.MaxSessions, r.TranscodeSharePct = c.GraceSeconds, c.MaxIngests, c.RingBudgetMB,
		c.MaxSessions, c.TranscodeSharePct
	r.EffectiveRingBudgetMb = optPositive(c.EffectiveRingBudgetMB)
	out.Monitoring.AlertAfterMinutes = gen.LiveConfigMonitoringAlertAfterMinutes(c.AlertAfterMinutes)
	out.Monitoring.AlertUsedOnly = c.AlertUsedOnly
	out.Epg.Days, out.Epg.LookbackHours, out.Epg.ProgrammeImages = c.EPGDays, c.EPGLookbackHours, c.EPGImages
	// The reception of stage 3 (contract 1.50.0); a service before it leaves DefaultStrategy empty
	// and the fields out.
	if c.DefaultStrategy != "" {
		strategy, hours := gen.LiveStrategy(c.DefaultStrategy), gen.LiveConfigMonitoringIdleCheckHours(c.IdleCheckHours)
		r.DefaultStrategy, r.DefaultScheduleId = &strategy, optInt64(c.DefaultScheduleID)
		r.Preload, r.PreloadPerDirection, r.PreloadMax = &c.Preload, &c.PreloadPerDirection, &c.PreloadMax
		r.AutomaticKeep, r.AutomaticFavorites = &c.AutomaticKeep, &c.AutomaticFavorites
		out.Monitoring.IdleCheckHours, out.Monitoring.CheckOthers = &hours, &c.CheckOthers
	}
	out.Timeshift = toLiveTimeshiftConfig(c)
	out.Recordings = toLiveRecordingConfig(c.Recordings)
	return out
}

func fromLiveConfigUpdate(b gen.LiveConfigUpdate) model.LiveConfigUpdate {
	var out model.LiveConfigUpdate
	if r := b.Reception; r != nil {
		out.GraceSeconds, out.MaxIngests, out.RingBudgetMB, out.MaxSessions, out.TranscodeSharePct = r.GraceSeconds, r.MaxIngests,
			r.RingBudgetMb, r.MaxSessions, r.TranscodeSharePct
		if r.DefaultStrategy != nil {
			strategy := string(*r.DefaultStrategy)
			out.DefaultStrategy = &strategy
		}
		out.DefaultScheduleID, out.Preload, out.PreloadPerDirection, out.PreloadMax = r.DefaultScheduleId, r.Preload, r.PreloadPerDirection, r.PreloadMax
		out.AutomaticKeep, out.AutomaticFavorites = r.AutomaticKeep, r.AutomaticFavorites
	}
	if m := b.Monitoring; m != nil {
		if m.AlertAfterMinutes != nil {
			v := int(*m.AlertAfterMinutes)
			out.AlertAfterMinutes = &v
		}
		out.AlertUsedOnly = m.AlertUsedOnly
		if m.IdleCheckHours != nil {
			v := int(*m.IdleCheckHours)
			out.IdleCheckHours = &v
		}
		out.CheckOthers = m.CheckOthers
	}
	if e := b.Epg; e != nil {
		out.EPGDays, out.EPGLookbackHours, out.EPGImages = e.Days, e.LookbackHours, e.ProgrammeImages
	}
	fromLiveTimeshiftConfigUpdate(b.Timeshift, &out)
	out.Recordings = fromLiveRecordingConfigUpdate(b.Recordings)
	return out
}

func (s *server) GetLiveOverview(ctx context.Context, _ gen.GetLiveOverviewRequestObject) (gen.GetLiveOverviewResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	o, err := s.opts.LiveAdmin.Overview(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := toLiveOverview(o)
	if a := s.opts.LiveRecordingAdmin; a != nil { // stage 5: what an update would interrupt (LA-27)
		impact, err := a.UpdateImpact(ctx)
		if err != nil {
			return s.liveProblem(ctx, err), nil
		}
		out.UpdateImpact = &gen.LiveUpdateImpact{Running: impact.Running, StartingWithin15Min: impact.StartingWithin15Min}
	}
	return gen.GetLiveOverview200JSONResponse(out), nil
}

func (s *server) ListLiveIngests(ctx context.Context, req gen.ListLiveIngestsRequestObject) (gen.ListLiveIngestsResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	var q model.LiveIngestQuery
	for _, r := range deref(req.Params.Reason) {
		q.Reasons = append(q.Reasons, string(r))
	}
	for _, st := range deref(req.Params.State) {
		q.States = append(q.States, string(st))
	}
	list, err := s.opts.LiveAdmin.Ingests(ctx, q)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := make(gen.ListLiveIngests200JSONResponse, 0, len(list))
	for _, in := range list {
		out = append(out, toLiveIngest(in))
	}
	return out, nil
}

func (s *server) ReconnectLiveIngest(ctx context.Context, req gen.ReconnectLiveIngestRequestObject) (gen.ReconnectLiveIngestResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	if err := s.opts.LiveAdmin.ReconnectIngest(ctx, req.ChannelId); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.ReconnectLiveIngest204Response{}, nil
}

func (s *server) StopLiveIngest(ctx context.Context, req gen.StopLiveIngestRequestObject) (gen.StopLiveIngestResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	if err := s.opts.LiveAdmin.StopIngest(ctx, req.ChannelId); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.StopLiveIngest204Response{}, nil
}

func (s *server) GetLiveDiagnostics(ctx context.Context, _ gen.GetLiveDiagnosticsRequestObject) (gen.GetLiveDiagnosticsResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	d, err := s.opts.LiveAdmin.Diagnostics(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.GetLiveDiagnostics200JSONResponse(toLiveDiagnostics(d)), nil
}

func (s *server) ListLiveEvents(ctx context.Context, req gen.ListLiveEventsRequestObject) (gen.ListLiveEventsResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	pr := req.Params
	offset, limit, err := radioPage(pr.Offset, pr.Limit, defaultLiveAdminPage, maxLiveAdminPage)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	q := model.LiveEventQuery{ChannelID: deref(pr.ChannelId), SourceID: deref(pr.SourceId), Kinds: deref(pr.Kind), Offset: offset, Limit: limit}
	if pr.From != nil {
		q.From = time.UnixMilli(*pr.From)
	}
	if pr.To != nil {
		q.To = time.UnixMilli(*pr.To)
	}
	page, err := s.opts.LiveAdmin.Events(ctx, q)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := gen.ListLiveEvents200JSONResponse{Items: make([]gen.LiveEvent, 0, len(page.Items)), Total: page.Total, Offset: page.Offset}
	for _, e := range page.Items {
		out.Items = append(out.Items, gen.LiveEvent{Id: e.ID, At: e.At.UnixMilli(), Kind: e.Kind, ChannelId: optInt64(e.ChannelID),
			ChannelName: optString(e.ChannelName), SourceId: optInt64(e.SourceID), SourceName: optString(e.SourceName),
			Code: optString(e.Code), Host: optString(e.Host), Port: optPositive(e.Port), AccountEmail: optString(e.AccountEmail),
			PortTo: optPositive(e.PortTo), Hostname: optString(e.Hostname), Udp: toLiveUDPCounters(e.UDP)})
	}
	return out, nil
}

func (s *server) ListLiveSources(ctx context.Context, _ gen.ListLiveSourcesRequestObject) (gen.ListLiveSourcesResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	list, err := s.opts.LiveAdmin.Sources(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := make(gen.ListLiveSources200JSONResponse, 0, len(list))
	for _, src := range list {
		out = append(out, toLiveSource(src))
	}
	return out, nil
}

func (s *server) TestLiveSource(ctx context.Context, req gen.TestLiveSourceRequestObject) (gen.TestLiveSourceResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	b := deref(req.Body)
	w := fromLiveSourceWrite(gen.LiveSourceWrite{Kind: b.Kind, Name: b.Name, Url: b.Url, Username: b.Username, Password: b.Password,
		Headers: b.Headers, UserAgent: b.UserAgent, UploadId: b.UploadId, PreviewImportId: b.PreviewImportId,
		ExcludeEntries: b.ExcludeEntries, Single: b.Single, Origins: b.Origins, NewChannelsEnabled: b.NewChannelsEnabled,
		TakeGroups: b.TakeGroups, TakeNumbers: b.TakeNumbers, Enabled: b.Enabled, LocalTargets: b.LocalTargets,
		ListenInterface: b.ListenInterface, RefreshEveryMinutes: b.RefreshEveryMinutes, RefreshAtMinute: b.RefreshAtMinute,
		PreloadEnabled: b.PreloadEnabled}, adminAccountID(ctx))
	t, err := s.opts.LiveAdmin.TestSource(ctx, deref(b.SourceId), w)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.TestLiveSource200JSONResponse(toLiveSourceTest(t)), nil
}

func (s *server) CreateLiveSource(ctx context.Context, req gen.CreateLiveSourceRequestObject) (gen.CreateLiveSourceResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	src, err := s.opts.LiveAdmin.CreateSource(ctx, fromLiveSourceWrite(deref(req.Body), adminAccountID(ctx)))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.CreateLiveSource201JSONResponse(toLiveSource(src)), nil
}

func (s *server) GetLiveSource(ctx context.Context, req gen.GetLiveSourceRequestObject) (gen.GetLiveSourceResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	src, err := s.opts.LiveAdmin.Source(ctx, req.SourceId)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.GetLiveSource200JSONResponse(toLiveSource(src)), nil
}

func (s *server) UpdateLiveSource(ctx context.Context, req gen.UpdateLiveSourceRequestObject) (gen.UpdateLiveSourceResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	src, err := s.opts.LiveAdmin.UpdateSource(ctx, req.SourceId, fromLiveSourceWrite(deref(req.Body), adminAccountID(ctx)), req.Params.Confirm)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.UpdateLiveSource200JSONResponse(toLiveSource(src)), nil
}

func (s *server) DeleteLiveSource(ctx context.Context, req gen.DeleteLiveSourceRequestObject) (gen.DeleteLiveSourceResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	deleteOrphans := req.Params.Orphans != nil && *req.Params.Orphans == "delete"
	if err := s.opts.LiveAdmin.DeleteSource(ctx, req.SourceId, deleteOrphans, req.Params.Confirm); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.DeleteLiveSource204Response{}, nil
}

func (s *server) RefreshLiveSource(ctx context.Context, req gen.RefreshLiveSourceRequestObject) (gen.RefreshLiveSourceResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	id, err := s.opts.LiveAdmin.RefreshSource(ctx, req.SourceId)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.RefreshLiveSource202JSONResponse{JobId: id}, nil
}

func (s *server) ListLiveSourceImports(ctx context.Context, req gen.ListLiveSourceImportsRequestObject) (gen.ListLiveSourceImportsResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	list, err := s.opts.LiveAdmin.SourceImports(ctx, req.SourceId)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.ListLiveSourceImports200JSONResponse(toLiveImports(list)), nil
}

func (s *server) GetLiveSourceImport(ctx context.Context, req gen.GetLiveSourceImportRequestObject) (gen.GetLiveSourceImportResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	im, err := s.opts.LiveAdmin.Import(ctx, req.ImportId)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.GetLiveSourceImport200JSONResponse(toLiveImport(im)), nil
}

func (s *server) ListLiveSourceImportItems(ctx context.Context, req gen.ListLiveSourceImportItemsRequestObject) (gen.ListLiveSourceImportItemsResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	pr := req.Params
	offset, limit, err := radioPage(pr.Offset, pr.Limit, defaultLiveAdminPage, maxLiveAdminPage)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	q := model.LiveImportItemQuery{Offset: offset, Limit: limit}
	for _, k := range deref(pr.Kind) {
		q.Kinds = append(q.Kinds, string(k))
	}
	page, err := s.opts.LiveAdmin.ImportItems(ctx, req.ImportId, q)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := gen.ListLiveSourceImportItems200JSONResponse{Items: make([]gen.LiveImportItem, 0, len(page.Items)), Total: page.Total, Offset: page.Offset}
	for _, it := range page.Items {
		out.Items = append(out.Items, toLiveImportItem(it))
	}
	return out, nil
}

// ApplyHeldLiveSourceImport takes over a held back list anyway (contract 1.48.0) through
// Options.LiveHeldImports; nil answers 501.
func (s *server) ApplyHeldLiveSourceImport(ctx context.Context, req gen.ApplyHeldLiveSourceImportRequestObject) (gen.ApplyHeldLiveSourceImportResponseObject, error) {
	if s.opts.LiveHeldImports == nil {
		return s.liveProblem(ctx, model.ErrNotImplemented), nil
	}
	id, err := s.opts.LiveHeldImports.ApplyHeldImport(ctx, req.ImportId)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.ApplyHeldLiveSourceImport202JSONResponse{JobId: id}, nil
}

func (s *server) ListAdminLiveChannels(ctx context.Context, req gen.ListAdminLiveChannelsRequestObject) (gen.ListAdminLiveChannelsResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	pr := req.Params
	offset, limit, err := radioPage(pr.Offset, pr.Limit, defaultLiveAdminPage, maxLiveAdminPage)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	q := model.AdminLiveChannelQuery{Q: deref(pr.Q), SourceIDs: deref(pr.Source), Group: deref(pr.Group), GroupIDs: deref(pr.GroupId), Countries: deref(pr.Country),
		Languages: deref(pr.Language), Categories: fromLiveCategories(pr.Category), Strategies: fromLiveStrategyFilter(pr.Strategy),
		Offset: offset, Limit: limit}
	for _, st := range deref(pr.Status) {
		q.Statuses = append(q.Statuses, string(st))
	}
	if pr.Sort != nil {
		q.Sort = string(*pr.Sort)
	}
	page, err := s.opts.LiveAdmin.AdminChannels(ctx, q)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := gen.ListAdminLiveChannels200JSONResponse{Items: make([]gen.AdminLiveChannelRow, 0, len(page.Items)), Total: page.Total, Offset: page.Offset}
	for _, r := range page.Items {
		out.Items = append(out.Items, toAdminLiveChannelRow(r))
	}
	out.Counts.Active, out.Counts.Total, out.Counts.ByStatus = page.Active, page.All, page.ByStatus
	if out.Counts.ByStatus == nil {
		out.Counts.ByStatus = map[string]int{}
	}
	return out, nil
}

func (s *server) GetAdminLiveChannel(ctx context.Context, req gen.GetAdminLiveChannelRequestObject) (gen.GetAdminLiveChannelResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	c, err := s.opts.LiveAdmin.AdminChannel(ctx, req.ChannelId)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.GetAdminLiveChannel200JSONResponse(toAdminLiveChannel(c)), nil
}

func (s *server) UpdateLiveChannel(ctx context.Context, req gen.UpdateLiveChannelRequestObject) (gen.UpdateLiveChannelResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	c, err := s.opts.LiveAdmin.UpdateChannel(ctx, req.ChannelId, fromLiveChannelUpdate(deref(req.Body)))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.UpdateLiveChannel200JSONResponse(toAdminLiveChannel(c)), nil
}

func (s *server) EndLiveChannelNow(ctx context.Context, req gen.EndLiveChannelNowRequestObject) (gen.EndLiveChannelNowResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	n, err := s.opts.LiveAdmin.EndChannelNow(ctx, req.ChannelId, req.Params.Confirm)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.EndLiveChannelNow200JSONResponse{ViewersEnded: n}, nil
}

func (s *server) DeleteLiveChannel(ctx context.Context, req gen.DeleteLiveChannelRequestObject) (gen.DeleteLiveChannelResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	if err := s.opts.LiveAdmin.DeleteChannel(ctx, req.ChannelId); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.DeleteLiveChannel204Response{}, nil
}

func (s *server) SetLiveChannelStreams(ctx context.Context, req gen.SetLiveChannelStreamsRequestObject) (gen.SetLiveChannelStreamsResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	c, err := s.opts.LiveAdmin.SetChannelStreams(ctx, req.ChannelId, deref(req.Body).StreamIds)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.SetLiveChannelStreams200JSONResponse(toAdminLiveChannel(c)), nil
}

func (s *server) TestLiveChannelStream(ctx context.Context, req gen.TestLiveChannelStreamRequestObject) (gen.TestLiveChannelStreamResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	t, err := s.opts.LiveAdmin.TestStream(ctx, req.StreamId)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.TestLiveChannelStream200JSONResponse(toLiveStreamTest(t)), nil
}

func (s *server) GetLiveConfig(ctx context.Context, _ gen.GetLiveConfigRequestObject) (gen.GetLiveConfigResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	c, err := s.opts.LiveAdmin.Config(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.GetLiveConfig200JSONResponse(toLiveConfig(c)), nil
}

func (s *server) UpdateLiveConfig(ctx context.Context, req gen.UpdateLiveConfigRequestObject) (gen.UpdateLiveConfigResponseObject, error) {
	if err := s.liveAdmin(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	c, err := s.opts.LiveAdmin.UpdateConfig(ctx, fromLiveConfigUpdate(deref(req.Body)))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.UpdateLiveConfig200JSONResponse(toLiveConfig(c)), nil
}

func (e liveProblem) VisitGetLiveOverviewResponse(w http.ResponseWriter) error     { return e.visit(w) }
func (e liveProblem) VisitListLiveIngestsResponse(w http.ResponseWriter) error     { return e.visit(w) }
func (e liveProblem) VisitReconnectLiveIngestResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitStopLiveIngestResponse(w http.ResponseWriter) error      { return e.visit(w) }
func (e liveProblem) VisitGetLiveDiagnosticsResponse(w http.ResponseWriter) error  { return e.visit(w) }
func (e liveProblem) VisitListLiveEventsResponse(w http.ResponseWriter) error      { return e.visit(w) }
func (e liveProblem) VisitListLiveSourcesResponse(w http.ResponseWriter) error     { return e.visit(w) }
func (e liveProblem) VisitTestLiveSourceResponse(w http.ResponseWriter) error      { return e.visit(w) }
func (e liveProblem) VisitCreateLiveSourceResponse(w http.ResponseWriter) error    { return e.visit(w) }
func (e liveProblem) VisitGetLiveSourceResponse(w http.ResponseWriter) error       { return e.visit(w) }
func (e liveProblem) VisitUpdateLiveSourceResponse(w http.ResponseWriter) error    { return e.visit(w) }
func (e liveProblem) VisitDeleteLiveSourceResponse(w http.ResponseWriter) error    { return e.visit(w) }
func (e liveProblem) VisitRefreshLiveSourceResponse(w http.ResponseWriter) error   { return e.visit(w) }
func (e liveProblem) VisitListLiveSourceImportsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitGetLiveSourceImportResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitListLiveSourceImportItemsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitApplyHeldLiveSourceImportResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitListAdminLiveChannelsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitGetAdminLiveChannelResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitUpdateLiveChannelResponse(w http.ResponseWriter) error   { return e.visit(w) }
func (e liveProblem) VisitEndLiveChannelNowResponse(w http.ResponseWriter) error   { return e.visit(w) }
func (e liveProblem) VisitDeleteLiveChannelResponse(w http.ResponseWriter) error   { return e.visit(w) }
func (e liveProblem) VisitSetLiveChannelStreamsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitTestLiveChannelStreamResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitGetLiveConfigResponse(w http.ResponseWriter) error    { return e.visit(w) }
func (e liveProblem) VisitUpdateLiveConfigResponse(w http.ResponseWriter) error { return e.visit(w) }
