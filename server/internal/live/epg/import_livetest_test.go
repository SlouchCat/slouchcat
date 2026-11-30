//go:build livetest

package epg

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/epg/xmltv"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The import against the simulator (cmd/livesim, tag livetest): the XMLTV corpora of package
// livetest, served raw and packed with ETag and 304, cut in the middle, hostile.

func impSim(t testing.TB) *livetest.Sim {
	t.Helper()
	sim, err := livetest.Start(livetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sim.Close)
	return sim
}

// impSmallMapped is a url source of the guide at path with the five channels of GuideSmall mapped.
func (h *impHarness) impSmallMapped(sim *livetest.Sim, path string) int64 {
	h.t.Helper()
	id := h.urlSource("Simulator "+path, sim.URL(path))
	for c := 1; c <= livetest.SmallChannels; c++ {
		h.channel(fmt.Sprintf("Testsender %03d", c), id, fmt.Sprintf("testsender-%03d.livetest", c))
	}
	return id
}

// TestImpSimPackings (AK-L-104 with the import): the small guide raw, gzip, zip and bzip2 gives the
// same programme data; the second fetch is a 304.
func TestImpSimPackings(t *testing.T) {
	sim := impSim(t)
	sim.SetGuide("klein", livetest.GuideConfig{Guide: livetest.GuideSmall, Base: impNow.Truncate(24 * time.Hour)})
	var want string
	for _, ext := range []string{".xml", ".xml.gz", ".zip", ".xml.bz2"} {
		h := newImpHarness(t)
		id := h.impSmallMapped(sim, "/epg/klein"+ext)
		h.importNow(id, payload{Trigger: triggerManual})
		r := h.lastRun(id)
		if r.Outcome != outcomeOK || *r.ProgrammesKept == 0 {
			t.Fatalf("%s: %+v", ext, r)
		}
		got := h.programmeHash()
		if want == "" {
			want = got
		} else if got != want {
			t.Errorf("%s: other programmes than raw", ext)
		}
		h.advance(time.Minute)
		h.importNow(id, payload{Trigger: triggerManual})
		if r := h.lastRun(id); r.Outcome != outcomeUnchanged {
			t.Errorf("%s again: %+v", ext, r)
		}
		reqs := sim.Requests("/epg/klein" + ext)
		if len(reqs) < 2 || reqs[len(reqs)-1].Header.Get("Accept-Encoding") != "identity" || reqs[len(reqs)-1].Header.Get("If-None-Match") == "" &&
			reqs[len(reqs)-1].Header.Get("If-Modified-Since") == "" {
			t.Errorf("%s: requests %d", ext, len(reqs))
		}
	}
}

// TestImpSimFaults (AK-L-023, AK-L-104, AK-L-257, 09 3.6): broken and hostile guides, a cut
// connection and an error status end the run failed with their codes; the programme data stay.
func TestImpSimFaults(t *testing.T) {
	sim := impSim(t)
	base := impNow.Truncate(24 * time.Hour)
	sim.SetGuide("quelle", livetest.GuideConfig{Guide: livetest.GuideSmall, Base: base})
	h := newImpHarness(t)
	id := h.impSmallMapped(sim, "/epg/quelle.xml")
	h.importNow(id, payload{Trigger: triggerManual})
	hash := h.programmeHash()
	for _, c := range []struct {
		cfg  livetest.GuideConfig
		code string
	}{
		{livetest.GuideConfig{Guide: livetest.GuideTruncated, Base: base}, xmltv.CodeTruncated},
		{livetest.GuideConfig{Guide: livetest.GuideSmall, Base: base.Add(time.Hour), Cut: 4000}, ""}, // a new version cut mid-read: a fetch error
		{livetest.GuideConfig{Guide: livetest.GuideSmall, Base: base, Status: 503}, "http_status"},
		{livetest.GuideConfig{Guide: livetest.GuideEmpty, Base: base}, ""},
		{livetest.GuideConfig{Guide: livetest.GuideCharsetUnknown, Base: base}, xmltv.CodeCharsetUnknown},
		{livetest.GuideConfig{Guide: livetest.GuideGzipBomb, Base: base}, xmltv.CodeRatio},
		{livetest.GuideConfig{Guide: livetest.GuideZipTwo, Base: base}, xmltv.CodeZipEntries},
		{livetest.GuideConfig{Guide: livetest.GuideDoublePacked, Base: base}, xmltv.CodeNestedCompression},
		{livetest.GuideConfig{Guide: livetest.GuideXZ, Base: base}, xmltv.CodeFormatUnsupported},
		{livetest.GuideConfig{Guide: livetest.GuideDeep, Base: base}, xmltv.CodeTooDeep},
		{livetest.GuideConfig{Guide: livetest.GuideXXE, Base: base}, ""},
	} {
		h.advance(time.Minute)
		sim.SetGuide("quelle", c.cfg)
		h.importNow(id, payload{Trigger: triggerManual})
		r := h.lastRun(id)
		switch {
		case c.cfg.Guide == livetest.GuideXXE || c.cfg.Guide == livetest.GuideEmpty:
			// Read without the entity, or nothing for the mapped channels: never ok with
			// changed programmes.
			if r.Outcome == outcomeOK && h.programmeHash() != hash {
				t.Errorf("%s: %+v", c.cfg.Guide, r)
			}
		case c.code == "":
			if r.Outcome != outcomeFailed || r.Error == "" {
				t.Errorf("%s cut: %+v", c.cfg.Guide, r)
			}
		case r.Outcome != outcomeFailed || r.Error != c.code:
			t.Errorf("%s: %s %s, want %s", c.cfg.Guide, r.Outcome, r.Error, c.code)
		}
		if h.programmeHash() != hash {
			t.Errorf("%s: the programme data changed", c.cfg.Guide)
			hash = h.programmeHash()
		}
	}
	if _, err := os.Stat(h.svc.sourceFile(id) + ".part"); err == nil {
		t.Error("a part file is left")
	}
}

// TestImpSimShrunkOnCommand (09 3.6, «Schrumpfen auf Befehl»): the small guide, then the shrunk
// one: held with before and after; accepted it replaces the programmes.
func TestImpSimShrunkOnCommand(t *testing.T) {
	sim := impSim(t)
	base := impNow.Truncate(24 * time.Hour)
	sim.SetGuide("quelle", livetest.GuideConfig{Guide: livetest.GuideSmall, Base: base})
	h := newImpHarness(t)
	id := h.impSmallMapped(sim, "/epg/quelle.xml.gz")
	h.importNow(id, payload{Trigger: triggerManual})
	before := h.epgCount(`SELECT count(*) FROM epg_programmes`)
	sim.SetGuide("quelle", livetest.GuideConfig{Guide: livetest.GuideShrunk, Base: base})
	h.advance(time.Minute)
	h.importNow(id, payload{Trigger: triggerManual})
	r := h.lastRun(id)
	if r.Outcome != outcomeHeld || r.Held.Kind != heldShrunk || h.epgCount(`SELECT count(*) FROM epg_programmes`) != before {
		t.Fatalf("held %+v %+v", r, r.Held)
	}
	if _, err := h.svc.AcceptHeldEPGImport(h.ctx, id); err != nil {
		t.Fatal(err)
	}
	h.importNow(id, payload{Trigger: triggerApplyHeld, Force: true})
	if r := h.lastRun(id); r.Outcome != outcomeOK || h.epgCount(`SELECT count(*) FROM epg_programmes`) >= before {
		t.Errorf("accepted %+v", r)
	}
}

// TestImpSimZones (AK-L-108 with the import, R-4): times without offset in Europe/Zurich across
// both clock changes of 2026 are stored in UTC milliseconds; the gap and the doubled hour are
// marked and counted.
func TestImpSimZones(t *testing.T) {
	sim := impSim(t)
	sim.SetGuide("zonen", livetest.GuideConfig{Guide: livetest.GuideZones})
	for _, c := range []struct {
		now     time.Time
		channel string
		title   string
		start   time.Time
		counter string
	}{
		{time.Date(2026, 3, 29, 0, 0, 0, 0, time.UTC), "march.livetest", "Danach", time.Date(2026, 3, 29, 1, 30, 0, 0, time.UTC), "time_derived"},
		{time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC), "october.livetest", "Vier", time.Date(2026, 10, 25, 2, 0, 0, 0, time.UTC), "time_ambiguous"},
		{time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), "local.livetest", "Mittag", time.Date(2026, 12, 1, 11, 0, 0, 0, time.UTC), ""},
		{time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), "midnight.livetest", "Mitternacht", time.Date(2026, 12, 2, 0, 30, 0, 0, time.UTC), ""},
	} {
		h := newImpHarness(t, func(h *impHarness) { h.now = c.now })
		src, err := h.svc.CreateEPGSource(h.ctx, model.LiveEPGSourceWrite{Kind: impPtr(kindURL), Name: impPtr("Zonen"),
			URL: impPtr(sim.URL("/epg/zonen.xml")), NaiveTZ: impPtr("Europe/Zurich")})
		if err != nil {
			t.Fatal(err)
		}
		h.channel("Z", src.ID, c.channel)
		h.importNow(src.ID, payload{Trigger: triggerManual})
		r := h.lastRun(src.ID)
		if r.Outcome != outcomeOK {
			t.Fatalf("%s: %+v", c.channel, r)
		}
		var start int64
		if err := h.svc.epg.Read.QueryRowContext(h.ctx, `SELECT p.start_utc FROM epg_programmes p JOIN epg_titles t ON t.id = p.title_id
			WHERE t.text = ?`, c.title).Scan(&start); err != nil {
			t.Fatalf("%s: %v", c.title, err)
		}
		if !time.UnixMilli(start).Equal(c.start) {
			t.Errorf("%s: %v, want %v", c.title, time.UnixMilli(start).UTC(), c.start)
		}
		if c.counter != "" && r.Counters[c.counter] == 0 {
			t.Errorf("%s: counter %s missing in %+v", c.channel, c.counter, r.Counters)
		}
	}
}

// TestImpSimXtream (09 2.1): an xtream source fetches xmltv.php of its input source with its
// credentials; the answer never shows them.
func TestImpSimXtream(t *testing.T) {
	sim := impSim(t)
	l, err := livetest.ParseLoop("q-a", livetest.Synthetic(livetest.SynthOptions{}))
	if err != nil {
		t.Fatal(err)
	}
	if err := sim.AddChannel(livetest.Channel{Name: "q-a", Loop: l}); err != nil {
		t.Fatal(err)
	}
	sim.SetGuide(livetest.XtreamGuide, livetest.GuideConfig{Base: impNow.Truncate(24 * time.Hour)})
	h := newImpHarness(t)
	panel, err := h.cat.CreateSource(h.ctx, model.LiveSourceWrite{Kind: impPtr("xtream"), Name: impPtr("Panel"), URL: impPtr(sim.URL("")),
		Username: impPtr(livetest.XtreamUser), Password: impPtr(livetest.XtreamPass)})
	if err != nil {
		t.Fatal(err)
	}
	src, err := h.svc.CreateEPGSource(h.ctx, model.LiveEPGSourceWrite{Kind: impPtr(kindXtream), Name: impPtr("Panel-EPG"), InputSourceID: &panel.ID})
	if err != nil {
		t.Fatal(err)
	}
	if src.InputSourceName != "Panel" || src.Site == "" || impJSON(t, src) != impJSON(t, h.source(src.ID)) {
		t.Errorf("xtream source %+v", src)
	}
	h.channel("A", src.ID, "q-a.livetest")
	h.importNow(src.ID, payload{Trigger: triggerManual})
	if r := h.lastRun(src.ID); r.Outcome != outcomeOK || *r.ProgrammesKept == 0 {
		t.Fatalf("xtream %+v", r)
	}
	if reqs := sim.Requests("/xmltv.php"); len(reqs) == 0 || !strings.Contains(reqs[0].Query, "username="+livetest.XtreamUser) {
		t.Errorf("xmltv.php requests %+v", reqs)
	}
	for _, s := range []string{livetest.XtreamUser, livetest.XtreamPass} {
		list, _ := h.svc.EPGSources(h.ctx)
		if strings.Contains(impJSON(t, list), s) {
			t.Errorf("the answer shows %q", s)
		}
	}
	test, err := h.svc.TestEPGSource(h.ctx, src.ID, model.LiveEPGSourceWrite{})
	if err != nil || test.Result != "ok" || test.Channels == 0 {
		t.Errorf("test of the xtream source %+v %v", test, err)
	}
}

// BenchmarkImpLarge10000x7 measures an import of 10'000 mapped channels over 7 days (about 4.8
// million programmes in the guide «gross» of the simulator) with the pause of 10 ms between two
// transactions as built; the number goes into the report, it is no gate (09 M-1, Not covered).
func BenchmarkImpLarge10000x7(b *testing.B) {
	sim := impSim(b)
	base := time.Now().UTC().Truncate(24 * time.Hour)
	sim.SetGuide("gross", livetest.GuideConfig{Guide: livetest.GuideLarge, Base: base, Channels: 10_000, Days: 7})
	for range b.N {
		b.StopTimer()
		h := newImpHarness(b, func(h *impHarness) {
			h.now = base.Add(time.Minute)
			h.options = func(o *Options) { o.Pause = 0 }
		})
		h.svc.o.Pause = 10 * time.Millisecond
		id := h.urlSource("Gross", sim.URL("/epg/gross.xml.gz"))
		tx, err := h.db.Write.BeginTx(h.ctx, nil)
		if err != nil {
			b.Fatal(err)
		}
		for c := 1; c <= 10_000; c++ {
			res, err := tx.ExecContext(h.ctx, `INSERT INTO live_channels (name, name_norm, sort_key, enabled, created_at, updated_at) VALUES (?, ?, ?, 1, 1, 1)`,
				fmt.Sprintf("G%05d", c), fmt.Sprintf("g%05d", c), fmt.Sprintf("g%05d", c))
			if err != nil {
				b.Fatal(err)
			}
			ch, _ := res.LastInsertId()
			if _, err := tx.ExecContext(h.ctx, `INSERT INTO live_channel_epg (channel_id, mode, reason, source_id, xmltv_id, updated_at) VALUES (?, 'auto', 'tvg_id', ?, ?, 1)`,
				ch, id, fmt.Sprintf("gross-%05d.livetest", c)); err != nil {
				b.Fatal(err)
			}
		}
		if err := tx.Commit(); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		start := time.Now()
		h.importNow(id, payload{Trigger: triggerManual})
		b.StopTimer()
		r := h.lastRun(id)
		if r.Outcome != outcomeOK {
			b.Fatalf("large %+v", r)
		}
		b.ReportMetric(float64(*r.ProgrammesKept), "programmes")
		b.ReportMetric(time.Since(start).Seconds(), "s/import")
		fi, _ := os.Stat(h.svc.epgPath)
		b.ReportMetric(float64(fi.Size())/(1<<20), "MiB-epg.db")
	}
}
