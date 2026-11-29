package contain

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// The test binary plays three roles. Started with Subcommand it is the launcher (the server
// binary in production); with testHullArg in front it is a launcher with a test hook; with
// childArg it is the contained program and runs one attempt (in production ffmpeg).
const (
	childArg    = "contain-test-child"
	testHullArg = "contain-test-hull" // contain-test-hull:<refuse part>|churn
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch arg := os.Args[1]; {
		case arg == childArg:
			os.Exit(runChild(os.Args[2:]))
		case arg == Subcommand:
			os.Exit(Run(os.Args[2:]))
		case strings.HasPrefix(arg, testHullArg+":"):
			switch mode := strings.TrimPrefix(arg, testHullArg+":"); mode {
			case "churn":
				testStep = churn()
			default:
				testRefuse = Part(mode)
			}
			os.Exit(Run(os.Args[3:]))
		}
	}
	os.Exit(m.Run())
}

// churn keeps the Go scheduler busy and yields between the steps of the launcher: without the
// thread lock the steps would land on different threads (measurement V-4: 3 and 16 of 200
// starts unrestricted).
func churn() func(string) {
	for range 8 {
		go func() {
			for {
				runtime.Gosched()
			}
		}()
	}
	return func(string) {
		// Wait for a goroutine that wakes up elsewhere: the waiter resumes on the waker's thread
		// unless it is locked to its own.
		done := make(chan struct{})
		go func() {
			time.Sleep(100 * time.Microsecond)
			close(done)
		}()
		<-done
		runtime.Gosched()
	}
}

// runChild is the contained program. It prints one line per attempt: the errno name, OK, or
// a value; a forbidden system call never returns (SIGSYS).
func runChild(args []string) int {
	if len(args) == 0 {
		return 2
	}
	say := func(err error) {
		if err == nil {
			fmt.Println("OK")
			return
		}
		fmt.Println(errnoName(err))
	}
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	switch args[0] {
	case "status":
		st, err := os.ReadFile("/proc/self/status")
		if err != nil {
			say(err)
			return 1
		}
		limit := func(r int) uint64 {
			var l unix.Rlimit
			_ = unix.Getrlimit(r, &l)
			return l.Max
		}
		var sig int
		_ = unix.Prctl(unix.PR_GET_PDEATHSIG, uintptr(unsafe.Pointer(&sig)), 0, 0, 0)
		fd, err := unix.Open(arg(1), unix.O_RDONLY, 0)
		if err == nil {
			_ = unix.Close(fd)
		}
		fmt.Printf("nnp=%s seccomp=%s core=%d nofile=%d fsize=%d nproc=%d pdeathsig=%d deny=%s\n",
			statusField(string(st), "NoNewPrivs"), statusField(string(st), "Seccomp"),
			limit(unix.RLIMIT_CORE), limit(unix.RLIMIT_NOFILE), limit(unix.RLIMIT_FSIZE),
			limit(unix.RLIMIT_NPROC), sig, okOr(err))
	case "env":
		fmt.Println(strings.Join(os.Environ(), "\n"))
	case "open":
		fd, err := unix.Open(arg(1), unix.O_RDONLY, 0)
		if err == nil {
			_ = unix.Close(fd)
		}
		say(err)
	case "open-write":
		fd, err := unix.Open(arg(1), unix.O_WRONLY, 0)
		if err == nil {
			_ = unix.Close(fd)
		}
		say(err)
	case "create":
		n, _ := strconv.Atoi(arg(2))
		f, err := os.OpenFile(arg(1), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err == nil {
			_, err = f.Write(make([]byte, n))
			_ = f.Close()
		}
		say(err)
	case "exec":
		say(unix.Exec(arg(1), []string{arg(1)}, nil))
	case "socket-udp":
		_, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_NONBLOCK, 0)
		say(err)
	case "socket-unix":
		_, err := unix.Socket(unix.AF_UNIX, unix.SOCK_STREAM, 0)
		say(err)
	case "connect":
		port, _ := strconv.Atoi(arg(1))
		fd, err := unix.Socket(unix.AF_INET, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
		if err == nil {
			err = unix.Connect(fd, &unix.SockaddrInet4{Port: port, Addr: [4]byte{127, 0, 0, 1}})
		}
		say(err)
	case "io_uring":
		var params [120]byte
		_, _, e := unix.Syscall(unix.SYS_IO_URING_SETUP, 1, uintptr(unsafe.Pointer(&params)), 0)
		say(errnoOrNil(e))
	case "ptrace":
		_, _, e := unix.Syscall(unix.SYS_PTRACE, unix.PTRACE_TRACEME, 0, 0)
		say(errnoOrNil(e))
	case "clone-newuser":
		_, _, e := unix.RawSyscall(unix.SYS_CLONE, unix.CLONE_NEWUSER|uintptr(unix.SIGCHLD), 0, 0)
		say(errnoOrNil(e))
	case "bpf":
		_, _, e := unix.Syscall(unix.SYS_BPF, 0, 0, 0)
		say(errnoOrNil(e))
	case "userfaultfd":
		_, _, e := unix.Syscall(unix.SYS_USERFAULTFD, 0, 0, 0)
		say(errnoOrNil(e))
	case "perf_event_open":
		_, _, e := unix.Syscall6(unix.SYS_PERF_EVENT_OPEN, 0, 0, ^uintptr(0), ^uintptr(0), 0, 0)
		say(errnoOrNil(e))
	case "clone3":
		_, _, e := unix.RawSyscall(unix.SYS_CLONE3, 0, 0, 0)
		say(errnoOrNil(e))
	case "fd":
		n, _ := strconv.Atoi(arg(1))
		var st unix.Stat_t
		say(unix.Fstat(n, &st))
	case "memfd":
		_, err := unix.MemfdCreate("x", unix.MFD_CLOEXEC)
		say(err)
	// The attacks on the parent (the server in production) pass values the parent has already:
	// should the filter let one through, the call changes nothing.
	case "prlimit-parent":
		cur, _ := strconv.ParseUint(arg(1), 10, 64)
		lim := unix.Rlimit{Cur: cur, Max: cur}
		say(unix.Prlimit(os.Getppid(), unix.RLIMIT_NOFILE, &lim, nil))
	case "prlimit-self":
		var a, b unix.Rlimit
		err := unix.Prlimit(0, unix.RLIMIT_NOFILE, nil, &a)
		if err == nil {
			err = unix.Prlimit(os.Getpid(), unix.RLIMIT_NOFILE, &a, &b)
		}
		say(err)
	case "setpriority-parent":
		nice, _ := strconv.Atoi(arg(1))
		say(unix.Setpriority(unix.PRIO_PROCESS, os.Getppid(), nice))
	case "setpriority-self":
		prio, err := unix.Getpriority(unix.PRIO_PROCESS, 0)
		if err == nil {
			err = unix.Setpriority(unix.PRIO_PROCESS, os.Getpid(), 20-prio)
		}
		say(err)
	case "sched-parent":
		var set unix.CPUSet
		say(unix.SchedGetaffinity(os.Getppid(), &set))
	case "sched-self":
		var set unix.CPUSet
		err := unix.SchedGetaffinity(0, &set)
		if err == nil {
			err = unix.SchedSetaffinity(os.Getpid(), &set)
		}
		say(err)
	case "tgkill-parent":
		say(unix.Tgkill(os.Getppid(), os.Getppid(), 0))
	case "tgkill-self":
		say(unix.Tgkill(os.Getpid(), unix.Gettid(), 0))
	case "prctl-pdeathsig":
		err := unix.Prctl(unix.PR_SET_PDEATHSIG, 0, 0, 0, 0)
		var sig int
		_ = unix.Prctl(unix.PR_GET_PDEATHSIG, uintptr(unsafe.Pointer(&sig)), 0, 0, 0)
		fmt.Printf("%s pdeathsig=%d\n", okOr(err), sig)
	case "prctl-name":
		say(unix.Prctl(unix.PR_SET_NAME, uintptr(unsafe.Pointer(&[]byte("contained\x00")[0])), 0, 0, 0))
	default:
		return 2
	}
	return 0
}

func okOr(err error) string {
	if err == nil {
		return "OK"
	}
	return errnoName(err)
}

func errnoOrNil(e unix.Errno) error {
	if e == 0 {
		return nil
	}
	return e
}

// requireLandlock fails the test with a clear message on a kernel without Landlock: the
// containment tests prove the restrictions and are never skipped (AK-L-341).
func requireLandlock(t *testing.T) {
	t.Helper()
	abi, err := landlockABI()
	if err != nil {
		t.Fatalf("Landlock is not available on this kernel (%v): the containment cannot be proven here; "+
			"run on a kernel with landlock in /sys/kernel/security/lsm (AK-L-341)", err)
	}
	t.Logf("Landlock ABI %d", abi)
}

type result struct {
	stdout, stderr string
	code           int
	signal         syscall.Signal
}

func (r result) String() string {
	return fmt.Sprintf("exit %d signal %v stdout %q stderr %q", r.code, r.signal, r.stdout, r.stderr)
}

// fixture is one host layout for the tests: a deny probe as /config/secret.key would be, outside
// every readable path.
type fixture struct {
	self   string
	secret string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(t.TempDir(), "config", "secret.key")
	if err := os.MkdirAll(filepath.Dir(secret), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secret, []byte("not-a-secret-test-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	return fixture{self: self, secret: secret}
}

// spec is a profile-transcode start of the child with attempt.
func (f fixture) spec(attempt ...string) Spec {
	return Spec{Profile: ProfileTranscode, FFmpeg: f.self, Args: append([]string{childArg}, attempt...), DenyProbe: f.secret}
}

// run starts the launcher with s; hullMode puts a test hook in front ("" for none).
func (f fixture) run(t *testing.T, s Spec, hullMode string, env ...string) result {
	t.Helper()
	r, err := f.start(s, hullMode, env...)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// start is run without the test, for goroutines.
func (f fixture) start(s Spec, hullMode string, env ...string) (result, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd, err := Command(ctx, f.self, s)
	if err != nil {
		return result{}, err
	}
	if hullMode != "" {
		cmd.Args = slices.Insert(cmd.Args, 1, testHullArg+":"+hullMode)
	}
	cmd.Env = append(cmd.Env, env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	r := result{stdout: strings.TrimSpace(stdout.String()), stderr: strings.TrimSpace(stderr.String())}
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		r.code = exit.ExitCode()
		if ws, ok := exit.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			r.signal = ws.Signal()
		}
	default:
		return result{}, err
	}
	return r, nil
}

func TestContainedProcessCarriesEveryRestriction(t *testing.T) {
	requireLandlock(t)
	f := newFixture(t)
	r := f.run(t, f.spec("status", f.secret), "")
	var parentNproc unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_NPROC, &parentNproc); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("nnp=1 seccomp=2 core=0 nofile=%d fsize=0 nproc=%d pdeathsig=%d deny=EACCES",
		maxOpenFiles, parentNproc.Max, unix.SIGKILL)
	if r.code != 0 || r.stdout != want {
		t.Fatalf("contained child: %v\nwant stdout %q", r, want)
	}
}

func TestContainedProcessGetsTheMinimalEnvironment(t *testing.T) {
	requireLandlock(t)
	f := newFixture(t)
	// Variables that reach the launcher anyway (a caller that set cmd.Env itself) stop there.
	r := f.run(t, f.spec("env"), "", "SLOUCHCAT_FAKE_SECRET=x", "http_proxy=http://proxy:3128",
		"no_proxy=localhost", "TZ=Europe/Zurich", "LIBVA_DRIVER_NAME=iHD")
	if r.code != 0 {
		t.Fatal(r)
	}
	got := strings.Split(r.stdout, "\n")
	want := []string{"PATH=" + minimalPath, "LANG=C.UTF-8", "TZ=Europe/Zurich", "LIBVA_DRIVER_NAME=iHD"}
	if !slices.Equal(got, want) {
		t.Fatalf("environment %q, want %q", got, want)
	}
}

func TestContainedProcessCannotReadWriteOrExecute(t *testing.T) {
	requireLandlock(t)
	f := newFixture(t)
	other := filepath.Join(t.TempDir(), "other")
	if err := os.WriteFile(other, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		attempt []string
		want    string
	}{
		{"read secret.key", []string{"open", f.secret}, "EACCES"},
		{"write secret.key", []string{"open-write", f.secret}, "EACCES"},
		{"read the server's /proc entry", []string{"open", "/proc/" + strconv.Itoa(os.Getpid()) + "/status"}, "EACCES"},
		{"read /proc/1", []string{"open", "/proc/1/cmdline"}, "EACCES"},
		{"read /etc/passwd", []string{"open", "/etc/passwd"}, "EACCES"},
		{"create a file in a temporary directory", []string{"create", filepath.Join(filepath.Dir(other), "new")}, "EACCES"},
		{"write a file in a temporary directory", []string{"open-write", other}, "EACCES"},
		{"execute another program", []string{"exec", "/bin/true"}, "EACCES"},
		{"read a system library", []string{"open", "/usr/bin/true"}, "OK"},
		{"read its own status", []string{"open", "/proc/self/status"}, "OK"},
		{"write /dev/null", []string{"open-write", "/dev/null"}, "OK"},
		{"clone3 falls back", []string{"clone3"}, "ENOSYS"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := f.run(t, f.spec(c.attempt...), "")
			if r.code != 0 || r.stdout != c.want {
				t.Fatalf("%v, want stdout %q", r, c.want)
			}
		})
	}
}

// The launcher marks every descriptor from 3 up close-on-exec: a file the server hands on without
// O_CLOEXEC (here through ExtraFiles, which clears the flag) does not reach the contained process.
func TestContainedProcessInheritsOnlyStdio(t *testing.T) {
	requireLandlock(t)
	f := newFixture(t)
	leak, err := os.Open(f.secret) // opened outside the containment, as the server could
	if err != nil {
		t.Fatal(err)
	}
	defer leak.Close()
	for fd, want := range map[string]string{"1": "OK", "2": "OK", "3": "EBADF", "4": "EBADF"} {
		cmd, err := Command(context.Background(), f.self, f.spec("fd", fd))
		if err != nil {
			t.Fatal(err)
		}
		cmd.ExtraFiles = []*os.File{leak, leak}
		var stdout bytes.Buffer
		cmd.Stdout = &stdout
		if err := cmd.Run(); err != nil || strings.TrimSpace(stdout.String()) != want {
			t.Errorf("fd %s: err %v, stdout %q, want %q", fd, err, stdout.String(), want)
		}
	}
}

func TestContainedProcessIsKilledForForbiddenCalls(t *testing.T) {
	requireLandlock(t)
	f := newFixture(t)
	for _, attempt := range []string{"socket-udp", "socket-unix", "connect", "io_uring", "ptrace", "clone-newuser",
		"bpf", "userfaultfd", "perf_event_open", "tgkill-parent"} {
		t.Run(attempt, func(t *testing.T) {
			r := f.run(t, f.spec(attempt, "80"), "")
			if r.signal != syscall.SIGSYS || r.stdout != "" {
				t.Fatalf("%v, want killed by SIGSYS before any output", r)
			}
		})
	}
}

// The contained process runs with the UID of the server; without the argument checks of the
// filter it could lower the server's limits, renice it or signal it (review of stage 0, findings
// 1 and 2). Each attack targets the parent, here the test process; the same call on the own
// process works.
func TestContainedProcessCannotReachTheServer(t *testing.T) {
	requireLandlock(t)
	f := newFixture(t)
	var nofile unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_NOFILE, &nofile); err != nil {
		t.Fatal(err)
	}
	prio, err := unix.Getpriority(unix.PRIO_PROCESS, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		attempt []string
		want    string
	}{
		{"prlimit64 on the parent", []string{"prlimit-parent", strconv.FormatUint(nofile.Cur, 10)}, "EPERM"},
		{"setpriority on the parent", []string{"setpriority-parent", strconv.Itoa(20 - prio)}, "EPERM"},
		{"sched_getaffinity of the parent", []string{"sched-parent"}, "EPERM"},
		{"PR_SET_PDEATHSIG 0", []string{"prctl-pdeathsig"}, "EPERM pdeathsig=" + strconv.Itoa(int(unix.SIGKILL))},
		{"memfd_create", []string{"memfd"}, "ENOSYS"},
		{"prlimit64 on itself", []string{"prlimit-self"}, "OK"},
		{"setpriority on itself", []string{"setpriority-self"}, "OK"},
		{"sched_*affinity on itself", []string{"sched-self"}, "OK"},
		{"tgkill into itself", []string{"tgkill-self"}, "OK"},
		{"PR_SET_NAME", []string{"prctl-name"}, "OK"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := f.run(t, f.spec(c.attempt...), "")
			if r.code != 0 || r.stdout != c.want {
				t.Fatalf("%v, want stdout %q", r, c.want)
			}
		})
	}
	var after unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_NOFILE, &after); err != nil || after != nofile {
		t.Fatalf("parent RLIMIT_NOFILE %+v after the attacks, was %+v (%v)", after, nofile, err)
	}
}

func TestContainedProcessWritesOnlyInItsOutputDirectory(t *testing.T) {
	requireLandlock(t)
	f := newFixture(t)
	out := t.TempDir()
	s := f.spec("create", filepath.Join(out, "segment.ts"), "1000")
	s.OutputDir, s.MaxFileSize = out, 1000
	if r := f.run(t, s, ""); r.code != 0 || r.stdout != "OK" {
		t.Fatalf("write within the size limit: %v", r)
	}
	s.Args = []string{childArg, "create", filepath.Join(out, "big.ts"), "1001"}
	if r := f.run(t, s, ""); r.code != 0 || r.stdout != "EFBIG" {
		t.Fatalf("write beyond the size limit: %v, want EFBIG", r)
	}
	s.Args = []string{childArg, "create", filepath.Join(filepath.Dir(f.secret), "new.key"), "1"}
	if r := f.run(t, s, ""); r.code != 0 || r.stdout != "EACCES" {
		t.Fatalf("write outside the output directory: %v, want EACCES", r)
	}
}

func TestForwarderConnectsOnlyToItsPort(t *testing.T) {
	requireLandlock(t)
	if abi, _ := landlockABI(); abi < 4 {
		t.Fatalf("Landlock ABI %d has no TCP rules; the forwarder profile needs ABI 4 (Linux 6.7)", abi)
	}
	f := newFixture(t)
	listen := func() (*net.TCPListener, uint16) {
		l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = l.Close() })
		return l, uint16(l.Addr().(*net.TCPAddr).Port)
	}
	_, allowed := listen()
	_, other := listen()
	s := f.spec("connect", strconv.Itoa(int(allowed)))
	s.Profile, s.TCPPort = ProfileForwarder, allowed
	if r := f.run(t, s, ""); r.code != 0 || r.stdout != "OK" {
		t.Fatalf("connect to the allowed port: %v", r)
	}
	s.Args = []string{childArg, "connect", strconv.Itoa(int(other))}
	if r := f.run(t, s, ""); r.code != 0 || r.stdout != "EACCES" {
		t.Fatalf("connect to another port: %v, want EACCES", r)
	}
	s.Args = []string{childArg, "socket-udp"}
	if r := f.run(t, s, ""); r.signal != syscall.SIGSYS {
		t.Fatalf("UDP socket: %v, want SIGSYS", r)
	}
	s.Args = []string{childArg, "socket-unix"}
	if r := f.run(t, s, ""); r.signal != syscall.SIGSYS {
		t.Fatalf("unix socket: %v, want SIGSYS", r)
	}
}

func TestLauncherAbortsWhenAPartIsMissing(t *testing.T) {
	requireLandlock(t)
	f := newFixture(t)
	for _, part := range []Part{PartLandlock, PartSeccomp} {
		t.Run(string(part), func(t *testing.T) {
			r := f.run(t, f.spec("status", f.secret), string(part))
			got, _, ok := ParseAbort([]byte(r.stderr))
			if r.code != ExitAbort || !ok || got != part || r.stdout != "" {
				t.Fatalf("%v, want exit %d with abort part=%s and no child output", r, ExitAbort, part)
			}
		})
	}
	t.Run("deny probe readable", func(t *testing.T) {
		s := f.spec("status", f.secret)
		s.Inputs = []string{f.secret} // a caller that hands secret.key over as an input
		r := f.run(t, s, "")
		if got, _, ok := ParseAbort([]byte(r.stderr)); r.code != ExitAbort || !ok || got != PartSelfCheck || r.stdout != "" {
			t.Fatalf("%v, want abort part=selfcheck", r)
		}
	})
	t.Run("deny probe missing", func(t *testing.T) {
		s := f.spec("status", f.secret)
		s.DenyProbe = filepath.Join(filepath.Dir(f.secret), "missing.key")
		r := f.run(t, s, "")
		if got, _, ok := ParseAbort([]byte(r.stderr)); r.code != ExitAbort || !ok || got != PartSelfCheck || r.stdout != "" {
			t.Fatalf("%v, want abort part=selfcheck", r)
		}
	})
}

func TestCheckReportsTheMissingPart(t *testing.T) {
	requireLandlock(t)
	f := newFixture(t)
	for _, part := range []Part{PartLandlock, PartSeccomp} {
		cmd, err := Command(context.Background(), f.self, f.spec("status", f.secret))
		if err != nil {
			t.Fatal(err)
		}
		cmd.Args = slices.Insert(cmd.Args, 1, testHullArg+":"+string(part))
		if st := probe(cmd); st.Available || st.Reason != part || st.Detail == "" {
			t.Errorf("refused %s: status %+v", part, st)
		}
	}
	cmd, err := Command(context.Background(), f.self, f.spec("status", f.secret))
	if err != nil {
		t.Fatal(err)
	}
	if st := probe(cmd); !st.Available {
		t.Fatalf("full containment: status %+v, want available", st)
	}
	cmd, err = Command(context.Background(), f.self, f.spec("socket-udp"))
	if err != nil {
		t.Fatal(err)
	}
	if st := probe(cmd); st.Available || st.Reason != PartTarget || !strings.Contains(st.Detail, "bad system call") {
		t.Fatalf("target killed: status %+v, want reason target with the signal", st)
	}
}

// Without runtime.LockOSThread in Run, 143 of 200 such starts aborted or started unrestricted
// (local negative control, 29 November 2026); with it, none.
func TestParallelStartsAreAllContained(t *testing.T) {
	requireLandlock(t)
	f := newFixture(t)
	const starts = 100
	want := "nnp=1 seccomp=2"
	var wg sync.WaitGroup
	errs := make(chan string, starts)
	for i := range starts {
		wg.Go(func() {
			// Every start runs a launcher whose scheduler is kept busy between the steps.
			r, err := f.start(f.spec("status", f.secret), "churn")
			if err != nil {
				errs <- fmt.Sprintf("start %d: %v", i, err)
				return
			}
			if r.code != 0 || !strings.HasPrefix(r.stdout, want) || !strings.HasSuffix(r.stdout, "deny=EACCES") {
				errs <- fmt.Sprintf("start %d: %v", i, r)
			}
		})
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

// The NVIDIA devices (stage 1a addendum for NVENC, AK-L-070 hardware part): each device file the
// host has gets read, write and ioctl; without an NVIDIA GPU there is none. Whether NVENC runs
// inside the containment is not provable without the hardware (M-25).
func TestPolicyGrantsTheNVIDIADevices(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"nvidiactl", "nvidia0", "nvidia-uvm"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := nvidiaDeviceGlob
	nvidiaDeviceGlob = filepath.Join(dir, "nvidia*")
	t.Cleanup(func() { nvidiaDeviceGlob = old })
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	pol, err := policyFor(launch{Spec: Spec{Profile: ProfileTranscode}, Target: self, PPID: os.Getppid()})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range pol.rules {
		if strings.HasPrefix(r.path, dir) {
			if r.access != accessDevice || !r.optional {
				t.Errorf("%s: access %#x optional %v, want the device rights", r.path, r.access, r.optional)
			}
			got = append(got, filepath.Base(r.path))
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"nvidia-uvm", "nvidia0", "nvidiactl"}) {
		t.Fatalf("NVIDIA rules %v", got)
	}
	nvidiaDeviceGlob = filepath.Join(dir, "none*")
	if pol, _ := policyFor(launch{Spec: Spec{Profile: ProfileTranscode}, Target: self, PPID: os.Getppid()}); slices.ContainsFunc(pol.rules, func(r pathRule) bool { return strings.HasPrefix(r.path, dir) }) {
		t.Fatal("rules for NVIDIA devices on a host without them")
	}
}
