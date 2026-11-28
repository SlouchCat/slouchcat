package arr

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/arr/arrtest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// writesSeen counts the calls of the fake that are not a GET.
func writesSeen(f *arrtest.Server) int {
	n := 0
	for _, c := range f.CallLog() {
		if !strings.HasPrefix(c.Route, http.MethodGet+" ") {
			n++
		}
	}
	return n
}

// In sandbox mode EnsureTag with a tag that exists only reads; with a missing tag the POST is
// refused before a request is built, as AttachTag is. No write reaches the fake.
func TestSandboxArrRefusesWrites(t *testing.T) {
	ctx := context.Background()
	for _, f := range []*arrtest.Server{arrtest.NewRadarr(t), arrtest.NewSonarr(t)} {
		known := f.AddTag("sc-anna")
		c := newClient(t, f, WithSandbox(true))
		tag, created, err := c.EnsureTag(ctx, "sc-anna")
		if err != nil || created || tag.ID != known {
			t.Errorf("%s EnsureTag of a known tag = %+v, %v, %v; want it read", f.Kind, tag, created, err)
		}
		_, _, err = c.EnsureTag(ctx, "sc-neu")
		if ae, ok := errors.AsType[*Error](err); !errors.Is(err, model.ErrSandbox) || !ok || ae.Status != 0 {
			t.Errorf("%s EnsureTag of a missing tag = %v, want an arr.Error with model.ErrSandbox", f.Kind, err)
		}
		err = c.AttachTag(ctx, known, 7)
		if ae, ok := errors.AsType[*Error](err); !errors.Is(err, model.ErrSandbox) || !ok || ae.Status != 0 {
			t.Errorf("%s AttachTag = %v, want an arr.Error with model.ErrSandbox", f.Kind, err)
		}
		if n := writesSeen(f); n != 0 {
			t.Errorf("%s saw %d writes: %+v", f.Kind, n, f.CallLog())
		}
		if got := f.Calls("GET /api/v3/tag"); got != 2 {
			t.Errorf("%s GET /api/v3/tag arrived %d times, want 2 (the reads of EnsureTag)", f.Kind, got)
		}
		if _, ok := f.Tags()[known+1]; ok {
			t.Errorf("%s has a new tag", f.Kind)
		}
	}
}

// With the switch off the same calls reach the fake: the test above can fail.
func TestSandboxArrOffSendsWrites(t *testing.T) {
	ctx := context.Background()
	f := arrtest.NewRadarr(t)
	f.AddMovie(arrtest.Movie{ID: 7, TMDBID: 603})
	c := newClient(t, f)
	tag, created, err := c.EnsureTag(ctx, "sc-neu")
	if err != nil || !created {
		t.Fatalf("EnsureTag with the switch off = %+v, %v, %v", tag, created, err)
	}
	if err := c.AttachTag(ctx, tag.ID, 7); err != nil {
		t.Fatalf("AttachTag with the switch off = %v", err)
	}
	if f.Calls("POST /api/v3/tag") != 1 || f.Calls("PUT /api/v3/movie/editor") != 1 {
		t.Errorf("writes with the switch off = %+v", f.CallLog())
	}
}

// A call that is not a GET is refused in sandbox mode whatever its name (fail closed), also one
// missing from callClass; a GET never is.
func TestSandboxArrUnknownWriteFailsClosed(t *testing.T) {
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch, "SOMETHING"} {
		if !refusedInSandbox(m) {
			t.Errorf("%s is not refused", m)
		}
	}
	if refusedInSandbox(http.MethodGet) {
		t.Error("a GET is refused")
	}
	ctx := context.Background()
	f := arrtest.NewRadarr(t)
	c := newClient(t, f, WithSandbox(true))
	if err := c.call(ctx, "SomethingNew", http.MethodPost, "/somethingnew", nil, nil, nil); !errors.Is(err, model.ErrSandbox) {
		t.Errorf("unclassified POST = %v, want model.ErrSandbox", err)
	}
	if n := len(f.CallLog()); n != 0 {
		t.Errorf("the fake saw %d calls", n)
	}
}

// Every call of the package's source that is not a GET carries the name of its function, and the
// name is in callClass; every name of callClass is sent somewhere (concept 29 section 8.4).
func TestSandboxCallClassCoversEveryCall(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no Go files: %v", err)
	}
	fset := token.NewFileSet()
	used := map[string]bool{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || fn.Name.Name == "call" { // call forwards its own arguments
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				pos := fset.Position(call.Pos())
				if ok && sel.Sel.Name == "exchange" {
					// Only call may send through exchange, so every call is named and checked here.
					t.Errorf("%s: %s calls exchange directly; send through call", pos, fn.Name.Name)
					return true
				}
				if !ok || sel.Sel.Name != "call" || len(call.Args) < 3 {
					return true
				}
				method, ok := call.Args[2].(*ast.SelectorExpr)
				if ok {
					pkg, isIdent := method.X.(*ast.Ident)
					ok = isIdent && pkg.Name == "http" && strings.HasPrefix(method.Sel.Name, "Method")
				}
				if !ok {
					t.Errorf("%s: the method of a call is not an http.Method constant", pos)
					return true
				}
				if method.Sel.Name == "MethodGet" {
					return true
				}
				lit, ok := call.Args[1].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					t.Errorf("%s: the name of a call that is not a GET is not a string literal", pos)
					return true
				}
				callName, _ := strconv.Unquote(lit.Value)
				if callName != fn.Name.Name {
					t.Errorf("%s: call named %q in function %s", pos, callName, fn.Name.Name)
				}
				if _, ok := callClass[callName]; !ok {
					t.Errorf("%s: %s %s is not in callClass", pos, method.Sel.Name, callName)
				}
				used[callName] = true
				return true
			})
		}
	}
	for name := range callClass {
		if !used[name] {
			t.Errorf("callClass names %s, which sends no call that is not a GET", name)
		}
	}
}
