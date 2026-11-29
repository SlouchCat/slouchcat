package contain

import (
	"encoding/binary"
	"slices"
	"strconv"
	"testing"

	"golang.org/x/sys/unix"
)

// runBPF evaluates a classic BPF program on one seccomp_data, with only the instructions
// buildFilter emits. It checks the program itself, without a kernel.
func runBPF(t *testing.T, prog []unix.SockFilter, nr int, arch uint32, args ...uint64) uint32 {
	t.Helper()
	data := make([]byte, 64)
	binary.LittleEndian.PutUint32(data[offNr:], uint32(nr))
	binary.LittleEndian.PutUint32(data[offArch:], arch)
	for i, a := range args {
		binary.LittleEndian.PutUint64(data[offArg0+8*i:], a)
	}
	var acc uint32
	for pc := 0; pc < len(prog); pc++ {
		ins := prog[pc]
		switch ins.Code {
		case bpfLoad:
			acc = binary.LittleEndian.Uint32(data[ins.K:])
		case bpfAnd:
			acc &= ins.K
		case bpfRet:
			return ins.K
		case bpfJeq, bpfJge, bpfJset:
			var hit bool
			switch ins.Code {
			case bpfJeq:
				hit = acc == ins.K
			case bpfJge:
				hit = acc >= ins.K
			default:
				hit = acc&ins.K != 0
			}
			if hit {
				pc += int(ins.Jt)
			} else {
				pc += int(ins.Jf)
			}
		default:
			t.Fatalf("instruction %d: unknown code %#x", pc, ins.Code)
		}
	}
	t.Fatal("program fell off its end")
	return 0
}

func TestSeccompFilterDecisions(t *testing.T) {
	const x86 = unix.AUDIT_ARCH_X86_64
	threadFlags := uint64(unix.CLONE_VM | unix.CLONE_FS | unix.CLONE_FILES | unix.CLONE_SIGHAND |
		unix.CLONE_THREAD | unix.CLONE_SYSVSEM | unix.CLONE_SETTLS | unix.CLONE_PARENT_SETTID | unix.CLONE_CHILD_CLEARTID)
	type call struct {
		name string
		nr   int
		arch uint32
		args []uint64
		want uint32
	}
	common := []call{
		{"read", unix.SYS_READ, x86, nil, retAllow},
		{"execve (the launcher's own)", unix.SYS_EXECVE, x86, nil, retAllow},
		{"32-bit call through int 0x80", 20, unix.AUDIT_ARCH_I386, nil, retKill},
		{"32-bit socketcall", 102, unix.AUDIT_ARCH_I386, nil, retKill},
		{"x32 getpid", x32Bit | unix.SYS_GETPID, x86, nil, retKill},
		{"clone of a thread", unix.SYS_CLONE, x86, []uint64{threadFlags}, retAllow},
		{"clone into a user namespace", unix.SYS_CLONE, x86, []uint64{unix.CLONE_NEWUSER | uint64(unix.SIGCHLD)}, retKill},
		{"clone into a network namespace", unix.SYS_CLONE, x86, []uint64{threadFlags | unix.CLONE_NEWNET}, retKill},
		{"clone3", unix.SYS_CLONE3, x86, nil, retNoSys},
		{"unknown number", 999, x86, nil, retKill},
		{"prlimit64 on itself (0)", unix.SYS_PRLIMIT64, x86, []uint64{0, unix.RLIMIT_NOFILE}, retAllow},
		{"prlimit64 on its own PID", unix.SYS_PRLIMIT64, x86, []uint64{testPID, unix.RLIMIT_NOFILE}, retAllow},
		{"prlimit64 on another process", unix.SYS_PRLIMIT64, x86, []uint64{testPID + 1, unix.RLIMIT_NOFILE}, retPerm},
		{"prlimit64 on PID 1", unix.SYS_PRLIMIT64, x86, []uint64{1, unix.RLIMIT_NOFILE}, retPerm},
		{"sched_setaffinity of another process", unix.SYS_SCHED_SETAFFINITY, x86, []uint64{testPID - 1}, retPerm},
		{"sched_setscheduler of another process", unix.SYS_SCHED_SETSCHEDULER, x86, []uint64{testPID - 1}, retPerm},
		{"sched_setattr of another process", unix.SYS_SCHED_SETATTR, x86, []uint64{testPID - 1}, retPerm},
		{"sched_getaffinity of itself", unix.SYS_SCHED_GETAFFINITY, x86, []uint64{0}, retAllow},
		{"setpriority of itself", unix.SYS_SETPRIORITY, x86, []uint64{unix.PRIO_PROCESS, 0, 10}, retAllow},
		{"setpriority of its own PID", unix.SYS_SETPRIORITY, x86, []uint64{unix.PRIO_PROCESS, testPID, 10}, retAllow},
		{"setpriority of another process", unix.SYS_SETPRIORITY, x86, []uint64{unix.PRIO_PROCESS, testPID + 1, 10}, retPerm},
		{"setpriority of the process group", unix.SYS_SETPRIORITY, x86, []uint64{unix.PRIO_PGRP, 0, 10}, retPerm},
		{"setpriority of the user", unix.SYS_SETPRIORITY, x86, []uint64{unix.PRIO_USER, 0, 10}, retPerm},
		{"tgkill into itself", unix.SYS_TGKILL, x86, []uint64{testPID, testPID + 3, uint64(unix.SIGURG)}, retAllow},
		{"tgkill into another process", unix.SYS_TGKILL, x86, []uint64{testPID + 1, testPID + 1, uint64(unix.SIGKILL)}, retKill},
		{"prctl PR_SET_NAME", unix.SYS_PRCTL, x86, []uint64{unix.PR_SET_NAME}, retAllow},
		{"prctl PR_SET_VMA", unix.SYS_PRCTL, x86, []uint64{unix.PR_SET_VMA}, retAllow},
		{"prctl PR_GET_PDEATHSIG", unix.SYS_PRCTL, x86, []uint64{unix.PR_GET_PDEATHSIG}, retAllow},
		{"prctl PR_SET_PDEATHSIG", unix.SYS_PRCTL, x86, []uint64{unix.PR_SET_PDEATHSIG, 0}, retPerm},
		{"prctl PR_SET_DUMPABLE", unix.SYS_PRCTL, x86, []uint64{unix.PR_SET_DUMPABLE, 1}, retPerm},
		{"prctl PR_SET_PTRACER", unix.SYS_PRCTL, x86, []uint64{unix.PR_SET_PTRACER}, retPerm},
		{"memfd_create", unix.SYS_MEMFD_CREATE, x86, nil, retNoSys},
	}
	for _, nr := range neverAllowed {
		common = append(common, call{"never allowed syscall " + strconv.Itoa(int(nr)), int(nr), x86, nil, retKill})
	}
	transcode := append(slices.Clone(common),
		call{"socket AF_UNIX", unix.SYS_SOCKET, x86, []uint64{unix.AF_UNIX, unix.SOCK_STREAM, 0}, retKill},
		call{"socket TCP", unix.SYS_SOCKET, x86, []uint64{unix.AF_INET, unix.SOCK_STREAM, 0}, retKill},
		call{"connect", unix.SYS_CONNECT, x86, nil, retKill},
		call{"sendto", unix.SYS_SENDTO, x86, nil, retKill},
	)
	forwarder := append(slices.Clone(common),
		call{"socket TCP", unix.SYS_SOCKET, x86, []uint64{unix.AF_INET, unix.SOCK_STREAM, 0}, retAllow},
		call{"socket TCP6 nonblocking", unix.SYS_SOCKET, x86, []uint64{unix.AF_INET6, unix.SOCK_STREAM | unix.SOCK_NONBLOCK | unix.SOCK_CLOEXEC, unix.IPPROTO_TCP}, retAllow},
		call{"socket UDP nonblocking", unix.SYS_SOCKET, x86, []uint64{unix.AF_INET, unix.SOCK_DGRAM | unix.SOCK_NONBLOCK, 0}, retKill},
		call{"socket raw", unix.SYS_SOCKET, x86, []uint64{unix.AF_INET, unix.SOCK_RAW, unix.IPPROTO_ICMP}, retKill},
		call{"socket SCTP stream", unix.SYS_SOCKET, x86, []uint64{unix.AF_INET, unix.SOCK_STREAM, unix.IPPROTO_SCTP}, retKill},
		call{"socket AF_UNIX", unix.SYS_SOCKET, x86, []uint64{unix.AF_UNIX, unix.SOCK_STREAM, 0}, retKill},
		call{"socket AF_NETLINK", unix.SYS_SOCKET, x86, []uint64{unix.AF_NETLINK, unix.SOCK_RAW, 0}, retKill},
		call{"socket AF_PACKET", unix.SYS_SOCKET, x86, []uint64{unix.AF_PACKET, unix.SOCK_STREAM, 0}, retKill},
		call{"connect", unix.SYS_CONNECT, x86, nil, retAllow},
	)
	for profile, calls := range map[Profile][]call{ProfileTranscode: transcode, ProfileForwarder: forwarder} {
		prog := buildFilter(profile, testPID)
		if len(prog) > 4096 {
			t.Fatalf("%s: %d instructions, the kernel takes at most 4096", profile, len(prog))
		}
		for _, c := range calls {
			if got := runBPF(t, prog, c.nr, c.arch, c.args...); got != c.want {
				t.Errorf("%s: %s = %#x, want %#x", profile, c.name, got, c.want)
			}
		}
	}
}

// testPID is the process the filter of TestSeccompFilterDecisions is built for.
const testPID = 4242

func TestSeccompAllowListsLeaveOutTheForbiddenCalls(t *testing.T) {
	// The calls checked by argument must not pass unchecked through the plain list.
	checked := append(append([]uintptr{unix.SYS_TGKILL, unix.SYS_PRCTL, unix.SYS_MEMFD_CREATE, unix.SYS_CLONE, unix.SYS_CLONE3},
		selfOnlySyscalls...), prioritySyscalls...)
	for _, nr := range checked {
		if slices.Contains(allowedSyscalls, nr) || slices.Contains(forwarderSyscalls, nr) {
			t.Errorf("syscall %d is checked by argument but also on a plain allow list", nr)
		}
	}
	for _, nr := range neverAllowed {
		if slices.Contains(allowedSyscalls, nr) || slices.Contains(forwarderSyscalls, nr) {
			t.Errorf("syscall %d is on an allow list", nr)
		}
	}
	for _, nr := range []uintptr{unix.SYS_SOCKET, unix.SYS_CONNECT, unix.SYS_SENDTO, unix.SYS_SENDMSG, unix.SYS_BIND, unix.SYS_LISTEN, unix.SYS_ACCEPT, unix.SYS_ACCEPT4} {
		if slices.Contains(allowedSyscalls, nr) {
			t.Errorf("syscall %d is allowed in the profile transcode", nr)
		}
	}
}
