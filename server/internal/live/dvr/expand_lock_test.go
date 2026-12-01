package dvr_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/dvr/dvrtest"
)

// dvxHookGuide runs hook at the n-th read of the airings, before it answers.
type dvxHookGuide struct {
	*dvrtest.Series
	mu    sync.Mutex
	calls int
	n     int
	hook  func()
}

func (g *dvxHookGuide) Airings(ctx context.Context, title string, ids []int64, from, to time.Time) ([]dvr.SeriesAiring, error) {
	g.mu.Lock()
	g.calls++
	run := g.calls == g.n && g.hook != nil
	g.mu.Unlock()
	if run {
		g.hook()
	}
	return g.Series.Airings(ctx, title, ids, from, to)
}

// M-3 of the security review of stage 6 (Z-24): the daily run holds rulesMu only while it writes one
// rule, so a request that plans another rule (or a reconcile run) goes through while the run reads
// the guide for its next rule.
func TestDvrExpandLockPerRule(t *testing.T) {
	g := &dvxHookGuide{Series: &dvrtest.Series{}, n: 2}
	r := newDvxRig(t, func(o *dvr.ServiceOptions) { o.Series = g })
	g.Set(dvxAiring(1, at(1, 20, 15), 45))
	r.rule(dvxRule{id: "01KB0000000000000000RULE01"})
	r.rule(dvxRule{id: "01KB0000000000000000RULE02", all: true})
	third := r.rule(dvxRule{id: "01KB0000000000000000RULE03", kind: dvr.RuleRecurring, weekdays: 127, startMinute: 21 * 60, dur: 30})
	passed := make(chan error, 1)
	g.hook = func() {
		done := make(chan error, 1)
		go func() { done <- r.svc.ExpandRule(context.Background(), third) }()
		select {
		case err := <-done:
			passed <- err
		case <-time.After(10 * time.Second):
			passed <- context.DeadlineExceeded
		}
	}
	if err := r.svc.Expand(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-passed; err != nil {
		t.Fatalf("a request between two rules of the run: %v", err)
	}
	if len(r.rows(third)) == 0 {
		t.Fatal("the request planned nothing")
	}
}

// N-1 of the security review of stage 6: expand writes only with the effective right «Aufnahmen» of
// profile and account, read in its transaction; a right revoked while the run reads the guide (the
// rule is still active, P5 has not marked it yet) plans nothing, nor does an account without it.
func TestDvrExpandNeedsRecordingRight(t *testing.T) {
	for _, c := range []struct {
		name   string
		revoke string
		during bool
	}{
		{"profile right revoked during the run", `UPDATE profiles SET can_live_record = 0 WHERE id = 1`, true},
		{"account without the right", `UPDATE accounts SET can_live_record = 0 WHERE id = 1`, false},
		{"profile without Live-TV", `UPDATE profiles SET can_live_tv = 0 WHERE id = 1`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := &dvxHookGuide{Series: &dvrtest.Series{}, n: 1}
			r := newDvxRig(t, func(o *dvr.ServiceOptions) { o.Series = g })
			g.Set(dvxAiring(1, at(1, 20, 15), 45))
			id := r.rule(dvxRule{})
			if c.during {
				g.hook = func() { r.exec(c.revoke) }
			} else {
				r.exec(c.revoke)
			}
			r.expand(id)
			if rows := r.rows(id); len(rows) != 0 {
				t.Fatalf("planned without the right: %+v", rows)
			}
		})
	}
}

// dvxCountingGuide counts the questions which channels mark reruns.
type dvxCountingGuide struct {
	*dvrtest.Series
	mu    sync.Mutex
	asked [][]int64
}

func (g *dvxCountingGuide) MarksReruns(ctx context.Context, ids []int64) (map[int64]bool, error) {
	g.mu.Lock()
	g.asked = append(g.asked, ids)
	g.mu.Unlock()
	return g.Series.MarksReruns(ctx, ids)
}

// N-3 of the security review of stage 6: one run asks the guide once per channel which channels
// mark reruns, not once per rule; the answer still decides «nur Erstausstrahlungen» of each rule.
func TestDvrExpandRerunsOncePerRun(t *testing.T) {
	g := &dvxCountingGuide{Series: &dvrtest.Series{}}
	r := newDvxRig(t, func(o *dvr.ServiceOptions) { o.Series = g })
	r.channel(2, "Testkanal 2", 0)
	g.Set(dvxAiring(1, at(1, 20, 15), 45, rerun), dvxAiring(2, at(1, 21, 15), 45))
	one := r.rule(dvxRule{id: "01KB0000000000000000RULE01", all: true, firstRun: true})
	two := r.rule(dvxRule{id: "01KB0000000000000000RULE02", profile: 1, account: 1, channel: 2, firstRun: true})
	if err := r.svc.Expand(t.Context()); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, ids := range g.asked {
		n += len(ids)
	}
	if len(g.asked) != 1 || n != 2 {
		t.Fatalf("asked %v, want channels 1 and 2 once", g.asked)
	}
	if !r.plan(one).FirstRunDetectable || r.plan(two).FirstRunDetectable {
		t.Fatal("first runs detectable wrong per rule")
	}
}
