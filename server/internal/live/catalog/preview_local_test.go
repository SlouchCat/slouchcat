package catalog

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestPreviewLocalSummary (S-12 of the design review of stage 3; 15 3.4, 12 4.5): the preview of an
// import names the same rows per network, port and scheme as LiveSource.localNotAllowed after the
// import, when a source is created and when a stored one is tested, also for multicast. The networks
// are /28 and /124 (contract 1.55.0, before /24 and /64), never smaller, and no row names an
// address. Targets of the source that are confirmed, or confirmed in the request, are not blocked.
// Nothing of it is stored or logged. The groups are invented (MCAST-TEST-NET, 233.252.0.0/24).
func TestPreviewLocalSummary(t *testing.T) {
	n := newNetHarness(t)
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for i := range 40 {
		fmt.Fprintf(&b, "#EXTINF:-1,Gruppe %d\nudp://@233.252.0.%d:5000\n", i, i)
	}
	b.WriteString("#EXTINF:-1,Gruppe 3\nudp://@233.252.0.3:5000\n") // a double: one entry after the import
	b.WriteString("#EXTINF:-1,Geraet\nhttp://10.0.0.7:8080/live.ts\n")
	b.WriteString("#EXTINF:-1,Sechs\nudp://@[ff15::1:7]:5000\n")
	b.WriteString("#EXTINF:-1,Oeffentlich\nhttp://sender.example.invalid/live.ts\n")
	u := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, b.String()) }))
	const all = "[{233.252.0.0/28 5000 udp 16} {233.252.0.16/28 5000 udp 16} {233.252.0.32/28 5000 udp 8} {10.0.0.0/28 8080 http 1} " +
		"{ff15::1:0/124 5000 udp 1}]"

	test := func(what string, id int64, w model.LiveSourceWrite, want string) {
		t.Helper()
		n.advance(1_100_000_000)
		res, err := n.svc.TestSource(n.ctx, id, w)
		if err != nil || res.Result != "playlist" {
			t.Fatalf("%s: %+v %v", what, res, err)
		}
		if got := fmt.Sprint(res.LocalNotAllowed); got != want {
			t.Errorf("%s: %s, want %s", what, got, want)
		}
		if raw, _ := json.Marshal(res.LocalNotAllowed); strings.Contains(string(raw), "10.0.0.7") || strings.Contains(string(raw), "::1:7") {
			t.Errorf("%s: the rows name an address: %s", what, raw)
		}
		for _, r := range res.LocalNotAllowed {
			if p, err := netip.ParsePrefix(r.Network); err != nil || p != p.Masked() || (p.Bits() != 28 && p.Bits() != 124) {
				t.Errorf("%s: row %+v is no network /28 or /124", what, r)
			}
		}
	}
	list := u + "/l.m3u"
	test("a new source", 0, model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("Neu"), URL: &list, AdminID: n.admin}, all)
	if got := n.count(`SELECT count(*) FROM live_channel_streams`) + n.count(`SELECT count(*) FROM live_sources`); got != 0 {
		t.Fatalf("a preview stored %d rows", got)
	}

	src := n.createURLSource("Heim", list)
	n.runImport(src.ID)
	test("a stored source", src.ID, model.LiveSourceWrite{AdminID: n.admin}, all)
	s, err := n.svc.Source(n.ctx, src.ID)
	if err != nil || fmt.Sprint(s.LocalNotAllowed) != all {
		t.Fatalf("the source after the import: %v %v, want %s", s.LocalNotAllowed, err, all)
	}

	// A network of 16 groups: first only in the request of a test, then stored.
	r, err := n.resolveFor(src.ID, model.LiveNetProtoUDP, "233.252.0.16", ptr(28), 5000, nil)
	if err != nil || len(r.Addresses) != 1 {
		t.Fatalf("resolve: %+v %v", r, err)
	}
	const rest = "[{233.252.0.0/28 5000 udp 16} {233.252.0.32/28 5000 udp 8} {10.0.0.0/28 8080 http 1} {ff15::1:0/124 5000 udp 1}]"
	targets := []model.LiveNetTargetWrite{write(r, 0, "16,1")}
	test("with a target of the request", src.ID, model.LiveSourceWrite{LocalTargets: &targets, AdminID: n.admin}, rest)
	test("the request of a test stores no target", src.ID, model.LiveSourceWrite{AdminID: n.admin}, all)
	// A source that is on stores a udp target only with its interface (S-13, contract 1.54.0).
	if _, err := n.svc.UpdateSource(n.ctx, src.ID, model.LiveSourceWrite{LocalTargets: &targets, ListenInterface: ptr("eth-test"),
		AdminID: n.admin}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	test("with the stored target", src.ID, model.LiveSourceWrite{AdminID: n.admin}, rest)

	if log := n.log.String(); strings.Contains(log, "233.252") || strings.Contains(log, "10.0.0.") || strings.Contains(log, "ff15") {
		// The confirmation itself writes its target to the log of the administration (SM-41).
		for line := range strings.Lines(log) {
			if (strings.Contains(line, "233.252") || strings.Contains(line, "10.0.0.") || strings.Contains(line, "ff15")) &&
				!strings.Contains(line, "net target") {
				t.Errorf("the log names a network: %s", line)
			}
		}
	}
	for _, table := range []string{"live_source_imports", "live_source_import_items"} {
		for _, text := range n.rowTexts(table) {
			if strings.Contains(text, "233.252") || strings.Contains(text, "10.0.0.") {
				t.Errorf("%s stores a network: %s", table, text)
			}
		}
	}
	// The files of the previews hold the list for the import, encrypted: no address in plain text.
	err = filepath.WalkDir(n.cache, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.Contains(path, "previews") {
			return err
		}
		raw, err := os.ReadFile(path)
		if err == nil && (strings.Contains(string(raw), "233.252") || strings.Contains(string(raw), "10.0.0.")) {
			t.Errorf("%s holds a network in plain text", filepath.Base(path))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// rowTexts returns every row of a table as text.
func (n *netHarness) rowTexts(table string) (out []string) {
	n.t.Helper()
	rows, err := n.db.Read.QueryContext(n.ctx, `SELECT * FROM `+table)
	if err != nil {
		n.t.Fatal(err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		n.t.Fatal(err)
	}
	for rows.Next() {
		vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			n.t.Fatal(err)
		}
		out = append(out, fmt.Sprint(vals...))
	}
	if err := rows.Err(); err != nil {
		n.t.Fatal(err)
	}
	if len(out) == 0 {
		n.t.Fatalf("%s has no rows to look at", table)
	}
	return out
}
