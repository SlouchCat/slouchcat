package catalog

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// countingDB counts the queries by the name sqlc gives them.
type countingDB struct {
	liveq.DBTX
	mu sync.Mutex
	n  map[string]int
}

func (c *countingDB) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	name, _, _ := strings.Cut(strings.TrimPrefix(q, "-- name: "), " ")
	c.mu.Lock()
	c.n[name]++
	c.mu.Unlock()
	return c.DBTX.QueryContext(ctx, q, args...)
}

// TestSourcesCountOnce (second review of stage 3, finding 9): the numbers that read every channel are
// read once for the list of sources, not once for each, and the list says what each source says.
func TestSourcesCountOnce(t *testing.T) {
	h := newHarness(t)
	const n = 5
	for i := range n {
		h.createURLSource(fmt.Sprint("Quelle ", i), fmt.Sprintf("https://list%d.example.invalid/l.m3u", i))
	}
	db := &countingDB{DBTX: h.db.Read, n: map[string]int{}}
	h.svc.read = liveq.New(db)
	list, err := h.svc.Sources(h.ctx)
	if err != nil || len(list) != n {
		t.Fatalf("%d sources, %v", len(list), err)
	}
	for _, q := range []string{"LiveSourceChannelCounts", "ListLiveNotPermittedChannels"} {
		if db.n[q] != 1 {
			t.Errorf("%s ran %d times for %d sources, want once", q, db.n[q], n)
		}
	}
	for _, src := range list {
		if one, err := h.svc.Source(h.ctx, src.ID); err != nil || fmt.Sprintf("%+v", one) != fmt.Sprintf("%+v", src) {
			t.Errorf("source %d alone: %+v %v, in the list %+v", src.ID, one, err, src)
		}
	}
}
