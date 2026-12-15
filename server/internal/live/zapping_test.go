package live

import (
	"fmt"
	"maps"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestZapNeighbours is the selection of the setting for fast zapping for every value, a player
// that came from the previous, the next, another or no channel, in the middle and at both ends of
// the list (no wrap). The candidates are in the order they are held today: the one after first,
// for an app the previous first when it came from the next channel; both keeps that order.
func TestZapNeighbours(t *testing.T) {
	const prev, next, elsewhere = 1, 3, 9 // channel 2 in the middle of 1 to 5
	middle := func(cameFrom int64) []int64 {
		if cameFrom == next {
			return []int64{prev, next}
		}
		return []int64{next, prev}
	}
	type pos struct {
		name     string
		ids      func(cameFrom int64) []int64
		next     int64
		previous int64 // the previous channel, 0 at the start of the list
	}
	first := pos{"first", func(int64) []int64 { return []int64{2} }, 2, 0} // channel 1: only 2 after it
	last := pos{"last", func(int64) []int64 { return []int64{4} }, 0, 4}   // channel 5: only 4 before it
	mid := pos{"middle", middle, next, prev}                               // channel 2
	for _, tc := range []struct {
		p    pos
		z    string
		from string // prev, next, elsewhere, nowhere
		want []int64
	}{
		{mid, zapBoth, "prev", []int64{3, 1}}, {mid, zapBoth, "next", []int64{1, 3}},
		{mid, zapBoth, "elsewhere", []int64{3, 1}}, {mid, zapBoth, "nowhere", []int64{3, 1}},
		{mid, zapOff, "prev", nil}, {mid, zapOff, "next", nil}, {mid, zapOff, "elsewhere", nil}, {mid, zapOff, "nowhere", nil},
		{mid, zapNext, "prev", []int64{3}}, {mid, zapNext, "next", []int64{3}},
		{mid, zapNext, "elsewhere", []int64{3}}, {mid, zapNext, "nowhere", []int64{3}},
		{mid, zapDirection, "prev", []int64{3}}, {mid, zapDirection, "next", []int64{1}},
		{mid, zapDirection, "elsewhere", []int64{3}}, {mid, zapDirection, "nowhere", []int64{3}},

		{first, zapBoth, "next", []int64{2}}, {first, zapBoth, "elsewhere", []int64{2}}, {first, zapBoth, "nowhere", []int64{2}},
		{first, zapOff, "next", nil}, {first, zapOff, "elsewhere", nil}, {first, zapOff, "nowhere", nil},
		{first, zapNext, "next", []int64{2}}, {first, zapNext, "elsewhere", []int64{2}}, {first, zapNext, "nowhere", []int64{2}},
		// Stepped down from 2 to the first channel: nothing lies below it.
		{first, zapDirection, "next", nil}, {first, zapDirection, "elsewhere", []int64{2}}, {first, zapDirection, "nowhere", []int64{2}},

		{last, zapBoth, "prev", []int64{4}}, {last, zapBoth, "elsewhere", []int64{4}}, {last, zapBoth, "nowhere", []int64{4}},
		{last, zapOff, "prev", nil}, {last, zapOff, "elsewhere", nil}, {last, zapOff, "nowhere", nil},
		// The last channel has no next one: next and direction hold nothing there (the list does not wrap).
		{last, zapNext, "prev", nil}, {last, zapNext, "elsewhere", nil}, {last, zapNext, "nowhere", nil},
		{last, zapDirection, "prev", nil}, {last, zapDirection, "elsewhere", nil}, {last, zapDirection, "nowhere", nil},
	} {
		var from int64
		switch tc.from {
		case "prev":
			from = tc.p.previous
		case "next":
			from = tc.p.next
		case "elsewhere":
			from = elsewhere
		}
		got := zapNeighbours(tc.z, tc.p.ids(from), tc.p.next, from)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s %s from %s: %v, want %v", tc.p.name, tc.z, tc.from, got, tc.want)
		}
	}
	if !validZapping(zapBoth) || validZapping("") || validZapping("forward") {
		t.Fatal("validZapping")
	}
}

// TestZappingSetting: both when unset, each value stored and applied, an unknown value refused
// with the error of the other fields, the stored value after a start.
func TestZappingSetting(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	ctx := t.Context()
	if set, err := e.s.Settings(ctx); err != nil || set.Zapping != zapBoth || e.s.zapping != zapBoth {
		t.Fatalf("default %+v %v, applied %q", set, err, e.s.zapping)
	}
	for _, z := range []string{zapOff, zapNext, zapDirection, zapBoth, zapNext} {
		set, err := e.s.UpdateSettings(ctx, model.LiveSettingsInput{Zapping: ptr(z)})
		if err != nil || set.Zapping != z || e.s.zapping != z {
			t.Fatalf("update %s: %+v %v, applied %q", z, set, err, e.s.zapping)
		}
	}
	for _, z := range []string{"", "forward", "Both"} {
		if _, err := e.s.UpdateSettings(ctx, model.LiveSettingsInput{Zapping: ptr(z), MaxWarm: ptr(3)}); fieldCode(err) != "zapping/invalid_value" {
			t.Errorf("%q: %v", z, err)
		}
	}
	if set, _ := e.s.Settings(ctx); set.Zapping != zapNext || set.MaxWarm != maxWarmDefault {
		t.Fatalf("a refused update changed %+v", set)
	}
	again := New(e.db, e.s.keys, discardLog())
	if err := again.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer again.Stop()
	if again.zapping != zapNext {
		t.Fatalf("after a start: %q", again.zapping)
	}
}

// setZapping stores the setting for fast zapping as the administration does.
func (e *env) setZapping(z string) {
	e.t.Helper()
	if _, err := e.s.UpdateSettings(e.t.Context(), model.LiveSettingsInput{Zapping: &z}); err != nil {
		e.t.Fatal(err)
	}
}

// heldSets are the channels whose reception and whose conversion (any variant) a viewer holds as
// a neighbour (reception.hold): what the setting for fast zapping selects. A channel the player
// left may still be warm (it lingers), but nothing holds it.
func (e *env) heldSets() (recs, convs string) {
	var r, c []int64
	e.s.mu.Lock()
	for id, rc := range e.s.recs {
		rc.mu.Lock()
		if rc.holds > 0 {
			r = append(r, id)
		}
		rc.mu.Unlock()
	}
	for k, cv := range e.s.convs {
		cv.rc.mu.Lock()
		if cv.rc.holds > 0 {
			c = append(c, k.ch)
		}
		cv.rc.mu.Unlock()
	}
	e.s.mu.Unlock()
	return sortedIDs(r...), sortedIDs(c...)
}

// at returns the ids of the positions ps.
func at(ch []int64, ps ...int) []int64 {
	out := []int64{}
	for _, p := range ps {
		out = append(out, ch[p])
	}
	return out
}

// TestHLSZapping: a browser on a multicast list holds the receptions and conversions of the
// neighbours the setting selects: direction holds the next channel of the list at the first
// channel watched and after a jump, after a step down the one below, after a step up the one
// above. A change of the setting leaves the holds of a running viewer and applies from its next
// channel.
func TestHLSZapping(t *testing.T) {
	for _, tc := range []struct {
		z     string
		steps []int // positions watched one after the other
		held  []int // positions held as neighbours after the last step
	}{
		{zapBoth, []int{4}, []int{3, 5}},
		{zapOff, []int{4}, nil},
		{zapNext, []int{4}, []int{5}},
		{zapNext, []int{4, 3}, []int{4}},
		{zapDirection, []int{4}, []int{5}},
		{zapDirection, []int{6, 5}, []int{4}},
		{zapDirection, []int{6, 5, 6}, []int{7}},
		{zapDirection, []int{6, 2}, []int{3}}, // a jump: from no neighbour, the next one
		{zapDirection, []int{1, 0}, nil},      // stepped down to the first channel: nothing below it
		{zapNext, []int{8}, nil},              // the last channel has no next one
	} {
		t.Run(fmt.Sprint(tc.z, tc.steps), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				run := &fakeRunner{}
				e := newEnv(t, false, WithCompat(run.start))
				e.seedViewer()
				e.start()
				e.feed()
				ch := e.insertMulticastList(7, slices.Repeat([]string{`["h264","aac"]`}, 9))
				e.s.setWarm(lingerDefault, 7)
				e.setZapping(tc.z)
				viewer := viewerSession(1, 1, 10)
				for _, p := range tc.steps {
					if _, err := e.hlsCall(viewer, ch[p], "tab", "index.m3u8"); err != nil {
						t.Fatal(err)
					}
					settle()
				}
				want := sortedIDs(at(ch, tc.held...)...)
				if recs, convs := e.heldSets(); recs != want || convs != want {
					t.Fatalf("held receptions %s, conversions %s, want %s", recs, convs, want)
				}
				if last := ch[tc.steps[len(tc.steps)-1]]; !e.s.warm(last) {
					t.Fatal("the watched channel is not warm")
				}
			})
		})
	}
	t.Run("change", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			run := &fakeRunner{}
			e := newEnv(t, false, WithCompat(run.start))
			e.seedViewer()
			e.start()
			e.feed()
			ch := e.insertMulticastList(7, slices.Repeat([]string{`["h264","aac"]`}, 9))
			e.s.setWarm(lingerDefault, 7)
			viewer := viewerSession(1, 1, 10)
			if _, err := e.hlsCall(viewer, ch[4], "tab", "index.m3u8"); err != nil {
				t.Fatal(err)
			}
			settle()
			e.setZapping(zapOff)
			settle()
			want := sortedIDs(ch[3], ch[5])
			if recs, convs := e.heldSets(); recs != want || convs != want {
				t.Fatalf("the holds of the running viewer: receptions %s, conversions %s, want %s", recs, convs, want)
			}
			if _, err := e.hlsCall(viewer, ch[5], "tab", "index.m3u8"); err != nil {
				t.Fatal(err)
			}
			settle()
			if recs, convs := e.heldSets(); recs != "[]" || convs != "[]" {
				t.Fatalf("after the next channel: held receptions %s, conversions %s", recs, convs)
			}
		})
	})
}

// TestStreamZapping: an app names its neighbours (prev, next) and the player's previous channel
// decides the direction; phone and TV alike. The phone holds the conversions of the held
// neighbours in the variant it would get there (MPEG-2 encoded anew), the TV none for an MPEG-2
// picture (TestAppPictureNeighbours).
func TestStreamZapping(t *testing.T) {
	for _, dev := range []struct {
		name    string
		session model.Session
		codecs  string
	}{
		{"phone", viewerSession(1, 1, 10), "codecs=h264,aac"},
		{"tv", tvSession(1, 1, 10), "codecs=mpeg2,aac"},
	} {
		for _, tc := range []struct {
			z     string
			steps []int
			held  []int
		}{
			{zapBoth, []int{2}, []int{1, 3}},
			{zapBoth, []int{3, 2}, []int{1, 3}},
			{zapOff, []int{2}, nil},
			{zapNext, []int{2}, []int{3}},
			{zapNext, []int{3, 2}, []int{3}},
			{zapDirection, []int{2}, []int{3}},
			{zapDirection, []int{1, 2}, []int{3}},
			{zapDirection, []int{1, 2, 1}, []int{0}},
			{zapDirection, []int{0}, []int{1}},    // the first channel: its next one
			{zapDirection, []int{4, 2}, []int{3}}, // a jump: from no neighbour, the next one
			{zapDirection, []int{3, 4}, nil},      // stepped up to the last channel: nothing above it
			{zapNext, []int{4}, nil},              // the last channel has no next one
			{zapDirection, []int{4, 3}, []int{2}}, // stepped down from the last channel
		} {
			t.Run(fmt.Sprint(dev.name, tc.z, tc.steps), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					run := &fakeRunner{}
					e := newEnv(t, false, WithCompat(run.start), WithPictureConversion(true))
					e.picture, e.sound = mpeg2Picture, livetest.TypeMP2
					e.start()
					e.feed()
					ch := e.insertChannels(model.LiveSourceMulticast, 0, 5, 1)
					e.setFormats(`["mpeg2","mp2"]`, ch...)
					e.setZapping(tc.z)
					for _, p := range tc.steps {
						q := dev.codecs
						if p > 0 {
							q += fmt.Sprintf("&prev=%d", ch[p-1])
						}
						if p < len(ch)-1 {
							q += fmt.Sprintf("&next=%d", ch[p+1])
						}
						f := e.fetch(dev.session, ch[p], "?", q, playerHeader, "app")
						f.waitData(t)
						settle()
					}
					want, wantConv := sortedIDs(at(ch, tc.held...)...), "[]"
					if dev.name == "phone" {
						wantConv = want
					}
					if recs, convs := e.heldSets(); recs != want || convs != wantConv {
						t.Fatalf("held receptions %s (want %s), conversions %s (want %s)", recs, want, convs, wantConv)
					}
					if dev.name == "phone" {
						e.s.mu.Lock()
						for _, id := range at(ch, tc.held...) {
							if e.s.convs[convKey{id, pictureEncoded}] == nil {
								t.Errorf("channel %d held without its encoded conversion: %s", id, keyList(slices.Collect(maps.Keys(e.s.convs))))
							}
						}
						e.s.mu.Unlock()
					}
				})
			})
		}
	}
}
