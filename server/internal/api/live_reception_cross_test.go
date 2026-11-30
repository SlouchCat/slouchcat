package api

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Cross-cutting tests of live TV stage 3 (concept 28, plan of stage 3 P8) against the real
// reception of the fixture (the catalogue with its schedules and the stream management with its
// clock, contract_live_fixture_test.go): 403 for accounts without the administration at the five
// new operations and at the stage 3 fields of the extended ones, nothing changed by a refused call;
// the same 404 without the right when a viewer sends the stage 3 fields; a change of the strategy
// that takes effect through the API within 5 s; and no secret of the source in any answer of the
// reception, the diagnosis, the overview or the log (only hosts). The flow against a running
// stream is live_reception_sim_livetest_test.go.

// liveReceptionOps are the five operations of stage 3 (18 4.5).
var liveReceptionOps = []string{"switchLiveIngestSource", "listLiveSchedules", "createLiveSchedule", "updateLiveSchedule", "deleteLiveSchedule"}

// The five new operations and the stage 3 fields of the extended operations answer 403 for a
// profile without the administration (W-7, the convention of the live administration) and change
// nothing; the owner and the second administrator reach them.
func TestLiveReceptionOnlyAdministrator(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	h := pf.h
	calls := []liveCall{}
	for _, name := range liveReceptionOps {
		c, ok := liveAdminRegistry[name]
		if !ok {
			t.Fatalf("%s is not in the registry", name)
		}
		calls = append(calls, liveCall{strings.Fields(c.contract)[0], c.path, c.body})
	}
	schedule := `{"name":"Fiktiv-Verboten","windows":[{"weekdays":[1],"from":"08:00","to":"09:00"}]}`
	calls = append(calls,
		liveCall{http.MethodPost, "/admin/live/schedules", schedule},
		liveCall{http.MethodPatch, "/admin/live/channels/" + liveCh1, `{"strategy":"permanent"}`},
		liveCall{http.MethodPost, "/admin/live/channels/bulk", `{"ids":[` + liveCh1 + `],"action":"set_strategy","value":"permanent"}`},
		liveCall{http.MethodGet, "/admin/live/channels?strategy=custom&strategy=permanent", ""},
		liveCall{http.MethodPatch, fmt.Sprint("/admin/live/sources/", liveSource), `{"preloadEnabled":true}`},
		liveCall{http.MethodPatch, "/admin/live/config", `{"reception":{"defaultStrategy":"permanent","preload":false},"monitoring":{"checkOthers":true}}`},
		liveCall{http.MethodGet, "/admin/live/diagnostics", ""},
		liveCall{http.MethodGet, "/admin/live/ingests?state=deferred", ""},
	)
	for _, c := range calls {
		for _, token := range []string{"pg18", "pg", "p12"} {
			if rec := send(t, h, c.method, BasePath+c.path, token, c.body, nil); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s as %s (no administrator): %d %s, want 403", c.method, c.path, token, rec.Code, rec.Body.String())
			}
		}
	}
	// Nothing changed: no schedule, channel 1 on the default, the source without preload, the
	// settings as shipped (E-28-29 (b): preload globally on, the switch per source off).
	var list []gen.LiveSchedule
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/schedules", "p18", "", nil), &list)
	if len(list) != 0 {
		t.Errorf("schedules after refused calls: %+v", list)
	}
	var ch gen.AdminLiveChannel
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/channels/"+liveCh1, "p18", "", nil), &ch)
	if ch.Strategy == nil || *ch.Strategy != gen.LiveChannelStrategy(model.LiveStrategyDefault) {
		t.Errorf("channel 1 after refused calls: strategy %v", ch.Strategy)
	}
	var src gen.LiveSource
	decode(t, send(t, h, http.MethodGet, fmt.Sprint(BasePath, "/admin/live/sources/", liveSource), "p18", "", nil), &src)
	if src.PreloadEnabled == nil || *src.PreloadEnabled {
		t.Errorf("source after refused calls: preloadEnabled %v, want false", src.PreloadEnabled)
	}
	var cfg gen.LiveConfig
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/config", "p18", "", nil), &cfg)
	if cfg.Reception.DefaultStrategy == nil || *cfg.Reception.DefaultStrategy != gen.LiveStrategy(model.LiveStrategyOnDemand) ||
		cfg.Reception.Preload == nil || !*cfg.Reception.Preload || cfg.Monitoring.CheckOthers == nil || *cfg.Monitoring.CheckOthers {
		t.Errorf("config after refused calls: %+v %+v", cfg.Reception, cfg.Monitoring)
	}
	// Both administrators reach the operations.
	for _, token := range []string{"p18", "pa2"} {
		if rec := send(t, h, http.MethodGet, BasePath+"/admin/live/schedules", token, "", nil); rec.Code != http.StatusOK {
			t.Errorf("listLiveSchedules as %s: %d %s", token, rec.Code, rec.Body.String())
		}
	}
}

// AK-L-266 with the stage 3 fields: a profile without the right gets the same 404 as an unknown
// channel when it names a zap list, a direction or the open zap overlay; with the right the
// fields are taken (they change no answer code).
func TestLiveReceptionViewerFields404(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	h := pf.h
	want := liveProblemBody(t, send(t, h, http.MethodGet, BasePath+"/live/channels/9999", "p18", "", nil).Body.Bytes())
	group := fmt.Sprint(liveGroupNews)
	calls := []liveCall{
		{http.MethodPost, "/live/sessions", `{"channelId":` + liveCh1 + `,"zapList":{"kind":"group","groupId":` + group + `}}`},
		{http.MethodPost, "/live/sessions", `{"channelId":` + fmt.Sprint(liveHidden) + `,"zapList":{"kind":"favorites"}}`},
		{http.MethodPost, "/live/sessions/" + liveUnknownSession + "/tune", `{"channelId":` + liveCh1 + `,"direction":"next","zapList":{"kind":"all"}}`},
		{http.MethodPost, "/live/sessions/" + liveUnknownSession + "/heartbeat", `{"playing":true,"zapUiOpen":true}`},
	}
	for _, c := range calls {
		for _, token := range []string{"p12", "p6", "pg"} {
			rec := send(t, h, c.method, BasePath+c.path, token, c.body, nil)
			if rec.Code != http.StatusNotFound || liveProblemBody(t, rec.Body.Bytes()) != want {
				t.Errorf("%s %s as %s: %d %s, want the 404 of an unknown channel", c.method, c.path, token, rec.Code, rec.Body.String())
			}
		}
	}
	// With the right: the disabled channel stays the 404 of an unknown channel, whatever list the
	// session names; a visible one starts (201, its stream on loopback fails at once).
	rec := send(t, h, http.MethodPost, BasePath+"/live/sessions", "p18", calls[1].body, nil)
	if rec.Code != http.StatusNotFound || liveProblemBody(t, rec.Body.Bytes()) != want {
		t.Errorf("a disabled channel with a zap list: %d %s, want the 404 of an unknown channel", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodPost, BasePath+"/live/sessions", "p18", calls[0].body, nil); rec.Code != http.StatusCreated {
		t.Errorf("a session with a zap list: %d %s, want 201", rec.Code, rec.Body.String())
	}
}

// The header Server-Timing tells whether somebody else receives the channel already (part
// «receive»), so only the administration gets it: a session of an administrator's main profile. The
// answers of createLiveSession and tuneLiveSession carry it for the main profile of the owner and of
// the second administrator, never for another profile of their accounts (a child) nor for a normal
// account (ADR 0005, ADR 0014; second review of stage 3, finding 3).
func TestLiveReceptionServerTiming(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	if _, err := pf.f.DB.Write.ExecContext(t.Context(), `UPDATE profiles SET can_live_tv = 1 WHERE id IN (?, ?)`,
		pf.f.P16.ID, pf.f.PA2K.ID); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		token   string
		profile model.Profile
		want    bool
	}{
		{"p18", pf.f.P18, true}, {"pa2", pf.f.PA2, true},
		{"p16", pf.f.P16, false}, {"pa2k", pf.f.PA2K, false}, {"pg18", pf.f.PG18, false},
	} {
		pf.newSession(t, c.token, c.profile)
		rec := send(t, pf.h, http.MethodPost, BasePath+"/live/sessions", c.token, `{"channelId":`+liveCh1+`}`, nil)
		if rec.Code != http.StatusCreated {
			t.Fatalf("createLiveSession as %s: %d %s", c.token, rec.Code, rec.Body.String())
		}
		var ls gen.LiveSession
		decode(t, rec, &ls)
		tune := send(t, pf.h, http.MethodPost, BasePath+"/live/sessions/"+ls.Id+"/tune", c.token, fmt.Sprintf(`{"channelId":%d}`, liveChannel2), nil)
		if tune.Code != http.StatusOK {
			t.Fatalf("tuneLiveSession as %s: %d %s", c.token, tune.Code, tune.Body.String())
		}
		for name, h := range map[string]string{"createLiveSession": rec.Header().Get("Server-Timing"), "tuneLiveSession": tune.Header().Get("Server-Timing")} {
			if (h != "") != c.want || (c.want && !strings.Contains(h, "total;dur=")) {
				t.Errorf("%s as %s: Server-Timing %q, want it: %v", name, c.token, h, c.want)
			}
		}
	}
}

// A change of the strategy through the API takes effect within 5 s (LTV-002.06): channel 1
// «dauerhaft» gets a receiver of the reason permanent without a viewer, back on the default it has
// none. The source, the diagnosis, the overview, the ingests and the log name no secret of the
// source (T-28, AK-L-245), only its host; the source keeps the switch «Vorladen» as set.
func TestLiveReceptionThroughTheAPI(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	h := pf.h
	if rec := send(t, h, http.MethodPatch, fmt.Sprint(BasePath, "/admin/live/sources/", liveSource), "p18", `{"preloadEnabled":true}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("preload on: %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodPatch, BasePath+"/admin/live/channels/"+liveCh1, "p18", `{"strategy":"permanent"}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("permanent: %d %s", rec.Code, rec.Body.String())
	}
	ingest := func() *gen.LiveIngest {
		var list []gen.LiveIngest
		decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/ingests", "p18", "", nil), &list)
		for i := range list {
			if list[i].ChannelId == liveChannel1 {
				return &list[i]
			}
		}
		return nil
	}
	waitFor := func(what string, ok func(*gen.LiveIngest) bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !ok(ingest()) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: not within 5 s, ingest %+v", what, ingest())
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	waitFor("the permanent channel starts", func(in *gen.LiveIngest) bool {
		return in != nil && slices.Contains(in.Reasons, gen.LiveHoldReasonPermanent) && in.Viewers == 0
	})
	for _, path := range []string{fmt.Sprint("/admin/live/sources/", liveSource), "/admin/live/sources", "/admin/live/ingests",
		"/admin/live/ingests?state=deferred", "/admin/live/diagnostics", "/admin/live/overview", "/admin/live/events?limit=100",
		"/admin/live/schedules", "/admin/live/config", "/admin/live/channels?strategy=custom", "/admin/live/channels/" + liveCh1} {
		rec := send(t, h, http.MethodGet, BasePath+path, "p18", "", nil)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
		for _, s := range liveSecrets {
			if strings.Contains(rec.Body.String(), s) {
				t.Errorf("%s carries %q: %.300s", path, s, rec.Body.String())
			}
		}
	}
	var src gen.LiveSource
	decode(t, send(t, h, http.MethodGet, fmt.Sprint(BasePath, "/admin/live/sources/", liveSource), "p18", "", nil), &src)
	if src.PreloadEnabled == nil || !*src.PreloadEnabled || src.Hint != nil {
		t.Errorf("source: preloadEnabled %v hint %v, want on without a hint", src.PreloadEnabled, src.Hint)
	}
	var page gen.AdminLiveChannelPage
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/channels?strategy=permanent", "p18", "", nil), &page)
	if len(page.Items) != 1 || page.Items[0].Id != liveChannel1 {
		t.Errorf("filter strategy=permanent: %+v", page.Items)
	}
	if rec := send(t, h, http.MethodPatch, BasePath+"/admin/live/channels/"+liveCh1, "p18", `{"strategy":"default"}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("default: %d %s", rec.Code, rec.Body.String())
	}
	waitFor("the channel back on demand lets go", func(in *gen.LiveIngest) bool { return in == nil })
}
