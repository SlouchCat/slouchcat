//go:build livetest

package livetest

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func post(t *testing.T, url string) (int, string) {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, url, nil)
	resp, err := client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// The HTTP control API drives the same switches as the Go API.
func TestControlAPI(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {}, "b": {}})
	if code, b := post(t, s.URL("/_sim/channel/a/fault?status=503")); code != http.StatusOK {
		t.Fatalf("fault: %d %s", code, b)
	}
	if code := status(t, s.URL("/ts/a")); code != http.StatusServiceUnavailable {
		t.Errorf("after fault: %d", code)
	}
	post(t, s.URL("/_sim/channel/a/fault"))
	if code := status(t, s.URL("/hls/a/index.m3u8")); code != http.StatusOK {
		t.Errorf("after heal: %d", code)
	}
	if code, _ := post(t, s.URL("/_sim/channel/a/fault?firstbyte=notaduration")); code != http.StatusBadRequest {
		t.Errorf("bad duration: %d", code)
	}
	post(t, s.URL("/_sim/access/one?mode=reject&code=429"))
	post(t, s.URL("/_sim/channel/a/access?group=one"))
	post(t, s.URL("/_sim/channel/b/access?group=one"))
	held := openStream(t, s.URL("/ts/a"))
	if code := status(t, s.URL("/ts/b")); code != http.StatusTooManyRequests {
		t.Errorf("access via control: %d", code)
	}
	if _, b := post(t, s.URL("/_sim/channel/a/drop")); !strings.Contains(b, `"dropped":1`) {
		t.Errorf("drop: %s", b)
	}
	held.Close()
	post(t, s.URL("/_sim/xtream?stringnumbers=1"))
	if _, b := xtreamGet(t, s, XtreamUser, XtreamPass, "get_live_streams"); !strings.Contains(string(b), `"stream_id":"1"`) {
		t.Errorf("xtream via control: %s", b)
	}
	post(t, s.URL("/_sim/list/now?corpus=hostile"))
	if _, b := get(t, s.URL("/m3u/now.m3u")); !strings.Contains(string(b), "file:///etc/passwd") {
		t.Error("list alias via control")
	}
	if code, _ := post(t, s.URL("/_sim/channel/a/switch?to=b")); code != http.StatusOK {
		t.Errorf("switch: %d", code)
	}
	if code, _ := post(t, s.URL("/_sim/channel/a/jump?by=1h")); code != http.StatusOK {
		t.Errorf("jump: %d", code)
	}
	if code, _ := post(t, s.URL("/_sim/channel/a/burst?on=1")); code != http.StatusOK {
		t.Errorf("burst: %d", code)
	}
	if code, _ := post(t, s.URL("/_sim/channel/zzz/fault?stall=1")); code != http.StatusBadRequest {
		t.Errorf("unknown channel: %d", code)
	}

	_, b := get(t, s.URL("/_sim/stats"))
	var st struct {
		Paths    map[string]PathStats   `json:"paths"`
		Channels map[string]PathStats   `json:"channels"`
		Access   map[string]AccessStats `json:"access"`
	}
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatal(err)
	}
	if st.Paths["/ts/a"].Requests != 2 || st.Access["one"].Rejected != 1 || st.Channels["b"].Rejected != 1 {
		t.Errorf("stats %s", b)
	}
	if _, ok := st.Paths["/_sim/stats"]; ok {
		t.Error("control requests are counted")
	}
	_, b = get(t, s.URL("/_sim/channels"))
	var infos []ChannelInfo
	if err := json.Unmarshal(b, &infos); err != nil || len(infos) != 2 || !infos[0].Burst || infos[0].Access != "one" {
		t.Errorf("channels %s", b)
	}
	_, b = get(t, s.URL("/_sim/requests?path=/ts/a"))
	if !strings.Contains(string(b), `"Method":"GET"`) {
		t.Errorf("requests %s", b)
	}
	post(t, s.URL("/_sim/reset"))
	if st := s.Stats("/ts/a"); st.Requests != 0 {
		t.Errorf("after reset %+v", st)
	}
}
