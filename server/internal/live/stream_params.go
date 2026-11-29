package live

import (
	"context"
	"database/sql"
	"encoding/json"
	"regexp"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// What a running stream writes back to its source entry (04 T-22): the state only when it
// changes (ok after a run, failing with the stable code of a break) and the measured parameters
// once per entry and stream, after paramsAfter of running. The writes go through the writer of
// the diagnosis log, never under Service.mu and never on the receive path; without room they are
// dropped (the next run writes them again). The stored bitrate and the longest GOP feed the ring
// reservation (the peak bitrate) and deadline 2 of the next start (Entry.BitrateKbps, Entry.GOP).

// paramsAfter is how long a run must last before its parameters count: the ring then holds
// several GOPs and an average bitrate.
const paramsAfter = 10 * time.Second

// entryCode matches the codes live_channel_streams.last_error accepts.
var entryCode = regexp.MustCompile(`^[a-z0-9_]+$`)

// storedParamsJSON is what a run writes into live_channel_streams.params: the keys of
// storedParams and the technique of LA-06 (model.LiveStreamParams in the names of the contract).
type storedParamsJSON struct {
	MaxGOPSeconds float64           `json:"maxGopSeconds,omitempty"`
	BitrateKbps   int               `json:"bitrateKbps,omitempty"`
	VideoCodec    string            `json:"videoCodec,omitempty"`
	Width         int               `json:"width,omitempty"`
	Height        int               `json:"height,omitempty"`
	Interlaced    bool              `json:"interlaced,omitempty"`
	Audio         []storedAudioJSON `json:"audio,omitempty"`
}

type storedAudioJSON struct {
	Codec    string `json:"codec"`
	Language string `json:"language,omitempty"`
}

// noteEntryLocked writes the state of the entry of st (under Service.mu): ok without a code,
// failing with one.
func (s *Service) noteEntryLocked(st *stream, code string) {
	id := st.cur.StreamID
	if id == 0 {
		return
	}
	state, last := "ok", sql.NullString{}
	if code != "" {
		if !entryCode.MatchString(code) {
			return
		}
		state, last = "failing", sql.NullString{String: code, Valid: true}
	}
	now := s.now().UnixMilli()
	s.ev.enqueue(func(ctx context.Context, q *liveq.Queries) error {
		_, err := q.SetLiveChannelStreamHealth(ctx, liveq.SetLiveChannelStreamHealthParams{State: state, Now: now, LastError: last, ID: id})
		return err
	})
}

// noteParams writes the measured parameters of the entry of st once per entry, after
// paramsAfter of running (called by the watch tick, without Service.mu).
func (s *Service) noteParams(st *stream, stats hub.Stats, runningSince time.Time, now time.Time) {
	if runningSince.IsZero() || now.Sub(runningSince) < paramsAfter || !stats.HaveProgram {
		return
	}
	s.mu.Lock()
	id := st.cur.StreamID
	if id == 0 || st.paramsOf == id {
		s.mu.Unlock()
		return
	}
	st.paramsOf = id
	s.mu.Unlock()
	p := paramsOf(stats)
	// The ring of the next start is reserved for this bitrate (Entry.BitrateKbps): the peak, not the
	// mean, or a stream with peaks over its mean would need a new reservation at every start.
	bitrate := p.BitrateKbps
	if stats.PeakBitrate > 0 {
		bitrate = int(stats.PeakBitrate / 1000)
	}
	out := storedParamsJSON{MaxGOPSeconds: stats.MaxGOP.Seconds(), BitrateKbps: bitrate, VideoCodec: p.VideoCodec,
		Width: p.Width, Height: p.Height, Interlaced: p.Interlaced}
	for _, a := range p.Audio {
		out.Audio = append(out.Audio, storedAudioJSON{Codec: a.Codec, Language: a.Language})
	}
	b, err := json.Marshal(out)
	if err != nil {
		return
	}
	at := sql.NullInt64{Int64: now.UnixMilli(), Valid: true}
	s.ev.enqueue(func(ctx context.Context, q *liveq.Queries) error {
		_, err := q.MergeLiveChannelStreamParams(ctx, liveq.MergeLiveChannelStreamParamsParams{Params: string(b), Now: at, ID: id})
		return err
	})
}
