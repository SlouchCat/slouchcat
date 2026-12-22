package sandboxguard

import (
	"bufio"
	"errors"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"golang.org/x/tools/go/packages"
)

const (
	modulePath  = "github.com/slouchcat/slouchcat/server"
	webpushPath = "github.com/SherClockHolmes/webpush-go"
	advice      = "block it in sandbox mode or classify it in server/internal/sandboxguard/sites.txt, see doc.go and ADR 0057"
)

// fileFuncs are the functions of package os that create, change or remove something in the file
// system. rootFuncs are the same-named methods of *os.Root, fileMethods the methods of *os.File
// that change the file's metadata or size (writing into an open file is judged where it was
// opened for writing).
var (
	fileFuncs = setOf("Create", "CreateTemp", "OpenFile", "WriteFile", "Mkdir", "MkdirAll", "MkdirTemp",
		"Remove", "RemoveAll", "Rename", "Link", "Symlink", "Chmod", "Chown", "Lchown", "Chtimes",
		"Truncate", "CopyFS")
	rootFuncs = setOf("Create", "OpenFile", "WriteFile", "Mkdir", "MkdirAll", "Remove", "RemoveAll",
		"Rename", "Link", "Symlink", "Chmod", "Chown", "Lchown", "Chtimes")
	fileMethods = setOf("Chmod", "Chown", "Truncate")
	// sysFileFuncs are the calls of packages syscall and golang.org/x/sys/unix that create, change or
	// remove something in the file system without package os (concept 32 package 4c: unlinkat with a
	// fixed kind).
	sysFileFuncs = setOf("Unlink", "Unlinkat", "Rmdir", "Rename", "Renameat", "Renameat2", "Mkdir", "Mkdirat",
		"Link", "Linkat", "Symlink", "Symlinkat", "Truncate", "Ftruncate", "Chmod", "Fchmod", "Fchmodat",
		"Chown", "Fchown", "Fchownat", "Lchown", "Mknod", "Mknodat",
		// Calls that open (and may create) a file, reserve its space or change its times or extended
		// attributes (rest 4 of the review of package 4c).
		"Open", "Openat", "Openat2", "Creat", "Fallocate", "Utime", "Utimes", "UtimesNano", "UtimesNanoAt",
		"Futimes", "Futimesat", "Lutimes", "Setxattr", "Lsetxattr", "Fsetxattr", "Removexattr", "Lremovexattr",
		"Fremovexattr")
	// liveClient, liveTransport, liveDialer and liveDial are the calls that open or use a connection
	// to a provider; in a package below internal/live each is a site of kind live, also as a GET,
	// so every new request of live TV is judged (concept 31; ADR 0057, addenda).
	liveClient    = setOf("Do", "Get", "Head")
	liveTransport = setOf("RoundTrip")
	liveDialer    = setOf("Dial", "DialContext")
	liveDial      = setOf("Dial", "DialTimeout", "DialTCP", "DialUDP", "DialIP", "DialUnix")
	kinds         = setOf("http", "smtp", "webpush", "file", "live")
	classes       = setOf("blocked", "reads", "inside", "helper", "marked")
)

// testHelperPackages are the packages of fakes and fixtures that only tests import, by path below
// the module. A non-test file of a scanned package that imports one fails the test.
var testHelperPackages = setOf("internal/arr/arrtest", "internal/live/livetest", "internal/radio/radiotest",
	"internal/seerr/seerrtest", "internal/store/storetest", "internal/visibility/vistest")

// excludedPackage reports why a package (path below the module) is not scanned, or "".
func excludedPackage(rel string) string {
	switch {
	case rel == "tools" || strings.HasPrefix(rel, "tools/"):
		return "developer tools (linters, CI checks), run by go run and go tool, not part of an image"
	case rel == "cmd/apicheck":
		return "developer tool that posts to a server under test; deploy/Dockerfile builds only ./cmd/slouchcat"
	case testHelperPackages[rel]:
		return "test helper package (fakes and fixtures), imported only by tests"
	}
	return ""
}

// Generated files (ast.IsGenerated: internal/api/gen, the sqlc packages internal/store/*q) are
// skipped as well: they change only through codegen, and none of their sources does file or
// network I/O.

type site struct{ kind, pkg, fn string }

func (s site) String() string { return s.kind + "  " + s.pkg + "  " + s.fn }

type entry struct {
	site
	class  string
	tests  []string
	reason string
	line   int
}

func setOf(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// moduleRoot is the directory of the server's go.mod, found upwards from the test's directory.
var moduleRoot = sync.OnceValues(func() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("no go.mod above the test directory")
		}
		dir = parent
	}
})

// sandboxTests are the names of all TestSandbox… functions in the module's _test.go files.
var sandboxTests = sync.OnceValues(func() (map[string]bool, error) {
	root, err := moduleRoot()
	if err != nil {
		return nil, err
	}
	re := regexp.MustCompile(`(?m)^func (TestSandbox\w*)\(`)
	found := map[string]bool{}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "testdata" || d.Name() == "bin") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range re.FindAllSubmatch(b, -1) {
			found[string(m[1])] = true
		}
		return nil
	})
	return found, err
})

func readList(t *testing.T, name string) []string {
	t.Helper()
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return lines
}

// parseSites reads sites.txt and reports every malformed line.
func parseSites(t *testing.T) []entry {
	t.Helper()
	tests, err := sandboxTests()
	if err != nil {
		t.Fatal(err)
	}
	return parseSiteLines(t.Errorf, tests, readList(t, "sites.txt"))
}

// parseSiteLines parses the lines of sites.txt against the existing TestSandbox… tests and reports
// every malformed line through errorf.
func parseSiteLines(errorf func(string, ...any), tests map[string]bool, lines []string) []entry {
	t := struct{ Errorf func(string, ...any) }{errorf}
	var out []entry
	seen := map[site]int{}
	for i, raw := range lines {
		n := i + 1
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 4 {
			t.Errorf("sites.txt:%d: want <kind> <package> <function> <class> [<tests>] <reason>", n)
			continue
		}
		e := entry{site: site{f[0], f[1], f[2]}, class: f[3], line: n}
		rest := f[4:]
		if guarded(e.class) && len(rest) > 0 {
			e.tests, rest = strings.Split(rest[0], ","), rest[1:]
		}
		e.reason = strings.Join(rest, " ")
		// A malformed line and a second line for the same site are reported and then left out, so
		// they do not hide or shadow the valid first line.
		valid := true
		switch {
		case !kinds[e.kind]:
			t.Errorf("sites.txt:%d: unknown kind %q (http, smtp, webpush, file)", n, e.kind)
			valid = false
		case !classes[e.class]:
			t.Errorf("sites.txt:%d: unknown class %q (blocked, reads, inside, helper, marked)", n, e.class)
			valid = false
		case e.reason == "":
			t.Errorf("sites.txt:%d: %s has no reason", n, e.site)
			valid = false
		case e.fn == "*" && (e.kind != "file" || e.class != "inside"):
			t.Errorf("sites.txt:%d: a package line (function *) is allowed only as \"file ... * inside\"", n)
			valid = false
		case e.class == "helper" && e.kind != "file":
			t.Errorf("sites.txt:%d: only a file site can be a helper", n)
			valid = false
		case e.class == "marked" && e.kind != "file":
			t.Errorf("sites.txt:%d: only a file site can be marked", n)
			valid = false
		}
		for _, name := range e.tests {
			if !strings.HasPrefix(name, "TestSandbox") || !tests[name] {
				t.Errorf("sites.txt:%d: %s site %s names guard test %q, which does not exist under server/", n, e.class, e.site, name)
			}
		}
		if guarded(e.class) && len(e.tests) == 0 {
			t.Errorf("sites.txt:%d: %s site %s names no guard test", n, e.class, e.site)
		}
		if prev, dup := seen[e.site]; dup {
			t.Errorf("sites.txt:%d: %s is listed already on line %d", n, e.site, prev)
			continue
		}
		if valid {
			seen[e.site] = n
			out = append(out, e)
		}
	}
	return out
}

// guarded reports whether a class names its TestSandbox… guard tests in the fifth field: blocked
// (refused in sandbox mode) and marked (writes only into a folder whose marker belongs to the
// running mode, concept 32 K32-S-20).
func guarded(class string) bool { return class == "blocked" || class == "marked" }

// funcKey names a function the way the list does: "Name" or "(*T).Name" / "(T).Name".
func funcKey(fn *types.Func) string {
	sig, _ := fn.Type().(*types.Signature)
	if sig == nil || sig.Recv() == nil {
		return fn.Name()
	}
	t := sig.Recv().Type()
	star := ""
	if p, ok := t.(*types.Pointer); ok {
		star, t = "*", p.Elem()
	}
	n, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return fn.Name()
	}
	return "(" + star + n.Obj().Name() + ")." + fn.Name()
}

func declName(d *ast.FuncDecl) string {
	if d.Recv == nil || len(d.Recv.List) == 0 {
		return d.Name.Name
	}
	t := d.Recv.List[0].Type
	star := ""
	if s, ok := t.(*ast.StarExpr); ok {
		star, t = "*", s.X
	}
	switch x := t.(type) {
	case *ast.IndexExpr:
		t = x.X
	case *ast.IndexListExpr:
		t = x.X
	}
	id, _ := t.(*ast.Ident)
	if id == nil {
		return d.Name.Name
	}
	return "(" + star + id.Name + ")." + d.Name.Name
}

func relPkg(path string) string {
	if path == modulePath {
		return "."
	}
	return strings.TrimPrefix(path, modulePath+"/")
}

// recvNamed is the name of a method's receiver type in package path, or "".
func recvNamed(fn *types.Func, path string) string {
	sig, _ := fn.Type().(*types.Signature)
	if sig == nil || sig.Recv() == nil {
		return ""
	}
	t := sig.Recv().Type()
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	if n, ok := types.Unalias(t).(*types.Named); ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == path {
		return n.Obj().Name()
	}
	return ""
}

func isHTTPRequest(t types.Type) bool {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "net/http" && n.Obj().Name() == "Request"
}

func constString(info *types.Info, e ast.Expr) (string, bool) {
	if tv, ok := info.Types[e]; ok && tv.Value != nil && tv.Value.Kind() == constant.String {
		return constant.StringVal(tv.Value), true
	}
	return "", false
}

func readMethod(info *types.Info, e ast.Expr) bool {
	m, ok := constString(info, e)
	return ok && (m == http.MethodGet || m == http.MethodHead)
}

// loadedModule holds every package of the server module with type information, without test
// files; the tests of this package share one load.
var loadedModule = sync.OnceValues(func() ([]*packages.Package, error) {
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes |
			packages.NeedTypesInfo,
		Tests: false,
	}
	pkgs, err := packages.Load(cfg, modulePath+"/...")
	if err != nil {
		return nil, err
	}
	if n := packages.PrintErrors(pkgs); n > 0 {
		return nil, fmt.Errorf("%d errors loading the server packages", n)
	}
	return pkgs, nil
})

func loadModule(t *testing.T) []*packages.Package {
	t.Helper()
	pkgs, err := loadedModule()
	if err != nil {
		t.Fatal(err)
	}
	return pkgs
}

// use is one place in the code where a site was found; pos points the reader to it.
type use struct {
	site
	pos token.Position
	via site // the helper this use calls, if any
}

// scan finds every site in the module's non-test, non-generated code. helpers are the functions
// listed as helper; a use of one of them is a file site in the using function.
func scan(t *testing.T, helpers map[site]bool) (uses []use, excluded map[string]string) {
	t.Helper()
	return scanPackages(t, loadModule(t), helpers)
}

// scanPackages is scan over the given packages; TestSandboxLiveFinderReportsNewSite feeds it a
// package with an injected file.
func scanPackages(t *testing.T, pkgs []*packages.Package, helpers map[site]bool) (uses []use, excluded map[string]string) {
	t.Helper()
	excluded = map[string]string{}
	for _, p := range pkgs {
		rel := relPkg(p.PkgPath)
		if why := excludedPackage(rel); why != "" {
			excluded[rel] = why
			continue
		}
		info := p.TypesInfo
		for _, file := range p.Syntax {
			// The excluded packages are not scanned, so nothing that ships may import one.
			for _, imp := range file.Imports {
				path, _ := strconv.Unquote(imp.Path.Value)
				if path == modulePath || strings.HasPrefix(path, modulePath+"/") {
					if why := excludedPackage(relPkg(path)); why != "" {
						t.Errorf("%s imports %s, which the list test does not scan (%s); only tests may import it",
							shortPos(p.Fset.Position(imp.Pos())), relPkg(path), why)
					}
				}
			}
			if ast.IsGenerated(file) {
				continue
			}
			for _, decl := range file.Decls {
				name := "package-level"
				if fd, ok := decl.(*ast.FuncDecl); ok {
					name = declName(fd)
				}
				add := func(kind string, at token.Pos, via site) {
					uses = append(uses, use{site{kind, rel, name}, p.Fset.Position(at), via})
				}
				calls := map[*ast.Ident]*ast.CallExpr{}
				ast.Inspect(decl, func(n ast.Node) bool {
					switch n := n.(type) {
					case *ast.CallExpr:
						fun := ast.Unparen(n.Fun)
						switch x := fun.(type) {
						case *ast.IndexExpr:
							fun = x.X
						case *ast.IndexListExpr:
							fun = x.X
						}
						switch x := fun.(type) {
						case *ast.SelectorExpr:
							calls[x.Sel] = n
						case *ast.Ident:
							calls[x] = n
						}
					case *ast.AssignStmt:
						for _, lhs := range n.Lhs {
							sel, ok := ast.Unparen(lhs).(*ast.SelectorExpr)
							if ok && sel.Sel.Name == "Method" && isHTTPRequest(info.TypeOf(sel.X)) {
								add("http", sel.Pos(), site{})
							}
						}
					case *ast.CompositeLit:
						if !isHTTPRequest(info.TypeOf(n)) {
							break
						}
						for _, el := range n.Elts {
							if kv, ok := el.(*ast.KeyValueExpr); ok {
								if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "Method" {
									add("http", kv.Pos(), site{})
								}
							}
						}
					case *ast.Ident:
						fn, ok := info.Uses[n].(*types.Func)
						if !ok || fn.Pkg() == nil {
							break
						}
						if kind, via := classify(info, rel, fn.Origin(), calls[n], helpers); kind != "" {
							add(kind, n.Pos(), via)
						}
					}
					return true
				})
			}
		}
	}
	return uses, excluded
}

// classify returns the kind of site a use of fn in the package rel (path below the module) is, or
// "" when it is none. call is the call whose callee fn is, or nil when fn is used as a value (a
// value can be called with any argument, so it counts as a site).
func classify(info *types.Info, rel string, fn *types.Func, call *ast.CallExpr, helpers map[site]bool) (string, site) {
	path, name := fn.Pkg().Path(), fn.Name()
	if isLive(rel) && liveCall(fn, path, name) {
		return "live", site{}
	}
	switch path {
	case "net/http":
		switch {
		case recvNamed(fn, path) == "" && (name == "NewRequest" || name == "NewRequestWithContext"):
			idx := 0
			if name == "NewRequestWithContext" {
				idx = 1
			}
			if call != nil && len(call.Args) > idx && readMethod(info, call.Args[idx]) {
				return "", site{}
			}
			return "http", site{}
		case (name == "Post" || name == "PostForm") && slices.Contains([]string{"", "Client"}, recvNamed(fn, path)):
			return "http", site{}
		}
		return "", site{}
	case "net/smtp":
		return "smtp", site{}
	case webpushPath:
		return "webpush", site{}
	case "syscall", "golang.org/x/sys/unix":
		if recvNamed(fn, path) == "" && sysFileFuncs[name] {
			return "file", site{}
		}
		return "", site{}
	case "os":
		recv := recvNamed(fn, path)
		if (recv == "" && fileFuncs[name]) || (recv == "Root" && rootFuncs[name]) || (recv == "File" && fileMethods[name]) {
			if name == "OpenFile" && call != nil && len(call.Args) >= 2 {
				if tv := info.Types[call.Args[1]]; tv.Value != nil {
					// Read-only: the access mode is O_RDONLY and nothing creates, truncates or
					// appends (O_NOFOLLOW, O_NONBLOCK and the like change nothing on disk).
					const writes = os.O_WRONLY | os.O_RDWR | os.O_CREATE | os.O_TRUNC | os.O_APPEND
					if v, ok := constant.Int64Val(tv.Value); ok && v&int64(writes) == 0 {
						return "", site{}
					}
				}
			}
			return "file", site{}
		}
		return "", site{}
	}
	if h := (site{"file", relPkg(path), funcKey(fn)}); strings.HasPrefix(path, modulePath) && helpers[h] {
		return "file", h
	}
	return "", site{}
}

// TestSandboxCoversEveryOutwardSite is guard 2 of the sandbox mode (concept 29, section 8.4): every
// place in the server that can send outwards or write in a library root is in sites.txt, blocked
// with a guard test or classified with a reason.
func TestSandboxCoversEveryOutwardSite(t *testing.T) {
	entries := parseSites(t)
	helpers := map[site]bool{}
	exact := map[site]*entry{}
	pkgLine := map[string]*entry{}
	for i := range entries {
		e := &entries[i]
		if e.fn == "*" {
			pkgLine[e.pkg] = e
			continue
		}
		exact[e.site] = e
		if e.class == "helper" {
			helpers[e.site] = true
		}
	}

	uses, excluded := scan(t, helpers)
	for _, rel := range slices.Sorted(maps.Keys(excluded)) {
		t.Logf("excluded %s: %s", rel, excluded[rel])
	}

	used := map[*entry]bool{}
	helperCalled := map[site]bool{}
	reported := map[site]bool{}
	for _, u := range uses {
		e := exact[u.site]
		// A package line covers the package's own uses of package os only. A use that is a site
		// because it calls a helper (paths.Remove, fetch.Fetch, …) needs an exact line: the helper
		// writes wherever its caller points it, a library root too.
		if e == nil && u.kind == "file" && u.via == (site{}) {
			e = pkgLine[u.pkg]
		}
		if e == nil {
			if !reported[u.site] {
				reported[u.site] = true
				if u.via != (site{}) {
					t.Errorf("unlisted outward site %s (first at %s, calls helper %s; a package line does not cover it): %s",
						u.site, shortPos(u.pos), u.via.fn, advice)
				} else {
					t.Errorf("unlisted outward site %s (first at %s): %s", u.site, shortPos(u.pos), advice)
				}
			}
			continue
		}
		used[e] = true
	}
	for _, u := range uses {
		helperCalled[u.via] = true
	}
	for i := range entries {
		e := &entries[i]
		switch {
		case !used[e] && e.fn == "*":
			t.Errorf("sites.txt:%d: stale package line %s: the package has no file site any more; remove the line", e.line, e.site)
		case !used[e]:
			t.Errorf("sites.txt:%d: stale entry %s: no such site in the code any more; remove the line", e.line, e.site)
		case e.class == "helper" && !helperCalled[e.site]:
			t.Errorf("sites.txt:%d: helper %s is never called, so it is no helper; classify it as blocked, reads or inside", e.line, e.site)
		}
	}
	counts := map[string]int{}
	for e := range used {
		counts[e.class]++
	}
	t.Logf("%d uses, %d list entries in use: %v", len(uses), len(used), counts)
}

// isLive reports whether the package rel is live TV code, where the kind live applies.
func isLive(rel string) bool {
	return rel == "internal/live" || strings.HasPrefix(rel, "internal/live/")
}

// liveCall reports whether fn opens or uses a connection to a provider: a request of *http.Client
// or of the package-level client, a round trip, or a dial.
func liveCall(fn *types.Func, path, name string) bool {
	switch path {
	case "net/http":
		switch recvNamed(fn, path) {
		case "Client", "":
			return liveClient[name]
		case "RoundTripper", "Transport":
			return liveTransport[name]
		}
	case "net":
		switch recvNamed(fn, path) {
		case "Dialer":
			return liveDialer[name]
		case "":
			return liveDial[name]
		}
	}
	return false
}

func shortPos(p token.Position) string {
	if root, err := moduleRoot(); err == nil {
		if rel, err := filepath.Rel(root, p.Filename); err == nil {
			return fmt.Sprintf("server/%s:%d", rel, p.Line)
		}
	}
	return p.String()
}
