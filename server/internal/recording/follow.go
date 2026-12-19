package recording

import (
	"context"
	"database/sql"
	"fmt"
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

// follow lets every open row of the running mode follow the programme data. A row of the other mode
// stays as it is while its window is open (section 17.2).
func (s *Service) follow(ctx context.Context) {
	rows, err := recordingq.New(s.db.Read).ListFollowedRecordings(ctx, flag(s.sandbox))
	if err != nil {
		s.log.WarnContext(ctx, "recordings not followed", "err", err)
		return
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		if err := s.followRow(ctx, row); err != nil && ctx.Err() == nil {
			s.warn(ctx, "recording not followed", row.ID, err)
		}
	}
}

// dropMarkers removes the markers «abgesagt» whose window is over (section 7.1).
func (s *Service) dropMarkers(ctx context.Context) {
	if _, err := recordingq.New(s.db.Write).DeleteExpiredMarkers(ctx, s.now().UnixMilli()); err != nil && ctx.Err() == nil {
		s.log.WarnContext(ctx, "markers not removed", "err", err)
	}
}

// findAgain looks for the programme of a row among the programmes of the new data (section 7.4):
// the same programme at the same start (the same title); else found again for sure within three
// hours (exactly one with the same episode id; else exactly one with the same title and the same
// episode, by season and number or by subtitle; else, for a row without an episode datum, exactly one
// with the same title). The first of these that names a programme decides: one is found, more are
// uncertain. Never another programme takes the row's place.
func findAgain(row recordingq.Recording, list []live.ChannelProgramme) (live.ChannelProgramme, bool) {
	start := ms(row.ProgrammeStart.Int64)
	title := foldTitle(row.Title.String)
	var near []live.ChannelProgramme
	for _, p := range list {
		if p.Title == "" || !p.End.After(p.Start) {
			continue
		}
		if p.Start.Equal(start) && foldTitle(p.Title) == title {
			return p, true
		}
		if d := p.Start.Sub(start); d <= followDistance && d >= -followDistance {
			near = append(near, p)
		}
	}
	own := episodeOf(row.EpisodeID.String, int(row.Season.Int64), int(row.Episode.Int64), row.Title.String, row.Subtitle.String)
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
			if foldTitle(p.Title) != title {
				return false
			}
			e := episodeOf(p.EpisodeID, p.Season, p.Episode, p.Title, p.Subtitle)
			return (own.season > 0 && e.season == own.season && e.episode == own.episode) ||
				(own.subtitle != "" && e.subtitle == own.subtitle)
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

// followRow lets one row follow the programme data. A planned recording and a marker take the new
// times in both directions; a waiting or running one only gets longer, up to the limit of 12 hours
// (K32-T-54). A planned recording or a marker that would meet another recording of the account for
// the same programme goes; the one that was there stays (section 7.4). Without its programme the row
// keeps its times and gets the hint «Sendung in den Programmdaten nicht mehr gefunden».
func (s *Service) followRow(ctx context.Context, row recordingq.Recording) error {
	start := ms(row.ProgrammeStart.Int64)
	list, err := s.live.RecordingProgrammes(ctx, row.ChannelID.Int64, row.EpgSourceID.Int64, row.EpgChannelID.String,
		start.Add(-followDistance), ms(row.ProgrammeEnd.Int64).Add(followDistance))
	if err != nil {
		return fmt.Errorf("programmes: %w", err)
	}
	q := recordingq.New(s.db.Write)
	now := s.now().UnixMilli()
	p, found := findAgain(row, list)
	if !found {
		_, err := q.SetRecordingProgrammeLost(ctx, recordingq.SetRecordingProgrammeLostParams{Now: now, ProgrammeLost: 1, ID: row.ID})
		return err
	}
	pStart, pEnd := p.Start.UnixMilli(), p.End.UnixMilli()
	var n int64
	switch {
	case row.State == model.RecordingPlanned || row.CancelledMarker == 1:
		if pStart == row.ProgrammeStart.Int64 && pEnd == row.ProgrammeEnd.Int64 {
			break
		}
		windowStart := p.Start.Add(-Lead)
		windowEnd := earlier(p.End.Add(Lag), windowStart.Add(MaxWindow))
		n, err = q.MoveRecording(ctx, recordingq.MoveRecordingParams{Now: now,
			ProgrammeStart: sql.NullInt64{Int64: pStart, Valid: true}, ProgrammeEnd: sql.NullInt64{Int64: pEnd, Valid: true},
			AirStart: pStart, AirEnd: pEnd, WindowStart: windowStart.UnixMilli(), WindowEnd: windowEnd.UnixMilli(),
			ID: row.ID, State: row.State, CancelledMarker: row.CancelledMarker, OldStart: row.ProgrammeStart})
		if uniqueViolation(err) {
			if _, err := q.RemoveMovedRecording(ctx, row.ID); err != nil {
				return fmt.Errorf("remove: %w", err)
			}
			s.log.InfoContext(ctx, "recording met another one of its programme and went", "recording", row.ID, "account_id", row.AccountID)
			return nil
		}
		if err != nil {
			return fmt.Errorf("move: %w", err)
		}
		if n == 1 {
			s.log.InfoContext(ctx, "recording followed the programme data", "recording", row.ID)
			s.signal()
			return nil
		}
	case row.State == model.RecordingWaiting || row.State == model.RecordingRunning:
		windowEnd := earlier(p.End.Add(Lag), ms(row.WindowStart).Add(MaxWindow)).UnixMilli()
		if windowEnd <= row.WindowEnd {
			break // never shorter
		}
		n, err = q.ExtendRecording(ctx, recordingq.ExtendRecordingParams{Now: now, ProgrammeEnd: sql.NullInt64{Int64: pEnd, Valid: true},
			AirEnd: max(pEnd, row.AirEnd), WindowEnd: windowEnd, ID: row.ID})
		if err != nil {
			return fmt.Errorf("extend: %w", err)
		}
		if n == 1 {
			s.log.InfoContext(ctx, "recording extended by the programme data", "recording", row.ID)
			s.signal()
			return nil
		}
	}
	_, err = q.SetRecordingProgrammeLost(ctx, recordingq.SetRecordingProgrammeLostParams{Now: now, ProgrammeLost: 0, ID: row.ID})
	return err
}

// earlier is the earlier of two times.
func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}
