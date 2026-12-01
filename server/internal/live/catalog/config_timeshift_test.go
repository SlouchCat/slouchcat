package catalog

import (
	"errors"
	"slices"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestConfigTimeshift (stage 4, contract 1.51.0, LA-15, AK-L-154, AK-L-215 server part): the
// longest time shift and the cap over all session buffers. Factory 60 minutes and the factory cap of
// the location «Timeshift» (live_storage.cap_bytes, W-7); the choices 15, 30, 60, 120, 240; a cap of
// any number of bytes above 0, 0 back to the factory cap; a value out of range is 422 on its field
// and changes nothing. Without a location the factory cap is unknown (0).
func TestConfigTimeshift(t *testing.T) {
	h := newHarness(t)
	c, err := h.svc.Config(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if c.TimeshiftMaxMinutes != 60 || c.TimeshiftCapBytes != 0 || c.EffectiveTimeshiftCapBytes != 0 {
		t.Fatalf("factory without a location: %d min, cap %d, in force %d", c.TimeshiftMaxMinutes, c.TimeshiftCapBytes,
			c.EffectiveTimeshiftCapBytes)
	}
	h.exec(`INSERT INTO live_storage (id, role, status, path, marker_id, fs_type, reserve_bytes, reserve_pct, cap_bytes, health,
		health_since, checked_at, created_at) VALUES (1, 'timeshift', 'active', '/cache/live/timeshift', '01KAAAAAAAAAAAAAAAAAAAAAA1',
		'ext4', 5000000000, 5, 40000000000, 'ready', 0, 0, 0)`)
	if c, err = h.svc.Config(h.ctx); err != nil || c.EffectiveTimeshiftCapBytes != 40_000_000_000 || c.TimeshiftCapBytes != 0 {
		t.Fatalf("factory cap of the location: %+v %v", c, err)
	}

	var verr *model.ValidationError
	_, err = h.svc.UpdateConfig(h.ctx, model.LiveConfigUpdate{TimeshiftMaxMinutes: ptr(45), TimeshiftCapBytes: ptr(int64(-1))})
	if !errors.As(err, &verr) {
		t.Fatalf("out of range: %v", err)
	}
	var fields []string
	for _, f := range verr.Fields {
		fields = append(fields, f.Field+" "+f.Code)
	}
	if want := []string{"timeshift.capBytes out_of_range", "timeshift.maxMinutes out_of_range"}; !slices.Equal(slices.Sorted(slices.Values(fields)), want) {
		t.Errorf("fields %v, want %v", fields, want)
	}
	if c, _ = h.svc.Config(h.ctx); c.TimeshiftMaxMinutes != 60 || c.TimeshiftCapBytes != 0 {
		t.Errorf("a refused update changed the settings: %+v", c)
	}

	for _, m := range []int{15, 30, 60, 120, 240} {
		if c, err = h.svc.UpdateConfig(h.ctx, model.LiveConfigUpdate{TimeshiftMaxMinutes: ptr(m)}); err != nil || c.TimeshiftMaxMinutes != m {
			t.Errorf("%d minutes: %d %v", m, c.TimeshiftMaxMinutes, err)
		}
	}
	c, err = h.svc.UpdateConfig(h.ctx, model.LiveConfigUpdate{TimeshiftCapBytes: ptr(int64(100_000_000))})
	if err != nil || c.TimeshiftCapBytes != 100_000_000 || c.EffectiveTimeshiftCapBytes != 100_000_000 || c.TimeshiftMaxMinutes != 240 {
		t.Fatalf("own cap: %+v %v", c, err)
	}
	// Another setting keeps the cap; 0 is the factory cap again.
	if c, err = h.svc.UpdateConfig(h.ctx, model.LiveConfigUpdate{GraceSeconds: ptr(60)}); err != nil || c.TimeshiftCapBytes != 100_000_000 {
		t.Fatalf("another setting: %+v %v", c, err)
	}
	c, err = h.svc.UpdateConfig(h.ctx, model.LiveConfigUpdate{TimeshiftCapBytes: ptr(int64(0))})
	if err != nil || c.TimeshiftCapBytes != 0 || c.EffectiveTimeshiftCapBytes != 40_000_000_000 {
		t.Fatalf("back to the factory cap: %+v %v", c, err)
	}
	if n := h.count(`SELECT count(*) FROM live_config WHERE timeshift_cap_bytes IS NULL AND timeshift_max_minutes = 240`); n != 1 {
		t.Errorf("stored row: %d", n)
	}
}
