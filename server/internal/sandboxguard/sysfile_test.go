package sandboxguard

import (
	"path/filepath"
	"testing"

	"golang.org/x/tools/go/packages"
)

// injectedSysFile calls file functions of syscall and golang.org/x/sys/unix that open or create a
// file, reserve its space or change its times or extended attributes.
const injectedSysFile = `package paths

import (
	"syscall"

	"golang.org/x/sys/unix"
)

func injectedSysFile() {
	_, _ = syscall.Open("/x", syscall.O_RDONLY, 0)
	_, _ = unix.Open("/x", unix.O_RDONLY, 0)
	_, _ = unix.Openat(0, "x", unix.O_RDONLY, 0)
	_, _ = syscall.Creat("/x", 0o600)
	_ = unix.Fallocate(0, 0, 0, 1)
	_ = unix.UtimesNano("/x", nil)
	_ = unix.UtimesNanoAt(0, "x", nil, 0)
	_ = unix.Setxattr("/x", "user.a", nil, 0)
	_ = unix.Lsetxattr("/x", "user.a", nil, 0)
	_ = unix.Fsetxattr(0, "user.a", nil, 0)
	_ = unix.Removexattr("/x", "user.a")
	_ = unix.Lremovexattr("/x", "user.a")
	_ = unix.Fremovexattr(0, "user.a")
}
`

// The scanner finds the calls of syscall and unix that open, create, reserve space for or change the
// times or extended attributes of a file as sites of kind file (rest 4 of the review of package 4c),
// so a new one needs its line in sites.txt.
func TestSandboxFinderReportsSysFileCalls(t *testing.T) {
	root, err := moduleRoot()
	if err != nil {
		t.Fatal(err)
	}
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes |
			packages.NeedTypesInfo,
		Dir:     root,
		Overlay: map[string][]byte{filepath.Join(root, "internal/paths", "injected_sysfile.go"): []byte(injectedSysFile)},
	}
	pkgs, err := packages.Load(cfg, modulePath+"/internal/paths")
	if err != nil {
		t.Fatal(err)
	}
	if n := packages.PrintErrors(pkgs); n > 0 {
		t.Fatalf("%d errors loading the injected package", n)
	}
	uses, _ := scanPackages(t, pkgs, map[site]bool{})
	want := site{"file", "internal/paths", "injectedSysFile"}
	found := 0
	for _, u := range uses {
		if u.site == want {
			found++
		}
	}
	if found != 13 {
		t.Errorf("found %d file uses in the injected function, want 13", found)
	}
	for _, e := range parseSites(t) {
		if e.site == want {
			t.Errorf("sites.txt lists %s, so the list test would not report it", want)
		}
	}
}
