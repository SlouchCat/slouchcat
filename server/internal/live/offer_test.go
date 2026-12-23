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

// TestOfferEntries: new channels go behind the last number, switched on and in no list yet; an entry with
// DRM is off; past 99999 the lowest free numbers follow, and none left is refused.
func TestOfferEntries(t *testing.T) {
	e := newEnv(t, false)
	ctx := t.Context()
	for _, q := range []string{
		`INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at) VALUES (1, 'list', 'Liste', 'enc', 'http://198.51.100.9', 1, 1)`,
		`INSERT INTO live_source_groups (id, source_id, title, created_at) VALUES (1, 1, 'Sport', 1)`,
		`WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < 12)
			INSERT INTO live_source_entries (id, source_id, source_key, source_group_id, name, stream_url_enc, created_at)
			SELECT n, 1, 'k' || n, 1, 'Sender ' || n, 'enc', 1 FROM i`,
		// Numbers 11 and 12 are in use.
		`INSERT INTO live_channels (id, source_id, source_key, name, number, stream_url_enc, created_at) VALUES
			(100, 1, 'x1', 'Alt Eins', 11, 'enc', 1), (101, 1, 'x2', 'Alt Zwei', 12, 'enc', 1)`,
	} {
		if _, err := e.db.Write.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	entries := func(ids ...int64) []offerEntry {
		out := make([]offerEntry, 0, len(ids))
		for _, id := range ids {
			out = append(out, offerEntry{EntryID: id, Key: fmt.Sprintf("k%d", id),
				Channel: liveq.InsertLiveListChannelParams{Name: fmt.Sprintf("Sender %d", id), StreamUrlEnc: "enc"}})
		}
		return out
	}
	offer := func(list []offerEntry) ([]int64, error) {
		var ids []int64
		err := e.s.tx(ctx, func(q *liveq.Queries) error {
			numbers, err := newOfferNumbers(ctx, q)
			if err != nil {
				return err
			}
			ids, err = e.s.offerEntries(ctx, q, 1, list, numbers, 5)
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

	drm := entries(3)
	drm[0].Unplayable = sql.NullString{String: model.LiveUnplayableDRM, Valid: true}
	if ids, err := offer(append(entries(2, 1), drm...)); err != nil || len(ids) != 3 {
		t.Fatalf("offer: %v %v", ids, err)
	}
	const offered = `SELECT group_concat(entry_id || ':' || number || ':' || enabled || ':' || created_at, ' ') FROM
		(SELECT * FROM live_channels WHERE entry_id IS NOT NULL ORDER BY entry_id)`
	if got := text(offered); got != "1:14:1:5 2:13:1:5 3:15:0:5" {
		t.Errorf("channels %s", got)
	}
	if got := text(`SELECT count(*) FROM live_channel_groups`); got != "0" {
		t.Errorf("%s places in lists", got)
	}

	// The last number is in use: the lowest free ones.
	if _, err := e.db.Write.ExecContext(ctx, `UPDATE live_channels SET number = 99999 WHERE id = 100`); err != nil {
		t.Fatal(err)
	}
	if _, err := offer(entries(4, 5)); err != nil {
		t.Fatal(err)
	}
	if got := text(offered); got != "1:14:1:5 2:13:1:5 3:15:0:5 4:1:1:5 5:2:1:5" {
		t.Errorf("channels past the last number %s", got)
	}
	// None left: refused.
	full := &offerNumbers{taken: map[int]bool{}, next: m3u.MaxNumber + 1, low: 1}
	for n := 1; n <= m3u.MaxNumber; n++ {
		full.taken[n] = true
	}
	var verr *model.ValidationError
	if _, err := full.take(); !errors.As(err, &verr) || !strings.Contains(verr.Error(), "too_large") {
		t.Errorf("no number left: %v, want too_large", err)
	}
}
