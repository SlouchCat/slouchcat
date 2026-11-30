//go:build livetest

package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// Stage 1b end to end against the source simulator (concept 28, package P6): the merge of two
// channels of two sources through the API, with the receivers on the simulator (T-2, B-9,
// AK-L-057), and the held back list from the shrunk list to «Liste trotzdem so übernehmen»
// (U-7, 07 7.3 step 3). Runs with `go test -tags livetest ./internal/api -run Sim`.

// simOpen counts the open connections of the simulator over every path.
func simOpen(sim *livetest.Sim) int {
	n := 0
	for _, st := range sim.AllStats() {
		n += st.Open
	}
	return n
}

// waitUntil polls cond every 50 ms for up to within.
func waitUntil(t *testing.T, within time.Duration, what string, cond func() bool) {
	t.Helper()
	t0 := time.Now()
	for !cond() {
		if time.Since(t0) > within {
			t.Fatalf("%s: not within %s", what, within)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Two sources on the simulator, one channel each, one viewer on each. Merging the second channel
// into the first asks the confirmation of the one viewer of the given up channel; afterwards its
// receiver ends within 5 s, the viewer of the channel that stays plays on, and the simulator has
// exactly one open connection (never two receivers for one channel). Splitting the entry the
// receiver does not run on asks no confirmation although the channel has a viewer (StreamViewers,
// wired as in main) and keeps that viewer; the new channel stands on its own.
func TestLiveMergeEndToEndSim(t *testing.T) {
	s := newSimLive(t)
	h := s.h
	start := func(token string, ch int64) gen.LiveSession {
		t.Helper()
		rec := send(t, h, http.MethodPost, BasePath+"/live/sessions", token, fmt.Sprintf(`{"channelId":%d,"capabilities":`+
			`{"video":["h264"],"audio":["aac"],"hls":"mse"}}`, ch), nil)
		if rec.Code != http.StatusCreated {
			t.Fatalf("createLiveSession %s on %d: %d %s", token, ch, rec.Code, rec.Body.String())
		}
		var ls gen.LiveSession
		decode(t, rec, &ls)
		return ls
	}
	keepViewer := start("pg18", s.ch1)
	s.waitLive(t, keepViewer, "pg18")
	goneViewer := start("p18", s.ch2)
	s.waitLive(t, goneViewer, "p18")
	if n := simOpen(s.sim); n != 2 {
		t.Fatalf("simulator connections before the merge: %d, want 2", n)
	}

	merge := fmt.Sprintf(`{"keepId":%d,"mergeIds":[%d]}`, s.ch1, s.ch2)
	var preview gen.LiveMergePreview
	decode(t, send(t, h, http.MethodPost, BasePath+"/admin/live/channels/merge/preview", "p18", merge, nil), &preview)
	if preview.Running.Viewers != 1 || len(preview.StreamIds) != 2 {
		t.Fatalf("preview %+v, want one viewer and two streams", preview)
	}
	for _, confirm := range []string{"", "?confirm=0", "?confirm=2"} {
		if rec := send(t, h, http.MethodPost, BasePath+"/admin/live/channels/merge"+confirm, "p18", merge, nil); rec.Code != http.StatusConflict {
			t.Fatalf("merge%s: %d %s, want 409 confirm_running", confirm, rec.Code, rec.Body.String())
		}
	}
	t0 := time.Now()
	rec := send(t, h, http.MethodPost, BasePath+"/admin/live/channels/merge?confirm=1", "p18", merge, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("merge: %d %s", rec.Code, rec.Body.String())
	}
	var kept gen.AdminLiveChannel
	decode(t, rec, &kept)
	if kept.Id != s.ch1 || len(kept.Streams) != 2 {
		t.Fatalf("merged channel %+v", kept)
	}
	waitUntil(t, 5*time.Second, "the receiver of the given up channel ends", func() bool {
		return s.sim.ChannelStats("sim-zwei").Open == 0
	})
	if d := time.Since(t0); d > 5*time.Second {
		t.Errorf("the receiver of the given up channel ended %s after the merge request, want within 5 s", d)
	}
	if n := simOpen(s.sim); n != 1 || s.sim.ChannelStats("sim-eins").Open != 1 {
		t.Errorf("simulator connections after the merge: %d (sim-eins %d), want exactly one", n, s.sim.ChannelStats("sim-eins").Open)
	}
	beat := func(ls gen.LiveSession, token string) (int, gen.LiveSessionState) {
		time.Sleep(2100 * time.Millisecond) // the heartbeat allows one call every 2 s on average
		rec := send(t, h, http.MethodPost, BasePath+"/live/sessions/"+ls.Id+"/heartbeat", token, `{"playing":true}`, nil)
		var hb gen.LiveHeartbeat
		if rec.Code == http.StatusOK {
			decode(t, rec, &hb)
		}
		return rec.Code, hb.State
	}
	if code, state := beat(keepViewer, "pg18"); code != http.StatusOK || state != gen.LiveSessionStateLive {
		t.Errorf("viewer of the channel that stays: %d %s, want live", code, state)
	}
	var gone int
	if err := s.pf.f.DB.Read.QueryRow(`SELECT count(*) FROM live_channels WHERE id = ? AND merged_into = ?`, s.ch2, s.ch1).Scan(&gone); err != nil || gone != 1 {
		t.Errorf("tombstone of the given up channel: %d %v", gone, err)
	}

	// Split the entry of sim-zwei: the receiver runs on sim-eins, so no confirmation.
	split := kept.Streams[1].Id
	if kept.Streams[0].Id == split || kept.Streams[1].Rank < kept.Streams[0].Rank {
		t.Fatalf("stream order %+v", kept.Streams)
	}
	rec = send(t, h, http.MethodPost, fmt.Sprintf("%s/admin/live/channels/%d/streams/%d/split", BasePath, s.ch1, split), "p18", "", nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("split of the entry without a receiver: %d %s, want 201 without confirmation", rec.Code, rec.Body.String())
	}
	var parted gen.AdminLiveChannel
	decode(t, rec, &parted)
	if parted.Id == s.ch1 || len(parted.Streams) != 1 || parted.Streams[0].Id != split {
		t.Errorf("split channel %+v", parted)
	}
	time.Sleep(300 * time.Millisecond) // a wrong reconnect would show here
	if n := simOpen(s.sim); n != 1 || s.sim.ChannelStats("sim-eins").Open != 1 {
		t.Errorf("simulator connections after the split: %d, want the one of sim-eins", n)
	}
	if code, state := beat(keepViewer, "pg18"); code != http.StatusOK || state != gen.LiveSessionStateLive {
		t.Errorf("viewer after the split: %d %s, want live", code, state)
	}
	// The running entry is now the only one: a split of it is refused.
	rec = send(t, h, http.MethodPost, fmt.Sprintf("%s/admin/live/channels/%d/streams/%d/split?confirm=1", BasePath, s.ch1, kept.Streams[0].Id), "p18", "", nil)
	if rec.Code != http.StatusConflict {
		t.Errorf("split of the last entry: %d %s, want 409 last_stream", rec.Code, rec.Body.String())
	}
}

// runLiveJob runs the next refresh job of the source with the handler of reg. Jobs of other
// sources (the create job of the fixture source, whose list seedLive imported directly) are
// completed without a run.
func runLiveJob(t *testing.T, q *jobs.Queue, reg *jobs.Registry, sourceID int64) {
	t.Helper()
	ctx := context.Background()
	for {
		j, err := q.Claim(ctx, "p6", []string{catalog.JobRefresh})
		if err != nil || j == nil {
			t.Fatalf("claim refresh job of source %d: %v %v", sourceID, j, err)
		}
		var p struct {
			SourceID int64 `json:"sourceId"`
		}
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			t.Fatal(err)
		}
		if p.SourceID == sourceID {
			typ, ok := reg.Lookup(j.Type)
			if !ok {
				t.Fatalf("job type %s not registered", j.Type)
			}
			if err := typ.Handler(ctx, j); err != nil {
				t.Fatalf("run %s: %v", j.Type, err)
			}
		}
		if err := q.Complete(ctx, "p6", j.ID); err != nil {
			t.Fatal(err)
		}
		if p.SourceID == sourceID {
			return
		}
	}
}

// The held back list end to end: the simulator shrinks its list by 90 % (CorpusShrunk), the run
// through the API ends held and hides no channel, the overview names the source (source_held),
// «Liste trotzdem so übernehmen» queues a job that applies exactly that list, even after the
// simulator serves the full list again; afterwards the run is no longer held (409 not_held) and
// the attention is gone.
func TestLiveHeldListEndToEndSim(t *testing.T) {
	s := newSimLive(t)
	h := s.h
	reg := jobs.NewRegistry(s.pf.queue, vistest.Logger())
	s.ls.cat.RegisterJobs(reg)
	s.sim.SetList("main", livetest.CorpusValid1000)
	str := func(v string) *string { return &v }
	src, err := s.ls.cat.CreateSource(context.Background(), model.LiveSourceWrite{Kind: str("m3u_url"), Name: str("Simulatorliste"),
		URL: str(s.sim.URL("/m3u/main.m3u"))})
	if err != nil {
		t.Fatal(err)
	}
	runLiveJob(t, s.pf.queue, reg, src.ID)
	imports := func() []gen.LiveImport {
		t.Helper()
		var list []gen.LiveImport
		decode(t, send(t, h, http.MethodGet, fmt.Sprintf("%s/admin/live/sources/%d/imports", BasePath, src.ID), "p18", "", nil), &list)
		if len(list) == 0 {
			t.Fatal("no import runs")
		}
		return list
	}
	full := livetest.CorpusEntries(1000)
	if first := imports()[0]; first.Outcome != gen.LiveImportOutcomeOk || deref(first.Counts.New) != full {
		t.Fatalf("first import %+v", first)
	}
	missing := func() int {
		var n int
		if err := s.pf.f.DB.Read.QueryRow(`SELECT count(*) FROM live_channels c JOIN live_channel_streams s ON s.channel_id = c.id
			WHERE s.source_id = ? AND c.missing_since IS NOT NULL`, src.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	s.sim.SetList("main", livetest.CorpusShrunk)
	if rec := send(t, h, http.MethodPost, fmt.Sprintf("%s/admin/live/sources/%d/refresh", BasePath, src.ID), "p18", "", nil); rec.Code != http.StatusAccepted {
		t.Fatalf("refresh: %d %s", rec.Code, rec.Body.String())
	}
	runLiveJob(t, s.pf.queue, reg, src.ID)
	held := imports()[0]
	if held.Outcome != gen.LiveImportOutcomeHeld || held.HeldReason == nil || held.HeldReason.Kind != gen.LiveImportHeldReasonKindMissing ||
		held.HeldReason.Before != full {
		b, _ := json.Marshal(held)
		t.Fatalf("shrunk list: %s, want held missing", b)
	}
	if n := missing(); n != 0 {
		t.Errorf("the held list hid %d channels", n)
	}
	attention := func() bool {
		var ov gen.LiveOverview
		decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/overview", "p18", "", nil), &ov)
		for _, a := range ov.Attention {
			if a.Kind == "source_held" && deref(a.SourceId) == src.ID {
				return true
			}
		}
		return false
	}
	if !attention() {
		t.Error("the overview does not name the held source")
	}
	if rec := send(t, h, http.MethodGet, fmt.Sprintf("%s/admin/live/sources/%d", BasePath, src.ID), "p18", "", nil); !strings.Contains(rec.Body.String(),
		`"importState":"held"`) {
		t.Errorf("source after the held run: %s", rec.Body.String())
	}

	rec := send(t, h, http.MethodPost, fmt.Sprintf("%s/admin/live/imports/%d/apply", BasePath, held.Id), "p18", "", nil)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("apply held: %d %s", rec.Code, rec.Body.String())
	}
	s.sim.SetList("main", livetest.CorpusValid1000) // the job applies what the held run read
	runLiveJob(t, s.pf.queue, reg, src.ID)
	applied := imports()[0]
	if applied.Trigger != gen.LiveImportTriggerApplyHeld || applied.Outcome != gen.LiveImportOutcomeOk {
		t.Fatalf("apply_held run %+v", applied)
	}
	if n, want := missing(), full-livetest.CorpusEntries(100); n != want {
		t.Errorf("%d channels missing after apply_held, want %d", n, want)
	}
	if rec := send(t, h, http.MethodPost, fmt.Sprintf("%s/admin/live/imports/%d/apply", BasePath, held.Id), "p18", "", nil); rec.Code != http.StatusConflict {
		t.Errorf("second apply: %d %s, want 409 not_held", rec.Code, rec.Body.String())
	}
	if attention() {
		t.Error("the overview still names the source after apply_held")
	}
}
