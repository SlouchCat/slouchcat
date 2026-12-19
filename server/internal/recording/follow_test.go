package recording

import (
	"slices"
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

// A meeting is two rows of the account with the same programme after following (section 7.4, K-1 of
// the review of package 3b part 2): the recording that was there stays, the one that moves there
// goes.
func TestFollowCollision(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	at := time.Now().Add(6 * time.Hour).UTC().Truncate(time.Millisecond)
	a := e.order(pPrimary, chOne, e.programme(chOne, "Krimi", at, time.Hour))
	b := e.order(pPrimary, chOne, e.programme(chOne, "Krimi", at.Add(2*time.Hour), time.Hour))
	e.replace(chOne, e.programmeOf(chOne, "Krimi", at, time.Hour))
	e.svc.GuidesLoaded(e.ctx, nil)
	if r := e.row(a); !r.found || r.airStart != at.UnixMilli() || e.lost(a) {
		t.Fatalf("the recording that was there: %+v, lost %v", r, e.lost(a))
	}
	if e.row(b).found {
		t.Fatal("the recording that moved to the same programme stays beside the one that was there")
	}
}

// A block of programmes moves an hour later: every recording follows its own programme, none meets
// the one that has not followed yet (K-1, case 1).
func TestFollowBlockMoves(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	at := time.Now().Add(6 * time.Hour).UTC().Truncate(time.Millisecond)
	film := e.programme(chOne, "Film", at, time.Hour)
	krimi := e.programme(chOne, "Krimi", at.Add(time.Hour), time.Hour)
	a := e.order(pPrimary, chOne, film)
	b := e.order(pPrimary, chOne, krimi)
	for _, by := range []time.Duration{time.Hour, -time.Hour} {
		film, krimi = moved(film, by, time.Hour), moved(krimi, by, time.Hour)
		e.replace(chOne, film, krimi)
		e.svc.GuidesLoaded(e.ctx, nil)
		for id, p := range map[string]live.ChannelProgramme{a: film, b: krimi} {
			if r := e.row(id); !r.found || r.airStart != p.Start.UnixMilli() || r.state != model.RecordingPlanned || e.lost(id) {
				t.Fatalf("moved by %v: %s %+v, want %v", by, p.Title, r, p.Start)
			}
		}
	}
	// Two programmes swap their places: both follow.
	film, krimi = moved(film, time.Hour, time.Hour), moved(krimi, -time.Hour, time.Hour)
	e.replace(chOne, krimi, film)
	e.svc.GuidesLoaded(e.ctx, nil)
	if ra, rb := e.row(a), e.row(b); ra.airStart != film.Start.UnixMilli() || rb.airStart != krimi.Start.UnixMilli() {
		t.Fatalf("swapped: film %+v, krimi %+v", ra, rb)
	}
}

// A programme falls away and the next one takes its start: the recording of the next one follows,
// the one whose programme is no longer found and has not begun goes (K-1, case 2, decision M-3); one
// that has begun stays, and then the recording that would move there goes.
func TestFollowProgrammeFallsAway(t *testing.T) {
	t.Parallel()
	for _, begun := range []bool{false, true} {
		e := newPlanEnv(t, false)
		at := time.Now().Add(6 * time.Hour).UTC().Truncate(time.Millisecond)
		film := e.order(pPrimary, chOne, e.programme(chOne, "Film", at, time.Hour))
		krimi := e.order(pPrimary, chOne, e.programme(chOne, "Krimi", at.Add(time.Hour), time.Hour))
		if begun {
			e.exec(`UPDATE recordings SET state = 'waiting', reason = 'no_slot' WHERE public_id = ?`, film)
		}
		e.replace(chOne, e.programmeOf(chOne, "Krimi", at, time.Hour))
		e.svc.GuidesLoaded(e.ctx, nil)
		rf, rk := e.row(film), e.row(krimi)
		if !begun && (rf.found || !rk.found || rk.airStart != at.UnixMilli() || e.lost(krimi)) {
			t.Fatalf("not begun: film %+v, krimi %+v", rf, rk)
		}
		if begun && (!rf.found || rf.state != model.RecordingWaiting || rf.airStart != at.UnixMilli() || !e.lost(film) || rk.found) {
			t.Fatalf("begun: film %+v, krimi %+v", rf, rk)
		}
	}
}

// The marker «abgesagt» of an episode and the planned next episode of the same rule move an hour
// by the length of one: the marker keeps its airing, and the cancelled airing is not planned again (K-1, case 3).
func TestFollowMarkerBeforeAPlannedEpisode(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	at := time.Now().Add(2 * time.Hour)
	p1 := e.episodeAt(chOne, "Die Reporter", at, 1, 1, "EP01234567.0001", "EP01234567")
	p2 := e.episodeAt(chOne, "Die Reporter", p1.End, 1, 2, "EP01234567.0002", "EP01234567")
	e.rule(pPrimary, chOne, p1)
	marker := e.text(`SELECT public_id FROM recordings WHERE programme_start = ?`, p1.Start.UnixMilli())
	if err := e.svc.StopRecording(e.ctx, nil, session(pPrimary), marker); err != nil {
		t.Fatal(err)
	}
	q1, q2 := moved(p1, 45*time.Minute, 45*time.Minute), moved(p2, 45*time.Minute, 45*time.Minute)
	e.replace(chOne, q1, q2)
	e.svc.GuidesLoaded(e.ctx, nil)
	if n := e.count(`SELECT count(*) FROM recordings WHERE public_id = ? AND cancelled_marker = 1 AND programme_start = ?`, marker, q1.Start.UnixMilli()); n != 1 {
		t.Error("the marker did not keep its airing")
	}
	if got, want := e.ruleStarts(model.RecordingPlanned), starts(q2); !slices.Equal(got, want) {
		t.Errorf("planned %v, want %v: the cancelled airing was planned again", got, want)
	}
}

// Another episode at the same start is not the same programme (decision M-4): the recording follows
// its episode, and the rule plans the episode that took the start.
func TestFollowAnotherEpisodeAtTheStart(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	at := time.Now().Add(2 * time.Hour)
	p4 := e.episodeAt(chOne, "Die Reporter", at, 1, 4, "EP01234567.0004", "EP01234567")
	e.rule(pPrimary, chOne, p4)
	p5 := p4
	p5.Season, p5.Episode, p5.EpisodeID = 1, 5, "EP01234567.0005"
	later := moved(p4, time.Hour, 45*time.Minute)
	e.replace(chOne, p5, later)
	e.svc.GuidesLoaded(e.ctx, nil)
	if got, want := e.ruleStarts(model.RecordingPlanned), starts(p5, later); !slices.Equal(got, want) {
		t.Fatalf("planned %v, want %v", got, want)
	}
	if n := e.count(`SELECT count(*) FROM recordings WHERE episode_id = 'EP01234567.0004' AND programme_start = ?`, later.Start.UnixMilli()); n != 1 {
		t.Error("the recording of episode 4 did not follow its episode")
	}
}

// The second stage compares by the strongest key both have (section 7.7): the same subtitle with
// another season and episode is another episode.
func TestFollowStrongestEpisodeKey(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	at := time.Now().Add(6 * time.Hour).UTC().Truncate(time.Millisecond)
	p := e.programme(chOne, "Tatort", at, time.Hour)
	p.Season, p.Episode, p.Subtitle = 1, 2, "Der Fall"
	e.replace(chOne, p)
	id := e.order(pPrimary, chOne, p)
	other := moved(p, time.Hour, time.Hour)
	other.Episode = 3
	e.replace(chOne, other)
	e.svc.GuidesLoaded(e.ctx, nil)
	if r := e.row(id); !e.lost(id) || r.airStart != at.UnixMilli() {
		t.Fatalf("same subtitle, another episode: lost %v, row %+v", e.lost(id), r)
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

// A planned recording of a rule follows its programme like a single one; the rule plans no second
// row for the airing (H-9).
func TestFollowMovesAPlannedRuleRecording(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	p := e.episodeAt(chOne, "Die Reporter", time.Now().Add(2*time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
	e.rule(pPrimary, chOne, p)
	later := moved(p, 20*time.Minute, 50*time.Minute)
	e.replace(chOne, later)
	e.svc.GuidesLoaded(e.ctx, nil)
	if got, want := e.ruleStarts(model.RecordingPlanned), starts(later); !slices.Equal(got, want) {
		t.Fatalf("planned %v, want %v", got, want)
	}
	if n := e.count(`SELECT count(*) FROM recordings WHERE air_end = ? AND window_end = ? AND programme_lost = 0`,
		later.End.UnixMilli(), later.End.Add(Lag).UnixMilli()); n != 1 {
		t.Error("the end did not follow")
	}
}

// Programme data name their times with the offset of the day (+0100 or +0200); across the change of
// daylight saving time the same moment with another offset is the same programme, and a moment an
// hour away is a move (H-9).
func TestFollowAcrossTheTimeChange(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	at := func(v string) time.Time {
		tm, err := time.Parse("20060102150405 -0700", v)
		if err != nil {
			t.Fatal(err)
		}
		return tm
	}
	e.svc.now = func() time.Time { return at("20270327210000 +0100") }
	p := e.programme(chOne, "Nachtfilm", at("20270328033000 +0200"), time.Hour)
	id := e.order(pPrimary, chOne, p)
	e.replace(chOne, e.programmeOf(chOne, "Nachtfilm", at("20270328023000 +0100"), time.Hour))
	e.svc.GuidesLoaded(e.ctx, nil)
	if r := e.row(id); r.airStart != p.Start.UnixMilli() || e.lost(id) {
		t.Fatalf("the same moment with another offset: %+v, lost %v", r, e.lost(id))
	}
	earlierStart := at("20270328013000 +0100")
	e.replace(chOne, e.programmeOf(chOne, "Nachtfilm", earlierStart, time.Hour))
	e.svc.GuidesLoaded(e.ctx, nil)
	if r := e.row(id); r.airStart != earlierStart.UnixMilli() || r.airStart != p.Start.Add(-time.Hour).UnixMilli() || e.lost(id) {
		t.Fatalf("an hour earlier: %+v, lost %v", r, e.lost(id))
	}
}

// The programme channel of a channel changed: the recording follows the programmes of the new
// mapping, not those of the old one (section 7.4, H-9).
func TestFollowANewMapping(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	at := time.Now().Add(6 * time.Hour).UTC().Truncate(time.Millisecond)
	p := e.programme(chOne, "Tatort", at, time.Hour)
	id := e.order(pPrimary, chOne, p)
	e.replace(chTwo, moved(p, 10*time.Minute, time.Hour))
	e.live.setMapping(chOne, chTwo)
	e.svc.GuidesLoaded(e.ctx, nil)
	if r := e.row(id); r.airStart != at.Add(10*time.Minute).UnixMilli() || e.lost(id) {
		t.Fatalf("with the new mapping: %+v, lost %v", r, e.lost(id))
	}
}

// Only the cancelled airing is blocked (K32-T-32): a repeat of the episode at another airing is
// planned (H-9).
func TestFollowRepeatOfACancelledEpisode(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	now := time.Now()
	p1 := e.episodeAt(chOne, "Die Reporter", now.Add(2*time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
	repeat := e.episodeAt(chOne, "Die Reporter", now.Add(5*time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
	e.rule(pPrimary, chOne, p1)
	if got, want := e.ruleStarts(model.RecordingPlanned), starts(p1); !slices.Equal(got, want) {
		t.Fatalf("planned %v, want %v", got, want)
	}
	marker := e.text(`SELECT public_id FROM recordings WHERE rule_id IS NOT NULL`)
	if err := e.svc.StopRecording(e.ctx, nil, session(pPrimary), marker); err != nil {
		t.Fatal(err)
	}
	e.svc.GuidesLoaded(e.ctx, nil)
	if got, want := e.ruleStarts(model.RecordingPlanned), starts(repeat); !slices.Equal(got, want) {
		t.Fatalf("planned %v, want the repeat %v", got, want)
	}
	if n := e.count(`SELECT count(*) FROM recordings WHERE public_id = ? AND cancelled_marker = 1`, marker); n != 1 {
		t.Error("the marker went")
	}
}
