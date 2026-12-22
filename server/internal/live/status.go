package live

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The overview of the administration (concept 31 section 11.6): the state and the slots of every
// source, who watches what (with «Beenden»), the channels received without a viewer, the open
// grants and the problems, each cause once. «Sender prüfen» (plan B.28) waits in memory for a free
// slot, not over a restart.

// checkEvery is how often the checks waiting for a slot try again.
const checkEvery = 2 * time.Second

// Status answers getLiveStatus. A problem names its class only, never a text of the other side
// (K31-S-01; for targets in the home network the class is all there is, 11.6).
func (s *Service) Status(ctx context.Context) (model.LiveStatus, error) {
	srcs, err := s.ListSources(ctx)
	if err != nil {
		return model.LiveStatus{}, err
	}
	grants, err := s.ListGrants(ctx)
	if err != nil {
		return model.LiveStatus{}, err
	}
	out := model.LiveStatus{Sources: make([]model.LiveStatusSource, 0, len(srcs)), OpenGrants: len(grants.Proposals),
		Viewers: []model.LiveViewer{}, Warm: []model.LiveWarmChannel{}, Problems: []model.LiveStatusProblem{}}
	cat := s.cat.Load()
	name := func(id int64) string {
		if c := cat.byID[id]; c != nil {
			return c.name
		}
		return ""
	}
	for _, src := range srcs {
		st := model.LiveStatusSource{ID: src.ID, Name: src.Name, Kind: src.Kind, State: src.State, Slots: src.Slots,
			SlotsInUse: src.SlotsInUse}
		// Another device uses the login: the provider counts more connections than this server holds.
		if x := src.Xtream; x != nil && x.ActiveConnections != nil && *x.ActiveConnections > src.SlotsInUse {
			st.Notice = "active_cons"
		}
		out.Sources = append(out.Sources, st)
	}

	s.vmu.Lock()
	sessions := make([]int64, 0, len(s.viewers))
	bySession := map[int64][]int{}
	players := make([]playerKey, 0, len(s.viewers))
	for w := range s.viewers {
		bySession[w.sessionID] = append(bySession[w.sessionID], len(out.Viewers))
		out.Viewers = append(out.Viewers, model.LiveViewer{ID: w.seq, ChannelID: w.channelID, ChannelName: name(w.channelID),
			ProfileName: w.profile.Name, Since: w.since, Form: w.form})
		players = append(players, w.player)
	}
	s.vmu.Unlock()
	now := s.now()
	for i, pk := range players { // the pause of each viewer (package 11, numbers only)
		out.Viewers[i].Paused, out.Viewers[i].BehindSeconds = s.pauseStatus(pk, out.Viewers[i].ChannelID, now)
	}
	for id := range bySession {
		sessions = append(sessions, id)
	}
	// The device of a viewer by its name only, as the page «Streams» names it; the device id is a
	// secret (rule 10) and never leaves the service.
	if len(sessions) > 0 {
		rows, err := liveq.New(s.db.Read).ListLiveViewerDevices(ctx, sessions)
		if err != nil {
			return model.LiveStatus{}, fmt.Errorf("live: viewer devices: %w", err)
		}
		for _, r := range rows {
			for _, i := range bySession[r.SessionID] {
				out.Viewers[i].Device = r.DeviceName.String
			}
		}
	}
	slices.SortFunc(out.Viewers, func(a, b model.LiveViewer) int { return int(a.ID - b.ID) })
	// The logo and the programme now of each viewer's channel, the way the channel list has them.
	if len(out.Viewers) > 0 {
		nowOf := make([]model.LiveChannel, len(out.Viewers))
		for i, v := range out.Viewers {
			nowOf[i].ID = v.ChannelID
		}
		s.withNowNext(nowOf, s.now())
		for i := range out.Viewers {
			if c := cat.byID[out.Viewers[i].ChannelID]; c != nil {
				out.Viewers[i].LogoVersion = c.logo
			}
			out.Viewers[i].Now = nowOf[i].Now
		}
	}

	type cause struct {
		source int64
		kind   problem
	}
	problems := map[cause]*model.LiveStatusProblem{}
	s.mu.Lock()
	for id, rc := range s.recs {
		rank, _, idle := rc.yieldRank()
		if !idle {
			// The tap of a recording holds it without a viewer (concept 32 section 5.1).
			if rc.recording() {
				out.Warm = append(out.Warm, model.LiveWarmChannel{ChannelID: id, ChannelName: name(id), Reason: "recording"})
			}
			continue
		}
		reason := "linger"
		switch rank {
		case 2:
			reason = "keep_warm"
		case 0:
			reason = "neighbour"
		}
		out.Warm = append(out.Warm, model.LiveWarmChannel{ChannelID: id, ChannelName: name(id), Reason: reason})
	}
	for id, rt := range s.chans {
		c := cat.byID[id]
		if c == nil || rt.problem == problemNone {
			continue
		}
		k := cause{c.sourceID, rt.problem}
		p := problems[k]
		if p == nil {
			p = &model.LiveStatusProblem{Kind: string(rt.problem), Since: rt.problemAt, SourceID: c.sourceID, Detail: string(rt.problem)}
			problems[k] = p
		}
		p.Channels++
		if rt.problemAt.Before(p.Since) {
			p.Since = rt.problemAt
		}
	}
	for id, rt := range s.srcs {
		if rt.problem == problemNone || problems[cause{id, rt.problem}] != nil || cat.bySource[id] == nil {
			continue
		}
		problems[cause{id, rt.problem}] = &model.LiveStatusProblem{Kind: string(rt.problem), Since: rt.problemAt, SourceID: id,
			Detail: string(rt.problem)}
	}
	s.mu.Unlock()
	slices.SortFunc(out.Warm, func(a, b model.LiveWarmChannel) int { return int(a.ChannelID - b.ChannelID) })

	// «unruhige Quelle» (5.7): channels with unsteadyPerHour generations in the last hour, once
	// per source.
	unsteady := map[int64]int{}
	for _, c := range cat.order {
		if gens, _ := s.countsRead(c.id); gens >= unsteadyPerHour {
			unsteady[c.sourceID]++
		}
	}
	for id, n := range unsteady {
		problems[cause{id, "unsteady"}] = &model.LiveStatusProblem{Kind: "unsteady", Since: s.now().Add(-time.Hour), SourceID: id,
			Channels: n, Detail: "unsteady"}
	}
	// A device came recently through a proxy that is not trusted (8.6): it counts as away from home
	// and does not see the channels «Nur im Heimnetz», the ones counted here. No source of its own.
	// The same for a trusted proxy that sent no X-Forwarded-For: the device is unknown.
	for kind, seen := range map[problem]*proxySeen{problemUntrustedProxy: &s.untrusted, problemProxyNamesNoDevice: &s.nameless} {
		since, ok := seen.since(s.now())
		if !ok {
			continue
		}
		n := 0
		for _, c := range cat.order {
			if c.onlyHome {
				n++
			}
		}
		problems[cause{0, kind}] = &model.LiveStatusProblem{Kind: string(kind), Since: since, Channels: n, Detail: string(kind)}
	}
	// A programme source whose last load failed (13.2): its class, and the enabled channels that
	// follow its programme data.
	var follow map[int64]int
	for _, src := range srcs {
		if src.Kind != model.LiveSourceGuide || src.LastSync == nil || src.LastSync.Problem == "" {
			continue
		}
		f, ok := s.guideFailureOf(src.ID)
		if !ok {
			continue
		}
		if follow == nil {
			if follow, err = s.followingChannels(ctx); err != nil {
				return model.LiveStatus{}, err
			}
		}
		problems[cause{src.ID, model.LiveStatusGuideFailed}] = &model.LiveStatusProblem{Kind: model.LiveStatusGuideFailed,
			Since: f.since, SourceID: src.ID, Channels: follow[src.ID], Detail: src.LastSync.Problem}
	}
	for _, p := range problems {
		out.Problems = append(out.Problems, *p)
	}
	slices.SortFunc(out.Problems, func(a, b model.LiveStatusProblem) int {
		if a.SourceID != b.SourceID {
			return int(a.SourceID - b.SourceID)
		}
		if a.Kind < b.Kind {
			return -1
		}
		if a.Kind > b.Kind {
			return 1
		}
		return 0
	})
	return out, nil
}

// EndViewer answers endLiveViewer: the fetch ends cleanly (the device sees the end like any end
// of a fetch); model.ErrNotFound when no fetch has the id.
func (s *Service) EndViewer(_ context.Context, viewerID int64) error {
	s.vmu.Lock()
	var found *watcher
	for w := range s.viewers {
		if w.seq == viewerID {
			w.cancel()
			found = w
			break
		}
	}
	s.vmu.Unlock()
	if found == nil {
		return model.ErrNotFound
	}
	s.endPausesWhere(func(o *watcher) bool { return o.player == found.player && o.channelID == found.channelID })
	return nil
}

// CheckChannel answers checkLiveChannel: the channel is received once without a viewer (its
// formats are learned, a final problem is found anew); a running reception is the check. Without
// a free slot the check waits in memory until one is free (plan B.28).
func (s *Service) CheckChannel(_ context.Context, channelID int64) (model.LiveChannelCheck, error) {
	c := s.channelOf(channelID)
	if c == nil {
		return model.LiveChannelCheck{}, model.ErrNotFound
	}
	_, err := s.startCheck(c)
	switch {
	case errors.Is(err, errSlotsBusy), errors.Is(err, errRestartHold):
		s.cmu.Lock()
		s.checks[channelID] = true
		s.cmu.Unlock()
		return model.LiveChannelCheck{State: "queued"}, nil
	case err != nil:
		return model.LiveChannelCheck{}, err
	}
	return model.LiveChannelCheck{State: "running"}, nil
}

// startCheck starts the reception of a check; false without an error when one runs already.
func (s *Service) startCheck(c *channel) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return false, model.ErrNotFound
	}
	if s.recs[c.id] != nil {
		return false, nil
	}
	rt := s.receiverLocked(c)
	rt.problem = problemNone // the administrator asks again: a final problem does not refuse it
	rc, err := s.startLocked(c, rt, forWarm)
	if err != nil {
		if errors.Is(err, errNoReceiver) {
			return false, model.ErrLiveNoSignal
		}
		return false, err
	}
	rc.start() // without a viewer it lingers, then ends (7.2)
	return true, nil
}

// runChecks tries the waiting checks again; a channel gone meanwhile is dropped.
func (s *Service) runChecks() {
	s.cmu.Lock()
	ids := make([]int64, 0, len(s.checks))
	for id := range s.checks {
		ids = append(ids, id)
	}
	s.cmu.Unlock()
	for _, id := range ids {
		c := s.channelOf(id)
		if c != nil {
			if _, err := s.startCheck(c); errors.Is(err, errSlotsBusy) || errors.Is(err, errRestartHold) {
				continue
			}
		}
		s.cmu.Lock()
		delete(s.checks, id)
		s.cmu.Unlock()
	}
}

// checkQueued reports whether a check of the channel waits for a slot.
func (s *Service) checkQueued(channelID int64) bool {
	s.cmu.Lock()
	defer s.cmu.Unlock()
	return s.checks[channelID]
}

// followingChannels counts the enabled channels that follow the programme data of each programme
// source.
func (s *Service) followingChannels(ctx context.Context) (map[int64]int, error) {
	rows, err := liveq.New(s.db.Read).ListLiveEpgMappings(ctx)
	if err != nil {
		return nil, fmt.Errorf("live: list mappings: %w", err)
	}
	out := map[int64]int{}
	for _, r := range rows {
		if r.Enabled == 1 && r.EpgSourceID.Valid && mapped(r.EpgMode) {
			out[r.EpgSourceID.Int64]++
		}
	}
	return out, nil
}
