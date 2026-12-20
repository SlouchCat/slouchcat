package live

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// What the recordings read of the channels (concept 32 sections 7.3, 7.5 and 9.5): never an
// address, a login or a source URL.

// RecordingChannel names the channel as viewers see it (own name, number, switched on, «Nur im
// Heimnetz» of its source today) and nothing else; an unknown channel is false.
func TestRecordingChannel(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	ids := e.insertChannels(model.LiveSourceList, 0, 3, 1)
	for _, q := range []string{
		`UPDATE live_channels SET own_name = 'Eigener Name', number = 7 WHERE id = ?`,
		`UPDATE live_sources SET only_home = 1 WHERE id = (SELECT source_id FROM live_channels WHERE id = ?)`,
	} {
		if _, err := e.db.Write.Exec(q, ids[0]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.db.Write.Exec(`UPDATE live_channels SET enabled = 0 WHERE id = ?`, ids[1]); err != nil {
		t.Fatal(err)
	}
	if err := e.s.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	c, ok := e.s.RecordingChannel(ids[0])
	if !ok || c != (RecordingChannel{Name: "Eigener Name", Number: 7, Enabled: true, OnlyHome: true}) {
		t.Fatalf("channel %+v, %v", c, ok)
	}
	if c, ok := e.s.RecordingChannel(ids[1]); !ok || c.Enabled {
		t.Fatalf("switched-off channel %+v, %v; want known and not enabled", c, ok)
	}
	if _, ok := e.s.RecordingChannel(999999); ok {
		t.Fatal("an unknown channel is known")
	}
	// The type carries no address: its fields are exactly these four, and none of them holds the
	// stream or source address of the channel.
	typ := reflect.TypeFor[RecordingChannel]()
	var fields []string
	for i := range typ.NumField() {
		fields = append(fields, typ.Field(i).Name)
	}
	if !slices.Equal(fields, []string{"Name", "Number", "Enabled", "OnlyHome"}) {
		t.Fatalf("fields %v", fields)
	}
	for _, id := range ids {
		c, _ := e.s.RecordingChannel(id)
		if strings.Contains(c.Name, "198.51.100.") || strings.Contains(c.Name, "://") {
			t.Fatalf("channel %d names an address: %q", id, c.Name)
		}
	}
}

// HomeOnlyChannels lists the channels whose source is «Nur im Heimnetz» today, in ascending order,
// and follows a change of the source.
func TestHomeOnlyChannels(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	if got := e.s.HomeOnlyChannels(); got == nil || len(got) != 0 {
		t.Fatalf("without channels: %v, want an empty list", got)
	}
	home := e.insertChannels(model.LiveSourceList, 0, 2, 1)
	open := e.insertChannels(model.LiveSourceList, 0, 1, 5)
	if _, err := e.db.Write.Exec(`UPDATE live_sources SET only_home = 1
		WHERE id = (SELECT source_id FROM live_channels WHERE id = ?)`, home[0]); err != nil {
		t.Fatal(err)
	}
	if err := e.s.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := slices.Sorted(slices.Values(home))
	if got := e.s.HomeOnlyChannels(); !slices.Equal(got, want) {
		t.Fatalf("home-only channels %v, want %v", got, want)
	}
	if _, err := e.db.Write.Exec(`UPDATE live_sources SET only_home = 0`); err != nil {
		t.Fatal(err)
	}
	if err := e.s.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := e.s.HomeOnlyChannels(); len(got) != 0 {
		t.Fatalf("after the switch was removed: %v (open channel %d)", got, open[0])
	}
}

// AtHome is the one decision of the TV service about the place of a request.
func TestAtHomeIsTheDecisionOfTheTVService(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	nets := []string{"192.168.0.0/16"}
	if _, err := e.s.UpdateSettings(t.Context(), model.LiveSettingsInput{HomeNetworks: &nets}); err != nil {
		t.Fatal(err)
	}
	for remote, want := range map[string]bool{"192.168.1.20:5000": true, "203.0.113.9:5000": false} {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/live/recordings", nil)
		r.RemoteAddr = remote
		if got := e.s.AtHome(r); got != want || got != e.s.atHome(r) {
			t.Errorf("%s: at home %v, want %v", remote, got, want)
		}
	}
}

// concept 32 section 18, DVR-012 (section 5.4): the service tells the recordings whether it loaded
// its channels, so a channel it does not know before is not taken as gone: not before Start, and
// from Start on.
func TestChannelsLoaded(t *testing.T) {
	e := newEnv(t, false)
	if e.s.ChannelsLoaded() {
		t.Fatal("the channels are loaded before Start")
	}
	e.start()
	if !e.s.ChannelsLoaded() {
		t.Fatal("the channels are not loaded after Start")
	}
}
