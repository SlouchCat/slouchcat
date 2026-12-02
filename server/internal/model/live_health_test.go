package model

import "testing"

// The rules of contract 1.54.0 (seventh addendum to question 37, points 7 and 8): source_off only
// when every present entry belongs to a source that is off, «Schnittstelle fehlt» only for a
// confirmed udp target without a listening interface.
func TestLiveSourcesOffAndInterfaceMissing(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		present, on int
		want        bool
	}{{0, 0, false}, {1, 0, true}, {2, 0, true}, {2, 1, false}, {1, 1, false}} {
		if got := LiveSourcesOff(c.present, c.on); got != c.want {
			t.Errorf("LiveSourcesOff(%d, %d) = %v, want %v", c.present, c.on, got, c.want)
		}
	}
	udp := LiveNetTarget{Protocol: LiveNetProtoUDP}
	tcp := LiveNetTarget{Protocol: LiveNetProtoTCP}
	for _, c := range []struct {
		name string
		src  LiveSource
		want bool
	}{
		{"no targets", LiveSource{}, false},
		{"tcp only", LiveSource{LocalTargets: []LiveNetTarget{tcp}}, false},
		{"udp without interface", LiveSource{LocalTargets: []LiveNetTarget{tcp, udp}}, true},
		{"udp with interface", LiveSource{LocalTargets: []LiveNetTarget{udp}, ListenInterface: "eth0"}, false},
		{"waiting entries only", LiveSource{LocalNotAllowed: []LiveLocalNotAllowed{{Network: "233.252.0.0/24", Port: 5000, Scheme: "udp"}}}, false},
	} {
		if got := c.src.InterfaceMissing(); got != c.want {
			t.Errorf("%s: InterfaceMissing %v, want %v", c.name, got, c.want)
		}
	}
}
