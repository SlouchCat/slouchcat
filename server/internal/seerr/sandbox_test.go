package seerr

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
	"sync"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/seerr/seerrtest"
)

// sandboxWrites are the nine writing calls of concept 29 table 8.1, each with arguments the fake
// accepts.
func sandboxWrites(user int, set UserSettings) map[string]func(context.Context, *Client) error {
	return map[string]func(context.Context, *Client) error{
		"CreateUser": func(ctx context.Context, c *Client) error {
			_, err := c.AsAdmin().CreateUser(ctx, NewUser{Email: "neu@example.org", Username: "neu", Password: "pw-FAKE-4711"})
			return err
		},
		"SetPassword":    func(ctx context.Context, c *Client) error { return c.AsAdmin().SetPassword(ctx, user, "pw-FAKE-4711") },
		"SetPermissions": func(ctx context.Context, c *Client) error { return c.AsAdmin().SetPermissions(ctx, user, PermNone) },
		"SetUserSettings": func(ctx context.Context, c *Client) error {
			return c.AsAdmin().SetUserSettings(ctx, user, set)
		},
		"CreateRequest": func(ctx context.Context, c *Client) error {
			_, err := c.AsUser(user).CreateRequest(ctx, NewRequest{MediaType: MediaTypeMovie, TMDBID: 603})
			return err
		},
		"DeleteRequest": func(ctx context.Context, c *Client) error { return c.AsAdmin().DeleteRequest(ctx, 1) },
		"ApproveRequest": func(ctx context.Context, c *Client) error {
			_, err := c.AsAdmin().ApproveRequest(ctx, 1)
			return err
		},
		"DeclineRequest": func(ctx context.Context, c *Client) error {
			_, err := c.AsAdmin().DeclineRequest(ctx, 1)
			return err
		},
		"RetryRequest": func(ctx context.Context, c *Client) error {
			_, err := c.AsAdmin().RetryRequest(ctx, 1)
			return err
		},
	}
}

// settingsOf reads the settings of user, as SetUserSettings requires, and forgets the call.
func settingsOf(t *testing.T, f *seerrtest.Server, user int) UserSettings {
	t.Helper()
	set, err := newClient(t, f).AsAdmin().UserSettings(context.Background(), user)
	if err != nil {
		t.Fatal(err)
	}
	set.Email = ptr("neu@example.org")
	f.ResetCalls()
	return set
}

// writesSeen counts the calls of the fake that are not a GET.
func writesSeen(f *seerrtest.Server) int {
	n := 0
	for _, c := range f.CallLog() {
		if !strings.HasPrefix(c.Route, http.MethodGet+" ") {
			n++
		}
	}
	return n
}

// In sandbox mode each of the nine writing calls is refused before a request is built: the error
// wraps model.ErrSandbox, no request reaches the fake and the observer sees nothing. The probe
// CSRFProtection and a GET still arrive.
func TestSandboxSeerrRefusesWrites(t *testing.T) {
	f := seerrtest.New(t)
	user := localUser(f, "anna@example.org", 0)
	var mu sync.Mutex
	var observed []Call
	c := newClient(t, f, WithSandbox(true), WithObserver(func(_ context.Context, call Call) {
		mu.Lock()
		defer mu.Unlock()
		observed = append(observed, call)
	}))
	ctx := context.Background()
	writes := sandboxWrites(user, settingsOf(t, f, user))
	if len(writes) != 9 {
		t.Fatalf("%d writing calls, want the nine of table 8.1", len(writes))
	}
	for name, call := range writes {
		err := call(ctx, c)
		se, ok := errors.AsType[*Error](err)
		if !errors.Is(err, model.ErrSandbox) || !ok || se.Status != 0 {
			t.Errorf("%s in sandbox mode = %v, want a seerr.Error with model.ErrSandbox", name, err)
		}
		if callClass[name] != classWrites {
			t.Errorf("%s is not classified as writing", name)
		}
	}
	if n := len(f.CallLog()); n != 0 {
		t.Fatalf("the fake saw %d calls of refused writes: %+v", n, f.CallLog())
	}
	mu.Lock()
	if len(observed) != 0 {
		t.Errorf("the observer saw refused calls: %+v", observed)
	}
	mu.Unlock()

	if on, err := c.AsAdmin().CSRFProtection(ctx); err != nil || on {
		t.Errorf("CSRFProtection in sandbox mode = %v, %v; want false, nil", on, err)
	}
	if _, err := c.AsAdmin().Me(ctx); err != nil {
		t.Errorf("Me in sandbox mode = %v", err)
	}
	if got := f.Calls("POST /request"); got != 1 {
		t.Errorf("POST /request (the probe) arrived %d times, want 1", got)
	}
	if got := f.Calls("GET /auth/me"); got != 1 {
		t.Errorf("GET /auth/me arrived %d times, want 1", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(observed) != 2 {
		t.Errorf("observer = %+v, want the probe and the GET", observed)
	}
}

// With the switch off the same nine calls reach the fake: the test above can fail.
func TestSandboxSeerrOffSendsWrites(t *testing.T) {
	f := seerrtest.New(t)
	user := localUser(f, "anna@example.org", 0)
	c := newClient(t, f)
	ctx := context.Background()
	for name, call := range sandboxWrites(user, settingsOf(t, f, user)) {
		before := writesSeen(f)
		if err := call(ctx, c); errors.Is(err, model.ErrSandbox) {
			t.Errorf("%s with the switch off = %v", name, err)
		}
		if writesSeen(f) != before+1 {
			t.Errorf("%s with the switch off did not reach the fake", name)
		}
	}
}

// A name in neither class is refused in sandbox mode (fail closed); a GET never is.
func TestSandboxSeerrUnknownWriteFailsClosed(t *testing.T) {
	if !refusedInSandbox("SomethingNew", http.MethodPost) || !refusedInSandbox("", http.MethodPut) {
		t.Error("an unclassified call that is not a GET is not refused")
	}
	if refusedInSandbox("CSRFProtection", http.MethodPost) || refusedInSandbox("Users", http.MethodGet) {
		t.Error("a reading call is refused")
	}
}

// Every call of the package's source that is not a GET carries the name of its function, and the
// name is in callClass; every name of callClass is sent somewhere. A new writing call fails here
// until it is classified (concept 29 section 8.4).
func TestSandboxCallClassCoversEveryCall(t *testing.T) {
	assertCallClass(t, callClass, map[string]bool{"call": true, "send": true})
}

func assertCallClass(t *testing.T, table map[string]callKind, senders map[string]bool) {
	t.Helper()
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
			if !ok || fn.Body == nil || senders[fn.Name.Name] { // call forwards its own arguments to send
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
					// Only the senders may reach exchange, so every call is named and checked here.
					t.Errorf("%s: %s calls exchange directly; send through call or send", pos, fn.Name.Name)
					return true
				}
				if !ok || !senders[sel.Sel.Name] || len(call.Args) < 3 {
					return true
				}
				method, ok := call.Args[2].(*ast.SelectorExpr)
				if ok {
					pkg, isIdent := method.X.(*ast.Ident)
					ok = isIdent && pkg.Name == "http" && strings.HasPrefix(method.Sel.Name, "Method")
				}
				if !ok {
					t.Errorf("%s: the method of %s is not an http.Method constant", pos, sel.Sel.Name)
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
				if _, ok := table[callName]; !ok {
					t.Errorf("%s: %s %s is not in callClass", pos, method.Sel.Name, callName)
				}
				used[callName] = true
				return true
			})
		}
	}
	for name := range table {
		if !used[name] {
			t.Errorf("callClass names %s, which sends no call that is not a GET", name)
		}
	}
}
