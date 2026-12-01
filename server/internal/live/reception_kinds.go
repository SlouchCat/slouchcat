package live

import (
	"context"
	"time"
)

// The shared names of stage 3 «Empfang und Umschalten» (concept 28, architecture 5, 6, 8.2 and 9;
// contract 1.50.0). Package live is built by three parts at once (reception P3, preloading P4,
// fallback and monitoring P5): every new hold reason, deferral cause, event kind, notice and hint
// is declared here and only here, so that no two parts invent the same name twice.

// Hold reasons beside ReasonViewer (LiveIngest.reasons; T-17, architecture 5.2). The recording
// comes with stage 5 (11-dvr.md 3.3, recording_holds.go); stage 3 had none (interpretation Z-4, Z-5:
// a value only with its producer, ADR 0009).
const (
	ReasonRecording = "recording" // a recording of a profile (stage 5, recording_holds.go)
	ReasonPermanent = "permanent" // strategy «dauerhaft» (reception.go)
	ReasonScheduled = "scheduled" // strategy «zeitgesteuert», inside a window (reception_schedule.go)
	ReasonAutomatic = "automatic" // strategy «automatisch», on the rank list (reception_automatic.go)
	ReasonPreload   = "preload"   // a neighbour of a session that zaps (P4, preload.go)
	ReasonCheck     = "check"     // the check of a resting channel (P5, checks.go)
)

// holdKind is the kind of a hold on a stream. The owner of a hold of each kind:
//
//	holdViewer     the live session id (Service.Acquire)
//	holdRecording  the recording id (stage 5, recording_holds.go): a consumer like a viewer
//	holdPreload    the live session id that zaps (P4; the reconciliation once a minute asks
//	               Owners.Alive for it like for a viewer)
//	holdPermanent, holdScheduled, holdAutomatic
//	               the reception core (reception.go)
//	holdCheck      the checks of P5 (checks.go)
type holdKind string

const (
	holdViewer    holdKind = ReasonViewer
	holdRecording holdKind = ReasonRecording
	holdPermanent holdKind = ReasonPermanent
	holdScheduled holdKind = ReasonScheduled
	holdAutomatic holdKind = ReasonAutomatic
	holdPreload   holdKind = ReasonPreload
	holdCheck     holdKind = ReasonCheck
)

// consumer reports a hold of an «Abnehmer»: a viewer, and since stage 5 a recording (11 3.3a,
// T-17). A stream with a consumer is never freed (04 8.2).
func (k holdKind) consumer() bool { return k == holdViewer || k == holdRecording }

// durable reports a hold of a «Dauersender» (permanent, or scheduled inside its window).
func (k holdKind) durable() bool { return k == holdPermanent || k == holdScheduled }

// precautionary reports a hold «vorsorglich» (preload, automatic, check): it never frees anything
// beyond streams without a hold and gives way first (architecture 5.3, 8.2 steps 1 to 3).
func (k holdKind) precautionary() bool {
	return k == holdPreload || k == holdAutomatic || k == holdCheck
}

// switched reports a kind that only runs for an entry whose source has its switch «Vorladen für
// Sender dieser Quelle» on (E-28-02 (b), architecture 6.1): preload and automatic, never checks
// (NF-1, DR-29, LTV-017.04, confirmed by Marco on 29 November 2026).
func (k holdKind) switched() bool { return k == holdPreload || k == holdAutomatic }

// Strategy is the reception strategy of a channel (live_channels.strategy, live_config
// .default_strategy; architecture 6.1).
type Strategy string

const (
	// StrategyDefault: the channel follows the default (live_channels.strategy NULL).
	StrategyDefault   Strategy = ""
	StrategyOnDemand  Strategy = "on_demand"
	StrategyPermanent Strategy = "permanent"
	StrategyAutomatic Strategy = "automatic"
	StrategyScheduled Strategy = "scheduled"
)

// Valid reports a stored strategy (StrategyDefault included).
func (s Strategy) Valid() bool {
	switch s {
	case StrategyDefault, StrategyOnDemand, StrategyPermanent, StrategyAutomatic, StrategyScheduled:
		return true
	}
	return false
}

// StateDeferred is the ingest state «zurückgestellt» (LiveIngestState deferred): a permanent or
// scheduled channel without a connection whose hold stays (architecture 5.1, E-28-30 (a)).
const StateDeferred = "deferred"

// Causes of a deferral (LiveIngest.deferred.cause).
const (
	DeferCapacity       = "capacity"        // the admission refused the start (cap of receivers, byte budget)
	DeferSourceRejected = "source_rejected" // the source gave no connection (pattern A, single stream)
	DeferMemory         = "memory"          // the system gave no memory for the ring
	DeferYielded        = "yielded"         // it gave way to a viewer (E-28-30 (a))
)

// Event kinds of stage 3 in live_stream_events ([a-z_] only). The kinds of stage 1a stay where
// they are written (stream_run.go, stream_source.go, service.go).
const (
	EventDeferred       = "deferred"        // reception: a durable channel was deferred (code: cause)
	EventResumed        = "resumed"         // reception: a deferred channel runs again
	EventResumeFailed   = "resume_failed"   // reception: a restart failed (code: cause)
	EventSourceSwitched = "source_switched" // P5: the stream changed to a fallback or back
	EventQuarantine     = "quarantine"      // P5: a source entry of the channel is in quarantine
	EventFrozen         = "frozen"          // P5: stall (no data, clock, HLS list)
	EventNoAudio        = "no_audio"        // P5: announced audio without data
	EventNoVideo        = "no_video"        // P5: announced video without data
	EventLowBitrate     = "low_bitrate"     // P5: bitrate below 20 % for 30 s
	EventCCErrors       = "cc_errors"       // P5: continuity errors above 1 % for 30 s
	EventParamsChanged  = "params_changed"  // P5: new parameters, new period
	EventStillPicture   = "still_picture"   // P5: suspicion of a still picture, a note only (E-28-31 (a))
	EventCheckOK        = "check_ok"        // P5: a check of a resting channel ran
	EventCheckFailed    = "check_failed"    // P5: a check of a resting channel failed (code)
)

// Notices of the heartbeat of a session (LiveHeartbeat.notices) and hints of the administration.
const (
	NoticeSourceSwitched = "source_switched" // P4: the stream of the session runs on a fallback
	HintSingleConnection = "single_connection"
)

// Alerts receives the reports of the reception to the administrator (E-28-32 (A), architecture
// 10.2). Package notify implements it (P7) and main wires it (P8); the debouncing per source,
// channel and hour is in notify. Calls never block: the implementation queues. Outage and Deferred
// report whether they took the report; one they did not take comes again at the next tick (review
// of stage 3, S3).
type Alerts interface {
	// Outage: a permanent or scheduled channel was not received for 10 minutes (P5).
	Outage(ctx context.Context, channelID, sourceID int64, since time.Time) bool
	// Deferred: durable channels deferred for more than 10 minutes (reception), all those of one
	// tick of the clock at once.
	Deferred(ctx context.Context, reports []DeferredReport) bool
	// DeferredAtStart: after the staggered start of the server n durable channels are deferred.
	DeferredAtStart(ctx context.Context, n int)
}

// DeferredReport is one deferred durable channel of Alerts.Deferred.
type DeferredReport struct {
	ChannelID int64
	Cause     string
	Since     time.Time
}

type noAlerts struct{}

func (noAlerts) Outage(context.Context, int64, int64, time.Time) bool { return true }
func (noAlerts) Deferred(context.Context, []DeferredReport) bool      { return true }
func (noAlerts) DeferredAtStart(context.Context, int)                 {}

// precaution is the preloading of neighbours (P4, preload.go) as the reception clock drives it.
// All methods are called without Service.mu held.
type precaution interface {
	// tick runs once a second of the reception clock (dwell 2 s, hold 3 min; Z-3).
	tick(now time.Time)
	// reconcile is called after a change of the catalogue or the settings (Service.Reconcile):
	// nil means every channel. A source whose switch went off, a hidden channel, global
	// preloading off: the preloads end.
	reconcile(channelIDs []int64)
	// stop ends the preloading at the shutdown.
	stop()
}

// watcher is the monitoring and the checks of resting channels (P5, monitor.go, checks.go) as the
// reception clock drives it. All methods are called without Service.mu held.
type watcher interface {
	tick(now time.Time)
	reconcile(channelIDs []int64)
	stop()
}

// The constructors New calls for the two parts. P4 and P5 set them from an init function in their
// own files (preload.go: newPrecaution = …, monitor.go: newWatcher = …), so that neither edits
// service.go; until then the stream management runs without preloading and without monitoring.
var (
	newPrecaution = func(*Service) precaution { return noPrecaution{} }
	newWatcher    = func(*Service) watcher { return noWatcher{} }
)

type noPrecaution struct{}

func (noPrecaution) tick(time.Time)    {}
func (noPrecaution) reconcile([]int64) {}
func (noPrecaution) stop()             {}

type noWatcher struct{}

func (noWatcher) tick(time.Time)    {}
func (noWatcher) reconcile([]int64) {}
func (noWatcher) stop()             {}
