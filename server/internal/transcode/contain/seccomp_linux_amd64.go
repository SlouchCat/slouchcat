package contain

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

// The seccomp allow list of security 6.3 (SM-49, RT-03). The first rule checks the architecture
// (a 32-bit call through int 0x80 arrives as AUDIT_ARCH_I386 and dies), the second kills the x32
// numbers; whatever the list does not name kills the process. Never allowed: any socket call in
// the profile transcode, io_uring_*, ptrace, process_vm_*, bpf, userfaultfd, perf_event_open,
// kexec_*, mount, unshare, setns, kill and seccomp and Landlock themselves. Calls that name a
// process act on the own one only (selfOnlySyscalls, the priority calls, tgkill): ffmpeg runs with
// the UID of the server and could otherwise lower the server's limits (prlimit64(<server>,
// RLIMIT_NOFILE, {0, 0})), renice it or, before Landlock ABI 6 scopes signals, kill it.

// allowedSyscalls are what ffmpeg (pipe input and output, software and VAAPI/QSV encoders) and the
// Go runtime of the launcher between filter and execve need. The file calls such as unlink and
// rename stay allowed so that ffmpeg sees EACCES from Landlock instead of dying.
var allowedSyscalls = []uintptr{
	unix.SYS_READ, unix.SYS_WRITE, unix.SYS_OPEN, unix.SYS_CLOSE, unix.SYS_STAT, unix.SYS_FSTAT,
	unix.SYS_LSTAT, unix.SYS_POLL, unix.SYS_LSEEK, unix.SYS_MMAP, unix.SYS_MPROTECT, unix.SYS_MUNMAP,
	unix.SYS_BRK, unix.SYS_RT_SIGACTION, unix.SYS_RT_SIGPROCMASK, unix.SYS_RT_SIGRETURN, unix.SYS_IOCTL,
	unix.SYS_PREAD64, unix.SYS_PWRITE64, unix.SYS_READV, unix.SYS_WRITEV, unix.SYS_ACCESS, unix.SYS_PIPE,
	unix.SYS_SELECT, unix.SYS_SCHED_YIELD, unix.SYS_MREMAP, unix.SYS_MSYNC, unix.SYS_MINCORE,
	unix.SYS_MADVISE, unix.SYS_DUP, unix.SYS_DUP2, unix.SYS_NANOSLEEP, unix.SYS_GETITIMER, unix.SYS_ALARM,
	unix.SYS_SETITIMER, unix.SYS_GETPID, unix.SYS_EXIT, unix.SYS_UNAME, unix.SYS_FCNTL, unix.SYS_FLOCK,
	unix.SYS_FSYNC, unix.SYS_FDATASYNC, unix.SYS_FTRUNCATE, unix.SYS_GETDENTS, unix.SYS_GETCWD,
	unix.SYS_CHDIR, unix.SYS_FCHDIR, unix.SYS_READLINK, unix.SYS_RENAME, unix.SYS_UNLINK,
	unix.SYS_RENAMEAT, unix.SYS_RENAMEAT2, unix.SYS_UNLINKAT, unix.SYS_UMASK, unix.SYS_GETTIMEOFDAY,
	unix.SYS_GETRLIMIT, unix.SYS_GETRUSAGE, unix.SYS_SYSINFO, unix.SYS_TIMES, unix.SYS_GETUID,
	unix.SYS_GETGID, unix.SYS_GETEUID, unix.SYS_GETEGID, unix.SYS_GETPPID, unix.SYS_GETPGRP,
	unix.SYS_GETGROUPS, unix.SYS_GETRESUID, unix.SYS_GETRESGID, unix.SYS_SIGALTSTACK, unix.SYS_STATFS,
	unix.SYS_FSTATFS, unix.SYS_SCHED_GET_PRIORITY_MAX, unix.SYS_SCHED_GET_PRIORITY_MIN, unix.SYS_MLOCK,
	unix.SYS_MUNLOCK, unix.SYS_ARCH_PRCTL, unix.SYS_GETTID, unix.SYS_READAHEAD, unix.SYS_TIME,
	unix.SYS_FUTEX, unix.SYS_SET_TID_ADDRESS, unix.SYS_RESTART_SYSCALL, unix.SYS_CLOCK_GETTIME,
	unix.SYS_CLOCK_GETRES, unix.SYS_CLOCK_NANOSLEEP, unix.SYS_EXIT_GROUP, unix.SYS_EPOLL_WAIT,
	unix.SYS_EPOLL_CTL, unix.SYS_OPENAT, unix.SYS_NEWFSTATAT, unix.SYS_READLINKAT, unix.SYS_FACCESSAT,
	unix.SYS_PSELECT6, unix.SYS_PPOLL, unix.SYS_SET_ROBUST_LIST, unix.SYS_SPLICE, unix.SYS_TEE,
	unix.SYS_EPOLL_PWAIT, unix.SYS_EVENTFD, unix.SYS_EVENTFD2, unix.SYS_TIMERFD_CREATE,
	unix.SYS_TIMERFD_SETTIME, unix.SYS_TIMERFD_GETTIME, unix.SYS_SIGNALFD, unix.SYS_SIGNALFD4,
	unix.SYS_EPOLL_CREATE, unix.SYS_EPOLL_CREATE1, unix.SYS_DUP3, unix.SYS_PIPE2, unix.SYS_PREADV,
	unix.SYS_PWRITEV, unix.SYS_PREADV2, unix.SYS_PWRITEV2, unix.SYS_GETRANDOM, unix.SYS_STATX,
	unix.SYS_RSEQ, unix.SYS_EXECVE, unix.SYS_WAIT4, unix.SYS_WAITID, unix.SYS_GETDENTS64,
	unix.SYS_FADVISE64, unix.SYS_MEMBARRIER, unix.SYS_CLOSE_RANGE, unix.SYS_FACCESSAT2,
	unix.SYS_EPOLL_PWAIT2, unix.SYS_FUTEX_WAITV, unix.SYS_GETCPU, unix.SYS_RT_SIGTIMEDWAIT,
	unix.SYS_RT_SIGSUSPEND, unix.SYS_RT_SIGPENDING, unix.SYS_GET_MEMPOLICY, unix.SYS_MLOCK2,
	unix.SYS_MUNLOCKALL, unix.SYS_SET_MEMPOLICY, unix.SYS_MBIND, unix.SYS_GETSID, unix.SYS_CAPGET,
	unix.SYS_SENDFILE, unix.SYS_COPY_FILE_RANGE, unix.SYS_SYNC_FILE_RANGE,
}

// selfOnlySyscalls take a process ID as their first argument and may name only the own process:
// 0 or the own PID (resource limits, scheduling, the robust futex list). Any other PID answers
// EPERM, also the ID of an own thread: glibc's pthread_setaffinity_np and pthread_setschedparam
// pass one, and a library takes EPERM as "not allowed" and carries on, where a kill would end the
// stream. glibc's getrlimit and setrlimit call prlimit64(0, ...), ffmpeg's CPU count
// sched_getaffinity(0) and sched_getaffinity(<own PID>) (strace of a libx264 transcode,
// 29 November 2026).
var selfOnlySyscalls = []uintptr{
	unix.SYS_PRLIMIT64, unix.SYS_SCHED_SETPARAM, unix.SYS_SCHED_GETPARAM, unix.SYS_SCHED_SETSCHEDULER,
	unix.SYS_SCHED_GETSCHEDULER, unix.SYS_SCHED_RR_GET_INTERVAL, unix.SYS_SCHED_SETAFFINITY,
	unix.SYS_SCHED_GETAFFINITY, unix.SYS_SCHED_SETATTR, unix.SYS_SCHED_GETATTR, unix.SYS_GET_ROBUST_LIST,
}

// prioritySyscalls take (which, who): only which PRIO_PROCESS with who 0 or the own PID passes;
// PRIO_PGRP and PRIO_USER would reach the server (same process group, same UID). Else EPERM.
var prioritySyscalls = []uintptr{unix.SYS_GETPRIORITY, unix.SYS_SETPRIORITY}

// prctlOptions are the prctl options a contained process may use; any other answers EPERM. Among
// the refused: PR_SET_PDEATHSIG (an ffmpeg that clears it outlives the server), PR_SET_DUMPABLE,
// PR_SET_PTRACER, PR_SET_MM, PR_SET_CHILD_SUBREAPER, PR_SET_SECCOMP. glibc and ffmpeg use
// PR_SET_NAME for their threads and PR_CAPBSET_READ (libcap at load), the Go runtime PR_SET_VMA
// (anonymous mapping names); the rest only reads. Whether a hardware backend needs another option
// is not measured (M-25): it would see EPERM, not a kill.
var prctlOptions = []uint32{
	unix.PR_GET_PDEATHSIG, unix.PR_GET_DUMPABLE, unix.PR_SET_NAME, unix.PR_GET_NAME, unix.PR_GET_SECCOMP,
	unix.PR_CAPBSET_READ, unix.PR_GET_TIMERSLACK, unix.PR_GET_NO_NEW_PRIVS, unix.PR_SET_VMA,
}

// forwarderSyscalls are added in the profile forwarder; socket itself is checked by argument.
var forwarderSyscalls = []uintptr{
	unix.SYS_CONNECT, unix.SYS_SENDTO, unix.SYS_RECVFROM, unix.SYS_SENDMSG, unix.SYS_RECVMSG,
	unix.SYS_SHUTDOWN, unix.SYS_GETSOCKNAME, unix.SYS_GETPEERNAME, unix.SYS_SETSOCKOPT,
	unix.SYS_GETSOCKOPT,
}

// neverAllowed must not appear in any profile; the tests check both lists against it.
var neverAllowed = []uintptr{
	unix.SYS_IO_URING_SETUP, unix.SYS_IO_URING_ENTER, unix.SYS_IO_URING_REGISTER,
	unix.SYS_PTRACE, unix.SYS_PROCESS_VM_READV, unix.SYS_PROCESS_VM_WRITEV, unix.SYS_BPF,
	unix.SYS_USERFAULTFD, unix.SYS_PERF_EVENT_OPEN, unix.SYS_KEXEC_LOAD, unix.SYS_KEXEC_FILE_LOAD,
	unix.SYS_MOUNT, unix.SYS_UMOUNT2, unix.SYS_UNSHARE, unix.SYS_SETNS, unix.SYS_KILL,
	unix.SYS_SECCOMP, unix.SYS_LANDLOCK_CREATE_RULESET, unix.SYS_LANDLOCK_ADD_RULE,
	unix.SYS_LANDLOCK_RESTRICT_SELF, unix.SYS_EXECVEAT, unix.SYS_SOCKETPAIR, unix.SYS_CHROOT,
	unix.SYS_PIVOT_ROOT, unix.SYS_INIT_MODULE, unix.SYS_FINIT_MODULE, unix.SYS_KEYCTL,
	unix.SYS_ADD_KEY, unix.SYS_REQUEST_KEY, unix.SYS_PERSONALITY, unix.SYS_OPEN_BY_HANDLE_AT,
}

// seccomp_data offsets: nr, arch, then the arguments (lower 32 bits first, little endian).
const (
	offNr   = 0
	offArch = 4
	offArg0 = 16
	offArg1 = 24
	offArg2 = 32

	// x32Bit marks the system call numbers of the x32 ABI.
	x32Bit = 0x40000000

	cloneNamespaces = unix.CLONE_NEWNS | unix.CLONE_NEWUTS | unix.CLONE_NEWIPC | unix.CLONE_NEWUSER |
		unix.CLONE_NEWPID | unix.CLONE_NEWNET | unix.CLONE_NEWCGROUP | unix.CLONE_NEWTIME

	bpfLoad  = unix.BPF_LD | unix.BPF_W | unix.BPF_ABS
	bpfJeq   = unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K
	bpfJge   = unix.BPF_JMP | unix.BPF_JGE | unix.BPF_K
	bpfJset  = unix.BPF_JMP | unix.BPF_JSET | unix.BPF_K
	bpfAnd   = unix.BPF_ALU | unix.BPF_AND | unix.BPF_K
	bpfRet   = unix.BPF_RET | unix.BPF_K
	retKill  = unix.SECCOMP_RET_KILL_PROCESS
	retAllow = unix.SECCOMP_RET_ALLOW
	retNoSys = unix.SECCOMP_RET_ERRNO | uint32(unix.ENOSYS)
	retPerm  = unix.SECCOMP_RET_ERRNO | uint32(unix.EPERM)
)

func stmt(code uint16, k uint32) unix.SockFilter { return unix.SockFilter{Code: code, K: k} }

func jump(code uint16, k uint32, jt, jf uint8) unix.SockFilter {
	return unix.SockFilter{Code: code, Jt: jt, Jf: jf, K: k}
}

// buildFilter returns the BPF program of a profile for the process pid: the launcher builds it
// with its own PID, which ffmpeg keeps after execve. The arguments compared are the lower 32 bits,
// all the kernel reads of a pid_t or an int.
func buildFilter(profile Profile, pid int) []unix.SockFilter {
	self := uint32(pid) //nolint:gosec // G115: a PID is positive and fits 32 bits
	f := []unix.SockFilter{
		stmt(bpfLoad, offArch),
		jump(bpfJeq, unix.AUDIT_ARCH_X86_64, 1, 0),
		stmt(bpfRet, retKill),
		stmt(bpfLoad, offNr),
		jump(bpfJge, x32Bit, 0, 1),
		stmt(bpfRet, retKill),
		// clone only without namespace flags (the flags are its first argument on x86_64).
		jump(bpfJeq, unix.SYS_CLONE, 0, 4),
		stmt(bpfLoad, offArg0),
		jump(bpfJset, cloneNamespaces, 1, 0),
		stmt(bpfRet, retAllow),
		stmt(bpfRet, retKill),
		// clone3 passes its flags in memory, which a filter cannot read: ENOSYS makes glibc fall
		// back to clone.
		jump(bpfJeq, unix.SYS_CLONE3, 0, 1),
		stmt(bpfRet, retNoSys),
		// memfd_create would make any bytes an executable file outside Landlock's read paths, and
		// software ffmpeg does not need it: ENOSYS, as on a kernel without it, so a library takes
		// its fallback (security 6.3 «Grenzen der Hülle»).
		jump(bpfJeq, unix.SYS_MEMFD_CREATE, 0, 1),
		stmt(bpfRet, retNoSys),
		// tgkill(tgid, tid, sig) only into the own thread group: raise, abort and pthread_kill of
		// glibc and the preemption of the Go runtime pass getpid(). Anything else kills.
		jump(bpfJeq, unix.SYS_TGKILL, 0, 4),
		stmt(bpfLoad, offArg0),
		jump(bpfJeq, self, 0, 1),
		stmt(bpfRet, retAllow),
		stmt(bpfRet, retKill),
	}
	// Each block below starts with the system call number in the accumulator and returns, so the
	// next block finds it there again.
	for _, nr := range selfOnlySyscalls {
		f = append(f,
			jump(bpfJeq, uint32(nr), 0, 5), //nolint:gosec // G115: system call numbers are small
			stmt(bpfLoad, offArg0),
			jump(bpfJeq, 0, 2, 0),
			jump(bpfJeq, self, 1, 0),
			stmt(bpfRet, retPerm),
			stmt(bpfRet, retAllow),
		)
	}
	for _, nr := range prioritySyscalls {
		f = append(f,
			jump(bpfJeq, uint32(nr), 0, 7), //nolint:gosec // G115: system call numbers are small
			stmt(bpfLoad, offArg0),
			jump(bpfJeq, unix.PRIO_PROCESS, 0, 3),
			stmt(bpfLoad, offArg1),
			jump(bpfJeq, 0, 2, 0),
			jump(bpfJeq, self, 1, 0),
			stmt(bpfRet, retPerm),
			stmt(bpfRet, retAllow),
		)
	}
	n := len(prctlOptions)
	f = append(f, jump(bpfJeq, unix.SYS_PRCTL, 0, uint8(n+3)), stmt(bpfLoad, offArg0)) //nolint:gosec // G115: a handful of options
	for i, opt := range prctlOptions {
		f = append(f, jump(bpfJeq, opt, uint8(n-i), 0)) //nolint:gosec // G115: a handful of options
	}
	f = append(f, stmt(bpfRet, retPerm), stmt(bpfRet, retAllow))

	allow := func(nrs []uintptr) {
		for _, nr := range nrs {
			f = append(f, jump(bpfJeq, uint32(nr), 0, 1), stmt(bpfRet, retAllow)) //nolint:gosec // G115: system call numbers are small
		}
	}
	allow(allowedSyscalls)
	if profile == ProfileForwarder {
		allow(forwarderSyscalls)
		// socket(AF_INET or AF_INET6, SOCK_STREAM [| SOCK_NONBLOCK | SOCK_CLOEXEC], 0 or IPPROTO_TCP)
		f = append(f,
			jump(bpfJeq, unix.SYS_SOCKET, 0, 11),
			stmt(bpfLoad, offArg0),
			jump(bpfJeq, unix.AF_INET, 1, 0),
			jump(bpfJeq, unix.AF_INET6, 0, 7),
			stmt(bpfLoad, offArg1),
			stmt(bpfAnd, ^uint32(unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC)),
			jump(bpfJeq, unix.SOCK_STREAM, 0, 4),
			stmt(bpfLoad, offArg2),
			jump(bpfJeq, 0, 1, 0),
			jump(bpfJeq, unix.IPPROTO_TCP, 0, 1),
			stmt(bpfRet, retAllow),
			stmt(bpfRet, retKill),
		)
	}
	return append(f, stmt(bpfRet, retKill))
}

// installSeccomp installs the filter on the calling thread only (no TSYNC: the thread is locked
// and the one that calls execve; the filter passes on to ffmpeg).
func installSeccomp(profile Profile) error {
	f := buildFilter(profile, os.Getpid())
	prog := unix.SockFprog{Len: uint16(len(f)), Filter: &f[0]}                                                 //nolint:gosec // G115: the program has a few hundred instructions
	_, _, e := unix.Syscall(unix.SYS_SECCOMP, unix.SECCOMP_SET_MODE_FILTER, 0, uintptr(unsafe.Pointer(&prog))) //nolint:gosec // G103: the kernel reads the filter program
	if e != 0 {
		return fmt.Errorf("seccomp(SET_MODE_FILTER): %s", errnoName(e))
	}
	return nil
}
