package live

import (
	"context"
	"errors"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// check asks for a check of a channel.
func (e *env) check(id int64) model.LiveChannelCheck {
	e.t.Helper()
	c, err := e.s.CheckChannel(e.t.Context(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	return c
}

// checkOf is the check of a channel in the overview, the zero value without one.
func (e *env) checkOf(id int64) model.LiveChannelCheck {
	e.t.Helper()
	st, err := e.s.Status(e.t.Context())
	if err != nil {
		e.t.Fatal(err)
	}
	for _, c := range st.Checks {
		if c.ChannelID == id {
			return c
		}
	}
	return model.LiveChannelCheck{}
}

// TestCheckChannel is plan B.28 and concept 34 section 4.5: «Sender prüfen» receives the channel without
// a viewer; without a free slot it waits in memory and runs once one is free; its result stands in the
// overview, and its slot is free again at once.
func TestCheckChannel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		e.seedViewer() // the recheck keeps a fetch of a stored session
		ch := e.insertChannels(model.LiveSourceList, 1, 3, 1)
		time.Sleep(restartHold) // no channel without a viewer right after a start (5.6)
		f := e.fetch(viewerSession(1, 1, 10), ch[0])
		f.waitData(t)
		asked := e.check(ch[1])
		if asked.State != "queued" || asked.ID == 0 || asked.ChannelID != ch[1] || asked.RequestedAt.IsZero() || !asked.FinishedAt.IsZero() {
			t.Fatalf("check without a slot: %+v", asked)
		}
		e.check(ch[2])
		if again := e.check(ch[1]); again.ID != asked.ID {
			t.Fatalf("a second request while it waits: %+v", again)
		}
		f.stop(t)
		time.Sleep(lingerDefault + lockMax)
		settle()
		for _, id := range ch[1:] {
			if c := e.checkOf(id); c.State != "ok" || c.Problem != "" || c.FinishedAt.IsZero() || e.s.warm(id) {
				t.Fatalf("channel %d: %+v, warm %v", id, c, e.s.warm(id))
			}
		}
		if c := e.checkOf(ch[1]); c.ID != asked.ID {
			t.Fatalf("result of another check: %+v, asked %+v", c, asked)
		}
		// A new check, not the old result; it may be done by the time the answer is written.
		if old, c := e.checkOf(ch[1]), e.check(ch[1]); c.ID <= old.ID || !c.RequestedAt.After(old.FinishedAt) {
			t.Fatalf("a new check answers the old result: %+v, before %+v", c, old)
		}
		if _, err := e.s.CheckChannel(t.Context(), 9999); !errors.Is(err, model.ErrNotFound) {
			t.Fatalf("unknown channel: %v", err)
		}
		time.Sleep(checkKept + lockMax)
		if c := e.checkOf(ch[2]); c.ID != 0 {
			t.Fatalf("still kept: %+v", c)
		}
	})
}

// TestCheckChannelRunning: a channel somebody watches is checked on the running reception, by a start
// point after the request, and the viewer stays; one that stops says nothing and the check goes on.
func TestCheckChannelRunning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		e.seedViewer()
		ch := e.insertChannels(model.LiveSourceList, 1, 1, 1)
		time.Sleep(restartHold)
		f := e.fetch(viewerSession(1, 1, 10), ch[0])
		f.waitData(t)
		if c := e.check(ch[0]); c.State != "running" {
			t.Fatalf("an earlier start point counts: %+v", c)
		}
		time.Sleep(3 * time.Second)
		if c := e.checkOf(ch[0]); c.State != "ok" || !e.s.warm(ch[0]) {
			t.Fatalf("running reception: %+v", c)
		}
		f.stop(t)

		// The reception is stopped before it delivered.
		time.Sleep(lingerDefault + lockMax)
		wait := make(chan struct{})
		opens := 0
		e.s.openFor = func(int64) opener {
			opens++
			if opens > 1 {
				return e.pipe.open
			}
			return func(ctx context.Context) (io.ReadCloser, error) {
				close(wait)
				<-ctx.Done()
				return nil, ctx.Err()
			}
		}
		e.check(ch[0])
		<-wait
		e.s.mu.Lock()
		rc := e.s.recs[ch[0]]
		e.s.mu.Unlock()
		rc.stopFor(endGaveWay)
		<-rc.done
		if c := e.checkOf(ch[0]); c.State != "queued" {
			t.Fatalf("after its reception gave way: %+v", c)
		}
		time.Sleep(lockMax + 2*checkEvery)
		settle()
		if c := e.checkOf(ch[0]); c.State != "ok" || opens != 2 {
			t.Fatalf("tried again: %+v, %d receptions", c, opens)
		}
	})
}

// TestCheckChannelFails: what does not deliver is «no signal» or a failure with its class, whatever
// formats an earlier reception learned; at most checksAtOnce checks receive at a time.
func TestCheckChannelFails(t *testing.T) {
	silent := func(ctx context.Context) (io.ReadCloser, error) {
		r, w := io.Pipe()
		context.AfterFunc(ctx, func() { _ = w.Close() })
		return r, nil
	}
	fails := func(err error) opener {
		return func(context.Context) (io.ReadCloser, error) { return nil, err }
	}
	for name, c := range map[string]struct {
		open           opener
		state, problem string
	}{
		"silent":   {silent, "no_signal", "no_data"},
		"group":    {fails(source.ErrNoMulticastData), "no_signal", "no_multicast_data"},
		"login":    {fails(source.ErrAuthRejected), "failed", "auth_rejected"},
		"dead":     {fails(errors.New("refused")), "failed", "unreachable"},
		"no video": {fails(errEncrypted), "failed", "encrypted"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newEnv(t, false)
				e.start()
				e.s.openFor = func(int64) opener { return c.open }
				ch := e.insertChannels(model.LiveSourceList, 8, 6, 1)
				if _, err := e.db.Write.Exec(`UPDATE live_channels SET formats = '["h264","aac"]'`); err != nil {
					t.Fatal(err)
				}
				if err := e.s.reload(t.Context()); err != nil {
					t.Fatal(err)
				}
				time.Sleep(restartHold)
				running := 0
				for _, id := range ch {
					if e.check(id).State == "running" {
						running++
					}
				}
				if name == "silent" && running != checksAtOnce { // the others may end between two requests
					t.Fatalf("%d checks at a time", running)
				}
				time.Sleep(2 * (checkLimit + 15*time.Second))
				settle()
				for _, id := range ch {
					got := e.checkOf(id)
					if got.State != c.state || got.Problem != c.problem || got.FinishedAt.IsZero() || e.s.warm(id) {
						t.Fatalf("channel %d: %+v, warm %v", id, got, e.s.warm(id))
					}
				}
				// Another address: the result says nothing about it.
				if _, err := e.db.Write.Exec(`UPDATE live_channels SET stream_url_enc = (SELECT stream_url_enc FROM live_channels WHERE id = ?) WHERE id = ?`, ch[1], ch[0]); err != nil {
					t.Fatal(err)
				}
				if err := e.s.reload(t.Context()); err != nil {
					t.Fatal(err)
				}
				if got := e.checkOf(ch[0]); got.ID != 0 {
					t.Fatalf("result of the old address: %+v", got)
				}
			})
		})
	}
}
