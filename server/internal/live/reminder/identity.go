package reminder

import (
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/epg"
)

// The programme identity of 09 6.3: XMLTV has no stable id of a programme, so a reminder keeps raw
// features (channel, start, normalised title, xmltv_ns, dd_progid) and finds its programme again
// after every import. Nothing is guessed: with several candidates or none no new time is taken.

// Match states of a programme reference (live_reminders.prog_match_state, 07 3.10).
const (
	MatchExact     = "exact"
	MatchMovedAuto = "moved_auto"
	MatchAmbiguous = "ambiguous"
	MatchMissing   = "missing"
)

// Search window around the stored start (09 6.3, an assumption of R4 7; set in the build, not in
// the interface).
const (
	windowBefore = 6 * time.Hour
	windowAfter  = 24 * time.Hour
)

// identity is what a reminder stored of its programme.
type identity struct {
	Start     time.Time
	TitleNorm string
	EpisodeNS string // xmltv_ns as delivered
	ExtID     string // dd_progid (a convention, 09 6.1)
}

// match finds the programme of id among the candidates of its channel in the search window and
// returns the state and, for exact and moved_auto, the index of the programme in cands:
//
//  1. same start and same normalised title: exact;
//  2. exactly one candidate with the same dd_progid, or with the same xmltv_ns and title: moved_auto;
//  3. exactly one candidate with the same normalised title: moved_auto;
//     several: ambiguous; none: missing.
//
// Candidates outside the window [start − 6 h, start + 24 h] are not looked at.
func match(id identity, cands []epg.RemProgramme) (string, int) {
	from, to := id.Start.Add(-windowBefore), id.Start.Add(windowAfter)
	in := func(p epg.RemProgramme) bool { return !p.Start.Before(from) && !p.Start.After(to) }
	for i, p := range cands {
		if in(p) && p.Start.Equal(id.Start) && p.TitleNorm == id.TitleNorm {
			return MatchExact, i
		}
	}
	if i, n := only(cands, func(p epg.RemProgramme) bool {
		return in(p) && ((id.ExtID != "" && p.ExtID == id.ExtID) ||
			(id.EpisodeNS != "" && p.EpisodeNS == id.EpisodeNS && p.TitleNorm == id.TitleNorm))
	}); n == 1 {
		return MatchMovedAuto, i
	}
	switch i, n := only(cands, func(p epg.RemProgramme) bool { return in(p) && p.TitleNorm == id.TitleNorm }); n {
	case 0:
		return MatchMissing, -1
	case 1:
		return MatchMovedAuto, i
	}
	return MatchAmbiguous, -1
}

// only returns the number of candidates that pass ok and the index of the first. Two candidates
// with the same start and title are one programme (stage 2 interpretation Z-12, 09 4 «Dublette»).
func only(cands []epg.RemProgramme, ok func(epg.RemProgramme) bool) (int, int) {
	first, n := -1, 0
	for i, p := range cands {
		if !ok(p) {
			continue
		}
		if first >= 0 && p.Start.Equal(cands[first].Start) && p.TitleNorm == cands[first].TitleNorm {
			continue
		}
		if first < 0 {
			first = i
		}
		n++
	}
	return first, n
}
