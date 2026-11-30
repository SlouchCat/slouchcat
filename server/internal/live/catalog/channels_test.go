package catalog

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestChannelAdministration covers the server parts of AK-L-053 (groups of the list as a filter),
// AK-L-054 (disable keeps everything, enable shows it again), AK-L-055 (hand values survive an
// import, numbers unique) and AK-L-059 (the id stays when address and name change).
func TestChannelAdministration(t *testing.T) {
	h := newHarness(t)
	u := h.put("/l.m3u", m3u(streamBase, 25, nil))
	src := h.createURLSource("L", u)
	h.runImport(src.ID)
	ids := h.channelIDs(src.ID)

	page, err := h.svc.AdminChannels(h.ctx, model.AdminLiveChannelQuery{Group: "Gruppe 2"})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 10 || page.All != 25 || page.Active != 25 || page.ByStatus["available"] != 25 {
		t.Errorf("group filter %+v", page)
	}
	for _, r := range page.Items {
		if len(r.GroupNames) != 1 || r.GroupNames[0] != "Gruppe 2" || r.SourceName != "L" || r.StreamCount != 1 {
			t.Errorf("row %+v", r)
		}
	}
	if p, _ := h.svc.AdminChannels(h.ctx, model.AdminLiveChannelQuery{Q: "sender 01"}); p.Total != 10 {
		t.Errorf("search: %d", p.Total)
	}
	if p, _ := h.svc.AdminChannels(h.ctx, model.AdminLiveChannelQuery{Q: "7"}); p.Total != 2 || p.Items[0].Number != 7 {
		t.Errorf("search by number: %+v", p)
	}
	if p, _ := h.svc.AdminChannels(h.ctx, model.AdminLiveChannelQuery{Sort: "name", Limit: 3, Offset: 2}); len(p.Items) != 3 || p.Items[0].Name != "Sender 003" {
		t.Errorf("paging %+v", p.Items)
	}

	// AK-L-054: disabling hides the channel for everything new and keeps favourites and number.
	pr := h.profile(1)
	ch := ids["s004.invalid"]
	h.exec(`INSERT INTO live_favorites (profile_id, channel_id, position, created_at) VALUES (?, ?, 0, 0)`, pr, ch)
	var events []ChannelChange
	h.svc.OnChannelChange(func(c ChannelChange) { events = append(events, c) })
	if _, err := h.svc.UpdateChannel(h.ctx, ch, model.LiveChannelUpdate{Enabled: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	if h.count(`SELECT count(*) FROM live_visible_channels WHERE id = ?`, ch) != 0 || h.count(`SELECT count(*) FROM live_favorites`) != 1 ||
		h.count(`SELECT number FROM live_channels WHERE id = ?`, ch) != 4 {
		t.Error("disable lost data or stayed visible")
	}
	if len(events) != 1 || events[0].Enabled || events[0].Deleted {
		t.Errorf("events %+v", events)
	}
	if d, _ := h.svc.AdminChannel(h.ctx, ch); d.Status != "inactive" || d.Enabled || *d.Favorites != 1 {
		t.Errorf("detail %+v", d)
	}
	if _, err := h.svc.UpdateChannel(h.ctx, ch, model.LiveChannelUpdate{Enabled: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if h.count(`SELECT count(*) FROM live_visible_channels WHERE id = ?`, ch) != 1 {
		t.Error("enabled channel not visible")
	}

	// AK-L-055: name, number, country, language, categories by hand survive an import.
	if _, err := h.svc.UpdateChannel(h.ctx, ids["s001.invalid"], model.LiveChannelUpdate{Name: ptr("Eigen"), Number: ptr(101),
		Country: ptr("ch"), Language: ptr("DE"), Categories: &[]string{"news", "regional"}}); err != nil {
		t.Fatal(err)
	}
	var verr *model.ValidationError
	if _, err := h.svc.UpdateChannel(h.ctx, ids["s002.invalid"], model.LiveChannelUpdate{Number: ptr(101)}); !errors.As(err, &verr) || verr.Fields[0].Code != "number_taken" {
		t.Errorf("doubled number: %v", err)
	}
	if _, err := h.svc.UpdateChannel(h.ctx, ids["s002.invalid"], model.LiveChannelUpdate{Categories: &[]string{"cooking"}}); err == nil {
		t.Error("a category outside the list was accepted")
	}
	// Only the names change: with name and address both new the identity would be unsure (RD-02).
	// Every name changes: the guard of stage 1b would hold the run (TestHeldListChangesNothing).
	h.exec(`UPDATE live_sources SET guard_incomplete = 0 WHERE id = ?`, src.ID)
	h.put("/l.m3u", m3u(streamBase, 25, func(_ int, name, _, _ *string) bool {
		*name += " HD"
		return true
	}))
	if im := h.runImport(src.ID); im.Outcome != "ok" {
		t.Fatalf("import %+v", im)
	}
	d, err := h.svc.AdminChannel(h.ctx, ids["s001.invalid"])
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "Eigen" || d.Number != 101 || d.Country != "CH" || d.Language != "de" || len(d.Categories) != 2 ||
		strings.Join(d.Locks, ",") != "categories,country,language,name,number" {
		t.Errorf("hand values after the import %+v", d)
	}
	if d2, _ := h.svc.AdminChannel(h.ctx, ids["s002.invalid"]); d2.ID != ids["s002.invalid"] || d2.Name != "Sender 002 HD" {
		t.Errorf("AK-L-059: %+v", d2)
	}
	if _, err := h.svc.UpdateChannel(h.ctx, ids["s001.invalid"], model.LiveChannelUpdate{ResetName: true}); err != nil {
		t.Fatal(err)
	}
	if d, _ := h.svc.AdminChannel(h.ctx, ids["s001.invalid"]); d.Name != "Sender 001 HD" || strings.Contains(strings.Join(d.Locks, ","), "name") {
		t.Errorf("back to the name of the source: %+v", d)
	}

	// Deleting: only without a present source (has_source), never by the import.
	var conflict *model.LiveConflictError
	if err := h.svc.DeleteChannel(h.ctx, ids["s003.invalid"]); !errors.As(err, &conflict) || conflict.Reason != model.LiveConflictHasSource {
		t.Errorf("delete with source: %v", err)
	}
	h.put("/l.m3u", m3u(streamBase, 25, func(i int, name, _, _ *string) bool {
		*name += " HD"
		return i != 3
	}))
	h.runImport(src.ID)
	if err := h.svc.DeleteChannel(h.ctx, ids["s003.invalid"]); err != nil {
		t.Fatalf("delete a missing channel: %v", err)
	}
	if _, err := h.svc.AdminChannel(h.ctx, ids["s003.invalid"]); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("tombstone still answers: %v", err)
	}
}

// TestChannelStreamRanking (AK-L-040 server part, T-2): the ranking of three source entries is
// stored as given; the targets come in that order, credentials of each source with its entry.
func TestChannelStreamRanking(t *testing.T) {
	h := newHarness(t)
	var ids []int64
	for i, name := range []string{"A", "B", "C"} {
		src, err := h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindSingle), Name: ptr(name),
			URL: ptr(fmt.Sprintf("http://FAKE-u%d:FAKE-p%d@%s.example.invalid/live.ts", i, i, strings.ToLower(name)))})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, src.ID)
	}
	chA := h.count(`SELECT channel_id FROM live_channel_streams WHERE source_id = ?`, ids[0])
	for _, sid := range ids[1:] {
		h.exec(`UPDATE live_channel_streams SET channel_id = ?, rank = ? WHERE source_id = ?`, chA, sid, sid)
	}
	var streams []int64
	h.rows(`SELECT id FROM live_channel_streams WHERE channel_id = ? ORDER BY source_id`, func(v []any) { streams = append(streams, v[0].(int64)) }, chA)
	if _, err := h.svc.SetChannelStreams(h.ctx, int64(chA), []int64{streams[0]}); err == nil {
		t.Error("an incomplete ranking was accepted")
	}
	d, err := h.svc.SetChannelStreams(h.ctx, int64(chA), []int64{streams[2], streams[0], streams[1]})
	if err != nil {
		t.Fatal(err)
	}
	if d.Streams[0].SourceName != "C" || d.Streams[1].SourceName != "A" || d.Streams[2].SourceName != "B" || !strings.Contains(strings.Join(d.Locks, ","), "streams") {
		t.Errorf("ranking %+v", d.Streams)
	}
	ts, err := h.svc.Targets(h.ctx, int64(chA))
	if err != nil {
		t.Fatal(err)
	}
	if len(ts) != 3 || ts[0].SourceID != ids[2] || ts[0].URL.Reveal() != "http://c.example.invalid/live.ts" ||
		ts[0].Credentials.Username != "FAKE-u2" || ts[1].Credentials.Password != "FAKE-p0" || ts[0].Origins[0] != "http://c.example.invalid:80" {
		t.Errorf("targets %+v", ts)
	}
	if s := fmt.Sprint(ts[0]); strings.Contains(s, "FAKE") || strings.Contains(s, "live.ts") {
		t.Errorf("a target prints %q", s)
	}
}

func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 100, A: 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// TestLogos (AK-L-056, AK-L-242 without the image FFmpeg): only the server fetches, never from a
// local address, a broken image with a valid header fails in the Go decoder, the size limit
// holds; a good logo is stored as PNG in three widths.
func TestLogos(t *testing.T) {
	var requests atomic.Int32
	good := testPNG(t, 600, 300)
	broken := append(append([]byte{}, good[:40]...), bytes.Repeat([]byte{0xAB}, 500)...)
	logos := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		switch r.URL.Path {
		case "/good.png":
			_, _ = w.Write(good)
		case "/broken.png":
			_, _ = w.Write(broken)
		case "/huge.png":
			chunk := bytes.Repeat([]byte{0}, 1<<20)
			for range 12 {
				if _, err := w.Write(chunk); err != nil {
					return
				}
			}
		}
	}))
	h := newHarness(t)
	list := "#EXTM3U\n" +
		"#EXTINF:-1 tvg-id=\"a\" tvg-logo=\"" + logos + "/good.png\",Gut\nhttp://s.example.invalid/1\n" +
		"#EXTINF:-1 tvg-id=\"b\" tvg-logo=\"" + logos + "/broken.png\",Kaputt\nhttp://s.example.invalid/2\n" +
		"#EXTINF:-1 tvg-id=\"c\" tvg-logo=\"" + logos + "/huge.png\",Gross\nhttp://s.example.invalid/3\n" +
		"#EXTINF:-1 tvg-id=\"d\" tvg-logo=\"http://192.168.1.1/logo.png\",Heimnetz\nhttp://s.example.invalid/4\n" +
		"#EXTINF:-1 tvg-id=\"e\" tvg-logo=\"file:///etc/shadow\",Datei\nhttp://s.example.invalid/5\n" +
		"#EXTINF:-1 tvg-id=\"f\",Ohne\nhttp://s.example.invalid/6\n"
	src := h.createURLSource("L", h.put("/l.m3u", list))
	h.runImport(src.ID)
	if n := h.count(`SELECT count(*) FROM live_channels WHERE logo_state = 'queued'`); n != 5 {
		t.Fatalf("%d queued logos", n)
	}
	if err := h.svc.handleLogos(h.ctx, nil); err != nil {
		t.Fatal(err)
	}
	state := func(tvg string) (string, string) {
		var st, hash string
		_ = h.db.Read.QueryRow(`SELECT c.logo_state, coalesce(c.logo_hash, '') FROM live_channels c JOIN live_channel_streams s ON s.channel_id = c.id WHERE s.tvg_id = ?`, tvg).Scan(&st, &hash)
		return st, hash
	}
	for tvg, want := range map[string]string{"a": "ok", "b": "failed", "c": "failed", "d": "failed", "e": "failed", "f": "none"} {
		if st, _ := state(tvg); st != want {
			t.Errorf("%s: %s, want %s", tvg, st, want)
		}
	}
	if requests.Load() != 3 {
		t.Errorf("%d logo requests, want 3 (none local, none to a file)", requests.Load())
	}
	ids := h.channelIDs(src.ID)
	_, hash := state("a")
	for _, w := range LogoSizes {
		p, err := h.svc.LogoFile(ids["a"], hash, w)
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		cfg, format, err := image.DecodeConfig(f)
		_ = f.Close()
		if err != nil || format != "png" || cfg.Width != min(w, 600) {
			t.Errorf("width %d: %+v %s %v", w, cfg, format, err)
		}
	}
	if _, err := h.svc.LogoFile(ids["a"], "../../etc", 96); err == nil {
		t.Error("a path in the hash was accepted")
	}
}

// A logo is at most 4096 pixels a side and 16 megapixels with 8 bits a channel; larger ones and
// 16-bit images are refused from their header, before they are decoded (review of stage 1a, S3:
// 50 megapixels in 16 bits took about 600 MB). A large logo is scaled from the decoded image
// itself, without a full copy.
func TestLogoBounds(t *testing.T) {
	encode := func(img image.Image) []byte {
		t.Helper()
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	for name, img := range map[string]image.Image{
		"16 bits":     image.NewNRGBA64(image.Rect(0, 0, 10, 10)),
		"16-bit gray": image.NewGray16(image.Rect(0, 0, 10, 10)),
		"wide":        image.NewGray(image.Rect(0, 0, maxLogoSide+1, 2)),
		"megapixels":  image.NewGray(image.Rect(0, 0, 4000, 4001)),
	} {
		if _, err := decodeLogo(encode(img)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	img, err := decodeLogo(encode(image.NewGray(image.Rect(0, 0, maxLogoSide, 3000))))
	if err != nil {
		t.Fatalf("4096 × 3000 in 8 bits: %v", err)
	}
	if got := largestLogo(img, 512).Bounds(); got.Dx() != 512 || got.Dy() != 375 {
		t.Errorf("scaled to %v, want 512 × 375", got)
	}
}
