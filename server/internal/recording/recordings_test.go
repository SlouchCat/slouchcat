package recording

import (
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/model"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
)

// The recordings of the viewers: ordering (section 7.5), the rights (sections 9.1 to 9.6) and the
// lists. Every test runs under a controlled clock, so «now» is the same instant for the test and
// for the service.

func wantValidation(t *testing.T, what string, err error, field, code string) {
	t.Helper()
	var verr *model.ValidationError
	if !errors.As(err, &verr) || len(verr.Fields) != 1 || verr.Fields[0].Field != field || verr.Fields[0].Code != code {
		t.Errorf("%s: %v, want the validation error %s %s", what, err, field, code)
	}
}

// single orders a programme by its start.
func (e *planEnv) single(profile, channel int64, start time.Time) (*model.Recording, bool, error) {
	return e.svc.Create(e.ctx, nil, session(profile), model.RecordingInput{ChannelID: channel, ProgrammeStart: &start})
}

// instant orders an instant recording.
func (e *planEnv) instant(profile, channel int64, minutes *int) (*model.Recording, bool, error) {
	return e.svc.Create(e.ctx, nil, session(profile), model.RecordingInput{ChannelID: channel, Instant: true, Minutes: minutes})
}

// ids lists the public ids of a view as the profile sees it, with the count of the view.
func (e *planEnv) ids(profile int64, view string) ([]string, int) {
	e.t.Helper()
	list, err := e.svc.Recordings(e.ctx, nil, session(profile), view, "", 0)
	if err != nil {
		e.t.Fatalf("list %s of profile %d: %v", view, profile, err)
	}
	out := []string{}
	for _, r := range list.Items {
		out = append(out, r.ID)
	}
	return out, list.Total
}

// A single recording may be ordered as far ahead as programme data are stored (7 days, decision
// E-M24): the horizon of 48 hours holds for series rules only.
func TestCreateSingleDaysAhead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		start := time.Now().Add(6 * 24 * time.Hour)
		e.live.setProgrammes(chOne, live.ChannelProgramme{Start: start, End: start.Add(time.Hour), Title: "Tatort"})
		rec, created, err := e.single(pPrimary, chOne, start)
		if err != nil || rec == nil || !created || rec.State != model.RecordingPlanned || !rec.Start.Equal(start) {
			t.Fatalf("order 6 days ahead: %+v, created %v, %v", rec, created, err)
		}
	})
}

// A single recording: the server finds the programme through the channel and copies it; the window
// is the programme with five minutes before and after it. A second order of the account returns
// the recording that exists (K32-T-30), to a profile that may not see it without content (O-4);
// another account gets its own.
func TestCreateSingle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		now := time.Now()
		p := live.ChannelProgramme{Start: now.Add(time.Hour), End: now.Add(2 * time.Hour), Title: "Tatort", Subtitle: "Borowski",
			Description: "Ein Fall.", Season: 3, Episode: 7, EpisodeID: "ep-7", SeriesID: "se-1", Categories: []string{"Krimi"}, Year: 1999}
		next := live.ChannelProgramme{Start: p.End, End: p.End.Add(time.Hour), Title: "Danach"}
		e.live.setProgrammes(chOne, p, next)

		rec, created, err := e.single(pSecond, chOne, p.Start)
		if err != nil || rec == nil || !created {
			t.Fatalf("order: %+v, created %v, %v", rec, created, err)
		}
		// The same start in another zone and with a fraction under a millisecond is the same order.
		if again, created, err := e.single(pSecond, chOne, p.Start.In(time.FixedZone("", 3600)).Add(500*time.Microsecond)); err != nil ||
			again == nil || created || again.ID != rec.ID {
			t.Errorf("the same start in another zone, under a millisecond: %+v, created %v, %v", again, created, err)
		}
		if len(rec.ID) != 26 || !recstore.ValidKey(rec.ID) || rec.Kind != model.RecordingSingle || rec.State != model.RecordingPlanned ||
			rec.Reason != "" || rec.ChannelID != chOne || rec.ChannelName != "Eins" || rec.ChannelNumber != 1 || !rec.CanEdit ||
			rec.NotRunHere || !rec.StartedAt.IsZero() || !rec.EndedAt.IsZero() || rec.SizeBytes != 0 {
			t.Errorf("recording %+v", rec)
		}
		if !rec.Start.Equal(p.Start) || !rec.End.Equal(p.End) || !rec.WindowStart.Equal(p.Start.Add(-5*time.Minute)) ||
			!rec.WindowEnd.Equal(p.End.Add(5*time.Minute)) {
			t.Errorf("times %v to %v, window %v to %v", rec.Start, rec.End, rec.WindowStart, rec.WindowEnd)
		}
		if pr := rec.Programme; pr == nil || !pr.Start.Equal(p.Start) || !pr.End.Equal(p.End) || pr.Title != "Tatort" ||
			pr.Subtitle != "Borowski" || pr.Description != "Ein Fall." || pr.Season != 3 || pr.Episode != 7 {
			t.Errorf("programme %+v", rec.Programme)
		}
		got := e.text(`SELECT profile_id || '|' || kind || '|' || sandbox_origin || '|' || home_only || '|' || episode_id || '|' ||
			series_id || '|' || categories || '|' || year || '|' || COALESCE(age_rating, 'unknown') || '|' || COALESCE(rule_id, 'none') ||
			'|' || COALESCE(store_id, 'none') || '|' || created_at FROM recordings WHERE public_id = ?`, rec.ID)
		if want := `11|single|0|0|ep-7|se-1|["Krimi"]|1999|unknown|none|none|946684800000`; got != want {
			t.Errorf("row %s, want %s", got, want)
		}

		// The same order again, by the profile, by the primary profile and by a profile that may not
		// see the recording (its rating is unknown, so it counts as 18).
		for _, profile := range []int64{pSecond, pPrimary} {
			again, created, err := e.single(profile, chOne, p.Start)
			if err != nil || again == nil || created || again.ID != rec.ID || !again.CanEdit {
				t.Errorf("profile %d orders it again: %+v, created %v, %v", profile, again, created, err)
			}
		}
		if hidden, created, err := e.single(pSix, chOne, p.Start); err != nil || hidden != nil || created {
			t.Errorf("a profile that may not see it orders it again: %+v, created %v, %v", hidden, created, err)
		}
		if n := e.count(`SELECT count(*) FROM recordings`); n != 1 {
			t.Fatalf("%d recordings, want 1", n)
		}
		// A profile with an age limit orders a programme: the order stands, the answer has no content.
		if hidden, _, err := e.single(pSix, chOne, next.Start); err != nil || hidden != nil {
			t.Errorf("order of a profile with an age limit: %+v, %v", hidden, err)
		}
		if got := e.text(`SELECT profile_id || '|' || state || '|' || title FROM recordings WHERE programme_start = ?`, next.Start.UnixMilli()); got != "13|planned|Danach" {
			t.Errorf("row of the hidden order: %s", got)
		}
		// Another account orders the same programme: its own recording.
		other, created, err := e.single(pGuest, chOne, p.Start)
		if err != nil || other == nil || !created || other.ID == rec.ID {
			t.Errorf("another account: %+v, created %v, %v", other, created, err)
		}
		if n := e.count(`SELECT count(*) FROM recordings`); n != 3 {
			t.Errorf("%d recordings, want 3", n)
		}
	})
}

// The programme is found through the mapping of the channel today. A start without a programme, a
// programme that runs or has no title and a programme the mapping no longer shows are 409
// programme_changed, and nothing is stored.
func TestCreateSingleProgrammeChanged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		now := time.Now()
		running := e.programme(chOne, "Laeuft", now.Add(-10*time.Minute), time.Hour)
		future := e.programme(chOne, "Tatort", now.Add(time.Hour), time.Hour)
		starting := e.programme(chTwo, "Jetzt", now, time.Hour)
		untitled := e.programme(chTwo, "", now.Add(2*time.Hour), time.Hour)
		for what, c := range map[string]struct {
			channel int64
			start   time.Time
		}{
			"no programme at the start":              {chOne, now.Add(3 * time.Hour)},
			"inside a programme":                     {chOne, future.Start.Add(time.Minute)},
			"a running programme":                    {chOne, running.Start},
			"a programme starting now":               {chTwo, starting.Start},
			"a programme without title":              {chTwo, untitled.Start},
			"a programme of a channel that has none": {chHome, future.Start},
		} {
			if rec, _, err := e.single(pPrimary, c.channel, c.start); !errors.Is(err, model.ErrProgrammeChanged) || rec != nil {
				t.Errorf("%s: %+v, %v; want programme_changed", what, rec, err)
			}
		}
		// The mapping of the channel changed: its programmes are others now.
		e.live.setProgrammes(chOne, live.ChannelProgramme{Start: now.Add(90 * time.Minute), End: now.Add(3 * time.Hour), Title: "Anderes"})
		if rec, _, err := e.single(pPrimary, chOne, future.Start); !errors.Is(err, model.ErrProgrammeChanged) || rec != nil {
			t.Errorf("after the mapping changed: %+v, %v; want programme_changed", rec, err)
		}
		if n := e.count(`SELECT count(*) FROM recordings`); n != 0 {
			t.Fatalf("%d recordings after refused orders, want none", n)
		}
		rec, created, err := e.single(pPrimary, chOne, now.Add(90*time.Minute))
		if err != nil || rec == nil || !created || rec.Programme.Title != "Anderes" {
			t.Errorf("the programme of the new mapping: %+v, created %v, %v", rec, created, err)
		}
	})
}

// What an order is refused with before anything is looked up: an unknown or switched-off channel
// and a channel «Nur im Heimnetz» away from home are 404, before the inputs are judged; invalid
// inputs are 422; without a recording folder there is no order (409).
func TestCreateRefusals(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		now := time.Now()
		p := e.programme(chOne, "Tatort", now.Add(time.Hour), time.Hour)
		home := e.programme(chHome, "Daheim", now.Add(time.Hour), time.Hour)
		e.programme(chTwo, "Aus", now.Add(time.Hour), time.Hour)
		e.live.setChannel(chTwo, live.RecordingChannel{Name: "Zwei", Number: 2})

		if _, _, err := e.single(pPrimary, 99, p.Start); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("unknown channel: %v", err)
		}
		if _, _, err := e.single(pPrimary, chTwo, p.Start); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("switched-off channel: %v", err)
		}
		if _, _, err := e.svc.Create(e.ctx, nil, session(pPrimary), model.RecordingInput{ChannelID: 99}); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("unknown channel with invalid inputs: %v, want 404 before 422", err)
		}
		e.live.setAway(true)
		if _, _, err := e.single(pPrimary, chHome, home.Start); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("a channel «Nur im Heimnetz» away from home: %v", err)
		}
		if _, _, err := e.instant(pPrimary, chHome, intp(30)); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("an instant recording of a channel «Nur im Heimnetz» away from home: %v", err)
		}
		e.live.setAway(false)
		rec, created, err := e.single(pPrimary, chHome, home.Start)
		if err != nil || rec == nil || !created || e.count(`SELECT home_only FROM recordings WHERE public_id = ?`, rec.ID) != 1 {
			t.Errorf("a channel «Nur im Heimnetz» at home: %+v, created %v, %v", rec, created, err)
		}

		for what, c := range map[string]struct {
			in          model.RecordingInput
			field, code string
		}{
			"neither":                     {model.RecordingInput{ChannelID: chOne}, "programmeStart", "invalid_value"},
			"a duration with a programme": {model.RecordingInput{ChannelID: chOne, ProgrammeStart: &p.Start, Minutes: intp(30)}, "minutes", "not_allowed"},
			"a duration with a programme and instant": {model.RecordingInput{ChannelID: chOne, ProgrammeStart: &p.Start, Instant: true,
				Minutes: intp(30)}, "minutes", "not_allowed"},
			"a duration off the list": {model.RecordingInput{ChannelID: chOne, Instant: true, Minutes: intp(45)}, "minutes", "invalid_value"},
			"no duration at all":      {model.RecordingInput{ChannelID: chOne, Instant: true, Minutes: intp(0)}, "minutes", "invalid_value"},
		} {
			_, _, err := e.svc.Create(e.ctx, nil, session(pPrimary), c.in)
			wantValidation(t, what, err, c.field, c.code)
		}
		// A programme and instant: from now, only while that programme runs (section 7.5); this one
		// is still to come.
		if rec, _, err := e.svc.Create(e.ctx, nil, session(pPrimary), model.RecordingInput{ChannelID: chOne, ProgrammeStart: &p.Start,
			Instant: true}); !errors.Is(err, model.ErrProgrammeChanged) || rec != nil {
			t.Errorf("an instant order of a programme still to come: %+v, %v", rec, err)
		}

		e.exec(`DELETE FROM settings WHERE key LIKE 'recording.%'`)
		if _, _, err := e.single(pPrimary, chOne, p.Start); !errors.Is(err, model.ErrRecordingStorage) {
			t.Errorf("a single order without a recording folder: %v", err)
		}
		if _, _, err := e.instant(pPrimary, chOne, intp(30)); !errors.Is(err, model.ErrRecordingStorage) {
			t.Errorf("an instant order without a recording folder: %v", err)
		}
		if n := e.count(`SELECT count(*) FROM recordings`); n != 1 {
			t.Errorf("%d recordings, want the one that was accepted", n)
		}
	})
}

// The protection limits: a window of at most 12 hours (K32-T-54, 422 programme_too_long) and at
// most 500 planned recordings per account (K32-S-15).
func TestCreateLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		now := time.Now()
		fits := e.programme(chOne, "Lang", now.Add(time.Hour), 12*time.Hour-10*time.Minute)
		long := e.programme(chTwo, "Zu lang", now.Add(time.Hour), 12*time.Hour-10*time.Minute+time.Millisecond)
		if rec, created, err := e.single(pPrimary, chOne, fits.Start); err != nil || rec == nil || !created ||
			rec.WindowEnd.Sub(rec.WindowStart) != 12*time.Hour {
			t.Errorf("a window of exactly 12 hours: %+v, created %v, %v", rec, created, err)
		}
		if _, _, err := e.single(pPrimary, chTwo, long.Start); !errors.Is(err, model.ErrProgrammeTooLong) {
			t.Errorf("a window of 12 hours and a millisecond: %v", err)
		}
		// An instant recording of a running programme: from now to five minutes after its end.
		e.live.setProgrammes(chTwo, live.ChannelProgramme{Start: now.Add(-time.Hour), End: now.Add(12*time.Hour - 5*time.Minute + time.Millisecond), Title: "Marathon"})
		if _, _, err := e.instant(pPrimary, chTwo, nil); !errors.Is(err, model.ErrProgrammeTooLong) {
			t.Errorf("an instant recording over 12 hours: %v", err)
		}
		e.live.setProgrammes(chTwo, live.ChannelProgramme{Start: now.Add(-time.Hour), End: now.Add(12*time.Hour - 5*time.Minute), Title: "Marathon"})
		if rec, created, err := e.instant(pPrimary, chTwo, nil); err != nil || rec == nil || !created {
			t.Errorf("an instant recording of exactly 12 hours: %+v, created %v, %v", rec, created, err)
		}

		// 500 planned recordings: the account has one; with 498 more the next is the 500th.
		for i := range 498 {
			e.insert(i, model.RecordingPlanned, now.Add(24*time.Hour), now.Add(25*time.Hour), nil)
		}
		e.live.setProgrammes(chOne, live.ChannelProgramme{Start: now.Add(30 * time.Hour), End: now.Add(31 * time.Hour), Title: "Nummer 500"},
			live.ChannelProgramme{Start: now.Add(32 * time.Hour), End: now.Add(33 * time.Hour), Title: "Nummer 501"})
		if rec, created, err := e.single(pPrimary, chOne, now.Add(30*time.Hour)); err != nil || rec == nil || !created {
			t.Fatalf("the 500th planned recording: %+v, created %v, %v", rec, created, err)
		}
		_, _, err := e.single(pPrimary, chOne, now.Add(32*time.Hour))
		wantValidation(t, "the 501st planned recording", err, "programmeStart", "planned_limit_reached")
		// The 500th again is no new order, and another account has its own limit.
		if rec, created, err := e.single(pSecond, chOne, now.Add(30*time.Hour)); err != nil || rec == nil || created {
			t.Errorf("the 500th again: %+v, created %v, %v", rec, created, err)
		}
		if rec, created, err := e.single(pGuest, chOne, now.Add(32*time.Hour)); err != nil || rec == nil || !created {
			t.Errorf("another account at the limit of the first: %+v, created %v, %v", rec, created, err)
		}
		if n := e.count(`SELECT count(*) FROM recordings WHERE account_id = 1 AND state = 'planned'`); n != 500 {
			t.Errorf("%d planned recordings, want 500", n)
		}
	})
}

// An instant recording (K32-T-29) without the planner: it takes the running programme and ends
// five minutes after it, and accepts no duration then; without a usable programme it wants a
// duration of the list; there is one per programme and, without a programme, one per channel.
func TestCreateInstant(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		now := time.Now()
		p := live.ChannelProgramme{Start: now.Add(-20 * time.Minute), End: now.Add(40 * time.Minute), Title: "Sport", Subtitle: "Final", Season: 1, Episode: 2}
		e.live.setProgrammes(chOne, live.ChannelProgramme{Start: now.Add(-2 * time.Hour), End: p.Start, Title: "Vorher"}, p,
			live.ChannelProgramme{Start: p.End, End: p.End.Add(time.Hour), Title: "Nachher"})

		_, _, err := e.instant(pPrimary, chOne, intp(60))
		wantValidation(t, "a duration under a running programme", err, "minutes", "not_allowed")
		rec, created, err := e.instant(pSecond, chOne, nil)
		if err != nil || rec == nil || !created {
			t.Fatalf("instant recording: %+v, created %v, %v", rec, created, err)
		}
		if rec.Kind != model.RecordingInstant || rec.State != model.RecordingWaiting || rec.Reason != model.RecordingNoSlot ||
			!rec.Start.Equal(now) || !rec.End.Equal(p.End) || !rec.WindowStart.Equal(now) || !rec.WindowEnd.Equal(p.End.Add(5*time.Minute)) ||
			rec.Programme == nil || !rec.Programme.Start.Equal(p.Start) || !rec.Programme.End.Equal(p.End) || rec.Programme.Title != "Sport" ||
			rec.Programme.Subtitle != "Final" || rec.Programme.Episode != 2 || !rec.CanEdit {
			t.Errorf("instant recording of a running programme: %+v, programme %+v", rec, rec.Programme)
		}
		// The same programme again, with or without a duration: the recording that exists.
		for _, minutes := range []*int{nil, intp(30)} {
			again, created, err := e.instant(pPrimary, chOne, minutes)
			if minutes != nil {
				wantValidation(t, "a duration under a running programme again", err, "minutes", "not_allowed")
				continue
			}
			if err != nil || again == nil || created || again.ID != rec.ID {
				t.Errorf("the same programme again: %+v, created %v, %v", again, created, err)
			}
		}

		// No usable programme: none at all, one that is over, one that has not begun.
		e.live.setProgrammes(chTwo, live.ChannelProgramme{Start: now.Add(-time.Hour), End: now, Title: "Vorbei"},
			live.ChannelProgramme{Start: now.Add(time.Minute), End: now.Add(time.Hour), Title: "Gleich"})
		for _, channel := range []int64{chTwo, chHome} {
			_, _, err := e.instant(pPrimary, channel, nil)
			wantValidation(t, "no programme and no duration", err, "minutes", "required")
		}
		for _, minutes := range InstantMinutes {
			rec, created, err := e.instant(pPrimary, chTwo, &minutes)
			if err != nil || rec == nil || !created {
				t.Fatalf("%d minutes: %+v, created %v, %v", minutes, rec, created, err)
			}
			end := now.Add(time.Duration(minutes) * time.Minute)
			if rec.Kind != model.RecordingInstant || rec.Programme != nil || !rec.Start.Equal(now) || !rec.End.Equal(end) ||
				!rec.WindowStart.Equal(now) || !rec.WindowEnd.Equal(end) || rec.State != model.RecordingWaiting {
				t.Errorf("%d minutes: %+v", minutes, rec)
			}
			if got := e.text(`SELECT COALESCE(programme_start, 'none') || '|' || COALESCE(title, 'none') FROM recordings WHERE public_id = ?`, rec.ID); got != "none|none" {
				t.Errorf("%d minutes: programme %s, want none", minutes, got)
			}
			// One per channel: a second order, also with another duration and by another profile.
			again, created, err := e.instant(pSecond, chTwo, intp(180))
			if err != nil || again == nil || created || again.ID != rec.ID {
				t.Errorf("a second instant recording of the channel: %+v, created %v, %v", again, created, err)
			}
			if err := e.svc.StopRecording(e.ctx, nil, session(pPrimary), rec.ID); err != nil {
				t.Fatal(err)
			}
		}
		if slices.Compare(InstantMinutes, []int{30, 60, 90, 120, 180}) != 0 {
			t.Errorf("durations %v", InstantMinutes)
		}
		// Another account and another channel are other recordings.
		if rec, created, err := e.instant(pGuest, chTwo, intp(30)); err != nil || rec == nil || !created {
			t.Errorf("another account: %+v, created %v, %v", rec, created, err)
		}
		if rec, created, err := e.instant(pGuest, chHome, intp(30)); err != nil || rec == nil || !created {
			t.Errorf("another channel: %+v, created %v, %v", rec, created, err)
		}
		if n := e.count(`SELECT count(*) FROM recordings`); n != 3 {
			t.Errorf("%d recordings, want 3", n)
		}
	})
}

// An instant recording of the programme a client means (section 7.5): with programmeStart the
// server records from now only while that programme runs on the channel. While the one before it
// runs still, when none runs, when it is over or unknown, the answer is 409 programme_changed and
// nothing is stored; a duration with it is refused (422), and the same order again returns the
// recording that exists.
func TestCreateInstantOfAProgramme(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		now := time.Now()
		before := e.programme(chOne, "Vorher", now.Add(-2*time.Hour), 100*time.Minute)
		p := e.programme(chOne, "Sport", before.End, time.Hour)
		after := e.programme(chOne, "Nachher", p.End, time.Hour)
		over := e.programme(chTwo, "Vorbei", now.Add(-time.Hour), time.Hour)
		soon := e.programme(chTwo, "Gleich", now.Add(time.Minute), time.Hour)
		instantOf := func(profile, channel int64, start time.Time, minutes *int) (*model.Recording, bool, error) {
			return e.svc.Create(e.ctx, nil, session(profile), model.RecordingInput{ChannelID: channel, ProgrammeStart: &start,
				Instant: true, Minutes: minutes})
		}

		for what, c := range map[string]struct {
			channel int64
			start   time.Time
		}{
			"the programme before it runs still": {chOne, after.Start},
			"a programme that is over":           {chOne, before.Start},
			"none runs, the next to come":        {chTwo, soon.Start},
			"none runs, the one that is over":    {chTwo, over.Start},
			"a programme that does not exist":    {chOne, p.Start.Add(time.Minute)},
			"a channel without programmes":       {chHome, p.Start},
		} {
			if rec, _, err := instantOf(pPrimary, c.channel, c.start, nil); !errors.Is(err, model.ErrProgrammeChanged) || rec != nil {
				t.Errorf("%s: %+v, %v; want programme_changed", what, rec, err)
			}
		}
		_, _, err := instantOf(pPrimary, chOne, p.Start, intp(30))
		wantValidation(t, "a duration with the programme", err, "minutes", "not_allowed")
		_, _, err = e.svc.Create(e.ctx, nil, session(pPrimary), model.RecordingInput{ChannelID: chOne})
		wantValidation(t, "neither a programme nor instant", err, "programmeStart", "invalid_value")
		if n := e.count(`SELECT count(*) FROM recordings`); n != 0 {
			t.Fatalf("%d recordings after the refusals, want none", n)
		}

		rec, created, err := instantOf(pSecond, chOne, p.Start, nil)
		if err != nil || rec == nil || !created {
			t.Fatalf("the programme that runs: %+v, created %v, %v", rec, created, err)
		}
		if rec.Kind != model.RecordingInstant || rec.State != model.RecordingWaiting || !rec.Start.Equal(now) || !rec.End.Equal(p.End) ||
			!rec.WindowEnd.Equal(p.End.Add(5*time.Minute)) || rec.Programme == nil || !rec.Programme.Start.Equal(p.Start) ||
			rec.Programme.Title != "Sport" {
			t.Errorf("instant recording of the programme: %+v, programme %+v", rec, rec.Programme)
		}
		// The same order again, also without programmeStart: the recording that exists.
		for _, again := range []func() (*model.Recording, bool, error){
			func() (*model.Recording, bool, error) { return instantOf(pPrimary, chOne, p.Start, nil) },
			func() (*model.Recording, bool, error) { return e.instant(pPrimary, chOne, nil) },
		} {
			if got, created, err := again(); err != nil || got == nil || created || got.ID != rec.ID {
				t.Errorf("the same programme again: %+v, created %v, %v", got, created, err)
			}
		}
		if n := e.count(`SELECT count(*) FROM recordings`); n != 1 {
			t.Errorf("%d recordings, want 1", n)
		}
	})
}

// The edges of an instant recording of a programme: it records the programme that begins this
// very millisecond but not the one that ends in it; of two programmes that overlap it records the
// one the client means; a start in another zone or under a millisecond is the same start.
func TestCreateInstantOfAProgrammeEdges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		now := time.Now()
		before := e.programme(chOne, "Vorher", now.Add(-time.Hour), time.Hour)
		begins := e.programme(chOne, "Beginnt", now, time.Hour)
		early := e.programme(chTwo, "Früher", now.Add(-time.Hour), 90*time.Minute)
		late := e.programme(chTwo, "Später", now.Add(-10*time.Minute), time.Hour)
		instantOf := func(channel int64, start time.Time) (*model.Recording, bool, error) {
			return e.svc.Create(e.ctx, nil, session(pPrimary), model.RecordingInput{ChannelID: channel, ProgrammeStart: &start, Instant: true})
		}

		if rec, _, err := instantOf(chOne, before.Start); !errors.Is(err, model.ErrProgrammeChanged) || rec != nil {
			t.Errorf("the programme that ends now: %+v, %v; want programme_changed", rec, err)
		}
		rec, created, err := instantOf(chOne, begins.Start)
		if err != nil || rec == nil || !created || rec.Programme == nil || rec.Programme.Title != "Beginnt" {
			t.Errorf("the programme that begins now: %+v, created %v, %v", rec, created, err)
		}
		rec, created, err = instantOf(chTwo, late.Start)
		if err != nil || rec == nil || !created || rec.Programme == nil || rec.Programme.Title != "Später" || !rec.End.Equal(late.End) {
			t.Errorf("the later of two programmes that overlap: %+v, created %v, %v", rec, created, err)
		}
		// The start in another zone and with a fraction under a millisecond.
		zoned := late.Start.In(time.FixedZone("", 3600)).Add(500 * time.Microsecond)
		if again, created, err := instantOf(chTwo, zoned); err != nil || again == nil || created || rec == nil || again.ID != rec.ID {
			t.Errorf("the same start in another zone, under a millisecond: %+v, created %v, %v", again, created, err)
		}
		if n := e.count(`SELECT count(*) FROM recordings WHERE title = ?`, early.Title); n != 0 {
			t.Errorf("%d recordings of the earlier programme, want none", n)
		}
	})
}

// An instant recording checks folder, disk and quota at once (K32-T-29): 409
// recording_storage_unavailable, 409 recording_quota_reached, and 409 sandbox for the folder of
// the other mode. A single recording is planned all the same: its checks come at its begin.
func TestCreateInstantChecksStorageAndQuota(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		now := time.Now()
		future := e.programme(chOne, "Tatort", now.Add(time.Hour), time.Hour)
		refused := func(what string, want error) {
			t.Helper()
			if rec, _, err := e.instant(pPrimary, chTwo, intp(30)); !errors.Is(err, want) || rec != nil {
				t.Errorf("%s: %+v, %v; want %v", what, rec, err, want)
			}
			if n := e.count(`SELECT count(*) FROM recordings WHERE kind = 'instant'`); n != 0 {
				t.Errorf("%s: %d instant recordings were stored", what, n)
			}
		}
		*e.free = recstore.Reserve - 1
		refused("the disk below its reserve", model.ErrRecordingStorage)
		*e.free = 100 << 30

		e.exec(`UPDATE accounts SET recording_quota_gb = 1 WHERE id = 1`)
		old := e.insert(1, model.RecordingCompleted, now.Add(-48*time.Hour), now.Add(-47*time.Hour),
			map[string]any{"store_id": e.store, "bytes": int64(1) << 30})
		refused("the quota exactly reached", model.ErrRecordingQuota)
		if rec, created, err := e.single(pPrimary, chOne, future.Start); err != nil || rec == nil || !created {
			t.Errorf("a single order at the quota: %+v, created %v, %v", rec, created, err)
		}

		store := e.store
		e.exec(`UPDATE settings SET value = ? WHERE key = 'recording.store'`, newKey(t))
		refused("the folder of another store", model.ErrRecordingStorage)
		e.exec(`UPDATE settings SET value = ? WHERE key = 'recording.store'`, store)

		// The same database under the other mode: the folder of production is read-only there.
		other := New(e.db, e.svc.log, WithSandbox(true), WithBrowseRoots([]model.BrowseRoot{{ID: "c0", Path: e.media, Source: model.BrowseRootConfigured}}),
			WithServerFolders(e.base+"/config", e.base+"/cache", e.base+"/cache/live-pause"))
		other.space = e.svc.space
		other.UseLive(e.live)
		e.exec(`UPDATE recordings SET bytes = 0 WHERE public_id = ?`, old)
		if rec, _, err := other.Create(e.ctx, nil, session(pPrimary), model.RecordingInput{ChannelID: chTwo, Instant: true, Minutes: intp(30)}); !errors.Is(err, model.ErrSandbox) || rec != nil {
			t.Errorf("an instant recording into the folder of the other mode: %+v, %v; want sandbox", rec, err)
		}

		// One byte below the quota and the reserve exactly free: it is accepted.
		e.exec(`UPDATE recordings SET bytes = ? WHERE public_id = ?`, int64(1)<<30-1, old)
		*e.free = recstore.Reserve
		if rec, created, err := e.instant(pPrimary, chTwo, intp(30)); err != nil || rec == nil || !created {
			t.Errorf("one byte below the quota: %+v, created %v, %v", rec, created, err)
		}
	})
}

// With the planner an instant recording begins at once, so the answer says that it runs; without
// a slot it is created and waits (section 5.3). A profile ends it early, and the end state follows
// K32-T-21; left alone it ends with its window.
func TestCreateInstantWithThePlanner(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		e.start()
		now := time.Now()
		p := e.programme(chOne, "Sport", now.Add(-20*time.Minute), time.Hour)
		rec, created, err := e.instant(pSecond, chOne, nil)
		if err != nil || rec == nil || !created || rec.State != model.RecordingRunning || rec.Reason != "" || !rec.StartedAt.Equal(now) {
			t.Fatalf("instant recording with a slot: %+v, created %v, %v", rec, created, err)
		}
		run := e.engine.run(t, 0)
		if w, _ := run.counts(); w != 1 || run.job.RecordingID != rec.ID || !run.job.AirStart.Equal(now) || !run.job.AirEnd.Equal(p.End) ||
			!run.job.ProgrammeStart.Equal(p.Start) || run.job.Resume {
			t.Errorf("job %+v, written %d times", run.job, w)
		}

		e.engine.set(func(f *fakeEngine) { f.refuse = model.RecordingNoSlot })
		waiting, created, err := e.instant(pPrimary, chTwo, intp(30))
		if err != nil || waiting == nil || !created || waiting.State != model.RecordingWaiting || waiting.Reason != model.RecordingNoSlot {
			t.Fatalf("instant recording without a slot: %+v, created %v, %v", waiting, created, err)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		e.engine.set(func(f *fakeEngine) { f.refuse = "" })
		e.svc.SlotAvailable()
		synctest.Wait()
		got, err := e.svc.Recording(e.ctx, nil, session(pPrimary), waiting.ID)
		if err != nil || got.State != model.RecordingRunning || !got.StartedAt.Equal(now.Add(time.Minute)) {
			t.Fatalf("after the signal: %+v, %v", got, err)
		}

		// The profile ends the first early: it holds data, but not the whole broadcast.
		run.setResult(Result{Data: true, Bytes: 1 << 20, Missing: 30 * time.Minute})
		if err := e.svc.StopRecording(e.ctx, nil, session(pSecond), rec.ID); err != nil {
			t.Fatal(err)
		}
		got, err = e.svc.Recording(e.ctx, nil, session(pSecond), rec.ID)
		if err != nil || got.State != model.RecordingCancelled || got.Reason != model.RecordingStoppedByUser || got.SizeBytes != 1<<20 ||
			got.MissingMs != 1800000 || !got.EndedAt.Equal(now.Add(time.Minute)) {
			t.Errorf("ended by the profile: %+v, %v", got, err)
		}
		// The second ends with its window, 30 minutes after the order.
		time.Sleep(29 * time.Minute)
		synctest.Wait()
		got, err = e.svc.Recording(e.ctx, nil, session(pPrimary), waiting.ID)
		if err != nil || got.State != model.RecordingCompleted || !got.EndedAt.Equal(now.Add(30*time.Minute)) {
			t.Errorf("at the end of its window: %+v, %v", got, err)
		}
	})
}

// Two orders at the same moment keep one recording: the unique conditions decide, and both callers
// get the same recording (K32-T-30).
func TestCreateConcurrentOrdersKeepOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		now := time.Now()
		p := e.programme(chOne, "Tatort", now.Add(time.Hour), time.Hour)
		for what, order := range map[string]func(profile int64) (*model.Recording, bool, error){
			"single":  func(profile int64) (*model.Recording, bool, error) { return e.single(profile, chOne, p.Start) },
			"instant": func(profile int64) (*model.Recording, bool, error) { return e.instant(profile, chTwo, intp(60)) },
		} {
			var wg sync.WaitGroup
			var mu sync.Mutex
			ids, news := map[string]int{}, 0
			for i := range 8 {
				wg.Go(func() {
					rec, created, err := order([]int64{pPrimary, pSecond}[i%2])
					if err != nil || rec == nil {
						t.Errorf("%s: %+v, %v", what, rec, err)
						return
					}
					mu.Lock()
					defer mu.Unlock()
					ids[rec.ID]++
					if created {
						news++
					}
				})
			}
			wg.Wait()
			if len(ids) != 1 || news != 1 {
				t.Errorf("%s: %d recordings and %d answers «created», want one of each", what, len(ids), news)
			}
		}
		if n := e.count(`SELECT count(*) FROM recordings`); n != 2 {
			t.Errorf("%d recordings, want 2", n)
		}
	})
}

// The matrix of section 9.2 for the recordings that exist in this package: seeing and the details
// for every profile of the account, cancelling a planned and ending a running recording for the
// profile that ordered it and for the primary profile, 403 recording_not_yours for the others and
// 404 for another account. The 403 comes only after the visibility: what a profile may not see
// answers 404.
func TestRecordingRights(t *testing.T) {
	for _, state := range []string{model.RecordingPlanned, model.RecordingRunning} {
		for _, actor := range []struct {
			name    string
			profile int64
			sees    bool
			edits   bool
		}{
			{"the profile that ordered it", pSecond, true, true},
			{"the primary profile", pPrimary, true, true},
			{"another profile of the account", pTwelve, true, false},
			{"a profile of the account that may not see it", pSix, false, false},
			{"another account", pGuest, false, false},
		} {
			t.Run(state+"/"+actor.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					e := newPlanEnv(t, false)
					e.start()
					now := time.Now()
					p := e.programme(chOne, "Tatort", now.Add(10*time.Minute), time.Hour)
					id := e.order(pSecond, chOne, p)
					e.exec(`UPDATE recordings SET age_rating = 12 WHERE public_id = ?`, id)
					if state == model.RecordingRunning {
						time.Sleep(20 * time.Minute)
						synctest.Wait()
						e.engine.run(t, 0).setResult(Result{Data: true, Missing: 40 * time.Minute})
					}
					if e.row(id).state != state {
						t.Fatalf("state %s, want %s", e.row(id).state, state)
					}
					view := model.RecordingsUpcoming
					if state == model.RecordingRunning {
						view = model.RecordingsRunning
					}
					rec, err := e.svc.Recording(e.ctx, nil, session(actor.profile), id)
					listed, total := e.ids(actor.profile, view)
					if actor.sees {
						if err != nil || rec.ID != id || rec.CanEdit != actor.edits || !slices.Equal(listed, []string{id}) || total != 1 {
							t.Errorf("details %+v, %v; list %v of %d", rec, err, listed, total)
						}
					} else if !errors.Is(err, model.ErrNotFound) || len(listed) != 0 || total != 0 {
						t.Errorf("details %+v, %v; list %v of %d; want 404 and nothing", rec, err, listed, total)
					}
					before := e.row(id)
					err = e.svc.StopRecording(e.ctx, nil, session(actor.profile), id)
					synctest.Wait()
					r := e.row(id)
					switch {
					case actor.edits && state == model.RecordingPlanned:
						if err != nil || r.found {
							t.Errorf("cancel: %v, row still there: %v", err, r.found)
						}
					case actor.edits:
						if err != nil || r.state != model.RecordingCancelled || r.reason != model.RecordingStoppedByUser {
							t.Errorf("end: %v, row %+v", err, r)
						}
					default:
						want := model.ErrNotFound
						if actor.sees {
							want = model.ErrRecordingNotYours
						}
						if !errors.Is(err, want) || r != before {
							t.Errorf("stop: %v, row %+v; want %v and the row untouched", err, r, want)
						}
						if _, settles := e.engine.calls(); settles != 0 {
							t.Error("the engine was asked about a recording the profile may not end")
						}
						if state == model.RecordingRunning {
							if _, s := e.engine.run(t, 0).counts(); s != 0 {
								t.Error("the run of a recording was stopped by a profile without the right")
							}
						}
					}
				})
			})
		}
	}
}

// A recording whose profile is gone belongs to the account: the primary profile cancels it, the
// other profiles see it and get 403.
func TestRecordingRightsWithoutTheProfile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		now := time.Now()
		id := e.insert(1, model.RecordingPlanned, now.Add(time.Hour), now.Add(2*time.Hour), map[string]any{"profile_id": nil})
		if rec, err := e.svc.Recording(e.ctx, nil, session(pSecond), id); err != nil || rec.CanEdit {
			t.Errorf("details for another profile: %+v, %v", rec, err)
		}
		if err := e.svc.StopRecording(e.ctx, nil, session(pSecond), id); !errors.Is(err, model.ErrRecordingNotYours) {
			t.Errorf("cancel by another profile: %v", err)
		}
		if err := e.svc.StopRecording(e.ctx, nil, session(pPrimary), id); err != nil || e.row(id).found {
			t.Errorf("cancel by the primary profile: %v", err)
		}
	})
}

// Without the TV right of the account or of the profile, without a profile and without a TV
// service every operation answers 404, exactly like the TV itself (K32-S-05), and the guide gets no
// mark. A right that was taken in the database hides everything from a session that still claims
// it.
func TestRecordingsWithoutTheRight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		now := time.Now()
		p := e.programme(chOne, "Tatort", now.Add(time.Hour), time.Hour)
		id := e.order(pPrimary, chOne, p)
		noAccount, noProfile, none := session(pPrimary), session(pPrimary), session(pPrimary)
		noAccount.Account.LiveTV = false
		noProfile.Profile.LiveTV = false
		none.Profile = model.Profile{}
		check := func(what string, svc *Service, s model.Session) {
			t.Helper()
			if rec, _, err := svc.Create(e.ctx, nil, s, model.RecordingInput{ChannelID: chTwo, Instant: true, Minutes: intp(30)}); !errors.Is(err, model.ErrNotFound) || rec != nil {
				t.Errorf("%s: create %+v, %v", what, rec, err)
			}
			for _, view := range []string{model.RecordingsUpcoming, model.RecordingsRunning, model.RecordingsLibrary, "nonsense"} {
				if list, err := svc.Recordings(e.ctx, nil, s, view, "", 0); !errors.Is(err, model.ErrNotFound) || len(list.Items) != 0 || list.Total != 0 {
					t.Errorf("%s: list %s %+v, %v", what, view, list, err)
				}
			}
			if rec, err := svc.Recording(e.ctx, nil, s, id); !errors.Is(err, model.ErrNotFound) || rec.ID != "" {
				t.Errorf("%s: details %+v, %v", what, rec, err)
			}
			if err := svc.StopRecording(e.ctx, nil, s, id); !errors.Is(err, model.ErrNotFound) {
				t.Errorf("%s: stop %v", what, err)
			}
			if st, err := svc.Storage(e.ctx, s); !errors.Is(err, model.ErrNotFound) || st != (model.RecordingStorage{}) {
				t.Errorf("%s: storage %+v, %v", what, st, err)
			}
			if marks, err := svc.Marks(e.ctx, nil, s); err != nil || len(marks) != 0 {
				t.Errorf("%s: marks %+v, %v", what, marks, err)
			}
		}
		check("no right of the account", e.svc, noAccount)
		check("no right of the profile", e.svc, noProfile)
		check("no profile", e.svc, none)
		bare := New(e.db, e.svc.log, WithBrowseRoots([]model.BrowseRoot{{ID: "c0", Path: e.media, Source: model.BrowseRootConfigured}}),
			WithServerFolders(e.base+"/config", e.base+"/cache", e.base+"/cache/live-pause"))
		check("no TV service", bare, session(pPrimary))
		if n := e.count(`SELECT count(*) FROM recordings`); n != 1 || e.row(id).state != model.RecordingPlanned {
			t.Fatalf("%d recordings, state %s; want the one planned recording untouched", n, e.row(id).state)
		}

		// The session still claims the right, the database no longer grants it.
		for _, q := range []string{`UPDATE accounts SET live_tv = 0 WHERE id = 1`, `UPDATE profiles SET live_tv = 0 WHERE id = 10`} {
			e.exec(q)
			if listed, total := e.ids(pPrimary, model.RecordingsUpcoming); len(listed) != 0 || total != 0 {
				t.Errorf("after %s: list %v of %d", q, listed, total)
			}
			if _, err := e.svc.Recording(e.ctx, nil, session(pPrimary), id); !errors.Is(err, model.ErrNotFound) {
				t.Errorf("after %s: details %v", q, err)
			}
			if err := e.svc.StopRecording(e.ctx, nil, session(pPrimary), id); !errors.Is(err, model.ErrNotFound) {
				t.Errorf("after %s: stop %v", q, err)
			}
			if marks, err := e.svc.Marks(e.ctx, nil, session(pPrimary)); err != nil || len(marks) != 0 {
				t.Errorf("after %s: marks %+v, %v", q, marks, err)
			}
			e.exec(`UPDATE accounts SET live_tv = 1`)
			e.exec(`UPDATE profiles SET live_tv = 1`)
		}
		if listed, total := e.ids(pPrimary, model.RecordingsUpcoming); !slices.Equal(listed, []string{id}) || total != 1 {
			t.Errorf("with the right again: list %v of %d", listed, total)
		}
	})
}

// The age rule (K32-S-06) in the list, the count, the details, the mark of the guide and the stop:
// a profile sees a recording only within the lower of its limit and the limit of its account, and
// a recording without a known rating counts as 18.
func TestRecordingsAgeRule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		now := time.Now()
		ratings := []any{0, 6, 12, 16, 18, nil}
		// stock[account] holds the planned and the ended recordings of the account, one per rating.
		stock := map[int64][2][]string{}
		for account, profile := range map[int64]int64{1: pPrimary, 2: pGuest} {
			planned, ended := make([]string, len(ratings)), make([]string, len(ratings))
			for i, rating := range ratings {
				set := map[string]any{"age_rating": rating, "account_id": account, "profile_id": profile}
				at := now.Add(time.Duration(i+1) * time.Hour)
				planned[i] = e.insert(i, model.RecordingPlanned, at, at.Add(time.Hour), set)
				at = now.Add(-time.Duration(i+1) * 24 * time.Hour)
				ended[i] = e.insert(i, model.RecordingCompleted, at, at.Add(time.Hour), set)
			}
			stock[account] = [2][]string{planned, ended}
		}
		planned := stock[1][0]
		check := func(what string, profile int64, n int) {
			t.Helper()
			planned, ended := stock[session(profile).Account.ID][0], stock[session(profile).Account.ID][1]
			listed, total := e.ids(profile, model.RecordingsUpcoming)
			if !slices.Equal(listed, planned[:n]) || total != n {
				t.Errorf("%s: upcoming %d of %d, want the first %d", what, len(listed), total, n)
			}
			listed, total = e.ids(profile, model.RecordingsLibrary)
			if !slices.Equal(listed, ended[:n]) || total != n {
				t.Errorf("%s: library %d of %d, want the first %d", what, len(listed), total, n)
			}
			marks, err := e.svc.Marks(e.ctx, nil, session(profile))
			if err != nil || len(marks) != n {
				t.Errorf("%s: %d marks, %v; want %d", what, len(marks), err, n)
			}
			for _, m := range marks {
				if !slices.Contains(planned[:n], m.ID) || m.State != model.RecordingPlanned || m.ChannelID != chOne {
					t.Errorf("%s: mark %+v", what, m)
				}
			}
			for i := range ratings {
				for _, id := range []string{planned[i], ended[i]} {
					_, err := e.svc.Recording(e.ctx, nil, session(profile), id)
					if visible := i < n; visible != (err == nil) || (!visible && !errors.Is(err, model.ErrNotFound)) {
						t.Errorf("%s: details of rating %v: %v", what, ratings[i], err)
					}
				}
			}
		}
		check("limit 6", pSix, 2)
		check("limit 12", pTwelve, 3)
		check("no limit", pSecond, 6)
		check("no limit, primary", pPrimary, 6)
		// The limit of the account is the upper bound of every profile, the primary included (an
		// administrator's account has none, so the other account shows it).
		check("account without a limit", pGuest, 6)
		e.exec(`UPDATE accounts SET max_rating = 12 WHERE id = 2`)
		check("account limit 12, profile without a limit", pGuest, 3)
		e.exec(`UPDATE profiles SET max_rating = 6 WHERE id = 20`)
		check("account limit 12, profile limit 6", pGuest, 2)
		e.exec(`UPDATE accounts SET max_rating = 0 WHERE id = 2`)
		check("account limit 0, profile limit 6", pGuest, 1)
		check("the other account stays as it was", pTwelve, 3)

		// What a profile may not see it cannot cancel: 404, also for the primary profile of an
		// account with a limit, and the row stays.
		if err := e.svc.StopRecording(e.ctx, nil, session(pSix), planned[2]); !errors.Is(err, model.ErrNotFound) || !e.row(planned[2]).found {
			t.Errorf("cancel of a hidden recording: %v", err)
		}
		// The sum of the storage names no recording and counts all of them (section 9.3).
		e.exec(`UPDATE recordings SET store_id = ?, bytes = 1000 WHERE state = 'completed' AND account_id = 1`, e.store)
		for _, profile := range []int64{pSix, pPrimary} {
			if st, err := e.svc.Storage(e.ctx, session(profile)); err != nil || st.UsedBytes != 6000 {
				t.Errorf("storage for profile %d: %+v, %v; want 6000 bytes", profile, st, err)
			}
		}
	})
}

// «Nur im Heimnetz» (section 9.5): away from home a recording is hidden when it remembers the
// switch or when the source of its channel carries it today, in the list, the count, the details,
// the mark and the stop. The place is asked only when it can matter.
func TestRecordingsHomeOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		now := time.Now()
		at := func(h int) (time.Time, time.Time) {
			return now.Add(time.Duration(h) * time.Hour), now.Add(time.Duration(h+1) * time.Hour)
		}
		s, u := at(1)
		open := e.insert(1, model.RecordingPlanned, s, u, nil)
		s, u = at(2)
		remembered := e.insert(2, model.RecordingPlanned, s, u, map[string]any{"home_only": 1, "channel_id": chTwo})
		s, u = at(3)
		today := e.insert(3, model.RecordingPlanned, s, u, map[string]any{"channel_id": chHome})
		s, u = at(4)
		both := e.insert(4, model.RecordingPlanned, s, u, map[string]any{"home_only": 1, "channel_id": chHome})
		s, u = at(-30)
		gone := e.insert(5, model.RecordingCompleted, s, u, map[string]any{"home_only": 1, "channel_id": nil})
		s, u = at(-40)
		kept := e.insert(6, model.RecordingCompleted, s, u, map[string]any{"channel_id": nil})
		all := []string{open, remembered, today, both}

		check := func(what string, upcoming, library []string) {
			t.Helper()
			listed, total := e.ids(pPrimary, model.RecordingsUpcoming)
			if !slices.Equal(listed, upcoming) || total != len(upcoming) {
				t.Errorf("%s: upcoming %v of %d, want %v", what, listed, total, upcoming)
			}
			listed, total = e.ids(pPrimary, model.RecordingsLibrary)
			if !slices.Equal(listed, library) || total != len(library) {
				t.Errorf("%s: library %v of %d, want %v", what, listed, total, library)
			}
			marks, err := e.svc.Marks(e.ctx, nil, session(pPrimary))
			if err != nil || len(marks) != len(upcoming) {
				t.Errorf("%s: %d marks, %v; want %d", what, len(marks), err, len(upcoming))
			}
			for _, id := range append(slices.Clone(all), gone, kept) {
				_, err := e.svc.Recording(e.ctx, nil, session(pPrimary), id)
				if visible := slices.Contains(upcoming, id) || slices.Contains(library, id); visible != (err == nil) ||
					(!visible && !errors.Is(err, model.ErrNotFound)) {
					t.Errorf("%s: details of %s: %v", what, id, err)
				}
			}
		}
		check("at home", all, []string{gone, kept})
		e.live.setAway(true)
		check("away", []string{open}, []string{kept})
		for _, id := range []string{remembered, today, both} {
			if err := e.svc.StopRecording(e.ctx, nil, session(pPrimary), id); !errors.Is(err, model.ErrNotFound) || !e.row(id).found {
				t.Errorf("cancel away from home: %v", err)
			}
		}
		if err := e.svc.StopRecording(e.ctx, nil, session(pPrimary), open); err != nil || e.row(open).found {
			t.Errorf("cancel of an open recording away from home: %v", err)
		}
		// The source no longer carries the switch: what remembers it stays hidden away from home.
		e.live.setChannel(chHome, live.RecordingChannel{Name: "Daheim", Number: 3, Enabled: true})
		check("away, no source with the switch today", []string{today}, []string{kept})
		e.live.setAway(false)
		check("at home again", []string{remembered, today, both}, []string{gone, kept})

		// No source with the switch and no recording that remembers it: the place is not asked.
		e.exec(`DELETE FROM recordings WHERE home_only = 1`)
		e.live.setAway(true)
		asked := e.live.askedCount()
		check("nothing to hide", []string{today}, []string{kept})
		if _, err := e.svc.Recording(e.ctx, nil, session(pGuest), today); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("another account: %v", err)
		}
		if n := e.live.askedCount() - asked; n != 0 {
			t.Errorf("the place was asked %d times although nothing depends on it", n)
		}
	})
}

// The lists: upcoming (planned and waiting, by the start of the window), running, and the library
// (every end state, the newest broadcast first), in pages with a cursor, with the count of the
// view, and never across accounts.
func TestRecordingsList(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		now := time.Now()
		add := func(n int, state string, from time.Duration, set map[string]any) string {
			return e.insert(n, state, now.Add(from), now.Add(from+time.Hour), set)
		}
		p2 := add(1, model.RecordingPlanned, 3*time.Hour, nil)
		p1 := add(2, model.RecordingPlanned, 2*time.Hour, nil)
		w := add(3, model.RecordingWaiting, -10*time.Minute, map[string]any{"channel_id": chTwo})
		tieA := add(4, model.RecordingPlanned, 5*time.Hour, nil)
		tieB := add(5, model.RecordingPlanned, 5*time.Hour, map[string]any{"channel_id": chTwo})
		for id, key := range map[*string]string{&tieA: "ZZZZZZZZZZZZZZZZZZZZZZZZZZ", &tieB: "00000000000000000000000000"} {
			e.exec(`UPDATE recordings SET public_id = ? WHERE public_id = ?`, key, *id)
			*id = key
		}
		r1 := add(6, model.RecordingRunning, -30*time.Minute, nil)
		r2 := add(7, model.RecordingRunning, -20*time.Minute, map[string]any{"channel_id": chHome})
		c := add(8, model.RecordingCompleted, -24*time.Hour, nil)
		i := add(9, model.RecordingIncomplete, -48*time.Hour, map[string]any{"reason": "gap"})
		f := add(10, model.RecordingFailed, -72*time.Hour, map[string]any{"reason": "missed"})
		x := add(11, model.RecordingCancelled, -96*time.Hour, map[string]any{"reason": "stopped_by_user"})
		add(12, model.RecordingCancelled, -5*time.Hour, map[string]any{"reason": "stopped_by_user", "cancelled_marker": 1})
		add(13, model.RecordingCompleted, -6*time.Hour, map[string]any{"deleting": 1})
		guestPlanned := add(14, model.RecordingPlanned, time.Hour, map[string]any{"account_id": 2, "profile_id": pGuest})
		guestEnded := add(15, model.RecordingCompleted, -time.Hour, map[string]any{"account_id": 2, "profile_id": pGuest})

		for view, want := range map[string][]string{
			// A tie of the window is broken by the public id, never by the row (section 13): tieB
			// has the lower public id and comes first, on the edge of a page.
			model.RecordingsUpcoming: {w, p1, p2, tieB, tieA},
			model.RecordingsRunning:  {r1, r2},
			model.RecordingsLibrary:  {c, i, f, x},
		} {
			for _, profile := range []int64{pPrimary, pSecond} {
				if listed, total := e.ids(profile, view); !slices.Equal(listed, want) || total != len(want) {
					t.Errorf("%s for profile %d: %v of %d, want %v", view, profile, listed, total, want)
				}
			}
			// In pages of two, each page with the count of the whole view.
			var paged []string
			cursor := ""
			for range len(want) {
				page, err := e.svc.Recordings(e.ctx, nil, session(pPrimary), view, cursor, 2)
				if err != nil || page.Total != len(want) || len(page.Items) > 2 {
					t.Fatalf("%s page after %q: %+v, %v", view, cursor, page, err)
				}
				for _, r := range page.Items {
					paged = append(paged, r.ID)
				}
				// The cursor names the sort key and the public id of the last entry, no row number.
				if page.NextCursor != "" {
					raw, err := base64.RawURLEncoding.DecodeString(page.NextCursor)
					parts := strings.Split(string(raw), ":")
					if err != nil || len(parts) != 3 || parts[0] != view || parts[2] != page.Items[len(page.Items)-1].ID {
						t.Errorf("%s: cursor %q (%v), want view, key and the public id of the last entry", view, raw, err)
					}
				}
				if cursor = page.NextCursor; cursor == "" {
					break
				}
			}
			if !slices.Equal(paged, want) {
				t.Errorf("%s in pages: %v, want %v", view, paged, want)
			}
		}
		if listed, total := e.ids(pGuest, model.RecordingsUpcoming); !slices.Equal(listed, []string{guestPlanned}) || total != 1 {
			t.Errorf("upcoming of the other account: %v of %d", listed, total)
		}
		if listed, total := e.ids(pGuest, model.RecordingsLibrary); !slices.Equal(listed, []string{guestEnded}) || total != 1 {
			t.Errorf("library of the other account: %v of %d", listed, total)
		}
		if listed, total := e.ids(pGuest, model.RecordingsRunning); len(listed) != 0 || total != 0 {
			t.Errorf("running of the other account: %v of %d", listed, total)
		}
		for _, id := range []string{p1, r1, c} {
			if _, err := e.svc.Recording(e.ctx, nil, session(pGuest), id); !errors.Is(err, model.ErrNotFound) {
				t.Errorf("a recording of another account: %v", err)
			}
		}

		// The inputs of the list.
		_, err := e.svc.Recordings(e.ctx, nil, session(pPrimary), "all", "", 0)
		wantValidation(t, "an unknown view", err, "view", "invalid_value")
		_, err = e.svc.Recordings(e.ctx, nil, session(pPrimary), model.RecordingsUpcoming, "%%%", 0)
		wantValidation(t, "a cursor that is none", err, "cursor", "invalid_value")
		page, err := e.svc.Recordings(e.ctx, nil, session(pPrimary), model.RecordingsLibrary, "", 1)
		if err != nil || page.NextCursor == "" {
			t.Fatalf("first page of the library: %+v, %v", page, err)
		}
		_, err = e.svc.Recordings(e.ctx, nil, session(pPrimary), model.RecordingsUpcoming, page.NextCursor, 0)
		wantValidation(t, "the cursor of another view", err, "cursor", "invalid_value")
		// The cursor of one account opens nothing of another: it only names a place in the order.
		other, err := e.svc.Recordings(e.ctx, nil, session(pGuest), model.RecordingsLibrary, page.NextCursor, 0)
		if err != nil || len(other.Items) != 0 || other.Total != 1 {
			t.Errorf("the cursor of another account: %+v, %v", other, err)
		}

		// The size of a page: 50 by default, at most 100.
		for n := range 120 {
			add(100+n, model.RecordingPlanned, 10*time.Hour, map[string]any{"account_id": 2, "profile_id": pGuest})
		}
		for limit, want := range map[int]int{0: 50, -3: 50, 7: 7, 100: 100, 1000: 100} {
			page, err := e.svc.Recordings(e.ctx, nil, session(pGuest), model.RecordingsUpcoming, "", limit)
			if err != nil || len(page.Items) != want || page.Total != 121 || page.NextCursor == "" {
				t.Errorf("limit %d: %d entries of %d, cursor %q, %v; want %d", limit, len(page.Items), page.Total, page.NextCursor, err, want)
			}
		}
	})
}

// The mark of the guide: the programmes that are planned, wait or run, with the id and the state of
// their recording; nothing that has ended and no instant recording without a programme.
func TestRecordingMarks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		now := time.Now()
		planned := e.insert(1, model.RecordingPlanned, now.Add(time.Hour), now.Add(2*time.Hour), nil)
		waiting := e.insert(2, model.RecordingWaiting, now.Add(-time.Minute), now.Add(time.Hour), map[string]any{"channel_id": chTwo})
		running := e.insert(3, model.RecordingRunning, now.Add(-2*time.Minute), now.Add(time.Hour), map[string]any{"channel_id": chHome})
		e.insert(4, model.RecordingCompleted, now.Add(-3*time.Hour), now.Add(-2*time.Hour), nil)
		e.insert(5, model.RecordingWaiting, now.Add(-time.Minute), now.Add(time.Hour), map[string]any{"kind": "instant",
			"programme_start": nil, "programme_end": nil, "title": nil})
		e.insert(6, model.RecordingPlanned, now.Add(time.Hour), now.Add(2*time.Hour), map[string]any{"account_id": 2, "profile_id": pGuest})
		marks, err := e.svc.Marks(e.ctx, nil, session(pSecond))
		if err != nil || len(marks) != 3 {
			t.Fatalf("marks %+v, %v; want 3", marks, err)
		}
		got := map[string]model.RecordingMark{}
		for _, m := range marks {
			got[m.ID] = m
		}
		for id, want := range map[string]struct {
			channel int64
			state   string
		}{planned: {chOne, "planned"}, waiting: {chTwo, "waiting"}, running: {chHome, "recording"}} {
			m, ok := got[id]
			if !ok || m.ChannelID != want.channel || m.State != want.state ||
				m.ProgrammeStart.UnixMilli() != int64(e.count(`SELECT programme_start FROM recordings WHERE public_id = ?`, id)) {
				t.Errorf("mark of %s: %+v", id, m)
			}
		}
	})
}
