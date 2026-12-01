package catalog

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// receptionLog records what the catalogue tells the live service about the reception.
type receptionLog struct{ got []ReceptionChange }

func (l *receptionLog) take() []ReceptionChange {
	out := l.got
	l.got = nil
	return out
}

func listenReception(h *harness) *receptionLog {
	l := &receptionLog{}
	h.svc.OnReceptionChange(func(c ReceptionChange) { l.got = append(l.got, c) })
	return l
}

// fieldCodes returns field=code of a *model.ValidationError, nil for another error.
func fieldCodes(err error) []string {
	var verr *model.ValidationError
	if !errors.As(err, &verr) {
		return nil
	}
	var out []string
	for _, f := range verr.Fields {
		out = append(out, f.Field+"="+f.Code)
	}
	return out
}

func wantCodes(t *testing.T, what string, err error, want ...string) {
	t.Helper()
	if got := fieldCodes(err); !slices.Equal(got, want) {
		t.Errorf("%s: %v (%v), want %v", what, got, err, want)
	}
}

// withServerZone gives the harness a job queue whose job windows count in loc, the zone of the
// server, as the scheduler stores it in the queue. It pins the zone, so a test does not depend on
// TZ of the machine that runs it.
func withServerZone(loc *time.Location) func(*harness, *Options) {
	return func(h *harness, o *Options) {
		withQueue(h, o)
		jobs.NewScheduler(o.Queue, h.reg, discardLog(), jobs.WithLocation(loc))
	}
}

func evening() []model.LiveScheduleWindow {
	return []model.LiveScheduleWindow{
		{Weekdays: []int{1, 2, 3, 4, 5}, StartMinute: 18 * 60, EndMinute: 1440}, // until midnight
		{Weekdays: []int{6, 7}, StartMinute: 22 * 60, EndMinute: 2 * 60},        // over midnight
	}
}

// TestReceptionScheduleCRUD covers the schedules of LA-09 (07 3.4, W-5): a schedule needs a name
// and at least one window, a window never starts where it ends, the zone is an IANA name checked
// in the service (the server zone without one), and a name of another schedule is taken without
// regard to case. A change of the windows or the zone reaches the reception, a new name does not.
func TestReceptionScheduleCRUD(t *testing.T) {
	// A server zone without an IANA name, as time.Local read from /etc/localtime without TZ:
	// a new schedule without a zone is in UTC.
	h := newHarness(t, withServerZone(time.FixedZone("Local", 3600)))
	rec := listenReception(h)

	_, err := h.svc.CreateSchedule(h.ctx, model.LiveScheduleWrite{})
	wantCodes(t, "empty", err, "name=required", "windows=required")
	_, err = h.svc.CreateSchedule(h.ctx, model.LiveScheduleWrite{Name: ptr("Abends"), Windows: &[]model.LiveScheduleWindow{}})
	wantCodes(t, "no window", err, "windows=required")
	for _, c := range []struct {
		what string
		w    model.LiveScheduleWindow
	}{
		{"start is end", model.LiveScheduleWindow{Weekdays: []int{1}, StartMinute: 600, EndMinute: 600}},
		{"no day", model.LiveScheduleWindow{StartMinute: 600, EndMinute: 660}},
		{"day 8", model.LiveScheduleWindow{Weekdays: []int{8}, StartMinute: 600, EndMinute: 660}},
		{"start 1440", model.LiveScheduleWindow{Weekdays: []int{1}, StartMinute: 1440, EndMinute: 60}},
		{"end 0", model.LiveScheduleWindow{Weekdays: []int{1}, StartMinute: 60, EndMinute: 0}},
	} {
		_, err = h.svc.CreateSchedule(h.ctx, model.LiveScheduleWrite{Name: ptr("Abends"), Windows: &[]model.LiveScheduleWindow{c.w}})
		wantCodes(t, c.what, err, "windows=invalid")
	}
	for _, tz := range []string{"Local", "Europe/Nowhere", "", "../etc/passwd"} {
		_, err = h.svc.CreateSchedule(h.ctx, model.LiveScheduleWrite{Name: ptr("Abends"), TimeZone: ptr(tz), Windows: ptr(evening())})
		wantCodes(t, "zone "+tz, err, "timeZone=invalid")
	}
	if n := h.count(`SELECT count(*) FROM live_reception_schedules`); n != 0 {
		t.Fatalf("%d schedules after refused writes", n)
	}

	ev, err := h.svc.CreateSchedule(h.ctx, model.LiveScheduleWrite{Name: ptr(" Abends "), Windows: ptr(evening())})
	if err != nil {
		t.Fatal(err)
	}
	if ev.Name != "Abends" || ev.TimeZone != "UTC" || ev.Channels != 0 || ev.IsDefault || !slices.EqualFunc(ev.Windows, evening(), sameWindow) {
		t.Errorf("created %+v", ev)
	}
	if h.count(`SELECT weekdays FROM live_reception_windows WHERE schedule_id = ? ORDER BY id LIMIT 1`, ev.ID) != 0b11111 {
		t.Error("weekday bits: Monday is bit 0")
	}
	zurich, err := h.svc.CreateSchedule(h.ctx, model.LiveScheduleWrite{Name: ptr("Morgens"), TimeZone: ptr("Europe/Zurich"),
		Windows: &[]model.LiveScheduleWindow{{Weekdays: []int{7, 1, 1}, StartMinute: 8 * 60, EndMinute: 9 * 60}}})
	if err != nil || zurich.TimeZone != "Europe/Zurich" || !slices.Equal(zurich.Windows[0].Weekdays, []int{1, 7}) {
		t.Fatalf("zurich %+v %v", zurich, err)
	}
	_, err = h.svc.CreateSchedule(h.ctx, model.LiveScheduleWrite{Name: ptr("ABENDS"), Windows: ptr(evening())})
	wantCodes(t, "taken", err, "name=taken")
	_, err = h.svc.UpdateSchedule(h.ctx, zurich.ID, model.LiveScheduleWrite{Name: ptr("abends")})
	wantCodes(t, "rename to taken", err, "name=taken")
	if got := rec.take(); len(got) != 0 {
		t.Errorf("creating told the reception %+v", got)
	}

	all, err := h.svc.Schedules(h.ctx)
	if err != nil || len(all) != 2 || all[0].ID != ev.ID || all[1].ID != zurich.ID || len(all[0].Windows) != 2 {
		t.Fatalf("list %+v %v", all, err)
	}

	// A new name of its own (other case) is allowed and does not touch the reception.
	up, err := h.svc.UpdateSchedule(h.ctx, ev.ID, model.LiveScheduleWrite{Name: ptr("abends")})
	if err != nil || up.Name != "abends" || len(up.Windows) != 2 {
		t.Fatalf("rename %+v %v", up, err)
	}
	if got := rec.take(); len(got) != 0 {
		t.Errorf("rename told %+v", got)
	}
	one := []model.LiveScheduleWindow{{Weekdays: []int{3}, StartMinute: 0, EndMinute: 1440}}
	up, err = h.svc.UpdateSchedule(h.ctx, ev.ID, model.LiveScheduleWrite{Windows: &one, TimeZone: ptr("America/New_York")})
	if err != nil || len(up.Windows) != 1 || up.TimeZone != "America/New_York" || !sameWindow(up.Windows[0], one[0]) {
		t.Fatalf("windows %+v %v", up, err)
	}
	if got := rec.take(); len(got) != 1 || !got[0].All {
		t.Errorf("windows told %+v", got)
	}
	_, err = h.svc.UpdateSchedule(h.ctx, ev.ID, model.LiveScheduleWrite{Windows: &[]model.LiveScheduleWindow{}})
	wantCodes(t, "update without window", err, "windows=required")
	if _, err := h.svc.UpdateSchedule(h.ctx, 999, model.LiveScheduleWrite{Name: ptr("x")}); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown: %v", err)
	}
	if _, err := h.svc.DeleteSchedule(h.ctx, 999); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("delete unknown: %v", err)
	}

	// A server zone with an IANA name (TZ of the container) is the zone of a new schedule.
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	hz := newHarness(t, withServerZone(ny))
	if sc, err := hz.svc.CreateSchedule(hz.ctx, model.LiveScheduleWrite{Name: ptr("Abends"), Windows: ptr(evening())}); err != nil || sc.TimeZone != "America/New_York" {
		t.Errorf("server zone %+v %v", sc, err)
	}
}

func sameWindow(a, b model.LiveScheduleWindow) bool {
	return slices.Equal(a.Weekdays, b.Weekdays) && a.StartMinute == b.StartMinute && a.EndMinute == b.EndMinute
}

// TestReceptionChannelStrategy covers the strategy of LA-06 «Empfang» and the filter of the table:
// scheduled needs a known schedule, every other strategy drops it, default follows «Standard»; the
// change reaches the reception of that channel only.
func TestReceptionChannelStrategy(t *testing.T) {
	h := newHarness(t)
	src := h.createURLSource("L", h.put("/l.m3u", m3u(streamBase, 3, nil)))
	h.runImport(src.ID)
	ids := h.channelIDs(src.ID)
	a, b := ids["s001.invalid"], ids["s002.invalid"]
	ev := must(h.svc.CreateSchedule(h.ctx, model.LiveScheduleWrite{Name: ptr("Abends"), Windows: ptr(evening())}))
	rec := listenReception(h)

	ch := must(h.svc.AdminChannel(h.ctx, a))
	if ch.Strategy != model.LiveStrategyDefault || ch.ScheduleID != 0 {
		t.Errorf("new channel %q %d", ch.Strategy, ch.ScheduleID)
	}
	_, err := h.svc.UpdateChannel(h.ctx, a, model.LiveChannelUpdate{Strategy: ptr(model.LiveStrategyScheduled)})
	wantCodes(t, "scheduled without schedule", err, "scheduleId=required")
	_, err = h.svc.UpdateChannel(h.ctx, a, model.LiveChannelUpdate{Strategy: ptr(model.LiveStrategyScheduled), ScheduleID: ptr(int64(999))})
	wantCodes(t, "unknown schedule", err, "scheduleId=not_found")
	_, err = h.svc.UpdateChannel(h.ctx, a, model.LiveChannelUpdate{Strategy: ptr("sometimes")})
	wantCodes(t, "unknown strategy", err, "strategy=invalid")
	_, err = h.svc.UpdateChannel(h.ctx, a, model.LiveChannelUpdate{ScheduleID: ptr(ev.ID)})
	wantCodes(t, "schedule of a channel on demand", err, "scheduleId=invalid")
	if got := rec.take(); len(got) != 0 {
		t.Errorf("refused writes told %+v", got)
	}

	ch, err = h.svc.UpdateChannel(h.ctx, a, model.LiveChannelUpdate{Strategy: ptr(model.LiveStrategyScheduled), ScheduleID: ptr(ev.ID)})
	if err != nil || ch.Strategy != model.LiveStrategyScheduled || ch.ScheduleID != ev.ID {
		t.Fatalf("scheduled %+v %v", ch, err)
	}
	if got := rec.take(); len(got) != 1 || !slices.Equal(got[0].Channels, []int64{a}) || got[0].All {
		t.Errorf("told %+v", got)
	}
	if _, err := h.svc.UpdateChannel(h.ctx, b, model.LiveChannelUpdate{Strategy: ptr(model.LiveStrategyPermanent), ScheduleID: ptr(ev.ID)}); err != nil {
		t.Fatal(err)
	}
	if n := h.count(`SELECT count(*) FROM live_channels WHERE id = ? AND strategy = 'permanent' AND schedule_id IS NULL`, b); n != 1 {
		t.Error("permanent keeps a schedule")
	}
	if n := h.count(`SELECT count(*) FROM live_channel_locks WHERE channel_id IN (?, ?)`, a, b); n != 0 {
		t.Errorf("the strategy set %d locks", n)
	}
	if s := must(h.svc.Schedule(h.ctx, ev.ID)); s.Channels != 1 {
		t.Errorf("schedule channels %d", s.Channels)
	}
	rec.take()
	// The same value again changes nothing and tells nothing.
	if _, err := h.svc.UpdateChannel(h.ctx, b, model.LiveChannelUpdate{Strategy: ptr(model.LiveStrategyPermanent)}); err != nil {
		t.Fatal(err)
	}
	if got := rec.take(); len(got) != 0 {
		t.Errorf("unchanged told %+v", got)
	}

	for _, c := range []struct {
		filter []string
		want   []int64
	}{
		{[]string{model.LiveStrategyDefault}, []int64{ids["s003.invalid"]}},
		{[]string{model.LiveStrategyCustom}, []int64{a, b}},
		{[]string{model.LiveStrategyScheduled}, []int64{a}},
		{[]string{model.LiveStrategyPermanent, model.LiveStrategyDefault}, []int64{b, ids["s003.invalid"]}},
	} {
		page := must(h.svc.AdminChannels(h.ctx, model.AdminLiveChannelQuery{Strategies: c.filter}))
		var got []int64
		for _, r := range page.Items {
			got = append(got, r.ID)
		}
		slices.Sort(got)
		slices.Sort(c.want)
		if !slices.Equal(got, c.want) {
			t.Errorf("filter %v: %v, want %v", c.filter, got, c.want)
		}
	}
	row := must(h.svc.AdminChannels(h.ctx, model.AdminLiveChannelQuery{Strategies: []string{model.LiveStrategyScheduled}})).Items[0]
	if row.Strategy != model.LiveStrategyScheduled || row.ScheduleID != ev.ID {
		t.Errorf("row %+v", row)
	}

	ch, err = h.svc.UpdateChannel(h.ctx, a, model.LiveChannelUpdate{Strategy: ptr(model.LiveStrategyDefault)})
	if err != nil || ch.Strategy != model.LiveStrategyDefault || ch.ScheduleID != 0 {
		t.Fatalf("back to default %+v %v", ch, err)
	}

	// A tombstone holds no strategy and no schedule.
	if _, err := h.svc.UpdateChannel(h.ctx, a, model.LiveChannelUpdate{Strategy: ptr(model.LiveStrategyScheduled), ScheduleID: ptr(ev.ID)}); err != nil {
		t.Fatal(err)
	}
	h.exec(`UPDATE live_channels SET missing_since = 1 WHERE id = ?`, a)
	if err := h.svc.DeleteChannel(h.ctx, a); err != nil {
		t.Fatal(err)
	}
	if n := h.count(`SELECT count(*) FROM live_channels WHERE id = ? AND strategy IS NULL AND schedule_id IS NULL`, a); n != 1 {
		t.Error("tombstone keeps its strategy")
	}
}

// TestReceptionScheduleDelete covers 07 3.4 and W-6: deleting a schedule sets its channels back to
// «Standard» in the same transaction and names their number; the default schedule answers 409
// default_schedule and nothing changes.
func TestReceptionScheduleDelete(t *testing.T) {
	h := newHarness(t)
	src := h.createURLSource("L", h.put("/l.m3u", m3u(streamBase, 4, nil)))
	h.runImport(src.ID)
	ids := h.channelIDs(src.ID)
	ev := must(h.svc.CreateSchedule(h.ctx, model.LiveScheduleWrite{Name: ptr("Abends"), Windows: ptr(evening())}))
	def := must(h.svc.CreateSchedule(h.ctx, model.LiveScheduleWrite{Name: ptr("Standard"), Windows: ptr(evening())}))
	on := []int64{ids["s001.invalid"], ids["s002.invalid"], ids["s003.invalid"]}
	if _, err := h.svc.BulkUpdateChannels(h.ctx, model.LiveBulkRequest{IDs: on, Action: model.LiveBulkSetStrategy,
		Value: model.LiveStrategyScheduled, ScheduleID: ev.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.UpdateChannel(h.ctx, ids["s004.invalid"], model.LiveChannelUpdate{Strategy: ptr(model.LiveStrategyScheduled),
		ScheduleID: ptr(def.ID)}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.UpdateConfig(h.ctx, model.LiveConfigUpdate{DefaultStrategy: ptr(model.LiveStrategyScheduled), DefaultScheduleID: ptr(def.ID)}); err != nil {
		t.Fatal(err)
	}
	rec := listenReception(h)

	before := h.tableHash()
	var conflict *model.LiveConflictError
	if _, err := h.svc.DeleteSchedule(h.ctx, def.ID); !errors.As(err, &conflict) || conflict.Reason != model.LiveConflictDefaultSchedule {
		t.Fatalf("default: %v", err)
	}
	if h.tableHash() != before || h.count(`SELECT count(*) FROM live_reception_windows WHERE schedule_id = ?`, def.ID) != 2 ||
		h.count(`SELECT count(*) FROM live_channels WHERE schedule_id = ?`, def.ID) != 1 {
		t.Error("the refused delete changed something")
	}
	if got := must(h.svc.Schedule(h.ctx, def.ID)); !got.IsDefault {
		t.Error("isDefault")
	}

	n, err := h.svc.DeleteSchedule(h.ctx, ev.ID)
	if err != nil || n != 3 {
		t.Fatalf("delete %d %v", n, err)
	}
	if c := h.count(`SELECT count(*) FROM live_channels WHERE id IN (?, ?, ?) AND strategy IS NULL AND schedule_id IS NULL`, on[0], on[1], on[2]); c != 3 {
		t.Errorf("%d channels back to the default", c)
	}
	if h.count(`SELECT count(*) FROM live_reception_windows WHERE schedule_id = ?`, ev.ID) != 0 {
		t.Error("the windows stayed")
	}
	if _, err := h.svc.Schedule(h.ctx, ev.ID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("deleted schedule: %v", err)
	}
	got := rec.take()
	if len(got) != 1 || len(got[0].Channels) != 3 {
		t.Errorf("told %+v", got)
	}
	// Without the step of the service the foreign key refuses the delete (07 3.4).
	if _, err := h.db.Write.ExecContext(h.ctx, `DELETE FROM live_reception_schedules WHERE id = ?`, def.ID); err == nil {
		t.Error("a schedule in use was deleted by the database")
	}
}

// TestReceptionBulkStrategy covers set_strategy of the BulkBar (LA-05 «Empfang …», the action left
// out in stage 1b): a strategy for many channels, scheduled with a known schedule only, the changed
// channels exact and told, no lock.
func TestReceptionBulkStrategy(t *testing.T) {
	h := newHarness(t)
	src := h.createURLSource("L", h.put("/l.m3u", m3u(streamBase, 30, nil)))
	h.runImport(src.ID)
	var sel []int64
	for _, id := range h.channelIDs(src.ID) {
		sel = append(sel, id)
	}
	slices.Sort(sel)
	ev := must(h.svc.CreateSchedule(h.ctx, model.LiveScheduleWrite{Name: ptr("Abends"), Windows: ptr(evening())}))
	rec := listenReception(h)

	_, err := h.svc.BulkUpdateChannels(h.ctx, model.LiveBulkRequest{IDs: sel, Action: model.LiveBulkSetStrategy, Value: "always"})
	wantCodes(t, "bad value", err, "value=invalid_value")
	_, err = h.svc.BulkUpdateChannels(h.ctx, model.LiveBulkRequest{IDs: sel, Action: model.LiveBulkSetStrategy, Value: model.LiveStrategyScheduled})
	wantCodes(t, "no schedule", err, "scheduleId=required")
	_, err = h.svc.BulkUpdateChannels(h.ctx, model.LiveBulkRequest{IDs: sel, Action: model.LiveBulkSetStrategy, Value: model.LiveStrategyScheduled, ScheduleID: 999})
	wantCodes(t, "unknown schedule", err, "scheduleId=not_found")
	if n := h.count(`SELECT count(*) FROM live_channels WHERE strategy IS NOT NULL`); n != 0 {
		t.Fatalf("%d channels changed by refused requests", n)
	}

	for _, c := range []struct {
		value string
		sched int64
		ids   []int64
		want  int
	}{
		{model.LiveStrategyPermanent, 0, sel[:20], 20},
		{model.LiveStrategyPermanent, 0, sel[:20], 0},
		{model.LiveStrategyScheduled, ev.ID, sel[10:], 20},
		{model.LiveStrategyScheduled, ev.ID, sel[10:], 0},
		{model.LiveStrategyAutomatic, ev.ID, sel[25:], 5}, // the schedule goes with another strategy
		{model.LiveStrategyDefault, 0, sel[:5], 5},
	} {
		res, err := h.svc.BulkUpdateChannels(h.ctx, model.LiveBulkRequest{IDs: c.ids, Action: model.LiveBulkSetStrategy, Value: c.value, ScheduleID: c.sched})
		if err != nil || res.Changed != c.want || len(res.Errors) != 0 {
			t.Errorf("%s on %d: %+v %v, want %d", c.value, len(c.ids), res, err, c.want)
		}
		got := rec.take()
		if c.want == 0 && len(got) != 0 || c.want > 0 && (len(got) != 1 || len(got[0].Channels) != c.want) {
			t.Errorf("%s told %+v", c.value, got)
		}
	}
	for _, c := range []struct {
		q    string
		want int
	}{
		{`SELECT count(*) FROM live_channels WHERE strategy IS NULL AND schedule_id IS NULL`, 5},
		{`SELECT count(*) FROM live_channels WHERE strategy = 'permanent' AND schedule_id IS NULL`, 5},
		{`SELECT count(*) FROM live_channels WHERE strategy = 'scheduled' AND schedule_id IS NOT NULL`, 15},
		{`SELECT count(*) FROM live_channels WHERE strategy = 'automatic' AND schedule_id IS NULL`, 5},
		{`SELECT count(*) FROM live_channel_locks`, 0},
	} {
		if n := h.count(c.q); n != c.want {
			t.Errorf("%s: %d, want %d", c.q, n, c.want)
		}
	}
	// By filter: every exception back to «Standard».
	res, err := h.svc.BulkUpdateChannels(h.ctx, model.LiveBulkRequest{Filter: &model.AdminLiveChannelQuery{Strategies: []string{model.LiveStrategyCustom}},
		Action: model.LiveBulkSetStrategy, Value: model.LiveStrategyDefault})
	if err != nil || res.Changed != 25 || h.count(`SELECT count(*) FROM live_channels WHERE strategy IS NOT NULL`) != 0 {
		t.Errorf("filter %+v %v", res, err)
	}
}

// TestReceptionConfig covers LiveConfig.reception and .monitoring of stage 3: the defaults of
// the migrations 00096 and 00097 (checks every 24 hours, 6 can still be chosen), the ranges (422), the schedule of the default and the change told for every
// channel.
func TestReceptionConfig(t *testing.T) {
	h := newHarness(t)
	rec := listenReception(h)
	c := must(h.svc.Config(h.ctx))
	if c.DefaultStrategy != model.LiveStrategyOnDemand || c.DefaultScheduleID != 0 || !c.Preload || c.PreloadPerDirection != 1 ||
		c.PreloadMax != 4 || c.AutomaticKeep != 3 || !c.AutomaticFavorites || c.IdleCheckHours != 24 || c.CheckOthers {
		t.Errorf("defaults %+v", c)
	}
	_, err := h.svc.UpdateConfig(h.ctx, model.LiveConfigUpdate{PreloadPerDirection: ptr(3), PreloadMax: ptr(17), AutomaticKeep: ptr(11),
		IdleCheckHours: ptr(12), DefaultStrategy: ptr(model.LiveStrategyDefault)})
	wantCodes(t, "ranges", err, "preloadPerDirection=out_of_range", "preloadMax=out_of_range", "automaticKeep=out_of_range",
		"idleCheckHours=out_of_range", "defaultStrategy=invalid_value")
	_, err = h.svc.UpdateConfig(h.ctx, model.LiveConfigUpdate{DefaultStrategy: ptr(model.LiveStrategyScheduled)})
	wantCodes(t, "scheduled without schedule", err, "defaultScheduleId=required")
	_, err = h.svc.UpdateConfig(h.ctx, model.LiveConfigUpdate{DefaultStrategy: ptr(model.LiveStrategyScheduled), DefaultScheduleID: ptr(int64(7))})
	wantCodes(t, "unknown schedule", err, "defaultScheduleId=not_found")
	if got := rec.take(); len(got) != 0 {
		t.Errorf("refused writes told %+v", got)
	}

	ev := must(h.svc.CreateSchedule(h.ctx, model.LiveScheduleWrite{Name: ptr("Abends"), Windows: ptr(evening())}))
	c, err = h.svc.UpdateConfig(h.ctx, model.LiveConfigUpdate{DefaultStrategy: ptr(model.LiveStrategyScheduled), DefaultScheduleID: ptr(ev.ID),
		Preload: ptr(false), PreloadPerDirection: ptr(0), PreloadMax: ptr(16), AutomaticKeep: ptr(0), AutomaticFavorites: ptr(false),
		IdleCheckHours: ptr(0), CheckOthers: ptr(true)})
	if err != nil || c.DefaultStrategy != model.LiveStrategyScheduled || c.DefaultScheduleID != ev.ID || c.Preload || c.PreloadPerDirection != 0 ||
		c.PreloadMax != 16 || c.AutomaticKeep != 0 || c.AutomaticFavorites || c.IdleCheckHours != 0 || !c.CheckOthers || c.MaxIngests != 8 {
		t.Fatalf("update %+v %v", c, err)
	}
	if h.count(`SELECT count(*) FROM live_config WHERE idle_check_hours IS NULL`) != 1 {
		t.Error("idleCheckHours 0 is NULL")
	}
	if got := rec.take(); len(got) != 1 || !got[0].All {
		t.Errorf("told %+v", got)
	}
	if !must(h.svc.Schedule(h.ctx, ev.ID)).IsDefault {
		t.Error("isDefault")
	}
	if c = must(h.svc.UpdateConfig(h.ctx, model.LiveConfigUpdate{IdleCheckHours: ptr(6)})); c.IdleCheckHours != 6 {
		t.Errorf("6 hours: %+v", c)
	}
	// Another field keeps the schedule of the default; another default drops it.
	if c = must(h.svc.UpdateConfig(h.ctx, model.LiveConfigUpdate{IdleCheckHours: ptr(24)})); c.DefaultScheduleID != ev.ID || c.IdleCheckHours != 24 {
		t.Errorf("kept %+v", c)
	}
	if c = must(h.svc.UpdateConfig(h.ctx, model.LiveConfigUpdate{DefaultStrategy: ptr(model.LiveStrategyPermanent)})); c.DefaultScheduleID != 0 {
		t.Errorf("dropped %+v", c)
	}
	if n, err := h.svc.DeleteSchedule(h.ctx, ev.ID); err != nil || n != 0 {
		t.Errorf("no longer the default: %d %v", n, err)
	}
}

// TestReceptionPreloadSwitch covers «Vorladen für Sender dieser Quelle» (E-28-02 (b), E-28-29 (b)):
// off for a new source, only a switch; changing the switch reaches the reception of every channel,
// and every change or test of the source starts its resting period again (SourceID, 04 5.3). The
// hint single_connection shows only with the switch on.
func TestReceptionPreloadSwitch(t *testing.T) {
	h := newHarness(t)
	u := h.put("/l.m3u", m3u(streamBase, 2, nil))
	src := h.createURLSource("L", u)
	if src.PreloadEnabled || h.count(`SELECT preload_enabled FROM live_sources WHERE id = ?`, src.ID) != 0 {
		t.Fatal("a new source preloads")
	}
	h.svc.SetSourceHints(func(int64) string { return model.LiveSourceHintSingleConnection })
	if got := must(h.svc.Source(h.ctx, src.ID)); got.Hint != "" {
		t.Errorf("hint with the switch off: %q", got.Hint)
	}
	rec := listenReception(h)

	got, err := h.svc.UpdateSource(h.ctx, src.ID, model.LiveSourceWrite{PreloadEnabled: ptr(true)}, nil)
	if err != nil || !got.PreloadEnabled || got.Hint != model.LiveSourceHintSingleConnection {
		t.Fatalf("on %+v %v", got, err)
	}
	if c := rec.take(); len(c) != 1 || c[0].SourceID != src.ID || !c[0].All {
		t.Errorf("switch told %+v", c)
	}
	if _, err := h.svc.UpdateSource(h.ctx, src.ID, model.LiveSourceWrite{Name: ptr("L2")}, nil); err != nil {
		t.Fatal(err)
	}
	if c := rec.take(); len(c) != 1 || c[0].SourceID != src.ID || c[0].All {
		t.Errorf("rename told %+v", c)
	}
	if !must(h.svc.Source(h.ctx, src.ID)).PreloadEnabled {
		t.Error("a rename turned the switch off")
	}
	if _, err := h.svc.TestSource(h.ctx, src.ID, model.LiveSourceWrite{}); err != nil {
		t.Fatal(err)
	}
	if c := rec.take(); len(c) != 1 || c[0].SourceID != src.ID || c[0].All {
		t.Errorf("test told %+v", c)
	}
	created, err := h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("M"), URL: ptr(u), PreloadEnabled: ptr(true)})
	if err != nil || !created.PreloadEnabled {
		t.Errorf("created with the switch on %+v %v", created, err)
	}
}
