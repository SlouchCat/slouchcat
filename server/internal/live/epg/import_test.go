package epg

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/epg/xmltv"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/epgq"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

func impFieldCodes(err error) map[string]string {
	var verr *model.ValidationError
	out := map[string]string{}
	if errors.As(err, &verr) {
		for _, f := range verr.Fields {
			out[f.Field] = f.Code
		}
	}
	return out
}

// TestImpSourceRules: the checks of a write (contract LiveEpgSourceWrite, 09 2.4, 2.5) and an
// answer without the address (T-28).
func TestImpSourceRules(t *testing.T) {
	h := newImpHarness(t)
	cases := []struct {
		name  string
		w     model.LiveEPGSourceWrite
		field string
		code  string
	}{
		{"no kind", model.LiveEPGSourceWrite{Name: impPtr("A")}, "kind", "required"},
		{"no address", model.LiveEPGSourceWrite{Kind: impPtr(kindURL), Name: impPtr("A")}, "url", "required"},
		{"ftp", model.LiveEPGSourceWrite{Kind: impPtr(kindURL), Name: impPtr("A"), URL: impPtr("ftp://guide.invalid/a.xml")}, "url", "unsupported_scheme"},
		{"interval too short", model.LiveEPGSourceWrite{Kind: impPtr(kindURL), Name: impPtr("A"), URL: impPtr("https://guide.invalid/a.xml"), EveryMinutes: impPtr(30)}, "everyMinutes", "invalid"},
		{"interval too long", model.LiveEPGSourceWrite{Kind: impPtr(kindURL), Name: impPtr("A"), URL: impPtr("https://guide.invalid/a.xml"), EveryMinutes: impPtr(10081)}, "everyMinutes", "invalid"},
		{"zone", model.LiveEPGSourceWrite{Kind: impPtr(kindURL), Name: impPtr("A"), URL: impPtr("https://guide.invalid/a.xml"), NaiveTZ: impPtr("Mars/Olympus")}, "naiveTimeZone", "invalid"},
		{"zone Local", model.LiveEPGSourceWrite{Kind: impPtr(kindURL), Name: impPtr("A"), URL: impPtr("https://guide.invalid/a.xml"), NaiveTZ: impPtr("Local")}, "naiveTimeZone", "invalid"},
		{"shift", model.LiveEPGSourceWrite{Kind: impPtr(kindURL), Name: impPtr("A"), URL: impPtr("https://guide.invalid/a.xml"), ShiftMinutes: impPtr(721)}, "shiftMinutes", "invalid"},
		{"file without upload", model.LiveEPGSourceWrite{Kind: impPtr(kindFile), Name: impPtr("A")}, "uploadId", "required"},
		{"file with interval", model.LiveEPGSourceWrite{Kind: impPtr(kindFile), Name: impPtr("A"), UploadID: impPtr(strings.Repeat("a", 32)), EveryMinutes: impPtr(60)}, "everyMinutes", "invalid"},
		{"xtream unknown", model.LiveEPGSourceWrite{Kind: impPtr(kindXtream), Name: impPtr("A"), InputSourceID: impPtr(int64(99))}, "inputSourceId", "not_found"},
		{"address on a file", model.LiveEPGSourceWrite{Kind: impPtr(kindFile), Name: impPtr("A"), URL: impPtr("https://guide.invalid/a.xml")}, "url", "invalid"},
		{"offer without list", model.LiveEPGSourceWrite{Kind: impPtr(kindURL), Name: impPtr("A"), OfferSourceID: impPtr(int64(1))}, "offerSourceId", "not_found"},
	}
	for _, c := range cases {
		_, err := h.svc.CreateEPGSource(h.ctx, c.w)
		if got := impFieldCodes(err)[c.field]; got != c.code {
			t.Errorf("%s: %s = %q (%v)", c.name, c.field, got, err)
		}
	}
	if n := h.count(`SELECT count(*) FROM live_epg_sources`); n != 0 {
		t.Fatalf("%d sources after refused writes", n)
	}

	addr := h.put("/guide.xml", impGuide{channels: 1, base: impNow, hours: 2}.bytes()) + "?token=secret-token-x"
	src, err := h.svc.CreateEPGSource(h.ctx, model.LiveEPGSourceWrite{Kind: impPtr(kindURL), Name: impPtr("Programm"), URL: &addr,
		NaiveTZ: impPtr("Europe/Zurich"), ShiftMinutes: impPtr(-60), AdminID: 1})
	if err != nil {
		t.Fatal(err)
	}
	if src.EveryMinutes == nil || *src.EveryMinutes != defaultEvery || src.NaiveTZ != "Europe/Zurich" || src.ShiftMinutes != -60 {
		t.Errorf("defaults %+v", src)
	}
	if strings.Contains(impJSON(t, src), "secret-token-x") || strings.Contains(src.Site, "guide.xml") || !strings.HasPrefix(src.Site, "http://127.0.0.1:") {
		t.Errorf("the answer shows the address: %s", src.Site)
	}
	var enc string
	if err := h.db.Read.QueryRowContext(h.ctx, `SELECT url_enc FROM live_epg_sources WHERE id = ?`, src.ID).Scan(&enc); err != nil || strings.Contains(enc, "secret") {
		t.Errorf("url_enc %q %v", enc, err)
	}
	// Only by hand: no next fetch.
	up, err := h.svc.UpdateEPGSource(h.ctx, src.ID, model.LiveEPGSourceWrite{EveryMinutes: impPtr(0), Name: impPtr("Neu")})
	if err != nil || *up.EveryMinutes != 0 || !up.NextFetchAt.IsZero() || up.Name != "Neu" {
		t.Errorf("by hand %+v %v", up, err)
	}
	if _, err := h.svc.UpdateEPGSource(h.ctx, src.ID, model.LiveEPGSourceWrite{Kind: impPtr(kindFile)}); impFieldCodes(err)["kind"] != "invalid" {
		t.Errorf("kind changed: %v", err)
	}
	second := h.urlSource("Zweite", h.put("/b.xml", impGuide{channels: 1, base: impNow, hours: 1}.bytes()))
	list, err := h.svc.SetEPGSourceOrder(h.ctx, []int64{second, src.ID})
	if err != nil || list[0].ID != second || list[1].Position != 1 {
		t.Errorf("order %+v %v", list, err)
	}
	if _, err := h.svc.SetEPGSourceOrder(h.ctx, []int64{second}); impFieldCodes(err)["epgSourceIds"] != "invalid" {
		t.Errorf("incomplete order: %v", err)
	}
	if _, err := h.svc.SetEPGSourceOrder(h.ctx, []int64{second, second}); impFieldCodes(err)["epgSourceIds"] != "invalid" {
		t.Errorf("doubled order: %v", err)
	}
}

// TestImpLocalAddressNeedsTarget: an address in the home network without a fixed target of the
// source is refused when saved (12 4.5) and in a test.
func TestImpLocalAddressNeedsTarget(t *testing.T) {
	h := newImpHarness(t, func(h *impHarness) { h.local = catalog.LocalHost })
	_, err := h.svc.CreateEPGSource(h.ctx, model.LiveEPGSourceWrite{Kind: impPtr(kindURL), Name: impPtr("NAS"),
		URL: impPtr("http://192.168.1.20:9981/xmltv.xml"), AdminID: 1})
	if impFieldCodes(err)["url"] != "local_not_allowed" {
		t.Errorf("home address saved: %v", err)
	}
	_, err = h.svc.CreateEPGSource(h.ctx, model.LiveEPGSourceWrite{Kind: impPtr(kindFile), Name: impPtr("Datei"), UploadID: impPtr(strings.Repeat("b", 32)),
		LocalTargets: &[]model.LiveNetTargetWrite{{}}})
	if c := impFieldCodes(err); c["localTargets"] != "invalid" && c["uploadId"] == "" {
		t.Errorf("targets of a file: %v", err)
	}
}

// TestImpImportSwapAndUnchanged (AK-L-023 part, 09 3): an import stores the EPG channels and the
// programmes of the mapped channels only; a second run of the same file is «unchanged» by the
// conditional fetch, a third with the same bytes by the checksum.
func TestImpImportSwapAndUnchanged(t *testing.T) {
	h := newImpHarness(t)
	body := impGuide{channels: 3, base: impNow.Add(-2 * time.Hour), hours: 30}.bytes()
	id := h.urlSource("Programm", h.put("/g.xml", body))
	// The first run of a new source: nothing mapped yet, the EPG channels only.
	h.importNow(id, payload{Trigger: triggerCreate})
	if r := h.lastRun(id); r.Outcome != outcomeOK || h.epgCount(`SELECT count(*) FROM epg_channels`) != 3 || h.epgCount(`SELECT count(*) FROM epg_programmes`) != 0 {
		t.Fatalf("first run %+v", r)
	}
	h.channel("Eins", id, "ch-001.invalid")
	h.channel("Zwei", id, "ch-002.invalid")
	h.channel("Ohne", 0, "")
	h.importNow(id, payload{Trigger: TriggerMapping, Reread: true})
	r := h.lastRun(id)
	if r.Outcome != outcomeOK || r.ProgrammesKept == nil || *r.ProgrammesKept != 2*60 {
		t.Fatalf("mapped run %+v kept %v", r, r.ProgrammesKept)
	}
	if r.Counters["unmapped"] != 60 || *r.ChannelsSeen != 3 {
		t.Errorf("counters %+v", r.Counters)
	}
	if n := h.epgCount(`SELECT count(*) FROM epg_titles WHERE kind = 'subtitle'`); n != 7 {
		t.Errorf("%d episode titles", n)
	}
	if n := h.epgCount(`SELECT count(*) FROM epg_stage`); n != 0 {
		t.Errorf("stage left %d rows", n)
	}
	gets := h.getCount("/g.xml")
	if h.getCount("/g.xml") != 1 {
		t.Errorf("the reread asked the source: %d", gets)
	}
	src := h.source(id)
	if src.Channels != 3 || src.Programmes != 120 || src.Mapped != 2 || src.State != outcomeOK || src.LastSuccessAt.IsZero() || src.Until.IsZero() {
		t.Errorf("source %+v", src)
	}
	hash := h.programmeHash()
	h.advance(time.Hour)
	h.importNow(id, payload{Trigger: triggerManual})
	if r := h.lastRun(id); r.Outcome != outcomeUnchanged || h.programmeHash() != hash {
		t.Errorf("304: %+v", r)
	}
	// The same bytes without the validator: the checksum says unchanged.
	h.exec(`UPDATE live_epg_sources SET etag = NULL WHERE id = ?`, id)
	h.importNow(id, payload{Trigger: triggerManual})
	if r := h.lastRun(id); r.Outcome != outcomeUnchanged {
		t.Errorf("checksum: %+v", r)
	}
	if h.getCount("/g.xml") != 3 {
		t.Errorf("fetches %d", h.getCount("/g.xml"))
	}
	if _, err := os.Stat(h.svc.sourceFile(id) + ".part"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("part file left: %v", err)
	}
}

// TestImpBrokenFileKeepsState (AK-L-023, 09 3.6): a cut file, an error and a broken XML leave the
// programme data as they were (hash equal), with the byte position of the error; the cached
// file stays the good one.
func TestImpBrokenFileKeepsState(t *testing.T) {
	h := newImpHarness(t)
	good := impGuide{channels: 2, base: impNow.Add(-time.Hour), hours: 24}
	id := h.urlSource("Programm", h.put("/g.xml", good.bytes()))
	h.channel("Eins", id, "ch-001.invalid")
	h.channel("Zwei", id, "ch-002.invalid")
	h.importNow(id, payload{Trigger: triggerManual})
	hash := h.programmeHash()
	cached, _ := os.ReadFile(h.svc.sourceFile(id))
	for _, c := range []struct {
		name string
		body []byte
		code string
	}{
		{"cut", impGuide{channels: 2, base: impNow, hours: 24, prefix: "Neu", cut: 3000}.bytes(), xmltv.CodeTruncated},
		{"no xml", []byte("PK\x05\x06 nothing"), xmltv.CodeFormatUnknown},
		{"broken", []byte(`<?xml version="1.0"?><tv><channel id="ch-001.invalid"></tv>`), xmltv.CodeXMLInvalid},
	} {
		h.advance(time.Minute)
		h.put("/g.xml", c.body)
		h.importNow(id, payload{Trigger: triggerManual})
		r := h.lastRun(id)
		if r.Outcome != outcomeFailed || r.Error != c.code {
			t.Errorf("%s: %+v", c.name, r)
		}
		if c.name == "cut" && (r.ErrorOffset == nil || *r.ErrorOffset <= 0) {
			t.Errorf("%s: no offset", c.name)
		}
		if h.programmeHash() != hash {
			t.Errorf("%s: programmes changed", c.name)
		}
		if now, _ := os.ReadFile(h.svc.sourceFile(id)); string(now) != string(cached) {
			t.Errorf("%s: cached file replaced", c.name)
		}
		if src := h.source(id); src.State != outcomeFailed || src.StateReason != c.code {
			t.Errorf("%s: source %s %s", c.name, src.State, src.StateReason)
		}
	}
	// An unreachable source fails with its code, nothing changes.
	h.mu.Lock()
	delete(h.files, "/g.xml")
	h.mu.Unlock()
	h.importNow(id, payload{Trigger: triggerManual})
	if r := h.lastRun(id); r.Outcome != outcomeFailed || r.Error != "http_status" || h.programmeHash() != hash {
		t.Errorf("404: %+v", r)
	}
	if len(h.failed) != 4 {
		t.Errorf("messages to the administrators %v", h.failed)
	}
}

// TestImpHeldAndAccept (09 3.6): a file without programmes for the mapped channels and one with
// under half of today's programmes are held; the old state stays until «Trotzdem übernehmen».
func TestImpHeldAndAccept(t *testing.T) {
	h := newImpHarness(t)
	full := impGuide{channels: 2, base: impNow.Add(-time.Hour), hours: 48}
	id := h.urlSource("Programm", h.put("/g.xml", full.bytes()))
	h.channel("Eins", id, "ch-001.invalid")
	h.channel("Zwei", id, "ch-002.invalid")
	h.importNow(id, payload{Trigger: triggerManual})
	hash := h.programmeHash()
	if _, err := h.svc.AcceptHeldEPGImport(h.ctx, id); !errors.Is(err, model.ErrLiveConflict) {
		t.Errorf("accept without a held run: %v", err)
	}

	shrunk := full
	shrunk.prefix = "Klein"
	shrunk.skip = func(_, i int) bool { return i%10 >= 4 } // 40 %
	h.put("/g.xml", shrunk.bytes())
	h.importNow(id, payload{Trigger: triggerManual})
	r := h.lastRun(id)
	if r.Outcome != outcomeHeld || r.Held == nil || r.Held.Kind != heldShrunk || *r.Held.After*100 >= *r.Held.Before*50 {
		t.Fatalf("shrunk %+v %+v", r, r.Held)
	}
	if _, ok := r.Counters[heldBefore]; ok {
		t.Errorf("held numbers among the counters %+v", r.Counters)
	}
	if h.programmeHash() != hash || h.source(id).State != outcomeHeld || h.source(id).StateReason != heldShrunk {
		t.Errorf("held changed the programmes or the state")
	}
	job, err := h.svc.AcceptHeldEPGImport(h.ctx, id)
	if err != nil || job == 0 {
		t.Fatal(job, err)
	}
	h.importNow(id, payload{Trigger: triggerApplyHeld, Force: true})
	if r := h.lastRun(id); r.Outcome != outcomeOK || h.epgCount(`SELECT count(*) FROM epg_titles t JOIN epg_programmes p ON p.title_id = t.id WHERE t.text LIKE 'Klein%'`) == 0 {
		t.Errorf("accepted %+v", r)
	}
	if _, err := os.Stat(h.svc.heldFile(id)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("held file left")
	}

	// No programme for the mapped channels: held as no_programmes.
	other := impGuide{channels: 3, base: impNow, hours: 4, skip: func(c, _ int) bool { return c < 3 }}
	h.put("/g.xml", other.bytes())
	h.importNow(id, payload{Trigger: triggerManual})
	if r := h.lastRun(id); r.Outcome != outcomeHeld || r.Held.Kind != heldNoProgrammes {
		t.Errorf("no programmes %+v", r)
	}
}

// S2 of the review: below the reserve a held file is not kept next to the cached file; the run
// ends at the reserve, the fetched file is removed and the old state stays.
func TestImpHeldBelowReserve(t *testing.T) {
	h := newImpHarness(t)
	id := h.urlSource("Programm", h.put("/g.xml", impGuide{channels: 1, base: impNow, hours: 2}.bytes()))
	src, err := h.svc.read.GetLiveEPGSource(h.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	var runID int64
	if err := h.svc.inTx(h.ctx, func(q *liveq.Queries) error {
		runID, err = q.InsertLiveEPGImport(h.ctx, liveq.InsertLiveEPGImportParams{SourceID: id, Now: impNow.UnixMilli()})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	part := h.svc.sourceFile(id) + ".part"
	if err := os.WriteFile(part, []byte("<tv/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	h.free = 4_000_000_000 // under 5 GB
	h.mu.Unlock()
	if err := h.svc.endRun(h.ctx, src, runID, &run{outcome: outcomeHeld, held: heldShrunk, offset: -1, file: part, fetched: true}); err != nil {
		t.Fatal(err)
	}
	if r := h.lastRun(id); r.Outcome != outcomeFailed || r.Error != codeReserve {
		t.Fatalf("held below the reserve: %+v", r)
	}
	if _, err := os.Stat(h.svc.heldFile(id)); !errors.Is(err, os.ErrNotExist) {
		t.Error("a held file below the reserve")
	}
	if _, err := os.Stat(part); !errors.Is(err, os.ErrNotExist) {
		t.Error("the fetched file stayed")
	}
}

// TestImpReserve (AK-L-347, second part, SM-53): below the reserve of the cache volume the import
// ends before it starts and between two batches; the old state stays.
func TestImpReserve(t *testing.T) {
	h := newImpHarness(t)
	g := impGuide{channels: 4, base: impNow.Add(-time.Hour), hours: 48, step: 10 * time.Minute}
	id := h.urlSource("Programm", h.put("/g.xml", g.bytes()))
	for i, x := range []string{"ch-001.invalid", "ch-002.invalid", "ch-003.invalid", "ch-004.invalid"} {
		h.channel("K"+string(rune('a'+i)), id, x)
	}
	h.importNow(id, payload{Trigger: triggerManual})
	hash := h.programmeHash()
	g.prefix = "Neu"
	h.put("/g.xml", g.bytes())

	h.mu.Lock()
	h.free = 4_000_000_000 // under 5 GB
	h.mu.Unlock()
	h.importNow(id, payload{Trigger: triggerManual})
	if r := h.lastRun(id); r.Outcome != outcomeFailed || r.Error != codeReserve || h.getCount("/g.xml") != 1 {
		t.Errorf("before: %+v, fetches %d", r, h.getCount("/g.xml"))
	}
	// Enough at the start, then the volume fills while the batches are written (1152 programmes:
	// three batches).
	calls := 0
	h.mu.Lock()
	h.freeFn = func() uint64 {
		calls++
		if calls > 4 {
			return 1 << 20
		}
		return 1 << 50
	}
	h.mu.Unlock()
	h.importNow(id, payload{Trigger: triggerManual})
	if r := h.lastRun(id); r.Outcome != outcomeFailed || r.Error != codeReserve {
		t.Errorf("during: %+v", r)
	}
	if h.programmeHash() != hash || h.epgCount(`SELECT count(*) FROM epg_stage`) != 0 {
		t.Error("the old state did not stay")
	}
}

// TestImpCapPerDay (AK-L-347, SM-53): at most 500 programmes per channel and day; the excess and
// the cap of the import are in the report.
func TestImpCapPerDay(t *testing.T) {
	h := newImpHarness(t)
	g := impGuide{channels: 1, base: impNow.Truncate(24 * time.Hour), hours: 24, step: 2 * time.Minute} // 720 a day
	id := h.urlSource("Programm", h.put("/g.xml", g.bytes()))
	h.channel("Eins", id, "ch-001.invalid")
	h.importNow(id, payload{Trigger: triggerManual})
	r := h.lastRun(id)
	if r.Outcome != outcomeOK || *r.ProgrammesKept != 500 || r.Counters["over_day_limit"] != 220 {
		t.Errorf("cap %+v kept %d", r.Counters, *r.ProgrammesKept)
	}
	if n := h.epgCount(`SELECT count(*) FROM epg_programmes`); n != 500 {
		t.Errorf("%d programmes stored", n)
	}
}

// TestImpTargetsChangeEndsImport (09 3.2): a change of the targets of the source while its import
// reads ends the import with interrupted; the old state stays.
func TestImpTargetsChangeEndsImport(t *testing.T) {
	h := newImpHarness(t)
	g := impGuide{channels: 2, base: impNow.Add(-time.Hour), hours: 48, step: 5 * time.Minute}
	id := h.urlSource("Programm", h.put("/g.xml", g.bytes()))
	h.channel("Eins", id, "ch-001.invalid")
	h.channel("Zwei", id, "ch-002.invalid")
	h.importNow(id, payload{Trigger: triggerManual})
	g.prefix = "Neu"
	h.put("/g.xml", g.bytes())
	h.svc.afterSwap = func(int) { h.svc.interrupt(id) } // as UpdateEPGSource after a change of the targets
	h.importNow(id, payload{Trigger: triggerManual})
	if r := h.lastRun(id); r.Outcome != outcomeFailed || r.Error != codeInterrupted {
		t.Errorf("interrupted swap %+v", r)
	}
	h.svc.afterSwap = nil
	// Interrupted while the stage fills (the check of the reserve runs before every batch):
	// nothing changed.
	h.importNow(id, payload{Trigger: triggerApplyHeld, Force: true}) // no held file: failed
	hash := h.programmeHash()
	calls := 0
	h.mu.Lock()
	h.freeFn = func() uint64 {
		calls++
		if calls == 6 {
			go h.svc.interrupt(id)
			time.Sleep(50 * time.Millisecond)
		}
		return 1 << 50
	}
	h.mu.Unlock()
	h.importNow(id, payload{Trigger: TriggerMapping, Reread: true})
	if r := h.lastRun(id); r.Outcome != outcomeFailed || r.Error != codeInterrupted || h.programmeHash() != hash {
		t.Errorf("interrupted collect %+v", r)
	}
	h.mu.Lock()
	h.freeFn = nil
	h.mu.Unlock()
	// The next run applies the file in full (idempotent).
	h.importNow(id, payload{Trigger: triggerManual})
	if r := h.lastRun(id); r.Outcome != outcomeOK || h.programmeHash() == hash {
		t.Errorf("after the interruption %+v", r)
	}
}

// C5 of the review of stage 2: the cleanup of the title dictionary leaves every title alone while
// an import has staged rows, also when the import started after the cleanup looked at the running
// imports; the stage refers to its titles by text.
func TestImpTitlePruneWaitsForTheStage(t *testing.T) {
	h := newImpHarness(t)
	w := h.svc.epg.Write
	if _, err := w.ExecContext(h.ctx, `INSERT INTO epg_titles (kind, text, text_norm) VALUES ('title', 'Ohne Sendung', 'ohne sendung')`); err != nil {
		t.Fatal(err)
	}
	if _, err := w.ExecContext(h.ctx, `INSERT INTO epg_stage (source_id, epg_channel_id, start_utc, flags, title, title_norm, is_new, is_rerun)
		VALUES (1, 1, 1, 0, 'Ohne Sendung', 'ohne sendung', 0, 0)`); err != nil {
		t.Fatal(err)
	}
	q := epgq.New(w)
	if n, err := q.PruneEPGTitles(h.ctx, epgq.PruneEPGTitlesParams{After: 0, Upto: 1 << 40}); err != nil || n != 0 {
		t.Fatalf("pruned %d titles with a stage, %v", n, err)
	}
	if _, err := w.ExecContext(h.ctx, `DELETE FROM epg_stage`); err != nil {
		t.Fatal(err)
	}
	if n, err := q.PruneEPGTitles(h.ctx, epgq.PruneEPGTitlesParams{After: 0, Upto: 1 << 40}); err != nil || n != 1 {
		t.Fatalf("pruned %d titles without a stage, %v", n, err)
	}
}
