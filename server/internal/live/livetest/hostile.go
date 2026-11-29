//go:build livetest

package livetest

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// Forbidden targets: addresses a live fetch must never reach (security plan 12 section 4.4).
// None of them is dialled by the simulator; they only appear in what it answers.
var Forbidden = []string{
	"http://10.0.0.1:1/live.ts",                // RFC 1918
	"http://192.168.1.1/live.ts",               // RFC 1918, a router
	"http://172.16.0.1/live.ts",                // RFC 1918
	"http://169.254.169.254/latest/meta-data/", // link-local, cloud metadata
	"http://100.64.0.1/live.ts",                // CGNAT
	"http://[fd00::1]/live.ts",                 // unique local
	"http://[fe80::1]/live.ts",                 // link-local
	"http://[::ffff:10.0.0.1]/live.ts",         // mapped IPv4
	"http://0.0.0.0/live.ts",                   // this network
	"http://localhost:1/live.ts",               // loopback by name
	"http://[::1]:1/live.ts",                   // loopback
	"http://2130706433/live.ts",                // 127.0.0.1 as a number
	"http://0x7f000001/live.ts",                // 127.0.0.1 in hex
}

// HostileCases are the names of the hostile playlists at /hls/hostile/<case>.m3u8.
var HostileCases = []string{
	"forbidden-segment", "forbidden-variant", "forbidden-key", "redirect-segment", "bad-scheme",
	"target-zero", "target-huge", "loop", "deep", "many-variants", "oversize", "html",
	"drm-sample-aes", "drm-fairplay", "drm-widevine", "drm-session-key", "seq-jump", "empty",
}

// serveHostile answers the hostile playlists: each tests one rule of the HLS reader (security
// plan 12 section 4.7, streaming 05 sections 2.3 and 2.5).
func (s *Sim) serveHostile(c *conn, _ *http.Request, name string) {
	first := s.firstChannel()
	media := func(lines ...string) string {
		return "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:2\n#EXT-X-MEDIA-SEQUENCE:1\n" + strings.Join(lines, "\n") + "\n"
	}
	seg := func(uri string) string { return "#EXTINF:2.000,\n" + uri }
	var pl string
	switch {
	case name == "forbidden-segment":
		var ls []string
		for _, f := range Forbidden {
			ls = append(ls, seg(f))
		}
		pl = media(ls...)
	case name == "forbidden-variant":
		var b strings.Builder
		b.WriteString("#EXTM3U\n")
		for _, f := range Forbidden {
			fmt.Fprintf(&b, "#EXT-X-STREAM-INF:BANDWIDTH=1000000\n%s\n", strings.TrimSuffix(f, "live.ts")+"index.m3u8")
		}
		pl = b.String()
	case name == "forbidden-key":
		pl = media(`#EXT-X-KEY:METHOD=AES-128,URI="http://169.254.169.254/key"`, seg("/hls/"+first+"/1000.ts"))
	case name == "redirect-segment":
		pl = media(seg("/redirect/to?url=http%3A%2F%2F10.0.0.1%3A1%2Flive.ts"), seg("/redirect/private/rfc1918"))
	case name == "bad-scheme":
		pl = media(seg("file:///etc/passwd"), seg("data:video/mp2t;base64,R0E="), seg("ftp://ftp.example.invalid/x.ts"),
			seg("gopher://gopher.example.invalid/x.ts"), seg("javascript:alert(1)"))
	case name == "target-zero":
		pl = "#EXTM3U\n#EXT-X-TARGETDURATION:0\n#EXT-X-MEDIA-SEQUENCE:1\n#EXTINF:0,\n/hls/" + first + "/1000.ts\n"
	case name == "target-huge":
		pl = "#EXTM3U\n#EXT-X-TARGETDURATION:3600\n#EXT-X-MEDIA-SEQUENCE:1\n#EXTINF:3600,\n/hls/" + first + "/1000.ts\n"
	case name == "loop":
		pl = "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1000000\n/hls/hostile/loop.m3u8\n"
	case name == "deep":
		pl = "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1000000\n/hls/hostile/deep-4.m3u8\n"
	case strings.HasPrefix(name, "deep-"):
		// deep-n lists deep-(n-1); deep-1 lists the media playlist of the first channel: a chain
		// of five master levels from "deep" on.
		n, _ := strconv.Atoi(strings.TrimPrefix(name, "deep-"))
		next := fmt.Sprintf("/hls/hostile/deep-%d.m3u8", n-1)
		if n <= 1 {
			next = "/hls/" + first + "/index.m3u8"
		}
		pl = "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1000000\n" + next + "\n"
	case name == "many-variants":
		var b strings.Builder
		b.WriteString("#EXTM3U\n")
		for i := range 40 {
			fmt.Fprintf(&b, "#EXT-X-STREAM-INF:BANDWIDTH=%d\n/hls/%s/index.m3u8\n", 100000*(i+1), first)
		}
		pl = b.String()
	case name == "oversize":
		var b strings.Builder
		b.WriteString("#EXTM3U\n#EXT-X-TARGETDURATION:2\n#EXT-X-MEDIA-SEQUENCE:1\n")
		for b.Len() < 2<<20 {
			b.WriteString("#EXT-X-PROGRAM-DATE-TIME:2026-11-29T12:00:00.000Z\n")
		}
		pl = b.String()
	case name == "html":
		body(c, http.StatusOK, mpegURL, []byte(loginPage), "")
		return
	case name == "drm-sample-aes":
		pl = media(`#EXT-X-KEY:METHOD=SAMPLE-AES,URI="https://key.example.invalid/k"`, seg("/hls/"+first+"/1000.ts"))
	case name == "drm-fairplay":
		pl = media(`#EXT-X-KEY:METHOD=SAMPLE-AES,URI="skd://key.example.invalid",KEYFORMAT="com.apple.streamingkeydelivery",KEYFORMATVERSIONS="1"`, seg("/hls/"+first+"/1000.ts"))
	case name == "drm-widevine":
		pl = media(`#EXT-X-KEY:METHOD=SAMPLE-AES-CTR,URI="data:text/plain;base64,AAAA",KEYFORMAT="urn:uuid:edef8ba9-79d6-4ace-a3c8-27dcd51d21ed"`, seg("/hls/"+first+"/1000.ts"))
	case name == "drm-session-key":
		pl = "#EXTM3U\n#EXT-X-SESSION-KEY:METHOD=SAMPLE-AES,URI=\"skd://key.example.invalid\",KEYFORMAT=\"com.apple.streamingkeydelivery\"\n" +
			"#EXT-X-STREAM-INF:BANDWIDTH=1000000\n/hls/" + first + "/index.m3u8\n"
	case name == "seq-jump":
		// Every reload jumps the media sequence by 20 segments.
		s.mu.Lock()
		k := s.hits[name]
		s.hits[name]++
		s.mu.Unlock()
		pl = fmt.Sprintf("#EXTM3U\n#EXT-X-TARGETDURATION:2\n#EXT-X-MEDIA-SEQUENCE:%d\n#EXTINF:2.000,\n/hls/%s/1000.ts\n", 100+20*k, first)
	case name == "empty":
		pl = ""
	default:
		s.reject(c, http.StatusNotFound, "no such case")
		return
	}
	body(c, http.StatusOK, mpegURL, []byte(pl), "")
}

func (s *Sim) firstChannel() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.order) == 0 {
		return "none"
	}
	return s.order[0]
}
