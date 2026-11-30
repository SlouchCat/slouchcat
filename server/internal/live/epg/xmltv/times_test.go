package xmltv

import (
	"testing"
	"time"
	_ "time/tzdata" // Europe/Zurich also on a machine without tzdata
)

func zurich(t testing.TB) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func utc(s string) time.Time {
	t, err := time.Parse("2006-01-02 15:04", s)
	if err != nil {
		panic(err)
	}
	return t
}

// eachLocal runs f with time.Local set to UTC and to Europe/Zurich (17 2.3: TZ=UTC and
// TZ=Europe/Zurich): the parser must not read the zone of the process.
func eachLocal(t *testing.T, f func(t *testing.T)) {
	old := time.Local
	t.Cleanup(func() { time.Local = old })
	for _, loc := range []*time.Location{time.UTC, zurich(t)} {
		time.Local = loc
		t.Run("TZ="+loc.String(), f)
	}
}

func TestParseWall(t *testing.T) {
	for _, c := range []struct {
		in string
		ok bool
	}{
		{"20261201120000 +0100", true}, {"20261201120000 +01:00", true}, {"20261201120000+0100", true},
		{"202612011200 -0500", true}, {"20261201120000 Z", true}, {"20261201120000Z", true},
		{"  20261201120000   ", true}, {"202612011200", true},
		{"20261201", false}, {"2026120112", false}, {"2026120112000", false}, {"", false},
		{"20261301120000", false}, {"20260230120000", false}, {"20261201250000", false},
		{"20261201120000 +1500", false}, {"20261201120000 CET", false}, {"20261201120000 +01", false},
		{"20261201120060", false}, {"20261201120000 +0100 x", false},
	} {
		if _, err := parseWall(c.in); (err == nil) != c.ok {
			t.Errorf("parseWall(%q) error %v, want ok %v", c.in, err, c.ok)
		}
	}
}

// AK-L-107, AK-L-108: table of expected times. Every time with offset is unambiguous; a time
// without offset is read in the zone of the source, never in the zone of the process.
func TestTimesTable(t *testing.T) {
	zrh := zurich(t)
	cases := []struct {
		in        string
		zone      *time.Location
		shift     int
		want      string // UTC
		wantFlags Flags
	}{
		{"20261201120000 +0100", nil, 0, "2026-12-01 11:00", 0},
		{"20261201120000 -0500", nil, 0, "2026-12-01 17:00", 0},
		{"20261201120000 Z", zrh, 0, "2026-12-01 12:00", 0},
		{"202612011200 +01:00", nil, 0, "2026-12-01 11:00", 0},
		{"20261201120000", nil, 0, "2026-12-01 12:00", 0},
		{"20261201120000", zrh, 0, "2026-12-01 11:00", 0},
		{"20260701120000", zrh, 0, "2026-07-01 10:00", 0},
		{"20261201233000 -0100", nil, 0, "2026-12-02 00:30", 0}, // day boundary
		{"20261201120000 +0100", nil, 120, "2026-12-01 13:00", FlagShifted},
		{"20261201120000", zrh, -120, "2026-12-01 09:00", FlagShifted},
		// Last Sunday in March 2026: 02:00 to 03:00 does not exist in Zurich.
		{"20260329015900", zrh, 0, "2026-03-29 00:59", 0},
		{"20260329020000", zrh, 0, "2026-03-29 01:00", FlagTimeDerived},
		{"20260329023000", zrh, 0, "2026-03-29 01:00", FlagTimeDerived},
		{"20260329030000", zrh, 0, "2026-03-29 01:00", 0},
		{"20260329023000 +0100", zrh, 0, "2026-03-29 01:30", 0}, // with offset: as written
		// Last Sunday in October 2026: 02:00 to 03:00 exists twice; alone, the first reading.
		{"20261025023000", zrh, 0, "2026-10-25 00:30", FlagTimeAmbiguous},
		{"20261025023000 +0200", zrh, 0, "2026-10-25 00:30", 0},
		{"20261025023000 +0100", zrh, 0, "2026-10-25 01:30", 0},
		{"20261025030000", zrh, 0, "2026-10-25 02:00", 0},
	}
	eachLocal(t, func(t *testing.T) {
		for _, c := range cases {
			start, err := parseWall(c.in)
			if err != nil {
				t.Fatal(err)
			}
			now := start
			b := doc(chanEl("a.test", "A"), prog("a.test", c.in, "", "Sendung"))
			res := mustParse(t, b, Options{Zone: c.zone, ShiftMinutes: c.shift, Now: time.Date(now.y, time.Month(now.mo), now.d, 0, 0, 0, 0, time.UTC)})
			if len(res.programmes) != 1 {
				t.Fatalf("%s: %d programmes, %+v", c.in, len(res.programmes), res.rep.Counts)
			}
			p := res.programmes[0]
			if !p.Start.Equal(utc(c.want)) || p.Start.Location() != time.UTC {
				t.Errorf("%s in %v shift %d: %v, want %s UTC", c.in, c.zone, c.shift, p.Start, c.want)
			}
			if got := p.Flags &^ FlagEndUnknown; got != c.wantFlags {
				t.Errorf("%s: flags %b, want %b", c.in, got, c.wantFlags)
			}
		}
	})
}

// AK-L-108: a channel through both clock changes, written in local time without offset as a
// source in Zurich would: no programme twice, none gone, the doubled hour in the order of the
// file, the gap moved to the first valid time.
func TestClockChangeDays(t *testing.T) {
	zrh := zurich(t)
	eachLocal(t, func(t *testing.T) {
		// October: 01:30, 02:00 and 02:30 summer time, then 02:00 and 02:30 winter time, 03:00.
		oct := doc(chanEl("a.test", "A"),
			prog("a.test", "20261025013000", "20261025020000", "Eins"),
			prog("a.test", "20261025020000", "20261025023000", "Zwei"),
			prog("a.test", "20261025023000", "20261025020000", "Drei"),
			prog("a.test", "20261025020000", "20261025023000", "Vier"),
			prog("a.test", "20261025023000", "20261025030000", "Fünf"),
			prog("a.test", "20261025030000", "20261025040000", "Sechs"),
		)
		res := mustParse(t, oct, Options{Zone: zrh, Now: utc("2026-10-25 00:00")})
		want := [][2]string{
			{"2026-10-24 23:30", "2026-10-25 00:00"}, {"2026-10-25 00:00", "2026-10-25 00:30"},
			{"2026-10-25 00:30", "2026-10-25 01:00"}, {"2026-10-25 01:00", "2026-10-25 01:30"},
			{"2026-10-25 01:30", "2026-10-25 02:00"}, {"2026-10-25 02:00", "2026-10-25 03:00"},
		}
		checkSchedule(t, res, want)
		if res.rep.Counts.TimeAmbiguous != 5 || res.rep.Counts.Overlap != 0 { // all but "Sechs"
			t.Fatalf("counts %+v", res.rep.Counts)
		}

		// March: 01:30 to 02:30 and 02:30 to 03:30 lie in the gap; both end or start at 03:00.
		mar := doc(chanEl("a.test", "A"),
			prog("a.test", "20260329013000", "20260329023000", "Eins"),
			prog("a.test", "20260329023000", "20260329033000", "Zwei"),
			prog("a.test", "20260329033000", "20260329043000", "Drei"),
		)
		res = mustParse(t, mar, Options{Zone: zrh, Now: utc("2026-03-29 00:00")})
		checkSchedule(t, res, [][2]string{
			{"2026-03-29 00:30", "2026-03-29 01:00"}, {"2026-03-29 01:00", "2026-03-29 01:30"},
			{"2026-03-29 01:30", "2026-03-29 02:30"},
		})
		if res.rep.Counts.TimeDerived != 2 || res.rep.Counts.Overlap != 0 {
			t.Fatalf("counts %+v", res.rep.Counts)
		}

		// With offsets across both changes: as written, no flag.
		off := doc(chanEl("a.test", "A"),
			prog("a.test", "20261025023000 +0200", "20261025020000 +0100", "A"),
			prog("a.test", "20261025020000 +0100", "20261025030000 +0100", "B"),
		)
		res = mustParse(t, off, Options{Zone: zrh, Now: utc("2026-10-25 00:00")})
		checkSchedule(t, res, [][2]string{{"2026-10-25 00:30", "2026-10-25 01:00"}, {"2026-10-25 01:00", "2026-10-25 02:00"}})
		if res.rep.Counts.TimeAmbiguous+res.rep.Counts.TimeDerived != 0 {
			t.Fatalf("counts %+v", res.rep.Counts)
		}
	})
}

func checkSchedule(t *testing.T, res result, want [][2]string) {
	t.Helper()
	if len(res.programmes) != len(want) {
		t.Fatalf("%d programmes, want %d (%+v)", len(res.programmes), len(want), res.rep.Counts)
	}
	for i, w := range want {
		p := res.programmes[i]
		if !p.Start.Equal(utc(w[0])) || !p.Stop.Equal(utc(w[1])) {
			t.Errorf("%d %s: %v to %v, want %s to %s UTC", i, p.Title, p.Start, p.Stop, w[0], w[1])
		}
	}
}
