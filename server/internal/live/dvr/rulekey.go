package dvr

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The key of an appointment of a rule (live_recordings.rule_key, RD-09; interpretations Z-2, Z-3,
// X-1, X-9).

// The seam P5 calls in the end path of the planner (Z-3); it drops this line.
var _ = retireKey

// The episode marks of 09 7.1 (live_rule_episodes.system).
const (
	systemNS       = "xmltv_ns"  // level A: season and episode
	systemProgID   = "dd_progid" // level B: an id with an episode part (EP…)
	systemOnscreen = "onscreen"  // level C, only with the switch of the rule
	systemSubtitle = "subtitle"  // level D, only with the switch of the rule
)

// ruleKey is the key of an appointment of a rule of kind k, built from marks that survive a move
// and without the channel: a series ext:<source>:<ext id> (level B), else ns:<source>:<episode ns>
// (level A), else t:<title checksum>:<local date>T<local start minute><offset> of p.Start in loc; a
// recurring rule d:<local date> of coreStart in loc. reconcile and the merge set it anew in the same
// transaction (RD-09).
func ruleKey(k RuleKind, loc *time.Location, sourceID int64, p Programme, coreStart time.Time) string {
	if k == RuleRecurring {
		return "d:" + coreStart.In(loc).Format(time.DateOnly)
	}
	if id, ok := progIDMark(p.ExtID); ok {
		return "ext:" + strconv.FormatInt(sourceID, 10) + ":" + id
	}
	if ns, ok := nsMark(p.EpisodeNS); ok {
		return "ns:" + strconv.FormatInt(sourceID, 10) + ":" + ns
	}
	sum := sha256.Sum256([]byte(p.TitleNorm))
	// The offset makes the start minute unique in the doubled hour of autumn (review L-2): 02:30+02:00
	// and 02:30+01:00 are two airings (E-28-52 (a), each airing that fits).
	return "t:" + hex.EncodeToString(sum[:4]) + ":" + p.Start.In(loc).Format("2006-01-02T15:04-07:00")
}

// retireKey hands the key of an appointment that ended failed or incomplete back (Z-3): it becomes
// r:<id> in the transaction of q, so a later airing of the episode is planned (11 2.4). Any other
// row is left as it is.
func retireKey(ctx context.Context, q *liveq.Queries, recordingID string) error {
	if _, err := q.DvxRetireKey(ctx, recordingID); err != nil {
		return fmt.Errorf("retire live recording key: %w", err)
	}
	return nil
}

// nsMark is the mark of level A: xmltv_ns with a season and an episode number (09 7.1), without
// white space; false otherwise.
func nsMark(ns string) (string, bool) {
	ns = strings.Join(strings.Fields(ns), "")
	parts := strings.Split(ns, ".")
	if len(parts) < 2 || !nsNumber(parts[0]) || !nsNumber(parts[1]) {
		return "", false
	}
	return ns, true
}

// nsNumber reports whether one part of xmltv_ns holds a number: "4" or "4/10".
func nsNumber(s string) bool {
	s, _, _ = strings.Cut(s, "/")
	n, err := strconv.Atoi(s)
	return err == nil && n >= 0 && n <= 9999
}

// progIDMark is the mark of level B: a dd_progid with an episode part (EP…, 09 7.1); false
// otherwise.
func progIDMark(id string) (string, bool) {
	id = strings.TrimSpace(id)
	return id, strings.HasPrefix(id, "EP") && len(id) > 2
}

// episodeMarks are the marks of a programme a rule compares (09 7.1): levels A and B always, C and
// D only with the switches. Every mark is compared within its system and source only.
func episodeMarks(p Programme, onscreen, subtitle bool) []episodeMark {
	var out []episodeMark
	if ns, ok := nsMark(p.EpisodeNS); ok {
		out = append(out, episodeMark{systemNS, ns})
	}
	if id, ok := progIDMark(p.ExtID); ok {
		out = append(out, episodeMark{systemProgID, id})
	}
	if v := strings.TrimSpace(p.Onscreen); onscreen && v != "" {
		out = append(out, episodeMark{systemOnscreen, v})
	}
	if v := strings.TrimSpace(p.Subtitle); subtitle && v != "" {
		out = append(out, episodeMark{systemSubtitle, v})
	}
	return out
}

// reliable reports whether a programme has a mark of level A or B (09 7.1).
func reliable(p Programme) bool {
	_, a := nsMark(p.EpisodeNS)
	_, b := progIDMark(p.ExtID)
	return a || b
}

// episodeMark is one mark of an episode.
type episodeMark struct{ system, value string }

// markKey is a mark within its source.
type markKey struct {
	source int64
	episodeMark
}
