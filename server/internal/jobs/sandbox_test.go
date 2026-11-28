package jobs

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Concept 29 8.1, ADR 0057: a job that sandbox mode refuses ends skipped, not failed: done, no
// retry, no error recorded and no failure hook.
func TestWorkerSandboxErrorSkipsJob(t *testing.T) {
	q, _ := newTestQueue(t)
	w := NewWorker(q, "w1", discard)
	var calls atomic.Int32
	w.Handle("a", func(context.Context, *Job) error {
		calls.Add(1)
		return fmt.Errorf("wrap: %w", model.ErrSandbox)
	})
	failures := make(chan Job, 1)
	w.OnFinalFailure(func(_ context.Context, j Job, _ error) { failures <- j })
	startWorker(t, w)

	id := mustEnqueue(t, q, NewJob{Type: "a", MaxAttempts: 3})
	j := waitForState(t, q, id, StateDone)
	if !j.Skipped {
		t.Error("the job is done but not marked skipped")
	}
	if j.Attempts != 1 || j.LastError != "" {
		t.Errorf("attempts %d, last error %q; want one attempt and no error", j.Attempts, j.LastError)
	}
	select {
	case f := <-failures:
		t.Errorf("failure hook ran for %+v", f)
	case <-time.After(50 * time.Millisecond):
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("handler ran %d times, want 1", n)
	}
}
