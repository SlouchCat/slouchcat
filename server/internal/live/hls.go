package live

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/compat"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The browser has no long fetch (concept 31 sections 5.5, 5.8, 11.3, plan B.25 and B.33): it gets
// the form «Kompatibel» as a live HLS playlist of fMP4 segments. A player that fetched the
// playlist within the last three target durations is a viewer: it holds the original reception
// and the conversion, counts as one stream of the profile and accrues the durations of the
// segments it got. Every request checks the rights again.

// hlsTargets is how many target durations a browser stays a viewer after its last playlist.
const hlsTargets = 3

// browser is one viewer of the browser: a player watching a channel through HLS.
type browser struct {
	key    playerKey
	ch     *channel
	wt     *watcher
	ctx    context.Context
	cancel context.CancelFunc // ends it (End hooks, the recheck, a newer playlist of the player)

	mu      sync.Mutex
	orig    *viewer // holds the original reception the conversion reads
	out     *viewer // holds the second reception and with it the conversion
	conv    *conversion
	release []func()
	timer   *time.Timer
	sent    map[int64]bool // segments credited to the watch time
	last    int64          // the newest segment delivered (-1: none), where a pause starts (D2)
	ended   bool
	// paused: a pause of the player lives (package 11); the rule of three target durations rests
	// meanwhile (D6), the pause has a rule of its own.
	paused bool
}

// keep stores what the browser holds; false (and v closed) when it ended meanwhile.
func (b *browser) keep(fn func(), v *viewer) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ended {
		if v != nil {
			v.close()
		}
		return false
	}
	fn()
	return true
}

// alive reports a browser that runs and whose conversion runs.
func (b *browser) alive() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ended || b.conv == nil || b.out == nil {
		return false
	}
	select {
	case <-b.conv.gone:
		return false
	default:
		return true
	}
}

// touch renews the viewer rule after a playlist: three target durations from now.
func (b *browser) touch() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ended || b.paused {
		return
	}
	d := hlsTargets * b.conv.c.TargetDuration()
	if b.timer == nil {
		b.timer = time.AfterFunc(d, b.cancel)
		return
	}
	b.timer.Reset(d)
}

// firstSend reports whether segment n is delivered to this browser for the first time.
func (b *browser) firstSend(n int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.sent[n] {
		return false
	}
	b.sent[n] = true
	b.last = max(b.last, n)
	for k := range b.sent {
		if k < n-2*compat.Window {
			delete(b.sent, k)
		}
	}
	return true
}

// unpause ends the rest of the viewer rule after a pause; false when the browser no longer holds
// its conversion (its pause stopped, D8).
func (b *browser) unpause() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.paused = false
	return !b.ended && b.out != nil
}

// releaseMedia gives the receptions, the conversion and the neighbours of a paused browser back
// once its pause stopped writing (D8); the browser stays a viewer of its pause.
func (b *browser) releaseMedia() {
	b.mu.Lock()
	out, orig, release := b.out, b.orig, b.release
	b.out, b.orig, b.release = nil, nil, nil
	b.mu.Unlock()
	for _, f := range release {
		f()
	}
	for _, v := range []*viewer{out, orig} {
		if v != nil {
			v.close()
		}
	}
}

// ServeHLSPlaylist answers getLiveHlsPlaylist in the order of section 5.8: the 404 cases, the
// requests of the player, the slots, the limits, the form (415 for a picture the browser cannot
// decode and the server cannot encode, 409 live_conversions_busy), the reception. Before it answers
// it writes nothing. The browser names in codecs whether it decodes HEVC (absent: it does not).
func (s *Service) ServeHLSPlaylist(w http.ResponseWriter, r *http.Request, session model.Session, channelID int64) error {
	ch, err := s.admitChannel(r, session, channelID)
	if err != nil {
		return err
	}
	pk := playerOf(r, session)
	ctx := r.Context()
	// In a pause the playlist comes from its spool (package 11, D4).
	if p := s.pauseFor(pk, ch.id, true); p != nil {
		body, ok, err := s.pausePlaylist(ctx, p)
		if err != nil {
			return ended(r, ctx, err)
		}
		if ok {
			writePlaylist(w, body)
			return nil
		}
	}
	dev, has := decoders(r)
	b, err := s.browserFor(ctx, pk, ch, session, has && slices.Contains(dev, "hevc"), s.deviceAt(r))
	if err != nil {
		return ended(r, ctx, err)
	}
	body, err := s.playlistOf(ctx, b)
	// The viewer rule runs from every playlist request, also from one that ended before it had a
	// playlist (the player went during the cold start): nothing else ends a browser that never got
	// one, and it would hold its conversion and receptions for good.
	b.touch()
	if err != nil {
		return ended(r, ctx, err)
	}
	writePlaylist(w, body)
	return nil
}

func writePlaylist(w http.ResponseWriter, body []byte) {
	h := w.Header()
	h.Set("Content-Type", "application/vnd.apple.mpegurl")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// ServeHLSInit answers getLiveHlsInit: the init part of a generation of the conversion, for a
// browser that is a viewer of the channel; everything else is 404.
func (s *Service) ServeHLSInit(w http.ResponseWriter, r *http.Request, session model.Session, channelID int64, gen int) error {
	ch, err := s.admitChannel(r, session, channelID)
	if err != nil {
		return err
	}
	if p := s.pauseFor(playerOf(r, session), ch.id, true); p != nil && s.pauseInit(w, p, gen) {
		return nil
	}
	b, err := s.browserOf(r, session, ch)
	if err != nil {
		return err
	}
	data, ok := b.conv.c.Init(gen)
	if !ok {
		return model.ErrNotFound
	}
	writeSegment(w, data)
	return nil
}

// ServeHLSSegment answers getLiveHlsSegment: a segment of the window for a browser that is a
// viewer of the channel (403 when the watch time is used up); each segment counts once per player
// towards the watch time (plan B.25).
func (s *Service) ServeHLSSegment(w http.ResponseWriter, r *http.Request, session model.Session, channelID int64, n int64) error {
	ch, err := s.admitChannel(r, session, channelID)
	if err != nil {
		return err
	}
	p := s.pauseFor(playerOf(r, session), ch.id, true)
	b, err := s.browserOf(r, session, ch)
	if err != nil && p == nil {
		return err
	}
	if err := s.checkWatchTime(r.Context(), session.Profile); err != nil {
		return err
	}
	if p != nil {
		if ok, err := s.pauseSegment(w, p, n); ok || err != nil {
			return err
		}
		if b == nil {
			return model.ErrNotFound
		}
	}
	seg, ok := b.conv.c.Segment(n)
	if !ok {
		return model.ErrNotFound
	}
	if b.firstSend(n) {
		s.creditSpan(b.wt, seg.Duration)
	}
	writeSegment(w, seg.Data)
	return nil
}

func writeSegment(w http.ResponseWriter, data []byte) {
	h := w.Header()
	h.Set("Content-Type", "video/mp4")
	h.Set("Cache-Control", "private, immutable")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// browserOf returns the browser of the player of a request for init part or segment, after the
// rights (admitChannel): a player that is a viewer of the channel (a playlist within three target
// durations).
func (s *Service) browserOf(r *http.Request, session model.Session, ch *channel) (*browser, error) {
	s.hmu.Lock()
	b := s.browsers[playerOf(r, session)]
	s.hmu.Unlock()
	if b == nil || b.ch.id != ch.id || !b.alive() {
		return nil, model.ErrNotFound
	}
	return b, nil
}

// browserFor returns the running browser of the player on the channel, or admits a new one; a
// browser of the player on another channel ends (the newest request wins, 6.4). Only a request that
// starts or switches counts toward the requests of the player (6.4 point 4, K31-S-07): the playlist
// reloads of a running browser are no fetch of a channel, and a source with short groups of
// pictures makes the browser reload several times a second. The variant of the conversion
// (browserPicture) is decided once the reception has its first access point, on its fresh formats
// and interlace; before any reception only what the stored formats already refuse is refused.
func (s *Service) browserFor(ctx context.Context, pk playerKey, ch *channel, session model.Session, hevc bool, device netip.Addr) (*browser, error) {
	s.hmu.Lock()
	cur := s.browsers[pk]
	s.hmu.Unlock()
	if cur != nil && cur.ch.id == ch.id && cur.alive() {
		return cur, nil
	}
	if err := s.players.allow(pk, s.now()); err != nil {
		return nil, err // counted before the running browser of another channel ends, as before
	}
	// No recording takes a slot of the login while this start runs or waits (concept 32, K32-T-52).
	started := s.viewerStart(ch)
	defer started()
	if cur != nil {
		// Given back before the admission, not later by its context: the conversion and the
		// reception it leaves are without a viewer and may give way to this one (7.2).
		cur.cancel()
		s.dropBrowser(cur)
	}
	if err := s.admissible(ch); err != nil {
		if errors.Is(err, errSlotsBusy) {
			return nil, s.busyError(ch)
		}
		return nil, err
	}
	bctx, cancel := context.WithCancel(context.Background())
	var cameFrom int64 // the channel the player watched before, for the setting for fast zapping
	if cur != nil {
		cameFrom = cur.ch.id
	}
	b := &browser{key: pk, ch: ch, ctx: bctx, cancel: cancel, sent: map[int64]bool{}, last: -1}
	b.wt = &watcher{sessionID: session.ID, accountID: session.Account.ID, profile: session.Profile, channelID: ch.id, cancel: cancel,
		since: s.now(), form: "hls", player: pk, device: device}
	s.addWatcher(b.wt) // counts from here on, as a fetch does
	context.AfterFunc(bctx, func() { s.dropBrowser(b) })
	fail := func(err error) (*browser, error) {
		cancel()
		return nil, err
	}
	if err := s.checkLimits(ctx, session); err != nil {
		return fail(err)
	}
	canEncode := s.canEncode()
	pic, err := browserPicture(s.formatsOf(ch), scanNone, hevc, canEncode)
	if err != nil {
		return fail(err) // 415 before any reception (11.4)
	}
	if err := s.convertible(ch, pic); err != nil {
		return fail(err)
	}
	orig, _, err := s.attach(ctx, ch, forViewer)
	started() // the slot is taken, or refused
	if errors.Is(err, errSlotsBusy) {
		err = s.busyError(ch)
	}
	if err != nil {
		return fail(err)
	}
	if !b.keep(func() { b.orig = orig }, orig) {
		return nil, model.ErrNotFound
	}
	if err := s.waitFirst(ctx, ch, orig); err != nil {
		return fail(err)
	}
	s.mu.Lock()
	formats, sc := orig.r.media()
	if formats == nil {
		formats = s.formatsLocked(ch)
	}
	s.mu.Unlock()
	if pic, err = browserPicture(formats, sc, hevc, canEncode); err != nil {
		return fail(err)
	}
	out, conv, err := s.attachCompat(ctx, ch, pic)
	if err != nil {
		return fail(err)
	}
	if !b.keep(func() { b.out, b.conv = out, conv }, out) {
		return nil, model.ErrNotFound
	}
	ids, next := s.browserNeighbours(ch)
	ids = s.zapSelect(ch, ids, next, cameFrom)
	hold := s.holdNeighbours(ch, ids...)
	if !b.keep(func() { b.release = append(b.release, hold) }, nil) {
		hold()
		return nil, model.ErrNotFound
	}
	convs := s.holdConversions(ch, ids, func(formats []string, sc scan) (picture, bool, bool) {
		if canEncode && sc == scanNone && (formats == nil || pictureOf(formats) == "h264") {
			return 0, false, true // interlace (or the picture) not known before the first access point
		}
		pic, err := browserPicture(formats, sc, hevc, canEncode)
		return pic, err == nil, false
	})
	if !b.keep(func() { b.release = append(b.release, convs) }, nil) {
		convs()
		return nil, model.ErrNotFound
	}
	if !s.registerBrowser(b) {
		return nil, model.ErrNotFound
	}
	return b, nil
}

// registerBrowser makes b the browser of its player and ends the one before; false (nothing
// registered, nothing ended) when b ended meanwhile, so an ended browser never replaces a running
// one.
func (s *Service) registerBrowser(b *browser) bool {
	b.mu.Lock()
	if b.ended {
		b.mu.Unlock()
		return false
	}
	s.hmu.Lock()
	old := s.browsers[b.key]
	s.browsers[b.key] = b
	s.hmu.Unlock()
	b.mu.Unlock()
	if old != nil {
		old.cancel()
	}
	return true
}

// browserNeighbours are the channels right before and after ch in the list, of its source (the
// browser names no neighbours; 7.2 and holdNeighbours decide what is held), the one after first;
// next is the one after (0 when there is none, at the end of the list).
func (s *Service) browserNeighbours(ch *channel) (ids []int64, next int64) {
	cat := s.cat.Load()
	for i, c := range cat.order {
		if c.id != ch.id {
			continue
		}
		for _, j := range []int{i + 1, i - 1} {
			if j >= 0 && j < len(cat.order) && cat.adjacent(ch, cat.order[j]) {
				ids = append(ids, cat.order[j].id)
				if j == i+1 {
					next = cat.order[j].id
				}
			}
		}
		break
	}
	return ids, next
}

// playlistOf returns the playlist of the browser's conversion; until the first segment it waits
// at most coldStartWait (503 live_no_signal after it). A conversion that ended ends the browser.
func (s *Service) playlistOf(ctx context.Context, b *browser) ([]byte, error) {
	c := b.conv.c
	t := time.NewTimer(coldStartWait)
	defer t.Stop()
	for {
		body, err := c.Playlist()
		switch {
		case err == nil:
			return body, nil
		case !errors.Is(err, compat.ErrNotReady):
			b.cancel()
			return nil, model.ErrLiveNoSignal
		}
		select {
		case <-c.Ready():
		case <-c.Done():
		case <-t.C:
			return nil, model.ErrLiveNoSignal
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// dropBrowser ends a browser once: it gives back what it holds (the linger of the conversion and
// of the reception starts) and stops counting as a stream.
func (s *Service) dropBrowser(b *browser) {
	b.mu.Lock()
	if b.ended {
		b.mu.Unlock()
		return
	}
	b.ended = true
	out, orig, release, timer := b.out, b.orig, b.release, b.timer
	b.mu.Unlock()
	if timer != nil {
		timer.Stop()
	}
	for _, f := range release {
		f()
	}
	for _, v := range []*viewer{out, orig} {
		if v != nil {
			v.close()
		}
	}
	s.hmu.Lock()
	if s.browsers[b.key] == b {
		delete(s.browsers, b.key)
	}
	s.hmu.Unlock()
	s.pmu.Lock()
	p := s.pauses[b.key]
	s.pmu.Unlock()
	if p != nil && p.b == b {
		s.endPause(p, pauseEndViewer)
	}
	s.endWatcher(b.wt)
}

// dropBrowsers ends every browser (Stop).
func (s *Service) dropBrowsers() {
	s.hmu.Lock()
	all := make([]*browser, 0, len(s.browsers))
	for _, b := range s.browsers {
		all = append(all, b)
	}
	s.hmu.Unlock()
	for _, b := range all {
		s.dropBrowser(b)
	}
}
