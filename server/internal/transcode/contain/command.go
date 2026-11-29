package contain

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// Command wraps a live ffmpeg start into a launcher call: self is the absolute path of the server
// binary, s the ffmpeg start. The command runs `self sandbox-exec <flags> -- <ffmpeg> <args>`
// with an argument list, never a shell, and with MinimalEnv of the server's environment. The
// caller wires stdin, stdout and stderr and starts it; the process keeps its PID when the launcher
// replaces itself with ffmpeg, so cancelling ctx stops ffmpeg. PR_SET_PDEATHSIG, which the
// launcher sets, fires when the thread that started it ends: the server must not start it from a
// goroutine that exits while locked to its thread (none does today).
func Command(ctx context.Context, self string, s Spec) (*exec.Cmd, error) {
	if !filepath.IsAbs(self) {
		return nil, fmt.Errorf("contain: server binary %q is not an absolute path", self)
	}
	target, err := resolveFFmpeg(s.FFmpeg)
	if err != nil {
		return nil, err
	}
	l := launch{Spec: s, Target: target, PPID: os.Getpid()}
	if err := l.validate(); err != nil {
		return nil, fmt.Errorf("contain: %w", err)
	}
	cmd := exec.CommandContext(ctx, self, append([]string{Subcommand}, l.encode()...)...) //nolint:gosec // G204: the server's own binary, an argument list built from a validated Spec
	cmd.Env = MinimalEnv(os.Environ())
	return cmd, nil
}

// resolveFFmpeg finds the ffmpeg binary and returns its real path: Landlock grants execute on that
// file, not on a symbolic link to it.
func resolveFFmpeg(name string) (string, error) {
	if name == "" {
		return "", errors.New("contain: no ffmpeg binary")
	}
	p, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("contain: ffmpeg: %w", err)
	}
	if p, err = filepath.Abs(p); err != nil {
		return "", fmt.Errorf("contain: ffmpeg: %w", err)
	}
	if p, err = filepath.EvalSymlinks(p); err != nil {
		return "", fmt.Errorf("contain: ffmpeg: %w", err)
	}
	return p, nil
}

// Status is whether live ffmpeg can run contained on this host. Without it no live ffmpeg starts:
// no live transcode, no probe (E-28-04 (b)); there is no way to allow it anyway.
type Status struct {
	Available bool
	// Reason is the part that failed when not available, for example PartLandlock on a kernel
	// without Landlock in its LSM list.
	Reason Part
	// Detail is the launcher's own message, for example
	// "landlock_create_ruleset(VERSION): EOPNOTSUPP". It names no source address.
	Detail string
}

// CheckOptions are the inputs of Check.
type CheckOptions struct {
	Self      string        // absolute path of the server binary
	FFmpeg    string        // the configured ffmpeg binary
	DenyProbe string        // <config>/secret.key
	Timeout   time.Duration // 0 means 10 s
}

// checkArgs are the ffmpeg arguments of Check: a short conversion from a generated source to the
// null muxer, with encoders and filters every ffmpeg build has (mpeg2video, aac) and two threads,
// so the allow list meets threads, the filter graph and an encoder, not only the start of ffmpeg.
var checkArgs = []string{
	"-nostdin", "-hide_banner", "-loglevel", "error",
	"-f", "lavfi", "-i", "testsrc=size=64x64:rate=10", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000",
	"-t", "1", "-threads", "2", "-c:v", "mpeg2video", "-c:a", "aac", "-f", "null", "-",
}

// Check runs the launcher once with the real ffmpeg and checkArgs under the profile transcode and
// reports whether every part of the containment took effect and ffmpeg converts inside it. The
// server calls it once at start; the server process itself is never restricted by it.
func Check(ctx context.Context, o CheckOptions) Status {
	if !Supported {
		return Status{Reason: PartPlatform, Detail: "containment needs linux/amd64, this is " + runtime.GOOS + "/" + runtime.GOARCH}
	}
	if _, err := resolveFFmpeg(o.FFmpeg); err != nil {
		return Status{Reason: PartFFmpeg, Detail: err.Error()}
	}
	if o.Timeout == 0 {
		o.Timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	cmd, err := Command(ctx, o.Self, Spec{
		Profile: ProfileTranscode, FFmpeg: o.FFmpeg, DenyProbe: o.DenyProbe,
		Args: checkArgs,
	})
	if err != nil {
		return Status{Reason: PartArgs, Detail: err.Error()}
	}
	return probe(cmd)
}

// probe runs a launcher command and classifies the outcome.
func probe(cmd *exec.Cmd) Status {
	stderr := &limitedBuffer{max: 4096}
	cmd.Stdout, cmd.Stderr = io.Discard, stderr
	err := cmd.Run()
	if err == nil {
		return Status{Available: true}
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return Status{Reason: PartStart, Detail: err.Error()}
	}
	if part, detail, ok := ParseAbort(stderr.Bytes()); ok && exit.ExitCode() == ExitAbort {
		return Status{Reason: part, Detail: detail}
	}
	// The launcher got through to ffmpeg, which then failed: a seccomp allow list too narrow for
	// this ffmpeg build shows up here as SIGSYS.
	detail := exit.String()
	if ws, ok := exit.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		detail = "ffmpeg killed by " + ws.Signal().String()
	}
	if first, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n"); first != "" {
		detail += ": " + first
	}
	return Status{Reason: PartTarget, Detail: detail}
}

// limitedBuffer keeps the first max bytes written to it and drops the rest.
type limitedBuffer struct {
	bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.max - b.Len(); room > 0 {
		b.Buffer.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}
