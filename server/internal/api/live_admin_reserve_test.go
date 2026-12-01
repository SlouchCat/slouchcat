package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// noLocationStorage is a location whose set-up failed: it has no row to keep a reserve in.
type noLocationStorage struct{ LiveStorageService }

func (noLocationStorage) SetReserve(context.Context, model.LiveStorageReserveUpdate) (model.LiveStorageLocation, error) {
	return model.LiveStorageLocation{}, &model.LiveConflictError{Reason: model.LiveConflictNoLocation}
}

// LTV-019.13, 15 LA-16 «Mindestens frei lassen: Timeshift»: updateLiveStorageLocation takes only the
// sent fields of the reserve and answers the location with it, a value out of range is 422 on its
// field, another role 404, a location without a row 409 no_location; getLiveStorage carries the
// reserve that is set beside the one in force. Through the location of the fixture (storage.Manager,
// test free space of 1000 GB): the factory reserve is the larger of 5 GB and 5 %.
func TestLiveTimeshiftStorageReserve(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	h := pf.h
	path := BasePath + "/admin/live/storage/timeshift"

	var st gen.LiveStorage
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/storage", "p18", "", nil), &st)
	if r := st.Locations[0].Reserve; r == nil || *r != (gen.LiveStorageReserve{Bytes: 5_000_000_000, Pct: 5}) ||
		st.Locations[0].ReserveBytes != liveStorageTotal/20 {
		t.Fatalf("factory reserve %+v, in force %d", r, st.Locations[0].ReserveBytes)
	}

	var l gen.LiveStorageLocation
	rec := send(t, h, http.MethodPatch, path, "p18", `{"reserve":{"bytes":107374182400}}`, nil)
	decode(t, rec, &l)
	if rec.Code != http.StatusOK || l.Reserve == nil || *l.Reserve != (gen.LiveStorageReserve{Bytes: 100 << 30, Pct: 5}) ||
		l.ReserveBytes != 100<<30 {
		t.Fatalf("set the bytes: %d %s", rec.Code, rec.Body.String())
	}
	rec = send(t, h, http.MethodPatch, path, "p18", `{"reserve":{"pct":0}}`, nil)
	decode(t, rec, &l)
	if rec.Code != http.StatusOK || *l.Reserve != (gen.LiveStorageReserve{Bytes: 100 << 30}) {
		t.Fatalf("set the percent: %d %s", rec.Code, rec.Body.String())
	}
	// Nothing sent changes nothing: an empty body never takes the reserve away.
	for _, body := range []string{`{}`, `{"reserve":{}}`} {
		rec = send(t, h, http.MethodPatch, path, "p18", body, nil)
		decode(t, rec, &l)
		if rec.Code != http.StatusOK || *l.Reserve != (gen.LiveStorageReserve{Bytes: 100 << 30}) {
			t.Fatalf("%s: %d %s", body, rec.Code, rec.Body.String())
		}
	}

	for body, field := range map[string]string{`{"reserve":{"bytes":-1}}`: "reserve.bytes", `{"reserve":{"pct":51}}`: "reserve.pct"} {
		rec = send(t, h, http.MethodPatch, path, "p18", body, nil)
		var p gen.Problem
		decode(t, rec, &p)
		if rec.Code != http.StatusUnprocessableEntity || p.Errors == nil || len(*p.Errors) != 1 ||
			(*p.Errors)[0].Field != field || (*p.Errors)[0].Code != "out_of_range" {
			t.Errorf("%s: %d %s, want 422 %s out_of_range", body, rec.Code, rec.Body.String(), field)
		}
	}
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/storage", "p18", "", nil), &st)
	if r := st.Locations[0].Reserve; r == nil || *r != (gen.LiveStorageReserve{Bytes: 100 << 30}) {
		t.Errorf("a refused change was stored: %+v", r)
	}

	for _, role := range []string{"startbuffer", "Recordings"} {
		rec = send(t, h, http.MethodPatch, BasePath+"/admin/live/storage/"+role, "p18", `{"reserve":{"pct":5}}`, nil)
		if rec.Code != http.StatusNotFound || problemCode(t, rec) != "not_found" {
			t.Errorf("role %s: %d %s, want 404", role, rec.Code, rec.Body.String())
		}
	}

	opts := pf.opts
	opts.LiveStorage = noLocationStorage{pf.live.storage}
	rec = send(t, NewHandler(opts), http.MethodPatch, path, "p18", `{"reserve":{"pct":5}}`, nil)
	var p gen.Problem
	decode(t, rec, &p)
	if rec.Code != http.StatusConflict || p.Code != "live_conflict" || p.Reason == nil || *p.Reason != "no_location" {
		t.Errorf("without a location: %d %s, want 409 no_location", rec.Code, rec.Body.String())
	}
}
