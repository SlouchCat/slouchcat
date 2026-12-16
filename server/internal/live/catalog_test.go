package live

import (
	"context"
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
