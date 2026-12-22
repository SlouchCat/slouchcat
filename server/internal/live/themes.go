package live

import (
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The suggestions for channel lists (concept 34, section 4.2) as data: a language from the prefix and
// the group of the source, a topic from words in group and name. A provider with unusual names gets few
// suggestions or none; own names, search and groups always work. Words are compared as themeWords
// makes them: lower case, no diacritics, everything but letters and digits is a space.

// languageCodes are the prefixes of names and groups («DE:», «UK |», a group «de»). CH is German unless
// the group says another language of Switzerland (swissWords).
var languageCodes = map[string]string{
	"de": model.LiveThemeGerman, "at": model.LiveThemeGerman, "ch": model.LiveThemeGerman, "ger": model.LiveThemeGerman,
	"fr": model.LiveThemeFrench, "it": model.LiveThemeItalian,
	"en": model.LiveThemeEnglish, "uk": model.LiveThemeEnglish, "gb": model.LiveThemeEnglish, "us": model.LiveThemeEnglish,
	"usa": model.LiveThemeEnglish, "ie": model.LiveThemeEnglish, "au": model.LiveThemeEnglish,
	"es": model.LiveThemeSpanish, "mx": model.LiveThemeSpanish, "pt": model.LiveThemePortuguese, "br": model.LiveThemePortuguese,
	"tr": model.LiveThemeTurkish,
}

// languageWords name a language in the group of the source.
var languageWords = map[string]string{
	"german": model.LiveThemeGerman, "germany": model.LiveThemeGerman, "deutsch": model.LiveThemeGerman,
	"deutschland": model.LiveThemeGerman, "deutsche": model.LiveThemeGerman, "allemagne": model.LiveThemeGerman,
	"austria": model.LiveThemeGerman, "osterreich": model.LiveThemeGerman, "oesterreich": model.LiveThemeGerman,
	"switzerland": model.LiveThemeGerman, "schweiz": model.LiveThemeGerman, "swiss": model.LiveThemeGerman,
	"french": model.LiveThemeFrench, "france": model.LiveThemeFrench, "francais": model.LiveThemeFrench,
	"francaise": model.LiveThemeFrench, "frankreich": model.LiveThemeFrench, "franzosisch": model.LiveThemeFrench,
	"romandie": model.LiveThemeFrench, "suisse": model.LiveThemeFrench,
	"italian": model.LiveThemeItalian, "italy": model.LiveThemeItalian, "italia": model.LiveThemeItalian,
	"italiano": model.LiveThemeItalian, "italiani": model.LiveThemeItalian, "italien": model.LiveThemeItalian,
	"italienisch": model.LiveThemeItalian, "ticino": model.LiveThemeItalian, "svizzera": model.LiveThemeItalian,
	"english": model.LiveThemeEnglish, "england": model.LiveThemeEnglish, "britain": model.LiveThemeEnglish,
	"british": model.LiveThemeEnglish, "englisch": model.LiveThemeEnglish, "ireland": model.LiveThemeEnglish,
	"uk": model.LiveThemeEnglish, "usa": model.LiveThemeEnglish, "american": model.LiveThemeEnglish,
	"spanish": model.LiveThemeSpanish, "spain": model.LiveThemeSpanish, "espana": model.LiveThemeSpanish,
	"espanol": model.LiveThemeSpanish, "spanien": model.LiveThemeSpanish, "spanisch": model.LiveThemeSpanish, //nolint:misspell // another language
	"portuguese": model.LiveThemePortuguese, "portugal": model.LiveThemePortuguese, "portugues": model.LiveThemePortuguese, //nolint:misspell // another language
	"portugiesisch": model.LiveThemePortuguese, "brazil": model.LiveThemePortuguese, "brasil": model.LiveThemePortuguese,
	"turkish": model.LiveThemeTurkish, "turkey": model.LiveThemeTurkish, "turkiye": model.LiveThemeTurkish,
	"turk": model.LiveThemeTurkish, "turkei": model.LiveThemeTurkish, "turkisch": model.LiveThemeTurkish, //nolint:misspell // another language
}

// swissWords are the words behind Switzerland in a group that mean its other languages.
var swissWords = map[string]string{"fr": model.LiveThemeFrench, "french": model.LiveThemeFrench, "it": model.LiveThemeItalian,
	"italian": model.LiveThemeItalian}

// topicRule finds a topic: phrases are whole words in a row, starts are beginnings of a word; a phrase
// of except anywhere in the text is a refusal.
type topicRule struct {
	theme                   string
	phrases, starts, except []string
}

var topicRules = []topicRule{
	{theme: model.LiveThemeSport,
		phrases: []string{"eurosport", "mysports", "skysport", "skysports", "beinsports", "bein", "dazn", "tennis", "football", "fussball",
			"futbol", "soccer", "bundesliga", "motorsport", "motorsports", "racing", "boxing", "golf", "nba", "nfl", "nhl", "ufc", "wwe",
			"espn", "arryadia", "sky bundesliga", "l equipe", "deportes", "esportes", "spor"}, //nolint:misspell // another language
		starts: []string{"sport"}},
	{theme: model.LiveThemeKids,
		phrases: []string{"kids", "kinder", "kinderprogramm", "children", "enfants", "enfant", "jeunesse", "bambini", "ninos", "infantil",
			"infantis", "cocuk", "kika", "toggo", "super rtl", "gulli", "boing", "nick", "nickelodeon", "nicktoons", "junior", "cbbc", //nolint:misspell // another language
			"cbeebies", "frisbee", "k2", "boomerang", "baby", "rai yoyo", "rai gulp", "piwi", "tiji", "disney"},
		starts: []string{"cartoon"}},
	{theme: model.LiveThemeNews,
		phrases: []string{"news", "nachrichten", "notizie", "noticias", "informations", "actualites", "actu", "haber", "haberler", "n tv",
			"ntv", "n24", "welt", "tagesschau", "tagesschau24", "phoenix", "cnn", "cnbc", "msnbc", "bloomberg", "jazeera", "bfm", "bfmtv",
			"bfm tv", "euronews", "cnews", "lci", "franceinfo", "france info", "france 24", "srf info", "tgcom24", "skynews", "sky tg24",
			"rai news 24", "rainews24"},
		except: []string{"n24 doku", "welt der wunder"}},
	{theme: model.LiveThemeDocs,
		phrases: []string{"doku", "dokus", "docu", "docus", "docs", "zdfinfo", "zdf info", "dmax", "discovery", "national geographic",
			"nat geo", "natgeo", "history", "planet", "planete", "curiosity", "animal planet", "ard alpha", "welt der wunder", "focus",
			"spiegel geschichte", "belgesel", "rai storia"},
		starts: []string{"dokument", "document"}},
	{theme: model.LiveThemeMusic,
		phrases: []string{"music", "musik", "musique", "musica", "muzik", "mtv", "vh1", "deluxe music", "jukebox", "deejay", "deejay tv",
			"radioitalia", "radio italia", "rtl 102 5", "mezzo", "stingray", "trace urban", "concert", "concerts"}},
	{theme: model.LiveThemeFilm,
		phrases: []string{"kino", "sinema", "cine", "iris", "hbo"},
		starts:  []string{"film", "movie", "cinema", "warner"}},
}

// themeWords returns the words of a text as the rules above name them, with a space around each: folded
// and decomposed, so the marks of é or ü fall away.
func themeWords(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte(' ')
	space := true
	for _, r := range norm.NFD.String(foldText(s)) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			space = false
		case !space:
			b.WriteByte(' ')
			space = true
		}
	}
	if !space {
		b.WriteByte(' ')
	}
	return b.String()
}

// leadCode returns the country or language code at the start of a name or a group in lower case: two or
// three capitals with a separator behind («DE: », «UK | », «[FR] », «|DE| »), or a text that is nothing
// but two letters; else "".
func leadCode(s string) string {
	s = strings.TrimLeft(s, " |[(")
	n := 0
	for n < len(s) && isUpperASCII(s[n]) {
		n++
	}
	if n == 2 || n == 3 {
		// A hyphen counts only with a space before it: «DE - Sport», not «DE-LUXE».
		if rest := strings.TrimLeft(s[n:], " "); rest != "" && strings.ContainsRune(":|])", rune(rest[0])) || strings.HasPrefix(s[n:], " - ") {
			return strings.ToLower(s[:n])
		}
	}
	if s = strings.TrimSpace(s); len(s) == 2 {
		return strings.ToLower(s)
	}
	return ""
}

// themeBit is the bit of a theme in a set of themes, 0 for an unknown one.
func themeBit(theme string) uint16 {
	if i := slices.Index(model.LiveThemes, theme); i >= 0 {
		return 1 << i
	}
	return 0
}

// groupThemes are the themes a group of the source gives its entries: languages and topics apart, since
// a code in the name of an entry goes before the language of its group.
func groupThemes(title string) (languages, topics uint16) {
	words := themeWords(title)
	fields := strings.Fields(words)
	swiss := slices.ContainsFunc(fields, func(w string) bool { return w == "ch" || w == "switzerland" || w == "schweiz" || w == "swiss" })
	var other uint16
	for i, w := range fields {
		languages |= themeBit(languageWords[w])
		if swiss && i > 0 {
			other |= themeBit(swissWords[w])
		}
	}
	switch {
	case other != 0:
		languages = other
	case languages == 0:
		languages = themeBit(languageCodes[leadCode(title)])
	}
	return languages, topicsOf(words)
}

// entryThemes are the themes of an entry of a group with the themes of groupThemes.
func entryThemes(name string, languages, topics uint16) uint16 {
	if own := themeBit(languageCodes[leadCode(name)]); own != 0 {
		// «CH: RTS 1» in a French group of Switzerland stays French.
		if leadCode(name) != "ch" || languages == 0 {
			languages = own
		}
	}
	return languages | topics | topicsOf(themeWords(name))
}

// topicFinders are topicRules with the spaces around their words, made once: they run on every tile of a
// list.
var topicFinders = func() []topicRule {
	pad := func(list []string, end string) []string {
		out := make([]string, 0, len(list))
		for _, p := range list {
			out = append(out, " "+p+end)
		}
		return out
	}
	out := make([]topicRule, 0, len(topicRules))
	for _, r := range topicRules {
		out = append(out, topicRule{theme: r.theme, phrases: slices.Concat(pad(r.phrases, " "), pad(r.starts, "")), except: pad(r.except, " ")})
	}
	return out
}()

// topicsOf returns the topics of words (themeWords).
func topicsOf(words string) uint16 {
	var out uint16
	in := func(p string) bool { return strings.Contains(words, p) }
	for _, r := range topicFinders {
		if slices.ContainsFunc(r.phrases, in) && !slices.ContainsFunc(r.except, in) {
			out |= themeBit(r.theme)
		}
	}
	return out
}
