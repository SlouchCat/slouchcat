package live

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestStatus is the overview of 11.6: slots, viewers with their form, channels received without
// a viewer, problems once per cause with the class only, and «unruhige Quelle» from the counters
// of the last hour (5.7, 17.3).
func TestStatus(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 3, 2, 1)
		f := e.fetch(viewerSession(1, 1, 10), ch[0])
		f.waitData(t)
		st, err := e.s.Status(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(st.Sources) != 1 || st.Sources[0].SlotsInUse != 1 || st.Sources[0].Slots != 3 || st.Sources[0].State != model.LiveStateReceiving {
			t.Fatalf("sources: %+v", st.Sources)
		}
		if len(st.Viewers) != 1 || st.Viewers[0].ChannelID != ch[0] || st.Viewers[0].Form != "original" || st.Viewers[0].Since.IsZero() {
			t.Fatalf("viewers: %+v", st.Viewers)
		}
		e.s.mu.Lock()
		counted := e.s.recs[ch[0]].ring.counts == e.s.countsOf(ch[0])
		e.s.mu.Unlock()
		if !counted {
			t.Fatal("the reception does not count into its channel's counters")
		}
		f.stop(t)
		settle()
		if st, _ = e.s.Status(t.Context()); len(st.Viewers) != 0 || len(st.Warm) != 1 || st.Warm[0].Reason != "linger" {
			t.Fatalf("after the viewer: %+v %+v", st.Viewers, st.Warm)
		}

		// A rejected login is one problem of the source, with its class.
		time.Sleep(lingerDefault + time.Second)
		settle()
		e.pipe.setFail(source.ErrAuthRejected)
		for i, id := range ch {
			if err := <-e.fetch(viewerSession(int64(2+i), 1, 10), id).done; err == nil {
				t.Fatalf("channel %d played with a rejected login", id)
			}
			settle()
		}
		settle()
		st, _ = e.s.Status(t.Context())
		if len(st.Problems) != 1 || st.Problems[0].Kind != model.LiveProblemAuthRejected || st.Problems[0].Channels != 2 ||
			st.Problems[0].Detail != model.LiveProblemAuthRejected {
			t.Fatalf("problems: %+v", st.Problems)
		}

		// Six generations in the last hour make the source unsteady; an hour later it calms down.
		for range unsteadyPerHour {
			e.s.countsOf(ch[0]).generation()
		}
		e.s.countsOf(ch[0]).withoutIDR()
		st, _ = e.s.Status(t.Context())
		if len(st.Problems) != 2 || st.Problems[1].Kind != "unsteady" || st.Problems[1].Channels != 1 {
			t.Fatalf("unsteady: %+v", st.Problems)
		}
		chs, err := e.s.ListAdminChannels(t.Context(), model.LiveAdminChannelFilter{})
		if err != nil || chs[0].GenerationsPerHour != unsteadyPerHour || chs[0].EntriesWithoutIDR != 1 || chs[1].GenerationsPerHour != 0 {
			t.Fatalf("counters: %+v %v", chs, err)
		}
		time.Sleep(time.Hour)
		if gens, x := e.s.countsRead(ch[0]); gens != 0 || x != 0 {
			t.Fatalf("an hour later: %d generations, %d without IDR", gens, x)
		}
	})
}

// TestEndViewer: «Beenden» ends the fetch from the server side; an unknown viewer is 404.
func TestEndViewer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 3, 1, 1)
		f := e.fetch(viewerSession(1, 1, 10), ch[0])
		f.waitData(t)
		st, err := e.s.Status(t.Context())
		if err != nil || len(st.Viewers) != 1 {
			t.Fatalf("viewers: %+v %v", st.Viewers, err)
		}
		if err := e.s.EndViewer(t.Context(), st.Viewers[0].ID); err != nil {
			t.Fatal(err)
		}
		if err := <-f.done; err != nil { // admitted: it wrote the stream and ends without an answer
			t.Fatalf("ended fetch: %v", err)
		}
		if st, _ := e.s.Status(t.Context()); len(st.Viewers) != 0 {
			t.Fatalf("still watching: %+v", st.Viewers)
		}
		if err := e.s.EndViewer(t.Context(), st.Viewers[0].ID); !isNotFound(err) {
			t.Fatalf("a second end: %v", err)
		}
	})
}

// TestCheckChannel is plan B.28: «Sender prüfen» receives the channel without a viewer; without a
// free slot it waits in memory and runs once one is free; a running reception is the check.
func TestCheckChannel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		e.seedViewer() // the recheck keeps a fetch of a stored session
		ch := e.insertChannels(model.LiveSourceList, 1, 2, 1)
		time.Sleep(restartHold) // no channel without a viewer right after a start (5.6)
		f := e.fetch(viewerSession(1, 1, 10), ch[0])
		f.waitData(t)
		c, err := e.s.CheckChannel(t.Context(), ch[1])
		if err != nil || c.State != "queued" || !e.s.checkQueued(ch[1]) {
			t.Fatalf("check without a slot: %+v %v", c, err)
		}
		f.stop(t)
		time.Sleep(lingerDefault + 2*checkEvery)
		settle()
		if !e.s.warm(ch[1]) || e.s.checkQueued(ch[1]) {
			t.Fatalf("the waiting check did not run: warm %s", e.warmSet(ch...))
		}
		if c, err := e.s.CheckChannel(t.Context(), ch[1]); err != nil || c.State != "running" {
			t.Fatalf("check of a received channel: %+v %v", c, err)
		}
		if _, err := e.s.CheckChannel(t.Context(), 9999); !errors.Is(err, model.ErrNotFound) {
			t.Fatalf("unknown channel: %v", err)
		}
	})
}
