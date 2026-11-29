package live

import (
	"database/sql"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

type fixedStats ingest.UDPStats

func (f fixedStats) Stats() ingest.UDPStats { return ingest.UDPStats(f) }

// Contract 1.47.0: the log maps the UDP counters of a receive that ended, the last port and the
// hostname of a fixed target out of the event detail (a port range only above the first port);
// listLiveIngests takes the counters of the receiver running now, else those of the last receive.
func TestEventsUDPCountersAndTargetFields(t *testing.T) {
	db := openDB(t)
	seedLive(t, db)
	s, _ := offline(t, 1, db)
	s.ev.start()
	last := ingest.UDPStats{Datagrams: 900, RTPLost: 9, RTPLate: 2, Flood: 3, Foreign: 4, Invalid: 5, ReceiveBuffer: 425984}
	st := &stream{s: s, channelID: 1, cur: Entry{StreamID: 11, SourceID: 1, Site: "udp://239.255.79.9:5000"}, udp: &last}
	s.mu.Lock()
	s.event(st, "ingest_ended", "stalled", st.udpDetail(nil))
	s.mu.Unlock()
	for _, d := range []string{
		`{"host":"192.168.1.16/28","port":9981,"port_to":9982,"hostname":"box.home.invalid","account_email":"admin@example.invalid"}`,
		`{"host":"192.168.1.20","port":9981,"port_to":9981}`,
	} {
		if err := liveq.New(db.Write).InsertLiveStreamEvent(t.Context(), liveq.InsertLiveStreamEventParams{At: 1, Kind: "net_target_confirmed",
			SourceID: sql.NullInt64{Int64: 1, Valid: true}, Detail: sql.NullString{String: d, Valid: true}}); err != nil {
			t.Fatal(err)
		}
	}
	flush(t, s)

	page, err := s.Events(t.Context(), model.LiveEventQuery{})
	if err != nil || len(page.Items) != 3 {
		t.Fatalf("events %+v %v", page, err)
	}
	var ended, wide, single model.LiveEvent
	for _, e := range page.Items {
		switch e.Host {
		case "192.168.1.16/28":
			wide = e
		case "192.168.1.20":
			single = e
		default:
			ended = e
		}
	}
	want := model.LiveUDPCounters{Datagrams: 900, Lost: 9, Late: 2, Flood: 3, Foreign: 4, Invalid: 5, ReceiveBuffer: 425984}
	if ended.Kind != "ingest_ended" || ended.UDP == nil || *ended.UDP != want || ended.PortTo != 0 || ended.Hostname != "" {
		t.Errorf("ended %+v", ended)
	}
	if wide.Port != 9981 || wide.PortTo != 9982 || wide.Hostname != "box.home.invalid" || wide.UDP != nil {
		t.Errorf("wide target %+v", wide)
	}
	if single.Port != 9981 || single.PortTo != 0 || single.Hostname != "" {
		t.Errorf("single target %+v", single)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if u := st.udpIngest(); u == nil || *u != want {
		t.Errorf("after the receive %+v", u)
	}
	st.udpLive = fixedStats{Datagrams: 10, RTPLost: 1, ReceiveBuffer: 4 << 20}
	if u := st.udpIngest(); u == nil || u.Datagrams != 10 || u.Lost != 1 || u.ReceiveBuffer != 4<<20 {
		t.Errorf("while receiving %+v", u)
	}
	if u := (&stream{}).udpIngest(); u != nil {
		t.Errorf("without UDP %+v", u)
	}
}
