package live

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The monitoring of stage 3 (concept 28; streaming 9.1 to 9.3, architecture 5.3, 9, 10.2; LTV-011):
// what can be seen on the stream without decoding. Per connection a signal reads the figures of the
// distributor once a second (the watch of the receive, stream_run.go):
//
//   - an announced video or audio track without data while other data arrives warns after 15 s and
//     counts as a stall after 60 s; a PMT without sound is healthy, and a channel the administrator marked «hat keinen
//     Ton» (or no picture) expects nothing on that track;
//   - a bitrate below 20 % of the stored mean for 30 s warns;
//   - continuity errors above 1 % of the packets for 30 s warn, without a switch;
//   - a change of the tracks or of the picture parameters is a new section: a new probe of the
//     parameters is written, and a sound track that went from the PMT is the note «Sender hat sich
//     verändert», no outage;
//   - picture packets below 5 % of the usual for 60 s are the suspicion «stehendes Bild», a note
//     only (the safe detection by decoding is stage E, E-28-31 (a)).
//
// No data, a clock that stands and an HLS list that does not advance are stalls of the receive
// (ingest, stream_run.go). The monitor of the service (the watcher of reception_kinds.go) drives the
// return to the first entry in rank (fallback.go), the report of an outage of a permanent or
// scheduled channel after 10 minutes to the administrator (at most once per source and hour), and
// the checks of resting channels (checks.go). The thresholds are starting values (M-15).

func init() {
	newWatcher = func(s *Service) watcher { return newMonitor(s) }
}

// monitorStore reads what the monitoring and the checks need (queries/live/checks.sql); the tests
// use a fake.
type monitorStore interface {
	// trackFlags: the administrator marked the channel without sound or without picture.
	trackFlags(ctx context.Context, channelID int64) (noAudio, noVideo bool, err error)
	// favorites: the visible channels that are a favourite of any profile.
	favorites(ctx context.Context) ([]checkChannel, error)
	// channels: every visible channel in number order.
	channels(ctx context.Context) ([]checkChannel, error)
	// checks: the last check of every channel; saveCheck stores one, dropCheck forgets it.
	checks(ctx context.Context) ([]checkMark, error)
	saveCheck(ctx context.Context, m checkMark) error
	dropCheck(ctx context.Context, channelID int64) error
}

// recordingCheckStore reads the channels with a recording soon (stage 5, AK-L-092 (2), 11 11); the
// monitorStore over the database has it, a store of a test may not.
type recordingCheckStore interface {
	// recordings: the visible channels with a planned or waiting recording that starts writing
	// before until and has not ended at now, with the earliest start of writing.
	recordings(ctx context.Context, now, until time.Time) ([]recordingChannel, error)
}

// recordingChannel is a channel with a recording soon and when the first of them starts writing.
type recordingChannel struct {
	checkChannel
	start time.Time
}

func (st sqlMonitorStore) recordings(ctx context.Context, now, until time.Time) ([]recordingChannel, error) {
	rows, err := st.q.ListLiveCheckRecordings(ctx, liveq.ListLiveCheckRecordingsParams{
		Until: until.UnixMilli(), Now: sql.NullInt64{Int64: now.UnixMilli(), Valid: true}})
	out := make([]recordingChannel, 0, len(rows))
	for _, r := range rows {
		out = append(out, recordingChannel{checkChannel: checkChannel{id: r.ID, source: r.SourceID},
			start: time.UnixMilli(r.WriteStart)})
	}
	return out, err
}

// sqlMonitorStore is the monitorStore over the database; q reads, w writes.
type sqlMonitorStore struct{ q, w *liveq.Queries }

func (st sqlMonitorStore) trackFlags(ctx context.Context, channelID int64) (bool, bool, error) {
	r, err := st.q.GetLiveChannelTrackFlags(ctx, channelID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	return r.NoAudio == 1, r.NoVideo == 1, err
}

// A channel without a source (0) has nothing to check.
func (st sqlMonitorStore) favorites(ctx context.Context) ([]checkChannel, error) {
	rows, err := st.q.ListLiveCheckFavorites(ctx)
	out := make([]checkChannel, 0, len(rows))
	for _, r := range rows {
		if r.SourceID != 0 {
			out = append(out, checkChannel{id: r.ID, source: r.SourceID})
		}
	}
	return out, err
}

func (st sqlMonitorStore) channels(ctx context.Context) ([]checkChannel, error) {
	rows, err := st.q.ListLiveCheckChannels(ctx)
	out := make([]checkChannel, 0, len(rows))
	for _, r := range rows {
		if r.SourceID != 0 {
			out = append(out, checkChannel{id: r.ID, source: r.SourceID})
		}
	}
	return out, err
}

func (st sqlMonitorStore) checks(ctx context.Context) ([]checkMark, error) {
	rows, err := st.q.ListLiveChannelChecks(ctx)
	out := make([]checkMark, 0, len(rows))
	for _, r := range rows {
		out = append(out, checkMark{id: r.ChannelID, at: time.UnixMilli(r.CheckedAt), why: r.Reason})
	}
	return out, err
}

func (st sqlMonitorStore) saveCheck(ctx context.Context, m checkMark) error {
	return st.w.SaveLiveChannelCheck(ctx, liveq.SaveLiveChannelCheckParams{ChannelID: m.id, CheckedAt: m.at.UnixMilli(), Reason: m.why})
}

func (st sqlMonitorStore) dropCheck(ctx context.Context, channelID int64) error {
	return st.w.DeleteLiveChannelCheck(ctx, channelID)
}

// monEvent writes an event of the fallback, the monitoring or the checks (under Service.mu).
func (s *Service) monEvent(st *stream, kind, code string, detail map[string]any) {
	s.event(st, kind, code, detail)
	if f := s.k.mon.observe; f != nil {
		f(st.channelID, kind, code)
	}
}

// trackFlags reads what the administrator set for the tracks of the channel; without a store or on
// an error nothing is set.
func (s *Service) trackFlags(ctx context.Context, channelID int64) (noAudio, noVideo bool) {
	if s.k.mon.store == nil {
		return false, false
	}
	a, v, err := s.k.mon.store.trackFlags(ctx, channelID)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("live track flags", "channel_id", channelID, "err", err)
		}
		return false, false
	}
	return a, v
}

// monitor is the watcher of the service.
type monitor struct {
	s      *Service
	ctx    context.Context
	cancel context.CancelFunc
	chk    *checker

	// under Service.mu
	down    map[int64]downMark  // durable channels without reception, by channel
	alerted map[int64]time.Time // the last outage report, by alertKey
	// Stage 5 (recordingOutages): the channels of recordings without reception and the last report
	// per channel.
	recDown    map[int64]downMark
	recAlerted map[int64]time.Time
}

// alertKey is the key of the last outage report: the source, or for a channel without a known
// source the channel (as a negative number), so that two such channels do not share one report
// (review of stage 3, L11).
func alertKey(d downMark, channelID int64) int64 {
	if d.src != 0 {
		return d.src
	}
	return -channelID
}

// downMark is a durable channel without reception since since, on source src.
type downMark struct {
	since time.Time
	src   int64
}

func newMonitor(s *Service) *monitor {
	if s.k.mon.store == nil && s.db != nil {
		s.k.mon.store = sqlMonitorStore{q: liveq.New(s.db.Read), w: liveq.New(s.db.Write)}
	}
	ctx, cancel := context.WithCancel(context.Background())
	m := &monitor{s: s, ctx: ctx, cancel: cancel, down: map[int64]downMark{}, alerted: map[int64]time.Time{},
		recDown: map[int64]downMark{}, recAlerted: map[int64]time.Time{}}
	m.chk = newChecker(m)
	return m
}

func (m *monitor) tick(now time.Time) {
	m.returns(now)
	m.outages(now)
	m.recordingOutages(now)
	m.chk.tick(now)
}

// reconcile reads the candidates of the checks again at the next tick (a favourite, a schedule or
// the settings of the monitoring changed).
func (m *monitor) reconcile([]int64) { m.chk.dirty.Store(true) }

func (m *monitor) stop() {
	m.cancel()
	m.chk.wg.Wait()
}

// returns brings the streams back to their first entry in rank that run on a fallback without a
// consumer for returnAfter (5.3 «Rückkehr» 2).
func (m *monitor) returns(now time.Time) {
	s := m.s
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, st := range s.streams {
		if st.returnDueLocked(now) {
			st.switchToLocked(st.mainID, switchReturn)
		}
	}
}

// outages reports the permanent and scheduled channels without reception for outageAfter: a held
// stream that lost its connection or never ran, or a channel the reception keeps on its extended
// ladder after the stream ended. At most one report per source and hour (notify debounces too);
// resting and deferred channels are no outage (the reception reports a deferral itself), and
// neither is a channel whose targets in the home network are not confirmed (CodeNotPermitted): the
// attention source_not_permitted names its source.
func (m *monitor) outages(now time.Time) {
	s := m.s
	k := s.k.mon
	type report struct {
		ch, src int64
		since   time.Time
	}
	var out []report
	s.mu.Lock()
	seen := map[int64]bool{}
	for id, st := range s.streams {
		if st.ending || !st.durableLocked() {
			continue
		}
		seen[id] = true
		switch {
		case st.state == StateRunning || st.state == StateGrace || (st.isReady() && st.downSince.IsZero()):
			delete(m.down, id) // it receives (or ran and has not noted its break yet)
		case !st.downSince.IsZero():
			// It ran and broke: the outage counts from the break, whatever came before.
			m.down[id] = downMark{since: st.downSince, src: st.cur.SourceID}
		default:
			m.noteDownLocked(id, st.stateSince, st.cur.SourceID) // it never ran
		}
	}
	if r := s.rcp; r != nil {
		for id, o := range r.outage {
			if kind, ok := r.want[id]; seen[id] || !ok || !kind.durable() || o.code == CodeNotPermitted {
				continue
			}
			seen[id] = true
			m.noteDownLocked(id, o.since, firstSourceOf(r.plan, id))
		}
	}
	for key, t := range m.alerted {
		if now.Sub(t) >= k.outageEvery {
			delete(m.alerted, key) // the hour is over: the mark goes (L11)
		}
	}
	keys := map[int64]bool{}
	for id, d := range m.down {
		if !seen[id] {
			delete(m.down, id)
			continue
		}
		key := alertKey(d, id)
		if now.Sub(d.since) < k.outageAfter || keys[key] {
			continue
		}
		if _, ok := m.alerted[key]; ok {
			continue
		}
		keys[key] = true
		out = append(out, report{id, d.src, d.since})
	}
	s.mu.Unlock()
	for _, r := range out {
		// A report counts once it was taken; otherwise it comes again at the next tick (S3).
		if s.alerts.Outage(m.ctx, r.ch, r.src, r.since) {
			s.mu.Lock()
			m.alerted[alertKey(downMark{src: r.src}, r.ch)] = now
			s.mu.Unlock()
		}
	}
}

// RecordingAlerts is the report of an outage of the channel of a recording to the administrators
// (11 11, F-4): package notify may implement it beside Alerts, with its own text and without title,
// channel name of the profile or profile. Without it the report goes through Alerts.Outage.
type RecordingAlerts interface {
	// RecordingOutage: the channel of a running recording, or of one that starts writing within
	// 30 minutes, was not received for 10 minutes. It reports whether it took the report.
	RecordingOutage(ctx context.Context, channelID, sourceID int64, since time.Time) bool
}

// recordingSoon is how long before the start of writing an outage of the channel of a recording
// is reported (11 11).
const recordingSoon = 30 * time.Minute

// recordingOutages reports the channels of recordings without reception for outageAfter (11 11,
// F-4): a stream that a recording holds, a recording that waits for its stream, or the stream of a
// channel whose recording starts writing within 30 minutes. A durable channel is reported by
// outages already. At most one report per channel and hour.
func (m *monitor) recordingOutages(now time.Time) {
	s := m.s
	k := s.k.mon
	soon := m.chk.soon(now)
	type report struct {
		ch, src int64
		since   time.Time
	}
	var out []report
	s.mu.Lock()
	seen := map[int64]bool{}
	for id, st := range s.streams {
		if st.ending || st.durableLocked() {
			continue
		}
		if st.recordingsLocked() == 0 && !soon[id] {
			continue
		}
		seen[id] = true
		switch {
		case st.state == StateRunning || st.state == StateGrace || (st.isReady() && st.downSince.IsZero()):
			delete(m.recDown, id)
		case !st.downSince.IsZero():
			m.recDown[id] = downMark{since: st.downSince, src: st.cur.SourceID}
		default:
			if d, ok := m.recDown[id]; !ok || st.stateSince.Before(d.since) {
				m.recDown[id] = downMark{since: st.stateSince, src: st.cur.SourceID}
			}
		}
	}
	for _, r := range s.recs {
		if r.hold != nil || seen[r.channelID] || r.downSince.IsZero() {
			continue
		}
		if st := s.streams[r.channelID]; st != nil && st.durableLocked() {
			continue
		}
		seen[r.channelID] = true
		if d, ok := m.recDown[r.channelID]; !ok || r.downSince.Before(d.since) {
			m.recDown[r.channelID] = downMark{since: r.downSince, src: r.sourceID}
		}
	}
	for id, t := range m.recAlerted {
		if now.Sub(t) >= k.outageEvery {
			delete(m.recAlerted, id)
		}
	}
	for id, d := range m.recDown {
		switch {
		case !seen[id]:
			delete(m.recDown, id)
		case now.Sub(d.since) >= k.outageAfter && m.recAlerted[id].IsZero():
			out = append(out, report{id, d.src, d.since})
		}
	}
	s.mu.Unlock()
	for _, r := range out {
		var took bool
		if ra, ok := s.alerts.(RecordingAlerts); ok {
			took = ra.RecordingOutage(m.ctx, r.ch, r.src, r.since)
		} else {
			took = s.alerts.Outage(m.ctx, r.ch, r.src, r.since)
		}
		if took {
			s.mu.Lock()
			m.recAlerted[r.ch] = now
			s.mu.Unlock()
		}
	}
}

// noteDownLocked keeps the earliest time a durable channel was without reception.
func (m *monitor) noteDownLocked(id int64, since time.Time, src int64) {
	d, ok := m.down[id]
	if !ok || since.Before(d.since) {
		d.since = since
	}
	if src != 0 {
		d.src = src
	}
	m.down[id] = d
}

// firstSourceOf is the source of the first entry of a channel of the plan, 0 when unknown.
func firstSourceOf(p receptionPlan, id int64) int64 {
	for _, c := range p.Channels {
		if c.ID == id {
			return c.FirstSource
		}
	}
	return 0
}

// signal is the monitoring of one connection of a stream, fed once a second with the figures of
// the distributor while the connection runs. Times are arrival times (the wall clock); rates are
// measured against stream time (hub.Stats.Position), so a simulator that runs faster than real time
// gives the same rates.
type signal struct {
	k                monKnobs
	noAudio, noVideo bool
	stored           float64 // the stored bitrate of the entry (bits per second); 0: unknown

	start    time.Time
	seen     map[uint16]time.Time // when a track of the PMT was first seen
	samples  []sample
	ref      float64 // the usual bitrate measured on this connection (without a stored one)
	refVideo float64 // the usual picture packets per second of stream time
	lowSince time.Time
	ccSince  time.Time
	still    time.Time
	warned   map[string]bool
	sections int64
	prog     mpegts.Program
	video    mpegts.VideoParams
}

type sample struct {
	at                         time.Time
	pos                        time.Duration
	bytes, packets, cc, frames int64
}

// finding is what one look of a signal found: an event of kind with code; stall ends the
// connection like a stall (reconnect, fallback), params asks for a new probe of the parameters.
type finding struct {
	kind, code string
	detail     map[string]any
	stall      bool
	params     bool
}

func newSignal(k monKnobs, noAudio, noVideo bool, storedKbps int) *signal {
	return &signal{k: k, noAudio: noAudio, noVideo: noVideo, stored: float64(storedKbps) * 1000,
		seen: map[uint16]time.Time{}, warned: map[string]bool{}}
}

// observe looks at the figures st of the distributor at now.
func (g *signal) observe(st hub.Stats, now time.Time) []finding {
	if g.start.IsZero() {
		g.start, g.sections, g.prog, g.video = now, st.Sections, st.Program, st.Video
	}
	var out []finding
	if st.Sections != g.sections {
		g.sections = st.Sections
		if code := paramsChange(g.prog, st.Program, g.video, st.Video); code != "" {
			out = append(out, finding{kind: EventParamsChanged, code: code, params: true})
		}
		g.prog, g.video = st.Program, st.Video
		g.samples, g.ref, g.refVideo = nil, 0, 0 // a new section: the usual rates start again
		g.lowSince, g.ccSince, g.still = time.Time{}, time.Time{}, time.Time{}
	}
	out = append(out, g.tracks(st, now)...)
	return append(out, g.rates(st, now)...)
}

// paramsChange names a change of the program from a to b or of the picture parameters from va to
// vb: audio_removed (a sound track went from the PMT, «Sender hat sich verändert»), tracks, video;
// "" when nothing of it changed.
func paramsChange(a, b mpegts.Program, va, vb mpegts.VideoParams) string {
	count := func(p mpegts.Program) int {
		n := 0
		for _, s := range p.Streams {
			if s.Kind == mpegts.KindAudio {
				n++
			}
		}
		return n
	}
	switch {
	case count(b) < count(a):
		return "audio_removed"
	case !a.SameComposition(b):
		return "tracks"
	case va.Known() && vb.Known() && va != vb:
		return "video"
	}
	return ""
}

// tracks checks the announced video and audio tracks for data.
func (g *signal) tracks(st hub.Stats, now time.Time) []finding {
	var out []finding
	for _, ts := range st.Streams {
		var kind string
		switch {
		case ts.Kind == mpegts.KindVideo && !g.noVideo:
			kind = EventNoVideo
		case ts.Kind == mpegts.KindAudio && !g.noAudio:
			kind = EventNoAudio
		default:
			continue
		}
		first, ok := g.seen[ts.PID]
		if !ok {
			first = now
			g.seen[ts.PID] = now
		}
		last := ts.LastData
		if last.Before(first) {
			last = first
		}
		// The gap counts while other data arrives: a stream without any data (or an HLS source
		// between two segments) is a case of the stall, not of a track.
		upto := now
		if st.LastArrival.Before(now) {
			upto = st.LastArrival
		}
		gap := upto.Sub(last)
		key := kind + strconv.Itoa(int(ts.PID))
		d := map[string]any{"pid": ts.PID, "seconds": int(gap.Seconds())}
		switch {
		case gap >= g.k.stallMissing:
			out = append(out, finding{kind: kind, code: "stall", detail: d, stall: true})
		case gap >= g.k.warnMissing:
			if !g.warned[key] {
				g.warned[key] = true
				out = append(out, finding{kind: kind, code: "warning", detail: d})
			}
		default:
			delete(g.warned, key)
		}
	}
	return out
}

// rates checks the bitrate, the continuity errors and the size of the picture over rateSpan.
func (g *signal) rates(st hub.Stats, now time.Time) []finding {
	cur := sample{at: now, pos: st.Position, bytes: st.Bytes, packets: st.Packets, cc: st.CCErrors}
	hasVideo := false
	for _, ts := range st.Streams {
		if ts.Kind == mpegts.KindVideo {
			cur.frames += ts.Packets
			hasVideo = true
		}
	}
	g.samples = append(g.samples, cur)
	base := -1
	for i, x := range g.samples {
		if now.Sub(x.at) >= g.k.rateSpan {
			base = i
		}
	}
	if base < 0 {
		return nil
	}
	b := g.samples[base]
	g.samples = g.samples[base:]
	span := (cur.pos - b.pos).Seconds()
	if span <= 0 {
		return nil // the clock stands: the stall of the receive decides
	}
	var out []finding
	rate := float64(cur.bytes-b.bytes) * 8 / span
	ref := g.stored
	if ref <= 0 {
		g.ref = max(g.ref, rate)
		ref = g.ref
	}
	if f, ok := g.episode("low", rate < g.k.lowShare*ref, &g.lowSince, g.k.lowWindow, now); ok {
		f.kind, f.detail = EventLowBitrate, map[string]any{"kbps": int(rate / 1000), "usualKbps": int(ref / 1000)}
		out = append(out, f)
	}
	share := 0.0
	if n := cur.packets - b.packets; n > 0 {
		share = float64(cur.cc-b.cc) / float64(n)
	}
	if f, ok := g.episode("cc", share > g.k.ccShare, &g.ccSince, g.k.ccWindow, now); ok {
		f.kind, f.detail = EventCCErrors, map[string]any{"permille": int(share * 1000)}
		out = append(out, f)
	}
	if hasVideo && !g.noVideo {
		frames := float64(cur.frames-b.frames) / span
		g.refVideo = max(g.refVideo, frames)
		if f, ok := g.episode("still", frames < g.k.stillShare*g.refVideo, &g.still, g.k.stillWindow, now); ok {
			f.kind, f.code = EventStillPicture, "suspicion"
			out = append(out, f)
		}
	}
	return out
}

// episode follows a condition that must hold for window: it reports a warning once when it held
// that long, and starts again when it no longer holds.
func (g *signal) episode(key string, cond bool, since *time.Time, window time.Duration, now time.Time) (finding, bool) {
	if !cond {
		*since = time.Time{}
		delete(g.warned, key)
		return finding{}, false
	}
	if since.IsZero() {
		*since = now
	}
	if now.Sub(*since) < window || g.warned[key] {
		return finding{}, false
	}
	g.warned[key] = true
	return finding{code: "warning"}, true
}
