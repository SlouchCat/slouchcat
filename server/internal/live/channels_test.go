package live

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// adminChannels reads every page of searchLiveAdminChannels for a filter.
func (e *env) adminChannels(f model.LiveAdminChannelFilter) ([]model.LiveAdminChannel, error) {
	e.t.Helper()
	var out []model.LiveAdminChannel
	for {
		page, err := e.s.SearchAdminChannels(e.t.Context(), model.LiveAdminChannelQuery{Filter: f, Offset: len(out)})
		if err != nil {
			return nil, err
		}
		out = append(out, page.Channels...)
		if len(page.Channels) == 0 || len(out) >= page.Matching {
			return out, nil
		}
	}
}

func fieldCode(err error) string {
	var refused *model.LiveFieldError
	if errors.As(err, &refused) {
		return refused.Field + "/" + refused.Code
	}
	var verr *model.ValidationError
	if !errors.As(err, &verr) || len(verr.Fields) == 0 {
		return ""
	}
	return verr.Fields[0].Field + "/" + verr.Fields[0].Code
}

// TestChannelAdmin: the administration renames, numbers, groups, switches off and keeps warm a
// channel; numbers stay unique; keeping warm is refused beyond the slots minus one and on a login
// with one slot (7.2, 7.3); the viewers' list follows by number with its groups; filters and the
// search find channels; a bulk change leaves unknown ids out.
func TestChannelAdmin(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	ctx := t.Context()
	ch := e.insertChannels(model.LiveSourceList, 2, 3, 1)
	single := e.insertChannels(model.LiveSourceList, 1, 1, 10)
	fav, err := e.s.CreateGroup(ctx, "Favoriten")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.CreateGroup(ctx, "Kinder"); err != nil { // a group without a channel
		t.Fatal(err)
	}
	name, groups, number := "  Mein \u202eSender ", []int64{fav.ID, fav.ID}, 7
	c, err := e.s.UpdateChannel(ctx, ch[2], model.LiveChannelInput{Name: &name, GroupIDs: &groups, Number: &number})
	if err != nil || c.Name != "Mein Sender" || c.SourceName != "Sender 3" || c.OwnName != "Mein Sender" || !slices.Equal(c.GroupIDs, []int64{fav.ID}) || c.Number != 7 {
		t.Fatalf("update: %+v %v", c, err)
	}
	unknown := []int64{fav.ID, 999}
	if _, err := e.s.UpdateChannel(ctx, ch[2], model.LiveChannelInput{GroupIDs: &unknown}); !isNotFound(err) {
		t.Fatalf("unknown group: %v", err)
	}
	taken := 1
	if _, err := e.s.UpdateChannel(ctx, ch[2], model.LiveChannelInput{Number: &taken}); fieldCode(err) != "number/number_taken" {
		t.Fatalf("taken number: %v", err)
	}
	for _, n := range []int{0, numberMax + 1} {
		if _, err := e.s.UpdateChannel(ctx, ch[2], model.LiveChannelInput{Number: &n}); fieldCode(err) != "number/invalid_value" {
			t.Fatalf("number %d: %v", n, err)
		}
	}
	if _, err := e.s.UpdateChannel(ctx, 999, model.LiveChannelInput{Name: &name}); !isNotFound(err) {
		t.Fatalf("unknown: %v", err)
	}
	empty := ""
	if c, err := e.s.UpdateChannel(ctx, ch[2], model.LiveChannelInput{Name: &empty}); err != nil || c.Name != "Sender 3" || c.OwnName != "" {
		t.Fatalf("back to the source's name: %+v %v", c, err)
	}
	on, off := true, false
	if _, err := e.s.UpdateChannel(ctx, ch[0], model.LiveChannelInput{KeepWarm: &on}); err != nil {
		t.Fatalf("keep warm one of two slots: %v", err)
	}
	if _, err := e.s.UpdateChannel(ctx, ch[1], model.LiveChannelInput{KeepWarm: &on}); fieldCode(err) != "keepWarm/keep_warm_exceeds_slots" {
		t.Fatalf("keep warm a second of two slots: %v", err)
	}
	if _, err := e.s.UpdateChannel(ctx, single[0], model.LiveChannelInput{KeepWarm: &on}); fieldCode(err) != "keepWarm/keep_warm_exceeds_slots" {
		t.Fatalf("keep warm on one slot: %v", err)
	}
	if _, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: []int64{ch[1], ch[2]}, KeepWarm: &on}); fieldCode(err) != "keepWarm/keep_warm_exceeds_slots" {
		t.Fatalf("bulk keep warm: %v", err)
	}
	if n, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: []int64{ch[1], 999}, Enabled: &off}); err != nil || n.Updated != 1 {
		t.Fatalf("bulk off: %+v %v", n, err)
	}
	if _, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: []int64{ch[1]}}); fieldCode(err) != "change/required" {
		t.Fatalf("bulk without a change: %v", err)
	}
	shown, err := e.s.ListChannels(ctx, nil, viewerSession(1, 1, 10))
	list := shown.Channels
	if err != nil || len(list) != 3 || list[0].ID != ch[0] || list[1].ID != ch[2] || list[1].Number != 7 || !slices.Equal(list[1].GroupIDs, []int64{fav.ID}) ||
		list[0].GroupIDs == nil || len(list[0].GroupIDs) != 0 || list[2].ID != single[0] || !list[0].Scarce {
		t.Fatalf("viewers' list %+v %v", list, err)
	}
	if want := []model.LiveGroup{{ID: fav.ID, Name: "Favoriten", ChannelIDs: []int64{ch[2]}}}; !reflect.DeepEqual(shown.Groups, want) { // not «Kinder»: no channel
		t.Fatalf("viewers' groups %+v, want %+v", shown.Groups, want)
	}
	for name, c := range map[string]struct {
		f    model.LiveAdminChannelFilter
		want int
	}{
		"all":       {model.LiveAdminChannelFilter{}, 4},
		"on":        {model.LiveAdminChannelFilter{States: []string{model.LiveChannelStateOn, model.LiveChannelStateUnplayable}}, 3},
		"off":       {model.LiveAdminChannelFilter{States: []string{model.LiveChannelStateOff, model.LiveChannelStateHidden, model.LiveChannelStateMissing}}, 1},
		"keepWarm":  {model.LiveAdminChannelFilter{KeepWarm: []bool{true}}, 1},
		"missing":   {model.LiveAdminChannelFilter{States: []string{model.LiveChannelStateMissing}}, 0},
		"no guide":  {model.LiveAdminChannelFilter{Guide: []string{model.LiveWayNone, model.LiveWaySuggested, model.LiveWayLoading}}, 4},
		"suggested": {model.LiveAdminChannelFilter{Guide: []string{model.LiveWaySuggested}}, 0},
	} {
		got, err := e.adminChannels(c.f)
		if err != nil || len(got) != c.want {
			t.Errorf("filter %s: %d channels, want %d (%v)", name, len(got), c.want, err)
		}
	}
	if got, _ := e.adminChannels(model.LiveAdminChannelFilter{Q: "sender 1"}); len(got) != 2 { // Sender 1 and Sender 10
		t.Errorf("search: %d", len(got))
	}
	if got, _ := e.adminChannels(model.LiveAdminChannelFilter{Q: "FAVORIT"}); len(got) != 1 || got[0].ID != ch[2] { // found by its group only
		t.Errorf("search by group: %+v", got)
	}
	if got, _ := e.adminChannels(model.LiveAdminChannelFilter{Q: "kinder"}); len(got) != 0 { // a word of another group
		t.Errorf("search by another group: %+v", got)
	}
	if got, _ := e.adminChannels(model.LiveAdminChannelFilter{SourceIDs: []int64{e.s.channelOf(single[0]).sourceID}}); len(got) != 1 {
		t.Errorf("by source: %d", len(got))
	}

	// The bulk change puts channels into a group and takes them out of one (package 10).
	if n, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: []int64{ch[0], ch[2], 999}, AddGroupID: &fav.ID}); err != nil || n.Updated != 1 {
		t.Fatalf("bulk into a group: %+v %v", n, err)
	}
	if got := e.s.channelOf(ch[0]).groups; !slices.Equal(got, []int64{fav.ID}) {
		t.Fatalf("groups in the catalog after the bulk change: %v", got)
	}
	second, err := e.s.CreateGroup(ctx, "Zweite")
	if err != nil {
		t.Fatal(err)
	}
	if n, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: []int64{ch[0], ch[2]}, AddGroupID: &second.ID}); err != nil || n.Updated != 2 {
		t.Fatalf("bulk into a second group: %+v %v", n, err)
	}
	if n, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: []int64{ch[0], ch[2]}, RemoveGroupID: &fav.ID}); err != nil || n.Updated != 2 {
		t.Fatalf("bulk out of a group: %+v %v", n, err)
	}
	if got, _ := e.adminChannels(model.LiveAdminChannelFilter{Q: "favorit"}); len(got) != 0 {
		t.Errorf("search after leaving the group: %+v", got)
	}
	missing := int64(999)
	if _, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: []int64{ch[0]}, AddGroupID: &missing}); !isNotFound(err) {
		t.Fatalf("bulk into an unknown group: %v", err)
	}
	if _, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: []int64{ch[0]}, RemoveGroupID: &missing}); !isNotFound(err) {
		t.Fatalf("bulk out of an unknown group: %v", err)
	}
}

// TestChannelAdminEncrypted (B.14): a channel whose reception finds the programme encrypted is
// stored as not playable (encrypted) and shown so to viewers.
func TestChannelAdminEncrypted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		ch := e.insertChannels(model.LiveSourceList, 0, 1, 1)
		e.pipe.setFail(errEncrypted)
		if err := e.refused(viewerSession(1, 1, 10), ch[0]); !errors.Is(err, model.ErrLiveNoSignal) {
			t.Fatal(err)
		}
		synctest.Wait()
		list, _ := e.channels(t.Context(), nil, viewerSession(1, 1, 10))
		if len(list) != 1 || list[0].Unplayable != model.LiveUnplayableEncrypted {
			t.Fatalf("list %+v", list)
		}
	})
}

// TestSettings: the defaults, the bounds, the home networks as CIDR; the linger and the limit of
// warm channels apply at once and after a start (B.11).
func TestSettings(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	ctx := t.Context()
	set, err := e.s.Settings(ctx)
	if err != nil || set.LingerSeconds != 60 || set.MaxWarm != 8 || set.MaxConversions != 4 || len(set.HomeNetworks) != 0 {
		t.Fatalf("defaults %+v %v", set, err)
	}
	for _, in := range []model.LiveSettingsInput{
		{LingerSeconds: ptr(301)}, {LingerSeconds: ptr(-1)}, {MaxWarm: ptr(65)}, {MaxConversions: ptr(17)},
		{HomeNetworks: &[]string{"10.0.0.0/8", "kein Netz"}},
	} {
		if _, err := e.s.UpdateSettings(ctx, in); fieldCode(err) == "" {
			t.Errorf("%+v accepted: %v", in, err)
		}
	}
	set, err = e.s.UpdateSettings(ctx, model.LiveSettingsInput{LingerSeconds: ptr(30), MaxWarm: ptr(2), HomeNetworks: &[]string{"192.168.5.7/24", "fd00::/8"}})
	if err != nil || set.LingerSeconds != 30 || set.MaxWarm != 2 || set.MaxConversions != 4 || len(set.HomeNetworks) != 2 || set.HomeNetworks[0] != "192.168.5.0/24" {
		t.Fatalf("update %+v %v", set, err)
	}
	if e.s.linger != 30*time.Second || e.s.maxWarm != 2 {
		t.Fatalf("not applied: %v %d", e.s.linger, e.s.maxWarm)
	}
	again := New(e.db, e.s.keys, discardLog())
	if err := again.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer again.Stop()
	if again.linger != 30*time.Second || again.maxWarm != 2 {
		t.Fatalf("after a start: %v %d", again.linger, again.maxWarm)
	}
}

func ptr[T any](v T) *T { return &v }

// TestChecksInsideTheWrite: a group deleted or a number taken between the request and its write
// answers 404 or number_taken, not a failed write (500).
func TestChecksInsideTheWrite(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	ctx := t.Context()
	ch := e.insertChannels(model.LiveSourceList, 0, 2, 1)
	meanwhile := func(query string, args ...any) {
		f := func() {
			if _, err := e.db.Write.Exec(query, args...); err != nil {
				t.Error(err)
			}
		}
		e.s.txBegin.Store(&f)
	}
	group := func(name string) int64 {
		g, err := e.s.CreateGroup(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		return g.ID
	}

	g := group("Weg 1")
	meanwhile(`DELETE FROM live_groups WHERE id = ?`, g)
	if _, err := e.s.UpdateChannel(ctx, ch[0], model.LiveChannelInput{GroupIDs: &[]int64{g}}); !isNotFound(err) {
		t.Errorf("updateLiveChannel into a group deleted meanwhile: %v", err)
	}
	g = group("Weg 2")
	meanwhile(`DELETE FROM live_groups WHERE id = ?`, g)
	if _, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: ch, AddGroupID: &g}); !isNotFound(err) {
		t.Errorf("updateLiveChannels into a group deleted meanwhile: %v", err)
	}
	meanwhile(`UPDATE live_channels SET number = 700 WHERE id = ?`, ch[1])
	var field *model.LiveFieldError
	if _, err := e.s.UpdateChannel(ctx, ch[0], model.LiveChannelInput{Number: ptr(700)}); !errors.As(err, &field) || field.Code != model.LiveNumberTaken {
		t.Errorf("number taken meanwhile: %v", err)
	}
}

// TestUpdateChannelKeepsOthers: a change writes only its own field: what another request stored right
// before the write stays.
func TestUpdateChannelKeepsOthers(t *testing.T) {
	e := listFixture(t)
	ctx := t.Context()
	row := func() string {
		t.Helper()
		return sqlText(t, e, `SELECT coalesce(own_name, '-') || ' ' || number || ' ' || enabled || ' ' || keep_warm FROM live_channels WHERE id = 1002`)
	}
	dbExec(t, e, `UPDATE live_channels SET enabled = 0 WHERE id = 1002`)
	meanwhileWrite(t, e, `UPDATE live_channels SET enabled = 1, number = 77, keep_warm = 1 WHERE id = 1002`)
	got, err := e.s.UpdateChannel(ctx, 1002, model.LiveChannelInput{Name: ptr("Neu")})
	if err != nil || row() != "Neu 77 1 1" || !got.Enabled {
		t.Fatalf("renamed: %s, %+v %v", row(), got, err)
	}
	meanwhileWrite(t, e, `UPDATE live_channels SET own_name = 'Anders' WHERE id = 1002`)
	if _, err := e.s.UpdateChannel(ctx, 1002, model.LiveChannelInput{Enabled: ptr(false)}); err != nil || row() != "Anders 77 0 1" {
		t.Fatalf("switched off: %s %v", row(), err)
	}
	meanwhileWrite(t, e, `DELETE FROM live_channels WHERE id = 1002`)
	if _, err := e.s.UpdateChannel(ctx, 1002, model.LiveChannelInput{Name: ptr("Weg")}); !isNotFound(err) {
		t.Fatalf("gone right before the write: %v", err)
	}
}
