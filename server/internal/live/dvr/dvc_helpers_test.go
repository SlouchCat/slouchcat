package dvr_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The test rig of the reconcile run and the care of the channels (P11, prefix dvc): the rig of the
// planner (dvpRig) with a guide whose programmes a test replaces like an import does.

type dvcRig struct {
	*dvpRig
	guide *dvcGuide
}

func newDvcRig(t *testing.T) *dvcRig {
	t.Helper()
	g := &dvcGuide{targets: map[string]dvr.ProgrammeTarget{}, progs: map[int64][]dvr.Programme{}, errs: map[int64]error{}}
	r := newDvpRig(t, mpegtstest.Config{}, func(o *dvr.ServiceOptions) { o.Programmes = g })
	return &dvcRig{dvpRig: r, guide: g}
}

// dvcProg is a programme of the guide; its normalised title is the title in lower case.
func dvcProg(start time.Time, d time.Duration, title string) dvr.Programme {
	return dvr.Programme{Start: start, Stop: start.Add(d), Title: title, TitleNorm: strings.ToLower(title)}
}

// single plans a single recording of profile 1 of the programme p on channel 1 with pre- and
// post-roll and returns its id.
func (r *dvcRig) single(p dvr.Programme, pre, post int) string {
	r.t.Helper()
	ref := "1-" + itoa(p.Start.UnixMilli()) + "-" + p.TitleNorm
	r.guide.mu.Lock()
	r.guide.targets[ref] = dvr.ProgrammeTarget{ChannelID: 1, XMLTVID: "eins.invalid", Programme: p}
	r.guide.mu.Unlock()
	c, err := r.svc.Create(r.t.Context(), r.session(1), model.LiveRecordingCreate{Kind: model.LiveRecordingSingle, ProgrammeRef: ref,
		PreMinutes: &pre, PostMinutes: &post})
	if err != nil {
		r.t.Fatal(err)
	}
	return c.Recording.ID
}

// reconcile runs the part of livetv.epg.reconcile for the recordings.
func (r *dvcRig) reconcile() {
	r.t.Helper()
	if err := r.svc.Reconcile(r.t.Context()); err != nil {
		r.t.Fatal(err)
	}
}

// ms is a column of a recording as milliseconds (0: NULL).
func (r *dvcRig) ms(id, col string) time.Time {
	r.t.Helper()
	v := r.column(id, col)
	if !v.Valid {
		return time.Time{}
	}
	var n int64
	for _, c := range v.String {
		n = n*10 + int64(c-'0')
	}
	return time.UnixMilli(n).UTC()
}

// notesOf are the messages of a kind about a recording.
func (r *dvcRig) notesOf(id string, kind dvr.NoteKind) []dvr.Note {
	var out []dvr.Note
	for _, n := range r.notes.Notes() {
		if n.RecordingID == id && n.Kind == kind {
			out = append(out, n)
		}
	}
	return out
}

// dvcGuide is the guide: the targets of the programmeRefs and, per channel, the programmes of the
// last import. A channel without an entry has no programme data; errs answers an error instead.
type dvcGuide struct {
	mu      sync.Mutex
	targets map[string]dvr.ProgrammeTarget
	progs   map[int64][]dvr.Programme
	errs    map[int64]error
	windows int
}

// set replaces the programmes of a channel (an import); none at all: the channel has no
// programme data any more.
func (g *dvcGuide) set(channelID int64, progs ...dvr.Programme) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if progs == nil {
		delete(g.progs, channelID)
		return
	}
	g.progs[channelID] = progs
}

func (g *dvcGuide) fail(channelID int64, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.errs[channelID] = err
}

func (g *dvcGuide) Target(_ context.Context, _ model.Session, ref string) (dvr.ProgrammeTarget, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	t, ok := g.targets[ref]
	if !ok {
		return dvr.ProgrammeTarget{}, model.ErrNotFound
	}
	return t, nil
}

func (g *dvcGuide) Window(_ context.Context, channelID int64, from, to time.Time) ([]dvr.Programme, bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.windows++
	if err := g.errs[channelID]; err != nil {
		return nil, false, err
	}
	progs, ok := g.progs[channelID]
	if !ok {
		return nil, false, nil
	}
	var out []dvr.Programme
	for _, p := range progs {
		if !p.Start.Before(from) && !p.Start.After(to) {
			out = append(out, p)
		}
	}
	return out, true, nil
}
