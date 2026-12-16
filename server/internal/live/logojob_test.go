package live

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// logoCounter is a fake logo source: it answers a PNG and counts the requests per path; onFirst
// runs once, at the first request.
type logoCounter struct {
	mu      sync.Mutex
	by      map[string]int
	onFirst func()
	fail    bool // answer 404
}

func (c *logoCounter) ServeHTTP(w http.ResponseWriter, r *http.Request, src []byte) {
	c.mu.Lock()
	c.by[r.URL.Path]++
	first, fail := c.onFirst, c.fail
	c.onFirst = nil
	c.mu.Unlock()
	if first != nil {
		first()
	}
	if fail {
		http.NotFound(w, r)
		return
	}
	_, _ = w.Write(src)
}

func (c *logoCounter) counts() map[string]int {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]int, len(c.by))
	for k, v := range c.by {
		out[k] = v
	}
	return out
}

func (c *logoCounter) reset(onFirst func()) {
	c.mu.Lock()
	c.by, c.onFirst = map[string]int{}, onFirst
	c.mu.Unlock()
}

// logoEnv is a started service with a fake logo source and a list of n channels «K0» … with the
// logo /k<i>.png each; it returns the channel ids in order.
func logoEnv(t *testing.T, n int, setup func(e *env)) (*env, *logoCounter, []int64) {
	t.Helper()
	src := pngLogo(t)
	c := &logoCounter{by: map[string]int{}}
	lu := livetest.NewUpstream(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { c.ServeHTTP(w, r, src) }))
	t.Cleanup(lu.Close)
	e, r := grantEnv(t, WithCacheDir(t.TempDir()), WithLogoRecoder(&fakeRecoder{}))
	r.set(logoHost, logoHost, lu)
	if setup != nil {
		setup(e)
	}
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for i := range n {
		fmt.Fprintf(&b, "#EXTINF:-1 tvg-chno=\"%d\" tvg-logo=\"http://198.51.100.21/k%d.png\",K%d\nhttp://198.51.100.7/%d.ts\n", i+1, i, i, i)
	}
	e.answer().set(listAddress, b.String())
	list := e.createList("Liste", listAddress, model.LiveSourceInput{})
	e.s.bg.Wait()
	chs := e.channelsOf(list.ID)
	ids := make([]int64, n)
	for i := range n {
		ids[i] = chs[fmt.Sprintf("K%d", i)].id
	}
	return e, c, ids
}

// logoState reads live_channels.logo_state of a channel.
func logoState(t *testing.T, e *env, id int64) string {
	t.Helper()
	var state string
	if err := e.db.Read.QueryRow(`SELECT logo_state FROM live_channels WHERE id = ?`, id).Scan(&state); err != nil {
		t.Fatal(err)
	}
	return state
}

// TestLogoJobSkipsChannelsSwitchedOff: channels switched off while the logo job runs are not
// fetched and not marked failed; their logos stay due for when they are on again.
func TestLogoJobSkipsChannelsSwitchedOff(t *testing.T) {
	e, c, ids := logoEnv(t, 4, nil)
	if got := c.counts(); len(got) != 4 {
		t.Fatalf("logos after the sync %v", got)
	}
	if _, err := e.db.Write.Exec(`UPDATE live_channels SET logo_state = 'none'`); err != nil {
		t.Fatal(err)
	}
	c.reset(func() { // the administrator switches the others off while the first logo loads
		if _, err := e.s.UpdateChannels(t.Context(), model.LiveChannelsInput{IDs: ids[1:], Enabled: ptr(false)}); err != nil {
			t.Error(err)
		}
	})
	if err := e.s.FetchLogos(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := c.counts(); len(got) != 1 || got["/k0.png"] != 1 {
		t.Fatalf("requests %v, want only the channel still on", got)
	}
	for _, id := range ids[1:] {
		if s := logoState(t, e, id); s != "none" {
			t.Errorf("channel %d: logo state %q, want none (skipped, not failed)", id, s)
		}
	}
}

// TestLogoWhenSwitchedOn: a channel switched on, by itself or in bulk, gets its logo not fetched
// yet at once, not with the daily run; switching off fetches nothing.
func TestLogoWhenSwitchedOn(t *testing.T) {
	e, c, ids := logoEnv(t, 3, nil)
	if _, err := e.db.Write.Exec(`UPDATE live_channels SET enabled = 0, logo_state = 'none'`); err != nil {
		t.Fatal(err)
	}
	if err := e.s.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	c.reset(nil)
	if _, err := e.s.UpdateChannels(t.Context(), model.LiveChannelsInput{IDs: ids, Enabled: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	e.s.bg.Wait()
	if got := c.counts(); len(got) != 0 {
		t.Fatalf("switching off fetched %v", got)
	}
	if _, err := e.s.UpdateChannel(t.Context(), ids[0], model.LiveChannelInput{Enabled: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	e.s.bg.Wait()
	if got := c.counts(); len(got) != 1 || got["/k0.png"] != 1 || logoState(t, e, ids[0]) != logoOK {
		t.Fatalf("after switching one on: requests %v, state %q", got, logoState(t, e, ids[0]))
	}
	if _, err := e.s.UpdateChannels(t.Context(), model.LiveChannelsInput{IDs: ids[1:], Enabled: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	e.s.bg.Wait()
	if got := c.counts(); len(got) != 3 || got["/k1.png"] != 1 || got["/k2.png"] != 1 {
		t.Fatalf("after switching two on in bulk: requests %v", got)
	}
}

// TestLogoJobInPortions: the logo job fetches a portion and queues the rest as a new job, so a
// programme load queued meanwhile gets the worker in between; a channel switched on behind the
// position of the run is fetched by the next portion (it starts from the first channel again);
// every logo is fetched once, and switching on queues one job, not one per channel.
func TestLogoJobInPortions(t *testing.T) {
	var q *jobs.Queue
	e, c, ids := logoEnv(t, 5, func(e *env) {
		q = jobs.NewQueue(e.db.Write, time.Now)
		e.s.o.queue = q
		e.s.logoPortion = 2
	})
	if got := c.counts(); len(got) != 0 {
		t.Fatalf("logos fetched without the job: %v", got)
	}
	if _, err := e.s.UpdateChannels(t.Context(), model.LiveChannelsInput{IDs: ids[:1], Enabled: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	types := []string{JobEpgLoad, JobLogosFetch}
	run := func(want string) {
		t.Helper()
		j, err := q.Claim(t.Context(), "w", types)
		if err != nil || j == nil || j.Type != want {
			t.Fatalf("claimed %+v (%v), want %s", j, err, want)
		}
		if j.Type == JobLogosFetch {
			if err := e.s.handleLogosFetch(t.Context(), j); err != nil {
				t.Fatal(err)
			}
		}
		if err := q.Complete(t.Context(), "w", j.ID); err != nil {
			t.Fatal(err)
		}
	}
	run(JobLogosFetch)
	if got := c.counts(); len(got) != 2 || got["/k1.png"] != 1 || got["/k2.png"] != 1 {
		t.Fatalf("first portion %v", got)
	}
	if err := e.s.RefreshEpg(t.Context()); err != nil {
		t.Fatal(err)
	}
	run(JobEpgLoad) // before the rest of the logos
	if _, err := e.s.UpdateChannels(t.Context(), model.LiveChannelsInput{IDs: ids[:1], Enabled: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if active, err := q.ListActive(t.Context(), JobLogosFetch); err != nil || len(active) != 1 {
		t.Fatalf("logo jobs after switching on: %d (%v), want the one waiting", len(active), err)
	}
	run(JobLogosFetch)
	run(JobLogosFetch)
	if j, err := q.Claim(t.Context(), "w", types); err != nil || j != nil {
		t.Fatalf("left over %+v %v", j, err)
	}
	got := c.counts()
	for i := range 5 {
		if got[fmt.Sprintf("/k%d.png", i)] != 1 {
			t.Fatalf("requests %v, want each logo once", got)
		}
	}
}

// TestLogoJobFailsOnceAtTheEnd: logos that fail in the portions of a run make only its last portion
// fail, with the count of the whole run.
func TestLogoJobFailsOnceAtTheEnd(t *testing.T) {
	var q *jobs.Queue
	e, c, _ := logoEnv(t, 3, func(e *env) {
		q = jobs.NewQueue(e.db.Write, time.Now)
		e.s.o.queue = q
		e.s.logoPortion = 2
	})
	c.mu.Lock()
	c.fail = true
	c.mu.Unlock()
	var errs []error
	for {
		j, err := q.Claim(t.Context(), "w", []string{JobLogosFetch})
		if err != nil {
			t.Fatal(err)
		}
		if j == nil {
			break
		}
		errs = append(errs, e.s.handleLogosFetch(t.Context(), j))
		if err := q.Complete(t.Context(), "w", j.ID); err != nil {
			t.Fatal(err)
		}
	}
	if len(errs) != 2 || errs[0] != nil || errs[1] == nil || !strings.Contains(errs[1].Error(), "3 channel logos") {
		t.Fatalf("portions answered %v, want nil and then the 3 failed logos", errs)
	}
}
