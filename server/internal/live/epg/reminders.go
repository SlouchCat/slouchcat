package epg

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/epgq"
)

// The programmes as the reminders of package live/reminder see them (09 6.2, 6.3, 10; prefix
// rem): the programme of a programmeRef with the raw features a reminder stores, and the
// programmes of a channel in the search window of the reconcile run. Times are those the channel
// shows (with the shift of its mapping), the same as the guide's, so a stored start matches
// LiveProgramme.reminderId.

// RemProgramme is a programme with the features of the programme reference (07 3.10); a zero
// Stop is an unknown end, an empty field is absent.
type RemProgramme struct {
	Start, Stop                time.Time
	Title, TitleNorm           string
	Subtitle                   string
	EpisodeNS, Onscreen, ExtID string
}

// RemTarget is the programme of a programmeRef with its visible channel and the EPG channel of
// the mapping at this moment (07 3.10: for information only).
type RemTarget struct {
	Channel     model.LiveChannel
	EPGSourceID int64
	XMLTVID     string
	RemProgramme
}

// RemCandidates are the programmes of a channel in a window. HasEPG is false for a channel
// without programme data (no mapping, an orphaned one or one of a source switched off, 09 6.3
// «Sender ohne EPG mehr»); Unknown is true while the EPG channel of a mapping is not (yet) in
// epg.db, when nothing may be concluded.
type RemCandidates struct {
	HasEPG, Unknown bool
	EPGSourceID     int64
	XMLTVID         string
	Programmes      []RemProgramme
}

// RemRef is the programmeRef of a programme of channelID that starts at start (as the channel
// shows it) with the normalised title titleNorm.
func RemRef(channelID int64, start time.Time, titleNorm string) string {
	return guideRef(channelID, start.UnixMilli(), titleNorm)
}

// ReminderTarget resolves ref for a new reminder of the session: the right and the visible
// channel first (model.ErrNotFound), then model.ErrLiveNoEPG for a channel without programme
// data (03 DR-09) and model.ErrNotFound for a programme that is not in the guide.
func (g *Guide) ReminderTarget(ctx context.Context, session model.Session, ref string) (RemTarget, error) {
	if err := g.channels.CheckRight(session); err != nil {
		return RemTarget{}, err
	}
	channelID, startMs, hash, ok := ParseProgrammeRef(ref)
	if !ok {
		return RemTarget{}, model.ErrNotFound
	}
	c, err := g.channels.Channel(ctx, session, channelID)
	if err != nil {
		return RemTarget{}, err
	}
	m, mp, err := g.guideMappingOf(ctx, channelID)
	if err != nil {
		return RemTarget{}, err
	}
	if mp == nil || mp.epgID == 0 {
		return RemTarget{}, model.ErrLiveNoEPG
	}
	rows, err := m.q.RemProgrammes(ctx, epgq.RemProgrammesParams{EpgChannelID: mp.epgID, FromUtc: startMs - mp.shift, ToUtc: startMs - mp.shift})
	if err != nil {
		return RemTarget{}, fmt.Errorf("get programme of a reminder: %w", err)
	}
	i := slices.IndexFunc(rows, func(r epgq.RemProgrammesRow) bool { return guideTitleHash(r.TitleNorm) == hash })
	if i < 0 {
		return RemTarget{}, model.ErrNotFound
	}
	return RemTarget{Channel: c, EPGSourceID: mp.sourceID, XMLTVID: mp.xmltvID, RemProgramme: remProgramme(rows[i], mp.shift)}, nil
}

// ReminderCandidates returns the programmes of the visible channel channelID that start between
// from and to (both included), by start. It needs no session: the reconcile run of the reminders
// checks every profile's reminders at once and the right at the moment of sending.
func (g *Guide) ReminderCandidates(ctx context.Context, channelID int64, from, to time.Time) (RemCandidates, error) {
	m, mp, err := g.guideMappingOf(ctx, channelID)
	if err != nil {
		return RemCandidates{}, err
	}
	if mp == nil {
		return RemCandidates{}, nil
	}
	out := RemCandidates{HasEPG: true, EPGSourceID: mp.sourceID, XMLTVID: mp.xmltvID}
	if mp.epgID == 0 {
		out.Unknown = true
		return out, nil
	}
	rows, err := m.q.RemProgrammes(ctx, epgq.RemProgrammesParams{EpgChannelID: mp.epgID, FromUtc: from.UnixMilli() - mp.shift,
		ToUtc: to.UnixMilli() - mp.shift})
	if err != nil {
		return RemCandidates{}, fmt.Errorf("list programmes of reminders: %w", err)
	}
	out.Programmes = make([]RemProgramme, 0, len(rows))
	for _, r := range rows {
		out.Programmes = append(out.Programmes, remProgramme(r, mp.shift))
	}
	return out, nil
}

func remProgramme(r epgq.RemProgrammesRow, shift int64) RemProgramme {
	p := RemProgramme{Start: time.UnixMilli(r.StartUtc + shift), Title: r.Title, TitleNorm: r.TitleNorm, Subtitle: r.Subtitle.String,
		EpisodeNS: r.EpisodeNs.String, Onscreen: r.EpisodeOnscreen.String, ExtID: r.ExtProgID.String}
	if r.StopUtc.Valid {
		p.Stop = time.UnixMilli(r.StopUtc.Int64 + shift)
	}
	return p
}
