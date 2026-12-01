package live

import "testing"

// The backlog of a session buffer's writer counts against the byte budget while in use (04 8.1,
// T-8): beside the rings and the transcode buffers, never over the budget, given back in full.
func TestTimeshiftSessionBacklogBudget(t *testing.T) {
	s := New(Options{})
	budget := s.limits.budget
	if !s.TakeBacklog(budget - 1<<20) {
		t.Fatal("a backlog below the budget was refused")
	}
	if s.TakeBacklog(2 << 20) {
		t.Fatal("a backlog over the budget was taken")
	}
	if !s.TakeBacklog(1 << 20) {
		t.Fatal("the last MiB of the budget was refused")
	}
	s.mu.Lock()
	used := s.buffers
	s.mu.Unlock()
	if used != budget {
		t.Fatalf("buffers = %d, want the budget %d", used, budget)
	}
	s.GiveBacklog(budget - 1<<20)
	s.GiveBacklog(1 << 20)
	if !s.TakeBacklog(budget) {
		t.Fatal("the budget did not come back")
	}
	s.GiveBacklog(budget)
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	if s.TakeBacklog(1) {
		t.Fatal("a backlog was taken after the shutdown")
	}
}
