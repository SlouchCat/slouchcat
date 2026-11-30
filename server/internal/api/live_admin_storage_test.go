package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// hangingStorage is a location that asks for a confirmation and whose file system hangs.
type hangingStorage struct{ LiveStorageService }

const storageConfirmation = "0123456789abcdef0123456789abcdef"

// storageHangingPath is the folder of hangingStorage (no folder of the machine is read).
const storageHangingPath = "/mnt/fiktiv-ssd/timeshift"

func (hangingStorage) Storage(context.Context) (model.LiveStorage, error) {
	return model.LiveStorage{Locations: []model.LiveStorageLocation{{Role: model.LiveStorageRoleTimeshift, Path: storageHangingPath,
		Health: model.LiveStorageMissing, CapReached: true, NotResponding: true}}}, nil
}

func (hangingStorage) Candidates(context.Context) ([]model.LiveStorageCandidate, error) {
	return []model.LiveStorageCandidate{{Path: storageHangingPath, NotResponding: true}}, nil
}

func (hangingStorage) Validate(context.Context, string) (model.LiveStorageValidation, error) {
	return model.LiveStorageValidation{OK: true, Renewal: &model.LiveStorageRenewal{Reason: model.LiveStorageRenewalOtherFS,
		FSType: "ext4", PreviousFSType: "nfs", Confirmation: storageConfirmation}}, nil
}

func (hangingStorage) SetLocation(_ context.Context, path, confirmation string) (model.LiveStorageLocation, error) {
	switch confirmation {
	case storageConfirmation:
		return model.LiveStorageLocation{Role: model.LiveStorageRoleTimeshift, Path: path, Health: model.LiveStorageReady}, nil
	case "":
		return model.LiveStorageLocation{}, (*model.ValidationError)(nil).Add("confirmation", "required")
	}
	return model.LiveStorageLocation{}, (*model.ValidationError)(nil).Add("confirmation", "changed")
}

func (hangingStorage) Cleanup(context.Context) (model.LiveStorageCleanup, error) {
	return model.LiveStorageCleanup{At: time.UnixMilli(1), NotResponding: true}, nil
}

// The administration learns why a renewal needs its confirmation, and the confirmation reaches the
// service, which decides; the states of a location that hangs and of the cap are in the answers.
func TestLiveTimeshiftStorageRenewal(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	opts := pf.opts
	opts.LiveStorage = hangingStorage{}
	h := NewHandler(opts)

	var v gen.LiveStorageValidation
	rec := send(t, h, http.MethodPost, BasePath+"/admin/live/storage/timeshift/validate", "p18", `{"path":"`+storageHangingPath+`"}`, nil)
	decode(t, rec, &v)
	if r := v.Renewal; rec.Code != http.StatusOK || r == nil || r.Reason != "other_file_system" || deref(r.FsType) != "ext4" ||
		deref(r.PreviousFsType) != "nfs" || r.Confirmation != storageConfirmation {
		t.Fatalf("validate: %d %s", rec.Code, rec.Body.String())
	}
	for _, c := range []struct {
		body, code string
		status     int
	}{
		{`{"path":"` + storageHangingPath + `"}`, "required", http.StatusUnprocessableEntity},
		{`{"path":"` + storageHangingPath + `","confirmation":"true"}`, "changed", http.StatusUnprocessableEntity},
		{`{"path":"` + storageHangingPath + `","confirmation":"` + storageConfirmation + `"}`, "", http.StatusOK},
	} {
		rec = send(t, h, http.MethodPut, BasePath+"/admin/live/storage/timeshift", "p18", c.body, nil)
		named := strings.Contains(rec.Body.String(), `"confirmation"`) && strings.Contains(rec.Body.String(), c.code)
		if rec.Code != c.status || c.code != "" && !named {
			t.Errorf("set %s: %d %s, want %d %s", c.body, rec.Code, rec.Body.String(), c.status, c.code)
		}
	}

	var st gen.LiveStorage
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/storage", "p18", "", nil), &st)
	if len(st.Locations) != 1 || !deref(st.Locations[0].CapReached) || !deref(st.Locations[0].NotResponding) {
		t.Errorf("storage %+v", st)
	}
	var list []gen.LiveStorageCandidate
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/storage/candidates", "p18", "", nil), &list)
	if len(list) != 1 || !deref(list[0].NotResponding) {
		t.Errorf("candidates %+v", list)
	}
	var c gen.LiveStorageCleanup
	decode(t, send(t, h, http.MethodPost, BasePath+"/admin/live/storage/cleanup", "p18", "", nil), &c)
	if !deref(c.NotResponding) {
		t.Errorf("cleanup %+v", c)
	}
}
