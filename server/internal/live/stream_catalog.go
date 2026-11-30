package live

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// CatalogResolver is the Resolver over the catalogue (package live/catalog): channels and their
// present source entries from the database, the values decrypted by the catalogue only for one
// connection attempt.
type CatalogResolver struct {
	cat  *catalog.Service
	read *liveq.Queries
}

// NewCatalogResolver returns the Resolver of the catalogue on db.
func NewCatalogResolver(cat *catalog.Service, db *store.DB) *CatalogResolver {
	return &CatalogResolver{cat: cat, read: liveq.New(db.Read)}
}

// Channel implements Resolver.
func (r *CatalogResolver) Channel(ctx context.Context, channelID int64) (Channel, error) {
	row, err := r.read.GetLiveChannelForStream(ctx, channelID)
	if errors.Is(err, sql.ErrNoRows) {
		return Channel{}, model.ErrNotFound
	}
	if err != nil {
		return Channel{}, fmt.Errorf("get live channel: %w", err)
	}
	ch := Channel{ID: row.ID, Name: row.Name, Number: int(row.Number), Visible: row.Visible == 1}
	st, err := r.read.GetLiveChannelStrategy(ctx, channelID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Channel{}, fmt.Errorf("get live channel strategy: %w", err)
	}
	if Strategy(st.Strategy) != StrategyOnDemand {
		ch.Strategy, ch.ScheduleID = Strategy(st.Strategy), st.ScheduleID
	}
	return ch, nil
}

// Config implements Resolver.
func (r *CatalogResolver) Config(ctx context.Context) (model.LiveConfig, error) {
	return r.cat.Config(ctx)
}

// storedParams is the part of live_channel_streams.params the stream management reads; unknown or
// missing fields are zero.
type storedParams struct {
	SegmentSeconds float64 `json:"segmentSeconds"`
	MaxGOPSeconds  float64 `json:"maxGopSeconds"`
	BitrateKbps    int     `json:"bitrateKbps"`
}

// Entries implements Resolver.
func (r *CatalogResolver) Entries(ctx context.Context, channelID int64) ([]Entry, error) {
	ts, err := r.cat.Targets(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if len(ts) == 0 {
		return []Entry{}, nil
	}
	ch, err := r.read.GetLiveChannelForStream(ctx, channelID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("get live channel: %w", err)
	}
	extra, err := r.read.ListLiveChannelStreamParams(ctx, channelID)
	if err != nil {
		return nil, fmt.Errorf("list live stream params: %w", err)
	}
	params := map[int64]storedParams{}
	names := map[int64]string{}
	for _, x := range extra {
		names[x.ID] = x.SourceName
		var p storedParams
		if x.Params.Valid && json.Unmarshal([]byte(x.Params.String), &p) == nil {
			params[x.ID] = p
		}
	}
	access, err := r.read.ListLiveSourceAccess(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live source access: %w", err)
	}
	retry := map[int64]time.Time{}
	for _, a := range access {
		if a.AccessState == "check" && a.AccessRetryAt.Valid {
			retry[a.ID] = time.UnixMilli(a.AccessRetryAt.Int64)
		}
	}
	switched, err := r.read.ListLivePreloadSources(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live preload sources: %w", err)
	}
	out := make([]Entry, 0, len(ts))
	for _, t := range ts {
		p := params[t.StreamID]
		e := Entry{StreamID: t.StreamID, SourceID: t.SourceID, Rank: t.Rank, SourceName: names[t.StreamID], Site: t.Site,
			RulesRev: t.RulesRev, AccessRetryAt: retry[t.SourceID], Rules: t.Rules, PreloadEnabled: slices.Contains(switched, t.SourceID),
			GOP: seconds(p.MaxGOPSeconds), Segment: seconds(p.SegmentSeconds), BitrateKbps: p.BitrateKbps}
		if e.BitrateKbps == 0 {
			e.BitrateKbps = int(ch.BitrateKbps)
		}
		switch {
		case !t.Enabled:
			e.Skip = "source_disabled"
		case t.AccessMissing:
			e.Skip = "access_missing"
		case t.State == "local_not_allowed" || t.State == "drm" || t.State == "unsupported" || t.State == "encrypted":
			e.Skip = t.State
		}
		if e.Skip == "" {
			tg, ok := targetOf(t)
			if !ok {
				e.Skip = "invalid_target"
			}
			// The flood limit of a UDP source is twice the peak bitrate measured before (0: the
			// receiver measures it itself).
			tg.Bitrate = int64(e.BitrateKbps) * 1000
			e.Target = tg
		}
		out = append(out, e)
	}
	return out, nil
}

// targetOf builds the receiver target of a catalogue entry: the credentials and headers of the
// source go only to its fixed origins (T-28); the User-Agent and Referer of the list entry stand in
// when the source names none. A udp or rtp entry is received on the listening interface of its
// source and carries nothing else; without an interface it is not usable.
func targetOf(t catalog.Target) (ingest.Target, bool) {
	u, err := url.Parse(t.URL.Reveal())
	if t.UDP != nil || t.Scheme == "udp" || t.Scheme == "rtp" {
		if t.UDP == nil || err != nil || t.ListenInterface == "" {
			return ingest.Target{}, false
		}
		return ingest.Target{URL: u, Interface: t.ListenInterface}, true
	}
	if err != nil || u.Host == "" {
		return ingest.Target{}, false
	}
	tg := ingest.Target{URL: u, Origins: t.Origins, Username: t.Credentials.Username, Password: t.Credentials.Password,
		UserAgent: t.Credentials.UserAgent}
	tg.Secure = t.Secure
	if tg.UserAgent == "" {
		tg.UserAgent = t.ListUA
	}
	if len(t.Credentials.Header) > 0 || t.ListReferer != "" {
		tg.Header = http.Header{}
		for k, v := range t.Credentials.Header {
			tg.Header[k] = append([]string(nil), v...)
		}
		if t.ListReferer != "" && tg.Header.Get("Referer") == "" {
			tg.Header.Set("Referer", t.ListReferer)
		}
	}
	return tg, true
}

func seconds(v float64) time.Duration { return time.Duration(v * float64(time.Second)) }

// Watch subscribes the stream management to the changes of the catalogue (T-29) and gives the
// catalogue the numbers of running viewers (catalog.Running is Service).
func (s *Service) Watch(cat *catalog.Service) {
	cat.OnSourceChange(func(c catalog.SourceChange) { s.SourceChanged(c.SourceID, c.RulesRev, c.Removed) })
	cat.OnChannelChange(func(c catalog.ChannelChange) { s.ChannelChanged(c.ChannelID, c.Enabled && !c.Deleted) })
	cat.OnReceiverEnd(s.ReceiverEnded)
}

// ReceiverEnded is told by the catalogue after a merge or a split (stage 1b, interpretation B-9):
// a channel never keeps a receiver on a source entry that belongs to another channel now (T-2).
// The receiver of a channel merged into another one ends at once with every hold on it («Sender
// nicht verfügbar»); after a split the receiver of the old channel ends only while it runs on the
// split entry and connects again at once with its next entry, its holds stay.
func (s *Service) ReceiverEnded(e catalog.ReceiverEnd) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.streams[e.ChannelID]
	if st == nil || st.ending {
		return
	}
	if e.StreamID == 0 {
		st.hidden = true
		s.event(st, "merged", "", nil)
		s.endLocked(st, &StreamError{Code: CodeUnavailable}, "merged")
		return
	}
	if st.cur.StreamID != e.StreamID {
		return
	}
	s.event(st, "split", "", nil)
	st.resetLadder = true
	if st.connCancel != nil {
		st.connCancel(errKick)
	}
	st.poke()
}

// StreamViewers counts the viewer holds on the receiver of the channel while it runs on the source
// entry streamID (catalog.StreamRunning: the confirmation of a split).
func (s *Service) StreamViewers(channelID, streamID int64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := s.streams[channelID]; st != nil && !st.ending && st.cur.StreamID == streamID {
		return st.viewersLocked()
	}
	return 0
}

var (
	_ catalog.Running       = (*Service)(nil)
	_ catalog.StreamRunning = (*Service)(nil)
)
