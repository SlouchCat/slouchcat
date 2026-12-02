package dvr_test

import (
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Review N-1 (Z-10): a change of a recurring rule reaches its scheduled appointments in the request
// that changes it, whatever wrote the rows in between (reconcile sets updated_at) and also after the
// clock went back; an appointment the profile changed itself keeps its own values.
func TestDvrExpandRuleChangeReachesRows(t *testing.T) {
	r := newDvqRig(t)
	ctx, s := t.Context(), r.session(1)
	created := r.create(1, dvqRecurring()).Rule
	rows := r.rows(created.ID)
	if len(rows) < 3 {
		t.Fatalf("rows %+v", rows)
	}
	// Written later than the change will be (a reconcile run, a clock that was ahead) and one row the
	// profile changed itself.
	r.exec(`UPDATE live_recordings SET updated_at = ? WHERE rule_id = ?`, r.clock.Now().Add(3*time.Hour).UnixMilli(), created.ID)
	r.exec(`UPDATE live_recordings SET pre_minutes = 7, rev = rev + 1 WHERE id = ?`, rows[2].id)
	r.clock.Jump(-time.Hour)
	start, pre := "18:30", 4
	if _, err := r.rules.Update(ctx, s, created.ID, model.LiveRuleUpdate{StartLocal: &start, PreMinutes: &pre}); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Expand(ctx); err != nil {
		t.Fatal(err)
	}
	for i, x := range r.rows(created.ID) {
		want, wantPre := rows[i].start.Add(30*time.Minute), "4"
		if x.id == rows[2].id {
			want, wantPre = rows[2].start, "7"
		}
		if x.id != rows[i].id || !x.start.Equal(want) || r.column(x.id, "pre_minutes").String != wantPre {
			t.Fatalf("row %d after the change %+v (pre %s), want %v pre %s", i, x, r.column(x.id, "pre_minutes").String, want, wantPre)
		}
	}
}
