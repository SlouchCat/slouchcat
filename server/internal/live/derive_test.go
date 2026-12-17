package live

import (
	"fmt"
	"testing"
)

// TestDeriveFromName: prefix, quality and backup mark of a channel name and the suggested name of a
// viewers' group, by the rules of plan section 20.3.2 (the mockup's names).
func TestDeriveFromName(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		prefix  string
		quality string
		backup  bool
	}{
		{"DE: Das Neue HD", "DE", "HD", false},
		{"UK | News 24 FHD", "UK", "FHD", false},
		{"CH|Sport Alpin 1 4K", "CH", "4K", false},
		{"US: Movies uhd", "US", "4K", false},
		{"FR: Cinema hevc", "FR", "HEVC", false},
		{"IT: Notizie SD", "IT", "SD", false},
		{"Sport Alpin 1 HD (backup)", "", "HD", true},
		{"DE: Kino +1", "DE", "", true},
		{"DE: Kino ALT", "DE", "", true},
		{"DE: Kino BACKUP 2", "DE", "", true},
		{"DE: Altstadt TV", "DE", "", false}, // «Alt» inside a word is no mark
		{"DE: Kino Alt", "DE", "", false},    // the word ALT only in capitals
		{"De: Klein", "", "", false},         // two capitals
		{"DEU: Drei", "", "", false},         // exactly two
		{"DE  : Zwei Leerzeichen", "", "", false},
		{"DE  | Zwei Leerzeichen", "", "", false}, // at most one space before the '|'
		{"DE", "", "", false},
		{"HD", "", "HD", false},
		{"Atelier", "", "", false},
		{"", "", "", false},
	} {
		got := deriveFromName(c.name)
		if got != (derived{prefix: c.prefix, quality: c.quality, backup: c.backup}) {
			t.Errorf("deriveFromName(%q) = %+v, want prefix %q quality %q backup %v", c.name, got, c.prefix, c.quality, c.backup)
		}
	}
	for title, want := range map[string]string{
		"CH| SPORT ALPIN":     "Sport Alpin",
		"DE: NEWS HD":         "News HD",
		"UK | KIDS 4K":        "Kids 4K",
		"DE: SPORT 1 VIP":     "Sport 1 VIP",
		"DE: TV-SENDER/KINO":  "TV-Sender/Kino",
		"DE: A BIS Z":         "A Bis Z",
		"DE: Sport Alpin":     "Sport Alpin", // a mixed spelling stays
		"FR: Cinéma":          "Cinéma",
		"Sport":               "Sport",
		"QRT":                 "Qrt",
		"TV":                  "TV",  // no run of three capitals
		"DE:":                 "DE:", // only a prefix: the title
		"CH|   MUSIK   ":      "Musik",
		"De: SPORT":           "De: SPORT", // no prefix, a mixed spelling
		"XXL PPV":             "XXL PPV",
		"ÖSTERREICH UND MEHR": "Österreich Und Mehr",
		"SPORT  ALPIN":        "Sport  Alpin", // the spaces stay
	} {
		if got := suggestGroupName(title); got != want {
			t.Errorf("suggestGroupName(%q) = %q, want %q", title, got, want)
		}
	}
	for title, want := range map[string]string{"CH| SPORT": "CH", "UK | Kids": "UK", "DE:Film": "DE", "Sport": "", "": ""} {
		if got := namePrefix(title); got != want {
			t.Errorf("namePrefix(%q) = %q, want %q", title, got, want)
		}
	}
}

// TestDeriveBackfill: entries with derived = 0 (as migration 00108 leaves them) carry their prefix,
// quality and backup mark after the start, over several portions; an entry already derived with
// the rules of the code is not computed again.
func TestDeriveBackfill(t *testing.T) {
	e := newEnv(t, false)
	ctx := t.Context()
	n := 2*derivePortion + 7
	for _, q := range []string{
		`INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at) VALUES (1, 'list', 'Liste', 'enc', 'http://198.51.100.9', 1, 1)`,
		`INSERT INTO live_source_groups (id, source_id, title, chosen, created_at) VALUES (1, 1, 'DE: Sport', 1, 1)`,
		fmt.Sprintf(`WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < %d)
			INSERT INTO live_source_entries (source_id, source_key, source_group_id, name, stream_url_enc, created_at)
			SELECT 1, 'k' || n, 1, CASE n %% 3 WHEN 0 THEN 'DE: Sport ' || n || ' HD' WHEN 1 THEN 'UK | Sport ' || n || ' 4K (backup)' ELSE 'Sport ' || n END, 'enc', 1
			FROM i`, n),
		// Derived already with the rules of the code: stays as it is, even where it is wrong.
		fmt.Sprintf(`INSERT INTO live_source_entries (source_id, source_key, source_group_id, name, stream_url_enc, prefix, derived, created_at)
			VALUES (1, 'done', 1, 'FR: Kino', 'enc', 'XX', %d, 1)`, deriveVersion),
	} {
		if _, err := e.db.Write.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	e.start()
	count := func(query string) int {
		t.Helper()
		var c int
		if err := e.db.Read.QueryRowContext(ctx, query).Scan(&c); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return c
	}
	if got := count(fmt.Sprintf(`SELECT count(*) FROM live_source_entries WHERE derived <> %d`, deriveVersion)); got != 0 {
		t.Errorf("%d entries left without derived values", got)
	}
	for query, want := range map[string]int{
		`SELECT count(*) FROM live_source_entries WHERE prefix = 'DE' AND quality = 'HD' AND backup = 0`: n / 3,
		`SELECT count(*) FROM live_source_entries WHERE prefix = 'UK' AND quality = '4K' AND backup = 1`: (n + 2) / 3,
		`SELECT count(*) FROM live_source_entries WHERE prefix = '' AND quality = '' AND backup = 0`:     (n + 1) / 3,
		`SELECT count(*) FROM live_source_entries WHERE source_key = 'done' AND prefix = 'XX'`:           1,
	} {
		if got := count(query); got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}
}
