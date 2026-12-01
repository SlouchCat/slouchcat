package ingest

import (
	"slices"
	"testing"
)

// TestRecordingStreamSubtitleLists (concept 28 stage 5, U-16, AK-L-370 detection): a master playlist
// names the subtitle lists outside the TS per group with their language; a tag that is no language
// is kept as none, and a hostile list is read only up to its bounds.
func TestRecordingStreamSubtitleLists(t *testing.T) {
	pl, code := parsePlaylist([]byte("#EXTM3U\n" +
		"#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID=\"subs\",LANGUAGE=\"de\",NAME=\"Deutsch\",URI=\"de.m3u8\"\n" +
		"#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID=\"subs\",LANGUAGE=\"de ch\",URI=\"x.m3u8\"\n" +
		"#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID=\"in\",LANGUAGE=\"fr\"\n" +
		"#EXT-X-MEDIA:TYPE=CLOSED-CAPTIONS,GROUP-ID=\"cc\",LANGUAGE=\"en\",INSTREAM-ID=\"CC1\"\n" +
		"#EXT-X-STREAM-INF:BANDWIDTH=900,SUBTITLES=\"subs\",CLOSED-CAPTIONS=\"cc\"\nhi.m3u8\n"))
	if code != "" || len(pl.variants) != 1 || pl.variants[0].subtitles != "subs" {
		t.Fatalf("playlist %+v %q", pl, code)
	}
	if got := pl.subtitles["subs"]; !slices.Equal(got, []string{"de", ""}) {
		t.Fatalf("subtitle lists %q", got)
	}
	if len(pl.subtitles) != 1 {
		t.Fatalf("groups %v: a subtitle track without its own list or closed captions are in the TS", pl.subtitles)
	}
	for v, want := range map[string]string{"de-CH": "de-CH", "": "", "de ch": "", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa": ""} {
		if got := subtitleLanguage(v); got != want {
			t.Errorf("language %q: %q, want %q", v, got, want)
		}
	}
	var many []byte
	many = append(many, "#EXTM3U\n"...)
	for range 100 {
		many = append(many, "#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID=\"g\",LANGUAGE=\"de\",URI=\"s.m3u8\"\n"...)
	}
	if pl, _ := parsePlaylist(many); len(pl.subtitles["g"]) != maxSubtitleTracks {
		t.Fatalf("lists of one group %d, want the bound %d", len(pl.subtitles["g"]), maxSubtitleTracks)
	}
}
