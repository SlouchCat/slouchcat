package recording

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// The remainders of the review of package 3b part 2 at following and the rules (package 4c).

// failLive is the fake TV service whose programmes cannot be read for a window that begins at
// failFrom, and whose first read of programmes runs once before.
type failLive struct {
	*fakeLive
	failFrom time.Time
	once     sync.Once
	before   func()
}

func (f *failLive) RecordingProgrammes(ctx context.Context, channelID, sourceID int64, epg string, from, until time.Time) ([]live.ChannelProgramme, error) {
	if f.before != nil {
		f.once.Do(f.before)
	}
	if from.Equal(f.failFrom) {
		return nil, errors.New("programmes not readable")
	}
	return f.fakeLive.RecordingProgrammes(ctx, channelID, sourceID, epg, from, until)
}

// A programme falls away and the next one takes its start, but the programmes of the row there
// cannot be read: the row that would move there stays where it is in this run, nothing is removed,
// and the next run decides (remainder 1).
func TestFollowMoverMeetsARowNotRead(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	at := time.Now().Add(6 * time.Hour).UTC().Truncate(time.Millisecond)
	film := e.order(pPrimary, chOne, e.programme(chOne, "Film", at, time.Hour))
	krimi := e.order(pPrimary, chOne, e.programme(chOne, "Krimi", at.Add(time.Hour), time.Hour))
	e.replace(chOne, e.programmeOf(chOne, "Krimi", at, time.Hour))
	e.svc.UseLive(&failLive{fakeLive: e.live, failFrom: at.Add(-followDistance)})
	e.svc.GuidesLoaded(e.ctx, nil)
	rf, rk := e.row(film), e.row(krimi)
	if !rf.found || rf.airStart != at.UnixMilli() || e.lost(film) {
		t.Fatalf("the row not read: %+v, lost %v", rf, e.lost(film))
	}
	if !rk.found || rk.airStart != at.Add(time.Hour).UnixMilli() {
		t.Fatalf("the row that would move: %+v, want it where it was", rk)
	}
	// The next run reads both: the recording found again for sure takes the place (decision M-3).
	e.svc.UseLive(e.live)
	e.svc.GuidesLoaded(e.ctx, nil)
	if rf, rk := e.row(film), e.row(krimi); rf.found || !rk.found || rk.airStart != at.UnixMilli() {
		t.Fatalf("next run: film %+v, krimi %+v", rf, rk)
	}
}

// A row that changes between the two steps stays as it is, and a row that would move to its place
// stays too instead of being removed (remainder 1).
func TestFollowMoverMeetsARowChangedMeanwhile(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	at := time.Now().Add(6 * time.Hour).UTC().Truncate(time.Millisecond)
	film := e.order(pPrimary, chOne, e.programme(chOne, "Film", at, time.Hour))
	krimi := e.order(pPrimary, chOne, e.programme(chOne, "Krimi", at.Add(time.Hour), time.Hour))
	e.replace(chOne, e.programmeOf(chOne, "Krimi", at, time.Hour))
	e.svc.UseLive(&failLive{fakeLive: e.live, before: func() {
		e.exec(`UPDATE recordings SET programme_end = programme_end + 1 WHERE public_id = ?`, film)
	}})
	e.svc.GuidesLoaded(e.ctx, nil)
	if rf, rk := e.row(film), e.row(krimi); !rf.found || !rk.found || rk.airStart != at.Add(time.Hour).UnixMilli() {
		t.Fatalf("film %+v, krimi %+v: want both where they were", rf, rk)
	}
}

// Two rows of an account without a channel at the same start do not meet: both stay for the
// planner, which ends them with channel_gone (remainder 2).
func TestFollowRowsWithoutAChannelDoNotMeet(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	at := time.Now().Add(6 * time.Hour).UTC().Truncate(time.Millisecond)
	set := map[string]any{"channel_id": nil, "programme_start": at.UnixMilli()}
	a := e.insert(0, "planned", at.Add(-Lead), at.Add(time.Hour+Lag), set)
	b := e.insert(0, "planned", at.Add(-Lead), at.Add(time.Hour+Lag), set)
	e.svc.GuidesLoaded(e.ctx, nil)
	if !e.row(a).found || !e.row(b).found {
		t.Fatalf("rows without a channel: %v, %v, want both", e.row(a).found, e.row(b).found)
	}
}

// A rule whose profile was handed over between its first read and its write transaction plans with
// the profile it has now (remainder 3).
func TestRulePlansWithTheProfileReadAgain(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	now := time.Now()
	p1 := e.episodeAt(chOne, "Die Reporter", now.Add(time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
	u := e.rule(pSecond, chOne, p1)
	p2 := e.episodeAt(chOne, "Die Reporter", now.Add(2*time.Hour), 1, 2, "EP01234567.0002", "EP01234567")
	e.svc.UseLive(&hookLive{fakeLive: e.live, before: func() {
		e.exec(`UPDATE recording_rules SET profile_id = ? WHERE public_id = ?`, pPrimary, u.ID)
	}})
	e.svc.GuidesLoaded(e.ctx, nil)
	if n := e.count(`SELECT count(*) FROM recordings WHERE programme_start = ? AND profile_id = ?`, p2.Start.UnixMilli(), pPrimary); n != 1 {
		t.Fatalf("%d recordings of the new episode with the primary profile, want 1", n)
	}
}

// A move that changes no row is not logged as followed and does not count as a change
// (remainder 5).
func TestFollowMoveWithoutARowIsNoChange(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	at := time.Now().Add(6 * time.Hour).UTC().Truncate(time.Millisecond)
	p := e.programme(chOne, "Film", at, time.Hour)
	id := e.order(pPrimary, chOne, p)
	e.replace(chOne, moved(p, 10*time.Minute, time.Hour))
	// Parking leaves the row where it is, so the move finds no row.
	e.exec(`CREATE TRIGGER test_no_park BEFORE UPDATE OF programme_start ON recordings
		WHEN NEW.programme_start < 0 BEGIN SELECT RAISE(IGNORE); END`)
	var out bytes.Buffer
	e.svc.log = slog.New(slog.NewTextHandler(&out, nil))
	rows, err := recordingq.New(e.db.Read).ListFollowedRecordings(e.ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	targets := map[int64]*target{}
	for _, row := range rows {
		g, err := e.svc.targetOf(e.ctx, row)
		if err != nil {
			t.Fatal(err)
		}
		targets[row.ID] = g
	}
	changed, err := e.svc.applyFollow(e.ctx, targets)
	if err != nil {
		t.Fatal(err)
	}
	if changed || strings.Contains(out.String(), "followed the programme data") {
		t.Fatalf("changed %v, log %q", changed, out.String())
	}
	if r := e.row(id); r.airStart != at.UnixMilli() {
		t.Fatalf("row %+v", r)
	}
}
