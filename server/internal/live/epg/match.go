package epg

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Limits of the suggestions.
const (
	// MaxCandidates is the most candidates of a suggestion.
	MaxCandidates = 5
	// minScore is the least similarity of a candidate (Dice coefficient of the letter pairs).
	minScore = 0.5
	// commonToken: a word in more programme channels than this does not bring candidates on its
	// own («tv», «sport»), so a suggestion compares a bounded number of names.
	commonToken = 500
)

// Ours is a channel of the server with its current mapping.
type Ours struct {
	ChannelID int64
	TvgID     string // tvg-id of the list, epg_channel_id of Xtream
	Name      string
	// Mode, SourceID and EpgID are the stored mapping (model.LiveEpg*). A manual mapping without a
	// source is the administrator's «Keine» and stays.
	Mode     string
	SourceID int64
	EpgID    string
}

// Theirs is a channel of the programme data of one source (from a read: Channel).
type Theirs struct {
	SourceID int64
	ID       string
	Names    []string
	Upcoming bool
	Current  string
}

// Result is the mapping of one channel after a run.
type Result struct {
	ChannelID int64
	Mode      string // model.LiveEpg*
	SourceID  int64  // with EpgID the mapped programme channel; 0 for none
	EpgID     string
	// Candidates are the suggestion of a channel left without a mapping, most similar first, with
	// the programme running there as the evidence (section 13.3 rule 3).
	Candidates []Candidate
}

// Candidate is a programme channel a suggestion offers.
type Candidate struct {
	SourceID int64
	EpgID    string
	Name     string
	Current  string
	Score    float64
}

// plusN finds a «+1»-like time shift in a name («+1», «+ 24»).
var plusN = regexp.MustCompile(`\+\s*\d`)

// qualityWords are left out of a name (section 13.3 rule 2).
var qualityWords = map[string]bool{"hd": true, "uhd": true, "fhd": true, "sd": true, "4k": true, "hevc": true}

// Match maps the channels of the server to the programme data (section 13.3):
//
//  1. automatically by id when the id of the channel equals an id of the programme data (without
//     case and white space) and that channel has a programme in the next 24 hours, in exactly
//     one source;
//  2. automatically by name when the full cleaned name (lower case, without punctuation and
//     without hd, uhd, fhd, sd, 4k, hevc) occurs exactly once in the programme data and exactly once
//     among the channels, and the name has no «+1»-like shift;
//  3. everything else is a suggestion, sorted by similarity.
//
// Manual mappings are never changed; one whose programme channel is gone is stale and stays, and
// becomes manual again when it comes back. Automatic mappings are made anew on every run.
func Match(ours []Ours, theirs []Theirs) []Result {
	type key struct {
		source int64
		id     string
	}
	present := map[key]bool{}
	byID := map[string][]int{}
	byName := map[string][]int{}
	byToken := map[string][]int{}
	for i, t := range theirs {
		present[key{t.SourceID, t.ID}] = true
		byID[normID(t.ID)] = append(byID[normID(t.ID)], i)
		seen := map[string]bool{}
		tokens := map[string]bool{}
		for _, n := range t.Names {
			nn := normName(n)
			if nn == "" || seen[nn] {
				continue
			}
			seen[nn] = true
			byName[nn] = append(byName[nn], i)
			for _, w := range strings.Fields(nn) {
				tokens[w] = true
			}
		}
		for w := range tokens {
			byToken[w] = append(byToken[w], i)
		}
	}
	ourNames := map[string]int{}
	for _, o := range ours {
		ourNames[normName(o.Name)]++
	}

	out := make([]Result, 0, len(ours))
	for _, o := range ours {
		r := Result{ChannelID: o.ChannelID, Mode: model.LiveEpgNone}
		switch {
		case (o.Mode == model.LiveEpgManual || o.Mode == model.LiveEpgStale) && o.SourceID == 0:
			r.Mode = model.LiveEpgManual // «Keine» of the administrator
		case o.Mode == model.LiveEpgManual || o.Mode == model.LiveEpgStale:
			r.Mode, r.SourceID, r.EpgID = model.LiveEpgStale, o.SourceID, o.EpgID
			if present[key{o.SourceID, o.EpgID}] {
				r.Mode = model.LiveEpgManual
			}
		default:
			if i, ok := byIDMatch(byID[normID(o.TvgID)], theirs, o.TvgID); ok {
				r.Mode, r.SourceID, r.EpgID = model.LiveEpgByID, theirs[i].SourceID, theirs[i].ID
				break
			}
			nn := normName(o.Name)
			if ms := byName[nn]; nn != "" && len(ms) == 1 && ourNames[nn] == 1 && !plusN.MatchString(o.Name) {
				r.Mode, r.SourceID, r.EpgID = model.LiveEpgByName, theirs[ms[0]].SourceID, theirs[ms[0]].ID
				break
			}
			r.Candidates = candidates(o, theirs, byToken, byID[normID(o.TvgID)])
		}
		out = append(out, r)
	}
	return out
}

// byIDMatch is the one programme channel among ms with a programme in the next 24 hours.
func byIDMatch(ms []int, theirs []Theirs, id string) (int, bool) {
	if normID(id) == "" {
		return 0, false
	}
	found, n := 0, 0
	for _, i := range ms {
		if theirs[i].Upcoming {
			found, n = i, n+1
		}
	}
	return found, n == 1
}

// candidates are the programme channels most similar to o by name (and id), at least minScore:
// those sharing a word of the name, and sameID, those with the same id.
func candidates(o Ours, theirs []Theirs, byToken map[string][]int, sameID []int) []Candidate {
	name := simName(o.Name)
	ws := strings.Fields(name)
	pool := map[int]bool{}
	for _, i := range sameID {
		pool[i] = true
	}
	for _, w := range ws {
		if len(byToken[w]) <= commonToken {
			for _, i := range byToken[w] {
				pool[i] = true
			}
		}
	}
	if len(pool) == 0 && len(ws) > 0 { // only common words: compare with those of the rarest
		var rare []int
		for _, w := range ws {
			if l := byToken[w]; len(l) > 0 && (rare == nil || len(l) < len(rare)) {
				rare = l
			}
		}
		for _, i := range rare[:min(len(rare), commonToken)] {
			pool[i] = true
		}
	}
	ours := pairs(name)
	id := pairs(normID(o.TvgID))
	var out []Candidate
	for i := range pool {
		t := theirs[i]
		best, bestName := 0.0, ""
		for _, n := range t.Names {
			if s := dice(ours, pairs(simName(n))); s > best {
				best, bestName = s, n
			}
		}
		if len(id) > 0 {
			if s := dice(id, pairs(normID(t.ID))); s > best {
				best = s
			}
		}
		if best < minScore {
			continue
		}
		if bestName == "" && len(t.Names) > 0 {
			bestName = t.Names[0]
		}
		out = append(out, Candidate{SourceID: t.SourceID, EpgID: t.ID, Name: bestName, Current: t.Current, Score: best})
	}
	slices.SortFunc(out, func(a, b Candidate) int {
		if c := cmp.Compare(b.Score, a.Score); c != 0 {
			return c
		}
		if c := cmp.Compare(a.SourceID, b.SourceID); c != 0 {
			return c
		}
		return strings.Compare(a.EpgID, b.EpgID)
	})
	return out[:min(len(out), MaxCandidates)]
}

// Search finds the programme channels whose id or display name contains q (without case, white
// space and punctuation), ordered by similarity like the candidates of a suggestion, at most limit
// (section 13.3 point 3: the administrator chooses another channel). Name is the display name most
// similar to q, the first when none is.
func Search(q string, theirs []Theirs, limit int) []Candidate {
	qn, qid := normName(q), normID(q)
	qs, qp := strings.ReplaceAll(qn, " ", ""), pairs(simName(q))
	idp := pairs(qid)
	var out []Candidate
	for _, t := range theirs {
		found := qid != "" && strings.Contains(normID(t.ID), qid)
		best, bestName := 0.0, ""
		for _, n := range t.Names {
			if qs != "" && strings.Contains(strings.ReplaceAll(normName(n), " ", ""), qs) {
				found = true
			}
			if s := dice(qp, pairs(simName(n))); s > best || bestName == "" {
				best, bestName = max(best, s), n
			}
		}
		if !found {
			continue
		}
		if s := dice(idp, pairs(normID(t.ID))); s > best {
			best = s
		}
		out = append(out, Candidate{SourceID: t.SourceID, EpgID: t.ID, Name: bestName, Current: t.Current, Score: best})
	}
	slices.SortFunc(out, func(a, b Candidate) int {
		if c := cmp.Compare(b.Score, a.Score); c != 0 {
			return c
		}
		if c := cmp.Compare(a.SourceID, b.SourceID); c != 0 {
			return c
		}
		return strings.Compare(a.EpgID, b.EpgID)
	})
	return out[:min(len(out), limit)]
}

// normID is an id without case and white space.
func normID(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

// words is a name in lower case with punctuation as spaces, as words.
func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// normName is the cleaned name of rule 2: lower case, without punctuation, without the quality
// words.
func normName(s string) string {
	ws := slices.DeleteFunc(words(s), func(w string) bool { return qualityWords[w] })
	return strings.Join(ws, " ")
}

// simName is the name the similarity compares: normName with a time shift kept as a word, so
// «Sat.1 +1» is less similar to «Sat.1» than to itself.
func simName(s string) string {
	n := normName(s)
	if plusN.MatchString(s) {
		n += " plus"
	}
	return n
}

// pairs are the letter pairs of s (without spaces between words), counted.
func pairs(s string) map[string]int {
	rs := []rune(strings.ReplaceAll(s, " ", ""))
	m := map[string]int{}
	for i := 0; i+1 < len(rs); i++ {
		m[string(rs[i:i+2])]++
	}
	if len(rs) == 1 {
		m[string(rs)]++
	}
	return m
}

// dice is the Dice coefficient of two pair counts: 1 for the same, 0 for nothing in common.
func dice(a, b map[string]int) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	common, na, nb := 0, 0, 0
	for p, c := range a {
		na += c
		common += min(c, b[p])
	}
	for _, c := range b {
		nb += c
	}
	return 2 * float64(common) / float64(na+nb)
}
