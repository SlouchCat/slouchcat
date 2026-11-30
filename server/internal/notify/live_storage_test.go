package notify

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/storage"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The notify service is the notifier of the storage locations (P9 wires it).
var _ storage.Notifier = (*Service)(nil)

// The report «Speicher» (concept 28 stage 4, AK-L-155 report part, AK-L-224 part, 04 10.2, 15
// LA-24): a location «Timeshift» that is low, full, missing or unwritable goes to the
// administrators through the event errors, each health once per hour (the location itself reports
// once per event), with the free space and the reserve but never the path; a ready location, an
// unknown health and another role send nothing.
func TestLiveStorageProblem(t *testing.T) {
	t.Parallel()
	e := newChanEnv(t)
	e.enable(t, e.owner(), model.ChannelEmail, model.EventErrors)
	e.restart(false, WithLocation(time.UTC))
	ctx := context.Background()
	since := e.now.Add(-3 * time.Minute)
	ts := model.LiveStorageRoleTimeshift
	e.svc.LiveStorageProblem(ctx, ts, model.LiveStorageLow, 9_400_000_000, 5_000_000_000, since)
	e.svc.LiveStorageProblem(ctx, ts, model.LiveStorageLow, 9_000_000_000, 5_000_000_000, since) // within the hour
	e.svc.LiveStorageProblem(ctx, ts, model.LiveStorageFull, 400_000_000, 5_000_000_000, since)
	e.svc.LiveStorageProblem(ctx, ts, model.LiveStorageMissing, 0, 5_000_000_000, since)
	e.svc.LiveStorageProblem(ctx, ts, model.LiveStorageUnwritable, 0, 5_000_000_000, since)
	e.svc.LiveStorageProblem(ctx, ts, model.LiveStorageReady, 90_000_000_000, 5_000_000_000, since)
	e.svc.LiveStorageProblem(ctx, ts, "strange", 0, 0, since)
	e.svc.LiveStorageProblem(ctx, "recordings", model.LiveStorageFull, 0, 20_000_000_000, since)
	d := e.wishDeliveries(t, model.EventErrors)
	if len(d) != 4 {
		t.Fatalf("deliveries = %+v, want low, full, missing, unwritable once each", d)
	}
	clock := since.Format(liveTimeLayout)
	for i, c := range []struct {
		health string
		v      vars
	}{
		{"low", vars{"time": clock, "free": "9 GB", "reserve": "5 GB"}},
		{"full", vars{"time": clock, "free": "400 MB", "reserve": "5 GB"}},
		{"missing", vars{"time": clock}},
		{"unwritable", vars{"time": clock}},
	} {
		if want := localeText(t, "de", "live_storage_"+c.health+"_body", c.v); d[i].body != want {
			t.Errorf("%s body = %q, want %q", c.health, d[i].body, want)
		}
		if want := localeText(t, "de", "live_storage_"+c.health+"_subject", nil); d[i].subject != want ||
			d[i].link != "/admin/live/storage?tab=storage" {
			t.Errorf("%s subject %q link %q", c.health, d[i].subject, d[i].link)
		}
		if strings.Contains(d[i].body, "{{") || strings.Contains(d[i].subject, "{{") {
			t.Errorf("%s: a placeholder left: %q", c.health, d[i].body)
		}
	}
	if out := e.outward(t); strings.Contains(out, "/cache") || strings.Contains(out, "timeshift/") {
		t.Errorf("a path in a report: %s", out)
	}
	e.now = e.now.Add(61 * time.Minute)
	e.svc.LiveStorageProblem(ctx, ts, model.LiveStorageLow, 9_000_000_000, 5_000_000_000, e.now)
	if d := e.wishDeliveries(t, model.EventErrors); len(d) != 5 {
		t.Fatalf("after an hour: %d deliveries, want 5", len(d))
	}
}

// liveStorageSize rounds to whole GB from 1 GB on and to whole MB below, in the words of the
// language.
func TestLiveStorageSize(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		lang string
		b    int64
		want string
	}{
		{"de", 0, "0 MB"}, {"de", 499_999, "0 MB"}, {"de", 999_499_999, "999 MB"}, {"de", 999_500_000, "1 GB"},
		{"de", 1_000_000_000, "1 GB"}, {"de", 52_600_000_000, "53 GB"}, {"en", 5_000_000_000, "5 GB"},
	} {
		if got := liveStorageSize(c.lang, c.b); got != c.want {
			t.Errorf("%s %d = %q, want %q", c.lang, c.b, got, c.want)
		}
	}
}
