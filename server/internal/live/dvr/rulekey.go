package dvr

import (
	"context"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The key of an appointment of a rule (live_recordings.rule_key, RD-09; interpretations Z-2, Z-3,
// X-1, X-9). This file holds the seams of the first commit of P3; P4 fills the bodies and drops the
// line var _ below.

// The seams that are not called yet.
var (
	_ = ruleKey
	_ = retireKey
)

// ruleKey is the key of an appointment of a rule of kind k, built from marks that survive a move
// and without the channel: a series ext:<source>:<ext id> (level B), else ns:<source>:<episode ns>
// (level A), else t:<title checksum>:<local date>T<local start minute> of p.Start in loc; a
// recurring rule d:<local date> of coreStart in loc. reconcile and the merge set it anew in the same
// transaction (RD-09).
func ruleKey(k RuleKind, loc *time.Location, sourceID int64, p Programme, coreStart time.Time) string {
	return ""
}

// retireKey hands the key of an appointment that ended failed or incomplete back (Z-3): it becomes
// r:<id> in the transaction of q, so a later airing of the episode is planned (11 2.4).
func retireKey(ctx context.Context, q *liveq.Queries, recordingID string) error { return nil }
