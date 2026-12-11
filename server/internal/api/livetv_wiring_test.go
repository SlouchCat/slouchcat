package api

import (
	"context"
	"net/http"
	"strconv"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// K31-N-09 at the wiring level: the live service wired as in main (playback's stream hook, Start,
// Stop) starts nothing without a viewer. With no source the channel list is empty for a profile
// with the right and every channel is unknown; a list uploaded as a file (since contract 1.59.0 an
// address is probed once when it is added, section 9.1), listed, renamed and removed by the
// administration opens no connection; no job of live TV is registered or queued; Stop returns at
// once. A process is impossible by construction: package live may not import os/exec (rule 3).
func TestLiveTVWiredStartsNothingWithoutViewer(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)

	// The fixture's own service (empty catalog): 200 with no channel for the owner's adult
	// profile, 404 for the guest (no account right) and for an unknown channel.
	rec := send(t, pf.h, http.MethodGet, BasePath+"/live/channels", "p18", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list for p18: status %d (%s), want 200", rec.Code, rec.Body.String())
	}
	var list struct {
		Channels []struct{ ID int64 } `json:"channels"`
	}
	decodeJSON(t, rec.Body.Bytes(), &list)
	if len(list.Channels) != 0 {
		t.Errorf("channels %v, want none without a source", list.Channels)
	}
	if rec := send(t, pf.h, http.MethodGet, BasePath+"/live/channels", "pg18", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("list for the guest without the account right: status %d, want 404", rec.Code)
	}
	if rec := send(t, pf.h, http.MethodGet, BasePath+"/live/channels/1/stream", "p18", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("stream of an unknown channel: status %d, want 404", rec.Code)
	}
	if p, a := pf.live.ActiveStreams(pf.f.P18.ID, pf.f.Account.ID); p != 0 || a != 0 {
		t.Errorf("active streams %d/%d, want 0/0", p, a)
	}

	// A service of its own whose every dial is counted, for the administration's calls.
	ring, err := secrets.Load(t.TempDir(), vistest.Logger())
	if err != nil {
		t.Fatal(err)
	}
	var dials atomic.Int32
	svc := live.New(pf.f.DB, ring, vistest.Logger(), live.WithWatch(pf.pb),
		live.WithDialControl(func(string, string, syscall.RawConn) error {
			dials.Add(1)
			return syscall.ECONNREFUSED
		}))
	if err := svc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	o := pf.opts
	o.Live = svc
	h := NewHandler(o)
	rec = send(t, h, http.MethodPost, BasePath+"/admin/live/sources/file", "p18", liveListUploadBody,
		map[string]string{"Content-Type": "multipart/form-data; boundary=registry"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: status %d (%s), want 201", rec.Code, rec.Body.String())
	}
	var created struct {
		ID int64 `json:"id"`
	}
	decodeJSON(t, rec.Body.Bytes(), &created)
	path := BasePath + "/admin/live/sources/" + strconv.FormatInt(created.ID, 10)
	if rec := send(t, h, http.MethodGet, BasePath+"/admin/live/sources", "p18", "", nil); rec.Code != http.StatusOK {
		t.Errorf("list sources: status %d, want 200", rec.Code)
	}
	if rec := send(t, h, http.MethodGet, BasePath+"/live/channels", "p18", "", nil); rec.Code != http.StatusOK {
		t.Errorf("channel list with a source: status %d, want 200", rec.Code)
	}
	if rec := send(t, h, http.MethodPatch, path, "p18", `{"name":"Zwei"}`, nil); rec.Code != http.StatusOK {
		t.Errorf("rename: status %d (%s), want 200", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodDelete, path, "p18", "", nil); rec.Code != http.StatusNoContent {
		t.Errorf("delete: status %d (%s), want 204", rec.Code, rec.Body.String())
	}
	stopped := make(chan struct{})
	go func() {
		svc.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop did not return")
	}
	if n := dials.Load(); n != 0 {
		t.Errorf("%d connections opened without a viewer, want none", n)
	}

	var jobs int
	if err := pf.f.DB.Read.QueryRow(`SELECT (SELECT count(*) FROM jobs WHERE type LIKE 'live%') +
		(SELECT count(*) FROM job_types WHERE type LIKE 'live%')`).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if jobs != 0 {
		t.Errorf("%d jobs or job types of live TV, want none", jobs)
	}
}
