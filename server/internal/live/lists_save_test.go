package live

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// savingFixture is listFixture with a job queue nobody works on: the programme load after a save waits
// instead of running beside the test and changing the mappings it compares.
func savingFixture(t *testing.T) *env {
	t.Helper()
	e := listFixture(t)
	e.s.o.queue = jobs.NewQueue(e.db.Write, time.Now)
	return e
}

// startDraft makes source 3 (the single address, channel 1100) one that was never saved.
func startDraft(t *testing.T, e *env) {
	t.Helper()
	dbExec(t, e, `UPDATE live_sources SET setup = '{"step":2,"changes":{}}' WHERE id = 3`)
	dbExec(t, e, `UPDATE live_channels SET enabled = 0 WHERE id = 1100`)
	if err := e.s.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func entryRefs(ids ...int64) []model.LiveEntryRef {
	out := []model.LiveEntryRef{}
	for _, id := range ids {
		out = append(out, model.LiveEntryRef{EntryID: id})
	}
	return out
}

var singleRef = model.LiveEntryRef{ChannelID: 1100}

func inList(id int64) model.LiveListKey    { return model.LiveListKey{GroupID: id} }
func newList(key string) model.LiveListKey { return model.LiveListKey{Key: key} }

// save is SaveLists with changed lists; the dry run before it has to say the same and store nothing.
func save(t *testing.T, e *env, in model.LiveListsSave) model.LiveListsSaved {
	t.Helper()
	before := stored(t, e)
	in.DryRun = true
	dry, err := e.s.SaveLists(t.Context(), in)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if after := stored(t, e); after != before {
		t.Fatalf("the dry run stored something:\n%s\n%s", before, after)
	}
	in.DryRun = false
	out, err := e.s.SaveLists(t.Context(), in)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if dry.Added != out.Added || dry.Removed != out.Removed || (dry.Removal == nil) != (out.Removal == nil) ||
		len(dry.Created) != 0 || len(dry.NetworkOpen) != 0 {
		t.Fatalf("dry run %+v, save %+v", dry, out)
	}
	if out.Removal != nil && fmt.Sprintf("%+v", *dry.Removal) != fmt.Sprintf("%+v", *out.Removal) {
		t.Fatalf("facts of the dry run %+v, of the save %+v", *dry.Removal, *out.Removal)
	}
	return out
}

func saveLists(t *testing.T, e *env, lists ...model.LiveListChange) model.LiveListsSaved {
	t.Helper()
	return save(t, e, model.LiveListsSave{Changes: model.LiveListChanges{Lists: lists}})
}

// stored returns everything a save may touch as text.
func stored(t *testing.T, e *env) string {
	t.Helper()
	var out []string
	for _, q := range []string{
		`SELECT id || ':' || source_id || ':' || coalesce(entry_id, 0) || ':' || number || ':' || enabled || ':' || keep_warm || ':' || coalesce(own_name, '')
			|| ':' || epg_mode || ':' || coalesce(epg_channel_id, '') AS v FROM live_channels ORDER BY id`,
		`SELECT id || ':' || name || ':' || position || ':' || hidden AS v FROM live_groups ORDER BY id`,
		`SELECT group_id || ':' || channel_id || ':' || position AS v FROM live_channel_groups ORDER BY group_id, channel_id`,
		`SELECT profile_id || ':' || channel_id AS v FROM live_favorites ORDER BY profile_id, channel_id`,
		`SELECT id || ':' || is_new || ':' || coalesce(kept_own_name, '') || ':' || coalesce(kept_epg_channel_id, '') AS v FROM live_source_entries ORDER BY id`,
		`SELECT id || ':' || is_new AS v FROM live_source_groups ORDER BY id`,
		`SELECT id || ':' || list_version || ':' || coalesce(setup, '') AS v FROM live_sources ORDER BY id`,
		`SELECT id || ':' || coalesce(channel_id, 0) AS v FROM recordings ORDER BY id`,
		`SELECT id || ':' || coalesce(channel_id, 0) AS v FROM recording_rules ORDER BY id`,
	} {
		out = append(out, sqlText(t, e, `SELECT coalesce(group_concat(v, ' '), '') FROM (`+q+`)`)) // #nosec G202 -- the constants above
	}
	return strings.Join(out, "\n")
}

// membersOf returns the entries (a single address as minus its channel) of a list in its order.
func membersOf(t *testing.T, e *env, groupID int64) []int64 {
	t.Helper()
	list, err := e.s.ListMembers(t.Context(), groupID)
	if err != nil {
		t.Fatalf("members of %d: %v", groupID, err)
	}
	out := []int64{}
	for _, m := range list {
		out = append(out, m.Ref.EntryID-m.Ref.ChannelID)
	}
	return out
}

func wantMembers(t *testing.T, e *env, groupID int64, want ...int64) {
	t.Helper()
	if got := membersOf(t, e, groupID); !slices.Equal(got, want) {
		t.Fatalf("list %d: %v, want %v", groupID, got, want)
	}
}

func channelRow(t *testing.T, e *env, id int64) string {
	t.Helper()
	return sqlText(t, e, `SELECT coalesce((SELECT number || ':' || enabled FROM live_channels WHERE id = ?), 'gone')`, id)
}

// TestSaveListsTwoLists: a channel in two lists taken out of one stays in television with its number,
// favourites and rules; only the last list takes it out, with the facts before.
func TestSaveListsTwoLists(t *testing.T) {
	e := savingFixture(t)
	seedRecordings(t, e)
	res := saveLists(t, e, model.LiveListChange{LiveListKey: inList(21), Remove: entryRefs(201)})
	if res.Added != 0 || res.Removed != 0 || res.Removal != nil || channelRow(t, e, 1004) != "10:1" {
		t.Fatalf("out of one of two lists: %+v, channel %s", res, channelRow(t, e, 1004))
	}
	if got := sqlText(t, e, `SELECT channel_id FROM recording_rules WHERE account_id = 2`); got != "1004" {
		t.Fatalf("rule on %s", got)
	}
	res = saveLists(t, e, model.LiveListChange{LiveListKey: inList(20), Remove: entryRefs(201)})
	if res.Removed != 1 || res.Removal == nil || res.Removal.Channels != 1 || res.Removal.Recordings != 1 || res.Removal.RecordingRules != 1 ||
		channelRow(t, e, 1004) != "gone" {
		t.Fatalf("out of the last list: %+v", res)
	}
	// The empty list stays.
	wantMembers(t, e, 21)
}

// TestSaveListsLastList: the last list with a favourite, an own name, a mapping by hand and a rule: the
// facts name them, name and mapping come back with the entry, the number is a new one behind the last.
func TestSaveListsLastList(t *testing.T) {
	e := savingFixture(t)
	seedRecordings(t, e)
	version := listVersion(t, e, 1)
	res := saveLists(t, e, model.LiveListChange{LiveListKey: inList(10), Remove: entryRefs(104)})
	f := res.Removal
	if res.Removed != 1 || f == nil || f.Favorites != 1 || f.FavoriteProfiles != 1 || f.RecordingRules != 1 || f.Recordings != 1 ||
		f.KeptNames != 1 || f.KeptMappings != 1 || f.KeepWarm != 1 {
		t.Fatalf("facts: %+v", f)
	}
	if got := listVersion(t, e, 1); got != version+1 {
		t.Fatalf("list version %d, was %d", got, version)
	}
	wantMembers(t, e, 10, 101, 102)
	if res = saveLists(t, e, model.LiveListChange{LiveListKey: inList(10), Add: entryRefs(104)}); res.Added != 1 {
		t.Fatalf("back: %+v", res)
	}
	wantMembers(t, e, 10, 101, 102, 104)
	if got := sqlText(t, e, `SELECT number || ':' || own_name || ':' || epg_mode || ':' || epg_channel_id FROM live_channels WHERE entry_id = 104`); got != "31:Mein Sport:manual:sport.example" {
		t.Fatalf("channel come back: %s", got)
	}
}

// TestSaveListsDeleteList: deleting a list takes out the channels only in it, the others stay; a channel
// in no list before stays through every save.
func TestSaveListsDeleteList(t *testing.T) {
	e := savingFixture(t)
	dbExec(t, e, `DELETE FROM live_channel_groups WHERE channel_id = 1002`) // in no list since before
	if err := e.s.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	res := save(t, e, model.LiveListsSave{Changes: model.LiveListChanges{DeletedGroupIDs: []int64{20}}})
	if res.Removed != 1 || channelRow(t, e, 1005) != "gone" || channelRow(t, e, 1004) != "10:1" || channelRow(t, e, 1002) != "2:1" ||
		channelRow(t, e, 1100) != "30:1" {
		t.Fatalf("list 20 deleted: %+v\n%s", res, stored(t, e))
	}
	if _, err := e.s.ListMembers(t.Context(), 20); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("members of a deleted list: %v", err)
	}
	// Named in a removal it is in no list either way: still not this request that took its last one.
	if res = saveLists(t, e, model.LiveListChange{LiveListKey: inList(10), Remove: entryRefs(102)}); res.Removed != 0 || channelRow(t, e, 1002) != "2:1" {
		t.Fatalf("a channel without a list named in a removal: %+v", res)
	}
	// Moved from a deleted list into another in one request: it stays the same channel.
	if res = save(t, e, model.LiveListsSave{Changes: model.LiveListChanges{DeletedGroupIDs: []int64{10},
		Lists: []model.LiveListChange{{LiveListKey: inList(21), Add: entryRefs(101, 104)}}}}); res.Removed != 0 || res.Added != 0 {
		t.Fatalf("moved: %+v", res)
	}
	wantMembers(t, e, 21, 201, 101, 104)
	if got := sqlText(t, e, `SELECT group_concat(channel_id) FROM (SELECT channel_id FROM live_favorites ORDER BY channel_id)`); got != "1001,1003" {
		t.Fatalf("favourites after moving: %s", got)
	}
}

// TestSaveListsSingleAddress: a single address leaves by being switched off, keeps its favourites and
// comes back switched on under the same id; one switched off by hand in a list stays off.
func TestSaveListsSingleAddress(t *testing.T) {
	e := savingFixture(t)
	dbExec(t, e, `INSERT INTO live_favorites (profile_id, channel_id) VALUES (10, 1100)`)
	add := model.LiveListChange{LiveListKey: inList(20), Add: []model.LiveEntryRef{singleRef}}
	if res := saveLists(t, e, add); res.Added != 0 { // in television before, in no list
		t.Fatalf("into its first list: %+v", res)
	}
	res := saveLists(t, e, model.LiveListChange{LiveListKey: inList(20), Remove: []model.LiveEntryRef{singleRef}})
	if res.Removed != 1 || res.Removal == nil || res.Removal.Channels != 1 || channelRow(t, e, 1100) != "30:0" {
		t.Fatalf("out: %+v, channel %s", res, channelRow(t, e, 1100))
	}
	if got := sqlText(t, e, `SELECT count(*) FROM live_favorites WHERE channel_id = 1100`); got != "1" {
		t.Fatalf("%s favourites", got)
	}
	if res = saveLists(t, e, add); res.Added != 1 || channelRow(t, e, 1100) != "30:1" {
		t.Fatalf("in again: %+v, channel %s", res, channelRow(t, e, 1100))
	}
	dbExec(t, e, `UPDATE live_channels SET enabled = 0 WHERE id = 1100`)
	if res = saveLists(t, e, model.LiveListChange{LiveListKey: inList(21), Add: []model.LiveEntryRef{singleRef}}); res.Added != 0 || channelRow(t, e, 1100) != "30:0" {
		t.Fatalf("switched off by hand: %+v, channel %s", res, channelRow(t, e, 1100))
	}
}

// TestSaveListsNumbersAndOrder: new channels get numbers behind the last one in the order of the lists
// and their places; the others keep theirs. New lists are made at their place, members not named in the
// order stay behind.
func TestSaveListsNumbersAndOrder(t *testing.T) {
	e := savingFixture(t)
	res := save(t, e, model.LiveListsSave{Changes: model.LiveListChanges{
		Lists: []model.LiveListChange{
			{LiveListKey: inList(10), Add: entryRefs(601, 103), Order: entryRefs(103, 104)},
			{LiveListKey: newList("film"), Name: ptr("Film"), Add: entryRefs(501, 502, 201), Order: entryRefs(502)},
			{LiveListKey: newList("leer"), Name: ptr("Leer"), Hidden: ptr(true)},
		},
		ListOrder: []model.LiveListKey{newList("film"), inList(21)},
	}})
	if res.Added != 4 || len(res.Created) != 2 || res.Created[0].Key != "film" || res.Created[1].Key != "leer" {
		t.Fatalf("saved: %+v", res)
	}
	wantMembers(t, e, 10, 103, 104, 101, 102, 601)
	wantMembers(t, e, res.Created[0].GroupID, 502, 501, 201)
	if got := sqlText(t, e, `SELECT group_concat(entry_id || '=' || number) FROM (SELECT entry_id, number FROM live_channels WHERE entry_id IS NOT NULL ORDER BY number)`); got != "101=1,102=2,104=3,201=10,401=20,502=31,501=32,103=33,601=34" {
		t.Fatalf("numbers: %s", got)
	}
	lists, err := e.s.Lists(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, l := range lists.Lists {
		got = append(got, fmt.Sprintf("%s:%d:%d:%t", l.Name, l.Count, len(l.First), l.Hidden))
	}
	if want := []string{"Film:3:3:false", "Kino:1:1:false", "Sport Alpin:5:5:false", "Favoriten:2:2:false", "Leer:0:0:true"}; !slices.Equal(got, want) {
		t.Fatalf("lists %v, want %v", got, want)
	}
	if lists.WithoutList != 1 { // 1100
		t.Fatalf("%d channels without a list", lists.WithoutList)
	}
	// The filter of the channel search means the same channels, whatever keeps them off the screen.
	dbExec(t, e, `DELETE FROM live_channel_groups WHERE channel_id IN (1001, 1002, 1004)`)
	dbExec(t, e, `UPDATE live_channels SET enabled = 0 WHERE id = 1001`)
	dbExec(t, e, `UPDATE live_channels SET missing_since = 1, unplayable = 'drm' WHERE id = 1002`)
	if lists, err = e.s.Lists(t.Context()); err != nil {
		t.Fatal(err)
	}
	page, err := e.s.SearchAdminChannels(t.Context(), model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{WithoutList: true}})
	if err != nil {
		t.Fatal(err)
	}
	ids := channelIDs(page.Channels)
	slices.Sort(ids)
	if !slices.Equal(ids, []int64{1002, 1004, 1100}) || lists.WithoutList != len(ids) || page.Matching != len(ids) {
		t.Fatalf("without a list %v, counted %d, matching %d", ids, lists.WithoutList, page.Matching)
	}
}

// TestSaveListsOldBrowser: a state older than the stored one deletes nothing: what came in meanwhile
// stays behind the order, also when it comes right before the write; a list deleted meanwhile is 404.
func TestSaveListsOldBrowser(t *testing.T) {
	e := savingFixture(t)
	meanwhileWrite(t, e, `INSERT INTO live_channel_groups (channel_id, group_id, position) VALUES (1005, 10, 3)`)
	res, err := e.s.SaveLists(t.Context(), model.LiveListsSave{Changes: model.LiveListChanges{Lists: []model.LiveListChange{
		{LiveListKey: inList(10), Remove: entryRefs(101), Order: entryRefs(104, 101, 102)}}}})
	if err != nil || res.Removed != 1 {
		t.Fatalf("saved: %+v %v", res, err)
	}
	wantMembers(t, e, 10, 104, 102, 401)

	// 102 got a second list right before the write: it does not leave television.
	meanwhileWrite(t, e, `INSERT INTO live_channel_groups (channel_id, group_id, position) VALUES (1002, 21, 9)`)
	if res, err = e.s.SaveLists(t.Context(), model.LiveListsSave{Changes: model.LiveListChanges{Lists: []model.LiveListChange{
		{LiveListKey: inList(10), Remove: entryRefs(102)}}}}); err != nil || res.Removed != 0 || channelRow(t, e, 1002) != "2:1" {
		t.Fatalf("a second list meanwhile: %+v %v", res, err)
	}

	before := stored(t, e)
	for label, c := range map[string]model.LiveListChanges{
		"changed": {Lists: []model.LiveListChange{{LiveListKey: inList(99)}}},
		"deleted": {DeletedGroupIDs: []int64{99}},
		"ordered": {ListOrder: []model.LiveListKey{inList(99)}},
	} {
		if _, err := e.s.SaveLists(t.Context(), model.LiveListsSave{Changes: c}); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("unknown list %s: %v", label, err)
		}
	}
	meanwhileWrite(t, e, `DELETE FROM live_groups WHERE id = 21`)
	if _, err := e.s.SaveLists(t.Context(), model.LiveListsSave{Changes: model.LiveListChanges{Lists: []model.LiveListChange{
		{LiveListKey: inList(10), Remove: entryRefs(104)}, {LiveListKey: inList(21), Add: entryRefs(501)}}}}); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("a list deleted right before the write: %v", err)
	}
	if channelRow(t, e, 1003) != "3:1" {
		t.Fatalf("the refused save took a channel out\n%s\n%s", before, stored(t, e))
	}
	// A reference that is gone, and a missing entry not in television, are left out.
	if res = saveLists(t, e, model.LiveListChange{LiveListKey: inList(10), Add: append(entryRefs(9999, 203), model.LiveEntryRef{ChannelID: 1001})}); res.Added != 0 {
		t.Fatalf("unknown references: %+v", res)
	}
}

// TestSaveListsRollback: a failure at the very end leaves nothing of the save.
func TestSaveListsRollback(t *testing.T) {
	e := savingFixture(t)
	startDraft(t, e)
	seedRecordings(t, e)
	dbExec(t, e, `CREATE TRIGGER boom BEFORE UPDATE OF list_version ON live_sources WHEN OLD.id = 3 BEGIN SELECT RAISE(ABORT, 'boom'); END`)
	before := stored(t, e)
	_, err := e.s.SaveLists(t.Context(), model.LiveListsSave{SourceID: 3, Changes: model.LiveListChanges{
		Lists: []model.LiveListChange{{LiveListKey: inList(10), Name: ptr("Anders"), Remove: entryRefs(101, 104), Order: entryRefs(102)},
			{LiveListKey: newList("n"), Name: ptr("Neu"), Add: append(entryRefs(501), singleRef)}},
		DeletedGroupIDs: []int64{20}, ListOrder: []model.LiveListKey{newList("n")}},
		Mappings: []model.LiveEntryMapping{{Ref: model.LiveEntryRef{EntryID: 102}}}})
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("save with a failing end: %v", err)
	}
	if after := stored(t, e); after != before {
		t.Fatalf("something stayed:\n%s\n\n%s", before, after)
	}
}

// TestSaveListsNames: names are unique afterwards, not on the way: two lists swap theirs and a new one
// takes that of a deleted one; a name taken, also one of another case, is refused.
func TestSaveListsNames(t *testing.T) {
	e := savingFixture(t)
	save(t, e, model.LiveListsSave{Changes: model.LiveListChanges{
		Lists: []model.LiveListChange{{LiveListKey: inList(10), Name: ptr("favoriten")}, {LiveListKey: inList(20), Name: ptr("Sport Alpin")},
			{LiveListKey: newList("k"), Name: ptr("Kino"), Add: entryRefs(201)}},
		DeletedGroupIDs: []int64{21}}})
	if got := sqlText(t, e, `SELECT group_concat(name) FROM (SELECT name FROM live_groups ORDER BY id)`); got != "favoriten,Sport Alpin,Kino" {
		t.Fatalf("names: %s", got)
	}
	for label, c := range map[string]struct {
		lists []model.LiveListChange
		want  string
	}{
		"taken":         {[]model.LiveListChange{{LiveListKey: inList(10)}, {LiveListKey: newList("a"), Name: ptr("SPORT alpin")}}, "changes.lists.1.name/taken"},
		"twice":         {[]model.LiveListChange{{LiveListKey: newList("a"), Name: ptr("X")}, {LiveListKey: newList("b"), Name: ptr("x")}}, "changes.lists.1.name/taken"},
		"without":       {[]model.LiveListChange{{LiveListKey: newList("a")}}, "changes.lists.0.name/required"},
		"empty":         {[]model.LiveListChange{{LiveListKey: inList(10), Name: ptr("  ")}}, "changes.lists.0.name/required"},
		"long":          {[]model.LiveListChange{{LiveListKey: inList(10), Name: ptr(strings.Repeat("ä", 101))}}, "changes.lists.0.name/too_long"},
		"key twice":     {[]model.LiveListChange{{LiveListKey: newList("a"), Name: ptr("X")}, {LiveListKey: newList("a"), Name: ptr("Y")}}, "changes/invalid_value"},
		"neither":       {[]model.LiveListChange{{Name: ptr("X")}}, "changes/invalid_value"},
		"bad reference": {[]model.LiveListChange{{LiveListKey: inList(10), Add: []model.LiveEntryRef{{EntryID: 1, ChannelID: 1}}}}, "changes/invalid_value"},
	} {
		for _, dry := range []bool{true, false} {
			if _, err := e.s.SaveLists(t.Context(), model.LiveListsSave{DryRun: dry, Changes: model.LiveListChanges{Lists: c.lists}}); fieldCode(err) != c.want {
				t.Errorf("%s (dry %t): %v, want %s", label, dry, err, c.want)
			}
		}
	}
}

// TestSaveListsBounds: the bounds of the contract, and as many lists as there may be.
func TestSaveListsBounds(t *testing.T) {
	e := savingFixture(t)
	many := func(n int) []model.LiveEntryRef {
		out := make([]model.LiveEntryRef, n)
		for i := range out {
			out[i].EntryID = int64(i + 1)
		}
		return out
	}
	full := many(model.LiveRefsMax)
	five := func(extra int) []model.LiveListChange {
		return []model.LiveListChange{{LiveListKey: inList(10), Add: full, Order: full}, {LiveListKey: inList(20), Add: full, Order: full},
			{LiveListKey: inList(21), Order: full, Add: many(extra)}}
	}
	var lists []model.LiveListChange
	for i := range model.LiveChangeListsMax + 1 {
		lists = append(lists, model.LiveListChange{LiveListKey: newList(fmt.Sprint(i)), Name: ptr(fmt.Sprint(i))})
	}
	for label, c := range map[string]struct {
		in   model.LiveListsSave
		want string
	}{
		"a field":  {model.LiveListsSave{Changes: model.LiveListChanges{Lists: []model.LiveListChange{{LiveListKey: inList(10), Add: many(5001)}}}}, "changes/too_many"},
		"in all":   {model.LiveListsSave{Changes: model.LiveListChanges{Lists: five(1)}}, "changes/too_many"},
		"lists":    {model.LiveListsSave{Changes: model.LiveListChanges{Lists: lists}}, "changes/too_many"},
		"with 3":   {model.LiveListsSave{Changes: model.LiveListChanges{Lists: lists[:1998]}}, "changes/too_many_groups"},
		"mappings": {model.LiveListsSave{Mappings: make([]model.LiveEntryMapping, 5001)}, "mappings/too_many"},
		"mapping":  {model.LiveListsSave{Mappings: []model.LiveEntryMapping{{Ref: singleRef, EpgSourceID: 2}}}, "mappings/invalid_value"},
		"unknown programme channel": {model.LiveListsSave{Mappings: []model.LiveEntryMapping{{Ref: singleRef, EpgSourceID: 2, EpgChannelID: "nope"}}},
			"mappings/invalid_value"},
	} {
		if _, err := e.s.SaveLists(t.Context(), c.in); fieldCode(err) != c.want {
			t.Errorf("%s: %v, want %s", label, err, c.want)
		}
	}
	if res := saveLists(t, e, five(0)...); res.Removed != 0 { // 25000 references are fine
		t.Fatalf("at the bound: %+v", res)
	}
	if res := saveLists(t, e, lists[:1997]...); len(res.Created) != 1997 {
		t.Fatalf("%d lists made", len(res.Created))
	}
}

// TestSaveListsNumbersFull: with 99999 taken a new channel takes the lowest free number, so one channel
// at the end does not stop every save.
func TestSaveListsNumbersFull(t *testing.T) {
	e := savingFixture(t)
	dbExec(t, e, `UPDATE live_channels SET number = 99999 WHERE id = 1100`)
	saveLists(t, e, model.LiveListChange{LiveListKey: inList(21), Add: entryRefs(501, 502)})
	if got := sqlText(t, e, `SELECT group_concat(number) FROM (SELECT number FROM live_channels WHERE entry_id IN (501, 502) ORDER BY entry_id)`); got != "4,5" {
		t.Fatalf("numbers %s", got)
	}
}

// TestSaveListsMappings: a mapping by hand of a channel that comes in, «Ohne Programm lassen», and one
// of an entry that stays outside, which is left out.
func TestSaveListsMappings(t *testing.T) {
	e := savingFixture(t)
	dbExec(t, e, `INSERT INTO live_epg_channels (source_id, epg_channel_id) VALUES (2, 'film.example')`)
	save(t, e, model.LiveListsSave{
		Changes: model.LiveListChanges{Lists: []model.LiveListChange{{LiveListKey: inList(21), Add: entryRefs(501)}}},
		Mappings: []model.LiveEntryMapping{{Ref: model.LiveEntryRef{EntryID: 501}, EpgSourceID: 2, EpgChannelID: "film.example"},
			{Ref: model.LiveEntryRef{EntryID: 104}}, {Ref: model.LiveEntryRef{EntryID: 502}, EpgSourceID: 2, EpgChannelID: "film.example"}}})
	if got := sqlText(t, e, `SELECT group_concat(entry_id || ':' || epg_mode || ':' || coalesce(epg_source_id, 0) || ':' || coalesce(epg_channel_id, ''))
		FROM (SELECT * FROM live_channels WHERE entry_id IN (501, 104, 502) ORDER BY entry_id)`); got != "104:manual:0:,501:manual:2:film.example" {
		t.Fatalf("mappings %s", got)
	}
}

// TestSaveListsLoads: with new channels every programme source is read anew; when such a load runs
// already, one more waits behind it. Names and places alone start nothing.
func TestSaveListsLoads(t *testing.T) {
	e := savingFixture(t)
	q := e.s.o.queue
	loads := func() string {
		t.Helper()
		active, err := q.ListActive(t.Context(), JobEpgLoad)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, j := range active {
			var p epgLoadPayload
			if err := json.Unmarshal(j.Payload, &p); err != nil || !p.ByHand || p.SourceID != 0 {
				t.Fatalf("load %s: %v", j.Payload, err)
			}
			out = append(out, j.IdempotencyKey+"="+string(j.State))
		}
		return strings.Join(out, " ")
	}
	saveLists(t, e, model.LiveListChange{LiveListKey: inList(10), Name: ptr("Sport"), Order: entryRefs(104)})
	if got := loads(); got != "" {
		t.Fatalf("after a new order: %s", got)
	}
	saveLists(t, e, model.LiveListChange{LiveListKey: inList(21), Add: entryRefs(501)})
	if got := loads(); got != "live.epg.load.byhand=queued" {
		t.Fatalf("after a new channel: %s", got)
	}
	if j, err := q.Claim(t.Context(), "w", []string{JobEpgLoad}); err != nil || j == nil {
		t.Fatalf("claim: %v %v", j, err)
	}
	saveLists(t, e, model.LiveListChange{LiveListKey: inList(21), Add: entryRefs(502)})
	if got := loads(); got != "live.epg.load.byhand=running live.epg.load.saved=queued" {
		t.Fatalf("while a load runs: %s", got)
	}
}

// TestSaveListsNetworkOpen: the answer names the open proposals of the sources concerned.
func TestSaveListsNetworkOpen(t *testing.T) {
	e := savingFixture(t)
	for _, id := range []string{"501", "502"} {
		addr, err := e.s.keys.Encrypt("udp://@239.1.1." + id[2:] + ":5000")
		if err != nil {
			t.Fatal(err)
		}
		dbExec(t, e, `UPDATE live_source_entries SET stream_url_enc = ? WHERE id = ?`, addr, id)
	}
	res := saveLists(t, e, model.LiveListChange{LiveListKey: inList(21), Add: entryRefs(501, 502)})
	if want := []model.LiveOpenGrant{{SourceID: 1, Kind: model.LiveGrantMulticast, Count: 2}}; !slices.Equal(res.NetworkOpen, want) {
		t.Fatalf("open: %+v, want %+v", res.NetworkOpen, want)
	}
	if res = saveLists(t, e, model.LiveListChange{LiveListKey: inList(21), Order: entryRefs(502)}); len(res.NetworkOpen) != 0 {
		t.Fatalf("after a new order: %+v", res.NetworkOpen)
	}
}

// TestLastListOnlyThroughSaveLists: neither the change of one channel nor the bulk change takes a channel out
// of its last list, also not in the dry run, and then nothing changes; a channel that is in no list
// already is no reason to refuse.
func TestLastListOnlyThroughSaveLists(t *testing.T) {
	e := listFixture(t)
	ctx := t.Context()
	alpin, other := int64(10), int64(21)
	dbExec(t, e, `DELETE FROM live_channel_groups`)
	dbExec(t, e, `INSERT INTO live_channel_groups (channel_id, group_id, position) VALUES (1001, 10, 1), (1002, 10, 2), (1001, 21, 1)`)
	if err := e.s.reload(ctx); err != nil {
		t.Fatal(err)
	}
	none := []int64{}
	for _, dry := range []bool{true, false} {
		in := model.LiveChannelsInput{IDs: []int64{1001, 1002, 1003}, RemoveGroupID: &alpin, DryRun: dry}
		if _, err := e.s.UpdateChannels(ctx, in); fieldCode(err) != "removeGroupId/last_list" {
			t.Fatalf("bulk, dry %v: %v", dry, err)
		}
	}
	name := "Anders"
	if _, err := e.s.UpdateChannel(ctx, 1002, model.LiveChannelInput{Name: &name, GroupIDs: &none}); fieldCode(err) != "groupIds/last_list" {
		t.Fatalf("one channel: %v", err)
	}
	if got := groupOrder(t, e, alpin); !slices.Equal(got, []int64{1001, 1002}) || e.s.channelOf(1002).name == name {
		t.Fatalf("a refused change stored something: %v", got)
	}
	out, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: []int64{1001, 1003}, RemoveGroupID: &alpin})
	if err != nil || out.Updated != 1 || !slices.Equal(groupOrder(t, e, other), []int64{1001}) {
		t.Fatalf("one that keeps a list, one in none: %+v %v", out, err)
	}
	if _, err := e.s.UpdateChannel(ctx, 1003, model.LiveChannelInput{GroupIDs: &none}); err != nil {
		t.Fatalf("a channel in no list: %v", err)
	}
}

// TestSetupDraft: the draft is stored as sent and only while the source has one, checked in the write;
// saving ends it and brings the channel into television.
func TestSetupDraft(t *testing.T) {
	e := savingFixture(t)
	ctx := t.Context()
	draft := model.LiveSetup{Step: 3, Changes: model.LiveListChanges{Lists: []model.LiveListChange{
		{LiveListKey: newList("a"), Name: ptr("Neu"), Add: append(entryRefs(9999), singleRef)}}},
		Guide: &model.LiveSetupGuideChoice{Kind: model.LiveSetupGuideSource, SourceID: 2}, Mappings: []model.LiveEntryMapping{{Ref: singleRef, EpgSourceID: 2, EpgChannelID: "film.example", EpgName: "Film", Pinned: true}}}
	if _, err := e.s.SaveSetup(ctx, 3, draft); !errors.Is(err, model.ErrLiveSetupDone) {
		t.Fatalf("draft of a saved source: %v", err)
	}
	if _, err := e.s.SaveSetup(ctx, 99, draft); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("draft of an unknown source: %v", err)
	}
	startDraft(t, e)
	revision, err := e.s.SaveSetup(ctx, 3, draft)
	if err != nil {
		t.Fatal(err)
	}
	draft.Revision = revision
	got, err := e.s.Setup(ctx, 3)
	if err != nil || fmt.Sprintf("%+v %+v %s", got.Changes.Lists[0].Add, *got.Guide, *got.Changes.Lists[0].Name) !=
		fmt.Sprintf("%+v %+v Neu", draft.Changes.Lists[0].Add, *draft.Guide) || got.Step != 3 || !slices.Equal(got.Mappings, draft.Mappings) {
		t.Fatalf("draft read back: %+v %v", got, err)
	}
	if channelRow(t, e, 1100) != "30:0" {
		t.Fatal("the draft switched the channel on")
	}
	for want, change := range map[string]func(*model.LiveSetup){
		"step/invalid_value":     func(d *model.LiveSetup) { d.Step = 1 },
		"guide/invalid_value":    func(d *model.LiveSetup) { d.Guide = &model.LiveSetupGuideChoice{Kind: "source", SourceID: 1} },
		"mappings/invalid_value": func(d *model.LiveSetup) { d.Mappings = []model.LiveEntryMapping{{}} },
		"mappings/invalid_value (name)": func(d *model.LiveSetup) {
			d.Mappings = []model.LiveEntryMapping{{Ref: singleRef, EpgSourceID: 2, EpgChannelID: "film.example", EpgName: strings.Repeat("ä", 201)}}
		},
		"changes.lists.0.name/required": func(d *model.LiveSetup) { d.Changes.Lists = []model.LiveListChange{{LiveListKey: newList("a")}} },
	} {
		d := draft
		change(&d)
		want, _, _ := strings.Cut(want, " ")
		if _, err := e.s.SaveSetup(ctx, 3, d); fieldCode(err) != want {
			t.Errorf("%v, want %s", err, want)
		}
	}
	meanwhileWrite(t, e, `UPDATE live_sources SET setup = NULL WHERE id = 3`)
	if _, err := e.s.SaveSetup(ctx, 3, draft); !errors.Is(err, model.ErrLiveSetupDone) {
		t.Fatalf("saved in between: %v", err)
	}
	if got := sqlText(t, e, `SELECT setup IS NULL FROM live_sources WHERE id = 3`); got != "1" {
		t.Fatal("the draft came back")
	}

	startDraft(t, e)
	res := save(t, e, model.LiveListsSave{SourceID: 3, Changes: draft.Changes})
	if res.Added != 1 || channelRow(t, e, 1100) != "30:1" {
		t.Fatalf("saved: %+v, channel %s", res, channelRow(t, e, 1100))
	}
	if _, err := e.s.SaveLists(ctx, model.LiveListsSave{SourceID: 3}); !errors.Is(err, model.ErrLiveSetupDone) {
		t.Fatalf("saved twice: %v", err)
	}
	startDraft(t, e)
	meanwhileWrite(t, e, `UPDATE live_sources SET setup = NULL WHERE id = 3`)
	if _, err := e.s.SaveLists(ctx, model.LiveListsSave{SourceID: 3}); !errors.Is(err, model.ErrLiveSetupDone) {
		t.Fatalf("saved by another browser right before: %v", err)
	}
}

// TestDraftKeepsOut: while a source has a draft, nothing else brings its channels into television.
func TestDraftKeepsOut(t *testing.T) {
	e := savingFixture(t)
	startDraft(t, e)
	dbExec(t, e, `UPDATE live_sources SET setup = '{}' WHERE id = 1`)
	ctx := t.Context()
	on, group := true, int64(20)
	before := stored(t, e)
	if _, err := e.s.UpdateChannel(ctx, 1100, model.LiveChannelInput{Enabled: &on}); fieldCode(err) != "enabled/invalid_value" {
		t.Errorf("switched on: %v", err)
	}
	if _, err := e.s.UpdateChannel(ctx, 1100, model.LiveChannelInput{GroupIDs: &[]int64{20}}); fieldCode(err) != "groupIds/invalid_value" {
		t.Errorf("into a group: %v", err)
	}
	for label, in := range map[string]model.LiveChannelsInput{"on": {Enabled: &on}, "group": {AddGroupID: &group}, "group by name": {AddGroupName: ptr("Kino")}} {
		in.IDs = []int64{1100}
		for _, dry := range []bool{true, false} {
			in.DryRun = dry
			if res, err := e.s.UpdateChannels(ctx, in); err != nil || res.Updated != 0 {
				t.Errorf("in bulk, %s (dry %t): %+v %v", label, dry, res, err)
			}
		}
	}
	for _, r := range []model.LiveEntryRef{singleRef, {EntryID: 501}} {
		if _, err := e.s.SaveLists(ctx, model.LiveListsSave{Changes: model.LiveListChanges{Lists: []model.LiveListChange{
			{LiveListKey: inList(20), Add: []model.LiveEntryRef{r}}}}}); fieldCode(err) != "changes/invalid_value" {
			t.Errorf("saved without its source, %+v: %v", r, err)
		}
	}
	if after := stored(t, e); after != before {
		t.Fatalf("something changed:\n%s\n\n%s", before, after)
	}
}

// TestDeleteOnlySetup is «Verwerfen» (concept 34 section 5.1): only a source with a draft goes. One saved
// right before the write stays with its channel; without onlySetup a saved source goes as before.
func TestDeleteOnlySetup(t *testing.T) {
	e := savingFixture(t)
	ctx := t.Context()
	there := func(id int64) bool {
		t.Helper()
		return sqlText(t, e, `SELECT count(*) FROM live_sources WHERE id = ?`, id) == "1"
	}
	if err := e.s.DeleteSource(ctx, 999, true); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("unknown source: %v", err)
	}
	if err := e.s.DeleteSource(ctx, 1, true); !errors.Is(err, model.ErrLiveSetupDone) || !there(1) {
		t.Fatalf("saved source: %v", err)
	}

	startDraft(t, e)
	saving := func() {
		if _, err := e.s.SaveLists(ctx, model.LiveListsSave{SourceID: 3, Changes: model.LiveListChanges{
			Lists: []model.LiveListChange{{LiveListKey: inList(20), Add: []model.LiveEntryRef{singleRef}}}}}); err != nil {
			t.Error(err)
		}
	}
	e.s.txBegin.Store(&saving) // between the click and the write of the delete
	if err := e.s.DeleteSource(ctx, 3, true); !errors.Is(err, model.ErrLiveSetupDone) || !there(3) {
		t.Fatalf("saved right before: %v", err)
	}
	if on := sqlText(t, e, `SELECT enabled FROM live_channels WHERE id = 1100`); on != "1" {
		t.Fatalf("channel of the saved source enabled %s", on)
	}

	startDraft(t, e)
	if err := e.s.DeleteSource(ctx, 3, true); err != nil || there(3) {
		t.Fatalf("draft: %v", err)
	}
	if err := e.s.DeleteSource(ctx, 1, false); err != nil || there(1) {
		t.Fatalf("saved source without onlySetup: %v", err)
	}
}

// abandonedSave is a fixture whose source 1 has the group of entry 501 granted at another source, with
// the logo job on, and a context that ends right after the commit that brings entry 501 in.
func abandonedSave(t *testing.T) (*env, context.Context) {
	t.Helper()
	e := listFixture(t, WithCacheDir(t.TempDir()), WithLogoRecoder(&fakeRecoder{}))
	e.s.o.queue = jobs.NewQueue(e.db.Write, time.Now)
	addr, err := e.s.keys.Encrypt("udp://@239.1.1.1:5000")
	if err != nil {
		t.Fatal(err)
	}
	dbExec(t, e, `UPDATE live_source_entries SET stream_url_enc = ? WHERE id = 501`, addr)
	dbExec(t, e, `INSERT INTO live_grants (source_id, kind, state, ip, port, scheme, decided_at) VALUES (3, 'multicast', 'granted', '239.1.1.1', 5000, 'udp', 1)`)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	var stop func()
	stop = func() {
		var n int
		if err := e.db.Read.QueryRow(`SELECT count(*) FROM live_channels WHERE entry_id = 501`).Scan(&n); err != nil || n == 0 {
			e.s.txDone.Store(&stop) // a write of the service itself, not the save
			return
		}
		cancel()
	}
	e.s.txDone.Store(&stop)
	return e, ctx
}

// wantFollowUps: the jobs of a save wait, and its source took over the grant.
func wantFollowUps(t *testing.T, e *env) {
	t.Helper()
	for _, typ := range []string{JobEpgLoad, JobLogosFetch} {
		if n := sqlText(t, e, `SELECT count(*) FROM jobs WHERE type = ? AND state = 'queued'`, typ); n != "1" {
			t.Errorf("%s jobs %s, want 1", n, typ)
		}
	}
	if n := sqlText(t, e, `SELECT count(*) FROM live_grants WHERE source_id = 1 AND state = 'granted'`); n != "1" {
		t.Errorf("%s adopted grants, want 1", n)
	}
	if e.s.channelOf(1100) == nil || len(e.s.cat.Load().bySource[1]) != 6 {
		t.Error("the catalog is the old one")
	}
}

// TestSaveListsAbandoned: a request that ends right after the commit is saved: the answer says so, the
// jobs wait and the grants are adopted.
func TestSaveListsAbandoned(t *testing.T) {
	e, ctx := abandonedSave(t)
	res, err := e.s.SaveLists(ctx, model.LiveListsSave{Changes: model.LiveListChanges{
		Lists: []model.LiveListChange{{LiveListKey: inList(21), Add: entryRefs(501)}}}})
	if err != nil || res.Added != 1 || ctx.Err() == nil {
		t.Fatalf("saved: %+v %v, request %v", res, err, ctx.Err())
	}
	wantFollowUps(t, e)
}

// TestSaveListsFollowUpFails: what fails after the commit is logged, without an address; the answer is
// that of the save and the jobs wait.
func TestSaveListsFollowUpFails(t *testing.T) {
	e, _ := abandonedSave(t)
	var log bytes.Buffer
	e.s.log = slog.New(slog.NewTextHandler(&log, nil))
	dbExec(t, e, `CREATE TRIGGER refuse BEFORE INSERT ON live_grants BEGIN SELECT RAISE(ABORT, 'udp://geheim.example:5000 refused'); END`)
	res, err := e.s.SaveLists(t.Context(), model.LiveListsSave{Changes: model.LiveListChanges{
		Lists: []model.LiveListChange{{LiveListKey: inList(21), Add: entryRefs(501)}}}})
	if err != nil || res.Added != 1 {
		t.Fatalf("saved: %+v %v", res, err)
	}
	if n := sqlText(t, e, `SELECT count(*) FROM jobs WHERE type IN (?, ?) AND state = 'queued'`, JobEpgLoad, JobLogosFetch); n != "2" {
		t.Errorf("%s jobs, want 2", n)
	}
	if !strings.Contains(log.String(), "after saving the channel lists") || strings.Contains(log.String(), "geheim.example") {
		t.Errorf("log %q", log.String())
	}
}

// TestSaveListsAfterQualitySwitch: a browser that still names the quality a channel had before means that
// channel: taking it out or moving it makes no second one. A second quality put in on purpose is one.
func TestSaveListsAfterQualitySwitch(t *testing.T) {
	e := savingFixture(t)
	ctx := t.Context()
	// Channel 1004 is «DE: Kino Eins HD» (entry 201); the source has it in FHD and SD too.
	dbExec(t, e, `INSERT INTO live_source_entries (id, source_id, source_key, source_group_id, name, stream_url_enc, created_at)
		SELECT 211, 1, 'k211', 2, 'DE: Kino Eins FHD', stream_url_enc, 1 FROM live_source_entries WHERE id = 201`)
	dbExec(t, e, `INSERT INTO live_source_entries (id, source_id, source_key, source_group_id, name, stream_url_enc, created_at)
		SELECT 212, 1, 'k212', 2, 'DE: Kino Eins SD', stream_url_enc, 1 FROM live_source_entries WHERE id = 201`)
	if _, err := e.s.UpdateChannel(ctx, 1004, model.LiveChannelInput{EntryID: ptr(int64(211))}); err != nil {
		t.Fatal(err)
	}
	channels := func() string {
		t.Helper()
		return sqlText(t, e, `SELECT coalesce(group_concat(id || ':' || entry_id || '@' || coalesce((SELECT group_concat(group_id, '+') FROM
			(SELECT group_id FROM live_channel_groups WHERE channel_id = c.id ORDER BY group_id)), ''), ' '), '')
			FROM (SELECT * FROM live_channels WHERE entry_id IN (201, 211, 212) ORDER BY id) AS c`)
	}
	// From list 20 to list 10; also when the source no longer lists the old quality.
	dbExec(t, e, `UPDATE live_source_entries SET missing_since = 1 WHERE id = 201`)
	res := saveLists(t, e, model.LiveListChange{LiveListKey: inList(10), Add: entryRefs(201)}, model.LiveListChange{LiveListKey: inList(20), Remove: entryRefs(201)})
	if got := channels(); got != "1004:211@10+21" || res.Added != 0 || res.Removed != 0 {
		t.Fatalf("moved: %s, %+v", got, res)
	}
	// Without the old reference the add is a second quality.
	if res = saveLists(t, e, model.LiveListChange{LiveListKey: inList(20), Add: entryRefs(212)}); res.Added != 1 {
		t.Fatalf("second quality: %+v", res)
	}
	second := sqlText(t, e, `SELECT id FROM live_channels WHERE entry_id = 212`)
	both := "1004:211@10+21 " + second + ":212@20"
	if got := channels(); got != both {
		t.Fatalf("second quality: %s, want %s", got, both)
	}
	// The second quality never had the old entry, however often the request comes.
	for range 2 {
		saveLists(t, e, model.LiveListChange{LiveListKey: inList(10), Remove: entryRefs(201)}, model.LiveListChange{LiveListKey: inList(21), Remove: entryRefs(201)})
		if got := channels(); got != second+":212@20" {
			t.Fatalf("taken out: %s", got)
		}
	}
}

// TestSaveListsRepeated: two qualities of a tile are channels of their own; a request to take one out
// that comes twice never means the other one.
func TestSaveListsRepeated(t *testing.T) {
	e := savingFixture(t)
	// Channel 1004 is «DE: Kino Eins HD» (entry 201) in the lists 20 and 21, the SD one joins it in 20.
	dbExec(t, e, `INSERT INTO live_source_entries (id, source_id, source_key, source_group_id, name, stream_url_enc, created_at)
		SELECT 212, 1, 'k212', 2, 'DE: Kino Eins SD', stream_url_enc, 1 FROM live_source_entries WHERE id = 201`)
	saveLists(t, e, model.LiveListChange{LiveListKey: inList(20), Add: entryRefs(212)})
	const left = `SELECT coalesce(group_concat(entry_id, ' '), '') FROM live_channels WHERE entry_id IN (201, 212)`
	removeHD := []model.LiveListChange{{LiveListKey: inList(20), Remove: entryRefs(201)}, {LiveListKey: inList(21), Remove: entryRefs(201)}}
	for i, removed := range []int{1, 0} {
		if res := saveLists(t, e, removeHD...); res.Removed != removed || sqlText(t, e, left) != "212" {
			t.Fatalf("time %d: %+v, left %s", i+1, res, sqlText(t, e, left))
		}
	}
}

// TestFormerEntry: a channel is known by every entry it had, until that entry is a channel again; then it
// means only that one, also after it left television.
func TestFormerEntry(t *testing.T) {
	e := savingFixture(t)
	dbExec(t, e, `INSERT INTO live_source_entries (id, source_id, source_key, source_group_id, name, stream_url_enc, created_at)
		SELECT 211, 1, 'k211', 2, 'DE: Kino Eins FHD', stream_url_enc, 1 FROM live_source_entries WHERE id = 201`)
	dbExec(t, e, `INSERT INTO live_source_entries (id, source_id, source_key, source_group_id, name, stream_url_enc, created_at)
		SELECT 212, 1, 'k212', 2, 'DE: Kino Eins SD', stream_url_enc, 1 FROM live_source_entries WHERE id = 201`)
	switchTo := func(entryID int64) {
		t.Helper()
		if _, err := e.s.UpdateChannel(t.Context(), 1004, model.LiveChannelInput{EntryID: &entryID}); err != nil {
			t.Fatal(err)
		}
	}
	former := func(want string) {
		t.Helper()
		if got := sqlText(t, e, `SELECT coalesce(group_concat(id || ':' || former_channel_id, ' '), '') FROM (SELECT * FROM live_source_entries
			WHERE former_channel_id IS NOT NULL ORDER BY id)`); got != want {
			t.Fatalf("former entries %q, want %q", got, want)
		}
	}
	lists := func(want string) {
		t.Helper()
		if got := sqlText(t, e, `SELECT coalesce(group_concat(group_id, ' '), '') FROM (SELECT * FROM live_channel_groups WHERE channel_id = 1004 ORDER BY group_id)`); got != want {
			t.Fatalf("lists of the channel %q, want %q", got, want)
		}
	}
	switchTo(211)
	switchTo(212)
	former("201:1004 211:1004")
	saveLists(t, e, model.LiveListChange{LiveListKey: inList(20), Remove: entryRefs(201)}) // two switches ago
	lists("21")
	switchTo(211) // back: the entry is the channel itself
	former("201:1004 212:1004")
	// Entry 201 becomes a channel of its own and leaves again: from now on it never means channel 1004.
	saveLists(t, e, model.LiveListChange{LiveListKey: inList(20), Add: entryRefs(201)})
	former("212:1004")
	saveLists(t, e, model.LiveListChange{LiveListKey: inList(20), Remove: entryRefs(201)})
	if res := saveLists(t, e, model.LiveListChange{LiveListKey: inList(21), Remove: entryRefs(201)}); res.Removed != 0 {
		t.Fatalf("taken out: %+v", res)
	}
	lists("21")
	// A channel that left television is no longer known by its entries, its id may come back.
	saveLists(t, e, model.LiveListChange{LiveListKey: inList(21), Remove: entryRefs(212)})
	lists("")
	former("")
}

// TestListMembersMulticast: how a member comes is that of its address now, for an entry and for a single
// address, without a catalog read anew and without the address in the answer.
func TestListMembersMulticast(t *testing.T) {
	e := savingFixture(t)
	saveLists(t, e, model.LiveListChange{LiveListKey: inList(20), Add: []model.LiveEntryRef{singleRef}})
	multicast := func() string {
		t.Helper()
		members, err := e.s.ListMembers(t.Context(), 20)
		if err != nil {
			t.Fatal(err)
		}
		lists, err := e.s.Lists(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var ids []int64
		for _, l := range lists.Lists {
			if l.ID == 20 && fmt.Sprintf("%+v", l.First) != fmt.Sprintf("%+v", members) {
				t.Fatalf("first members %+v, want %+v", l.First, members)
			}
		}
		for _, m := range members {
			if m.Multicast {
				ids = append(ids, m.ChannelID)
			}
		}
		if text := fmt.Sprintf("%+v", members); strings.Contains(text, "://") {
			t.Fatalf("an address in %s", text)
		}
		return fmt.Sprint(ids)
	}
	if got := multicast(); got != "[]" {
		t.Fatalf("multicast %s", got)
	}
	for id, address := range map[int64]string{1004: "udp://239.1.1.1:5000", 1100: "rtp://239.1.1.2:5000"} {
		sealed, err := e.s.keys.Encrypt(address)
		if err != nil {
			t.Fatal(err)
		}
		dbExec(t, e, `UPDATE live_channels SET stream_url_enc = ? WHERE id = ?`, sealed, id)
	}
	if got := multicast(); got != "[1004 1100]" {
		t.Fatalf("multicast %s", got)
	}
}

// TestSaveListsSwitchesOn: a channel that is off and in no list goes on when it is put into one; off by
// hand in a list it stays off, and so does one with DRM.
func TestSaveListsSwitchesOn(t *testing.T) {
	e := savingFixture(t)
	dbExec(t, e, `DELETE FROM live_channel_groups WHERE channel_id IN (1001, 1002)`)
	dbExec(t, e, `UPDATE live_channels SET enabled = 0 WHERE id IN (1001, 1002, 1005, 1100)`)
	dbExec(t, e, `UPDATE live_channels SET unplayable = 'drm' WHERE id = 1002`)
	res := saveLists(t, e, model.LiveListChange{LiveListKey: inList(21), Add: append(entryRefs(101, 102, 401), singleRef)})
	if res.Added != 2 {
		t.Fatalf("saved: %+v", res)
	}
	if got := sqlText(t, e, `SELECT group_concat(id || ':' || enabled, ' ') FROM (SELECT * FROM live_channels WHERE id IN (1001, 1002, 1005, 1100) ORDER BY id)`); got !=
		"1001:1 1002:0 1005:0 1100:1" {
		t.Fatalf("channels %s", got)
	}
	if n := sqlText(t, e, `SELECT count(*) FROM jobs WHERE type = ? AND state = 'queued'`, JobEpgLoad); n != "1" {
		t.Fatalf("%s programme loads", n)
	}
}

// TestSaveListsNoNumberLeft: with every number taken the dry run refuses as the save does.
func TestSaveListsNoNumberLeft(t *testing.T) {
	e := savingFixture(t)
	dbExec(t, e, `INSERT INTO live_channels (source_id, source_key, name, number, stream_url_enc, enabled, created_at)
		WITH RECURSIVE n(v) AS (SELECT 1 UNION ALL SELECT v + 1 FROM n WHERE v < 99998)
		SELECT 1, 'n' || v, 'N', v, 'x', 0, 1 FROM n WHERE v NOT IN (SELECT number FROM live_channels)`)
	for _, dry := range []bool{true, false} {
		in := model.LiveListsSave{DryRun: dry, Changes: model.LiveListChanges{Lists: []model.LiveListChange{{LiveListKey: inList(21), Add: entryRefs(501, 502)}}}}
		if _, err := e.s.SaveLists(t.Context(), in); fieldCode(err) != "changes/too_many" {
			t.Errorf("dry run %t: %v", dry, err)
		}
		in.DryRun, in.Changes.Lists[0].Add = true, entryRefs(501) // 99999 is free
		if res, err := e.s.SaveLists(t.Context(), in); err != nil || res.Added != 1 {
			t.Errorf("one number left: %+v %v", res, err)
		}
	}
}

// TestSetupRevision: a browser with an older draft neither replaces nor saves the newer one, also when
// that one is stored right before the write; nothing is written then. Without a revision saving the
// lists does not check.
func TestSetupRevision(t *testing.T) {
	e := savingFixture(t)
	ctx := t.Context()
	startDraft(t, e)
	first, err := e.s.Setup(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}
	next := model.LiveSetup{Revision: first.Revision, Step: model.LiveSetupGuide}
	if next.Revision, err = e.s.SaveSetup(ctx, 3, next); err != nil || next.Revision == first.Revision {
		t.Fatalf("revision %d after %d, %v", next.Revision, first.Revision, err)
	}
	if got, err := e.s.Setup(ctx, 3); err != nil || got.Revision != next.Revision {
		t.Fatalf("read back %+v, %v", got, err)
	}
	const draft = `SELECT setup_revision || setup FROM live_sources WHERE id = 3`
	before, lists := sqlText(t, e, draft), stored(t, e)
	unchanged := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, model.ErrLiveSetupChanged) || stored(t, e) != lists {
			t.Fatalf("%s: %v", what, err)
		}
	}
	_, err = e.s.SaveSetup(ctx, 3, model.LiveSetup{Revision: first.Revision, Step: model.LiveSetupNetwork})
	unchanged("an older draft", err)
	add := model.LiveListsSave{SourceID: 3, SetupRevision: &first.Revision, Changes: model.LiveListChanges{
		Lists: []model.LiveListChange{{LiveListKey: inList(21), Add: []model.LiveEntryRef{singleRef}}}}}
	for _, add.DryRun = range []bool{true, false} {
		_, err = e.s.SaveLists(ctx, add)
		unchanged("lists of an older draft", err)
	}
	if got := sqlText(t, e, draft); got != before {
		t.Fatalf("draft %s, want %s", got, before)
	}

	// Stored by another browser after the first check.
	const other = `UPDATE live_sources SET setup_revision = setup_revision + 1 WHERE id = 3`
	meanwhileWrite(t, e, other)
	_, err = e.s.SaveSetup(ctx, 3, next)
	unchanged("a draft right before the write", err)
	next.Revision++
	add.SetupRevision = &next.Revision
	meanwhileWrite(t, e, other)
	_, err = e.s.SaveLists(ctx, add)
	unchanged("lists right before the write", err)

	add.SetupRevision = nil
	if res := save(t, e, add); res.Added != 1 {
		t.Fatalf("saved: %+v", res)
	}
}
