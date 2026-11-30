package live

import (
	"context"
	"slices"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestPreloadNeighbours is the choice of AK-L-089: the neighbours in the list, the direction
// first, round at the ends, the channel seen before, at most 2 per direction and the cap.
func TestPreloadNeighbours(t *testing.T) {
	list := []int64{10, 20, 30, 40, 50, 60}
	for _, c := range []struct {
		name          string
		cur, prev     int64
		dir           string
		perDir, limit int
		want          []int64
	}{
		{"factory: one each side, next first", 30, 0, model.LiveTuneDirect, 1, 4, []int64{40, 20}},
		{"after next", 30, 20, model.LiveTuneNext, 1, 4, []int64{40, 20}},
		{"after previous", 30, 40, model.LiveTunePrevious, 1, 4, []int64{20, 40}},
		{"two each side", 30, 0, model.LiveTuneNext, 2, 4, []int64{40, 20, 50, 10}},
		{"two each side, previous", 30, 0, model.LiveTunePrevious, 2, 4, []int64{20, 40, 10, 50}},
		{"the cap cuts the second of the other side", 30, 0, model.LiveTuneNext, 2, 3, []int64{40, 20, 50}},
		{"seen before after the neighbours", 30, 60, model.LiveTuneDirect, 1, 4, []int64{40, 20, 60}},
		{"seen before beyond the cap", 30, 60, model.LiveTuneDirect, 2, 4, []int64{40, 20, 50, 10}},
		{"round at the end", 60, 0, model.LiveTuneNext, 1, 4, []int64{10, 50}},
		{"round at the start", 10, 0, model.LiveTunePrevious, 1, 4, []int64{60, 20}},
		{"more than 2 per direction is 2", 30, 0, model.LiveTuneNext, 5, 16, []int64{40, 20, 50, 10}},
		{"none per direction: only the one seen before", 30, 50, model.LiveTuneNext, 0, 4, []int64{50}},
		{"cap 0: nothing", 30, 50, model.LiveTuneNext, 1, 0, nil},
		{"not in the list: where the client would switch", 99, 0, model.LiveTuneNext, 1, 4, []int64{10, 60}},
	} {
		if got := neighbours(list, c.cur, c.prev, c.dir, c.perDir, c.limit); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	// A short list: each channel once, never the current one.
	if got := neighbours([]int64{1, 2}, 1, 2, model.LiveTuneNext, 2, 4); !slices.Equal(got, []int64{2}) {
		t.Errorf("two channels: %v", got)
	}
	if got := neighbours([]int64{1}, 1, 0, model.LiveTuneNext, 2, 4); len(got) != 0 {
		t.Errorf("one channel: %v", got)
	}
	if got := neighbours(nil, 1, 7, model.LiveTuneNext, 1, 4); !slices.Equal(got, []int64{7}) {
		t.Errorf("no list: %v", got)
	}
}

// zapListerFake records which list was asked for.
type zapListerFake struct {
	asked string
	group []int64
}

func (f *zapListerFake) GuideChannels(_ context.Context, _ model.Session, fav bool, groups []int64) ([]model.LiveChannel, error) {
	f.asked, f.group = "guide", groups
	if fav {
		f.asked = "guide-favorites"
	}
	return []model.LiveChannel{{ID: 3}, {ID: 1}}, nil
}

func (f *zapListerFake) Favorites(context.Context, model.Session) ([]model.LiveChannel, error) {
	f.asked = "favorites"
	return []model.LiveChannel{{ID: 9}, {ID: 4}}, nil
}

// TestPreloadZapList: the zap list a client names is read from the viewer side (rights and
// visibility there): all and an unknown kind by number, a group, the favourites in their order.
func TestPreloadZapList(t *testing.T) {
	for _, c := range []struct {
		z     *model.LiveZapList
		key   string
		asked string
		group []int64
		want  []int64
	}{
		{nil, "all", "guide", nil, []int64{3, 1}},
		{&model.LiveZapList{Kind: model.LiveZapAll}, "all", "guide", nil, []int64{3, 1}},
		{&model.LiveZapList{Kind: "other"}, "all", "guide", nil, []int64{3, 1}},
		{&model.LiveZapList{Kind: model.LiveZapGroup, GroupID: 7}, "group:7", "guide", []int64{7}, []int64{3, 1}},
		{&model.LiveZapList{Kind: model.LiveZapFavorites}, "favorites", "favorites", nil, []int64{9, 4}},
	} {
		f := &zapListerFake{}
		l := newZapList(f, model.Session{}, c.z)
		got, err := l.channels(context.Background())
		if err != nil || l.key != c.key || f.asked != c.asked || !slices.Equal(f.group, c.group) || !slices.Equal(got, c.want) {
			t.Errorf("%+v: key %q asked %q %v, got %v %v", c.z, l.key, f.asked, f.group, got, err)
		}
	}
	if l := newZapList(nil, model.Session{}, nil); l.channels != nil || l.key != "all" {
		t.Errorf("without a viewer side: %+v", l)
	}
}

// TestPreloadKnobs: the factory values of architecture 14.2 and their scaling for the tests.
func TestPreloadKnobs(t *testing.T) {
	k := defaultPreKnobs(1)
	if k.dwell.Seconds() != 2 || k.hold.Minutes() != 3 || k.retry != k.hold {
		t.Fatalf("factory knobs %+v", k)
	}
	if k := defaultPreKnobs(10); k.dwell.Milliseconds() != 200 || k.hold.Seconds() != 18 {
		t.Fatalf("scaled knobs %+v", k)
	}
}
