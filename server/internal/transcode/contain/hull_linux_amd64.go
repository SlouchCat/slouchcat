package contain

import (
	"bytes"
	"debug/elf"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// Supported reports whether this build can contain ffmpeg.
const Supported = true

// Test hooks, set only by the tests of this package; nil and empty in every other build, and no
// flag, variable or file reaches them.
var (
	// testStep runs before each step of the launcher (the tests use it to make the Go scheduler
	// busy, so a launcher without the thread lock would show).
	testStep func(step string)
	// testRefuse makes one part fail as a kernel that refuses it would.
	testRefuse Part
)

// systemReadPaths are readable inside the containment: programs, libraries, the loader cache,
// randomness and the device tree the hardware backends enumerate. Missing ones are skipped. The
// configuration files of the GPU drivers belong here as well (stage 1a addendum, not measured
// on a device, M-25): libva and Mesa read /etc/libva.conf and /etc/drirc, the Vulkan loader of
// libplacebo /etc/vulkan, the NVIDIA user-space driver /proc/driver/nvidia (the rest of /proc
// stays closed: only the own entry is added per start).
var systemReadPaths = []string{
	"/usr", "/lib", "/lib64", "/bin", "/etc/ld.so.cache", "/etc/ld.so.conf", "/etc/ld.so.conf.d",
	"/dev/urandom", "/sys/devices", "/sys/dev", "/sys/bus",
	"/etc/libva.conf", "/etc/drirc", "/etc/vulkan", "/proc/driver/nvidia",
}

// deviceRWPaths are readable, writable and take ioctl inside the containment. Missing ones (no
// GPU) are skipped. /dev/dri carries the render nodes of QSV and VAAPI; the NVIDIA devices
// (nvidiaDevices) are added per start.
var deviceRWPaths = []string{"/dev/null", "/dev/dri"}

// nvidiaDeviceGlob finds the device files NVENC and CUDA open (/dev/nvidiactl, /dev/nvidia0 …,
// /dev/nvidia-uvm, /dev/nvidia-uvm-tools, /dev/nvidia-modeset, /dev/nvidia-caps). They are
// readable, writable and take ioctl like /dev/dri; none on a host without an NVIDIA GPU. The
// tests point it elsewhere.
var nvidiaDeviceGlob = "/dev/nvidia*"

// nvidiaDevices returns the NVIDIA device files of this host.
func nvidiaDevices() []string {
	m, _ := filepath.Glob(nvidiaDeviceGlob) // the pattern is fixed and valid
	return m
}

// abortError is a failed step of the launcher.
type abortError struct {
	part Part
	err  error
}

func (e *abortError) Error() string { return string(e.part) + ": " + e.err.Error() }

func fail(part Part, err error) error { return &abortError{part: part, err: err} }

// Run is the launcher subcommand (`slouchcat sandbox-exec`): it contains the process and replaces
// it with the target. It returns only when that fails, with ExitAbort after one abort line on
// stderr. It loads no configuration and opens no database. The caller hands stderr over as a
// pipe: once RLIMIT_FSIZE is 0, a write to a regular file would fail and the abort line be lost.
func Run(args []string) int {
	// The first step and never undone: every restriction and the execve happen on this thread.
	runtime.LockOSThread()
	err := contain(args)
	var a *abortError
	if !errors.As(err, &a) {
		a = &abortError{part: PartExec, err: err}
	}
	_, _ = os.Stderr.WriteString(abortMessage(a.part, a.err))
	return ExitAbort
}

// contain runs the steps in order and execs the target; it returns only an error.
func contain(args []string) error {
	step := func(name string) {
		if testStep != nil {
			testStep(name)
		}
	}
	l, err := parseLaunch(args)
	if err != nil {
		return fail(PartArgs, err)
	}
	argv := append([]string{l.Target}, l.Args...)

	step("env")
	env := MinimalEnv(os.Environ())

	step("rlimit")
	if err := setLimits(l); err != nil {
		return fail(PartRlimit, err)
	}

	step("nnp")
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fail(PartNoNewPrivs, err)
	}

	step("pdeathsig")
	if err := unix.Prctl(unix.PR_SET_PDEATHSIG, uintptr(unix.SIGKILL), 0, 0, 0); err != nil {
		return fail(PartPdeathsig, err)
	}
	// The signal was armed after the start: had the server died before, nobody would kill ffmpeg.
	if ppid := unix.Getppid(); ppid != l.PPID {
		return fail(PartPdeathsig, fmt.Errorf("parent is %d, want %d", ppid, l.PPID))
	}

	step("landlock")
	pol, err := policyFor(l)
	if err != nil {
		return fail(PartLandlock, err)
	}
	if testRefuse == PartLandlock {
		return fail(PartLandlock, fmt.Errorf("landlock_create_ruleset(VERSION): %s (test)", unix.ErrnoName(unix.EOPNOTSUPP)))
	}
	if err := restrictLandlock(pol); err != nil {
		return fail(PartLandlock, err)
	}

	step("seccomp")
	if testRefuse == PartSeccomp {
		return fail(PartSeccomp, fmt.Errorf("seccomp(SET_MODE_FILTER): %s (test)", unix.ErrnoName(unix.EPERM)))
	}
	if err := installSeccomp(l.Profile); err != nil {
		return fail(PartSeccomp, err)
	}

	step("selfcheck")
	if err := selfCheck(l.DenyProbe); err != nil {
		return fail(PartSelfCheck, err)
	}

	step("fds")
	// A descriptor the server passed on without O_CLOEXEC (an inherited leak, ExtraFiles) must not
	// reach ffmpeg: every one from 3 up closes at execve, ffmpeg keeps stdin, stdout and stderr.
	// The flag instead of closing them now: the Go runtime of the launcher still uses its own
	// (the epoll descriptor of the netpoller) until execve.
	if err := unix.CloseRange(3, ^uint(0), unix.CLOSE_RANGE_CLOEXEC); err != nil {
		return fail(PartExec, fmt.Errorf("close_range: %s", errnoName(err)))
	}

	step("exec")
	return fail(PartExec, unix.Exec(l.Target, argv, env))
}

// setLimits sets soft and hard limit alike, so ffmpeg cannot raise them again.
func setLimits(l launch) error {
	limits := []struct {
		name     string
		resource int
		value    uint64
	}{
		{"RLIMIT_CORE", unix.RLIMIT_CORE, 0},
		{"RLIMIT_NOFILE", unix.RLIMIT_NOFILE, maxOpenFiles},
		{"RLIMIT_FSIZE", unix.RLIMIT_FSIZE, uint64(l.MaxFileSize)}, //nolint:gosec // G115: validate keeps the size at 0 or above
	}
	if l.AddressSpace != 0 {
		limits = append(limits, struct {
			name     string
			resource int
			value    uint64
		}{"RLIMIT_AS", unix.RLIMIT_AS, l.AddressSpace})
	}
	for _, lim := range limits {
		if err := unix.Setrlimit(lim.resource, &unix.Rlimit{Cur: lim.value, Max: lim.value}); err != nil {
			return fmt.Errorf("%s: %w", lim.name, err)
		}
	}
	return nil
}

// policyFor builds the Landlock rules of one start.
func policyFor(l launch) (landlockPolicy, error) {
	interp, err := elfInterpreter(l.Target)
	if err != nil {
		return landlockPolicy{}, err
	}
	var pol landlockPolicy
	add := func(access uint64, optional bool, paths ...string) {
		for _, p := range paths {
			pol.rules = append(pol.rules, pathRule{path: p, access: access, optional: optional})
		}
	}
	add(accessRead, true, systemReadPaths...)
	// The own /proc entry (same PID after execve): ffmpeg reads its status and maps, never
	// another process's.
	add(accessRead, false, "/proc/"+strconv.Itoa(os.Getpid()))
	add(accessRead, false, l.Inputs...)
	add(accessExec, false, l.Target)
	if interp != "" {
		add(accessExec, false, interp)
	}
	add(accessDevice, true, deviceRWPaths...)
	add(accessDevice, true, nvidiaDevices()...)
	if l.OutputDir != "" {
		add(accessOutput, false, l.OutputDir)
	}
	if l.Profile == ProfileForwarder {
		pol.tcpPorts = []uint16{l.TCPPort}
	}
	return pol, nil
}

// elfInterpreter returns the program interpreter (the dynamic loader) of an ELF file, or "" for
// a static binary. The kernel opens it for execve, so it needs the execute right as well.
func elfInterpreter(path string) (string, error) {
	f, err := elf.Open(path)
	if err != nil {
		return "", fmt.Errorf("read target: %w", err)
	}
	defer f.Close()
	for _, p := range f.Progs {
		if p.Type != elf.PT_INTERP {
			continue
		}
		b := make([]byte, min(p.Filesz, 4096))
		if _, err := p.ReadAt(b, 0); err != nil {
			return "", fmt.Errorf("read interpreter of target: %w", err)
		}
		return string(bytes.TrimRight(b, "\x00")), nil
	}
	return "", nil
}

// selfCheck proves on this thread that the restrictions are in effect before ffmpeg starts.
func selfCheck(denyProbe string) error {
	st, err := os.ReadFile("/proc/thread-self/status")
	if err != nil {
		return err
	}
	if v := statusField(string(st), "NoNewPrivs"); v != "1" {
		return fmt.Errorf("no_new_privs is %q on this thread, want 1", v)
	}
	if v := statusField(string(st), "Seccomp"); v != "2" {
		return fmt.Errorf("seccomp mode is %q on this thread, want 2", v)
	}
	fd, err := unix.Open(denyProbe, unix.O_RDONLY|unix.O_CLOEXEC, 0)
	if err == nil {
		_ = unix.Close(fd)
		return fmt.Errorf("%s opens inside the containment", denyProbe)
	}
	if !errors.Is(err, unix.EACCES) {
		return fmt.Errorf("%s: want EACCES, got %s", denyProbe, errnoName(err))
	}
	return nil
}

// statusField returns the value of one "Key:\tvalue" line of a /proc status file.
func statusField(status, key string) string {
	for _, line := range strings.Split(status, "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok && k == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// errnoName prints an errno by its name (EACCES), anything else as text.
func errnoName(err error) string {
	var e unix.Errno
	if errors.As(err, &e) {
		if n := unix.ErrnoName(e); n != "" {
			return n
		}
	}
	return err.Error()
}
