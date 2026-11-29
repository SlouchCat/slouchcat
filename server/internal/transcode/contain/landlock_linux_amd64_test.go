package contain

import (
	"testing"

	"golang.org/x/sys/unix"
)

// A kernel that knows a right golang.org/x/sys has no name for yet (bit 40 of the file mask, bit
// 50 of the network mask, bit 9 of the scopes) gets that right handled as well, so it stays denied
// (review of stage 0, finding 4). Masks of later ABIs are not tried on an older one.
func TestLandlockProbeHandlesEveryBitTheKernelKnows(t *testing.T) {
	const fsKnown, netKnown, scopeKnown = uint64(1)<<16 - 1 | 1<<40, uint64(0b1111) | 1<<50, uint64(0b11) | 1<<9
	kernel := func(attr rulesetAttr) bool {
		return attr.handledFS != 0 && attr.handledFS&^fsKnown == 0 && attr.handledNet&^netKnown == 0 && attr.scoped&^scopeKnown == 0
	}
	for _, c := range []struct {
		abi             int
		fs, net, scoped uint64
	}{
		{abi: 3, fs: fsKnown},
		{abi: 5, fs: fsKnown, net: netKnown},
		{abi: 6, fs: fsKnown, net: netKnown, scoped: scopeKnown},
	} {
		s := supportedBits(c.abi, kernel)
		if s.fs != c.fs || s.net != c.net || s.scope != c.scoped {
			t.Errorf("ABI %d: handled fs %#x net %#x scope %#x, want %#x %#x %#x", c.abi, s.fs, s.net, s.scope, c.fs, c.net, c.scoped)
		}
	}
}

// On the running kernel the probe yields one valid ruleset that handles every right x/sys names
// for this ABI.
func TestLandlockProbeOnThisKernel(t *testing.T) {
	requireLandlock(t)
	s, err := probeLandlock()
	if err != nil {
		t.Fatal(err)
	}
	fd, e := createRuleset(s.abi, rulesetAttr{handledFS: s.fs, handledNet: s.net, scoped: s.scope})
	if e != 0 {
		t.Fatalf("ruleset of the probed masks fs %#x net %#x scope %#x: %s", s.fs, s.net, s.scope, unix.ErrnoName(e))
	}
	_ = unix.Close(fd)
	want := uint64(accessRead | accessExec | unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_MAKE_REG)
	if s.abi >= 5 {
		want |= unix.LANDLOCK_ACCESS_FS_IOCTL_DEV
	}
	if s.fs&want != want {
		t.Errorf("ABI %d: handled fs %#x lacks %#x", s.abi, s.fs, want&^s.fs)
	}
	if s.abi >= 4 && s.net&unix.LANDLOCK_ACCESS_NET_CONNECT_TCP == 0 {
		t.Errorf("ABI %d: CONNECT_TCP not handled (net %#x)", s.abi, s.net)
	}
	if s.abi >= 6 && s.scope&unix.LANDLOCK_SCOPE_SIGNAL == 0 {
		t.Errorf("ABI %d: SCOPE_SIGNAL not handled (scope %#x)", s.abi, s.scope)
	}
	t.Logf("ABI %d: fs %#x net %#x scope %#x", s.abi, s.fs, s.net, s.scope)
}
