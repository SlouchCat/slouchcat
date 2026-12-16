package live

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/compat"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// echoProc is the fake runner's conversion process: it hands its input on as its MPEG-TS output
// (the second reception gets the channel's packets back) and makes an fMP4 segment of every
// segBytes of input, after the init part. crash ends it like an ffmpeg that dies.
type echoProc struct {
	in      transcode.LiveCompatInput
	tsR     *io.PipeReader
	tsW     *io.PipeWriter
	segs    chan transcode.LiveSegment
	ended   chan struct{}
	endOnce sync.Once

	mu       sync.Mutex
	closeErr error
	written  int
	cut      int // input bytes since the last segment
	inited   bool
	closed   bool
}

const segBytes = 32 << 10

func newEchoProc(in transcode.LiveCompatInput) *echoProc {
	r, w := io.Pipe()
	return &echoProc{in: in, tsR: r, tsW: w, segs: make(chan transcode.LiveSegment, 64), ended: make(chan struct{})}
}

func (p *echoProc) Write(b []byte) (int, error) {
	select {
	case <-p.ended:
		return 0, errors.New("process ended")
	default:
	}
	if _, err := p.tsW.Write(b); err != nil {
		return 0, err
	}
	p.mu.Lock()
	p.written += len(b)
	p.cut += len(b)
	var out []transcode.LiveSegment
	if !p.inited {
		p.inited = true
		out = append(out, transcode.LiveSegment{Init: true, Data: []byte("init")})
	}
	if p.cut >= segBytes {
		p.cut = 0
		out = append(out, transcode.LiveSegment{Independent: true, Data: []byte(fmt.Sprintf("moof-%d", p.written)), Duration: time.Second})
	}
	p.mu.Unlock()
	for _, s := range out {
		select {
		case p.segs <- s:
		default: // a reader that falls behind loses segments, as the window would
		}
	}
	return len(b), nil
}

func (p *echoProc) TS() io.Reader { return p.tsR }

func (p *echoProc) Next() (transcode.LiveSegment, error) {
	select {
	case s := <-p.segs:
		return s, nil
	case <-p.ended:
		return transcode.LiveSegment{}, io.EOF
	}
}

func (p *echoProc) finish(err error) {
	p.endOnce.Do(func() {
		p.mu.Lock()
		p.closeErr = err
		p.mu.Unlock()
		close(p.ended)
		_ = p.tsW.CloseWithError(io.EOF)
	})
}

func (p *echoProc) Close() error {
	p.finish(nil)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	return p.closeErr
}

func (p *echoProc) crash() { p.finish(errors.New("exit status 1")) }

func (p *echoProc) isClosed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closed
}

func (p *echoProc) bytesIn() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.written
}

// fakeRunner starts echo processes and counts them (plan K1-12: the forms with a fake runner).
type fakeRunner struct {
	mu    sync.Mutex
	procs []*echoProc
}

func (f *fakeRunner) start(ctx context.Context, in transcode.LiveCompatInput) (compat.Process, error) {
	p := newEchoProc(in)
	context.AfterFunc(ctx, func() { p.finish(nil) })
	f.mu.Lock()
	f.procs = append(f.procs, p)
	f.mu.Unlock()
	return p, nil
}

func (f *fakeRunner) starts() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.procs)
}

func (f *fakeRunner) last() *echoProc {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.procs[len(f.procs)-1]
}

// setFormats stores learned formats of channels as a reception would and loads the catalog.
func (e *env) setFormats(formats string, ids ...int64) {
	e.t.Helper()
	for _, id := range ids {
		if _, err := e.db.Write.ExecContext(e.t.Context(), `UPDATE live_channels SET formats = ? WHERE id = ?`, formats, id); err != nil {
			e.t.Fatal(err)
		}
	}
	if err := e.s.reload(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
}

// TestFormPick is table 11.4 with plan B.23: without codecs or without learned formats the
// original; a picture the device does not name is 415 (no picture conversion before package 9);
// sound the device decodes in any track is the original, otherwise «Kompatibel» if it decodes AAC.
func TestFormPick(t *testing.T) {
	for _, tc := range []struct {
		device  string // "-": no query codecs
		channel string // "-": formats not learned
		want    string
	}{
		{"-", "mpeg2,mp2", "original"},
		{"h264", "-", "original"},
		{"h264,aac", "h264,aac", "original"},
		{"h264,aac", "h264,ac3", "compatible"},
		{"h264,aac,ac3", "h264,ac3", "original"},
		{"h264,aac", "h264,mp2,ac3", "compatible"},
		{"h264,mp2", "h264,ac3,mp2", "original"},
		{"h264,aac", "mpeg2,mp2", "415"},
		{"h264,aac", "hevc,aac", "415"},
		{"hevc,aac", "hevc,eac3", "compatible"},
		{"h264", "h264,ac3", "415"},
		{"h264", "h264", "original"},
		{"aac", "aac", "original"},
		{"aac", "mp2", "compatible"},
		{"", "h264,aac", "415"},
		{"x,y", "h264,aac", "415"},
		{"h264,aac", "", "original"},
	} {
		var device, channel []string
		has := tc.device != "-"
		if has {
			device = strings.Split(tc.device, ",")
		}
		if tc.channel != "-" {
			channel = []string{}
			if tc.channel != "" {
				channel = strings.Split(tc.channel, ",")
			}
		}
		f, err := pickForm(device, has, channel)
		got := map[form]string{formOriginal: "original", formCompatible: "compatible"}[f]
		if err != nil {
			got = "415"
			if !errors.Is(err, model.ErrLiveNotPlayable) {
				got = err.Error()
			}
		}
		if got != tc.want {
			t.Errorf("device %q, channel %q: %s, want %s", tc.device, tc.channel, got, tc.want)
		}
	}
}

// TestFormLearned (plan B.23): the first reception stores the formats of the programme tables;
// before that a device with codecs gets the original, afterwards the form follows from them: no
// AAC decoder is 415, a picture it does not name is 415, both named is the original without a
// process.
func TestFormLearned(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &fakeRunner{}
		e := newEnv(t, false, WithCompat(run.start))
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 3, 1, 1)[0]
		f := e.fetch(viewerSession(1, 1, 10), ch, "?", "codecs=h264")
		f.waitData(t)
		f.stop(t)
		settle()
		got, err := e.s.ListAdminChannels(t.Context(), model.LiveAdminChannelFilter{})
		if err != nil || len(got) != 1 || fmt.Sprint(got[0].Formats) != "[h264 aac]" {
			t.Fatalf("learned %+v %v", got, err)
		}
		for _, codecs := range []string{"codecs=h264", "codecs=mpeg2,aac"} {
			if err := e.refused(viewerSession(1, 1, 10), ch, "?", codecs); !errors.Is(err, model.ErrLiveNotPlayable) {
				t.Errorf("%s: %v, want ErrLiveNotPlayable", codecs, err)
			}
		}
		f = e.fetch(viewerSession(1, 1, 10), ch, "?", "codecs=h264,aac")
		f.waitData(t)
		f.stop(t)
		if run.starts() != 0 {
			t.Fatalf("%d conversions for devices that need none", run.starts())
		}
	})
}

// TestCompatServesConvertedTS (5.5, F-15): a device without the sound decoder gets the TS of the
// conversion, one process per channel for all its viewers, fed from the ring of the original
// reception; a device with the decoder gets the original at the same time. The conversion lingers
// after its last viewer like a reception and then ends; the original goes on.
func TestCompatServesConvertedTS(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &fakeRunner{}
		e := newEnv(t, false, WithCompat(run.start))
		e.sound = livetest.TypeAC3
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 3, 1, 1)[0]
		e.setFormats(`["h264","ac3"]`, ch)
		linger := 5 // below the 60 s of the recheck, which does not know these sessions
		if _, err := e.s.UpdateSettings(t.Context(), model.LiveSettingsInput{LingerSeconds: &linger}); err != nil {
			t.Fatal(err)
		}
		a := e.fetch(viewerSession(1, 1, 10), ch, "?", "codecs=h264,aac")
		a.waitData(t)
		b := e.fetch(viewerSession(2, 2, 20), ch, "?", "codecs=h264,aac")
		b.waitData(t)
		orig := e.fetch(viewerSession(3, 3, 30), ch, "?", "codecs=h264,ac3")
		orig.waitData(t)
		if run.starts() != 1 || run.last().in.Video != "h264" || run.last().bytesIn() == 0 || e.opens() != 1 {
			t.Fatalf("%d conversions, %d connections", run.starts(), e.opens())
		}
		a.stop(t)
		b.stop(t)
		settle()
		if run.last().isClosed() {
			t.Fatal("the conversion ended without its linger")
		}
		time.Sleep(time.Duration(linger) * time.Second)
		settle()
		if !run.last().isClosed() {
			t.Fatal("the conversion runs on after its linger")
		}
		select {
		case err := <-orig.done:
			t.Fatalf("the original viewer ended with the conversion: %v", err)
		default:
		}
		orig.stop(t)
	})
}

// TestCompatCrash (5.5, K31-S-11): a crash of the conversion ends only the fetches of its form;
// the device fetches again and gets the restarted process. After more than three crashes in a
// minute the conversion is disturbed and ends; the original viewer is untouched all along.
func TestCompatCrash(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &fakeRunner{}
		e := newEnv(t, false, WithCompat(run.start))
		e.sound = livetest.TypeMP2
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 3, 1, 1)[0]
		e.setFormats(`["h264","mp2"]`, ch)
		orig := e.fetch(viewerSession(3, 3, 30), ch)
		orig.waitData(t)
		conv := e.fetch(viewerSession(1, 1, 10), ch, "?", "codecs=h264,aac")
		conv.waitData(t)
		run.last().crash()
		if err := <-conv.done; err != nil {
			t.Fatalf("the fetch of the crashed form: %v", err)
		}
		settle()
		if run.starts() != 2 {
			t.Fatalf("%d processes after a crash, want a restart", run.starts())
		}
		conv = e.fetch(viewerSession(1, 1, 10), ch, "?", "codecs=h264,aac")
		conv.waitData(t)
		for range compat.MaxRestarts {
			run.last().crash()
			settle()
		}
		if err := <-conv.done; err != nil {
			t.Fatalf("the fetch of the disturbed form: %v", err)
		}
		e.s.mu.Lock()
		running, pr := len(e.s.convs), e.s.srcs[e.s.channelOf(ch).sourceID].problem
		e.s.mu.Unlock()
		if running != 0 || pr != problemConversionFailed {
			t.Fatalf("after %d crashes: %d conversions, problem %q", compat.MaxRestarts+1, running, pr)
		}
		before := len(orig.d.bytes())
		settle()
		time.Sleep(time.Second)
		select {
		case err := <-orig.done:
			t.Fatalf("the original viewer ended: %v", err)
		default:
		}
		if len(orig.d.bytes()) <= before || e.opens() != 1 {
			t.Fatalf("the original stalled or reconnected (%d connections)", e.opens())
		}
		orig.stop(t)
	})
}

// TestConversionLimit (plan B.24, N-10): a new conversion beyond live.max_conversions is 409
// live_conversions_busy before any reception opens; a server without the conversion answers 415.
func TestConversionLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &fakeRunner{}
		e := newEnv(t, false, WithCompat(run.start))
		e.sound = livetest.TypeAC3
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 3, 2, 1)
		e.setFormats(`["h264","ac3"]`, ch...)
		one := 1
		if _, err := e.s.UpdateSettings(t.Context(), model.LiveSettingsInput{MaxConversions: &one}); err != nil {
			t.Fatal(err)
		}
		a := e.fetch(viewerSession(1, 1, 10), ch[0], "?", "codecs=h264,aac")
		a.waitData(t)
		opens := e.opens()
		if err := e.refused(viewerSession(2, 2, 20), ch[1], "?", "codecs=h264,aac"); !errors.Is(err, model.ErrLiveConversionsBusy) {
			t.Fatalf("second conversion: %v", err)
		}
		if e.opens() != opens || run.starts() != 1 {
			t.Fatalf("a refused conversion opened %d connections, %d processes", e.opens()-opens, run.starts())
		}
		b := e.fetch(viewerSession(2, 2, 20), ch[0], "?", "codecs=h264,aac") // the running one is joined
		b.waitData(t)
		a.stop(t)
		b.stop(t)
		zero := 0
		if _, err := e.s.UpdateSettings(t.Context(), model.LiveSettingsInput{MaxConversions: &zero}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(lingerDefault)
		settle()
		if err := e.refused(viewerSession(1, 1, 10), ch[0], "?", "codecs=h264,aac"); !errors.Is(err, model.ErrLiveConversionsBusy) {
			t.Fatalf("limit 0: %v", err)
		}

		bare := newEnv(t, false)
		bare.start()
		c := bare.insertChannels(model.LiveSourceList, 3, 1, 1)[0]
		bare.setFormats(`["h264","ac3"]`, c)
		if err := bare.refused(viewerSession(1, 1, 10), c, "?", "codecs=h264,aac"); !errors.Is(err, model.ErrLiveNotPlayable) {
			t.Fatalf("without the conversion: %v", err)
		}
	})
}

// TestCompatEndsWithItsOriginal: when the original reception of a channel ends (here its login is
// rejected), its conversion ends with it, without counting crashes, and the source keeps the real
// cause instead of «Wandlung gestört».
func TestCompatEndsWithItsOriginal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &fakeRunner{}
		e := newEnv(t, false, WithCompat(run.start))
		e.sound = livetest.TypeMP2
		e.start()
		ch := e.insertChannels(model.LiveSourceList, 3, 1, 1)[0]
		e.setFormats(`["h264","mp2"]`, ch)
		conv := e.fetch(viewerSession(1, 1, 10), ch, "?", "codecs=h264,aac")
		w := <-e.pipe.conns
		go feedStream(t.Context(), w, livetest.TypeMP2, nil)
		conv.waitData(t)
		e.pipe.setFail(source.ErrAuthRejected)
		_ = w.Close() // the source breaks; the attempt after it is rejected
		if err := <-conv.done; err != nil {
			t.Logf("the fetch of the compatible form ended with %v", err)
		}
		settle()
		time.Sleep(time.Minute) // every linger passed
		settle()
		e.s.mu.Lock()
		running, pr := len(e.s.convs), e.s.srcs[e.s.channelOf(ch).sourceID].problem
		e.s.mu.Unlock()
		if running != 0 || pr != problemAuthRejected {
			t.Fatalf("%d conversions, problem %q, want %q", running, pr, problemAuthRejected)
		}
		if n := run.starts(); n != 1 {
			t.Fatalf("%d processes: the end of the original counted as crashes", n)
		}
	})
}
