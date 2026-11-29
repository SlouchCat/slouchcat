package transcode

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"
)

// The budget interface of live TV (concept 28, architecture T-13, 7.6 and 8.1, AK-L-077): a live
// session reserves units for its transcode, rebooks them when its output changes (another
// channel, quality or audio track, a new ffmpeg run) and releases them when it ends. The
// reservation belongs to the session, not to a process: a new run starts before the old one has
// ended, and switching channels never queues behind a dying ffmpeg.
//
// The rules of file playback stay as they are; live adds four:
//
//  1. Live transcodes hold together at most their share of the budget (live_config
//     transcode_share_pct, default half; SetLiveShare). The share is a cap, not a minimum: file
//     playback may take the whole budget.
//  2. A reservation that alone exceeds the budget or the share is admitted when nothing else holds
//     units (the existing rule of Start); while no file session holds units the share is never
//     smaller than the cost of the reservation (04 7.6, the small software budget).
//  3. Live never preempts or stops a file session; it preempts download leases like a file Start
//     (newest first). File Starts that wait go first: a live reservation waits behind them.
//  4. A new reservation and an increase wait up to admitWait (10 s) in arrival order, then
//     ErrBusy; a decrease and a release never wait. Live borrows no units beyond its share
//     (E-28-14 (a)).

// defaultLiveShare is the share of the budget live transcodes may hold together (04 14.7).
const defaultLiveShare = 0.5

// Admission costs of the live outputs (04 7.1, 14.7): the audio transcode with copied video
// counts like the audio-only work of file playback; a video transcode costs what a file transcode
// to the same output size costs (LiveCost).
const (
	LiveCostAudio = costAudioOnly
)

// ErrReservationReleased is returned by Rebook after Release.
var ErrReservationReleased = errors.New("live reservation released")

// SetLiveShare sets the share of the budget live transcodes may hold together, in percent from
// 0 to 100 (live_config.transcode_share_pct). 0 admits no live transcode. Lowering the share ends
// no reservation; new ones and increases wait for room under the new share.
func (m *Manager) SetLiveShare(pct int) error {
	if pct < 0 || pct > 100 {
		return fmt.Errorf("live share %d %% out of range 0..100", pct)
	}
	m.mu.Lock()
	m.liveShare = float64(pct) / 100
	m.wakeLocked()
	m.mu.Unlock()
	return nil
}

// LiveReservation holds budget units for the transcode of one live session.
type LiveReservation struct {
	m        *Manager
	owner    string
	cost     float64 // under m.mu
	released bool    // under m.mu
}

// ReserveLive reserves cost units for the live session owner (its ULID). It waits up to 10 s for
// room (see the rules above) and then returns ErrBusy; with a share of 0 it returns ErrBusy at
// once. Cancelling ctx ends the wait with ctx's error.
func (m *Manager) ReserveLive(ctx context.Context, owner string, cost float64) (*LiveReservation, error) {
	if !validID.MatchString(owner) {
		return nil, fmt.Errorf("invalid live session id %q", owner)
	}
	if math.IsNaN(cost) || cost <= 0 {
		return nil, fmt.Errorf("invalid live cost %v", cost)
	}
	r := &LiveReservation{m: m, owner: owner}
	if err := m.admitLive(ctx, r, cost); err != nil {
		return nil, err
	}
	m.log.Info("live transcode reserved", "session", owner, "cost", cost)
	return r, nil
}

// Cost returns the units the reservation holds now (0 after Release).
func (r *LiveReservation) Cost() float64 {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	return r.cost
}

// Rebook changes the units of the reservation to cost (the next output of the same session). A
// decrease takes effect at once; an increase waits like ReserveLive and on ErrBusy or a cancelled
// ctx leaves the reservation as it was.
func (r *LiveReservation) Rebook(ctx context.Context, cost float64) error {
	if math.IsNaN(cost) || cost <= 0 {
		return fmt.Errorf("invalid live cost %v", cost)
	}
	m := r.m
	m.mu.Lock()
	switch {
	case r.released:
		m.mu.Unlock()
		return ErrReservationReleased
	case cost <= r.cost:
		m.liveUsed -= r.cost - cost
		r.cost = cost
		m.wakeLocked()
		m.mu.Unlock()
		return nil
	}
	m.mu.Unlock()
	return m.admitLive(ctx, r, cost)
}

// Release returns the units; it is idempotent.
func (r *LiveReservation) Release() {
	m := r.m
	m.mu.Lock()
	defer m.mu.Unlock()
	if r.released {
		return
	}
	r.released = true
	m.liveUsed -= r.cost
	if m.liveUsed < 1e-9 {
		m.liveUsed = 0
	}
	m.liveCount--
	r.cost = 0
	m.wakeLocked()
}

// admitLive gives r (new: cost 0 and not counted yet) cost units, waiting as the rules say.
func (m *Manager) admitLive(ctx context.Context, r *LiveReservation, cost float64) error {
	timer := time.NewTimer(m.admitWait)
	defer timer.Stop()
	var w *admission
	m.mu.Lock()
	defer m.mu.Unlock()
	for {
		switch {
		case m.closed:
			m.leaveLiveLocked(w)
			return ErrClosed
		case r.released:
			m.leaveLiveLocked(w)
			return ErrReservationReleased
		case m.liveShare <= 0:
			m.leaveLiveLocked(w)
			return ErrBusy
		}
		others := m.liveUsed - r.cost // the other live reservations
		inUse := m.used + others
		limit := m.liveShare * m.budget
		if m.used == 0 {
			limit = max(limit, cost)
		}
		fits := func(held float64) bool {
			return held == 0 || (held+cost <= m.budget && others+cost <= limit)
		}
		first := (len(m.liveWaiting) == 0 || m.liveWaiting[0] == w) && len(m.waiting) == 0
		if first && fits(inUse+m.leaseUnitsLocked(false)) {
			m.leaveLiveLocked(w)
			if r.cost == 0 {
				m.liveCount++
			}
			m.liveUsed += cost - r.cost
			r.cost = cost
			return nil
		}
		if first && fits(inUse) {
			// Without the download leases there is room: live playback has priority over them.
			m.preemptLocked(func(leases float64) bool { return fits(inUse + leases) })
		}
		if w == nil {
			w = &admission{cost: cost}
			m.liveWaiting = append(m.liveWaiting, w)
		}
		freed := m.freed
		m.mu.Unlock()
		var err error
		select {
		case <-ctx.Done():
			err = ctx.Err()
		case <-timer.C:
			m.log.Warn("transcode budget exhausted for live", "session", r.owner, "cost", cost, "budget", m.budget)
			err = ErrBusy
		case <-freed:
		}
		m.mu.Lock()
		if err != nil {
			m.leaveLiveLocked(w)
			return err
		}
	}
}

// leaveLiveLocked removes w (nil: nothing) from the live queue and wakes the other waiters.
func (m *Manager) leaveLiveLocked(w *admission) {
	if w == nil {
		return
	}
	for i, x := range m.liveWaiting {
		if x == w {
			m.liveWaiting = append(m.liveWaiting[:i], m.liveWaiting[i+1:]...)
			break
		}
	}
	m.wakeLocked()
}
