package epg

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The mapping of channels to EPG channels (09 5, AK-L-105, AK-L-106): automatic only by an id,
// names only as suggestions, manual mappings and «bewusst ohne» stay, orphaned mappings.

// newMapHarness is the harness of the import with the mapping as Options.AutoMap.
func newMapHarness(t testing.TB) (*impHarness, *Mapping) {
	t.Helper()
	m := &Mapping{}
	h := newImpHarness(t, func(h *impHarness) { h.options = func(o *Options) { o.AutoMap = m.AutoMap } })
	m.Attach(h.svc)
	return h, m
}

// mapLiveSource adds a live source of kind m3u_url or xtream to slouchcat.db.
func (h *impHarness) mapLiveSource(kind string) int64 {
	h.t.Helper()
	if kind == kindXtream {
		return h.exec(`INSERT INTO live_sources (kind, name, url_enc, username_enc, password_enc, created_at, updated_at)
			VALUES ('xtream', 'X', 'v1:x', 'v1:x', 'v1:x', 1, 1)`)
	}
	return h.exec(`INSERT INTO live_sources (kind, name, url_enc, created_at, updated_at) VALUES ('m3u_url', 'L', 'v1:x', 1, 1)`)
}

// mapChannel adds an enabled channel with one entry of source src with tvg-id tvg ("" none).
func (h *impHarness) mapChannel(name string, src int64, tvg string) int64 {
	h.t.Helper()
	id := h.channel(name, 0, "")
	var t any
	if tvg != "" {
		t = tvg
	}
	h.exec(`INSERT INTO live_channel_streams (channel_id, source_id, rank, tvg_id, url_enc, name_in_source, name_key, scheme, state_since,
		seen_at, created_at, updated_at) VALUES (?, ?, 1, ?, 'v1:x', ?, ?, 'http', 1, 1, 1, 1)`, id, src, t, name, strings.ToLower(name))
	return id
}

// mapGuide is an XMLTV file of the channels (id, name), each with three programmes of an hour
// from an hour before impNow.
func mapGuide(chans ...[2]string) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n<tv>\n")
	for _, c := range chans {
		fmt.Fprintf(&b, `<channel id="%s"><display-name>%s</display-name></channel>`+"\n", c[0], c[1])
	}
	base := impNow.Truncate(time.Hour).Add(-time.Hour)
	for _, c := range chans {
		for i := range 3 {
			start := base.Add(time.Duration(i) * time.Hour)
			fmt.Fprintf(&b, `<programme channel="%s" start="%s +0000" stop="%s +0000"><title>%s Sendung %d</title></programme>`+"\n",
				c[0], start.Format("20060102150405"), start.Add(time.Hour).Format("20060102150405"), c[1], i+1)
		}
	}
	b.WriteString("</tv>\n")
	return []byte(b.String())
}

// mapRow is the mapping of a channel: "mode|reason|source|xmltv id|shift|origin|orphaned" or "".
func (h *impHarness) mapRow(channelID int64) string {
	h.t.Helper()
	var out string
	err := h.db.Read.QueryRowContext(h.ctx, `SELECT mode || '|' || coalesce(reason, '') || '|' || coalesce(source_id, 0) || '|' ||
		coalesce(xmltv_id, '') || '|' || shift_minutes || '|' || shift_origin || '|' || (orphaned_since IS NOT NULL)
		FROM live_channel_epg WHERE channel_id = ?`, channelID).Scan(&out)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		h.t.Fatal(err)
	}
	return out
}

// mapProgrammes counts the programmes of an EPG channel of a source in epg.db.
func (h *impHarness) mapProgrammes(src int64, xmltvID string) int {
	return h.epgCount(`SELECT count(*) FROM epg_programmes p JOIN epg_channels c ON c.id = p.epg_channel_id
		WHERE c.source_id = ? AND c.xmltv_id = ?`, src, xmltvID)
}

// mapPage is one page of LA-11 with the given modes.
func mapPage(t *testing.T, m *Mapping, h *impHarness, modes ...string) model.LiveEPGMappingPage {
	t.Helper()
	p, err := m.EPGMappings(h.ctx, model.LiveEPGMappingQuery{Modes: modes, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func mapItem(p model.LiveEPGMappingPage, channelID int64) *model.LiveEPGMapping {
	for i := range p.Items {
		if p.Items[i].ChannelID == channelID {
			return &p.Items[i]
		}
	}
	return nil
}

// TestMapAutoByID is AK-L-105 (one source per channel) and AK-L-106 (a unique id maps, a name is
// only a suggestion, a manual mapping stays, a number per case): the tvg-id without regard to
// case and spaces, the first source with exactly one hit, the Xtream id in the xmltv.php of its
// own source first; names give rank 90, 70 or 50 to 69 and never map, also not when unique; the
// import reads the programmes of the mappings it made and of no other channel (09 3.4).
func TestMapAutoByID(t *testing.T) {
	h, m := newMapHarness(t)
	list, xs := h.mapLiveSource("m3u_url"), h.mapLiveSource(kindXtream)
	a := h.urlSource("A", h.put("/a.xml", mapGuide(
		[2]string{"ch-001.invalid", "Eins"}, [2]string{"ch-002.invalid", "Zwei"}, [2]string{"Dup.invalid", "Dup gross"},
		[2]string{"dup.invalid", "Dup klein"}, [2]string{"both.invalid", "Beide"}, [2]string{"sieben.invalid", "Testsender Sieben"},
		[2]string{"doppel-a.invalid", "Doppel"}, [2]string{"acht.invalid", "Testsender Acht"}, [2]string{"ziel.invalid", "Ziel"},
		[2]string{"xt-9.invalid", "Xtream A"}, [2]string{"land.invalid", "DE: Kanal Land"}, [2]string{"other.invalid", "Andere"})))
	b := h.urlSource("B", h.put("/b.xml", mapGuide([2]string{"dup.invalid", "Dup"}, [2]string{"both.invalid", "Beide B"},
		[2]string{"doppel-b.invalid", "Doppel HD"})))
	xe := h.exec(`INSERT INTO live_epg_sources (kind, name, position, input_source_id, every_minutes, created_at, updated_at)
		VALUES ('xtream', 'XE', 2, ?, 1440, 1, 1)`, xs)
	if _, err := h.svc.epg.Write.ExecContext(h.ctx, `INSERT INTO epg_channels (source_id, xmltv_id, display_names, name_norm, last_seen_at)
		VALUES (?, 'xt-9.invalid', '["Xtream"]', 'xtream', 1)`, xe); err != nil {
		t.Fatal(err)
	}
	c1 := h.mapChannel("Eins", list, "ch-001.invalid")
	c2 := h.mapChannel("Zwei", list, "  CH-002.INVALID ")
	c3 := h.mapChannel("Dup", list, "dup.invalid")
	c4 := h.mapChannel("Beide", list, "both.invalid")
	c5 := h.mapChannel("Testsender Sieben HD", list, "")
	c6 := h.mapChannel("Doppel", list, "")
	c7 := h.mapChannel("Testsendr Acht", list, "")
	c8 := h.mapChannel("Von Hand", list, "ch-001.invalid")
	h.exec(`INSERT INTO live_channel_epg (channel_id, mode, reason, source_id, xmltv_id, updated_at) VALUES (?, 'manual', 'admin', ?, 'ziel.invalid', 1)`, c8, a)
	c9 := h.mapChannel("Bewusst ohne", list, "ch-002.invalid")
	h.exec(`INSERT INTO live_channel_epg (channel_id, mode, reason, updated_at) VALUES (?, 'none', 'admin', 1)`, c9)
	c10 := h.mapChannel("Xtream", xs, "xt-9.invalid")
	c11 := h.mapChannel("Nirgends", list, "nowhere.invalid")
	c12 := h.mapChannel("Aus", list, "ziel.invalid")
	h.exec(`UPDATE live_channels SET enabled = 0, disabled_at = 1 WHERE id = ?`, c12)
	c13 := h.mapChannel("Kanal Land", list, "")
	h.exec(`UPDATE live_channels SET country = 'AT' WHERE id = ?`, c13)

	h.importNow(a, payload{Trigger: triggerManual})
	h.importNow(b, payload{Trigger: triggerManual})
	for c, want := range map[int64]string{
		c1:  fmt.Sprintf("auto|tvg_id|%d|ch-001.invalid|0|none|0", a),
		c2:  fmt.Sprintf("auto|tvg_id|%d|ch-002.invalid|0|none|0", a),
		c3:  fmt.Sprintf("auto|tvg_id|%d|dup.invalid|0|none|0", b), // A has two ids without regard to case
		c4:  fmt.Sprintf("auto|tvg_id|%d|both.invalid|0|none|0", a),
		c5:  "",
		c6:  "",
		c7:  "",
		c8:  fmt.Sprintf("manual|admin|%d|ziel.invalid|0|none|0", a),
		c9:  "none|admin|0||0|none|0",
		c10: fmt.Sprintf("auto|xtream_id|%d|xt-9.invalid|0|none|0", xe), // before the tvg-id in A
		c11: "",
		c12: fmt.Sprintf("auto|tvg_id|%d|ziel.invalid|0|none|0", a),
		c13: "",
	} {
		if got := h.mapRow(c); got != want {
			t.Errorf("channel %d: %q, want %q", c, got, want)
		}
	}
	// 09 3.4: programmes of mapped enabled channels only.
	if h.mapProgrammes(a, "ch-001.invalid") != 3 || h.mapProgrammes(a, "ch-002.invalid") != 3 || h.mapProgrammes(b, "dup.invalid") != 3 {
		t.Error("the import did not read the programmes of its new mappings")
	}
	for _, id := range []string{"other.invalid", "sieben.invalid", "Dup.invalid"} {
		if n := h.mapProgrammes(a, id); n != 0 {
			t.Errorf("%s: %d programmes of an unmapped EPG channel", id, n)
		}
	}
	if n := h.mapProgrammes(a, "ziel.invalid"); n != 3 { // c8 enabled and manual, c12 disabled
		t.Errorf("ziel: %d", n)
	}

	p := mapPage(t, m, h)
	want := model.LiveEPGMappingCounts{All: 13, Auto: 6, Suggested: 4, Manual: 1, Missing: 1, None: 1}
	if p.Counts != want || p.Total != 13 {
		t.Fatalf("counts %+v total %d, want %+v", p.Counts, p.Total, want)
	}
	ranks := func(c int64) []int {
		it := mapItem(p, c)
		if it == nil || it.Mode != mapSuggested {
			t.Fatalf("channel %d: %+v", c, it)
		}
		var out []int
		for _, s := range it.Suggestions {
			out = append(out, s.Rank)
		}
		return out
	}
	if r := ranks(c5); !slices.Equal(r, []int{90}) || mapItem(p, c5).Suggestions[0].XMLTVID != "sieben.invalid" {
		t.Errorf("unique name: %v", mapItem(p, c5).Suggestions)
	}
	if r := ranks(c6); !slices.Equal(r, []int{70, 70}) {
		t.Errorf("two names: %v", r)
	}
	if r := ranks(c7); len(r) != 1 || r[0] < 50 || r[0] > 69 {
		t.Errorf("similar name: %v", r)
	}
	if r := ranks(c13); !slices.Equal(r, []int{70}) { // AT against DE: never rank 90
		t.Errorf("other country: %v", r)
	}
	if it := mapItem(p, c1); it.SourceName != "A" || it.DisplayName != "Eins" || len(it.Preview) != 2 || it.Until.IsZero() {
		t.Errorf("details %+v", it.LiveEPGMappingState)
	}
	if it := mapItem(mapPage(t, m, h, mapMissing), c11); it == nil || it.Mode != mapMissing {
		t.Errorf("missing: %+v", it)
	}

	// Stability: another order of the sources moves no working mapping.
	if _, err := h.svc.SetEPGSourceOrder(h.ctx, []int64{b, a, xe}); err != nil {
		t.Fatal(err)
	}
	res, err := m.RunEPGAutoMapping(h.ctx)
	if err != nil || res.Mapped != 0 || res.Remaining != 5 {
		t.Fatalf("again: %+v %v", res, err)
	}
	if got := h.mapRow(c4); !strings.Contains(got, fmt.Sprintf("|%d|both.invalid|", a)) {
		t.Errorf("moved: %q", got)
	}

	// «Alle sicheren übernehmen»: only rank 90, as manual mappings with reason suggestion.
	h.exec(`DELETE FROM jobs`)
	var verr *model.ValidationError
	if _, err := m.AcceptEPGSuggestions(h.ctx, model.LiveEPGSuggestionAccept{AllRank: 70}); !errors.As(err, &verr) {
		t.Fatalf("rank 70: %v", err)
	}
	if n, err := m.AcceptEPGSuggestions(h.ctx, model.LiveEPGSuggestionAccept{AllRank: 90}); err != nil || n != 1 {
		t.Fatalf("accepted %d %v", n, err)
	}
	if got := h.mapRow(c5); got != fmt.Sprintf("manual|suggestion|%d|sieben.invalid|0|none|0", a) {
		t.Errorf("accepted: %q", got)
	}
	if n := h.count(`SELECT count(*) FROM jobs WHERE type = ? AND idempotency_key = ?`, JobImport, importKey(a)); n != 1 {
		t.Errorf("%d imports of A queued after the accept", n)
	}
	if n, err := m.AcceptEPGSuggestions(h.ctx, model.LiveEPGSuggestionAccept{ChannelIDs: []int64{c6, c1, 999}}); err != nil || n != 1 {
		t.Fatalf("accepted %d %v", n, err)
	}
	if got := h.mapRow(c6); got != fmt.Sprintf("manual|suggestion|%d|doppel-a.invalid|0|none|0", a) {
		t.Errorf("accepted the best: %q", got)
	}
	if got := h.mapRow(c7); got != "" {
		t.Errorf("a similar name mapped: %q", got)
	}
}

// TestMapOrphaned (09 5.4): an EPG channel missing in the import of its source makes its mappings
// orphaned; an automatic one is mapped again where its id is now, a manual one stays orphaned
// until the id comes back; a held run and a source without EPG channels orphan nothing.
func TestMapOrphaned(t *testing.T) {
	h, m := newMapHarness(t)
	list := h.mapLiveSource("m3u_url")
	full := mapGuide([2]string{"ch-001.invalid", "Eins"}, [2]string{"ch-002.invalid", "Zwei"}, [2]string{"ch-003.invalid", "Drei"},
		[2]string{"ch-004.invalid", "Vier"})
	a := h.urlSource("A", h.put("/a.xml", full))
	b := h.urlSource("B", h.put("/b.xml", mapGuide([2]string{"ch-001.invalid", "Eins B"})))
	c1 := h.mapChannel("Eins", list, "ch-001.invalid")
	c2 := h.mapChannel("Zwei", list, "")
	c3 := h.mapChannel("Drei", list, "ch-003.invalid")
	h.mapChannel("Vier", list, "ch-004.invalid")
	h.importNow(a, payload{Trigger: triggerManual})
	if _, err := m.SetEPGMapping(h.ctx, c2, model.LiveEPGMappingWrite{Mode: mapManual, EPGSourceID: &a, XMLTVID: impPtr("ch-002.invalid")}); err != nil {
		t.Fatal(err)
	}
	h.importNow(b, payload{Trigger: triggerManual})
	if !strings.HasPrefix(h.mapRow(c1), fmt.Sprintf("auto|tvg_id|%d|", a)) || !strings.HasPrefix(h.mapRow(c3), fmt.Sprintf("auto|tvg_id|%d|", a)) {
		t.Fatalf("before: %q %q", h.mapRow(c1), h.mapRow(c3))
	}
	// A file that is held (no programme of a mapped channel) orphans nothing.
	h.advance(time.Hour)
	h.put("/a.xml", mapGuide([2]string{"ch-009.invalid", "Neun"}))
	h.importNow(a, payload{Trigger: triggerManual})
	if r := h.lastRun(a); r.Outcome != outcomeHeld || strings.HasSuffix(h.mapRow(c2), "|1") || strings.HasSuffix(h.mapRow(c3), "|1") {
		t.Fatalf("held run %s: %q %q", r.Outcome, h.mapRow(c2), h.mapRow(c3))
	}
	h.advance(time.Hour)
	h.put("/a.xml", mapGuide([2]string{"ch-009.invalid", "Neun"}, [2]string{"ch-004.invalid", "Vier"}))
	h.importNow(a, payload{Trigger: triggerManual})
	if r := h.lastRun(a); r.Outcome != outcomeOK {
		t.Fatalf("run %+v", r)
	}
	for c, want := range map[int64]string{
		c1: fmt.Sprintf("auto|tvg_id|%d|ch-001.invalid|0|none|0", b), // mapped again where the id is now
		c2: fmt.Sprintf("manual|admin|%d|ch-002.invalid|0|none|1", a),
		c3: fmt.Sprintf("auto|tvg_id|%d|ch-003.invalid|0|none|1", a), // nowhere else: stays, orphaned
	} {
		if got := h.mapRow(c); got != want {
			t.Errorf("channel %d: %q, want %q", c, got, want)
		}
	}
	p := mapPage(t, m, h, mapOrphaned)
	if p.Total != 2 || p.Counts.Orphaned != 2 || mapItem(p, c2) == nil || mapItem(p, c2).OrphanedSince.IsZero() {
		t.Fatalf("orphaned %+v", p.Counts)
	}
	h.advance(time.Hour)
	h.put("/a.xml", full)
	h.importNow(a, payload{Trigger: triggerManual})
	if got := h.mapRow(c2); got != fmt.Sprintf("manual|admin|%d|ch-002.invalid|0|none|0", a) {
		t.Errorf("back: %q", got)
	}
	if got := h.mapRow(c1); !strings.Contains(got, fmt.Sprintf("|%d|", b)) {
		t.Errorf("a working mapping moved back: %q", got)
	}
	// A rebuilt epg.db (no EPG channels of a source) orphans nothing.
	if _, err := h.svc.epg.Write.ExecContext(h.ctx, `DELETE FROM epg_channels WHERE source_id = ?`, a); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RunEPGAutoMapping(h.ctx); err != nil {
		t.Fatal(err)
	}
	if got := h.mapRow(c2); strings.HasSuffix(got, "|1") {
		t.Errorf("orphaned without data: %q", got)
	}
}

// TestMapManual (09 5.3): a mapping by hand with its checks, its shift and its new read of the
// source; «bewusst ohne» ends the suggestions and the automatic mapping never maps it; removing
// a mapping is idempotent.
func TestMapManual(t *testing.T) {
	h, m := newMapHarness(t)
	list := h.mapLiveSource("m3u_url")
	a := h.urlSource("A", h.put("/a.xml", mapGuide([2]string{"ch-001.invalid", "Eins"}, [2]string{"Ch-Zwei.invalid", "Zwei"})))
	c1 := h.mapChannel("Eins", list, "")
	c2 := h.mapChannel("Zwei", list, "ch-001.invalid")
	h.exec(`UPDATE live_channel_streams SET tvg_shift_minutes = 120 WHERE channel_id = ?`, c1)
	h.importNow(a, payload{Trigger: triggerManual})
	h.exec(`DELETE FROM jobs`)

	bad := []struct {
		w     model.LiveEPGMappingWrite
		field string
		code  string
	}{
		{model.LiveEPGMappingWrite{Mode: "auto"}, "mode", "invalid"},
		{model.LiveEPGMappingWrite{Mode: mapManual, XMLTVID: impPtr("x")}, "epgSourceId", "required"},
		{model.LiveEPGMappingWrite{Mode: mapManual, EPGSourceID: &a}, "xmltvId", "required"},
		{model.LiveEPGMappingWrite{Mode: mapManual, EPGSourceID: impPtr(int64(999)), XMLTVID: impPtr("ch-001.invalid")}, "epgSourceId", "not_found"},
		{model.LiveEPGMappingWrite{Mode: mapManual, EPGSourceID: &a, XMLTVID: impPtr("nix.invalid")}, "xmltvId", "not_found"},
		{model.LiveEPGMappingWrite{Mode: mapManual, EPGSourceID: &a, XMLTVID: impPtr("ch-001.invalid"), ShiftMinutes: impPtr(721)}, "shiftMinutes", "invalid"},
	}
	for _, c := range bad {
		if _, err := m.SetEPGMapping(h.ctx, c1, c.w); impFieldCodes(err)[c.field] != c.code {
			t.Errorf("%+v: %v", c.w, err)
		}
	}
	if _, err := m.SetEPGMapping(h.ctx, 999, model.LiveEPGMappingWrite{Mode: mapNone}); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown channel: %v", err)
	}
	if got := h.mapRow(c1); got != "" {
		t.Fatalf("a refused write wrote %q", got)
	}
	// Without a shift the one of the list; the id without regard to case.
	got, err := m.SetEPGMapping(h.ctx, c1, model.LiveEPGMappingWrite{Mode: mapManual, EPGSourceID: &a, XMLTVID: impPtr(" ch-zwei.INVALID ")})
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode != mapManual || got.XMLTVID != "Ch-Zwei.invalid" || got.ShiftMinutes != 120 || got.ShiftOrigin != mapShiftList || got.Reason != mapReasonAdmin {
		t.Fatalf("answer %+v", got.LiveEPGMappingState)
	}
	if n := h.count(`SELECT count(*) FROM jobs WHERE type = ? AND idempotency_key = ?`, JobImport, importKey(a)); n != 1 {
		t.Errorf("%d imports queued after the mapping", n)
	}
	h.importNow(a, payload{Trigger: TriggerMapping, Reread: true})
	if n := h.mapProgrammes(a, "Ch-Zwei.invalid"); n != 3 {
		t.Errorf("%d programmes after the new read", n)
	}
	// The preview carries the shift of the mapping (09 2.4).
	if len(got.Preview) == 0 {
		got, _ = m.mappingOf(h.ctx, h.svc, c1)
	}
	if len(got.Preview) == 0 || got.Preview[0].Start.Sub(impNow.Truncate(time.Hour).Add(-time.Hour)) != 2*time.Hour {
		t.Errorf("preview %+v", got.Preview)
	}
	got, err = m.SetEPGMapping(h.ctx, c1, model.LiveEPGMappingWrite{Mode: mapManual, EPGSourceID: &a, XMLTVID: impPtr("Ch-Zwei.invalid"), ShiftMinutes: impPtr(-60)})
	if err != nil || got.ShiftMinutes != -60 || got.ShiftOrigin != mapShiftAdmin {
		t.Fatalf("shift %+v %v", got.LiveEPGMappingState, err)
	}
	h.advance(time.Hour)
	h.importNow(a, payload{Trigger: triggerManual, Reread: true})
	if row := h.mapRow(c1); row != fmt.Sprintf("manual|admin|%d|Ch-Zwei.invalid|-60|admin|0", a) {
		t.Errorf("after the import: %q", row)
	}
	// «bewusst ohne» for a channel the automatic mapping had mapped.
	if !strings.HasPrefix(h.mapRow(c2), "auto|") {
		t.Fatalf("c2 %q", h.mapRow(c2))
	}
	if got, err := m.SetEPGMapping(h.ctx, c2, model.LiveEPGMappingWrite{Mode: mapNone}); err != nil || got.Mode != mapNone || got.EPGSourceID != 0 {
		t.Fatalf("none %+v %v", got, err)
	}
	if res, err := m.RunEPGAutoMapping(h.ctx); err != nil || res.Mapped != 0 || !strings.HasPrefix(h.mapRow(c2), "none|") {
		t.Fatalf("auto after none: %+v %v %q", res, err, h.mapRow(c2))
	}
	if err := m.RemoveEPGMapping(h.ctx, c2); err != nil || h.mapRow(c2) != "" {
		t.Fatalf("remove %v %q", err, h.mapRow(c2))
	}
	if err := m.RemoveEPGMapping(h.ctx, c2); err != nil {
		t.Errorf("remove again: %v", err)
	}
	if err := m.RemoveEPGMapping(h.ctx, 999); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown channel: %v", err)
	}
	// While an import runs the automatic mapping by hand waits.
	h.svc.importing.Add(1)
	if _, err := m.RunEPGAutoMapping(h.ctx); !errors.Is(err, model.ErrLiveImportRunning) {
		t.Errorf("during an import: %v", err)
	}
	h.svc.importing.Add(-1)
}

// TestMapSearch: the EPG channels of every source by name and id, each with its next two
// programmes.
func TestMapSearch(t *testing.T) {
	h, m := newMapHarness(t)
	list := h.mapLiveSource("m3u_url")
	a := h.urlSource("A", h.put("/a.xml", mapGuide([2]string{"ch-001.invalid", "Télé Eins"}, [2]string{"ch-002.invalid", "Zwei"})))
	h.mapChannel("Eins", list, "ch-001.invalid")
	h.importNow(a, payload{Trigger: triggerManual})
	for q, want := range map[string]string{"tele": "ch-001.invalid", "CH-002": "ch-002.invalid", "zwei": "ch-002.invalid"} {
		list, err := m.SearchEPGChannels(h.ctx, q, 10)
		if err != nil || len(list) != 1 || list[0].XMLTVID != want || list[0].SourceName != "A" {
			t.Errorf("%q: %+v %v", q, list, err)
		}
	}
	list2, err := m.SearchEPGChannels(h.ctx, "eins", 10)
	if err != nil || len(list2) != 1 || len(list2[0].Next) != 2 || list2[0].DisplayName != "Télé Eins" {
		t.Errorf("next %+v %v", list2, err)
	}
	if list, err := m.SearchEPGChannels(h.ctx, "nichts", 10); err != nil || len(list) != 0 {
		t.Errorf("nothing: %+v %v", list, err)
	}
}

// TestMapWatch (09 5.2, 09 3.4): an import of a channel list runs the automatic mapping and reads
// the source of a new mapping again; enabling a mapped channel reads its source again.
func TestMapWatch(t *testing.T) {
	h, m := newMapHarness(t)
	m.Watch(h.cat)
	a := h.urlSource("A", h.put("/a.xml", mapGuide([2]string{"w-001.invalid", "Eins"})))
	h.importNow(a, payload{Trigger: triggerManual})
	h.exec(`DELETE FROM jobs`)
	src, err := h.cat.CreateSource(h.ctx, model.LiveSourceWrite{Kind: impPtr("m3u_url"), Name: impPtr("Liste"),
		URL: impPtr(h.put("/l.m3u", []byte("#EXTM3U\n#EXTINF:-1 tvg-id=\"W-001.invalid\",Eins\nhttp://stream.example.invalid/1.ts\n")))})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.cat.RunImport(h.ctx, src.ID, "manual"); err != nil {
		t.Fatal(err)
	}
	var ch int64
	if err := h.db.Read.QueryRowContext(h.ctx, `SELECT channel_id FROM live_channel_streams WHERE source_id = ?`, src.ID).Scan(&ch); err != nil {
		t.Fatal(err)
	}
	if got := h.mapRow(ch); got != fmt.Sprintf("auto|tvg_id|%d|w-001.invalid|0|none|0", a) {
		t.Fatalf("after the list: %q", got)
	}
	if n := h.count(`SELECT count(*) FROM jobs WHERE type = ? AND idempotency_key = ?`, JobImport, importKey(a)); n != 1 {
		t.Fatalf("%d imports queued after the list", n)
	}
	h.exec(`DELETE FROM jobs`)
	off, on := false, true
	if _, err := h.cat.UpdateChannel(h.ctx, ch, model.LiveChannelUpdate{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.cat.UpdateChannel(h.ctx, ch, model.LiveChannelUpdate{Enabled: &on}); err != nil {
		t.Fatal(err)
	}
	if n := h.count(`SELECT count(*) FROM jobs WHERE type = ? AND idempotency_key = ?`, JobImport, importKey(a)); n != 1 {
		t.Errorf("%d imports queued after enabling", n)
	}
}

// TestMapNorm: the folding of names for the suggestions (09 5.1).
func TestMapNorm(t *testing.T) {
	for in, want := range map[string][2]string{
		"DE: Das Erste HD":     {"das erste", "de"},
		"|CH| SRF 1 FHD":       {"srf 1", "ch"},
		"CH | SRF zwei":        {"srf zwei", "ch"},
		"UK: BBC One":          {"bbc one", "gb"},
		"RTL +1 (HEVC)":        {"rtl +1", ""},
		"Télé Zürich [4K] raw": {"tele zurich", ""},
		"RTL 2":                {"rtl 2", ""},
	} {
		core, country := mapNorm(in)
		if core != want[0] || country != want[1] {
			t.Errorf("%q: %q %q, want %q", in, core, country, want)
		}
	}
	if c := mapIDCountry("SRF1.ch"); c != "ch" {
		t.Errorf("id country %q", c)
	}
	if mapCountryClash("de", "") || !mapCountryClash("de", "at") {
		t.Error("country clash")
	}
}

// C3 of the review of stage 2: every change of a mapping outside an import tells the listeners of
// OnMappingChanged (the reconcile of the reminders): a new shift, mode none, a removed mapping and
// the automatic mapping after the catalogue (tvg-shift of a list, a merge).
func TestMapChangeTellsTheReminders(t *testing.T) {
	h, m := newMapHarness(t)
	list := h.mapLiveSource("m3u_url")
	a := h.urlSource("A", h.put("/a.xml", mapGuide([2]string{"ch-001.invalid", "Eins"})))
	c1 := h.mapChannel("Eins", list, "ch-001.invalid")
	h.importNow(a, payload{Trigger: triggerManual})
	var told []int64
	h.svc.OnMappingChanged(func(_ context.Context, id int64) { told = append(told, id) })
	steps := []struct {
		name string
		do   func() error
	}{
		{"shift", func() error {
			_, err := m.SetEPGMapping(h.ctx, c1, model.LiveEPGMappingWrite{Mode: mapManual, EPGSourceID: &a, XMLTVID: impPtr("ch-001.invalid"),
				ShiftMinutes: impPtr(30)})
			return err
		}},
		{"none", func() error {
			_, err := m.SetEPGMapping(h.ctx, c1, model.LiveEPGMappingWrite{Mode: mapNone})
			return err
		}},
		{"removed", func() error { return m.RemoveEPGMapping(h.ctx, c1) }},
		{"catalogue", func() error { return m.afterCatalog(h.ctx, 0) }},
	}
	for i, st := range steps {
		if err := st.do(); err != nil {
			t.Fatalf("%s: %v", st.name, err)
		}
		if len(told) != i+1 {
			t.Fatalf("%s: told %v", st.name, told)
		}
	}
	if told[0] != a {
		t.Errorf("the shift named source %d, want %d", told[0], a)
	}
}
