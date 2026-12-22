package live

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// watcher is one admitted fetch: whom it counts for (streams, watch time, recheck) and how to end
// it.
type watcher struct {
	sessionID int64
	accountID int64
	profile   model.Profile
	channelID int64
	seq       int64 // order of admission, the viewer id of the overview
	cancel    context.CancelFunc
	last      time.Time  // the last credited write of channel data
	since     time.Time  // admitted at (the overview, 11.6)
	form      string     // "original", "compatible" or "hls"; set under vmu
	player    playerKey  // the player of the fetch or browser (its pause, package 11)
	device    netip.Addr // the device's address at admission (deviceAt; zero: unknown, away)
}

// ended maps an error of the admission when the fetch's context ended: the device left (nil,
// nothing to answer), or the service ended the fetch (an End hook, the recheck, a newer fetch of
// the session: 404). Otherwise err is returned as it is; a raw context error never reaches the
// mapper of the api.
func ended(r *http.Request, ctx context.Context, err error) error {
	switch {
	case r.Context().Err() != nil:
		return nil
	case ctx.Err() != nil:
		return model.ErrNotFound
	}
	return err
}

// ServeStream answers getLiveChannelStream in the order of section 5.8 (build plan D.5): the
// 404 cases, the slots, the limits, then the reception. Before admission it writes nothing and
// returns the refusal; afterwards it writes the stream until it ends and returns nil.
func (s *Service) ServeStream(w http.ResponseWriter, r *http.Request, session model.Session, channelID int64) error {
	ch, err := s.admitChannel(r, session, channelID)
	if err != nil {
		return err
	}
	// One request per player (6.4): the 21st within 10 s is refused, the newest wins.
	pk := playerOf(r, session)
	if err := s.players.allow(pk, s.now()); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	// No recording takes a slot of the login while this start runs or waits (concept 32, K32-T-52).
	started := s.viewerStart(ch)
	defer started()
	turnDone, cameFrom, err := s.takePlayer(ctx, pk, ch.id, cancel)
	if err != nil {
		return ended(r, ctx, err)
	}
	defer turnDone()
	// A pause of the player on another channel ends (D7); one on this channel whose tap runs
	// continues: this fetch serves it without a reception of its own (D5).
	var resume *livePause
	if p := s.pauseFor(pk, ch.id, false); p != nil {
		p.mu.Lock()
		if p.tapping && !p.ended {
			resume = p
		}
		p.mu.Unlock()
	}
	if resume == nil {
		if err := s.admissible(ch); err != nil {
			if errors.Is(err, errSlotsBusy) {
				return s.busyError(ch)
			}
			return err
		}
	}
	// A device that cannot take a write deadline could hold the fetch for ever (5.4).
	if err := http.NewResponseController(w).SetWriteDeadline(time.Time{}); err != nil {
		return errNoDeadline
	}

	wt := &watcher{sessionID: session.ID, accountID: session.Account.ID, profile: session.Profile, channelID: ch.id, cancel: cancel,
		since: s.now(), form: "original", player: pk, device: s.deviceAt(r)}
	s.addWatcher(wt) // counts from here on, so two starts at once cannot both pass the limit
	defer s.endWatcher(wt)
	if err := s.checkLimits(ctx, session); err != nil {
		return ended(r, ctx, err)
	}
	if resume == nil {
		s.forgetLost(pk) // a new stream is live: the device knows its pause is lost
	}
	if resume != nil {
		started() // it takes no slot
		writeStreamHeader(w, s.pauseBehind(resume))
		_ = s.serveApp(ctx, w, wt, pk, ch.id, nil)
		return nil
	}
	// The form per request (11.4, plan B.23): 415 and 409 live_conversions_busy before a reception.
	// Only a phone may get the picture encoded anew; the TV keeps the forms of package 4 (21.3).
	dev, has := decoders(r)
	phone, canEncode := session.Kind == model.SessionApp, s.canEncode()
	f, pic, err := appForm(dev, has, s.formatsOf(ch), phone, canEncode)
	if err == nil && f == formCompatible {
		err = s.convertible(ch, pic)
	}
	if err != nil {
		return ended(r, ctx, err)
	}
	if f == formCompatible {
		s.vmu.Lock()
		wt.form = "compatible"
		s.vmu.Unlock()
	}

	v, sc, err := s.attach(ctx, ch, forViewer)
	started() // the slot is taken, or refused
	if errors.Is(err, errSlotsBusy) {
		err = s.busyError(ch)
	}
	if err != nil {
		return ended(r, ctx, err)
	}
	// own is what the fetch holds; a pause takes it over (D8), the fetch closes the rest.
	own := &media{out: v, viewers: []*viewer{v}}
	defer func() { own.close() }()
	if err := s.waitFirst(ctx, ch, v); err != nil {
		return ended(r, ctx, err)
	}
	named, next := neighboursOf(r, cameFrom)
	nb := s.zapSelect(ch, named, next, cameFrom)
	own.holds = append(own.holds, s.holdNeighbours(ch, nb...))
	if f == formCompatible {
		cv, _, err := s.attachCompat(ctx, ch, pic)
		if err != nil {
			return ended(r, ctx, err)
		}
		own.viewers = append(own.viewers, cv)
		// A neighbour is held in the variant this device would get there; interlace does not
		// matter to an app (11.4). Otherwise the copying variant, as before, but none for an MPEG-2
		// picture.
		own.holds = append(own.holds, s.holdConversions(ch, nb, func(formats []string, _ scan) (picture, bool, bool) {
			if _, pic, err := appForm(dev, has, formats, phone, canEncode); err == nil && pic == pictureEncoded {
				return pictureEncoded, true, false
			}
			return pictureCopied, pictureOf(formats) != "mpeg2", false
		}))
		if err := cv.waitStart(ctx); err != nil {
			return ended(r, ctx, model.ErrLiveNoSignal)
		}
		own.out = cv
	}

	writeStreamHeader(w, "0")
	// serveApp takes own over: live it serves own.out, a pause of the player takes its viewers.
	served := own
	own = nil
	err = s.serveApp(ctx, w, wt, pk, ch.id, served)
	if errors.Is(err, errGeneration) || errors.Is(err, errOverrun) {
		// The server ended the fetch, the device comes back at once (5.7, 5.4).
		reason, fname := "new_generation", "original"
		if errors.Is(err, errOverrun) {
			reason = "overrun"
		}
		if f == formCompatible {
			fname = "compatible"
		}
		s.log.DebugContext(r.Context(), "live fetch ended by the server", "channel_id", ch.id, "form", fname, "reason", reason)
	}
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, errGeneration) && !errors.Is(err, errOverrun) {
		// The reception's error can carry text of the other side: only through the scrubber.
		s.log.DebugContext(r.Context(), "live fetch ended", "channel_id", ch.id, "err", sc.text(err.Error()))
	}
	return nil
}

// writeStreamHeader writes the status and the headers of an admitted fetch; behind is the value
// of X-Slouchcat-Live-Behind (whole seconds, "0" live).
func writeStreamHeader(w http.ResponseWriter, behind string) {
	h := w.Header()
	h.Set("Content-Type", "video/mp2t")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Slouchcat-Live-Behind", behind)
	w.WriteHeader(http.StatusOK)
}

// admissible answers step 3 of the admission (5.8): a warm channel is joined; otherwise a slot of
// its login is free, or a reception without a viewer gives way to the viewer (7.2).
func (s *Service) admissible(ch *channel) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recs[ch.id] != nil {
		return nil
	}
	err := s.slots.check(ch.login)
	if errors.Is(err, errSlotsBusy) && s.canYieldLocked(ch.login) {
		return nil
	}
	return err
}

// attach joins the reception of the channel or starts it for p (the slot is taken now, 5.6). A
// reception that is ending is waited for, then a new one starts. A channel whose last reception
// ended with a final problem is not connected again (chanRT.refusedLocked): the fetch gets
// model.ErrLiveNoSignal without a connection. It returns the channel's scrubber for the log.
func (s *Service) attach(ctx context.Context, ch *channel, p purpose) (*viewer, *scrubber, error) {
	for {
		s.mu.Lock()
		if s.stopped || s.channelOf(ch.id) == nil {
			s.mu.Unlock()
			return nil, nil, model.ErrNotFound
		}
		rt := s.receiverLocked(ch)
		if rc := s.recs[ch.id]; rc != nil {
			v, ok := rc.attach()
			if ok {
				s.mu.Unlock()
				return v, rt.sc, nil
			}
			gone := s.gone[ch.id]
			s.mu.Unlock()
			select {
			case <-gone:
				continue
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			}
		}
		if rt.refusedLocked(s.now()) {
			s.mu.Unlock()
			return nil, nil, model.ErrLiveNoSignal
		}
		rc, err := s.startLocked(ch, rt, p)
		if errors.Is(err, errSlotsBusy) && p == forViewer {
			// Viewers go first (7.2): a reception without a viewer gives way, then the slot is free.
			if id, victim := s.victimLocked(ch.login, false); victim != nil {
				s.giveWayLocked(id, victim)
				gone := s.gone[id]
				s.mu.Unlock()
				select {
				case <-gone:
					continue
				case <-ctx.Done():
					return nil, nil, ctx.Err()
				}
			}
		}
		if err != nil {
			s.mu.Unlock()
			if errors.Is(err, errNoReceiver) {
				return nil, nil, model.ErrLiveNoSignal
			}
			return nil, nil, err
		}
		// The first viewer attaches before the reception runs. A reception that ends at once (a
		// rejected login, an address that is refused without a connection) would otherwise be
		// ending already and leave this fetch without a viewer; so the viewer sees its end.
		v, ok := rc.attach()
		rc.start()
		s.mu.Unlock()
		if !ok { // cannot happen: nothing ends a reception that does not run yet; kept as a guard
			return nil, nil, model.ErrLiveNoSignal
		}
		return v, rt.sc, nil
	}
}

// startWait returns how long a new viewer of ch waits for its first start point (5.6, 6.2): the
// cold start, plus the lock time its login still waits for when the channel's reception has not
// opened a connection yet, at most startWaitMax. When that lock leaves no room for a cold start
// within startWaitMax it returns errSlotsBusy: the device asks again later (5.7) instead of giving
// up on a fetch whose connection opens too late and starts the lock anew.
func (s *Service) startWait(ch *channel) (time.Duration, error) {
	if s.receptionOpened(ch) {
		return coldStartWait, nil
	}
	left := s.slots.lockLeft(ch.login)
	if left+lockStartHTTP > startWaitMax {
		return 0, errSlotsBusy
	}
	return min(coldStartWait+left, startWaitMax), nil
}

// receptionOpened reports whether the reception of ch opened a connection (true when it has none:
// nothing waits for a lock then).
func (s *Service) receptionOpened(ch *channel) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	rc := s.recs[ch.id]
	return rc == nil || rc.opened.Load()
}

// waitFirst waits for the first start point of v, the new viewer of ch (startWait). It answers
// «Empfangsplätze belegt» when the provider refused for its limit and when the wait ran out while
// the reception still waited for the lock time of its login without a connection (another
// connection of the login closed meanwhile: no signal is not known then), «kein Signal» otherwise.
func (s *Service) waitFirst(ctx context.Context, ch *channel, v *viewer) error {
	wait, err := s.startWait(ch)
	if err != nil {
		return s.busyError(ch)
	}
	v.wait = wait
	err = v.waitStart(ctx)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errLimitRefused):
		return s.busyError(ch)
	case errors.Is(err, errNoSignal) && !s.receptionOpened(ch) && s.slots.lockLeft(ch.login) > 0:
		return s.busyError(ch)
	}
	return model.ErrLiveNoSignal
}

// startLocked prepares the reception of a channel for p and registers it; the caller starts it.
func (s *Service) startLocked(ch *channel, rt *chanRT, p purpose) (*reception, error) {
	var open opener
	if s.openFor != nil {
		open = s.openFor(ch.sourceID)
	}
	gone := make(chan struct{})
	var rc *reception
	// The reception's log lines name the channel (never its address, K31-S-01).
	rc, err := prepare(s.slots, ch.login, p, rt.src, open, rt.sc, s.log.With("channel_id", ch.id), func(pr problem) {
		s.mu.Lock()
		if s.recs[ch.id] == rc {
			delete(s.recs, ch.id)
			delete(s.gone, ch.id)
		}
		// A quiet retry stopped before it delivered keeps the channel's problem (5.7).
		if cur := s.chans[ch.id]; cur == rt && (pr != problemNone || !rc.retryPending()) {
			rt.problem, rt.problemAt = pr, s.now()
		}
		if pr != problemNone {
			src := s.sourceRTLocked(ch.sourceID)
			src.problem, src.problemAt = pr, s.now()
		}
		// Stop waits only for the receptions in s.recs, and this one just left it: what follows
		// its end is decided under the same lock as Stop's s.stopped. The background job starts
		// here, so it comes before Stop's bg.Wait or not at all.
		stopped := s.stopped
		if !stopped && pr == problemAuthRejected && ch.kind == model.LiveSourceXtream {
			s.xtreamAfterFault(ch.sourceID)
		}
		s.mu.Unlock()
		if reason := unplayableOf(rc.endErr()); reason != "" && ch.unplayable == "" && !stopped {
			s.markUnplayable(ch.id, reason)
		}
		s.checkEnded(ch.id, rc, pr)
		close(gone)
	})
	if err != nil {
		return nil, err
	}
	rc.mu.Lock()
	rc.linger, rc.onIdle = s.lingerLocked(ch), s.wentIdle
	rc.onFormats = s.learnFormats(ch.id)
	if isMulticastAddress(ch.address) {
		rc.groups = &s.groups
	}
	rc.mu.Unlock()
	rc.ring.counts = s.countsOf(ch.id) // before it runs: the ring is written only by its reception
	rt.problem = problemNone
	s.sourceRTLocked(ch.sourceID).problem = problemNone
	s.recs[ch.id] = rc
	s.gone[ch.id] = gone
	return rc, nil
}

// checkLimits applies the limits of the profile and of its account, only those that are set
// (plan A.3 no. 2): the watch time (403 watch_limit_reached) and the concurrent streams, where a TV
// fetch counts as one stream (409 stream_limit_reached, K31-F-61). The calling fetch is already
// registered and counts itself.
func (s *Service) checkLimits(ctx context.Context, session model.Session) error {
	if s.o.watch == nil {
		return nil
	}
	now := s.now()
	p := session.Profile
	if err := s.checkWatchTime(ctx, p); err != nil {
		return err
	}
	pMax, aMax := p.Effective.MaxStreams, session.Account.Limits.MaxStreams
	if pMax <= 0 && aMax <= 0 {
		return nil
	}
	pPlay, aPlay, err := s.o.watch.CountStreams(ctx, session, now)
	if err != nil {
		return fmt.Errorf("live: count streams: %w", err)
	}
	pTV, aTV := s.ActiveStreams(p.ID, session.Account.ID)
	pX, aX := s.extra(p.ID, session.Account.ID)
	pTV, aTV = pTV+pX, aTV+aX
	if pMax > 0 && pPlay+pTV > pMax {
		return &model.StreamLimitError{MaxStreams: pMax, ActiveStreams: pPlay + pTV - 1}
	}
	if aMax > 0 && aPlay+aTV > aMax {
		return &model.StreamLimitError{MaxStreams: aMax, ActiveStreams: aPlay + aTV - 1}
	}
	return nil
}

// OnExtraStreams sets the hook checkLimits adds to the counted streams, the counterpart of
// playback.Service.OnExtraStreams: f returns the streams outside live TV and the library a profile
// and its account run now (the playback of the recordings, concept 32 K32-S-07). It is read after
// the fetch registered itself, like the fetches of the service: a start of the other kind registers
// before it counts too, so two starts never both take the last stream. f only reads memory and must
// not block. A setter, because the recordings are built after the live service. Without a hook, or
// while f returns zeros, checkLimits counts exactly as before.
func (s *Service) OnExtraStreams(f func(profileID, accountID int64) (profile, account int)) {
	s.xmu.Lock()
	s.extraStreams = f
	s.xmu.Unlock()
}

// extra is the count of the OnExtraStreams hook, zero without one.
func (s *Service) extra(profileID, accountID int64) (profile, account int) {
	s.xmu.Lock()
	f := s.extraStreams
	s.xmu.Unlock()
	if f == nil {
		return 0, 0
	}
	return f(profileID, accountID)
}

// checkWatchTime refuses a profile whose daily watch time is used up (403 watch_limit_reached).
func (s *Service) checkWatchTime(ctx context.Context, p model.Profile) error {
	if s.o.watch == nil || p.Effective.WatchLimitMinutes <= 0 {
		return nil
	}
	wt, err := s.o.watch.WatchTime(ctx, p, s.now())
	if err != nil {
		return fmt.Errorf("live: watch time: %w", err)
	}
	if wt != nil && wt.RemainingMinutes <= 0 {
		return &model.WatchLimitError{LimitMinutes: wt.LimitMinutes, UsedMinutes: wt.UsedMinutes}
	}
	return nil
}

// ActiveStreams returns the TV fetches a profile and its account run now: the hook of
// playback.Service.OnExtraStreams. Memory only, it never blocks for long.
func (s *Service) ActiveStreams(profileID, accountID int64) (profile, account int) {
	s.vmu.Lock()
	defer s.vmu.Unlock()
	for w := range s.viewers {
		if w.profile.ID == profileID {
			profile++
		}
		if w.accountID == accountID {
			account++
		}
	}
	return profile, account
}

// addWatcher registers a fetch. A session that already runs maxFetchesPerSession fetches loses
// its oldest one: it ends cleanly, the newest wins.
func (s *Service) addWatcher(w *watcher) {
	s.vmu.Lock()
	defer s.vmu.Unlock()
	s.seq++
	w.seq = s.seq
	var oldest *watcher
	n := 0
	for o := range s.viewers {
		if o.sessionID != w.sessionID {
			continue
		}
		n++
		if oldest == nil || o.seq < oldest.seq {
			oldest = o
		}
	}
	if n >= maxFetchesPerSession {
		oldest.cancel()
		delete(s.viewers, oldest)
	}
	s.viewers[w] = struct{}{}
}

// endWatcher removes a fetch and writes the watch time credited so far.
func (s *Service) endWatcher(w *watcher) {
	s.vmu.Lock()
	_, was := s.viewers[w]
	delete(s.viewers, w)
	credited := !w.last.IsZero()
	s.vmu.Unlock()
	if was && credited {
		s.flush(context.Background())
	}
}

// endWhere ends every fetch and every pause (D7) for which match is true.
func (s *Service) endWhere(match func(*watcher) bool) {
	s.vmu.Lock()
	for w := range s.viewers {
		if match(w) {
			w.cancel()
		}
	}
	s.vmu.Unlock()
	s.endPausesWhere(match)
}

// EndSession ends the fetches of a login session (logout, profile switch, a removed device).
func (s *Service) EndSession(_ context.Context, sessionID int64) {
	s.endWhere(func(w *watcher) bool { return w.sessionID == sessionID })
}

// EndAccount ends the fetches of an account (deleted, right taken away).
func (s *Service) EndAccount(_ context.Context, accountID int64) {
	s.endWhere(func(w *watcher) bool { return w.accountID == accountID })
}

// EndProfile ends the fetches of a profile (right taken away, watch time used up).
func (s *Service) EndProfile(_ context.Context, profileID int64) {
	s.endWhere(func(w *watcher) bool { return w.profile.ID == profileID })
}
