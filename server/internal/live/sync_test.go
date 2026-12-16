package live

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The sync of package 14.2 (plan 20.3.4, tests of 20.3.9): the channel list of the source follows
// the list, the offer only for new entries of chosen groups.

// syncList builds a list from entries "group/name" or "group/name/number"; the tvg-id, the stable
// key, is the name in lower case without spaces.
func syncList(entries ...string) string {
	var b strings.Builder
	b.WriteString("#EXTM3U url-tvg=\"http://198.51.100.9/epg.xml\"\n")
	for _, e := range entries {
		parts := strings.Split(e, "/")
		id := strings.ToLower(strings.ReplaceAll(parts[1], " ", ""))
		number := ""
		if len(parts) > 2 {
			number = " tvg-chno=\"" + parts[2] + "\""
		}
		fmt.Fprintf(&b, "#EXTINF:-1 tvg-id=%q%s group-title=%q,%s\nhttp://198.51.100.9/live/u/pw-FAKE/%s.ts\n", id, number, parts[0], parts[1], id)
	}
	return b.String()
}

// text returns the one value of a query as text ("" for NULL).
func (e *env) text(query string, args ...any) string {
	e.t.Helper()
	var s sql.NullString
	if err := e.db.Read.QueryRowContext(e.t.Context(), query, args...).Scan(&s); err != nil {
		e.t.Fatalf("%s: %v", query, err)
	}
	return s.String
}

// report reads the stored result of the last sync of a source, nil for none.
func (e *env) report(sourceID int64) *model.LiveSyncReport {
	e.t.Helper()
	raw := e.text(`SELECT sync_report FROM live_sources WHERE id = ?`, sourceID)
	if raw == "" {
		return nil
	}
	var r model.LiveSyncReport
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		e.t.Fatalf("report %s: %v", raw, err)
	}
	return &r
}

// refresh syncs a source by hand with a list and fails the test on an error.
func (e *env) refresh(sourceID int64, list string) model.LiveSyncResult {
	e.t.Helper()
	e.answer().set(listAddress, list)
	res, err := e.s.RefreshSource(e.t.Context(), sourceID, false)
	if err != nil {
		e.t.Fatalf("sync: %v", err)
	}
	return res
}

// offerEntry puts the entry of a name into the offer as a single mark would (package 14.3 does it
// through the channel list; here a plain row).
func (e *env) offerByName(name string) {
	e.t.Helper()
	if _, err := e.db.Write.Exec(`INSERT INTO live_channels (source_id, source_key, entry_id, name, stream_url_enc, enabled, created_at)
		SELECT source_id, source_key, id, name, stream_url_enc, 1, 1 FROM live_source_entries WHERE name = ?`, name); err != nil {
		e.t.Fatal(err)
	}
}

// TestSyncChosenGroupFollows: a new entry of a chosen group comes into the offer, switched on, with
// its number from the list (9.3), at the end of the target of its group; the sync queues the load of
// every programme source.
func TestSyncChosenGroupFollows(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	e.answer().set(listAddress, tvList)
	src := e.createList("Anbieter", listAddress, model.LiveSourceInput{})
	groups, err := e.s.ListGroups(t.Context())
	if err != nil || len(groups) != 2 {
		t.Fatalf("groups %+v %v", groups, err)
	}
	e.s.o.queue = jobs.NewQueue(e.db.Write, time.Now)
	res := e.refresh(src.ID, tvList+syncList("Schweiz/RSI/30", "Schweiz/RTS"))
	if res.Added != 2 || res.Offered != 2 || res.Changed != 0 {
		t.Fatalf("sync %+v", res)
	}
	if got := e.text(`SELECT group_concat(c.name || ':' || c.enabled || ':' || c.number || ':' || e.is_new, ' ') FROM
		(SELECT * FROM live_channels ORDER BY id) AS c JOIN live_source_entries AS e ON e.id = c.entry_id WHERE c.name IN ('RSI', 'RTS')`); got != "RSI:1:30:0 RTS:1:31:0" {
		t.Fatalf("new channels %s", got)
	}
	order := groupOrder(t, e, groups[0].ID)
	if got := e.text(`SELECT group_concat(name, ',') FROM live_channels WHERE id IN (?, ?)`, order[len(order)-2], order[len(order)-1]); got != "RSI,RTS" {
		t.Fatalf("end of «Schweiz» %s", got)
	}
	if got := e.text(`SELECT count(*) FROM jobs WHERE type = ?`, JobEpgLoad); got != "1" {
		t.Fatalf("programme loads queued %s, want 1 (the source of the list's url-tvg)", got)
	}
	// A sync that brings nothing in queues no load.
	if _, err := e.db.Write.Exec(`DELETE FROM jobs`); err != nil {
		t.Fatal(err)
	}
	e.refresh(src.ID, tvList+syncList("Schweiz/RSI/30", "Schweiz/RTS"))
	if got := e.text(`SELECT count(*) FROM jobs WHERE type = ?`, JobEpgLoad); got != "0" {
		t.Fatalf("programme loads after a sync without new channels %s", got)
	}
}

// TestSyncKeepsExceptions: an entry of a chosen group taken out of the offer does not come back,
// also when the source changes it.
func TestSyncKeepsExceptions(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	e.answer().set(listAddress, tvList)
	src := e.createList("Anbieter", listAddress, model.LiveSourceInput{})
	if _, err := e.db.Write.Exec(`DELETE FROM live_channels WHERE name = 'SRF zwei'`); err != nil {
		t.Fatal(err)
	}
	if res := e.refresh(src.ID, tvList); res.Added+res.Changed+res.Offered != 0 {
		t.Fatalf("same list: %+v", res)
	}
	res := e.refresh(src.ID, strings.Replace(tvList, "SRF zwei", "SRF 2", 1))
	if res.Changed != 1 || res.Offered != 0 {
		t.Fatalf("changed entry: %+v", res)
	}
	if got := e.text(`SELECT e.name || ':' || e.is_new || ':' || count(c.id) FROM live_source_entries AS e
		LEFT JOIN live_channels AS c ON c.entry_id = e.id WHERE e.source_key = 'id:srf2.ch'`); got != "SRF 2:0:0" {
		t.Fatalf("exception %s", got)
	}
}

// TestSyncMarkedGroupDoesNotFollow: a new entry of a group that is not chosen but has entries in the
// offer («teils markiert») stays in the channel list, «neu».
func TestSyncMarkedGroupDoesNotFollow(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	e.answer().set(listAddress, tvList)
	disabled := []string{"Deutschland"}
	src := e.createList("Anbieter", listAddress, model.LiveSourceInput{DisabledGroups: &disabled})
	e.offerByName("ZDF")
	res := e.refresh(src.ID, tvList+syncList("Deutschland/3sat"))
	if res.Added != 1 || res.Offered != 0 {
		t.Fatalf("sync %+v", res)
	}
	if got := e.text(`SELECT e.is_new || ':' || count(c.id) FROM live_source_entries AS e LEFT JOIN live_channels AS c ON c.entry_id = e.id
		WHERE e.name = '3sat'`); got != "1:0" {
		t.Fatalf("3sat %s", got)
	}
	if r := e.report(src.ID); r == nil || r.NewMarked == nil || r.NewMarked.Channels != 1 || r.NewChosen != nil || r.NewOther != nil {
		t.Fatalf("report %+v", r)
	}
}

// TestSyncNewGroupOnlyInList: a new group of the source is «neu» and not chosen, its entries are «neu»
// and nothing comes into the offer.
func TestSyncNewGroupOnlyInList(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	e.answer().set(listAddress, tvList)
	src := e.createList("Anbieter", listAddress, model.LiveSourceInput{})
	groups := groupNames(t, e)
	res := e.refresh(src.ID, tvList+syncList("Kino/Kino 1", "Kino/Kino 2"))
	if res.Added != 2 || res.Offered != 0 {
		t.Fatalf("sync %+v", res)
	}
	if got := e.text(`SELECT chosen || ':' || is_new || ':' || coalesce(group_id, '-') || ':' || coalesce(group_name, '-') FROM live_source_groups WHERE title = 'Kino'`); got != "0:1:-:-" {
		t.Fatalf("new group %s", got)
	}
	if got := e.text(`SELECT group_concat(e.is_new, '') || ':' || count(c.id) FROM live_source_entries AS e
		LEFT JOIN live_channels AS c ON c.entry_id = e.id WHERE e.name LIKE 'Kino %'`); got != "11:0" {
		t.Fatalf("entries of the new group %s", got)
	}
	if got := groupNames(t, e); got != groups {
		t.Fatalf("groups %s, want %s", got, groups)
	}
}

// TestSyncRecreatesDeletedGroup: a new channel of a chosen group whose target was deleted goes into
// a group of the stored name made again at the end with this source as its origin (9.3), or into a
// group of that name without regard to case; a group without target and name puts it in no group.
func TestSyncRecreatesDeletedGroup(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	ctx := t.Context()
	first := syncList("Schweiz/SRF 1/1", "Deutschland/ZDF/20", "Sport/Sport 1/30")
	e.answer().set(listAddress, first)
	src := e.createList("Anbieter", listAddress, model.LiveSourceInput{})
	groups, err := e.s.ListGroups(ctx)
	if err != nil || len(groups) != 3 {
		t.Fatalf("groups %+v %v", groups, err)
	}
	for _, g := range groups[:2] {
		if err := e.s.DeleteGroup(ctx, g.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.s.CreateGroup(ctx, "SCHWEIZ"); err != nil {
		t.Fatal(err)
	}
	// «Keine Gruppe»: the target of «Sport» is neither a group nor a name.
	if _, err := e.db.Write.Exec(`UPDATE live_source_groups SET group_id = NULL, group_name = NULL WHERE title = 'Sport'`); err != nil {
		t.Fatal(err)
	}
	res := e.refresh(src.ID, first+syncList("Schweiz/RSI", "Deutschland/3sat", "Sport/Sport 2"))
	if res.Offered != 3 {
		t.Fatalf("sync %+v", res)
	}
	if got := groupNames(t, e); got != "Sport:1,SCHWEIZ:1,Deutschland:1" {
		t.Fatalf("groups %s", got)
	}
	if got := e.text(`SELECT group_concat(g.name || ':' || coalesce(g.origin_source_id, '-'), ' ') FROM live_source_groups AS sg
		JOIN live_groups AS g ON g.id = sg.group_id WHERE sg.title IN ('Schweiz', 'Deutschland')`); got != fmt.Sprintf("SCHWEIZ:- Deutschland:%d", src.ID) {
		t.Fatalf("targets %s", got)
	}
	if got := e.text(`SELECT count(*) FROM live_channel_groups AS cg JOIN live_channels AS c ON c.id = cg.channel_id WHERE c.name = 'Sport 2'`); got != "0" {
		t.Fatalf("Sport 2 in %s groups, want none", got)
	}
}

// TestSyncMissingRemovedAfter14Days: an entry and its channel missing in the source are marked and
// gone after 14 days, also when their whole group is gone (the group of the source goes too); one
// that comes back before is as it was.
func TestSyncMissingRemovedAfter14Days(t *testing.T) {
	e := newEnv(t, false)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	e.s.now = func() time.Time { return now }
	e.start()
	whole := syncList("A/A 1/1", "B/B 1/2", "B/B 2/3", "B/B 3/4", "B/B 4/5")
	e.answer().set(listAddress, whole)
	src := e.createList("Anbieter", listAddress, model.LiveSourceInput{})
	if _, err := e.db.Write.Exec(`UPDATE live_channels SET own_name = 'Eigen' WHERE name = 'B 4'`); err != nil {
		t.Fatal(err)
	}
	without := syncList("B/B 1/2", "B/B 2/3", "B/B 3/4")
	if res := e.refresh(src.ID, without); res.Missing != 2 {
		t.Fatalf("sync %+v", res)
	}
	if got := e.text(`SELECT group_concat(e.name || ':' || (e.missing_since = c.missing_since), ' ') FROM live_source_entries AS e
		JOIN live_channels AS c ON c.entry_id = e.id WHERE e.missing_since IS NOT NULL`); got != "A 1:1 B 4:1" {
		t.Fatalf("missing %s", got)
	}
	// B 4 is back after 13 days, as before.
	now = now.Add(13 * 24 * time.Hour)
	if res := e.refresh(src.ID, without+syncList("B/B 4/5")); res.Changed != 1 || res.Added != 0 {
		t.Fatalf("back: %+v", res)
	}
	if got := e.text(`SELECT coalesce(c.own_name, '') || ':' || c.number || ':' || coalesce(c.missing_since, 'none') || ':' || coalesce(e.missing_since, 'none')
		FROM live_channels AS c JOIN live_source_entries AS e ON e.id = c.entry_id WHERE c.name = 'B 4'`); got != "Eigen:5:none:none" {
		t.Fatalf("B 4 back %s", got)
	}
	// A day and a minute later A 1 is missing for 14 days: the daily removal takes entry, channel
	// and the group A of the source.
	now = now.Add(24*time.Hour + time.Minute)
	e.s.pruneMissing(t.Context())
	if got := e.text(`SELECT (SELECT count(*) FROM live_source_entries WHERE name = 'A 1') || (SELECT count(*) FROM live_channels WHERE name = 'A 1') ||
		(SELECT group_concat(title, ',') FROM live_source_groups)`); got != "00B" {
		t.Fatalf("after 14 days %s", got)
	}
	if got, err := e.s.getSource(t.Context(), src.ID); err != nil || got.ChannelCount != 4 {
		t.Fatalf("source %+v %v", got, err)
	}
}

// TestSyncProtectionCountsWholeList: the protection rule counts the entries of the channel list,
// not the channels in the offer; a refused sync writes no report.
func TestSyncProtectionCountsWholeList(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	e.answer().set(listAddress, tvList)
	src := e.createList("Anbieter", listAddress, model.LiveSourceInput{Choose: true})
	if src.ChannelCount != 0 {
		t.Fatalf("source %+v", src)
	}
	e.answer().set(listAddress, syncList("Schweiz/SRF 1/1", "Schweiz/SRF zwei/2"))
	res, err := e.s.RefreshSource(t.Context(), src.ID, false)
	if err != nil || res.Refused != model.LiveRefusedShrunk {
		t.Fatalf("two of five entries: %+v %v", res, err)
	}
	if r := e.report(src.ID); r != nil {
		t.Fatalf("report of a refused sync %+v", r)
	}
	if got := e.text(`SELECT count(*) FROM live_source_entries WHERE missing_since IS NULL`); got != "5" {
		t.Fatalf("entries after the refusal %s", got)
	}
}

// TestSyncCarriesSourceValues: a changed stream and logo address go to the entry and to its channel
// in the offer, the own values stay; an entry outside the offer takes them too.
func TestSyncCarriesSourceValues(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	e.answer().set(listAddress, tvList)
	disabled := []string{"Deutschland"}
	src := e.createList("Anbieter", listAddress, model.LiveSourceInput{DisabledGroups: &disabled})
	if _, err := e.db.Write.Exec(`UPDATE live_channels SET own_name = 'Eigen', number = 500 WHERE name = 'SRF 1'`); err != nil {
		t.Fatal(err)
	}
	changed := strings.NewReplacer(
		"tvg-id=\"srf1.ch\"", "tvg-id=\"srf1.ch\" tvg-logo=\"http://198.51.100.9/logo/srf1.png\"",
		"pw-FAKE/1.ts", "pw-FAKE/101.ts", "pw-FAKE/21.ts", "pw-FAKE/121.ts").Replace(tvList)
	if res := e.refresh(src.ID, changed); res.Changed != 2 || res.Added != 0 {
		t.Fatalf("sync %+v", res)
	}
	open := func(enc string) string {
		if enc == "" {
			return ""
		}
		v, err := e.s.keys.Decrypt(enc)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	var entryStream, entryLogo, chStream, chLogo, own string
	var number int
	if err := e.db.Read.QueryRow(`SELECT e.stream_url_enc, coalesce(e.logo_url_enc, ''), c.stream_url_enc, coalesce(c.logo_url_enc, ''), c.own_name, c.number
		FROM live_source_entries AS e JOIN live_channels AS c ON c.entry_id = e.id WHERE e.name = 'SRF 1'`).Scan(&entryStream, &entryLogo, &chStream, &chLogo, &own, &number); err != nil {
		t.Fatal(err)
	}
	want := []string{"http://198.51.100.9/live/u/pw-FAKE/101.ts", "http://198.51.100.9/logo/srf1.png"}
	if got := []string{open(entryStream), open(entryLogo)}; !reflect.DeepEqual(got, want) {
		t.Fatalf("entry %v", got)
	}
	if got := []string{open(chStream), open(chLogo)}; !reflect.DeepEqual(got, want) || own != "Eigen" || number != 500 {
		t.Fatalf("channel %v %s %d", got, own, number)
	}
	if got := open(e.text(`SELECT stream_url_enc FROM live_source_entries WHERE name = 'Arte'`)); got != "http://198.51.100.9/live/u/pw-FAKE/121.ts" {
		t.Fatalf("entry outside the offer %s", got)
	}
}

// TestSyncReport: the result of a sync by hand or by the schedule with its parts (at most three
// titles each), parts with nothing absent, «nichts Neues» as a report without parts, replaced by the
// next one; a closed report stays closed through a refused sync, which writes none.
func TestSyncReport(t *testing.T) {
	e := newEnv(t, false)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	e.s.now = func() time.Time { return now }
	e.start()
	e.answer().set(listAddress, tvList+syncList("Kino/Kino 1", "Musik/Musik 1"))
	disabled := []string{"Deutschland", "Kino"}
	src := e.createList("Anbieter", listAddress, model.LiveSourceInput{DisabledGroups: &disabled})
	if r := e.report(src.ID); r != nil {
		t.Fatalf("report after the first read %+v", r)
	}
	e.offerByName("ZDF") // «Deutschland» is partly marked
	without := strings.Replace(tvList, "#EXTINF:-1 group-title=\"Deutschland\",Arte\nhttp://198.51.100.9/live/u/pw-FAKE/21.ts\n", "", 1)
	list := without + syncList("Kino/Kino 1", "Musik/Musik 1", "Schweiz/RSI", "Deutschland/3sat", "Deutschland/Phoenix", "Kino/Kino 2",
		"N1/N1 a", "N2/N2 a", "N2/N2 b", "N3/N3 a", "N4/N4 a", "N5/N5 a")
	e.refresh(src.ID, list)
	want := model.LiveSyncReport{At: now, Scheduled: false,
		NewChosen: &model.LiveSyncPart{Channels: 1, Groups: []string{"Schweiz"}},
		NewMarked: &model.LiveSyncPart{Channels: 2, Groups: []string{"Deutschland"}},
		NewOther:  &model.LiveSyncPart{Channels: 1, Groups: []string{"Kino"}},
		NewGroups: &model.LiveSyncPart{Channels: 6, Groups: []string{"N1", "N2", "N3"}, MoreGroups: 2},
		Missing:   &model.LiveSyncPart{Channels: 1, Groups: []string{"Deutschland"}},
	}
	if r := e.report(src.ID); r == nil || !reflect.DeepEqual(*r, want) {
		t.Fatalf("report %+v, want %+v", r, want)
	}
	// Nothing new by the schedule: a report without parts replaces it.
	now = now.Add(time.Hour)
	if err := e.s.syncScheduled(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r := e.report(src.ID); r == nil || !reflect.DeepEqual(*r, model.LiveSyncReport{At: now, Scheduled: true}) {
		t.Fatalf("scheduled report %+v", r)
	}
	if raw := e.text(`SELECT sync_report FROM live_sources WHERE id = ?`, src.ID); strings.Contains(raw, "new") || strings.Contains(raw, "missing") {
		t.Fatalf("parts with nothing in %s", raw)
	}
	// Closed (package 14.4 clears it): a refused sync leaves it closed.
	if _, err := e.db.Write.Exec(`UPDATE live_sources SET sync_report = NULL WHERE id = ?`, src.ID); err != nil {
		t.Fatal(err)
	}
	e.answer().set(listAddress, "#EXTM3U\n")
	if res, err := e.s.RefreshSource(t.Context(), src.ID, false); err != nil || res.Refused != model.LiveRefusedEmpty {
		t.Fatalf("empty list: %+v %v", res, err)
	}
	if r := e.report(src.ID); r != nil {
		t.Fatalf("report after a refusal %+v", r)
	}
}

// TestCreateSourceTakeAllOrChoose: «Alles übernehmen» chooses every group (but the disabled ones)
// and brings all their entries in, each into the group of its suggested name (an existing one
// without regard to case, else a new one); «Auswählen …» chooses nothing and brings nothing in.
// Nothing is «neu» either way, also for a list from a file.
func TestCreateSourceTakeAllOrChoose(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	ctx := t.Context()
	if _, err := e.s.CreateGroup(ctx, "sport alpin"); err != nil {
		t.Fatal(err)
	}
	list := syncList("CH| SPORT ALPIN/Alpin 1/1", "CH| SPORT ALPIN/Alpin 2/2", "DE| KINO HD/Kino 1/3", "/Ohne Gruppe/4")
	e.answer().set(listAddress, list)
	all := e.createList("Alles", listAddress, model.LiveSourceInput{})
	if all.ChannelCount != 4 {
		t.Fatalf("take all: %+v", all)
	}
	if got := groupNames(t, e); got != "sport alpin:2,Kino HD:1" {
		t.Fatalf("groups %s", got)
	}
	if got := e.text(`SELECT group_concat(title || '=' || chosen || is_new || ':' || coalesce(group_name, '-'), ' ') FROM
		(SELECT * FROM live_source_groups WHERE source_id = ? ORDER BY id)`, all.ID); got != "CH| SPORT ALPIN=10:Sport Alpin DE| KINO HD=10:Kino HD =10:-" {
		t.Fatalf("groups of the source %s", got)
	}

	e.answer().set("http://198.51.100.9/zwei.m3u", list)
	choose := e.createList("Auswahl", "http://198.51.100.9/zwei.m3u", model.LiveSourceInput{Choose: true})
	if choose.ChannelCount != 0 {
		t.Fatalf("choose: %+v", choose)
	}
	if got := e.text(`SELECT group_concat(chosen || is_new, ' ') FROM live_source_groups WHERE source_id = ?`, choose.ID); got != "00 00 00" {
		t.Fatalf("groups of the source %s", got)
	}
	if got := e.text(`SELECT count(*) || ':' || sum(is_new) FROM live_source_entries WHERE source_id = ?`, choose.ID); got != "4:0" {
		t.Fatalf("entries %s", got)
	}
	if got := groupNames(t, e); got != "sport alpin:2,Kino HD:1" {
		t.Fatalf("groups after «Auswählen» %s", got)
	}

	name := "Datei"
	file, err := e.s.CreateSourceFile(ctx, model.LiveSourceFile{Name: &name, File: strings.NewReader(list), Choose: true})
	if err != nil || file.ChannelCount != 0 {
		t.Fatalf("file: %+v %v", file, err)
	}
	if got := e.text(`SELECT sum(is_new) + (SELECT sum(chosen + is_new) FROM live_source_groups WHERE source_id = ?) FROM live_source_entries WHERE source_id = ?`, file.ID, file.ID); got != "0" {
		t.Fatalf("file: chosen or «neu» %s", got)
	}
}

// TestNewLifecycleSync is the part of TestNewLifecycle (20.3.9) the sync owns: «neu» only after a
// sync, never at the first read; a group is «neu» with its entries; no deadline ends it (the clock
// far ahead).
func TestNewLifecycleSync(t *testing.T) {
	e := newEnv(t, false)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	e.s.now = func() time.Time { return now }
	e.start()
	e.answer().set(listAddress, tvList)
	src := e.createList("Anbieter", listAddress, model.LiveSourceInput{})
	newOnes := `SELECT (SELECT coalesce(group_concat(name, ','), '') FROM (SELECT name FROM live_source_entries WHERE is_new = 1 ORDER BY id)) || ';' ||
		(SELECT coalesce(group_concat(title, ','), '') FROM (SELECT title FROM live_source_groups WHERE is_new = 1 ORDER BY id))`
	if got := e.text(newOnes); got != ";" {
		t.Fatalf("«neu» after the first read %s", got)
	}
	list := tvList + syncList("Kino/Kino 1", "Deutschland/3sat", "Schweiz/RSI")
	e.refresh(src.ID, list)
	if got := e.text(newOnes); got != "Kino 1;Kino" {
		t.Fatalf("«neu» after a sync %s", got)
	}
	now = now.AddDate(1, 0, 0)
	e.refresh(src.ID, list)
	if got := e.text(newOnes); got != "Kino 1;Kino" {
		t.Fatalf("«neu» a year later %s", got)
	}
}
