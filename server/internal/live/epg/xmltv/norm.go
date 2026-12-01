package xmltv

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// NormTitle normalises a title for comparisons (09 6.2, "prog_title_norm"; epg_programmes and
// epg_titles.text_norm): lower case, accents removed, every run of characters that are neither
// letters nor digits (white space, punctuation) as one space, trimmed. Additions like "(Wh.)"
// stay words of the title (09 O-10). Reminders, recordings and programmeRef (8 hex digits of
// this text, OT-28-31) all use this one function. A change of it needs the stored forms renormalised:
// epg_titles.text_norm keeps its first form (the import inserts titles with ON CONFLICT DO NOTHING),
// and the series rules find their programmes through it (live_recording_rules.title_norm, review N-4).
func NormTitle(s string) string {
	var b strings.Builder
	space := false
	for _, r := range norm.NFD.String(s) {
		switch {
		case unicode.Is(unicode.Mn, r):
			continue
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(unicode.ToLower(r))
		default:
			space = true
		}
	}
	return b.String()
}
