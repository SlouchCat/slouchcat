package main

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/epg"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The pieces of the wiring of stage 5 (concept 28, ADR 0053) that are no service of their own: the
// programme guide as dvr.Programmes, the recordings for the sessions, which are built before the
// recording service, and the folders of the location «Aufnahmen» for the library, which is built
// before live TV.

// guideProgrammes is dvr.Programmes over the guide of package live/epg (dvr does not import epg,
// whose tests import package live).
type guideProgrammes struct{ g *epg.Guide }

func remProgramme(p epg.RemProgramme) dvr.Programme {
	return dvr.Programme{Start: p.Start, Stop: p.Stop, Title: p.Title, TitleNorm: p.TitleNorm, Subtitle: p.Subtitle,
		EpisodeNS: p.EpisodeNS, Onscreen: p.Onscreen, ExtID: p.ExtID}
}

// Target resolves a programmeRef for the session: the right and the visible channel first
// (model.ErrNotFound), then model.ErrLiveNoEPG for a channel without programme data.
func (a guideProgrammes) Target(ctx context.Context, session model.Session, ref string) (dvr.ProgrammeTarget, error) {
	t, err := a.g.ReminderTarget(ctx, session, ref)
	if err != nil {
		return dvr.ProgrammeTarget{}, err
	}
	return dvr.ProgrammeTarget{ChannelID: t.Channel.ID, EPGSourceID: t.EPGSourceID, XMLTVID: t.XMLTVID,
		Programme: remProgramme(t.RemProgramme)}, nil
}

// Window answers the programmes of the channel that start between from and to, false for a channel
// without programme data, and dvr.ErrGuideUnknown while the EPG channel of its mapping is not in
// the programme data yet (nothing may be concluded, 09 6.3).
func (a guideProgrammes) Window(ctx context.Context, channelID int64, from, to time.Time) ([]dvr.Programme, bool, error) {
	c, err := a.g.ReminderCandidates(ctx, channelID, from, to)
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
		out = append(out, remProgramme(p))
	}
	return out, true, nil
}

// lateRecordings hands the live sessions the recordings (live.SessionOptions.Recordings): the
// recording service needs the stream management, which needs the sessions as owners, so the source
// is set after both, before any request or tune.
type lateRecordings struct {
	mu  sync.RWMutex
	src live.RecordingSource
}

func (l *lateRecordings) set(src live.RecordingSource) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.src = src
}

func (l *lateRecordings) get() live.RecordingSource {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.src
}

// errNoRecordings answers while the source is not set (it never is, outside a start that failed).
var errNoRecordings = errors.New("live recordings not wired")

func (l *lateRecordings) Recording(ctx context.Context, session model.Session, id string) (model.LiveRecording, error) {
	src := l.get()
	if src == nil {
		return model.LiveRecording{}, model.ErrNotFound
	}
	return src.Recording(ctx, session, id)
}

func (l *lateRecordings) Parts(ctx context.Context, id string) (live.RecordingParts, error) {
	src := l.get()
	if src == nil {
		return nil, errNoRecordings
	}
	return src.Parts(ctx, id)
}

// liveRecordingRoots answers the folders of the locations «Aufnahmen» for the library
// (library.WithLiveRecordingRoots, AK-L-148). The library is built before live TV, so newLiveTV sets
// the function of the location; until then the database is not served, and a start that failed
// before refuses every folder rather than none.
type liveRecordingRoots struct {
	mu    sync.RWMutex
	roots func(ctx context.Context) ([]string, error)
}

func (r *liveRecordingRoots) set(fn func(ctx context.Context) ([]string, error)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.roots = fn
}

// errRecordingRootsUnknown refuses a library root while the locations «Aufnahmen» are not known.
var errRecordingRootsUnknown = errors.New("the locations of the live recordings are not known yet")

func (r *liveRecordingRoots) Roots(ctx context.Context) ([]string, error) {
	r.mu.RLock()
	fn := r.roots
	r.mu.RUnlock()
	if fn == nil {
		return nil, errRecordingRootsUnknown
	}
	return fn(ctx)
}
