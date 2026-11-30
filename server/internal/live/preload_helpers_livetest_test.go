//go:build livetest

package live

import (
	"context"
	"slices"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Helpers of the preloading tests (stage 3, package P4): the zap lists of the fake viewer side,
// channels on sources with the switch «Vorladen für Sender dieser Quelle», and the preloads as the
// stream management holds them.

// GuideChannels makes the fake viewer side a zapLister: the visible channels by number; a group
// filter keeps the channels in preGroups.
func (c *fakeChannels) GuideChannels(_ context.Context, session model.Session, _ bool, groups []int64) ([]model.LiveChannel, error) {
	if !session.LiveRights().TV {
		return nil, model.ErrNotFound
	}
	c.e.res.mu.Lock()
	defer c.e.res.mu.Unlock()
	var out []model.LiveChannel
	for id, fc := range c.e.res.chans {
		if !fc.ch.Visible {
			continue
		}
		if len(groups) > 0 && !slices.Contains(preGroups[groups[0]], id) {
			continue
		}
		out = append(out, model.LiveChannel{ID: id, Name: fc.ch.Name, Number: fc.ch.Number})
	}
	slices.SortFunc(out, func(a, b model.LiveChannel) int { return a.Number - b.Number })
	return out, nil
}

// Favorites makes the fake viewer side a zapLister: the channels in preFavorites, in that order.
func (c *fakeChannels) Favorites(_ context.Context, _ model.Session) ([]model.LiveChannel, error) {
	out := make([]model.LiveChannel, 0, len(preFavorites))
	for _, id := range preFavorites {
		out = append(out, model.LiveChannel{ID: id})
	}
	return out, nil
}

// preGroups and preFavorites are the groups and favourites of the fake viewer side (set by a
// test before it starts sessions; the tests of this file do not run in parallel).
var (
	preGroups    = map[int64][]int64{}
	preFavorites []int64
)

// preChannel adds a channel of the simulator with its row in live_channels and one entry on
// source, whose switch is on or off.
func (se *sessEnv) preChannel(id int64, name string, source int64, switchOn bool, sc livetest.Channel) {
	se.t.Helper()
	sc.Burst = true
	se.liveChannel(id, name, time.Second, sc)
	e := se.entry(id, name, source, 1)
	e.PreloadEnabled = switchOn
	se.res.setEntries(id, []Entry{e})
}

// preConfig switches the preloading on with perDir neighbours per direction and limit in all.
func (se *sessEnv) preConfig(on bool, perDir, limit int) {
	se.res.setConfig(func(c *model.LiveConfig) {
		c.Preload, c.PreloadPerDirection, c.PreloadMax = on, perDir, limit
	})
}

func (se *sessEnv) preloader() *preloader { return se.svc.pre.(*preloader) }

// preloaded lists the channels whose stream has a preload hold, in order.
func (se *sessEnv) preloaded() []int64 {
	se.svc.mu.Lock()
	defer se.svc.mu.Unlock()
	var out []int64
	for id, st := range se.svc.streams {
		if st.ending {
			continue
		}
		for h := range st.holds {
			if h.kind == holdPreload {
				out = append(out, id)
				break
			}
		}
	}
	slices.Sort(out)
	return out
}

// preSource returns the source of the entry the stream of the channel uses (0: no stream).
func (se *sessEnv) preSource(id int64) int64 {
	se.svc.mu.Lock()
	defer se.svc.mu.Unlock()
	if st := se.svc.streams[id]; st != nil {
		return st.cur.SourceID
	}
	return 0
}

// liveStreams counts the streams that do not end.
func (se *sessEnv) liveStreams() int {
	se.svc.mu.Lock()
	defer se.svc.mu.Unlock()
	n := 0
	for _, st := range se.svc.streams {
		if !st.ending {
			n++
		}
	}
	return n
}

// waitPreloaded waits until exactly want is preloaded.
func (se *sessEnv) waitPreloaded(within time.Duration, want ...int64) {
	se.t.Helper()
	slices.Sort(want)
	deadline := time.Now().Add(within)
	for {
		got := se.preloaded()
		if slices.Equal(got, want) {
			return
		}
		if time.Now().After(deadline) {
			se.t.Fatalf("preloaded %v, want %v", got, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// tuneDir switches the session with a direction and a zap list, one tune a second on the session
// clock (the throttle of 04 8.5).
func (v *viewer) tuneDir(channelID int64, dir string, list *model.LiveZapList) error {
	v.se.clock.advance(time.Second)
	ls, err := v.se.sess.Tune(context.Background(), v.login, v.ls.ID,
		model.LiveTuneRequest{ChannelID: channelID, Direction: dir, ZapList: list})
	if err == nil {
		v.ls = ls
	}
	return err
}
