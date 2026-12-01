package dvr_test

import (
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
)

// The test rig of the reconcile run with the appointments of the rules (stage 6, P6; prefix dvg):
// the rig of expand (dvxRig, series guide dvrtest.Series) with the guide of the reconcile run
// (dvcGuide), which a test replaces like an import does. Titles and channels are made up.

type dvgRig struct {
	*dvxRig
	guide *dvcGuide
}

func newDvgRig(t *testing.T) *dvgRig {
	t.Helper()
	g := &dvcGuide{targets: map[string]dvr.ProgrammeTarget{}, progs: map[int64][]dvr.Programme{}, errs: map[int64]error{}}
	return &dvgRig{dvxRig: newDvxRig(t, func(o *dvr.ServiceOptions) { o.Programmes = g }), guide: g}
}

// air makes a an import of both guides: the series guide of expand and the programmes of channel 1
// of the reconcile run.
func (r *dvgRig) air(airings ...dvr.SeriesAiring) {
	r.series.Set(airings...)
	progs := make([]dvr.Programme, 0, len(airings))
	for _, a := range airings {
		progs = append(progs, a.Programme)
	}
	r.guide.set(1, progs...)
}

// reconcile runs the part of livetv.epg.reconcile for the recordings.
func (r *dvgRig) reconcile() {
	r.t.Helper()
	if err := r.svc.Reconcile(r.t.Context()); err != nil {
		r.t.Fatal(err)
	}
}

// appointment writes an appointment of the rule on channel 1 for the airing a of the series, in a
// state (cancelled: left out by the profile), with the key a gets in Zurich and created at created
// (milliseconds; the older row of two has the smaller value).
func (r *dvgRig) appointment(id, ruleID string, a dvr.SeriesAiring, state string, created int64) {
	r.t.Helper()
	var reason any
	if state == dvr.StateCancelled {
		reason = string(dvr.CancelSkipped)
	}
	r.exec(`INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited, channel_id, channel_name, core_start,
		core_end, pre_minutes, post_minutes, title, prog_start_utc, prog_stop_utc, prog_title, prog_title_norm, prog_episode_ns,
		prog_match_state, epg_source_id, state, cancel_reason, rule_id, rule_key, expected_bytes, created_at, updated_at, ended_at)
		VALUES (?, 'rule', 1, 1, 0, 1, 'Fiktiv Eins', ?, ?, 2, 10, ?, ?, ?, ?, ?, nullif(?, ''), 'exact', 1, ?, ?, ?, ?, 1000, ?, ?,
		CASE WHEN ? = 'cancelled' THEN ? END)`,
		id, a.Start.UnixMilli(), a.Stop.UnixMilli(), a.Title, a.Start.UnixMilli(), a.Stop.UnixMilli(), a.Title, a.TitleNorm, a.EpisodeNS,
		state, reason, ruleID, dvgKey(a), created, created, state, created)
}

// dvgKey is the key of an appointment of a series for the airing a in Zurich (RD-09).
func dvgKey(a dvr.SeriesAiring) string {
	return dvr.RuleKey(dvr.RuleSeries, dvwZurich, a.EPGSourceID, a.Programme, a.Start)
}

// moved is a moved by d.
func moved(a dvr.SeriesAiring, d time.Duration) dvr.SeriesAiring {
	a.Start, a.Stop = a.Start.Add(d), a.Stop.Add(d)
	return a
}
