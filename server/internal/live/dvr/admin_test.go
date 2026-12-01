package dvr_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The numbers of the recordings for the administration (P10): the write queues of the overview,
// the update warning and the use of an account.

// LA-01 memory.recordingBytes: a writer whose disk stalls holds its bytes in the write queue, the
// recorder sums them; once it caught up and once it stopped the queues are empty.
func TestDvrAdminBacklog(t *testing.T) {
	var (
		mu    sync.Mutex
		stall chan struct{}
	)
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.rec.SetProbe(func(op, _ string) {
		mu.Lock()
		ch := stall
		mu.Unlock()
		if ch != nil && op == "sync" {
			<-ch
		}
	})
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(4 * time.Second)
	r.settle(w)
	if n := r.rec.Backlog(); n != 0 {
		t.Fatalf("a writer that keeps up holds %d bytes", n)
	}
	mu.Lock()
	stall = make(chan struct{})
	mu.Unlock()
	r.write(12 * time.Second) // the sync after 10 s stalls
	dvwWait(t, "bytes in the write queue", func() bool { return r.rec.Backlog() > 0 })
	mu.Lock()
	close(stall)
	stall = nil
	mu.Unlock()
	r.settle(w)
	if n := r.rec.Backlog(); n != 0 {
		t.Fatalf("after catching up %d bytes", n)
	}
	r.stop(w)
	if n := r.rec.Backlog(); n != 0 {
		t.Fatalf("after the stop %d bytes", n)
	}
}

// AK-L-275, AK-L-226 server part (04 14.8, E-28-48 (a)): updateImpact names the running recordings
// and the appointments that begin within 15 minutes: one in 14 minutes warns, one in 16 does not;
// the pre-roll counts (its writing begins in 14 minutes); a suspended or ended one never.
func TestDvrAdminUpdateImpactWindow(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	ctx := t.Context()
	now := r.clock.Now()
	imp, err := r.svc.UpdateImpact(ctx)
	if err != nil || imp != (model.LiveUpdateImpact{}) {
		t.Fatalf("nothing planned: %+v %v", imp, err)
	}
	r.row("01KB0000000000000000000016", 1, 1, model.LiveRecStateScheduled, now.Add(16*time.Minute), now.Add(time.Hour), "")
	r.row("01KB0000000000000000000S14", 1, 1, "suspended", now.Add(14*time.Minute), now.Add(time.Hour+time.Second), "")
	r.row("01KB00000000000000000000C0", 1, 1, "completed", now.Add(-2*time.Hour), now.Add(-time.Hour), "")
	if imp, err = r.svc.UpdateImpact(ctx); err != nil || imp != (model.LiveUpdateImpact{}) {
		t.Fatalf("one in 16 minutes, a suspended and an ended one: %+v %v", imp, err)
	}
	r.row("01KB0000000000000000000014", 1, 1, model.LiveRecStateScheduled, now.Add(14*time.Minute), now.Add(time.Hour+2*time.Second), "")
	if imp, err = r.svc.UpdateImpact(ctx); err != nil || imp != (model.LiveUpdateImpact{StartingWithin15Min: 1}) {
		t.Fatalf("one in 14 minutes: %+v %v", imp, err)
	}
	r.exec(`UPDATE live_recordings SET pre_minutes = 2 WHERE id = '01KB0000000000000000000016'`)
	r.row("01KB00000000000000000000R0", 1, 1, model.LiveRecStateRecording, now.Add(-time.Minute), now.Add(time.Hour+3*time.Second), "")
	if imp, err = r.svc.UpdateImpact(ctx); err != nil || imp != (model.LiveUpdateImpact{Running: 1, StartingWithin15Min: 2}) {
		t.Fatalf("with the pre-roll and a running one: %+v %v", imp, err)
	}
}

// AK-L-153, AK-L-216 use per account (LA-16, LA-22, E-28-46 (a)): the use the administration sees
// is the sum of the file sizes of the account within 1 %; the answers carry no title, channel or
// time; lowering the quota below the use deletes nothing and the next start is refused (the change
// acts at the next admission).
func TestDvrAdminAccountUsage(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	r.start()
	ctx := t.Context()
	s := r.session(1)
	r.write(3 * time.Second)
	c, err := r.svc.Create(ctx, s, model.LiveRecordingCreate{Kind: model.LiveRecordingInstant, ChannelID: 1, Until: model.LiveUntilStopped})
	if err != nil {
		t.Fatal(err)
	}
	id := c.Recording.ID
	r.feed(20 * time.Second)
	if _, err := r.svc.Stop(ctx, s, id); err != nil {
		t.Fatal(err)
	}
	dvwWait(t, "the recording to end", func() bool { return !r.rec.Running(id) })
	var files int64
	if err := filepath.WalkDir(filepath.Join(r.dir, id), func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		files += info.Size()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	use, err := r.svc.AccountRecordings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	u := use[1]
	if files == 0 || u.Count != 1 || u.QuotaBytes != nil || u.OverQuota || u.UsedBytes < files*99/100 || u.UsedBytes > files*101/100 {
		t.Fatalf("use %+v, files %d bytes", u, files)
	}
	storage, err := r.svc.StorageAccounts(ctx)
	if err != nil || len(storage) != 1 || storage[0].AccountID != 1 || storage[0].UsedBytes != u.UsedBytes || storage[0].Recordings != 1 {
		t.Fatalf("storage accounts %+v %v", storage, err)
	}
	for _, v := range []any{use, storage} {
		b, _ := json.Marshal(v)
		for _, secret := range []string{"Testsendung", "Fiktiv", "2026-"} {
			if strings.Contains(string(b), secret) {
				t.Errorf("the use names %q: %s", secret, b)
			}
		}
	}

	// The quota goes below the use: nothing is deleted, the account is above, the next start fails.
	r.exec(`UPDATE accounts SET live_quota_bytes = ? WHERE id = 1`, u.UsedBytes/2)
	if use, err = r.svc.AccountRecordings(ctx); err != nil || !use[1].OverQuota || use[1].QuotaBytes == nil || *use[1].QuotaBytes != u.UsedBytes/2 {
		t.Fatalf("lowered quota: %+v %v", use[1], err)
	}
	if storage, err = r.svc.StorageAccounts(ctx); err != nil || storage[0].State != model.LiveQuotaFull {
		t.Fatalf("storage state %+v %v", storage, err)
	}
	if _, err := r.svc.Create(ctx, s, model.LiveRecordingCreate{Kind: model.LiveRecordingInstant, ChannelID: 1,
		Until: model.LiveUntilStopped}); !errors.Is(err, model.ErrLiveQuotaFull) {
		t.Fatalf("instant above the lowered quota: %v", err)
	}
	if st := r.stateOf(id); st != model.LiveRecStateCompleted && st != model.LiveRecStateIncomplete {
		t.Fatalf("the recording is %q", st)
	}
	var after int64
	_ = filepath.WalkDir(filepath.Join(r.dir, id), func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			info, _ := d.Info()
			after += info.Size()
		}
		return err
	})
	if after != files {
		t.Fatalf("files %d bytes, before %d", after, files)
	}
}
