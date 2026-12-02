package dvr_test

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/dvr/dvrtest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The appointments of the rules (stage 6, P4): AK-L-133, -134, -363, the part of -330 «zwei gleiche
// Serienregeln planen jede Folge einmal», the server part of -196, the rule part of -115, M-5 and M-6
// of the review of the plan, interpretations Z-1 to Z-6, Z-15 to Z-17 and Z-24 of the plan of stage 6.

// AK-L-133, part of -330: an episode with a reliable mark (level A) is planned once, at its earliest
// airing; a second run writes nothing new (idempotent, RD-09); a second equal series of the profile
// (all channels) plans none of them again: each episode once per profile (09 7.1, 11 2.4, review M-4),
// nor a programme the profile records alone; an episode in the memory of the rule gets no
// appointment, and its scheduled one goes.
func TestDvrExpandSeriesEpisodes(t *testing.T) {
	r := newDvxRig(t, nil)
	r.series.Set(
		dvxAiring(1, at(1, 20, 15), 45, ns(0, 0)),
		dvxAiring(1, at(2, 20, 15), 45, ns(0, 1)),
		dvxAiring(1, at(3, 20, 15), 45, ns(0, 0)), // a rerun of episode 1, not marked as one
		dvxAiring(1, at(4, 20, 15), 45, ns(0, 2)),
	)
	id := r.rule(dvxRule{})
	r.expand(id)
	first := r.rows(id)
	if want := []time.Time{at(1, 20, 15), at(2, 20, 15), at(4, 20, 15)}; !slices.Equal(starts(first), want) {
		t.Fatalf("appointments %v, want %v", starts(first), want)
	}
	if first[0].key != "ns:1:0.0." || first[0].state != dvr.StateScheduled {
		t.Fatalf("first appointment %+v", first[0])
	}
	r.expand(id)
	if again := r.rows(id); !slices.Equal(again, first) {
		t.Fatalf("second run %+v, want %+v", again, first)
	}
	p := r.plan(id)
	if !p.EpisodesDetectable || len(p.Upcoming) != 3 || reasons(p)[dvr.SkipAlreadyScheduled] != 1 {
		t.Fatalf("plan %+v", p)
	}

	all := r.rule(dvxRule{id: "01KB0000000000000000RULE02", all: true})
	r.series.Add(dvxAiring(1, at(6, 20, 15), 45), dvxAiring(1, at(7, 20, 15), 45))
	r.exec(`INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited, channel_id, channel_name, core_start, core_end,
		pre_minutes, post_minutes, title, prog_start_utc, prog_title, prog_title_norm, state, created_at, updated_at)
		VALUES ('01KB0000000000000000SINGL1', 'single', 1, 1, 0, 1, 'Fiktiv Eins', ?, ?, 2, 10, ?, ?, ?, ?, 'scheduled', 1, 1)`,
		at(6, 20, 15).UnixMilli(), at(6, 21, 0).UnixMilli(), dvxTitle, at(6, 20, 15).UnixMilli(), dvxTitle, dvxTitleNorm)
	r.expand(all)
	if got := starts(r.rows(all)); !slices.Equal(got, []time.Time{at(7, 20, 15)}) {
		t.Fatalf("second series of the profile %v, want only the new programme of day 7", got)
	}
	if p := r.plan(all); reasons(p)[dvr.SkipAlreadyScheduled] != 5 {
		t.Fatalf("second series skips %v", reasons(p))
	}

	r.exec(`INSERT INTO live_rule_episodes (rule_id, epg_source_id, system, value, recorded_at) VALUES (?, 1, 'xmltv_ns', '0.2.', 1)`, id)
	r.expand(id)
	if got := starts(r.rows(id)); !slices.Equal(got, []time.Time{at(1, 20, 15), at(2, 20, 15)}) {
		t.Fatalf("with episode 3 in the memory %v", got)
	}
	if reasons(r.plan(id))[dvr.SkipAlreadyRecorded] != 1 {
		t.Fatal("episode 3 not skipped as recorded")
	}
}

// AK-L-133, E-28-52 (a): without a reliable mark every airing that fits is planned and the plan says
// «Folgen nicht erkennbar»; level C counts only with the switch of the rule.
func TestDvrExpandEpisodesNotDetectable(t *testing.T) {
	onscreen := func(a *dvr.SeriesAiring) { a.Onscreen = "Folge 7" }
	for _, c := range []struct {
		name       string
		withSwitch bool
		want       int
	}{{"without the switch", false, 3}, {"with the switch", true, 1}} {
		t.Run(c.name, func(t *testing.T) {
			r := newDvxRig(t, nil)
			r.series.Set(dvxAiring(1, at(1, 20, 15), 45, onscreen), dvxAiring(1, at(1, 23, 0), 45, onscreen),
				dvxAiring(1, at(2, 20, 15), 45, onscreen))
			id := r.rule(dvxRule{onscreen: c.withSwitch})
			r.expand(id)
			if got := len(r.rows(id)); got != c.want {
				t.Fatalf("%d appointments, want %d", got, c.want)
			}
			if p := r.plan(id); p.EpisodesDetectable {
				t.Fatal("episodes detectable without level A or B")
			}
		})
	}
}

// AK-L-363 (E-28-53 (B), Z-15): the window over midnight and the weekdays count in the zone of the
// rule; «nur Erstausstrahlungen» leaves out only what the source marks as a rerun, a programme
// without the statement is taken.
func TestDvrExpandFilters(t *testing.T) {
	r := newDvxRig(t, nil)
	r.series.Set(
		dvxAiring(1, at(1, 22, 30), 30), // Wednesday 22:30
		dvxAiring(1, at(1, 21, 0), 30),  // Wednesday 21:00: outside the window
		dvxAiring(1, at(2, 0, 30), 30),  // Thursday 00:30: inside, over midnight
		dvxAiring(1, at(3, 22, 30), 30), // Friday: not a chosen weekday
		dvxAiring(1, at(1, 23, 30), 30, rerun),
		dvxAiring(1, at(2, 22, 0), 30), // Thursday 22:00, no statement: taken
	)
	id := r.rule(dvxRule{window: &[2]int{22 * 60, 60}, weekdays: 1<<2 | 1<<3, firstRun: true})
	r.expand(id)
	if got, want := starts(r.rows(id)), []time.Time{at(1, 22, 30), at(2, 0, 30), at(2, 22, 0)}; !slices.Equal(got, want) {
		t.Fatalf("appointments %v, want %v", got, want)
	}
	if !r.plan(id).FirstRunDetectable {
		t.Fatal("first runs not detectable although the channel marks reruns")
	}
}

// AK-L-134 (11 3.5, Z-15): a recurring appointment in the gap of the spring change starts at 03:00
// with dst_gap and keeps its duration; in the doubled hour of autumn it takes the first; the key is
// the local date.
func TestDvrExpandRecurringClockChange(t *testing.T) {
	r := newDvxRig(t, nil)
	sunday := dvxRule{kind: dvr.RuleRecurring, weekdays: 1 << 6, startMinute: 2*60 + 30, dur: 60, pre: 0, post: 0}
	for _, c := range []struct {
		now  time.Time
		want []time.Time
		gap  []bool
	}{
		{time.Date(2026, 3, 20, 12, 0, 0, 0, time.UTC), []time.Time{time.Date(2026, 3, 22, 1, 30, 0, 0, time.UTC),
			time.Date(2026, 3, 29, 1, 0, 0, 0, time.UTC)}, []bool{false, true}},
		{time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC), []time.Time{time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC),
			time.Date(2026, 11, 1, 1, 30, 0, 0, time.UTC)}, []bool{false, false}},
	} {
		p, err := r.svc.PlanDraft(t.Context(), dvr.Rule{Kind: sunday.kind, ProfileID: 1, AccountID: 1, ChannelID: 1, Name: "Testsendung Gamma",
			Weekdays: uint8(sunday.weekdays), StartMinute: sunday.startMinute, DurationMinutes: sunday.dur, TZ: "Europe/Zurich",
			State: dvr.RuleActive}, c.now)
		if err != nil {
			t.Fatal(err)
		}
		var got []time.Time
		var gaps []bool
		for _, a := range p.Upcoming {
			got = append(got, a.CoreStart)
			gaps = append(gaps, a.DSTGap)
			if a.CoreEnd.Sub(a.CoreStart) != time.Hour {
				t.Errorf("%v: duration %v", a.CoreStart, a.CoreEnd.Sub(a.CoreStart))
			}
		}
		if !slices.Equal(got, c.want) || !slices.Equal(gaps, c.gap) {
			t.Errorf("now %v: %v %v, want %v %v", c.now, got, gaps, c.want, c.gap)
		}
	}
	if s, gap := dvr.LocalStart(time.Date(2026, 3, 29, 12, 0, 0, 0, dvwZurich), 2*60+59, dvwZurich); !gap || !s.Equal(
		time.Date(2026, 3, 29, 3, 0, 0, 0, dvwZurich)) {
		t.Errorf("02:59 in the gap: %v %v", s, gap)
	}
	if k := dvr.RuleKey(dvr.RuleRecurring, dvwZurich, 0, dvr.Programme{}, time.Date(2026, 3, 28, 23, 30, 0, 0, time.UTC)); k != "d:2026-03-29" {
		t.Errorf("key %q", k)
	}
}

// M-6 of the review of expand (AK-L-134): on a server in UTC a recurring rule counts in the zone it was
// created in (Europe/Zurich), and a rule whose zone cannot be loaded plans nothing instead of falling
// back to the zone of the server.
func TestDvrExpandRuleZone(t *testing.T) {
	r := newDvxRig(t, func(o *dvr.ServiceOptions) { o.Location = time.UTC })
	zurich := r.rule(dvxRule{kind: dvr.RuleRecurring, weekdays: 127, startMinute: 21 * 60, dur: 30})
	r.expand(zurich)
	if rows := r.rows(zurich); len(rows) == 0 || !rows[0].start.Equal(at(0, 21, 0)) {
		t.Fatalf("appointments in Zurich %+v", rows)
	}
	unknown := r.rule(dvxRule{id: "01KB0000000000000000RULE02", kind: dvr.RuleRecurring, weekdays: 127, startMinute: 22 * 60, dur: 30,
		tz: "Testzone/Unbekannt"})
	r.expand(unknown)
	if rows := r.rows(unknown); len(rows) != 0 {
		t.Fatalf("a rule of an unknown zone planned %d appointments", len(rows))
	}
}

// 11 3.5, Z-10, Z-16: a recurring rule plans 14 days ahead on its weekdays; a changed start time moves
// its scheduled appointments in place (same row, rev + 1); a weekday it drops takes its appointments
// along.
func TestDvrExpandRecurringChange(t *testing.T) {
	r := newDvxRig(t, nil)
	id := r.rule(dvxRule{kind: dvr.RuleRecurring, weekdays: 1<<1 | 1<<3, startMinute: 20*60 + 30, dur: 45}) // Tuesday, Thursday
	r.expand(id)
	rows := r.rows(id)
	if want := []time.Time{at(0, 20, 30), at(2, 20, 30), at(7, 20, 30), at(9, 20, 30)}; !slices.Equal(starts(rows), want) {
		t.Fatalf("appointments %v, want %v", starts(rows), want)
	}
	r.change(id, `start_minute = 21 * 60`)
	r.expand(id)
	moved := r.rows(id)
	if len(moved) != 4 || moved[1].id != rows[1].id || !moved[1].start.Equal(at(2, 21, 0)) || r.column(moved[1].id, "rev").String != "1" {
		t.Fatalf("after the change %+v", moved)
	}
	r.change(id, `weekdays = 2`)
	r.expand(id)
	if got := starts(r.rows(id)); !slices.Equal(got, []time.Time{at(0, 21, 0), at(7, 21, 0)}) {
		t.Fatalf("Tuesday only %v", got)
	}
}

// M-1 of the review of expand (Z-10): a new pre- and post-roll of a series reaches its scheduled
// appointments (same row, same core, rev + 1, a new forecast); an appointment the profile changed
// itself keeps its own (N-1).
func TestDvrExpandSeriesPreRollChange(t *testing.T) {
	r := newDvxRig(t, nil)
	r.series.Set(dvxAiring(1, at(1, 20, 15), 45), dvxAiring(1, at(2, 20, 15), 45))
	id := r.rule(dvxRule{})
	r.expand(id)
	rows := r.rows(id)
	before := r.column(rows[0].id, "expected_bytes").String
	r.exec(`UPDATE live_recordings SET pre_minutes = 7, rev = rev + 1 WHERE id = ?`, rows[1].id) // the profile changed it
	r.change(id, `pre_minutes = 5, post_minutes = 20`)
	r.expand(id)
	got := r.rows(id)
	if got[0].id != rows[0].id || !got[0].start.Equal(rows[0].start) || r.column(rows[0].id, "pre_minutes").String != "5" ||
		r.column(rows[0].id, "post_minutes").String != "20" || r.column(rows[0].id, "rev").String != "1" ||
		r.column(rows[0].id, "expected_bytes").String == before {
		t.Fatalf("appointment after the change %+v", got[0])
	}
	if r.column(rows[1].id, "pre_minutes").String != "7" {
		t.Fatalf("the change of the profile was overwritten: %s", r.column(rows[1].id, "pre_minutes").String)
	}
}

// H-1 of the review of expand: a larger pre-roll that would begin in the past leaves the appointment
// of today as it is (20:30, pre-roll 2 changed to 10 at 20:25); the later ones take it.
func TestDvrExpandRecurringLargerPreRoll(t *testing.T) {
	r := newDvxRig(t, nil)
	id := r.rule(dvxRule{kind: dvr.RuleRecurring, weekdays: 127, startMinute: 20*60 + 30, dur: 45})
	r.expand(id)
	today := r.rows(id)[0]
	if !today.start.Equal(at(0, 20, 30)) {
		t.Fatalf("first appointment %+v", today)
	}
	r.clock.Jump(25 * time.Minute)
	r.change(id, `pre_minutes = 10`)
	r.expand(id)
	rows := r.rows(id)
	if len(rows) == 0 || rows[0].id != today.id || rows[0].state != dvr.StateScheduled || r.column(today.id, "pre_minutes").String != "2" {
		t.Fatalf("appointment of today after the change %+v", rows)
	}
	if r.column(rows[1].id, "pre_minutes").String != "10" {
		t.Fatalf("tomorrow keeps pre-roll %s", r.column(rows[1].id, "pre_minutes").String)
	}
}

// 11 2.1, Z-16: at most 50 scheduled appointments per rule; the rest waits («weitere Termine folgen»).
func TestDvrExpandLimit(t *testing.T) {
	r := newDvxRig(t, nil)
	var airings []dvr.SeriesAiring
	for d := 1; d <= 55; d++ {
		airings = append(airings, dvxAiring(1, at(d, 20, 15), 30))
	}
	r.series.Set(airings...)
	id := r.rule(dvxRule{})
	r.expand(id)
	if n := len(r.rows(id)); n != dvr.MaxRuleScheduled {
		t.Fatalf("%d appointments", n)
	}
	if p := r.plan(id); !p.LimitReached || reasons(p)[dvr.SkipRuleLimit] != 5 || len(p.Upcoming) != dvr.MaxRuleScheduled {
		t.Fatalf("plan: limit %v, %v", p.LimitReached, reasons(p))
	}
}

// Z-1: only airings whose pre-roll has not begun become an appointment.
func TestDvrExpandPreRollBegun(t *testing.T) {
	r := newDvxRig(t, nil)
	r.series.Set(dvxAiring(1, dvwT0.Add(time.Minute), 30), dvxAiring(1, dvwT0.Add(5*time.Minute), 30))
	id := r.rule(dvxRule{})
	r.expand(id)
	if got := starts(r.rows(id)); !slices.Equal(got, []time.Time{dvwT0.Add(5 * time.Minute)}) {
		t.Fatalf("appointments %v", got)
	}
}

// ruleRow writes an appointment of a rule as reconcile left it.
func (r *dvxRig) ruleRow(id, ruleID, key string, start time.Time, match, episodeNS string) {
	r.t.Helper()
	r.exec(`INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited, channel_id, channel_name, rule_id, rule_key,
		core_start, core_end, pre_minutes, post_minutes, title, epg_source_id, prog_start_utc, prog_stop_utc, prog_title, prog_title_norm,
		prog_episode_ns, prog_match_state, state, created_at, updated_at)
		VALUES (?, 'rule', 1, 1, 0, 1, 'Fiktiv Eins', ?, ?, ?, ?, 2, 10, ?, 1, ?, ?, ?, ?, NULLIF(?, ''), ?, 'scheduled', 1, 1)`,
		id, ruleID, key, start.UnixMilli(), start.Add(45*time.Minute).UnixMilli(), dvxTitle, start.UnixMilli(),
		start.Add(45*time.Minute).UnixMilli(), dvxTitle, dvxTitleNorm, episodeNS, match)
}

// M-5 (a): beside an appointment that is not unique any more (it runs at its old time, 11 2.3) expand
// plans no second one for its candidates; (b) an episode whose programme moved before reconcile ran
// keeps its one appointment, and the run ends without hitting the unique key.
func TestDvrExpandAmbiguousAndMoved(t *testing.T) {
	r := newDvxRig(t, nil)
	id := r.rule(dvxRule{})
	old := at(1, 20, 15)
	r.ruleRow("01KB00000000000000000AMB01", id, dvr.RuleKey(dvr.RuleSeries, dvwZurich, 1, dvr.Programme{Start: old, TitleNorm: dvxTitleNorm}, old),
		old, "ambiguous", "")
	r.ruleRow("01KB00000000000000000MOV01", id, "ns:1:0.4.", at(2, 20, 15), "exact", "0.4.")
	r.series.Set(dvxAiring(1, at(1, 20, 20), 45), dvxAiring(1, at(1, 21, 30), 45), dvxAiring(1, at(2, 20, 20), 45, ns(0, 4)))
	r.expand(id)
	rows := r.rows(id)
	if len(rows) != 2 || rows[0].id != "01KB00000000000000000AMB01" || rows[1].id != "01KB00000000000000000MOV01" {
		t.Fatalf("rows %+v", rows)
	}
	if p := r.plan(id); reasons(p)[dvr.SkipAlreadyScheduled] != 3 {
		t.Fatalf("skipped %v", reasons(p))
	}
}

// M-2 of the review of expand (11 2.4): the tombstone of a channel cancels the appointments of a series
// on all channels there (channel_deleted); a later airing of such an episode on another channel is
// planned, so is one of a failed episode (Z-3); a completed episode stays recorded. The cancelled row
// stays after its time like a single recording, with its key handed back (review N-2).
func TestDvrExpandFreedKeys(t *testing.T) {
	r := newDvxRig(t, nil)
	r.channel(2, "Testkanal 2", 0)
	id := r.rule(dvxRule{all: true})
	r.ruleRow("01KB00000000000000000GONE1", id, "ns:1:0.4.", at(1, 20, 15), "exact", "0.4.")
	r.exec(`UPDATE live_recordings SET state = 'cancelled', cancel_reason = 'channel_deleted', channel_id = NULL
		WHERE id = '01KB00000000000000000GONE1'`)
	r.ruleRow("01KB00000000000000000FAIL2", id, "ns:1:0.5.", at(-1, 20, 15), "exact", "0.5.")
	r.exec(`UPDATE live_recordings SET state = 'failed', fail_reason = 'source_unreachable' WHERE id = '01KB00000000000000000FAIL2'`)
	r.ruleRow("01KB00000000000000000DONE2", id, "ns:1:0.6.", at(-2, 20, 15), "exact", "0.6.")
	r.exec(`UPDATE live_recordings SET state = 'completed', bytes = 10 WHERE id = '01KB00000000000000000DONE2'`)
	r.series.Set(dvxAiring(2, at(3, 20, 15), 45, ns(0, 4)), dvxAiring(2, at(4, 20, 15), 45, ns(0, 5)),
		dvxAiring(2, at(5, 20, 15), 45, ns(0, 6)))
	r.expand(id)
	var planned []time.Time
	for _, x := range r.rows(id) {
		if x.state == dvr.StateScheduled {
			planned = append(planned, x.start)
		}
	}
	if want := []time.Time{at(3, 20, 15), at(4, 20, 15)}; !slices.Equal(planned, want) {
		t.Fatalf("planned %v, want %v", planned, want)
	}
	if k := r.column("01KB00000000000000000GONE1", "rule_key").String; k != "r:01KB00000000000000000GONE1" {
		t.Fatalf("key of the cancelled row %q", k)
	}
	r.clock.Jump(2 * 24 * time.Hour)
	if err := r.svc.Expand(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r.stateOf("01KB00000000000000000GONE1") != dvr.StateCancelled || r.stateOf("01KB00000000000000000FAIL2") != dvr.StateFailed {
		t.Fatal("after its time the row of the deleted channel or the failed one went (review N-2: only left-out ones go)")
	}
}

// M-2 for a recurring rule: the day of an appointment the merge of its channel cancelled is planned
// again; a day the profile left out is not.
func TestDvrExpandRecurringFreedKey(t *testing.T) {
	r := newDvxRig(t, nil)
	id := r.rule(dvxRule{kind: dvr.RuleRecurring, weekdays: 127, startMinute: 21 * 60, dur: 30})
	r.expand(id)
	rows := r.rows(id)
	r.exec(`UPDATE live_recordings SET state = 'cancelled', cancel_reason = 'merged', rev = rev + 1 WHERE id = ?`, rows[0].id)
	r.exec(`UPDATE live_recordings SET state = 'cancelled', cancel_reason = 'skipped', rev = rev + 1 WHERE id = ?`, rows[1].id)
	r.expand(id)
	var days []string
	for _, x := range r.rows(id) {
		if x.state == dvr.StateScheduled && (x.key == rows[0].key || x.key == rows[1].key) {
			days = append(days, x.key)
		}
	}
	if !slices.Equal(days, []string{rows[0].key}) {
		t.Fatalf("planned again %v, want %v", days, rows[0].key)
	}
}

// dvxChangingGuide is the guide of a test that changes the rule while expand reads the airings.
type dvxChangingGuide struct {
	*dvrtest.Series
	once   sync.Once
	change func()
}

func (g *dvxChangingGuide) Airings(ctx context.Context, title string, ids []int64, from, to time.Time) ([]dvr.SeriesAiring, error) {
	out, err := g.Series.Airings(ctx, title, ids, from, to)
	g.once.Do(g.change)
	return out, err
}

// M-6: a rule that changes while expand runs is planned anew with its new filters; a rule that ends
// while expand runs gets no appointment.
func TestDvrExpandRuleChanged(t *testing.T) {
	for _, c := range []struct {
		name   string
		change string
		want   []time.Time
	}{
		{"changed", `UPDATE live_recording_rules SET window_from_minute = 22 * 60, window_to_minute = 23 * 60, updated_at = 2`,
			[]time.Time{at(1, 22, 15)}},
		{"ended", `DELETE FROM live_recording_rules`, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := &dvxChangingGuide{Series: &dvrtest.Series{}}
			r := newDvxRig(t, func(o *dvr.ServiceOptions) { o.Series = g })
			g.change = func() { r.exec(c.change) }
			g.Set(dvxAiring(1, at(1, 20, 15), 45), dvxAiring(1, at(1, 22, 15), 45))
			id := r.rule(dvxRule{})
			r.expand(id)
			if got := starts(r.rows(id)); !slices.Equal(got, c.want) {
				t.Fatalf("appointments %v, want %v", got, c.want)
			}
			if c.want != nil && g.Calls() != 2 {
				t.Fatalf("%d reads of the guide, want 2", g.Calls())
			}
		})
	}
}

// Z-6, Z-17, DR-16: a programme that left the guide takes its appointment along; on a channel that
// is not visible the appointments stay and no new one comes; a rule that moved to another channel
// drops the appointments on the old one.
func TestDvrExpandMissingAndChannels(t *testing.T) {
	r := newDvxRig(t, nil)
	r.channel(2, "Testkanal 2", 0)
	r.series.Set(dvxAiring(1, at(1, 20, 15), 45), dvxAiring(1, at(2, 20, 15), 45))
	id := r.rule(dvxRule{})
	r.expand(id)
	r.series.Set(dvxAiring(1, at(1, 20, 15), 45))
	r.guideUntil(1, 3, 0)
	r.expand(id)
	if got := starts(r.rows(id)); !slices.Equal(got, []time.Time{at(1, 20, 15)}) {
		t.Fatalf("after the programme left %v", got)
	}
	r.exec(`UPDATE live_channels SET enabled = 0, disabled_at = 1 WHERE id = 1`)
	r.series.Set(dvxAiring(1, at(1, 20, 15), 45), dvxAiring(1, at(3, 20, 15), 45))
	r.expand(id)
	if got := starts(r.rows(id)); !slices.Equal(got, []time.Time{at(1, 20, 15)}) {
		t.Fatalf("on a disabled channel %v", got)
	}
	r.change(id, `channel_id = 2`)
	r.series.Set(dvxAiring(2, at(4, 20, 15), 45))
	r.expand(id)
	if rows := r.rows(id); len(rows) != 1 || rows[0].channel != 2 {
		t.Fatalf("after the move to channel 2 %+v", rows)
	}
}

// M-3 of the review of expand (09 6.3): when the programme data of a channel shrink to fewer days, an
// appointment past their end stays; one whose programme left data that reach past it goes.
func TestDvrExpandShorterHorizon(t *testing.T) {
	r := newDvxRig(t, nil)
	r.series.Set(dvxAiring(1, at(1, 20, 15), 45), dvxAiring(1, at(1, 22, 0), 45), dvxAiring(1, at(5, 20, 15), 45))
	id := r.rule(dvxRule{})
	r.expand(id)
	r.series.Set(dvxAiring(1, at(1, 20, 15), 45))
	r.guideUntil(1, 2, 6) // the data now end on day 2 at 06:00
	r.expand(id)
	if got, want := starts(r.rows(id)), []time.Time{at(1, 20, 15), at(5, 20, 15)}; !slices.Equal(got, want) {
		t.Fatalf("appointments %v, want %v", got, want)
	}
}

// Z-10 after M-3: a programme the guide still holds that no longer passes the changed filters of the
// series takes its appointment along, also when the programme data of the channel are not known.
func TestDvrExpandFilterChange(t *testing.T) {
	r := newDvxRig(t, nil)
	r.series.Set(dvxAiring(1, at(1, 20, 15), 45), dvxAiring(1, at(1, 22, 0), 45))
	id := r.rule(dvxRule{})
	r.expand(id)
	r.change(id, `window_from_minute = 22 * 60, window_to_minute = 23 * 60`)
	r.expand(id)
	if got := starts(r.rows(id)); !slices.Equal(got, []time.Time{at(1, 22, 0)}) {
		t.Fatalf("appointments %v", got)
	}
}

// 11 2.1, Z-5: the same programme at the same time on several channels is one appointment, on the
// smallest channel number; a later change of the numbers never moves it.
func TestDvrExpandSameProgrammeSeveralChannels(t *testing.T) {
	r := newDvxRig(t, nil)
	r.channel(2, "Testkanal 2", 0)
	r.channel(3, "Testkanal 3", 0)
	r.exec(`UPDATE live_channels SET number = CASE id WHEN 2 THEN 7 WHEN 3 THEN 2 END WHERE id IN (2, 3)`)
	r.series.Set(dvxAiring(1, at(1, 20, 15), 45), dvxAiring(2, at(1, 20, 15), 45), dvxAiring(3, at(1, 20, 15), 45))
	id := r.rule(dvxRule{all: true})
	r.expand(id)
	rows := r.rows(id)
	if len(rows) != 1 || rows[0].channel != 3 {
		t.Fatalf("rows %+v", rows)
	}
	if reasons(r.plan(id))[dvr.SkipOtherChannel] != 2 {
		t.Fatal("other channels not skipped")
	}
	r.exec(`UPDATE live_channels SET number = 1 WHERE id = 2`)
	r.expand(id)
	if again := r.rows(id); len(again) != 1 || again[0].id != rows[0].id || again[0].channel != 3 {
		t.Fatalf("after renumbering %+v", again)
	}
	if p := r.plan(id); reasons(p)[dvr.SkipOtherChannel] != 2 || len(p.Upcoming) != 1 || p.Upcoming[0].Airing == nil ||
		p.Upcoming[0].Airing.ChannelID != 3 {
		t.Fatalf("plan after renumbering %v %+v", reasons(p), p.Upcoming)
	}
}

// Server part of AK-L-196 (07 W-17): an appointment the profile left out does not come back; once
// its time is over the daily run removes it.
func TestDvrExpandSkippedStaysOut(t *testing.T) {
	r := newDvxRig(t, nil)
	r.series.Set(dvxAiring(1, at(1, 20, 15), 45))
	id := r.rule(dvxRule{})
	r.expand(id)
	rows := r.rows(id)
	r.exec(`UPDATE live_recordings SET state = 'cancelled', cancel_reason = 'skipped', rev = rev + 1 WHERE id = ?`, rows[0].id)
	r.expand(id)
	if again := r.rows(id); len(again) != 1 || again[0].state != dvr.StateCancelled {
		t.Fatalf("left out %+v", again)
	}
	if reasons(r.plan(id))[dvr.SkipByProfile] != 1 {
		t.Fatal("not skipped by the profile")
	}
	// A second rule that rests has a left-out appointment too: only the daily run removes it.
	resting := r.rule(dvxRule{id: "01KB0000000000000000RULE02", all: true})
	r.expand(resting)
	r.exec(`UPDATE live_recordings SET state = 'cancelled', cancel_reason = 'skipped', rev = rev + 1 WHERE rule_id = ?`, resting)
	r.exec(`UPDATE live_recording_rules SET state = 'suspended' WHERE id = ?`, resting)
	r.clock.Jump(2 * 24 * time.Hour)
	r.expand(id)
	if again := r.rows(id); len(again) != 0 {
		t.Fatalf("after its time %+v", again)
	}
	if n := len(r.rows(resting)); n != 1 {
		t.Fatalf("%d rows of the resting rule before the daily run", n)
	}
	if err := r.svc.Expand(t.Context()); err != nil {
		t.Fatal(err)
	}
	if again := r.rows(resting); len(again) != 0 {
		t.Fatalf("after the daily run %+v", again)
	}
}

// dvxUnknownGuide answers every window with ErrGuideUnknown: the EPG channel of the mapping is not in
// the programme data yet.
type dvxUnknownGuide struct{ dvr.Programmes }

func (dvxUnknownGuide) Window(context.Context, int64, time.Time, time.Time) ([]dvr.Programme, bool, error) {
	return nil, false, dvr.ErrGuideUnknown
}

// 09 6.3: while the programme data of a channel are not known, an appointment whose programme is not
// among the airings stays (nothing may be concluded).
func TestDvrExpandGuideUnknownKeeps(t *testing.T) {
	r := newDvxRig(t, func(o *dvr.ServiceOptions) { o.Programmes = dvxUnknownGuide{o.Programmes} })
	r.series.Set(dvxAiring(1, at(1, 20, 15), 45), dvxAiring(1, at(2, 20, 15), 45))
	id := r.rule(dvxRule{})
	r.expand(id)
	r.series.Set(dvxAiring(1, at(1, 20, 15), 45))
	r.expand(id)
	if n := len(r.rows(id)); n != 2 {
		t.Fatalf("%d appointments", n)
	}
}

// M-5 of the review of expand, interpretation of the build session: leaving out concerns the airing.
// While the left-out appointment stands, a later airing of its episode is skipped with by_profile;
// once its time is over, the later airing is planned.
func TestDvrExpandSkippedEpisodeLater(t *testing.T) {
	r := newDvxRig(t, nil)
	r.series.Set(dvxAiring(1, at(1, 20, 15), 45, ns(1, 1)), dvxAiring(1, at(3, 20, 15), 45, ns(1, 1)))
	id := r.rule(dvxRule{})
	r.expand(id)
	rows := r.rows(id)
	r.exec(`UPDATE live_recordings SET state = 'cancelled', cancel_reason = 'skipped', rev = rev + 1 WHERE id = ?`, rows[0].id)
	r.expand(id)
	if p := r.plan(id); len(p.Upcoming) != 0 || reasons(p)[dvr.SkipByProfile] != 2 {
		t.Fatalf("while the left-out appointment stands: %d upcoming, %v", len(p.Upcoming), reasons(p))
	}
	r.clock.Jump(26 * time.Hour) // day 1, 22:00: the left-out appointment ended at 21:10 with its post-roll
	r.expand(id)
	if got := starts(r.rows(id)); !slices.Equal(got, []time.Time{at(3, 20, 15)}) {
		t.Fatalf("after its time %v", got)
	}
}

// L-9 of the review of expand (09 4): an airing whose programme data name no end is skipped with
// no_end; at the same start on a channel with an end the programme is planned there.
func TestDvrExpandNoEnd(t *testing.T) {
	r := newDvxRig(t, nil)
	r.channel(2, "Testkanal 2", 0)
	endless := func(a *dvr.SeriesAiring) { a.Stop = time.Time{} }
	r.series.Set(dvxAiring(1, at(1, 20, 15), 45, endless), dvxAiring(1, at(2, 20, 15), 45, endless), dvxAiring(2, at(2, 20, 15), 45))
	id := r.rule(dvxRule{all: true})
	r.expand(id)
	rows := r.rows(id)
	if len(rows) != 1 || rows[0].channel != 2 || !rows[0].start.Equal(at(2, 20, 15)) {
		t.Fatalf("rows %+v", rows)
	}
	if got := reasons(r.plan(id)); got[dvr.SkipNoEnd] != 1 || got[dvr.SkipOtherChannel] != 1 {
		t.Fatalf("skipped %v", got)
	}
}

// m-4: a run that finds conflicts for several new appointments of a rule rings the bell once.
func TestDvrExpandOneConflictNote(t *testing.T) {
	r := newDvxRig(t, nil)
	r.exec(`UPDATE accounts SET live_quota_bytes = 1 WHERE id = 1`)
	r.series.Set(dvxAiring(1, at(1, 20, 15), 45), dvxAiring(1, at(2, 20, 15), 45), dvxAiring(1, at(3, 20, 15), 45))
	id := r.rule(dvxRule{})
	r.expand(id)
	n := 0
	for _, note := range r.notes.Notes() {
		if note.Kind == dvr.NoteConflict {
			n++
		}
	}
	if len(r.rows(id)) != 3 || n != 1 {
		t.Fatalf("%d appointments, %d conflict notes", len(r.rows(id)), n)
	}
}

// RD-01 step 1: a profile whose deletion runs gets no appointment.
func TestDvrExpandBlockedProfile(t *testing.T) {
	r := newDvxRig(t, func(o *dvr.ServiceOptions) { o.Blocked = func(int64, int64) bool { return true } })
	r.series.Set(dvxAiring(1, at(1, 20, 15), 45))
	id := r.rule(dvxRule{})
	r.expand(id)
	if rows := r.rows(id); len(rows) != 0 {
		t.Fatalf("rows %+v", rows)
	}
}

// Z-2, Z-3, Z-4: the key prefers dd_progid over xmltv_ns and the title with the local start minute;
// the memory takes level A and B always, C only with the switch; a failed appointment hands its key
// back, a completed one keeps it.
func TestDvrExpandKeyAndMemory(t *testing.T) {
	start := time.Date(2026, 12, 2, 19, 15, 0, 0, time.UTC)
	p := dvr.Programme{Start: start, TitleNorm: dvxTitleNorm, EpisodeNS: "1.4.", ExtID: "EP000001.0004"}
	for _, c := range []struct {
		p    dvr.Programme
		want string
	}{
		{p, "ext:3:EP000001.0004"},
		{dvr.Programme{Start: start, TitleNorm: dvxTitleNorm, EpisodeNS: " 1 . 4 . "}, "ns:3:1.4."},
		{dvr.Programme{Start: start, TitleNorm: dvxTitleNorm, EpisodeNS: ".4.", ExtID: "SH000001.0000"}, "t:331a8b38:2026-12-02T20:15+01:00"},
	} {
		if k := dvr.RuleKey(dvr.RuleSeries, dvwZurich, 3, c.p, start); k != c.want {
			t.Errorf("key %q, want %q", k, c.want)
		}
	}

	// review L-2: the doubled hour of autumn gives two keys
	first, second := time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC), time.Date(2026, 10, 25, 1, 30, 0, 0, time.UTC)
	k1 := dvr.RuleKey(dvr.RuleSeries, dvwZurich, 3, dvr.Programme{Start: first, TitleNorm: dvxTitleNorm}, first)
	k2 := dvr.RuleKey(dvr.RuleSeries, dvwZurich, 3, dvr.Programme{Start: second, TitleNorm: dvxTitleNorm}, second)
	if k1 == k2 || k1 != "t:331a8b38:2026-10-25T02:30+02:00" {
		t.Errorf("keys of the doubled hour %q %q", k1, k2)
	}

	r := newDvxRig(t, nil)
	id := r.rule(dvxRule{})
	r.ruleRow("01KB00000000000000000DONE1", id, "ns:1:1.4.", at(-1, 20, 15), "exact", "1.4.")
	r.exec(`UPDATE live_recordings SET state = 'completed', prog_episode_onscreen = 'S2 E5', prog_ext_id = 'EP000001.0004',
		bytes = 10 WHERE id = '01KB00000000000000000DONE1'`)
	if err := r.svc.RememberEpisode(t.Context(), "01KB00000000000000000DONE1", dvwT0); err != nil {
		t.Fatal(err)
	}
	marks := r.strings(`SELECT system || '=' || value FROM live_rule_episodes WHERE rule_id = ? ORDER BY 1`, id)
	if want := []string{"dd_progid=EP000001.0004", "xmltv_ns=1.4."}; !slices.Equal(marks, want) {
		t.Fatalf("memory %v, want %v", marks, want)
	}

	r.ruleRow("01KB00000000000000000FAIL1", id, "ns:1:1.5.", at(-1, 21, 15), "exact", "1.5.")
	r.exec(`UPDATE live_recordings SET state = 'failed', fail_reason = 'source_unreachable' WHERE id = '01KB00000000000000000FAIL1'`)
	for _, rid := range []string{"01KB00000000000000000FAIL1", "01KB00000000000000000DONE1"} {
		if err := r.svc.RetireKey(t.Context(), rid); err != nil {
			t.Fatal(err)
		}
	}
	if k := r.column("01KB00000000000000000FAIL1", "rule_key").String; k != "r:01KB00000000000000000FAIL1" {
		t.Errorf("failed key %q", k)
	}
	if k := r.column("01KB00000000000000000DONE1", "rule_key").String; k != "ns:1:1.4." {
		t.Errorf("completed key %q", k)
	}
}

// 11 2.1, Z-24: livetv.dvr.expand is queued after reconcile under the key dvr-expand, so several
// imports make one run; the run plans the rules.
func TestDvrExpandJob(t *testing.T) {
	r := newDvxRig(t, nil)
	q := jobs.NewQueue(r.db.Write, r.clock.Now)
	reg := jobs.NewRegistry(q, slog.New(slog.DiscardHandler))
	svc := dvr.NewService(dvr.ServiceOptions{DB: r.db, Recorder: r.rec, Streams: r.streams, Space: r.space, Notifier: r.notes,
		Channels: r.channels, Programmes: r.progs, Series: r.series, Clock: r.clock, Logger: slog.New(slog.DiscardHandler),
		Location: dvwZurich, Queue: q})
	t.Cleanup(svc.Close)
	svc.RegisterJobs(reg)
	svc.EnqueueExpand(t.Context())
	svc.EnqueueExpand(t.Context())
	var n int
	if err := r.db.Read.QueryRowContext(t.Context(), `SELECT count(*) FROM jobs WHERE type = ? AND state = 'queued'`,
		model.JobLiveDVRExpand).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d queued expand jobs, %v", n, err)
	}
	r.series.Set(dvxAiring(1, at(1, 20, 15), 45))
	id := r.rule(dvxRule{})
	ty, ok := reg.Lookup(model.JobLiveDVRExpand)
	if !ok {
		t.Fatal("job type not registered")
	}
	if err := ty.Handler(t.Context(), &jobs.Job{ID: 1, Type: model.JobLiveDVRExpand}); err != nil {
		t.Fatal(err)
	}
	if rows := r.rows(id); len(rows) != 1 {
		t.Fatalf("rows after the run %+v", rows)
	}
}
