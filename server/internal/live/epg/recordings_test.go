package epg

import (
	"errors"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// RecordingProgrammes, the guide as the recordings see it (review of the wiring of stage 5, M-B):
// a channel with programme data answers its programmes with true, one without a mapping false, one
// whose EPG channel is not in the programme data yet dvr.ErrGuideUnknown (nothing may be concluded,
// 09 6.3); Target resolves a programmeRef with the copy of the programme, model.ErrLiveNoEPG for a
// channel without programme data and model.ErrNotFound for an unknown programme.
func TestRecordingProgrammes(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	prog := guideProg{Start: guideNow.Add(time.Hour), Stop: guideNow.Add(2 * time.Hour), Title: "Testsendung Alpha", Subtitle: "Folge Eins",
		EpisodeNS: "0.4.", Onscreen: "S01E05"}
	h.add(h.epgB, prog)
	// Channel c is mapped to an EPG channel that the programme data do not know (yet).
	guideExec(t, h.db.Write, `UPDATE live_channel_epg SET xmltv_id = 'neu.invalid' WHERE channel_id = ?`, h.c)
	rp := RecordingProgrammes{Guide: h.g}
	from, to := guideNow, guideNow.Add(3*time.Hour)

	for _, c := range []struct {
		name    string
		channel int64
		n       int
		has     bool
		err     error
	}{
		{"programme data", h.b, 1, true, nil},
		{"no mapping", h.d, 0, false, nil},
		{"EPG channel not known yet", h.c, 0, false, dvr.ErrGuideUnknown},
	} {
		progs, has, err := rp.Window(h.ctx, c.channel, from, to)
		if len(progs) != c.n || has != c.has || !errors.Is(err, c.err) || (c.err == nil && err != nil) {
			t.Errorf("%s: %d programmes, %v, %v; want %d, %v, %v", c.name, len(progs), has, err, c.n, c.has, c.err)
		}
	}
	progs, _, _ := rp.Window(h.ctx, h.b, from, to)
	if len(progs) == 1 {
		p := progs[0]
		if !p.Start.Equal(prog.Start) || !p.Stop.Equal(prog.Stop) || p.Title != prog.Title || p.Subtitle != prog.Subtitle ||
			p.TitleNorm != "testsendung alpha" || p.EpisodeNS != prog.EpisodeNS || p.Onscreen != prog.Onscreen {
			t.Errorf("programme of the window %+v", p)
		}
	}

	adult := h.adult
	target, err := rp.Target(h.ctx, adult, guideRef(h.b, prog.Start.UnixMilli(), "testsendung alpha"))
	if err != nil || target.ChannelID != h.b || target.XMLTVID != "b.invalid" || target.EPGSourceID != h.source ||
		target.Title != prog.Title || !target.Start.Equal(prog.Start) || target.EpisodeNS != prog.EpisodeNS {
		t.Errorf("target %+v %v", target, err)
	}
	for name, c := range map[string]struct {
		ref  string
		want error
	}{
		"channel without programme data": {guideRef(h.d, prog.Start.UnixMilli(), "testsendung alpha"), model.ErrLiveNoEPG},
		"unknown programme":              {guideRef(h.b, prog.Start.Add(time.Minute).UnixMilli(), "testsendung alpha"), model.ErrNotFound},
		"invalid reference":              {"kein-verweis", model.ErrNotFound},
	} {
		if _, err := rp.Target(h.ctx, adult, c.ref); !errors.Is(err, c.want) {
			t.Errorf("target of %s: %v, want %v", name, err, c.want)
		}
	}
}
