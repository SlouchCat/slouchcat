package api

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store"
)

// liveRecordingFake stands in for the services of stage 5 (LiveRecordingService,
// ProfileLiveUsageService, LiveRecordingStorageService, LiveRecordingAdmin) until package P5 builds
// the planner and the access, P3 the location «Aufnahmen» and P10 the update impact; package P12
// wires the real services and deletes this file (plan of stage 5, R-9). It keeps its rows in
// memory and decides like the contract says: the right «Aufnahmen» of the session first
// (model.Session.LiveRights, which package auth fills), then the ownership; a foreign row, an
// unknown one and every request without the right are the same model.ErrNotFound. The primary
// profile reaches the recordings of a profile of its account with an age limit (A-12): read,
// measure, delete, never edit or stop; their appointments only read and only with its own
// «Live-TV». The fixture channels 1 and 2 are visible, liveFakeProgrammeRef is a programme of
// channel 1 and liveFakePastRef one that is over.
type liveRecordingFake struct {
	db *store.DB

	mu   sync.Mutex
	now  func() time.Time
	rows map[string]*liveFakeRow
	seq  int
	// Switches of the test: a full quota or a missing location refuses instant recordings, and the
	// recordings that would block an update.
	quotaFull, storageMissing, storageFull bool
	impact                                 model.LiveUpdateImpact
	orphans                                int
	sandbox                                bool
	// locations: the location «Aufnahmen» is set up and getLiveStorage lists it (an active and a
	// read_only one with the use of one account); without it Storage answers nothing, so the tests of
	// the location «Timeshift» on the shared fixture see their one location only.
	locations bool
}

// liveFakeRow is a row with its owner.
type liveFakeRow struct {
	rec        model.LiveRecording
	profileID  int64
	accountID  int64
	ageLimited bool
	key        string // the idempotency key (RD-10)
}

// The programmes and the location of the fake.
const (
	liveFakeProgrammeRef = "1-1893456000000-0a1b2c3d" // channel 1, 1 January 2030 00:00 UTC
	liveFakePastRef      = "1-1577836800000-0a1b2c3d" // channel 1, 1 January 2020
	liveFakeRecordings   = "/cache/live/recordings"
	liveFakeOtherRecs    = "/mnt/fiktiv-nas/aufnahmen"
	liveFakeQuota        = int64(20_000_000_000)
)

func newLiveRecordingFake(db *store.DB) *liveRecordingFake {
	return &liveRecordingFake{db: db, now: time.Now, rows: map[string]*liveFakeRow{}}
}

// wire sets the fake as the services of stage 5 in o.
func (f *liveRecordingFake) wire(o *Options) {
	o.LiveRecordings, o.ProfileLiveUsage, o.LiveRecordingStorage, o.LiveRecordingAdmin = f, f, f, f
}

// profileOf reads the account and the age limit of a profile as package auth does; ok is false
// for an unknown profile.
func (f *liveRecordingFake) profileOf(ctx context.Context, profileID int64) (accountID int64, ageLimited, ok bool) {
	var pMax, aMax int
	err := f.db.Read.QueryRowContext(ctx, `SELECT p.account_id, p.max_rating, a.max_rating FROM profiles p JOIN accounts a ON a.id = p.account_id
		WHERE p.id = ?`, profileID).Scan(&accountID, &pMax, &aMax)
	if err != nil {
		return 0, false, false
	}
	return accountID, model.AgeLimited(pMax, aMax), true
}

// visible reports whether the session sees the row and whether only as the primary profile of the
// account on a profile with an age limit (A-12).
func (f *liveRecordingFake) visible(session model.Session, r *liveFakeRow) (ok, asPrimary bool) {
	rights := session.LiveRights()
	switch {
	case r.profileID == session.Profile.ID:
		return rights.Recordings, false
	case session.IsPrimary() && r.accountID == session.Account.ID && r.ageLimited:
		appointment := r.rec.State == model.LiveRecStateScheduled || r.rec.State == model.LiveRecStateSuspended
		return !appointment || rights.TV, true
	}
	return false, false
}

// view returns the row as the session sees it: the actions decided for it and no progress of
// another profile (DR-21).
func (f *liveRecordingFake) view(session model.Session, r *liveFakeRow, asPrimary bool) model.LiveRecording {
	out := r.rec
	out.Actions = model.LiveRecordingActions{}
	running := out.State == model.LiveRecStateRecording || out.State == model.LiveRecStateGap || out.State == model.LiveRecStateWaiting
	appointment := out.State == model.LiveRecStateScheduled
	if asPrimary {
		out.Progress = nil
		out.OwnedBy = &model.LiveRecordingOwner{ProfileID: r.profileID, ProfileName: fmt.Sprintf("Profil %d", r.profileID)}
		if !appointment && out.State != model.LiveRecStateSuspended {
			out.Actions.Play = session.LiveRights().TV && !out.FilesMissing
			out.Actions.Delete = !running
		}
		return out
	}
	out.Actions = model.LiveRecordingActions{Play: !appointment && !out.FilesMissing, Resume: out.Progress != nil, Delete: !running,
		Stop: running, Edit: appointment, Retention: !appointment && !running}
	return out
}

func (f *liveRecordingFake) Recordings(ctx context.Context, session model.Session, q model.LiveRecordingQuery) (model.LiveRecordingPage, error) {
	rights := session.LiveRights()
	if q.ProfileID == 0 && !rights.Recordings {
		return model.LiveRecordingPage{}, model.ErrNotFound
	}
	if q.ProfileID != 0 {
		account, limited, ok := f.profileOf(ctx, q.ProfileID)
		if !ok || !rights.ProfileRecordings || account != session.Account.ID || !limited || q.ProfileID == session.Profile.ID ||
			(q.View == model.LiveRecViewUpcoming && !rights.TV) {
			return model.LiveRecordingPage{}, model.ErrNotFound
		}
	}
	owner := session.Profile.ID
	if q.ProfileID != 0 {
		owner = q.ProfileID
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var items []model.LiveRecordingBrief
	var counts model.LiveRecordingCounts
	for _, r := range f.sorted() {
		if r.profileID != owner {
			continue
		}
		appointment := r.rec.State == model.LiveRecStateScheduled || r.rec.State == model.LiveRecStateSuspended
		if (q.View == model.LiveRecViewUpcoming) != appointment {
			continue
		}
		if len(q.States) > 0 && !slices.Contains(q.States, r.rec.State) || len(q.Kinds) > 0 && !slices.Contains(q.Kinds, r.rec.Kind) {
			continue
		}
		counts.All++
		switch r.rec.State {
		case model.LiveRecStateRecording, model.LiveRecStateGap:
			counts.Recording++
		case model.LiveRecStateCompleted:
			counts.Completed++
		case model.LiveRecStateIncomplete:
			counts.Incomplete++
		case model.LiveRecStateFailed:
			counts.Failed++
		}
		items = append(items, f.view(session, r, q.ProfileID != 0).LiveRecordingBrief)
	}
	page := model.LiveRecordingPage{Total: len(items), Offset: q.Offset, Counts: counts}
	if q.Offset < len(items) {
		page.Items = items[q.Offset:min(len(items), q.Offset+q.Limit)]
	}
	return page, nil
}

// sorted lists the rows by creation (the id grows).
func (f *liveRecordingFake) sorted() []*liveFakeRow {
	ids := make([]string, 0, len(f.rows))
	for id := range f.rows {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]*liveFakeRow, 0, len(ids))
	for _, id := range ids {
		out = append(out, f.rows[id])
	}
	return out
}

func (f *liveRecordingFake) Usage(ctx context.Context, session model.Session, profileID int64) (model.LiveRecordingUsage, error) {
	rights := session.LiveRights()
	if profileID == 0 && !rights.Recordings {
		return model.LiveRecordingUsage{}, model.ErrNotFound
	}
	if profileID != 0 {
		account, limited, ok := f.profileOf(ctx, profileID)
		if !ok || !rights.ProfileRecordings || account != session.Account.ID || !limited {
			return model.LiveRecordingUsage{}, model.ErrNotFound
		}
	} else {
		profileID = session.Profile.ID
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	u := model.LiveRecordingUsage{QuotaBytes: liveFakeQuota}
	for _, r := range f.rows {
		switch {
		case r.accountID != session.Account.ID:
		case r.profileID == profileID:
			u.OwnBytes += r.rec.Bytes
		default:
			u.OtherProfilesBytes += r.rec.Bytes
		}
	}
	u.FreeBytes = max(0, u.QuotaBytes-u.OwnBytes-u.OtherProfilesBytes)
	return u, nil
}

// resolve checks a create request after the right: its shape, the channel or programme and the
// time; it returns the brief of the new row and its idempotency key.
func (f *liveRecordingFake) resolve(session model.Session, c model.LiveRecordingCreate) (model.LiveRecordingBrief, string, error) {
	if !session.LiveRights().Recordings {
		return model.LiveRecordingBrief{}, "", model.ErrNotFound
	}
	if err := c.Validate(); err != nil {
		return model.LiveRecordingBrief{}, "", err
	}
	now := f.now()
	b := model.LiveRecordingBrief{Kind: c.Kind, CreatedAt: now, PreMinutes: 2, PostMinutes: 10,
		Retention: model.LiveRecordingRetention{Mode: model.LiveRetentionUnlimited}}
	if c.PreMinutes != nil {
		b.PreMinutes = *c.PreMinutes
	}
	if c.PostMinutes != nil {
		b.PostMinutes = *c.PostMinutes
	}
	if d := c.RetentionDays; d != nil && *d > 0 {
		b.Retention = model.LiveRecordingRetention{Mode: model.LiveRetentionDays, Days: *d}
	}
	switch c.Kind {
	case model.LiveRecordingSingle:
		switch c.ProgrammeRef {
		case liveFakePastRef:
			return b, "", model.ErrLiveProgrammePast
		case liveFakeProgrammeRef:
		default:
			return b, "", model.ErrNotFound
		}
		b.ChannelID, b.ChannelName, b.Title = liveChannel1, "Fiktiv Eins", "Testsendung Alpha"
		b.Start = time.UnixMilli(1893456000000)
		b.End = b.Start.Add(time.Hour)
		b.State = model.LiveRecStateScheduled
		return b, "single/" + c.ProgrammeRef, nil
	case model.LiveRecordingManual:
		if c.ChannelID != liveChannel1 && c.ChannelID != liveChannel2 {
			return b, "", model.ErrNotFound
		}
		if c.PreMinutes == nil {
			b.PreMinutes = 0 // Z-7
		}
		if c.PostMinutes == nil {
			b.PostMinutes = 0
		}
		b.ChannelID, b.ChannelName, b.Title, b.Start, b.End = c.ChannelID, fmt.Sprintf("Fiktiv %d", c.ChannelID), c.Name, c.Start, c.End
		b.State = model.LiveRecStateScheduled
		return b, fmt.Sprintf("manual/%d/%d/%d", c.ChannelID, c.Start.UnixMilli(), c.End.UnixMilli()), nil
	}
	if c.ChannelID != liveChannel1 && c.ChannelID != liveChannel2 {
		return b, "", model.ErrNotFound
	}
	if c.Until != model.LiveUntilStopped { // the fixture channels have no programme data now
		return b, "", model.ErrLiveNoEPG
	}
	b.ChannelID, b.ChannelName, b.Title, b.Start, b.UntilStopped = c.ChannelID, fmt.Sprintf("Fiktiv %d", c.ChannelID), "Sofortaufnahme", now, true
	b.State, b.PreMinutes, b.PostMinutes = model.LiveRecStateRecording, 0, 0
	return b, fmt.Sprintf("instant/%d", c.ChannelID), nil
}

func (f *liveRecordingFake) Preview(_ context.Context, session model.Session, c model.LiveRecordingCreate) (model.LiveRecordingPreview, error) {
	b, _, err := f.resolve(session, c)
	if err != nil {
		return model.LiveRecordingPreview{}, err
	}
	end := b.End
	if b.UntilStopped {
		end = b.Start.Add(4 * time.Hour)
	}
	bytes := int64(end.Sub(b.Start).Seconds() * 8e6 / 8 * 1.05)
	return model.LiveRecordingPreview{Start: b.Start.Add(-time.Duration(b.PreMinutes) * time.Minute),
		End: end.Add(time.Duration(b.PostMinutes) * time.Minute), StartsNow: b.Kind == model.LiveRecordingInstant, ExpectedBytes: &bytes,
		Warnings: []model.LiveWarning{}, Defaults: model.LiveRecordingDefaults{PreMinutes: 2, PostMinutes: 10}}, nil
}

func (f *liveRecordingFake) Create(ctx context.Context, session model.Session, c model.LiveRecordingCreate) (model.LiveRecordingCreated, error) {
	b, key, err := f.resolve(session, c)
	if err != nil {
		return model.LiveRecordingCreated{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.rows {
		if r.profileID == session.Profile.ID && r.key == key {
			return model.LiveRecordingCreated{Recording: f.view(session, r, false), Warnings: []model.LiveWarning{}}, nil
		}
	}
	if b.Kind == model.LiveRecordingInstant {
		switch {
		case f.storageMissing:
			return model.LiveRecordingCreated{}, model.ErrLiveStorageUnavailable
		case f.quotaFull:
			return model.LiveRecordingCreated{}, model.ErrLiveQuotaFull
		case f.storageFull:
			return model.LiveRecordingCreated{}, model.ErrLiveStorageFull
		}
	}
	f.seq++
	b.ID = fmt.Sprintf("01JFAKEREC%016d", f.seq)
	_, limited, _ := f.profileOf(ctx, session.Profile.ID)
	r := &liveFakeRow{rec: model.LiveRecording{LiveRecordingBrief: b, Gaps: []model.LiveRecordingGap{}}, profileID: session.Profile.ID,
		accountID: session.Account.ID, ageLimited: limited, key: key}
	f.rows[b.ID] = r
	return model.LiveRecordingCreated{Recording: f.view(session, r, false), Warnings: []model.LiveWarning{}, Created: true}, nil
}

// find returns a row the session sees, or model.ErrNotFound.
func (f *liveRecordingFake) find(session model.Session, id string) (*liveFakeRow, bool, error) {
	r := f.rows[id]
	if r == nil {
		return nil, false, model.ErrNotFound
	}
	ok, asPrimary := f.visible(session, r)
	if !ok {
		return nil, false, model.ErrNotFound
	}
	return r, asPrimary, nil
}

func (f *liveRecordingFake) Recording(_ context.Context, session model.Session, id string) (model.LiveRecording, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, asPrimary, err := f.find(session, id)
	if err != nil {
		return model.LiveRecording{}, err
	}
	return f.view(session, r, asPrimary), nil
}

func (f *liveRecordingFake) Update(_ context.Context, session model.Session, id string, u model.LiveRecordingUpdate) (model.LiveRecording, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, asPrimary, err := f.find(session, id)
	if err == nil && asPrimary { // the primary profile never changes a row of another profile
		err = model.ErrNotFound
	}
	if err != nil {
		return model.LiveRecording{}, err
	}
	if u.Rev != nil && *u.Rev != r.rec.Rev {
		return model.LiveRecording{}, &model.LiveRecordingConflictError{Reason: model.LiveConflictRecordingChanged, Rev: r.rec.Rev}
	}
	if u.Keep != nil && *u.Keep {
		r.rec.Retention = model.LiveRecordingRetention{Mode: model.LiveRetentionKept}
	}
	if u.PreMinutes != nil {
		r.rec.PreMinutes = *u.PreMinutes
	}
	if u.PostMinutes != nil {
		r.rec.PostMinutes = *u.PostMinutes
	}
	r.rec.Rev++
	return f.view(session, r, false), nil
}

func (f *liveRecordingFake) Stop(_ context.Context, session model.Session, id string) (model.LiveRecording, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, asPrimary, err := f.find(session, id)
	if err == nil && asPrimary {
		err = model.ErrNotFound
	}
	if err != nil {
		return model.LiveRecording{}, err
	}
	switch r.rec.State {
	case model.LiveRecStateRecording, model.LiveRecStateGap, model.LiveRecStateWaiting:
		r.rec.State, r.rec.End, r.rec.UntilStopped = model.LiveRecStateCompleted, f.now(), false
		r.rec.Rev++
	case model.LiveRecStateScheduled, model.LiveRecStateSuspended:
		return model.LiveRecording{}, &model.LiveRecordingConflictError{Reason: model.LiveConflictRecordingChanged, Rev: r.rec.Rev}
	}
	return f.view(session, r, false), nil
}

// deleteLocked deletes one row; the caller holds f.mu.
func (f *liveRecordingFake) deleteLocked(session model.Session, id string) error {
	r, asPrimary, err := f.find(session, id)
	if err != nil {
		return err
	}
	if asPrimary && (r.rec.State == model.LiveRecStateScheduled || r.rec.State == model.LiveRecStateSuspended) {
		return model.ErrNotFound // appointments of another profile only read (E-28-43 (B))
	}
	switch r.rec.State {
	case model.LiveRecStateRecording, model.LiveRecStateGap, model.LiveRecStateWaiting:
		return &model.LiveRecordingConflictError{Reason: model.LiveConflictRunning, Rev: r.rec.Rev}
	}
	delete(f.rows, id)
	return nil
}

func (f *liveRecordingFake) Delete(_ context.Context, session model.Session, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.deleteLocked(session, id)
}

func (f *liveRecordingFake) DeleteMany(_ context.Context, session model.Session, ids []string) (model.LiveRecordingsDeleted, error) {
	if !session.LiveRights().Recordings {
		return model.LiveRecordingsDeleted{}, model.ErrNotFound
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := model.LiveRecordingsDeleted{Skipped: []model.LiveRecordingSkipped{}}
	for _, id := range ids {
		var conflict *model.LiveRecordingConflictError
		switch err := f.deleteLocked(session, id); {
		case err == nil:
			out.Deleted++
		case errors.As(err, &conflict):
			out.Skipped = append(out.Skipped, model.LiveRecordingSkipped{ID: id, Reason: model.LiveConflictRunning})
		default:
			out.Skipped = append(out.Skipped, model.LiveRecordingSkipped{ID: id, Reason: "not_found"})
		}
	}
	return out, nil
}

func (f *liveRecordingFake) Warnings(_ context.Context, session model.Session) ([]model.LiveRecordingWarnings, error) {
	if !session.LiveRights().Recordings {
		return nil, model.ErrNotFound
	}
	return []model.LiveRecordingWarnings{}, nil
}

func (f *liveRecordingFake) ProfileRecordings(ctx context.Context, session model.Session, offset, limit int) ([]model.LiveProfileRecordings, int, error) {
	if !session.LiveRights().ProfileRecordings {
		return nil, 0, model.ErrNotFound
	}
	rows, err := f.db.Read.QueryContext(ctx, `SELECT p.id, p.name, p.max_rating, a.max_rating FROM profiles p JOIN accounts a ON a.id = p.account_id
		WHERE p.account_id = ? AND p.id <> ? ORDER BY p.id`, session.Account.ID, session.Profile.ID)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var all []model.LiveProfileRecordings
	for rows.Next() {
		var p model.LiveProfileRecordings
		var pMax, aMax int
		if err := rows.Scan(&p.ProfileID, &p.Name, &pMax, &aMax); err != nil {
			return nil, 0, err
		}
		if !model.AgeLimited(pMax, aMax) {
			continue
		}
		f.mu.Lock()
		scheduled := 0
		for _, r := range f.rows {
			if r.profileID != p.ProfileID {
				continue
			}
			if r.rec.State == model.LiveRecStateScheduled {
				scheduled++
				continue
			}
			p.Count++
			p.Bytes += r.rec.Bytes
		}
		f.mu.Unlock()
		if session.LiveRights().TV {
			p.Scheduled = &scheduled
		}
		all = append(all, p)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if offset >= len(all) {
		return []model.LiveProfileRecordings{}, len(all), nil
	}
	return all[offset:min(len(all), offset+limit)], len(all), nil
}

func (f *liveRecordingFake) ProfileLiveUsage(ctx context.Context, session model.Session, profileID int64) (model.ProfileLiveUsage, error) {
	if !session.IsPrimary() {
		return model.ProfileLiveUsage{}, model.ErrPrimaryProfileRequired
	}
	if account, _, ok := f.profileOf(ctx, profileID); !ok || account != session.Account.ID {
		return model.ProfileLiveUsage{}, model.ErrNotFound
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var u model.ProfileLiveUsage
	for _, r := range f.rows {
		if r.profileID == profileID && r.rec.State != model.LiveRecStateScheduled {
			u.Recordings++
			u.Bytes += r.rec.Bytes
		}
	}
	return u, nil
}

// The location «Aufnahmen» of the fake: one location below the cache and a further candidate.

func (f *liveRecordingFake) location() model.LiveStorageLocation {
	return model.LiveStorageLocation{Role: model.LiveStorageRoleRecordings, Status: model.LiveStorageActive, Path: liveFakeRecordings,
		FSType: "ext4", Health: model.LiveStorageReady, HealthSince: f.now().Add(-time.Hour), LastCheck: f.now(), FreeBytes: 900 << 30,
		TotalBytes: 2 << 40, ReserveBytes: 100 << 30}
}

func (f *liveRecordingFake) Storage(context.Context) (model.LiveStorage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.locations {
		return model.LiveStorage{}, nil
	}
	old := f.location()
	old.Path, old.Status, old.UsedBytes = liveFakeOtherRecs, model.LiveStorageReadOnly, 3<<30
	return model.LiveStorage{Locations: []model.LiveStorageLocation{f.location(), old},
		Orphans:  model.LiveStorageOrphans{RecordingFiles: f.orphans, RecordingBytes: int64(f.orphans) << 20},
		Accounts: []model.LiveStorageAccount{{AccountID: 1, Email: "inhaber@fiktiv.invalid", QuotaBytes: liveFakeQuota, State: model.LiveQuotaOK}}}, nil
}

func (f *liveRecordingFake) Candidates(context.Context) ([]model.LiveStorageCandidate, error) {
	return []model.LiveStorageCandidate{{Path: liveFakeRecordings, FSType: "ext4", Current: true}}, nil
}

func (f *liveRecordingFake) Validate(_ context.Context, path string) (model.LiveStorageValidation, error) {
	if f.sandbox && path != liveFakeRecordings {
		return model.LiveStorageValidation{}, model.ErrSandbox
	}
	if path != liveFakeRecordings && path != liveFakeOtherRecs {
		return model.LiveStorageValidation{}, (&model.ValidationError{}).Add("path", "not_candidate")
	}
	return model.LiveStorageValidation{OK: true, Checks: []model.LiveStorageCheck{{Name: model.LiveStorageCheckWritable, OK: true}}}, nil
}

func (f *liveRecordingFake) SetLocation(ctx context.Context, path, _ string) (model.LiveStorageLocation, error) {
	if _, err := f.Validate(ctx, path); err != nil {
		return model.LiveStorageLocation{}, err
	}
	l := f.location()
	l.Path = path
	return l, nil
}

func (f *liveRecordingFake) SetReserve(context.Context, model.LiveStorageReserveUpdate) (model.LiveStorageLocation, error) {
	return f.location(), nil
}

func (f *liveRecordingFake) SetCap(_ context.Context, capBytes int64) (model.LiveStorageLocation, error) {
	if capBytes < 0 {
		return model.LiveStorageLocation{}, (&model.ValidationError{}).Add("capBytes", "out_of_range")
	}
	l := f.location()
	l.CapBytes = capBytes
	return l, nil
}

func (f *liveRecordingFake) Check(context.Context) (model.LiveStorageLocation, error) {
	return f.location(), nil
}

func (f *liveRecordingFake) Cleanup(context.Context) (model.LiveStorageCleanup, error) {
	return model.LiveStorageCleanup{At: f.now()}, nil
}

func (f *liveRecordingFake) DeleteOrphanRecordingFiles(_ context.Context, confirm int) (model.LiveOrphanRecordingsDeleted, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sandbox {
		return model.LiveOrphanRecordingsDeleted{}, model.ErrSandbox
	}
	if confirm != f.orphans {
		return model.LiveOrphanRecordingsDeleted{}, &model.LiveConflictError{Reason: model.LiveConflictOrphansChanged, Files: f.orphans}
	}
	out := model.LiveOrphanRecordingsDeleted{Files: f.orphans, Bytes: int64(f.orphans) << 20}
	f.orphans = 0
	return out, nil
}

func (f *liveRecordingFake) UpdateImpact(context.Context) (model.LiveUpdateImpact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.impact, nil
}
