package dvr_test

import (
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// AK-L-288, interpretation Z-18: the recordings bring exactly the job types livetv.dvr.retention and
// livetv.dvr.purge, and since stage 6 livetv.dvr.expand (X-6); pausing them stops no running
// recording (the planner is no job, 11 3.1), and a deletion queues one purge run.
func TestDvrPlanJobsPauseKeepsRecording(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	q := jobs.NewQueue(r.db.Write, r.clock.Now)
	reg := jobs.NewRegistry(q, slog.New(slog.DiscardHandler))
	r.svc = dvr.NewService(dvr.ServiceOptions{DB: r.db, Recorder: r.rec, Streams: r.streams, Space: r.space, Notifier: r.notes,
		Channels: r.channels, Programmes: r.progs, Clock: r.clock, Logger: slog.New(slog.DiscardHandler), Location: dvwZurich, Queue: q})
	t.Cleanup(r.svc.Close)
	r.svc.RegisterJobs(reg)
	if err := jobs.NewScheduler(q, reg, slog.New(slog.DiscardHandler)).Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, ty := range reg.Types() {
		if strings.HasPrefix(ty.Name, "livetv.") {
			names = append(names, ty.Name)
		}
	}
	slices.Sort(names)
	if want := []string{model.JobLiveDVRExpand, model.JobLiveDVRPurge, model.JobLiveDVRRetention}; !slices.Equal(names, want) {
		t.Fatalf("job types %v, want %v", names, want)
	}
	r.start()
	ctx := t.Context()
	s := r.session(1)
	c := r.manual(s, dvwT0.Add(time.Minute), dvwT0.Add(2*time.Minute), 0, 0)
	r.feed(70 * time.Second)
	dvwWait(t, "the writer", func() bool { return r.rec.Running(c.Recording.ID) })
	for _, name := range names {
		if err := reg.Pause(ctx, name); err != nil {
			t.Fatal(err)
		}
	}
	r.feed(20 * time.Second)
	if !r.rec.Running(c.Recording.ID) || r.stateOf(c.Recording.ID) != model.LiveRecStateRecording {
		t.Fatalf("recording after the pause: %s", r.stateOf(c.Recording.ID))
	}
	r.feed(40 * time.Second)
	r.waitState(c.Recording.ID, model.LiveRecStateCompleted)
	if err := r.svc.Delete(ctx, s, c.Recording.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := r.db.Read.QueryRowContext(ctx, `SELECT count(*) FROM jobs WHERE type = ?`, model.JobLiveDVRPurge).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d purge jobs, %v", n, err)
	}
}
