package live

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/logo"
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

// TestStatusViewerDevice is 11.6: a viewer is named with the name of its session's device, as the
// page «Streams» names it; a session without a named device has none, and the device id never
// appears.
func TestStatusViewerDevice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		e.seedViewer()
		const deviceID = "0123456789abcdef0123456789abcdef"
		for _, q := range []string{
			`INSERT INTO devices (id, name, created_at, last_seen_at) VALUES ('` + deviceID + `', 'Wohnzimmer (Shield)', 0, 0)`,
			`UPDATE sessions SET device_id = '` + deviceID + `' WHERE id = 1`,
			`INSERT INTO sessions (id, token_hash, account_id, profile_id, created_at, last_seen_at, expires_at) VALUES (2, 'h2', 1, 10, 0, 0, 4102444800000)`,
		} {
			if _, err := e.db.Write.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
		ch := e.insertChannels(model.LiveSourceList, 3, 2, 1)
		named := e.fetch(viewerSession(1, 1, 10), ch[0])
		named.waitData(t)
		bare := e.fetch(viewerSession(2, 1, 10), ch[1])
		bare.waitData(t)
		st, err := e.s.Status(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(st.Viewers) != 2 || st.Viewers[0].Device != "Wohnzimmer (Shield)" || st.Viewers[1].Device != "" {
			t.Fatalf("viewers: %+v", st.Viewers)
		}
		for _, v := range st.Viewers {
			if strings.Contains(v.Device, deviceID) {
				t.Fatalf("the device id is in the answer: %+v", v)
			}
		}
		named.stop(t)
		bare.stop(t)
	})
}

// TestStatusViewerLogoAndNow is the tile of a viewer on the page «Streams»: the version of the
// channel's logo and the programme now, as the channel list has them; a channel without a logo or
// without a programme now has neither. The administration reads the logo of a channel its own
// profile may not watch (getAdminLiveChannelLogo).
func TestStatusViewerLogoAndNow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := t.TempDir()
		e := newEnv(t, false, WithCacheDir(cache))
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 3, 3, 1)
		if _, err := e.db.Write.Exec(`UPDATE live_channels SET logo_state = 'ok', logo_hash = 'abc' WHERE id = ?`, ch[0]); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(cache, logo.Dir(ch[0])), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cache, logo.File(ch[0], "abc")), []byte("RIFF"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := e.s.reload(t.Context()); err != nil {
			t.Fatal(err)
		}
		now := e.s.now()
		running := model.LiveProgramme{Title: "Tagesschau", Start: now.Add(-10 * time.Minute), End: now.Add(5 * time.Minute)}
		table := nowNext{
			ch[0]: {running, {Title: "Wetter", Start: running.End, End: running.End.Add(5 * time.Minute)}},
			ch[2]: {{Title: "Später", Start: now.Add(time.Hour), End: now.Add(2 * time.Hour)}}, // nothing runs now
		}
		// The service loop reads the table once when it starts and then only every nowNextEvery:
		// its first read must be done, or it overwrites the table set here.
		synctest.Wait()
		e.s.nowNext.Store(&table)

		var fs []*fetch
		for i, id := range ch {
			f := e.fetch(viewerSession(int64(1+i), 1, 10), id)
			f.waitData(t)
			fs = append(fs, f)
		}
		st, err := e.s.Status(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(st.Viewers) != 3 {
			t.Fatalf("viewers: %+v", st.Viewers)
		}
		got := map[int64]model.LiveViewer{}
		for _, v := range st.Viewers {
			got[v.ChannelID] = v
		}
		if v := got[ch[0]]; v.LogoVersion != "abc" || v.Now == nil || v.Now.Title != "Tagesschau" ||
			!v.Now.Start.Equal(running.Start) || !v.Now.End.Equal(running.End) {
			t.Errorf("with logo and programme: %+v %+v", v, v.Now)
		}
		for _, id := range ch[1:] {
			if v := got[id]; v.LogoVersion != "" || v.Now != nil {
				t.Errorf("channel %d without logo and programme now: %+v %+v", id, v, v.Now)
			}
		}

		// The administration reads the logo without the rights of a profile; a channel without a
		// logo and an unknown channel answer 404.
		rec := httptest.NewRecorder()
		if err := e.s.ServeAdminLogo(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/live/channels/1/logo?v=abc", nil), ch[0]); err != nil ||
			rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"abc"` || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
			t.Errorf("admin logo: %d %v %v", rec.Code, rec.Header(), err)
		}
		for _, id := range []int64{ch[1], 9999} {
			rec = httptest.NewRecorder()
			if err := e.s.ServeAdminLogo(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/live/channels/1/logo", nil), id); !isNotFound(err) || rec.Body.Len() != 0 {
				t.Errorf("admin logo of %d: %v (%d bytes), want 404", id, err, rec.Body.Len())
			}
		}
		for _, f := range fs {
			f.stop(t)
		}
	})
}

// TestStatusUntrustedProxy is 8.6: a request through a proxy that is not trusted counts as away
// from home, and the overview reports it as one problem without a source for an hour after the
// last such request; it carries neither the address nor a header of the device.
func TestStatusUntrustedProxy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		ids := e.insertChannels(model.LiveSourceList, 0, 2, 1)
		if _, err := e.db.Write.Exec(`UPDATE live_sources SET only_home = 1`); err != nil {
			t.Fatal(err)
		}
		if err := e.s.reload(t.Context()); err != nil {
			t.Fatal(err)
		}
		req := func(header ...string) *http.Request {
			r := httptest.NewRequest(http.MethodGet, "/api/v1/live/channels", nil)
			r.RemoteAddr = "192.168.1.20:5000"
			for i := 0; i+1 < len(header); i += 2 {
				r.Header.Set(header[i], header[i+1])
			}
			return r
		}
		reported := func() *model.LiveStatusProblem {
			t.Helper()
			st, err := e.s.Status(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			for i, p := range st.Problems {
				if p.Kind == "untrusted_proxy" {
					return &st.Problems[i]
				}
			}
			return nil
		}
		// From home and from outside without a proxy: nothing to report.
		if _, err := e.channels(t.Context(), req(), viewerSession(1, 1, 10)); err != nil {
			t.Fatal(err)
		}
		if p := reported(); p != nil {
			t.Fatalf("reported without a proxy: %+v", p)
		}
		first := time.Now()
		list, err := e.channels(t.Context(), req("X-Forwarded-For", "192.168.1.21"), viewerSession(1, 1, 10))
		if err != nil || len(list) != 0 {
			t.Fatalf("through an untrusted proxy: %d channels, %v", len(list), err)
		}
		p := reported()
		if p == nil || p.SourceID != 0 || p.Channels != len(ids) || !p.Since.Equal(first) || p.Detail != "untrusted_proxy" {
			t.Fatalf("problem: %+v", p)
		}
		if strings.Contains(p.Detail, "192.168") {
			t.Fatalf("the detail names an address: %q", p.Detail)
		}
		// A second request half an hour later keeps the first time and the report another hour.
		time.Sleep(30 * time.Minute)
		if err := e.refused(viewerSession(1, 1, 10), ids[0], "Forwarded", "for=192.168.1.21"); !isNotFound(err) {
			t.Fatalf("stream through an untrusted proxy: %v", err)
		}
		time.Sleep(59 * time.Minute)
		if p := reported(); p == nil || !p.Since.Equal(first) {
			t.Fatalf("59 minutes after the last request: %+v", p)
		}
		time.Sleep(time.Minute)
		if p := reported(); p != nil {
			t.Fatalf("an hour after the last request: %+v", p)
		}
	})
}

// TestStatusProxyNamesNoDevice is 8.6: a request from a trusted proxy without X-Forwarded-For (here
// `private` as the list of trusted proxies and a device that connects directly) counts as away from
// home, and the overview reports it like untrusted_proxy: no source, the channels «Nur im
// Heimnetz», the first time of the run, for an hour after the last such request, neither the
// address nor a header. Both kinds can stand side by side.
func TestStatusProxyNamesNoDevice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		private := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12"),
			netip.MustParsePrefix("192.168.0.0/16")}
		e := newEnv(t, false, WithTrustedProxies(private))
		e.start()
		ids := e.insertChannels(model.LiveSourceList, 0, 2, 1)
		if _, err := e.db.Write.Exec(`UPDATE live_sources SET only_home = 1`); err != nil {
			t.Fatal(err)
		}
		if err := e.s.reload(t.Context()); err != nil {
			t.Fatal(err)
		}
		req := func(remote string, header ...string) *http.Request {
			r := httptest.NewRequest(http.MethodGet, "/api/v1/live/channels", nil)
			r.RemoteAddr = remote
			for i := 0; i+1 < len(header); i += 2 {
				r.Header.Set(header[i], header[i+1])
			}
			return r
		}
		reported := func() map[string]model.LiveStatusProblem {
			t.Helper()
			st, err := e.s.Status(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			out := map[string]model.LiveStatusProblem{}
			for _, p := range st.Problems {
				if p.Kind == "untrusted_proxy" || p.Kind == "proxy_names_no_device" {
					out[p.Kind] = p
				}
			}
			return out
		}
		// Through the trusted proxy with the device named, and from outside: nothing to report.
		if list, err := e.channels(t.Context(), req("10.9.0.2:5000", "X-Forwarded-For", "192.168.1.21"),
			viewerSession(1, 1, 10)); err != nil || len(list) != len(ids) {
			t.Fatalf("through the trusted proxy from home: %d channels, %v", len(list), err)
		}
		if _, err := e.channels(t.Context(), req("203.0.113.9:5000"), viewerSession(1, 1, 10)); err != nil {
			t.Fatal(err)
		}
		if got := reported(); len(got) != 0 {
			t.Fatalf("reported with the device named: %+v", got)
		}
		first := time.Now()
		list, err := e.channels(t.Context(), req("192.168.1.20:5000"), viewerSession(1, 1, 10))
		if err != nil || len(list) != 0 {
			t.Fatalf("a home device straight to the port: %d channels, %v", len(list), err)
		}
		got := reported()
		p, ok := got["proxy_names_no_device"]
		if !ok || len(got) != 1 || p.SourceID != 0 || p.Channels != len(ids) || !p.Since.Equal(first) || p.Detail != "proxy_names_no_device" {
			t.Fatalf("problems: %+v", got)
		}
		if strings.Contains(p.Detail, "192.168") {
			t.Fatalf("the detail names an address: %q", p.Detail)
		}
		// A proxy that is not trusted at the same time: both kinds stand side by side.
		time.Sleep(30 * time.Minute)
		second := time.Now()
		if _, err := e.channels(t.Context(), req("203.0.113.9:5000", "X-Forwarded-For", "192.168.1.21"),
			viewerSession(1, 1, 10)); err != nil {
			t.Fatal(err)
		}
		got = reported()
		if len(got) != 2 || !got["proxy_names_no_device"].Since.Equal(first) || !got["untrusted_proxy"].Since.Equal(second) ||
			got["untrusted_proxy"].Channels != len(ids) {
			t.Fatalf("both kinds: %+v", got)
		}
		// Each ends an hour after its own last request.
		time.Sleep(30 * time.Minute)
		if got := reported(); len(got) != 1 || got["untrusted_proxy"].Kind == "" {
			t.Fatalf("an hour after the last request without a device: %+v", got)
		}
		time.Sleep(30 * time.Minute)
		if got := reported(); len(got) != 0 {
			t.Fatalf("an hour after both: %+v", got)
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
