package api

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// liveTimeshiftFake stands in for the services of stage 4 (LiveSeekService, LiveStorageService)
// until package P3 builds the storage locations, P4 the session buffers, P6 the seek and P8 the
// storage view; package P9 wires the real services and deletes this file (plan of stage 4, R-8).
// No session of the fixture has a session buffer, so every seek is the same 404 as an unknown
// session. The location «Timeshift» lies at liveFakeTimeshiftPath with one further candidate; a
// check of a path outside the candidates is 422, the location in use fails the check not_same,
// and in sandbox mode (sandbox) every folder but the one in use is refused with model.ErrSandbox
// before any check (W-3).
type liveTimeshiftFake struct {
	mu      sync.Mutex
	sandbox bool
	current string
	reserve model.LiveStorageReserve
	now     func() time.Time
}

// The folders of the fake: the location below the cache and a further mounted folder.
const (
	liveFakeTimeshiftPath = "/cache/live/timeshift"
	liveFakeOtherPath     = "/mnt/fiktiv-ssd/timeshift"
)

func newLiveTimeshiftFake() *liveTimeshiftFake {
	return &liveTimeshiftFake{current: liveFakeTimeshiftPath, reserve: model.LiveStorageReserve{Bytes: 5 << 30, Pct: 5}, now: time.Now}
}

// wire sets the fake as the services of stage 4 in o.
func (f *liveTimeshiftFake) wire(o *Options) {
	o.LiveSeek, o.LiveStorage = f, f
}

func (f *liveTimeshiftFake) Seek(context.Context, model.Session, string, time.Time) (model.LiveSession, error) {
	return model.LiveSession{}, model.ErrNotFound
}

func (f *liveTimeshiftFake) location() model.LiveStorageLocation {
	const total = 500 << 30
	reserve := f.reserve
	return model.LiveStorageLocation{Role: model.LiveStorageRoleTimeshift, Path: f.current, FSType: "ext4", Health: model.LiveStorageReady,
		HealthSince: f.now().Add(-time.Hour), LastCheck: f.now(), FreeBytes: 200 << 30, TotalBytes: total,
		ReserveBytes: max(reserve.Bytes, total/100*int64(reserve.Pct)), Reserve: &reserve, CapBytes: 40 << 30}
}

func (f *liveTimeshiftFake) Storage(context.Context) (model.LiveStorage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return model.LiveStorage{Locations: []model.LiveStorageLocation{f.location()}}, nil
}

func (f *liveTimeshiftFake) Candidates(context.Context) ([]model.LiveStorageCandidate, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []model.LiveStorageCandidate{{Path: liveFakeTimeshiftPath, FSType: "ext4", FreeBytes: 200 << 30, TotalBytes: 500 << 30}}
	if !f.sandbox {
		out = append(out, model.LiveStorageCandidate{Path: liveFakeOtherPath, FSType: "xfs", FreeBytes: 800 << 30, TotalBytes: 1 << 40})
	}
	for i := range out {
		out[i].Current = out[i].Path == f.current
	}
	return out, nil
}

// validate checks path like the storage package: a candidate, not the location in use.
func (f *liveTimeshiftFake) validate(path string) (model.LiveStorageValidation, error) {
	if f.sandbox && path != liveFakeTimeshiftPath {
		return model.LiveStorageValidation{}, model.ErrSandbox
	}
	if !slices.Contains([]string{liveFakeTimeshiftPath, liveFakeOtherPath}, path) {
		return model.LiveStorageValidation{}, (&model.ValidationError{}).Add("path", "not_candidate")
	}
	free, reserve := int64(800<<30), int64(40<<30)
	same, sameCode := path == f.current, ""
	if same {
		sameCode = "same_location"
	}
	v := model.LiveStorageValidation{Checks: []model.LiveStorageCheck{
		{Name: model.LiveStorageCheckWritable, OK: true},
		{Name: model.LiveStorageCheckSpace, OK: true, FreeBytes: &free, ReserveBytes: &reserve},
		{Name: model.LiveStorageCheckKind, OK: true, FSType: "xfs"},
		{Name: model.LiveStorageCheckMounted, OK: true},
		{Name: model.LiveStorageCheckNotMedia, OK: true},
		{Name: model.LiveStorageCheckNotSame, OK: !same, Code: sameCode},
	}}
	v.OK = !slices.ContainsFunc(v.Checks, func(c model.LiveStorageCheck) bool { return !c.OK })
	return v, nil
}

func (f *liveTimeshiftFake) Validate(_ context.Context, path string) (model.LiveStorageValidation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.validate(path)
}

func (f *liveTimeshiftFake) SetLocation(_ context.Context, path, _ string) (model.LiveStorageLocation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, err := f.validate(path)
	if err != nil {
		return model.LiveStorageLocation{}, err
	}
	for _, c := range v.Checks {
		if !c.OK {
			return model.LiveStorageLocation{}, (&model.ValidationError{}).Add("path", c.Name)
		}
	}
	f.current = path
	return f.location(), nil
}

// SetReserve takes the sent fields in the ranges of the storage package.
func (f *liveTimeshiftFake) SetReserve(_ context.Context, u model.LiveStorageReserveUpdate) (model.LiveStorageLocation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var verr *model.ValidationError
	if u.Bytes != nil && *u.Bytes < 0 {
		verr = verr.Add("reserve.bytes", "out_of_range")
	}
	if u.Pct != nil && (*u.Pct < 0 || *u.Pct > 50) {
		verr = verr.Add("reserve.pct", "out_of_range")
	}
	if verr != nil {
		return model.LiveStorageLocation{}, verr
	}
	if u.Bytes != nil {
		f.reserve.Bytes = *u.Bytes
	}
	if u.Pct != nil {
		f.reserve.Pct = *u.Pct
	}
	return f.location(), nil
}

func (f *liveTimeshiftFake) Check(context.Context) (model.LiveStorageLocation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.location(), nil
}

func (f *liveTimeshiftFake) Cleanup(context.Context) (model.LiveStorageCleanup, error) {
	return model.LiveStorageCleanup{At: f.now()}, nil
}
