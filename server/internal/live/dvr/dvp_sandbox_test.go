package dvr_test

import (
	"errors"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Rule 13, R13-1, interpretation Z-2: in sandbox mode the purge never removes a part at a location
// that the location package does not open (every folder outside the cache): the run ends with
// model.ErrSandbox «übersprungen», the files stay and the row stays deleting without an error state.
// Once the location opens (below the cache), the same run removes everything.
func TestSandboxRecordingPurgeOutsideCacheSkipped(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, func(o *dvr.ServiceOptions) { o.Sandbox = true })
	r.start()
	id := r.deletedRecording()
	before := dvwFiles(t, r.dir)
	r.space.Refuse(1, true)
	if _, err := r.svc.Purge(t.Context()); !errors.Is(err, model.ErrSandbox) {
		t.Fatalf("purge outside the cache: %v", err)
	}
	if r.stateOf(id) != model.LiveRecStateDeleting || len(dvwFiles(t, r.dir)) != len(before) {
		t.Fatalf("the sandbox purge touched the location: %s, files %v", r.stateOf(id), dvwFiles(t, r.dir))
	}
	r.space.Refuse(1, false)
	if n, err := r.svc.Purge(t.Context()); err != nil || n != 1 || len(dvwFiles(t, r.dir)) != 0 {
		t.Fatalf("purge below the cache: %d %v %v", n, err, dvwFiles(t, r.dir))
	}
}

// deletedRecording records 10 s as an instant recording, stops it and deletes it: a row in
// deleting with its files at the location.
func (r *dvpRig) deletedRecording() string {
	r.t.Helper()
	ctx := r.t.Context()
	s := r.session(1)
	r.feed(2 * time.Second)
	c, err := r.svc.Create(ctx, s, model.LiveRecordingCreate{Kind: model.LiveRecordingInstant, ChannelID: 1, Until: model.LiveUntilStopped})
	if err != nil {
		r.t.Fatal(err)
	}
	r.feed(10 * time.Second)
	if _, err := r.svc.Stop(ctx, s, c.Recording.ID); err != nil {
		r.t.Fatal(err)
	}
	if err := r.svc.Delete(ctx, s, c.Recording.ID); err != nil {
		r.t.Fatal(err)
	}
	if len(dvwFiles(r.t, r.dir)) == 0 {
		r.t.Fatal("no files before the purge")
	}
	return c.Recording.ID
}

// N-1 of the security review: package storage answers already Lookup with model.ErrSandbox for a
// location outside the cache. The purge then also ends «übersprungen» (model.ErrSandbox), never as
// a run that went well, and the row stays deleting.
func TestSandboxRecordingPurgeLookupRefused(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, func(o *dvr.ServiceOptions) { o.Sandbox = true })
	r.start()
	id := r.deletedRecording()
	r.space.SandboxLookup(1, true)
	if _, err := r.svc.Purge(t.Context()); !errors.Is(err, model.ErrSandbox) {
		t.Fatalf("purge with a refused lookup: %v", err)
	}
	if r.stateOf(id) != model.LiveRecStateDeleting || len(dvwFiles(t, r.dir)) == 0 {
		t.Fatalf("the sandbox purge touched the location: %s", r.stateOf(id))
	}
}
