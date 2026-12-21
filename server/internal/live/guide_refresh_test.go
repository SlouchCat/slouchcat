package live

import (
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/migrations"
)

// ownGuideEnv is a list with the channel «Eins» and an own programme source that names it, loaded.
func ownGuideEnv(t *testing.T) (*env, *fakeGuide, model.LiveSource) {
	t.Helper()
	e, _, g, a := guideEnv(t)
	a.set(guideURL, xmltvAround(time.Now()))
	own := e.createList("Programm", guideURL, model.LiveSourceInput{})
	a.set(listAddress, "#EXTM3U\n#EXTINF:-1 tvg-id=\"eins.de\",Eins\nhttp://198.51.100.7/1.ts\n")
	e.createList("Liste", listAddress, model.LiveSourceInput{})
	if err := e.s.LoadGuides(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	return e, g, own
}

// TestGuideReadAnewAfterTheMigration: a source that answers 304 brings no new days; once migration
// 00117 has emptied its validators the next load reads the file whole, the one after asks with the
// validators again.
func TestGuideReadAnewAfterTheMigration(t *testing.T) {
	e, g, own := ownGuideEnv(t)
	load := func(what, want string, wantRevalid int) {
		t.Helper()
		if err := e.s.LoadGuides(t.Context(), false); err != nil {
			t.Fatal(err)
		}
		g.mu.Lock()
		revalid := g.revalid
		g.mu.Unlock()
		if src, err := e.s.getSource(t.Context(), own.ID); err != nil || src.LastSync == nil || src.LastSync.Result != want || revalid != wantRevalid {
			t.Fatalf("%s: %+v, %d answers 304, %v; want %s and %d", what, src.LastSync, revalid, err, want, wantRevalid)
		}
	}
	load("before", model.LiveSyncUnchanged, 1)
	raw, err := migrations.FS.ReadFile("00117_live_guide_refetch.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := strings.Cut(string(raw), "BEGIN;")
	body, _, ok := strings.Cut(body, "COMMIT;")
	if !ok {
		t.Fatal("no transaction in migration 00117")
	}
	if _, err := e.db.Write.Exec(body); err != nil {
		t.Fatal(err)
	}
	load("after the migration", model.LiveSyncOK, 1)
	load("after that load", model.LiveSyncUnchanged, 2)
}
