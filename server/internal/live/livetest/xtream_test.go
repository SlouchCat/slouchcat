//go:build livetest

package livetest

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func xtreamGet(t *testing.T, s *Sim, user, pass, action string) (int, []byte) {
	t.Helper()
	q := url.Values{"username": {user}, "password": {pass}}
	if action != "" {
		q.Set("action", action)
	}
	resp, b := get(t, s.URL("/player_api.php?"+q.Encode()))
	return resp.StatusCode, b
}

func TestXtreamAPI(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {}, "b": {}})
	s.SetAccess("xt", Access{Mode: RejectNext, MaxConnections: 1})
	s.SetXtream(Xtream{Access: "xt"})

	_, b := xtreamGet(t, s, XtreamUser, XtreamPass, "")
	var login struct {
		UserInfo   map[string]any `json:"user_info"`
		ServerInfo map[string]any `json:"server_info"`
	}
	if err := json.Unmarshal(b, &login); err != nil {
		t.Fatal(err)
	}
	if login.UserInfo["auth"] != float64(1) || login.UserInfo["max_connections"] != "1" || login.ServerInfo["url"] != "127.0.0.1" {
		t.Errorf("login %s", b)
	}
	_, b = xtreamGet(t, s, XtreamUser, XtreamPass, "get_live_categories")
	if !strings.Contains(string(b), `"category_name":"Testgruppe"`) {
		t.Errorf("categories %s", b)
	}
	_, b = xtreamGet(t, s, XtreamUser, XtreamPass, "get_live_streams")
	var streams []map[string]any
	if err := json.Unmarshal(b, &streams); err != nil || len(streams) != 2 {
		t.Fatalf("streams %s (%v)", b, err)
	}
	if streams[0]["stream_id"] != float64(1) || streams[0]["name"] != "Testsender a" || streams[0]["stream_type"] != "live" {
		t.Errorf("stream %v", streams[0])
	}
	if _, b = xtreamGet(t, s, XtreamUser, XtreamPass, "get_vod_streams"); !strings.Contains(string(b), "VOD") {
		t.Errorf("vod %s", b)
	}
	// Wrong password: 200 with auth 0, or a status.
	if code, b := xtreamGet(t, s, XtreamUser, "wrong", ""); code != http.StatusOK || !strings.Contains(string(b), `"auth":0`) {
		t.Errorf("wrong password: %d %s", code, b)
	}
	s.SetXtream(Xtream{WrongPassStatus: http.StatusUnauthorized})
	if code, _ := xtreamGet(t, s, XtreamUser, "wrong", ""); code != http.StatusUnauthorized {
		t.Errorf("wrong password with status: %d", code)
	}
	// Variants.
	s.SetXtream(Xtream{StringNumbers: true})
	if _, b = xtreamGet(t, s, XtreamUser, XtreamPass, "get_live_streams"); !strings.Contains(string(b), `"stream_id":"1"`) {
		t.Errorf("string numbers %s", b)
	}
	s.SetXtream(Xtream{AuthZero: true})
	if code, b := xtreamGet(t, s, XtreamUser, XtreamPass, ""); code != http.StatusOK || !strings.Contains(string(b), `"auth":0`) {
		t.Errorf("auth zero %d %s", code, b)
	}
	s.SetXtream(Xtream{HTML: true})
	if _, b = xtreamGet(t, s, XtreamUser, XtreamPass, ""); !strings.HasPrefix(string(b), "<html>") {
		t.Errorf("html %s", b)
	}
	s.SetXtream(Xtream{ForeignServer: true})
	if _, b = xtreamGet(t, s, XtreamUser, XtreamPass, ""); !strings.Contains(string(b), "panel.example.invalid") {
		t.Errorf("foreign server %s", b)
	}
}

func TestXtreamStreams(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {}, "b": {}})
	s.SetAccess("xt", Access{Mode: RejectNext})
	s.SetXtream(Xtream{Access: "xt"})
	live := "/live/" + XtreamUser + "/" + XtreamPass + "/"
	code, b, err := stream(t, s.URL(live+"2.ts"), 100*time.Millisecond)
	if err != nil || code != http.StatusOK || scanTS(b).byPID[SynthVideoPID] == 0 {
		t.Fatalf("2.ts: %d %v, %d bytes", code, err, len(b))
	}
	if st := s.ChannelStats("b"); st.Requests != 1 {
		t.Errorf("channel b stats %+v", st)
	}
	resp, b := get(t, s.URL(live+"1.m3u8"))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), "/hls/a/") {
		t.Errorf("1.m3u8: %d\n%s", resp.StatusCode, b)
	}
	if code := status(t, s.URL("/live/"+XtreamUser+"/wrong/1.ts")); code != http.StatusUnauthorized {
		t.Errorf("wrong password stream: %d", code)
	}
	if code := status(t, s.URL(live+"99.ts")); code != http.StatusNotFound {
		t.Errorf("unknown stream: %d", code)
	}
	// One place for the whole account: a second stream of another channel is refused.
	held := openStream(t, s.URL(live+"1.ts"))
	if code := status(t, s.URL(live+"2.ts")); code != http.StatusForbidden {
		t.Errorf("second stream of the account: %d", code)
	}
	held.Close()
	// The panel's own list.
	q := url.Values{"username": {XtreamUser}, "password": {XtreamPass}, "type": {"m3u_plus"}, "output": {"ts"}}
	resp, b = get(t, s.URL("/get.php?"+q.Encode()))
	if resp.StatusCode != http.StatusOK || strings.Count(string(b), "#EXTINF") != 2 || !strings.Contains(string(b), live+"1.ts") {
		t.Errorf("get.php: %d\n%s", resp.StatusCode, b)
	}
}
