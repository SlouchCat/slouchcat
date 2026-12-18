package live

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// What the channel list derives from names (concept 31 package 14, plan section 20.3.2, the rules of
// the mockup): the prefix of a name or a group title, the quality and the backup mark of an entry,
// and the suggested name of a viewers' group. The values are stored on the entry with the version of
// the rules; deriveVersion goes up whenever a rule changes, and the start fills every entry with an
// older version again (backfillDerived).
const (
	deriveVersion = 1
	// derivePortion: entries per write transaction of the backfill, so a sync or an administrator
	// waits at most one short portion (25 000 entries of a big source are 50 portions).
	derivePortion = 500
)

// derived are the values derived from the name of an entry.
type derived struct {
	prefix  string
	quality string
	backup  bool
}

// deriveFromName returns the prefix, the quality and the backup mark of a channel name.
func deriveFromName(name string) derived {
	return derived{prefix: namePrefix(name), quality: nameQuality(name), backup: nameBackup(name)}
}

// namePrefix returns the two capitals at the start of a name or a group title when ':' or '|'
// follows, with at most one space before the '|' («DE:», «UK |»): «DE», «UK»; else "".
func namePrefix(name string) string {
	if len(name) < 3 || !isUpperASCII(name[0]) || !isUpperASCII(name[1]) {
		return ""
	}
	rest := name[2:]
	if rest[0] == ':' || rest[0] == '|' || strings.HasPrefix(rest, " |") {
		return name[:2]
	}
	return ""
}

func isUpperASCII(b byte) bool { return b >= 'A' && b <= 'Z' }

// nameQuality returns the quality the last word of a name names, without regard to case: 4K or UHD
// gives 4K; FHD, HD, SD and HEVC themselves; else "" («Ohne Angabe»). Words that mark a backup
// («(backup)», «backup», «+1», «ALT») after it do not count as the last word: «Sport 1 HD (backup)»
// is HD, as the mockup's data has it.
func nameQuality(name string) string {
	words := strings.Fields(name)
	for len(words) > 0 && isBackupWord(words[len(words)-1]) {
		words = words[:len(words)-1]
	}
	if len(words) == 0 {
		return ""
	}
	switch w := strings.ToUpper(words[len(words)-1]); w {
	case "4K", "UHD":
		return "4K"
	case "FHD", "HD", "SD", "HEVC":
		return w
	}
	return ""
}

// nameBackup reports whether a name marks a backup channel: the word «backup» without regard to
// case, «+1», or the word «ALT».
func nameBackup(name string) bool {
	if strings.Contains(name, "+1") {
		return true
	}
	for _, w := range strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if strings.EqualFold(w, "backup") || w == "ALT" {
			return true
		}
	}
	return false
}

// isBackupWord reports whether a word of a name (split at spaces) is only a backup mark.
func isBackupWord(w string) bool {
	return w == "+1" || w == "ALT" || strings.EqualFold(strings.Trim(w, "()[]"), "backup")
}

// keepCaps are the short forms the suggested group name keeps in capitals.
var keepCaps = map[string]bool{"TV": true, "HD": true, "FHD": true, "UHD": true, "SD": true, "HEVC": true,
	"4K": true, "8K": true, "VIP": true, "PPV": true, "XXL": true}

// suggestGroupName returns the suggested name of a viewers' group for a group title: the title
// without its prefix; a title all in capitals gets a capital at the start of every word («CH| SPORT
// ALPIN» becomes «Sport Alpin»), short forms (keepCaps), words with digits and words under two
// characters stay; a mixed spelling stays as it is; a title that is only a prefix («DE:») stays the
// title. Computed when read, never stored; the browser computes none of it (rule 12).
func suggestGroupName(title string) string {
	s := title
	if namePrefix(s) != "" {
		s = strings.TrimLeft(s[2:], " ")
		s = s[1:] // the ':' or '|'
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return strings.TrimSpace(title)
	}
	if s != strings.ToUpper(s) || !hasCapitalRun(s, 3) {
		return s
	}
	var b strings.Builder
	word := []rune{}
	flush := func() {
		w := string(word)
		switch {
		case keepCaps[w] || strings.ContainsFunc(w, unicode.IsDigit) || len(word) < 2:
			b.WriteString(w)
		default:
			b.WriteRune(word[0])
			b.WriteString(strings.ToLower(string(word[1:])))
		}
		word = word[:0]
	}
	for _, r := range s {
		if unicode.IsSpace(r) || r == '-' || r == '/' {
			flush()
			b.WriteRune(r)
			continue
		}
		word = append(word, r)
	}
	flush()
	return b.String()
}

// hasCapitalRun reports whether s holds n capital letters in a row.
func hasCapitalRun(s string, n int) bool {
	run := 0
	for _, r := range s {
		if unicode.IsUpper(r) {
			if run++; run >= n {
				return true
			}
			continue
		}
		run = 0
	}
	return false
}

// backfillDerived fills the derived values of every entry computed with older rules than the code
// (after migration 00108 all of them, derived = 0), in portions of derivePortion, each in a write
// transaction of its own. It runs at start before the catalog loads.
func (s *Service) backfillDerived(ctx context.Context) error {
	for {
		var n int
		err := s.tx(ctx, func(q *liveq.Queries) error {
			rows, err := q.ListLiveSourceEntriesToDerive(ctx, liveq.ListLiveSourceEntriesToDeriveParams{Version: deriveVersion, Limit: derivePortion})
			if err != nil {
				return fmt.Errorf("list entries to derive: %w", err)
			}
			n = len(rows)
			for _, r := range rows {
				d := deriveFromName(r.Name)
				if err := q.SetLiveSourceEntryDerived(ctx, liveq.SetLiveSourceEntryDerivedParams{Prefix: d.prefix, Quality: d.quality,
					Backup: boolInt(d.backup), Derived: deriveVersion, ID: r.ID}); err != nil {
					return fmt.Errorf("store derived values: %w", err)
				}
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("live: derive from names: %w", err)
		}
		if n < derivePortion {
			return nil
		}
	}
}
