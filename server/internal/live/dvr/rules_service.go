package dvr

import (
	"context"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// RuleService is the series and recurring recordings of the viewers (api.LiveRuleService, stage 6,
// 08 2.5) on the recording service: its operations have the names of those of the recordings, so
// they sit on a type of their own. Main hands Service.Rules() to the API (P7).
type RuleService struct{ s *Service }

// Rules returns the rule service of s.
func (s *Service) Rules() RuleService { return RuleService{s: s} }

// Rules answers one page of the own rules or, with q.ProfileID, of a profile of the account with an
// age limit for the primary profile (read only).
func (r RuleService) Rules(ctx context.Context, session model.Session, q model.LiveRuleQuery) (model.LiveRulePage, error) {
	return r.s.rules(ctx, session, q)
}

// Preview answers what a rule would plan; it stores nothing.
func (r RuleService) Preview(ctx context.Context, session model.Session, ruleID string, c model.LiveRuleCreate) (model.LiveRulePreview, error) {
	return r.s.previewRule(ctx, session, ruleID, c)
}

// Create stores a rule and plans its appointments; Created false when the same rule existed.
func (r RuleService) Create(ctx context.Context, session model.Session, c model.LiveRuleCreate) (model.LiveRuleCreated, error) {
	return r.s.createRule(ctx, session, c)
}

// Rule answers a rule with its appointments and the airings it skips.
func (r RuleService) Rule(ctx context.Context, session model.Session, ruleID string) (model.LiveRule, error) {
	return r.s.rule(ctx, session, ruleID)
}

// Update changes an own rule and its scheduled appointments.
func (r RuleService) Update(ctx context.Context, session model.Session, ruleID string, u model.LiveRuleUpdate) (model.LiveRule, error) {
	return r.s.updateRule(ctx, session, ruleID, u)
}

// Delete ends an own rule; deleteRecordings also deletes its ended recordings.
func (r RuleService) Delete(ctx context.Context, session model.Session, ruleID string, deleteRecordings bool) error {
	return r.s.deleteRule(ctx, session, ruleID, deleteRecordings)
}

// ClearEpisodes empties the memory of the episodes of an own rule.
func (r RuleService) ClearEpisodes(ctx context.Context, session model.Session, ruleID string) error {
	return r.s.clearEpisodes(ctx, session, ruleID)
}
