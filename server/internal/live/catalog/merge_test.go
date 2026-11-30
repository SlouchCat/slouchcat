package catalog

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// mergeRunning counts viewers per channel and per channel and stream (catalog.Running and
// StreamRunning of package live).
type mergeRunning struct {
	mu      sync.Mutex
	channel map[int64]int
	stream  map[[2]int64]int
}

func (f *mergeRunning) SourceViewers(int64) int { return 0 }

func (f *mergeRunning) ChannelViewers(id int64) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.channel[id]
}

func (f *mergeRunning) StreamViewers(ch, st int64) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stream[[2]int64{ch, st}]
}

// twoSources imports source A (five channels with numbers 1 to 5) and source B, whose entries
// match A by EPG id and name (1), EPG id only (2), the stream address only (3), the name only (4)
// and nothing (5). It returns the channel ids by tvg-id per source.
func twoSources(h *harness) (a, b map[string]int64, srcA, srcB model.LiveSource) {
	h.t.Helper()
	srcA = h.createURLSource("A", h.put("/a.m3u", m3u(streamBase, 5, nil)))
	h.runImport(srcA.ID)
	listB := "#EXTM3U\n" +
		"#EXTINF:-1 tvg-id=\"s001.invalid\" group-title=\"B-Gruppe\",Sender 001\n" + streamBase + "/b/1.ts\n" +
		"#EXTINF:-1 tvg-id=\"s002.invalid\" group-title=\"B-Gruppe\",Anders\n" + streamBase + "/b/2.ts\n" +
		"#EXTINF:-1 tvg-id=\"x3.invalid\",Drei\n" + streamBase + "/live/3.ts\n" +
		"#EXTINF:-1 tvg-id=\"x4.invalid\",SENDER  004\n" + streamBase + "/b/4.ts\n" +
		"#EXTINF:-1 tvg-id=\"x5.invalid\",Fünf\n" + streamBase + "/b/5.ts\n"
	srcB = h.createURLSource("B", h.put("/b.m3u", listB))
	h.runImport(srcB.ID)
	return h.channelIDs(srcA.ID), h.channelIDs(srcB.ID), srcA, srcB
}

// TestDuplicateSuggestions is AK-L-057 (a suggestion changes nothing) and part of AK-L-048 (two
// sources with the same channel stay two channels after the import; merged only on command): the
// suggestions name their reasons, the channel with a number stays, «Kein Duplikat» removes a pair
// for good, and entries of one source with the same EPG id are no suggestion.
func TestDuplicateSuggestions(t *testing.T) {
	h := newHarness(t)
	a, b, _, _ := twoSources(h)
	if n := h.count(`SELECT count(*) FROM live_channels WHERE deleted_at IS NULL`); n != 10 {
		t.Fatalf("%d channels after both imports, want 10 (the import never merges)", n)
	}
	before := h.tableHash()
	page, err := h.svc.Duplicates(h.ctx, model.LiveDuplicateQuery{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if h.tableHash() != before {
		t.Fatal("listing suggestions changed the tables")
	}
	type want struct {
		keep, other int64
		reasons     []string
		epg         string
	}
	wants := []want{
		{a["s001.invalid"], b["s001.invalid"], []string{dupEPGID, dupName}, "s001.invalid"},
		{a["s002.invalid"], b["s002.invalid"], []string{dupEPGID}, "s002.invalid"},
		{a["s003.invalid"], b["x3.invalid"], []string{dupStream}, ""},
		{a["s004.invalid"], b["x4.invalid"], []string{dupName}, ""},
	}
	if page.Total != len(wants) || len(page.Items) != len(wants) {
		t.Fatalf("suggestions %+v", page)
	}
	for i, w := range wants {
		d := page.Items[i]
		if d.KeepID != w.keep || len(d.Channels) != 2 || d.Channels[0].ID != w.keep || d.Channels[1].ID != w.other ||
			!slices.Equal(d.Reasons, w.reasons) || d.EPGID != w.epg {
			t.Errorf("suggestion %d: %+v, want %+v", i, d, w)
		}
		if d.Channels[0].Number != i+1 || d.Channels[0].SourceName != "A" || d.Channels[1].SourceName != "B" || d.Channels[1].Number != 0 {
			t.Errorf("suggestion %d channels %+v", i, d.Channels)
		}
	}
	if p, _ := h.svc.Duplicates(h.ctx, model.LiveDuplicateQuery{Offset: 3, Limit: 2}); p.Total != 4 || len(p.Items) != 1 || p.Offset != 3 {
		t.Errorf("paging %+v", p)
	}

	// The channel with the most favourites stays when neither has a number.
	h.exec(`UPDATE live_channels SET number = NULL WHERE id = ?`, a["s002.invalid"])
	pr := h.profile(1)
	h.exec(`INSERT INTO live_favorites (profile_id, channel_id, position, created_at) VALUES (?, ?, 0, 0)`, pr, b["s002.invalid"])
	page, _ = h.svc.Duplicates(h.ctx, model.LiveDuplicateQuery{Limit: 50})
	for _, d := range page.Items {
		if slices.Contains(d.Reasons, dupEPGID) && d.EPGID == "s002.invalid" && (d.KeepID != b["s002.invalid"] || d.Channels[0].Favorites != 1) {
			t.Errorf("keep by favourites: %+v", d)
		}
	}

	// «Kein Duplikat»: the pair is gone, also after another import.
	if err := h.svc.DismissDuplicate(h.ctx, []int64{b["s001.invalid"], a["s001.invalid"]}); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.DismissDuplicate(h.ctx, []int64{a["s001.invalid"], b["s001.invalid"]}); err != nil {
		t.Fatalf("again: %v", err)
	}
	if page, _ = h.svc.Duplicates(h.ctx, model.LiveDuplicateQuery{Limit: 50}); page.Total != 3 {
		t.Errorf("after dismissing: %+v", page)
	}
	if err := h.svc.DismissDuplicate(h.ctx, []int64{a["s001.invalid"], 99999}); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown channel: %v", err)
	}
	var verr *model.ValidationError
	if err := h.svc.DismissDuplicate(h.ctx, []int64{a["s001.invalid"], a["s001.invalid"]}); !errors.As(err, &verr) {
		t.Errorf("one channel twice: %v", err)
	}
	// A tombstone takes its dismissed pairs along (07 10.4).
	if err := h.svc.inTx(h.ctx, func(q *liveq.Queries) error { return h.svc.tombstone(h.ctx, q, b["s001.invalid"], 1) }); err != nil {
		t.Fatal(err)
	}
	if n := h.count(`SELECT count(*) FROM live_duplicate_dismissals`); n != 0 {
		t.Errorf("%d dismissed pairs of a tombstone", n)
	}

	// One source with the same EPG id on two channels is no suggestion (07 7.4 «über Quellen»).
	h2 := newHarness(t)
	one := "#EXTM3U\n#EXTINF:-1 tvg-id=\"same.invalid\",Eins HD\n" + streamBase + "/1.ts\n" +
		"#EXTINF:-1 tvg-id=\"same.invalid\",Zwei SD\n" + streamBase + "/2.ts\n"
	h2.runImport(h2.createURLSource("E", h2.put("/e.m3u", one)).ID)
	if p, err := h2.svc.Duplicates(h2.ctx, model.LiveDuplicateQuery{Limit: 50}); err != nil || p.Total != 0 {
		t.Errorf("one source: %+v %v", p, err)
	}
}

// TestDuplicatesTenThousand: suggestions over 10'000 channels come within the time bound (R-3 of
// the plan of stage 1b), with 2'500 pairs by EPG id and 2'500 by name.
func TestDuplicatesTenThousand(t *testing.T) {
	h := newHarness(t)
	h.exec(`INSERT INTO live_sources (id, kind, name, url_enc, created_at, updated_at) VALUES (1, 'm3u_url', 'A', 'v0:', 0, 0), (2, 'm3u_url', 'B', 'v0:', 0, 0)`)
	tx, err := h.db.Write.BeginTx(h.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 10_000; i++ {
		name := fmt.Sprintf("Kanal %05d", i)
		if i > 5000 && i <= 7500 {
			name = fmt.Sprintf("Kanal %05d", i-5000) // the same name as channel i-5000
		}
		tvg, src := fmt.Sprintf("t%05d.invalid", i), int64(1)
		if i > 7500 {
			tvg, src = fmt.Sprintf("t%05d.invalid", i-5000), 2 // the EPG id of channel i-5000 from source B
		}
		if _, err := tx.ExecContext(h.ctx, `INSERT INTO live_channels (id, name, name_norm, sort_key, created_at, updated_at) VALUES (?, ?, ?, ?, 0, 0)`,
			i, name, nameNorm(name), nameNorm(name)); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(h.ctx, `INSERT INTO live_channel_streams (channel_id, source_id, rank, tvg_id, name_in_source, name_key, url_enc, scheme, state_since, seen_at, created_at, updated_at)
			VALUES (?, ?, 1, ?, ?, '', 'v0:', 'http', 0, 0, 0, 0)`, i, src, tvg, name); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	bound := 2 * time.Second
	if raceEnabled {
		bound = 10 * time.Second
	}
	t0 := time.Now()
	page, err := h.svc.Duplicates(h.ctx, model.LiveDuplicateQuery{Limit: 200})
	if d := time.Since(t0); err != nil || d > bound {
		t.Fatalf("%v after %v (bound %v)", err, d, bound)
	}
	if page.Total != 5000 || len(page.Items) != 200 {
		t.Fatalf("total %d, items %d", page.Total, len(page.Items))
	}
	for _, d := range page.Items[:5] {
		if len(d.Channels) != 2 || d.Channels[1].ID-d.Channels[0].ID != 5000 {
			t.Errorf("suggestion %+v", d)
		}
	}
}

// TestMergeChannels is AK-L-057: the preview changes nothing and names the numbers; after the
// confirmation one channel has both sources in the chosen ranking, the favourite moved, the given
// up channel is a tombstone with merged_into, its receiver is told to end; the merge survives an
// import of both sources (AK-L-048: merged only on command).
func TestMergeChannels(t *testing.T) {
	run := &mergeRunning{channel: map[int64]int{}, stream: map[[2]int64]int{}}
	h := newHarness(t, func(_ *harness, o *Options) { o.Running = run })
	a, b, srcA, srcB := twoSources(h)
	keep, gone := a["s001.invalid"], b["s001.invalid"]
	p1, p2 := h.profile(1), h.profile(2)
	for _, f := range [][2]int64{{p1, keep}, {p1, gone}, {p2, gone}} {
		h.exec(`INSERT INTO live_favorites (profile_id, channel_id, position, created_at) VALUES (?, ?, 0, 0)`, f[0], f[1])
	}
	h.exec(`INSERT INTO live_recent_channels (profile_id, channel_id, watched_at) VALUES (?, ?, 10), (?, ?, 20)`, p1, keep, p1, gone)
	h.exec(`INSERT INTO live_channel_categories (channel_id, category) VALUES (?, 'news')`, gone)
	h.exec(`INSERT INTO live_groups (id, name, position, created_at, updated_at) VALUES (900, 'Eigene', 99, 0, 0)`)
	h.exec(`INSERT INTO live_group_channels (group_id, channel_id, origin) VALUES (900, ?, 'manual')`, gone)
	var ends []ReceiverEnd
	h.svc.OnReceiverEnd(func(e ReceiverEnd) { ends = append(ends, e) })

	streamOf := func(ch int64) int64 {
		var id int64
		_ = h.db.Read.QueryRow(`SELECT id FROM live_channel_streams WHERE channel_id = ? ORDER BY rank LIMIT 1`, ch).Scan(&id)
		return id
	}
	sa, sb := streamOf(keep), streamOf(gone)
	req := model.LiveMergeRequest{KeepID: keep, MergeIDs: []int64{gone}, TakeName: gone, TakeCountryLanguageCategories: gone,
		UnionGroups: true, StreamOrder: []int64{sb, sa}}

	before := h.tableHash()
	run.channel[gone] = 2
	pv, err := h.svc.PreviewMerge(h.ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if h.tableHash() != before {
		t.Fatal("the preview changed the tables")
	}
	if pv.KeepID != keep || pv.FavoritesMoved != 1 || pv.DuplicatesDropped != 2 || pv.RunningViewers != 2 || !slices.Equal(pv.StreamIDs, []int64{sb, sa}) {
		t.Fatalf("preview %+v", pv)
	}

	// Validation (422) and the confirmation of the viewers (409).
	var verr *model.ValidationError
	for name, bad := range map[string]model.LiveMergeRequest{
		"keep among merged": {KeepID: keep, MergeIDs: []int64{keep}},
		"twice":             {KeepID: keep, MergeIDs: []int64{gone, gone}},
		"unknown":           {KeepID: keep, MergeIDs: []int64{99999}},
		"take another":      {KeepID: keep, MergeIDs: []int64{gone}, TakeName: a["s002.invalid"]},
		"ranking":           {KeepID: keep, MergeIDs: []int64{gone}, StreamOrder: []int64{sa}},
	} {
		if _, err := h.svc.MergeChannels(h.ctx, bad, ptr(2)); !errors.As(err, &verr) {
			t.Errorf("%s: %v", name, err)
		}
	}
	var conflict *model.LiveConflictError
	for _, c := range []*int{nil, ptr(1)} {
		if _, err := h.svc.MergeChannels(h.ctx, req, c); !errors.As(err, &conflict) || conflict.Reason != model.LiveConflictConfirmRunning || conflict.Viewers != 2 {
			t.Fatalf("confirm %v: %v", c, err)
		}
	}
	if h.tableHash() != before {
		t.Fatal("a refused merge changed the tables")
	}

	got, err := h.svc.MergeChannels(h.ctx, req, ptr(2))
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != keep || got.Name != "Sender 001" || len(got.Streams) != 2 || got.Streams[0].ID != sb || got.Streams[1].ID != sa ||
		got.Number != 1 || !slices.Equal(got.Categories, []string{"news"}) {
		t.Fatalf("channel after the merge %+v", got)
	}
	for _, l := range []string{"name", "country", "language", "categories", "streams"} {
		if !slices.Contains(got.Locks, l) {
			t.Errorf("lock %s missing: %v", l, got.Locks)
		}
	}
	if h.count(`SELECT count(*) FROM live_channels WHERE id = ? AND deleted_at IS NOT NULL AND merged_into = ?`, gone, keep) != 1 {
		t.Error("the given up channel is no tombstone with merged_into")
	}
	if n := h.count(`SELECT count(*) FROM live_favorites WHERE channel_id = ?`, keep); n != 2 || h.count(`SELECT count(*) FROM live_favorites`) != 2 {
		t.Errorf("favourites: %d on the channel that stays", n)
	}
	if h.count(`SELECT count(*) FROM live_recent_channels WHERE channel_id = ? AND watched_at = 20`, keep) != 1 || h.count(`SELECT count(*) FROM live_recent_channels`) != 1 {
		t.Error("recent: the later time is not kept once")
	}
	if h.count(`SELECT count(*) FROM live_group_channels WHERE group_id = 900 AND channel_id = ? AND origin = 'manual'`, keep) != 1 ||
		h.count(`SELECT count(*) FROM live_group_channels WHERE channel_id = ?`, gone) != 0 {
		t.Error("the groups were not united")
	}
	if !slices.Equal(ends, []ReceiverEnd{{ChannelID: gone}}) {
		t.Errorf("receiver ends %+v", ends)
	}
	// The merged channel is no suggestion of its own: its two entries share the EPG id.
	if page, _ := h.svc.Duplicates(h.ctx, model.LiveDuplicateQuery{Limit: 50}); page.Total != 3 {
		t.Errorf("suggestions after the merge %+v", page)
	}

	// An import of both sources keeps the merge and the favourites (Prüfliste (13)).
	h.runImport(srcA.ID)
	h.runImport(srcB.ID)
	if h.count(`SELECT count(*) FROM live_channel_streams WHERE channel_id = ?`, keep) != 2 ||
		h.count(`SELECT count(*) FROM live_channels WHERE deleted_at IS NULL`) != 9 ||
		h.count(`SELECT count(*) FROM live_favorites WHERE channel_id = ?`, keep) != 2 {
		t.Error("an import undid the merge")
	}
	if c, _ := h.svc.AdminChannel(h.ctx, keep); c.Name != "Sender 001" || c.Streams[0].ID != sb {
		t.Errorf("after the import %+v", c)
	}
	if _, err := h.svc.AdminChannel(h.ctx, gone); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("tombstone: %v", err)
	}
}

// TestMergeNumberLogoGroups: the number and an uploaded logo come from the given up channel, a
// dismissed pair follows the channel that stays, and without unionGroups the groups stay those of
// the channel that stays, locked against the import.
func TestMergeNumberLogoGroups(t *testing.T) {
	h := newHarness(t)
	a, b, _, _ := twoSources(h)
	keep, gone := b["s002.invalid"], a["s002.invalid"] // keep has no number, gone has 2
	if _, err := h.svc.UploadLogo(h.ctx, gone, bytes.NewReader(testPNG(t, 64, 32))); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.DismissDuplicate(h.ctx, []int64{gone, a["s005.invalid"]}); err != nil {
		t.Fatal(err)
	}
	h.exec(`INSERT INTO live_groups (id, name, position, created_at, updated_at) VALUES (900, 'Eigene', 99, 0, 0)`)
	h.exec(`INSERT INTO live_group_channels (group_id, channel_id, origin) VALUES (900, ?, 'manual')`, gone)
	inGroups := h.count(`SELECT count(*) FROM live_group_channels WHERE channel_id = ?`, keep)
	got, err := h.svc.MergeChannels(h.ctx, model.LiveMergeRequest{KeepID: keep, MergeIDs: []int64{gone}, TakeNumber: gone, TakeLogo: gone}, ptr(0))
	if err != nil {
		t.Fatal(err)
	}
	if got.Number != 2 || got.LogoHash == "" || !slices.Contains(got.Locks, "number") || !slices.Contains(got.Locks, "logo") || !slices.Contains(got.Locks, "groups") {
		t.Fatalf("merged %+v", got)
	}
	var mode string
	_ = h.db.Read.QueryRow(`SELECT logo_mode FROM live_channels WHERE id = ?`, keep).Scan(&mode)
	if mode != "upload" {
		t.Errorf("logo mode %q", mode)
	}
	for _, w := range LogoSizes {
		p, _ := h.svc.LogoFile(keep, got.LogoHash, w)
		if _, err := os.Stat(p); err != nil {
			t.Errorf("logo width %d not copied: %v", w, err)
		}
	}
	lo, hi := min(keep, a["s005.invalid"]), max(keep, a["s005.invalid"])
	if h.count(`SELECT count(*) FROM live_duplicate_dismissals WHERE channel_a = ? AND channel_b = ?`, lo, hi) != 1 ||
		h.count(`SELECT count(*) FROM live_duplicate_dismissals WHERE channel_a = ? OR channel_b = ?`, gone, gone) != 0 {
		t.Error("the dismissed pair did not follow")
	}
	if n := h.count(`SELECT count(*) FROM live_group_channels WHERE channel_id = ?`, keep); n != inGroups {
		t.Errorf("groups without union: %d, want %d", n, inGroups)
	}
	if h.count(`SELECT count(*) FROM live_group_channels WHERE channel_id = ?`, gone) != 0 {
		t.Error("the tombstone kept its groups")
	}
}

// TestSplitStream: splitting a source entry off makes two channels again (AK-L-057); the favourite
// stays with the old channel, the only entry cannot be split, and a receiver on the entry needs
// the confirmation of its viewers and is told to end.
func TestSplitStream(t *testing.T) {
	run := &mergeRunning{channel: map[int64]int{}, stream: map[[2]int64]int{}}
	h := newHarness(t, func(_ *harness, o *Options) { o.Running = run })
	a, b, _, _ := twoSources(h)
	keep, gone := a["s001.invalid"], b["s001.invalid"]
	pr := h.profile(1)
	h.exec(`INSERT INTO live_favorites (profile_id, channel_id, position, created_at) VALUES (?, ?, 0, 0)`, pr, gone)
	h.exec(`INSERT INTO live_channel_categories (channel_id, category) VALUES (?, 'sports')`, keep)
	if _, err := h.svc.MergeChannels(h.ctx, model.LiveMergeRequest{KeepID: keep, MergeIDs: []int64{gone}, UnionGroups: true}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	var sa, sb int64
	_ = h.db.Read.QueryRow(`SELECT id FROM live_channel_streams WHERE channel_id = ? ORDER BY rank LIMIT 1`, keep).Scan(&sa)
	_ = h.db.Read.QueryRow(`SELECT id FROM live_channel_streams WHERE channel_id = ? ORDER BY rank DESC LIMIT 1`, keep).Scan(&sb)
	var ends []ReceiverEnd
	h.svc.OnReceiverEnd(func(e ReceiverEnd) { ends = append(ends, e) })

	run.stream[[2]int64{keep, sb}] = 3
	var conflict *model.LiveConflictError
	if _, err := h.svc.SplitStream(h.ctx, keep, sb, nil); !errors.As(err, &conflict) || conflict.Reason != model.LiveConflictConfirmRunning || conflict.Viewers != 3 {
		t.Fatalf("without confirmation: %v", err)
	}
	if _, err := h.svc.SplitStream(h.ctx, keep, 99999, ptr(3)); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown stream: %v", err)
	}
	nc, err := h.svc.SplitStream(h.ctx, keep, sb, ptr(3))
	if err != nil {
		t.Fatal(err)
	}
	if nc.ID == keep || nc.Name != "Sender 001" || len(nc.Streams) != 1 || nc.Streams[0].ID != sb || nc.Number != 0 ||
		!slices.Equal(nc.Categories, []string{"sports"}) || !nc.Enabled {
		t.Fatalf("new channel %+v", nc)
	}
	if old, _ := h.svc.AdminChannel(h.ctx, keep); len(old.Streams) != 1 || old.Streams[0].ID != sa || *old.Favorites != 1 {
		t.Errorf("old channel %+v", old)
	}
	if h.count(`SELECT count(*) FROM live_favorites WHERE channel_id = ?`, nc.ID) != 0 {
		t.Error("a favourite went to the new channel")
	}
	if !slices.Equal(ends, []ReceiverEnd{{ChannelID: keep, StreamID: sb}}) {
		t.Errorf("receiver ends %+v", ends)
	}
	if _, err := h.svc.SplitStream(h.ctx, keep, sa, ptr(0)); !errors.As(err, &conflict) || conflict.Reason != model.LiveConflictLastStream {
		t.Errorf("last stream: %v", err)
	}
	// Without a receiver on the entry no confirmation is needed.
	if _, err := h.svc.SplitStream(h.ctx, nc.ID, sb, nil); !errors.As(err, &conflict) || conflict.Reason != model.LiveConflictLastStream {
		t.Errorf("last stream of the new channel: %v", err)
	}
}

// TestDuplicatesAroundADismissedPair: three channels of one name with A–B marked «Kein Duplikat»
// give A with C and B with C; neither B–C nor A–C is lost (review of stage 1b, finding 2).
func TestDuplicatesAroundADismissedPair(t *testing.T) {
	h := newHarness(t)
	list := "#EXTM3U\n"
	for i := 1; i <= 3; i++ {
		list += fmt.Sprintf("#EXTINF:-1 tvg-id=\"d%d.invalid\" tvg-chno=\"%d\",Gleich\n%s/d/%d.ts\n", i, i, streamBase, i)
	}
	src := h.createURLSource("D", h.put("/d.m3u", list))
	h.runImport(src.ID)
	ids := h.channelIDs(src.ID)
	a, b, c := ids["d1.invalid"], ids["d2.invalid"], ids["d3.invalid"]
	if a == 0 || b == 0 || c == 0 {
		t.Fatalf("channels %v", ids)
	}
	if p, _ := h.svc.Duplicates(h.ctx, model.LiveDuplicateQuery{Limit: 50}); p.Total != 1 || len(p.Items[0].Channels) != 3 {
		t.Fatalf("before dismissing: %+v", p)
	}
	if err := h.svc.DismissDuplicate(h.ctx, []int64{a, b}); err != nil {
		t.Fatal(err)
	}
	p, err := h.svc.Duplicates(h.ctx, model.LiveDuplicateQuery{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	var got [][]int64
	for _, d := range p.Items {
		var one []int64
		for _, ch := range d.Channels {
			one = append(one, ch.ID)
		}
		got = append(got, one)
	}
	if want := [][]int64{{a, c}, {b, c}}; p.Total != 2 || !slices.EqualFunc(got, want, slices.Equal[[]int64]) {
		t.Errorf("suggestions %v, want %v", got, want)
	}
}

// TestSplitLeavesTheOldChannelMissing: splitting the only present entry off leaves the old
// channel with missing entries only, so it is missing in the same write (review of stage 1b,
// finding 3).
func TestSplitLeavesTheOldChannelMissing(t *testing.T) {
	h := newHarness(t)
	a, b, _, _ := twoSources(h)
	keep, gone := a["s001.invalid"], b["s001.invalid"]
	if _, err := h.svc.MergeChannels(h.ctx, model.LiveMergeRequest{KeepID: keep, MergeIDs: []int64{gone}}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	var sa, sb int64
	_ = h.db.Read.QueryRow(`SELECT id FROM live_channel_streams WHERE channel_id = ? ORDER BY rank LIMIT 1`, keep).Scan(&sa)
	_ = h.db.Read.QueryRow(`SELECT id FROM live_channel_streams WHERE channel_id = ? ORDER BY rank DESC LIMIT 1`, keep).Scan(&sb)
	h.exec(`UPDATE live_channel_streams SET missing_since = 5 WHERE id = ?`, sa)
	nc, err := h.svc.SplitStream(h.ctx, keep, sb, ptr(0))
	if err != nil {
		t.Fatal(err)
	}
	if n := h.count(`SELECT count(*) FROM live_channels WHERE id = ? AND missing_since IS NOT NULL`, keep); n != 1 {
		t.Error("the old channel with missing entries only is not missing")
	}
	if n := h.count(`SELECT count(*) FROM live_channels WHERE id = ? AND missing_since IS NULL`, nc.ID); n != 1 {
		t.Error("the new channel with a present entry is missing")
	}
}

// TestDuplicateCountCached: the overview number of suggestions is kept until the next write of
// the catalogue, not computed on every request (review of stage 1b, finding 11).
func TestDuplicateCountCached(t *testing.T) {
	h := newHarness(t)
	a, b, _, _ := twoSources(h)
	if n, err := h.svc.DuplicateCount(h.ctx); err != nil || n != 4 {
		t.Fatalf("count %d %v", n, err)
	}
	// A row behind the back of the catalogue: the cached number stays.
	h.exec(`UPDATE live_channels SET name = 'Sender 005', name_norm = ? WHERE id = ?`, nameNorm("Sender 005"), b["x5.invalid"])
	if n, _ := h.svc.DuplicateCount(h.ctx); n != 4 {
		t.Errorf("computed again without a write: %d", n)
	}
	if p, _ := h.svc.Duplicates(h.ctx, model.LiveDuplicateQuery{Limit: 1}); p.Total != 5 {
		t.Errorf("the list itself is computed per request: %d", p.Total)
	}
	// A write of the catalogue invalidates it.
	if err := h.svc.DismissDuplicate(h.ctx, []int64{a["s001.invalid"], b["s001.invalid"]}); err != nil {
		t.Fatal(err)
	}
	if n, _ := h.svc.DuplicateCount(h.ctx); n != 4 {
		t.Errorf("after a write: %d, want 4 (5 less the dismissed pair)", n)
	}
}

// TestChannelManagementIsLogged: every bulk action, merge, split, change of a group, «Kein
// Duplikat» and logo upload leaves one WARN line with ids and counts only, never a name (security
// review of stage 1b, S4; rule 10).
func TestChannelManagementIsLogged(t *testing.T) {
	var buf bytes.Buffer
	h := newHarness(t, func(_ *harness, o *Options) {
		o.Logger = slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	})
	a, b, _, _ := twoSources(h)
	buf.Reset()
	g := must(h.svc.CreateGroup(h.ctx, model.LiveGroupWrite{Name: ptr("NAME-MARKER"), ChannelIDs: &[]int64{a["s001.invalid"]}}))
	must(h.svc.UpdateGroup(h.ctx, g.ID, model.LiveGroupWrite{Name: ptr("NAME-MARKER 2"), Visible: ptr(false)}))
	var order []int64
	for _, x := range must(h.svc.Groups(h.ctx)) {
		order = append(order, x.ID)
	}
	must(h.svc.SetGroupOrder(h.ctx, order))
	if err := h.svc.DeleteGroup(h.ctx, g.ID); err != nil {
		t.Fatal(err)
	}
	must(h.svc.BulkUpdateChannels(h.ctx, model.LiveBulkRequest{Action: model.LiveBulkSetLanguage, Value: "de", IDs: []int64{a["s002.invalid"]}}))
	if err := h.svc.DismissDuplicate(h.ctx, []int64{a["s004.invalid"], b["x4.invalid"]}); err != nil {
		t.Fatal(err)
	}
	must(h.svc.MergeChannels(h.ctx, model.LiveMergeRequest{KeepID: a["s001.invalid"], MergeIDs: []int64{b["s001.invalid"]}}, ptr(0)))
	var sb int64
	_ = h.db.Read.QueryRow(`SELECT id FROM live_channel_streams WHERE channel_id = ? ORDER BY rank DESC LIMIT 1`, a["s001.invalid"]).Scan(&sb)
	must(h.svc.SplitStream(h.ctx, a["s001.invalid"], sb, ptr(0)))
	must(h.svc.UploadLogo(h.ctx, a["s003.invalid"], bytes.NewReader(testPNG(t, 20, 20))))
	out := buf.String()
	for _, msg := range []string{"live group created", "live group changed", "live groups ordered", "live group deleted",
		"live channels changed in bulk", "live duplicate dismissed", "live channels merged", "live stream split off", "live logo uploaded"} {
		if strings.Count(out, `"msg":"`+msg+`"`) != 1 {
			t.Errorf("not one line %q:\n%s", msg, out)
		}
	}
	if strings.Contains(out, "NAME-MARKER") || strings.Contains(out, "Sender 0") {
		t.Errorf("a name in the log:\n%s", out)
	}
}

// Open question (b) of the review of live TV stage 2: the open reminders of a channel given up go
// to the channel that stays (the reconcile run after the merge checks them there); one whose
// profile has the same reminder on that channel is dropped; sent ones stay where they were.
func TestMergeMovesReminders(t *testing.T) {
	h := newHarness(t)
	a, b, _, _ := twoSources(h)
	keep, gone := a["s001.invalid"], b["s001.invalid"]
	p1, p2 := h.profile(1), h.profile(2)
	var told []int64
	h.svc.OnEPGMapping(func(_ context.Context, id int64) { told = append(told, id) })
	rem := func(id string, profile, channel int64, start int64, state string) {
		h.exec(`INSERT INTO live_reminders (id, profile_id, account_id, remind_at, state, channel_id, prog_start_utc, prog_title,
			prog_title_norm, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, 'Sendung', 'sendung', 1, 1)`,
			id, profile, profile, start-300_000, state, channel, start)
	}
	rem("01KREM0000000000000000MOVE", p1, gone, 10_000_000, "planned")
	rem("01KREM0000000000000000TWIN", p2, gone, 20_000_000, "planned")
	rem("01KREM0000000000000000KEPT", p2, keep, 20_000_000, "planned")
	rem("01KREM0000000000000000SENT", p1, gone, 5_000_000, "sent")
	if _, err := h.svc.MergeChannels(h.ctx, model.LiveMergeRequest{KeepID: keep, MergeIDs: []int64{gone}}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		"01KREM0000000000000000MOVE": fmt.Sprintf("%d|planned", keep), "01KREM0000000000000000TWIN": fmt.Sprintf("%d|dropped", gone),
		"01KREM0000000000000000KEPT": fmt.Sprintf("%d|planned", keep), "01KREM0000000000000000SENT": fmt.Sprintf("%d|sent", gone),
	} {
		var got string
		if err := h.db.Read.QueryRow(`SELECT channel_id || '|' || state FROM live_reminders WHERE id = ?`, id).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %s (%v), want %s", id, got, err, want)
		}
	}
	if len(told) != 1 {
		t.Errorf("the merge told the mapping %d times", len(told))
	}
}
