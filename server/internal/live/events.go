package live

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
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

// Diagnostics returns the diagnosis page (getLiveDiagnostics, LA-13 basic part): the channels
// disturbed now from memory, the sources with «Zugang prüfen» and what the server learned of them,
// and the outages and reconnects of 7 days from the log.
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
		d.Now = append(d.Now, model.LiveDisturbance{ChannelID: st.channelID, Name: st.ch.Name, Kind: "reconnecting",
			Since: st.stateSince, NextAttempt: st.nextTry})
	}
	runtimes := map[int64]*model.LiveSourceRuntime{}
	for id, src := range s.sources {
		if r := src.runtime(now); r != nil {
			runtimes[id] = r
		}
	}
	s.mu.Unlock()
	sort.Slice(d.Now, func(i, j int) bool { return d.Now[i].Since.Before(d.Now[j].Since) })
	if s.db == nil {
		return d, nil
	}
	r := liveq.New(s.db.Read)
	srcs, err := r.ListLiveSourceAccess(ctx)
	if err != nil {
		return d, err
	}
	for _, row := range srcs {
		sd := model.LiveSourceDiagnosis{SourceID: row.ID, Name: row.Name, AccessState: row.AccessState, Runtime: runtimes[row.ID]}
		if row.AccessRetryAt.Valid {
			sd.AccessRetryAt = time.UnixMilli(row.AccessRetryAt.Int64)
		}
		d.Sources = append(d.Sources, sd)
	}
	loc := now.Location()
	y, m, dd := now.In(loc).Date()
	firstDay := time.Date(y, m, dd, 0, 0, 0, 0, loc).AddDate(0, 0, -6)
	evs, err := r.ListLiveOutageEvents(ctx, firstDay.UnixMilli())
	if err != nil {
		return d, err
	}
	per := map[int64]*model.LiveChannelDiagnosis{}
	for _, e := range evs {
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
