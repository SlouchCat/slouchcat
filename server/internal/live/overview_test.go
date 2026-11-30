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
// as disturbed. A channel that another source serves does not count; exactly half is enough, of the
// visible channels with a present entry of the source. Everything follows the database at the next
// read.
func TestOverviewNotPermitted(t *testing.T) {
	db := openDB(t)
	exec := func(q string) {
		t.Helper()
		if _, err := db.Write.ExecContext(t.Context(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO live_sources (id, kind, name, file_sha256, created_at, updated_at) VALUES (1, 'm3u_file', 'Heimnetz', hex(zeroblob(32)), 0, 0),
		(2, 'm3u_file', 'Andere', hex(zeroblob(32)), 0, 0)`)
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
		row, err := liveq.New(db.Read).GetLiveVisibleChannel(t.Context(), liveq.GetLiveVisibleChannelParams{NoAccess: "[]", ID: 1})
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
	check("another source serves channel 1, exactly half of the 4 channels", "1 Heimnetz 2", 2, 2, "ok")
	exec(`UPDATE live_sources SET enabled = 0 WHERE id = 1`)
	check("the source is off, its entries count for nothing", "", 0, 0, "ok")
	exec(`UPDATE live_sources SET enabled = 1 WHERE id = 1`)
	exec(`UPDATE live_channels SET enabled = 0, disabled_at = 1 WHERE id = 2`)
	check("a disabled channel counts in neither number: 1 of 3", "", 1, 1, "ok")
	exec(`UPDATE live_channels SET enabled = 0, disabled_at = 1 WHERE id = 4`)
	check("exactly half again: 1 of 2", "1 Heimnetz 1", 1, 1, "ok")
	exec(`UPDATE live_channel_streams SET missing_since = 1 WHERE source_id = 1 AND channel_id = 1`)
	check("channel 1 is only of the other source now: 1 of 1", "1 Heimnetz 1", 1, 1, "ok")
	exec(`UPDATE live_channel_streams SET state = 'unknown' WHERE source_id = 1`)
	check("nothing is blocked", "", 0, 0, "ok")
}

// TestNotPermittedCountsOneRule (contract 1.50.0): every count of not_permitted is what the viewers
// see. A channel blocked at two sources counts at both and once in the overview; a channel with a
// working stream of another source, a disabled, a missing and a deleted one count nowhere.
func TestNotPermittedCountsOneRule(t *testing.T) {
	db := openDB(t)
	exec := func(q string) {
		t.Helper()
		if _, err := db.Write.ExecContext(t.Context(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO live_sources (id, kind, name, file_sha256, created_at, updated_at) VALUES (1, 'm3u_file', 'Q1', hex(zeroblob(32)), 0, 0),
		(2, 'm3u_file', 'Q2', hex(zeroblob(32)), 0, 0)`)
	exec(`INSERT INTO live_channels (id, name, name_norm, sort_key, enabled, disabled_at, missing_since, deleted_at, created_at, updated_at) VALUES
		(1, 'nur Q1', 'a', 'a', 1, NULL, NULL, NULL, 0, 0), (2, 'beide', 'b', 'b', 1, NULL, NULL, NULL, 0, 0),
		(3, 'Q2 läuft', 'c', 'c', 1, NULL, NULL, NULL, 0, 0), (4, 'aus', 'd', 'd', 0, 1, NULL, NULL, 0, 0),
		(5, 'fehlt', 'e', 'e', 1, NULL, 1, NULL, 0, 0), (6, 'gelöscht', 'f', 'f', 0, 1, NULL, 1, 0, 0)`)
	for _, st := range []struct {
		channel, source int
		state           string
	}{{1, 1, "local_not_allowed"}, {2, 1, "local_not_allowed"}, {2, 2, "local_not_allowed"}, {3, 1, "local_not_allowed"},
		{3, 2, "ok"}, {4, 1, "local_not_allowed"}, {5, 1, "local_not_allowed"}, {6, 1, "local_not_allowed"}} {
		exec(fmt.Sprintf(`INSERT INTO live_channel_streams (channel_id, source_id, rank, name_in_source, name_key, scheme, url_enc,
			state, state_since, seen_at, created_at, updated_at)
			VALUES (%d, %d, %d, 'n', 'n', 'http', 'v1:x', '%s', 1, 1, 1, 1)`, st.channel, st.source, st.source, st.state))
	}
	s, _ := offline(t, 5, db)
	keys, err := secrets.Load(t.TempDir(), discardViewerLog())
	if err != nil {
		t.Fatal(err)
	}
	a := NewAdmin(AdminOptions{Catalog: catalog.New(db, keys, catalog.Options{Logger: discardViewerLog()}), Streams: s, DB: db})
	o, err := a.Overview(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	list, err := liveq.New(db.Read).ListLiveVisibleChannels(t.Context(), "[]")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, r := range list {
		if viewerChannel(r).State == model.LiveHealthNotPermitted {
			seen++
		}
	}
	if o.NotPermitted == nil || *o.NotPermitted != seen || seen != 2 {
		t.Fatalf("overview %v, the viewers see %d, want 2 for both", o.NotPermitted, seen)
	}
	for id, want := range map[int64][2]int{1: {2, 3}, 2: {1, 2}} { // not permitted, offered
		src, err := a.Source(t.Context(), id)
		if err != nil || src.NotPermitted != want[0] || src.Offered != want[1] {
			t.Errorf("source %d: %d of %d, want %d of %d, %v", id, src.NotPermitted, src.Offered, want[0], want[1], err)
		}
	}
	counts := map[int64]int{}
	for _, at := range o.Attention {
		if at.Kind == "source_not_permitted" {
			counts[at.SourceID] = *at.Count
		}
	}
	if len(counts) != 2 || counts[1] != 2 || counts[2] != 1 { // 2 of 3, and exactly half: 1 of 2
		t.Errorf("attention %v, want 2 for source 1 and 1 for source 2", counts)
	}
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

// TestSourceNotPermittedNeverCut (S-11 of the design review of stage 3): whether a source needs
// «Ziele im Heimnetz» is decided in one place, for LiveSource.notPermittedAttention and for the
// attention list. The list is cut to its newest entries, but never loses a source that needs them,
// however old its last import is: 51 newer entries and three such sources. The decision changes
// right after a confirmation and right after a revocation.
func TestSourceNotPermittedNeverCut(t *testing.T) {
	db := openDB(t)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Write.ExecContext(t.Context(), q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	const affected, newer = 3, 51
	for id := 1; id <= affected+newer; id++ {
		state, at := "ok", 1000+id
		if id > affected {
			state, at = "failed", 1_000_000+id
		}
		exec(`INSERT INTO live_sources (id, kind, name, file_sha256, import_state, last_import_at, created_at, updated_at)
			VALUES (?, 'm3u_file', ?, hex(zeroblob(32)), ?, ?, 0, 0)`, id, fmt.Sprintf("Q%02d", id), state, at)
	}
	for id := 1; id <= 2*affected; id++ { // two channels per affected source, both blocked
		exec(`INSERT INTO live_channels (id, name, name_norm, sort_key, created_at, updated_at) VALUES (?, 'S', ?, 's', 0, 0)`, id, fmt.Sprint(id))
		exec(`INSERT INTO live_channel_streams (channel_id, source_id, rank, name_in_source, name_key, scheme, url_enc,
			state, state_since, seen_at, created_at, updated_at) VALUES (?, ?, 1, 'n', 'n', 'http', 'v1:x', 'local_not_allowed', 1, 1, 1, 1)`,
			id, 1+(id-1)/2)
	}
	s, _ := offline(t, 1, db)
	keys, err := secrets.Load(t.TempDir(), discardViewerLog())
	if err != nil {
		t.Fatal(err)
	}
	a := NewAdmin(AdminOptions{Catalog: catalog.New(db, keys, catalog.Options{Logger: discardViewerLog()}), Streams: s, DB: db})
	check := func(step string, want ...int64) {
		t.Helper()
		o, err := a.Overview(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var listed []int64
		others := 0
		for i, at := range o.Attention {
			if i > 0 && at.Since.After(o.Attention[i-1].Since) {
				t.Errorf("%s: entry %d is newer than the one before", step, i)
			}
			if at.Kind == "source_not_permitted" {
				listed = append(listed, at.SourceID)
				continue
			}
			others++
			if newest := int64(affected + newer - others + 1); at.SourceID != newest {
				t.Errorf("%s: other entry %d is source %d, want the newest, %d", step, others, at.SourceID, newest)
			}
		}
		slices.Sort(listed)
		if !slices.Equal(listed, want) || len(o.Attention) != maxAttention {
			t.Errorf("%s: sources %v in %d entries, want %v in %d", step, listed, len(o.Attention), want, maxAttention)
		}
		list, err := a.Sources(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, src := range list {
			if got := src.NotPermittedAttention(); got != slices.Contains(want, src.ID) {
				t.Errorf("%s: source %d says %v", step, src.ID, got)
			}
		}
	}
	check("after the import", 1, 2, 3)
	exec(`UPDATE live_channel_streams SET state = 'unknown' WHERE source_id = 2`)
	check("right after the confirmation of source 2", 1, 3)
	exec(`UPDATE live_channel_streams SET state = 'local_not_allowed' WHERE source_id = 2 AND channel_id = 3`)
	check("after a revocation that blocks exactly half of source 2", 1, 2, 3)
	exec(`UPDATE live_sources SET enabled = 0 WHERE id = 1`)
	check("source 1 is off", 2, 3)
}
