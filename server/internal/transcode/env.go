package transcode

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
)

// Every ffmpeg and ffprobe process of the server starts through newProcess and startProcess (concept 28,
// E-28-68 (b), 12 SM-55, RT-18, AK-L-349): a small environment without secrets and no core file.
// Arguments and behaviour of file playback stay as they were (AK-L-282); the full containment
// with file locks belongs to live TV only.

// envNames are the variables a child keeps by name.
var envNames = []string{"PATH", "LANG", "TZ"}

// hardwareEnvPrefixes are the variables of the hardware paths: the VA-API driver (LIBVA_DRIVER_NAME,
// LIBVA_DRIVERS_PATH), the NVIDIA container toolkit and CUDA (NVIDIA_VISIBLE_DEVICES,
// NVIDIA_DRIVER_CAPABILITIES, CUDA_VISIBLE_DEVICES), Intel's media SDK and oneVPL (MFX_*,
// ONEVPL_SEARCH_PATH), Mesa for AMD and DRI_PRIME, and the Vulkan loader of libplacebo (VK_*).
var hardwareEnvPrefixes = []string{"LIBVA_", "NVIDIA_", "CUDA_", "MFX_", "ONEVPL_", "VPL_", "DRI_", "MESA_", "RADV_", "AMD_", "VK_"}

// minimalEnv keeps of environ only PATH, LANG, TZ and the hardware variables. Everything else
// stays with the server: every SLOUCHCAT_* (API keys, SMTP password, bot token), http_proxy,
// https_proxy, no_proxy and all_proxy in any spelling, and HOME. Without HOME fontconfig finds
// no writable cache for burned-in text subtitles; it says so on stderr and scans the few fonts
// of the image on each start (about 45 ms), the picture is the same.
func minimalEnv(environ []string) []string {
	env := make([]string, 0, len(envNames)+4)
	for _, kv := range environ {
		name, _, ok := strings.Cut(kv, "=")
		if ok && keepEnv(name) {
			env = append(env, kv)
		}
	}
	return withCUDACache(env, environ)
}

// withCUDACache names the CUDA kernel cache that HOME pointed to before (HOME/.nv/ComputeCache, in
// the container /config/.nv): without it the CUDA filters (scale_cuda, tonemap_cuda) compile
// their kernels again on every start: the HDR e2e start with NVENC took 5.4 s instead of 3.6 s
// (29 November 2026). CUDA_CACHE_PATH is a hardware variable; HOME itself stays with the server.
func withCUDACache(env, environ []string) []string {
	home := ""
	for _, kv := range environ {
		name, value, _ := strings.Cut(kv, "=")
		switch name {
		case "CUDA_CACHE_PATH":
			return env
		case "HOME":
			home = value
		}
	}
	if home == "" {
		return env
	}
	return append(env, "CUDA_CACHE_PATH="+filepath.Join(home, ".nv", "ComputeCache"))
}

func keepEnv(name string) bool {
	if slices.Contains(envNames, name) {
		return true
	}
	return slices.ContainsFunc(hardwareEnvPrefixes, func(p string) bool { return strings.HasPrefix(name, p) })
}

// newProcess returns the command of an ffmpeg or ffprobe call with the minimal environment. It is
// the only place in the package that creates a process (CLAUDE.md rule 3); start it with startProcess,
// runProcess, processOutput or processCombinedOutput, never with the methods of exec.Cmd, or the core limit is missing
// (TestEveryProcessStartsThroughEnv).
func newProcess(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // G204: configured binary, argument list built by the callers in this package
	cmd.Env = minimalEnv(os.Environ())
	return cmd
}

// startMu serialises startProcess: the core limit of the server is lowered for the moment of one start.
var startMu sync.Mutex

// startProcess starts cmd with RLIMIT_CORE 0.
//
// Go cannot set a resource limit in the child between fork and exec (SysProcAttr has no rlimit,
// and there is no hook before exec), and prlimit(2) after Start leaves a window in which the new
// process runs with the old limit. A child inherits the limits of its parent at fork, and
// exec.Cmd.Start forks and executes synchronously (os.StartProcess, syscall.forkExec: it returns
// only after the child has called execve or failed). So start lowers the soft core limit of the
// server, starts the process and raises the limit again; the hard limit stays. startMu keeps two
// starts from restoring each other's value.
//
// Nothing else in the server starts a process past the mutex: os/exec is allowed only in this
// package (rule 3, forbidigo) and every start here goes through this function; the updater
// companion (cmd/updater) is a binary of its own; the restart of the server (cmd/slouchcat,
// syscall.Exec) replaces the process and does not fork. A process another package started in the
// moment of a start would inherit the lowered limit, which is harmless. The server itself only
// goes without a core file for the time of one start (Go writes none unless GOTRACEBACK=crash).
func startProcess(cmd *exec.Cmd) error {
	startMu.Lock()
	defer startMu.Unlock()
	var old syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_CORE, &old); err != nil {
		return fmt.Errorf("read core limit: %w", err)
	}
	if old.Cur != 0 {
		none := syscall.Rlimit{Cur: 0, Max: old.Max}
		if err := syscall.Setrlimit(syscall.RLIMIT_CORE, &none); err != nil {
			return fmt.Errorf("lower core limit: %w", err)
		}
		defer func() { _ = syscall.Setrlimit(syscall.RLIMIT_CORE, &old) }()
	}
	return cmd.Start()
}

// runProcess is cmd.Run through startProcess.
func runProcess(cmd *exec.Cmd) error {
	if err := startProcess(cmd); err != nil {
		return err
	}
	return cmd.Wait()
}

// processOutput is cmd.Output through startProcess; the callers set Stderr themselves.
func processOutput(cmd *exec.Cmd) ([]byte, error) {
	if cmd.Stdout != nil {
		return nil, errors.New("exec: Stdout already set")
	}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	err := runProcess(cmd)
	return stdout.Bytes(), err
}

// processCombinedOutput is cmd.CombinedOutput through startProcess.
func processCombinedOutput(cmd *exec.Cmd) ([]byte, error) {
	if cmd.Stdout != nil || cmd.Stderr != nil {
		return nil, errors.New("exec: Stdout or Stderr already set")
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := runProcess(cmd)
	return out.Bytes(), err
}
