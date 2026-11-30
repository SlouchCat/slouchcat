//go:build livetest

package live

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The playlist of a tune with a session buffer (concept 28 stage 4, P6; 10 4 and 11, 05 4.4;
// 17 AK-L-121 direct path, AK-L-122 list part, AK-L-123 list part) against the simulator.

// isPAT reports whether data starts with a TS packet of PID 0.
func isPAT(data []byte) bool {
	return len(data) >= 188 && data[0] == 0x47 && (int(data[1]&0x1f)<<8|int(data[2])) == 0
}

// lastDisc is the discontinuity sequence of the newest segment of a list.
func (l tspList) lastDisc() int64 {
	d := l.disc
	for i, s := range l.segs {
		if s.disc && i > 0 {
			d++
		}
	}
	return d
}

// AK-L-122, AK-L-123 (list part), AK-L-121 (direct path): the list of a tune with a buffer reaches
// from the key press to the live edge (more than the three segments of the ring), with delta
// updates and no playlist type; every listed segment is a byte range of its piece with PAT and
// PMT before it, also the oldest (a jump back is a plain jump in the list, no process); nothing
// lies behind the live edge, the run-up and guessed numbers answer 404.
func TestTimeshiftPlayListFromTheBuffer(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	b := te.waitBuffer(v, 10*time.Second)
	tn := te.tuneOf(v)
	tspWaitSegments(t, b, 8, 10*time.Second)
	l := v.waitList(8, 10*time.Second)
	gen := bufferGenBase + 1
	if !strings.Contains(l.raw, "#EXT-X-VERSION:9\n") || !strings.Contains(l.raw, "#EXT-X-SERVER-CONTROL:CAN-SKIP-UNTIL=") ||
		strings.Contains(l.raw, "PLAYLIST-TYPE") || strings.Contains(l.raw, "ENDLIST") {
		t.Errorf("header of the list:\n%s", l.raw)
	}
	at := tn.at.Truncate(time.Millisecond)
	for i, s := range l.segs {
		if s.gen != gen || (i > 0 && (s.seq != l.segs[i-1].seq+1 || s.num != l.segs[i-1].num+1)) {
			t.Fatalf("segment %d: %+v in\n%s", i, s, l.raw)
		}
		// The window starts at the key press: piece 1 began, the run-up is out of the list.
		if s.at.Before(at) {
			t.Errorf("segment %d from %v, before the key press %v", i, s.at, at)
		}
	}
	if !l.hasSt || l.start != 0 {
		t.Errorf("start point of a fresh tune: %v %v", l.hasSt, l.start)
	}
	// The run-up and every number before the window are 404, as are numbers behind the live edge.
	newest := b.Segments()
	edge := newest[len(newest)-1].Seq
	for _, n := range []int64{0, l.segs[0].seq - 1, edge + 1, edge + 1000, 1 << 40} {
		if n < 0 || n >= l.segs[0].seq && n <= edge {
			continue
		}
		if _, err := v.segment(listed{gen: gen, seq: n}); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("segment %d outside the window: %v", n, err)
		}
	}
	for _, s := range []tspSeg{l.segs[0], l.segs[len(l.segs)-1]} {
		data, err := v.fetch(s)
		if err != nil {
			t.Fatalf("segment %d: %v", s.seq, err)
		}
		seg, ok := b.Lookup(s.seq)
		want, rerr := b.Read(seg)
		if !ok || rerr != nil || !bytes.Equal(data, want) || !isPAT(data) || len(data) != len(seg.Tables)+int(seg.Length) {
			t.Errorf("segment %d: %d bytes, PAT %v, want the range of its piece (%v %v)", s.seq, len(data), isPAT(data), ok, rerr)
		}
	}
	// The start point follows what the viewer fetched (the newest of the list).
	if l2, _ := v.list(false); !l2.hasSt || l2.start <= 0 {
		t.Errorf("start point after a fetch: %v\n%s", l2.start, l2.raw)
	}
}

// The media sequence of a tune never falls (10 10.3, 05 4.4, the expectation of the clients): the
// buffer ends, the list goes on from the ring after the last listed number with a discontinuity;
// the location recovers, the new buffer goes on after the ring; the addresses of the old buffer are
// 404.
func TestTimeshiftPlayRingAndBuffersCountOn(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	b := te.waitBuffer(v, 10*time.Second)
	l1 := v.waitList(3, 10*time.Second)
	last := l1.segs[len(l1.segs)-1]
	te.space.set(model.LiveStorageMissing)
	select {
	case <-b.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the buffer did not end with its location")
	}
	var l2 tspList
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		l, err := v.list(false)
		if err == nil && len(l.segs) > 0 && l.segs[0].gen < bufferGenBase {
			l2 = l
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no list from the ring after the buffer ended (%v):\n%s", err, l.raw)
		}
	}
	if l2.segs[0].num <= last.num || l2.disc <= l1.lastDisc() || !l2.segs[0].at.After(last.at) {
		t.Errorf("ring after the buffer: first %d (disc %d, %v), buffer ended at %d (disc %d, %v)",
			l2.segs[0].num, l2.disc, l2.segs[0].at, last.num, l1.lastDisc(), last.at)
	}
	if _, err := v.fetch(last); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("a segment of the ended buffer: %v", err)
	}
	ringLast := l2.segs[len(l2.segs)-1]
	te.space.set(model.LiveStorageReady)
	te.pc.advance(timeshift.RecoverAfter + time.Second)
	te.waitBuffer(v, 5*time.Second)
	var l3 tspList
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		l, err := v.list(false)
		if err == nil && len(l.segs) > 0 && l.segs[0].gen == bufferGenBase+2 {
			l3 = l
			break
		}
		if err == nil && len(l.segs) > 0 {
			ringLast = l.segs[len(l.segs)-1]
			l2 = l
		}
		if time.Now().After(deadline) {
			t.Fatalf("no list from the new buffer (%v):\n%s", err, l.raw)
		}
	}
	if l3.segs[0].num <= ringLast.num || l3.disc <= l2.lastDisc() {
		t.Errorf("new buffer: first %d (disc %d), ring ended at %d (disc %d)", l3.segs[0].num, l3.disc, ringLast.num, l2.lastDisc())
	}
	if data, err := v.fetch(l3.segs[0]); err != nil || !isPAT(data) {
		t.Errorf("first segment of the new buffer: %v", err)
	}
}

// W-2: a delta update of a long list replaces the segments before the skip boundary by EXT-X-SKIP;
// the header and the rest are those of the full list.
func TestTimeshiftPlayDeltaUpdate(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	b := te.waitBuffer(v, 10*time.Second)
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		var sum time.Duration
		for _, s := range b.Segments() {
			sum += s.Duration
		}
		if sum > 50*time.Second {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the buffer holds only %v", sum)
		}
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		full, err1 := v.list(false)
		delta, err2 := v.list(true)
		if err1 != nil || err2 != nil {
			t.Fatal(err1, err2)
		}
		if len(full.segs) == 0 || len(delta.segs) == 0 || full.segs[len(full.segs)-1] != delta.segs[len(delta.segs)-1] {
			if time.Now().After(deadline) {
				t.Fatalf("no full list and delta of the same state:\n%s\n%s", full.raw, delta.raw)
			}
			continue // a segment came between the two requests
		}
		if delta.skipped == 0 || delta.seq != full.seq || delta.disc != full.disc || delta.skipped+len(delta.segs) != len(full.segs) ||
			delta.segs[0] != full.segs[delta.skipped] {
			t.Errorf("delta (%d skipped):\n%s\nfull:\n%s", delta.skipped, delta.raw, full.raw)
		}
		break
	}
}

// 10 13 «Live → Zeitversetzt: Anfrage hinter der Live-Kante» (Z-6): a request behind the newest
// three segments of the buffer makes the tune shifted, in the heartbeat and at the receiver; a
// request at the live edge makes it live again.
func TestTimeshiftPlayShiftedState(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	te.waitBuffer(v, 10*time.Second)
	l := v.waitList(8, 10*time.Second)
	if _, err := v.fetch(l.segs[0]); err != nil {
		t.Fatal(err)
	}
	te.beatUntil(v, true, 5*time.Second, func(hb model.LiveHeartbeat) bool { return hb.State == model.LiveStateShifted })
	if vw, ok := te.sess.Viewer(v.ls.ID); !ok || !vw.Shifted {
		t.Errorf("receiver view of a shifted viewer: %+v", vw)
	}
	// Back at the live edge: the newest segment of a fresh list.
	deadline := time.Now().Add(5 * time.Second)
	for {
		l, err := v.list(false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := v.fetch(l.segs[len(l.segs)-1]); err != nil {
			t.Fatal(err)
		}
		te.clock.advance(2 * time.Second)
		if hb, err := v.beat(true); err == nil && hb.State == stateLive {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("not live again after a request at the live edge")
		}
	}
}

// 04 10.3, 12 9.2 «Sicherung ohne Haken» (interpretation 3 of P5): when only «Timeshift» goes
// without the hook of auth, the next playlist request after 30 s drops the buffer; the session
// plays on from the ring.
func TestTimeshiftPlayRecheckDropsTheBuffer(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	p := te.profile("A", model.PlaybackLimits{})
	v := te.mustCreate(te.timeshiftLogin(p), 1)
	b := te.waitBuffer(v, 10*time.Second)
	v.waitList(3, 10*time.Second)
	te.exec(`UPDATE profiles SET can_live_timeshift = 0 WHERE id = ?`, p.ID)
	te.clock.advance(te.tm.recheck + time.Second)
	if _, err := v.list(false); err != nil {
		t.Fatalf("playlist after the recheck: %v", err)
	}
	select {
	case <-b.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("the buffer stays without the right")
	}
	te.waitGone(te.folder(v, 1), 2*time.Second)
	if !te.sess.Alive(v.ls.ID) {
		t.Fatal("the session ended with the right «Timeshift»")
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if l, err := v.list(false); err == nil && len(l.segs) > 0 && l.segs[0].gen < bufferGenBase {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no list from the ring after the right went")
		}
	}
	if r, _ := te.tuneOf(v).buf.view(60); r.Enabled || r.Reason != model.LiveTimeshiftNoRight {
		t.Errorf("timeshift after the recheck: %+v", r)
	}
}
