package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Merging channels (previewLiveChannelMerge, mergeLiveChannels; LA-07, 07 7.4, RD-11). Only on
// command (LTV-006.18). One transaction: the source entries of the given up channels move to the
// channel that stays in the chosen ranking, the chosen values are taken over and locked, the groups
// are united unless unionGroups is false, favourites and «zuletzt gesehen» move with UPDATE OR
// IGNORE (doubles fall away), dismissed pairs follow the channel that stays, and the given up
// channels become tombstones with merged_into. Their receivers end within 5 s after the commit, so
// a channel never has two receivers on one source entry (T-2, interpretation B-9): that needs the
// confirmation of their viewers like a change of a source. Reminders, schedules and the EPG mapping
// come with stages 2 and 5 (interpretation B-10). Stage 5 (07 7.4, 10.4, 08 3.8): the appointments
// of the recordings move to the channel that stays, one per profile and programme or time (the
// others are cancelled with the reason merged, RD-11); a merge while a channel given up records is
// refused (409 live_conflict running), recordings that ran keep their channel id and name. Stage 6
// (07 7.4, interpretation Z-22): the recording rules move too, united with an equal rule of the
// profile on the channel that stays (mergeRules); a deleted channel ends its rules (tombstone).

const maxMergeChannels = 20 // contract LiveMergeRequest.mergeIds

// ReceiverEnd is told after the commit of a merge or a split (interpretation B-9): the receiver
// of ChannelID ends within 5 s, viewers included. StreamID 0: the channel was merged into another
// one, every receiver of it ends. Otherwise the source entry StreamID moved to a new channel: the
// receiver of ChannelID ends only while it runs on that entry and connects again with its next one.
type ReceiverEnd struct {
	ChannelID int64
	StreamID  int64
}

// StreamRunning is the optional part of Running a split asks: the viewers on the receiver of a
// channel while it runs on streamID. Without it a split asks for the viewers of the whole channel.
type StreamRunning interface {
	StreamViewers(channelID, streamID int64) int
}

// OnReceiverEnd adds a listener of ReceiverEnd (same rules as OnSourceChange).
func (s *Service) OnReceiverEnd(fn func(ReceiverEnd)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.endFns = append(s.endFns, fn)
}

func (s *Service) tellEnd(e ReceiverEnd) {
	s.mu.Lock()
	fns := slices.Clone(s.endFns)
	s.mu.Unlock()
	for _, fn := range fns {
		fn(e)
	}
}

// mergePlan is what a merge does, computed before its transaction.
type mergePlan struct {
	keep    liveq.LiveChannel
	byID    map[int64]liveq.LiveChannel
	streams map[int64][]int64 // per channel, in rank order
	order   []int64           // the ranking after the merge
	moved   int               // favourites that move
	dropped int               // favourites, recent entries and appointments that fall away
	// scheduled are the appointments of recordings that move (stage 5, 08 3.8).
	scheduled int
}

// PreviewMerge says what MergeChannels would do and changes nothing.
func (s *Service) PreviewMerge(ctx context.Context, req model.LiveMergeRequest) (model.LiveMergePreview, error) {
	p, err := s.planMerge(ctx, s.read, req)
	if err != nil {
		return model.LiveMergePreview{}, err
	}
	return model.LiveMergePreview{KeepID: req.KeepID, FavoritesMoved: p.moved, DuplicatesDropped: p.dropped,
		RunningViewers: s.mergeViewers(req.MergeIDs), StreamIDs: p.order, ScheduledMoved: p.scheduled}, nil
}

// mergeViewers counts the viewers on the receivers of the channels that are given up.
func (s *Service) mergeViewers(ids []int64) int {
	if s.running == nil {
		return 0
	}
	n := 0
	for _, id := range ids {
		n += s.running.ChannelViewers(id)
	}
	return n
}

// planMerge checks the request (422 for anything the administrator chose wrong, also an unknown
// or deleted channel) and computes the ranking and the numbers of the summary.
func (s *Service) planMerge(ctx context.Context, q *liveq.Queries, req model.LiveMergeRequest) (*mergePlan, error) {
	var verr *model.ValidationError
	if req.KeepID < 1 {
		verr = verr.Add("keepId", "invalid")
	}
	if len(req.MergeIDs) < 1 || len(req.MergeIDs) > maxMergeChannels {
		verr = verr.Add("mergeIds", "invalid")
	}
	in := map[int64]bool{req.KeepID: true}
	for _, id := range req.MergeIDs {
		if id < 1 || in[id] {
			verr = verr.Add("mergeIds", "invalid") // keepId among them, or a channel twice
			break
		}
		in[id] = true
	}
	for field, id := range map[string]int64{"take.name": req.TakeName, "take.logo": req.TakeLogo, "take.number": req.TakeNumber,
		"take.countryLanguageCategories": req.TakeCountryLanguageCategories, "take.epg": req.TakeEPG} {
		if id != 0 && !in[id] {
			verr = verr.Add(field, "invalid")
		}
	}
	if verr != nil {
		return nil, verr
	}
	p := &mergePlan{byID: map[int64]liveq.LiveChannel{}, streams: map[int64][]int64{}}
	all := append([]int64{req.KeepID}, req.MergeIDs...)
	for i, id := range all {
		c, err := q.GetLiveChannel(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			field := "mergeIds"
			if i == 0 {
				field = "keepId"
			}
			return nil, verr.Add(field, "invalid")
		}
		if err != nil {
			return nil, fmt.Errorf("get live channel: %w", err)
		}
		p.byID[id] = c
		ids, err := q.ListLiveChannelStreamIDs(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("list live streams: %w", err)
		}
		p.streams[id] = ids
		p.order = append(p.order, ids...)
	}
	p.keep = p.byID[req.KeepID]
	if req.StreamOrder != nil {
		a, b := slices.Clone(p.order), slices.Clone(req.StreamOrder)
		slices.Sort(a)
		slices.Sort(b)
		if !slices.Equal(a, b) {
			return nil, verr.Add("streamOrder", "invalid")
		}
		p.order = slices.Clone(req.StreamOrder)
	}
	// Favourites and recent entries: a profile keeps one per channel (RD-11); the first given up
	// channel in the order of mergeIds wins, as UPDATE OR IGNORE in the transaction.
	for i, list := range []func(context.Context, int64) ([]int64, error){q.ListLiveMergeFavoriteProfiles, q.ListLiveMergeRecentProfiles} {
		have := map[int64]bool{}
		for _, id := range all {
			profiles, err := list(ctx, id)
			if err != nil {
				return nil, fmt.Errorf("list live profile data: %w", err)
			}
			for _, pr := range profiles {
				switch {
				case have[pr]:
					p.dropped++
				case id != req.KeepID && i == 0:
					p.moved++
				}
				have[pr] = true
			}
		}
	}
	moved, n, err := mergeRecordingDoubles(ctx, q, all)
	if err != nil {
		return nil, err
	}
	p.dropped += n
	p.scheduled = moved
	return p, nil
}

// mergeRecordingDoubles counts the appointments of the channels given up (all[1:]) that move to the
// channel that stays and those that fall away as doubles: a single appointment of a programme or a
// manual one of a time the profile has on the channel that stays already, or on a channel given up
// before it (UPDATE OR IGNORE in the order of mergeIds, live_recordings_single_once and _manual_once).
func mergeRecordingDoubles(ctx context.Context, q *liveq.Queries, all []int64) (moved, dropped int, err error) {
	have := map[string]bool{}
	for i, id := range all {
		rows, err := q.ListLiveMergeRecordings(ctx, sql.NullInt64{Int64: id, Valid: true})
		if err != nil {
			return 0, 0, fmt.Errorf("list live recordings: %w", err)
		}
		for _, r := range rows {
			moves := r.State == "scheduled" || r.State == "suspended"
			if i > 0 && !moves {
				continue // stays on the tombstone
			}
			var key string
			switch r.Kind {
			case "single":
				key = fmt.Sprintf("s|%d|%d|%s", r.ProfileID.Int64, r.ProgStartUtc.Int64, r.ProgTitleNorm.String)
			case "manual":
				key = fmt.Sprintf("m|%d|%d|%d", r.ProfileID.Int64, r.CoreStart, r.CoreEnd.Int64)
			}
			switch {
			case i > 0 && key != "" && have[key]:
				dropped++
			case i > 0:
				moved++
			}
			if key != "" {
				have[key] = true
			}
		}
	}
	return moved, dropped, nil
}

// mergeRecording refuses a merge while a channel given up records (08 3.8): its recording would end
// with the receivers of the tombstone. Merging works once it ended.
func mergeRecording(ctx context.Context, q *liveq.Queries, ids []int64) error {
	for _, id := range ids {
		n, err := q.CountLiveMergeRecording(ctx, sql.NullInt64{Int64: id, Valid: true})
		if err != nil {
			return fmt.Errorf("count live recordings: %w", err)
		}
		if n > 0 {
			return &model.LiveConflictError{Reason: model.LiveConflictRecording}
		}
	}
	return nil
}

// MergeChannels merges req.MergeIDs into req.KeepID (see the top of the file); confirm is the
// number of viewers on the receivers of the given up channels (always required, 0 included).
func (s *Service) MergeChannels(ctx context.Context, req model.LiveMergeRequest, confirm *int) (model.AdminLiveChannel, error) {
	p, err := s.planMerge(ctx, s.read, req)
	if err != nil {
		return model.AdminLiveChannel{}, err
	}
	if err := mergeRecording(ctx, s.read, req.MergeIDs); err != nil {
		return model.AdminLiveChannel{}, err
	}
	if n := s.mergeViewers(req.MergeIDs); confirm == nil || *confirm != n {
		return model.AdminLiveChannel{}, &model.LiveConflictError{Reason: model.LiveConflictConfirmRunning, Viewers: n}
	}
	keep := p.keep
	upd := liveq.UpdateLiveMergeKeepParams{ID: keep.ID, Name: keep.Name, NameNorm: keep.NameNorm, SortKey: keep.SortKey,
		Number: keep.Number, Country: keep.Country, Language: keep.Language, LogoMode: keep.LogoMode, LogoUrlEnc: keep.LogoUrlEnc,
		LogoState: keep.LogoState, LogoHash: keep.LogoHash}
	if t := req.TakeName; t != 0 && t != keep.ID {
		c := p.byID[t]
		upd.Name, upd.NameNorm, upd.SortKey = c.Name, c.NameNorm, c.SortKey
	}
	if t := req.TakeNumber; t != 0 && t != keep.ID {
		upd.Number = p.byID[t].Number
	}
	if t := req.TakeCountryLanguageCategories; t != 0 && t != keep.ID {
		upd.Country, upd.Language = p.byID[t].Country, p.byID[t].Language
	}
	if t := req.TakeLogo; t != 0 && t != keep.ID {
		if err := s.takeLogo(&upd, p.byID[t]); err != nil {
			return model.AdminLiveChannel{}, err
		}
	}
	locks := []string{"streams"} // the ranking is the administrator's now
	for field, t := range map[string]int64{"name": req.TakeName, "logo": req.TakeLogo, "number": req.TakeNumber,
		"country": req.TakeCountryLanguageCategories, "language": req.TakeCountryLanguageCategories,
		"categories": req.TakeCountryLanguageCategories} {
		if t != 0 {
			locks = append(locks, field)
		}
	}
	if !req.UnionGroups {
		locks = append(locks, "groups") // an import does not add the groups of the moved entries
	}
	given := map[int64]bool{}
	for _, id := range req.MergeIDs {
		given[id] = true
	}
	err = s.inTx(ctx, func(q *liveq.Queries) error {
		now := s.nowMs()
		upd.Now = now
		// The same channels and source entries as planned, else an import came in between.
		for id, want := range p.streams {
			if _, err := q.GetLiveChannel(ctx, id); err != nil {
				return &model.LiveConflictError{Reason: model.LiveConflictChanged}
			}
			have, err := q.ListLiveChannelStreamIDs(ctx, id)
			if err != nil {
				return fmt.Errorf("list live streams: %w", err)
			}
			if !slices.Equal(have, want) {
				return &model.LiveConflictError{Reason: model.LiveConflictChanged}
			}
		}
		if err := mergeRecording(ctx, q, req.MergeIDs); err != nil { // a recording began in between
			return err
		}
		var cats []string
		if t := req.TakeCountryLanguageCategories; t != 0 && t != keep.ID {
			var err error
			if cats, err = q.ListLiveChannelCategories(ctx, t); err != nil {
				return fmt.Errorf("list live categories: %w", err)
			}
		}
		// take.epg (stage 2, 09 5): the channel that stays takes the EPG mapping of another one,
		// or none when that one has none; before the tombstones delete the mappings of the others.
		if t := req.TakeEPG; t != 0 && t != keep.ID {
			if err := q.DeleteLiveChannelEPG(ctx, keep.ID); err != nil {
				return fmt.Errorf("replace live epg mapping: %w", err)
			}
			if err := q.CopyLiveChannelEPG(ctx, liveq.CopyLiveChannelEPGParams{ToChannel: keep.ID, Now: now, FromChannel: t}); err != nil {
				return fmt.Errorf("replace live epg mapping: %w", err)
			}
		}
		for i, id := range p.order {
			if _, err := q.MoveLiveChannelStream(ctx, liveq.MoveLiveChannelStreamParams{ID: id, ChannelID: keep.ID, Rank: int64(i + 1), Now: now}); err != nil {
				return fmt.Errorf("move live stream: %w", err)
			}
		}
		for _, id := range req.MergeIDs {
			if err := s.mergeOne(ctx, q, keep.ID, id, given, req.UnionGroups, upd, now); err != nil {
				return err
			}
		}
		if err := q.UpdateLiveMergeKeep(ctx, upd); err != nil {
			return fmt.Errorf("update live channel: %w", err)
		}
		if cats != nil {
			if err := q.DeleteLiveChannelCategories(ctx, keep.ID); err != nil {
				return fmt.Errorf("replace live categories: %w", err)
			}
			for _, c := range cats {
				if err := q.InsertLiveChannelCategory(ctx, liveq.InsertLiveChannelCategoryParams{ChannelID: keep.ID, Category: c}); err != nil {
					return fmt.Errorf("replace live categories: %w", err)
				}
			}
		}
		for _, f := range locks {
			if err := q.LockLiveChannelField(ctx, liveq.LockLiveChannelFieldParams{ChannelID: keep.ID, Field: f, Now: now}); err != nil {
				return fmt.Errorf("lock live channel: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return model.AdminLiveChannel{}, err
	}
	for _, id := range req.MergeIDs {
		s.tellChannel(ChannelChange{ChannelID: id, Deleted: true})
		s.tellEnd(ReceiverEnd{ChannelID: id})
		if s.cacheDir != "" {
			_ = os.RemoveAll(filepath.Join(s.cacheDir, "logos", strconv.FormatInt(id, 10)))
		}
	}
	s.log.WarnContext(ctx, "live channels merged", "keep_id", keep.ID, "merged_ids", req.MergeIDs, "streams", len(p.order),
		"union_groups", req.UnionGroups)
	if upd.LogoState == "queued" {
		s.queueLogos(ctx)
	}
	// The entries moved: the automatic mapping runs; the source of the mapping that stays reads its
	// file again, the channel may be newly wanted (09 3.4).
	epgSource := int64(0)
	if e, err := s.read.GetLiveChannelEPG(ctx, keep.ID); err == nil && e.SourceID.Valid {
		epgSource = e.SourceID.Int64
	}
	s.tellEPGMapping(ctx, epgSource)
	return s.AdminChannel(ctx, keep.ID)
}

// mergeOne moves the profile data, groups and dismissed pairs of one given up channel to keep and
// makes it a tombstone. upd holds the name and number the channel that stays takes; its moved
// appointments take them as their copy.
func (s *Service) mergeOne(ctx context.Context, q *liveq.Queries, keep, id int64, given map[int64]bool, union bool,
	upd liveq.UpdateLiveMergeKeepParams, now int64) error {
	if err := q.KeepLatestLiveMergeRecent(ctx, liveq.KeepLatestLiveMergeRecentParams{FromChannel: id, ToChannel: keep}); err != nil {
		return fmt.Errorf("merge live recent: %w", err)
	}
	if err := q.MoveLiveMergeRecent(ctx, liveq.MoveLiveMergeRecentParams{FromChannel: id, ToChannel: keep}); err != nil {
		return fmt.Errorf("merge live recent: %w", err)
	}
	if err := q.MoveLiveMergeFavorites(ctx, liveq.MoveLiveMergeFavoritesParams{FromChannel: id, ToChannel: keep}); err != nil {
		return fmt.Errorf("merge live favourites: %w", err)
	}
	// Open question (b) of the review of stage 2: a reminder on a tombstone would never fire and
	// never tell its profile. It moves to the channel that stays, where the reconcile run after the
	// merge (tellEPGMapping) keeps, moves or drops it with a message in the bell.
	if err := q.MoveLiveMergeReminders(ctx, liveq.MoveLiveMergeRemindersParams{FromChannel: id, ToChannel: keep, Now: now}); err != nil {
		return fmt.Errorf("merge live reminders: %w", err)
	}
	if err := q.DropLiveMergeReminders(ctx, liveq.DropLiveMergeRemindersParams{FromChannel: id, Now: now}); err != nil {
		return fmt.Errorf("merge live reminders: %w", err)
	}
	// Stage 5: the appointments wander (07 10.4), the doubles are cancelled (RD-11), before the
	// tombstone would cancel them as deleted; the planner reads them again (dvr.Service.ChannelGone).
	from := sql.NullInt64{Int64: id, Valid: true}
	if err := q.MoveLiveMergeRecordings(ctx, liveq.MoveLiveMergeRecordingsParams{ToChannel: sql.NullInt64{Int64: keep, Valid: true},
		ChannelName: upd.Name, ChannelNumber: upd.Number, Now: now, FromChannel: from}); err != nil {
		return fmt.Errorf("merge live recordings: %w", err)
	}
	if err := q.CancelLiveMergeRecordings(ctx, liveq.CancelLiveMergeRecordingsParams{Now: now, FromChannel: from}); err != nil {
		return fmt.Errorf("merge live recordings: %w", err)
	}
	if err := mergeRules(ctx, q, keep, id, now); err != nil { // stage 6, before the tombstone ends them
		return err
	}
	if union {
		if err := q.UniteLiveMergeGroups(ctx, liveq.UniteLiveMergeGroupsParams{FromChannel: id, ToChannel: keep}); err != nil {
			return fmt.Errorf("unite live groups: %w", err)
		}
	}
	pairs, err := q.ListLiveChannelDismissals(ctx, id)
	if err != nil {
		return fmt.Errorf("list live dismissals: %w", err)
	}
	for _, d := range pairs {
		if d.Other == keep || given[d.Other] {
			continue
		}
		pr := pairOf(keep, d.Other)
		if err := q.DismissLiveDuplicatePair(ctx, liveq.DismissLiveDuplicatePairParams{ChannelA: pr.a, ChannelB: pr.b, Now: d.CreatedAt}); err != nil {
			return fmt.Errorf("move live dismissal: %w", err)
		}
	}
	if err := s.tombstone(ctx, q, id, now); err != nil { // deletes its groups and its pairs too
		return err
	}
	if err := q.SetLiveChannelMergedInto(ctx, liveq.SetLiveChannelMergedIntoParams{ID: id, MergedInto: sql.NullInt64{Int64: keep, Valid: true}}); err != nil {
		return fmt.Errorf("mark live channel merged: %w", err)
	}
	return nil
}

// mergeRules moves the recording rules of the channel id given up to keep (stage 6; 07 7.4, 10.4).
// A rule of the same profile and the same series or time on keep is united with it (interpretation
// Z-22): the older rule stays with its filters and the more generous N of the two (none when one
// keeps all; review of the security of stage 6, M-2), the rows and the episode memory of the other
// come to it, the other goes. Only this command of the administrator moves rules; an import never
// does (RD-02, AK-L-323).
func mergeRules(ctx context.Context, q *liveq.Queries, keep, id, now int64) error {
	rules, err := q.ListLiveMergeRules(ctx, liveq.ListLiveMergeRulesParams{ToChannel: sql.NullInt64{Int64: keep, Valid: true},
		FromChannel: sql.NullInt64{Int64: id, Valid: true}})
	if err != nil {
		return fmt.Errorf("list live recording rules: %w", err)
	}
	for _, r := range rules {
		if !r.KeepRuleID.Valid {
			continue
		}
		stay, gone := r.KeepRuleID.String, r.ID
		if older(r.CreatedAt, r.ID, r.KeepCreatedAt.Int64, r.KeepRuleID.String) {
			stay, gone = r.ID, r.KeepRuleID.String
		}
		if err := uniteRules(ctx, q, stay, gone, now); err != nil {
			return err
		}
	}
	if err := q.MoveLiveMergeRules(ctx, liveq.MoveLiveMergeRulesParams{ToChannel: sql.NullInt64{Int64: keep, Valid: true},
		Now: now, FromChannel: sql.NullInt64{Int64: id, Valid: true}}); err != nil {
		return fmt.Errorf("move live recording rules: %w", err)
	}
	return nil
}

// uniteRules gives the rows, the episode memory and the more generous N of the rule gone to the rule
// stay and deletes gone; the mark keep of the rows stays. Of two rows with one key (RD-09) the older stays; the younger gives its key back (r:<id>)
// and, as an appointment, is cancelled with the reason merged. When only one of the two is an
// appointment, the appointment goes: a recording or a running one is never undone.
func uniteRules(ctx context.Context, q *liveq.Queries, stay, gone string, now int64) error {
	doubles, err := q.ListLiveMergeRuleDoubles(ctx, liveq.ListLiveMergeRuleDoublesParams{StayRule: nstring(stay), GoneRule: nstring(gone)})
	if err != nil {
		return fmt.Errorf("list live recording doubles: %w", err)
	}
	for _, d := range doubles {
		drop := d.GoneRow
		goneFirst := older(d.GoneCreatedAt, d.GoneRow, d.StayCreatedAt, d.StayRow)
		if (appointment(d.GoneState) == appointment(d.StayState) && goneFirst) || (appointment(d.StayState) && !appointment(d.GoneState)) {
			drop = d.StayRow
		}
		if err := q.DropLiveMergeRuleDouble(ctx, liveq.DropLiveMergeRuleDoubleParams{Now: now, ID: drop}); err != nil {
			return fmt.Errorf("drop live recording double: %w", err)
		}
	}
	if err := q.MoveLiveMergeRuleRows(ctx, liveq.MoveLiveMergeRuleRowsParams{StayRule: nstring(stay), Now: now, GoneRule: nstring(gone)}); err != nil {
		return fmt.Errorf("move live recordings of a rule: %w", err)
	}
	if err := q.MoveLiveMergeRuleEpisodes(ctx, liveq.MoveLiveMergeRuleEpisodesParams{StayRule: stay, GoneRule: gone}); err != nil {
		return fmt.Errorf("move live rule episodes: %w", err)
	}
	if err := q.WidenLiveMergeRuleKeep(ctx, liveq.WidenLiveMergeRuleKeepParams{GoneRule: gone, StayRule: stay}); err != nil {
		return fmt.Errorf("keep of a live recording rule: %w", err)
	}
	if err := q.DeleteLiveMergeRule(ctx, gone); err != nil {
		return fmt.Errorf("delete live recording rule: %w", err)
	}
	if err := q.TouchLiveMergeRule(ctx, liveq.TouchLiveMergeRuleParams{Now: now, ID: stay}); err != nil {
		return fmt.Errorf("touch live recording rule: %w", err)
	}
	return nil
}

// older reports whether the row (created a, id a) came before the row (created b, id b); the ids
// are ULIDs, so they order a tie.
func older(a int64, aID string, b int64, bID string) bool {
	return a < b || (a == b && aID < bID)
}

// appointment reports whether a row of a rule is an appointment that has not begun (scheduled or
// suspended): only such a row is cancelled as a double.
func appointment(state string) bool { return state == "scheduled" || state == "suspended" }

func nstring(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }

// takeLogo sets the logo of channel from on the channel that stays: an own address is encrypted
// anew for its row (07 6.2), a stored logo is copied under the same hash; what cannot be copied
// is fetched again, an uploaded one that cannot falls back to the logo of the source.
func (s *Service) takeLogo(upd *liveq.UpdateLiveMergeKeepParams, from liveq.LiveChannel) error {
	upd.LogoMode, upd.LogoUrlEnc, upd.LogoState, upd.LogoHash = from.LogoMode, sql.NullString{}, from.LogoState, from.LogoHash
	if from.LogoMode == "url" {
		plain, err := s.open(from.LogoUrlEnc, tableChannel, "logo_url_enc", from.ID)
		if err != nil || plain == "" {
			upd.LogoMode, upd.LogoState, upd.LogoHash = "source", "queued", sql.NullString{}
			return nil //nolint:nilerr // an address this key cannot read is «Zugang fehlt»: the logo of the source instead
		}
		if upd.LogoUrlEnc, err = s.seal(plain, tableChannel, "logo_url_enc", upd.ID); err != nil {
			return err
		}
	}
	if from.LogoState != "ok" || !from.LogoHash.Valid {
		if from.LogoMode == "upload" {
			upd.LogoMode = "source"
		}
		upd.LogoState, upd.LogoHash = "queued", sql.NullString{}
		return nil
	}
	if err := s.copyLogo(from.ID, upd.ID, from.LogoHash.String); err != nil {
		s.log.Info("live logo not copied", "channel", upd.ID, "err", err)
		if upd.LogoMode == "upload" {
			upd.LogoMode = "source"
		}
		upd.LogoState, upd.LogoHash = "queued", sql.NullString{}
	}
	return nil
}

// copyLogo copies the stored widths of a logo to another channel.
func (s *Service) copyLogo(from, to int64, hash string) error {
	s.logoMu.Lock()
	defer s.logoMu.Unlock()
	dir, err := s.cachePath(filepath.Join("logos", strconv.FormatInt(to, 10)), "")
	if err != nil {
		return err
	}
	for _, w := range LogoSizes {
		src, err := s.LogoFile(from, hash, w)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(src) //nolint:gosec // G304: a path below the cache built from ids and a hex hash
		if err != nil {
			return err
		}
		dst := filepath.Join(dir, filepath.Base(src))
		if err := os.WriteFile(dst+".part", b, 0o600); err != nil { //nolint:gosec // G703: below the cache, the name from ids and a hex hash (LogoFile)
			return err
		}
		if err := os.Rename(dst+".part", dst); err != nil {
			return err
		}
	}
	return nil
}

// queueLogos queues the logo job (livetv.logo.fetch) once.
func (s *Service) queueLogos(ctx context.Context) {
	if s.queue == nil {
		return
	}
	if _, err := s.queue.Enqueue(ctx, jobs.NewJob{Type: JobLogo, Priority: logoPriority, IdempotencyKey: JobLogo}); err != nil {
		s.log.Warn("queue live logos", "err", err)
	}
}
