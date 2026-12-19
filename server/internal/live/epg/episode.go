package epg

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// The episode data of a programme (concept 32 section 7.7, K32-T-33). These are readers of foreign
// data: each value has a hard length limit, and a value that does not read safely stays empty
// without failing the read. Nothing is guessed.

// episodeNum is an episode-num element: its system and its text.
type episodeNum struct {
	System string `xml:"system,attr"`
	Value  string `xml:",chardata"`
}

var (
	// onscreenSE and onscreenX are the two forms of an onscreen number that read safely: «S02E05»
	// (also lower case, with one space between) and «2x05». The second takes at most three digits of
	// season and four of episode, so a resolution such as «1920x1080» is no episode.
	onscreenSE = regexp.MustCompile(`^[Ss]([0-9]{1,4}) ?[Ee]([0-9]{1,5})$`)
	onscreenX  = regexp.MustCompile(`^([0-9]{1,3})[xX]([0-9]{1,4})$`)
)

// episodeNumbers is the one-based season and episode of a programme from the first readable
// episode-num of the system xmltv_ns and of the system onscreen; 0 when unknown. xmltv_ns goes first.
// Only when it has no season and onscreen has season and episode with no other episode number does
// onscreen hold; when the episode numbers of the two differ, xmltv_ns stays (nothing is guessed).
func episodeNumbers(ns []episodeNum) (season, episode int) {
	var nsS, nsE, onS, onE int
	var nsOK, onOK bool
	for _, n := range ns {
		if !nsOK && strings.TrimSpace(n.System) == "xmltv_ns" {
			nsS, nsE, nsOK = xmltvNS(n.Value)
		}
		if !onOK && strings.TrimSpace(n.System) == "onscreen" {
			onS, onE, onOK = onscreen(n.Value)
		}
	}
	switch {
	case nsOK && (nsS > 0 || !onOK || (nsE != 0 && nsE != onE)):
		return nsS, nsE
	case onOK:
		return onS, onE
	}
	return 0, 0
}

// xmltvNS reads «season.episode.part» of the system xmltv_ns: each part zero-based, optionally «n/total»,
// empty when unknown, white space allowed. ok is false when a part does not read or neither season nor
// episode is known.
func xmltvNS(v string) (season, episode int, ok bool) {
	if len(v) > maxEpisodeNum {
		return 0, 0, false
	}
	v = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, v)
	parts := strings.Split(v, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, 0, false
	}
	season, ok1 := nsPart(parts[0], maxSeason)
	episode, ok2 := nsPart(parts[1], maxEpisode)
	if len(parts) == 3 {
		if _, ok := nsPart(parts[2], maxEpisode); !ok {
			return 0, 0, false
		}
	}
	if !ok1 || !ok2 || (season == 0 && episode == 0) {
		return 0, 0, false
	}
	return season, episode, true
}

// nsPart reads one zero-based part «n» or «n/total» as one-based; 0 for an empty part. ok is false for
// a part that does not read or is over max.
func nsPart(p string, max int) (int, bool) {
	n, total, slash := strings.Cut(p, "/")
	if slash && !digits(total, 6) {
		return 0, false
	}
	if n == "" {
		return 0, true
	}
	if !digits(n, 6) {
		return 0, false
	}
	v, err := strconv.Atoi(n)
	if err != nil || v+1 > max {
		return 0, false
	}
	return v + 1, true
}

// onscreen reads an onscreen number in one of the forms «S02E05» or «2x05»; anything else is unknown.
func onscreen(v string) (season, episode int, ok bool) {
	v = strings.TrimSpace(v)
	if len(v) > maxEpisodeNum {
		return 0, 0, false
	}
	m := onscreenSE.FindStringSubmatch(v)
	if m == nil {
		m = onscreenX.FindStringSubmatch(v)
	}
	if m == nil {
		return 0, 0, false
	}
	season, _ = strconv.Atoi(m[1])
	episode, _ = strconv.Atoi(m[2])
	if season < 1 || season > maxSeason || episode < 1 || episode > maxEpisode {
		return 0, 0, false
	}
	return season, episode, true
}

// progID is the series and episode id of the first readable episode-num of the system dd_progid: the
// part before the dot is the series id; the whole id is the episode id only when it has an episode part
// after the dot that is not all zeros.
func progID(ns []episodeNum) (series, episode string) {
	for _, n := range ns {
		if strings.TrimSpace(n.System) != "dd_progid" {
			continue
		}
		v := strings.TrimSpace(n.Value)
		if v == "" || len(v) > maxProgID || strings.ContainsFunc(v, func(r rune) bool { return !progIDRune(r) }) {
			continue
		}
		s, rest, dot := strings.Cut(v, ".")
		if s == "" || strings.Contains(rest, ".") {
			continue
		}
		if !dot || strings.Trim(rest, "0") == "" {
			return s, ""
		}
		return s, v
	}
	return "", ""
}

// progIDRune reports a character a dd_progid may have: ASCII letters, digits, dot, hyphen, underscore.
func progIDRune(r rune) bool {
	return r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '-' || r == '_')
}

// categories are the category elements in the order of the file: cleaned, each at most maxCategory
// characters, without empty ones and repetitions, at most maxCategories; nil when none.
func categories(cs []string) []string {
	var out []string
	for _, c := range cs {
		if len(out) == maxCategories {
			break
		}
		if c = cleanText(c, maxCategory); c != "" && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

// year is the year of the first non-empty date: four digits that start an XMLTV date («2024»,
// «202401», «20240131», with a time of day and a zone) or a date with separators («2024-01-31»); 0
// otherwise.
func year(ds []string) int {
	for _, d := range ds {
		d = strings.TrimSpace(d)
		if d == "" {
			continue
		}
		rest := strings.TrimLeft(d, "0123456789")
		run := len(d) - len(rest)
		if run < 4 || run > 14 || run%2 != 0 || (rest != "" && !strings.ContainsRune(" +-Z", rune(rest[0]))) {
			return 0
		}
		y, _ := strconv.Atoi(d[:4])
		if y < 1000 {
			return 0
		}
		return y
	}
	return 0
}

// digits reports a non-empty run of at most max ASCII digits.
func digits(s string, max int) bool {
	if s == "" || len(s) > max {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
