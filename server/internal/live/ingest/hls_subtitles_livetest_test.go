//go:build livetest

package ingest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// TestRecordingStreamSubtitlesReported (concept 28 stage 5, U-16, AK-L-370 detection): an HLS
// source whose chosen variant has subtitle lists outside the TS reports their languages before it
// follows the media playlist; a variant without them reports nothing.
func TestRecordingStreamSubtitlesReported(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/subs/master.m3u8", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID=\"s\",LANGUAGE=\"de\",URI=\"de.m3u8\"\n" +
			"#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID=\"s\",LANGUAGE=\"en\",URI=\"en.m3u8\"\n" +
			"#EXT-X-STREAM-INF:BANDWIDTH=100\nlo.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=900,SUBTITLES=\"s\"\nhi.m3u8\n"))
	})
	mux.HandleFunc("/plain/master.m3u8", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID=\"s\",LANGUAGE=\"de\",URI=\"de.m3u8\"\n" +
			"#EXT-X-STREAM-INF:BANDWIDTH=900\nhi.m3u8\n"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	remove, err := netguard.AllowTestTarget(netip.MustParseAddrPort(mustURL(t, srv.URL).Host))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
	c := NewClient(Config{Current: func() bool { return true }})
	t.Cleanup(c.Close)
	for path, want := range map[string][]string{"/subs/master.m3u8": {"de", "en"}, "/plain/master.m3u8": nil} {
		var got []string
		called := false
		r, err := New(c, Target{URL: mustURL(t, srv.URL+path)}, Options{Events: Events{Subtitles: func(l []string) {
			called, got = true, l
		}}})
		if err != nil {
			t.Fatal(err)
		}
		h, err := hub.New(hub.Config{Bytes: 4 << 20})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		_ = r.Run(ctx, h) // the media playlist is missing: the receive fails after the report
		cancel()
		h.Close(nil)
		if !slices.Equal(got, want) || called != (want != nil) {
			t.Errorf("%s: subtitles %q (called %v), want %q", path, got, called, want)
		}
	}
}
