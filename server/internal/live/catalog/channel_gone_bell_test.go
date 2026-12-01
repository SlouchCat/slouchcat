package catalog

import (
	"testing"
)

// Eighth amendment to question 37 (1.12.2026, 07 3.11): a deleted channel cancels the appointments on
// it (channel_deleted), and every profile that had one gets one bell entry live_channel_gone per
// channel with the number of its cancelled appointments, written in the transaction of the
// tombstone. Ended and running recordings count nothing.
func TestChannelGoneBell(t *testing.T) {
	h := newHarness(t)
	src := h.createURLSource("A", h.put("/a.m3u", m3u(streamBase, 3, nil)))
	h.runImport(src.ID)
	ids := h.channelIDs(src.ID)
	p, q := h.profile(1), h.profile(2)
	gone := ids["s001.invalid"]
	h.exec(`UPDATE live_channels SET missing_since = 1 WHERE id = ?`, gone)
	h.recording("01KDVC00000000000000000GA1", "single", p, gone, 10_000_000_000_000, "scheduled")
	h.recording("01KDVC00000000000000000GA2", "manual", p, gone, 10_000_000_000_000, "suspended")
	h.recording("01KDVC00000000000000000GA3", "single", q, gone, 10_000_000_000_000, "scheduled")
	h.recording("01KDVC00000000000000000GD1", "single", q, gone, 5_000_000, "completed")
	h.recording("01KDVC00000000000000000GR1", "manual", p, gone, 6_000_000, "recording")
	if err := h.svc.DeleteChannel(h.ctx, gone); err != nil {
		t.Fatal(err)
	}
	for profile, want := range map[int64]int{p: 2, q: 1} {
		var n, count, channel int
		if err := h.db.Read.QueryRow(`SELECT count(*), coalesce(max(json_extract(live_detail, '$.count')), 0),
			coalesce(max(json_extract(live_detail, '$.channelId')), 0) FROM notifications
			WHERE profile_id = ? AND kind = 'live_channel_gone'`, profile).Scan(&n, &count, &channel); err != nil {
			t.Fatal(err)
		}
		if n != 1 || count != want || int64(channel) != gone {
			t.Errorf("profile %d: %d entries with the number %d for channel %d, want one with %d for %d", profile, n, count, channel, want, gone)
		}
	}
}
