package catalog

import (
	"errors"
	"slices"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestConfigRecordings (stage 5, contract 1.52.0, LA-14, AK-L-214 server part): the recording
// section of the settings. Factory values of migration 00099 (pre-roll 2, post-roll 10, retention
// «bis ich lösche», instant at most 4 h, follow the EPG, warm-up 30 s, no limit at a time, 20 GB per
// account); every value out of range is 422 on its field and changes nothing; 0 stores NULL for the
// retention and the limit; another setting keeps the section.
func TestConfigRecordings(t *testing.T) {
	h := newHarness(t)
	c, err := h.svc.Config(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	factory := model.LiveRecordingConfig{PreMinutes: 2, PostMinutes: 10, InstantMaxHours: 4, FollowEPG: true, WarmupSeconds: 30,
		DefaultQuotaBytes: 20_000_000_000}
	if c.Recordings == nil || *c.Recordings != factory {
		t.Fatalf("factory: %+v", c.Recordings)
	}

	var verr *model.ValidationError
	_, err = h.svc.UpdateConfig(h.ctx, model.LiveConfigUpdate{Recordings: &model.LiveRecordingConfigUpdate{
		PreMinutes: ptr(31), PostMinutes: ptr(-1), RetentionSuggestionDays: ptr(10), InstantMaxHours: ptr(13), WarmupSeconds: ptr(9),
		MaxConcurrent: ptr(101), DefaultQuotaBytes: ptr(int64(-1)), FollowEPG: ptr(false)}})
	if !errors.As(err, &verr) {
		t.Fatalf("out of range: %v", err)
	}
	var fields []string
	for _, f := range verr.Fields {
		fields = append(fields, f.Field+" "+f.Code)
	}
	want := []string{"recordings.defaultQuotaBytes out_of_range", "recordings.instantMaxHours out_of_range",
		"recordings.maxConcurrent out_of_range", "recordings.postMinutes out_of_range", "recordings.preMinutes out_of_range",
		"recordings.retentionSuggestionDays out_of_range", "recordings.warmupSeconds out_of_range"}
	if got := slices.Sorted(slices.Values(fields)); !slices.Equal(got, want) {
		t.Errorf("fields %v, want %v", got, want)
	}
	if c, _ = h.svc.Config(h.ctx); *c.Recordings != factory {
		t.Errorf("a refused update changed the settings: %+v", c.Recordings)
	}
	for _, f := range []func(*model.LiveRecordingConfigUpdate){
		func(u *model.LiveRecordingConfigUpdate) { u.WarmupSeconds = ptr(121) },
		func(u *model.LiveRecordingConfigUpdate) { u.InstantMaxHours = ptr(0) },
		func(u *model.LiveRecordingConfigUpdate) { u.MaxConcurrent = ptr(-1) },
		func(u *model.LiveRecordingConfigUpdate) { u.PostMinutes = ptr(61) },
	} {
		var u model.LiveRecordingConfigUpdate
		f(&u)
		if _, err := h.svc.UpdateConfig(h.ctx, model.LiveConfigUpdate{Recordings: &u}); !errors.As(err, &verr) {
			t.Errorf("bound %+v: %v", u, err)
		}
	}

	set := model.LiveRecordingConfig{PreMinutes: 30, PostMinutes: 60, RetentionSuggestionDays: 90, InstantMaxHours: 12, FollowEPG: false,
		WarmupSeconds: 120, MaxConcurrent: 100, DefaultQuotaBytes: 0}
	c, err = h.svc.UpdateConfig(h.ctx, model.LiveConfigUpdate{Recordings: &model.LiveRecordingConfigUpdate{PreMinutes: ptr(30),
		PostMinutes: ptr(60), RetentionSuggestionDays: ptr(90), InstantMaxHours: ptr(12), FollowEPG: ptr(false), WarmupSeconds: ptr(120),
		MaxConcurrent: ptr(100), DefaultQuotaBytes: ptr(int64(0))}})
	if err != nil || *c.Recordings != set {
		t.Fatalf("upper bounds: %+v %v", c.Recordings, err)
	}
	for _, d := range []int{7, 14, 30} {
		if c, err = h.svc.UpdateConfig(h.ctx, model.LiveConfigUpdate{Recordings: &model.LiveRecordingConfigUpdate{RetentionSuggestionDays: ptr(d)}}); err != nil ||
			c.Recordings.RetentionSuggestionDays != d {
			t.Errorf("%d days: %+v %v", d, c.Recordings, err)
		}
	}
	// Another setting keeps the section; 0 stores NULL for the retention and the limit.
	if c, err = h.svc.UpdateConfig(h.ctx, model.LiveConfigUpdate{GraceSeconds: ptr(60)}); err != nil || c.Recordings.MaxConcurrent != 100 ||
		c.Recordings.PreMinutes != 30 || c.Recordings.DefaultQuotaBytes != 0 {
		t.Fatalf("another setting: %+v %v", c.Recordings, err)
	}
	c, err = h.svc.UpdateConfig(h.ctx, model.LiveConfigUpdate{Recordings: &model.LiveRecordingConfigUpdate{RetentionSuggestionDays: ptr(0),
		MaxConcurrent: ptr(0), WarmupSeconds: ptr(10), InstantMaxHours: ptr(1), PreMinutes: ptr(0), PostMinutes: ptr(0),
		DefaultQuotaBytes: ptr(int64(50_000_000_000)), FollowEPG: ptr(true)}})
	if err != nil || c.Recordings.RetentionSuggestionDays != 0 || c.Recordings.MaxConcurrent != 0 || c.Recordings.WarmupSeconds != 10 ||
		c.Recordings.DefaultQuotaBytes != 50_000_000_000 || !c.Recordings.FollowEPG {
		t.Fatalf("lower bounds: %+v %v", c.Recordings, err)
	}
	if n := h.count(`SELECT count(*) FROM live_config WHERE dvr_retention_suggestion IS NULL AND dvr_max_concurrent IS NULL
		AND dvr_pre_minutes = 0 AND dvr_post_minutes = 0 AND dvr_instant_max_hours = 1 AND dvr_follow_epg = 1
		AND default_quota_bytes = 50000000000`); n != 1 {
		t.Errorf("stored row: %d", n)
	}
}
