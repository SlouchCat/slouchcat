package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/logging"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/updater"
)

// Switching the multicast companion through the updater companion (concept 33, ADR 0024 addendum).
// The server names only the direction; the updater decides everything else, restarts the server and
// writes the progress to multicast.json in the shared folder, which the server reads directly, so
// it answers while the updater or the server restarts. An order counts like an install: while one
// runs, the server neither installs nor restarts nor takes or restores a backup, and the other way
// round (updaterRunning, backups.mu). A failed order raises no event (concept 33 section 4.4).

const (
	// companionProbeTimeout bounds GET /multicast, for which the updater asks Docker and Compose
	// within updater.CheckTimeout; its answer counts for updaterProbeTTL. companionProbeWait is how
	// long getLiveMulticast waits for a probe; a slower one, which holds up nobody in the
	// background, answers a later read.
	companionProbeTimeout = updater.CheckTimeout + 5*time.Second
	companionProbeWait    = 3 * time.Second
	// companionSwitchTimeout bounds an order: the updater answers after its checks.
	companionSwitchTimeout = updater.CheckTimeout + 5*time.Second
	// companionStaleAfter is installStaleAfter for an order.
	companionStaleAfter = updater.CompanionWorstCase + 4*time.Minute
	// companionRefused is the code of a refusal whose own code does not read.
	companionRefused = "companion_refused"
)

// companionLink is the part of the updater link for the multicast companion.
type companionLink struct {
	// switching is set while SwitchMulticast waits for the updater's answer (it holds backups.mu).
	switching atomic.Bool

	probeTimeout, probeWait time.Duration // companionProbeTimeout and companionProbeWait

	probeMu      sync.Mutex // guards the fields up to probeStarted
	order        orderMark  // the order the answer belongs to
	generation   uint64     // a probe of an earlier one stores nothing
	probedAt     time.Time
	answer       companionAnswer // the last one; its zero value = none yet
	probing      chan struct{}   // closed when the running probe ends; nil = none
	probeStarted time.Time

	orderMu  sync.Mutex
	orderBad bool // the last read of multicast.json failed; logged once until it reads again
}

// orderMark tells an order from the next one and its end from its run (Unix milliseconds).
type orderMark struct{ started, finished int64 }

// companionAnswer is what GET /multicast said, as the administration shows it.
type companionAnswer struct {
	configured    string
	state         string
	code, message string
}

// SwitchMulticast asks the updater to add the multicast companion to the compose project (on) or
// to take it out, and returns the order it reported. The errors are those of InstallUpdate:
// model.ErrUpdaterUnavailable, model.ErrRestartPending, model.ErrBackupBusy, model.ErrUpdateRunning
// and *model.UpdateRefusedError, plus model.ErrCompanionSwitching while an order runs or ended less
// than updater.CompanionPause ago, and model.ErrUpdaterOutdated for an updater that does not know
// the orders. The updater writes multicast.json before it answers, and the lock is held until then,
// so whoever waits for the lock already reads the running order. The request goes on when the
// caller leaves: its end would release the lock while the updater still checks.
func (s *Service) SwitchMulticast(ctx context.Context, on bool) (model.LiveMulticastOrder, error) {
	u := &s.ops.updater
	if u.url == "" {
		return model.LiveMulticastOrder{}, model.ErrUpdaterUnavailable
	}
	if s.backups.restartPending.Load() {
		return model.LiveMulticastOrder{}, model.ErrRestartPending
	}
	if !s.backups.mu.TryLock() {
		if err := s.updaterStarting(); err != nil {
			return model.LiveMulticastOrder{}, err
		}
		return model.LiveMulticastOrder{}, model.ErrBackupBusy
	}
	defer s.backups.mu.Unlock()
	if s.backups.restartPending.Load() { // scheduled by a restore that held the lock until now
		return model.LiveMulticastOrder{}, model.ErrRestartPending
	}
	if err := s.updaterRunning(ctx); err != nil {
		return model.LiveMulticastOrder{}, err
	}
	u.companion.switching.Store(true)
	defer u.companion.switching.Store(false)
	defer s.forgetCompanionProbe()

	path, direction := updater.PathMulticastOff, updater.CompanionOff
	if on {
		path, direction = updater.PathMulticastOn, updater.CompanionOn
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), companionSwitchTimeout)
	defer cancel()
	resp, err := s.callUpdater(ctx, http.MethodPost, path)
	if err != nil {
		s.log.WarnContext(ctx, "updater not reached for the multicast companion", "err", err)
		s.forgetUpdaterProbe()
		return model.LiveMulticastOrder{}, model.ErrUpdaterUnavailable
	}
	defer func() { _ = resp.Body.Close() }()
	var o updater.CompanionOrder
	decodeErr := decodeAnswer(resp.Body, &o)
	switch resp.StatusCode {
	case http.StatusAccepted:
		if decodeErr != nil || !knownOrder(o) || o.Direction != direction {
			// multicast.json holds the order; the card shows a running one and follows it from there.
			s.log.WarnContext(ctx, "updater accepted the multicast order with an unreadable state", "err", decodeErr)
			return model.LiveMulticastOrder{Direction: string(direction), Phase: string(updater.CompanionChecking)}, nil
		}
		s.log.InfoContext(ctx, "multicast companion order started", "direction", string(direction), "phase", string(o.Phase))
		return orderOf(o), nil
	case http.StatusNotFound:
		s.log.InfoContext(ctx, "updater does not know the multicast companion orders")
		return model.LiveMulticastOrder{}, model.ErrUpdaterOutdated
	case http.StatusConflict:
		return model.LiveMulticastOrder{}, s.companionBusy(ctx)
	case http.StatusUnprocessableEntity:
		code := refusalCode(o.Code)
		s.log.InfoContext(ctx, "updater refused the multicast order", "direction", string(direction), "code", code)
		return model.LiveMulticastOrder{}, &model.UpdateRefusedError{Code: code, Message: updaterText(o.Message)}
	case http.StatusUnauthorized:
		s.log.WarnContext(ctx, "updater refused the server's token")
	default:
		s.log.WarnContext(ctx, "updater answered the multicast order unexpectedly", "status", resp.StatusCode)
	}
	s.forgetUpdaterProbe()
	return model.LiveMulticastOrder{}, model.ErrUpdaterUnavailable
}

// companionBusy names what the updater is busy with when it refuses an order (409) although this
// server saw nothing running: an order that began meanwhile or ended less than
// updater.CompanionPause ago, else an install or the updater's own update.
func (s *Service) companionBusy(ctx context.Context) error {
	if s.installRunning(ctx) {
		return model.ErrUpdateRunning
	}
	if o, ok := s.companionOrder(ctx); ok &&
		(o.Phase.Running() || s.now().Sub(o.FinishedAt) < updater.CompanionPause+updaterProbeTTL) {
		return model.ErrCompanionSwitching
	}
	return model.ErrUpdateRunning
}

// MulticastControl reports whether the multicast companion is part of the compose project, whether
// the updater can switch it, and the last order (getLiveMulticast). The order is read first: what the
// updater said before the order began or ended is not shown with it.
func (s *Service) MulticastControl(ctx context.Context) model.LiveMulticastControl {
	o, ok := s.companionOrder(ctx)
	a := s.companionState(ctx, orderMark{started: o.StartedAt.UnixMilli(), finished: o.FinishedAt.UnixMilli()})
	out := model.LiveMulticastControl{Configured: a.configured, Switch: a.state, Code: a.code, Message: a.message}
	if ok {
		shown := orderOf(s.shownOrder(ctx, o))
		out.Order = &shown
	}
	return out
}

// updaterStarting is the order the updater has not answered yet, as the error of whoever finds
// backups.mu taken by it: model.ErrUpdateRunning, model.ErrCompanionSwitching or nil.
func (s *Service) updaterStarting() error {
	switch u := &s.ops.updater; {
	case u.starting.Load():
		return model.ErrUpdateRunning
	case u.companion.switching.Load():
		return model.ErrCompanionSwitching
	}
	return nil
}

// updaterRunning is model.ErrUpdateRunning while an install runs (installRunning),
// model.ErrCompanionSwitching while an order for the multicast companion runs, else nil: the
// updater restarts the server in both, which would cut off a backup or restore.
func (s *Service) updaterRunning(ctx context.Context) error {
	if s.installRunning(ctx) {
		return model.ErrUpdateRunning
	}
	if s.companionSwitching(ctx) {
		return model.ErrCompanionSwitching
	}
	return nil
}

// companionSwitching reports whether an order is under way as the administration shows it: the
// server waits for the updater's answer, or multicast.json names a running phase that is not stale.
func (s *Service) companionSwitching(ctx context.Context) bool {
	if s.ops.updater.companion.switching.Load() {
		return true
	}
	o, ok := s.companionOrder(ctx)
	return ok && s.shownOrder(ctx, o).Phase.Running()
}

// shownOrder is the order as the administration shows it (like shownInstall): a running phase older
// than companionStaleAfter (or without a start) while the updater does not answer was interrupted
// and counts as failed without a code.
func (s *Service) shownOrder(ctx context.Context, o updater.CompanionOrder) updater.CompanionOrder {
	if o.Phase.Running() && (o.StartedAt.IsZero() || s.now().Sub(o.StartedAt) >= companionStaleAfter) && !s.updaterAvailable(ctx) {
		o.Message = fmt.Sprintf("the order stopped during the phase %s and the updater companion does not answer; "+
			"check COMPOSE_FILE in the env file", o.Phase)
		o.Phase, o.Code = updater.CompanionFailed, ""
	}
	return o
}

// companionOrder reads multicast.json; false when it is missing, unreadable or too large, names an
// unknown phase or direction, or holds no order yet. A failure is logged once until it reads again.
func (s *Service) companionOrder(ctx context.Context) (updater.CompanionOrder, bool) {
	u := &s.ops.updater
	if u.dir == "" {
		return updater.CompanionOrder{}, false
	}
	var o updater.CompanionOrder
	err := updater.ReadJSON(filepath.Join(u.dir, updater.MulticastFile), &o)
	if errors.Is(err, fs.ErrNotExist) {
		return updater.CompanionOrder{}, false
	}
	idle := err == nil && o.Phase == updater.CompanionIdle
	if err == nil && !idle && !knownOrder(o) {
		err = fmt.Errorf("read %s: unknown phase %q or direction %q", updater.MulticastFile,
			truncateRunes(string(o.Phase), 40), truncateRunes(string(o.Direction), 40))
	}
	u.companion.orderMu.Lock()
	defer u.companion.orderMu.Unlock()
	if err != nil {
		if !u.companion.orderBad {
			s.log.WarnContext(ctx, "multicast order of the updater unreadable", "err", err)
		}
		u.companion.orderBad = true
		return updater.CompanionOrder{}, false
	}
	u.companion.orderBad = false
	return o, !idle
}

// companionState is the answer of GET /multicast that belongs to the last order, from a cache of
// updaterProbeTTL. One probe runs at a time, in the background; the reads wait for it until it has
// run for companionProbeWait. Without an answer by then the last one counts, and before the first
// a reachable updater is busy: only one that does not answer at all is missing.
func (s *Service) companionState(ctx context.Context, order orderMark) companionAnswer {
	none := companionAnswer{configured: model.LiveMulticastUnknown, state: model.LiveSwitchMissing}
	if s.ops.updater.url == "" {
		return none
	}
	c := &s.ops.updater.companion
	c.probeMu.Lock()
	if c.order != order { // an answer from before the order began or ended counts no more
		c.forgetLocked()
		c.order = order
	}
	if !c.probedAt.IsZero() && s.now().Sub(c.probedAt) < updaterProbeTTL {
		defer c.probeMu.Unlock()
		return c.answer
	}
	if c.probing == nil {
		c.probing, c.probeStarted = make(chan struct{}), time.Now()
		go s.probeCompanion(context.WithoutCancel(ctx), c.generation, c.probing)
	}
	done, wait := c.probing, c.probeWait-time.Since(c.probeStarted)
	c.probeMu.Unlock()
	timer := time.NewTimer(max(wait, 0))
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	case <-ctx.Done():
	}
	var last companionAnswer
	c.probeMu.Lock()
	fresh := false
	if c.order == order {
		last, fresh = c.answer, !c.probedAt.IsZero() && s.now().Sub(c.probedAt) < updaterProbeTTL
	}
	c.probeMu.Unlock()
	switch {
	case fresh:
		return last
	case !s.updaterAvailable(ctx):
		return none
	case last.state != "":
		return last
	}
	return companionAnswer{configured: model.LiveMulticastUnknown, state: model.LiveSwitchRefuses, code: string(updater.CodeBusy)}
}

// probeCompanion asks GET /multicast once and closes done. It stores the answer unless the updater
// gave none in time, or the generation is over (forgetLocked).
func (s *Service) probeCompanion(ctx context.Context, generation uint64, done chan struct{}) {
	defer close(done)
	c := &s.ops.updater.companion
	ctx, cancel := context.WithTimeout(ctx, c.probeTimeout)
	defer cancel()
	a, answered := s.askCompanion(ctx)
	c.probeMu.Lock()
	defer c.probeMu.Unlock()
	if c.generation != generation {
		return
	}
	c.probing = nil
	if answered {
		c.probedAt, c.answer = s.now(), a
	}
}

// askCompanion maps GET /multicast: 200 is ready or refuses, 404 an updater from before concept 33
// (outdated), everything else no updater (missing). It returns false when the time ran out.
func (s *Service) askCompanion(ctx context.Context) (companionAnswer, bool) {
	a := companionAnswer{configured: model.LiveMulticastUnknown, state: model.LiveSwitchMissing}
	resp, err := s.callUpdater(ctx, http.MethodGet, updater.PathMulticast)
	if err != nil {
		s.log.DebugContext(ctx, "updater not reached", "err", err)
		return a, !timedOut(err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		a.state = model.LiveSwitchOutdated
		return a, true
	default:
		s.log.DebugContext(ctx, "updater multicast state refused", "status", resp.StatusCode)
		return a, true
	}
	var st updater.CompanionStatus
	if err := decodeAnswer(resp.Body, &st); err != nil {
		if timedOut(err) {
			return a, false
		}
		s.log.WarnContext(ctx, "updater multicast state unreadable", "err", err)
		return a, true
	}
	a.configured, a.state = model.LiveMulticastNo, model.LiveSwitchReady
	if st.Configured {
		a.configured = model.LiveMulticastYes
	}
	if st.Refusal != "" {
		a.state, a.code, a.message = model.LiveSwitchRefuses, refusalCode(st.Refusal), updaterText(st.RefusalMessage)
	}
	if st.Refusal == updater.CodeNoComposeLabels {
		a.configured = model.LiveMulticastUnknown // the updater found no compose project to look at
	}
	return a, true
}

// timedOut reports whether err says that no answer came in time, not that there is no updater.
func timedOut(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// forgetCompanionProbe makes the next companionState ask again.
func (s *Service) forgetCompanionProbe() {
	c := &s.ops.updater.companion
	c.probeMu.Lock()
	c.forgetLocked()
	c.probeMu.Unlock()
}

// forgetLocked drops the last answer and that of a probe that runs. The caller holds probeMu.
func (c *companionLink) forgetLocked() {
	c.generation++
	c.probedAt, c.answer, c.probing = time.Time{}, companionAnswer{}, nil
}

// decodeAnswer decodes an answer of the updater, at most updater.MaxFileBytes.
func decodeAnswer(r io.Reader, v any) error {
	data, err := io.ReadAll(io.LimitReader(r, updater.MaxFileBytes+1))
	if err != nil {
		return err
	}
	if len(data) > updater.MaxFileBytes {
		return updater.ErrTooLarge
	}
	return json.Unmarshal(data, v)
}

// refusalCode is the updater's code in the contract's form, companionRefused when it has another.
func refusalCode(c updater.Code) string {
	if !problemCode.MatchString(string(c)) {
		return companionRefused
	}
	return string(c)
}

// updaterText is a message of the updater as the API may carry it.
func updaterText(m string) string { return logging.RedactString(truncateRunes(m, 500)) }

// knownOrder reports whether o is an order with a phase and a direction of the protocol.
func knownOrder(o updater.CompanionOrder) bool {
	return (o.Phase.Running() || o.Phase.Final()) &&
		(o.Direction == updater.CompanionOn || o.Direction == updater.CompanionOff)
}

func orderOf(o updater.CompanionOrder) model.LiveMulticastOrder {
	out := model.LiveMulticastOrder{Direction: string(o.Direction), Phase: string(o.Phase), Message: updaterText(o.Message)}
	if problemCode.MatchString(string(o.Code)) { // the contract's form of a code
		out.Code = string(o.Code)
	}
	if !o.StartedAt.IsZero() {
		t := o.StartedAt.UTC()
		out.StartedAt = &t
	}
	if !o.FinishedAt.IsZero() {
		t := o.FinishedAt.UTC()
		out.FinishedAt = &t
	}
	return out
}
