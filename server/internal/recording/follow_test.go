package recording

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Following the programme data (concept 32 section 7.4, K32-T-28, package 3b part 2).

// replace sets the programmes of a channel anew, as a programme load does.
func (e *planEnv) replace(channel int64, ps ...live.ChannelProgramme) {
	e.live.setProgrammes(channel, ps...)
}

func moved(p live.ChannelProgramme, by time.Duration, length time.Duration) live.ChannelProgramme {
	p.Start = p.Start.Add(by)
	p.End = p.Start.Add(length)
	return p
}

func (e *planEnv) lost(publicID string) bool {
	e.t.Helper()
	return e.count(`SELECT programme_lost FROM recordings WHERE public_id = ?`, publicID) == 1
}

// A planned recording follows its programme in both directions, also by exactly the hour of a
// change of daylight saving time in the programme data; the window keeps its lead and lag.
func TestFollowMovesAPlannedRecording(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	now := time.Now()
	p := e.programme(chOne, "Tatort", now.Add(4*time.Hour), 90*time.Minute)
	id := e.order(pPrimary, chOne, p)
	for _, step := range []struct {
		name   string
		by     time.Duration
		length time.Duration
	}{
		{"ten minutes later and longer", 10 * time.Minute, 100 * time.Minute},
		{"twenty minutes earlier", -30 * time.Minute, 90 * time.Minute},
		{"an hour later (daylight saving time)", time.Hour, 90 * time.Minute},
		{"an hour earlier (daylight saving time)", -time.Hour, 90 * time.Minute},
	} {
		p = moved(p, step.by, step.length)
		e.replace(chOne, e.programmeOf(chOne, "Nachrichten", p.Start.Add(-time.Hour), time.Hour), p)
		e.svc.GuidesLoaded(e.ctx, nil)
		r := e.row(id)
		if r.state != model.RecordingPlanned || r.airStart != p.Start.UnixMilli() || r.airEnd != p.End.UnixMilli() ||
			r.windowStart != p.Start.Add(-Lead).UnixMilli() || r.windowEnd != p.End.Add(Lag).UnixMilli() || e.lost(id) {
			t.Fatalf("%s: row %+v, want the programme %v to %v", step.name, r, p.Start, p.End)
		}
		if n := e.count(`SELECT count(*) FROM recordings WHERE public_id = ? AND programme_start = ? AND programme_end = ?`, id,
			p.Start.UnixMilli(), p.End.UnixMilli()); n != 1 {
			t.Fatalf("%s: the copy of the programme did not follow", step.name)
		}
	}
	// The hook may come with an empty list or with ids: every row is checked either way.
	p = moved(p, 5*time.Minute, 90*time.Minute)
	e.replace(chOne, p)
	e.svc.GuidesLoaded(e.ctx, []int64{42})
	if r := e.row(id); r.airStart != p.Start.UnixMilli() {
		t.Fatalf("with source ids: %+v", r)
	}
}

// programmeOf builds a programme without putting it on a channel.
func (e *planEnv) programmeOf(_ int64, title string, start time.Time, length time.Duration) live.ChannelProgramme {
	p := live.ChannelProgramme{Start: start.UTC().Truncate(time.Millisecond), Title: title}
	p.End = p.Start.Add(length)
	return p
}

// The three stages: the same title at the same start; else found for sure within three hours (the
// episode id, the title with the episode, the title alone only without an episode datum); else the
// row keeps its times and gets the hint. Never another programme takes its place.
func TestFollowFindsOnlyForSure(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	now := time.Now()
	at := now.Add(6 * time.Hour).UTC().Truncate(time.Millisecond)
	withEpisode := func(p live.ChannelProgramme, season, number int, epID string) live.ChannelProgramme {
		p.Season, p.Episode, p.EpisodeID = season, number, epID
		return p
	}

	// Another programme at the same start: lost, the times stay.
	p := e.programme(chOne, "Tatort", at, time.Hour)
	id := e.order(pPrimary, chOne, p)
	e.replace(chOne, e.programmeOf(chOne, "Polizeiruf", at, time.Hour))
	e.svc.GuidesLoaded(e.ctx, nil)
	if r := e.row(id); !e.lost(id) || r.airStart != at.UnixMilli() {
		t.Fatalf("another programme at the start: lost %v, row %+v", e.lost(id), r)
	}
	// Two programmes of the title near it and no episode datum: unsure.
	e.replace(chOne, e.programmeOf(chOne, "Tatort", at.Add(time.Hour), time.Hour), e.programmeOf(chOne, "Tatort", at.Add(2*time.Hour), time.Hour))
	e.svc.GuidesLoaded(e.ctx, nil)
	if r := e.row(id); !e.lost(id) || r.airStart != at.UnixMilli() {
		t.Fatalf("two candidates: lost %v, row %+v", e.lost(id), r)
	}
	// One of them more than three hours away: the other one is found, and the hint goes.
	e.replace(chOne, e.programmeOf(chOne, "Tatort", at.Add(time.Hour), time.Hour), e.programmeOf(chOne, "Tatort", at.Add(3*time.Hour+time.Minute), time.Hour))
	e.svc.GuidesLoaded(e.ctx, nil)
	if r := e.row(id); e.lost(id) || r.airStart != at.Add(time.Hour).UnixMilli() {
		t.Fatalf("one candidate: lost %v, row %+v", e.lost(id), r)
	}
	// The programme is gone: the hint, the times stay.
	e.replace(chOne)
	e.svc.GuidesLoaded(e.ctx, nil)
	if r := e.row(id); !e.lost(id) || r.airStart != at.Add(time.Hour).UnixMilli() || r.state != model.RecordingPlanned {
		t.Fatalf("programme gone: lost %v, row %+v", e.lost(id), r)
	}

	// With an episode: the episode id decides among programmes of the same title.
	q := withEpisode(e.programme(chTwo, "Die Reporter", at, 45*time.Minute), 1, 2, "EP01234567.0002")
	e.replace(chTwo, q)
	idq := e.order(pPrimary, chTwo, q)
	e.replace(chTwo, withEpisode(moved(q, 30*time.Minute, 45*time.Minute), 1, 1, "EP01234567.0001"),
		withEpisode(moved(q, 90*time.Minute, 45*time.Minute), 1, 2, "EP01234567.0002"))
	e.svc.GuidesLoaded(e.ctx, nil)
	if r := e.row(idq); e.lost(idq) || r.airStart != q.Start.Add(90*time.Minute).UnixMilli() {
		t.Fatalf("by the episode id: lost %v, row %+v", e.lost(idq), r)
	}
	// Without the episode id the title and the episode decide; the title alone is not enough for a
	// recording with an episode datum.
	cur := q.Start.Add(90 * time.Minute)
	e.replace(chTwo, withEpisode(e.programmeOf(chTwo, "Die Reporter", cur.Add(20*time.Minute), 45*time.Minute), 0, 0, ""))
	e.svc.GuidesLoaded(e.ctx, nil)
	if r := e.row(idq); !e.lost(idq) || r.airStart != cur.UnixMilli() {
		t.Fatalf("title alone for an episode: lost %v, row %+v", e.lost(idq), r)
	}
	e.replace(chTwo, withEpisode(e.programmeOf(chTwo, "Die Reporter", cur.Add(20*time.Minute), 45*time.Minute), 1, 2, ""))
	e.svc.GuidesLoaded(e.ctx, nil)
	if r := e.row(idq); e.lost(idq) || r.airStart != cur.Add(20*time.Minute).UnixMilli() {
		t.Fatalf("title and episode: lost %v, row %+v", e.lost(idq), r)
	}
}

// A waiting or running recording only gets longer, up to the limit of 12 hours, never shorter
// (section 7.4, K32-T-54).
func TestFollowOnlyExtendsWhatRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), time.Hour)
		id := e.order(pPrimary, chOne, p)
		e.start()
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		if e.row(id).state != model.RecordingRunning {
			t.Fatal("the recording does not run")
		}
		start := e.row(id).windowStart
		// Later and shorter: nothing changes.
		e.replace(chOne, moved(p, 10*time.Minute, 30*time.Minute))
		e.svc.GuidesLoaded(e.ctx, nil)
		if r := e.row(id); r.airStart != p.Start.UnixMilli() || r.windowEnd != p.End.Add(Lag).UnixMilli() {
			t.Fatalf("a shorter programme changed the running recording: %+v", r)
		}
		// Longer: the end follows.
		e.replace(chOne, moved(p, 0, 2*time.Hour))
		e.svc.GuidesLoaded(e.ctx, nil)
		if r := e.row(id); r.airStart != p.Start.UnixMilli() || r.airEnd != p.Start.Add(2*time.Hour).UnixMilli() ||
			r.windowEnd != p.Start.Add(2*time.Hour).Add(Lag).UnixMilli() || r.windowStart != start {
			t.Fatalf("a longer programme: %+v", r)
		}
		// Much longer: up to 12 hours after the start of the window.
		e.replace(chOne, moved(p, 0, 20*time.Hour))
		e.svc.GuidesLoaded(e.ctx, nil)
		if r := e.row(id); r.windowEnd != start+MaxWindow.Milliseconds() {
			t.Fatalf("beyond 12 hours: %+v", r)
		}
		synctest.Wait()
		if e.row(id).state != model.RecordingRunning {
			t.Fatal("the extension ended the recording")
		}
	})
}

// A planned recording that would meet another recording of the account for the same start goes; the
// one that was there stays (section 7.4).
func TestFollowCollision(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	at := time.Now().Add(6 * time.Hour).UTC().Truncate(time.Millisecond)
	a := e.order(pPrimary, chOne, e.programme(chOne, "Film", at, time.Hour))
	b := e.order(pPrimary, chOne, e.programme(chOne, "Krimi", at.Add(time.Hour), time.Hour))
	e.replace(chOne, e.programmeOf(chOne, "Krimi", at, time.Hour))
	e.svc.GuidesLoaded(e.ctx, nil)
	if r := e.row(a); !r.found || r.airStart != at.UnixMilli() || !e.lost(a) {
		t.Fatalf("the recording that was there: %+v", r)
	}
	if e.row(b).found {
		t.Fatal("the moved recording stays beside the one that was there")
	}
}

// Markers follow their programme; recordings of the other mode stay untouched (section 17.2).
func TestFollowMarkersAndForeignRows(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	now := time.Now()
	p := e.episodeAt(chOne, "Die Reporter", now.Add(2*time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
	e.rule(pPrimary, chOne, p)
	marker := e.text(`SELECT public_id FROM recordings WHERE rule_id IS NOT NULL`)
	if err := e.svc.StopRecording(e.ctx, nil, session(pPrimary), marker); err != nil {
		t.Fatal(err)
	}
	foreign := e.insert(1, model.RecordingPlanned, p.Start.Add(-Lead), p.End.Add(Lag), map[string]any{"sandbox_origin": 1,
		"programme_start": p.Start.UnixMilli(), "title": "Die Reporter", "channel_id": chOne})
	later := moved(p, 20*time.Minute, 45*time.Minute)
	e.replace(chOne, later)
	e.svc.GuidesLoaded(e.ctx, nil)
	if n := e.count(`SELECT count(*) FROM recordings WHERE public_id = ? AND cancelled_marker = 1 AND programme_start = ?`, marker, later.Start.UnixMilli()); n != 1 {
		t.Error("the marker did not follow its programme")
	}
	if n := e.count(`SELECT count(*) FROM recordings WHERE rule_id IS NOT NULL`); n != 1 {
		t.Error("the rule planned the airing of the marker again")
	}
	if r := e.row(foreign); r.airStart != p.Start.UnixMilli() || e.lost(foreign) {
		t.Errorf("the recording of the other mode changed: %+v", r)
	}
}
