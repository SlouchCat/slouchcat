//go:build livetest

package livetest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"
)

// SetChannelAccess puts a channel into an access group ("" takes it out).
func (s *Sim) SetChannelAccess(name, group string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := s.channels[name]
	if ch == nil {
		return fmt.Errorf("livetest: no channel %q", name)
	}
	ch.Access = group
	return nil
}

// ChannelInfo describes a channel for the control API.
type ChannelInfo struct {
	Name      string   `json:"name"`
	Title     string   `json:"title"`
	StreamID  int      `json:"streamId"`
	Access    string   `json:"access"`
	Burst     bool     `json:"burst"`
	Duration  float64  `json:"loopSeconds"`
	Keyframes int      `json:"keyframesPerLoop"`
	TS        string   `json:"ts"`
	HLS       string   `json:"hls"`
	Master    string   `json:"master"`
	Xtream    string   `json:"xtream"`
	Fault     Fault    `json:"fault"`
	Streams   []ES     `json:"streams"`
	Variants  []string `json:"variants,omitempty"`
}

// control is the HTTP control API below /_sim/ (README.md lists it). Every command is a POST
// with query parameters; a fault command replaces the whole fault state of the channel.
func (s *Sim) control(w http.ResponseWriter, r *http.Request) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /_sim/stats", func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		chs := map[string]PathStats{}
		for n, ch := range s.channels {
			chs[n] = ch.stats
		}
		acc := map[string]AccessStats{}
		for n, a := range s.access {
			acc[n] = a.stats
		}
		tcp := s.tcp
		s.mu.Unlock()
		writeJSON(w, map[string]any{"paths": s.AllStats(), "channels": chs, "access": acc, "tcp": tcp, "now": s.Now().Seconds()})
	})
	mux.HandleFunc("GET /_sim/requests", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, s.Requests(r.URL.Query().Get("path")))
	})
	mux.HandleFunc("POST /_sim/reset", func(w http.ResponseWriter, _ *http.Request) {
		s.ResetStats()
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /_sim/channels", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, s.channelInfos())
	})
	mux.HandleFunc("POST /_sim/channel/{name}/{cmd}", func(w http.ResponseWriter, r *http.Request) {
		name, q := r.PathValue("name"), r.URL.Query()
		var err error
		switch r.PathValue("cmd") {
		case "fault":
			var f Fault
			if f, err = parseFault(q); err == nil {
				err = s.SetFault(name, f)
			}
		case "burst":
			err = s.SetBurst(name, q.Get("on") != "0")
		case "drop":
			writeJSON(w, map[string]int{"dropped": s.Drop(name)})
			return
		case "switch":
			err = s.SwitchTo(name, q.Get("to"))
		case "jump":
			var d time.Duration
			if d, err = time.ParseDuration(q.Get("by")); err == nil {
				err = s.Jump(name, d)
			}
		case "access":
			err = s.SetChannelAccess(name, q.Get("group"))
		default:
			err = fmt.Errorf("unknown command")
		}
		answer(w, err)
	})
	mux.HandleFunc("POST /_sim/access/{group}", func(w http.ResponseWriter, r *http.Request) {
		a, err := parseAccess(r.URL.Query())
		if err == nil {
			s.SetAccess(r.PathValue("group"), a)
		}
		answer(w, err)
	})
	mux.HandleFunc("POST /_sim/xtream", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		x := Xtream{
			Access: q.Get("access"), StringNumbers: q.Get("stringnumbers") == "1", AuthZero: q.Get("authzero") == "1",
			HTML: q.Get("html") == "1", ForeignServer: q.Get("foreign") == "1",
		}
		var err error
		if v := q.Get("wrongpass"); v != "" {
			x.WrongPassStatus, err = strconv.Atoi(v)
		}
		if err == nil {
			s.SetXtream(x)
		}
		answer(w, err)
	})
	mux.HandleFunc("POST /_sim/list/{alias}", func(w http.ResponseWriter, r *http.Request) {
		c := Corpus(r.URL.Query().Get("corpus"))
		if !slices.Contains(Corpora, c) {
			answer(w, fmt.Errorf("unknown corpus"))
			return
		}
		s.SetList(r.PathValue("alias"), c)
		answer(w, nil)
	})
	s.controlGuides(mux)
	mux.ServeHTTP(w, r)
}

func (s *Sim) channelInfos() []ChannelInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ChannelInfo, 0, len(s.order))
	for _, n := range s.order {
		ch := s.channels[n]
		l := ch.eras[len(ch.eras)-1].loop
		out = append(out, ChannelInfo{
			Name: n, Title: ch.Title, StreamID: ch.StreamID, Access: ch.Access, Burst: ch.Burst,
			Duration: l.duration.Seconds(), Keyframes: len(l.keyframes), Fault: ch.fault, Streams: l.Streams(),
			TS: s.URL("/ts/" + n), HLS: s.URL("/hls/" + n + "/index.m3u8"), Master: s.URL("/hls/" + n + "/master.m3u8"),
			Xtream:   s.URL(fmt.Sprintf("/live/%s/%s/%d.ts", s.xtream.User, s.xtream.Pass, ch.StreamID)),
			Variants: ch.Variants,
		})
	}
	return out
}

func parseFault(q url.Values) (Fault, error) {
	var f Fault
	var err error
	num := func(k string) int {
		if err != nil || q.Get(k) == "" {
			return 0
		}
		var n int
		n, err = strconv.Atoi(q.Get(k))
		return n
	}
	dur := func(k string) time.Duration {
		if err != nil || q.Get(k) == "" {
			return 0
		}
		var d time.Duration
		d, err = time.ParseDuration(q.Get(k))
		return d
	}
	on := func(k string) bool { return q.Get(k) == "1" }
	f.Status = num("status")
	f.Abort, f.Timeout, f.HTML = on("abort"), on("timeout"), on("html")
	f.FirstByte = dur("firstbyte")
	f.ContentType = q.Get("contenttype")
	f.Stall, f.Freeze, f.NoAudio, f.FreezePlaylist = on("stall"), on("freeze"), on("noaudio"), on("freezeplaylist")
	f.LossEvery, f.CorruptEvery = num("loss"), num("corrupt")
	f.CutAfter = dur("cut")
	f.NoVideo, f.StripAudio = on("novideo"), on("stripaudio")
	if v := q.Get("rate"); v != "" && err == nil {
		f.Rate, err = strconv.ParseFloat(v, 64)
	}
	if v := q.Get("videoshare"); v != "" && err == nil {
		f.VideoShare, err = strconv.ParseFloat(v, 64)
	}
	return f, err
}

func parseAccess(q url.Values) (Access, error) {
	var a Access
	switch q.Get("mode") {
	case "reject":
		a.Mode = RejectNext
	case "drop":
		a.Mode = DropOlder
	case "", "none":
		a.Mode = Unlimited
	default:
		return a, fmt.Errorf("mode is reject, drop or none")
	}
	var err error
	for k, p := range map[string]*int{"max": &a.Max, "code": &a.Code, "maxconns": &a.MaxConnections} {
		if v := q.Get(k); v != "" && err == nil {
			*p, err = strconv.Atoi(v)
		}
	}
	if v := q.Get("release"); v != "" && err == nil {
		a.ReleaseDelay, err = time.ParseDuration(v)
	}
	a.Foreign = q.Get("foreign") == "1"
	return a, err
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func answer(w http.ResponseWriter, err error) {
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
