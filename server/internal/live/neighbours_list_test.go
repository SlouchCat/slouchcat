package live

import (
	"database/sql"
	"fmt"
	"testing"
	"testing/synctest"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// insertMulticastList adds what a multicast installation looks like in production: a source of the
// kind list (the M3U of the operator, read from an address) whose entries are each their own
// multicast group, with explicit slots, and a programme source without channels. formats are the
// learned formats of the channels by position ("" = none learned yet).
func (e *env) insertMulticastList(slots int, formats []string) []int64 {
	e.t.Helper()
	ctx := e.t.Context()
	q := liveq.New(e.db.Write)
	add := func(kind, address string, slots int) int64 {
		enc, err := e.s.keys.Encrypt(address)
		if err != nil {
			e.t.Fatal(err)
		}
		src, err := q.InsertLiveSourceFull(ctx, liveq.InsertLiveSourceFullParams{Kind: kind, Name: kind, Origin: originOf(address),
			AddressEnc: sql.NullString{String: enc, Valid: true}, Slots: sql.NullInt64{Int64: int64(slots), Valid: slots > 0},
			Now: 1})
		if err != nil {
			e.t.Fatal(err)
		}
		return src.ID
	}
	add(model.LiveSourceGuide, "http://198.51.100.9/epg.xml", 0)
	srcID := add(model.LiveSourceList, "http://198.51.100.8/multicast.m3u", slots)
	var ids []int64
	for i, f := range formats {
		cu, err := e.s.keys.Encrypt(fmt.Sprintf("udp://@239.3.0.%d:1234", i+1))
		if err != nil {
			e.t.Fatal(err)
		}
		key := fmt.Sprintf("m%d", i)
		if _, err := q.InsertLiveListChannel(ctx, liveq.InsertLiveListChannelParams{SourceID: srcID, SourceKey: key,
			Name: fmt.Sprintf("Sender %d", i+1), Number: sql.NullInt64{Int64: int64(i + 1), Valid: true},
			StreamUrlEnc: cu, Enabled: 1, Now: 1}); err != nil {
			e.t.Fatal(err)
		}
		var id int64
		if err := e.db.Read.QueryRow(`SELECT id FROM live_channels WHERE source_id = ? AND source_key = ?`, srcID, key).Scan(&id); err != nil {
			e.t.Fatal(err)
		}
		if f != "" {
			if _, err := e.db.Write.Exec(`UPDATE live_channels SET formats = ? WHERE id = ?`, f, id); err != nil {
				e.t.Fatal(err)
			}
		}
		ids = append(ids, id)
	}
	if err := e.s.reload(ctx); err != nil {
		e.t.Fatal(err)
	}
	return ids
}

// TestHLSNeighboursMulticastList (K31-F-24, 7.2 point 4, 5.5 «Nachbarn») in the shape of the
// installation that found it: a multicast source is an M3U list whose entries are multicast
// groups (a source of the kind multicast has a single channel and so no neighbours). A browser
// on channel 5 keeps 4 and 6 warm with their conversions; stepping to 6 then needs no new
// reception and no new conversion process for 6. Channel 7 has an MPEG-2 picture: its reception
// is held, no conversion starts for it on a server without the encoding variant (with it,
// TestHLSPictureNeighbours). All of it right after a start: the multicast channels of
// the list are a multicast login without the hold of a provider login (5.6).
func TestHLSNeighboursMulticastList(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &fakeRunner{}
		e := newEnv(t, false, WithCompat(run.start))
		e.seedViewer() // the recheck finds the login session and its rights
		e.start()
		e.feed()
		h264, mpeg2 := `["h264","aac"]`, `["mpeg2","mp2","ac3"]`
		ch := e.insertMulticastList(7, []string{h264, h264, h264, h264, h264, h264, mpeg2, mpeg2, mpeg2, h264, h264, "", ""})
		e.s.setWarm(lingerDefault, 7)
		viewer := viewerSession(1, 1, 10)
		if _, err := e.hlsCall(viewer, ch[4], "tab", "index.m3u8"); err != nil {
			t.Fatal(err)
		}
		settle()
		if got := e.warmSet(ch...); got != sortedIDs(ch[3], ch[4], ch[5]) {
			t.Fatalf("warm %s, want channels 4, 5 and 6", got)
		}
		if got := e.convSet(); got != sortedIDs(ch[3], ch[4], ch[5]) {
			t.Fatalf("conversions %s, want those of channels 4, 5 and 6", got)
		}
		e.s.mu.Lock()
		rc, cv := e.s.recs[ch[5]], e.s.convs[convKey{ch[5], pictureCopied}]
		e.s.mu.Unlock()
		starts := run.starts()
		// Only channel 7 connects from here on, and it sends what its formats say: what a reception
		// sees wins over the learned formats, so an H.264 picture would get a conversion.
		e.picture = mpeg2Picture
		if _, err := e.hlsCall(viewer, ch[5], "tab", "index.m3u8"); err != nil {
			t.Fatal(err)
		}
		settle()
		e.s.mu.Lock()
		sameRC, sameCV := e.s.recs[ch[5]] == rc, e.s.convs[convKey{ch[5], pictureCopied}] == cv
		e.s.mu.Unlock()
		if !sameRC || !sameCV || run.starts() != starts {
			t.Fatalf("step to the neighbour: same reception %v, same conversion %v, %d new processes", sameRC, sameCV, run.starts()-starts)
		}
		if got := e.warmSet(ch[6]); got != sortedIDs(ch[6]) {
			t.Fatalf("channel 7 not held after the step to 6: warm %s", got)
		}
		if got := e.convSet(); got != sortedIDs(ch[3], ch[4], ch[5]) {
			t.Fatalf("conversions %s, want 4 and 5 lingering and 6 watched, none for the MPEG-2 channel 7", got)
		}
	})
}
