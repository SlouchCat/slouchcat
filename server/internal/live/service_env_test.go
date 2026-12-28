package live

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/playback"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
	"github.com/slouchcat/slouchcat/server/internal/store/storetest"
)

// The service is what the api wires (B5) and the playback service is what it asks for the limits.
var (
	_ api.LiveService = (*Service)(nil)
	_ WatchClock      = (*playback.Service)(nil)
)

// fakeWatch stands in for the playback service: a fixed watch time and fixed playback streams,
// and how often each was asked (K31-N-02: a profile without limits is never asked).
type fakeWatch struct {
	mu         sync.Mutex
	limit      int // 0: no daily limit (WatchTime answers nil)
	remaining  int
	profile    int // playback streams of the profile
	account    int // playback streams of the account
	watchCalls int
	countCalls int
	onCount    func() // runs inside CountStreams, before it answers
}

func (f *fakeWatch) WatchTime(context.Context, model.Profile, time.Time) (*model.WatchTime, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.watchCalls++
	if f.limit == 0 {
		return nil, nil
	}
	return &model.WatchTime{LimitMinutes: f.limit, UsedMinutes: f.limit - f.remaining, RemainingMinutes: f.remaining}, nil
}

func (f *fakeWatch) CountStreams(ctx context.Context, _ model.Session, _ time.Time) (int, int, error) {
	f.mu.Lock()
	f.countCalls++
	hook, profile, account := f.onCount, f.profile, f.account
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	if err := ctx.Err(); err != nil {
		return 0, 0, fmt.Errorf("count active playback sessions: %w", err)
	}
	return profile, account, nil
}

func (f *fakeWatch) set(fn func(f *fakeWatch)) {
	f.mu.Lock()
	fn(f)
	f.mu.Unlock()
}

func (f *fakeWatch) calls() (watch, count int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.watchCalls, f.countCalls
}

// env is a service on a migrated test database. Its sources open pipes (the opener seam), unless
// real is set, then their HTTP receivers.
type env struct {
	t     *testing.T
	s     *Service
	db    *store.DB
	pipe  *pipeSource
	watch *fakeWatch
	// clock is the time setNow set; nil is the real one.
	clock atomic.Pointer[time.Time]
	// sound, if not 0, is the stream type of the sound of the channels feed sends (AAC otherwise).
	sound uint8
	// picture, if not nil, changes the picture of the channels feed sends (H.264 with an SPS that
	// leaves interlace unknown otherwise).
	picture func(*livetest.Stream)
}

func newEnv(t *testing.T, real bool, opts ...Option) *env {
	t.Helper()
	db, err := storetest.Open(t.Context(), store.Options{ConfigDir: t.TempDir(), Version: "test", Logger: discardLog()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	keys, err := secrets.Load(t.TempDir(), discardLog())
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, db: db, pipe: newPipeSource(), watch: &fakeWatch{}}
	e.s = New(db, keys, discardLog(), append([]Option{WithWatch(e.watch)}, opts...)...)
	e.s.now = e.now
	e.s.lookup = publicLookup
	e.s.own = nil // the networks of the machine that runs the test do not matter
	e.s.probeOpen = func(string) opener { return tsAnswer }
	e.s.xtreamOff = true // the made-up addresses of testAddress have Xtream marks
	if !real {
		e.s.openFor = func(int64) opener { return e.pipe.open }
	}
	return e
}

// now is the clock of the service: the real time until setNow.
func (e *env) now() time.Time {
	if at := e.clock.Load(); at != nil {
		return *at
	}
	return time.Now()
}

// setNow stops the clock of the service at the given time. It is safe while the service runs: its loop
// and the loads in the background read the clock at any time, so a test never replaces e.s.now after
// start, nor a variable that e.s.now reads.
func (e *env) setNow(at time.Time) { e.clock.Store(&at) }

// publicLookup resolves every name to a public address of the documentation range.
func publicLookup(context.Context, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr("198.51.100.200")}, nil
}

// start starts the service; Stop runs at the end of the test, before the database closes.
func (e *env) start() {
	e.t.Helper()
	if err := e.s.Start(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(e.s.Stop)
}

// testAddress is a made-up provider address with credentials in every place they travel.
func testAddress(n int) string {
	return "http://iptvuser:pw-FAKE-" + strconv.Itoa(n) + "@198.51.100.7:8080/live/iptvuser/pw-FAKE/" + strconv.Itoa(n) + ".ts?token=tok-FAKE"
}

func (e *env) addSource(name, address string) model.LiveSource {
	e.t.Helper()
	src, err := e.s.CreateSource(e.t.Context(), model.LiveSourceInput{Name: &name, Address: &address})
	if err != nil {
		e.t.Fatalf("create source %q: %v", name, err)
	}
	return src
}

// tsAnswer is the answer of a stream address to a probe: a few MPEG-TS pictures.
func tsAnswer(context.Context) (io.ReadCloser, error) {
	st := livetest.NewStream()
	return io.NopCloser(bytes.NewReader(append(st.Tables(), st.Frames(3)...))), nil
}

// insertSource stores a single address without the probe (no slot, no fetch), as package 1 did.
func (e *env) insertSource(name, address string) model.LiveSource {
	e.t.Helper()
	enc, err := e.s.keys.Encrypt(address)
	if err != nil {
		e.t.Fatal(err)
	}
	q := liveq.New(e.db.Write)
	src, err := q.InsertLiveSource(e.t.Context(), liveq.InsertLiveSourceParams{Name: name, AddressEnc: sql.NullString{String: enc, Valid: true},
		Origin: originOf(address), Now: 1})
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := q.InsertLiveChannel(e.t.Context(), liveq.InsertLiveChannelParams{SourceID: src.ID, Name: name, StreamUrlEnc: enc, Now: 1}); err != nil {
		e.t.Fatal(err)
	}
	if err := e.s.reload(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
	out, err := e.s.getSource(e.t.Context(), src.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return out
}

// viewerSession is a session of the phone app whose account and profile may watch.
func viewerSession(sessionID, accountID, profileID int64) model.Session {
	return model.Session{ID: sessionID, Kind: model.SessionApp,
		Account: model.Account{ID: accountID, LiveTV: true}, Profile: model.Profile{ID: profileID, LiveTV: true}}
}

// fetch is one running ServeStream.
type fetch struct {
	d      *device
	cancel context.CancelFunc
	done   chan error
}

// fetch starts a fetch of the channel; header holds name, value pairs of request headers, and a
// pair named "?" the query of the request.
func (e *env) fetch(session model.Session, channelID int64, header ...string) *fetch {
	ctx, cancel := context.WithCancel(context.Background())
	target := "/api/v1/live/channels/" + strconv.FormatInt(channelID, 10) + "/stream"
	for i := 0; i+1 < len(header); i += 2 {
		if header[i] == "?" {
			target += "?" + header[i+1]
		}
	}
	r := httptest.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	r.RemoteAddr = "192.168.1.50:40000" // a device at home («Nur im Heimnetz», the default of multicast)
	for i := 0; i+1 < len(header); i += 2 {
		if header[i] != "?" {
			r.Header.Set(header[i], header[i+1])
		}
	}
	f := &fetch{d: &device{}, cancel: cancel, done: make(chan error, 1)}
	go func() { f.done <- e.s.ServeStream(f.d, r, session, channelID) }()
	e.t.Cleanup(cancel)
	return f
}

// refused runs a fetch that must be refused before admission and returns its error.
func (e *env) refused(session model.Session, channelID int64, header ...string) error {
	e.t.Helper()
	f := e.fetch(session, channelID, header...)
	err := <-f.done
	if err == nil {
		e.t.Fatalf("fetch of channel %d was admitted", channelID)
	}
	if f.d.statusCode() != 0 || len(f.d.bytes()) != 0 {
		e.t.Fatalf("a refused fetch wrote status %d and %d bytes", f.d.statusCode(), len(f.d.bytes()))
	}
	return err
}

// waitData waits (in bubble time or briefly in real time) until the fetch got channel data.
func (f *fetch) waitData(t *testing.T) {
	t.Helper()
	for range 2000 {
		if len(f.d.bytes()) > 0 {
			return
		}
		select {
		case err := <-f.done:
			t.Fatalf("fetch ended before data: %v", err)
		default:
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("no data")
}

// stop ends the fetch from the device side and waits for ServeStream.
func (f *fetch) stop(t *testing.T) {
	t.Helper()
	f.cancel()
	if err := <-f.done; err != nil {
		t.Fatalf("admitted fetch returned %v", err)
	}
}

// feed sends a synthetic channel into every connection of the pipe source, in bubble real time,
// until the reception closes it.
func (e *env) feed() {
	ctx := e.t.Context()
	go func() {
		for {
			select {
			case w := <-e.pipe.conns:
				go feedStream(ctx, w, e.sound, e.picture)
			case <-ctx.Done():
				return
			}
		}
	}()
}

// feedUntilClosed feeds w until the reception closes it or the test ends.
func feedUntilClosed(ctx context.Context, w *io.PipeWriter) { feedStream(ctx, w, 0, nil) }

// feedStream is feedUntilClosed with the stream type of the sound (0: AAC) and a change of the
// picture (nil: none).
func feedStream(ctx context.Context, w *io.PipeWriter, sound uint8, picture func(*livetest.Stream)) {
	s := livetest.NewStream()
	if sound != 0 {
		s.PMT.Streams[1].Type = sound
	}
	if picture != nil {
		picture(s)
	}
	t := time.NewTicker(s.FrameDur)
	defer t.Stop()
	for {
		if _, err := w.Write(s.Next()); err != nil {
			return
		}
		select {
		case <-t.C:
		case <-ctx.Done():
			_ = w.Close()
			return
		}
	}
}

// opens is how many connections the pipe source opened.
func (e *env) opens() int { return len(e.pipe.openTimes()) }

func isNotFound(err error) bool { return errors.Is(err, model.ErrNotFound) }

// seedViewer stores account 1 with profile 10 and its login session 1, all with the right to watch,
// for the watch time (live_watch_time refers to the profile) and the recheck.
func (e *env) seedViewer() {
	e.t.Helper()
	for _, q := range []string{
		`INSERT INTO accounts (id, email, password_hash, role, max_rating, all_libraries, created_at, updated_at, live_tv) VALUES (1, 'a@b.c', 'x', 'user', 18, 1, 0, 0, 1)`,
		`INSERT INTO profiles (id, account_id, name, max_rating, all_libraries, is_default, created_at, updated_at, live_tv) VALUES (10, 1, 'P', 18, 1, 1, 0, 0, 1)`,
		`INSERT INTO sessions (id, token_hash, account_id, profile_id, created_at, last_seen_at, expires_at) VALUES (1, 'h', 1, 10, 0, 0, 4102444800000)`,
	} {
		if _, err := e.db.Write.ExecContext(e.t.Context(), q); err != nil {
			e.t.Fatal(err)
		}
	}
}

// channels is ListChannels without the groups: the channels a viewer sees from the place of r.
func (e *env) channels(ctx context.Context, r *http.Request, session model.Session) ([]model.LiveChannel, error) {
	list, err := e.s.ListChannels(ctx, r, session)
	return list.Channels, err
}
