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

// TestGuideGoesWithItsSource: with a programme source its programmes leave now and next and the
// reach of the guide at once, not with the next refresh of the table in memory.
func TestGuideGoesWithItsSource(t *testing.T) {
	e, _, own := ownGuideEnv(t)
	viewer := viewerSession(1, 1, 10)
	state := func() (now bool, until time.Time) {
		t.Helper()
		chs, err := e.channels(t.Context(), nil, viewer)
		if err != nil || len(chs) != 1 {
			t.Fatalf("channels: %+v %v", chs, err)
		}
		g, err := e.s.GuideAnswer(t.Context(), nil, viewer, model.LiveGuideWindow{})
		if err != nil {
			t.Fatal(err)
		}
		return chs[0].Now != nil, g.DataUntil
	}
	if now, until := state(); !now || until.IsZero() {
		t.Fatalf("before: now %v, dataUntil %v", now, until)
	}
	if err := e.s.DeleteSource(t.Context(), own.ID, false); err != nil {
		t.Fatal(err)
	}
	if now, until := state(); now || !until.IsZero() {
		t.Errorf("after the source went: now %v, dataUntil %v; want none", now, until)
	}
}

// TestNowNextRefreshesOneAtATime: a refresh begins only after the one before has stored what it
// read, so an older reading never replaces a newer one.
func TestNowNextRefreshesOneAtATime(t *testing.T) {
	e := newEnv(t, false)
	began := make(chan struct{}, 2)
	goOn := make(chan struct{})
	e.s.now = func() time.Time { // the first thing a refresh does
		began <- struct{}{}
		<-goOn
		return time.Now()
	}
	done := make(chan struct{}, 2)
	for range 2 {
		go func() {
			e.s.refreshNowNext(t.Context())
			done <- struct{}{}
		}()
	}
	<-began
	select {
	case <-began:
		t.Error("a second refresh began while the first one ran")
	case <-time.After(200 * time.Millisecond):
	}
	close(goOn)
	<-done
	<-done
}
