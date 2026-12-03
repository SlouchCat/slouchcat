package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Bulk changes of the BulkBar (LA-05, LTV-006.09, .10, .16; 08 3.8): one action on many channels,
// in batches of 500 in one write transaction. A changed field is locked, so the import keeps it
// (07 7.2). The method satisfies api.LiveBulkService.

// Codes of LiveBulkError.
const (
	bulkNumberTaken = "number_taken"
	bulkOutOfRange  = "out_of_range"
	bulkHasSource   = model.LiveConflictHasSource // delete of a channel with a present source entry
)

// maxBulkIDs is the most channels one request names (contract LiveBulkRequest.ids).
const maxBulkIDs = 10000

// bulkLock is the lock an action sets; enable and disable lock nothing, and neither does
// set_strategy: the import never writes the strategy (stage 3).
var bulkLock = map[string]string{
	model.LiveBulkAddGroup: "groups", model.LiveBulkRemoveGroup: "groups",
	model.LiveBulkSetCountry: "country", model.LiveBulkSetLanguage: "language",
	model.LiveBulkAddCategory: "categories", model.LiveBulkRemoveCategory: "categories",
}

// BulkUpdateChannels applies one action to the channels of req (bulkUpdateLiveChannels). A
// filter takes the channels as of the request, at most maxBulkIDs. assign_numbers numbers the
// channels in the order req.Sort, all or nothing: with an entry in Errors (number_taken with the
// holder, out_of_range) no channel changed and Changed is 0. delete (contract 1.56.0, tenth
// addendum to question 37) deletes the channels like DeleteChannel, all or nothing too: with a
// channel that still has a source (has_source) no channel is deleted.
func (s *Service) BulkUpdateChannels(ctx context.Context, req model.LiveBulkRequest) (model.LiveBulkResult, error) {
	value, err := s.checkBulk(ctx, &req)
	if err != nil {
		return model.LiveBulkResult{}, err
	}
	sel, err := s.bulkSelection(ctx, req)
	if err != nil {
		return model.LiveBulkResult{}, err
	}
	ids := make([]int64, len(sel))
	for i, v := range sel {
		ids[i] = v.row.ID
	}
	res := model.LiveBulkResult{Errors: []model.LiveBulkError{}}
	var changed []int64
	err = s.inTx(ctx, func(q *liveq.Queries) error {
		now := s.nowMs()
		var err error
		if req.Action == model.LiveBulkAssignNumbers {
			changed, res.Errors, err = assignNumbers(ctx, q, ids, req, now)
			return err
		}
		if req.Action == model.LiveBulkDelete {
			changed, res.Errors, err = s.deleteChannels(ctx, q, ids, now)
			return err
		}
		if req.Action == model.LiveBulkSetStrategy {
			if err := checkSchedule(ctx, q, bulkSchedule(req, value)); err != nil {
				return err
			}
		}
		if changed, err = bulkApply(ctx, q, ids, req, value, now); err != nil {
			return err
		}
		if field := bulkLock[req.Action]; field != "" {
			return lockChannels(ctx, q, ids, field, now)
		}
		return nil
	})
	if err != nil {
		return model.LiveBulkResult{}, err
	}
	res.Changed = len(changed)
	// Warn and not Info like the changes of a source (SM-41): ids and counts only (rule 10).
	s.log.WarnContext(ctx, "live channels changed in bulk", "action", req.Action, "channels", len(ids), "changed", res.Changed,
		"failed", len(res.Errors), "group_id", req.GroupID, "by_filter", req.Filter != nil)
	if req.Action == model.LiveBulkEnable || req.Action == model.LiveBulkDisable {
		missing := map[int64]bool{}
		for _, v := range sel {
			missing[v.row.ID] = v.row.MissingSince.Valid
		}
		for _, id := range changed {
			on := req.Action == model.LiveBulkEnable
			s.tellChannel(ChannelChange{ChannelID: id, Enabled: on, Returned: on && !missing[id]})
		}
	}
	if req.Action == model.LiveBulkSetStrategy {
		s.tellReception(ReceptionChange{Channels: changed})
	}
	if req.Action == model.LiveBulkDelete {
		for _, id := range changed {
			s.tellChannel(ChannelChange{ChannelID: id, Deleted: true})
		}
	}
	return res, nil
}

// checkBulk validates req and returns the value of a country, language or category action;
// *model.ValidationError.
func (s *Service) checkBulk(ctx context.Context, req *model.LiveBulkRequest) (string, error) {
	var verr *model.ValidationError
	if len(req.IDs) > maxBulkIDs {
		verr = verr.Add("ids", "too_many")
	}
	value := strings.TrimSpace(req.Value)
	switch req.Action {
	case model.LiveBulkEnable, model.LiveBulkDisable, model.LiveBulkDelete:
	case model.LiveBulkAddGroup, model.LiveBulkRemoveGroup:
		if req.GroupID <= 0 {
			verr = verr.Add("groupId", "required")
		} else if _, err := s.read.GetLiveGroup(ctx, req.GroupID); errors.Is(err, sql.ErrNoRows) {
			verr = verr.Add("groupId", "not_found")
		} else if err != nil {
			return "", fmt.Errorf("read live group: %w", err)
		}
	case model.LiveBulkSetCountry:
		value = strings.ToUpper(value)
		if value != "" && (len(value) != 2 || strings.ContainsFunc(value, func(r rune) bool { return r < 'A' || r > 'Z' })) {
			verr = verr.Add("value", "invalid_value")
		}
	case model.LiveBulkSetLanguage:
		value = strings.ToLower(value)
		if value != "" && (len(value) < 2 || len(value) > 3 || strings.ContainsFunc(value, func(r rune) bool { return r < 'a' || r > 'z' })) {
			verr = verr.Add("value", "invalid_value")
		}
	case model.LiveBulkAddCategory, model.LiveBulkRemoveCategory:
		if !slices.Contains(Categories, value) {
			verr = verr.Add("value", "invalid_value")
		}
	case model.LiveBulkSetStrategy: // stage 3, «Empfang …» of the BulkBar
		switch {
		case !slices.Contains(channelStrategies, value):
			verr = verr.Add("value", "invalid_value")
		case value == model.LiveStrategyScheduled && req.ScheduleID <= 0:
			verr = verr.Add("scheduleId", "required")
		}
	case model.LiveBulkAssignNumbers:
		switch {
		case req.NumberStart == 0:
			verr = verr.Add("numbers.start", "invalid")
		case req.NumberStart < 1 || req.NumberStart > maxChannelNumber:
			verr = verr.Add("numbers.start", "out_of_range")
		}
		switch {
		case req.NumberStep == 0:
			verr = verr.Add("numbers.step", "invalid")
		case req.NumberStep < 1 || req.NumberStep > 100:
			verr = verr.Add("numbers.step", "out_of_range")
		}
		if !slices.Contains([]string{"", "number", "name", "status"}, req.Sort) {
			verr = verr.Add("sort", "invalid_value")
		}
	default:
		verr = verr.Add("action", "invalid_value")
	}
	if verr != nil {
		return "", verr
	}
	return value, nil
}

// bulkSelection returns the channels of req in the order req.Sort: the ids (an unknown one is a
// *model.ValidationError) or every channel the filter matches now.
func (s *Service) bulkSelection(ctx context.Context, req model.LiveBulkRequest) ([]*channelView, error) {
	views, err := s.channelViews(ctx)
	if err != nil {
		return nil, err
	}
	var sel []*channelView
	if req.Filter != nil {
		needle := nameNorm(req.Filter.Q)
		for _, v := range views {
			if matchChannel(v, *req.Filter, needle) {
				sel = append(sel, v)
			}
		}
		// A filter names at most as many channels as ids may (security review of stage 1b, S1).
		if len(sel) > maxBulkIDs {
			var verr *model.ValidationError
			return nil, verr.Add("filter", "too_many")
		}
	} else {
		byID := make(map[int64]*channelView, len(views))
		for _, v := range views {
			byID[v.row.ID] = v
		}
		seen := make(map[int64]bool, len(req.IDs))
		for _, id := range req.IDs {
			v := byID[id]
			if v == nil {
				var verr *model.ValidationError
				return nil, verr.Add("ids", "not_found")
			}
			if !seen[id] {
				seen[id] = true
				sel = append(sel, v)
			}
		}
	}
	sortChannels(sel, req.Sort)
	return sel, nil
}

// bulkApply runs every action but assign_numbers in batches and returns the changed channels.
func bulkApply(ctx context.Context, q *liveq.Queries, ids []int64, req model.LiveBulkRequest, value string, now int64) ([]int64, error) {
	seen := map[int64]bool{}
	var out []int64
	for b := range slices.Chunk(ids, batchSize) {
		var got []int64
		var err error
		switch req.Action {
		case model.LiveBulkEnable, model.LiveBulkDisable:
			got, err = q.BulkSetLiveChannelEnabled(ctx, liveq.BulkSetLiveChannelEnabledParams{Enabled: boolInt(req.Action == model.LiveBulkEnable), Now: now, Ids: b})
		case model.LiveBulkAddGroup:
			got, err = q.AddLiveGroupChannels(ctx, liveq.AddLiveGroupChannelsParams{GroupID: req.GroupID, ChannelIds: b})
		case model.LiveBulkRemoveGroup:
			got, err = q.RemoveLiveGroupChannels(ctx, liveq.RemoveLiveGroupChannelsParams{GroupID: req.GroupID, ChannelIds: b})
		case model.LiveBulkSetCountry:
			got, err = q.BulkSetLiveChannelCountry(ctx, liveq.BulkSetLiveChannelCountryParams{Country: nullString(value), Now: now, Ids: b})
		case model.LiveBulkSetLanguage:
			got, err = q.BulkSetLiveChannelLanguage(ctx, liveq.BulkSetLiveChannelLanguageParams{Language: nullString(value), Now: now, Ids: b})
		case model.LiveBulkAddCategory:
			got, err = q.BulkAddLiveChannelCategory(ctx, liveq.BulkAddLiveChannelCategoryParams{Category: value, Ids: b})
		case model.LiveBulkRemoveCategory:
			got, err = q.BulkRemoveLiveChannelCategory(ctx, liveq.BulkRemoveLiveChannelCategoryParams{Category: value, Ids: b})
		case model.LiveBulkSetStrategy:
			got, err = q.BulkSetLiveChannelStrategy(ctx, liveq.BulkSetLiveChannelStrategyParams{
				Strategy: sql.NullString{String: value, Valid: value != model.LiveStrategyDefault}, ScheduleID: bulkSchedule(req, value),
				Now: now, Ids: b})
		}
		if err != nil {
			return nil, fmt.Errorf("live bulk %s: %w", req.Action, err)
		}
		for _, id := range got {
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	return out, nil
}

// bulkSchedule is the schedule set_strategy stores: the one of the request with scheduled, none
// otherwise.
func bulkSchedule(req model.LiveBulkRequest, value string) sql.NullInt64 {
	if value != model.LiveStrategyScheduled {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: req.ScheduleID, Valid: true}
}

// deleteChannels makes a tombstone of every channel ids (07 10.4), with the rule of DeleteChannel
// read in this transaction: a channel with a present source entry that is not missing itself is
// has_source. All or nothing: with such a channel nothing is deleted and every such channel is
// returned.
func (s *Service) deleteChannels(ctx context.Context, q *liveq.Queries, ids []int64, now int64) ([]int64, []model.LiveBulkError, error) {
	var errs []model.LiveBulkError
	for _, id := range ids {
		c, err := q.GetLiveChannel(ctx, id)
		if errors.Is(err, sql.ErrNoRows) { // deleted since the selection, like an unknown id
			var verr *model.ValidationError
			return nil, nil, verr.Add("ids", "not_found")
		} else if err != nil {
			return nil, nil, fmt.Errorf("read live channel: %w", err)
		}
		present, err := q.CountLiveChannelPresentStreams(ctx, id)
		if err != nil {
			return nil, nil, fmt.Errorf("count live streams: %w", err)
		}
		if present > 0 && !c.MissingSince.Valid {
			errs = append(errs, model.LiveBulkError{ChannelID: id, Code: bulkHasSource})
		}
	}
	if len(errs) > 0 {
		return nil, errs, nil
	}
	for _, id := range ids {
		if err := s.tombstone(ctx, q, id, now); err != nil {
			return nil, nil, err
		}
	}
	return ids, nil, nil
}

// assignNumbers gives the channels ids (in their order) the numbers start, start+step, … (the
// number is the order by hand, E-28-17 (A)); without overwrite only the channels without a number
// take part. All or nothing (15 3.5, the form prevents doubled numbers with an error per row): a
// number beyond 9999 (out_of_range) or one a channel outside the numbering holds (number_taken
// with that channel) changes no channel and returns every such channel; a number a channel of the
// numbering holds is free, since that channel moves too. One pass over the channels, O(n); the
// numbers are written in two phases (clear, then set), so a swap never meets the unique index.
func assignNumbers(ctx context.Context, q *liveq.Queries, ids []int64, req model.LiveBulkRequest, now int64) ([]int64, []model.LiveBulkError, error) {
	rows, err := q.ListLiveChannelNumbers(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("read live channel numbers: %w", err)
	}
	cur := make(map[int64]int64, len(rows))    // channel -> number
	holder := make(map[int64]int64, len(rows)) // number -> channel
	for _, r := range rows {
		cur[r.ID], holder[r.Number] = r.Number, r.ID
	}
	var part []int64 // the channels that take part, in order
	for _, id := range ids {
		if req.NumberOverwrite || cur[id] == 0 {
			part = append(part, id)
		}
	}
	inPart := make(map[int64]bool, len(part))
	for _, id := range part {
		inPart[id] = true
	}
	target := make(map[int64]int64, len(part))
	var errs []model.LiveBulkError
	for i, id := range part {
		n := int64(req.NumberStart) + int64(i)*int64(req.NumberStep)
		target[id] = n
		if n > maxChannelNumber {
			errs = append(errs, model.LiveBulkError{ChannelID: id, Code: bulkOutOfRange})
		} else if h, ok := holder[n]; ok && h != id && !inPart[h] {
			errs = append(errs, model.LiveBulkError{ChannelID: id, Code: bulkNumberTaken, OtherChannelID: h})
		}
	}
	if len(errs) > 0 {
		return nil, errs, nil
	}
	var changed []int64
	for _, id := range part {
		if cur[id] != target[id] {
			changed = append(changed, id)
		}
	}
	for _, phase := range []bool{false, true} {
		for _, id := range changed {
			n := sql.NullInt64{}
			if phase {
				n = sql.NullInt64{Int64: target[id], Valid: true}
			} else if cur[id] == 0 {
				continue
			}
			if err := q.SetLiveChannelNumber(ctx, liveq.SetLiveChannelNumberParams{ID: id, Num: n, Now: now}); err != nil {
				return nil, nil, fmt.Errorf("number live channel: %w", err)
			}
		}
	}
	if err := lockChannels(ctx, q, part, "number", now); err != nil {
		return nil, nil, err
	}
	return changed, nil, nil
}
