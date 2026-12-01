package live

import (
	"context"
	"errors"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/playback"
)

// LS-01, contract 1.52.0 LiveHome.counts (stage 5): the start page carries the recording numbers of
// the recording service for the session; a failure leaves them out and keeps the page.
func TestRecordingPlayHomeCounts(t *testing.T) {
	h := newVwHarness(t)
	var asked model.Session
	fail := false
	h.v.WithHomeCounts(func(_ context.Context, s model.Session) (*model.LiveHomeCounts, error) {
		asked = s
		if fail {
			return nil, errors.New("recordings not readable")
		}
		return &model.LiveHomeCounts{RecordingsRunning: 1, Scheduled: 2, Warnings: 1}, nil
	})
	home, err := h.v.Home(h.ctx, h.adult)
	if err != nil {
		t.Fatal(err)
	}
	if home.Counts == nil || *home.Counts != (model.LiveHomeCounts{RecordingsRunning: 1, Scheduled: 2, Warnings: 1}) ||
		asked.Profile.ID != h.adult.Profile.ID {
		t.Fatalf("counts %+v for profile %d", home.Counts, asked.Profile.ID)
	}
	fail = true
	home, err = h.v.Home(h.ctx, h.adult)
	if err != nil || home.Counts != nil {
		t.Fatalf("a failure of the recordings: %+v, %v", home.Counts, err)
	}
	if _, err := h.v.Home(h.ctx, h.kid); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("without «Live-TV»: %v", err)
	}
}

// Interpretation Z-11: «gesehen» of a recording uses the threshold of file playback.
func TestRecordingPlayWatchedThresholdOfPlayback(t *testing.T) {
	for _, c := range [][2]int64{{0, 0}, {0, 1000}, {899, 1000}, {900, 1000}, {901, 1000}, {5_399_999, 6_000_000},
		{5_400_000, 6_000_000}, {7000, 6000}, {1, 0}} {
		if got, want := completed(c[0], c[1]), playback.Completed(c[0], c[1]); got != want {
			t.Errorf("completed(%d, %d) = %v, playback says %v", c[0], c[1], got, want)
		}
	}
}
