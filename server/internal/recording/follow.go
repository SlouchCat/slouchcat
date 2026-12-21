package recording

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// Following the programme data (concept 32 section 7.4, K32-T-28, package 3b part 2). A programme
// has no stable id in the programme data, so after every programme load each recording of the
// running mode that is planned, waits or runs and each marker «abgesagt» looks for its programme in
// the new data: through the programme channel its channel is mapped to now, and only without a
// mapping through the one it remembers. First every row follows, then the rules are applied: so no
// rule plans anew a programme whose recording only moved.

// followDistance is how far from its start a programme may have moved to be found again.
const followDistance = 3 * time.Hour

// GuidesLoaded is the hook after every programme load (live.Service.OnGuidesLoaded). The ids of
// the sources the load stored are only a hint and may be empty: every open row and every rule is
// checked. It reads the programme data and never starts a load.
func (s *Service) GuidesLoaded(ctx context.Context, _ []int64) {
	if s.live == nil {
		return
	}
	s.follow(ctx)
	if ctx.Err() != nil {
		return
	}
	s.applyRules(ctx)
	s.dropMarkers(ctx)
	s.signal()
}

// target is what following makes of a row (first step, nothing written yet).
type target struct {
	row    recordingq.Recording
	read   bool                  // the programmes of the row were read; a row without them stays as it is
	found  bool                  // its programme was found again for sure
	now    live.ChannelProgramme // that programme as the new data have it
	start  int64                 // the programme start after following: a planned row or a marker takes the new one
	end    int64                 // the programme end after following
	moves  bool                  // a planned row or a marker that takes other times
	extend bool                  // a waiting or running row whose window gets longer
	window int64                 // the new end of the window of a row that gets longer
}

// begun reports a row that waits or runs: it keeps its start (section 7.4).
func (g *target) begun() bool {
	return g.row.CancelledMarker == 0 && (g.row.State == model.RecordingWaiting || g.row.State == model.RecordingRunning)
}

// follow lets every open row of the running mode follow the programme data in two steps (section
// 7.4): first every row gets its target from the new data, nothing written; then one write
// transaction resolves the meetings and writes. A meeting is two rows of the account that have the
// same programme (channel and start) after following, not a row that only has not followed yet. A
// row of the other mode stays as it is while its window is open (section 17.2).
func (s *Service) follow(ctx context.Context) {
	rows, err := recordingq.New(s.db.Read).ListFollowedRecordings(ctx, flag(s.sandbox))
	if err != nil {
		s.log.WarnContext(ctx, "recordings not followed", "err", err)
		return
	}
	targets := make(map[int64]*target, len(rows))
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		g, err := s.targetOf(ctx, row)
		if err != nil {
			s.warn(ctx, "recording not followed", row.ID, err)
		}
		targets[row.ID] = g
	}
	changed, err := s.applyFollow(ctx, targets)
	if err != nil {
		if ctx.Err() == nil {
			s.log.WarnContext(ctx, "recordings not followed", "err", err)
		}
		return
	}
	if changed {
		s.signal()
	}
}

// targetOf reads the programmes of a row and finds its target (section 7.4). A planned recording and
// a marker take the new times in both directions; a waiting or running one only gets longer, up to
// the limit of 12 hours (K32-T-54). Without its programme the row keeps its times.
func (s *Service) targetOf(ctx context.Context, row recordingq.Recording) (*target, error) {
	g := &target{row: row, start: row.ProgrammeStart.Int64, end: row.ProgrammeEnd.Int64}
	start := ms(row.ProgrammeStart.Int64)
	list, err := s.live.RecordingProgrammes(ctx, row.ChannelID.Int64, row.EpgSourceID.Int64, row.EpgChannelID.String,
		start.Add(-followDistance), ms(row.ProgrammeEnd.Int64).Add(followDistance))
	if err != nil {
		return g, fmt.Errorf("programmes: %w", err)
	}
	g.read = true
	p, found := findAgain(row, list)
	if !found {
		return g, nil
	}
	g.found, g.now = true, p
	pStart, pEnd := p.Start.UnixMilli(), p.End.UnixMilli()
	switch {
	case g.begun():
		window := earlier(p.End.Add(Lag), ms(row.WindowStart).Add(MaxWindow)).UnixMilli()
		if window > row.WindowEnd { // never shorter
			g.extend, g.window, g.end = true, window, pEnd
		}
	case pStart != g.start || pEnd != g.end:
		g.moves, g.start, g.end = true, pStart, pEnd
	}
	return g, nil
}

// placeKey is a place two rows of the account cannot share: the programme of a recording that is
// planned, waits or runs (recordings_one_per_programme) and the airing of a rule
// (rule_recordings_one_per_airing), the marker «abgesagt» included.
type placeKey struct {
	rule, account, channel, start int64
}

func (g *target) places() []placeKey {
	var keys []placeKey
	// A row without a channel has no programme to share: it ends with channel_gone, it does not
	// meet another row without a channel.
	if g.row.CancelledMarker == 0 && g.row.ChannelID.Valid {
		keys = append(keys, placeKey{account: g.row.AccountID, channel: g.row.ChannelID.Int64, start: g.start})
	}
	if g.row.RuleID.Valid {
		keys = append(keys, placeKey{rule: g.row.RuleID.Int64, start: g.start})
	}
	return keys
}

// stays reports a row that keeps its place without having begun: its programmes were not read, or
// it changed since the first step. Following does not know where it goes.
func (g *target) stays() bool { return !g.read && !g.begun() }

// hold keeps a row as it is in this run: it does not move, and nothing is written for it.
func (g *target) hold() {
	g.read, g.found, g.moves, g.extend = false, false, false, false
	g.start, g.end = g.row.ProgrammeStart.Int64, g.row.ProgrammeEnd.Int64
}

// holdMovers keeps every row that would move to a place of a row that stays without having begun:
// nothing is removed for such a row, the next run decides. A row kept so stays itself, so its old
// place may keep another mover; this repeats until no mover meets such a row. A row that has begun
// keeps its place as before, and the row moving there loses (rank, applyFollow).
func holdMovers(all []*target) {
	for again := true; again; {
		again = false
		held := map[placeKey]bool{}
		for _, g := range all {
			if g.stays() {
				for _, k := range g.places() {
					held[k] = true
				}
			}
		}
		for _, g := range all {
			if g.moves && slices.ContainsFunc(g.places(), func(k placeKey) bool { return held[k] }) {
				g.hold()
				again = true
			}
		}
	}
}

// rank orders the rows that want the same place (section 7.4 and the decision M-3 of the
// coordinator): a row that has begun or was not read keeps its place (a row that would move to the
// place of one that was not read and has not begun is held before, holdMovers); a recording before a marker
// «abgesagt» (a marker never takes the place of a recording); a row found again for sure before one
// whose programme is no longer found (there the programme of the first one runs); the row that was
// there before the one that moves there; the older row.
func rank(a, b *target) int {
	fixed := func(g *target) bool { return g.begun() || !g.read }
	switch {
	case fixed(a) != fixed(b):
		return boolFirst(fixed(a))
	case (a.row.CancelledMarker == 0) != (b.row.CancelledMarker == 0):
		return boolFirst(a.row.CancelledMarker == 0)
	case a.found != b.found:
		return boolFirst(a.found)
	case a.moves != b.moves:
		return boolFirst(!a.moves)
	}
	return cmp.Compare(a.row.ID, b.row.ID)
}

// boolFirst sorts a true before a false.
func boolFirst(first bool) int {
	if first {
		return -1
	}
	return 1
}

// applyFollow is the second step of following: in one write transaction it reads the rows again
// (a row that changed since the first step stays as it is), gives every place to the first row by
// rank that wants it, removes the rows that lose their place and have not begun, and writes the
// new times. It reports whether a row changed.
func (s *Service) applyFollow(ctx context.Context, targets map[int64]*target) (bool, error) {
	changed, dropped, aged, err := s.followTx(ctx, targets)
	if err != nil {
		return false, err
	}
	if s.ageChanged != nil {
		for _, id := range aged {
			s.ageChanged(ctx, id)
		}
	}
	if len(dropped) > 0 {
		s.log.InfoContext(ctx, "recordings became episodes and lost their film", "count", len(dropped))
		s.queueMatch(ctx)
	}
	return changed, nil
}

// followTx is the transaction of applyFollow. dropped are the recordings that lost the film matched to
// their thinner data (dropFilm), aged those of them whose age rating changed.
func (s *Service) followTx(ctx context.Context, targets map[int64]*target) (changed bool, dropped, aged []int64, err error) {
	s.ageMu.Lock() // dropFilm writes an age rating
	defer s.ageMu.Unlock()
	tx, err := s.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return false, nil, nil, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := recordingq.New(tx)
	rows, err := q.ListFollowedRecordings(ctx, flag(s.sandbox))
	if err != nil {
		return false, nil, nil, fmt.Errorf("rows: %w", err)
	}
	all := make([]*target, 0, len(rows))
	for _, row := range rows {
		g, ok := targets[row.ID]
		if !ok || g.row.State != row.State || g.row.CancelledMarker != row.CancelledMarker ||
			g.row.ProgrammeStart != row.ProgrammeStart || g.row.ProgrammeEnd != row.ProgrammeEnd || g.row.WindowEnd != row.WindowEnd {
			g = &target{row: row, start: row.ProgrammeStart.Int64, end: row.ProgrammeEnd.Int64} // changed meanwhile: stays
		}
		g.row = row // the copy as it is in this transaction
		all = append(all, g)
	}
	holdMovers(all)
	slices.SortFunc(all, rank)
	taken := map[placeKey]bool{}
	var keep, lose []*target
	for _, g := range all {
		keys := g.places()
		if slices.ContainsFunc(keys, func(k placeKey) bool { return taken[k] }) && !g.begun() && g.read {
			lose = append(lose, g)
			continue
		}
		for _, k := range keys {
			taken[k] = true
		}
		keep = append(keep, g)
	}
	now := s.now().UnixMilli()
	for _, g := range lose {
		if _, err := q.RemoveMovedRecording(ctx, g.row.ID); err != nil {
			return false, nil, nil, fmt.Errorf("remove: %w", err)
		}
		changed = true
		s.log.InfoContext(ctx, "recording met another one of its programme and went", "recording", g.row.ID,
			"account_id", g.row.AccountID, "found", g.found)
	}
	// Every row that moves leaves its start first, then takes the new one.
	for _, g := range keep {
		if !g.moves {
			continue
		}
		if _, err := q.ParkRecording(ctx, recordingq.ParkRecordingParams{ID: g.row.ID, State: g.row.State,
			CancelledMarker: g.row.CancelledMarker, OldStart: g.row.ProgrammeStart}); err != nil {
			return false, nil, nil, fmt.Errorf("park: %w", err)
		}
	}
	for _, g := range keep {
		switch {
		case g.moves:
			windowStart := ms(g.start).Add(-Lead)
			windowEnd := earlier(ms(g.end).Add(Lag), windowStart.Add(MaxWindow))
			n, err := q.MoveRecording(ctx, recordingq.MoveRecordingParams{Now: now,
				ProgrammeStart: sql.NullInt64{Int64: g.start, Valid: true}, ProgrammeEnd: sql.NullInt64{Int64: g.end, Valid: true},
				AirStart: g.start, AirEnd: g.end, WindowStart: windowStart.UnixMilli(), WindowEnd: windowEnd.UnixMilli(),
				ID: g.row.ID, State: g.row.State, CancelledMarker: g.row.CancelledMarker,
				OldStart: sql.NullInt64{Int64: -g.row.ID, Valid: true}})
			if uniqueViolation(err) {
				// A row that does not follow holds the airing (a recording of the rule that has
				// ended): the one that was there stays.
				if _, err := q.RemoveMovedRecording(ctx, g.row.ID); err != nil {
					return false, nil, nil, fmt.Errorf("remove: %w", err)
				}
				s.log.InfoContext(ctx, "recording met another one of its programme and went", "recording", g.row.ID,
					"account_id", g.row.AccountID, "found", true)
				changed = true
			} else if err != nil {
				return false, nil, nil, fmt.Errorf("move: %w", err)
			} else if n == 1 {
				s.log.InfoContext(ctx, "recording followed the programme data", "recording", g.row.ID)
				changed = true
			}
		case g.extend:
			n, err := q.ExtendRecording(ctx, recordingq.ExtendRecordingParams{Now: now, ProgrammeEnd: sql.NullInt64{Int64: g.end, Valid: true},
				AirEnd: max(g.end, g.row.AirEnd), WindowEnd: g.window, ID: g.row.ID})
			if err != nil {
				return false, nil, nil, fmt.Errorf("extend: %w", err)
			}
			if n == 1 {
				s.log.InfoContext(ctx, "recording extended by the programme data", "recording", g.row.ID)
				changed = true
			}
		case g.read:
			if _, err := q.SetRecordingProgrammeLost(ctx, recordingq.SetRecordingProgrammeLostParams{Now: now,
				ProgrammeLost: flag(!g.found), ID: g.row.ID}); err != nil {
				return false, nil, nil, fmt.Errorf("hint: %w", err)
			}
		}
	}
	for _, g := range keep {
		if !g.found || g.row.State != model.RecordingPlanned || g.row.CancelledMarker != 0 {
			continue
		}
		p, differs := refreshedCopy(g.row, g.now)
		if !differs {
			continue
		}
		p.Now = now
		n, err := q.RefreshRecordingCopy(ctx, p)
		if err != nil {
			return false, nil, nil, fmt.Errorf("copy: %w", err)
		}
		if n == 0 {
			continue
		}
		changed = true
		drop, age, err := s.dropFilm(ctx, q, g.row.ID, now)
		if err != nil {
			return false, nil, nil, err
		}
		if drop {
			dropped = append(dropped, g.row.ID)
		}
		if age {
			aged = append(aged, g.row.ID)
		}
	}
	if err := tx.Commit(); err != nil {
		return false, nil, nil, fmt.Errorf("commit: %w", err)
	}
	return changed, dropped, aged, nil
}

// refreshedCopy is the copy of the programme of a row (K32-T-27) with what the programme data say
// now, and whether that differs. A value they do not have keeps the one of the row; season and
// episode count as a pair. The group (K32-T-55) follows the series id and the title it is made of; a
// row without one gets it with its first episode key, as at the order (copyProgramme).
func refreshedCopy(row recordingq.Recording, p live.ChannelProgramme) (recordingq.RefreshRecordingCopyParams, bool) {
	var in recordingq.InsertRecordingParams
	copyProgramme(&in, p)
	text := func(now, was sql.NullString) sql.NullString {
		if now.Valid {
			return now
		}
		return was
	}
	out := recordingq.RefreshRecordingCopyParams{ID: row.ID, Title: text(in.Title, row.Title), Subtitle: text(in.Subtitle, row.Subtitle),
		Description: text(in.Description, row.Description), Season: row.Season, Episode: row.Episode,
		EpisodeID: text(in.EpisodeID, row.EpisodeID), SeriesID: text(in.SeriesID, row.SeriesID),
		Categories: text(in.Categories, row.Categories), Year: row.Year, SeriesKey: row.SeriesKey}
	if in.Season.Valid && in.Episode.Valid || !row.Season.Valid && !row.Episode.Valid {
		out.Season, out.Episode = in.Season, in.Episode
	}
	if in.Year.Valid {
		out.Year = in.Year
	}
	if row.SeriesKey.Valid || episodeOf(out.EpisodeID.String, int(out.Season.Int64), int(out.Episode.Int64), out.Title.String, out.Subtitle.String).hasKey() {
		out.SeriesKey = sql.NullString{String: seriesKey(out.SeriesID.String, out.Title.String), Valid: true}
	}
	was := recordingq.RefreshRecordingCopyParams{ID: row.ID, Title: row.Title, Subtitle: row.Subtitle, Description: row.Description,
		Season: row.Season, Episode: row.Episode, EpisodeID: row.EpisodeID, SeriesID: row.SeriesID, Categories: row.Categories,
		Year: row.Year, SeriesKey: row.SeriesKey}
	return out, out != was
}

// markersEvery is how often at most the markers whose window is over are removed.
const markersEvery = time.Minute

// dropMarkers removes the markers «abgesagt» whose window is over (section 7.1). It runs after the
// hook of the programme data, at most once a minute: an expired marker blocks nothing, since its
// airing is over, so it need not go in every round of the planner.
func (s *Service) dropMarkers(ctx context.Context) {
	now := s.now()
	s.pmu.Lock()
	if !s.dropped.IsZero() && now.Sub(s.dropped) < markersEvery {
		s.pmu.Unlock()
		return
	}
	s.dropped = now
	s.pmu.Unlock()
	if _, err := recordingq.New(s.db.Write).DeleteExpiredMarkers(ctx, now.UnixMilli()); err != nil && ctx.Err() == nil {
		s.log.WarnContext(ctx, "markers not removed", "err", err)
	}
}

// findAgain looks for the programme of a row among the programmes of the new data (section 7.4):
// the same programme at the same start (the same title, and no common episode key names another
// episode: decision M-4 of the coordinator); else found again for sure within three hours (exactly
// one with the same episode id; else exactly one with the same title that is the same episode by
// the strongest key both have, section 7.7; else, for a row without an episode datum, exactly one
// with the same title). The first of these that names a programme decides: one is found, more are
// uncertain. Never another programme takes the row's place.
func findAgain(row recordingq.Recording, list []live.ChannelProgramme) (live.ChannelProgramme, bool) {
	// Only the keys of the programme data count here, never season and episode from a match
	// (package 5a, H-3): following looks for the same airing in the new programme data, which names
	// episodes the way the broadcaster numbers them; a key of a metadata service could point at
	// another airing of the same series.
	start := ms(row.ProgrammeStart.Int64)
	title := foldTitle(row.Title.String)
	own := episodeOf(row.EpisodeID.String, int(row.Season.Int64), int(row.Episode.Int64), row.Title.String, row.Subtitle.String)
	var near []live.ChannelProgramme
	for _, p := range list {
		if p.Title == "" || !p.End.After(p.Start) {
			continue
		}
		if p.Start.Equal(start) && foldTitle(p.Title) == title {
			e := episodeOf(p.EpisodeID, p.Season, p.Episode, p.Title, p.Subtitle)
			if !commonKey(own, e) || sameEpisode(own, e) {
				return p, true
			}
		}
		if d := p.Start.Sub(start); d <= followDistance && d >= -followDistance {
			near = append(near, p)
		}
	}
	pick := func(match func(live.ChannelProgramme) bool) (live.ChannelProgramme, bool, bool) {
		var hit []live.ChannelProgramme
		for _, p := range near {
			if match(p) {
				hit = append(hit, p)
			}
		}
		if len(hit) == 0 {
			return live.ChannelProgramme{}, false, false
		}
		return hit[0], len(hit) == 1, true
	}
	steps := []func(live.ChannelProgramme) bool{}
	if own.id != "" {
		steps = append(steps, func(p live.ChannelProgramme) bool { return p.EpisodeID == own.id })
	}
	if own.season > 0 || own.subtitle != "" {
		steps = append(steps, func(p live.ChannelProgramme) bool {
			return foldTitle(p.Title) == title && sameEpisode(own, episodeOf(p.EpisodeID, p.Season, p.Episode, p.Title, p.Subtitle))
		})
	}
	if !own.hasKey() {
		steps = append(steps, func(p live.ChannelProgramme) bool { return foldTitle(p.Title) == title })
	}
	for _, step := range steps {
		if p, one, decided := pick(step); decided {
			return p, one
		}
	}
	return live.ChannelProgramme{}, false
}

// earlier is the earlier of two times.
func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}
