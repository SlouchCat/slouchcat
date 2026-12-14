package sandboxguard

import (
	"fmt"
	"go/ast"
	"go/types"
	"path/filepath"
	"testing"

	"golang.org/x/tools/go/packages"
)

// injected is a reception added to a package: a client request, a dial and a round trip. A GET is
// a site of kind live below internal/live (concept 31; ADR 0057, addenda) and none elsewhere.
const injected = `package %s

import (
	"context"
	"net"
	"net/http"
)

func injectedReception(ctx context.Context, c *http.Client, rt http.RoundTripper, d *net.Dialer) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://example.org/7.ts", nil)
	if resp, err := c.Do(req); err == nil {
		_ = resp.Body.Close()
	}
	if resp, err := rt.RoundTrip(req); err == nil {
		_ = resp.Body.Close()
	}
	if conn, err := d.DialContext(ctx, "tcp", "example.org:80"); err == nil {
		_ = conn.Close()
	}
	if conn, err := net.Dial("tcp", "example.org:80"); err == nil {
		_ = conn.Close()
	}
}
`

// TestSandboxLiveFinderReportsNewSite is K31-S-09, last sentence: a reception inserted into a live
// TV package without a line in sites.txt is found as a site of kind live, which the list test
// reports as unlisted; the same code outside internal/live is no site, so the new kind reports no
// existing place anew (plan, pitfall 5).
func TestSandboxLiveFinderReportsNewSite(t *testing.T) {
	root, err := moduleRoot()
	if err != nil {
		t.Fatal(err)
	}
	overlay := map[string][]byte{}
	for pkg, name := range map[string]string{"internal/live/source": "source", "internal/netguard": "netguard"} {
		overlay[filepath.Join(root, pkg, "injected_reception.go")] = []byte(fmt.Sprintf(injected, name))
	}
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes |
			packages.NeedTypesInfo,
		Dir:     root,
		Overlay: overlay,
	}
	pkgs, err := packages.Load(cfg, modulePath+"/internal/live/source", modulePath+"/internal/netguard")
	if err != nil {
		t.Fatal(err)
	}
	if n := packages.PrintErrors(pkgs); n > 0 {
		t.Fatalf("%d errors loading the injected packages", n)
	}
	uses, _ := scanPackages(t, pkgs, map[site]bool{})

	listed := map[site]bool{}
	for _, e := range parseSites(t) {
		listed[e.site] = true
	}
	want := site{"live", "internal/live/source", "injectedReception"}
	found := 0
	for _, u := range uses {
		switch {
		case u.site == want:
			found++
		case u.pkg == "internal/netguard":
			t.Errorf("%s at %s: outside internal/live the injected reception is no site", u.site, shortPos(u.pos))
		}
	}
	// One use each: c.Do, rt.RoundTrip, d.DialContext and net.Dial.
	if found != 4 {
		t.Errorf("found %d live uses in the injected reception, want 4", found)
	}
	if listed[want] {
		t.Errorf("sites.txt lists %s, so the list test would not report it", want)
	}
}

// TestSandboxLiveAsInProduction is row 11 of table 8.1 since the decision of 14 December 2026
// (ADR 0057, addendum of that day): live TV runs in sandbox mode as in production. No non-test
// code below internal/live has a sandbox switch (a function WithSandbox) or uses model.ErrSandbox,
// so no live path can refuse or skip for sandbox mode. Its requests are GET (a non-GET would be a
// site of kind http and needs its own line in sites.txt).
func TestSandboxLiveAsInProduction(t *testing.T) {
	checked := 0
	for _, p := range loadModule(t) {
		rel := relPkg(p.PkgPath)
		if !isLive(rel) || excludedPackage(rel) != "" {
			continue
		}
		checked++
		if _, ok := p.Types.Scope().Lookup("WithSandbox").(*types.Func); ok {
			t.Errorf("%s has a function WithSandbox: live TV has no sandbox switch", rel)
		}
		for _, file := range p.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				id, ok := n.(*ast.Ident)
				if !ok {
					return true
				}
				if v, ok := p.TypesInfo.Uses[id].(*types.Var); ok && v.Name() == "ErrSandbox" && v.Pkg() != nil &&
					relPkg(v.Pkg().Path()) == "internal/model" {
					t.Errorf("%s at %s uses model.ErrSandbox: live TV refuses nothing for sandbox mode",
						rel, shortPos(p.Fset.Position(id.Pos())))
				}
				return true
			})
		}
	}
	if checked == 0 {
		t.Fatal("no package below internal/live")
	}
}
