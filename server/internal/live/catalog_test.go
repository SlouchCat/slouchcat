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
