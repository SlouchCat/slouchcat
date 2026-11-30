package epg

import (
	"fmt"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/epg/xmltv"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The grid of 500 channels over 24 hours (09 8.1, M-4 is not a gate: the time is reported, not
// held to a number). guideLargeHarness fills 500 mapped channels with a programme every 30
// minutes over 26 hours (26'000 programmes).

const (
	guidePerfChannels = 500
	guidePerfSlot     = 30 * time.Minute
)

func guideLargeHarness(tb testing.TB) *guideHarness {
	tb.Helper()
	h := newGuideHarness(tb, guideNow)
	ctx, w, ew := h.ctx, h.db.Write, h.epgDB.Write
	tx, err := w.BeginTx(ctx, nil)
	if err != nil {
		tb.Fatal(err)
	}
	etx, err := ew.BeginTx(ctx, nil)
	if err != nil {
		tb.Fatal(err)
	}
	titles := map[string]int64{}
	for i := range 200 {
		text := fmt.Sprintf("Sendung %03d", i)
		res, err := etx.ExecContext(ctx, `INSERT INTO epg_titles (kind, text, text_norm) VALUES ('title', ?, ?)`, text, xmltv.NormTitle(text))
		if err != nil {
			tb.Fatal(err)
		}
		titles[text], _ = res.LastInsertId()
	}
	from := guideNow.Truncate(time.Hour).Add(-time.Hour)
	for i := range guidePerfChannels - 4 {
		name := fmt.Sprintf("Kanal %03d", i)
		res, err := tx.ExecContext(ctx, `INSERT INTO live_channels (name, name_norm, sort_key, number, created_at, updated_at) VALUES (?, lower(?), lower(?), ?, 1, 1)`,
			name, name, name, 100+i)
		if err != nil {
			tb.Fatal(err)
		}
		ch, _ := res.LastInsertId()
		xid := fmt.Sprintf("k%03d.invalid", i)
		if _, err := tx.ExecContext(ctx, `INSERT INTO live_channel_epg (channel_id, mode, reason, source_id, xmltv_id, updated_at) VALUES (?, 'auto', 'tvg_id', ?, ?, 1)`,
			ch, h.source, xid); err != nil {
			tb.Fatal(err)
		}
		res, err = etx.ExecContext(ctx, `INSERT INTO epg_channels (source_id, xmltv_id, display_names, name_norm, last_seen_at) VALUES (?, ?, '[]', ?, 1)`,
			h.source, xid, xid)
		if err != nil {
			tb.Fatal(err)
		}
		epgID, _ := res.LastInsertId()
		for j := range 52 {
			s := from.Add(time.Duration(j) * guidePerfSlot)
			text := fmt.Sprintf("Sendung %03d", (i+j)%200)
			if _, err := etx.ExecContext(ctx, `INSERT INTO epg_programmes (epg_channel_id, start_utc, stop_utc, title_id, title_norm, description, categories)
				VALUES (?, ?, ?, ?, ?, 'Eine erfundene Beschreibung mit etwas Text, wie ihn eine Quelle liefert.', 'Info')`,
				epgID, s.UnixMilli(), s.Add(guidePerfSlot).UnixMilli(), titles[text], xmltv.NormTitle(text)); err != nil {
				tb.Fatal(err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		tb.Fatal(err)
	}
	if err := etx.Commit(); err != nil {
		tb.Fatal(err)
	}
	return h
}

// guideGrid24h reads the whole grid: every page of 100 channels in four windows of 6 hours.
func guideGrid24h(tb testing.TB, h *guideHarness) int {
	tb.Helper()
	from := guideNow.Truncate(time.Hour)
	n := 0
	for w := range 4 {
		f := from.Add(time.Duration(w) * 6 * time.Hour)
		for off := 0; off < guidePerfChannels; off += 100 {
			g, err := h.g.Guide(h.ctx, h.adult, model.LiveGuideQuery{From: f, To: f.Add(6 * time.Hour), Offset: off, Limit: 100})
			if err != nil {
				tb.Fatal(err)
			}
			for _, r := range g.Rows {
				n += len(r.Programmes)
			}
		}
	}
	return n
}

func TestGuideGrid500Channels24Hours(t *testing.T) {
	t.Parallel()
	h := guideLargeHarness(t)
	start := time.Now()
	n := guideGrid24h(t, h)
	grid := time.Since(start)
	start = time.Now()
	g, err := h.g.Guide(h.ctx, h.adult, model.LiveGuideQuery{From: guideNow.Truncate(time.Hour), To: guideNow.Truncate(time.Hour).Add(3 * time.Hour), Limit: 50})
	page := time.Since(start)
	if err != nil || len(g.Rows) != 50 {
		t.Fatal(err)
	}
	start = time.Now()
	list, err := h.viewer.ListChannels(h.ctx, h.adult, model.LiveChannelQuery{Now: true, Limit: 200})
	nowNext := time.Since(start)
	if err != nil || list.Items[10].Now == nil {
		t.Fatal(err)
	}
	start = time.Now()
	home, err := h.viewer.Home(h.ctx, h.adult)
	homeTime := time.Since(start)
	if err != nil || len(home.Now) != 24 {
		t.Fatal(err)
	}
	// 496 channels with data × 4 windows × (12 programmes + one reaching into the window).
	if want := 496 * 4 * 13; n < 496*48 || n > want {
		t.Errorf("grid programmes = %d", n)
	}
	t.Logf("grid of 500 channels x 24 h (20 pages of 100 x 6 h, %d programmes): %v; one page 50 x 3 h: %v; listLiveChannels now=true 200: %v; start page: %v",
		n, grid, page, nowNext, homeTime)
}

func BenchmarkGuidePage100Channels6Hours(b *testing.B) {
	h := guideLargeHarness(b)
	from := guideNow.Truncate(time.Hour)
	b.ResetTimer()
	for range b.N {
		if _, err := h.g.Guide(h.ctx, h.adult, model.LiveGuideQuery{From: from, To: from.Add(6 * time.Hour), Limit: 100}); err != nil {
			b.Fatal(err)
		}
	}
}
