package dvr

import (
	"context"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The internals the expand tests of package dvr_test (TestDvrExpand…) call: the seams of the rules
// are unexported, the service of P3 calls them.

// ExpandRule plans one rule as the request that creates or changes it does.
func (s *Service) ExpandRule(ctx context.Context, ruleID string) error {
	return s.expandRule(ctx, ruleID)
}

// PlanRule is the plan of the stored rule ruleID at now without writing (the preview).
func (s *Service) PlanRule(ctx context.Context, ruleID string, now time.Time) (RulePlan, error) {
	row, err := s.read.DvxRule(ctx, ruleID)
	if err != nil {
		return RulePlan{}, err
	}
	return s.planRule(ctx, s.read, ruleOf(row), now)
}

// PlanDraft is the plan of a rule that is not stored (ID "").
func (s *Service) PlanDraft(ctx context.Context, r Rule, now time.Time) (RulePlan, error) {
	return s.planRule(ctx, s.read, r, now)
}

// RememberEpisode stores the episode of the recording in the memory of its rule.
func (s *Service) RememberEpisode(ctx context.Context, recordingID string, now time.Time) error {
	row, err := s.read.DvpGet(ctx, recordingID)
	if err != nil {
		return err
	}
	return s.tx(ctx, func(q *liveq.Queries) error { return rememberEpisode(ctx, q, row, now) })
}

// RetireKey hands the key of an ended appointment back.
func (s *Service) RetireKey(ctx context.Context, recordingID string) error {
	return s.tx(ctx, func(q *liveq.Queries) error { return retireKey(ctx, q, recordingID) })
}

// RuleKey is the key of an appointment (RD-09).
func RuleKey(k RuleKind, loc *time.Location, sourceID int64, p Programme, coreStart time.Time) string {
	return ruleKey(k, loc, sourceID, p, coreStart)
}

// LocalStart is the start of a recurring appointment on the local date of day.
func LocalStart(day time.Time, minute int, loc *time.Location) (time.Time, bool) {
	return localStart(day, minute, loc)
}

// StoredRule is the stored rule ruleID.
func (s *Service) StoredRule(ctx context.Context, ruleID string) (Rule, error) {
	row, err := s.read.DvxRule(ctx, ruleID)
	if err != nil {
		return Rule{}, err
	}
	return ruleOf(row), nil
}

// RollRule carries the change of the stored rule from cur to its appointments, as the transaction of
// the change does.
func (s *Service) RollRule(ctx context.Context, cur Rule) ([]string, error) {
	r, err := s.StoredRule(ctx, cur.ID)
	if err != nil {
		return nil, err
	}
	var out []string
	err = s.tx(ctx, func(q *liveq.Queries) error {
		var err error
		out, err = s.rollRule(ctx, q, cur, r, s.o.Clock.Now())
		return err
	})
	return out, err
}
