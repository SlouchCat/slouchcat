package live

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The reach of the programme guide (decision E-M24 of 21 December 2026, concept 32 section 14.10):
// a window may start up to 7 days ahead, and the answer names how far the programme data of the
// channels the profile sees reaches (dataUntil).

// TestGuideWindowReachesSevenDays: from may lie 168 hours ahead; a minute more is refused like hours
// outside 1 to 24. There is no limit back: a client keeps from at the time its guide was opened and
// reads the window again hours later.
func TestGuideWindowReachesSevenDays(t *testing.T) {
	e := newEnv(t, false)
	e.seedViewer()
	e.insertChannels(model.LiveSourceList, 0, 1, 1)
	now := time.Date(2026, 12, 21, 18, 7, 0, 0, time.UTC)
	e.s.now = func() time.Time { return now }
	viewer := viewerSession(1, 1, 10)
	for _, c := range []struct {
		from time.Time
		ok   bool
	}{
		{now.Add(-4 * time.Hour), true},
		{now.Add(-30 * 24 * time.Hour), true},
		{now.Add(48 * time.Hour), true},
		{now.Add(48*time.Hour + time.Minute), true},
		{now.Add(guideMaxAhead), true},
		{now.Add(guideMaxAhead + time.Minute), false},
	} {
		_, err := e.s.GuideAnswer(t.Context(), nil, viewer, model.LiveGuideWindow{From: c.from, Hours: guideMaxHours})
		if c.ok && err != nil {
			t.Errorf("from %s: %v, want the guide", c.from.Sub(now), err)
		}
		if !c.ok && !hasField(err, "from", "invalid_value") {
			t.Errorf("from %s: %v, want from invalid_value", c.from.Sub(now), err)
		}
	}
	if guideMaxAhead != 168*time.Hour {
		t.Fatalf("window %s ahead; want 7 days", guideMaxAhead)
	}
}

// TestGuideDataUntil: dataUntil is the start of the latest programme of the channels the profile
// sees from the place of the request, at most now plus 7 days, the same in every window; absent
// without a programme ahead. A channel «Nur im Heimnetz» counts only at home, a disabled channel
// never.
func TestGuideDataUntil(t *testing.T) {
	e := newEnv(t, false)
	e.seedViewer()
	open := e.insertChannels(model.LiveSourceList, 0, 1, 1)[0]
	home := e.insertChannels(model.LiveSourceList, 0, 1, 5)[0]
	off := e.insertChannels(model.LiveSourceList, 0, 1, 9)[0]
	now := time.Date(2026, 12, 21, 18, 7, 0, 0, time.UTC)
	e.s.now = func() time.Time { return now }
	if _, err := e.db.Write.Exec(`UPDATE live_sources SET only_home = 1 WHERE id = (SELECT source_id FROM live_channels WHERE id = ?)`, home); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Write.Exec(`UPDATE live_channels SET enabled = 0 WHERE id = ?`, off); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{open, home, off} {
		for _, q := range []string{
			`INSERT INTO live_epg_channels (source_id, epg_channel_id, names) SELECT source_id, 'c' || id, '[]' FROM live_channels WHERE id = ?`,
			`UPDATE live_channels SET epg_source_id = source_id, epg_channel_id = 'c' || id, epg_mode = 'id' WHERE id = ?`,
		} {
			if _, err := e.db.Write.Exec(q, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := e.s.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	programme := func(channel int64, start time.Time) {
		t.Helper()
		if _, err := e.db.Write.Exec(`INSERT INTO live_programmes (source_id, epg_channel_id, start_ms, stop_ms, title)
			SELECT source_id, 'c' || id, ?, ?, 'Sendung' FROM live_channels WHERE id = ?`,
			start.UnixMilli(), start.Add(time.Hour).UnixMilli(), channel); err != nil {
			t.Fatal(err)
		}
		e.s.refreshNowNext(t.Context()) // as after every load of programme data
	}
	viewer := viewerSession(1, 1, 10)
	req := func(remote string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/live/guide", nil)
		r.RemoteAddr = remote
		return r
	}
	atHome, away := req("192.168.1.20:5000"), req("203.0.113.9:5000")
	until := func(r *http.Request, w model.LiveGuideWindow) time.Time {
		t.Helper()
		g, err := e.s.GuideAnswer(t.Context(), r, viewer, w)
		if err != nil {
			t.Fatal(err)
		}
		return g.DataUntil
	}
	check := func(what string, wantHome, wantAway time.Time) {
		t.Helper()
		for _, w := range []model.LiveGuideWindow{{}, {From: now.Add(3 * 24 * time.Hour), Hours: 6}, {From: now.Add(-time.Hour), Hours: 1}} {
			if got := until(atHome, w); !got.Equal(wantHome) {
				t.Errorf("%s, at home, window %+v: dataUntil %v, want %v", what, w, got, wantHome)
			}
			if got := until(away, w); !got.Equal(wantAway) {
				t.Errorf("%s, away, window %+v: dataUntil %v, want %v", what, w, got, wantAway)
			}
		}
	}
	check("without programme data", time.Time{}, time.Time{})
	programme(open, now.Add(-30*time.Minute)) // it runs: nothing ahead
	check("only a running programme", time.Time{}, time.Time{})
	programme(open, now.Add(2*24*time.Hour))
	programme(off, now.Add(6*24*time.Hour)) // disabled: nobody sees it
	check("open channel", now.Add(2*24*time.Hour), now.Add(2*24*time.Hour))
	programme(home, now.Add(5*24*time.Hour))
	check("channel «Nur im Heimnetz»", now.Add(5*24*time.Hour), now.Add(2*24*time.Hour))
	programme(home, now.Add(9*24*time.Hour))
	check("beyond 7 days", now.Add(guideMaxAhead), now.Add(2*24*time.Hour))
	if got := until(atHome, model.LiveGuideWindow{}); got.Location() != time.UTC {
		t.Errorf("dataUntil in %v, want UTC", got.Location())
	}
}

// TestGuideDataUntilQueryUsesTheKey: the latest start per channel is read with the primary key of
// the programmes, one search per mapped channel; no table of programmes is scanned. It runs with
// the table in memory (after a load and every 30 minutes), never per guide request.
func TestGuideDataUntilQueryUsesTheKey(t *testing.T) {
	e := newEnv(t, false)
	raw, err := os.ReadFile(filepath.Join("..", "..", "queries", "live", "guide.sql"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)-- name: ListLiveChannelLastStarts :many\n(.*?);`).FindSubmatch(raw)
	if m == nil {
		t.Fatal("no query ListLiveChannelLastStarts in guide.sql")
	}
	var lines []string
	for _, line := range strings.Split(string(m[1]), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "--") {
			lines = append(lines, line)
		}
	}
	rows, err := e.db.Read.QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+strings.Join(lines, "\n"))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	t.Logf("plan: %v", plan)
	if !slices.Contains(plan, "SEARCH p USING PRIMARY KEY (source_id=? AND epg_channel_id=?)") {
		t.Errorf("plan %v does not search the programmes by their key", plan)
	}
	for _, d := range plan {
		if strings.HasPrefix(d, "SCAN p") {
			t.Errorf("plan scans the programmes: %q", d)
		}
	}
}
