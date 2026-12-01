package dvr_test

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/dvr/dvrtest"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
)

// The test rig of the appointments of the rules (stage 6, P4; prefix dvx): the rig of the planner
// (dvpRig, clock at dvwT0 = Tuesday 1 December 2026 20:00 in Europe/Zurich, the planner not started)
// with the programme guide of the series (dvrtest.Series). Rules are rows written here; the service
// of P3 creates them in the product. Titles, channels and episodes are made up.

type dvxRig struct {
	*dvpRig
	series *dvrtest.Series
}

func newDvxRig(t *testing.T, mod func(*dvr.ServiceOptions)) *dvxRig {
	t.Helper()
	s := &dvrtest.Series{}
	r := newDvpRig(t, mpegtstest.Config{}, func(o *dvr.ServiceOptions) {
		o.Series = s
		if mod != nil {
			mod(o)
		}
	})
	return &dvxRig{dvpRig: r, series: s}
}

// dvxTitle is the series of the tests and its normalised title.
const (
	dvxTitle     = "Testserie Beta"
	dvxTitleNorm = "testserie beta"
)

// dvxRule is a rule as a test writes it; the zero values are a series on channel 1 of profile 1
// without filters, 2 minutes pre-roll and 10 minutes post-roll.
type dvxRule struct {
	id                 string
	kind               dvr.RuleKind
	profile, account   int64
	channel            int64
	all                bool
	name, titleNorm    string
	origin             time.Time
	onscreen, subtitle bool
	weekdays           int
	startMinute, dur   int
	tz                 string
	window             *[2]int
	firstRun           bool
	pre, post          int
	retention          int
	state              string
}

// rule writes the rule and returns its id.
func (r *dvxRig) rule(d dvxRule) string {
	r.t.Helper()
	if d.id == "" {
		d.id = "01KB0000000000000000RULE01"
	}
	if d.kind == "" {
		d.kind = dvr.RuleSeries
	}
	if d.profile == 0 {
		d.profile, d.account = 1, 1
	}
	if d.channel == 0 && !d.all {
		d.channel = 1
	}
	if d.state == "" {
		d.state = dvr.RuleActive
	}
	if d.tz == "" {
		d.tz = "Europe/Zurich"
	}
	if d.pre == 0 && d.post == 0 {
		d.pre, d.post = 2, 10
	}
	n := func(v int, ok bool) sql.NullInt64 { return sql.NullInt64{Int64: int64(v), Valid: ok} }
	var ch sql.NullInt64
	if !d.all {
		ch = n(int(d.channel), true)
	}
	name, title := d.name, sql.NullString{}
	if name == "" {
		name = "Testsendung Gamma"
	}
	if d.kind == dvr.RuleSeries {
		if d.titleNorm == "" {
			d.titleNorm = dvxTitleNorm
		}
		name, title = dvxTitle, sql.NullString{String: d.titleNorm, Valid: true}
	}
	var origin sql.NullInt64
	if !d.origin.IsZero() {
		origin = n(int(d.origin.UnixMilli()), true)
	}
	var wf, wt sql.NullInt64
	if d.window != nil {
		wf, wt = n(d.window[0], true), n(d.window[1], true)
	}
	b := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	recurring := d.kind == dvr.RuleRecurring
	r.exec(`INSERT INTO live_recording_rules (id, kind, profile_id, account_id, channel_id, all_channels, name, title_norm, epg_source_id,
		origin_prog_start, match_onscreen, match_subtitle, weekdays, start_minute, duration_minutes, tz, window_from_minute, window_to_minute,
		first_run_only, pre_minutes, post_minutes, retention_days, keep_last, state, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, 1, 1)`,
		d.id, string(d.kind), d.profile, d.account, ch, b(d.all), name, title, n(1, d.kind == dvr.RuleSeries), origin,
		b(d.onscreen), b(d.subtitle), n(d.weekdays, d.weekdays != 0), n(d.startMinute, recurring), n(d.dur, recurring), d.tz, wf, wt,
		b(d.firstRun), d.pre, d.post, n(d.retention, d.retention != 0), d.state)
	return d.id
}

// airing is a programme of the series on a channel; mods set marks.
func dvxAiring(channel int64, start time.Time, minutes int, mods ...func(*dvr.SeriesAiring)) dvr.SeriesAiring {
	a := dvr.SeriesAiring{ChannelID: channel, EPGSourceID: 1, XMLTVID: "testkanal.invalid",
		Programme: dvr.Programme{Start: start.UTC(), Stop: start.Add(time.Duration(minutes) * time.Minute).UTC(), Title: dvxTitle,
			TitleNorm: dvxTitleNorm}}
	for _, m := range mods {
		m(&a)
	}
	return a
}

// ns gives an airing the mark of level A (season and episode as xmltv_ns, from zero).
func ns(season, episode int) func(*dvr.SeriesAiring) {
	return func(a *dvr.SeriesAiring) {
		a.EpisodeNS = strings.Join([]string{strconv.Itoa(season), strconv.Itoa(episode), ""}, ".")
	}
}

// rerun marks an airing as a rerun (previously-shown).
func rerun(a *dvr.SeriesAiring) { a.Rerun = true }

// dvxRow is a row of a rule.
type dvxRow struct {
	id, state, key, cancel string
	channel                int64
	start                  time.Time
}

// rows lists the rows of the rule by start.
func (r *dvxRig) rows(ruleID string) []dvxRow {
	r.t.Helper()
	rs, err := r.db.Read.QueryContext(context.Background(), `SELECT id, state, ifnull(rule_key, ''), ifnull(cancel_reason, ''),
		ifnull(channel_id, 0), core_start FROM live_recordings WHERE rule_id = ? ORDER BY core_start, channel_id`, ruleID)
	if err != nil {
		r.t.Fatal(err)
	}
	defer rs.Close()
	var out []dvxRow
	for rs.Next() {
		var (
			x  dvxRow
			cs int64
		)
		if err := rs.Scan(&x.id, &x.state, &x.key, &x.cancel, &x.channel, &cs); err != nil {
			r.t.Fatal(err)
		}
		x.start = time.UnixMilli(cs).UTC()
		out = append(out, x)
	}
	if err := rs.Err(); err != nil {
		r.t.Fatal(err)
	}
	return out
}

// expand plans the rule as its request does.
func (r *dvxRig) expand(ruleID string) {
	r.t.Helper()
	if err := r.svc.ExpandRule(r.t.Context(), ruleID); err != nil {
		r.t.Fatal(err)
	}
}

// plan is the preview of the stored rule now.
func (r *dvxRig) plan(ruleID string) dvr.RulePlan {
	r.t.Helper()
	p, err := r.svc.PlanRule(r.t.Context(), ruleID, r.clock.Now())
	if err != nil {
		r.t.Fatal(err)
	}
	return p
}

// starts are the starts of rows.
func starts(rows []dvxRow) []time.Time {
	out := make([]time.Time, 0, len(rows))
	for _, x := range rows {
		out = append(out, x.start)
	}
	return out
}

// reasons counts the skipped airings of a plan by reason.
func reasons(p dvr.RulePlan) map[dvr.SkipReason]int {
	out := map[dvr.SkipReason]int{}
	for _, s := range p.Skipped {
		out[s.Reason]++
	}
	return out
}

// at is a time days after dvwT0 at the local hour and minute in Zurich.
func at(days, hour, minute int) time.Time {
	l := dvwT0.In(dvwZurich)
	return time.Date(l.Year(), l.Month(), l.Day()+days, hour, minute, 0, 0, dvwZurich).UTC()
}

// strings runs a query of one text column.
func (r *dvxRig) strings(q string, args ...any) []string {
	r.t.Helper()
	rs, err := r.db.Read.QueryContext(r.t.Context(), q, args...)
	if err != nil {
		r.t.Fatal(err)
	}
	defer rs.Close()
	var out []string
	for rs.Next() {
		var v string
		if err := rs.Scan(&v); err != nil {
			r.t.Fatal(err)
		}
		out = append(out, v)
	}
	if err := rs.Err(); err != nil {
		r.t.Fatal(err)
	}
	return out
}

// change changes the rule as its request does: the columns of set and updated_at, and in the same
// step the scheduled appointments that still carry the old values (rollRule).
func (r *dvxRig) change(ruleID, set string) {
	r.t.Helper()
	cur, err := r.svc.StoredRule(r.t.Context(), ruleID)
	if err != nil {
		r.t.Fatal(err)
	}
	r.clock.Jump(time.Millisecond)
	r.exec(`UPDATE live_recording_rules SET `+set+`, updated_at = ? WHERE id = ?`, r.clock.Now().UnixMilli(), ruleID)
	if _, err := r.svc.RollRule(r.t.Context(), cur); err != nil {
		r.t.Fatal(err)
	}
}

// guideUntil gives channel programme data until the local day and hour after dvwT0 (Programmes.Window
// of the rig): a programme of an hour that ends then.
func (r *dvxRig) guideUntil(channel int64, days, hour int) {
	r.progs.mu.Lock()
	defer r.progs.mu.Unlock()
	if r.progs.channels == nil {
		r.progs.channels = map[int64][]dvr.Programme{}
	}
	end := at(days, hour, 0)
	r.progs.channels[channel] = append(r.progs.channels[channel], dvr.Programme{Start: end.Add(-time.Hour), Stop: end,
		Title: "Testsendung Fueller", TitleNorm: "testsendung fueller"})
}
