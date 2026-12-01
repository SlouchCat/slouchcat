package dvr

import (
	"context"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The memory of the episodes of a rule (live_rule_episodes, 11 2.4; interpretation Z-4). This file
// holds the seam of the first commit of P3; P4 fills the body and drops the line var _ below.

// The seam that is not called yet.
var _ = rememberEpisode

// rememberEpisode stores the episode of rec, an appointment of a rule that ended completed, in the
// memory of its rule in the transaction of q: level A and B always, C and D only with the switch of
// the rule, each with its system and the source of rec. Without a mark it stores nothing.
func rememberEpisode(ctx context.Context, q *liveq.Queries, rec liveq.LiveRecording, now time.Time) error {
	return nil
}
