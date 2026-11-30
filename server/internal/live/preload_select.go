package live

import (
	"context"
	"strconv"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The choice of the channels to preload (concept 28 stage 3; streaming 6, architecture 6.3): the
// neighbours of the current channel in the list the viewer switches through, the direction of
// the last switch first, then the channel seen before. The client only names the list and the
// direction (rule 12); the server chooses.

// The bounds of the settings (live_config.preload_per_direction 0 to 2, preload_max 0 to 16).
const (
	preloadPerDirectionMax = 2
	preloadMaxMax          = 16
)

// zapList is the list a session switches through, as the session names it: key tells two lists
// apart (all, group:<id>, favorites), channels reads its channel ids in their order. channels is
// nil when the viewer side cannot list channels (then nothing is preloaded).
type zapList struct {
	key      string
	channels func(ctx context.Context) ([]int64, error)
}

// zapListKey is the key of a LiveZapList; nil and an unknown kind are the list of all channels by
// number (streaming 6: «ohne Angabe gilt die Kanalnummer»).
func zapListKey(z *model.LiveZapList) string {
	if z == nil {
		return model.LiveZapAll
	}
	switch z.Kind {
	case model.LiveZapGroup:
		return model.LiveZapGroup + ":" + strconv.FormatInt(z.GroupID, 10)
	case model.LiveZapFavorites:
		return model.LiveZapFavorites
	}
	return model.LiveZapAll
}

// zapLister is what the viewer side (Viewer) offers for the lists of a session: the channels of a
// group or of all in the order of listLiveChannels, and the favourites in their own order.
type zapLister interface {
	GuideChannels(ctx context.Context, session model.Session, favorites bool, groups []int64) ([]model.LiveChannel, error)
	Favorites(ctx context.Context, session model.Session) ([]model.LiveChannel, error)
}

var _ zapLister = (*Viewer)(nil)

// newZapList returns the list z of the profile signed in with login, read through l when the
// preloading asks for it (once per dwell, not per tune). l nil: a list without channels.
func newZapList(l zapLister, login model.Session, z *model.LiveZapList) zapList {
	key := zapListKey(z)
	if l == nil {
		return zapList{key: key}
	}
	var group int64
	if z != nil && z.Kind == model.LiveZapGroup {
		group = z.GroupID
	}
	return zapList{key: key, channels: func(ctx context.Context) ([]int64, error) {
		var (
			chans []model.LiveChannel
			err   error
		)
		switch {
		case key == model.LiveZapFavorites:
			chans, err = l.Favorites(ctx, login)
		case group != 0:
			chans, err = l.GuideChannels(ctx, login, false, []int64{group})
		default:
			chans, err = l.GuideChannels(ctx, login, false, nil)
		}
		if err != nil {
			return nil, err
		}
		ids := make([]int64, len(chans))
		for i, c := range chans {
			ids[i] = c.ID
		}
		return ids, nil
	}}
}

// neighbours returns the channels to preload for a session on cur, in the order in which they
// count against the caps: list is the zap list in its order, dir the direction of the last switch
// (LiveTuneNext, LiveTunePrevious, LiveTuneDirect), prev the channel seen before (0: none),
// perDir the neighbours per direction (0 to 2) and limit the cap of the session. The list goes
// round at its ends like the clients; a channel that is not in the list has its neighbours where
// the clients would switch to (the first for next, the last for previous). The first neighbour in
// the direction of the switch comes first (after next: the next one), then the first in the other
// direction, then the second of each; the channel seen before follows when it is not one of them.
// cur itself and duplicates are never in it.
func neighbours(list []int64, cur, prev int64, dir string, perDir, limit int) []int64 {
	perDir = min(perDir, preloadPerDirectionMax)
	if limit <= 0 || perDir <= 0 {
		return nil // 0 per direction: no preload, not even the channel seen before (review of stage 3, L8)
	}
	at := -1
	for i, id := range list {
		if id == cur {
			at = i
			break
		}
	}
	// step k (k ≥ 1) in direction d (+1, -1) from cur.
	n := len(list)
	step := func(d, k int) (int64, bool) {
		if n == 0 {
			return 0, false
		}
		var i int
		switch {
		case at >= 0:
			i = at + d*k
		case d > 0:
			i = k - 1
		default:
			i = n - k
		}
		i = ((i % n) + n) % n
		return list[i], true
	}
	first, second := 1, -1
	if dir == model.LiveTunePrevious {
		first, second = -1, 1
	}
	out := make([]int64, 0, limit)
	seen := map[int64]bool{cur: true}
	add := func(id int64) {
		if len(out) < limit && id != 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for k := 1; k <= perDir; k++ {
		if id, ok := step(first, k); ok {
			add(id)
		}
		if id, ok := step(second, k); ok {
			add(id)
		}
	}
	add(prev)
	return out
}
