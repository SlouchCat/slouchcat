package recording

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// A planned recording with thin data matches a film; when the programme data then say it is an
// episode, the film and its age rating go in the transaction of the refresh (section 7.4): no
// profile with an age limit sees the episode because of the rating of the film.

// thinFilm orders a programme about four days ahead whose thin data fit the film «Die Reporter» (6);
// the series of that title is from 16.
func thinFilm(t *testing.T) (*matchEnv, live.ChannelProgramme, string) {
	t.Helper()
	e := newMatchEnv(t)
	e.titles.film(1, "Die Reporter", "", 2000, ptr(6))
	e.titles.show(2, "Die Reporter", 16, map[int][]string{2: {"A", "B", "C", "D", "Spur im Schnee"}})
	p := thin(e.programme(chOne, "Die Reporter", e.clock.Add(100*time.Hour), time.Hour))
	e.replace(chOne, p)
	return e, p, e.order(pPrimary, chOne, p)
}

// state is the match with its age rating and images, and whether the profile with limit 12 sees it.
func (e *matchEnv) state(id string) string {
	e.t.Helper()
	kind, tmdb, season, episode := e.meta(id)
	_, err := e.svc.Recording(e.ctx, nil, session(pTwelve), id)
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		e.t.Fatal(err)
	}
	images := e.count(`SELECT count(*) FROM recording_images AS i JOIN recordings AS r ON r.id = i.recording_id WHERE r.public_id = ?`, id)
	return fmt.Sprintf("%s %d s%de%d age %s, %d images, seen %v", kind, tmdb, season, episode, ageText(e.age(id)), images, err == nil)
}

func (e *matchEnv) want(what, id, want string) {
	e.t.Helper()
	if got := e.state(id); got != want {
		e.t.Errorf("%s: %s, want %s", what, got, want)
	}
}

func (e *matchEnv) queued() int {
	return e.count(`SELECT count(*) FROM jobs WHERE type = ? AND state = 'queued'`, JobMatch)
}

func TestFollowDropsTheFilmOfAnEpisode(t *testing.T) {
	t.Parallel()
	e, p, id := thinFilm(t)
	e.match()
	e.want("thin data", id, "auto 1 s0e0 age 06, 2 images, seen true")
	e.exec(`DELETE FROM jobs`)
	e.aged = nil

	e.replace(chOne, full(p))
	e.svc.GuidesLoaded(e.ctx, nil)
	e.want("after the refresh", id, "none 0 s0e0 age unknown, 0 images, seen false")
	if n := e.count(`SELECT count(*) FROM recording_meta WHERE tried_at IS NULL AND media IS NULL AND texts = '{}' AND certifications = '{}'`); n != 1 {
		t.Error("data of the film are left, or the recording is not due")
	}
	if e.queued() != 1 || len(e.aged) != 1 {
		t.Errorf("%d matches queued, %d new ages told; want one each", e.queued(), len(e.aged))
	}

	e.match()
	matched := "auto 2 s2e5 age 16, 2 images, seen false"
	e.want("after the new match", id, matched)
	// Once only: the next loads neither drop the match nor queue another one.
	e.exec(`DELETE FROM jobs`)
	for range 2 {
		e.svc.GuidesLoaded(e.ctx, nil)
	}
	p.Description = "Anders."
	e.replace(chOne, p)
	e.svc.GuidesLoaded(e.ctx, nil)
	e.want("after more loads", id, matched)
	if e.queued() != 0 {
		t.Errorf("%d matches queued by later loads", e.queued())
	}
}

// A film whose data only become fuller stays a film with its rating.
func TestFollowKeepsTheFilmOfAFilm(t *testing.T) {
	t.Parallel()
	e, p, id := thinFilm(t)
	e.match()
	e.exec(`DELETE FROM jobs`)
	p.Description, p.Year, p.Categories = "Ein Film.", 2000, []string{"Spielfilm"}
	e.replace(chOne, p)
	e.svc.GuidesLoaded(e.ctx, nil)
	e.want("after the refresh", id, "auto 1 s0e0 age 06, 2 images, seen true")
	if e.queued() != 0 {
		t.Error("a match was queued")
	}
}

// What a person set or removed stays, a film too.
func TestFollowKeepsTheMatchByHand(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"manual":      "manual 1 s0e0 age 06, 2 images, seen true",
		"manual_none": "manual_none 0 s0e0 age unknown, 0 images, seen false",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, p, id := thinFilm(t)
			e.match()
			var err error
			if name == "manual" {
				err = e.svc.SetMatch(e.ctx, nil, session(pPrimary), id, model.RecordingMatchInput{Media: "movie", TMDBID: 1})
			} else {
				err = e.svc.ClearMatch(e.ctx, nil, session(pPrimary), id)
			}
			if err != nil {
				t.Fatal(err)
			}
			e.exec(`DELETE FROM jobs`)
			e.replace(chOne, full(p))
			e.svc.GuidesLoaded(e.ctx, nil)
			if !e.hasFull(id) {
				t.Error("the copy was not refreshed")
			}
			e.want("after the refresh", id, want)
			if e.queued() != 0 {
				t.Error("a match was queued")
			}
			e.match()
			e.want("after a run", id, want)
		})
	}
}

// The data become those of an episode while a run holds the film it found for the thin ones: the
// run does not store the film and decides again.
func TestMatchDropsAFilmFoundForOlderData(t *testing.T) {
	t.Parallel()
	e, p, id := thinFilm(t)
	calls := 0
	e.titles.onTitle = func() {
		calls++
		if calls == 1 {
			e.replace(chOne, full(p))
			e.svc.GuidesLoaded(e.ctx, nil)
			return
		}
		e.want("before the second answer", id, " 0 s0e0 age unknown, 0 images, seen false")
	}
	e.match()
	if calls != 2 {
		t.Errorf("%d titles read, want the film and the series", calls)
	}
	e.want("after the run", id, "auto 2 s2e5 age 16, 2 images, seen false")
}
