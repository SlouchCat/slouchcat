package reminder

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/notify"
)

// remNow is the clock of the tests: the evening before the change to summer time in Europe
// (2027-03-28 01:00 UTC).
var remNow = time.Date(2027, 3, 27, 22, 0, 0, 0, time.UTC)

// AK-L-114 (time part): a reminder is queued for start − lead to the millisecond, for every lead
// time of 03 DR-08 (also across the change to summer time, where the clock of Zurich skips an
// hour but the moment does not), it does not fire a second early, and at its moment it reaches the
// bell once and is sent.
func TestRemFiresAtItsMoment(t *testing.T) {
	t.Parallel()
	for _, lead := range []int{0, 5, 15, 30} {
		t.Run(time.Duration(lead*int(time.Minute)).String(), func(t *testing.T) {
			t.Parallel()
			h := newRemHarness(t, remNow)
			start := time.Date(2027, 3, 28, 1, 10, 0, 0, time.UTC) // 03:10 in Zurich, 02:10 the minute before the change
			h.add(h.epgA, remProg{Start: start, Stop: start.Add(time.Hour), Title: "Nachtfilm"})
			r := h.create(h.adult, ref(h.a, start, "Nachtfilm"), lead)
			want := start.Add(-time.Duration(lead) * time.Minute)
			if !r.RemindAt.Equal(want) || r.State != statePlanned || r.MatchState != MatchExact {
				t.Fatalf("reminder %+v, want moment %v", r, want)
			}
			if got := h.pending(); len(got) != 1 || !got[0].Equal(want) {
				t.Fatalf("queued %v, want one at %v", got, want)
			}
			h.now = want.Add(-time.Second)
			if n := h.runJobs(); n != 0 {
				t.Fatalf("%d runs a second before the moment", n)
			}
			h.now = want
			if n := h.runJobs(); n != 1 {
				t.Fatalf("%d runs at the moment", n)
			}
			if state, _, _, _ := h.row(r.ID); state != stateSent {
				t.Errorf("state = %s", state)
			}
			if got := h.bell(h.adult.Profile); !slices.Equal(got, []string{notify.KindLiveReminder}) {
				t.Errorf("bell = %v", got)
			}
			if len(h.sent.reminders) != 1 || h.sent.reminders[0].StartedMinutes != 0 || h.sent.reminders[0].LeadMinutes != lead {
				t.Errorf("notices = %+v", h.sent.reminders)
			}
		})
	}
}

// A mapping with a shift (+60 minutes): the reminder stores the start the guide shows, so its
// moment follows the shift and LiveProgramme.reminderId finds it (P7).
func TestRemShiftedMapping(t *testing.T) {
	t.Parallel()
	h := newRemHarness(t, remNow)
	source := remNow.Add(2 * time.Hour)
	h.add(h.epgB, remProg{Start: source, Stop: source.Add(time.Hour), Title: "Verschoben gezeigt"})
	shown := source.Add(time.Hour)
	if _, _, err := h.s.CreateReminder(h.ctx, h.adult, ref(h.b, source, "Verschoben gezeigt"), 5); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("ref of the time of the source: %v, want not found", err)
	}
	r := h.create(h.adult, ref(h.b, shown, "Verschoben gezeigt"), 5)
	if !r.Programme.Start.Equal(shown) || !r.RemindAt.Equal(shown.Add(-5*time.Minute)) || r.Programme.Ref != ref(h.b, shown, "Verschoben gezeigt") {
		t.Fatalf("reminder %+v", r)
	}
	p, err := h.guide.Programme(h.ctx, h.adult, r.Programme.Ref)
	if err != nil || p.ReminderID != r.ID {
		t.Errorf("programme reminderId = %q (%v), want %s", p.ReminderID, err, r.ID)
	}
}

// C3 of the review of stage 2 (AK-L-114, a shifted mapping): the shift of a mapping changes from
// +60 to +90 minutes; the reconcile run that the change of the mapping queues (Imported, the hook
// of epg.Service.OnMappingChanged) moves the reminder to the start the guide shows now, with a new
// moment and «Sendung verschoben»; mode none afterwards drops it.
func TestRemFollowsAShiftChange(t *testing.T) {
	t.Parallel()
	h := newRemHarness(t, remNow)
	source := remNow.Add(2 * time.Hour)
	h.add(h.epgB, remProg{Start: source, Stop: source.Add(time.Hour), Title: "Verschoben gezeigt"})
	r := h.create(h.adult, ref(h.b, source.Add(time.Hour), "Verschoben gezeigt"), 5)
	remExec(t, h.db.Write, `UPDATE live_channel_epg SET shift_minutes = 90 WHERE channel_id = ?`, h.b)
	h.s.Imported(h.ctx, h.source)
	h.now = h.now.Add(3 * time.Second) // past the debounce of the reconcile job
	if n := h.runJobs(); n != 1 {
		t.Fatalf("%d runs of the reconcile job", n)
	}
	shown := source.Add(90 * time.Minute)
	if state, match, s, at := h.row(r.ID); state != statePlanned || match != MatchMovedAuto || !s.Equal(shown) || !at.Equal(shown.Add(-5*time.Minute)) {
		t.Fatalf("after the shift = %s %s %v %v", state, match, s, at)
	}
	if len(h.sent.moves) != 1 || !h.sent.moves[0].Start.Equal(shown) || !h.sent.moves[0].PreviousStart.Equal(source.Add(time.Hour)) {
		t.Errorf("moves = %+v", h.sent.moves)
	}
	h.now = shown.Add(-5 * time.Minute)
	h.runJobs()
	if len(h.sent.reminders) != 1 || h.sent.reminders[0].ReminderID != r.ID || !h.sent.reminders[0].Start.Equal(shown) {
		t.Errorf("sent = %+v", h.sent.reminders)
	}
}

// Create (09 10.1): idempotent for the open one, a past programme, a channel without programme
// data, an unknown ref, a profile without the right, an invalid lead time and the limit of 200.
func TestRemCreateRules(t *testing.T) {
	t.Parallel()
	h := newRemHarness(t, remNow)
	start := remNow.Add(time.Hour)
	h.add(h.epgA, remProg{Start: start, Stop: start.Add(time.Hour), Title: "Abendshow"})
	h.add(h.epgA, remProg{Start: remNow.Add(-time.Minute), Stop: start, Title: "Läuft schon"})
	r := h.create(h.adult, ref(h.a, start, "Abendshow"), 5)
	again, created, err := h.s.CreateReminder(h.ctx, h.adult, ref(h.a, start, "Abendshow"), 15)
	if err != nil || created || again.ID != r.ID {
		t.Errorf("again = %+v %v %v", again, created, err)
	}
	for name, tc := range map[string]struct {
		s    model.Session
		ref  string
		lead int
		want error
	}{
		"past":       {h.adult, ref(h.a, remNow.Add(-time.Minute), "Läuft schon"), 5, model.ErrLiveProgrammePast},
		"no epg":     {h.adult, ref(h.d, start, "Abendshow"), 5, model.ErrLiveNoEPG},
		"unknown":    {h.adult, ref(h.a, start, "Gibt es nicht"), 5, model.ErrNotFound},
		"garbage":    {h.adult, "x-y-z", 5, model.ErrNotFound},
		"no right":   {h.noRight, ref(h.a, start, "Abendshow"), 5, model.ErrNotFound},
		"no channel": {h.adult, ref(9999, start, "Abendshow"), 5, model.ErrNotFound},
	} {
		if _, _, err := h.s.CreateReminder(h.ctx, tc.s, tc.ref, tc.lead); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	var verr *model.ValidationError
	if _, _, err := h.s.CreateReminder(h.ctx, h.adult, ref(h.a, start, "Abendshow"), 60); !errors.As(err, &verr) {
		t.Errorf("lead 60: %v", err)
	}
	for i := range model.MaxLiveOpenReminders - 1 {
		at := remNow.Add(2*time.Hour + time.Duration(i)*time.Minute)
		remExec(t, h.db.Write, `INSERT INTO live_reminders (id, profile_id, account_id, remind_at, channel_id, prog_start_utc, prog_title,
			prog_title_norm, created_at, updated_at) VALUES (printf('01KAAAAAAAAAAAAAAAAAAA%04d', ?), 1, 1, ?, ?, ?, 'x', printf('x%d', ?), 1, 1)`,
			i, at.UnixMilli(), h.a, at.UnixMilli(), i)
	}
	h.add(h.epgA, remProg{Start: start.Add(time.Hour), Stop: start.Add(2 * time.Hour), Title: "Zuviel"})
	if _, _, err := h.s.CreateReminder(h.ctx, h.adult, ref(h.a, start.Add(time.Hour), "Zuviel"), 5); !errors.As(err, &verr) ||
		verr.Fields[0].Field != "programmeRef" || verr.Fields[0].Code != "limit" {
		t.Errorf("201st: %v", err)
	}
	if _, _, err := h.s.CreateReminder(h.ctx, h.other, ref(h.a, start.Add(time.Hour), "Zuviel"), 5); err != nil {
		t.Errorf("another profile has its own limit: %v", err)
	}
}

// AK-L-266 part: a reminder of another profile is the same 404 as an unknown one for list,
// update and delete; without the right everything is 404; a reminder on a channel switched off
// leaves the list and is 404 (09 10.5).
func TestRemPrivateToTheProfile(t *testing.T) {
	t.Parallel()
	h := newRemHarness(t, remNow)
	start := remNow.Add(time.Hour)
	h.add(h.epgA, remProg{Start: start, Stop: start.Add(time.Hour), Title: "Privat"})
	r := h.create(h.adult, ref(h.a, start, "Privat"), 5)
	if page, err := h.s.Reminders(h.ctx, h.other, 0, 50); err != nil || page.Total != 0 || len(page.Items) != 0 {
		t.Errorf("other's list = %+v %v", page, err)
	}
	for _, id := range []string{r.ID, "01KZZZZZZZZZZZZZZZZZZZZZZZ"} {
		if _, err := h.s.UpdateReminder(h.ctx, h.other, id, 15); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("update %s by another profile: %v", id, err)
		}
		if err := h.s.DeleteReminder(h.ctx, h.other, id); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("delete %s by another profile: %v", id, err)
		}
	}
	if _, err := h.s.Reminders(h.ctx, h.noRight, 0, 50); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("list without the right: %v", err)
	}
	page, err := h.s.Reminders(h.ctx, h.adult, 0, 50)
	if err != nil || page.Total != 1 || page.Items[0].ID != r.ID || page.Items[0].Channel.ID != h.a || page.Items[0].Programme.Title != "Privat" {
		t.Fatalf("own list = %+v %v", page, err)
	}
	remExec(t, h.db.Write, `UPDATE live_channels SET enabled = 0, disabled_at = 1 WHERE id = ?`, h.a)
	if page, err := h.s.Reminders(h.ctx, h.adult, 0, 50); err != nil || page.Total != 0 {
		t.Errorf("list with the channel off = %+v %v", page, err)
	}
	if _, err := h.s.UpdateReminder(h.ctx, h.adult, r.ID, 15); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("update with the channel off: %v", err)
	}
	remExec(t, h.db.Write, `UPDATE live_channels SET enabled = 1, disabled_at = NULL WHERE id = ?`, h.a)
	if err := h.s.DeleteReminder(h.ctx, h.adult, r.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.s.DeleteReminder(h.ctx, h.adult, r.ID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("delete twice: %v", err)
	}
	h.now = r.RemindAt
	h.runJobs()
	if len(h.sent.reminders) != 0 {
		t.Errorf("a deleted reminder was sent: %+v", h.sent.reminders)
	}
}

// A new lead time queues a new job; the old one finds another moment and does nothing (09 10.5).
// A reminder that is sent or whose programme began can no longer be changed.
func TestRemNewLeadTime(t *testing.T) {
	t.Parallel()
	h := newRemHarness(t, remNow)
	start := remNow.Add(time.Hour)
	h.add(h.epgA, remProg{Start: start, Stop: start.Add(time.Hour), Title: "Spaeter"})
	r := h.create(h.adult, ref(h.a, start, "Spaeter"), 5)
	u, err := h.s.UpdateReminder(h.ctx, h.adult, r.ID, 30)
	if err != nil || u.LeadMinutes != 30 || !u.RemindAt.Equal(start.Add(-30*time.Minute)) {
		t.Fatalf("update = %+v %v", u, err)
	}
	if got := h.pending(); len(got) != 2 {
		t.Fatalf("queued %v", got)
	}
	h.now = start.Add(-30 * time.Minute)
	h.runJobs()
	h.now = start.Add(-5 * time.Minute)
	h.runJobs()
	if len(h.sent.reminders) != 1 || h.sent.reminders[0].LeadMinutes != 30 {
		t.Errorf("notices = %+v", h.sent.reminders)
	}
	if _, err := h.s.UpdateReminder(h.ctx, h.adult, r.ID, 15); !errors.Is(err, model.ErrLiveProgrammePast) {
		t.Errorf("update after sending: %v", err)
	}
}

// AK-L-114: channel switched off, channel deleted, the right of the profile or the account taken
// away: no message, nothing in the bell, the row stays planned (09 10.5).
func TestRemSilentWithoutChannelOrRight(t *testing.T) {
	t.Parallel()
	cases := map[string]func(h *remHarness){
		"channel off": func(h *remHarness) {
			remExec(h.t, h.db.Write, `UPDATE live_channels SET enabled = 0, disabled_at = 1 WHERE id = ?`, h.a)
		},
		"channel deleted": func(h *remHarness) {
			remExec(h.t, h.db.Write, `UPDATE live_channels SET enabled = 0, disabled_at = 1, number = NULL, deleted_at = 1 WHERE id = ?`, h.a)
		},
		"channel missing": func(h *remHarness) {
			remExec(h.t, h.db.Write, `UPDATE live_channels SET missing_since = 1 WHERE id = ?`, h.a)
		},
		"profile right": func(h *remHarness) { remExec(h.t, h.db.Write, `UPDATE profiles SET can_live_tv = 0 WHERE id = 1`) },
		"account right": func(h *remHarness) { remExec(h.t, h.db.Write, `UPDATE accounts SET can_live_tv = 0 WHERE id = 1`) },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newRemHarness(t, remNow)
			start := remNow.Add(time.Hour)
			h.add(h.epgA, remProg{Start: start, Stop: start.Add(time.Hour), Title: "Weg"})
			r := h.create(h.adult, ref(h.a, start, "Weg"), 5)
			change(h)
			h.now = r.RemindAt
			if n := h.runJobs(); n != 1 {
				t.Fatalf("%d runs", n)
			}
			if state, _, _, _ := h.row(r.ID); state != statePlanned || len(h.sent.reminders) != 0 {
				t.Errorf("state %s, notices %+v", state, h.sent.reminders)
			}
			var n int
			if err := h.db.Read.QueryRow(`SELECT count(*) FROM notifications`).Scan(&n); err != nil || n != 0 {
				t.Errorf("%d bell entries", n)
			}
		})
	}
}

// The server was off (09 10.5): a reminder up to 10 minutes after the start still goes out and
// says how long the programme has been running; later it is missed without a message.
func TestRemLateReminders(t *testing.T) {
	t.Parallel()
	h := newRemHarness(t, remNow)
	start := remNow.Add(time.Hour)
	h.add(h.epgA, remProg{Start: start, Stop: start.Add(time.Hour), Title: "Spaet"})
	h.add(h.epgB, remProg{Start: start, Stop: start.Add(time.Hour), Title: "Zu spaet"})
	late := h.create(h.adult, ref(h.a, start, "Spaet"), 5)
	missed := h.create(h.adult, ref(h.b, start.Add(time.Hour), "Zu spaet"), 5)
	h.now = start.Add(4*time.Minute + 30*time.Second)
	h.runJobs()
	if len(h.sent.reminders) != 1 || h.sent.reminders[0].ReminderID != late.ID || h.sent.reminders[0].StartedMinutes != 4 {
		t.Fatalf("notices = %+v", h.sent.reminders)
	}
	h.now = start.Add(time.Hour + 11*time.Minute)
	h.runJobs()
	if state, _, _, _ := h.row(missed.ID); state != stateMissed || len(h.sent.reminders) != 1 {
		t.Errorf("state %s, notices %+v", state, h.sent.reminders)
	}
}

// 09 6.3 after an import (AK-L-114 «folgt verschobener Sendung», AK-L-117): a programme that moved
// takes its reminder along (new moment, new job, «Sendung verschoben» in the bell, the old job does
// nothing); one that vanished drops its reminder with a note in the bell and sends nothing; one
// that is no longer unique keeps its time and goes out «laut früherem Programm»; a channel whose
// mapping went drops its reminders; a channel switched off keeps them.
func TestRemReconcile(t *testing.T) {
	t.Parallel()
	h := newRemHarness(t, remNow)
	start := remNow.Add(3 * time.Hour)
	h.add(h.epgA, remProg{Start: start, Stop: start.Add(time.Hour), Title: "Wandert", ExtID: "EP0001"})
	h.add(h.epgA, remProg{Start: start.Add(time.Hour), Stop: start.Add(2 * time.Hour), Title: "Verschwindet"})
	h.add(h.epgA, remProg{Start: start.Add(2 * time.Hour), Stop: start.Add(3 * time.Hour), Title: "Doppelt"})
	h.add(h.epgB, remProg{Start: start, Stop: start.Add(time.Hour), Title: "Ohne Zuordnung"}) // shown at start + 1 h
	moved := h.create(h.adult, ref(h.a, start, "Wandert"), 5)
	gone := h.create(h.adult, ref(h.a, start.Add(time.Hour), "Verschwindet"), 5)
	twice := h.create(h.adult, ref(h.a, start.Add(2*time.Hour), "Doppelt"), 15)
	unmapped := h.create(h.other, ref(h.b, start.Add(time.Hour), "Ohne Zuordnung"), 5)

	h.clear(h.epgA)
	h.add(h.epgA, remProg{Start: start.Add(20 * time.Minute), Stop: start.Add(80 * time.Minute), Title: "Wandert (neu)", ExtID: "EP0001"})
	h.add(h.epgA, remProg{Start: start.Add(2*time.Hour + 10*time.Minute), Stop: start.Add(3 * time.Hour), Title: "Doppelt"})
	h.add(h.epgA, remProg{Start: start.Add(5 * time.Hour), Stop: start.Add(6 * time.Hour), Title: "Doppelt"})
	remExec(t, h.db.Write, `DELETE FROM live_channel_epg WHERE channel_id = ?`, h.b)
	h.s.Imported(h.ctx, h.source)
	h.now = h.now.Add(3 * time.Second) // past the debounce of the reconcile job
	if n := h.runJobs(); n != 1 {
		t.Fatalf("%d runs of the reconcile job", n)
	}

	newStart := start.Add(20 * time.Minute)
	if state, match, s, at := h.row(moved.ID); state != statePlanned || match != MatchMovedAuto || !s.Equal(newStart) || !at.Equal(newStart.Add(-5*time.Minute)) {
		t.Errorf("moved = %s %s %v %v", state, match, s, at)
	}
	if state, match, _, _ := h.row(gone.ID); state != stateDropped || match != MatchMissing {
		t.Errorf("gone = %s %s", state, match)
	}
	if state, match, s, _ := h.row(twice.ID); state != statePlanned || match != MatchAmbiguous || !s.Equal(start.Add(2*time.Hour)) {
		t.Errorf("twice = %s %s %v", state, match, s)
	}
	if state, match, _, _ := h.row(unmapped.ID); state != stateDropped || match != MatchMissing {
		t.Errorf("unmapped = %s %s", state, match)
	}
	if len(h.sent.moves) != 1 || h.sent.moves[0].ReminderID != moved.ID || !h.sent.moves[0].PreviousStart.Equal(start) ||
		!h.sent.moves[0].Start.Equal(newStart) || h.sent.moves[0].Title != "Wandert (neu)" {
		t.Errorf("moves = %+v", h.sent.moves)
	}
	if len(h.sent.drops) != 2 {
		t.Errorf("drops = %+v", h.sent.drops)
	}
	if got := h.bell(h.adult.Profile); !slices.Contains(got, notify.KindLiveScheduleMoved) || !slices.Contains(got, notify.KindLiveReminderDropped) {
		t.Errorf("bell = %v", got)
	}

	// The old moment of the moved reminder sends nothing, the new one does; the dropped ones never.
	h.now = start.Add(-5 * time.Minute)
	h.runJobs()
	if len(h.sent.reminders) != 0 {
		t.Errorf("sent at the old moment: %+v", h.sent.reminders)
	}
	h.now = newStart.Add(-5 * time.Minute)
	h.runJobs()
	h.now = start.Add(2*time.Hour - 15*time.Minute)
	h.runJobs()
	var ids []string
	for _, n := range h.sent.reminders {
		ids = append(ids, n.ReminderID)
		if n.ReminderID == twice.ID && !n.Earlier {
			t.Errorf("ambiguous without «laut früherem Programm»: %+v", n)
		}
	}
	if !slices.Contains(ids, moved.ID) || !slices.Contains(ids, twice.ID) || len(ids) != 2 {
		t.Errorf("sent %v", ids)
	}
}

// A channel switched off before the reconcile run keeps its reminders untouched; a second run with
// nothing changed changes nothing and tells nobody.
func TestRemReconcileLeavesAlone(t *testing.T) {
	t.Parallel()
	h := newRemHarness(t, remNow)
	start := remNow.Add(3 * time.Hour)
	h.add(h.epgA, remProg{Start: start, Stop: start.Add(time.Hour), Title: "Bleibt"})
	h.add(h.epgB, remProg{Start: start, Stop: start.Add(time.Hour), Title: "Aus"})
	stays := h.create(h.adult, ref(h.a, start, "Bleibt"), 5)
	off := h.create(h.adult, ref(h.b, start.Add(time.Hour), "Aus"), 5)
	remExec(t, h.db.Write, `UPDATE live_channels SET enabled = 0, disabled_at = 1 WHERE id = ?`, h.b)
	h.clear(h.epgB)
	for range 2 {
		h.s.Imported(h.ctx, h.source)
		h.now = h.now.Add(3 * time.Second)
		h.runJobs()
	}
	if state, match, _, _ := h.row(stays.ID); state != statePlanned || match != MatchExact {
		t.Errorf("stays = %s %s", state, match)
	}
	if state, match, _, _ := h.row(off.ID); state != statePlanned || match != MatchExact {
		t.Errorf("off = %s %s", state, match)
	}
	if len(h.sent.moves)+len(h.sent.drops) != 0 {
		t.Errorf("messages %+v %+v", h.sent.moves, h.sent.drops)
	}
}

// The cleanup (09 10.5, 11): every reminder 7 days after the end of its programme, open or not.
func TestRemPrune(t *testing.T) {
	t.Parallel()
	h := newRemHarness(t, remNow)
	start := remNow.Add(time.Hour)
	h.add(h.epgA, remProg{Start: start, Stop: start.Add(time.Hour), Title: "Alt"})
	h.add(h.epgA, remProg{Start: start.Add(9 * 24 * time.Hour), Stop: start.Add(9*24*time.Hour + time.Hour), Title: "Neu"})
	old := h.create(h.adult, ref(h.a, start, "Alt"), 5)
	h.create(h.adult, ref(h.a, start.Add(9*24*time.Hour), "Neu"), 5)
	h.now = start.Add(time.Hour + 7*24*time.Hour - time.Minute)
	if n, err := h.s.Prune(h.ctx); err != nil || n != 0 {
		t.Fatalf("before 7 days: %d %v", n, err)
	}
	h.now = h.now.Add(2 * time.Minute)
	if n, err := h.s.Prune(h.ctx); err != nil || n != 1 {
		t.Fatalf("after 7 days: %d %v", n, err)
	}
	var n int
	if err := h.db.Read.QueryRow(`SELECT count(*) FROM live_reminders WHERE id = ?`, old.ID).Scan(&n); err != nil || n != 0 {
		t.Errorf("old reminder stays: %d %v", n, err)
	}
}

// C6 of the review of stage 2: the limit of 200 open reminders holds when requests come at once;
// the count and the insert are one statement.
func TestRemLimitHoldsUnderConcurrency(t *testing.T) {
	t.Parallel()
	h := newRemHarness(t, remNow)
	base := remNow.Add(4 * time.Hour)
	for i := range model.MaxLiveOpenReminders - 5 {
		at := base.Add(time.Duration(i) * time.Minute)
		remExec(t, h.db.Write, `INSERT INTO live_reminders (id, profile_id, account_id, remind_at, channel_id, prog_start_utc, prog_title,
			prog_title_norm, created_at, updated_at) VALUES (printf('01KAAAAAAAAAAAAAAAAAAA%04d', ?), 1, 1, ?, ?, ?, 'x', printf('x%d', ?), 1, 1)`,
			i, at.UnixMilli(), h.a, at.UnixMilli(), i)
	}
	const n = 20
	for i := range n {
		s := remNow.Add(time.Hour + time.Duration(i)*time.Minute)
		h.add(h.epgA, remProg{Start: s, Stop: s.Add(time.Minute), Title: fmt.Sprintf("Gleichzeitig %d", i)})
	}
	var wg sync.WaitGroup
	var ok, limited atomic.Int32
	for i := range n {
		wg.Go(func() {
			s := remNow.Add(time.Hour + time.Duration(i)*time.Minute)
			_, _, err := h.s.CreateReminder(h.ctx, h.adult, ref(h.a, s, fmt.Sprintf("Gleichzeitig %d", i)), 5)
			var verr *model.ValidationError
			switch {
			case err == nil:
				ok.Add(1)
			case errors.As(err, &verr):
				limited.Add(1)
			default:
				t.Error(err)
			}
		})
	}
	wg.Wait()
	var open int
	if err := h.db.Read.QueryRowContext(h.ctx, `SELECT count(*) FROM live_reminders WHERE profile_id = 1 AND state = 'planned'`).Scan(&open); err != nil {
		t.Fatal(err)
	}
	if open != model.MaxLiveOpenReminders || ok.Load() != 5 || limited.Load() != n-5 {
		t.Errorf("open %d, created %d, refused %d", open, ok.Load(), limited.Load())
	}
}

// C7 of the review of stage 2: when the job of a new reminder cannot be queued, the reminder goes
// again (no row without a job), and a new lead time whose job cannot be queued keeps the old one.
func TestRemNoRowWithoutJob(t *testing.T) {
	t.Parallel()
	h := newRemHarness(t, remNow)
	start := remNow.Add(time.Hour)
	h.add(h.epgA, remProg{Start: start, Stop: start.Add(time.Hour), Title: "Ohne Auftrag"})
	h.add(h.epgA, remProg{Start: start.Add(time.Hour), Stop: start.Add(2 * time.Hour), Title: "Mit Auftrag"})
	kept := h.create(h.adult, ref(h.a, start.Add(time.Hour), "Mit Auftrag"), 5)
	h.s.queue = nil // queueing fails from now on
	if _, _, err := h.s.CreateReminder(h.ctx, h.adult, ref(h.a, start, "Ohne Auftrag"), 5); err == nil {
		t.Fatal("created without a job")
	}
	var rows int
	if err := h.db.Read.QueryRowContext(h.ctx, `SELECT count(*) FROM live_reminders WHERE prog_title = 'Ohne Auftrag'`).Scan(&rows); err != nil || rows != 0 {
		t.Errorf("%d rows without a job, %v", rows, err)
	}
	if _, err := h.s.UpdateReminder(h.ctx, h.adult, kept.ID, 30); err == nil {
		t.Fatal("a new lead time without a job")
	}
	if _, _, _, at := h.row(kept.ID); !at.Equal(kept.RemindAt) {
		t.Errorf("moment %v, want the old %v", at, kept.RemindAt)
	}
}

// S6 of the review of stage 2: the reconcile run leaves the reminders of a profile or an account
// without the right «Live-TV» alone: nothing is moved, dropped or told.
func TestRemReconcileNeedsTheRight(t *testing.T) {
	t.Parallel()
	for name, revoke := range map[string]string{
		"profile": `UPDATE profiles SET can_live_tv = 0 WHERE id = 1`,
		"account": `UPDATE accounts SET can_live_tv = 0 WHERE id = 1`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newRemHarness(t, remNow)
			start := remNow.Add(3 * time.Hour)
			h.add(h.epgA, remProg{Start: start, Stop: start.Add(time.Hour), Title: "Wandert", ExtID: "EP0001"})
			h.add(h.epgA, remProg{Start: start.Add(time.Hour), Stop: start.Add(2 * time.Hour), Title: "Verschwindet"})
			moved := h.create(h.adult, ref(h.a, start, "Wandert"), 5)
			gone := h.create(h.adult, ref(h.a, start.Add(time.Hour), "Verschwindet"), 5)
			h.clear(h.epgA)
			h.add(h.epgA, remProg{Start: start.Add(20 * time.Minute), Stop: start.Add(80 * time.Minute), Title: "Wandert", ExtID: "EP0001"})
			remExec(t, h.db.Write, revoke)
			h.s.Imported(h.ctx, h.source)
			h.now = h.now.Add(3 * time.Second)
			h.runJobs()
			for _, r := range []model.LiveReminder{moved, gone} {
				if state, match, s, _ := h.row(r.ID); state != statePlanned || match != MatchExact || !s.Equal(r.Programme.Start) {
					t.Errorf("%s = %s %s %v", r.Programme.Title, state, match, s)
				}
			}
			if len(h.sent.moves) != 0 || len(h.sent.drops) != 0 {
				t.Errorf("told %d moves, %d drops", len(h.sent.moves), len(h.sent.drops))
			}
		})
	}
}
