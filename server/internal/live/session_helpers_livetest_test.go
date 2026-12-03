//go:build livetest

package live

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/playback"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/storetest"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// The live sessions against the simulator (concept 28 stage 1a, step 1.6). The stream management
// runs with the scaled knobs of its own tests; the sessions with a clock that tests can move
// forward («mit eingestellter Uhr») for the heartbeat, pause, idle and token periods. The hub's
// arrival times stay wall clock. File playback is the real playback.Service on the same database,
// coupled both ways (T-26).

const sessSpeed = 10

// offClock is the wall clock plus an offset the test moves forward.
type offClock struct{ off atomic.Int64 }

func (c *offClock) now() time.Time          { return time.Now().Add(time.Duration(c.off.Load())) }
func (c *offClock) advance(d time.Duration) { c.off.Add(int64(d)) }

// fakeChannels is the viewer side: the channels of the fake resolver, visible ones only.
type fakeChannels struct {
	e       *env
	watched atomic.Int64
}

func (c *fakeChannels) Channel(_ context.Context, session model.Session, id int64) (model.LiveChannel, error) {
	if !session.LiveRights().TV {
		return model.LiveChannel{}, model.ErrNotFound
	}
	c.e.res.mu.Lock()
	defer c.e.res.mu.Unlock()
	fc := c.e.res.chans[id]
	if fc == nil || !fc.ch.Visible {
		return model.LiveChannel{}, model.ErrNotFound
	}
	return model.LiveChannel{ID: id, Name: fc.ch.Name, Number: fc.ch.Number, State: "ok"}, nil
}

func (c *fakeChannels) MarkWatched(context.Context, int64, int64) error {
	c.watched.Add(1)
	return nil
}

// fakeTC is a transcoder whose "ffmpeg" passes its input through: one process per run, counted
// per session (the orchestration of AK-L-002; the encode itself is tested in package transcode).
type fakeTC struct {
	mu      sync.Mutex
	running map[*fakeProc]struct{}
	started map[string]int
	targets map[string][]transcode.LiveTarget
	peak    int
	// stopDelay is how long Stop of a process takes (a real ffmpeg takes up to 2 s).
	stopDelay time.Duration
	// failCopy makes a run that copies the video read its first chunk and fail without output:
	// failSmall only with the small analysis, failAll always (a sound track that starts late).
	failCopy int
	// firsts is the PID of the first packet each run of a session read.
	firsts map[string][]uint16
}

const (
	failSmall = 1
	failAll   = 2
)

func newFakeTC() *fakeTC {
	return &fakeTC{running: map[*fakeProc]struct{}{}, started: map[string]int{}, targets: map[string][]transcode.LiveTarget{},
		firsts: map[string][]uint16{}}
}

func (f *fakeTC) Available() bool { return true }

func (f *fakeTC) Reconcile(alive func(string) bool) int {
	f.mu.Lock()
	var stop []*fakeProc
	for p := range f.running {
		if !alive(p.owner) {
			stop = append(stop, p)
		}
	}
	f.mu.Unlock()
	for _, p := range stop {
		p.Stop()
	}
	return len(stop)
}

func (f *fakeTC) Start(owner string, t transcode.LiveTarget, in transcode.LiveInput) (Process, error) {
	ctx, cancel := context.WithCancel(context.Background())
	pr, pw := io.Pipe()
	p := &fakeProc{f: f, owner: owner, r: pr, cancel: cancel, done: make(chan struct{})}
	f.mu.Lock()
	f.running[p] = struct{}{}
	f.started[owner]++
	f.targets[owner] = append(f.targets[owner], t)
	f.peak = max(f.peak, len(f.running))
	fail := t.VideoCopy && (f.failCopy == failAll || f.failCopy == failSmall && !t.FullProbe)
	f.mu.Unlock()
	go func() {
		defer close(p.done)
		defer func() {
			f.mu.Lock()
			delete(f.running, p)
			f.mu.Unlock()
		}()
		for first := true; ; first = false {
			b, err := in.Next(ctx, false)
			if first && err == nil && len(b) >= mpegts.PacketSize {
				f.mu.Lock()
				f.firsts[owner] = append(f.firsts[owner], mpegts.PID(b))
				f.mu.Unlock()
			}
			if fail && err == nil {
				p.err = errors.New("live ffmpeg exit 234")
				_ = pw.Close()
				return
			}
			if err != nil {
				var ho *transcode.HandoverError
				if errors.As(err, &ho) {
					p.reason = ho.Reason
				}
				_ = pw.Close()
				return
			}
			if _, err := pw.Write(b); err != nil {
				return
			}
		}
	}()
	return p, nil
}

func (f *fakeTC) runningFor(owner string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for p := range f.running {
		if p.owner == owner {
			n++
		}
	}
	return n
}

func (f *fakeTC) startsOf(owner string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.started[owner]
}

func (f *fakeTC) total() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.running)
}

type fakeProc struct {
	f      *fakeTC
	owner  string
	r      *io.PipeReader
	cancel context.CancelFunc
	done   chan struct{}
	reason error
	err    error
}

func (p *fakeProc) Read(b []byte) (int, error) { return p.r.Read(b) }
func (p *fakeProc) Wait() error                { <-p.done; return p.err }
func (p *fakeProc) Reason() error              { <-p.done; return p.reason }
func (p *fakeProc) Stop() {
	p.f.mu.Lock()
	delay := p.f.stopDelay
	p.f.mu.Unlock()
	time.Sleep(delay)
	p.cancel()
	_ = p.r.CloseWithError(io.EOF)
	<-p.done
}

// sessEnv is the simulator, the stream management, the database and the sessions.
type sessEnv struct {
	*env
	db     *store.DB
	rights *Rights
	sess   *Sessions
	pb     *playback.Service
	clock  *offClock
	chans  *fakeChannels
	tc     *fakeTC
	tm     sessionTiming
	logins atomic.Int64
	acct   int64
}

type sessOpt struct {
	transcode bool
	timing    func(*sessionTiming)
}

func newSessEnv(t *testing.T, o sessOpt) *sessEnv {
	t.Helper()
	ctx := context.Background()
	log := slog.New(slog.DiscardHandler)
	db, err := storetest.Open(ctx, store.Options{ConfigDir: t.TempDir(), Version: "test", Logger: log})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	se := &sessEnv{db: db, rights: NewRights(log), clock: &offClock{}}
	se.tm = defaultTiming()
	se.tm.sweep = 20 * time.Millisecond
	se.tm.tuneWait = TuneWait / sessSpeed * 4 // 1.2 s: the simulator runs ten times faster
	se.tm.firstByte = se.tm.firstByte / sessSpeed
	if o.timing != nil {
		o.timing(&se.tm)
	}
	se.pb = playback.New(db, log, playback.WithClock(se.clock.now))
	so := SessionOptions{DB: db, Key: []byte("live-token-test-key-0123456789ab"), Rights: se.rights, Playback: se.pb,
		Logger: log, Now: se.clock.now, timing: &se.tm}
	if o.transcode {
		se.tc = newFakeTC()
		m, err := transcode.NewManager(transcode.ManagerOptions{Runner: transcode.Runner{FFmpegPath: "ffmpeg-not-run"},
			WorkDir: t.TempDir(), Backend: transcode.BackendSoftware, Budget: 100, Log: log})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(m.Close)
		so.Transcoder, so.Budget, so.Host = se.tc, m, transcode.Capabilities{Backend: transcode.BackendSoftware}
	}
	// The channels need the env, the env needs the sessions as owners: the resolver is filled later.
	se.chans = &fakeChannels{}
	so.Channels = se.chans
	se.sess = NewSessions(so)
	se.env = newEnv(t, sessSpeed, func(op *Options) { op.Owners = se.sess })
	se.chans.e = se.env
	se.sess.Bind(se.svc)
	se.pb.SetLiveTV(se.sess)
	rctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		_ = se.sess.Run(rctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	se.acct = se.exec(`INSERT INTO accounts (email, password_hash, role, is_owner, max_rating, all_libraries, can_live_tv, created_at, updated_at)
		VALUES ('family@example.invalid', 'x', 'user', 0, 18, 1, 1, 1, 1)`)
	return se
}

func (se *sessEnv) exec(q string, args ...any) int64 {
	se.t.Helper()
	res, err := se.db.Write.ExecContext(context.Background(), q, args...)
	if err != nil {
		se.t.Fatalf("%s: %v", q, err)
	}
	id, _ := res.LastInsertId()
	return id
}

// liveChannel adds a channel of the simulator with a row in live_channels of the same id.
func (se *sessEnv) liveChannel(id int64, name string, gop time.Duration, sc livetest.Channel) {
	se.t.Helper()
	se.channel(id, name, 1, sc, gop)
	se.exec(`INSERT INTO live_channels (id, name, name_norm, sort_key, created_at, updated_at) VALUES (?, ?, lower(?), lower(?), 1, 1)`,
		id, "Testsender "+name, name, name)
}

// profile adds a profile with the switch «Live-TV» and the given limits.
func (se *sessEnv) profile(name string, limits model.PlaybackLimits) model.Profile {
	col := func(v int) any {
		if v == 0 {
			return nil
		}
		return v
	}
	id := se.exec(`INSERT INTO profiles (account_id, name, max_rating, all_libraries, is_default, can_live_tv, max_streams, watch_limit_minutes, max_height, created_at, updated_at)
		VALUES (?, ?, 18, 1, 0, 1, ?, ?, ?, 1, 1)`, se.acct, name, col(limits.MaxStreams), col(limits.WatchLimitMinutes), col(limits.MaxHeight))
	return model.Profile{ID: id, AccountID: se.acct, Name: name, MaxRating: 18, CanLiveTV: true, Limits: limits, Effective: limits}
}

// login signs a profile in on a device of its own (a row in sessions).
func (se *sessEnv) login(p model.Profile) model.Session {
	n := se.logins.Add(1)
	id := se.exec(`INSERT INTO sessions (token_hash, account_id, profile_id, created_at, last_seen_at, expires_at)
		VALUES (?, ?, ?, 1, 1, ?)`, fmt.Sprintf("token-%d", n), p.AccountID, p.ID, time.Now().Add(24*30*time.Hour).UnixMilli())
	return model.Session{ID: id, Account: model.Account{ID: p.AccountID, Role: model.RoleUser, MaxRating: 18, CanLiveTV: true},
		Profile: p, DeviceID: fmt.Sprintf("%032x", n)}
}

var segRe = regexp.MustCompile(`(?m)^seg/(\d+)/(\d+)\?lt=(\S+)$`)

type listed struct {
	gen  int
	seq  int64
	disc bool
}

// viewer is one client of a session.
type viewer struct {
	se    *sessEnv
	login model.Session
	ls    model.LiveSession
}

func (se *sessEnv) create(login model.Session, channelID int64, caps *model.PlaybackCapabilities, out model.LiveOutput) (*viewer, error) {
	ls, err := se.sess.CreateSession(context.Background(), login, model.LiveSessionRequest{ChannelID: channelID, Capabilities: caps, Output: out})
	if err != nil {
		return nil, err
	}
	return &viewer{se: se, login: login, ls: ls}, nil
}

func (se *sessEnv) mustCreate(login model.Session, channelID int64) *viewer {
	se.t.Helper()
	v, err := se.create(login, channelID, nil, model.LiveOutput{})
	if err != nil {
		se.t.Fatalf("create on %d: %v", channelID, err)
	}
	return v
}

func (v *viewer) tune(channelID int64) error {
	ls, err := v.se.sess.Tune(context.Background(), v.login, v.ls.ID, model.LiveTuneRequest{ChannelID: channelID})
	if err == nil {
		v.ls = ls
	}
	return err
}

func (v *viewer) beat(playing bool) (model.LiveHeartbeat, error) {
	return v.se.sess.Heartbeat(context.Background(), v.login, v.ls.ID, model.LiveHeartbeatRequest{Playing: playing})
}

func (v *viewer) grant(playlist bool) (model.LiveGrant, error) {
	return v.se.sess.AuthorizePlay(context.Background(), v.ls.ID, v.ls.Tune, v.ls.Token, playlist)
}

// media reads the media playlist and returns its segments.
func (v *viewer) media() ([]listed, string, error) {
	g, err := v.grant(true)
	if err != nil {
		return nil, "", err
	}
	b, err := v.se.sess.Media(context.Background(), g)
	if err != nil {
		return nil, "", err
	}
	list := string(b)
	var out []listed
	disc := false
	for _, line := range strings.Split(list, "\n") {
		if line == "#EXT-X-DISCONTINUITY" {
			disc = true
			continue
		}
		if m := segRe.FindStringSubmatch(line); m != nil {
			gen, _ := strconv.Atoi(m[1])
			seq, _ := strconv.ParseInt(m[2], 10, 64)
			out = append(out, listed{gen: gen, seq: seq, disc: disc})
			disc = false
		}
	}
	return out, list, nil
}

func (v *viewer) segment(l listed) ([]byte, error) {
	g, err := v.grant(false)
	if err != nil {
		return nil, err
	}
	b, _, err := v.se.sess.Segment(context.Background(), g, l.gen, l.seq)
	return b, err
}

// waitSegments waits until the playlist lists at least n segments and returns them.
func (v *viewer) waitSegments(n int, within time.Duration) []listed {
	v.se.t.Helper()
	deadline := time.Now().Add(within)
	for {
		segs, _, err := v.media()
		if err == nil && len(segs) >= n {
			return segs
		}
		if time.Now().After(deadline) {
			v.se.t.Fatalf("session %s: fewer than %d segments within %v (%v)", v.ls.ID, n, within, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// follower fetches every new segment of a viewer until stop, with a heartbeat now and then, and
// records the sequence numbers, the largest gap between two fetches and the errors.
type follower struct {
	v       *viewer
	mu      sync.Mutex
	seqs    []int64
	errs    []error
	maxWait time.Duration
	stop    chan struct{}
	done    chan struct{}
}

func (v *viewer) follow() *follower {
	f := &follower{v: v, stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(f.done)
		var last int64 = -1
		lastAt := time.Now()
		beat := time.Now()
		for {
			select {
			case <-f.stop:
				return
			case <-time.After(5 * time.Millisecond):
			}
			if time.Since(beat) > 2*time.Second {
				beat = time.Now()
				if _, err := v.beat(true); err != nil {
					f.add(-1, fmt.Errorf("heartbeat: %w", err))
				}
			}
			segs, _, err := v.media()
			if err != nil {
				f.add(-1, err)
				continue
			}
			for _, l := range segs {
				if l.seq <= last {
					continue
				}
				if last >= 0 && l.seq != last+1 {
					f.add(-1, fmt.Errorf("sequence jumps from %d to %d", last, l.seq))
				}
				if _, err := v.segment(l); err != nil {
					f.add(-1, fmt.Errorf("segment %d: %w", l.seq, err))
				}
				last = l.seq
				f.mu.Lock()
				f.maxWait = max(f.maxWait, time.Since(lastAt))
				f.mu.Unlock()
				lastAt = time.Now()
				f.add(l.seq, nil)
			}
		}
	}()
	return f
}

func (f *follower) add(seq int64, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err != nil {
		f.errs = append(f.errs, err)
		return
	}
	f.seqs = append(f.seqs, seq)
}

func (f *follower) end() ([]int64, []error, time.Duration) {
	close(f.stop)
	<-f.done
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.seqs, f.errs, f.maxWait
}

// holds counts the viewer holds of a channel's stream.
func (se *sessEnv) holds(channelID int64) int { return se.svc.ChannelViewers(channelID) }

// pidsOf lists the PIDs of a TS segment.
func pidsOf(ts []byte) map[uint16]int {
	out := map[uint16]int{}
	for i := 0; i+mpegts.PacketSize <= len(ts); i += mpegts.PacketSize {
		out[mpegts.PID(ts[i:])]++
	}
	return out
}

// endedBy reads ended_by of a session row.
func (se *sessEnv) endedBy(id string) string {
	var by any
	if err := se.db.Read.QueryRow(`SELECT ended_by FROM live_sessions WHERE id = ?`, id).Scan(&by); err != nil {
		return "error: " + err.Error()
	}
	if by == nil {
		return ""
	}
	return fmt.Sprint(by)
}

// waitEndedBy waits until the row of a session ended with want (the row is written after the
// session left memory).
func (se *sessEnv) waitEndedBy(id, want string) {
	se.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		got := se.endedBy(id)
		if got == want {
			return
		}
		if time.Now().After(deadline) {
			se.t.Errorf("session %s ended by %q, want %q", id, got, want)
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}
