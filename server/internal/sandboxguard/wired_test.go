package sandboxguard

import (
	"go/ast"
	"go/types"
	"maps"
	"slices"
	"testing"
)

// TestSandboxSwitchIsWired keeps the wiring of sandbox mode (concept 29 section 8.4, ADR 0057):
// every function named WithSandbox in the module is called at least once in non-test code; in
// cmd/slouchcat a call passes the configuration's field Sandbox (cfg.Sandbox), elsewhere the
// caller's own field sandbox (s.sandbox, the receiver's); no call passes a constant or anything
// else. Removing one wiring line, in main or where a service builds its clients, fails here.
func TestSandboxSwitchIsWired(t *testing.T) {
	pkgs := loadModule(t)
	calls := map[*types.Func]int{}
	for _, p := range pkgs {
		if excludedPackage(relPkg(p.PkgPath)) != "" {
			continue
		}
		if fn, ok := p.Types.Scope().Lookup("WithSandbox").(*types.Func); ok {
			calls[fn] += 0
		}
	}
	if len(calls) == 0 {
		t.Fatal("no function WithSandbox in the module")
	}
	for _, p := range pkgs {
		rel := relPkg(p.PkgPath)
		if excludedPackage(rel) != "" {
			continue
		}
		info := p.TypesInfo
		for _, file := range p.Syntax {
			for _, decl := range file.Decls {
				var recv types.Object
				if fd, ok := decl.(*ast.FuncDecl); ok && fd.Recv != nil && len(fd.Recv.List) == 1 && len(fd.Recv.List[0].Names) == 1 {
					recv = info.Defs[fd.Recv.List[0].Names[0]]
				}
				ast.Inspect(decl, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					var id *ast.Ident
					switch x := ast.Unparen(call.Fun).(type) {
					case *ast.SelectorExpr:
						id = x.Sel
					case *ast.Ident:
						id = x
					}
					fn, ok := info.Uses[id].(*types.Func)
					if id == nil || !ok {
						return true
					}
					if _, known := calls[fn.Origin()]; !known {
						return true
					}
					calls[fn.Origin()]++
					pos := shortPos(p.Fset.Position(call.Pos()))
					callee := relPkg(fn.Pkg().Path()) + ".WithSandbox"
					if len(call.Args) != 1 {
						t.Errorf("%s: %s takes one argument", pos, callee)
						return true
					}
					arg := ast.Unparen(call.Args[0])
					if tv := info.Types[arg]; tv.Value != nil {
						t.Errorf("%s: %s gets the constant %s; pass the switch of the configuration", pos, callee, tv.Value)
						return true
					}
					sel, _ := arg.(*ast.SelectorExpr)
					if rel == "cmd/slouchcat" {
						if sel == nil || sel.Sel.Name != "Sandbox" || !isConfig(info.TypeOf(sel.X)) {
							t.Errorf("%s: %s gets %s; in cmd/slouchcat it must get the configuration's field Sandbox (cfg.Sandbox)",
								pos, callee, types.ExprString(arg))
						}
						return true
					}
					x, _ := ast.Unparen(selX(sel)).(*ast.Ident)
					if sel == nil || sel.Sel.Name != "sandbox" || x == nil || recv == nil || info.Uses[x] != recv {
						t.Errorf("%s: %s gets %s; outside cmd/slouchcat it must get the caller's own field sandbox (the receiver's)",
							pos, callee, types.ExprString(arg))
					}
					return true
				})
			}
		}
	}
	names := make([]string, 0, len(calls))
	for fn, n := range calls {
		if n == 0 {
			names = append(names, relPkg(fn.Pkg().Path())+".WithSandbox")
		}
	}
	slices.Sort(names)
	for _, name := range names {
		t.Errorf("%s is never called in non-test code: the switch does not reach the package", name)
	}
}

func selX(sel *ast.SelectorExpr) ast.Expr {
	if sel == nil {
		return nil
	}
	return sel.X
}

// isConfig reports whether t is internal/config.Config (or a pointer to it).
func isConfig(t types.Type) bool {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == modulePath+"/internal/config" && n.Obj().Name() == "Config"
}

// TestDialGuardNotBypassed is the inverse of TestSandboxSwitchIsWired for the dial guard of live
// TV (K31-S-03, review finding 16): live.WithDialControl and source.WithDialControl replace
// netguard.RefuseLocal and exist only for tests, and so does source.WithTestDialer (it routes the
// connections of a test to fake providers). No non-test code calls live.WithDialControl; the two
// options of package source are called only inside internal/live, which forwards the option or
// its unexported test field. The name lookup of the administration is an unexported field and not
// reachable from outside.
func TestDialGuardNotBypassed(t *testing.T) {
	pkgs := loadModule(t)
	targets := map[*types.Func]string{}
	for _, p := range pkgs {
		rel := relPkg(p.PkgPath)
		if rel != "internal/live" && rel != "internal/live/source" {
			continue
		}
		for _, name := range []string{"WithDialControl", "WithTestDialer"} {
			if fn, ok := p.Types.Scope().Lookup(name).(*types.Func); ok {
				targets[fn] = rel
			}
		}
	}
	if len(targets) != 3 {
		t.Fatalf("found WithDialControl and WithTestDialer in %v, want WithDialControl in internal/live and internal/live/source, WithTestDialer in internal/live/source",
			slices.Collect(maps.Values(targets)))
	}
	for _, p := range pkgs {
		rel := relPkg(p.PkgPath)
		if excludedPackage(rel) != "" {
			continue
		}
		for _, file := range p.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				id, ok := n.(*ast.Ident)
				if !ok {
					return true
				}
				fn, ok := p.TypesInfo.Uses[id].(*types.Func)
				if !ok {
					return true
				}
				owner, known := targets[fn.Origin()]
				if !known || (owner == "internal/live/source" && rel == "internal/live") {
					return true
				}
				t.Errorf("%s: non-test code uses %s.%s; it turns off the dial guard and is for tests only",
					shortPos(p.Fset.Position(id.Pos())), owner, fn.Name())
				return true
			})
		}
	}
}
