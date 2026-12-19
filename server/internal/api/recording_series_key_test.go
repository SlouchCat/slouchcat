package api

import (
	"net/http"
	"strings"
	"testing"
)

// Without the TV right the parameter series answers 404 before the check of the view (H-1 of the
// review of package 3b part 2, K32-S-05, section 9.6).
func TestRecordingSeriesNeedsTheRightFirst(t *testing.T) {
	t.Parallel()
	e := newRecordingEnv(t)
	key := strings.Repeat("ab", 16)
	wantProblem(t, "p16 series with another view", send(t, e.h, http.MethodGet, recordingsPath+"?view=upcoming&series="+key, "p16", "", nil),
		http.StatusNotFound, "not_found")
	wantProblem(t, "p18 series with another view", send(t, e.h, http.MethodGet, recordingsPath+"?view=upcoming&series="+key, "p18", "", nil),
		http.StatusUnprocessableEntity, "validation_failed")
}
