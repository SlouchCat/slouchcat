package admin

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// fakeLiveAccounts is live TV behind the administration with the use of the accounts (live.Admin).
type fakeLiveAccounts struct {
	use map[int64]model.AccountLiveRecordings
}

func (fakeLiveAccounts) LiveStreams(context.Context) ([]model.AdminStream, error)    { return nil, nil }
func (fakeLiveAccounts) StopLiveStream(context.Context, string) error                { return model.ErrNotFound }
func (fakeLiveAccounts) DashboardLive(context.Context) (*model.DashboardLive, error) { return nil, nil }
func (f fakeLiveAccounts) AccountRecordings(context.Context) (map[int64]model.AccountLiveRecordings, error) {
	return f.use, nil
}

// LA-22, AK-L-153 and AK-L-165 (stage 5, contract 1.52.0): the account list carries the switch
// «Aufnahmen» and, with live TV behind it, the own quota (none = the default), the bytes, the number
// and overQuota of each account; never a title. Without live TV the use is absent.
func TestListAccountsLiveRecordings(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	owner, _, err := f.auth.CreateOwner(ctx, "marco@example.ch", fakePassword, "de")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Write.ExecContext(ctx, `UPDATE accounts SET can_live_tv = 1, can_live_record = 1 WHERE id = ?`, owner.ID); err != nil {
		t.Fatal(err)
	}
	list, err := f.svc.ListAccounts(ctx)
	if err != nil || len(list) != 1 || !list[0].LiveRecord || list[0].LiveRecordings != nil {
		t.Fatalf("without live TV: %+v %v", list, err)
	}

	quota := int64(100_000_000_000)
	f.svc.WithLive(fakeLiveAccounts{use: map[int64]model.AccountLiveRecordings{
		owner.ID: {QuotaBytes: &quota, UsedBytes: 142_000_000_000, Count: 31, OverQuota: true},
		999:      {UsedBytes: 1}, // an account that is gone meanwhile
	}})
	if _, err := f.db.Write.ExecContext(ctx, `UPDATE accounts SET can_live_record = 0 WHERE id = ?`, owner.ID); err != nil {
		t.Fatal(err)
	}
	list, err = f.svc.ListAccounts(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list %+v %v", list, err)
	}
	a := list[0]
	if a.LiveRecord || a.LiveRecordings == nil || a.LiveRecordings.QuotaBytes == nil || *a.LiveRecordings.QuotaBytes != quota ||
		a.LiveRecordings.UsedBytes != 142_000_000_000 || a.LiveRecordings.Count != 31 || !a.LiveRecordings.OverQuota {
		t.Fatalf("account %+v %+v", a, a.LiveRecordings)
	}
	b, _ := json.Marshal(list)
	if strings.Contains(string(b), "Testsendung") {
		t.Errorf("the list names a recording: %s", b)
	}
}
