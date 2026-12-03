//go:build livetest

package live

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
	"github.com/slouchcat/slouchcat/server/internal/live/spool"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// AK-L-140 (finished recording, several parts and a break), AK-L-015 (playback part: every track
// in the parts, the chosen sound in the segments of the direct path): a recording that has ended
// plays as a VOD list with EXT-X-ENDLIST in a session of kind recording; a discontinuity at the
// part and at the break, a program date-time on every segment; each segment is a byte range of
// its part with PAT and PMT before it.
func TestRecordingPlayFinishedVOD(t *testing.T) {
	r := newRcpRig(t, sessOpt{})
	rc := r.record(r.owner, mpegtstest.Config{Audio: 3, Languages: []string{"deu", "eng", "fra"}}, rcpT0)
	rc.write(6 * time.Second)
	rc.g.Jump(90_000 * 60) // a break of the source: a discontinuity in the same part
	rc.write(4 * time.Second)
	rc.g.SetSize(1920, 1080) // a new section: a new part
	rc.write(5 * time.Second)
	rc.segments(5)
	rc.finish()
	l := rc.segments(5)
	parts := map[int]bool{}
	for _, sg := range l.Segments {
		parts[sg.Part] = true
	}
	if len(parts) != 2 {
		t.Fatalf("recording of %d parts, want 2: %+v", len(parts), l.Segments)
	}

	v := r.mustPlay(r.login, rc.id)
	if v.ls.Kind != model.LiveSessionKindRecording || v.ls.Recording == nil || v.ls.Recording.ID != rc.id ||
		v.ls.State != model.LiveStateRecordingDone || v.ls.Channel != nil || v.ls.Decision.Path != PathOriginal {
		t.Fatalf("session %+v", v.ls)
	}
	if len(v.ls.Audio) != 3 || v.ls.Audio[1].Language != "eng" {
		t.Fatalf("tracks %+v", v.ls.Audio)
	}
	ml, err := v.rcpMedia()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ml.raw, "#EXT-X-PLAYLIST-TYPE:VOD\n") || !strings.HasSuffix(ml.raw, "#EXT-X-ENDLIST\n") {
		t.Fatalf("not a VOD list:\n%s", ml.raw)
	}
	if len(ml.segs) != len(l.Segments) || len(ml.pdt) != len(ml.segs) {
		t.Fatalf("listed %d segments with %d dates, the recording has %d:\n%s", len(ml.segs), len(ml.pdt), len(l.Segments), ml.raw)
	}
	discs := 0
	for i, s := range ml.segs {
		if s.seq != int64(i) || s.gen != ml.segs[0].gen {
			t.Fatalf("segment %d numbered %+v", i, s)
		}
		if s.disc {
			discs++
		}
		if !ml.pdt[i].Equal(l.Segments[i].At) {
			t.Fatalf("segment %d dated %v, the recording %v", i, ml.pdt[i], l.Segments[i].At)
		}
	}
	if discs < 2 {
		t.Fatalf("%d discontinuities, want the break and the part:\n%s", discs, ml.raw)
	}
	// Byte ranges of the parts with PAT and PMT before them; hls.js plays one sound: the first.
	for i, s := range ml.segs {
		data, err := v.segment(s)
		if err != nil {
			t.Fatalf("segment %d: %v", i, err)
		}
		if mpegts.PID(data) != mpegts.PATPID {
			t.Fatalf("segment %d does not start with the PAT", i)
		}
		pids := rcpPIDs(data)
		if !pids[0x101] || pids[0x102] || pids[0x103] {
			t.Fatalf("segment %d has the sound PIDs %v, want only the first", i, pids)
		}
	}
	// Media3 picks its tracks itself: every sound, the bytes of the part unchanged.
	m3 := r.signIn(r.owner, false)
	m3.Kind = model.SessionApp
	va, err := r.play(m3, rc.id, &model.PlaybackCapabilities{Video: []string{"h264"}, Audio: []string{"aac"}, SelectsTracks: true}, model.LiveOutput{})
	if err != nil {
		t.Fatal(err)
	}
	ml, err = va.rcpMedia()
	if err != nil {
		t.Fatal(err)
	}
	seg := l.Segments[1]
	data, err := va.segment(ml.segs[1])
	if err != nil {
		t.Fatal(err)
	}
	part := rc.partFile(seg.Part)
	if !bytes.Equal(rcpWithout(data, 0x1000), part[seg.Offset:seg.Offset+seg.Length]) {
		t.Fatal("the segment is not the byte range of its part")
	}
	if p := rcpPIDs(data); !p[0x101] || !p[0x102] || !p[0x103] {
		t.Fatalf("all sounds for Media3: %v", p)
	}
	// The chosen second sound (AK-L-015): hls.js gets eng.
	ls, err := r.sess.SetOutput(context.Background(), v.login, v.ls.ID, model.LiveOutput{AudioTrack: new(1)})
	if err != nil {
		t.Fatal(err)
	}
	if ls.Kind != model.LiveSessionKindRecording {
		t.Fatalf("SetOutput answered %+v", ls)
	}
	data, err = v.segment(ml.segs[2])
	if err != nil {
		t.Fatal(err)
	}
	if p := rcpPIDs(data); p[0x101] || !p[0x102] || p[0x103] {
		t.Fatalf("second sound: PIDs %v", p)
	}
}

// AK-L-140 (running recording), 11 6.2 «Laufende Aufnahme»: a running recording plays as an EVENT
// list without EXT-X-ENDLIST in the state recording_live; it grows with the same numbers and gets
// EXT-X-ENDLIST and recording_done once the recording ended.
func TestRecordingPlayRunningGrows(t *testing.T) {
	r := newRcpRig(t, sessOpt{})
	rc := r.record(r.owner, mpegtstest.Config{}, rcpT0)
	rc.write(5 * time.Second)
	rc.segments(2)
	v := r.mustPlay(r.login, rc.id)
	if v.ls.State != model.LiveStateRecordingLive {
		t.Fatalf("state %q", v.ls.State)
	}
	first, err := v.rcpMedia()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(first.raw, "#EXT-X-PLAYLIST-TYPE:EVENT\n") || strings.Contains(first.raw, "ENDLIST") || len(first.segs) < 2 {
		t.Fatalf("growing list:\n%s", first.raw)
	}
	rc.write(6 * time.Second)
	rc.segments(len(first.segs) + 2)
	grown, err := v.rcpMedia()
	if err != nil {
		t.Fatal(err)
	}
	if len(grown.segs) < len(first.segs)+2 {
		t.Fatalf("the list did not grow:\n%s", grown.raw)
	}
	for i, s := range first.segs {
		if grown.segs[i] != s {
			t.Fatalf("segment %d changed from %+v to %+v", i, s, grown.segs[i])
		}
	}
	if _, err := v.segment(grown.segs[len(grown.segs)-1]); err != nil {
		t.Fatalf("newest segment: %v", err)
	}
	rc.finish()
	done, err := v.rcpMedia()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(done.raw, "#EXT-X-ENDLIST\n") || !strings.Contains(done.raw, "#EXT-X-PLAYLIST-TYPE:EVENT\n") {
		t.Fatalf("ended list:\n%s", done.raw)
	}
	hb, err := v.beat(true)
	if err != nil || hb.State != model.LiveStateRecordingDone {
		t.Fatalf("heartbeat %+v, %v", hb, err)
	}
}

// 11 6.2 «Beginn», 6.3: the first playback starts at the core (after the pre-roll), a later one at
// the own progress; the progress is written at most once a minute and at the end, «gesehen» from
// 90 %, and never by the primary profile on the recording of another profile (DR-21, AK-L-140).
func TestRecordingPlayStartAndProgress(t *testing.T) {
	r := newRcpRig(t, sessOpt{})
	core := rcpT0.Add(4 * time.Second) // four seconds of pre-roll
	rc := r.recorded(r.owner, mpegtstest.Config{}, core, 20*time.Second, 8)
	v := r.mustPlay(r.login, rc.id)
	ml, err := v.rcpMedia()
	if err != nil {
		t.Fatal(err)
	}
	if ml.start < 3.9 || ml.start > 4.1 || v.ls.StartPosition != ml.start {
		t.Fatalf("start %.3f (answer %.3f), want the core at 4 s:\n%s", ml.start, v.ls.StartPosition, ml.raw)
	}
	if _, err := v.beatAt(true, 7*time.Second); err != nil {
		t.Fatal(err)
	}
	if pos, _ := r.rcpProgress(rc.id); pos.Int64 != 7000 {
		t.Fatalf("progress %v after the first report, want 7000", pos)
	}
	if _, err := v.beatAt(true, 9*time.Second); err != nil {
		t.Fatal(err)
	}
	if pos, _ := r.rcpProgress(rc.id); pos.Int64 != 7000 {
		t.Fatalf("progress %v within the minute, want it unchanged", pos)
	}
	r.clock.advance(progressEvery)
	if _, err := v.beatAt(true, 11*time.Second); err != nil {
		t.Fatal(err)
	}
	if pos, _ := r.rcpProgress(rc.id); pos.Int64 != 11000 {
		t.Fatalf("progress %v after a minute, want 11000", pos)
	}
	if _, err := v.beatAt(true, 12*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := r.sess.EndSession(context.Background(), v.login, v.ls.ID); err != nil {
		t.Fatal(err)
	}
	if pos, w := r.rcpProgress(rc.id); pos.Int64 != 12000 || w != 0 {
		t.Fatalf("progress %v watched %d at the end, want 12000 not watched", pos, w)
	}
	again := r.mustPlay(r.login, rc.id)
	if ml, _ := again.rcpMedia(); ml.start != 12 {
		t.Fatalf("the second playback starts at %.3f, want the progress 12 s", ml.start)
	}
	// The primary profile plays the recording of its profile with an age limit and changes nothing.
	pv := r.mustPlay(r.parent, rc.id)
	if pv.ls.Recording.Progress != nil {
		t.Fatalf("the primary profile sees a progress: %+v", pv.ls.Recording.Progress)
	}
	if pml, _ := pv.rcpMedia(); pml.start < 3.9 || pml.start > 4.1 {
		t.Fatalf("the primary profile starts at %.3f, want the core", pml.start)
	}
	r.clock.advance(progressEvery)
	if _, err := pv.beatAt(true, 18*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := r.sess.EndSession(context.Background(), pv.login, pv.ls.ID); err != nil {
		t.Fatal(err)
	}
	if pos, _ := r.rcpProgress(rc.id); pos.Int64 != 12000 {
		t.Fatalf("the primary profile moved the progress to %v", pos)
	}
	// «gesehen» from 90 % of the recording (a new session: the first report is written at once).
	last := r.mustPlay(r.login, rc.id)
	if _, err := last.beatAt(true, 19*time.Second); err != nil {
		t.Fatal(err)
	}
	if pos, w := r.rcpProgress(rc.id); pos.Int64 != 19000 || w != 1 {
		t.Fatalf("progress %v watched %d at 95 %%", pos, w)
	}
}

// AK-L-266 (sessions), AK-L-263 (recordings), SM-37: a recording of another profile, an unknown
// one and one without the right open no session, with the same 404 as an unknown id; a sibling sees
// nothing, the primary profile plays one of a profile with an age limit (only with its own
// «Live-TV»); the segments of a session answer only its own token and listed numbers.
func TestRecordingPlayAccess(t *testing.T) {
	r := newRcpRig(t, sessOpt{})
	rc := r.recorded(r.owner, mpegtstest.Config{}, rcpT0, 8*time.Second, 3)
	grown := r.recorded(r.parent.Profile, mpegtstest.Config{}, rcpT0, 6*time.Second, 2)
	_, unknown := r.play(r.login, "01KB000000000000000000ZZZZ", nil, model.LiveOutput{})
	if !errors.Is(unknown, model.ErrNotFound) {
		t.Fatalf("unknown recording: %v", unknown)
	}
	cases := []struct {
		name  string
		login model.Session
		id    string
	}{
		{"sibling", r.other, rc.id},
		{"profile with an age limit on the primary's", r.login, grown.id},
	}
	noRecord := r.login
	noRecord.Profile.CanLiveRecord = false
	cases = append(cases, struct {
		name  string
		login model.Session
		id    string
	}{"own without «Aufnahmen»", noRecord, rc.id})
	noTV := r.parent
	noTV.Profile.CanLiveTV = false
	cases = append(cases, struct {
		name  string
		login model.Session
		id    string
	}{"primary without «Live-TV»", noTV, rc.id})
	for _, c := range cases {
		_, err := r.play(c.login, c.id, nil, model.LiveOutput{})
		if !errors.Is(err, model.ErrNotFound) || err.Error() != unknown.Error() {
			t.Errorf("%s: %v, want the 404 of an unknown recording (%v)", c.name, err, unknown)
		}
	}
	// An appointment has nothing to play (Actions.play false): the same 404.
	r.exec(`INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited, channel_name, core_start, core_end,
		pre_minutes, post_minutes, title, state, created_at, updated_at) VALUES ('01KB0000000000000000000APT', 'manual', ?, ?, 1,
		'Fiktiv Eins', ?, ?, 0, 0, 'Testsendung Gamma', 'scheduled', 1, 1)`, r.owner.ID, r.owner.AccountID,
		rcpT0.Add(time.Hour).UnixMilli(), rcpT0.Add(2*time.Hour).UnixMilli())
	if _, err := r.play(r.login, "01KB0000000000000000000APT", nil, model.LiveOutput{}); !errors.Is(err, model.ErrNotFound) ||
		err.Error() != unknown.Error() {
		t.Errorf("appointment: %v", err)
	}
	v := r.mustPlay(r.parent, rc.id)
	if v.ls.Recording.ID != rc.id {
		t.Fatalf("primary profile: %+v", v.ls)
	}
	own := r.mustPlay(r.login, rc.id)
	ml, err := own.rcpMedia()
	if err != nil {
		t.Fatal(err)
	}
	// Another session's token on these numbers, guessed numbers and generations: 404.
	foreign := &viewer{se: r.sessEnv, login: r.login, ls: own.ls}
	foreign.ls.Token = v.ls.Token
	if _, err := foreign.segment(ml.segs[0]); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("a foreign token: %v", err)
	}
	for _, l := range []listed{{gen: ml.segs[0].gen, seq: int64(len(ml.segs))}, {gen: ml.segs[0].gen + 1, seq: 0}, {gen: bufferGenBase, seq: 0}} {
		if _, err := own.segment(l); !errors.Is(err, model.ErrNotFound) {
			t.Fatalf("guessed %+v: %v", l, err)
		}
	}
	// A recording session is no channel session: no tune (409 session_kind).
	err = own.tune(1)
	var ce *model.LiveConflictError
	if !errors.As(err, &ce) || ce.Reason != model.LiveConflictSessionKind {
		t.Fatalf("tune of a recording session: %v", err)
	}
}

// SM-36, 11 6.2 «Sitzungsende», interpretation Z-22: the deletion of the recording ends its sessions
// at once (ended_by revoked, then 410); the heartbeat finds a recording that is no longer
// accessible within 30 s and ends the session; the replaced PIN ends it too (EndProfile).
func TestRecordingPlayEnds(t *testing.T) {
	r := newRcpRig(t, sessOpt{})
	rc := r.recorded(r.owner, mpegtstest.Config{}, rcpT0, 6*time.Second, 2)
	v := r.mustPlay(r.login, rc.id)
	r.sess.EndRecording(rc.id)
	if _, err := v.beat(true); !rcpGone(err) {
		t.Fatalf("heartbeat after the deletion: %v", err)
	}
	if by := r.endedBy(v.ls.ID); by != endedByRevoked {
		t.Fatalf("ended_by %q", by)
	}
	if _, err := v.rcpMedia(); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("playlist after the deletion: %v", err)
	}

	w := r.mustPlay(r.login, rc.id)
	r.exec(`UPDATE live_recordings SET state = 'deleting', profile_id = NULL WHERE id = ?`, rc.id)
	if _, err := w.beat(true); err != nil {
		t.Fatalf("heartbeat within 30 s: %v", err)
	}
	r.clock.advance(RecheckAge)
	if _, err := w.beat(true); !rcpGone(err) {
		t.Fatalf("heartbeat after 30 s on a deleted recording: %v", err)
	}
	if by := r.endedBy(w.ls.ID); by != endedByRevoked {
		t.Fatalf("ended_by %q", by)
	}

	rc2 := r.recorded(r.owner, mpegtstest.Config{}, rcpT0, 6*time.Second, 2)
	x := r.mustPlay(r.login, rc2.id)
	if err := r.sess.EndProfile(context.Background(), r.owner.ID, model.StoppedByAdmin); err != nil {
		t.Fatal(err)
	}
	if _, err := x.beat(true); !rcpGone(err) {
		t.Fatalf("heartbeat after the replaced PIN: %v", err)
	}
	if by := r.endedBy(x.ls.ID); by != endedByRevoked {
		t.Fatalf("ended_by %q after the replaced PIN", by)
	}
}

// Interpretation Z-10, 11 6.2: a pause does not end the playback of a recording (no 60-second
// rule); 15 minutes without a segment do. Every delivered distinct segment counts to the watch time
// once (T-26).
func TestRecordingPlayPauseIdleWatchTime(t *testing.T) {
	r := newRcpRig(t, sessOpt{})
	rc := r.recorded(r.owner, mpegtstest.Config{}, rcpT0, 8*time.Second, 3)
	v := r.mustPlay(r.login, rc.id)
	ml, err := v.rcpMedia()
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := v.segment(ml.segs[0]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := v.segment(ml.segs[1]); err != nil {
		t.Fatal(err)
	}
	r.sess.flush(context.Background(), 0)
	played, err := r.sess.PlayedMs(context.Background(), r.owner.ID, r.clock.now().Add(-24*time.Hour), r.clock.now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	l := rc.segments(2)
	if want := (l.Segments[0].Duration + l.Segments[1].Duration).Milliseconds(); played != want {
		t.Fatalf("watch time %d ms, want %d", played, want)
	}
	for range 4 {
		if _, err := v.beat(false); err != nil {
			t.Fatal(err)
		}
		r.clock.advance(30 * time.Second)
	}
	if _, err := v.beat(false); err != nil {
		t.Fatalf("a pause of two minutes ended the playback: %v", err)
	}
	for range 33 {
		r.clock.advance(30 * time.Second)
		_, _ = v.beat(false)
	}
	rcpWait(t, "the idle end", func() bool { return r.endedBy(v.ls.ID) == endedByIdle })
}

// AK-L-140 «Umwandlung je Zuschauer», 11 6.2 «Spulen», «Lange Aufnahmen»: a quality below the source
// plays the recording through the session's own transcode from the start place; ffmpeg runs anew
// at the next part; a seek starts a new output at the segment of the time, at most two restarts in
// 10 seconds; the end of the recording ends the list.
func TestRecordingPlayTranscode(t *testing.T) {
	r := newRcpRig(t, sessOpt{transcode: true})
	rc := r.record(r.owner, mpegtstest.Config{}, rcpT0)
	rc.write(6 * time.Second)
	rc.g.SetSize(1920, 1080)
	rc.write(6 * time.Second)
	rc.segments(4)
	rc.finish()
	l := rc.segments(4)
	v, err := r.play(r.login, rc.id, nil, model.LiveOutput{Quality: model.Quality360})
	if err != nil {
		t.Fatal(err)
	}
	if v.ls.Decision.Path != PathVideoTranscode || v.ls.Kind != model.LiveSessionKindRecording {
		t.Fatalf("session %+v", v.ls)
	}
	// The administration sees a recording session without channel and with its path (LA-21).
	var active ActiveSession
	for _, a := range r.sess.ActiveSessions() {
		if a.ID == v.ls.ID {
			active = a
		}
	}
	if !active.Recording || active.ChannelID != 0 || active.ChannelName != "" || active.Path != PathVideoTranscode {
		t.Fatalf("active session %+v", active)
	}
	var got []listed
	var end time.Time // the end of the newest fetched segment
	seen := map[listed]bool{}
	rcpWait(t, "the transcode to the end", func() bool {
		ml, err := v.rcpMedia()
		if err != nil {
			return false
		}
		for i, s := range ml.segs {
			if !seen[s] {
				if _, err := v.segment(s); err == nil {
					seen[s] = true
					got = append(got, s)
					end = ml.pdt[i].Add(ml.dur[i])
				}
			}
		}
		return strings.HasSuffix(ml.raw, "#EXT-X-ENDLIST\n")
	})
	if len(got) < 3 {
		t.Fatalf("%d segments of the transcode", len(got))
	}
	// The tail of the recording is not lost: no keyframe follows it, the end completes it.
	last := l.Segments[len(l.Segments)-1]
	if want := last.At.Add(last.Duration); end.Sub(want).Abs() > 150*time.Millisecond {
		t.Fatalf("the transcode ends at %v, the recording at %v", end, want)
	}
	// ffmpeg runs anew at the second part, with the target decided from its parameters.
	r.tc.mu.Lock()
	targets := append([]transcode.LiveTarget(nil), r.tc.targets[v.ls.ID]...)
	r.tc.mu.Unlock()
	if len(targets) < 2 || targets[0].Video.Height != 720 || targets[len(targets)-1].Video.Height != 1080 {
		t.Fatalf("targets of the runs %+v, want a new decision for the second part", targets)
	}
	for i, tg := range targets {
		if !tg.FullProbe {
			t.Fatalf("run %d analyzes little, but a recording is on disk: the whole analysis waits for nothing", i)
		}
	}
	if hb, err := v.beat(true); err != nil || hb.State != model.LiveStateRecordingDone {
		t.Fatalf("heartbeat %+v, %v", hb, err)
	}
	// Seek into the second part: a new output from the keyframe before the time, the place in it as
	// startPosition and EXT-X-START.
	at := last.At.Add(time.Second)
	r.clock.advance(RestartWindow)
	ls, err := r.sess.Seek(context.Background(), v.login, v.ls.ID, at)
	if err != nil {
		t.Fatal(err)
	}
	ml, err := v.rcpMedia()
	if err != nil {
		t.Fatal(err)
	}
	if len(ml.segs) == 0 || ml.segs[0].seq <= got[len(got)-1].seq || !ml.pdt[0].Equal(last.At) || ls.StartPosition != 1 || ml.start != 1 {
		t.Fatalf("after the seek to %v (answer %.3f):\n%s", at, ls.StartPosition, ml.raw)
	}
	if _, err := r.sess.Seek(context.Background(), v.login, v.ls.ID, l.Segments[0].At); err != nil {
		t.Fatal(err)
	}
	_, err = r.sess.Seek(context.Background(), v.login, v.ls.ID, at)
	var tf *model.LiveTooFastError
	if !errors.As(err, &tf) {
		t.Fatalf("third seek within 10 s: %v", err)
	}
}

// LD-04, LiveSessionActions.record: a live session offers «Aufnehmen» with the right «Aufnahmen»
// and without a running instant recording of the profile on the channel.
func TestRecordingPlayRecordAction(t *testing.T) {
	r := newRcpRig(t, sessOpt{})
	r.liveChannel(1, "qr", time.Second, livetest.Channel{})
	ls, err := r.sess.CreateSession(context.Background(), r.login, model.LiveSessionRequest{ChannelID: 1})
	if err != nil {
		t.Fatal(err)
	}
	if ls.Actions == nil || !ls.Actions.Record {
		t.Fatalf("actions %+v", ls.Actions)
	}
	r.exec(`INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited, channel_id, channel_name, core_start,
		max_end, pre_minutes, post_minutes, title, state, created_at, updated_at) VALUES ('01KB000000000000000000INST', 'instant', ?, ?, 1,
		1, 'Fiktiv Eins', 1, 2, 0, 0, 'Testsendung Beta', 'recording', 1, 1)`, r.owner.ID, r.owner.AccountID)
	ls, err = r.sess.Tune(context.Background(), r.login, ls.ID, model.LiveTuneRequest{ChannelID: 1})
	if err != nil {
		t.Fatal(err)
	}
	if ls.Actions == nil || ls.Actions.Record {
		t.Fatalf("actions with a running instant recording %+v", ls.Actions)
	}
	other, err := r.sess.CreateSession(context.Background(), r.other, model.LiveSessionRequest{ChannelID: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.sess.SetOutput(context.Background(), r.other, other.ID, model.LiveOutput{}); err != nil {
		t.Fatal(err)
	}
	if other.Actions == nil || !other.Actions.Record {
		t.Fatalf("another profile: %+v", other.Actions)
	}
	third, err := r.sess.CreateSession(context.Background(), r.signInWithout(), model.LiveSessionRequest{ChannelID: 1})
	if err != nil {
		t.Fatal(err)
	}
	if third.Actions != nil && third.Actions.Record {
		t.Fatalf("without «Aufnahmen»: %+v", third.Actions)
	}
}

// signInWithout signs a new profile in without the switch «Aufnahmen».
func (r *rcpRig) signInWithout() model.Session {
	p := r.profile("Ohne", model.PlaybackLimits{})
	s := r.sessEnv.login(p)
	s.Account.CanLiveRecord = true
	return s
}

var (
	_ = dvr.ErrNotFound
	_ = spool.TypeVOD
)

// SetOutput on a recording (LS-10 quality): a quality below the source moves the session to its own
// transcode at the place of the viewer, «Auto» back to the direct list; the media sequence only
// rises over the changes, each change is a discontinuity.
func TestRecordingPlaySetOutputSwitches(t *testing.T) {
	r := newRcpRig(t, sessOpt{transcode: true})
	rc := r.recorded(r.owner, mpegtstest.Config{}, rcpT0, 12*time.Second, 5)
	v := r.mustPlay(r.login, rc.id)
	direct, err := v.rcpMedia()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.beatAt(true, 4*time.Second); err != nil {
		t.Fatal(err)
	}
	ls, err := r.sess.SetOutput(context.Background(), v.login, v.ls.ID, model.LiveOutput{Quality: model.Quality360})
	if err != nil {
		t.Fatal(err)
	}
	if ls.Decision.Path != PathVideoTranscode || ls.State == stateFailed {
		t.Fatalf("after 360p: %+v", ls)
	}
	var out rcpList
	rcpWait(t, "the transcode list", func() bool {
		out, err = v.rcpMedia()
		return err == nil && len(out.segs) > 0
	})
	lastDirect := direct.segs[len(direct.segs)-1]
	if out.segs[0].seq <= lastDirect.seq || out.segs[0].gen == lastDirect.gen || strings.Contains(out.raw, "PLAYLIST-TYPE") {
		t.Fatalf("transcode after the direct list (last %+v):\n%s", lastDirect, out.raw)
	}
	if !out.pdt[0].Equal(rcpT0.Add(4 * time.Second)) {
		t.Fatalf("the transcode starts at %v, the viewer was at 4 s", out.pdt[0])
	}
	if _, err := v.segment(out.segs[0]); err != nil {
		t.Fatal(err)
	}
	ls, err = r.sess.SetOutput(context.Background(), v.login, v.ls.ID, model.LiveOutput{Quality: model.QualityAuto})
	if err != nil {
		t.Fatal(err)
	}
	back, err := v.rcpMedia()
	if err != nil {
		t.Fatal(err)
	}
	if ls.Decision.Path != PathOriginal || len(back.segs) != len(direct.segs) || back.segs[0].seq <= out.segs[len(out.segs)-1].seq ||
		!strings.Contains(back.raw, "#EXT-X-DISCONTINUITY-SEQUENCE:") || back.start != ls.StartPosition {
		t.Fatalf("back to direct (answer %+v):\n%s", ls.Decision, back.raw)
	}
	if _, err := v.segment(back.segs[2]); err != nil {
		t.Fatal(err)
	}
	if _, err := v.segment(out.segs[0]); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("a segment of the stopped transcode: %v", err)
	}
}

// Interpretation of the build session (decision per section): a running recording that plays
// directly and grows a part this profile cannot play directly (higher than its limit) goes on with
// the transcode from that part, numbered after the direct list.
func TestRecordingPlayGrowsATranscodePart(t *testing.T) {
	r := newRcpRig(t, sessOpt{transcode: true})
	p := r.profile("Begrenzt", model.PlaybackLimits{MaxHeight: 720})
	r.exec(`UPDATE profiles SET can_live_record = 1, max_rating = 12 WHERE id = ?`, p.ID)
	p.MaxRating, p.CanLiveRecord = 12, true
	login := r.signIn(p, false)
	rc := r.record(p, mpegtstest.Config{}, rcpT0)
	rc.write(7 * time.Second)
	rc.segments(3)
	v := r.mustPlay(login, rc.id)
	first, err := v.rcpMedia()
	if err != nil {
		t.Fatal(err)
	}
	if v.ls.Decision.Path != PathOriginal || !strings.Contains(first.raw, "PLAYLIST-TYPE:EVENT") {
		t.Fatalf("direct at the start (%+v):\n%s", v.ls.Decision, first.raw)
	}
	rc.g.SetSize(1920, 1080)
	rc.write(6 * time.Second)
	rc.segments(5)
	var grown rcpList
	rcpWait(t, "the transcode of the new part", func() bool {
		grown, err = v.rcpMedia()
		return err == nil && len(grown.segs) > 0 && grown.segs[0].gen != first.segs[0].gen
	})
	if grown.segs[0].seq <= first.segs[len(first.segs)-1].seq || strings.Contains(grown.raw, "PLAYLIST-TYPE") {
		t.Fatalf("transcode list:\n%s", grown.raw)
	}
	r.tc.mu.Lock()
	targets := append([]transcode.LiveTarget(nil), r.tc.targets[v.ls.ID]...)
	r.tc.mu.Unlock()
	if len(targets) == 0 || targets[0].Height > 720 || targets[0].Video.Height != 1080 {
		t.Fatalf("targets %+v", targets)
	}
	// Once both parts are known the whole session transcodes: the first part, which would play
	// directly, gets the video ladder too (ffmpeg copies never picture and sound at once).
	rc.finish()
	w := r.mustPlay(login, rc.id)
	if w.ls.Decision.Path != PathVideoTranscode || w.ls.State == stateFailed {
		t.Fatalf("session over both parts %+v", w.ls)
	}
	rcpWait(t, "the first run", func() bool { return r.tc.startsOf(w.ls.ID) > 0 })
	r.tc.mu.Lock()
	run1 := r.tc.targets[w.ls.ID][0]
	r.tc.mu.Unlock()
	if run1.Video.Height != 720 || run1.VideoCopy || run1.Height != 720 {
		t.Fatalf("target of the first part %+v", run1)
	}
}

// rcpFlaky is a recording source whose access check fails while fail is set (an error of the
// database, not a 404).
type rcpFlaky struct {
	RecordingSource
	fail atomic.Bool
}

func (f *rcpFlaky) Recording(ctx context.Context, s model.Session, id string) (model.LiveRecording, error) {
	if f.fail.Load() {
		return model.LiveRecording{}, errors.New("database is locked")
	}
	return f.RecordingSource.Recording(ctx, s, id)
}

// Security review N-3: an access check that fails on an error of the database lets the session
// play on only for a few heartbeats; after three failures in a row it ends (revoked). A success in
// between starts the count anew.
func TestRecordingPlayAccessErrorsEnd(t *testing.T) {
	r := newRcpRig(t, sessOpt{})
	rc := r.recorded(r.owner, mpegtstest.Config{}, rcpT0, 6*time.Second, 2)
	flaky := &rcpFlaky{RecordingSource: r.sess.recs}
	r.sess.recs = flaky
	v := r.mustPlay(r.login, rc.id)
	beat := func() error {
		r.clock.advance(RecheckAge)
		_, err := v.beat(true)
		return err
	}
	flaky.fail.Store(true)
	for i := range 2 {
		if err := beat(); err != nil {
			t.Fatalf("failure %d ended the session: %v", i+1, err)
		}
	}
	flaky.fail.Store(false)
	if err := beat(); err != nil {
		t.Fatalf("a success: %v", err)
	}
	flaky.fail.Store(true)
	for i := range 2 {
		if err := beat(); err != nil {
			t.Fatalf("failure %d after the success: %v", i+1, err)
		}
	}
	if err := beat(); !rcpGone(err) {
		t.Fatalf("third failure in a row: %v", err)
	}
	if by := r.endedBy(v.ls.ID); by != endedByRevoked {
		t.Fatalf("ended_by %q", by)
	}
}

// Security review N-2, 15 «Protokolle»: the log of a session on a recording names the recording by
// its identifier only; no line joins it to the profile, neither directly nor over the session.
func TestRecordingPlayLogsNoProfile(t *testing.T) {
	r := newRcpRig(t, sessOpt{})
	var buf syncBuf
	r.sess.log = slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	rc := r.recorded(r.owner, mpegtstest.Config{}, rcpT0, 6*time.Second, 2)
	v, err := r.play(r.login, rc.id, nil, model.LiveOutput{Quality: model.Quality360}) // no containment: it fails
	if err != nil {
		t.Fatal(err)
	}
	if v.ls.State != stateFailed {
		t.Fatalf("state %q, want the failure that is logged", v.ls.State)
	}
	if err := r.sess.EndSession(context.Background(), v.login, v.ls.ID); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, rc.id) || !strings.Contains(out, v.ls.ID) {
		t.Fatalf("the lines of the test are missing:\n%s", out)
	}
	profile := "profile_id=" + strconv.FormatInt(r.owner.ID, 10)
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, rc.id) && strings.Contains(line, v.ls.ID) {
			t.Errorf("a line joins the recording and its session: %s", line)
		}
		if strings.Contains(line, v.ls.ID) && strings.Contains(line, profile) {
			t.Errorf("a line joins the session of the recording and its profile: %s", line)
		}
	}
}

// syncBuf is a buffer the goroutines of the sessions log into.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}
