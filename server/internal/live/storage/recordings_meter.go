package storage

import "context"

// Meter is the StorageMeter of the location «Aufnahmen» in LA-01 (concept 28 stage 5, 15 3.1 point
// 7; live.AdminRecordingMeter): the bytes of the parts on the location in use and its limit
// «insgesamt höchstens», without one the size of its volume. known is false without a location
// (Z-3), while it is missing or while the size is not known (a share that does not answer: the
// step gives up, so the overview never hangs on it).
func (r *Recordings) Meter(ctx context.Context) (used, limit int64, known bool) {
	loc := r.m.snapshot()
	if loc.ID == 0 || loc.Health == HealthMissing {
		return 0, 0, false
	}
	d := r.m.describe(ctx, loc)
	limit = d.CapBytes
	if limit <= 0 {
		limit = d.TotalBytes
	}
	if limit <= 0 {
		return 0, 0, false
	}
	return d.UsedBytes, limit, true
}
