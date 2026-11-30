package live

import (
	"fmt"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
)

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
