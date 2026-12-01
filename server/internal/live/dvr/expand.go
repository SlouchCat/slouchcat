package dvr

import (
	"context"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The appointments of the rules (stage 6, P4; 11-dvr.md 2.1, 3.5; plan of stage 6 U-5). This file
// holds the seams of the first commit of P3; P4 fills the bodies and drops the line var _ below.

// The seams that are not called yet.
var (
	_ = (*Service).expandRule
	_ = (*Service).planRule
)

// Expand is the job livetv.dvr.expand (key dvr-expand): the appointments of every active rule. It
// runs after livetv.epg.reconcile, daily, and never at the same time as reconcile (rulesMu, Z-24).
func (s *Service) Expand(ctx context.Context) error {
	s.rulesMu.Lock()
	defer s.rulesMu.Unlock()
	return nil
}

// ExpandProfile plans the active rules of the profile again (the right «Aufnahmen» came back, 11
// 2.1).
func (s *Service) ExpandProfile(ctx context.Context, accountID, profileID int64) error { return nil }

// ExpandChannel plans the rules that may use the channel again (the channel is visible again: enabled
// again or found again, 11 2.1, catalog.OnChannelChange).
func (s *Service) ExpandChannel(ctx context.Context, channelID int64) error { return nil }

// expandRule writes the plan of the rule in one write transaction that reads updated_at and state
// of the rule anew (M-6): new appointments, the scheduled ones that no longer fit removed, every
// write only WHERE state = 'scheduled'. The service calls it in the request that creates or changes
// a rule.
func (s *Service) expandRule(ctx context.Context, ruleID string) error { return nil }

// planRule computes what r plans at now without writing, reading the memory and the appointments of
// the rule through q: expandRule writes it, the preview (LD-02, LD-03) shows it. r may be a rule that
// is not stored yet (ID "").
func (s *Service) planRule(ctx context.Context, q *liveq.Queries, r Rule, now time.Time) (RulePlan, error) {
	return RulePlan{}, nil
}
