package live

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The Xtream logins of concept 31 section 10 (package 5) against a fake panel: K31-F-05, F-06, S-01.

const (
	xtreamHost   = "198.51.100.7:8080"
	xtreamServer = "http://" + xtreamHost
	xtreamUser   = "xuser-FAKE"
	xtreamPass   = "pw-FAKE"
)

// fakePanel is an Xtream panel: player_api.php with the login and the two live actions, and the
// live streams under /live/<user>/<password>/<id>.ts. It counts the player_api.php calls.
type fakePanel struct {
	mu       sync.Mutex
	refuse   bool   // the login answers auth 0
	expired  bool   // the account ended
	status   int    // a stream answers this status instead of MPEG-TS (0: stream)
	redirect string // a stream redirects here
	channels []map[string]any
	api      int
	xmltv    int
	streams  map[string]int
	// xmltvStatus: xmltv.php answers this error status (0: the programme data).
	xmltvStatus int
	// gate, if not nil, holds a stream request until it closes; entered is told first.
	gate, entered chan struct{}
}

func newFakePanel() *fakePanel {
	return &fakePanel{streams: map[string]int{}, channels: []map[string]any{
		{"num": 1, "name": "Eins", "stream_type": "live", "stream_id": 101, "category_id": "1", "epg_channel_id": "eins.de"},
		{"num": "2", "name": "Zwei", "stream_type": "live", "stream_id": "102", "category_id": 2},
		{"num": 3, "name": "Film", "stream_type": "movie", "stream_id": 900, "category_id": "1"},
	}}
}

func (p *fakePanel) apiCalls() int { p.mu.Lock(); defer p.mu.Unlock(); return p.api }

func (p *fakePanel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	if r.URL.Path == "/player_api.php" {
		p.api++
		q := r.URL.Query()
		ok := !p.refuse && q.Get("username") == xtreamUser && q.Get("password") == xtreamPass
		var body any
		switch {
		case !ok:
			body = map[string]any{"user_info": map[string]any{"auth": 0}}
		case q.Get("action") == "get_live_categories":
			body = []map[string]any{{"category_id": "1", "category_name": "News"}, {"category_id": 2, "category_name": "Sport"}}
		case q.Get("action") == "get_live_streams":
			body = p.channels
		default:
			status, exp := "Active", time.Now().Add(30*24*time.Hour).Unix()
			if p.expired {
				status, exp = "Expired", time.Now().Add(-time.Hour).Unix()
			}
			body = map[string]any{"user_info": map[string]any{"auth": 1, "status": status, "exp_date": exp,
				"max_connections": "2", "active_cons": 1, "allowed_output_formats": []string{"ts"}}, "server_info": map[string]any{}}
		}
		p.mu.Unlock()
		_ = json.NewEncoder(w).Encode(body)
		return
	}
	if r.URL.Path == "/xmltv.php" {
		p.xmltv++
		status := p.xmltvStatus
		p.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		(&fakeGuide{}).ServeHTTP(w, r) // the programme data of the login, packed
		return
	}
	p.streams[r.URL.Path]++
	status, redirect, gate, entered := p.status, p.redirect, p.gate, p.entered
	p.mu.Unlock()
	if gate != nil {
		entered <- struct{}{}
		<-gate
	}
	switch {
	case redirect != "":
		http.Redirect(w, r, redirect, http.StatusFound)
	case status != 0:
		w.WriteHeader(status)
	default:
		serveTS(w, r)
	}
}

// serveTS answers MPEG-TS until the request ends.
func serveTS(w http.ResponseWriter, r *http.Request) {
	s := livetest.NewStream()
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "video/mp2t")
	_, _ = w.Write(s.Tables())
	for {
		if _, err := w.Write(s.Next()); err != nil {
			return
		}
		_ = rc.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// panelEnv is a started service whose fake panel answers at xtreamServer.
func panelEnv(t *testing.T, opts ...Option) (*env, *fakePanel, *routes) {
	p := newFakePanel()
	u := livetest.NewUpstream(p)
	t.Cleanup(u.Close)
	e, r := grantEnv(t, opts...)
	e.s.xtreamOff = false
	r.set(xtreamHost, xtreamHost, u)
	return e, p, r
}

func xtreamFields(pass string) *model.LiveXtreamInput {
	return &model.LiveXtreamInput{Server: xtreamServer, Username: xtreamUser, Password: &pass}
}

func (e *env) createXtream(name string) model.LiveSource {
	e.t.Helper()
	src, err := e.s.CreateSource(e.t.Context(), model.LiveSourceInput{Name: &name, Xtream: xtreamFields(xtreamPass)})
	if err != nil {
		e.t.Fatalf("create login: %v", err)
	}
	return e.offerAll(src.ID)
}

// channelsOf returns the channels of a source in the catalog by name.
func (e *env) channelsOf(sourceID int64) map[string]*channel {
	out := map[string]*channel{}
	for _, c := range e.s.cat.Load().bySource[sourceID] {
		out[c.name] = c
	}
	return out
}

// TestXtreamCreate is K31-F-05: the three fields log in and bring the live channels with their
// groups (no VOD), the state of the login is shown with the user, max_connections bounds the slots,
// the stream address is built from the typed server, and the password never comes back.
func TestXtreamCreate(t *testing.T) {
	e, p, _ := panelEnv(t)
	src := e.createXtream("Panel")
	if src.Kind != model.LiveSourceXtream || src.ChannelCount != 2 || src.Slots != 2 {
		t.Fatalf("source %+v", src)
	}
	x := src.Xtream
	if x == nil || x.Status != model.LiveXtreamActive || x.Username != xtreamUser || !x.HTTPOnly || x.MaxConnections == nil ||
		*x.MaxConnections != 2 || x.ActiveConnections == nil || *x.ActiveConnections != 1 || x.ExpiresAt.IsZero() {
		t.Fatalf("login state %+v", x)
	}
	chs := e.channelsOf(src.ID)
	if len(chs) != 2 || len(chs["Eins"].groups) != 1 || len(chs["Zwei"].groups) != 1 || chs["Eins"].number != 1 {
		t.Fatalf("channels %+v", chs)
	}
	// The categories become groups (D4: Xtream runs through the same sync).
	if got := groupNames(t, e); got != "News:1,Sport:1" {
		t.Fatalf("groups %s", got)
	}
	if want := xtreamServer + "/live/" + xtreamUser + "/" + xtreamPass + "/101.ts"; chs["Eins"].address != want {
		t.Fatalf("stream address %q", chs["Eins"].address)
	}
	all, err := e.s.ListSources(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(all); strings.Contains(string(b), xtreamPass) {
		t.Fatalf("the password left the service: %s", b)
	}
	f := e.fetch(viewerSession(1, 1, 10), chs["Eins"].id)
	f.waitData(t)
	if calls := p.apiCalls(); calls != 3 {
		t.Fatalf("%d player_api.php calls, want login, categories, streams", calls)
	}
}

// TestXtreamSync is K31-F-03 for a login: the stable key is the stream_id, so a renamed channel
// keeps its id and own settings; a vanished channel is missing; the protection rule holds.
func TestXtreamSync(t *testing.T) {
	e, p, _ := panelEnv(t)
	src := e.createXtream("Panel")
	before := e.channelsOf(src.ID)
	p.mu.Lock()
	p.channels[0]["name"] = "Eins HD"
	p.mu.Unlock()
	res, err := e.s.RefreshSource(t.Context(), src.ID, false)
	if err != nil || res.Changed != 1 || res.Added != 0 {
		t.Fatalf("refresh: %+v %v", res, err)
	}
	if after := e.channelsOf(src.ID); after["Eins HD"] == nil || after["Eins HD"].id != before["Eins"].id {
		t.Fatalf("renamed channel lost its id: %+v", after)
	}
	p.mu.Lock()
	p.channels = p.channels[2:] // only the film is left: no live channel
	p.mu.Unlock()
	if res, err := e.s.RefreshSource(t.Context(), src.ID, false); err != nil || res.Refused != model.LiveRefusedEmpty {
		t.Fatalf("empty answer: %+v %v", res, err)
	}
}

// TestXtreamFromAddress: a probe of an address with Xtream marks asks player_api.php and fills in
// server and user, never the password (B.18); asXtream takes the password from the address.
func TestXtreamFromAddress(t *testing.T) {
	e, _, _ := panelEnv(t)
	address := xtreamServer + "/get.php?username=" + xtreamUser + "&password=" + xtreamPass + "&type=m3u_plus"
	pr, err := e.s.Probe(t.Context(), viewerSession(1, 1, 10), address)
	if err != nil || pr.Kind != model.LiveProbeXtream || pr.XtreamServer != xtreamServer || pr.XtreamUsername != xtreamUser {
		t.Fatalf("probe %+v %v", pr, err)
	}
	name := "Aus Adresse"
	src, err := e.s.CreateSource(t.Context(), model.LiveSourceInput{Name: &name, Address: &address, AsXtream: true})
	if err != nil || src.Kind != model.LiveSourceXtream || src.Offer == nil || src.Offer.Total != 2 || src.ChannelCount != 0 {
		t.Fatalf("create %+v %v", src, err)
	}
}

// TestXtreamLoginFailed is K31-F-06: a refused login names login_failed, an ended account
// account_expired; after a stream was refused the server asks player_api.php once, stores the
// failed login and never asks again by itself.
func TestXtreamLoginFailed(t *testing.T) {
	e, p, _ := panelEnv(t)
	name := "Falsch"
	_, err := e.s.CreateSource(t.Context(), model.LiveSourceInput{Name: &name, Xtream: xtreamFields("pw-WRONG")})
	var pe *model.LiveProbeError
	if !errors.As(err, &pe) || pe.Code != model.LiveProbeLoginFailed {
		t.Fatalf("wrong password: %v", err)
	}
	p.mu.Lock()
	p.expired = true
	p.mu.Unlock()
	if _, err := e.s.CreateSource(t.Context(), model.LiveSourceInput{Name: &name, Xtream: xtreamFields(xtreamPass)}); !errors.As(err, &pe) ||
		pe.Code != model.LiveProbeAccountExpired {
		t.Fatalf("expired: %v", err)
	}
	p.mu.Lock()
	p.expired = false
	p.mu.Unlock()
	src := e.createXtream("Panel")
	p.mu.Lock()
	p.refuse, p.status = true, http.StatusUnauthorized
	p.mu.Unlock()
	calls := p.apiCalls()
	id := e.channelsOf(src.ID)["Eins"].id
	if err := e.refused(viewerSession(1, 1, 10), id); !errors.Is(err, model.ErrLiveNoSignal) {
		t.Fatalf("refused stream: %v", err)
	}
	for i := 0; ; i++ {
		got, _ := e.s.getSource(t.Context(), src.ID)
		if got.Xtream.Status == model.LiveXtreamLoginFailed {
			break
		}
		if i == 500 {
			t.Fatalf("after the fault: %+v, %d calls", got.Xtream, p.apiCalls()-calls)
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.s.bg.Wait()
	if p.apiCalls() != calls+1 {
		t.Fatalf("%d player_api.php calls after the fault, want 1", p.apiCalls()-calls)
	}
	// Saving the source again allows a new attempt of the stream, but the failed login is not
	// asked again by itself.
	if _, err := e.s.UpdateSource(t.Context(), src.ID, model.LiveSourceInput{Name: &name}); err != nil {
		t.Fatal(err)
	}
	if err := e.refused(viewerSession(1, 1, 10), id); !errors.Is(err, model.ErrLiveNoSignal) {
		t.Fatalf("refused stream: %v", err)
	}
	// The viewer learns of the end before the reception's end callback ran; the callback leaves
	// s.recs and starts the job after a fault under the same lock, so once it left, bg.Wait sees it.
	for i := 0; ; i++ {
		e.s.mu.Lock()
		left := e.s.recs[id] == nil
		e.s.mu.Unlock()
		if left {
			break
		}
		if i == 500 {
			t.Fatal("the refused reception did not end")
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.s.bg.Wait()
	if p.apiCalls() != calls+1 {
		t.Fatalf("the failed login was asked again: %d calls", p.apiCalls()-calls)
	}
}

// TestXtreamNoJobAfterStop: a reception that ends after Stop began (its login refused) starts no
// background job: Stop waits only for the receptions it still finds, and a job started later would
// run after Stop returned.
func TestXtreamNoJobAfterStop(t *testing.T) {
	e, p, _ := panelEnv(t)
	src := e.createXtream("Panel")
	id := e.channelsOf(src.ID)["Eins"].id
	gate, entered := make(chan struct{}), make(chan struct{}, 1)
	p.mu.Lock()
	p.status, p.gate, p.entered = http.StatusUnauthorized, gate, entered
	p.mu.Unlock()
	calls := p.apiCalls()
	f := e.fetch(viewerSession(1, 1, 10), id)
	<-entered // the reception's connection waits at the panel
	e.s.mu.Lock()
	gone := e.s.gone[id]
	e.s.stopped = true // the first step of Stop
	e.s.mu.Unlock()
	close(gate) // the login is refused now
	if err := <-f.done; !errors.Is(err, model.ErrLiveNoSignal) {
		t.Fatalf("refused stream: %v", err)
	}
	<-gone // the reception's end callback ran
	e.s.bg.Wait()
	if n := p.apiCalls() - calls; n != 0 {
		t.Fatalf("%d player_api.php calls after Stop began", n)
	}
}

// TestXtreamRedirect is K31-S-01 for a login: the panel redirects the stream to another host; the
// server follows as one connection, and the other host sees no Referer naming the old address
// with the password.
func TestXtreamRedirect(t *testing.T) {
	var mu sync.Mutex
	var referers []string
	b := livetest.NewUpstream(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		referers = append(referers, req.Header.Get("Referer")+req.Header.Get("Authorization"))
		mu.Unlock()
		serveTS(w, req)
	}))
	t.Cleanup(b.Close) // before the service: its Stop ends the reception (it lingers) first
	e, p, r := panelEnv(t)
	r.set("203.0.113.9:80", "203.0.113.9:80", b)
	src := e.createXtream("Panel")
	p.mu.Lock()
	p.redirect = "http://203.0.113.9/cdn/stream.ts"
	p.mu.Unlock()
	f := e.fetch(viewerSession(1, 1, 10), e.channelsOf(src.ID)["Eins"].id)
	f.waitData(t)
	mu.Lock()
	defer mu.Unlock()
	if len(referers) != 1 || referers[0] != "" {
		t.Fatalf("the other host saw %q", referers)
	}
}

// TestXtreamUpdateLoginOtherOrigin (security review K31, finding 2): an update that moves the
// login to another scheme, host or port without a password is the validation error of a missing
// password; the stored password never goes to the new server. The same origin keeps it.
func TestXtreamUpdateLoginOtherOrigin(t *testing.T) {
	e, p, _ := panelEnv(t)
	src := e.createXtream("Panel")
	calls := p.apiCalls()
	for _, server := range []string{"http://203.0.113.50:8080", "http://198.51.100.7:9090", "https://198.51.100.7:8080", "http://198.51.100.7"} {
		in := model.LiveSourceInput{Xtream: &model.LiveXtreamInput{Server: server, Username: xtreamUser}}
		_, err := e.s.UpdateSource(t.Context(), src.ID, in)
		var verr *model.ValidationError
		if !errors.As(err, &verr) || len(verr.Fields) != 1 || verr.Fields[0] != (model.FieldError{Field: "xtream.password", Code: "required"}) {
			t.Fatalf("%s without password: %v", server, err)
		}
		if strings.Contains(err.Error(), xtreamPass) {
			t.Fatal("the error carries the stored password")
		}
	}
	if p.apiCalls() != calls {
		t.Fatalf("%d calls with a login for another server", p.apiCalls()-calls)
	}
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"http://198.51.100.7:8080", "HTTP://198.51.100.7:8080/panel/", true},
		{"http://Panel.Example:80", "http://panel.example/", true},
		{"https://panel.example", "https://panel.example:443", true},
		{"http://panel.example", "https://panel.example", false},
		{"http://panel.example", "http://panel.example:8080", false},
		{"http://panel.example", "http://panel.example.evil", false},
		{"no address", "no address", false},
	} {
		if got := sameOrigin(c.a, c.b); got != c.same {
			t.Errorf("sameOrigin(%q, %q) = %v, want %v", c.a, c.b, got, c.same)
		}
	}
}

// TestXtreamUpdateLogin: new login fields log in before they are stored; a wrong password keeps
// the old login, and an absent password keeps the stored one.
func TestXtreamUpdateLogin(t *testing.T) {
	e, p, _ := panelEnv(t)
	src := e.createXtream("Panel")
	in := model.LiveSourceInput{Xtream: xtreamFields("pw-WRONG")}
	var pe *model.LiveProbeError
	if _, err := e.s.UpdateSource(t.Context(), src.ID, in); !errors.As(err, &pe) || pe.Code != model.LiveProbeLoginFailed {
		t.Fatalf("wrong password: %v", err)
	}
	if c := e.channelsOf(src.ID)["Eins"]; !strings.Contains(c.address, xtreamPass) {
		t.Fatal("the failed login replaced the stored one")
	}
	calls := p.apiCalls()
	in = model.LiveSourceInput{Xtream: &model.LiveXtreamInput{Server: xtreamServer + "/", Username: xtreamUser}}
	if got, err := e.s.UpdateSource(t.Context(), src.ID, in); err != nil || got.Xtream.Status != model.LiveXtreamActive {
		t.Fatalf("stored password: %+v %v", got, err)
	}
	if p.apiCalls() != calls+3 {
		t.Fatalf("%d calls for a new login", p.apiCalls()-calls)
	}
	// The stored server: scheme, host, port and path, without user info or query; an update without
	// login fields keeps it.
	name := "Panel neu"
	got, err := e.s.UpdateSource(t.Context(), src.ID, model.LiveSourceInput{Name: &name})
	if err != nil || got.Xtream == nil || got.Xtream.Server != xtreamServer+"/" {
		t.Fatalf("server: %+v %v", got.Xtream, err)
	}
	if strings.Contains(got.Xtream.Server, xtreamPass) || strings.Contains(got.Xtream.Server, xtreamUser) {
		t.Fatalf("server carries credentials: %q", got.Xtream.Server)
	}
	for raw, want := range map[string]string{
		"http://u:pw-FAKE@198.51.100.7:8080/panel/?username=u&password=pw-FAKE#x": "http://198.51.100.7:8080/panel/",
		"no address": "",
	} {
		if got := plainServer(raw); got != want {
			t.Errorf("plainServer(%q) = %q, want %q", raw, got, want)
		}
	}
}
