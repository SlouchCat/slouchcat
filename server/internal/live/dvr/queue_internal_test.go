package dvr

import "testing"

type countBudget struct{ taken, limit int64 }

func (b *countBudget) Join() func() { return func() {} }

func (b *countBudget) TakeBacklog(n int64) bool {
	if b.taken+n > b.limit {
		return false
	}
	b.taken += n
	return true
}

func (b *countBudget) GiveBacklog(n int64) { b.taken -= n }

// 11 5.3: the first MinBacklog of a backlog is the writer's own; what lies beyond comes from the
// byte budget and goes back to it, also when the writer ends with data still waiting.
func TestDvrWriterBacklogBudget(t *testing.T) {
	b := &countBudget{limit: 4 << 20}
	q := newQueue(b)
	big := make([]byte, 6<<20)
	for range 2 {
		if !q.push(item{kind: itemData, data: big}) {
			t.Fatal("12 MiB within the least part refused")
		}
	}
	if b.taken != 0 {
		t.Fatalf("%d bytes of the budget for the least part", b.taken)
	}
	if !q.push(item{kind: itemData, data: big}) || b.taken != 2<<20 {
		t.Fatalf("18 MiB: %d bytes of the budget, want 2 MiB", b.taken)
	}
	if q.push(item{kind: itemData, data: big}) || b.taken != 2<<20 {
		t.Fatalf("beyond the budget: taken %d", b.taken)
	}
	if !q.push(item{kind: itemSync}) {
		t.Fatal("an item without data refused")
	}
	it, _ := q.take()
	q.release(it)
	if b.taken != 0 {
		t.Fatalf("after 6 MiB written: %d bytes still taken", b.taken)
	}
	if !q.push(item{kind: itemData, data: big}) || b.taken != 2<<20 {
		t.Fatalf("again: %d", b.taken)
	}
	q.discard()
	if b.taken != 0 || q.push(item{kind: itemSync}) {
		t.Fatalf("after the end: %d bytes taken", b.taken)
	}
	q.setLimit(1 << 20)
	if q2 := newQueue(b); q2.push(item{kind: itemData, data: big[:2<<20]}) {
		q2.setLimit(1 << 20)
		if q2.push(item{kind: itemData, data: big[:1]}) {
			t.Fatal("a backlog above its limit takes more")
		}
	}
}
