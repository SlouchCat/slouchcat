package api

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store"
)

// liveRuleFake stands in for LiveRuleService until package P3 of stage 6 builds the rules in
// package live/dvr; package P7 wires the real service and deletes this file (plan of stage 6). It
// keeps its rules in memory and decides like the contract says: the right «Aufnahmen» of the
// session first (model.Session.LiveRights, which package auth fills), then the ownership; a foreign
// rule, an unknown one and every request without the right are the same model.ErrNotFound. The
// primary profile reads the rules of a profile of its account with an age limit only with its own
// «Live-TV» and never changes them (E-28-43 (B)). liveRuleFakeRef is a programme with an episode
// mark on channel 1, liveRuleFakePastRef one that is over, liveRuleFakeNoEPGRef one on channel 2
// without programme data; every other programme is unknown.
type liveRuleFake struct {
	db *store.DB

	mu    sync.Mutex
	now   func() time.Time
	rules map[string]*liveRuleFakeRow
	seq   int
}

// liveRuleFakeRow is a rule with its owner and its idempotency key (RD-10).
type liveRuleFakeRow struct {
	rule       model.LiveRule
	profileID  int64
	accountID  int64
	ageLimited bool
	key        string
}

// The programmes of the fake.
const (
	liveRuleFakeRef      = "1-1893456000000-0a1b2c3d" // channel 1, 1 January 2030 00:00 UTC
	liveRuleFakePastRef  = "1-1577836800000-0a1b2c3d" // channel 1, 1 January 2020
	liveRuleFakeNoEPGRef = "2-1893456000000-0a1b2c3d" // channel 2 without programme data
	liveRuleFakeTitle    = "Testserie Beta"
	liveRuleFakeTZ       = "Europe/Zurich"
)

func newLiveRuleFake(db *store.DB) *liveRuleFake {
	return &liveRuleFake{db: db, now: func() time.Time { return time.UnixMilli(1_890_000_000_000) }, rules: map[string]*liveRuleFakeRow{}}
}

// profileOf reads the account and the age limit of a profile as package auth does.
func (f *liveRuleFake) profileOf(ctx context.Context, profileID int64) (accountID int64, ageLimited, ok bool) {
	var pMax, aMax int
	err := f.db.Read.QueryRowContext(ctx, `SELECT p.account_id, p.max_rating, a.max_rating FROM profiles p JOIN accounts a ON a.id = p.account_id
		WHERE p.id = ?`, profileID).Scan(&accountID, &pMax, &aMax)
	if err != nil {
		return 0, false, false
	}
	return accountID, model.AgeLimited(pMax, aMax), true
}

// seed stores a rule of a profile as the service would have left it and returns its id.
func (f *liveRuleFake) seed(ctx context.Context, profileID int64, c model.LiveRuleCreate) string {
	accountID, limited, _ := f.profileOf(ctx, profileID)
	f.mu.Lock()
	defer f.mu.Unlock()
	row := f.newRow(c, profileID, accountID, limited)
	return row.rule.ID
}

// keyOf is the idempotency key of a request (07 3.9 live_recording_rules_once, _recurring_once).
func keyOf(profileID int64, r model.LiveRule) string {
	if r.Kind == model.LiveRuleSeries {
		return fmt.Sprintf("s/%d/%s/%d", profileID, r.Name, r.ChannelID)
	}
	return fmt.Sprintf("r/%d/%d/%v/%s/%d", profileID, r.ChannelID, r.Weekdays, r.StartLocal, r.DurationMinutes)
}

// ruleOf builds the rule of a valid request.
func (f *liveRuleFake) ruleOf(c model.LiveRuleCreate) model.LiveRule {
	r := model.LiveRule{Kind: c.Kind, State: model.LiveRuleActive, TZ: liveRuleFakeTZ, Weekdays: c.Weekdays, KeepLast: deref(c.KeepLast),
		RetentionDays: deref(c.RetentionDays), FirstRunDetectable: true, EpisodesDetectable: c.Kind == model.LiveRuleSeries}
	if c.Kind == model.LiveRuleSeries {
		r.Name, r.AllChannels, r.MatchOnscreen, r.MatchSubtitle = liveRuleFakeTitle, c.AllChannels, c.MatchOnscreen, c.MatchSubtitle
		r.WindowFrom, r.WindowTo, r.FirstRunOnly = c.WindowFrom, c.WindowTo, c.FirstRunOnly
		r.PreMinutes, r.PostMinutes = 2, 10 // the defaults of the administration (Z-9)
		if !c.AllChannels {
			r.ChannelID, r.ChannelName = liveChannel1, "Fiktiv Eins"
		}
	} else {
		r.Name, r.ChannelID, r.ChannelName, r.StartLocal, r.DurationMinutes = c.Name, c.ChannelID, "Fiktiv Eins", c.StartLocal, c.DurationMinutes
	}
	if c.PreMinutes != nil {
		r.PreMinutes = *c.PreMinutes
	}
	if c.PostMinutes != nil {
		r.PostMinutes = *c.PostMinutes
	}
	return r
}

func (f *liveRuleFake) newRow(c model.LiveRuleCreate, profileID, accountID int64, limited bool) *liveRuleFakeRow {
	f.seq++
	r := f.ruleOf(c)
	r.ID = fmt.Sprintf("01JFAKERVXE%015d", f.seq)
	r.UpdatedAt = f.now()
	row := &liveRuleFakeRow{rule: r, profileID: profileID, accountID: accountID, ageLimited: limited, key: keyOf(profileID, r)}
	f.rules[r.ID] = row
	return row
}

// visible reports whether the session sees the rule and whether only as the primary profile.
func (f *liveRuleFake) visible(session model.Session, row *liveRuleFakeRow) (ok, asPrimary bool) {
	rights := session.LiveRights()
	switch {
	case row.profileID == session.Profile.ID:
		return rights.Recordings, false
	case session.IsPrimary() && row.accountID == session.Account.ID && row.ageLimited:
		return rights.TV, true
	}
	return false, false
}

// view returns the rule as the session sees it, with the actions decided for it.
func (f *liveRuleFake) view(row *liveRuleFakeRow, asPrimary, detail bool) model.LiveRule {
	out := row.rule
	out.Actions = model.LiveRuleActions{Edit: true, Delete: true, ClearEpisodes: out.Kind == model.LiveRuleSeries && out.EpisodesDetectable}
	if asPrimary {
		out.Actions = model.LiveRuleActions{}
		out.OwnedBy = &model.LiveRecordingOwner{ProfileID: row.profileID, ProfileName: fmt.Sprintf("Profil %d", row.profileID)}
	}
	if detail {
		out.Upcoming, out.Skipped = []model.LiveRecordingBrief{}, []model.LiveRuleSkipped{}
	}
	return out
}

// own returns a rule the session may change; everything else is model.ErrNotFound.
func (f *liveRuleFake) own(session model.Session, ruleID string) (*liveRuleFakeRow, error) {
	row := f.rules[ruleID]
	if row == nil || row.profileID != session.Profile.ID || !session.LiveRights().Recordings {
		return nil, model.ErrNotFound
	}
	return row, nil
}

// programme resolves the programme of a series as the guide would.
func programmeOf(ref string) error {
	switch ref {
	case liveRuleFakeRef:
		return nil
	case liveRuleFakePastRef:
		return model.ErrLiveProgrammePast
	case liveRuleFakeNoEPGRef:
		return model.ErrLiveNoEPG
	}
	return model.ErrNotFound
}

// checked is the order of the contract for a create or preview: the right, the shape, the
// programme of a series.
func checked(session model.Session, c model.LiveRuleCreate) error {
	if !session.LiveRights().Recordings {
		return model.ErrNotFound
	}
	if err := c.Validate(); err != nil {
		return err
	}
	if c.Kind == model.LiveRuleSeries {
		return programmeOf(c.ProgrammeRef)
	}
	if c.ChannelID != liveChannel1 && c.ChannelID != liveChannel2 {
		return model.ErrNotFound
	}
	return nil
}

func (f *liveRuleFake) Rules(ctx context.Context, session model.Session, q model.LiveRuleQuery) (model.LiveRulePage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if q.ProfileID != 0 {
		accountID, limited, ok := f.profileOf(ctx, q.ProfileID)
		if !ok || !session.IsPrimary() || accountID != session.Account.ID || !limited || !session.LiveRights().TV {
			return model.LiveRulePage{}, model.ErrNotFound
		}
	} else if !session.LiveRights().Recordings {
		return model.LiveRulePage{}, model.ErrNotFound
	}
	if err := q.Validate(); err != nil {
		return model.LiveRulePage{}, err
	}
	owner := session.Profile.ID
	if q.ProfileID != 0 {
		owner = q.ProfileID
	}
	var items []model.LiveRule
	for _, row := range f.rules {
		if row.profileID == owner && (q.Kind == "" || row.rule.Kind == q.Kind) {
			items = append(items, f.view(row, q.ProfileID != 0, false))
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	page := model.LiveRulePage{Total: len(items), Offset: q.Offset}
	if q.Offset < len(items) {
		page.Items = items[q.Offset:min(len(items), q.Offset+q.Limit)]
	}
	return page, nil
}

func (f *liveRuleFake) Preview(_ context.Context, session model.Session, ruleID string, c model.LiveRuleCreate) (model.LiveRulePreview, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if ruleID != "" {
		row, err := f.own(session, ruleID)
		if err != nil {
			return model.LiveRulePreview{}, err
		}
		if c.Kind != row.rule.Kind {
			return model.LiveRulePreview{}, (&model.ValidationError{}).Add("kind", "not_allowed")
		}
		if c.Kind == model.LiveRuleSeries && c.ProgrammeRef == "" {
			c.ProgrammeRef = liveRuleFakeRef
		}
	}
	if err := checked(session, c); err != nil {
		return model.LiveRulePreview{}, err
	}
	start := time.UnixMilli(1_893_456_000_000)
	size := int64(3_000_000_000)
	out := model.LiveRulePreview{EpisodesDetectable: c.Kind == model.LiveRuleSeries, FirstRunDetectable: true,
		Channels: []model.LiveRuleChannel{{ID: liveChannel1, Name: "Fiktiv Eins"}},
		Upcoming: []model.LiveRulePreviewItem{{Start: start, End: start.Add(time.Hour), ChannelID: liveChannel1, ChannelName: "Fiktiv Eins",
			Title: liveRuleFakeTitle, Subtitle: "Folge Eins", Episode: &model.LiveRuleEpisode{Label: "S1 F1", Reliable: true}, ExpectedBytes: &size}},
		Skipped: []model.LiveRuleSkipped{{Programme: model.LiveProgrammeBrief{Ref: liveRuleFakeRef, Title: liveRuleFakeTitle, Start: start.Add(time.Hour)},
			ChannelID: liveChannel2, ChannelName: "Fiktiv Zwei", Reason: model.LiveRuleSkipOtherChannel}},
		Warnings: []model.LiveWarning{{Kind: model.LiveWarnDSTGap, Severity: model.LiveWarnInfo}}}
	if ruleID != "" && c.KeepLast != nil {
		drops := 2
		out.DropsOnKeepLast = &drops
	}
	return out, nil
}

func (f *liveRuleFake) Create(ctx context.Context, session model.Session, c model.LiveRuleCreate) (model.LiveRuleCreated, error) {
	if err := checked(session, c); err != nil {
		return model.LiveRuleCreated{}, err
	}
	accountID, limited, _ := f.profileOf(ctx, session.Profile.ID)
	f.mu.Lock()
	defer f.mu.Unlock()
	key := keyOf(session.Profile.ID, f.ruleOf(c))
	for _, row := range f.rules {
		if row.key == key {
			return model.LiveRuleCreated{Rule: f.view(row, false, true)}, nil
		}
	}
	row := f.newRow(c, session.Profile.ID, accountID, limited)
	return model.LiveRuleCreated{Rule: f.view(row, false, true), Created: true}, nil
}

func (f *liveRuleFake) Rule(_ context.Context, session model.Session, ruleID string) (model.LiveRule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	row := f.rules[ruleID]
	if row == nil {
		return model.LiveRule{}, model.ErrNotFound
	}
	ok, asPrimary := f.visible(session, row)
	if !ok {
		return model.LiveRule{}, model.ErrNotFound
	}
	return f.view(row, asPrimary, true), nil
}

func (f *liveRuleFake) Update(_ context.Context, session model.Session, ruleID string, u model.LiveRuleUpdate) (model.LiveRule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	row, err := f.own(session, ruleID)
	if err != nil {
		return model.LiveRule{}, err
	}
	if err := u.Validate(row.rule.Kind); err != nil {
		return model.LiveRule{}, err
	}
	if u.UpdatedAt != nil && !u.UpdatedAt.Equal(row.rule.UpdatedAt) {
		return model.LiveRule{}, &model.LiveRuleConflictError{Reason: model.LiveConflictRecordingChanged, UpdatedAt: row.rule.UpdatedAt}
	}
	next := row.rule
	if u.Name != nil {
		next.Name = *u.Name
	}
	if u.StartLocal != nil {
		next.StartLocal = *u.StartLocal
	}
	if u.DurationMinutes != nil {
		next.DurationMinutes = *u.DurationMinutes
	}
	if u.Weekdays != nil {
		next.Weekdays = slices.Clone(*u.Weekdays)
	}
	if u.KeepLast != nil {
		next.KeepLast = *u.KeepLast
	}
	if u.AllChannels != nil {
		next.AllChannels = *u.AllChannels
	}
	key := keyOf(row.profileID, next)
	for id, other := range f.rules {
		if id != ruleID && other.key == key {
			return model.LiveRule{}, &model.LiveRuleConflictError{Reason: model.LiveConflictRuleExists, RuleID: id}
		}
	}
	next.UpdatedAt = row.rule.UpdatedAt.Add(time.Second)
	row.rule, row.key = next, key
	return f.view(row, false, true), nil
}

func (f *liveRuleFake) Delete(_ context.Context, session model.Session, ruleID string, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, err := f.own(session, ruleID); err != nil {
		return err
	}
	delete(f.rules, ruleID)
	return nil
}

func (f *liveRuleFake) ClearEpisodes(_ context.Context, session model.Session, ruleID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, err := f.own(session, ruleID)
	return err
}
