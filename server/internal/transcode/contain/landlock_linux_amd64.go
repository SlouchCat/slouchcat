package contain

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Landlock through raw system calls, no library: every errno is visible, and nothing degrades
// silently. A kernel that cannot apply the full rule set fails the start (no best-effort mode).

// rulesetAttr is struct landlock_ruleset_attr. The size passed to the kernel depends on the ABI:
// 8 bytes up to ABI 3, 16 for ABI 4 and 5 (network), 24 from ABI 6 (scopes).
type rulesetAttr struct {
	handledFS  uint64
	handledNet uint64
	scoped     uint64
}

// pathBeneathAttr is struct landlock_path_beneath_attr (packed in the kernel: 12 bytes).
type pathBeneathAttr struct {
	allowed  uint64
	parentFD int32
}

// netPortAttr is struct landlock_net_port_attr.
type netPortAttr struct {
	allowed uint64
	port    uint64
}

const landlockRuleNetPort = 2 // LANDLOCK_RULE_NET_PORT

const (
	accessRead   = unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_READ_DIR
	accessExec   = unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_EXECUTE
	accessDevice = accessRead | unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_IOCTL_DEV
	accessOutput = accessRead | unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_TRUNCATE |
		unix.LANDLOCK_ACCESS_FS_MAKE_REG | unix.LANDLOCK_ACCESS_FS_REMOVE_FILE
	// accessFile are the rights a rule on a file (not a directory) may carry.
	accessFile = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_WRITE_FILE |
		unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_TRUNCATE | unix.LANDLOCK_ACCESS_FS_IOCTL_DEV
)

// Every right of the uapi header. Each one the running kernel knows is handled, that is denied
// unless a rule allows it.
var (
	fsRights = []uint64{
		unix.LANDLOCK_ACCESS_FS_EXECUTE, unix.LANDLOCK_ACCESS_FS_WRITE_FILE, unix.LANDLOCK_ACCESS_FS_READ_FILE,
		unix.LANDLOCK_ACCESS_FS_READ_DIR, unix.LANDLOCK_ACCESS_FS_REMOVE_DIR, unix.LANDLOCK_ACCESS_FS_REMOVE_FILE,
		unix.LANDLOCK_ACCESS_FS_MAKE_CHAR, unix.LANDLOCK_ACCESS_FS_MAKE_DIR, unix.LANDLOCK_ACCESS_FS_MAKE_REG,
		unix.LANDLOCK_ACCESS_FS_MAKE_SOCK, unix.LANDLOCK_ACCESS_FS_MAKE_FIFO, unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK,
		unix.LANDLOCK_ACCESS_FS_MAKE_SYM, unix.LANDLOCK_ACCESS_FS_REFER, unix.LANDLOCK_ACCESS_FS_TRUNCATE,
		unix.LANDLOCK_ACCESS_FS_IOCTL_DEV, unix.LANDLOCK_ACCESS_FS_RESOLVE_UNIX,
	}
	netRights = []uint64{
		unix.LANDLOCK_ACCESS_NET_BIND_TCP, unix.LANDLOCK_ACCESS_NET_CONNECT_TCP,
		unix.LANDLOCK_ACCESS_NET_BIND_UDP, unix.LANDLOCK_ACCESS_NET_CONNECT_SEND_UDP,
	}
	scopeRights = []uint64{unix.LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET, unix.LANDLOCK_SCOPE_SIGNAL}
)

// pathRule allows access beneath one path. An optional path that does not exist is skipped.
type pathRule struct {
	path     string
	access   uint64
	optional bool
}

// landlockPolicy is the rule set of one start.
type landlockPolicy struct {
	rules    []pathRule
	tcpPorts []uint16 // CONNECT_TCP allowed (profile forwarder only)
}

// landlockSupport is what the running kernel offers.
type landlockSupport struct {
	abi   int
	fs    uint64
	net   uint64
	scope uint64
}

// landlockABI asks the kernel for its Landlock ABI version. ENOSYS: not built in; EOPNOTSUPP:
// built in but not enabled at boot (not in the lsm= list); EPERM: an outer seccomp profile
// (Docker, LXC) refuses the call.
func landlockABI() (int, error) {
	r, _, e := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if e != 0 {
		return 0, fmt.Errorf("landlock_create_ruleset(VERSION): %s", errnoName(e))
	}
	return int(r), nil
}

func attrSize(abi int) uintptr {
	switch {
	case abi >= 6:
		return 24
	case abi >= 4:
		return 16
	default:
		return 8
	}
}

// createRuleset returns a ruleset descriptor for attr, or the errno.
func createRuleset(abi int, attr rulesetAttr) (int, unix.Errno) {
	fd, _, e := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&attr)), attrSize(abi), 0) //nolint:gosec // G103: the kernel reads the attribute struct
	return int(fd), e
}

// probeLandlock finds out right by right what the kernel knows: EINVAL means it does not.
func probeLandlock() (landlockSupport, error) {
	abi, err := landlockABI()
	if err != nil {
		return landlockSupport{}, err
	}
	s := landlockSupport{abi: abi}
	try := func(attr rulesetAttr) bool {
		fd, e := createRuleset(abi, attr)
		if e != 0 {
			return false
		}
		_ = unix.Close(fd)
		return true
	}
	for _, b := range fsRights {
		if try(rulesetAttr{handledFS: b}) {
			s.fs |= b
		}
	}
	if abi >= 4 {
		for _, b := range netRights {
			if try(rulesetAttr{handledFS: unix.LANDLOCK_ACCESS_FS_READ_FILE, handledNet: b}) {
				s.net |= b
			}
		}
	}
	if abi >= 6 {
		for _, b := range scopeRights {
			if try(rulesetAttr{handledFS: unix.LANDLOCK_ACCESS_FS_READ_FILE, scoped: b}) {
				s.scope |= b
			}
		}
	}
	if s.fs&accessExec != accessExec || s.fs&accessRead != accessRead {
		return landlockSupport{}, fmt.Errorf("landlock ABI %d lacks the file rights", abi)
	}
	return s, nil
}

// restrictLandlock applies the policy to the calling thread. Every failure is returned.
func restrictLandlock(p landlockPolicy) error {
	s, err := probeLandlock()
	if err != nil {
		return err
	}
	if len(p.tcpPorts) > 0 && s.net&unix.LANDLOCK_ACCESS_NET_CONNECT_TCP == 0 {
		return fmt.Errorf("landlock ABI %d has no TCP rules (needs ABI 4)", s.abi)
	}
	rfd, e := createRuleset(s.abi, rulesetAttr{handledFS: s.fs, handledNet: s.net, scoped: s.scope})
	if e != 0 {
		return fmt.Errorf("landlock_create_ruleset: %s", errnoName(e))
	}
	defer unix.Close(rfd)

	for _, r := range p.rules {
		if err := addPathRule(rfd, r, s.fs); err != nil {
			return err
		}
	}
	for _, port := range p.tcpPorts {
		np := netPortAttr{allowed: unix.LANDLOCK_ACCESS_NET_CONNECT_TCP, port: uint64(port)}
		_, _, e := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, uintptr(rfd), landlockRuleNetPort, uintptr(unsafe.Pointer(&np)), 0, 0, 0) //nolint:gosec // G103: the kernel reads the rule struct
		if e != 0 {
			return fmt.Errorf("landlock_add_rule port %d: %s", port, errnoName(e))
		}
	}
	// Flags 0: this thread only. It is locked and the one that calls execve.
	if _, _, e := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, uintptr(rfd), 0, 0); e != 0 {
		return fmt.Errorf("landlock_restrict_self: %s", errnoName(e))
	}
	return nil
}

func addPathRule(rfd int, r pathRule, known uint64) error {
	fd, err := unix.Open(r.path, unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		if r.optional && errors.Is(err, unix.ENOENT) {
			return nil
		}
		return fmt.Errorf("open %s: %s", r.path, errnoName(err))
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return fmt.Errorf("stat %s: %s", r.path, errnoName(err))
	}
	access := r.access & known
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		access &= accessFile // directory rights are invalid on a file
	}
	pb := pathBeneathAttr{allowed: access, parentFD: int32(fd)} //nolint:gosec // G115: a file descriptor fits int32

	_, _, e := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, uintptr(rfd), unix.LANDLOCK_RULE_PATH_BENEATH, uintptr(unsafe.Pointer(&pb)), 0, 0, 0) //nolint:gosec // G103: the kernel reads the rule struct
	if e != 0 {
		return fmt.Errorf("landlock_add_rule %s: %s", r.path, errnoName(e))
	}
	return nil
}
