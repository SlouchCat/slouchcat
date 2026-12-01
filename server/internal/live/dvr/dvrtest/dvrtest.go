// Package dvrtest holds the fakes of the seams of package dvr (concept 28 stage 5) for the tests
// of the writers, the planner and the matching to the programme guide: a location «Aufnahmen» on a
// folder the test made, the stream management with a hub the test feeds, the byte budget, a clock
// that the test sets and the messages. Import it only from _test.go files. It writes nothing
// itself: the folder comes from the test (t.TempDir).
package dvrtest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// --- Space -----------------------------------------------------------------------------------

// Space is a location «Aufnahmen» on folders of the test. The zero value has no location
// (interpretation Z-3); Add makes one. Free space is unlimited unless Free is set.
type Space struct {
	mu      sync.Mutex
	places  map[int64]dvr.Place
	current int64
	missing map[int64]bool
	full    map[int64]bool
	refused map[int64]bool
	sandbox map[int64]bool
	marker  string
	// Free, when set, returns the free space above the reserve of a place; Room refuses a need
	// above it.
	Free   func(id int64) int64
	failed []error
	rooms  int
	opened int
}

// Add registers the folder dir as the place id and makes it the location in use.
func (s *Space) Add(id int64, dir string) dvr.Place {
	root, err := paths.NewRoot(dir)
	if err != nil {
		panic(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.places == nil {
		s.places, s.missing, s.full, s.refused = map[int64]dvr.Place{}, map[int64]bool{}, map[int64]bool{}, map[int64]bool{}
		s.sandbox = map[int64]bool{}
	}
	p := dvr.Place{ID: id, Root: root}
	s.places[id], s.current = p, id
	return p
}

// SetMissing makes the place id missing (marker gone, share away) or brings it back.
func (s *Space) SetMissing(id int64, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.missing[id] = on
}

// RequireMarker makes OpenRoot check that the file name lies in the folder, like the marker of a
// location: an empty mount point fails. The test writes the file.
func (s *Space) RequireMarker(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.marker = name
}

// Refuse makes OpenRoot refuse the place id while Place, Lookup and Room answer: the location
// package in sandbox mode for a folder outside the cache (interpretation Z-2).
func (s *Space) Refuse(id int64, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refused[id] = on
}

// SandboxLookup makes Lookup and OpenRoot of the place id answer as package storage does in
// sandbox mode for a location outside the cache: errors.Join(dvr.ErrStorageMissing,
// model.ErrSandbox).
func (s *Space) SandboxLookup(id int64, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sandbox[id] = on
}

// SetFull makes the place id full (below its reserve) or frees it.
func (s *Space) SetFull(id int64, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.full[id] = on
}

// Place implements dvr.Space.
func (s *Space) Place() (dvr.Place, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.places[s.current]
	if !ok || s.missing[p.ID] {
		return dvr.Place{}, fmt.Errorf("dvrtest: no location: %w", dvr.ErrStorageMissing)
	}
	return p, nil
}

// Lookup implements dvr.Space.
func (s *Space) Lookup(id int64) (dvr.Place, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.places[id]
	switch {
	case !ok:
		return dvr.Place{}, fmt.Errorf("dvrtest: place %d: %w", id, dvr.ErrNotFound)
	case s.sandbox[id]:
		return dvr.Place{}, fmt.Errorf("dvrtest: place %d: %w", id, errors.Join(dvr.ErrStorageMissing, model.ErrSandbox))
	case s.missing[id]:
		return dvr.Place{}, fmt.Errorf("dvrtest: place %d: %w", id, dvr.ErrStorageMissing)
	}
	return p, nil
}

// OpenRoot implements dvr.Space.
func (s *Space) OpenRoot(p dvr.Place) (*os.Root, error) {
	s.mu.Lock()
	s.opened++
	gone := s.missing[p.ID] || s.refused[p.ID] || s.places[p.ID] != p
	sandboxed := s.sandbox[p.ID]
	s.mu.Unlock()
	if sandboxed {
		return nil, fmt.Errorf("dvrtest: place %d: %w", p.ID, errors.Join(dvr.ErrStorageMissing, model.ErrSandbox))
	}
	if gone {
		return nil, fmt.Errorf("dvrtest: place %d: %w", p.ID, dvr.ErrStorageMissing)
	}
	r, err := paths.Open(p.Root)
	if err != nil {
		return nil, errors.Join(dvr.ErrStorageMissing, err)
	}
	s.mu.Lock()
	marker := s.marker
	s.mu.Unlock()
	if marker != "" {
		if _, err := r.Lstat(marker); err != nil {
			_ = r.Close()
			return nil, errors.Join(dvr.ErrStorageMissing, err)
		}
	}
	return r, nil
}

// Room implements dvr.Space.
func (s *Space) Room(p dvr.Place, need int64) error {
	s.mu.Lock()
	s.rooms++
	missing, full, known, free := s.missing[p.ID], s.full[p.ID], s.places[p.ID] == p, s.Free
	s.mu.Unlock()
	switch {
	case missing || !known:
		return fmt.Errorf("dvrtest: place %d: %w", p.ID, dvr.ErrStorageMissing)
	case full:
		return fmt.Errorf("dvrtest: place %d: %w", p.ID, dvr.ErrStorageFull)
	case free != nil && need > free(p.ID):
		return fmt.Errorf("dvrtest: place %d below its reserve: %w", p.ID, dvr.ErrStorageFull)
	}
	return nil
}

// Failed implements dvr.Space.
func (s *Space) Failed(_ dvr.Place, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failed = append(s.failed, err)
}

// Failures returns the errors reported through Failed.
func (s *Space) Failures() []error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]error(nil), s.failed...)
}

// Rooms returns how often Room was asked.
func (s *Space) Rooms() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rooms
}

// --- Streams ---------------------------------------------------------------------------------

// Streams is the stream management with streams the test sets per channel.
type Streams struct {
	mu       sync.Mutex
	channels map[int64]*Stream
	refuse   map[int64]error
	holds    []string
	reserved map[string]int64
}

// Set makes st the stream of the channel; a later Hold returns it.
func (s *Streams) Set(channelID int64, st *Stream) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.channels == nil {
		s.channels = map[int64]*Stream{}
	}
	s.channels[channelID] = st
}

// Refuse makes Hold on the channel fail with err (nil: accept again).
func (s *Streams) Refuse(channelID int64, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refuse == nil {
		s.refuse = map[int64]error{}
	}
	s.refuse[channelID] = err
}

// Hold implements dvr.Streams.
func (s *Streams) Hold(_ context.Context, recordingID string, channelID int64) (dvr.Stream, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.refuse[channelID]; err != nil {
		return nil, err
	}
	st, ok := s.channels[channelID]
	if !ok {
		return nil, fmt.Errorf("dvrtest: channel %d: %w", channelID, dvr.ErrChannelUnavailable)
	}
	delete(s.reserved, recordingID)
	s.holds = append(s.holds, recordingID)
	return st, nil
}

// Reserve implements dvr.Streams.
func (s *Streams) Reserve(recordingID string, channelID int64) func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reserved == nil {
		s.reserved = map[string]int64{}
	}
	s.reserved[recordingID] = channelID
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.reserved, recordingID)
	}
}

// Holds returns the recordings that got a hold, in order.
func (s *Streams) Holds() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.holds...)
}

// Reserved returns the recordings with a reservation, sorted.
func (s *Streams) Reserved() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.reserved))
	for id := range s.reserved {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// Stream is a hold on a hub the test feeds. NewStream makes one; SetHub replaces the hub (a new
// stream after an end of its source).
type Stream struct {
	mu       sync.Mutex
	h        *hub.Hub
	newHub   chan struct{}
	params   dvr.StreamParams
	events   chan dvr.Event
	done     chan struct{}
	end      dvr.Reason
	released int
}

// NewStream returns a stream on h (nil: none yet, Reader waits for SetHub).
func NewStream(h *hub.Hub, p dvr.StreamParams) *Stream {
	return &Stream{h: h, newHub: make(chan struct{}), params: p, events: make(chan dvr.Event, 64),
		done: make(chan struct{})}
}

// SetHub makes h the ring of the stream; readers asked for from now on read it.
func (s *Stream) SetHub(h *hub.Hub) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.h = h
	close(s.newHub)
	s.newHub = make(chan struct{})
}

// SetParams changes the parameters of the stream.
func (s *Stream) SetParams(p dvr.StreamParams) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.params = p
}

// Send reports an event.
func (s *Stream) Send(e dvr.Event) { s.events <- e }

// EndHold ends the hold from the server's side with the reason r.
func (s *Stream) EndHold(r dvr.Reason) {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.done:
	default:
		s.end = r
		close(s.done)
	}
}

// Released returns how often Release was called.
func (s *Stream) Released() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.released
}

// Reader implements dvr.Stream: a reader on the hub in use; while there is none or it is closed,
// it waits for the next SetHub.
func (s *Stream) Reader(ctx context.Context) (*hub.Reader, error) {
	for {
		s.mu.Lock()
		h, next := s.h, s.newHub
		s.mu.Unlock()
		select {
		case <-s.done:
			return nil, dvr.ErrClosed
		default:
		}
		if h != nil {
			r, err := h.NewReader(hub.ReaderOptions{})
			if err == nil {
				return r, nil
			}
		}
		select {
		case <-next:
		case <-s.done:
			return nil, dvr.ErrClosed
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// Params implements dvr.Stream.
func (s *Stream) Params() dvr.StreamParams {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.params
}

// Events implements dvr.Stream.
func (s *Stream) Events() <-chan dvr.Event { return s.events }

// Done implements dvr.Stream.
func (s *Stream) Done() <-chan struct{} { return s.done }

// End implements dvr.Stream.
func (s *Stream) End() dvr.Reason {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.end
}

// Release implements dvr.Stream.
func (s *Stream) Release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.released++
}

// --- Budget ----------------------------------------------------------------------------------

// Budget is a byte budget with a limit for the backlog beyond the least parts (0: none).
type Budget struct {
	mu     sync.Mutex
	Limit  int64
	taken  int64
	joined int
	peak   int64
}

// Join implements dvr.Budget.
func (b *Budget) Join() func() {
	b.mu.Lock()
	b.joined++
	b.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			b.mu.Lock()
			b.joined--
			b.mu.Unlock()
		})
	}
}

// TakeBacklog implements dvr.Budget.
func (b *Budget) TakeBacklog(n int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.Limit > 0 && b.taken+n > b.Limit {
		return false
	}
	b.taken += n
	b.peak = max(b.peak, b.taken)
	return true
}

// GiveBacklog implements dvr.Budget.
func (b *Budget) GiveBacklog(n int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.taken -= n
	if b.taken < 0 {
		panic("dvrtest: more backlog given back than taken")
	}
}

// Taken returns the bytes taken now, the peak and the writers that joined.
func (b *Budget) Taken() (taken, peak int64, joined int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.taken, b.peak, b.joined
}

// --- Clock -----------------------------------------------------------------------------------

// Clock is a clock the test sets. Advance moves both clocks and fires the timers that are due;
// Jump moves the wall clock only (NTP after an outage, a clock set by hand).
type Clock struct {
	mu     sync.Mutex
	wall   time.Time
	mono   time.Duration
	timers []*timer
}

type timer struct {
	at      time.Duration
	f       func()
	stopped bool
}

// NewClock returns a clock at the wall time t.
func NewClock(t time.Time) *Clock { return &Clock{wall: t} }

// Now implements dvr.Clock.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.wall
}

// Mono implements dvr.Clock.
func (c *Clock) Mono() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.mono
}

// AfterFunc implements dvr.Clock.
func (c *Clock) AfterFunc(d time.Duration, f func()) func() bool {
	c.mu.Lock()
	t := &timer{at: c.mono + max(d, 0), f: f}
	c.timers = append(c.timers, t)
	c.mu.Unlock()
	return func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		was := !t.stopped
		t.stopped = true
		return was
	}
}

// Advance moves both clocks by d and runs the timers that came due, in their order, before it
// returns (unlike time.AfterFunc, so a test knows they ran). A timer must not wait for the test.
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.wall = c.wall.Add(d)
	c.mono += d
	var due []*timer
	keep := c.timers[:0]
	for _, t := range c.timers {
		switch {
		case t.stopped:
		case t.at <= c.mono:
			t.stopped = true
			due = append(due, t)
		default:
			keep = append(keep, t)
		}
	}
	c.timers = keep
	c.mu.Unlock()
	sort.SliceStable(due, func(i, j int) bool { return due[i].at < due[j].at })
	for _, t := range due {
		t.f()
	}
}

// Jump moves the wall clock by d without the monotonic one.
func (c *Clock) Jump(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wall = c.wall.Add(d)
}

// Pending returns how many timers wait.
func (c *Clock) Pending() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, t := range c.timers {
		if !t.stopped {
			n++
		}
	}
	return n
}

// --- Notifier --------------------------------------------------------------------------------

// Notifier keeps the messages; Err, when set, refuses them.
type Notifier struct {
	mu    sync.Mutex
	notes []dvr.Note
	Err   error
}

// LiveRecording implements dvr.Notifier.
func (n *Notifier) LiveRecording(_ context.Context, note dvr.Note) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.Err != nil {
		return n.Err
	}
	n.notes = append(n.notes, note)
	return nil
}

// Notes returns the messages so far.
func (n *Notifier) Notes() []dvr.Note {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]dvr.Note(nil), n.notes...)
}

// Interface checks.
var (
	_ dvr.Space    = (*Space)(nil)
	_ dvr.Streams  = (*Streams)(nil)
	_ dvr.Stream   = (*Stream)(nil)
	_ dvr.Budget   = (*Budget)(nil)
	_ dvr.Clock    = (*Clock)(nil)
	_ dvr.Notifier = (*Notifier)(nil)
)
