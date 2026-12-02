package main

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
)

// The pieces of the wiring of stage 5 (concept 28, ADR 0053) that are no service of their own: the
// folders of the location «Aufnahmen» for the library, which is built before live TV, the listener of
// the tombstones of the catalogue and the hook of a replaced PIN. TestNewLiveTVWiresTheRecordings
// checks that newLiveTV hands over exactly these functions, their tests what they do.

// liveChannelGone is the listener of catalog.OnChannelChange for the recordings: a channel that
// became a tombstone (deleted, merged, deleted with its source) moves or ends its recordings (07
// 10.4). ChannelGone returns at once, so the catalogue never waits for the planner.
func liveChannelGone(rec interface {
	ChannelGone(ctx context.Context, channelID int64)
}) func(catalog.ChannelChange) {
	return func(c catalog.ChannelChange) {
		if c.Deleted {
			rec.ChannelGone(context.Background(), c.ChannelID)
		}
	}
}

// liveChannelReturned is the listener of catalog.OnChannelChange for the rules (stage 6, 11 2.1): a
// channel that is visible again (enabled again, found again) has the rules that may use it plan
// again. The plan runs in a goroutine of its own, so the catalogue never waits for the rules; an
// error is only logged (the daily run plans again).
func liveChannelReturned(rec interface {
	ExpandChannel(ctx context.Context, channelID int64) error
}, log *slog.Logger) func(catalog.ChannelChange) {
	return func(c catalog.ChannelChange) {
		if !c.Returned || c.Deleted {
			return
		}
		go func() {
			if err := rec.ExpandChannel(context.Background(), c.ChannelID); err != nil {
				log.Warn("live recording rules of a channel visible again", "channel_id", c.ChannelID, "err", err)
			}
		}()
	}
}

// livePinReplaced is the hook of auth.Service.WithProfilePinReplaced: the live playback of the profile
// ends, ended_by revoked (NF-5, interpretations Z-21 and Z-22: films and radio go on).
func livePinReplaced(sess interface {
	EndProfile(ctx context.Context, profileID int64, stoppedBy string) error
}, log *slog.Logger) func(ctx context.Context, accountID, profileID int64) {
	return func(ctx context.Context, _, profileID int64) {
		if err := sess.EndProfile(ctx, profileID, ""); err != nil {
			log.WarnContext(ctx, "live sessions of a profile with a replaced PIN", "profile_id", profileID, "err", err)
		}
	}
}

// liveRecordingRoots answers the folders of the locations «Aufnahmen» for the library
// (library.WithLiveRecordingRoots, AK-L-148). The library is built before live TV, so newLiveTV sets
// the function of the location; until then the database is not served, and a start that failed
// before refuses every folder rather than none.
type liveRecordingRoots struct {
	mu    sync.RWMutex
	roots func(ctx context.Context) ([]string, error)
}

func (r *liveRecordingRoots) set(fn func(ctx context.Context) ([]string, error)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.roots = fn
}

// errRecordingRootsUnknown refuses a library root while the locations «Aufnahmen» are not known.
var errRecordingRootsUnknown = errors.New("the locations of the live recordings are not known yet")

func (r *liveRecordingRoots) Roots(ctx context.Context) ([]string, error) {
	r.mu.RLock()
	fn := r.roots
	r.mu.RUnlock()
	if fn == nil {
		return nil, errRecordingRootsUnknown
	}
	return fn(ctx)
}
