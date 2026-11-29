package netguard

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// AK-L-232 (SM-03): the never public ranges of concept 28 and the server's own addresses are
// refused with ErrRefused; public addresses pass.
func TestGuardCheck(t *testing.T) {
	g := &Guard{own: []netip.Addr{netip.MustParseAddr("203.0.113.77"), netip.MustParseAddr("2a01:4f8::77")}}
	for addr, refused := range map[string]bool{
		"[64:ff9b:1::c0a8:101]:80":                  true,
		"[2001:0:4136:e378:8000:63bf:3fff:fdd2]:80": true,
		"[::ffff:0:c0a8:101]:80":                    true,
		"[::ffff:192.168.1.1]:80":                   true,
		"192.0.0.8:80":                              true,
		"240.0.0.1:80":                              true,
		"255.255.255.255:80":                        true,
		"169.254.169.254:80":                        true,
		"127.0.0.1:8096":                            true,
		"192.168.1.20:9981":                         true,
		"172.17.0.1:2375":                           true,
		"10.0.0.1:1":                                true,
		"[fd00:ec2::254]:80":                        true,
		// the server's own addresses, also when they are public (network mode "host")
		"203.0.113.77:443":   true,
		"[2a01:4f8::77]:443": true,
		// public
		"203.0.113.5:80":          false,
		"[2a00:1450:4001::1]:443": false,
	} {
		err := g.Check(netip.MustParseAddrPort(addr))
		if got := err != nil; got != refused {
			t.Errorf("Check(%s) = %v, want refused %v", addr, err, refused)
		}
		if err != nil && !errors.Is(err, ErrRefused) {
			t.Errorf("Check(%s) = %v, not ErrRefused", addr, err)
		}
	}
	if err := g.Control("tcp", "not an address", nil); !errors.Is(err, ErrRefused) {
		t.Errorf("Control(unparsable) = %v", err)
	}
}

// NewGuard reads the server's own interface addresses; loopback is among them on every machine.
func TestNewGuardReadsOwnAddresses(t *testing.T) {
	g := NewGuard(Rules{})
	if !slices.ContainsFunc(g.own, netip.Addr.IsLoopback) {
		t.Errorf("own addresses %v lack loopback", g.own)
	}
	for _, a := range g.own {
		if err := g.Check(netip.AddrPortFrom(a, 80)); err == nil && !testTarget(netip.AddrPortFrom(a, 80)) {
			t.Errorf("own address %s passes", a)
		}
	}
}

// AK-L-230 (lint part, security 4.1 point 2, E-28-06): the live packages never use the
// unguarded client (Clients.For, NewClients) or the lookup of LocalHost, and nothing in live or netguard turns certificate checks off.
func TestLiveUsesOnlyTheGuard(t *testing.T) {
	forbidden := map[string]string{
		"LocalHost":  "decides on a lookup of its own",
		"NewClients": "has an unguarded client",
		"Clients":    "has an unguarded client",
	}
	fset := token.NewFileSet()
	check := func(root string, netguardRules bool) {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
				return err
			}
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(f, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.SelectorExpr:
					if id, ok := x.X.(*ast.Ident); ok && netguardRules && id.Name == "netguard" {
						if why, bad := forbidden[x.Sel.Name]; bad {
							t.Errorf("%s: netguard.%s in a live package: %s", fset.Position(x.Pos()), x.Sel.Name, why)
						}
					}
				case *ast.Ident:
					if x.Name == "InsecureSkipVerify" {
						t.Errorf("%s: InsecureSkipVerify: certificate checks are never switched off (E-28-06)", fset.Position(x.Pos()))
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	check("../live", true)
	check(".", false)
}
