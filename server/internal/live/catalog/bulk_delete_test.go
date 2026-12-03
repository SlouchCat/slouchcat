package catalog

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// TestBulkDelete (contract 1.56.0, tenth addendum to question 37, LA-05 «Löschen …»): delete takes
// channels without a present source entry and missing ones, by ids or by the filter «Ohne Quelle»,
// all or nothing: a channel that still has a source deletes nothing and is named has_source. A
// deleted channel is a tombstone like with deleteLiveChannel (favourites go, appointments are
// cancelled with a bell), every one is told as deleted, and an id deleted before is not_found.
func TestBulkDelete(t *testing.T) {
	h := newHarness(t)
	src := h.createURLSource("A", h.put("/a.m3u", m3u(streamBase, 6, nil)))
	h.runImport(src.ID)
	ids := h.channelIDs(src.ID)
	orphan1, orphan2, orphan3 := ids["s001.invalid"], ids["s002.invalid"], ids["s003.invalid"]
	missing, sourced := ids["s004.invalid"], ids["s005.invalid"]
	// Without source as after «Behalten, ohne Quelle und ausgeblendet» (LA-02), and one missing.
	for _, id := range []int64{orphan1, orphan2, orphan3} {
		h.exec(`DELETE FROM live_channel_streams WHERE channel_id = ?`, id)
	}
	h.exec(`UPDATE live_channels SET missing_since = 1 WHERE id = ?`, missing)
	p := h.profile(1)
	h.exec(`INSERT INTO live_favorites (profile_id, channel_id, position, created_at) VALUES (?, ?, 0, 0)`, p, orphan1)
	h.recording("01KDVC00000000000000000BD1", "single", p, orphan1, 10_000_000_000_000, "scheduled")
	var told []int64
	h.svc.OnChannelChange(func(c ChannelChange) {
		if c.Deleted {
			told = append(told, c.ChannelID)
		}
	})
	alive := func(id int64) bool {
		return h.count(`SELECT count(*) FROM live_channels WHERE id = ? AND deleted_at IS NULL`, id) == 1
	}

	// A channel with a source among them: nothing is deleted, the one is named.
	res, err := h.svc.BulkUpdateChannels(h.ctx, model.LiveBulkRequest{Action: model.LiveBulkDelete, IDs: []int64{orphan1, sourced, missing}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Changed != 0 || len(res.Errors) != 1 || res.Errors[0] != (model.LiveBulkError{ChannelID: sourced, Code: "has_source"}) {
		t.Errorf("with a source: %+v", res)
	}
	if !alive(orphan1) || !alive(missing) || len(told) != 0 {
		t.Errorf("all or nothing: deleted %v", told)
	}

	// By ids: a channel without source and a missing one.
	res, err = h.svc.BulkUpdateChannels(h.ctx, model.LiveBulkRequest{Action: model.LiveBulkDelete, IDs: []int64{orphan1, missing, orphan1}})
	if err != nil || res.Changed != 2 || len(res.Errors) != 0 {
		t.Fatalf("by ids: %+v %v", res, err)
	}
	if alive(orphan1) || alive(missing) {
		t.Error("by ids: still there")
	}
	if n := h.count(`SELECT count(*) FROM live_favorites WHERE channel_id = ?`, orphan1); n != 0 {
		t.Errorf("%d favourites of a deleted channel", n)
	}
	if r := h.recRow("01KDVC00000000000000000BD1"); !strings.HasSuffix(r, "|cancelled|channel_deleted") {
		t.Errorf("appointment %s", r)
	}
	if n := h.count(`SELECT count(*) FROM notifications WHERE profile_id = ? AND kind = 'live_channel_gone'`, p); n != 1 {
		t.Errorf("%d bells live_channel_gone, want 1", n)
	}

	// Deleted before: like an unknown id, 422 ids not_found.
	var verr *model.ValidationError
	if _, err := h.svc.BulkUpdateChannels(h.ctx, model.LiveBulkRequest{Action: model.LiveBulkDelete, IDs: []int64{orphan1}}); !errors.As(err, &verr) {
		t.Errorf("deleted before: %v", err)
	}

	// By the filter «Ohne Quelle»: the two left, the channels with a source stay.
	res, err = h.svc.BulkUpdateChannels(h.ctx, model.LiveBulkRequest{Action: model.LiveBulkDelete,
		Filter: &model.AdminLiveChannelQuery{Statuses: []string{"no_source"}}})
	if err != nil || res.Changed != 2 || len(res.Errors) != 0 {
		t.Fatalf("by filter: %+v %v", res, err)
	}
	if alive(orphan2) || alive(orphan3) || !alive(sourced) || !alive(ids["s006.invalid"]) {
		t.Error("by filter: wrong channels")
	}
	slices.Sort(told)
	want := []int64{orphan1, orphan2, orphan3, missing}
	slices.Sort(want)
	if !slices.Equal(told, want) {
		t.Errorf("told deleted %v, want %v", told, want)
	}

	// A filter that matches a channel with a source: 409 for it, nothing deleted.
	res, err = h.svc.BulkUpdateChannels(h.ctx, model.LiveBulkRequest{Action: model.LiveBulkDelete, Filter: &model.AdminLiveChannelQuery{}})
	if err != nil || res.Changed != 0 || len(res.Errors) != 2 {
		t.Errorf("filter with sources: %+v %v", res, err)
	}
}

// TestBulkDeleteRuleInTx: deleteChannels reads the rule in the write transaction, not from the
// selection before it. A channel that got a present source entry after the selection is has_source
// and nothing is deleted; one deleted after the selection is 422 ids not_found.
func TestBulkDeleteRuleInTx(t *testing.T) {
	h := newHarness(t)
	src := h.createURLSource("A", h.put("/a.m3u", m3u(streamBase, 3, nil)))
	h.runImport(src.ID)
	ids := h.channelIDs(src.ID)
	orphan, sourced, gone := ids["s001.invalid"], ids["s002.invalid"], ids["s003.invalid"]
	for _, id := range []int64{orphan, gone} {
		h.exec(`DELETE FROM live_channel_streams WHERE channel_id = ?`, id)
	}
	if err := h.svc.DeleteChannel(h.ctx, gone); err != nil {
		t.Fatal(err)
	}
	run := func(sel ...int64) ([]int64, []model.LiveBulkError, error) {
		var changed []int64
		var errs []model.LiveBulkError
		err := h.svc.inTx(h.ctx, func(q *liveq.Queries) error {
			var err error
			changed, errs, err = h.svc.deleteChannels(h.ctx, q, sel, h.svc.nowMs())
			return err
		})
		return changed, errs, err
	}

	// sourced stands for a channel that had no source at the selection and has one now.
	changed, errs, err := run(orphan, sourced)
	if err != nil || len(changed) != 0 || len(errs) != 1 || errs[0] != (model.LiveBulkError{ChannelID: sourced, Code: "has_source"}) {
		t.Errorf("source after the selection: %v %+v %v", changed, errs, err)
	}
	if n := h.count(`SELECT count(*) FROM live_channels WHERE id = ? AND deleted_at IS NULL`, orphan); n != 1 {
		t.Error("all or nothing: the channel without source went")
	}

	// gone was deleted after the selection: like an unknown id, nothing deleted.
	var verr *model.ValidationError
	if _, _, err := run(orphan, gone); !errors.As(err, &verr) {
		t.Errorf("deleted after the selection: %v, want 422 ids not_found", err)
	}
	if n := h.count(`SELECT count(*) FROM live_channels WHERE id = ? AND deleted_at IS NULL`, orphan); n != 1 {
		t.Error("the refused transaction deleted a channel")
	}
}
