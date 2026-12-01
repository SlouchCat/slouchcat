package main

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
)

type goneRecorder struct{ channels []int64 }

func (g *goneRecorder) ChannelGone(_ context.Context, channelID int64) {
	g.channels = append(g.channels, channelID)
}

// A tombstone of the catalogue reaches the recordings, a channel switched off or on does not (07
// 10.4, T-29: a disabled channel records on).
func TestLiveChannelGone(t *testing.T) {
	g := &goneRecorder{}
	fn := liveChannelGone(g)
	fn(catalog.ChannelChange{ChannelID: 4, Enabled: false})
	fn(catalog.ChannelChange{ChannelID: 5, Enabled: true})
	fn(catalog.ChannelChange{ChannelID: 6, Deleted: true})
	if !slices.Equal(g.channels, []int64{6}) {
		t.Errorf("ChannelGone for %v, want only the deleted channel 6", g.channels)
	}
}

type profileEnder struct {
	profiles []int64
	by       []string
	err      error
}

func (p *profileEnder) EndProfile(_ context.Context, profileID int64, stoppedBy string) error {
	p.profiles, p.by = append(p.profiles, profileID), append(p.by, stoppedBy)
	return p.err
}

// A replaced PIN ends the live playback of exactly that profile with the end of a revocation
// (Z-21, Z-22: stoppedBy empty is ended_by revoked); an error is only logged.
func TestLivePinReplaced(t *testing.T) {
	p := &profileEnder{}
	fn := livePinReplaced(p, slog.New(slog.DiscardHandler))
	fn(t.Context(), 1, 7)
	if !slices.Equal(p.profiles, []int64{7}) || !slices.Equal(p.by, []string{""}) {
		t.Errorf("EndProfile %v %q, want profile 7 revoked", p.profiles, p.by)
	}
	p.err = errors.New("fiktiv")
	fn(t.Context(), 1, 8)
	if !slices.Equal(p.profiles, []int64{7, 8}) {
		t.Errorf("EndProfile %v after an error", p.profiles)
	}
}
