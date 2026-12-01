package dvr

import (
	"context"
	"fmt"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The retention (11 8.2, A-4, E-28-47 (a), LTV-019.14, .18): the only automatic deletion of
// recordings. A recording goes when the period its profile chose (7, 14, 30 or 90 days after its
// end) is over, or (stage 6) when it is older than the last N of its rule («Behalte die letzten N»,
// interpretation Z-11); never a kept, a running or a waiting one, never one that a live session
// plays, and never because a quota or a location is full. The suggestion of the administration is
// only a prefill: without a stored period and without N nothing goes (factory: 0 deletions). Both
// only set deleting and queue livetv.dvr.purge; the files go with the purge (rule 13).

// Retention moves the recordings whose period is over and those of a rule beyond its N to deleting
// and queues the purge; it answers their number.
func (s *Service) Retention(ctx context.Context) (int, error) {
	now := s.o.Clock.Now().UnixMilli()
	n, err := s.write.DvpRetention(ctx, now)
	if err != nil {
		return 0, fmt.Errorf("live recording retention: %w", err)
	}
	k, err := s.write.DvkKeepLast(ctx, liveq.DvkKeepLastParams{Now: now})
	if err != nil {
		return 0, fmt.Errorf("live recording retention of the rules: %w", err)
	}
	if n+k > 0 {
		s.enqueuePurge(ctx)
	}
	return int(n + k), nil
}

// keepLast applies «Behalte die letzten N» of one rule after one of its recordings ended (11 8.2).
func (s *Service) keepLast(ctx context.Context, ruleID string) {
	n, err := s.write.DvkKeepLast(ctx, liveq.DvkKeepLastParams{Now: s.o.Clock.Now().UnixMilli(), RuleID: ruleID})
	if err != nil {
		s.o.Logger.WarnContext(ctx, "live recording retention of a rule", "rule_id", ruleID, "err", err)
		return
	}
	if n > 0 {
		s.enqueuePurge(ctx)
	}
}

// ended writes the end state of row through write in one write transaction, and for an
// appointment of a rule in the same transaction what that end means for the rule (ruleEnded). After
// the commit a recording of a rule with data applies the N of its rule. It answers the rows write
// changed.
func (s *Service) ended(ctx context.Context, row liveq.LiveRecording, state string, write func(q *liveq.Queries) (int64, error)) (int64, error) {
	var n int64
	err := s.tx(ctx, func(q *liveq.Queries) error {
		var err error
		if n, err = write(q); err != nil || n == 0 {
			return err
		}
		return ruleEnded(ctx, q, row, state, s.o.Clock.Now())
	})
	if err != nil {
		return 0, err
	}
	if n == 1 && row.RuleID.Valid && (state == StateCompleted || state == StateIncomplete) {
		s.keepLast(ctx, row.RuleID.String)
	}
	return n, nil
}

// ruleEnded is the end of an appointment of a rule in the transaction of q that ended it in state:
// completed puts its episode into the memory of the rule (Z-4), failed and incomplete hand its key
// back (Z-3), so a later airing of the episode is planned (11 2.4). Other kinds and states change
// nothing. row may still carry the state before the end.
func ruleEnded(ctx context.Context, q *liveq.Queries, row liveq.LiveRecording, state string, now time.Time) error {
	if row.Kind != KindRule {
		return nil
	}
	switch state {
	case StateCompleted:
		return rememberEpisode(ctx, q, row, now)
	case StateFailed, StateIncomplete:
		return retireKey(ctx, q, row.ID)
	}
	return nil
}
