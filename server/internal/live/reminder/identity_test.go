package reminder

import (
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/epg"
)

// AK-L-117: the programme identity of 09 6.3 in 30 cases. Nothing is guessed: with several
// candidates or none no new time is taken, and no case maps a reminder onto another programme.
func TestIdentityMatch(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 11, 30, 20, 15, 0, 0, time.UTC)
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	p := func(d time.Duration, title, ns, ext string) epg.RemProgramme {
		return epg.RemProgramme{Start: at(d), Stop: at(d + time.Hour), TitleNorm: title, EpisodeNS: ns, ExtID: ext}
	}
	plain := identity{Start: t0, TitleNorm: "tatort"}
	withNS := identity{Start: t0, TitleNorm: "tatort", EpisodeNS: "3.4."}
	withExt := identity{Start: t0, TitleNorm: "tatort", ExtID: "EP0001"}
	cases := []struct {
		name  string
		id    identity
		cands []epg.RemProgramme
		state string
		index int
	}{
		{"1 same start and title", plain, []epg.RemProgramme{p(0, "tatort", "", "")}, MatchExact, 0},
		{"2 exact among neighbours", plain, []epg.RemProgramme{p(-time.Hour, "news", "", ""), p(0, "tatort", "", ""), p(time.Hour, "film", "", "")}, MatchExact, 1},
		{"3 exact beats a later airing", plain, []epg.RemProgramme{p(0, "tatort", "", ""), p(3*time.Hour, "tatort", "", "")}, MatchExact, 0},
		{"4 duplicate of the exact one", plain, []epg.RemProgramme{p(0, "tatort", "", ""), p(0, "tatort", "", "")}, MatchExact, 0},
		{"5 overlap with the same start, other title", plain, []epg.RemProgramme{p(0, "news", "", ""), p(0, "tatort", "", "")}, MatchExact, 1},
		{"6 moved 15 minutes later", plain, []epg.RemProgramme{p(15*time.Minute, "tatort", "", "")}, MatchMovedAuto, 0},
		{"7 moved 30 minutes earlier", plain, []epg.RemProgramme{p(-30*time.Minute, "tatort", "", "")}, MatchMovedAuto, 0},
		{"8 moved to the edge −6 h", plain, []epg.RemProgramme{p(-6*time.Hour, "tatort", "", "")}, MatchMovedAuto, 0},
		{"9 moved to the edge +24 h", plain, []epg.RemProgramme{p(24*time.Hour, "tatort", "", "")}, MatchMovedAuto, 0},
		{"10 beyond −6 h is missing", plain, []epg.RemProgramme{p(-6*time.Hour-time.Minute, "tatort", "", "")}, MatchMissing, -1},
		{"11 beyond +24 h is missing", plain, []epg.RemProgramme{p(24*time.Hour+time.Minute, "tatort", "", "")}, MatchMissing, -1},
		{"12 no candidates", plain, nil, MatchMissing, -1},
		{"13 only other titles", plain, []epg.RemProgramme{p(0, "news", "", ""), p(time.Hour, "film", "", "")}, MatchMissing, -1},
		{"14 two airings of the title", plain, []epg.RemProgramme{p(time.Hour, "tatort", "", ""), p(5*time.Hour, "tatort", "", "")}, MatchAmbiguous, -1},
		{"15 duplicate of a moved one counts once", plain, []epg.RemProgramme{p(time.Hour, "tatort", "", ""), p(time.Hour, "tatort", "", "")}, MatchMovedAuto, 0},
		{"16 a similar title is not the title", plain, []epg.RemProgramme{p(0, "tatort spezial", "", "")}, MatchMissing, -1},
		{"17 dd_progid finds it under a new title", withExt, []epg.RemProgramme{p(10*time.Minute, "tatort der fall", "", "EP0001")}, MatchMovedAuto, 0},
		{"18 dd_progid picks one of two airings", withExt, []epg.RemProgramme{p(time.Hour, "tatort", "", "EP0002"), p(2*time.Hour, "tatort", "", "EP0001")}, MatchMovedAuto, 1},
		{"19 dd_progid twice falls back to the title", withExt, []epg.RemProgramme{p(time.Hour, "tatort", "", "EP0001"), p(2*time.Hour, "tatort", "", "EP0001")}, MatchAmbiguous, -1},
		{"20 dd_progid twice, one title", withExt, []epg.RemProgramme{p(time.Hour, "tatort", "", "EP0001"), p(2*time.Hour, "krimi", "", "EP0001")}, MatchMovedAuto, 0},
		{"21 an empty dd_progid matches nothing", plain, []epg.RemProgramme{p(time.Hour, "film", "", ""), p(2*time.Hour, "news", "", "")}, MatchMissing, -1},
		{"22 xmltv_ns and title pick one of two", withNS, []epg.RemProgramme{p(time.Hour, "tatort", "3.3.", ""), p(2*time.Hour, "tatort", "3.4.", "")}, MatchMovedAuto, 1},
		{"23 xmltv_ns without the title is not enough", withNS, []epg.RemProgramme{p(time.Hour, "krimi", "3.4.", "")}, MatchMissing, -1},
		{"24 xmltv_ns twice falls back to the title", withNS, []epg.RemProgramme{p(time.Hour, "tatort", "3.4.", ""), p(2*time.Hour, "tatort", "3.4.", "")}, MatchAmbiguous, -1},
		{"25 another episode alone is the title", withNS, []epg.RemProgramme{p(time.Hour, "tatort", "3.5.", "")}, MatchMovedAuto, 0},
		{"26 an empty xmltv_ns matches nothing", plain, []epg.RemProgramme{p(time.Hour, "tatort", "3.4.", ""), p(2*time.Hour, "tatort", "", "")}, MatchAmbiguous, -1},
		{"27 the same start under another title is not exact", plain, []epg.RemProgramme{p(0, "krimi", "", "")}, MatchMissing, -1},
		{"28 exact even with another dd_progid", withExt, []epg.RemProgramme{p(0, "tatort", "", "EP0009"), p(time.Hour, "krimi", "", "EP0001")}, MatchExact, 0},
		{"29 a candidate outside the window does not make it ambiguous", plain, []epg.RemProgramme{p(time.Hour, "tatort", "", ""), p(30*time.Hour, "tatort", "", "")}, MatchMovedAuto, 0},
		{"30 dd_progid outside the window is not looked at", withExt, []epg.RemProgramme{p(-7*time.Hour, "krimi", "", "EP0001")}, MatchMissing, -1},
	}
	if len(cases) != 30 {
		t.Fatalf("%d cases", len(cases))
	}
	for _, tc := range cases {
		state, i := match(tc.id, tc.cands)
		if state != tc.state || i != tc.index {
			t.Errorf("%s: %s %d, want %s %d", tc.name, state, i, tc.state, tc.index)
		}
	}
}
