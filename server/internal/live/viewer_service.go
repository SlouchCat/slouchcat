package live

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/ratelimit"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Viewer is the read side of live TV for the viewers (concept 28 stage 1a, 08 2.1 and 3.2; LS-01,
// LS-02, LS-03): the eleven operations of channels and favourites of api.LiveService (Home,
// ListChannels, ChannelFacets, Channel, Favorites, SetFavoriteOrder, AddFavorite, RemoveFavorite,
// Recent, ClearRecent, ChannelLogo) and MarkWatched for the live sessions. Every method checks
// first the right «Live-TV» (Rights.Check: 404 without it), then the visibility of the channel:
// channels come only from the view live_visible_channels (07 5.2), favourites and the channels
// watched last only of the session's profile. No answer carries an ItemRef, an address of a
// source or an age rating: there is no age check in live TV (LTV-015.04).
type Viewer struct {
	db     *sql.DB // writer, for transactions
	read   *liveq.Queries
	write  *liveq.Queries
	rights *Rights
	logos  LogoFiles
	// access knows the sources whose access is not there; nil: every access is there.
	access AccessSource
	// programmes adds the programme data of stage 2 (package live/epg); nil: none.
	programmes Programmes
	// homeCounts are the recording numbers of the start page (stage 5, dvr.Service.HomeCounts);
	// nil: absent.
	homeCounts func(ctx context.Context, session model.Session) (*model.LiveHomeCounts, error)
	log        *slog.Logger
	now        func() time.Time

	searchMu sync.Mutex
	search   map[int64]*ratelimit.Limiter // per profile (08 8: 5 per second, burst 10)
}

// Programmes is the programme guide as the channel list and the start page need it (stage 2,
// contract 1.49.0; epg.Guide). Both get channels the viewer service checked already; a failure
// leaves the programme fields out and never the channels: the channels play without programme
// data (AK-L-113).
type Programmes interface {
	// FillNowNext sets LiveChannel.Now and Next of the channels with programme data.
	FillNowNext(ctx context.Context, channels []model.LiveChannel) error
	// HomeRows returns EPGAvailable, Now, Soon and Genres of the start page for the visible
	// channels in their order.
	HomeRows(ctx context.Context, channels []model.LiveChannel) (model.LiveHome, error)
}

// LogoFiles finds the stored logo of a channel (catalog.Service.LogoFile): the PNG in width w for
// the content hash in live_channels.logo_hash.
type LogoFiles interface {
	LogoFile(channelID int64, hash string, w int) (string, error)
}

// AccessSource names the sources whose access is not there (catalog.Service): their entries do not
// count for the state of a channel (model.LiveHealthOf).
type AccessSource interface {
	SourcesWithoutAccess(ctx context.Context) ([]int64, error)
}

// Limits of the viewer operations.
const (
	// recentKeep is the length of «Zuletzt gesehen» (DR-15).
	recentKeep = 20
	// homeRow is the length of a row of the start page (08 3.2: at most 24).
	homeRow = 24
	// searchPerSecond and searchBurst throttle listLiveChannels with q per profile (08 8).
	searchPerSecond = 5
	searchBurst     = 10
	// defaultChannelPage is the page size without limit (contract listLiveChannels).
	defaultChannelPage = 100
)

// NewViewer returns the viewer service on db. rights is the one right check of the server (the
// same value the live sessions use); logos may be nil, then no logo is found.
func NewViewer(db *store.DB, rights *Rights, logos LogoFiles, log *slog.Logger) *Viewer {
	if log == nil {
		log = slog.Default()
	}
	access, _ := logos.(AccessSource)
	return &Viewer{db: db.Write, read: liveq.New(db.Read), write: liveq.New(db.Write), rights: rights, logos: logos,
		access: access, log: log, now: time.Now, search: map[int64]*ratelimit.Limiter{}}
}

// noAccess is the JSON array of the sources whose access is not there, as the queries take it.
func (v *Viewer) noAccess(ctx context.Context) (string, error) {
	if v.access == nil {
		return "[]", nil
	}
	ids, err := v.access.SourcesWithoutAccess(ctx)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(ids)
	return string(b), err
}

// oneChannel returns a visible channel without its categories, groups and favourite mark.
func (v *Viewer) oneChannel(ctx context.Context, channelID int64) (model.LiveChannel, error) {
	noAccess, err := v.noAccess(ctx)
	if err != nil {
		return model.LiveChannel{}, err
	}
	row, err := v.read.GetLiveVisibleChannel(ctx, liveq.GetLiveVisibleChannelParams{NoAccess: noAccess, ID: channelID})
	if err != nil {
		return model.LiveChannel{}, viewerNotFound(err, "get live channel")
	}
	return viewerChannel(liveq.ListLiveVisibleChannelsRow(row)), nil
}

// WithClock replaces the clock (tests) and returns the receiver.
func (v *Viewer) WithClock(now func() time.Time) *Viewer {
	v.now = now
	return v
}

// WithProgrammes adds the programme guide (stage 2) and returns the receiver.
func (v *Viewer) WithProgrammes(p Programmes) *Viewer {
	v.programmes = p
	return v
}

// WithHomeCounts adds the recording numbers of the start page (stage 5, contract 1.52.0
// LiveHome.counts; dvr.Service.HomeCounts) and returns the receiver.
func (v *Viewer) WithHomeCounts(fn func(ctx context.Context, session model.Session) (*model.LiveHomeCounts, error)) *Viewer {
	v.homeCounts = fn
	return v
}

// CheckRight is the right check of every viewer operation (Rights.Check), for the programme guide.
func (v *Viewer) CheckRight(session model.Session) error {
	return v.rights.Check(session)
}

// allowSearch takes one search of the profile from its bucket; *model.LiveTooFastError when it is
// empty.
func (v *Viewer) allowSearch(profileID int64) error {
	v.searchMu.Lock()
	l, ok := v.search[profileID]
	if !ok {
		l = ratelimit.New("live-search", searchPerSecond, searchBurst, ratelimit.WithClock(v.now))
		v.search[profileID] = l
	}
	v.searchMu.Unlock()
	if !l.Allow() {
		return &model.LiveTooFastError{RetryAfter: time.Second / searchPerSecond}
	}
	return nil
}

// Home returns the rows of the start page (LS-01): the channels watched last and the favourites,
// at most 24 each, and since stage 2 the programme rows «Läuft jetzt», «Demnächst» and «Nach Genre»
// over the visible channels, favourites first. Without programme data, or when they cannot be
// read, the programme rows are absent and the channel rows stay.
func (v *Viewer) Home(ctx context.Context, session model.Session) (model.LiveHome, error) {
	if err := v.rights.Check(session); err != nil {
		return model.LiveHome{}, err
	}
	recent, err := v.recent(ctx, session.Profile.ID)
	if err != nil {
		return model.LiveHome{}, err
	}
	favs, err := v.favorites(ctx, session.Profile.ID)
	if err != nil {
		return model.LiveHome{}, err
	}
	out := model.LiveHome{Recent: recent[:min(len(recent), homeRow)], Favorites: favs[:min(len(favs), homeRow)]}
	if v.homeCounts != nil {
		// The entries of the recordings (stage 5, LS-01); without the right «Aufnahmen» absent, a
		// failure leaves them out and never the page.
		c, err := v.homeCounts(ctx, session)
		if err != nil {
			v.log.Warn("live start page without recording numbers", "error", err)
		}
		out.Counts = c
	}
	if v.programmes == nil {
		return out, nil
	}
	es, err := v.entries(ctx, session.Profile.ID)
	if err != nil {
		return model.LiveHome{}, err
	}
	sortEntries(es, "")
	slices.SortStableFunc(es, func(a, b catalogEntry) int { return cmp.Compare(favOrder(a), favOrder(b)) })
	chans := make([]model.LiveChannel, 0, len(es))
	for _, e := range es {
		chans = append(chans, e.LiveChannel)
	}
	rows, err := v.programmes.HomeRows(ctx, chans)
	if err != nil {
		v.log.Warn("live start page without programme data", "error", err)
		return out, nil
	}
	out.EPGAvailable, out.Now, out.Soon, out.Genres = rows.EPGAvailable, rows.Now, rows.Soon, rows.Genres
	return out, nil
}

// favOrder sorts the favourites first, in their order.
func favOrder(e catalogEntry) int {
	if e.favPos < 0 {
		return math.MaxInt
	}
	return e.favPos
}

// VisibleChannelCount is the number of channels a profile sees: the count of the entry «Live-TV»
// of «Meine Medien» (discover.LiveChannels). Without the effective right «Live-TV» it is 0; the
// entry itself is not shown then.
func (v *Viewer) VisibleChannelCount(ctx context.Context, profile model.Profile) (int, error) {
	if !profile.LiveTV() {
		return 0, nil
	}
	n, err := v.read.CountLiveVisibleChannels(ctx)
	if err != nil {
		return 0, fmt.Errorf("count live channels: %w", err)
	}
	return int(n), nil
}

// Channel returns one visible channel.
func (v *Viewer) Channel(ctx context.Context, session model.Session, channelID int64) (model.LiveChannel, error) {
	if err := v.rights.Check(session); err != nil {
		return model.LiveChannel{}, err
	}
	c, err := v.oneChannel(ctx, channelID)
	if err != nil {
		return model.LiveChannel{}, err
	}
	cats, err := v.read.ListLiveVisibleChannelCategoriesOf(ctx, channelID)
	if err != nil {
		return model.LiveChannel{}, fmt.Errorf("live channel categories: %w", err)
	}
	favs, err := v.read.ListLiveFavoriteRows(ctx, session.Profile.ID)
	if err != nil {
		return model.LiveChannel{}, fmt.Errorf("live favourites: %w", err)
	}
	groups, err := v.read.ListLiveVisibleGroupIDsOf(ctx, channelID)
	if err != nil {
		return model.LiveChannel{}, fmt.Errorf("live channel groups: %w", err)
	}
	c.Categories, c.GroupIDs = cats, visibleGroupIDs(groups)
	switch _, err := v.read.GuideGetChannelEPG(ctx, channelID); {
	case err == nil:
		c.HasEPG = true
	case !errors.Is(err, sql.ErrNoRows):
		return model.LiveChannel{}, fmt.Errorf("live channel programme data: %w", err)
	}
	for _, f := range favs {
		c.Favorite = c.Favorite || f.ChannelID == channelID
	}
	return c, nil
}

// MarkWatched puts a channel first in «Zuletzt gesehen» of the profile and keeps the last 20
// (DR-15). The live sessions call it with the first delivered segment of a tune; previews and
// preloading do not count. A channel that is not visible is left alone.
func (v *Viewer) MarkWatched(ctx context.Context, profileID, channelID int64) error {
	if _, err := v.read.GetLiveVisibleChannelLogo(ctx, channelID); err != nil {
		return viewerNotFound(err, "get live channel")
	}
	tx, err := v.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("mark live channel watched: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := v.write.WithTx(tx)
	if err := q.UpsertLiveRecent(ctx, liveq.UpsertLiveRecentParams{ProfileID: profileID, ChannelID: channelID, Now: v.now().UnixMilli()}); err != nil {
		return fmt.Errorf("mark live channel watched: %w", err)
	}
	if err := q.TrimLiveRecent(ctx, liveq.TrimLiveRecentParams{ProfileID: profileID, Keep: recentKeep}); err != nil {
		return fmt.Errorf("trim live recent channels: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("mark live channel watched: commit: %w", err)
	}
	return nil
}

// Recent returns the visible channels the profile watched last, newest first (at most 20).
func (v *Viewer) Recent(ctx context.Context, session model.Session) ([]model.LiveChannel, error) {
	if err := v.rights.Check(session); err != nil {
		return nil, err
	}
	return v.recent(ctx, session.Profile.ID)
}

// ClearRecent empties «Zuletzt gesehen» of the profile (DR-15).
func (v *Viewer) ClearRecent(ctx context.Context, session model.Session) error {
	if err := v.rights.Check(session); err != nil {
		return err
	}
	if err := v.write.ClearLiveRecent(ctx, session.Profile.ID); err != nil {
		return fmt.Errorf("clear live recent channels: %w", err)
	}
	return nil
}

func (v *Viewer) recent(ctx context.Context, profileID int64) ([]model.LiveChannel, error) {
	rows, err := v.read.ListLiveRecentVisible(ctx, liveq.ListLiveRecentVisibleParams{ProfileID: profileID, Lim: recentKeep})
	if err != nil {
		return nil, fmt.Errorf("list live recent channels: %w", err)
	}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ChannelID)
	}
	return v.channelsByID(ctx, profileID, ids)
}

// channelsByID returns the visible channels of ids in the order of ids, with categories and the
// favourite mark of the profile.
func (v *Viewer) channelsByID(ctx context.Context, profileID int64, ids []int64) ([]model.LiveChannel, error) {
	out := make([]model.LiveChannel, 0, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	all, err := v.catalog(ctx, profileID)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]model.LiveChannel, len(all))
	for _, c := range all {
		byID[c.ID] = c
	}
	for _, id := range ids {
		if c, ok := byID[id]; ok {
			out = append(out, c)
		}
	}
	return out, nil
}

// viewerNotFound maps sql.ErrNoRows to model.ErrNotFound and wraps any other error.
func viewerNotFound(err error, what string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return model.ErrNotFound
	}
	return fmt.Errorf("%s: %w", what, err)
}
