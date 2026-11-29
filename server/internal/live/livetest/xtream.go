//go:build livetest

package livetest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// The made-up account of the simulated Xtream panel.
const (
	XtreamUser = "livetest-user"
	XtreamPass = "livetest-pass"
)

// Xtream configures the simulated Xtream panel (player_api.php and /live/…).
type Xtream struct {
	User, Pass string
	// Access is the access group of every Xtream stream ("" = each channel's own).
	Access string
	// StringNumbers sends every number as a string ("stream_id":"1"), as some panels do.
	StringNumbers bool
	// AuthZero answers every login with HTTP 200 and "auth":0, also with the right password.
	AuthZero bool
	// WrongPassStatus answers a wrong password with this status instead of 200 and "auth":0.
	WrongPassStatus int
	// HTML answers player_api.php with an HTML error page.
	HTML bool
	// ForeignServer puts a foreign host into server_info.url, which a client must not follow.
	ForeignServer bool
}

// SetXtream replaces the configuration of the Xtream panel.
func (s *Sim) SetXtream(x Xtream) {
	if x.User == "" {
		x.User = XtreamUser
	}
	if x.Pass == "" {
		x.Pass = XtreamPass
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.xtream = x
}

func (s *Sim) serveXtreamAPI(c *conn, r *http.Request) {
	q := r.URL.Query()
	s.mu.Lock()
	x := s.xtream
	s.mu.Unlock()
	if x.HTML {
		body(c, http.StatusOK, "text/html; charset=utf-8", []byte("<html><body><h1>Error</h1><p>Panel under maintenance</p></body></html>"), "")
		return
	}
	ok := q.Get("username") == x.User && q.Get("password") == x.Pass
	if !ok && x.WrongPassStatus != 0 {
		s.reject(c, x.WrongPassStatus, "unauthorized")
		return
	}
	num := func(n int) any {
		if x.StringNumbers {
			return strconv.Itoa(n)
		}
		return n
	}
	var out any
	switch action := q.Get("action"); {
	case !ok || x.AuthZero:
		out = map[string]any{"user_info": map[string]any{"auth": 0}}
	case action == "":
		out = s.xtreamLogin(x, r, num)
	case action == "get_live_categories":
		out = s.xtreamCategories(num)
	case action == "get_live_streams":
		out = s.xtreamStreams(q.Get("category_id"), num)
	case action == "get_vod_categories", action == "get_series_categories", action == "get_vod_streams", action == "get_series":
		// VOD and series exist at real panels; the import must skip them (rule 11).
		out = []any{map[string]any{"category_id": "900", "category_name": "VOD Filme", "parent_id": 0}}
	default:
		out = []any{}
	}
	b, _ := json.Marshal(out)
	body(c, http.StatusOK, "application/json", b, "")
}

func (s *Sim) xtreamLogin(x Xtream, r *http.Request, num func(int) any) map[string]any {
	s.mu.Lock()
	maxConns := 1
	if g := s.access[x.Access]; g != nil {
		maxConns = g.MaxConnections
	}
	s.mu.Unlock()
	host, port, _ := strings.Cut(r.Host, ":")
	if x.ForeignServer {
		host, port = "panel.example.invalid", "80"
	}
	return map[string]any{
		"user_info": map[string]any{
			"username": x.User, "password": x.Pass, "auth": 1, "status": "Active",
			"exp_date": "1924988400", "is_trial": "0", "active_cons": "0", "created_at": "1767225600",
			"max_connections": strconv.Itoa(maxConns), "allowed_output_formats": []string{"m3u8", "ts"},
		},
		"server_info": map[string]any{
			"url": host, "port": port, "https_port": "443", "server_protocol": "http",
			"timezone": "Europe/Zurich", "timestamp_now": num(1795000000), "time_now": "2026-11-29 12:00:00",
		},
	}
}

func (s *Sim) xtreamCategories(num func(int) any) []any {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []any
	for i, g := range s.groups() {
		out = append(out, map[string]any{"category_id": strconv.Itoa(i + 1), "category_name": g, "parent_id": num(0)})
	}
	return out
}

// groups returns the channel groups in order of first appearance; s.mu is held.
func (s *Sim) groups() []string {
	var gs []string
	seen := map[string]bool{}
	for _, n := range s.order {
		if g := s.channels[n].Group; !seen[g] {
			seen[g] = true
			gs = append(gs, g)
		}
	}
	return gs
}

func (s *Sim) xtreamStreams(category string, num func(int) any) []any {
	s.mu.Lock()
	defer s.mu.Unlock()
	cat := map[string]string{}
	for i, g := range s.groups() {
		cat[g] = strconv.Itoa(i + 1)
	}
	out := []any{}
	for i, n := range s.order {
		ch := s.channels[n]
		if category != "" && cat[ch.Group] != category {
			continue
		}
		out = append(out, map[string]any{
			"num": num(i + 1), "name": ch.Title, "stream_type": "live", "stream_id": num(ch.StreamID),
			"stream_icon": s.URL(fmt.Sprintf("/logo/%d.png", ch.StreamID)), "epg_channel_id": ch.Name + ".livetest",
			"added": "1767225600", "category_id": cat[ch.Group], "custom_sid": "", "tv_archive": num(0),
			"direct_source": "", "tv_archive_duration": num(0),
		})
	}
	return out
}

// serveXtreamStream plays /live/<user>/<pass>/<id>.ts (HTTP-TS) or .m3u8 (HLS).
func (s *Sim) serveXtreamStream(c *conn, r *http.Request, user, pass, file string) {
	s.mu.Lock()
	x := s.xtream
	var name string
	ext := ""
	id := file
	if i := strings.LastIndexByte(file, '.'); i >= 0 {
		id, ext = file[:i], file[i:]
	}
	for _, n := range s.order {
		if strconv.Itoa(s.channels[n].StreamID) == id {
			name = n
		}
	}
	s.mu.Unlock()
	switch {
	case user != x.User || pass != x.Pass:
		s.reject(c, http.StatusUnauthorized, "unauthorized")
	case name == "":
		s.reject(c, http.StatusNotFound, "no such stream")
	case ext == ".ts" || ext == "":
		s.serveTS(c, r, name, x.Access)
	case ext == ".m3u8":
		s.serveHLS(c, r, name, "index.m3u8")
	default:
		s.reject(c, http.StatusNotFound, "no such format")
	}
}

// serveXtreamM3U answers get.php?username=…&password=…&type=m3u_plus&output=ts with the panel's
// own list.
func (s *Sim) serveXtreamM3U(c *conn, r *http.Request) {
	q := r.URL.Query()
	s.mu.Lock()
	x := s.xtream
	s.mu.Unlock()
	if q.Get("username") != x.User || q.Get("password") != x.Pass {
		s.reject(c, http.StatusUnauthorized, "unauthorized")
		return
	}
	ext := ".ts"
	if q.Get("output") == "m3u8" || q.Get("output") == "hls" {
		ext = ".m3u8"
	}
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	s.mu.Lock()
	for _, n := range s.order {
		ch := s.channels[n]
		fmt.Fprintf(&b, "#EXTINF:-1 tvg-id=%q tvg-name=%q tvg-logo=%q group-title=%q,%s\n%s\n",
			ch.Name+".livetest", ch.Title, s.URL(fmt.Sprintf("/logo/%d.png", ch.StreamID)), ch.Group, ch.Title,
			s.URL(fmt.Sprintf("/live/%s/%s/%d%s", x.User, x.Pass, ch.StreamID, ext)))
	}
	s.mu.Unlock()
	body(c, http.StatusOK, "audio/x-mpegurl", []byte(b.String()), "")
}
