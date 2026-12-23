package live

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The channel list of a source in the service (concept 31 package 14.3, plan 20.3.9). Every test
// starts from listFixture, made-up rows with addresses of .example hosts:
//
//	sources       1 list «Anbieter»; 2 programme source «Programm A»; 3 single address «Einzeln» (channel 1100, number 30)
//	channel       10 «Sport Alpin»: 1001, 1002, 1003; 20 «Favoriten»: 1004, 1005;
//	lists         21 «Kino»: 1004
//	source groups 1 «CH| SPORT ALPIN»; 2 «DE: Kino»; 3 «UK | News» new;
//	              4 without a title; 5 «FR: Films»; 6 «IT: Sport» new
//	entries       101 «CH: Sport 1 HD» (1001, nr 1, logo ok) · 102 «CH: Sport 2 FHD» (1002, nr 2) ·
//	              103 «CH: Sport Alpin backup» · 104 «CH: Sport 4K» (1003, nr 3, own name
//	              «Mein Sport», kept warm, mapped by hand) · 201 «DE: Kino Eins HD» (1004, nr 10) ·
//	              202 «DE: Kino Zwei» (new, tvg-id) · 203 «DE: Kino Drei SD» (missing) · 301 «UK: News 24»
//	              (new, logo) · 302 «UK: News +1» (new) · 401 «Lokal TV» (1005, nr 20) · 402 «Lokal Zwei» ·
//	              501 «FR: Film 1» · 502 «FR: Film 2» · 601 «IT: Sport 1» (new) · 602 «IT: Sport 2» (new)
//	favourites    profile 10 «P»: 1001, 1003
//
// The derived values (prefix, quality, backup) come from the backfill at start.
func listFixture(t *testing.T, opts ...Option) *env {
	t.Helper()
	e := newEnv(t, false, opts...)
	e.seedViewer()
	seal := func(v string) string {
		t.Helper()
		s, err := e.s.keys.Encrypt(v)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := e.db.Write.ExecContext(t.Context(), query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	exec(`INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at) VALUES
		(1, 'list', 'Anbieter', ?, 'http://liste.example', 1, 1), (2, 'guide', 'Programm A', ?, 'http://programm.example', 1, 1),
		(3, 'stream', 'Einzeln', ?, 'http://einzeln.example', 1, 1)`,
		seal("http://liste.example/tv.m3u"), seal("http://programm.example/epg.xml"), seal("http://einzeln.example/live.ts"))
	exec(`INSERT INTO live_groups (id, name, position, created_at) VALUES
		(10, 'Sport Alpin', 0, 1), (20, 'Favoriten', 1, 1), (21, 'Kino', 2, 1)`)
	exec(`INSERT INTO live_source_groups (id, source_id, title, prefix, is_new, created_at) VALUES
		(1, 1, 'CH| SPORT ALPIN', 'CH', 0, 1), (2, 1, 'DE: Kino', 'DE', 0, 1), (3, 1, 'UK | News', 'UK', 1, 1),
		(4, 1, '', '', 0, 1), (5, 1, 'FR: Films', 'FR', 0, 1), (6, 1, 'IT: Sport', 'IT', 1, 1)`)
	type entry struct {
		id, group      int64
		name           string
		isNew, missing bool
		logo           bool
		tvg            string
	}
	for _, en := range []entry{
		{101, 1, "CH: Sport 1 HD", false, false, true, ""}, {102, 1, "CH: Sport 2 FHD", false, false, false, ""},
		{103, 1, "CH: Sport Alpin backup", false, false, false, ""}, {104, 1, "CH: Sport 4K", false, false, false, ""},
		{201, 2, "DE: Kino Eins HD", false, false, false, ""}, {202, 2, "DE: Kino Zwei", true, false, false, "zwei.example"},
		{203, 2, "DE: Kino Drei SD", false, true, false, ""}, {301, 3, "UK: News 24", true, false, true, ""},
		{302, 3, "UK: News +1", true, false, false, ""}, {401, 4, "Lokal TV", false, false, false, ""},
		{402, 4, "Lokal Zwei", false, false, false, ""}, {501, 5, "FR: Film 1", false, false, false, ""},
		{502, 5, "FR: Film 2", false, false, false, ""}, {601, 6, "IT: Sport 1", true, false, false, ""},
		{602, 6, "IT: Sport 2", true, false, false, ""},
	} {
		var logo, tvg, missing any
		if en.logo {
			logo = seal("http://logos.example/" + strconv.FormatInt(en.id, 10) + ".png")
		}
		if en.tvg != "" {
			tvg = en.tvg
		}
		if en.missing { // recent: an entry missing for long is purged at start
			missing = time.Now().UnixMilli()
		}
		exec(`INSERT INTO live_source_entries (id, source_id, source_key, source_group_id, name, tvg_id, logo_url_enc, stream_url_enc,
			is_new, missing_since, created_at) VALUES (?, 1, ?, ?, ?, ?, ?, ?, ?, ?, 1)`,
			en.id, "k"+strconv.FormatInt(en.id, 10), en.group, en.name, tvg, logo,
			seal("http://liste.example/live/"+strconv.FormatInt(en.id, 10)+".ts"), boolInt(en.isNew), missing)
	}
	for _, c := range []struct {
		id, entry, number int64
	}{{1001, 101, 1}, {1002, 102, 2}, {1003, 104, 3}, {1004, 201, 10}, {1005, 401, 20}} {
		exec(`INSERT INTO live_channels (id, source_id, entry_id, source_key, name, number, logo_url_enc, stream_url_enc, created_at)
			SELECT ?, 1, id, source_key, name, ?, logo_url_enc, stream_url_enc, 1 FROM live_source_entries WHERE id = ?`, c.id, c.number, c.entry)
	}
	exec(`INSERT INTO live_channels (id, source_id, source_key, name, number, stream_url_enc, created_at) VALUES (1100, 3, 'stream', 'Einzeln', 30, ?, 1)`,
		seal("http://einzeln.example/live.ts"))
	exec(`UPDATE live_channels SET logo_state = 'ok', logo_hash = 'fit-1' WHERE id = 1001`)
	// The programme channel of the mapping by hand is there, so a load in the background keeps it.
	exec(`INSERT INTO live_epg_channels (source_id, epg_channel_id, names) VALUES (2, 'sport.example', '["Sport"]')`)
	exec(`UPDATE live_channels SET own_name = 'Mein Sport', keep_warm = 1, epg_mode = 'manual', epg_source_id = 2,
		epg_channel_id = 'sport.example' WHERE id = 1003`)
	exec(`INSERT INTO live_channel_groups (channel_id, group_id, position) VALUES
		(1001, 10, 0), (1002, 10, 1), (1003, 10, 2), (1004, 20, 0), (1005, 20, 1), (1004, 21, 0)`)
	exec(`INSERT INTO live_favorites (profile_id, channel_id) VALUES (10, 1001), (10, 1003)`)
	e.start()
	return e
}

func dbExec(t *testing.T, e *env, query string, args ...any) {
	t.Helper()
	if _, err := e.db.Write.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

// seedRecordings adds recordings and series rules of two accounts to listFixture: four count (planned,
// waiting, running), a completed and a deleted one do not.
func seedRecordings(t *testing.T, e *env) {
	t.Helper()
	dbExec(t, e, `INSERT INTO accounts (id, email, password_hash, role, max_rating, all_libraries, created_at, updated_at, live_tv)
		VALUES (2, 'b@b.c', 'x', 'user', 18, 1, 0, 0, 1)`)
	for i, r := range []struct {
		account, channel int64
		state            string
		reason           any
		deleting         int
	}{{1, 1001, "planned", nil, 0}, {2, 1001, "recording", nil, 0}, {1, 1003, "waiting", "no_slot", 0}, {2, 1004, "planned", nil, 0},
		{1, 1002, "completed", nil, 0}, {1, 1002, "planned", nil, 1}} {
		dbExec(t, e, `INSERT INTO recordings (public_id, account_id, kind, sandbox_origin, channel_id, channel_name, home_only, air_start,
			air_end, window_start, window_end, state, reason, deleting, created_at, updated_at)
			VALUES (?, ?, 'instant', 0, ?, 'x', 0, 1, 2, 1, 2, ?, ?, ?, 1, 1)`,
			fmt.Sprintf("%026d", i), r.account, r.channel, r.state, r.reason, r.deleting)
	}
	for i, r := range [][2]int64{{1, 1003}, {2, 1004}, {1, 1005}} {
		dbExec(t, e, `INSERT INTO recording_rules (public_id, account_id, sandbox_origin, channel_id, channel_name, title, series_key, created_at,
			updated_at) VALUES (?, ?, 0, ?, 'x', 'Serie', ?, 1, 1)`, fmt.Sprintf("%026d", i), r[0], r[1], strings.Repeat("a", 32))
	}
}

// listVersion returns the list_version of a source, as the page of its channel list shows it.
func listVersion(t *testing.T, e *env, sourceID int64) int64 {
	t.Helper()
	v, err := strconv.ParseInt(sqlText(t, e, `SELECT list_version FROM live_sources WHERE id = ?`, sourceID), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// sqlText returns the one value of a query as text.
func sqlText(t *testing.T, e *env, query string, args ...any) string {
	t.Helper()
	var s string
	if err := e.db.Read.QueryRowContext(t.Context(), query, args...).Scan(&s); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return s
}

// TestListSearchWords: several words all have to match, «-word» excludes, without regard to case, in
// the name from the source, the own name, the title of the group of the source and the channel lists.
func TestListSearchWords(t *testing.T) {
	e := listFixture(t)
	for q, want := range map[string][]int64{
		"kino -zwei":   {201},                // the group title «DE: Kino» matches every entry of it; 203 is missing
		"KINO eins":    {201},                // without regard to case
		"alpin":        {101, 102, 103, 104}, // the title of the group of the source
		"sport -alpin": {601, 602},           // the title excludes every entry of group 1
		"favoriten":    {201, 401},           // a channel list of the channel
		"mein":         {104},                // the own name
	} {
		var got []int64
		for _, r := range search(t, e, model.LiveEntrySearch{Q: q, IDsOnly: true}).Refs {
			got = append(got, r.EntryID)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", q, got, want)
		}
	}
	if p := search(t, e, model.LiveEntrySearch{Q: "-"}); p.Matching != 14 { // a lone «-» is no word: everything
		t.Errorf("«-»: %d matches, want 14", p.Matching)
	}
}

// TestListStateKept: the state of a source in memory serves the next page and is renewed by a new
// list_version and after 10 minutes without a request.
func TestListStateKept(t *testing.T) {
	e := listFixture(t)
	total := func() int { return search(t, e, model.LiveEntrySearch{}).Total }
	if n := total(); n != 14 { // 203 is missing
		t.Fatalf("%d entries, want 14", n)
	}
	// An entry written behind the service's back: the state in memory still serves.
	dbExec(t, e, `INSERT INTO live_source_entries (id, source_id, source_key, source_group_id, name, stream_url_enc, created_at)
		VALUES (503, 1, 'k503', 5, 'FR: Film 3', 'x', 1)`)
	if n := total(); n != 14 {
		t.Fatalf("%d entries before the version changed, want the 14 in memory", n)
	}
	// A new list_version (as a sync writes it) renews it.
	dbExec(t, e, `UPDATE live_sources SET list_version = list_version + 1 WHERE id = 1`)
	if p := search(t, e, model.LiveEntrySearch{}); p.Total != 15 || p.ListVersion != 1 {
		t.Fatalf("after a new version: %d entries, version %d", p.Total, p.ListVersion)
	}
	// After 10 minutes without a request it is read again.
	dbExec(t, e, `DELETE FROM live_source_entries WHERE id = 503`)
	if n := total(); n != 15 {
		t.Fatalf("%d entries within 10 minutes", n)
	}
	later := time.Now().Add(listKeep)
	e.s.now = func() time.Time { return later }
	if n := total(); n != 14 {
		t.Fatalf("%d entries after 10 minutes", n)
	}
}

// TestPurgeRaisesListVersion: the daily purge of entries missing for 14 days raises the version of the
// source it touched.
func TestPurgeRaisesListVersion(t *testing.T) {
	e := listFixture(t)
	v := listVersion(t, e, 1)
	dbExec(t, e, `UPDATE live_source_entries SET missing_since = ? WHERE id = 203`, time.Now().Add(-15*24*time.Hour).UnixMilli())
	e.s.pruneMissing(t.Context())
	if got := sqlText(t, e, `SELECT count(*) FROM live_source_entries WHERE id = 203`); got != "0" {
		t.Fatalf("entry 203 not purged")
	}
	if got := listVersion(t, e, 1); got != v+1 {
		t.Fatalf("version %d after the purge, was %d", got, v)
	}
}

// TestTakeOutKeepsAndLoses: number, groups, keeping warm, favourites and the logo folder go; the own
// name and the mapping by hand stay on the entry and come back with it, on a new channel with a new
// number.
func TestTakeOutKeepsAndLoses(t *testing.T) {
	cache := t.TempDir()
	e := listFixture(t, WithCacheDir(cache))
	folder := filepath.Join(cache, "images", "live", "1003")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "logo.webp"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := e.s.TakeOutChannels(t.Context(), []int64{1003}, false)
	if err != nil || res.Channels != 1 || res.Skipped != 0 {
		t.Fatalf("take out: %+v %v", res, err)
	}
	if _, err := os.Stat(folder); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("logo folder: %v", err)
	}
	for query, want := range map[string]string{
		`SELECT count(*) FROM live_channels WHERE id = 1003`:                                                                      "0",
		`SELECT count(*) FROM live_channel_groups WHERE channel_id = 1003`:                                                        "0",
		`SELECT count(*) FROM live_favorites WHERE channel_id = 1003`:                                                             "0",
		`SELECT kept_own_name || ':' || kept_epg_source_id || ':' || kept_epg_channel_id FROM live_source_entries WHERE id = 104`: "Mein Sport:2:sport.example",
		`SELECT list_version FROM live_sources WHERE id = 1`:                                                                      "1",
	} {
		if got := sqlText(t, e, query); got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}
	if e.s.channelOf(1003) != nil {
		t.Error("the catalog still has the channel")
	}
	if back := saveLists(t, e, model.LiveListChange{LiveListKey: inList(10), Add: entryRefs(104)}); back.Added != 1 {
		t.Fatalf("back: %+v", back)
	}
	if got := sqlText(t, e, `SELECT (id <> 1003) || ':' || number || ':' || own_name || ':' || keep_warm || ':' || epg_mode || ':' ||
		epg_source_id || ':' || epg_channel_id FROM live_channels WHERE entry_id = 104`); got != "1:31:Mein Sport:0:manual:2:sport.example" {
		t.Errorf("channel back: %s", got)
	}
	if got := sqlText(t, e, `SELECT coalesce(kept_own_name, '-') || ':' || coalesce(kept_epg_source_id, '-') FROM live_source_entries WHERE id = 104`); got != "-:-" {
		t.Errorf("kept values after coming back: %s", got)
	}
}

// TestTakeOutStaysOut: the next sync does not bring back a channel taken out under «Alle Kanäle».
func TestTakeOutStaysOut(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	e.answer().set(listAddress, tvList)
	src := e.createList("Anbieter", listAddress, model.LiveSourceInput{})
	if _, err := e.s.TakeOutChannels(t.Context(), []int64{e.channelsOf(src.ID)["Alpen zwei"].id}, false); err != nil {
		t.Fatal(err)
	}
	e.refresh(src.ID, tvList)
	if e.channelsOf(src.ID)["Alpen zwei"] != nil {
		t.Fatal("the sync brought the channel back")
	}
}

// TestTakeOutKeepsEmptyGroups: channel lists stay when their last channel is taken out (concept 34,
// section 3 point 7). A single address is skipped and counted.
func TestTakeOutKeepsEmptyGroups(t *testing.T) {
	e := listFixture(t)
	res, err := e.s.TakeOutChannels(t.Context(), []int64{1001, 1002, 1003, 1004, 1005, 1100, 9999}, false)
	if err != nil || res.Channels != 5 || res.Skipped != 1 {
		t.Fatalf("take out: %+v %v", res, err)
	}
	for query, want := range map[string]string{
		`SELECT group_concat(name, ',') FROM (SELECT name FROM live_groups ORDER BY id)`: "Sport Alpin,Favoriten,Kino",
		`SELECT count(*) FROM live_channels`:                                             "1",
	} {
		if got := sqlText(t, e, query); got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}
	if res := saveLists(t, e, model.LiveListChange{LiveListKey: inList(10), Add: entryRefs(101, 102)}); res.Added != 2 {
		t.Errorf("list filled again: %+v", res)
	}
	wantMembers(t, e, 10, 101, 102)
}

// TestTakeOutEndsStreams: the fetch and the pause of a channel taken out end at once (the reload of
// the catalog, package 12 D9), and its reception with them.
func TestTakeOutEndsStreams(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPauseEnv(t)
		e.seedViewer()
		ctx := t.Context()
		var other int64
		if err := e.db.Read.QueryRowContext(ctx, `SELECT id FROM live_channels WHERE id <> ?`, e.ch).Scan(&other); err != nil {
			t.Fatal(err)
		}
		// Both channels get an entry of a group of their source (made up: the source has no list).
		for _, q := range []string{
			`INSERT INTO live_source_groups (id, source_id, title, created_at) SELECT 1, source_id, 'Gruppe', 1 FROM live_channels LIMIT 1`,
			`INSERT INTO live_source_entries (source_id, source_key, source_group_id, name, stream_url_enc, created_at)
				SELECT source_id, source_key, 1, name, stream_url_enc, 1 FROM live_channels`,
			`UPDATE live_channels SET entry_id = (SELECT e.id FROM live_source_entries AS e WHERE e.source_key = live_channels.source_key)`,
		} {
			if _, err := e.db.Write.ExecContext(ctx, q); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
		viewer := viewerSession(1, 1, 10)

		f := e.fetch(viewer, e.ch, playerHeader, "phone")
		f.waitData(t)
		if _, err := e.s.TakeOutChannels(ctx, []int64{e.ch}, false); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-f.done:
			if err != nil {
				t.Fatalf("fetch: %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("the fetch runs on")
		}
		settle()
		if n := e.receptions(); n != 0 {
			t.Fatalf("%d receptions after the take-out", n)
		}

		f = e.fetch(viewer, other, playerHeader, "phone")
		f.waitData(t)
		if _, err := e.setPause(viewer, other, "phone", model.LivePausePaused); err != nil {
			t.Fatal(err)
		}
		f.stop(t)
		settle()
		if e.s.pauseOf(playerKey{1, "phone"}, other) == nil {
			t.Fatal("no pause")
		}
		if _, err := e.s.TakeOutChannels(ctx, []int64{other}, false); err != nil {
			t.Fatal(err)
		}
		settle()
		if got := e.spools(); len(got) != 0 || e.receptions() != 0 || e.s.pauseOf(playerKey{1, "phone"}, other) != nil {
			t.Fatalf("after the take-out: %v, %d receptions", got, e.receptions())
		}
	})
}

// TestRemovalFacts: the dry run names the numbers, the channel lists, keeping warm, favourites, who
// is watching, the recordings of every profile, what stays stored and what stays in television, and
// changes nothing.
func TestRemovalFacts(t *testing.T) {
	e := listFixture(t)
	for i, ch := range []int64{1001, 1002} {
		e.s.vmu.Lock()
		e.s.viewers[&watcher{channelID: ch, seq: int64(i + 1), profile: model.Profile{Name: "Kind"}, cancel: func() {}}] = struct{}{}
		e.s.vmu.Unlock()
	}
	seedRecordings(t, e)
	res, err := e.s.TakeOutChannels(t.Context(), []int64{1001, 1002, 1003, 1004, 1100}, true)
	if err != nil || res.Channels != 4 || res.Skipped != 1 || res.Facts == nil {
		t.Fatalf("dry run: %+v %v", res, err)
	}
	f := *res.Facts
	check := func(what string, got, want any) {
		t.Helper()
		if !equalAny(got, want) {
			t.Errorf("%s: %v, want %v", what, got, want)
		}
	}
	check("channels", f.Channels, 4)
	check("watching", f.WatchingCount, 2)
	check("watching rows", len(f.Watching), 2)
	check("first viewer", f.Watching[0].ProfileName+"@"+f.Watching[0].ChannelName, "Kind@CH: Sport 1 HD")
	check("numbers", [3]int{f.Numbers, f.NumberLow, f.NumberHigh}, [3]int{4, 1, 10})
	check("channel lists", f.OwnGroups, []model.LiveGroupCount{{ID: 10, Name: "Sport Alpin", Channels: 3}, {ID: 20, Name: "Favoriten", Channels: 1},
		{ID: 21, Name: "Kino", Channels: 1}})
	check("channel lists count", f.OwnGroupsCount, 3)
	check("kept warm", f.KeepWarm, 1)
	check("favourites", [2]int{f.Favorites, f.FavoriteProfiles}, [2]int{2, 1})
	check("recordings", [2]int{f.Recordings, f.RecordingRules}, [2]int{4, 2})
	check("kept", [2]int{f.KeptNames, f.KeptMappings}, [2]int{1, 1})
	check("remaining", f.Remaining, []model.LiveRemovalRemaining{{SourceID: 1, SourceName: "Anbieter", Channels: 1,
		Groups: []model.LiveGroupCount{{ID: 20, Name: "Favoriten", Channels: 1}}}})
	if got := sqlText(t, e, `SELECT count(*) FROM live_channels`); got != "6" {
		t.Fatalf("the dry run took %s channels out", got)
	}
}

func equalAny(a, b any) bool {
	switch x := a.(type) {
	case []model.LiveGroupCount:
		return slices.Equal(x, b.([]model.LiveGroupCount))
	case []model.LiveRemovalRemaining:
		y := b.([]model.LiveRemovalRemaining)
		return len(x) == len(y) && slices.EqualFunc(x, y, func(p, q model.LiveRemovalRemaining) bool {
			return p.SourceID == q.SourceID && p.SourceName == q.SourceName && p.Channels == q.Channels && slices.Equal(p.Groups, q.Groups)
		})
	}
	return a == b
}

// TestNewLifecycle is the list's part of «neu» (the sync's part is TestNewLifecycleSync): it goes when the
// entry comes into the offer, or with «Nicht mehr zeigen», for all or by references;
// a group is new until it has no new entry or one of its entries is in the offer; no time limit.
func TestNewLifecycle(t *testing.T) {
	e := listFixture(t)
	newOnes := func() []int64 {
		out := []int64{}
		for _, r := range search(t, e, model.LiveEntrySearch{OnlyNew: true, IDsOnly: true}).Refs {
			out = append(out, r.EntryID)
		}
		return out
	}
	newGroups := func() string {
		return sqlText(t, e, `SELECT coalesce(group_concat(id, ','), '') FROM (SELECT id FROM live_source_groups WHERE is_new = 1 ORDER BY id)`)
	}
	if got := newOnes(); !slices.Equal(got, []int64{202, 301, 302, 601, 602}) || newGroups() != "3,6" {
		t.Fatalf("new at the start: %v, groups %s", got, newGroups())
	}
	// Taken over: 301 is no longer new, nor its group (an entry of it is in the offer).
	saveLists(t, e, model.LiveListChange{LiveListKey: inList(20), Add: entryRefs(301)})
	if got := newOnes(); !slices.Equal(got, []int64{202, 302, 601, 602}) || newGroups() != "6" {
		t.Fatalf("after taking 301: %v, groups %s", got, newGroups())
	}
	refs := func(ids ...int64) model.LiveSeenInput {
		return model.LiveSeenInput{ListVersion: listVersion(t, e, 1), Refs: entryRefs(ids...)}
	}
	if n, err := e.s.MarkSourceEntriesSeen(t.Context(), 1, refs(302)); err != nil || n != 1 {
		t.Fatalf("seen 302: %d %v", n, err)
	}
	// No references are none, not all; neither or both of all and refs, or a single address, is refused.
	if n, err := e.s.MarkSourceEntriesSeen(t.Context(), 1, refs()); err != nil || n != 0 {
		t.Fatalf("no references: %d %v", n, err)
	}
	both := refs(601)
	both.All = true
	for label, in := range map[string]model.LiveSeenInput{"neither": {ListVersion: 1}, "both": both,
		"single address": {ListVersion: 1, Refs: []model.LiveEntryRef{{ChannelID: 1}}}} {
		var invalid *model.ValidationError
		if _, err := e.s.MarkSourceEntriesSeen(t.Context(), 1, in); !errors.As(err, &invalid) {
			t.Errorf("%s: %v, want a validation error", label, err)
		}
	}
	// Group 6 stays new while one entry of it is.
	if n, err := e.s.MarkSourceEntriesSeen(t.Context(), 1, refs(601)); err != nil || n != 1 || newGroups() != "6" {
		t.Fatalf("seen 601: %d %v, groups %s", n, err, newGroups())
	}
	if n, err := e.s.MarkSourceEntriesSeen(t.Context(), 1, refs(602, 101)); err != nil || n != 1 || newGroups() != "" {
		t.Fatalf("seen 602: %d %v, groups %s", n, err, newGroups())
	}
	// No time limit: a year later 202 is still new.
	later := time.Now().AddDate(1, 0, 0)
	e.s.now = func() time.Time { return later }
	if got := newOnes(); !slices.Equal(got, []int64{202}) {
		t.Fatalf("a year later: %v", got)
	}
	all := model.LiveSeenInput{ListVersion: listVersion(t, e, 1), All: true}
	if n, err := e.s.MarkSourceEntriesSeen(t.Context(), 1, all); err != nil || n != 1 || len(newOnes()) != 0 {
		t.Fatalf("all seen: %d %v, new %v", n, err, newOnes())
	}
	if _, err := e.s.MarkSourceEntriesSeen(t.Context(), 3, refs(1)); !errors.Is(err, model.ErrLiveNoSourceList) {
		t.Errorf("single address: %v", err)
	}
}

// TestUnderway: since the newest channels with their logos; the state of every programme source
// (waiting before its first load or while a job waits, loading with its progress while it downloads
// or its job runs, failed, done); the logos due for the whole offer.
func TestUnderway(t *testing.T) {
	e := listFixture(t)
	queue := jobs.NewQueue(e.db.Write, nil)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := e.db.Write.ExecContext(t.Context(), query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	exec(`INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at, sync_at, sync_result) VALUES
		(4, 'guide', 'Programm B', 'x', 'http://b.example', 1, 1, 5, 'failed'), (5, 'guide', 'Programm C', 'x', 'http://c.example', 1, 1, 5, 'ok')`)
	states := func() string {
		t.Helper()
		u, err := e.s.Underway(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		for _, g := range u.Guides {
			b.WriteString(g.Name[len(g.Name)-1:] + "=" + g.State)
			if g.Progress != nil {
				b.WriteString("@" + strconv.FormatFloat(*g.Progress, 'f', 2, 64))
			}
			b.WriteString(" ")
		}
		return strings.TrimSpace(b.String())
	}
	if got := states(); got != "A=waiting B=failed C=done" {
		t.Fatalf("states before %s", got)
	}
	// A download of C with a known size: loading with its share.
	body, done := e.s.guideProg.track(5, 200, strings.NewReader(strings.Repeat("x", 200)))
	if _, err := body.Read(make([]byte, 50)); err != nil {
		t.Fatal(err)
	}
	if got := states(); got != "A=waiting B=failed C=loading@0.25" {
		t.Fatalf("states while C downloads %s", got)
	}
	done()

	// The time of the service stays near the real one: with a far one, a prune of the service's loop
	// that runs late takes entry 203 as missing for long and removes it. Whole milliseconds, as the database keeps them.
	at := time.UnixMilli(time.Now().UnixMilli())
	e.s.now = func() time.Time { return at }
	e.s.o.queue = queue
	if res := saveLists(t, e, model.LiveListChange{LiveListKey: inList(20), Add: entryRefs(301, 302)}); res.Added != 2 {
		t.Fatalf("saved: %+v", res)
	}
	u, err := e.s.Underway(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// 301 names a logo (being fetched), 302 none; 1001 has its logo, so only 301 is due.
	if !u.Since.Equal(at) || u.Channels != 2 || u.Logos != (model.LiveLogoCounts{Pending: 1, None: 1}) || u.LogosOutstanding != 1 {
		t.Fatalf("underway %+v", u)
	}
	// Saving queued a load of every programme source: all wait, then all load.
	if got := states(); got != "A=waiting B=waiting C=waiting" {
		t.Fatalf("states after saving %s", got)
	}
	j, err := queue.Claim(t.Context(), "w", []string{JobEpgLoad})
	if err != nil || j == nil {
		t.Fatalf("claim: %v %v", j, err)
	}
	if got := states(); got != "A=loading B=loading C=loading" {
		t.Fatalf("states with job %s running: %s", j.Payload, got)
	}
	// Switched off, the channel of 301 is no longer fetched: its logo is none, nothing is due.
	exec(`UPDATE live_channels SET enabled = 0 WHERE entry_id = 301`)
	if u, err = e.s.Underway(t.Context()); err != nil || u.Logos != (model.LiveLogoCounts{None: 2}) || u.LogosOutstanding != 0 {
		t.Fatalf("underway with the channel switched off %+v %v", u, err)
	}
	// An older download of C that ends after a newer one began leaves the newer one loading.
	_, oldDone := e.s.guideProg.track(5, 0, strings.NewReader(""))
	_, newDone := e.s.guideProg.track(5, 0, strings.NewReader(""))
	oldDone()
	if _, reading := e.s.guideProg.progress(5); !reading {
		t.Fatal("the end of the older download ended the newer one")
	}
	newDone()
	if _, reading := e.s.guideProg.progress(5); reading {
		t.Fatal("the newer download still reads after its end")
	}
}

// TestOnlyOfferedGetLogosAndGuide: entries outside the offer get no logo fetch and no programmes;
// back in the offer they get both.
func TestOnlyOfferedGetLogosAndGuide(t *testing.T) {
	t.Run("logos", func(t *testing.T) {
		e, c, chs := logoEnv(t, 3, nil)
		if _, err := e.db.Write.ExecContext(t.Context(), `UPDATE live_channels SET logo_state = 'none'`); err != nil {
			t.Fatal(err)
		}
		if _, err := e.s.TakeOutChannels(t.Context(), []int64{chs[0]}, false); err != nil {
			t.Fatal(err)
		}
		c.reset(nil)
		if err := e.s.FetchLogos(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := c.counts(); len(got) != 2 || got["/k0.png"] != 0 {
			t.Fatalf("logos fetched %v, want those of K1 and K2", got)
		}
	})
	t.Run("guide", func(t *testing.T) {
		e, _, _, a := guideEnv(t)
		a.set(listAddress, "#EXTM3U url-tvg=\"http://198.51.100.20/epg.xml\"\n#EXTINF:-1 tvg-id=\"eins.de\",Eins\nhttp://198.51.100.7/1.ts\n"+
			"#EXTINF:-1 tvg-id=\"andere.de\",Andere\nhttp://198.51.100.7/2.ts\n")
		a.set(guideURL, xmltvAround(time.Now()))
		list := e.createList("Liste", listAddress, model.LiveSourceInput{})
		eins := e.channelsOf(list.ID)["Eins"]
		if _, err := e.s.TakeOutChannels(t.Context(), []int64{eins.id}, false); err != nil {
			t.Fatal(err)
		}
		programmes := func() string {
			e.s.bg.Wait()
			return sqlText(t, e, `SELECT count(*) FROM live_programmes WHERE epg_channel_id = 'eins.de'`)
		}
		if err := e.s.LoadGuides(t.Context(), true); err != nil {
			t.Fatal(err)
		}
		if got := programmes(); got != "0" {
			t.Fatalf("%s programmes for an entry outside the offer", got)
		}
		entry := sqlText(t, e, `SELECT id FROM live_source_entries WHERE name = 'Eins'`)
		id, _ := strconv.ParseInt(entry, 10, 64)
		e.changeLists(model.LiveListChanges{Lists: []model.LiveListChange{{LiveListKey: newList("neu"), Name: ptr("Neu"), Add: entryRefs(id)}}})
		if err := e.s.LoadGuides(context.WithoutCancel(t.Context()), true); err != nil {
			t.Fatal(err)
		}
		if got := programmes(); got == "0" {
			t.Fatal("no programmes for the channel back in the offer")
		}
	})
}

// TestListStateRebuiltOnlyByListWrites: the state in memory survives the reload of a logo portion
// and is rebuilt after each write the list shows: own name, number, lists of a channel, a list's
// name, a sync, saving the lists, the take-out and «Nicht mehr zeigen».
func TestListStateRebuiltOnlyByListWrites(t *testing.T) {
	e, c, chs := logoEnv(t, 3, nil)
	ctx := t.Context()
	src, _ := strconv.ParseInt(sqlText(t, e, `SELECT id FROM live_sources WHERE kind = 'list'`), 10, 64)
	group, err := e.s.CreateGroup(ctx, "Eigene")
	if err != nil {
		t.Fatal(err)
	}
	state := func() *listState {
		t.Helper()
		st, err := e.s.listState(ctx, src)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	if _, err := e.db.Write.ExecContext(ctx, `UPDATE live_channels SET logo_state = 'none'`); err != nil {
		t.Fatal(err)
	}
	before := state()
	c.reset(nil)
	if err := e.s.FetchLogos(ctx); err != nil {
		t.Fatal(err)
	}
	if len(c.counts()) != 3 || logoState(t, e, chs[0]) != logoOK {
		t.Fatalf("logos fetched %v", c.counts())
	}
	if state() != before {
		t.Fatal("the reload of a logo portion rebuilt the state")
	}
	name, number, entry := "Mein K", 77, sqlText(t, e, `SELECT entry_id FROM live_channels WHERE id = ?`, chs[2])
	entryID, _ := strconv.ParseInt(entry, 10, 64)
	for _, w := range []struct {
		name  string
		write func() error
	}{
		{"own name", func() error {
			_, err := e.s.UpdateChannel(ctx, chs[0], model.LiveChannelInput{Name: &name})
			return err
		}},
		{"number", func() error {
			_, err := e.s.UpdateChannel(ctx, chs[0], model.LiveChannelInput{Number: &number})
			return err
		}},
		{"groups of a channel", func() error {
			_, err := e.s.UpdateChannel(ctx, chs[0], model.LiveChannelInput{GroupIDs: &[]int64{group.ID}})
			return err
		}},
		{"group in bulk", func() error {
			_, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: []int64{chs[1]}, AddGroupID: &group.ID})
			return err
		}},
		{"list name", func() error {
			_, err := e.s.SaveLists(ctx, model.LiveListsSave{Changes: model.LiveListChanges{Lists: []model.LiveListChange{
				{LiveListKey: inList(group.ID), Name: ptr("Andere")}}}})
			return err
		}},
		{"sync", func() error { _, err := e.s.RefreshSource(ctx, src, false); return err }},
		{"take-out", func() error { _, err := e.s.TakeOutChannels(ctx, []int64{chs[2]}, false); return err }},
		{"saved", func() error {
			_, err := e.s.SaveLists(ctx, model.LiveListsSave{Changes: model.LiveListChanges{Lists: []model.LiveListChange{
				{LiveListKey: inList(group.ID), Add: entryRefs(entryID)}}}})
			return err
		}},
		{"seen", func() error {
			if _, err := e.db.Write.ExecContext(ctx, `UPDATE live_source_entries SET is_new = 1`); err != nil {
				return err
			}
			_, err := e.s.MarkSourceEntriesSeen(ctx, src, model.LiveSeenInput{Refs: []model.LiveEntryRef{{EntryID: entryID}}, ListVersion: listVersion(t, e, src)})
			return err
		}},
	} {
		st := state()
		if err := w.write(); err != nil {
			t.Fatalf("%s: %v", w.name, err)
		}
		if state() == st {
			t.Errorf("%s: the state was not rebuilt", w.name)
		}
	}
}

// TestSeenVersionConflict: «Nicht mehr zeigen» names the list_version the page showed; for all or by
// references, another version (also one a sync commits right before the write) is
// ErrLiveListChanged and no entry changes.
func TestSeenVersionConflict(t *testing.T) {
	e := listFixture(t)
	ctx := t.Context()
	newCount := func() string { return sqlText(t, e, `SELECT count(*) FROM live_source_entries WHERE is_new = 1`) }
	before := newCount()
	v := listVersion(t, e, 1)
	for label, in := range map[string]model.LiveSeenInput{
		"all":  {ListVersion: v + 1, All: true},
		"refs": {ListVersion: v + 1, Refs: []model.LiveEntryRef{{EntryID: 301}}},
	} {
		if _, err := e.s.MarkSourceEntriesSeen(ctx, 1, in); !errors.Is(err, model.ErrLiveListChanged) {
			t.Errorf("%s with another version: %v", label, err)
		}
	}
	meanwhileWrite(t, e, `UPDATE live_sources SET list_version = list_version + 1 WHERE id = 1`)
	if _, err := e.s.MarkSourceEntriesSeen(ctx, 1, model.LiveSeenInput{ListVersion: v, All: true}); !errors.Is(err, model.ErrLiveListChanged) {
		t.Fatalf("a sync right before the write: %v", err)
	}
	if got := newCount(); got != before {
		t.Fatalf("new entries %s, before %s", got, before)
	}
	n, err := e.s.MarkSourceEntriesSeen(ctx, 1, model.LiveSeenInput{ListVersion: v + 1, Refs: []model.LiveEntryRef{{EntryID: 301}, {EntryID: 302}}})
	if err != nil || n != 2 {
		t.Fatalf("the current version: %d %v", n, err)
	}
}
