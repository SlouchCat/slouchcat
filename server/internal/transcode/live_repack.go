package transcode

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// LiveRepack is one running repack «HLS-fMP4 → TS» (LiveRepackArgs, concept 31 section 5.3) of an
// HLS source: Write feeds the init part and the fragments, TS reads the MPEG-TS. It has the same
// confinement as the conversion (S-11): pipes only, an empty environment, a new empty working
// folder, the limits of limitLive.
type LiveRepack struct {
	ctx    context.Context
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *liveTSReader
	stderr *tailWriter
	dir    string
	exited chan struct{} // closed when cmd.Wait returned
	err    error         // of cmd.Wait, written before exited closes

	closeOnce sync.Once
	closeErr  error
}

// StartLiveRepack starts the repack in a new empty folder below workRoot (the cache; removed again
// by Close). Canceling ctx stops ffmpeg.
func (r Runner) StartLiveRepack(ctx context.Context, workRoot string, log *slog.Logger) (*LiveRepack, error) {
	if r.FFmpegPath == "" {
		return nil, errors.New("ffmpeg path is not configured")
	}
	dir, err := os.MkdirTemp(workRoot, "live-")
	if err != nil {
		return nil, fmt.Errorf("live repack folder: %w", err)
	}
	// An own pipe for the output, not StdoutPipe: Wait would close its reading end and drop what
	// ffmpeg wrote last; this one ends with EOF once ffmpeg ended and the rest is read.
	outR, outW, err := os.Pipe()
	if err != nil {
		_ = os.Remove(dir)
		return nil, fmt.Errorf("repack pipe: %w", err)
	}
	cmd := exec.CommandContext(ctx, r.FFmpegPath, LiveRepackArgs()...) //nolint:gosec // G204: configured binary, argument list from LiveRepackArgs
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = killGrace
	cmd.Env = []string{} // not nil: nil would hand ffmpeg the server's environment (S-11)
	cmd.Dir = dir
	cmd.Stdout = outW
	stderr := &tailWriter{}
	cmd.Stderr = stderr
	fail := func(err error) (*LiveRepack, error) {
		_ = outR.Close()
		_ = outW.Close()
		_ = os.Remove(dir)
		return nil, err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fail(fmt.Errorf("ffmpeg stdin: %w", err))
	}
	if err := cmd.Start(); err != nil {
		return fail(fmt.Errorf("start ffmpeg: %w", err))
	}
	_ = outW.Close() // ffmpeg holds its copy
	if err := limitLive(cmd.Process.Pid, true); err != nil {
		_ = cmd.Process.Kill()
		_ = stdin.Close()
		_ = cmd.Wait()
		_ = outR.Close()
		_ = os.Remove(dir)
		return nil, err
	}
	deprioritize(cmd.Process.Pid, log)
	p := &LiveRepack{ctx: ctx, cmd: cmd, stdin: stdin, stdout: &liveTSReader{f: outR}, stderr: stderr, dir: dir,
		exited: make(chan struct{})}
	go func() {
		p.err = cmd.Wait()
		close(p.exited)
	}()
	return p, nil
}

// Write feeds the init part or fragments to ffmpeg.
func (p *LiveRepack) Write(b []byte) (int, error) {
	n, err := p.stdin.Write(b)
	if err != nil {
		return n, fmt.Errorf("write to ffmpeg: %w", err)
	}
	return n, nil
}

// TS is the MPEG-TS ffmpeg writes; it must be read on, or ffmpeg stops. It ends with io.EOF after
// ffmpeg ended, also after Close, once the rest is read.
func (p *LiveRepack) TS() io.Reader { return p.stdout }

// Close closes ffmpeg's input, so it flushes and exits, waits for it (killing it liveCloseWait
// later), removes the working folder and returns the exit error with the tail of its error
// output; nil after a clean end or a cancelled context. The reader of TS must read on until EOF.
func (p *LiveRepack) Close() error {
	p.closeOnce.Do(func() {
		_ = p.stdin.Close()
		t := time.NewTimer(liveCloseWait)
		defer t.Stop()
		killed := false
		select {
		case <-p.exited:
		case <-t.C:
			killed = true
			_ = p.cmd.Process.Kill()
			<-p.exited
		}
		_ = os.RemoveAll(p.dir) // the repack's own working folder in the cache
		switch {
		case killed:
			p.closeErr = fmt.Errorf("ffmpeg live repack killed %v after its input closed: %s", liveCloseWait, p.stderr.String())
		case p.err != nil && p.ctx.Err() == nil:
			p.closeErr = fmt.Errorf("ffmpeg live repack: %w: %s", p.err, p.stderr.String())
		}
	})
	return p.closeErr
}

// liveTSReader reads the TS output pipe of a live ffmpeg (repack, conversion) and closes it at its
// end.
type liveTSReader struct {
	f    *os.File
	once sync.Once
}

func (r *liveTSReader) Read(b []byte) (int, error) {
	n, err := r.f.Read(b)
	if err != nil {
		r.once.Do(func() { _ = r.f.Close() })
		if !errors.Is(err, io.EOF) {
			err = fmt.Errorf("ffmpeg live output: %w", err)
		}
	}
	return n, err
}
