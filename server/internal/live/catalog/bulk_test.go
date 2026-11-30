package catalog

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestBulkFiveHundred covers the server part of AK-L-058: 500 channels are enabled and disabled,
// put into a group, given country, language and a category in batches in one transaction; the
// counts are exact, the locks set, and the values survive the next import. The time limit is the
// one of the test (5 s, under -race too); the value on the CT is not covered here.
func TestBulkFiveHundred(t *testing.T) {
	h := newHarness(t)
	src := h.createURLSource("L", h.put("/l.m3u", m3u(streamBase, 520, nil)))
	h.runImport(src.ID)
	ids := h.channelIDs(src.ID)
	var sel []int64
	for _, id := range ids {
		sel = append(sel, id)
	}
	slices.Sort(sel)
	sel = sel[:500]
	own := must(h.svc.CreateGroup(h.ctx, model.LiveGroupWrite{Name: ptr("Auswahl")}))
	var changes []ChannelChange
	h.svc.OnChannelChange(func(c ChannelChange) { changes = append(changes, c) })

	start := time.Now()
	for _, c := range []struct {
		req  model.LiveBulkRequest
		want int
	}{
		{model.LiveBulkRequest{Action: model.LiveBulkDisable}, 500},
		{model.LiveBulkRequest{Action: model.LiveBulkDisable}, 0},
		{model.LiveBulkRequest{Action: model.LiveBulkEnable}, 500},
		{model.LiveBulkRequest{Action: model.LiveBulkAddGroup, GroupID: own.ID}, 500},
		{model.LiveBulkRequest{Action: model.LiveBulkAddGroup, GroupID: own.ID}, 0},
		{model.LiveBulkRequest{Action: model.LiveBulkSetCountry, Value: "ch"}, 500},
		{model.LiveBulkRequest{Action: model.LiveBulkSetLanguage, Value: "DE"}, 500},
		{model.LiveBulkRequest{Action: model.LiveBulkAddCategory, Value: "news"}, 500},
		{model.LiveBulkRequest{Action: model.LiveBulkAddCategory, Value: "news"}, 0},
	} {
		c.req.IDs = sel
		res, err := h.svc.BulkUpdateChannels(h.ctx, c.req)
		if err != nil {
			t.Fatalf("%s: %v", c.req.Action, err)
		}
		if res.Changed != c.want || len(res.Errors) != 0 {
			t.Errorf("%s: %+v, want %d changed", c.req.Action, res, c.want)
		}
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("nine bulk actions on 500 channels took %v", d)
	}
	if len(changes) != 1000 {
		t.Errorf("%d channel changes told, want 1000", len(changes))
	}
	for _, c := range []struct {
		q    string
		want int
	}{
		{`SELECT count(*) FROM live_channels WHERE country = 'CH' AND language = 'de' AND enabled = 1`, 500},
		{`SELECT count(*) FROM live_channel_categories WHERE category = 'news'`, 500},
		{`SELECT count(*) FROM live_group_channels WHERE group_id = (SELECT id FROM live_groups WHERE name = 'Auswahl')`, 500},
		{`SELECT count(*) FROM live_channel_locks WHERE field IN ('country', 'language', 'categories', 'groups')`, 2000},
	} {
		if n := h.count(c.q); n != c.want {
			t.Errorf("%s: %d, want %d", c.q, n, c.want)
		}
	}
	page := must(h.svc.AdminChannels(h.ctx, model.AdminLiveChannelQuery{GroupIDs: []int64{own.ID}, Countries: []string{"CH"}, Categories: []string{"news"}}))
	if page.Total != 500 {
		t.Errorf("table filter: %d", page.Total)
	}

	// By filter («Alle Treffer auswählen»): the ten of the last group of the list, then a category
	// and the group go again for some.
	res := must(h.svc.BulkUpdateChannels(h.ctx, model.LiveBulkRequest{Action: model.LiveBulkSetCountry, Value: "AT",
		Filter: &model.AdminLiveChannelQuery{Group: "Gruppe 52"}}))
	if res.Changed != 10 {
		t.Errorf("by filter: %+v", res)
	}
	if res := must(h.svc.BulkUpdateChannels(h.ctx, model.LiveBulkRequest{Action: model.LiveBulkRemoveCategory, Value: "news", IDs: sel[:10]})); res.Changed != 10 {
		t.Errorf("remove category: %+v", res)
	}
	if res := must(h.svc.BulkUpdateChannels(h.ctx, model.LiveBulkRequest{Action: model.LiveBulkRemoveGroup, GroupID: own.ID, IDs: sel[:5]})); res.Changed != 5 {
		t.Errorf("remove group: %+v", res)
	}

	// AK-L-055: the values by hand survive an import.
	h.put("/l.m3u", m3u(streamBase, 520, func(_ int, name, _, _ *string) bool { *name += " HD"; return true }))
	h.runImport(src.ID)
	if n := h.count(`SELECT count(*) FROM live_channels WHERE country = 'CH' AND language = 'de'`); n != 500 {
		t.Errorf("after the import %d channels keep country and language", n)
	}
	if n := h.count(`SELECT count(*) FROM live_group_channels WHERE group_id = ?`, own.ID); n != 495 {
		t.Errorf("after the import the own group has %d channels", n)
	}
	if n := h.count(`SELECT count(*) FROM live_channel_categories WHERE category = 'news'`); n != 490 {
		t.Errorf("after the import %d channels are news", n)
	}

	var verr *model.ValidationError
	for _, req := range []model.LiveBulkRequest{
		{Action: "set_strategy", IDs: sel[:1]},
		{Action: model.LiveBulkAddGroup, IDs: sel[:1]},
		{Action: model.LiveBulkAddGroup, GroupID: 424242, IDs: sel[:1]},
		{Action: model.LiveBulkSetCountry, Value: "Schweiz", IDs: sel[:1]},
		{Action: model.LiveBulkAddCategory, Value: "cooking", IDs: sel[:1]},
		{Action: model.LiveBulkEnable, IDs: []int64{sel[0], 999999}},
		{Action: model.LiveBulkAssignNumbers, IDs: sel[:1]},
		{Action: model.LiveBulkAssignNumbers, NumberStart: 1, NumberStep: 101, IDs: sel[:1]},
	} {
		if _, err := h.svc.BulkUpdateChannels(h.ctx, req); !errors.As(err, &verr) {
			t.Errorf("%+v: %v", req, err)
		}
	}
}

// TestBulkAssignNumbers covers AK-L-055 for «Nummern vergeben» (E-28-17 (A): the number is the
// order by hand): a swap of 1 and 2 in one action, only empty ones, and all or nothing (15 3.5): a
// number a channel outside the numbering keeps (number_taken with that channel) or one beyond 9999
// changes no channel and names every failed row; start or step 0 is invalid.
func TestBulkAssignNumbers(t *testing.T) {
	h := newHarness(t)
	src := h.createURLSource("L", h.put("/l.m3u", m3u(streamBase, 8, nil)))
	h.runImport(src.ID)
	ids := h.channelIDs(src.ID)
	ch := func(i int) int64 {
		return ids[[]string{"", "s001.invalid", "s002.invalid", "s003.invalid", "s004.invalid", "s005.invalid", "s006.invalid", "s007.invalid", "s008.invalid"}[i]]
	}
	number := func(i int) int { return h.count(`SELECT coalesce(number, 0) FROM live_channels WHERE id = ?`, ch(i)) }
	numberLocks := func() int { return h.count(`SELECT count(*) FROM live_channel_locks WHERE field = 'number'`) }

	// Swap 1 and 2: channel 2 first by name.
	must(h.svc.UpdateChannel(h.ctx, ch(2), model.LiveChannelUpdate{Name: ptr("Aaa")}))
	res := must(h.svc.BulkUpdateChannels(h.ctx, model.LiveBulkRequest{Action: model.LiveBulkAssignNumbers, IDs: []int64{ch(1), ch(2)},
		Sort: "name", NumberStart: 1, NumberStep: 1, NumberOverwrite: true}))
	if res.Changed != 2 || len(res.Errors) != 0 || number(2) != 1 || number(1) != 2 {
		t.Errorf("swap: %+v, numbers %d %d", res, number(1), number(2))
	}
	if numberLocks() != 2 {
		t.Error("swap without the lock number")
	}

	// 3 and 4 from 7 with overwrite: channels 7 and 8 outside the numbering hold 7 and 8. Both rows
	// are named, nothing moves.
	res = must(h.svc.BulkUpdateChannels(h.ctx, model.LiveBulkRequest{Action: model.LiveBulkAssignNumbers, IDs: []int64{ch(3), ch(4)},
		NumberStart: 7, NumberStep: 1, NumberOverwrite: true}))
	if res.Changed != 0 || len(res.Errors) != 2 || res.Errors[0] != (model.LiveBulkError{ChannelID: ch(3), Code: bulkNumberTaken, OtherChannelID: ch(7)}) ||
		res.Errors[1] != (model.LiveBulkError{ChannelID: ch(4), Code: bulkNumberTaken, OtherChannelID: ch(8)}) || number(3) != 3 || number(4) != 4 {
		t.Errorf("taken: %+v", res)
	}

	// 5 and 6 from 6: 5 may take the 6 of channel 6, which moves on to 7, held by channel 7 outside:
	// only 6 is named, and nothing moves, 5 neither (all or nothing).
	res = must(h.svc.BulkUpdateChannels(h.ctx, model.LiveBulkRequest{Action: model.LiveBulkAssignNumbers, IDs: []int64{ch(5), ch(6)},
		NumberStart: 6, NumberStep: 1, NumberOverwrite: true}))
	if res.Changed != 0 || len(res.Errors) != 1 || res.Errors[0] != (model.LiveBulkError{ChannelID: ch(6), Code: bulkNumberTaken, OtherChannelID: ch(7)}) ||
		number(5) != 5 || number(6) != 6 || numberLocks() != 2 {
		t.Errorf("chain: %+v, numbers %d %d, %d locks", res, number(5), number(6), numberLocks())
	}

	// Only empty ones: 7 and 8 lose their number by hand, 3 keeps 3; numbers from 20, step 10.
	must(h.svc.UpdateChannel(h.ctx, ch(7), model.LiveChannelUpdate{Number: ptr(0)}))
	must(h.svc.UpdateChannel(h.ctx, ch(8), model.LiveChannelUpdate{Number: ptr(0)}))
	res = must(h.svc.BulkUpdateChannels(h.ctx, model.LiveBulkRequest{Action: model.LiveBulkAssignNumbers, IDs: []int64{ch(3), ch(7), ch(8)},
		NumberStart: 20, NumberStep: 10}))
	if res.Changed != 2 || len(res.Errors) != 0 || number(3) != 3 || number(7) != 20 || number(8) != 30 {
		t.Errorf("only empty: %+v, numbers %d %d %d", res, number(3), number(7), number(8))
	}

	// Beyond 9999: out_of_range for that row, and the row before keeps its number too.
	must(h.svc.UpdateChannel(h.ctx, ch(8), model.LiveChannelUpdate{Number: ptr(0)}))
	res = must(h.svc.BulkUpdateChannels(h.ctx, model.LiveBulkRequest{Action: model.LiveBulkAssignNumbers, IDs: []int64{ch(7), ch(8)},
		NumberStart: 9999, NumberStep: 1, NumberOverwrite: true}))
	if res.Changed != 0 || len(res.Errors) != 1 || res.Errors[0] != (model.LiveBulkError{ChannelID: ch(8), Code: bulkOutOfRange}) ||
		number(7) != 20 || number(8) != 0 {
		t.Errorf("range: %+v", res)
	}

	// Start or step 0 is invalid, never a silent default.
	for field, req := range map[string]model.LiveBulkRequest{
		"numbers.start": {Action: model.LiveBulkAssignNumbers, IDs: []int64{ch(8)}, NumberStep: 1},
		"numbers.step":  {Action: model.LiveBulkAssignNumbers, IDs: []int64{ch(8)}, NumberStart: 1},
	} {
		var verr *model.ValidationError
		if _, err := h.svc.BulkUpdateChannels(h.ctx, req); !errors.As(err, &verr) || len(verr.Fields) != 1 ||
			verr.Fields[0] != (model.FieldError{Field: field, Code: "invalid"}) {
			t.Errorf("%s 0: %v", field, err)
		}
	}

	// The order by number stays the order of the list after an import (locks).
	h.runImport(src.ID)
	if number(1) != 2 || number(2) != 1 || number(7) != 20 {
		t.Errorf("an import changed numbers by hand: %d %d %d", number(1), number(2), number(7))
	}
}

// TestBulkFilterCapped: a filter that matches more channels than ids may name is refused before
// anything is written (security review of stage 1b, S1).
func TestBulkFilterCapped(t *testing.T) {
	h := newHarness(t)
	tx, err := h.db.Write.BeginTx(h.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= maxBulkIDs+1; i++ {
		if _, err := tx.ExecContext(h.ctx, `INSERT INTO live_channels (id, name, name_norm, sort_key, created_at, updated_at) VALUES (?, 'K', 'k', 'k', 0, 0)`, i); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var verr *model.ValidationError
	_, err = h.svc.BulkUpdateChannels(h.ctx, model.LiveBulkRequest{Action: model.LiveBulkDisable, Filter: &model.AdminLiveChannelQuery{}})
	if !errors.As(err, &verr) || verr.Fields[0] != (model.FieldError{Field: "filter", Code: "too_many"}) {
		t.Fatalf("a filter of %d channels: %v", maxBulkIDs+1, err)
	}
	if n := h.count(`SELECT count(*) FROM live_channels WHERE enabled = 0`); n != 0 {
		t.Errorf("%d channels disabled", n)
	}
}
