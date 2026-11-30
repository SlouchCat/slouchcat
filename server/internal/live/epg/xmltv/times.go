package xmltv

import (
	"errors"
	"slices"
	"strings"
	"time"
)

// wall is an XMLTV time as written: "YYYYMMDDhhmm[ss] [±hh[:]mm|Z]" (09 section 4).
type wall struct {
	y, mo, d, h, mi, s int
	off                int // seconds east of UTC
	hasOff             bool
}

var errTime = errors.New("xmltv: unreadable time")

// parseWall reads a time tolerantly: 12 or 14 digits, then optionally white space and an offset
// with or without colon, or Z. A shorter form (only a date) is unreadable.
func parseWall(s string) (wall, error) {
	s = strings.TrimSpace(s)
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i != 12 && i != 14 {
		return wall{}, errTime
	}
	num := func(a, b int) int {
		n := 0
		for _, c := range s[a:b] {
			n = n*10 + int(c-'0')
		}
		return n
	}
	w := wall{y: num(0, 4), mo: num(4, 6), d: num(6, 8), h: num(8, 10), mi: num(10, 12)}
	if i == 14 {
		w.s = num(12, 14)
	}
	if w.y < 1900 || w.y > 2999 || w.mo < 1 || w.mo > 12 || w.d < 1 || w.h > 23 || w.mi > 59 || w.s > 59 ||
		w.d > time.Date(w.y, time.Month(w.mo)+1, 0, 0, 0, 0, 0, time.UTC).Day() {
		return wall{}, errTime
	}
	rest := strings.TrimSpace(s[i:])
	switch {
	case rest == "":
		return w, nil
	case rest == "Z" || rest == "z":
		w.hasOff = true
		return w, nil
	case rest[0] != '+' && rest[0] != '-':
		return wall{}, errTime
	}
	sign, d := 1, strings.Replace(rest[1:], ":", "", 1)
	if rest[0] == '-' {
		sign = -1
	}
	if len(d) != 4 {
		return wall{}, errTime
	}
	for _, c := range d {
		if c < '0' || c > '9' {
			return wall{}, errTime
		}
	}
	hh, mm := int(d[0]-'0')*10+int(d[1]-'0'), int(d[2]-'0')*10+int(d[3]-'0')
	if hh > 14 || mm > 59 {
		return wall{}, errTime
	}
	w.off, w.hasOff = sign*(hh*3600+mm*60), true
	return w, nil
}

// resolution of a wall time in a zone.
type resolution int

const (
	resExact     resolution = iota
	resGap                  // does not exist (spring): the first valid time after the gap
	resAmbiguous            // exists twice (autumn): first and second reading
)

// resolve turns w into Unix seconds (09 section 4, O-2): with offset unambiguous; without in
// loc. In the gap of a clock change the result is the first valid time (the instant of the
// change); in the doubled hour first is the earlier reading and second the later one. It does
// not rely on time.Date, whose choice in both cases the Go documentation leaves open.
func resolve(w wall, loc *time.Location) (first, second int64, r resolution) {
	naive := time.Date(w.y, time.Month(w.mo), w.d, w.h, w.mi, w.s, 0, time.UTC).Unix()
	if w.hasOff {
		return naive - int64(w.off), 0, resExact
	}
	if loc == nil {
		loc = time.UTC
	}
	offAt := func(u int64) int64 {
		_, o := time.Unix(u, 0).In(loc).Zone()
		return int64(o)
	}
	var valid []int64
	for _, o := range []int64{offAt(naive - 86400), offAt(naive), offAt(naive + 86400)} {
		u := naive - o
		if offAt(u) == o && !slices.Contains(valid, u) {
			valid = append(valid, u)
		}
	}
	switch len(valid) {
	case 1:
		return valid[0], 0, resExact
	case 2:
		return min(valid[0], valid[1]), max(valid[0], valid[1]), resAmbiguous
	}
	// In the gap: read with the offset before the change, the instant lies after the change;
	// the period it lies in starts at the change.
	u := naive - offAt(naive-86400)
	start, _ := time.Unix(u, 0).In(loc).ZoneBounds()
	if start.IsZero() || start.Unix() > u {
		return u, 0, resGap
	}
	return start.Unix(), 0, resGap
}
