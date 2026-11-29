package main

import (
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/config"
)

// S2 of the review of stage H: the household's IPv6 prefixes are local in network mode «host»
// and «own» alike; only the bridge network leaves them out.
func TestLiveHostNetwork(t *testing.T) {
	for mode, want := range map[string]bool{config.LiveNetworkHost: true, config.LiveNetworkOwn: true, "": false} {
		if got := liveHostNetwork(mode); got != want {
			t.Errorf("mode %q: %v, want %v", mode, got, want)
		}
	}
}
