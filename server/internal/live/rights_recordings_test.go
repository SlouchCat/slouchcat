package live

import (
	"context"
	"errors"
	"testing"
)

// fakeRecordingRights is the recording service as package live sees it (dvr.Service).
type fakeRecordingRights struct {
	rights  *Rights
	changed [][2]int64
	ended   [][2]int64
	blocked []bool // Blocked of the deleted profile while EndRecordings runs
	err     error
}

func (f *fakeRecordingRights) RecordChanged(_ context.Context, accountID, profileID int64) error {
	f.changed = append(f.changed, [2]int64{accountID, profileID})
	return f.err
}

func (f *fakeRecordingRights) EndRecordings(_ context.Context, accountID, profileID int64) error {
	f.ended = append(f.ended, [2]int64{accountID, profileID})
	f.blocked = append(f.blocked, f.rights.Blocked(accountID, profileID))
	return f.err
}

// Stage 5 (07 10.1 step 1, RD-01, AK-L-029, AK-L-146): a deletion ends the running recordings of the
// profile or the account after new starts are blocked, and waits for them; an error of the
// recordings stops the deletion and lifts the block. A switch «Aufnahmen» that changed reaches the
// recordings.
func TestRightsRecordingsHook(t *testing.T) {
	ctx := context.Background()
	r := NewRights(nil)
	rec := &fakeRecordingRights{rights: r}
	r.WithRecordings(rec)
	release, err := r.PrepareProfileDelete(ctx, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.ended) != 1 || rec.ended[0] != [2]int64{1, 2} || !rec.blocked[0] {
		t.Fatalf("ended %v, blocked %v", rec.ended, rec.blocked)
	}
	release()
	if _, err := r.PrepareAccountDelete(ctx, 3); err != nil {
		t.Fatal(err)
	}
	if rec.ended[1] != [2]int64{3, 0} {
		t.Fatalf("account: ended %v", rec.ended)
	}
	rec.err = errors.New("writer hangs")
	if _, err := r.PrepareProfileDelete(ctx, 1, 4); err == nil {
		t.Fatal("the deletion went on while a writer hangs")
	}
	if r.Blocked(1, 4) {
		t.Fatal("block not lifted after the failed preparation")
	}
	rec.err = nil
	r.RecordChanged(ctx, 1, 2)
	r.RecordChanged(ctx, 5, 0)
	if len(rec.changed) != 2 || rec.changed[0] != [2]int64{1, 2} || rec.changed[1] != [2]int64{5, 0} {
		t.Fatalf("changed %v", rec.changed)
	}
}
