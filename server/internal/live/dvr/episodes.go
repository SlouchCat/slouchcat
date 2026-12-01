package dvr

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The memory of the episodes of a rule (live_rule_episodes, 11 2.4; interpretation Z-4).

// The seam P5 calls in the end path of the planner (Z-4); it drops this line.
var _ = rememberEpisode

// rememberEpisode stores the episode of rec, an appointment of a rule that ended completed, in the
// memory of its rule in the transaction of q: level A and B always, C and D only with the switch of
// the rule, each with its system and the source of rec. Without a mark, a source or a rule it stores
// nothing. The caller calls it only for an appointment that ended completed (Z-4), in the transaction
// that ends it, so rec may still carry the state before.
func rememberEpisode(ctx context.Context, q *liveq.Queries, rec liveq.LiveRecording, now time.Time) error {
	if rec.Kind != KindRule || !rec.RuleID.Valid || !rec.EpgSourceID.Valid {
		return nil
	}
	m, err := q.DvxRuleMatch(ctx, rec.RuleID.String)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get live recording rule: %w", err)
	}
	p := Programme{TitleNorm: rec.ProgTitleNorm.String, Subtitle: rec.ProgSubtitle.String, EpisodeNS: rec.ProgEpisodeNs.String,
		Onscreen: rec.ProgEpisodeOnscreen.String, ExtID: rec.ProgExtID.String}
	for _, mk := range episodeMarks(p, m.MatchOnscreen == 1, m.MatchSubtitle == 1) {
		if err := q.DvxRemember(ctx, liveq.DvxRememberParams{RuleID: rec.RuleID.String, EpgSourceID: rec.EpgSourceID.Int64,
			System: mk.system, Value: mk.value, Now: now.UnixMilli()}); err != nil {
			return fmt.Errorf("remember live recording episode: %w", err)
		}
	}
	return nil
}

// memoryOf is the memory of the episodes of a rule.
func memoryOf(ctx context.Context, q *liveq.Queries, ruleID string) (map[markKey]bool, error) {
	out := map[markKey]bool{}
	if ruleID == "" {
		return out, nil
	}
	rows, err := q.DvxMemory(ctx, ruleID)
	if err != nil {
		return nil, fmt.Errorf("list live rule episodes: %w", err)
	}
	for _, r := range rows {
		out[markKey{r.EpgSourceID, episodeMark{r.System, r.Value}}] = true
	}
	return out, nil
}
