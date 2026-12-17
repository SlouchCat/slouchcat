package live

import (
	"fmt"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestSyncWritesEntries (plan 20.3.4): a sync writes every entry to the channel list of the source
// and a channel only for the entries of chosen groups; a missing entry is marked with its channel;
// an update of the source keeps the choice of its groups (package 14.4: the groups are chosen in the
// channel list, not with the source).
func TestSyncWritesEntries(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	ctx := t.Context()
	a := e.answer()
	a.set(listAddress, tvList)
	src := e.createListWithout("Anbieter", listAddress, "Deutschland")
	text := func(query string) string {
		t.Helper()
		var s string
		if err := e.db.Read.QueryRowContext(ctx, query).Scan(&s); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return s
	}
	for query, want := range map[string]string{
		// Every entry; a channel, linked by its key, for those of the chosen group.
		`SELECT count(*) FROM live_source_entries`: "5",
		`SELECT count(*) FROM live_channels AS c JOIN live_source_entries AS e ON e.id = c.entry_id
			AND e.source_id = c.source_id AND e.source_key = c.source_key AND e.name = c.name AND e.stream_url_enc = c.stream_url_enc`: "3",
		// The groups of the source: chosen unless disabled; the target of the chosen one is the
		// viewers' group of that name, which names this source as its origin.
		`SELECT group_concat(title || '=' || chosen || ':' || coalesce(group_name, '-'), ' ') FROM (SELECT * FROM live_source_groups ORDER BY title)`: "Deutschland=0:- Schweiz=1:Schweiz",
		`SELECT count(*) FROM live_source_groups AS sg JOIN live_groups AS g ON g.id = sg.group_id AND g.name = sg.group_name
			AND g.origin_source_id = sg.source_id`: "1",
		// Values of the source and what the name gives.
		`SELECT group_concat(name || ':' || coalesce(list_number, '-') || ':' || drm || ':' || derived, ' ') FROM (SELECT * FROM live_source_entries ORDER BY id)`: fmt.Sprintf("Alpen 1:1:0:%[1]d Alpen zwei:2:0:%[1]d XKT:20:0:%[1]d Atelier:-:0:%[1]d Pay:-:1:%[1]d", deriveVersion),
		`SELECT group_concat(name || ':' || enabled, ' ') FROM (SELECT * FROM live_channels ORDER BY id)`:                                                          "Alpen 1:1 Alpen zwei:1 Pay:0",
	} {
		if got := text(query); got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}

	// Alpen zwei and Atelier leave the list: both entries are missing, and the channel of Alpen zwei.
	a.set(listAddress, strings.NewReplacer("#EXTINF:-1 group-title=\"Deutschland\",Atelier\nhttp://198.51.100.9/live/u/pw-FAKE/21.ts\n", "",
		"#EXTINF:-1 tvg-id=\"alpen2.example\" tvg-chno=\"2\" group-title=\"Schweiz\",Alpen zwei\nhttp://198.51.100.9/live/u/pw-FAKE/2.ts\n", "").Replace(tvList))
	if res, err := e.s.RefreshSource(ctx, src.ID, false); err != nil || res.Missing != 2 {
		t.Fatalf("sync: %+v %v", res, err)
	}
	if got := text(`SELECT group_concat(e.name || ':' || coalesce(c.missing_since = e.missing_since, '-'), ' ') FROM live_source_entries AS e
		LEFT JOIN live_channels AS c ON c.entry_id = e.id WHERE e.missing_since IS NOT NULL`); got != "Alpen zwei:1 Atelier:-" {
		t.Errorf("missing entries: %s", got)
	}

	// An update of the source keeps the choice of its groups.
	name := "Anbieter 2"
	if _, err := e.s.UpdateSource(ctx, src.ID, model.LiveSourceInput{Name: &name}); err != nil {
		t.Fatalf("update of the name: %v", err)
	}
	if got := text(`SELECT group_concat(title || '=' || chosen, ' ') FROM (SELECT * FROM live_source_groups ORDER BY title)`); got != "Deutschland=0 Schweiz=1" {
		t.Errorf("groups after the update %s", got)
	}
}
