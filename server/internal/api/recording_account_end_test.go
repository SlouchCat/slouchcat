package api

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/auth"
	recsvc "github.com/slouchcat/slouchcat/server/internal/recording"
	"github.com/slouchcat/slouchcat/server/internal/store"
)

// endOrder is the recording service of the fixture that notes when the running recordings of an
// account are ended: before the delete (EndAccount through the handler) or after its commit (the
// hook of auth), and whether the account still existed then.
type endOrder struct {
	RecordingService
	db   *store.DB
	mu   sync.Mutex
	seen []string
}

func (o *endOrder) note(ctx context.Context, when string, id int64) {
	var n int
	if err := o.db.Read.QueryRowContext(ctx, `SELECT count(*) FROM accounts WHERE id = ?`, id).Scan(&n); err != nil {
		n = -1
	}
	o.mu.Lock()
	o.seen = append(o.seen, fmt.Sprintf("%s:%d", when, n))
	o.mu.Unlock()
}

func (o *endOrder) EndAccount(ctx context.Context, id int64) error {
	o.note(ctx, "end", id)
	return o.RecordingService.EndAccount(ctx, id)
}

func (o *endOrder) accountDeleting(inner *recsvc.Service) func(context.Context, int64, *sql.Tx) (func(context.Context), error) {
	return func(ctx context.Context, id int64, tx *sql.Tx) (func(context.Context), error) {
		after, err := inner.AccountDeleting(ctx, id, tx)
		return func(ctx context.Context) {
			o.note(ctx, "after", id)
			after(ctx)
		}, err
	}
}

// Deleting an account ends its running recordings before the account goes; after the commit the
// hook of auth and the end function of the handler end again what began in between (W-4 of the
// review of package 3b part 2, section 9.4, K32-S-18).
func TestDeleteAccountEndsTheRecordingsFirst(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	inner, ok := pf.opts.Recording.(*recsvc.Service)
	if !ok {
		t.Fatalf("recording service of the fixture: %T", pf.opts.Recording)
	}
	a, ok := pf.opts.Access.(*auth.Service)
	if !ok {
		t.Fatalf("access service of the fixture: %T", pf.opts.Access)
	}
	spy := &endOrder{RecordingService: inner, db: pf.f.DB}
	a.WithAccountDeleting(spy.accountDeleting(inner))
	o := pf.opts
	o.Recording = spy
	h := NewHandler(o)
	wantStatus(t, send(t, h, http.MethodDelete, BasePath+"/admin/accounts/"+strconv.FormatInt(pf.f.Guest.ID, 10), "p18", "", nil), http.StatusNoContent)
	if want := []string{"end:1", "after:0", "end:0"}; !slices.Equal(spy.seen, want) {
		t.Errorf("ends %v, want %v (before the delete with the account, after it without)", spy.seen, want)
	}
}
