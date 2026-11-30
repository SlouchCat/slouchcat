package catalog

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The catalogue part of the EPG mapping (stage 2, 09 5): tvg-shift of a list into the mapping
// (Z-11), the offer of url-tvg (Z-6), the tombstone and take.epg of a merge. The mapping itself is
// package live/epg (mapping_test.go there).

// mapEPGSource adds an EPG source of kind file to slouchcat.db (its data would be in epg.db).
func (h *harness) mapEPGSource(name string) int64 {
	h.t.Helper()
	res, err := h.db.Write.ExecContext(h.ctx, `INSERT INTO live_epg_sources (kind, name, position, file_sha256, created_at, updated_at)
		VALUES ('file', ?, 0, ?, 1, 1)`, name, strings.Repeat("a", 64))
	if err != nil {
		h.t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

// mapRow is the mapping of a channel as a string ("" without one).
func (h *harness) mapRow(channelID int64) string {
	h.t.Helper()
	var mode, origin string
	var src sql.NullInt64
	var xmltv sql.NullString
	var shift int64
	err := h.db.Read.QueryRowContext(h.ctx, `SELECT mode, source_id, xmltv_id, shift_minutes, shift_origin FROM live_channel_epg WHERE channel_id = ?`,
		channelID).Scan(&mode, &src, &xmltv, &shift, &origin)
	if errors.Is(err, sql.ErrNoRows) {
		return ""
	}
	if err != nil {
		h.t.Fatal(err)
	}
	return strings.Join([]string{mode, xmltv.String, strconv.FormatInt(shift, 10), origin}, "|")
}

// TestMapListShift (Z-11, OT-28-39): tvg-shift of the list in hours is the shift of the mapping
// with origin list; a shift the administrator set stays; an entry without tvg-shift is 0 again.
func TestMapListShift(t *testing.T) {
	h := newHarness(t)
	list := func(extra string, shifts ...string) string {
		var b strings.Builder
		b.WriteString("#EXTM3U\n")
		for i, s := range shifts {
			attr := ""
			if s != "" {
				attr = ` tvg-shift="` + s + `"`
			}
			b.WriteString(`#EXTINF:-1 tvg-id="m` + strconv.Itoa(i+1) + `.invalid"` + attr + `,Sender ` + strconv.Itoa(i+1) + "\n" +
				streamBase + "/s/" + strconv.Itoa(i+1) + ".ts\n")
		}
		return b.String() + extra
	}
	src := h.createURLSource("L", h.put("/l.m3u", list("", "2", "-1.5", "1")))
	h.runImport(src.ID)
	ids := h.channelIDs(src.ID)
	epg := h.mapEPGSource("Guide")
	for i, tvg := range []string{"m1.invalid", "m2.invalid", "m3.invalid"} {
		origin, shift := "none", 0
		if i == 2 {
			origin, shift = "admin", 30
		}
		h.exec(`INSERT INTO live_channel_epg (channel_id, mode, reason, source_id, xmltv_id, shift_minutes, shift_origin, updated_at)
			VALUES (?, 'auto', 'tvg_id', ?, ?, ?, ?, 1)`, ids[tvg], epg, tvg, shift, origin)
	}
	// The next list changes the shifts; the first entry loses its tvg-shift.
	h.put("/l.m3u", list("#EXTINF:-1 tvg-id=\"m4.invalid\",Sender 4\n"+streamBase+"/s/4.ts\n", "", "-1.5", "-3"))
	h.runImport(src.ID)
	for tvg, want := range map[string]string{
		"m1.invalid": "auto|m1.invalid|0|none",
		"m2.invalid": "auto|m2.invalid|-90|list",
		"m3.invalid": "auto|m3.invalid|30|admin",
	} {
		if got := h.mapRow(ids[tvg]); got != want {
			t.Errorf("%s: %q, want %q", tvg, got, want)
		}
	}
	h.put("/l.m3u", list("", "4", "-1.5", "-3"))
	h.runImport(src.ID)
	if got := h.mapRow(ids["m1.invalid"]); got != "auto|m1.invalid|240|list" {
		t.Errorf("m1 again: %q", got)
	}
}

// TestMapOffer (Z-6, 09 2.1): the list names an XMLTV address; the source offers its site only,
// the whole address with its token is read again from the kept list and stored nowhere, and the
// offer goes once a url EPG source has the site or the list names none.
func TestMapOffer(t *testing.T) {
	h := newHarness(t)
	const guide = "https://epg.example.invalid:8443/guide.xml.gz?token=geheim"
	body := `#EXTM3U url-tvg="` + guide + `,https://zwei.example.invalid/g.xml"` + "\n" +
		"#EXTINF:-1 tvg-id=\"o1.invalid\",Sender 1\n" + streamBase + "/o/1.ts\n"
	src := h.createURLSource("L", h.put("/l.m3u", body))
	h.runImport(src.ID)
	got, err := h.svc.Source(h.ctx, src.ID)
	if err != nil || got.EPGOffer != "https://epg.example.invalid:8443" {
		t.Fatalf("offer %q %v", got.EPGOffer, err)
	}
	if u, err := h.svc.EPGOfferURL(h.ctx, src.ID); err != nil || u != guide {
		t.Fatalf("address %q %v", u, err)
	}
	if n := h.count(`SELECT count(*) FROM live_sources WHERE epg_offer_site LIKE '%geheim%'`); n != 0 {
		t.Fatal("the token of the address is stored")
	}
	h.exec(`INSERT INTO live_epg_sources (kind, name, position, url_enc, site, every_minutes, created_at, updated_at)
		VALUES ('url', 'Guide', 0, 'v1:x', 'https://epg.example.invalid:8443', 1440, 1, 1)`)
	if got, _ := h.svc.Source(h.ctx, src.ID); got.EPGOffer != "" {
		t.Errorf("offer %q although an EPG source has the site", got.EPGOffer)
	}
	h.put("/l.m3u", "#EXTM3U\n#EXTINF:-1 tvg-id=\"o1.invalid\",Sender 1\n"+streamBase+"/o/1.ts\n")
	h.runImport(src.ID)
	if _, err := h.svc.EPGOfferURL(h.ctx, src.ID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("address of a list without url-tvg: %v", err)
	}
	if n := h.count(`SELECT count(*) FROM live_sources WHERE epg_offer_site IS NOT NULL`); n != 0 {
		t.Errorf("%d offers left", n)
	}
	if _, err := h.svc.EPGOfferURL(h.ctx, 999); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown source: %v", err)
	}
}

// TestMapTombstone (07 3.5): a deleted channel loses its mapping, so the row never blocks it;
// AdminLiveChannel.epg shows the mapping before.
func TestMapTombstone(t *testing.T) {
	h := newHarness(t)
	src := h.createURLSource("L", h.put("/l.m3u", m3u(streamBase, 2, nil)))
	h.runImport(src.ID)
	epg := h.mapEPGSource("Guide")
	var ch int64
	for _, id := range h.channelIDs(src.ID) {
		ch = id
	}
	h.exec(`INSERT INTO live_channel_epg (channel_id, mode, reason, source_id, xmltv_id, updated_at) VALUES (?, 'manual', 'admin', ?, 'x.invalid', 1)`, ch, epg)
	c, err := h.svc.AdminChannel(h.ctx, ch)
	if err != nil || c.EPG == nil || c.EPG.Mode != "manual" || c.EPG.SourceName != "Guide" || c.EPG.XMLTVID != "x.invalid" {
		t.Fatalf("AdminLiveChannel.epg %+v %v", c.EPG, err)
	}
	if err := h.svc.DeleteSource(h.ctx, src.ID, true, ptr(0)); err != nil { // its orphaned channels go too
		t.Fatal(err)
	}
	if n := h.count(`SELECT count(*) FROM live_channels WHERE id = ? AND deleted_at IS NOT NULL`, ch); n != 1 {
		t.Fatal("the channel is no tombstone")
	}
	if got := h.mapRow(ch); got != "" {
		t.Fatalf("mapping of a tombstone: %q", got)
	}
}

// TestMapMergeTakeEPG (1b B-10, «Programmdaten von»): the channel that stays takes the mapping of
// the channel take.epg names, or none; without take.epg it keeps its own. The automatic mapping is
// told with the source of the mapping that stays.
func TestMapMergeTakeEPG(t *testing.T) {
	h := newHarness(t)
	var mu sync.Mutex
	var told []int64
	h.svc.OnEPGMapping(func(_ context.Context, id int64) {
		mu.Lock()
		told = append(told, id)
		mu.Unlock()
	})
	src := h.createURLSource("L", h.put("/l.m3u", m3u(streamBase, 6, nil)))
	h.runImport(src.ID)
	ids := h.channelIDs(src.ID)
	ch := func(i int) int64 { return ids["s00"+strconv.Itoa(i)+".invalid"] }
	epg := h.mapEPGSource("Guide")
	mapTo := func(c int64, xmltv string) {
		h.exec(`INSERT INTO live_channel_epg (channel_id, mode, reason, source_id, xmltv_id, shift_minutes, shift_origin, updated_at)
			VALUES (?, 'manual', 'admin', ?, ?, 15, 'admin', 1)`, c, epg, xmltv)
	}
	mapTo(ch(1), "eins.invalid")
	mapTo(ch(2), "zwei.invalid")
	mapTo(ch(3), "drei.invalid")
	mapTo(ch(5), "fuenf.invalid")
	mu.Lock()
	told = nil
	mu.Unlock()

	var verr *model.ValidationError
	if _, err := h.svc.MergeChannels(h.ctx, model.LiveMergeRequest{KeepID: ch(1), MergeIDs: []int64{ch(2)}, TakeEPG: ch(4)}, ptr(0)); !errors.As(err, &verr) {
		t.Fatalf("take.epg outside the channels: %v", err)
	}
	// take.epg: channel 1 takes the mapping of channel 2.
	got, err := h.svc.MergeChannels(h.ctx, model.LiveMergeRequest{KeepID: ch(1), MergeIDs: []int64{ch(2)}, TakeEPG: ch(2), UnionGroups: true}, ptr(0))
	if err != nil {
		t.Fatal(err)
	}
	if r := h.mapRow(ch(1)); r != "manual|zwei.invalid|15|admin" || got.EPG == nil || got.EPG.XMLTVID != "zwei.invalid" {
		t.Fatalf("kept %q, answer %+v", r, got.EPG)
	}
	if r := h.mapRow(ch(2)); r != "" {
		t.Fatalf("given up channel keeps %q", r)
	}
	// Without take.epg the one that stays keeps its own.
	if _, err := h.svc.MergeChannels(h.ctx, model.LiveMergeRequest{KeepID: ch(3), MergeIDs: []int64{ch(5)}, UnionGroups: true}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	if r := h.mapRow(ch(3)); r != "manual|drei.invalid|15|admin" {
		t.Fatalf("own mapping %q", r)
	}
	// take.epg of a channel without a mapping: none.
	if _, err := h.svc.MergeChannels(h.ctx, model.LiveMergeRequest{KeepID: ch(3), MergeIDs: []int64{ch(6)}, TakeEPG: ch(6), UnionGroups: true}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	if r := h.mapRow(ch(3)); r != "" {
		t.Fatalf("taken nothing, kept %q", r)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(told) != 3 || told[0] != epg || told[1] != epg || told[2] != 0 {
		t.Errorf("told %v, want [%d %d 0]", told, epg, epg)
	}
}
