package live

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// TestOverviewNotPermitted (contract 1.50.0): a source whose channels are mostly targets in the home
// network that are not confirmed is in «Braucht Aufmerksamkeit» with its id and the number, the
// source and the overview count the channels, and the viewers see the channel as not_permitted, not
// as disturbed. Another source that serves the channel changes what the viewers see, not the entry
// of the source. Everything follows the database at the next read.
func TestOverviewNotPermitted(t *testing.T) {
	db := openDB(t)
	exec := func(q string) {
		t.Helper()
		if _, err := db.Write.ExecContext(t.Context(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO live_sources (id, kind, name, url_enc, created_at, updated_at) VALUES (1, 'single', 'Heimnetz', 'v1:x', 0, 0),
		(2, 'single', 'Andere', 'v1:x', 0, 0)`)
	for i := 1; i <= 4; i++ {
		exec(fmt.Sprintf(`INSERT INTO live_channels (id, name, name_norm, sort_key, created_at, updated_at)
			VALUES (%d, 'Testsender %d', 't%d', 't%d', 0, 0)`, i, i, i, i))
		state := "local_not_allowed"
		if i == 4 {
			state = "unknown"
		}
		exec(fmt.Sprintf(`INSERT INTO live_channel_streams (channel_id, source_id, rank, name_in_source, name_key, scheme, url_enc,
			state, state_since, seen_at, created_at, updated_at)
			VALUES (%d, 1, 1, 'n%d', 'n%d', 'http', 'v1:x', '%s', 1, 1, 1, 1)`, i, i, i, state))
	}
	s, _ := offline(t, 4, db)
	keys, err := secrets.Load(t.TempDir(), discardViewerLog())
	if err != nil {
		t.Fatal(err)
	}
	a := NewAdmin(AdminOptions{Catalog: catalog.New(db, keys, catalog.Options{Logger: discardViewerLog()}), Streams: s, DB: db})
	// check compares the attention («source count», "" for none), the count of source 1, the count
	// of the overview and the state of channel 1 for the viewers.
	check := func(step, attention string, source, overview int, state string) {
		t.Helper()
		o, err := a.Overview(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, at := range o.Attention {
			if at.Kind == "source_not_permitted" {
				got += fmt.Sprintf("%d %s %d", at.SourceID, at.SourceName, *at.Count)
			}
		}
		src, err := a.Source(t.Context(), 1)
		if err != nil {
			t.Fatal(err)
		}
		row, err := liveq.New(db.Read).GetLiveVisibleChannel(t.Context(), 1)
		if err != nil {
			t.Fatal(err)
		}
		if c := viewerChannel(liveq.ListLiveVisibleChannelsRow(row)); got != attention || src.NotPermitted != source ||
			o.NotPermitted == nil || *o.NotPermitted != overview || c.State != state {
			t.Errorf("%s: attention %q, source %d, overview %v, channel %s; want %q, %d, %d, %s", step, got, src.NotPermitted,
				o.NotPermitted, c.State, attention, source, overview, state)
		}
	}
	check("after the import", "1 Heimnetz 3", 3, 3, "not_permitted")
	// A permanent channel without a confirmed target is no disturbance in the overview either.
	s.mu.Lock()
	s.rcp.want = map[int64]holdKind{1: holdPermanent}
	s.rcp.outage[1] = &outageMark{since: s.now(), code: CodeNotPermitted}
	s.mu.Unlock()
	if o, err := a.Overview(t.Context()); err != nil || o.Disturbed != 0 ||
		slices.ContainsFunc(o.Attention, func(at model.LiveAttention) bool { return at.Kind == "channel_disturbed" }) {
		t.Errorf("disturbed %d, attention %+v, %v", o.Disturbed, o.Attention, err)
	}
	exec(`INSERT INTO live_channel_streams (channel_id, source_id, rank, name_in_source, name_key, scheme, url_enc,
		state, state_since, seen_at, created_at, updated_at) VALUES (1, 2, 2, 'n1', 'n1', 'http', 'v1:x', 'ok', 1, 1, 1, 1)`)
	check("another source serves channel 1", "1 Heimnetz 3", 3, 2, "ok")
	exec(`UPDATE live_sources SET enabled = 0 WHERE id = 1`)
	check("the source is off", "", 3, 2, "ok")
	exec(`UPDATE live_sources SET enabled = 1 WHERE id = 1`)
	exec(`UPDATE live_channel_streams SET state = 'unknown' WHERE source_id = 1 AND channel_id <= 2`)
	check("the minority is blocked", "", 1, 1, "unknown")
}

// The overview of stage 3 (concept 28, LA-01, AK-L-201 part, AK-L-212 part «Puffer»): the
// receivers are counted, a deferred channel has none; «Vorsorglicher Empfang: n Eingänge ohne
// Zuschauer» counts the receivers held only for preload, «automatisch» or a check; the card of the
// deferred permanent channels with overHalf; «Braucht Aufmerksamkeit» names a channel deferred for
// more than 10 minutes with its cause, a younger one not yet; the memory of the rings is the sum
// of the receivers.
func TestOverviewReception(t *testing.T) {
	db := openDB(t)
	for i := 1; i <= 5; i++ {
		if _, err := db.Write.ExecContext(t.Context(), fmt.Sprintf(`INSERT INTO live_channels (id, name, name_norm, sort_key, created_at,
			updated_at) VALUES (%d, 'Testsender %d', 't%d', 't%d', 0, 0)`, i, i, i, i)); err != nil {
			t.Fatal(err)
		}
	}
	s, _ := offline(t, 5, db)
	keys, err := secrets.Load(t.TempDir(), discardViewerLog())
	if err != nil {
		t.Fatal(err)
	}
	a := NewAdmin(AdminOptions{Catalog: catalog.New(db, keys, catalog.Options{Logger: discardViewerLog()}), Streams: s, DB: db})
	ctx := t.Context()
	if _, err := s.Acquire(ctx, 1, "viewer"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.acquireKind(ctx, 2, holdCheck, "check"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.acquireKind(ctx, 3, holdPermanent, receptionOwner); err != nil {
		t.Fatal(err)
	}
	now := s.now()
	s.mu.Lock()
	s.rcp.want = map[int64]holdKind{3: holdPermanent, 4: holdPermanent, 5: holdScheduled}
	s.rcp.deferred[4] = &Deferral{ChannelID: 4, Reason: ReasonPermanent, Cause: DeferYielded, Since: now.Add(-11 * time.Minute)}
	s.rcp.deferred[5] = &Deferral{ChannelID: 5, Reason: ReasonScheduled, Cause: DeferCapacity, Since: now.Add(-5 * time.Minute)}
	s.mu.Unlock()

	o, err := a.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if o.Ingests != 3 || o.PrecautionIngests == nil || *o.PrecautionIngests != 1 {
		t.Fatalf("ingests %d, precaution %v", o.Ingests, o.PrecautionIngests)
	}
	if o.DeferredPermanent == nil || o.DeferredPermanent.Count != 2 || o.DeferredPermanent.OverHalf {
		t.Fatalf("deferred permanent %+v (3 of 8 receivers wanted durably)", o.DeferredPermanent)
	}
	var deferred []string
	for _, at := range o.Attention {
		if at.Kind == "channel_deferred" {
			deferred = append(deferred, fmt.Sprintf("%d %s %s %d", at.ChannelID, at.ChannelName, at.Code, at.Since.UnixMilli()))
		}
	}
	if want := fmt.Sprintf("4 Testsender %s %d", DeferYielded, now.Add(-11*time.Minute).UnixMilli()); len(deferred) != 1 || deferred[0] != want {
		t.Fatalf("attention channel_deferred %v, want [%s]", deferred, want)
	}
	ingests, err := a.Ingests(ctx, model.LiveIngestQuery{})
	if err != nil {
		t.Fatal(err)
	}
	var rings int64
	for _, in := range ingests {
		rings += in.RingBytes
	}
	if o.RingBytes == nil || *o.RingBytes != rings || rings == 0 {
		t.Fatalf("ring bytes %v, the receivers %d", o.RingBytes, rings)
	}

	s.mu.Lock()
	for id := int64(6); id <= 7; id++ {
		s.rcp.want[id] = holdPermanent // 5 of 8 receivers wanted durably
	}
	s.mu.Unlock()
	if o, err = a.Overview(ctx); err != nil || o.DeferredPermanent == nil || !o.DeferredPermanent.OverHalf {
		t.Fatalf("over half: %+v %v", o.DeferredPermanent, err)
	}
}
