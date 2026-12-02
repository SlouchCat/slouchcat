package dvr

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The conflicts and notes of an appointment (11 4, DR-11, LTV-008.13): K-1 quota, K-2 space at the
// location, K-3 the server cap (inputs or the maximum of concurrent recordings), K-4 the channel,
// K-5 the programme, K-7 the single stream mode of the source; and the notes overlap, duplicate and
// time changed. Two recordings at the same time are no conflict. They are computed when an
// appointment is created or changed, after an import (Replan), daily at 04:00 and 10 minutes before
// the start (11 4.3, interpretation Z-23); an appointment that newly gets a conflict sends one bell
// entry (an upsert, RD-25). The answer never names a foreign recording, title or account.

// Bits of live_recordings.conflicts (K-1 to K-5; K-6, the right, never appears: without it the
// appointment rests).
const (
	bitQuota     = 1 << 0
	bitStorage   = 1 << 1
	bitServer    = 1 << 2
	bitChannel   = 1 << 3
	bitProgramme = 1 << 4
)

// ackBits are the notes a profile may acknowledge (live_recordings.acked_warnings); a conflict
// stays until its cause goes.
var ackBits = map[string]int64{
	model.LiveWarnOverlap:      1 << 0,
	model.LiveWarnDuplicate:    1 << 1,
	model.LiveWarnTimeChanged:  1 << 2,
	model.LiveWarnSingleStream: 1 << 3,
}

// candidate is an appointment as the check sees it; ID is empty for a preview.
type candidate struct {
	id                   string
	accountID, profileID int64
	channelID            int64
	writeStart, writeEnd time.Time
	expected             int64
	titleNorm, subtitle  string
	matchState           string
	timeChanged, running bool
	rule                 bool // an appointment of a rule (stage 6)
	acked                int64
}

func candidateOf(r liveq.LiveRecording) candidate {
	rec := recordingOf(r)
	return candidate{id: r.ID, accountID: r.AccountID.Int64, profileID: r.ProfileID.Int64, channelID: r.ChannelID.Int64,
		writeStart: rec.WriteStart(), writeEnd: rec.WriteEnd(), expected: r.ExpectedBytes.Int64, titleNorm: r.ProgTitleNorm.String,
		subtitle: r.ProgSubtitle.String, matchState: r.ProgMatchState.String, timeChanged: r.PrevCoreStart.Valid,
		running: isRunning(r.State), rule: r.Kind == KindRule, acked: r.AckedWarnings}
}

// warnings computes the warnings of c and the conflict bits.
func (s *Service) warnings(ctx context.Context, c candidate) ([]model.LiveWarning, int64, error) {
	cfg, err := s.config(ctx)
	if err != nil {
		return nil, 0, err
	}
	var (
		out  []model.LiveWarning
		bits int64
	)
	add := func(w model.LiveWarning, bit int64) {
		if ab, ok := ackBits[w.Kind]; ok && c.acked&ab != 0 {
			return
		}
		out = append(out, w)
		bits |= bit
	}
	if !c.running {
		// K-1: the quota with every earlier appointment of the account (11 4.1).
		use, err := s.read.LiveAccountUsage(ctx, liveq.LiveAccountUsageParams{AccountID: nint(c.accountID)})
		if err != nil {
			return nil, 0, fmt.Errorf("live recording usage: %w", err)
		}
		quota, err := s.read.DvpAccountQuota(ctx, c.accountID)
		if err != nil {
			return nil, 0, fmt.Errorf("live recording quota: %w", err)
		}
		earlier, err := s.read.DvpEarlierScheduled(ctx, liveq.DvpEarlierScheduledParams{AccountID: nint(c.accountID), ID: c.id,
			Before: c.writeStart.UnixMilli()})
		if err != nil {
			return nil, 0, fmt.Errorf("live recording forecast: %w", err)
		}
		if free := quota.QuotaBytes - use.UsedBytes - earlier.AccountBytes; c.expected > free {
			f, need := max(free, 0), c.expected
			add(model.LiveWarning{Kind: model.LiveWarnQuota, Severity: model.LiveWarnDanger, FreeBytes: &f, NeededBytes: &need}, bitQuota)
		}
		// K-2: the space above the reserve with every earlier appointment of the server.
		if p, err := s.o.Space.Place(); err != nil {
			add(model.LiveWarning{Kind: model.LiveWarnStorage, Severity: model.LiveWarnDanger}, bitStorage)
		} else if err := s.o.Space.Room(p, earlier.AllBytes+c.expected); err != nil {
			sev := model.LiveWarnWarning
			if !errors.Is(err, ErrStorageFull) {
				sev = model.LiveWarnDanger
			}
			need := c.expected
			add(model.LiveWarning{Kind: model.LiveWarnStorage, Severity: sev, NeededBytes: &need}, bitStorage)
		}
	}
	others, err := s.read.DvpOverlapping(ctx, liveq.DvpOverlappingParams{From: nint(c.writeStart.UnixMilli()), To: c.writeEnd.UnixMilli()})
	if err != nil {
		return nil, 0, fmt.Errorf("list overlapping live recordings: %w", err)
	}
	channels, count := map[int64]bool{c.channelID: true}, 1
	var src int64
	single := false
	if s.o.SingleStream != nil {
		src, single = s.o.SingleStream(c.channelID)
	}
	singleHit := false
	for _, o := range others {
		if o.ID == c.id {
			continue
		}
		count++
		channels[o.ChannelID.Int64] = true
		if single && o.ChannelID.Int64 != c.channelID {
			if os, _ := s.o.SingleStream(o.ChannelID.Int64); os == src {
				singleHit = true
			}
		}
		if o.ProfileID.Int64 != c.profileID {
			continue // a foreign row is only counted
		}
		// The same programme on another channel, or once by a rule and once on its own (14 LS-12
		// «Doppelt geplant», also on the same channel), is a duplicate; else an overlap.
		if c.titleNorm != "" && o.ProgTitleNorm.String == c.titleNorm && o.ProgSubtitle.String == c.subtitle &&
			(o.ChannelID.Int64 != c.channelID || (o.Kind == KindRule) != c.rule) {
			add(model.LiveWarning{Kind: model.LiveWarnDuplicate, Severity: model.LiveWarnInfo, OtherRecordingID: o.ID}, 0)
			continue
		}
		add(model.LiveWarning{Kind: model.LiveWarnOverlap, Severity: model.LiveWarnInfo, OtherRecordingID: o.ID}, 0)
	}
	// K-3: the inputs (distinct channels) and the maximum of concurrent recordings, all accounts.
	if !c.running && ((cfg.maxIngests > 0 && len(channels) > cfg.maxIngests) || (cfg.maxConcurrent > 0 && count > cfg.maxConcurrent)) {
		add(model.LiveWarning{Kind: model.LiveWarnServerBusy, Severity: model.LiveWarnDanger}, bitServer)
	}
	// K-4: the channel.
	if ch, err := s.read.DvpChannel(ctx, c.channelID); c.channelID == 0 || err != nil || ch.Usable != 1 {
		add(model.LiveWarning{Kind: model.LiveWarnChannelGone, Severity: model.LiveWarnDanger}, bitChannel)
	}
	// K-5: the programme is no longer in the guide (it records at the old time, 11 2.3).
	if c.matchState == model.LiveRecMatchMissing {
		add(model.LiveWarning{Kind: model.LiveWarnProgrammeGone, Severity: model.LiveWarnWarning}, bitProgramme)
	}
	if singleHit {
		add(model.LiveWarning{Kind: model.LiveWarnSingleStream, Severity: model.LiveWarnWarning}, 0)
	}
	if c.timeChanged {
		add(model.LiveWarning{Kind: model.LiveWarnTimeChanged, Severity: model.LiveWarnInfo}, 0)
	}
	if c.id != "" {
		for i := range out {
			out[i].RecordingIDs = []string{c.id}
		}
	}
	return out, bits, nil
}

// warningKinds are the kinds of the warnings of an own appointment for the lists.
func (s *Service) warningKinds(ctx context.Context, r liveq.LiveRecording) []string {
	ws, _, err := s.warnings(ctx, candidateOf(r))
	if err != nil {
		s.o.Logger.WarnContext(ctx, "live recording warnings", "recording_id", r.ID, "err", err)
		return nil
	}
	out := make([]string, 0, len(ws))
	for _, w := range ws {
		out = append(out, w.Kind)
	}
	return out
}

// checkOne checks one appointment, stores its conflicts and sends the bell entry when it newly got
// one (11 4.3: once per appointment and kind; an upsert on one entry, RD-25).
func (s *Service) checkOne(ctx context.Context, id string) {
	row, err := s.read.DvpGet(ctx, id)
	if err != nil || row.State != StateScheduled {
		return
	}
	_, bits, err := s.warnings(ctx, candidateOf(row))
	if err != nil {
		s.o.Logger.WarnContext(ctx, "live recording conflicts", "recording_id", id, "err", err)
		return
	}
	if bits == row.Conflicts {
		return
	}
	if err := s.write.DvpConflicts(ctx, liveq.DvpConflictsParams{Conflicts: bits, ID: id}); err != nil {
		s.o.Logger.WarnContext(ctx, "store live recording conflicts", "recording_id", id, "err", err)
		return
	}
	if bits&^row.Conflicts != 0 {
		s.note(ctx, noteOf(NoteConflict, row, ""))
	}
}

// checkAll checks every appointment (daily, after a jump, at the start).
func (s *Service) checkAll(ctx context.Context) {
	rows, err := s.read.DvpDue(ctx)
	if err != nil {
		s.o.Logger.WarnContext(ctx, "list live recordings for the check", "err", err)
		return
	}
	for _, r := range rows {
		if r.State == StateScheduled {
			s.checkOne(ctx, r.ID)
		}
	}
}

// CheckConflicts checks every appointment now (the hook after an EPG import, P11).
func (s *Service) CheckConflicts(ctx context.Context) { s.checkAll(ctx) }

// Warnings implements api.LiveRecordingService (LS-12): the own appointments and running
// recordings with a warning, by start.
func (s *Service) Warnings(ctx context.Context, session model.Session) ([]model.LiveRecordingWarnings, error) {
	if err := s.checkOwn(session); err != nil {
		return nil, err
	}
	rows, err := s.read.DvpOwnActive(ctx, nint(session.Profile.ID))
	if err != nil {
		return nil, fmt.Errorf("list own live recordings: %w", err)
	}
	out := []model.LiveRecordingWarnings{}
	rules := map[string]*ruleBrief{}
	for _, r := range rows {
		ws, _, err := s.warnings(ctx, candidateOf(r))
		if err != nil {
			return nil, err
		}
		if len(ws) == 0 {
			continue
		}
		b := briefOf(session, access{row: r, own: true, rule: s.ruleInfo(ctx, rules, r)})
		for _, w := range ws {
			b.Warnings = append(b.Warnings, w.Kind)
		}
		out = append(out, model.LiveRecordingWarnings{Recording: b, Warnings: ws})
	}
	return out, nil
}
