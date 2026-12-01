package dvr

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The appointments of a series (11 2.1, 2.4; 09 7.1 to 7.3; interpretations Z-1, Z-5, Z-6, Z-13,
// Z-15, Z-17, M-5). The airings are the programmes with the title of the series in full on its
// channel or on every visible channel; the filters count in the zone of the rule; an episode with a
// reliable mark is planned once, at its earliest airing; an airing without one is planned each time
// (E-28-52 (a)).

// exactKey is an appointment by the programme it records: channel, start in the guide and title
// (M-5: an airing that meets a living appointment of the rule is that appointment, whatever its key).
type exactKey struct {
	channel int64
	start   int64
	title   string
}

// fits reports whether an airing passes the filters of a series (E-28-53 (B)): the weekday and the
// window of its start in the zone of the rule (a window from > to runs over midnight) and «nur
// Erstausstrahlungen», which leaves out only what the source marks as a rerun.
func (r Rule) fits(a SeriesAiring, loc *time.Location) bool {
	lt := a.Start.In(loc)
	if r.Weekdays != 0 && r.Weekdays&weekdayBit(lt.Weekday()) == 0 {
		return false
	}
	if r.HasWindow {
		m := lt.Hour()*60 + lt.Minute()
		if r.WindowFrom <= r.WindowTo {
			if m < r.WindowFrom || m >= r.WindowTo {
				return false
			}
		} else if m < r.WindowFrom && m >= r.WindowTo {
			return false
		}
	}
	return !r.FirstRunOnly || !a.Rerun
}

// weekdayBit is the bit of a weekday in live_recording_rules.weekdays: bit 0 is Monday.
func weekdayBit(d time.Weekday) uint8 { return 1 << ((int(d) + 6) % 7) }

// living reports whether a row of a rule is an appointment or a running recording.
func living(state string) bool { return isAppointment(state) || isRunning(state) }

// recorded reports whether an ended row of a rule bars its key: it holds the episode (completed,
// being deleted, or cancelled with data). A failed or incomplete one hands its key back (Z-3), and a
// cancelled one without data that the profile did not leave out (the channel was deleted or merged,
// the right was revoked) bars nothing: a later airing of the episode is planned (11 2.4, review M-2).
func recorded(row liveq.LiveRecording) bool {
	return row.State == StateCompleted || row.State == StateDeleting || (row.State == StateCancelled && row.Bytes > 0)
}

// rowMarks are the marks of the programme a row records, within its source.
func rowMarks(row liveq.LiveRecording, r Rule) []markKey {
	if !row.EpgSourceID.Valid {
		return nil
	}
	return marksIn(row.EpgSourceID.Int64, Programme{TitleNorm: row.ProgTitleNorm.String, Subtitle: row.ProgSubtitle.String,
		EpisodeNS: row.ProgEpisodeNs.String, Onscreen: row.ProgEpisodeOnscreen.String, ExtID: row.ProgExtID.String}, r)
}

func marksIn(source int64, p Programme, r Rule) []markKey {
	ms := episodeMarks(p, r.MatchOnscreen, r.MatchSubtitle)
	out := make([]markKey, 0, len(ms))
	for _, m := range ms {
		out = append(out, markKey{source, m})
	}
	return out
}

func anyIn(marks []markKey, set map[markKey]bool) bool {
	return slices.ContainsFunc(marks, func(m markKey) bool { return set[m] })
}

// planSeries plans a series: the appointments it keeps and adds, the airings it skips, and the rows
// that go.
func (s *Service) planSeries(ctx context.Context, r Rule, in ruleIn, rows []liveq.LiveRecording, mem map[markKey]bool,
	other []liveq.DvxProfileProgrammesRow, now time.Time) (RulePlan, ruleWrites) {
	var (
		p RulePlan
		w ruleWrites
	)
	for _, marks := range in.reruns {
		p.FirstRunDetectable = p.FirstRunDetectable || marks
	}
	p.EpisodesDetectable = slices.ContainsFunc(in.airings, func(a SeriesAiring) bool { return reliable(a.Programme) })
	if o := r.OriginProgStart; !o.IsZero() {
		if i := slices.IndexFunc(in.airings, func(a SeriesAiring) bool {
			return a.Start.Equal(o) && (r.ChannelID == 0 || a.ChannelID == r.ChannelID)
		}); i >= 0 {
			p.EpisodesDetectable = reliable(in.airings[i].Programme) // the chosen programme decides (09 7.2)
		}
	}

	byKey := map[string]liveq.LiveRecording{}
	exact := map[exactKey]liveq.LiveRecording{}
	claimed := map[markKey]bool{}
	var ambiguous []liveq.LiveRecording
	for _, row := range rows {
		if row.RuleKey.Valid {
			byKey[row.RuleKey.String] = row
		}
		if !living(row.State) {
			continue
		}
		if row.ProgStartUtc.Valid {
			exact[exactKey{row.ChannelID.Int64, row.ProgStartUtc.Int64, row.ProgTitleNorm.String}] = row
		}
		for _, m := range rowMarks(row, r) {
			claimed[m] = true
		}
		if row.ProgMatchState.String == model.LiveRecMatchAmbiguous {
			ambiguous = append(ambiguous, row)
		}
	}
	// The appointments and recordings of the profile outside the rule (review M-4): by programme, and by
	// reliable episode (levels A and B within the source), each with whether it is recorded.
	otherAt := map[exactKey]bool{}
	otherEpisodes := map[markKey]bool{}
	for _, o := range other {
		done := o.State == StateCompleted
		if o.ProgStartUtc.Valid {
			otherAt[exactKey{o.ChannelID.Int64, o.ProgStartUtc.Int64, r.TitleNorm}] = otherAt[exactKey{o.ChannelID.Int64,
				o.ProgStartUtc.Int64, r.TitleNorm}] || done
		}
		if o.EpgSourceID.Valid {
			for _, m := range marksIn(o.EpgSourceID.Int64, Programme{EpisodeNS: o.ProgEpisodeNs.String, ExtID: o.ProgExtID.String}, Rule{}) {
				otherEpisodes[m] = otherEpisodes[m] || done
			}
		}
	}
	// ofProfile reports whether the profile has the airing outside the rule, and whether recorded.
	ofProfile := func(a SeriesAiring, marks []markKey) (has, done bool) {
		if d, ok := otherAt[exactKey{a.ChannelID, a.Start.UnixMilli(), a.TitleNorm}]; ok {
			has, done = true, d
		}
		for _, m := range marks {
			if d, ok := otherEpisodes[m]; ok && (m.system == systemNS || m.system == systemProgID) {
				has, done = true, done || d
			}
		}
		return has, done
	}
	// rowFor is the living row an airing is: the same programme (M-5), or its key on the same channel
	// and start.
	rowFor := func(a SeriesAiring, key string) (liveq.LiveRecording, bool) {
		if row, ok := exact[exactKey{a.ChannelID, a.Start.UnixMilli(), a.TitleNorm}]; ok {
			return row, true
		}
		row, ok := byKey[key]
		return row, ok && living(row.State) && row.ChannelID.Int64 == a.ChannelID && row.ProgStartUtc.Int64 == a.Start.UnixMilli()
	}
	// nearAmbiguous: an airing in the search window of reconcile around an appointment that is not
	// unique any more (reconcileBefore, reconcileAfter; 09 6.3) on its channel is one of its candidates,
	// and expand plans no second appointment beside it (M-5, review L-4: the constants of reconcile).
	nearAmbiguous := func(a SeriesAiring) bool {
		return slices.ContainsFunc(ambiguous, func(row liveq.LiveRecording) bool {
			ps := ms(row.ProgStartUtc.Int64)
			return row.ChannelID.Int64 == a.ChannelID && !a.Start.Before(ps.Add(-reconcileBefore)) && !a.Start.After(ps.Add(reconcileAfter))
		})
	}

	// The airings that may be or become an appointment: in the future, with an end, on a channel of
	// the rule, through the filters; one per start (the same programme on several channels, 11 2.1).
	var cands []SeriesAiring
	for _, a := range in.airings {
		_, visible := in.channels[a.ChannelID]
		if visible && a.Start.After(now) && (r.AllChannels || a.ChannelID == r.ChannelID) && r.fits(a, in.loc) {
			cands = append(cands, a)
		}
	}
	slices.SortStableFunc(cands, func(a, b SeriesAiring) int {
		return cmp.Or(a.Start.Compare(b.Start), cmp.Compare(a.ChannelID, b.ChannelID))
	})

	var (
		fresh   []newAppointment
		used    = map[string]bool{}
		matched = map[string]*SeriesAiring{} // the living rows an airing is, with it
		remove  = map[string]bool{}
	)
	skip := func(a SeriesAiring, why SkipReason) { p.Skipped = append(p.Skipped, RuleSkip{Airing: a, Reason: why}) }
	for _, group := range sameProgramme(cands) {
		pick := s.pickAiring(r, in, group, func(a SeriesAiring) bool {
			_, ok := rowFor(a, ruleKey(RuleSeries, in.loc, a.EPGSourceID, a.Programme, a.Start))
			return ok
		})
		for j, a := range group {
			if j != pick {
				skip(a, SkipOtherChannel)
			}
		}
		a := group[pick]
		key := ruleKey(RuleSeries, in.loc, a.EPGSourceID, a.Programme, a.Start)
		marks := marksIn(a.EPGSourceID, a.Programme, r)
		if row, ok := rowFor(a, key); ok {
			if row.State == StateScheduled && anyIn(marks, mem) {
				remove[row.ID] = true // the episode was recorded at another airing meanwhile (11 2.4)
				skip(a, SkipAlreadyRecorded)
				continue
			}
			matched[row.ID] = &a
			continue
		}
		free := ""
		if row, ok := byKey[key]; ok {
			switch {
			case living(row.State):
				matched[row.ID] = nil // the same episode: reconcile moves it, expand leaves it (RD-09)
				skip(a, SkipAlreadyScheduled)
				continue
			case row.State == StateCancelled && Reason(row.CancelReason.String) == CancelSkipped && recordingOf(row).WriteEnd().After(now):
				// Interpretation of the build session (review M-5): leaving out concerns the airing of
				// the appointment; while its row stands (until its time is over, 07 3.9, W-17) a later
				// airing of the same episode is skipped with by_profile, afterwards it is planned.
				skip(a, SkipByProfile)
				continue
			case recorded(row):
				skip(a, SkipAlreadyRecorded)
				continue
			}
			free = row.ID // its key is no bar (review M-2): it goes to r:<id> before the new one
		}
		if has, done := ofProfile(a, marks); has {
			// the profile plans or recorded it already, by another rule or alone (AK-L-330, DR-10)
			if done {
				skip(a, SkipAlreadyRecorded)
			} else {
				skip(a, SkipAlreadyScheduled)
			}
			continue
		}
		switch {
		case nearAmbiguous(a):
			skip(a, SkipAlreadyScheduled) // a candidate of an appointment that is not unique any more (M-5)
			continue
		case anyIn(marks, mem):
			skip(a, SkipAlreadyRecorded)
			continue
		case anyIn(marks, claimed) || used[key]:
			skip(a, SkipAlreadyScheduled)
			continue
		case !a.Start.Add(-time.Duration(r.PreMinutes) * time.Minute).After(now):
			continue // its pre-roll began: only LD-01 records it from now (Z-1)
		case !a.Stop.After(a.Start):
			skip(a, SkipNoEnd) // without an end only a duration the profile chooses records it (09 4, review L-9)
			continue
		}
		used[key] = true
		for _, m := range marks {
			claimed[m] = true
		}
		fresh = append(fresh, newAppointment{RuleAppointment: RuleAppointment{Key: key, ChannelID: a.ChannelID, CoreStart: a.Start,
			CoreEnd: a.Stop, Airing: &a}, channel: in.channels[a.ChannelID], title: a.Title, free: free})
	}

	// The appointments the rule has: kept unless they no longer fit (11 2.1). A row whose pre-roll
	// began, a row that is not unique any more and a row on a channel that is not visible now (DR-16)
	// stay; a row whose programme data do not reach past it stays too (nothing may be concluded, 09
	// 6.3).
	var kept []RuleAppointment
	for _, row := range rows {
		if row.State != StateScheduled && row.State != StateSuspended {
			continue
		}
		airing, isMatched := matched[row.ID]
		if row.State == StateScheduled && !remove[row.ID] && !isMatched && recordingOf(row).WriteStart().After(now) &&
			row.ProgMatchState.String != model.LiveRecMatchAmbiguous && s.misfit(r, in, row) {
			remove[row.ID] = true
		}
		if remove[row.ID] {
			w.remove = append(w.remove, row.ID)
			continue
		}
		start, end := ms(row.CoreStart), nms(row.CoreEnd)
		if (int(row.PreMinutes) != r.PreMinutes || int(row.PostMinutes) != r.PostMinutes) && changeable(row, r, start, now) {
			// the pre- and post-roll of the rule reach its scheduled appointments (Z-10); the core stays
			w.retime = append(w.retime, retimed{id: row.ID, coreStart: start, coreEnd: end, pre: r.PreMinutes, post: r.PostMinutes,
				expected: Expected(in.channels[row.ChannelID.Int64].BitrateKbps,
					end.Sub(start)+time.Duration(r.PreMinutes+r.PostMinutes)*time.Minute)})
		}
		kept = append(kept, RuleAppointment{Key: row.RuleKey.String, ChannelID: row.ChannelID.Int64, CoreStart: start, CoreEnd: end,
			Airing: airing})
	}
	limit(&p, &w, kept, fresh, func(n newAppointment) SeriesAiring { return *n.Airing })
	return p, w
}

// sameProgramme groups the airings (by start) that are the same programme on several channels (11
// 2.1): the same start and the same reliable episode marks, or none (review L-1); airings of the same
// start with other marks are other episodes and stay apart.
func sameProgramme(cands []SeriesAiring) [][]SeriesAiring {
	var out [][]SeriesAiring
	for i := 0; i < len(cands); {
		k := i
		for k < len(cands) && cands[k].Start.Equal(cands[i].Start) {
			k++
		}
		var order []string
		bySig := map[string][]SeriesAiring{}
		for _, a := range cands[i:k] {
			ns, _ := nsMark(a.EpisodeNS)
			id, _ := progIDMark(a.ExtID)
			sig := ns + "|" + id
			if _, ok := bySig[sig]; !ok {
				order = append(order, sig)
			}
			bySig[sig] = append(bySig[sig], a)
		}
		for _, sig := range order {
			out = append(out, bySig[sig])
		}
		i = k
	}
	return out
}

// pickAiring chooses the airing of a group with the same start (11 2.1, Z-5): the one a row of the
// rule is already (expand never moves an appointment), else the channel of the rule, else the
// smallest channel number (a channel without one last), then the smallest id.
func (s *Service) pickAiring(r Rule, in ruleIn, group []SeriesAiring, hasRow func(SeriesAiring) bool) int {
	if i := slices.IndexFunc(group, hasRow); i >= 0 {
		return i
	}
	if i := slices.IndexFunc(group, func(a SeriesAiring) bool { return !a.Stop.After(a.Start) }); i >= 0 && len(group) > 1 {
		// an airing without an end is planned on no channel (no_end): another one with an end is taken
		rest := slices.Delete(slices.Clone(group), i, i+1)
		j := s.pickAiring(r, in, rest, hasRow)
		if j >= i {
			j++
		}
		return j
	}
	if i := slices.IndexFunc(group, func(a SeriesAiring) bool { return a.ChannelID == r.ChannelID }); i >= 0 {
		return i
	}
	number := func(a SeriesAiring) int {
		if n := in.channels[a.ChannelID].Number; n > 0 {
			return n
		}
		return int(^uint(0) >> 1)
	}
	best := 0
	for i, a := range group[1:] {
		if c := cmp.Or(cmp.Compare(number(a), number(group[best])), cmp.Compare(a.ChannelID, group[best].ChannelID)); c < 0 {
			best = i + 1
		}
	}
	return best
}

// misfit reports whether a scheduled row of a series that no airing is no longer fits: on a channel
// that is not the rule's any more, its programme out of the filters of the changed rule (Z-10), or on
// a visible channel of the rule whose programme data reach past the start of its programme and no
// longer hold it (Z-6). Programme data that end
// earlier, or are not known, conclude nothing (09 6.3, review M-3).
func (s *Service) misfit(r Rule, in ruleIn, row liveq.LiveRecording) bool {
	ch := row.ChannelID.Int64
	if !r.AllChannels && ch != r.ChannelID {
		return true
	}
	if _, visible := in.channels[ch]; !visible {
		return false // DR-16: the appointment stays and fails when due, channel_unavailable
	}
	if slices.ContainsFunc(in.airings, func(a SeriesAiring) bool {
		return a.ChannelID == ch && a.Start.UnixMilli() == row.ProgStartUtc.Int64 && a.TitleNorm == row.ProgTitleNorm.String
	}) {
		return true // the programme is there and no longer passes the filters of the changed rule (Z-10)
	}
	return in.covered[progAt{ch, row.ProgStartUtc.Int64}]
}

// progAt is the programme of an appointment by channel and start in the guide.
type progAt struct{ channel, start int64 }

// dataBeyond reports whether the programme data of a channel reach past at: a programme starts or
// ends after it. A channel without programme data, or whose data are not known yet, has none.
func (s *Service) dataBeyond(ctx context.Context, channelID int64, at time.Time) bool {
	progs, ok, err := s.o.Programmes.Window(ctx, channelID, at.Add(-maxProgramme), at.Add(maxProgramme))
	if err != nil || !ok {
		return false
	}
	return slices.ContainsFunc(progs, func(p Programme) bool { return p.Start.After(at) || p.Stop.After(at) })
}
