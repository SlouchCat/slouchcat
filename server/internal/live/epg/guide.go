// Package epg is the programme guide of live TV (concept 28 stage 2, 09-epg.md, ADR 0049): the
// guide service of the viewers in guide.go, programme.go, search.go, images.go and home.go, beside
// the import of the EPG sources into epg.db.
package epg

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/ratelimit"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/epgq"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The programme guide of the viewers (contract 1.49.0, 09 8): getLiveGuide, the programme of a
// channel per day, the details of a programme, the search and the programme images
// (api.LiveProgrammeService), and the programme parts of the channel list and the start page for
// package live (FillNowNext, HomeRows). Every operation checks first the right «Live-TV» and the
// visibility of the channels through Channels (the viewer service of package live, the view
// live_visible_channels): a channel the profile does not see does not exist here, a programme on
// it neither (404, never 403). The channels, their guideMapping and the guideSettings come from
// slouchcat.db, the programmes from epg.db; Go joins both (09 8, E-28-24 (a)). Nothing here looks
// at an age (LTV-015): programmes pass no age check, and this package imports none.

// Channels is the part of the viewer service of package live the guide needs (live.Viewer): the
// right check and the visible channels of a profile, each with HasEPG. A channel the profile
// does not see, and every channel without the right, is model.ErrNotFound.
type Channels interface {
	// CheckRight is the right check of live TV (live.Rights.Check).
	CheckRight(session model.Session) error
	// Channel returns one visible channel.
	Channel(ctx context.Context, session model.Session, channelID int64) (model.LiveChannel, error)
	// GuideChannels returns every visible channel of the filter in the order of listLiveChannels.
	GuideChannels(ctx context.Context, session model.Session, favorites bool, groups []int64) ([]model.LiveChannel, error)
}

// EPGFile returns the open epg.db, or model.ErrLiveEPGRebuilding while it is rebuilt after a
// change of its version (09 3.6). Package live/epg owns the file (db.go).
type EPGFile func() (*store.EPGDB, error)

// GuideOptions configure NewGuide.
type GuideOptions struct {
	DB       *store.DB // slouchcat.db: mappings, sources, guideSettings, reminders
	EPG      EPGFile
	Channels Channels
	// Fetch loads the programme images; the zero catalog.Scope reaches public addresses only
	// (SM-13, A-3). nil: no image is fetched.
	Fetch catalog.Fetcher
	// CacheDir is the cache directory of the server; the images live in <CacheDir>/images/live/epg.
	CacheDir string
	Log      *slog.Logger
}

// Guide is the programme guide of the viewers. The zero value is not usable; NewGuide.
type Guide struct {
	read     *liveq.Queries
	epg      EPGFile
	channels Channels
	images   *imageStore
	log      *slog.Logger
	now      func() time.Time

	searchMu sync.Mutex
	search   map[int64]*ratelimit.Limiter // per profile, like listLiveChannels with q (08 8)
}

// Limits of the guide.
const (
	guideDay = 24 * time.Hour
	// guideMaxProgramme is the longest programme the import keeps (09 4): the lower bound of every
	// window query.
	guideMaxProgramme = guideDay
	// guideMaxWindow is the longest window of getLiveGuide (contract).
	guideMaxWindow = 6 * time.Hour
	// guideMaxDayEntries caps the entries of a day (contract LiveDayProgramme).
	guideMaxDayEntries = 1000
	// guideIDChunk bounds the ids of one query (SQLite allows 32766 parameters).
	guideIDChunk = 5000
)

// NewGuide returns the guide service.
func NewGuide(o GuideOptions) *Guide {
	log := o.Log
	if log == nil {
		log = slog.Default()
	}
	g := &Guide{read: liveq.New(o.DB.Read), epg: o.EPG, channels: o.Channels, log: log, now: time.Now,
		search: map[int64]*ratelimit.Limiter{}}
	g.images = newImageStore(o.Fetch, o.CacheDir, log, func() time.Time { return g.now() })
	return g
}

// Close ends the fetches of programme images in the background and waits for them; call it
// before epg.db closes.
func (g *Guide) Close() { g.images.close() }

// WithClock replaces the clock (tests) and returns the receiver.
func (g *Guide) WithClock(now func() time.Time) *Guide {
	g.now = now
	return g
}

// guideSettings are the guide guideSettings of live_config (09 2.6, 2.7, 9).
type guideSettings struct {
	days     time.Duration // the preview
	lookback time.Duration
	images   bool
}

func (g *Guide) guideSettings(ctx context.Context) (guideSettings, error) {
	c, err := g.read.GetLiveConfig(ctx)
	if err != nil {
		return guideSettings{}, fmt.Errorf("live guide guideSettings: %w", err)
	}
	return guideSettings{days: time.Duration(c.EpgDays) * guideDay, lookback: time.Duration(c.EpgLookbackHours) * time.Hour,
		images: c.EpgImages == 1}, nil
}

// guideMapping is the programme data of one visible channel: its EPG channel in epg.db and the shift
// of the guideMapping (tvg-shift or the administrator's, 09 2.4, Z-11), which the guide adds to every
// time of the source.
type guideMapping struct {
	channelID int64
	sourceID  int64
	xmltvID   string
	shift     int64 // milliseconds
	epgID     int64 // epg_channels.id; 0: the EPG channel is not (yet) in epg.db
	asOf      time.Time
	stale     bool
}

// guideMapped is the result of mappings: the mappings by channel and the queries of epg.db.
type guideMapped struct {
	byChannel map[int64]*guideMapping
	// byEPG lists the channels of each EPG channel and shift, by channel id.
	byEPG map[[2]int64][]int64
	q     *epgq.Queries
}

// guideMappingRow is a row of GuideListChannelEPG (and GuideGetChannelEPG, the same columns).
type guideMappingRow = liveq.GuideListChannelEPGRow

// newGuideMapping maps a row; stale is «Programmdaten vom …»: the last successful import is older than
// twice the interval of the source (09 3.6, contract epgStale). A file has no interval.
func newGuideMapping(r guideMappingRow, now time.Time) *guideMapping {
	m := &guideMapping{channelID: r.ChannelID, sourceID: r.SourceID.Int64, xmltvID: r.XmltvID.String, shift: r.ShiftMinutes * 60_000}
	if r.LastSuccessAt.Valid {
		m.asOf = time.UnixMilli(r.LastSuccessAt.Int64)
		if r.EveryMinutes.Valid {
			m.stale = now.Sub(m.asOf) > 2*time.Duration(r.EveryMinutes.Int64)*time.Minute
		}
	}
	return m
}

// mappings returns the mappings of the channels of ids (nil: of every visible channel) that have
// one, with their rows in epg.db. epg.db is opened only when one of them has a guideMapping;
// model.ErrLiveEPGRebuilding then passes through.
func (g *Guide) mappings(ctx context.Context, ids []int64) (guideMapped, error) {
	rows, err := g.read.GuideListChannelEPG(ctx)
	if err != nil {
		return guideMapped{}, fmt.Errorf("list live channel mappings: %w", err)
	}
	var want map[int64]bool
	if ids != nil {
		want = make(map[int64]bool, len(ids))
		for _, id := range ids {
			want[id] = true
		}
	}
	now := g.now()
	out := guideMapped{byChannel: map[int64]*guideMapping{}}
	for _, r := range rows {
		if want == nil || want[r.ChannelID] {
			out.byChannel[r.ChannelID] = newGuideMapping(r, now)
		}
	}
	return out, g.resolve(ctx, &out)
}

// guideMappingOf returns the guideMapping of one visible channel; ok is false without one.
func (g *Guide) guideMappingOf(ctx context.Context, channelID int64) (guideMapped, *guideMapping, error) {
	r, err := g.read.GuideGetChannelEPG(ctx, channelID)
	if errors.Is(err, sql.ErrNoRows) {
		return guideMapped{byChannel: map[int64]*guideMapping{}}, nil, nil
	}
	if err != nil {
		return guideMapped{}, nil, fmt.Errorf("get live channel guideMapping: %w", err)
	}
	m := newGuideMapping(guideMappingRow(r), g.now())
	out := guideMapped{byChannel: map[int64]*guideMapping{channelID: m}}
	if err := g.resolve(ctx, &out); err != nil {
		return guideMapped{}, nil, err
	}
	return out, m, nil
}

// resolve opens epg.db and finds the EPG channel of every guideMapping (the small map of 09 8.1).
func (g *Guide) resolve(ctx context.Context, m *guideMapped) error {
	if len(m.byChannel) == 0 {
		return nil
	}
	db, err := g.epg()
	if err != nil {
		if errors.Is(err, model.ErrLiveEPGRebuilding) {
			return err
		}
		return fmt.Errorf("open epg.db: %w", err)
	}
	m.q = epgq.New(db.Read)
	sources := map[int64]*guideMapping{}
	for _, mp := range m.byChannel {
		sources[mp.sourceID] = mp
	}
	keys, err := m.q.GuideChannelKeys(ctx, guideSortedKeys(sources))
	if err != nil {
		return fmt.Errorf("list epg channels: %w", err)
	}
	type key struct {
		source int64
		xmltv  string
	}
	byKey := make(map[key]int64, len(keys))
	for _, k := range keys {
		byKey[key{k.SourceID, k.XmltvID}] = k.ID
	}
	m.byEPG = map[[2]int64][]int64{}
	for _, id := range guideSortedKeys(m.byChannel) {
		mp := m.byChannel[id]
		if mp.epgID = byKey[key{mp.sourceID, mp.xmltvID}]; mp.epgID != 0 {
			m.byEPG[[2]int64{mp.epgID, mp.shift}] = append(m.byEPG[[2]int64{mp.epgID, mp.shift}], id)
		}
	}
	return nil
}

// groups returns the EPG channels of the mappings by shift: one query per shift (in practice one,
// shift 0), since the window moves with the shift.
func (m guideMapped) groups(channelIDs []int64) map[int64][]int64 {
	seen := map[[2]int64]bool{}
	out := map[int64][]int64{}
	for _, id := range channelIDs {
		mp := m.byChannel[id]
		if mp == nil || mp.epgID == 0 || seen[[2]int64{mp.epgID, mp.shift}] {
			continue
		}
		seen[[2]int64{mp.epgID, mp.shift}] = true
		out[mp.shift] = append(out[mp.shift], mp.epgID)
	}
	return out
}

// channelsOf returns the channels of the mappings that show the EPG channel epgID with shift.
func (m guideMapped) channelsOf(epgID, shift int64) []int64 {
	return m.byEPG[[2]int64{epgID, shift}]
}

// eachGroup runs fn for every shift group of channelIDs in chunks of at most guideIDChunk EPG channels.
func (m guideMapped) eachGroup(channelIDs []int64, fn func(shift int64, epgIDs []int64) error) error {
	for shift, ids := range m.groups(channelIDs) {
		for chunk := range slices.Chunk(ids, guideIDChunk) {
			if err := fn(shift, chunk); err != nil {
				return err
			}
		}
	}
	return nil
}

// guideRow is one programme of the list queries of epg.db (guide.sql, search.sql), which all
// select the same columns.
type guideRow epgq.GuideProgrammesRow

// Names of the flags (contract LiveProgrammeFlag) by the bits of epg_programmes.flags (package
// xmltv, never renumbered).
var guideFlagNames = []struct {
	bit  int64
	name string
}{
	{1 << 0, "end_derived"}, {1 << 1, "end_unknown"}, {1 << 2, "time_derived"}, {1 << 3, "time_ambiguous"},
	{1 << 4, "shifted"}, {1 << 5, "overlap"},
}

// brief maps a programme of channelID with the shift of its guideMapping: the times as the channel
// shows them, the ref of these times, and nothing the source does not deliver (09 4, R-0).
func guideBrief(r guideRow, channelID, shift int64) model.LiveProgrammeBrief {
	start := r.StartUtc + shift
	p := model.LiveProgrammeBrief{Ref: guideRef(channelID, start, r.TitleNorm), Title: r.Title, Subtitle: r.Subtitle.String,
		Start: time.UnixMilli(start), Flags: []string{}}
	if r.StopUtc.Valid {
		p.Stop = time.UnixMilli(r.StopUtc.Int64 + shift)
	}
	flags := r.Flags
	if shift != 0 {
		flags |= 1 << 4
	}
	for _, f := range guideFlagNames {
		if flags&f.bit != 0 {
			p.Flags = append(p.Flags, f.name)
		}
	}
	if r.IsNew == 1 {
		p.Flags = append(p.Flags, "new")
	}
	return p
}

// programmeRef is the LiveProgrammeRef: channel, start in milliseconds and 8 hex digits of the
// SHA-256 of the normalised title (09 6.2, OT-28-31, Z-12).
func guideRef(channelID, startMs int64, titleNorm string) string {
	return strconv.FormatInt(channelID, 10) + "-" + strconv.FormatInt(startMs, 10) + "-" + guideTitleHash(titleNorm)
}

func guideTitleHash(titleNorm string) string {
	sum := sha256.Sum256([]byte(titleNorm))
	return hex.EncodeToString(sum[:4])
}

// ParseProgrammeRef splits a LiveProgrammeRef; ok is false for any other form (the caller answers
// 404 then). Package live/reminder resolves the programme of a reminder through Programme.
func ParseProgrammeRef(ref string) (channelID, startMs int64, hash string, ok bool) {
	parts := strings.Split(ref, "-")
	if len(parts) != 3 || len(parts[2]) != 8 || strings.Trim(parts[2], "0123456789abcdef") != "" {
		return 0, 0, "", false
	}
	channelID, err1 := strconv.ParseInt(parts[0], 10, 64)
	startMs, err2 := strconv.ParseInt(parts[1], 10, 64)
	if err1 != nil || err2 != nil || channelID <= 0 || startMs < 0 || !guideDigits(parts[0]) || !guideDigits(parts[1]) {
		return 0, 0, "", false
	}
	return channelID, startMs, parts[2], true
}

func guideDigits(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }

// Guide answers one page of the visible channels of the filter with their programmes between
// q.From and q.To (09 8.1): a channel without programme data has an empty list and stays
// watchable.
func (g *Guide) Guide(ctx context.Context, session model.Session, q model.LiveGuideQuery) (model.LiveGuide, error) {
	chans, err := g.channels.GuideChannels(ctx, session, q.Favorites, q.Groups)
	if err != nil {
		return model.LiveGuide{}, err
	}
	set, err := g.guideSettings(ctx)
	if err != nil {
		return model.LiveGuide{}, err
	}
	now := g.now()
	var verr *model.ValidationError
	if !q.To.After(q.From) || q.To.Sub(q.From) > guideMaxWindow {
		verr = verr.Add("to", "invalid_value")
	}
	if q.From.Before(now.Add(-set.lookback)) || q.From.After(now.Add(set.days)) {
		verr = verr.Add("from", "invalid_value")
	}
	if q.Offset < 0 || q.Limit <= 0 {
		verr = verr.Add("limit", "invalid_value")
	}
	if verr != nil {
		return model.LiveGuide{}, verr
	}
	page := chans[min(q.Offset, len(chans)):min(q.Offset+q.Limit, len(chans))]
	out := model.LiveGuide{From: q.From, To: q.To, Rows: make([]model.LiveGuideRow, 0, len(page)), Total: len(chans), Offset: q.Offset}
	ids := guideChannelIDs(page)
	m, err := g.mappings(ctx, ids)
	if err != nil {
		return model.LiveGuide{}, err
	}
	progs := map[int64][]model.LiveProgrammeBrief{}
	err = m.eachGroup(ids, func(shift int64, epgIDs []int64) error {
		rows, err := m.q.GuideProgrammes(ctx, epgq.GuideProgrammesParams{ChannelIds: epgIDs,
			FromUtc: q.From.UnixMilli() - shift, ToUtc: q.To.UnixMilli() - shift})
		if err != nil {
			return fmt.Errorf("list guide programmes: %w", err)
		}
		for _, r := range rows {
			for _, ch := range m.channelsOf(r.EpgChannelID, shift) {
				progs[ch] = append(progs[ch], guideBrief(guideRow(r), ch, shift))
			}
		}
		return nil
	})
	if err != nil {
		return model.LiveGuide{}, err
	}
	for _, c := range page {
		row := model.LiveGuideRow{Channel: c, Programmes: progs[c.ID]}
		if row.Programmes == nil {
			row.Programmes = []model.LiveProgrammeBrief{}
		}
		if mp := m.byChannel[c.ID]; mp != nil {
			row.EPGAsOf, row.EPGStale = mp.asOf, mp.stale
		}
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

// ChannelProgrammes answers the programme of a channel on day (YYYY-MM-DD) in the zone tz: the
// day is cut in that zone (23 or 25 hours on the days of a clock change), the programmes come in
// their order and every gap between two of them is an entry of its own (09 4: never filled).
func (g *Guide) ChannelProgrammes(ctx context.Context, session model.Session, channelID int64, dayText, tz string) (model.LiveDayProgramme, error) {
	c, err := g.channels.Channel(ctx, session, channelID)
	if err != nil {
		return model.LiveDayProgramme{}, err
	}
	loc, err := guideZone(tz)
	if err != nil {
		return model.LiveDayProgramme{}, (&model.ValidationError{}).Add("tz", "invalid_value")
	}
	d, err := time.ParseInLocation(time.DateOnly, dayText, loc)
	if err != nil {
		return model.LiveDayProgramme{}, (&model.ValidationError{}).Add("day", "invalid_value")
	}
	set, err := g.guideSettings(ctx)
	if err != nil {
		return model.LiveDayProgramme{}, err
	}
	from, to := d, time.Date(d.Year(), d.Month(), d.Day()+1, 0, 0, 0, 0, loc)
	now := g.now()
	if !to.After(now.Add(-set.lookback)) || !from.Before(now.Add(set.days)) {
		return model.LiveDayProgramme{}, (&model.ValidationError{}).Add("day", "invalid_value")
	}
	out := model.LiveDayProgramme{Channel: c, Day: dayText, TZ: tz, Entries: []model.LiveDayEntry{}}
	m, mp, err := g.guideMappingOf(ctx, channelID)
	if err != nil {
		return model.LiveDayProgramme{}, err
	}
	if mp == nil || mp.epgID == 0 {
		return out, nil
	}
	out.HasEPG, out.EPGAsOf, out.EPGStale = true, mp.asOf, mp.stale
	rows, err := m.q.GuideProgrammes(ctx, epgq.GuideProgrammesParams{ChannelIds: []int64{mp.epgID},
		FromUtc: from.UnixMilli() - mp.shift, ToUtc: to.UnixMilli() - mp.shift})
	if err != nil {
		return model.LiveDayProgramme{}, fmt.Errorf("list day programmes: %w", err)
	}
	var prev *model.LiveProgrammeBrief
	for _, r := range rows {
		p := guideBrief(guideRow(r), channelID, mp.shift)
		if prev != nil && !prev.Stop.IsZero() && prev.Stop.Before(p.Start) {
			out.Entries = append(out.Entries, model.LiveDayEntry{GapFrom: prev.Stop, GapTo: p.Start})
		}
		out.Entries = append(out.Entries, model.LiveDayEntry{Programme: &p})
		if prev == nil || prev.Stop.IsZero() || p.Stop.IsZero() || p.Stop.After(prev.Stop) {
			prev = &p // an overlapped programme ending earlier opens no gap
		}
	}
	out.Entries = out.Entries[:min(len(out.Entries), guideMaxDayEntries)]
	return out, nil
}

// loadZone loads an IANA zone; "" and "Local" are refused (the device names its zone).
func guideZone(tz string) (*time.Location, error) {
	if tz == "" || tz == "Local" {
		return nil, errors.New("live guide: no time zone")
	}
	return time.LoadLocation(tz)
}

func guideChannelIDs(list []model.LiveChannel) []int64 {
	out := make([]int64, 0, len(list))
	for _, c := range list {
		out = append(out, c.ID)
	}
	return out
}

func guideSortedKeys[V any](m map[int64]V) []int64 {
	out := make([]int64, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
