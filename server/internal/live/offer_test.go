package live

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/m3u"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// TestOfferEntries: what the sync does not use of offerEntries today. Numbers from n count up and
// skip numbers in use, past 99999 they are refused; an existing group takes the channels at its end
// by number; a new name takes the group of that name without regard to case, else makes one at the
// end with the source as origin; no target leaves them in no group; switched off stays off, an entry
// with DRM is off anyway.
func TestOfferEntries(t *testing.T) {
	e := newEnv(t, false)
	ctx := t.Context()
	for _, q := range []string{
		`INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at) VALUES (1, 'list', 'Liste', 'enc', 'http://198.51.100.9', 1, 1)`,
		`INSERT INTO live_source_groups (id, source_id, title, created_at) VALUES (1, 1, 'Sport', 1)`,
		`WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < 12)
			INSERT INTO live_source_entries (id, source_id, source_key, source_group_id, name, stream_url_enc, created_at)
			SELECT n, 1, 'k' || n, 1, 'Sender ' || n, 'enc', 1 FROM i`,
		// Numbers 11 and 12 are in use; the group «Bestehend» holds one channel.
		`INSERT INTO live_channels (id, source_id, source_key, name, number, stream_url_enc, created_at) VALUES
			(100, 1, 'x1', 'Alt Eins', 11, 'enc', 1), (101, 1, 'x2', 'Alt Zwei', 12, 'enc', 1)`,
		`INSERT INTO live_groups (id, name, position, created_at) VALUES (7, 'Bestehend', 0, 1)`,
		`INSERT INTO live_channel_groups (channel_id, group_id, position) VALUES (100, 7, 0)`,
	} {
		if _, err := e.db.Write.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	entries := func(ids ...int64) []offerEntry {
		out := make([]offerEntry, 0, len(ids))
		for _, id := range ids {
			out = append(out, offerEntry{EntryID: id, Key: fmt.Sprintf("k%d", id), ListNumber: int(id),
				Channel: liveq.InsertLiveListChannelParams{Name: fmt.Sprintf("Sender %d", id), StreamUrlEnc: "enc"}})
		}
		return out
	}
	offer := func(from int, list []offerEntry, enabled bool, target offerTarget) ([]int64, error) {
		var ids []int64
		err := e.s.tx(ctx, func(q *liveq.Queries) error {
			numbers, err := newOfferNumbers(ctx, q, from, nil)
			if err != nil {
				return err
			}
			ids, err = e.s.offerEntries(ctx, q, 1, list, numbers, enabled, target, 5)
			return err
		})
		return ids, err
	}
	text := func(query string) string {
		t.Helper()
		var s string
		if err := e.db.Read.QueryRowContext(ctx, query).Scan(&s); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return s
	}

	// From 10: 10, then 13 and 14 (11 and 12 are in use), the list number does not count; into
	// the existing group behind its channel.
	if _, err := offer(10, entries(1, 2, 3), true, offerTarget{GroupID: 7}); err != nil {
		t.Fatal(err)
	}
	// A name of an existing group without regard to case: that group; switched off; DRM.
	drm := entries(4)
	drm[0].Unplayable = sql.NullString{String: model.LiveUnplayableDRM, Valid: true}
	if _, err := offer(20, append(entries(5), drm...), false, offerTarget{NewName: "BESTEHEND"}); err != nil {
		t.Fatal(err)
	}
	// A new name: a new group at the end, origin the source.
	if _, err := offer(30, entries(6), true, offerTarget{NewName: "Neu"}); err != nil {
		t.Fatal(err)
	}
	// No target: no group.
	if _, err := offer(40, entries(7), true, offerTarget{}); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]string{
		`SELECT group_concat(entry_id || ':' || number || ':' || enabled || ':' || created_at, ' ') FROM (SELECT * FROM live_channels WHERE entry_id IS NOT NULL ORDER BY entry_id)`: "1:10:1:5 2:13:1:5 3:14:1:5 4:21:0:5 5:20:0:5 6:30:1:5 7:40:1:5",
		`SELECT group_concat(m, ' ') FROM (SELECT coalesce(c.entry_id, 'x') || '.' || cg.position AS m FROM live_channel_groups AS cg
			JOIN live_channels AS c ON c.id = cg.channel_id WHERE cg.group_id = 7 ORDER BY cg.position)`: "x.0 1.1 2.2 3.3 5.4 4.5",
		`SELECT name || ':' || position || ':' || origin_source_id FROM live_groups WHERE id <> 7`:                                                                                     "Neu:1:1",
		`SELECT count(*) FROM live_channel_groups WHERE channel_id = (SELECT id FROM live_channels WHERE entry_id = 6) AND group_id = (SELECT id FROM live_groups WHERE name = 'Neu')`: "1",
		`SELECT count(*) FROM live_channel_groups WHERE channel_id = (SELECT id FROM live_channels WHERE entry_id = 7)`:                                                                "0",
	} {
		if got := text(query); got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}

	// Past 99999 from n: refused, nothing stored.
	_, err := offer(m3u.MaxNumber, entries(8, 9), true, offerTarget{})
	var verr *model.ValidationError
	if !errors.As(err, &verr) || !strings.Contains(verr.Error(), "too_large") {
		t.Fatalf("past the last number: %v, want too_large", err)
	}
	if got := text(`SELECT count(*) FROM live_channels WHERE entry_id IN (8, 9)`); got != "0" {
		t.Errorf("%s channels stored after the refusal, want 0", got)
	}
}
