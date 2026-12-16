package live

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestReloadAfterCancel: a change committed by a request that ends right after the commit still
// reaches the catalog, because the reload does not stop with the request (D9).
func TestReloadAfterCancel(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	ch := e.insertChannels(model.LiveSourceList, 0, 2, 1)
	if err := e.s.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	if c := e.s.channelOf(ch[0]); c == nil || !c.enabled {
		t.Fatalf("channel before: %+v", c)
	}
	if _, err := e.db.Write.Exec(`UPDATE live_channels SET enabled = 0 WHERE id = ?`, ch[0]); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := e.s.reload(ctx); err != nil {
		t.Fatalf("reload with a cancelled request: %v", err)
	}
	if c := e.s.channelOf(ch[0]); c == nil || c.enabled {
		t.Fatalf("catalog still has the channel on: %+v", c)
	}
}

// TestReloadReadsOneState: a commit between the reads of a reload does not mix into it; the
// catalog is the state of its first read, and the next reload takes the commit.
func TestReloadReadsOneState(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	ctx := t.Context()
	ch := e.insertChannels(model.LiveSourceList, 0, 1, 1)
	g, err := e.s.CreateGroup(ctx, "Sport")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: ch, AddGroupID: &g.ID}); err != nil {
		t.Fatal(err)
	}
	once := true
	e.s.reloadBetween = func() {
		if once {
			once = false
			if _, err := e.db.Write.Exec(`UPDATE live_groups SET hidden = 1 WHERE id = ?`, g.ID); err != nil {
				t.Error(err)
			}
		}
	}
	if err := e.s.reload(ctx); err != nil {
		t.Fatal(err)
	}
	if c := e.s.channelOf(ch[0]); c == nil || !c.enabled {
		t.Fatalf("channel off from a group hidden after the first read: %+v", c)
	}
	if err := e.s.reload(ctx); err != nil {
		t.Fatal(err)
	}
	if c := e.s.channelOf(ch[0]); c == nil || c.enabled {
		t.Fatalf("channel still on after the next reload: %+v", c)
	}
}

// TestEnabledByThePlace: SessionInfo.liveTv decides as the list does: with only channels «Nur im
// Heimnetz» it is false away from home (the list is empty there) and true at home.
func TestEnabledByThePlace(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	e.insertChannels(model.LiveSourceList, 0, 1, 1)
	if _, err := e.db.Write.Exec(`UPDATE live_sources SET only_home = 1`); err != nil {
		t.Fatal(err)
	}
	if err := e.s.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	viewer := viewerSession(1, 1, 10)
	req := func(remote string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/auth/session", nil)
		r.RemoteAddr = remote
		return r
	}
	for remote, want := range map[string]bool{"192.168.1.20:5000": true, "203.0.113.9:5000": false} {
		list, err := e.s.ListChannels(t.Context(), req(remote), viewer)
		if err != nil {
			t.Fatal(err)
		}
		if got := e.s.Enabled(req(remote), viewer); got != want || got != (len(list.Channels) > 0) {
			t.Errorf("%s: enabled %v with %d listed, want %v", remote, got, len(list.Channels), want)
		}
	}
	if e.s.Enabled(nil, viewer) {
		t.Error("enabled without a request (counts as away)")
	}
}
