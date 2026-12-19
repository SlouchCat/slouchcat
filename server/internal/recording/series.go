package recording

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Series and episodes (concept 32 section 7.7, K32-T-34, K32-T-55): which programme belongs to a
// series, which two airings are the same episode and which recordings stand together as a series.
// Everything here comes from the programme data; a future programme has no id of a metadata
// service.

// foldTitle is a title as series and episodes compare it: without case, with the forms of the
// characters unified (NFKC) and the white space collapsed.
func foldTitle(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(norm.NFKC.String(s)), unicode.IsSpace), " ")
}

// normSeriesID is a series id of the programme data as series compare it (finding of the review of
// package 3a): programme data after the pattern of Gracenote name the same series in episodes as
// EP01234567 and in series rows as SH01234567, so an id of the form «EP or SH, then only digits»
// counts by its digits. Every other id is compared as it is.
func normSeriesID(id string) string {
	if len(id) > 2 && (strings.HasPrefix(id, "EP") || strings.HasPrefix(id, "SH")) {
		digits := id[2:]
		if strings.IndexFunc(digits, func(r rune) bool { return r < '0' || r > '9' }) < 0 {
			return digits
		}
	}
	return id
}

// inSeries reports whether a programme (its series id and title) belongs to the series of a rule
// (K32-T-34): when both have a series id, the ids decide; otherwise the titles.
func inSeries(ruleSeriesID, ruleTitle, seriesID, title string) bool {
	if ruleSeriesID != "" && seriesID != "" {
		return normSeriesID(ruleSeriesID) == normSeriesID(seriesID)
	}
	return foldTitle(ruleTitle) != "" && foldTitle(ruleTitle) == foldTitle(title)
}

// seriesKey is the stored key of the series of a programme (K32-T-55): its normalised series id, or
// without one its folded title, as a digest of 32 hex characters with a fixed size. It never leaves
// the server: a plain digest of a title can be tried against the titles of the guide and is the
// same in every account. Outside it is outKey.
func seriesKey(seriesID, title string) string {
	src := "title:" + foldTitle(title)
	if seriesID != "" {
		src = "id:" + normSeriesID(seriesID)
	}
	sum := sha256.Sum256([]byte(src))
	return hex.EncodeToString(sum[:16])
}

// outKey is the key of a group as it leaves the server (LiveRecording.seriesKey, the parameter
// series of listLiveRecordings): an HMAC-SHA256 of the account and the stored key with the secret
// of the server (WithSeriesSecret), 32 hex characters. It names no title and differs between
// accounts; the same secret keeps it across restarts.
func (s *Service) outKey(account int64, key string) string {
	mac := hmac.New(sha256.New, s.seriesSecret)
	mac.Write([]byte(strconv.FormatInt(account, 10) + ":" + key))
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

// episode is what tells an episode apart, from the strongest key to the weakest (K32-T-34): the
// episode id of the programme data, season and episode, the subtitle.
type episode struct {
	id              string
	season, episode int
	subtitle        string // folded; empty when empty or equal to the title
	// fromMatch: season and episode come from the match with the metadata services, not from the
	// programme data (section 7.7, package 5a); sameRuleEpisode.
	fromMatch bool
}

// episodeOf returns the keys a programme or a recording has.
func episodeOf(episodeID string, season, number int, title, subtitle string) episode {
	e := episode{id: episodeID}
	if season > 0 && number > 0 {
		e.season, e.episode = season, number
	}
	if sub := foldTitle(subtitle); sub != "" && sub != foldTitle(title) {
		e.subtitle = sub
	}
	return e
}

// hasKey reports whether the episode has any key: a programme with one is «serienartig»
// (K32-T-55).
func (e episode) hasKey() bool { return e.id != "" || e.season > 0 || e.subtitle != "" }

// commonKey reports whether two airings have a kind of episode key in common.
func commonKey(a, b episode) bool {
	return (a.id != "" && b.id != "") || (a.season > 0 && b.season > 0) || (a.subtitle != "" && b.subtitle != "")
}

// sameRuleEpisode is sameEpisode for a programme p and an episode h the account has (planRule): the
// numbering of a metadata service can differ from the broadcaster's, and no episode is skipped on
// suspicion (decision of the coordinator on 7.7, H-3). So season and episode that h has only from
// its match make p the same episode only when no common key of the programme data contradicts it:
// when both have a subtitle and the subtitles differ, p is recorded.
func sameRuleEpisode(p, h episode) bool {
	if !sameEpisode(p, h) {
		return false
	}
	if h.fromMatch && (p.id == "" || h.id == "") && p.subtitle != "" && h.subtitle != "" && p.subtitle != h.subtitle {
		return false
	}
	return true
}

// sameEpisode reports whether two airings are the same episode: they have a kind of key in common
// and their strongest common key is equal (K32-T-34). Without a common kind they are not known to
// be the same, and the programme is recorded: no episode is skipped on suspicion.
func sameEpisode(a, b episode) bool {
	switch {
	case a.id != "" && b.id != "":
		return a.id == b.id
	case a.season > 0 && b.season > 0:
		return a.season == b.season && a.episode == b.episode
	case a.subtitle != "" && b.subtitle != "":
		return a.subtitle == b.subtitle
	}
	return false
}
