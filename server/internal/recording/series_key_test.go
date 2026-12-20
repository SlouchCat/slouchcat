package recording

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The key of a group as it leaves the server (W-3 of the review of package 3b part 2): signed per
// account with the secret of the server, no digest of a title, the same after a restart.
func TestSeriesKeyLeavesSignedPerAccount(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	past := time.Now().Add(-72 * time.Hour)
	stored := seriesKey("", "Die Reporter")
	for i, set := range []map[string]any{
		{"account_id": 1, "profile_id": pPrimary},
		{"account_id": 2, "profile_id": pGuest},
	} {
		set["kind"], set["series_key"], set["title"], set["season"], set["episode"] = "series", stored, "Die Reporter", 1, 1
		e.insert(i, model.RecordingCompleted, past, past.Add(time.Hour), set)
	}
	keyOf := func(profile int64) string {
		t.Helper()
		list, err := e.svc.Recordings(e.ctx, nil, session(profile), model.RecordingsLibrary, "", 0)
		if err != nil || len(list.Items) != 1 || list.Items[0].SeriesKey == "" {
			t.Fatalf("library of %d: %+v, %v", profile, list, err)
		}
		return list.Items[0].SeriesKey
	}
	own, guest := keyOf(pPrimary), keyOf(pGuest)
	if own == guest {
		t.Fatal("two accounts get the same key for the same series")
	}
	for _, src := range []string{"title:die reporter", "Die Reporter", "die reporter"} {
		sum := sha256.Sum256([]byte(src))
		for _, digest := range []string{hex.EncodeToString(sum[:16]), hex.EncodeToString(sum[:])[:32]} {
			if own == digest || guest == digest {
				t.Fatalf("the key is a digest of the title (%q)", src)
			}
		}
	}
	if own == stored || guest == stored {
		t.Fatal("the stored key leaves the server")
	}
	// Each account finds its series with its key; the key of the other account is as unknown.
	if list, err := e.svc.SeriesRecordings(e.ctx, nil, session(pPrimary), own, "", 0); err != nil || list.Total != 1 {
		t.Errorf("own key: %+v, %v", list, err)
	}
	for _, foreign := range []string{guest, stored} {
		if list, err := e.svc.SeriesRecordings(e.ctx, nil, session(pPrimary), foreign, "", 0); err != nil || list.Total != 0 || len(list.Items) != 0 {
			t.Errorf("key %s of another account or the stored one: %+v, %v", foreign, list, err)
		}
	}
	// The same secret gives the same key after a restart, another secret another one.
	secret := []byte("0123456789abcdef0123456789abcdef")
	a, b := New(e.db, nil, WithSeriesSecret(secret)), New(e.db, nil, WithSeriesSecret(secret))
	if a.outKey(1, stored) != b.outKey(1, stored) {
		t.Error("the key changed with a new service of the same secret")
	}
	if a.outKey(1, stored) == New(e.db, nil, WithSeriesSecret([]byte("another secret of thirty-two by"))).outKey(1, stored) {
		t.Error("another secret gives the same key")
	}
}

// Without the TV right a group key answers 404 before the check of the view (H-1, K32-S-05).
func TestSeriesKeyNeedsTheRightFirst(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	key := e.svc.outKey(1, seriesKey("", "Die Reporter"))
	none := session(pPrimary)
	none.Profile.LiveTV = false
	if _, err := e.svc.FindRecordings(e.ctx, nil, none, model.RecordingListQuery{View: model.RecordingsUpcoming, Series: key}); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("without the right: %v, want not found", err)
	}
	_, err := e.svc.FindRecordings(e.ctx, nil, session(pPrimary), model.RecordingListQuery{View: model.RecordingsUpcoming, Series: key})
	wantValidation(t, "series with another view", err, "series", "not_allowed")
	if list, err := e.svc.FindRecordings(e.ctx, nil, session(pPrimary), model.RecordingListQuery{View: model.RecordingsLibrary, Series: key}); err != nil || list.Total != 0 {
		t.Errorf("library with an unknown key: %+v, %v", list, err)
	}
}
