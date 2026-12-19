package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
	recsvc "github.com/slouchcat/slouchcat/server/internal/recording"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// TestRecordingAdministration (concept 32 package 2): only an administrator sets the folder and the
// quotas; a folder that fails a check answers 409 recording_folder_invalid with the failed checks
// and nothing is stored; quotas outside 1 to 100 000 answer 422; an own quota goes before the
// default and null returns to it.
func TestRecordingAdministration(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	media := t.TempDir()
	for _, d := range []string{"tv", "full"} {
		if err := os.Mkdir(filepath.Join(media, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(media, "full", "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	o := pf.opts
	o.Recording = recsvc.New(pf.f.DB, vistest.Logger(),
		recsvc.WithBrowseRoots([]model.BrowseRoot{{ID: "c0", Path: media, Source: model.BrowseRootConfigured}}))
	h := NewHandler(o)
	const settings = BasePath + "/admin/live/recordings/settings"

	for _, token := range []string{"pg", "pg18", "p6", "none"} {
		if rec := send(t, h, http.MethodPut, settings, token, `{"folder":{"rootId":"c0","rel":"tv"}}`, nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s: status %d, want 403", token, rec.Code)
		}
		if rec := send(t, h, http.MethodPut, BasePath+"/admin/live/recordings/accounts/1/quota", token, `{"quotaGb":1}`, nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s: quota status %d, want 403", token, rec.Code)
		}
	}
	if _, err := os.Lstat(filepath.Join(media, "tv", recstore.MarkerName)); err == nil {
		t.Fatal("a refused caller set the folder")
	}

	rec := send(t, h, http.MethodPut, settings, "p18", `{"folder":{"rootId":"c0","rel":"full"}}`, nil)
	var problem struct {
		Code            string   `json:"code"`
		RecordingChecks []string `json:"recordingChecks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &problem); err != nil || rec.Code != http.StatusConflict ||
		problem.Code != "recording_folder_invalid" || !slices.Equal(problem.RecordingChecks, []string{"empty_or_marked"}) {
		t.Fatalf("folder with an entry: %d %s", rec.Code, rec.Body.String())
	}
	for _, body := range []string{`{"quotaDefaultGb":0}`, `{"quotaDefaultGb":100001}`, `{"folder":{"rootId":"c9"}}`,
		`{"folder":{"rootId":"c0","rel":"../x"}}`} {
		if rec := send(t, h, http.MethodPut, settings, "p18", body, nil); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: status %d (%s), want 422", body, rec.Code, rec.Body.String())
		}
	}

	rec = send(t, h, http.MethodPut, settings, "p18", `{"folder":{"rootId":"c0","rel":"tv"},"quotaDefaultGb":70}`, nil)
	var st struct {
		State          string `json:"state"`
		QuotaDefaultGb int    `json:"quotaDefaultGb"`
		Folder         struct {
			RootID string `json:"rootId"`
			Rel    string `json:"rel"`
		} `json:"folder"`
		Checks []struct{ Check, Result string } `json:"checks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || rec.Code != http.StatusOK || st.State != "ok" ||
		st.QuotaDefaultGb != 70 || st.Folder.RootID != "c0" || st.Folder.Rel != "tv" || len(st.Checks) != 6 {
		t.Fatalf("set folder: %d %s", rec.Code, rec.Body.String())
	}

	quota := func(body string) (int, map[string]any) {
		rec := send(t, h, http.MethodPut, BasePath+"/admin/live/recordings/accounts/"+jsonID(pf.f.Guest.ID)+"/quota", "p18", body, nil)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	// A missing quotaGb is no null (code review N-1): 422.
	for _, body := range []string{`{"quotaGb":0}`, `{"quotaGb":100001}`, `{}`, `{"quota":5}`} {
		if code, _ := quota(body); code != http.StatusUnprocessableEntity {
			t.Errorf("%s: status %d, want 422", body, code)
		}
	}
	if code, a := quota(`{"quotaGb":100000}`); code != http.StatusOK || a["quotaGb"] != float64(100000) || a["quotaCustom"] != true {
		t.Errorf("own quota: %d %v", code, a)
	}
	if code, a := quota(`{"quotaGb":null}`); code != http.StatusOK || a["quotaGb"] != float64(70) || a["quotaCustom"] != false {
		t.Errorf("back to the default: %d %v", code, a)
	}
	rec = send(t, h, http.MethodGet, BasePath+"/admin/live/recordings/accounts", "p18", "", nil)
	var accounts []struct {
		AccountID int64 `json:"accountId"`
		QuotaGb   int   `json:"quotaGb"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &accounts); err != nil || rec.Code != http.StatusOK || len(accounts) < 2 {
		t.Fatalf("accounts: %d %s", rec.Code, rec.Body.String())
	}
	for _, a := range accounts {
		if a.QuotaGb != 70 {
			t.Errorf("account %d: quota %d, want the default 70", a.AccountID, a.QuotaGb)
		}
	}
}

func jsonID(id int64) string {
	b, _ := json.Marshal(id)
	return string(b)
}
