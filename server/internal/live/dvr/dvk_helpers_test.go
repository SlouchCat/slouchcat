package dvr_test

import (
	"time"
)

// The test rig of the recordings of the rules (stage 6, P5; prefix dvk): the rig of the
// appointments of the rules (dvxRig) with rows of a rule written directly. Titles and episodes are
// made up.

// dvkRow inserts a recording of the rule ruleID in state on channel 1 from start for an hour, with
// the episode ns (xmltv_ns, "" for none) from EPG source 1 and the key ns:1:<ns> or t:<id>; a further
// statement and its arguments run afterwards.
func (r *dvxRig) dvkRow(id, ruleID, state string, start time.Time, ns string, extra ...any) {
	r.t.Helper()
	r.row(id, 1, 1, state, start, start.Add(time.Hour), `UPDATE live_recordings SET kind = 'rule', rule_id = ?,
		rule_key = CASE WHEN ? = '' THEN 't:' || id ELSE 'ns:1:' || ? END, epg_source_id = 1, prog_start_utc = core_start,
		prog_stop_utc = core_end, prog_title = ?, prog_title_norm = ?, prog_episode_ns = nullif(?, ''), prog_match_state = 'exact'
		WHERE id = ?`, ruleID, ns, ns, dvxTitle, dvxTitleNorm, ns, id)
	if len(extra) > 0 {
		r.exec(extra[0].(string), extra[1:]...)
	}
}

// dvkKeepLast sets «Behalte die letzten N» of the rule.
func (r *dvxRig) dvkKeepLast(ruleID string, n int) {
	r.t.Helper()
	r.exec(`UPDATE live_recording_rules SET keep_last = ? WHERE id = ?`, n, ruleID)
}

// dvkRuleState is the state of a rule.
func (r *dvxRig) dvkRuleState(ruleID string) string {
	r.t.Helper()
	s := r.strings(`SELECT state FROM live_recording_rules WHERE id = ?`, ruleID)
	if len(s) != 1 {
		r.t.Fatalf("rule %s: %v", ruleID, s)
	}
	return s[0]
}
