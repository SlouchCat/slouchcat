package epg

import (
	"context"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// RecordingProgrammes is the guide as the recordings need it (dvr.Programmes, concept 28 stage 5):
// package dvr does not import epg, whose tests import package live, so main and the contract
// fixture hand the recording service this adapter of the guide.
type RecordingProgrammes struct{ Guide *Guide }

var _ dvr.Programmes = RecordingProgrammes{}

func dvrProgramme(p RemProgramme) dvr.Programme {
	return dvr.Programme{Start: p.Start, Stop: p.Stop, Title: p.Title, TitleNorm: p.TitleNorm, Subtitle: p.Subtitle,
		EpisodeNS: p.EpisodeNS, Onscreen: p.Onscreen, ExtID: p.ExtID}
}

// Target resolves a programmeRef for the session: the right and the visible channel first
// (model.ErrNotFound), then model.ErrLiveNoEPG for a channel without programme data.
func (a RecordingProgrammes) Target(ctx context.Context, session model.Session, ref string) (dvr.ProgrammeTarget, error) {
	t, err := a.Guide.ReminderTarget(ctx, session, ref)
	if err != nil {
		return dvr.ProgrammeTarget{}, err
	}
	return dvr.ProgrammeTarget{ChannelID: t.Channel.ID, EPGSourceID: t.EPGSourceID, XMLTVID: t.XMLTVID,
		Programme: dvrProgramme(t.RemProgramme)}, nil
}

// Window answers the programmes of the channel that start between from and to, false for a channel
// without programme data, and dvr.ErrGuideUnknown while the EPG channel of its mapping is not in the
// programme data yet (nothing may be concluded, 09 6.3).
func (a RecordingProgrammes) Window(ctx context.Context, channelID int64, from, to time.Time) ([]dvr.Programme, bool, error) {
	c, err := a.Guide.ReminderCandidates(ctx, channelID, from, to)
	if err != nil {
		return nil, false, err
	}
	if c.Unknown {
		return nil, false, dvr.ErrGuideUnknown
	}
	if !c.HasEPG {
		return nil, false, nil
	}
	out := make([]dvr.Programme, 0, len(c.Programmes))
	for _, p := range c.Programmes {
		out = append(out, dvrProgramme(p))
	}
	return out, true, nil
}
