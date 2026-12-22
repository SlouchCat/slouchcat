package recording

import (
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The copy of the programme a planned recording carries follows the programme data too (section 7.4,
// decision E-M24): a programme ordered days ahead often has only a title at first.

// thin is a programme with nothing but its title and times, full the same with everything.
func thin(p live.ChannelProgramme) live.ChannelProgramme {
	return live.ChannelProgramme{Start: p.Start, End: p.End, Title: p.Title, EPGSourceID: 1, EPGChannelID: "eins.example"}
}

func full(p live.ChannelProgramme) live.ChannelProgramme {
	p.Subtitle, p.Description, p.Season, p.Episode, p.Year = "Spur im Schnee", "Eine Folge.", 2, 5, 2024
	p.EpisodeID, p.SeriesID, p.Categories = "EP01234567.0012", "EP01234567", []string{"Serie"}
	return p
}

// hasFull reports the recording carrying everything of full, with the group of its series id.
func (e *planEnv) hasFull(publicID string) bool {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM recordings WHERE public_id = ? AND title = 'Die Reporter' AND subtitle = 'Spur im Schnee'
		AND description = 'Eine Folge.' AND season = 2 AND episode = 5 AND year = 2024 AND episode_id = 'EP01234567.0012'
		AND series_id = 'EP01234567' AND categories = '["Serie"]' AND series_key = ?`, publicID, seriesKey("EP01234567", "Die Reporter")) == 1
}

// Thin data become fuller, at the same start and with a move; empty data replace nothing; what a
// person assigned stays.
func TestFollowRefreshesTheCopyOfAPlannedRecording(t *testing.T) {
	t.Parallel()
	for name, by := range map[string]time.Duration{"same start": 0, "moved": 20 * time.Minute} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newPlanEnv(t, false)
			p := thin(e.programme(chOne, "Die Reporter", time.Now().Add(100*time.Hour), time.Hour))
			e.replace(chOne, p)
			id := e.order(pPrimary, chOne, p)
			if n := e.count(`SELECT count(*) FROM recordings WHERE public_id = ? AND subtitle IS NULL AND series_key IS NULL`, id); n != 1 {
				t.Fatal("the copy is not thin at first")
			}
			if _, err := e.db.Write.ExecContext(e.ctx, `INSERT INTO recording_meta (recording_id, match, media, tmdb_id, updated_at)
				SELECT id, 'manual', 'movie', 550, 7 FROM recordings WHERE public_id = ?`, id); err != nil {
				t.Fatal(err)
			}
			p = moved(p, by, time.Hour)
			e.replace(chOne, full(p))
			e.svc.GuidesLoaded(e.ctx, nil)
			if !e.hasFull(id) || e.row(id).airStart != p.Start.UnixMilli() {
				t.Fatalf("the copy did not take the fuller data: %+v", e.row(id))
			}
			e.replace(chOne, thin(p))
			e.svc.GuidesLoaded(e.ctx, nil)
			if !e.hasFull(id) {
				t.Error("empty data replaced the copy")
			}
			if n := e.count(`SELECT count(*) FROM recording_meta WHERE match = 'manual' AND media = 'movie' AND tmdb_id = 550 AND updated_at = 7`); n != 1 {
				t.Error("the match of a person changed")
			}
		})
	}
}

// A season without an episode does not break the pair the copy has.
func TestFollowKeepsSeasonAndEpisodeTogether(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	p := full(e.programme(chOne, "Die Reporter", time.Now().Add(100*time.Hour), time.Hour))
	e.replace(chOne, p)
	id := e.order(pPrimary, chOne, p)
	half := p
	half.Season, half.Episode = 3, 0
	e.replace(chOne, half)
	e.svc.GuidesLoaded(e.ctx, nil)
	if !e.hasFull(id) {
		t.Error("a season without an episode changed the pair")
	}
}

// Only a planned recording takes them: one that waits, runs or was cancelled keeps its copy.
func TestFollowLeavesTheCopyOfWhatBegan(t *testing.T) {
	t.Parallel()
	for name, state := range map[string]string{
		"waiting": `state = 'waiting', reason = 'no_slot'`, "running": `state = 'recording'`,
		"marker": `state = 'cancelled', reason = 'stopped_by_user', cancelled_marker = 1`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newPlanEnv(t, false)
			p := thin(e.programme(chOne, "Die Reporter", time.Now().Add(time.Hour), time.Hour))
			e.replace(chOne, p)
			id := e.order(pPrimary, chOne, p)
			if _, err := e.db.Write.ExecContext(e.ctx, `UPDATE recordings SET `+state+` WHERE public_id = ?`, id); err != nil {
				t.Fatal(err)
			}
			e.replace(chOne, full(p))
			e.svc.GuidesLoaded(e.ctx, nil)
			if n := e.count(`SELECT count(*) FROM recordings WHERE public_id = ? AND subtitle IS NULL AND episode_id IS NULL AND series_key IS NULL`, id); n != 1 {
				t.Error("the copy changed")
			}
		})
	}
}

// The rule knows the episode of the refreshed copy: a repeat of it is not planned as well.
func TestRuleSkipsTheRepeatOfARefreshedEpisode(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	p := thin(e.programme(chOne, "Die Reporter", time.Now().Add(4*time.Hour), time.Hour))
	e.replace(chOne, p)
	e.rule(pPrimary, chOne, p)
	if got := e.ruleStarts(model.RecordingPlanned); !slices.Equal(got, starts(p)) {
		t.Fatalf("planned %v, want the one airing", got)
	}
	e.replace(chOne, full(p), full(moved(p, 24*time.Hour, time.Hour)))
	e.svc.GuidesLoaded(e.ctx, nil)
	if got := e.ruleStarts(model.RecordingPlanned); !slices.Equal(got, starts(p)) {
		t.Errorf("planned %v, want only %v: the repeat is the same episode", got, starts(p))
	}
}
