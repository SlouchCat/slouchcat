package catalog

import (
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// reimportList has 20 groups in one /24 of MCAST-TEST-NET with one form of address.
func reimportList(scheme string) string {
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&b, "#EXTINF:-1,Channel %02d\n%s://@233.252.0.%d:5000\n", i, scheme, i)
	}
	return b.String()
}

func (n *netHarness) sourceShape(sourceID int64) (channels, streams, blocked int) {
	return n.count(`SELECT count(DISTINCT channel_id) FROM live_channel_streams WHERE source_id = ?`, sourceID),
		n.count(`SELECT count(*) FROM live_channel_streams WHERE source_id = ?`, sourceID),
		n.blocked(sourceID)
}

// TestReimportAfterNetTargetProposal: accepting the proposal and importing the list again changes
// neither the channels nor the streams of the source; no channel is created, none is doubled.
func TestReimportAfterNetTargetProposal(t *testing.T) {
	for _, scheme := range []string{"udp", "rtp"} {
		for _, importBeforeAccept := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/import before accept %v", scheme, importBeforeAccept), func(t *testing.T) {
				n := newNetHarness(t)
				n.gws = append(n.gws, netip.MustParseAddr("10.77.7.20"))
				list := reimportList(scheme)
				u := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, list) }))
				src := n.createURLSource("Reimport", u+"/l.m3u")
				if im := n.runImport(src.ID); im.Outcome != "ok" {
					t.Fatalf("import %+v", im)
				}
				ch, st, bl := n.sourceShape(src.ID)
				if ch != 20 || st != 20 || bl != 20 {
					t.Fatalf("after the first import: %d channels, %d streams, %d blocked, want 20, 20, 20", ch, st, bl)
				}
				allChannels := n.count(`SELECT count(*) FROM live_channels`)
				if importBeforeAccept {
					n.runImport(src.ID)
				}
				p, err := n.svc.Proposal(n.ctx, n.admin, src.ID)
				if err != nil || p.Token == "" {
					t.Fatalf("proposal %+v %v", p, err)
				}
				_, err = n.svc.AcceptProposal(n.ctx, src.ID, model.LiveNetTargetProposalAccept{Token: p.Token, ListenInterface: ptr("eth-test"), AdminID: n.admin}, ptr(0))
				if err != nil {
					t.Fatalf("accept: %v", err)
				}
				if ch, st, bl = n.sourceShape(src.ID); ch != 20 || st != 20 || bl != 0 {
					t.Fatalf("after the acceptance: %d channels, %d streams, %d blocked, want 20, 20, 0", ch, st, bl)
				}
				for round := 1; round <= 2; round++ {
					if im := n.runImport(src.ID); im.Outcome != "ok" && im.Outcome != "unchanged" || im.Counts["new"] != 0 {
						t.Fatalf("import %d after the acceptance: %+v", round, im)
					}
					if ch, st, bl = n.sourceShape(src.ID); ch != 20 || st != 20 || bl != 0 {
						t.Errorf("import %d after the acceptance: %d channels, %d streams, %d blocked, want 20, 20, 0", round, ch, st, bl)
					}
					if c := n.count(`SELECT count(*) FROM live_channels`); c != allChannels {
						t.Errorf("import %d after the acceptance: %d channels in all, want %d", round, c, allChannels)
					}
				}
			})
		}
	}
}
