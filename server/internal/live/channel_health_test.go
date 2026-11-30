package live

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// TestChannelHealthOneRule (15 LA-05, LA-06; 14 3.2): the viewers, the list of the administration,
// its filter, its counts and the detail of a channel follow model.LiveHealthOf. A channel with a
// blocked and a working stream is available, not an outage and not not_permitted, whichever comes
// first; the row counts the blocked streams and names the working source as the active one, and the
// detail shows the state of each stream. Only when every present stream is blocked is the channel
// not_permitted. An entry that went missing counts for nothing.
func TestChannelHealthOneRule(t *testing.T) {
	db := openDB(t)
	exec := func(q string) {
		t.Helper()
		if _, err := db.Write.ExecContext(t.Context(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO live_sources (id, kind, name, file_sha256, created_at, updated_at) VALUES (1, 'm3u_file', 'Q1', hex(zeroblob(32)), 0, 0),
		(2, 'm3u_file', 'Q2', hex(zeroblob(32)), 0, 0)`)
	const blocked = model.LiveStreamBlocked
	cases := []struct {
		streams               string // in rank order, source 1 then 2; «-» before a state: missing
		viewer, admin, active string
		blocked               int
	}{
		{blocked, "not_permitted", "not_permitted", "", 1},
		{blocked + " " + blocked, "not_permitted", "not_permitted", "", 2},
		{blocked + " ok", "ok", "available", "Q2", 1},
		{"ok " + blocked, "ok", "available", "Q1", 1},
		{blocked + " unknown", "unknown", "available", "Q2", 1},
		{blocked + " failing", "disturbed", "disturbed", "Q2", 1},
		{"failing " + blocked, "disturbed", "disturbed", "Q1", 1},
		{"failing ok", "disturbed", "disturbed", "Q1", 0},
		{"drm", "disturbed", "disturbed", "Q1", 0},
		{"ok", "ok", "available", "Q1", 0},
		{"unknown", "unknown", "available", "Q1", 0},
		{"-" + blocked + " ok", "ok", "available", "Q2", 0},
		{"-ok " + blocked, "not_permitted", "not_permitted", "", 1},
	}
	for i, c := range cases {
		id := i + 1
		exec(fmt.Sprintf(`INSERT INTO live_channels (id, name, name_norm, sort_key, number, created_at, updated_at)
			VALUES (%d, 'S%02d', 's%02d', 's%02d', %d, 0, 0)`, id, id, id, id, id))
		for rank, state := range strings.Fields(c.streams) {
			missing := "NULL"
			if s, ok := strings.CutPrefix(state, "-"); ok {
				state, missing = s, "1"
			}
			exec(fmt.Sprintf(`INSERT INTO live_channel_streams (channel_id, source_id, rank, name_in_source, name_key, scheme, url_enc,
				state, state_since, seen_at, missing_since, created_at, updated_at)
				VALUES (%d, %d, %d, 'n', 'n', 'http', 'v1:x', '%s', 5000, 1, %s, 1, 1)`, id, rank+1, rank+1, state, missing))
		}
	}
	// A disabled channel keeps its own status, but its row shows the blocked stream.
	exec(`INSERT INTO live_channels (id, name, name_norm, sort_key, number, enabled, disabled_at, created_at, updated_at)
		VALUES (99, 'Aus', 'aus', 'aus', 99, 0, 9, 0, 0)`)
	exec(`INSERT INTO live_channel_streams (channel_id, source_id, rank, name_in_source, name_key, scheme, url_enc,
		state, state_since, seen_at, created_at, updated_at) VALUES (99, 1, 1, 'n', 'n', 'http', 'v1:x', 'local_not_allowed', 1, 1, 1, 1)`)

	keys, err := secrets.Load(t.TempDir(), discardViewerLog())
	if err != nil {
		t.Fatal(err)
	}
	cat := catalog.New(db, keys, catalog.Options{Logger: discardViewerLog()})
	page, err := cat.AdminChannels(t.Context(), model.AdminLiveChannelQuery{})
	if err != nil {
		t.Fatal(err)
	}
	rows := map[int64]model.AdminLiveChannelRow{}
	for _, r := range page.Items {
		rows[r.ID] = r
	}
	list, err := liveq.New(db.Read).ListLiveVisibleChannels(t.Context(), "[]")
	if err != nil {
		t.Fatal(err)
	}
	viewers := map[int64]string{}
	for _, r := range list {
		viewers[r.ID] = viewerChannel(r).State
	}
	want := map[string][]int64{} // by status of the administration
	for i, c := range cases {
		id := int64(i + 1)
		one, err := liveq.New(db.Read).GetLiveVisibleChannel(t.Context(), liveq.GetLiveVisibleChannelParams{NoAccess: "[]", ID: id})
		if err != nil {
			t.Fatal(err)
		}
		if single := viewerChannel(liveq.ListLiveVisibleChannelsRow(one)).State; viewers[id] != c.viewer || single != c.viewer {
			t.Errorf("%q: viewers %s in the list, %s alone, want %s", c.streams, viewers[id], single, c.viewer)
		}
		r := rows[id]
		if r.Status != c.admin || r.NotPermittedStreams != c.blocked || r.ActiveSourceName != c.active {
			t.Errorf("%q: row %s, %d blocked, active %q; want %s, %d, %q", c.streams, r.Status, r.NotPermittedStreams,
				r.ActiveSourceName, c.admin, c.blocked, c.active)
		}
		d, err := cat.AdminChannel(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		shown := 0
		for _, st := range d.Streams {
			if st.State == blocked && st.MissingSince.IsZero() {
				shown++
			}
		}
		if d.Status != c.admin || d.State != c.viewer || shown != c.blocked || d.DisturbedSince.IsZero() != (c.admin != "disturbed") {
			t.Errorf("%q: detail %s and %s, %d blocked streams, disturbed since %v", c.streams, d.Status, d.State, shown, d.DisturbedSince)
		}
		want[c.admin] = append(want[c.admin], id)
	}
	if r := rows[99]; r.Status != "inactive" || r.NotPermittedStreams != 1 {
		t.Errorf("disabled channel: %+v", r)
	}
	// The filter and the counts: not_permitted is found under its own value only.
	for status, ids := range want {
		p, err := cat.AdminChannels(t.Context(), model.AdminLiveChannelQuery{Statuses: []string{status}})
		if err != nil {
			t.Fatal(err)
		}
		var got []int64
		for _, r := range p.Items {
			got = append(got, r.ID)
		}
		if !slices.Equal(got, ids) || p.ByStatus[status] != len(ids) {
			t.Errorf("filter %s: %v and count %d, want %v", status, got, p.ByStatus[status], ids)
		}
	}
}
