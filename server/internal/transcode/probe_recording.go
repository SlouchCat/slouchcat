package transcode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/ts"
)

const (
	// RecordingProbeBytes is how much of a recording ProbeRecording reads at most: the first bytes
	// from the first index entry on (concept 32 section 11.2, «die ersten Megabyte»). The caller
	// hands no more; enough for the tables and the first pictures of a broadcast.
	RecordingProbeBytes = 2 << 20
	// recordingProbeWait bounds one probe of a recording.
	recordingProbeWait = 30 * time.Second
	// recordingProbeOutput bounds what ffprobe may print (the JSON of format and streams).
	recordingProbeOutput = 1 << 20
)

// ProbeRecordingArgs is the argument list of the probe of a recording (concept 32 section 11.2,
// K32-S-12): the data comes over the pipe with a fixed input format, the only protocol is pipe, and
// ffprobe never sees a path or an address. Probe and analysis cover the whole input it gets.
func ProbeRecordingArgs() []string {
	size := fmt.Sprint(RecordingProbeBytes)
	return []string{
		"-hide_banner", "-v", "error",
		"-protocol_whitelist", "pipe",
		"-probesize", size, "-analyzeduration", "10000000",
		"-f", "mpegts",
		"-print_format", "json", "-show_format", "-show_streams",
		"-i", "pipe:0",
	}
}

// ProbeRecording probes the start of a recording with ffprobe, never with the library's call (Probe
// reads a path and inherits the server's environment): data goes to ffprobe's input after the
// process got the limits of the live calls (limitLive: open files and address space), with an empty
// environment and a new empty working folder below workRoot (the cache), removed again at the end.
// The result keeps no name: the container's tags, the stream titles and the size are dropped, so the
// probe stored at the recording carries neither a title nor the size of the data probed. The error names the
// exit status only, never what ffprobe printed about the content.
func (r Runner) ProbeRecording(ctx context.Context, workRoot string, data []byte) (Probe, error) {
	if r.FFprobePath == "" {
		return Probe{}, errors.New("ffprobe path is not configured")
	}
	if len(data) > RecordingProbeBytes {
		data = data[:RecordingProbeBytes]
	}
	ctx, cancel := context.WithTimeout(ctx, recordingProbeWait)
	defer cancel()
	dir, err := os.MkdirTemp(workRoot, "probe-")
	if err != nil {
		return Probe{}, fmt.Errorf("recording probe folder: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	cmd := exec.CommandContext(ctx, r.FFprobePath, ProbeRecordingArgs()...) //nolint:gosec // G204: configured binary, argument list from ProbeRecordingArgs
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = killGrace
	cmd.Env = []string{} // not nil: nil would hand ffprobe the server's environment
	cmd.Dir = dir
	out := &capWriter{max: recordingProbeOutput}
	cmd.Stdout = out
	cmd.Stderr = io.Discard
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return Probe{}, fmt.Errorf("ffprobe stdin: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return Probe{}, fmt.Errorf("start ffprobe: %w", err)
	}
	// The limits hold before the first byte of the recording reaches ffprobe.
	if err := limitLive(cmd.Process.Pid, true); err != nil {
		_ = cmd.Process.Kill()
		_ = stdin.Close()
		_ = cmd.Wait()
		return Probe{}, err
	}
	// ffprobe may stop reading once it knows enough; a broken pipe then is no failure.
	_, _ = io.Copy(stdin, bytes.NewReader(data))
	_ = stdin.Close()
	if err := cmd.Wait(); err != nil {
		return Probe{}, fmt.Errorf("ffprobe recording: %w", err)
	}
	if out.over {
		return Probe{}, errors.New("ffprobe recording: output too long")
	}
	p, err := ParseProbe(out.buf.Bytes())
	if err != nil {
		return Probe{}, err
	}
	if err := recordingStreamFields(out.buf.Bytes(), &p); err != nil {
		return Probe{}, err
	}
	if spsInterlaced(data) {
		for i := range p.Streams {
			if p.Streams[i].Type == "video" {
				p.Streams[i].Interlaced = true
				break
			}
		}
	}
	p.Format.Tags = nil
	p.Format.Size = 0
	p.Chapters = nil
	for i := range p.Streams {
		p.Streams[i].Title = "" // the language stays: the choice of the sound needs it
	}
	return p, nil
}

// spsInterlaced reports whether the SPS of the H.264 picture in data (a recording from an entry
// point on) allows interlaced pictures, as the live reception decides it (ts.Checker.Interlaced);
// false when no SPS is read.
func spsInterlaced(data []byte) bool {
	c := ts.NewChecker()
	for off := 0; off+ts.PacketSize <= len(data); off += ts.PacketSize {
		c.Feed(data[off : off+ts.PacketSize])
		if interlaced, known := c.Interlaced(); known {
			return interlaced
		}
	}
	return false
}

// capWriter keeps at most max bytes and notes whether more came; it takes everything, so the
// writer never sees a short write.
type capWriter struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (w *capWriter) Write(b []byte) (int, error) {
	keep := b
	if room := w.max - w.buf.Len(); room < len(b) {
		w.over = true
		keep = b[:max(room, 0)]
	}
	w.buf.Write(keep)
	return len(b), nil
}

// recordingStreamFields sets the PID and the field order of the streams of a recording's probe
// from ffprobe's output (id "0x100", field_order), which ParseProbe does not keep for the library.
func recordingStreamFields(raw []byte, p *Probe) error {
	var out struct {
		Streams []struct {
			Index      int    `json:"index"`
			ID         string `json:"id"`
			FieldOrder string `json:"field_order"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return fmt.Errorf("parse ffprobe output: %w", err)
	}
	for _, r := range out.Streams {
		for i := range p.Streams {
			if p.Streams[i].Index != r.Index {
				continue
			}
			if pid, err := strconv.ParseUint(r.ID, 0, 13); err == nil {
				p.Streams[i].PID = int(pid)
			}
			if p.Streams[i].Type == "video" && r.FieldOrder != "unknown" {
				p.Streams[i].FieldOrder = r.FieldOrder
			}
		}
	}
	return nil
}
