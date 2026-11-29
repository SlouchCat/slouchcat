package transcode

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// AK-L-349 (concept 28, E-28-68 (b), 12 SM-55): a process started by the package sees only PATH,
// LANG, TZ and the hardware variables, none of SLOUCHCAT_*, the proxy variables or HOME, and its
// core limit is 0; the core limit of the server is unchanged afterwards.
func TestProcessGetsMinimalEnvironmentAndNoCore(t *testing.T) {
	kept := map[string]string{
		"LANG": "C.UTF-8", "TZ": "Europe/Zurich",
		"LIBVA_DRIVER_NAME": "iHD", "LIBVA_DRIVERS_PATH": "/usr/lib/jellyfin-ffmpeg/lib/dri",
		"NVIDIA_VISIBLE_DEVICES": "all", "NVIDIA_DRIVER_CAPABILITIES": "compute,video,utility",
		"CUDA_VISIBLE_DEVICES": "0", "MFX_IMPL": "hw", "ONEVPL_SEARCH_PATH": "/opt/vpl", "DRI_PRIME": "1",
		"VK_ICD_FILENAMES": "/usr/share/vulkan/icd.d/nvidia_icd.json",
	}
	dropped := []string{
		"SLOUCHCAT_TMDB_API_KEY", "SLOUCHCAT_SMTP_PASSWORD", "SLOUCHCAT_SANDBOX",
		"http_proxy", "HTTP_PROXY", "https_proxy", "HTTPS_PROXY", "no_proxy", "NO_PROXY", "all_proxy", "ALL_PROXY",
		"HOME", "LC_ALL",
	}
	for k, v := range kept {
		t.Setenv(k, v)
	}
	for _, k := range dropped {
		t.Setenv(k, "FAKE-"+k)
	}
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Fatal(err)
	}
	// The soft core limit of the test process may already be 0; raise it to the hard limit, so the
	// test proves that the child gets 0 from startProcess and not from its parent.
	var before syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_CORE, &before); err != nil {
		t.Fatal(err)
	}
	if before.Max == 0 {
		t.Fatal("hard core limit is 0; the test cannot tell the child's limit from the parent's")
	}
	raised := syscall.Rlimit{Cur: before.Max, Max: before.Max}
	if err := syscall.Setrlimit(syscall.RLIMIT_CORE, &raised); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Setrlimit(syscall.RLIMIT_CORE, &before) })
	before = raised

	ctx, cancel := context.WithCancel(t.Context())
	cmd := newProcess(ctx, sleep, "30")
	if err := startProcess(cmd); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		_ = cmd.Wait()
	})
	proc := "/proc/" + strconv.Itoa(cmd.Process.Pid)

	// Start returns when execve has closed the descriptors, a moment before the kernel has set up
	// the new environment: until then /proc/<pid>/environ reads empty.
	var raw []byte
	for deadline := time.Now().Add(5 * time.Second); len(raw) == 0 && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if raw, err = os.ReadFile(proc + "/environ"); err != nil {
			t.Fatal(err)
		}
	}
	env := map[string]string{}
	for kv := range strings.SplitSeq(strings.TrimRight(string(raw), "\x00"), "\x00") {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	if env["PATH"] != os.Getenv("PATH") {
		t.Errorf("PATH = %q, want the server's", env["PATH"])
	}
	for k, v := range kept {
		if env[k] != v {
			t.Errorf("%s = %q, want %q", k, env[k], v)
		}
	}
	// HOME stays with the server; only the CUDA kernel cache below it reaches the child.
	if home := os.Getenv("HOME"); home != "" && os.Getenv("CUDA_CACHE_PATH") == "" {
		if want := filepath.Join(home, ".nv", "ComputeCache"); env["CUDA_CACHE_PATH"] != want {
			t.Errorf("CUDA_CACHE_PATH = %q, want %q", env["CUDA_CACHE_PATH"], want)
		}
		delete(env, "CUDA_CACHE_PATH")
	}
	for k := range env {
		if k != "PATH" && kept[k] == "" {
			t.Errorf("child sees %s", k)
		}
	}

	limits, err := os.ReadFile(proc + "/limits")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^Max core file size\s+0\s`).Match(limits) {
		t.Errorf("core limit of the child is not 0:\n%s", limits)
	}
	var after syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_CORE, &after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Errorf("core limit of the server = %+v, want %+v", after, before)
	}
}

// The helpers keep the semantics of exec.Cmd: output returns stdout, combinedOutput both streams.
func TestProcessOutputHelpers(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	out, err := processOutput(newProcess(t.Context(), sh, "-c", "echo out; echo err >&2"))
	if err != nil || string(out) != "out\n" {
		t.Errorf("processOutput = %q, %v", out, err)
	}
	out, err = processCombinedOutput(newProcess(t.Context(), sh, "-c", "echo out; echo err >&2; exit 3"))
	var exit *exec.ExitError
	if !strings.Contains(string(out), "out") || !strings.Contains(string(out), "err") || !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Errorf("processCombinedOutput = %q, %v", out, err)
	}
	if err := runProcess(newProcess(t.Context(), sh, "-c", "exit 0")); err != nil {
		t.Errorf("runProcess: %v", err)
	}
}

// Every process of the package starts through env.go: no other file creates an exec.Cmd or
// starts one with its own methods, which would skip the minimal environment or the core limit.
func TestEveryProcessStartsThroughEnv(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	create := regexp.MustCompile(`exec\.Command(Context)?\(`)
	launch := regexp.MustCompile(`\b\w+\.(Start|Run|Output|CombinedOutput)\(\)`)
	for _, f := range files {
		if f == "env.go" || strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			code, _, _ := strings.Cut(line, "//")
			if create.MatchString(code) || launch.MatchString(code) {
				t.Errorf("%s:%d starts a process past newProcess and startProcess: %s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
	if !slices.Contains(files, "env.go") {
		t.Fatal("env.go not found")
	}
}

// The CUDA kernel cache keeps the place HOME gave it, without HOME reaching the child.
func TestMinimalEnvironmentKeepsTheCUDACache(t *testing.T) {
	got := minimalEnv([]string{"PATH=/usr/bin", "HOME=/config", "SLOUCHCAT_X=secret"})
	want := []string{"PATH=/usr/bin", "CUDA_CACHE_PATH=/config/.nv/ComputeCache"}
	if !slices.Equal(got, want) {
		t.Fatalf("minimalEnv = %q, want %q", got, want)
	}
	got = minimalEnv([]string{"HOME=/config", "CUDA_CACHE_PATH=/cache/cuda"})
	if want := []string{"CUDA_CACHE_PATH=/cache/cuda"}; !slices.Equal(got, want) {
		t.Fatalf("explicit cache: minimalEnv = %q, want %q", got, want)
	}
	if got := minimalEnv([]string{"PATH=/usr/bin"}); !slices.Equal(got, []string{"PATH=/usr/bin"}) {
		t.Fatalf("without HOME: minimalEnv = %q", got)
	}
}
