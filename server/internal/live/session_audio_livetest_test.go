//go:build livetest

package live

import (
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// A channel with H.264 and AC-3 for a browser (its slim hls.js plays no AC-3 in TS): without
// containment the session plays the original without its sound, Go drops the sound PID from every
// segment, the decision says why (audioOmitted containment_unavailable) and the heartbeat carries
// the notice audio_needs_transcode; with containment the same session transcodes the sound
// (audio_transcode). Auslegung der Bau-Session on request of the main session, 29 November 2026.
func TestSessionAC3WithoutContainmentPlaysWithoutSound(t *testing.T) {
	loop := func(t *testing.T) livetest.Channel {
		return livetest.Channel{Loop: synthLoop(t, "ac3", livetest.SynthOptions{GOP: time.Second, Duration: 4 * time.Second,
			Audio: []byte{livetest.TypeAC3}})}
	}
	browser := &model.PlaybackCapabilities{Video: []string{"h264"}, Audio: []string{"aac", "mp3"}, HLS: "mse"}

	t.Run("without containment", func(t *testing.T) {
		se := newSessEnv(t, sessOpt{})
		se.liveChannel(1, "ac3", time.Second, loop(t))
		v, err := se.create(se.login(se.profile("Wohnzimmer", model.PlaybackLimits{})), 1, browser, model.LiveOutput{})
		if err != nil {
			t.Fatal(err)
		}
		segs := v.waitSegments(1, 10*time.Second)
		data, err := v.segment(segs[len(segs)-1])
		if err != nil {
			t.Fatal(err)
		}
		pids := pidsOf(data)
		if pids[livetest.SynthAudioPID] != 0 || pids[livetest.SynthVideoPID] == 0 {
			t.Errorf("segment PIDs %v: want the picture without the sound", pids)
		}
		hb, err := v.beat(true)
		if err != nil {
			t.Fatal(err)
		}
		d := v.decision()
		if d.Path != PathOriginal || d.Reason != ReasonAudioCodec || d.AudioOmitted != ReasonContainment {
			t.Errorf("decision %+v", d)
		}
		if !slices.Contains(hb.Notices, noticeAudioOmitted) {
			t.Errorf("heartbeat notices %v, want %s", hb.Notices, noticeAudioOmitted)
		}
		if vw, ok := se.sess.Viewer(v.ls.ID); !ok || vw.Mode != PathOriginal || vw.AudioOmitted != ReasonContainment {
			t.Errorf("viewer of the receiver %+v", vw)
		}
	})

	t.Run("with containment", func(t *testing.T) {
		se := newSessEnv(t, sessOpt{transcode: true})
		se.liveChannel(1, "ac3", time.Second, loop(t))
		v, err := se.create(se.login(se.profile("Wohnzimmer", model.PlaybackLimits{})), 1, browser, model.LiveOutput{})
		if err != nil {
			t.Fatal(err)
		}
		v.waitSegments(1, 10*time.Second)
		d := v.decision()
		if d.Path != PathAudioTranscode || d.AudioOmitted != "" {
			t.Errorf("decision %+v", d)
		}
		hb, err := v.beat(true)
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(hb.Notices, noticeAudioOmitted) {
			t.Errorf("heartbeat notices %v with containment", hb.Notices)
		}
	})
}

// decision is the decision of the viewer's current tune, as the session answers it.
func (v *viewer) decision() model.LiveDecision {
	s := v.se.sess
	s.mu.Lock()
	ss := s.sessions[v.ls.ID]
	s.mu.Unlock()
	ss.mu.Lock()
	t := ss.cur
	ss.mu.Unlock()
	return s.view(ss, t).Decision
}
