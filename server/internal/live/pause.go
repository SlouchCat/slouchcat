package live

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/compat"
	"github.com/slouchcat/slouchcat/server/internal/live/pause"
	"github.com/slouchcat/slouchcat/server/internal/live/ts"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The pause over the server (concept 31 package 11, plan step K2, decisions D2 to D9, D12, D13).
// A player that pauses gets a tap: a reader of its own on the output the device got (the ring of
// its fetch for an app, the segments of its conversion for the browser) that writes into a spool
// of the pause store from the last position sent on (D2). The device then gets nothing (paused);
// after «playing» it reads the spool behind live while the tap writes on (behind). In the state
// live nothing of this runs: no tap, no file, no lookup on the path of the reception (K31-N-04).

const (
	// pauseBeat is how long a pause lives without a sign of life (setLivePause, a running stream
	// of it, a playlist or segment of it; D6).
	pauseBeat = 90 * time.Second
	// pauseLead is how far ahead of real time a stream plays the spool (D4).
	pauseLead = 2 * time.Second
	// pauseAccountMax is the most pauses of one account at the same time (D12).
	pauseAccountMax = 4
	// Bounds and defaults of the settings (contract LiveSettings).
	pauseMinutesDef  = 30
	pauseMinutesMax  = 240
	pauseBudgetGbDef = 10
	pauseBudgetGbMin = 1
	pauseBudgetGbMax = 2000
)

// Why a pause ended, for the log (numbers and states only, rule 10).
const (
	pauseEndLive    = "live"     // the player asked for live
	pauseEndChannel = "channel"  // the player watches another channel
	pauseEndBeat    = "beat"     // no sign of life for pauseBeat
	pauseEndStale   = "stale"    // stopped and paused longer than its most minutes (D8)
	pauseEndPlayed  = "played"   // its store was played out after it stopped
	pauseEndViewer  = "viewer"   // the fetch or the browser ended before the tap ran, or the browser ended
	pauseEndRights  = "rights"   // an End hook or the recheck (D7)
	pauseEndStopped = "stopped"  // the service stops
	pauseEndFailed  = "handover" // the tap could not start
)

// errPauseEnded ends the serving of a pause that ended; the fetch ends cleanly.
var errPauseEnded = errors.New("live: the pause ended")

// WithPauseStore sets the pause store and the library roots its folder is checked against before
// every pause (D11); without it every pause is refused as off.
func WithPauseStore(st *pause.Store, roots func(context.Context) ([]string, error)) Option {
	return func(o *options) { o.pauseStore, o.pauseRoots = st, roots }
}

// livePause is the pause of one player on one channel (D3). The tap writes, the device reads.
type livePause struct {
	key     playerKey
	who     watcher // session, account, profile and channel, for End hooks and the recheck
	sp      *pause.Spool
	max     time.Duration
	b       *browser      // the browser of a pause of the browser, nil for an app
	gone    chan struct{} // closed when the pause ended
	started chan struct{} // closed when the tap runs or the pause ended (the handover of an app)
	deleted chan struct{} // closed when the spool is closed and its folder removed
	once    sync.Once     // closes started

	mu        sync.Mutex
	state     string // model.LivePausePaused or model.LivePauseBehind
	tapping   bool
	tapCancel context.CancelFunc
	tapDone   chan struct{}
	end       string    // "" while the tap writes, else model.LivePauseEnd*
	endAt     time.Time // when the tap stopped
	beat      time.Time // the last sign of life
	readers   int       // streams that serve the pause now (an open stream is a sign of life)
	grown     chan struct{}
	tapAt     time.Duration // stream time of the newest append
	tapWall   time.Time     // when it was appended
	readAt    time.Duration // stream time of the position the device got last
	timer     *time.Timer
	ended     bool
	// The read position of an app (D5 needs it beyond one fetch): entry and byte offset; -1 is
	// the start of the entry after its tables.
	rIdx, rOff int64
	// A pause of the browser: the newest segment delivered, the generation, discontinuity
	// number and target duration of the conversion at the tap's start.
	sent   int64
	gen    int
	disc   int64
	target int
}

// view is the answer of setLivePause.
func (p *livePause) view(now time.Time) model.LivePause {
	st := p.sp.Stats()
	p.mu.Lock()
	defer p.mu.Unlock()
	return model.LivePause{State: p.state, BehindSeconds: wholeSeconds(p.behindLocked(now)),
		StoredSeconds: wholeSeconds(st.Stored), End: p.end}
}

// behindLocked is the distance to live: the stream time live reached (the newest append plus the
// time since) minus the stream time the device got last.
func (p *livePause) behindLocked(now time.Time) time.Duration {
	return max(p.tapAt+now.Sub(p.tapWall)-p.readAt, 0)
}

// grewLocked records an append at stream time at and wakes the readers.
func (p *livePause) grewLocked(at time.Duration, now time.Time) {
	p.tapAt, p.tapWall = at, now
	close(p.grown)
	p.grown = make(chan struct{})
}

// wholeSeconds rounds up: any distance to live is at least one second (0 means live).
func wholeSeconds(d time.Duration) int {
	if d <= 0 {
		return 0
	}
	return int(math.Ceil(d.Seconds()))
}

// lostPause marks a pause of a player on a channel that the server ended on its own (no sign of
// life, stale, played out, the viewer ended). Until the device takes it as lost («live», «playing»,
// a new stream of an app) or for pauseBeat, «paused» answers live with the end of the pause instead
// of starting a new one at a position the device left long ago: a device in a pause sends a sign of
// life at least once per pauseBeat, so a «paused» within it is one.
type lostPause struct {
	chID int64
	end  string
	at   time.Time
}

// takeLost returns and removes the mark of the player on the channel, if it is recent.
func (s *Service) takeLost(pk playerKey, channelID int64) (lostPause, bool) {
	s.pmu.Lock()
	defer s.pmu.Unlock()
	l, ok := s.lost[pk]
	delete(s.lost, pk)
	return l, ok && l.chID == channelID && s.now().Sub(l.at) < pauseBeat
}

// markLost marks a pause the server ended on its own and drops the marks older than pauseBeat.
func (s *Service) markLost(p *livePause, end string) {
	now := s.now()
	s.pmu.Lock()
	defer s.pmu.Unlock()
	for k, l := range s.lost {
		if now.Sub(l.at) >= pauseBeat {
			delete(s.lost, k)
		}
	}
	s.lost[p.key] = lostPause{chID: p.who.channelID, end: end, at: now}
}

// forgetLost removes the mark of the player: the device took its pause as lost.
func (s *Service) forgetLost(pk playerKey) {
	s.pmu.Lock()
	delete(s.lost, pk)
	s.pmu.Unlock()
}

// appFetch is a running stream of an app, registered for setLivePause: kick ends its running
// phase (live, paused or behind), so it decides anew.
type appFetch struct {
	key  playerKey
	chID int64
	kick context.CancelFunc // guarded by Service.pmu
}

// media is what a fetch of an app holds of its channel: the viewer it serves and the viewers and
// holds behind it. A pause takes the viewers over (D8); the holds of the neighbours end with it.
type media struct {
	out     *viewer
	viewers []*viewer
	holds   []func()
}

func (m *media) release() {
	for i := len(m.holds) - 1; i >= 0; i-- {
		m.holds[i]()
	}
	m.holds = nil
}

func (m *media) close() {
	if m == nil {
		return
	}
	m.release()
	for i := len(m.viewers) - 1; i >= 0; i-- {
		m.viewers[i].close()
	}
	m.viewers = nil
}

// pauseOf returns the pause of the player on the channel, or nil.
func (s *Service) pauseOf(pk playerKey, channelID int64) *livePause {
	s.pmu.Lock()
	defer s.pmu.Unlock()
	if p := s.pauses[pk]; p != nil && p.who.channelID == channelID {
		return p
	}
	return nil
}

// pauseFor returns the pause of the player on the channel for a request of it, a sign of life;
// a pause of the player on another channel ends (D7). browser selects the pauses of the browser.
func (s *Service) pauseFor(pk playerKey, channelID int64, browser bool) *livePause {
	s.pmu.Lock()
	p := s.pauses[pk]
	s.pmu.Unlock()
	switch {
	case p == nil:
		return nil
	case p.who.channelID != channelID:
		s.endPause(p, pauseEndChannel)
		return nil
	case (p.b != nil) != browser:
		return nil
	}
	p.mu.Lock()
	p.beat = s.now()
	p.mu.Unlock()
	return p
}

// SetPause answers setLivePause (D3, D12, D13): only for the running stream or browser of the
// player on the channel, else model.ErrNotFound; a new pause refused is
// *model.LivePauseUnavailableError.
func (s *Service) SetPause(ctx context.Context, r *http.Request, session model.Session, channelID int64, want string) (model.LivePause, error) {
	switch want {
	case model.LivePausePaused, model.LivePausePlaying, model.LivePauseLive:
	default:
		return model.LivePause{}, (&model.ValidationError{}).Add("state", "invalid_value")
	}
	ch, err := s.admitChannel(r, session, channelID)
	if err != nil {
		return model.LivePause{}, err
	}
	pk := playerOf(r, session)
	p := s.pauseFor(pk, ch.id, false)
	if p == nil {
		p = s.pauseFor(pk, ch.id, true)
	}
	s.pmu.Lock()
	f := s.fetches[pk]
	s.pmu.Unlock()
	if f != nil && f.chID != ch.id {
		f = nil
	}
	var b *browser
	if f == nil {
		s.hmu.Lock()
		b = s.browsers[pk]
		s.hmu.Unlock()
		if b != nil && (b.ch.id != ch.id || !b.alive()) {
			b = nil
		}
	}
	if p == nil && f == nil && b == nil {
		return model.LivePause{}, model.ErrNotFound
	}
	live := model.LivePause{State: model.LivePauseLive}
	switch want {
	case model.LivePauseLive:
		s.forgetLost(pk)
		if p != nil {
			s.endPause(p, pauseEndLive)
		}
		return live, nil
	case model.LivePausePlaying:
		s.forgetLost(pk)
		if p == nil {
			return live, nil
		}
		s.setPauseState(p, model.LivePauseBehind)
	default:
		if p == nil {
			// A sign of life of a pause the server ended: it is lost, not a new pause.
			if l, ok := s.takeLost(pk, ch.id); ok {
				live.End = l.end
				return live, nil
			}
			if p, err = s.newPause(ctx, session, pk, ch, f, b, s.deviceAt(r)); err != nil {
				return model.LivePause{}, err
			}
		} else {
			s.setPauseState(p, model.LivePausePaused)
		}
	}
	return p.view(s.now()), nil
}

// setPauseState switches a pause between paused and behind and wakes its stream.
func (s *Service) setPauseState(p *livePause, state string) {
	p.mu.Lock()
	changed := p.state != state
	p.state = state
	p.mu.Unlock()
	if changed {
		s.kickFetch(p.key, p.who.channelID)
	}
}

// kickFetch ends the running phase of the stream of the player on the channel.
func (s *Service) kickFetch(pk playerKey, channelID int64) {
	s.pmu.Lock()
	defer s.pmu.Unlock()
	if f := s.fetches[pk]; f != nil && f.chID == channelID && f.kick != nil {
		f.kick()
	}
}

// newPause starts a pause: the checks of D12 and D13, the spool, then the tap. An app's fetch
// starts its tap itself at its last position sent (the handover); the browser's tap starts here,
// after its last segment delivered.
func (s *Service) newPause(ctx context.Context, session model.Session, pk playerKey, ch *channel, f *appFetch, b *browser, device netip.Addr) (*livePause, error) {
	s.pmu.Lock()
	most := s.pauseMax
	s.pmu.Unlock()
	st := s.o.pauseStore
	if st == nil || most <= 0 {
		return nil, &model.LivePauseUnavailableError{Reason: model.LivePauseOff}
	}
	if s.accountPauses(session.Account.ID) >= pauseAccountMax {
		return nil, &model.LivePauseUnavailableError{Reason: model.LivePauseLimit}
	}
	var roots []string
	if s.o.pauseRoots != nil {
		var err error
		if roots, err = s.o.pauseRoots(ctx); err != nil {
			return nil, fmt.Errorf("live: library roots for the pause: %w", err)
		}
	}
	kind := pause.KindTS
	if f == nil {
		kind = pause.KindSegments
	}
	sp, err := st.NewSpool(kind, most, roots)
	switch {
	case errors.Is(err, pause.ErrUnusable):
		return nil, &model.LivePauseUnavailableError{Reason: model.LivePauseUnusable}
	case errors.Is(err, pause.ErrFull):
		return nil, &model.LivePauseUnavailableError{Reason: model.LivePauseFull}
	case err != nil:
		return nil, fmt.Errorf("live: pause store: %w", err)
	}
	now := s.now()
	p := &livePause{key: pk, sp: sp, max: most, b: b, gone: make(chan struct{}), started: make(chan struct{}),
		deleted: make(chan struct{}), state: model.LivePausePaused, beat: now, grown: make(chan struct{}),
		tapWall: now, rIdx: 0, rOff: -1, sent: -1,
		who: watcher{sessionID: session.ID, accountID: session.Account.ID, profile: session.Profile, channelID: ch.id, player: pk, device: device}}
	s.pmu.Lock()
	if cur := s.pauses[pk]; cur != nil || s.accountPausesLocked(session.Account.ID) >= pauseAccountMax || s.pauseStopped {
		s.pmu.Unlock()
		go func() { _ = sp.Close() }()
		if cur != nil && cur.who.channelID == ch.id {
			return cur, nil // a second pause of the player at the same time: it is the one
		}
		return nil, &model.LivePauseUnavailableError{Reason: model.LivePauseLimit}
	}
	s.pauses[pk] = p
	p.timer = time.AfterFunc(pauseBeat, func() { s.checkPause(p) })
	if f != nil && f.kick != nil {
		f.kick() // the fetch hands its viewers over at its last position sent (handOver)
	}
	s.pmu.Unlock()
	s.log.Info("live pause started", "channel_id", ch.id, "browser", b != nil, "max_seconds", int(most/time.Second))
	if b != nil {
		s.startSegmentTap(p, b)
		return p, nil
	}
	select {
	case <-p.started:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	p.mu.Lock()
	ok := p.tapping && !p.ended
	p.mu.Unlock()
	if !ok {
		return nil, model.ErrNotFound // the stream ended before it handed over
	}
	return p, nil
}

func (s *Service) accountPauses(accountID int64) int {
	s.pmu.Lock()
	defer s.pmu.Unlock()
	return s.accountPausesLocked(accountID)
}

func (s *Service) accountPausesLocked(accountID int64) int {
	n := 0
	for _, p := range s.pauses {
		if p.who.accountID == accountID {
			n++
		}
	}
	return n
}

// checkPause is the timer of a pause: no sign of life for pauseBeat ends it (D6), and so does a
// stopped pause that stands paused longer than its most minutes (D8).
func (s *Service) checkPause(p *livePause) {
	p.mu.Lock()
	if p.ended {
		p.mu.Unlock()
		return
	}
	now := s.now()
	if p.readers > 0 {
		p.beat = now // an open stream is a sign of life
	}
	wait, why := pauseBeat-now.Sub(p.beat), pauseEndBeat
	if p.end != "" && p.state == model.LivePausePaused {
		if left := p.max - now.Sub(p.endAt); left < wait {
			wait, why = left, pauseEndStale
		}
	}
	if wait > 0 {
		p.timer.Reset(wait)
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
	s.endPause(p, why)
}

// endPause ends a pause once (D7): its tap stops, its stream ends, its spool is closed and its
// folder removed in the background. It returns the channel closed when the folder is gone.
func (s *Service) endPause(p *livePause, why string) <-chan struct{} {
	s.pmu.Lock()
	if s.pauses[p.key] == p {
		delete(s.pauses, p.key)
	}
	s.pmu.Unlock()
	p.mu.Lock()
	if p.ended {
		p.mu.Unlock()
		return p.deleted
	}
	p.ended = true
	if p.timer != nil {
		p.timer.Stop()
	}
	close(p.gone)
	cancel, done, held := p.tapCancel, p.tapDone, p.end == ""
	started, end := p.tapping, p.end
	p.mu.Unlock()
	if started && why != pauseEndLive && why != pauseEndChannel {
		s.markLost(p, end)
	}
	p.once.Do(func() { close(p.started) })
	if cancel != nil {
		cancel()
	}
	s.kickFetch(p.key, p.who.channelID)
	if p.b != nil {
		// After «live» a browser that still holds its conversion plays on live; otherwise it ends.
		if why == pauseEndLive && held && p.b.unpause() {
			p.b.touch()
		} else {
			p.b.cancel()
		}
	}
	st := p.sp.Stats()
	s.log.Info("live pause ended", "channel_id", p.who.channelID, "reason", why, "stored_seconds", wholeSeconds(st.Stored),
		"bytes", st.Bytes)
	go func() {
		if done != nil {
			<-done
		}
		_ = p.sp.Close()
		close(p.deleted)
	}()
	return p.deleted
}

// endPausesWhere ends every pause whose player matches (End hooks, the recheck).
func (s *Service) endPausesWhere(match func(*watcher) bool) {
	s.pmu.Lock()
	var hit []*livePause
	for _, p := range s.pauses {
		if match(&p.who) {
			hit = append(hit, p)
		}
	}
	s.pmu.Unlock()
	for _, p := range hit {
		s.endPause(p, pauseEndRights)
	}
}

// endPauses ends every pause and waits until their folders are gone (Stop).
func (s *Service) endPauses() {
	s.pmu.Lock()
	s.pauseStopped = true
	all := make([]*livePause, 0, len(s.pauses))
	for _, p := range s.pauses {
		all = append(all, p)
	}
	s.pmu.Unlock()
	for _, p := range all {
		<-s.endPause(p, pauseEndStopped)
	}
}

// tapEnded records why the tap of a pause stopped (full or source; "" when the pause ended) and
// wakes the readers: what the spool holds still plays (D8, D9).
func (s *Service) tapEnded(p *livePause, end string) {
	p.mu.Lock()
	if !p.ended && end != "" {
		p.end, p.endAt = end, s.now()
		if p.timer != nil {
			p.timer.Reset(0) // checkPause sets the time of D8
		}
	}
	close(p.grown)
	p.grown = make(chan struct{})
	p.mu.Unlock()
	if end != "" {
		st := p.sp.Stats()
		s.log.Info("live pause store stopped", "channel_id", p.who.channelID, "end", end, "reason", string(st.Reason),
			"stored_seconds", wholeSeconds(st.Stored))
	}
}

// tapEnd maps why a tap stopped: the source (a new generation, the end of the reception or of the
// conversion, D9) or full (the store stopped, or the tap fell out of the ring, D8); "" when the
// pause ended.
func tapEnd(err error) string {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, pause.ErrClosed):
		return ""
	case errors.Is(err, errPauseSource):
		return model.LivePauseEndSource
	}
	return model.LivePauseEndFull
}

// errPauseSource: the source changed its generation or ended while a tap wrote.
var errPauseSource = errors.New("live: the source of the pause changed")

// --- apps --------------------------------------------------------------------------------------

// handOver starts the tap of a pause of an app with the viewers of its fetch, at the position it
// sent last (D2); false when the pause ended or runs a tap already.
func (s *Service) handOver(p *livePause, own *media) bool {
	p.mu.Lock()
	if p.ended || p.tapping || p.b != nil {
		p.mu.Unlock()
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	at := own.out.streamAt()
	p.tapping, p.tapCancel, p.tapDone = true, cancel, make(chan struct{})
	p.readAt, p.tapAt, p.tapWall = at, at, s.now()
	p.mu.Unlock()
	own.release() // a paused device zaps nowhere: its neighbours are free
	go s.runTSTap(ctx, p, own)
	p.once.Do(func() { close(p.started) })
	return true
}

// runTSTap copies the ring of the fetch's output into the spool until the pause ends, the spool
// stops or the source changes; then it gives the viewers back (D8: reception and conversion are
// free, what the spool holds stays).
func (s *Service) runTSTap(ctx context.Context, p *livePause, own *media) {
	defer close(p.tapDone)
	buf := copyPool.Get().(*[copyChunk]byte) //nolint:forcetypeassert // the pool holds only buffers
	defer copyPool.Put(buf)
	var tables []byte
	var end string
	for {
		run, tbl, err := own.out.tapRead(ctx, buf[:], tables)
		if err != nil {
			end = tapEnd(err)
			break
		}
		if tbl != nil {
			tables = tbl
			p.sp.SetTables(tbl)
		}
		if len(run.Data) == 0 {
			continue
		}
		if err := p.sp.AppendTS(run); err != nil {
			end = tapEnd(err)
			break
		}
		p.mu.Lock()
		p.grewLocked(run.At, s.now())
		p.mu.Unlock()
	}
	own.close()
	s.tapEnded(p, end)
}

// streamAt is the stream time of the viewer's read position (the ring's newest when it is not
// held).
func (v *viewer) streamAt() time.Duration {
	r := v.r
	r.mu.RLock()
	defer r.mu.RUnlock()
	if v.pos < r.tail || v.pos >= r.head || len(r.blocks) == 0 {
		return r.now
	}
	return r.blocks[(v.pos-r.blocks[0].first)/blockPackets].at
}

// tapRead reads the next packets of the ring for a tap: a run from the read pointer with the
// stream time of its block and its access points, and the programme tables when they differ from
// tables. It waits for data; errPauseSource for a new generation or the end of the reception,
// errOverrun for a tap that fell out of the ring.
func (v *viewer) tapRead(ctx context.Context, p []byte, tables []byte) (pause.TSRun, []byte, error) {
	for {
		if err := ctx.Err(); err != nil {
			return pause.TSRun{}, nil, err
		}
		r := v.r
		r.mu.RLock()
		var err error
		switch {
		case r.ended, r.gen != v.gen:
			err = errPauseSource
		case v.pos < r.tail:
			err = errOverrun
		}
		if err != nil {
			r.mu.RUnlock()
			return pause.TSRun{}, nil, err
		}
		var tbl []byte
		if len(r.tables) > 0 && !bytes.Equal(r.tables, tables) {
			tbl = bytes.Clone(r.tables)
		}
		var run pause.TSRun
		if v.pos < r.head {
			b := r.blocks[(v.pos-r.blocks[0].first)/blockPackets]
			n, next := r.copyLocked(p, v.pos)
			run = pause.TSRun{First: v.pos, At: b.at, Data: p[:n]}
			for _, e := range r.raps {
				if e.num >= v.pos && e.num < next {
					run.RAPs = append(run.RAPs, pause.RAP{Packet: e.num, At: e.at})
				}
			}
			v.pos = next
		}
		ch := r.changed
		r.mu.RUnlock()
		if len(run.Data) > 0 || tbl != nil {
			return run, tbl, nil
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return pause.TSRun{}, nil, ctx.Err()
		}
	}
}

// serveApp serves an admitted fetch of an app until it ends: live from own (nil for a fetch that
// continues a pause, D5), paused or behind from the pause of its player. A pause takes own over;
// when the pause ended the fetch ends cleanly and the device fetches live again.
func (s *Service) serveApp(ctx context.Context, w http.ResponseWriter, wt *watcher, pk playerKey, chID int64, own *media) error {
	f := &appFetch{key: pk, chID: chID}
	s.pmu.Lock()
	s.fetches[pk] = f
	s.pmu.Unlock()
	rd := &pauseReader{fresh: own == nil}
	defer func() {
		rd.close()
		s.pmu.Lock()
		if s.fetches[pk] == f {
			delete(s.fetches, pk)
		}
		p := s.pauses[pk]
		s.pmu.Unlock()
		if own != nil && p != nil && p.who.channelID == chID {
			p.mu.Lock()
			pending := !p.tapping
			p.mu.Unlock()
			if pending { // asked to pause, but the fetch ended before it handed over
				s.endPause(p, pauseEndViewer)
			}
		}
		own.close()
	}()
	credit := func(int) { s.credit(wt) }
	for {
		phase, kick := context.WithCancel(ctx)
		s.pmu.Lock()
		f.kick = kick
		var p *livePause
		if cur := s.pauses[pk]; cur != nil && cur.who.channelID == chID {
			p = cur
		}
		s.pmu.Unlock()
		var err error
		switch {
		case p == nil && own == nil:
			kick()
			return nil
		case p == nil:
			err = own.out.serve(phase, w, credit)
		default:
			if own != nil && s.handOver(p, own) {
				own = nil
			}
			err = s.servePause(phase, w, p, rd, credit)
		}
		kick()
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, errPauseEnded):
		case phase.Err() != nil && errors.Is(err, context.Canceled):
		default:
			return err
		}
	}
}

// pauseReader is the reading side of one stream of a pause: the open file of the spool and the
// anchor of the real-time pace (D4).
type pauseReader struct {
	f        *os.File
	fIdx     int64
	anchored bool
	wall     time.Time
	at       time.Duration
	// fresh: the stream continues a pause it did not start (D5): it starts at the access point
	// before the last position sent, with the programme tables first.
	fresh  bool
	tables []byte
}

func (rd *pauseReader) close() {
	if rd.f != nil {
		_ = rd.f.Close()
		rd.f = nil
	}
}

// servePause serves a pause until its phase ends: one null packet per second while it is paused,
// the spool behind live in real time once it plays (D3, D4). errPauseEnded when the pause ended
// or was played out.
func (s *Service) servePause(ctx context.Context, w http.ResponseWriter, p *livePause, rd *pauseReader, credit func(int)) error {
	p.mu.Lock()
	p.readers++
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.readers--
		p.beat = s.now()
		p.mu.Unlock()
	}()
	rc := http.NewResponseController(w)
	buf := copyPool.Get().(*[copyChunk]byte) //nolint:forcetypeassert // the pool holds only buffers
	defer copyPool.Put(buf)
	null := ts.NullPacket()
	t := time.NewTimer(keepAliveEvery)
	defer t.Stop()
	for {
		p.mu.Lock()
		state, ended, grown := p.state, p.ended, p.grown
		p.mu.Unlock()
		if ended {
			return errPauseEnded
		}
		wait := keepAliveEvery
		if state == model.LivePauseBehind {
			n, w2, err := s.readSpool(p, rd, buf[:])
			switch {
			case err != nil:
				return err
			case n > 0:
				if err := sendTo(rc, w, buf[:n]); err != nil {
					return err
				}
				credit(n)
				t.Reset(keepAliveEvery)
				continue
			case w2 == 0:
				continue
			}
			wait = w2
		} else {
			rd.anchored = false // the pace starts anew when it plays again
			grown = nil
		}
		if wait < keepAliveEvery {
			wt := time.NewTimer(wait)
			select {
			case <-wt.C:
				continue
			case <-grown:
				wt.Stop()
				continue
			case <-p.gone:
				wt.Stop()
				return errPauseEnded
			case <-ctx.Done():
				wt.Stop()
				return ctx.Err()
			}
		}
		select {
		case <-t.C:
			t.Reset(keepAliveEvery)
			if err := sendTo(rc, w, null[:]); err != nil {
				return err
			}
		case <-grown:
		case <-p.gone:
			return errPauseEnded
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// readSpool reads the next bytes of the spool for a stream behind live into buf: whole packets
// up to the real-time pace (D4). n 0 with wait > 0: nothing may or can be sent before wait; n 0 and
// wait 0: read again (the next entry). errPauseEnded once the spool was played out after its tap
// stopped (the pause ends) or was closed.
func (s *Service) readSpool(p *livePause, rd *pauseReader, buf []byte) (int, time.Duration, error) {
	p.mu.Lock()
	idx, off, end := p.rIdx, p.rOff, p.end
	p.mu.Unlock()
	if rd.fresh {
		rd.fresh = false
		idx, off = s.rewind(p, idx, off)
		if e, ok := p.sp.Entry(idx); ok && e.Tables > 0 {
			rd.tables = make([]byte, e.Tables)
			if f, err := p.sp.Open(idx); err == nil {
				_, err = f.ReadAt(rd.tables, 0)
				_ = f.Close()
				if err != nil {
					rd.tables = nil
				}
			}
		}
	}
	if len(rd.tables) > 0 {
		n := copy(buf, rd.tables)
		rd.tables = nil
		return n, 0, nil
	}
	e, ok := p.sp.Entry(idx)
	if !ok {
		st := p.sp.Stats()
		switch {
		case st.Closed:
			return 0, 0, errPauseEnded
		case idx < st.First:
			s.setRead(p, idx, st.First, -1, -1)
			return 0, 0, nil
		case end != "":
			s.endPause(p, pauseEndPlayed)
			return 0, 0, errPauseEnded
		}
		return 0, keepAliveEvery, nil
	}
	if off < 0 {
		off = e.Tables
	}
	if off >= e.Bytes {
		if !e.Sealed && end == "" {
			return 0, keepAliveEvery, nil // the tap writes on
		}
		s.setRead(p, idx, idx+1, -1, -1)
		p.sp.DropFront(idx) // the access point before the position stays for D5 (keepFrom)
		return 0, 0, nil
	}
	now := s.now()
	if !rd.anchored {
		// The pace runs from where the device played last, not from what it got ahead (D4).
		p.mu.Lock()
		played := p.readAt
		p.mu.Unlock()
		rd.anchored, rd.wall, rd.at = true, now, min(played, timeAt(e, off))
	}
	playing := rd.at + now.Sub(rd.wall)
	allowed := playing + pauseLead
	limit := offsetAt(e, allowed)
	if limit <= off {
		return 0, max(timeAt(e, off+pause.PacketSize)-allowed, time.Millisecond), nil
	}
	k := min(limit-off, int64(len(buf)))
	k -= k % pause.PacketSize
	if rd.f == nil || rd.fIdx != idx {
		rd.close()
		f, err := p.sp.Open(idx)
		if err != nil {
			return 0, 0, errPauseEnded
		}
		rd.f, rd.fIdx = f, idx
	}
	n, err := rd.f.ReadAt(buf[:k], off)
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, 0, fmt.Errorf("live: read the pause store: %w", err)
	}
	n -= n % pause.PacketSize
	if n == 0 {
		return 0, keepAliveEvery, nil
	}
	next := off + int64(n)
	s.setRead(p, idx, idx, next, min(playing, timeAt(e, next)))
	if keep := keepFrom(e, next); keep > 0 {
		p.sp.DropFront(keep)
	}
	return n, 0, nil
}

// setRead moves the read position of a pause from entry from to entry idx, offset off, unless
// another stream moved it meanwhile; at (unless negative) is the stream time the device plays
// there.
func (s *Service) setRead(p *livePause, from, idx, off int64, at time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.rIdx != from {
		return
	}
	p.rIdx, p.rOff = idx, off
	if at >= 0 {
		p.readAt = at
	}
}

// keepFrom is the first entry a stream at offset off of e still needs: e once an access point of
// e lies before off, the entry before it otherwise (D5 starts at the access point before the
// position); 0 keeps all.
func keepFrom(e pause.Entry, off int64) int64 {
	if len(e.RAPs) > 0 && e.RAPs[0].Offset <= off {
		return e.Index
	}
	return e.Index - 1
}

// rewind moves the read position of a pause back to the access point before it (D5): in its
// entry, else in the entry before; without one it stays.
func (s *Service) rewind(p *livePause, idx, off int64) (int64, int64) {
	at := func(e pause.Entry, below int64) (pause.ChunkRAP, bool) {
		for i := len(e.RAPs) - 1; i >= 0; i-- {
			if below < 0 || e.RAPs[i].Offset <= below {
				return e.RAPs[i], true
			}
		}
		return pause.ChunkRAP{}, false
	}
	if e, ok := p.sp.Entry(idx); ok {
		pos := off
		if pos < 0 {
			pos = e.Tables
		}
		if r, ok := at(e, pos); ok {
			s.setRead(p, idx, idx, r.Offset, timeAt(e, r.Offset))
			return idx, r.Offset
		}
	}
	if e, ok := p.sp.Entry(idx - 1); ok {
		if r, ok := at(e, -1); ok {
			s.setRead(p, idx, idx-1, r.Offset, timeAt(e, r.Offset))
			return idx - 1, r.Offset
		}
	}
	return idx, off
}

// timeAt is the stream time at byte offset off of a TS entry, between its known points (the
// start, its access points, the end), linearly.
func timeAt(e pause.Entry, off int64) time.Duration {
	pts := points(e)
	if off <= pts[0].off {
		return pts[0].at
	}
	for i := 1; i < len(pts); i++ {
		a, b := pts[i-1], pts[i]
		if off <= b.off {
			if b.off == a.off {
				return b.at
			}
			return a.at + time.Duration(float64(b.at-a.at)*float64(off-a.off)/float64(b.off-a.off))
		}
	}
	return pts[len(pts)-1].at
}

// offsetAt is the largest packet bound of a TS entry whose stream time is at most t.
func offsetAt(e pause.Entry, t time.Duration) int64 {
	pts := points(e)
	off := e.Bytes
	for i := 1; i < len(pts); i++ {
		a, b := pts[i-1], pts[i]
		if t < a.at {
			off = a.off
			break
		}
		if t < b.at {
			off = a.off + int64(float64(b.off-a.off)*float64(t-a.at)/float64(b.at-a.at))
			break
		}
	}
	if off < e.Tables {
		return e.Tables
	}
	return e.Tables + (off-e.Tables)/pause.PacketSize*pause.PacketSize
}

type timePoint struct {
	off int64
	at  time.Duration
}

// points are the known stream times of a TS entry, offsets and times never falling.
func points(e pause.Entry) []timePoint {
	pts := make([]timePoint, 0, len(e.RAPs)+2)
	pts = append(pts, timePoint{e.Tables, e.Start})
	for _, r := range e.RAPs {
		pts = append(pts, timePoint{r.Offset, r.At})
	}
	pts = append(pts, timePoint{e.Bytes, e.End})
	for i := 1; i < len(pts); i++ {
		pts[i].off = max(pts[i].off, pts[i-1].off)
		pts[i].at = max(pts[i].at, pts[i-1].at)
	}
	return pts
}

// sendTo writes b to the device with the write deadline of every write and flushes it.
func sendTo(rc *http.ResponseController, w http.ResponseWriter, b []byte) error {
	if err := rc.SetWriteDeadline(time.Now().Add(writeDeadline)); err != nil {
		if errors.Is(err, http.ErrNotSupported) {
			return errNoDeadline
		}
		return err
	}
	if _, err := w.Write(b); err != nil {
		return fmt.Errorf("live: write to the device: %w", err)
	}
	if err := rc.Flush(); err != nil {
		return fmt.Errorf("live: flush to the device: %w", err)
	}
	return nil
}

// --- browser -----------------------------------------------------------------------------------

// startSegmentTap starts the tap of a pause of the browser after the newest segment it got (D2);
// the rule of three target durations rests while the pause lives (D6).
func (s *Service) startSegmentTap(p *livePause, b *browser) {
	b.mu.Lock()
	b.paused = true
	if b.timer != nil {
		b.timer.Stop()
	}
	conv, last := b.conv, b.last
	b.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	p.mu.Lock()
	p.tapping, p.tapCancel, p.tapDone = true, cancel, make(chan struct{})
	p.sent, p.target = last, int(conv.c.TargetDuration()/time.Second)
	p.mu.Unlock()
	go s.runSegmentTap(ctx, p, b, conv.c, last+1)
	p.once.Do(func() { close(p.started) })
}

// runSegmentTap copies the segments of the conversion from n on into the spool until the pause
// ends, the spool stops, the conversion ends or starts a new generation (D9), or the tap fell out
// of the window; then the browser gives its receptions and its conversion back (D8).
func (s *Service) runSegmentTap(ctx context.Context, p *livePause, b *browser, c *compat.Conversion, n int64) {
	defer close(p.tapDone)
	var at time.Duration
	gen, first := 0, true
	end := ""
loop:
	for {
		seg, ok, grew := c.From(n)
		if !ok {
			select {
			case <-grew:
				continue
			case <-c.Done():
				end = model.LivePauseEndSource
			case <-ctx.Done():
			}
			break loop
		}
		switch {
		case first:
			gen = seg.Gen
			init, ok := c.Init(gen)
			if !ok {
				end = model.LivePauseEndSource
				break loop
			}
			if err := p.sp.PutInit(gen, init); err != nil {
				end = tapEnd(err)
				break loop
			}
			p.mu.Lock()
			p.gen, p.disc = gen, seg.Discontinuity()
			p.mu.Unlock()
			first = false
		case seg.Gen != gen:
			end = model.LivePauseEndSource
			break loop
		case seg.N != n:
			end = model.LivePauseEndFull // the tap fell out of the window
			break loop
		}
		if err := p.sp.AppendSegment(pause.Segment{Seq: seg.N, Gen: gen, At: at, Duration: seg.Duration}, seg.Data); err != nil {
			end = tapEnd(err)
			break loop
		}
		at += seg.Duration
		n = seg.N + 1
		p.mu.Lock()
		p.grewLocked(at, s.now())
		p.mu.Unlock()
	}
	if end != "" {
		b.releaseMedia()
	}
	s.tapEnded(p, end)
}

// pausePlaylist is the playlist of a pause of the browser (D4): six segments from the oldest one
// not delivered yet, numbered on, without a discontinuity mark; #EXT-X-ENDLIST once the tap stopped
// and the rest fits. Before the first segment it waits at most coldStartWait. false: the pause
// holds nothing and stopped (it ended; the caller serves live).
func (s *Service) pausePlaylist(ctx context.Context, p *livePause) ([]byte, bool, error) {
	t := time.NewTimer(coldStartWait)
	defer t.Stop()
	for {
		ents := p.sp.Entries()
		p.mu.Lock()
		sent, end, gen, disc, target, grown := p.sent, p.end, p.gen, p.disc, p.target, p.grown
		p.mu.Unlock()
		var win []pause.Entry
		for _, e := range ents {
			if e.Seq > sent && len(win) < compat.Window {
				win = append(win, e)
			}
		}
		if len(win) == 0 && len(ents) > 0 {
			win = ents[len(ents)-1:]
		}
		if len(win) == 0 {
			if end != "" {
				s.endPause(p, pauseEndPlayed)
				return nil, false, nil
			}
			select {
			case <-grown:
				continue
			case <-p.gone:
				return nil, false, nil
			case <-t.C:
				return nil, false, model.ErrLiveNoSignal
			case <-ctx.Done():
				return nil, false, ctx.Err()
			}
		}
		for _, e := range win {
			target = max(target, int(math.Ceil(e.Duration.Seconds())))
		}
		var b strings.Builder
		b.WriteString("#EXTM3U\n#EXT-X-VERSION:7\n")
		b.WriteString("#EXT-X-TARGETDURATION:" + strconv.Itoa(max(target, 1)) + "\n")
		b.WriteString("#EXT-X-MEDIA-SEQUENCE:" + strconv.FormatInt(win[0].Seq, 10) + "\n")
		b.WriteString("#EXT-X-DISCONTINUITY-SEQUENCE:" + strconv.FormatInt(disc, 10) + "\n")
		b.WriteString(`#EXT-X-MAP:URI="init/` + strconv.Itoa(gen) + "\"\n")
		for _, e := range win {
			fmt.Fprintf(&b, "#EXTINF:%.3f,\nseg/%d\n", e.Duration.Seconds(), e.Seq)
		}
		if end != "" && win[len(win)-1].Index == ents[len(ents)-1].Index {
			b.WriteString("#EXT-X-ENDLIST\n")
		}
		return []byte(b.String()), true, nil
	}
}

// pauseSegment writes segment n of a pause of the browser from its spool; false when the spool
// does not hold it (a segment from before the pause comes from the conversion). After the last
// segment of a stopped spool the pause ends (played out).
func (s *Service) pauseSegment(w http.ResponseWriter, p *livePause, n int64) (bool, error) {
	var e pause.Entry
	found := false
	ents := p.sp.Entries()
	for _, c := range ents {
		if c.Seq == n {
			e, found = c, true
			break
		}
	}
	if !found {
		return false, nil
	}
	data, err := readEntry(p.sp, e.Index, e.Bytes)
	if err != nil {
		return false, nil //nolint:nilerr // dropped or closed meanwhile: not held
	}
	if p.b.firstSend(n) {
		s.creditSpan(p.b.wt, e.Duration)
	}
	p.mu.Lock()
	if n > p.sent {
		p.sent, p.readAt = n, e.Start
	}
	last := p.end != "" && e.Index == ents[len(ents)-1].Index
	p.mu.Unlock()
	p.sp.DropFront(e.Index - 1) // what came before was delivered; the one before stays for a step back
	writeSegment(w, data)
	if last {
		s.endPause(p, pauseEndPlayed)
	}
	return true, nil
}

// pauseInit writes the init part of generation gen of a pause of the browser; false when the
// spool does not hold it.
func (s *Service) pauseInit(w http.ResponseWriter, p *livePause, gen int) bool {
	f, err := p.sp.OpenInit(gen)
	if err != nil {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(f, 64<<20))
	_ = f.Close()
	if err != nil {
		return false
	}
	writeSegment(w, data)
	return true
}

// readEntry reads the file of a spool entry.
func readEntry(sp *pause.Spool, index, size int64) ([]byte, error) {
	f, err := sp.Open(index)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data := make([]byte, size)
	if _, err := io.ReadFull(f, data); err != nil {
		return nil, err
	}
	return data, nil
}

// --- settings and status -----------------------------------------------------------------------

// applyPause applies the settings of the pause: the most minutes of a new pause and the budget.
func (s *Service) applyPause(minutes, budgetGb int) {
	s.pmu.Lock()
	s.pauseMax = time.Duration(minutes) * time.Minute
	s.pmu.Unlock()
	if s.o.pauseStore != nil {
		s.o.pauseStore.SetBudget(int64(budgetGb) << 30)
	}
}

// pauseStoreOf is the pause store as the settings show it.
func (s *Service) pauseStoreOf(minutes int) model.LivePauseStore {
	st := s.o.pauseStore
	if st == nil {
		return model.LivePauseStore{State: string(pause.StateUnusable), FreeBytes: -1}
	}
	u := st.Usage()
	out := model.LivePauseStore{Dir: u.Dir, State: string(u.State), UsedBytes: u.UsedBytes, FreeBytes: u.FreeBytes, Active: u.Active}
	if minutes == 0 {
		out.State = model.LivePauseOff
	}
	return out
}

// pauseStatus is the pause of a viewer for the overview (17.3): paused and the distance to live.
func (s *Service) pauseStatus(pk playerKey, channelID int64, now time.Time) (bool, int) {
	p := s.pauseOf(pk, channelID)
	if p == nil {
		return false, 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state == model.LivePausePaused, wholeSeconds(p.behindLocked(now))
}

// pauseBehind is the header X-Slouchcat-Live-Behind of a fetch that continues a pause.
func (s *Service) pauseBehind(p *livePause) string {
	if p == nil {
		return "0"
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return strconv.Itoa(wholeSeconds(p.behindLocked(s.now())))
}
