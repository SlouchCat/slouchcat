package dvr_test

import (
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
)

// Review L-8: a renamed recurring rule renames its scheduled appointments (same row, rev + 1).
func TestDvrExpandRecurringRename(t *testing.T) {
	r := newDvxRig(t, nil)
	id := r.rule(dvxRule{kind: dvr.RuleRecurring, weekdays: 127, startMinute: 21 * 60, dur: 30})
	r.expand(id)
	rows := r.rows(id)
	r.change(id, `name = 'Testsendung Delta'`)
	r.expand(id)
	for _, x := range r.rows(id) {
		if x.state == dvr.StateScheduled && r.column(x.id, "title").String != "Testsendung Delta" {
			t.Fatalf("appointment %s keeps the title %q", x.id, r.column(x.id, "title").String)
		}
	}
	if again := r.rows(id); len(again) != len(rows) || again[0].id != rows[0].id {
		t.Fatalf("rows after the rename %+v", again)
	}
}

// Review L-10: ExpandProfile plans the rules of the profile within its account only.
func TestDvrExpandProfileOfAccount(t *testing.T) {
	r := newDvxRig(t, nil)
	r.series.Set(dvxAiring(1, at(1, 20, 15), 45))
	id := r.rule(dvxRule{})
	if err := r.svc.ExpandProfile(t.Context(), 2, 1); err != nil {
		t.Fatal(err)
	}
	if n := len(r.rows(id)); n != 0 {
		t.Fatalf("another account planned %d appointments", n)
	}
	if err := r.svc.ExpandProfile(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	if n := len(r.rows(id)); n != 1 {
		t.Fatalf("%d appointments", n)
	}
}

// Review L-1: two airings at the same start with other reliable episode marks are two episodes, not
// the same programme on two channels: both are planned.
func TestDvrExpandSameStartOtherEpisodes(t *testing.T) {
	r := newDvxRig(t, nil)
	r.channel(2, "Testkanal 2", 0)
	r.series.Set(dvxAiring(1, at(1, 20, 15), 45, ns(0, 1)), dvxAiring(2, at(1, 20, 15), 45, ns(0, 2)),
		dvxAiring(1, at(2, 20, 15), 45), dvxAiring(2, at(2, 20, 15), 45))
	id := r.rule(dvxRule{all: true})
	r.expand(id)
	if n := len(r.rows(id)); n != 3 {
		t.Fatalf("%d appointments, want 3 (two episodes, one programme on two channels)", n)
	}
}
