//go:build livetest

package livetest

import (
	"net/http"
	"testing"
	"time"
)

func TestSyntheticLoopIndex(t *testing.T) {
	l, err := ParseLoop("a", Synthetic(SynthOptions{Duration: 4 * time.Second, GOP: 2 * time.Second}))
	if err != nil {
		t.Fatal(err)
	}
	if d := l.Duration(); d != 4*time.Second {
		t.Errorf("duration %v, want 4s", d)
	}
	kf := l.Keyframes()
	if len(kf) != 2 || kf[1]-kf[0] < 1900*time.Millisecond || kf[1]-kf[0] > 2100*time.Millisecond {
		t.Errorf("keyframes %v, want two 2 s apart", kf)
	}
	if l.VideoPID() != SynthVideoPID || len(l.AudioPIDs()) != 1 || l.AudioPIDs()[0] != SynthAudioPID {
		t.Errorf("pids video %#x audio %v", l.VideoPID(), l.AudioPIDs())
	}
	silent, err := ParseLoop("k", Synthetic(SynthOptions{NoAudio: true}))
	if err != nil {
		t.Fatal(err)
	}
	if len(silent.AudioPIDs()) != 0 || len(silent.Streams()) != 1 {
		t.Errorf("Q-K: streams %v, want the picture only", silent.Streams())
	}
	if _, err := ParseLoop("x", []byte("not a stream, not at all, definitely not 188 bytes long")); err == nil {
		t.Error("ParseLoop accepted garbage")
	}
}

// HTTP-TS with a burst: PAT and PMT, then the keyframe, and everything since the keyframe at once.
func TestHTTPTSBurstFromKeyframe(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {GOP: 2 * time.Second}})
	if err := s.SetBurst("a", true); err != nil {
		t.Fatal(err)
	}
	code, b, err := stream(t, s.URL("/ts/a"), 150*time.Millisecond)
	if err != nil || code != http.StatusOK {
		t.Fatalf("code %d err %v", code, err)
	}
	sc := scanTS(b)
	if len(sc.firstPIDs) < 3 || sc.firstPIDs[0] != PIDPAT || sc.firstPIDs[1] != SynthPMTPID || sc.firstPIDs[2] != SynthVideoPID {
		t.Fatalf("first PIDs %v, want PAT, PMT, picture", sc.firstPIDs)
	}
	if !randomAccess(b[2*PacketSize : 3*PacketSize]) {
		t.Error("third packet is no keyframe")
	}
	if sc.ccErrors != 0 || sc.badSync != 0 {
		t.Errorf("cc errors %d, bad sync %d", sc.ccErrors, sc.badSync)
	}
	if len(sc.pcrs) < 2 {
		t.Fatalf("only %d PCRs in the burst", len(sc.pcrs))
	}
	st := s.Stats("/ts/a")
	if st.Requests != 1 || st.Bytes < int64(len(b)) {
		t.Errorf("stats %+v for %d bytes", st, len(b))
	}
}

// HTTP-TS without a burst starts where the source is now and keeps to its rate.
func TestHTTPTSNoBurstIsPaced(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {Bitrate: 2_000_000}})
	start := time.Now()
	_, b, err := stream(t, s.URL("/ts/a"), 500*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	rate := s.channels["a"].Loop.BytesPerSecond()
	limit := rate*time.Since(start).Seconds()*1.5 + 64*PacketSize
	if float64(len(b)) > limit || len(b) < PacketSize*10 {
		t.Errorf("got %d bytes in 500 ms at %.0f B/s, limit %.0f", len(b), rate, limit)
	}
}

// The loop plays on: PCR keeps rising across the end of a pass, continuity counters go on.
func TestHTTPTSLoopContinues(t *testing.T) {
	s := startSim(t, 20, map[string]SynthOptions{"a": {Duration: time.Second, GOP: 500 * time.Millisecond}})
	_, b, err := stream(t, s.URL("/ts/a"), 250*time.Millisecond) // 5 s of the 1 s loop
	if err != nil {
		t.Fatal(err)
	}
	sc := scanTS(b)
	if sc.ccErrors != 0 {
		t.Errorf("%d continuity errors across the loop", sc.ccErrors)
	}
	if len(sc.pcrs) < 50 {
		t.Fatalf("only %d PCRs", len(sc.pcrs))
	}
	for i := 1; i < len(sc.pcrs); i++ {
		if d := sc.pcrs[i] - sc.pcrs[i-1]; d <= 0 || d > clock90/2 {
			t.Fatalf("PCR step %d at %d: not forward by a frame", d, i)
		}
	}
	if span := sc.pcrs[len(sc.pcrs)-1] - sc.pcrs[0]; span < 2*clock90 {
		t.Errorf("PCR span %d, want more than two passes", span)
	}
}

// Q-M: PTSOffset moves every timestamp; near 2^33 they wrap inside the stream.
func TestHTTPTSTimestampOffsetAndWrap(t *testing.T) {
	s, err := Start(Options{Speed: 20})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	l, _ := ParseLoop("m", Synthetic(SynthOptions{Duration: time.Second, GOP: 500 * time.Millisecond}))
	if err := s.AddChannel(Channel{Name: "m", Loop: l, PTSOffset: 10 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	_, b, _ := stream(t, s.URL("/ts/m"), 50*time.Millisecond)
	if sc := scanTS(b); len(sc.pcrs) == 0 || sc.pcrs[0] < 10*3600*clock90 {
		t.Fatalf("PCR %v does not carry the 10 h offset", sc.pcrs)
	}
	// Bring the clock to 2 s before the wrap.
	s.mu.Lock()
	e := s.channels["m"].eras[0]
	cur := l.ref90 + e.shift + int64((s.Now()-e.start).Seconds()*clock90)
	s.mu.Unlock()
	if err := s.Jump("m", time.Duration(wrap33-cur-2*clock90)*time.Second/clock90); err != nil {
		t.Fatal(err)
	}
	_, b, err = stream(t, s.URL("/ts/m"), 400*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	sc := scanTS(b)
	wrapped := false
	for i := 1; i < len(sc.pcrs); i++ {
		if sc.pcrs[i] < sc.pcrs[i-1] {
			wrapped = sc.pcrs[i-1] > wrap33-clock90 && sc.pcrs[i] < clock90
		}
	}
	if !wrapped {
		t.Errorf("PCR did not wrap at 2^33: first %d last %d", sc.pcrs[0], sc.pcrs[len(sc.pcrs)-1])
	}
}

// Switch: the PMT changes mid-stream, timestamps go on, HLS marks the change.
func TestSwitchParameters(t *testing.T) {
	s := startSim(t, 10, map[string]SynthOptions{
		"l720":  {Duration: 2 * time.Second, GOP: time.Second, Audio: []byte{TypeMP2Audio}},
		"l1080": {Duration: 2 * time.Second, GOP: time.Second, Video: TypeHEVC, Audio: []byte{TypeAAC}, Mark: 0x33},
	})
	go func() {
		time.Sleep(100 * time.Millisecond)
		_ = s.SwitchTo("l720", "l1080")
	}()
	_, b, err := stream(t, s.URL("/ts/l720"), 400*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	sc := scanTS(b)
	if len(sc.types) != 2 || sc.types[0][0].Type != TypeH264 || sc.types[1][0].Type != TypeHEVC || sc.types[1][1].Type != TypeAAC {
		t.Fatalf("PMT stream lists %v, want H.264/MP2 then HEVC/AAC", sc.types)
	}
	for i := 1; i < len(sc.pcrs); i++ {
		if d := sc.pcrs[i] - sc.pcrs[i-1]; d < 0 || d > clock90 {
			t.Fatalf("PCR step %d at the switch, want the clock to go on", d)
		}
	}
	time.Sleep(300 * time.Millisecond)
	pl, _ := s.MediaPlaylist("l720")
	if p := parsePlaylist(t, pl); p.disc != 1 {
		t.Errorf("playlist after the switch has %d discontinuities, want 1:\n%s", p.disc, pl)
	}
}

// Jump: timestamps jump by an hour, the first packets carry the discontinuity indicator.
func TestJumpMarksDiscontinuity(t *testing.T) {
	s := startSim(t, 10, map[string]SynthOptions{"a": {Duration: 2 * time.Second, GOP: time.Second}})
	go func() {
		time.Sleep(100 * time.Millisecond)
		_ = s.Jump("a", time.Hour)
	}()
	_, b, err := stream(t, s.URL("/ts/a"), 300*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	sc := scanTS(b)
	jumped := false
	for i := 1; i < len(sc.pcrs); i++ {
		if d := sc.pcrs[i] - sc.pcrs[i-1]; d > 3500*clock90 && d < 3700*clock90 {
			jumped = true
		}
	}
	if !jumped || sc.disc == 0 {
		t.Errorf("jumped %v, discontinuity indicators %d", jumped, sc.disc)
	}
}
