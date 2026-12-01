package live

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The diagnosis log live_stream_events (07 3.8, LA-13): events of the receivers with codes,
// numbers and a host, never an address, a path, a query or a credential. They are written by one
// goroutine of Run, at most one per channel, kind and second; the log keeps 7 days and at most
// 50,000 rows.

const (
	eventKeep    = 7 * 24 * time.Hour
	eventMaxRows = 50_000
	eventQueue   = 512
)

type eventLog struct {
	s     *Service
	in    chan func(ctx context.Context, q *liveq.Queries) error
	quit  chan struct{}
	done  chan struct{}
	once  sync.Once
	stop1 sync.Once
	last  map[eventKey]time.Time // under Service.mu

	// The access state of the sources («Zugang prüfen») is state, not diagnosis: it never drops.
	// The newest write per source waits here until the writer takes it.
	amu    sync.Mutex
	access map[int64]func(context.Context, *liveq.Queries) error
	kick   chan struct{}
}

type eventKey struct {
	channel int64
	kind    string
	pid     uint16 // the track the event names; 0: none
}

func newEventLog(s *Service) *eventLog {
	return &eventLog{s: s, in: make(chan func(context.Context, *liveq.Queries) error, eventQueue),
		quit: make(chan struct{}), done: make(chan struct{}), last: map[eventKey]time.Time{},
		access: map[int64]func(context.Context, *liveq.Queries) error{}, kick: make(chan struct{}, 1)}
}

// start runs the writer (once).
func (l *eventLog) start() {
	l.once.Do(func() {
		go l.write()
	})
}

// stop ends the writer after it wrote what is queued.
func (l *eventLog) stop() {
	l.stop1.Do(func() { close(l.quit) })
	l.once.Do(func() { close(l.done) }) // never started
	<-l.done
}

func (l *eventLog) write() {
	defer close(l.done)
	ctx := context.Background()
	run := func(fn func(context.Context, *liveq.Queries) error) {
		if l.s.db == nil {
			return
		}
		if err := fn(ctx, liveq.New(l.s.db.Write)); err != nil {
			l.s.log.Warn("live event", "err", err)
		}
	}
	for {
		select {
		case fn := <-l.in:
			l.flushAccess(run) // first: what came before an event is written before it
			run(fn)
		case <-l.kick:
			l.flushAccess(run)
		case <-l.quit:
			for {
				select {
				case fn := <-l.in:
					l.flushAccess(run)
					run(fn)
				default:
					l.flushAccess(run)
					return
				}
			}
		}
	}
}

// setAccess hands the access write of a source to the writer; a newer one replaces a waiting one.
func (l *eventLog) setAccess(sourceID int64, fn func(context.Context, *liveq.Queries) error) {
	if l.s.db == nil {
		return
	}
	l.amu.Lock()
	l.access[sourceID] = fn
	l.amu.Unlock()
	select {
	case l.kick <- struct{}{}:
	default:
	}
}

// flushAccess runs the waiting access writes.
func (l *eventLog) flushAccess(run func(func(context.Context, *liveq.Queries) error)) {
	l.amu.Lock()
	if len(l.access) == 0 {
		l.amu.Unlock()
		return
	}
	waiting := l.access
	l.access = map[int64]func(context.Context, *liveq.Queries) error{}
	l.amu.Unlock()
	for _, fn := range waiting {
		run(fn)
	}
}

// enqueue hands fn to the writer; without room it is dropped (the log is diagnosis, not state).
func (l *eventLog) enqueue(fn func(context.Context, *liveq.Queries) error) {
	if l.s.db == nil {
		return
	}
	select {
	case l.in <- fn:
	default:
	}
}

// event records an event of a stream (under Service.mu). detail holds only codes, numbers and a
// host.
func (s *Service) event(st *stream, kind, code string, detail map[string]any) {
	now := s.now()
	k := eventKey{channel: st.channelID, kind: kind}
	if pid, ok := detail["pid"].(uint16); ok {
		k.pid = pid // the same kind on another track is another event (review of stage 3, L12)
	}
	if t, ok := s.ev.last[k]; ok && now.Sub(t) < time.Second {
		return
	}
	s.ev.last[k] = now
	if len(s.ev.last) > 4096 {
		clear(s.ev.last)
	}
	p := liveq.InsertLiveStreamEventParams{
		At: now.UnixMilli(), Kind: kind,
		ChannelID: sql.NullInt64{Int64: st.channelID, Valid: st.channelID != 0},
		StreamID:  sql.NullInt64{Int64: st.cur.StreamID, Valid: st.cur.StreamID != 0},
		SourceID:  sql.NullInt64{Int64: st.cur.SourceID, Valid: st.cur.SourceID != 0},
		Code:      sql.NullString{String: code, Valid: code != ""},
	}
	if len(detail) > 0 {
		if b, err := json.Marshal(detail); err == nil {
			p.Detail = sql.NullString{String: string(b), Valid: true}
		}
	}
	s.ev.enqueue(func(ctx context.Context, q *liveq.Queries) error { return q.InsertLiveStreamEvent(ctx, p) })
}

// dbAccess writes the access state of a source through the writer, on a way of its own that never
// drops (the queue of the events drops when it is full).
func (s *Service) dbAccess(sourceID int64, fn func(context.Context, *liveq.Queries) error) {
	s.ev.setAccess(sourceID, fn)
}

// prune drops events older than 7 days and above 50,000 rows.
func (l *eventLog) prune(ctx context.Context) {
	if l.s.db == nil {
		return
	}
	q := liveq.New(l.s.db.Write)
	if _, err := q.PruneLiveStreamEventsBefore(ctx, l.s.now().Add(-eventKeep).UnixMilli()); err != nil {
		l.s.log.Warn("live event prune", "err", err)
	}
	if _, err := q.PruneLiveStreamEventsOver(ctx, eventMaxRows); err != nil {
		l.s.log.Warn("live event prune", "err", err)
	}
}

// Event limits of listLiveEvents.
const (
	defaultEventLimit = 50
	maxEventLimit     = 200
)

// Events returns one page of the log (listLiveEvents), newest first.
func (s *Service) Events(ctx context.Context, q model.LiveEventQuery) (model.LiveEventPage, error) {
	if s.db == nil {
		return model.LiveEventPage{}, errNoDB
	}
	kinds := q.Kinds
	if kinds == nil {
		kinds = []string{}
	}
	kj, err := json.Marshal(kinds)
	if err != nil {
		return model.LiveEventPage{}, err
	}
	to := q.To
	if to.IsZero() {
		to = s.now().Add(time.Millisecond)
	}
	lim := q.Limit
	if lim <= 0 {
		lim = defaultEventLimit
	}
	lim = min(lim, maxEventLimit)
	off := max(q.Offset, 0)
	from := int64(0)
	if !q.From.IsZero() {
		from = q.From.UnixMilli()
	}
	r := liveq.New(s.db.Read)
	rows, err := r.ListLiveStreamEvents(ctx, liveq.ListLiveStreamEventsParams{ChannelID: q.ChannelID, SourceID: q.SourceID,
		FromAt: from, ToAt: to.UnixMilli(), Kinds: string(kj), Off: int64(off), Lim: int64(lim)})
	if err != nil {
		return model.LiveEventPage{}, err
	}
	total, err := r.CountLiveStreamEvents(ctx, liveq.CountLiveStreamEventsParams{ChannelID: q.ChannelID, SourceID: q.SourceID,
		FromAt: from, ToAt: to.UnixMilli(), Kinds: string(kj)})
	if err != nil {
		return model.LiveEventPage{}, err
	}
	page := model.LiveEventPage{Items: make([]model.LiveEvent, 0, len(rows)), Total: int(total), Offset: off}
	for _, row := range rows {
		e := model.LiveEvent{ID: row.ID, At: time.UnixMilli(row.At), Kind: row.Kind, ChannelID: row.ChannelID.Int64,
			ChannelName: row.ChannelName, SourceID: row.SourceID.Int64, SourceName: row.SourceName, Code: row.Code.String}
		if row.Detail.Valid {
			// The host of a receiver event; for a fixed target confirmed or revoked by the
			// catalogue (stage H, A-11) also its first port and the administrator.
			// Since contract 1.47.0 also the last port and the hostname of a target, and the
			// counters of a UDP or RTP receive (udpDetail).
			var d struct {
				Host         string `json:"host"`
				Port         int    `json:"port"`
				PortTo       int    `json:"port_to"`
				Hostname     string `json:"hostname"`
				AccountEmail string `json:"account_email"`
				UDP          *struct {
					Datagrams int64 `json:"datagrams"`
					Lost      int64 `json:"lost"`
					Late      int64 `json:"late"`
					Flood     int64 `json:"flood"`
					Foreign   int64 `json:"foreign"`
					Invalid   int64 `json:"invalid"`
					Buffer    int   `json:"buffer"`
				} `json:"udp"`
			}
			if json.Unmarshal([]byte(row.Detail.String), &d) == nil {
				e.Host, e.AccountEmail, e.Hostname = d.Host, d.AccountEmail, d.Hostname
				if d.Port >= 1 && d.Port <= 65535 {
					e.Port = d.Port
				}
				if d.PortTo > e.Port && d.PortTo <= 65535 {
					e.PortTo = d.PortTo
				}
				if u := d.UDP; u != nil {
					e.UDP = &model.LiveUDPCounters{Datagrams: max(u.Datagrams, 0), Lost: max(u.Lost, 0), Late: max(u.Late, 0),
						Flood: max(u.Flood, 0), Foreign: max(u.Foreign, 0), Invalid: max(u.Invalid, 0), ReceiveBuffer: max(u.Buffer, 0)}
				}
			}
		}
		page.Items = append(page.Items, e)
	}
	return page, nil
}

// Disturbance kinds of LiveDiagnostics.now (LiveDisturbance.kind).
const (
	disturbReconnecting = "reconnecting" // the stream tries again on its ladder
	disturbFrozen       = "frozen"       // stage 3: the last attempt ended as a stall (05 9.1, 9.2)
	disturbUnreachable  = "unreachable"  // stage 3: a durable channel without a stream on its extended ladder
)

// Diagnostics returns the diagnosis page (getLiveDiagnostics, LA-13): the channels disturbed now
// from memory (since stage 3 also a stall and the durable channels on their extended ladder), the
// deferred channels, the sources with «Zugang prüfen», what the server learned of them, their
// switch preload and the hint single_connection, and the outages, reconnects and switches to
// another source entry of 7 days from the log.
func (s *Service) Diagnostics(ctx context.Context) (model.LiveDiagnostics, error) {
	now := s.now()
	d := model.LiveDiagnostics{Now: []model.LiveDisturbance{}, Sources: []model.LiveSourceDiagnosis{},
		PerChannel: []model.LiveChannelDiagnosis{}, Heat: make([][]int, 7)}
	for i := range d.Heat {
		d.Heat[i] = make([]int, 24)
	}
	s.mu.Lock()
	for _, st := range s.streams {
		if st.ending || (st.state != StateReconnecting && st.state != StateDisturbed) {
			continue
		}
		kind := disturbReconnecting
		if st.lastErr == string(ingest.CodeStalled) {
			kind = disturbFrozen
		}
		d.Now = append(d.Now, model.LiveDisturbance{ChannelID: st.channelID, Name: st.ch.Name, Kind: kind,
			Since: st.stateSince, NextAttempt: st.nextTry})
	}
	if r := s.rcp; r != nil {
		for ch, o := range r.outage {
			if s.streams[ch] == nil {
				x := model.LiveDisturbance{ChannelID: ch, Kind: disturbUnreachable, Since: o.since, NextAttempt: o.next}
				if o.code == CodeNotPermitted { // a missing confirmation, no outage (15 LA-13)
					x.Kind, x.NextAttempt = model.LiveHealthNotPermitted, time.Time{}
				}
				d.Now = append(d.Now, x)
			}
		}
	}
	runtimes := map[int64]*model.LiveSourceRuntime{}
	for id, src := range s.sources {
		if r := src.runtime(now); r != nil {
			runtimes[id] = r
		}
	}
	reception := s.rcp != nil
	s.mu.Unlock()
	sort.Slice(d.Now, func(i, j int) bool {
		if !d.Now[i].Since.Equal(d.Now[j].Since) {
			return d.Now[i].Since.Before(d.Now[j].Since)
		}
		return d.Now[i].ChannelID < d.Now[j].ChannelID
	})
	if reception {
		d.Deferred = []model.LiveDeferredChannel{}
		for _, x := range s.Deferrals() {
			d.Deferred = append(d.Deferred, model.LiveDeferredChannel{ChannelID: x.ChannelID, LiveDeferral: model.LiveDeferral{
				Cause: x.Cause, Since: x.Since, Attempts: x.Attempts, NextAttempt: x.NextAttempt}})
		}
	}
	if s.db == nil {
		return d, nil
	}
	r := liveq.New(s.db.Read)
	if err := s.nameDiagnostics(ctx, r, &d); err != nil {
		return d, err
	}
	srcs, err := r.ListLiveSourceAccess(ctx)
	if err != nil {
		return d, err
	}
	for _, row := range srcs {
		sd := model.LiveSourceDiagnosis{SourceID: row.ID, Name: row.Name, AccessState: row.AccessState, Runtime: runtimes[row.ID],
			PreloadEnabled: row.PreloadEnabled == 1}
		if row.AccessRetryAt.Valid {
			sd.AccessRetryAt = time.UnixMilli(row.AccessRetryAt.Int64)
		}
		// The hint as Service.SourceHint gives it, only where the switch is on (E-28-02 (b)).
		if sd.PreloadEnabled && sd.Runtime != nil {
			sd.Hint = HintSingleConnection
		}
		d.Sources = append(d.Sources, sd)
	}
	switches := 0
	d.Switches = &switches
	loc := now.Location()
	y, m, dd := now.In(loc).Date()
	firstDay := time.Date(y, m, dd, 0, 0, 0, 0, loc).AddDate(0, 0, -6)
	evs, err := r.ListLiveOutageEvents(ctx, firstDay.UnixMilli())
	if err != nil {
		return d, err
	}
	per := map[int64]*model.LiveChannelDiagnosis{}
	for _, e := range evs {
		if e.Kind == EventSourceSwitched {
			switches++ // by itself or by hand; no row of perChannel
			continue
		}
		t := time.UnixMilli(e.At).In(loc)
		day := int(t.Sub(firstDay).Hours() / 24)
		var c *model.LiveChannelDiagnosis
		if e.ChannelID.Valid {
			c = per[e.ChannelID.Int64]
			if c == nil {
				c = &model.LiveChannelDiagnosis{ChannelID: e.ChannelID.Int64}
				per[e.ChannelID.Int64] = c
			}
		}
		switch e.Kind {
		case "disturbed":
			d.Outages++
			if day >= 0 && day < 7 {
				d.Heat[day][t.Hour()]++
			}
			if c != nil {
				c.Outages7d++
			}
		case "reconnect":
			d.Reconnects++
			if c != nil {
				c.Reconnects7++
			}
		}
	}
	if len(per) == 0 {
		return d, nil
	}
	ids := make([]int64, 0, len(per))
	for id := range per {
		ids = append(ids, id)
	}
	names, err := r.ListLiveChannelNames(ctx, ids)
	if err != nil {
		return d, err
	}
	for _, n := range names {
		if c := per[n.ID]; c != nil {
			c.Name = n.Name
		}
	}
	lasts, err := r.ListLiveChannelLastErrors(ctx, firstDay.UnixMilli())
	if err != nil {
		return d, err
	}
	for _, l := range lasts {
		if c := per[l.ChannelID.Int64]; c != nil {
			c.LastError = l.Code
		}
	}
	for _, c := range per {
		d.PerChannel = append(d.PerChannel, *c)
	}
	sort.Slice(d.PerChannel, func(i, j int) bool {
		a, b := d.PerChannel[i], d.PerChannel[j]
		if a.Outages7d != b.Outages7d {
			return a.Outages7d > b.Outages7d
		}
		return a.ChannelID < b.ChannelID
	})
	return d, nil
}

// nameDiagnostics fills in the channel names of the disturbances and deferrals that come from the
// reception (they have no stream, so no channel of their own).
func (s *Service) nameDiagnostics(ctx context.Context, r *liveq.Queries, d *model.LiveDiagnostics) error {
	var ids []int64
	for _, x := range d.Now {
		if x.Name == "" {
			ids = append(ids, x.ChannelID)
		}
	}
	for _, x := range d.Deferred {
		ids = append(ids, x.ChannelID)
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := r.ListLiveChannelNames(ctx, ids)
	if err != nil {
		return err
	}
	names := make(map[int64]string, len(rows))
	for _, n := range rows {
		names[n.ID] = n.Name
	}
	for i := range d.Now {
		if d.Now[i].Name == "" {
			d.Now[i].Name = names[d.Now[i].ChannelID]
		}
	}
	for i := range d.Deferred {
		d.Deferred[i].Name = names[d.Deferred[i].ChannelID]
	}
	return nil
}

// The reports of the reception to the administrators (E-28-32 (A), architecture 10.2): Alerts
// over a notifier (notify.Service), wired by main as Options.Alerts. The reception and the
// monitoring give ids; NotifyAlerts looks up the names of channel and source and hands the report
// on in a goroutine of its own, so the reception clock never waits for the database or the
// notifier (Alerts: «calls never block»). The debouncing per source, channel and hour is in the
// notifier; a report of a channel that is gone is dropped.

// AlertNotifier is what the reports go to, with names: no programme, no address, no credential.
type AlertNotifier interface {
	LiveOutage(ctx context.Context, channelID int64, channel string, sourceID int64, source string, since time.Time)
	LiveDeferred(ctx context.Context, channelID int64, channel, cause string, since time.Time)
	LiveDeferredAtStart(ctx context.Context, n int)
}

// RecordingAlertNotifier is what the report of an outage of the channel of a recording goes to
// (RecordingAlerts, 11 11): without names, since a message to the administrator names no channel of
// a recording.
type RecordingAlertNotifier interface {
	LiveRecordingOutage(ctx context.Context, channelID int64, since time.Time)
}

// Bounds of the reports under way: at most alertSlots at once (more are dropped with a log line;
// at most one per source or channel and hour reaches the administrator anyway), each at most
// alertTimeout.
const (
	alertSlots   = 8
	alertTimeout = 30 * time.Second
)

var (
	_ Alerts          = (*NotifyAlerts)(nil)
	_ RecordingAlerts = (*NotifyAlerts)(nil)
)

// NotifyAlerts implements Alerts over an AlertNotifier. The zero value is not usable; NewNotifyAlerts.
type NotifyAlerts struct {
	db    *store.DB
	n     AlertNotifier
	log   *slog.Logger
	slots chan struct{}
	wg    sync.WaitGroup
}

// NewNotifyAlerts returns the reports over n; db gives the names (nil: none, the reports name no
// channel and are dropped).
func NewNotifyAlerts(db *store.DB, n AlertNotifier, log *slog.Logger) *NotifyAlerts {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &NotifyAlerts{db: db, n: n, log: log, slots: make(chan struct{}, alertSlots)}
}

// Outage implements Alerts.
func (a *NotifyAlerts) Outage(ctx context.Context, channelID, sourceID int64, since time.Time) bool {
	return a.run(ctx, func(ctx context.Context) {
		channel, source, ok := a.names(ctx, channelID, sourceID)
		if ok {
			a.n.LiveOutage(ctx, channelID, channel, sourceID, source, since)
		}
	})
}

// RecordingOutage implements RecordingAlerts over a RecordingAlertNotifier; a notifier without it
// gets the report as an outage of the channel (Outage).
func (a *NotifyAlerts) RecordingOutage(ctx context.Context, channelID, sourceID int64, since time.Time) bool {
	rn, ok := a.n.(RecordingAlertNotifier)
	if !ok {
		return a.Outage(ctx, channelID, sourceID, since)
	}
	return a.run(ctx, func(ctx context.Context) { rn.LiveRecordingOutage(ctx, channelID, since) })
}

// Deferred implements Alerts: the reports of one tick in one goroutine, one after the other, so a
// burst of deferrals takes one place under way, not one each (review of stage 3, S3).
func (a *NotifyAlerts) Deferred(ctx context.Context, reports []DeferredReport) bool {
	reports = slices.Clone(reports)
	return a.run(ctx, func(ctx context.Context) {
		for _, r := range reports {
			channel, _, ok := a.names(ctx, r.ChannelID, 0)
			if ok {
				a.n.LiveDeferred(ctx, r.ChannelID, channel, r.Cause, r.Since)
			}
		}
	})
}

// DeferredAtStart implements Alerts.
func (a *NotifyAlerts) DeferredAtStart(ctx context.Context, n int) {
	a.run(ctx, func(ctx context.Context) { a.n.LiveDeferredAtStart(ctx, n) })
}

// Wait waits until the reports under way are handed on (tests, the shutdown).
func (a *NotifyAlerts) Wait() { a.wg.Wait() }

// run hands fn to a goroutine of its own, detached from the cancel of ctx; false when too many are
// under way (the report is not taken).
func (a *NotifyAlerts) run(ctx context.Context, fn func(context.Context)) bool {
	select {
	case a.slots <- struct{}{}:
	default:
		a.log.WarnContext(ctx, "live alert dropped: too many under way")
		return false
	}
	a.wg.Add(1)
	ctx = context.WithoutCancel(ctx)
	go func() {
		defer a.wg.Done()
		defer func() { <-a.slots }()
		ctx, cancel := context.WithTimeout(ctx, alertTimeout)
		defer cancel()
		fn(ctx)
	}()
	return true
}

// names returns the name of the channel and of the source (sourceID 0: none); ok is false when the
// channel is gone or cannot be read.
func (a *NotifyAlerts) names(ctx context.Context, channelID, sourceID int64) (channel, source string, ok bool) {
	if a.db == nil {
		return "", "", false
	}
	row, err := liveq.New(a.db.Read).GetLiveAlertNames(ctx, liveq.GetLiveAlertNamesParams{ChannelID: channelID, SourceID: sourceID})
	if err != nil {
		a.log.WarnContext(ctx, "live alert names", "channel_id", channelID, "source_id", sourceID, "err", err)
		return "", "", false
	}
	return row.ChannelName, row.SourceName, row.ChannelName != ""
}
