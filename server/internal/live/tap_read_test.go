package live

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/ts"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The read function of the tap of a recording (concept 32 section 5.1), on a reception whose
// source is a pipe.

// tapLog is what a goroutine read from a tap until it ended.
type tapLog struct {
	mu     sync.Mutex
	data   []byte
	starts []int // where in data the named start points begin
	seams  []seamAt
	gens   []uint64 // the generation of every run
	tables int      // runs that carried tables
	err    error
	done   chan struct{}
}

// seamAt is a seam before the byte at of the data.
type seamAt struct {
	at   int
	seam TapSeam
}

// readTap reads the tap in a goroutine until it ends; the tap is closed at the end of the test.
func readTap(t *testing.T, tap *Tap) *tapLog {
	t.Helper()
	l := &tapLog{done: make(chan struct{})}
	t.Cleanup(tap.Close)
	go func() {
		defer close(l.done)
		buf := make([]byte, copyChunk)
		for {
			run, err := tap.Read(context.Background(), buf)
			l.mu.Lock()
			if err != nil {
				l.err = err
				l.mu.Unlock()
				return
			}
			if run.Seam != TapSeamNone {
				l.seams = append(l.seams, seamAt{len(l.data), run.Seam})
			}
			for _, s := range run.Starts {
				l.starts = append(l.starts, len(l.data)+s.Offset)
			}
			if run.Tables != nil {
				l.tables++
			}
			l.gens = append(l.gens, run.Generation)
			l.data = append(l.data, run.Data...)
			l.mu.Unlock()
		}
	}()
	return l
}

func (l *tapLog) size() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.data)
}

// ended is the error the tap ended with, nil while it is read.
func (l *tapLog) ended() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.err
}

func (l *tapLog) snap() ([]byte, []int, []seamAt) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.data), slices.Clone(l.starts), slices.Clone(l.seams)
}

// videoStart reports a packet that starts a PES of the video PID of livetest.Stream.
func videoStart(pkt []byte) bool {
	return pkt[0] == 0x47 && pkt[1]&0x40 != 0 && uint16(pkt[1]&0x1f)<<8|uint16(pkt[2]) == livetest.VideoPID
}

// check proves what the tap read against ref, the stream the source sent on each of its
// connections: the seams are the ones wanted, every section between two seams begins at a named
// start point and is a gap-free part of ref, and every named start point is the first packet of a
// picture.
func (l *tapLog) check(t *testing.T, ref []byte, seams ...TapSeam) {
	t.Helper()
	data, starts, got := l.snap()
	if len(data) == 0 {
		t.Fatal("the tap read nothing")
	}
	if len(data)%ts.PacketSize != 0 {
		t.Fatalf("%d bytes are no whole packets", len(data))
	}
	var kinds []TapSeam
	for _, s := range got {
		kinds = append(kinds, s.seam)
	}
	if !slices.Equal(kinds, seams) {
		t.Fatalf("seams %v, want %v", kinds, seams)
	}
	begin := 0
	for i := 0; i <= len(got); i++ {
		end := len(data)
		if i < len(got) {
			end = got[i].at
		}
		if !slices.Contains(starts, begin) {
			t.Fatalf("section %d does not begin at a start point", i)
		}
		if !bytes.Contains(ref, data[begin:end]) {
			t.Fatalf("section %d (%d bytes) is no gap-free part of the stream", i, end-begin)
		}
		begin = end
	}
	for _, at := range starts {
		if !videoStart(data[at:]) {
			t.Fatalf("the start point at %d is not the first packet of a picture", at)
		}
	}
}

// tablesLen is the length of the PAT and PMT a livetest.Stream sends before the picture that starts
// a group.
var tablesLen = len(livetest.NewStream().Tables())

// tapOf attaches a tap to a reception without a service.
func tapOf(t *testing.T, rc *reception) *Tap {
	t.Helper()
	from, gen, ok := rc.tap(nil, nil, nil)
	if !ok {
		t.Fatal("the reception ended")
	}
	return &Tap{rc: rc, closed: make(chan struct{}), from: from, gen: gen,
		reason: func(error) TapReason { return TapDisturbed }}
}

// feedFrames writes n pictures of s to w, one per FrameDur, and returns where each began in what
// was written to w so far (fed), with fed.
func feedFrames(t *testing.T, w io.Writer, s *livetest.Stream, n int, fed []byte, at []int) ([]byte, []int) {
	t.Helper()
	for range n {
		b := s.Next()
		if _, err := w.Write(b); err != nil {
			t.Fatalf("feed: %v", err)
		}
		at = append(at, len(fed))
		fed = append(fed, b...)
		time.Sleep(s.FrameDur)
	}
	return fed, at
}

// TestTapReadsFromTheFirstStartAfterItsOpen is concept 32 section 5.1 «Beginn»: a tap reads from
// the first start point that begins after it was opened and nothing older, although the ring
// still holds it; the first run carries the tables, later ones only when they change; every run
// is whole packets of one ring block with the generation.
func TestTapReadsFromTheFirstStartAfterItsOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rc, _, w := startPiped(t)
		s := livetest.NewStream()
		fed, at := feedFrames(t, w, s, 2*s.GOP+3, nil, nil) // two groups of pictures and three pictures
		synctest.Wait()
		rc.ring.mu.RLock()
		held := len(rc.ring.raps)
		rc.ring.mu.RUnlock()
		if held != 3 {
			t.Fatalf("the ring holds %d start points before the open, want 3", held)
		}
		tap := tapOf(t, rc)
		l := readTap(t, tap)
		fed, at = feedFrames(t, w, s, 3*s.GOP, fed, at)
		synctest.Wait()

		data, starts, _ := l.snap()
		if len(data) == 0 {
			t.Fatal("the tap read nothing")
		}
		first := bytes.Index(fed, data[:10*ts.PacketSize])
		if next := 3 * s.GOP; first < at[next] || first >= at[next+1] {
			t.Fatalf("the tap began at byte %d, want in the picture that starts the next group (%d to %d)", first, at[next], at[next+1])
		}
		if !bytes.Equal(data, fed[first:first+len(data)]) {
			t.Fatal("what the tap read is no gap-free part of the stream")
		}
		l.check(t, fed)
		if want := []int{0, at[4*s.GOP] - at[3*s.GOP]}; len(starts) < 2 || starts[0] != want[0] || starts[1] != want[1] {
			t.Fatalf("start points at %v, want %v first", starts, want)
		}
		l.mu.Lock()
		tables, gens := l.tables, slices.Clone(l.gens)
		l.mu.Unlock()
		if tables != 1 {
			t.Fatalf("the tables came %d times, want once", tables)
		}
		if slices.ContainsFunc(gens, func(g uint64) bool { return g != 1 }) {
			t.Fatalf("generations %v", gens)
		}
		// The newest packets stay in the ring (tapLag), so an access point is known before its
		// packets are handed on.
		rc.ring.mu.RLock()
		head := rc.ring.head
		rc.ring.mu.RUnlock()
		if read := uint64((first + len(data)) / ts.PacketSize); head-read != tapLag {
			t.Fatalf("the tap read up to packet %d of %d, want %d left", read, head, tapLag)
		}
	})
}

// TestTapReadRunStaysInItsBlock: a run never crosses a ring block, so its time is the time of its
// block, and a small buffer gets whole packets.
func TestTapReadRunStaysInItsBlock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rc, _, w := startPiped(t)
		tap := tapOf(t, rc)
		t.Cleanup(tap.Close)
		s := livetest.NewStream()
		feedPaced(t, w, s, 4*s.GOP)
		synctest.Wait()
		if _, err := tap.Read(t.Context(), make([]byte, ts.PacketSize-1)); err == nil {
			t.Fatal("a buffer below one packet was taken")
		}
		small := make([]byte, 3*ts.PacketSize+50)
		run, err := tap.Read(t.Context(), small)
		if err != nil || len(run.Data) != 3*ts.PacketSize || len(run.Starts) != 1 || run.Starts[0].Offset != 0 ||
			run.Starts[0].Kind != ts.RAPIDR || run.Tables == nil {
			t.Fatalf("first run: %d bytes, starts %v, tables %v, err %v", len(run.Data), run.Starts, run.Tables != nil, err)
		}
		buf := make([]byte, copyChunk)
		pos := tap.pos
		for range 8 {
			run, err := tap.Read(t.Context(), buf)
			if err != nil {
				t.Fatal(err)
			}
			n := uint64(len(run.Data) / ts.PacketSize)
			rc.ring.mu.RLock()
			b := rc.ring.blocks[(pos-rc.ring.blocks[0].first)/blockPackets]
			rc.ring.mu.RUnlock()
			if pos+n > b.first+blockPackets || run.At != b.at {
				t.Fatalf("run of %d packets from %d at %v: block from %d at %v", n, pos, run.At, b.first, b.at)
			}
			pos += n
			if pos+tapLag+blockPackets > rc.ring.head {
				break
			}
		}
		if pos <= blockPackets {
			t.Fatalf("read up to packet %d: no run beyond the first block", pos)
		}
	})
}

// TestTapReadGoesOnAfterANewGeneration is concept 32 section 5.4: after a new generation of the
// stream (here a jump of its clock, then a new connection) the tap goes on at the first completed
// start point of the new generation and reports a seam. The ring is emptied at a new generation,
// so nothing of the old one is left to read.
func TestTapReadGoesOnAfterANewGeneration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rc, src, w := startPiped(t)
		tap := tapOf(t, rc)
		l := readTap(t, tap)
		s := livetest.NewStream()
		s.PCRBase = 100 * 27_000_000
		fed, at := feedFrames(t, w, s, 2*s.GOP+5, nil, nil)
		s.Jump(5 * time.Second)
		fed, at = feedFrames(t, w, s, 2*s.GOP, fed, at)
		synctest.Wait()
		l.check(t, fed, TapSeamGeneration)
		data, _, seams := l.snap()
		// The jump is seen at the sixth picture of the third group; the new generation has its
		// first start point at the fourth group.
		if i := bytes.Index(fed, data[seams[0].at:seams[0].at+10*ts.PacketSize]); i < at[3*s.GOP] || i >= at[3*s.GOP+1] {
			t.Fatalf("after the seam the tap went on at byte %d, want in picture %d (%d to %d)", i, 3*s.GOP, at[3*s.GOP], at[3*s.GOP+1])
		}
		l.mu.Lock()
		gens := slices.Compact(slices.Clone(l.gens))
		l.mu.Unlock()
		if !slices.Equal(gens, []uint64{1, 2}) {
			t.Fatalf("generations %v, want 1 then 2", gens)
		}

		// A new connection: the next generation, a stream of its own.
		_ = w.Close()
		w = <-src.conns
		s2 := livetest.NewStream()
		fed2, _ := feedFrames(t, w, s2, 2*s2.GOP, nil, nil)
		synctest.Wait()
		l.check(t, append(fed, fed2...), TapSeamGeneration, TapSeamGeneration)
		data, _, seams = l.snap()
		if !bytes.HasPrefix(fed2[tablesLen:], data[seams[1].at:seams[1].at+10*ts.PacketSize]) {
			t.Fatal("after the new connection the tap did not go on at its first start point")
		}
	})
}

// TestTapReadGoesOnAfterAnOverrun is concept 32 section 5.1 (A-15): a tap whose reader fell out of
// the ring goes on at the oldest completed start point the ring still holds, not at the newest,
// and reports a seam. The reception and a viewer never waited for it.
func TestTapReadGoesOnAfterAnOverrun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rc, _, w := startPiped(t)
		tap := tapOf(t, rc)
		t.Cleanup(tap.Close)
		s := livetest.NewStream()
		fed, _ := feedFrames(t, w, s, 2*s.GOP, nil, nil)
		synctest.Wait()
		buf := make([]byte, copyChunk)
		run, err := tap.Read(t.Context(), buf)
		if err != nil || run.Seam != TapSeamNone || len(run.Starts) == 0 {
			t.Fatalf("first run: %+v %v", run, err)
		}
		// The reader stalls for longer than the ring holds; a viewer reads on meanwhile.
		v, _ := rc.attach()
		vctx, leave := context.WithCancel(t.Context())
		viewed := make(chan error, 1)
		go func() {
			defer v.close()
			vbuf := make([]byte, copyChunk)
			for {
				if _, _, err := v.read(vctx, vbuf); err != nil {
					viewed <- err
					return
				}
			}
		}()
		fed, _ = feedFrames(t, w, s, 14*s.GOP, fed, nil)
		synctest.Wait()
		leave()
		if err := <-viewed; !errors.Is(err, context.Canceled) {
			t.Fatalf("the viewer ended while the tap stalled: %v", err)
		}
		rc.ring.mu.RLock()
		oldest, tail := rc.ring.raps[0], rc.ring.tail
		rc.ring.mu.RUnlock()
		if tap.pos >= tail {
			t.Fatalf("the read pointer %d is still in the ring (from %d)", tap.pos, tail)
		}
		run, err = tap.Read(t.Context(), buf)
		if err != nil || run.Seam != TapSeamOverrun || len(run.Starts) == 0 || run.Starts[0].Offset != 0 {
			t.Fatalf("after the overrun: seam %q, starts %v, err %v", run.Seam, run.Starts, err)
		}
		if got := tap.pos - uint64(len(run.Data)/ts.PacketSize); got != oldest.num {
			t.Fatalf("the tap went on at packet %d, want the oldest start point %d", got, oldest.num)
		}
		if !bytes.Contains(fed, run.Data) {
			t.Fatal("the run is no part of the stream")
		}
		run, err = tap.Read(t.Context(), buf)
		if err != nil || run.Seam != TapSeamNone {
			t.Fatalf("the run after: seam %q, err %v", run.Seam, err)
		}
	})
}

// TestTapNamesOnlyCompletedStartPoints is concept 32 section 5.1 (A-4): the tap waits at an access
// point whose access unit still arrives, and one that the ring drops as damaged is never named;
// its packets are read on as data, without a seam.
func TestTapNamesOnlyCompletedStartPoints(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rc, _, w := startPiped(t)
		tap := tapOf(t, rc)
		l := readTap(t, tap)
		s := livetest.NewStream()
		fed, at := feedFrames(t, w, s, s.GOP, nil, nil)
		// The start of the second group arrives, the picture after it not yet: its access unit is
		// open, the tap stays before it however long it takes.
		fed, at = feedFrames(t, w, s, 1, fed, at)
		time.Sleep(3 * time.Second)
		synctest.Wait()
		if _, starts, _ := l.snap(); len(starts) != 1 {
			t.Fatalf("%d start points named while the second one is open", len(starts))
		}
		// The tap began at the first picture, after its tables.
		if read := at[0] + tablesLen + l.size(); read > at[s.GOP]+tablesLen {
			t.Fatalf("the tap read %d bytes into the open access point", read-at[s.GOP]-tablesLen)
		}
		fed, at = feedFrames(t, w, s, s.GOP-1, fed, at)

		// The start of the third group loses a packet of its picture: no start point.
		b := s.Next()
		const lost = 6 // PAT, PMT, then the video PES of about a dozen packets
		b = slices.Delete(b, lost*ts.PacketSize, (lost+1)*ts.PacketSize)
		if _, err := w.Write(b); err != nil {
			t.Fatal(err)
		}
		at = append(at, len(fed))
		fed = append(fed, b...)
		time.Sleep(s.FrameDur)
		fed, at = feedFrames(t, w, s, 2*s.GOP-1, fed, at)
		synctest.Wait()

		l.check(t, fed)
		_, starts, _ := l.snap()
		// Groups 1, 2 and 4 are named; the damaged start of group 3 is not.
		want := []int{0, at[s.GOP] - at[0], at[3*s.GOP] - at[0]}
		if !slices.Equal(starts, want) {
			t.Fatalf("start points at %v, want %v", starts, want)
		}
	})
}

// TestTapCloseEndsABlockedRead is concept 32 section 5.1 (A-3): Close comes from any goroutine,
// takes effect once and ends a Read that waits; the reception loses the tap's hold exactly once.
func TestTapCloseEndsABlockedRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rc, _, _ := startPiped(t) // a source that sends nothing
		tap := tapOf(t, rc)
		other := tapOf(t, rc)
		l := readTap(t, tap)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if l.ended() != nil {
			t.Fatalf("the read ended: %v", l.ended())
		}
		var wg sync.WaitGroup
		for range 3 {
			wg.Go(tap.Close)
		}
		wg.Wait()
		<-l.done
		if !errors.Is(l.ended(), ErrTapClosed) {
			t.Fatalf("the read ended with %v", l.ended())
		}
		if _, err := tap.Read(t.Context(), make([]byte, copyChunk)); !errors.Is(err, ErrTapClosed) {
			t.Fatalf("a read after the close: %v", err)
		}
		rc.mu.Lock()
		taps := rc.taps
		rc.mu.Unlock()
		if taps != 1 {
			t.Fatalf("%d taps counted after one of two closed, want 1", taps)
		}
		// A read whose context ends returns as well.
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if _, err := other.Read(ctx, make([]byte, copyChunk)); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("a read with a deadline: %v", err)
		}
		other.Close()
	})
}

// TestTapHoldsTheReception is concept 32 section 5.1 «Halten» on the reception: with a tap it
// does not give way, does not linger when its last viewer leaves and is not counted among the
// receptions without a viewer; the end of the tap leaves it to the rule for what is left of the
// linger, and a reception that never had a viewer ends at once (A-28).
func TestTapHoldsTheReception(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := func() (*reception, chan problem) {
			src := newPipeSource()
			ended := make(chan problem, 1)
			rc := newReception(src.open, discardLog(), noScrub, func(p problem) { ended <- p })
			rc.linger = 60 * time.Second
			rc.start()
			go feedUntilClosed(t.Context(), <-src.conns)
			return rc, ended
		}
		gone := func(ended chan problem) bool {
			synctest.Wait()
			select {
			case <-ended:
				return true
			default:
				return false
			}
		}

		// A viewer and a tap: the viewer leaves, the tap holds the reception.
		rc, ended := start()
		v := watch(t, rc)
		tap := tapOf(t, rc)
		if _, _, ok := rc.yieldRank(); ok {
			t.Fatal("a reception with a viewer and a tap gives way")
		}
		v.close()
		if _, _, ok := rc.yieldRank(); ok {
			t.Fatal("a reception with a tap gives way")
		}
		time.Sleep(10 * time.Minute)
		if gone(ended) {
			t.Fatal("the reception ended with its viewer although a tap holds it")
		}
		// Ten minutes after the viewer left the linger is over: the end of the tap ends it.
		tap.Close()
		if !gone(ended) {
			t.Fatal("the reception ran on after its tap, long after the linger of its viewer")
		}

		// The viewer left 20 s before the tap: 40 s of the linger are left.
		rc, ended = start()
		v = watch(t, rc)
		tap = tapOf(t, rc)
		v.close()
		time.Sleep(20 * time.Second)
		tap.Close()
		if rank, _, ok := rc.yieldRank(); !ok || rank != 1 {
			t.Fatalf("after the tap: gives way %v with rank %d, want lingering", ok, rank)
		}
		time.Sleep(39 * time.Second)
		if gone(ended) {
			t.Fatal("the linger ended early")
		}
		time.Sleep(time.Second)
		if !gone(ended) {
			t.Fatal("the reception ran on after the linger")
		}

		// A tap and a viewer: the tap leaves, the viewer keeps the reception.
		rc, ended = start()
		tap = tapOf(t, rc)
		v = watch(t, rc)
		tap.Close()
		time.Sleep(10 * time.Minute)
		if gone(ended) {
			t.Fatal("the reception ended with its tap although a viewer watches")
		}
		v.close()
		time.Sleep(59 * time.Second)
		if gone(ended) {
			t.Fatal("no linger after the viewer")
		}
		time.Sleep(time.Second)
		if !gone(ended) {
			t.Fatal("the reception ran on after the linger")
		}

		// Two taps: the first to leave ends nothing; the reception never had a viewer, so it ends
		// with the second at once, without a linger.
		rc, ended = start()
		a, b := tapOf(t, rc), tapOf(t, rc)
		time.Sleep(10 * time.Minute)
		a.Close()
		if gone(ended) {
			t.Fatal("the reception ended with one of two taps")
		}
		b.Close()
		if !gone(ended) {
			t.Fatal("a reception that never had a viewer lingers after its tap")
		}
		if _, _, ok := rc.tap(nil, nil, nil); ok {
			t.Fatal("an ending reception took a tap")
		}
	})
}

// TestTapNeverWatchedEndsWithItsTap is concept 32 section 5.1 (A-28): a reception that never had a
// viewer ends with its last tap at once, also when a viewer of another channel held it as a
// neighbour or it was kept warm for a while meanwhile. Neither is a viewer of the channel, so no
// linger is left to run. Held or kept at the end of the tap it runs on, by the existing rule.
func TestTapNeverWatchedEndsWithItsTap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := func() (*reception, chan problem) {
			src := newPipeSource()
			ended := make(chan problem, 1)
			rc := newReception(src.open, discardLog(), noScrub, func(p problem) { ended <- p })
			rc.linger = 60 * time.Second
			rc.start()
			go feedUntilClosed(t.Context(), <-src.conns)
			return rc, ended
		}
		gone := func(ended chan problem) bool {
			synctest.Wait()
			select {
			case <-ended:
				return true
			default:
				return false
			}
		}

		// A neighbour hold that came and went while the tap ran.
		rc, ended := start()
		tap := tapOf(t, rc)
		time.Sleep(time.Minute)
		if !rc.hold() {
			t.Fatal("the reception took no hold")
		}
		time.Sleep(10 * time.Second)
		rc.unhold()
		time.Sleep(5 * time.Second)
		if gone(ended) {
			t.Fatal("the reception ended with its hold although a tap holds it")
		}
		tap.Close()
		if !gone(ended) {
			t.Fatal("a reception that never had a viewer lingers after its tap: a neighbour had held it")
		}

		// Kept warm for a while.
		rc, ended = start()
		tap = tapOf(t, rc)
		rc.setKept(true)
		time.Sleep(10 * time.Second)
		rc.setKept(false)
		tap.Close()
		if !gone(ended) {
			t.Fatal("a reception that never had a viewer lingers after its tap: it had been kept warm")
		}

		// Still held when the tap ends: it runs on as a neighbour and lingers after the hold.
		rc, ended = start()
		tap = tapOf(t, rc)
		rc.hold()
		tap.Close()
		time.Sleep(10 * time.Minute)
		if gone(ended) {
			t.Fatal("a held neighbour ended with its tap")
		}
		rc.unhold()
		time.Sleep(59 * time.Second)
		if gone(ended) {
			t.Fatal("no linger after the hold")
		}
		time.Sleep(time.Second)
		if !gone(ended) {
			t.Fatal("the reception ran on after the linger of its hold")
		}
	})
}

// TestTapTablesComeAtTheirPlace: when the tables change within a generation (a new version of the
// PMT with the same streams), a tap that lags behind does not get the new tables before the data
// they belong to. The runs up to the change carry none, the last of them ends at the change, and
// the run that begins with the packet of the new PMT brings them.
func TestTapTablesComeAtTheirPlace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rc, _, w := startPiped(t)
		s := livetest.NewStream()
		tap := tapOf(t, rc)
		t.Cleanup(tap.Close)
		language := []byte{0x0a, 0x04, 'd', 'e', 'u', 0x00} // a descriptor of the sound: the same streams
		feedFrames(t, w, s, 2*s.GOP, nil, nil)
		synctest.Wait()
		buf := make([]byte, copyChunk)
		first, err := tap.Read(t.Context(), buf)
		if err != nil || first.Tables == nil || bytes.Contains(first.Tables, language) {
			t.Fatalf("the first run: %v, tables %d bytes", err, len(first.Tables))
		}

		// The tap does not read while the stream goes on and changes its tables.
		feedFrames(t, w, s, s.GOP, nil, nil)
		s.PMT.Version, s.PMT.Streams[1].Desc = 1, language
		feedFrames(t, w, s, 3*s.GOP, nil, nil)
		synctest.Wait()
		rc.ring.mu.RLock()
		gen, newest := rc.ring.gen, bytes.Contains(rc.ring.tables, language)
		rc.ring.mu.RUnlock()
		if gen != first.Generation || !newest {
			t.Fatalf("the change of the tables: generation %d after %d, new tables in the ring %v", gen, first.Generation, newest)
		}
		runs := 0
		for {
			run, err := tap.Read(t.Context(), buf)
			if err != nil {
				t.Fatal(err)
			}
			if run.Tables == nil {
				if bytes.Contains(run.Data, language) {
					t.Fatalf("run %d holds the new PMT without the new tables", runs)
				}
				runs++
				continue
			}
			if !bytes.Contains(run.Tables, language) {
				t.Fatalf("run %d brought tables that are not the new ones", runs)
			}
			if pid := uint16(run.Data[1]&0x1f)<<8 | uint16(run.Data[2]); pid != s.PMTPID || !bytes.Contains(run.Data[:ts.PacketSize], language) {
				t.Fatalf("the run with the new tables begins with a packet of PID %#x, want the new PMT", pid)
			}
			break
		}
		if runs == 0 {
			t.Fatal("the new tables came with the first run after the change, before their data")
		}
	})
}

// lowRate makes the stream of the provider about 16 packets a second, an IDR picture with the
// tables every second: a ring block spans more than ringSpan.
func lowRate(s *livetest.Stream) {
	s.FrameDur, s.GOP, s.FrameSize = 250*time.Millisecond, 4, 300
}

// TestTapLowRateWithoutOverrun: at a low rate the tap of a recording reads the stream without an
// overrun and without a gap; the ring keeps the block behind its read pointer.
func TestTapLowRateWithoutOverrun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.picture = lowRate
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 1, 1, 1)
		time.Sleep(restartHold)
		l := readTap(t, e.openTap(ch[0]))
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		s := livetest.NewStream()
		lowRate(s)
		l.check(t, s.Frames(4*60*5))
		if l.size() < 2*blockBytes {
			t.Fatalf("the tap read %d bytes in 3 minutes, want more than two blocks", l.size())
		}
	})
}
