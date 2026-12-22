// Package metadata enriches titles from the metadata providers (plan sections 3.1 and 3.4 step 4,
// design M3 section 3, B-3, B-6, AN-8, AN-15) and runs the image pipeline into <cache>/images
// (M1b: scaled WebP and JPEG through ffmpeg).
//
// Providers (provider.go): TMDB is the main source for movies and series (tmdb.go,
// tmdb_provider.go); TVDB v4 (tvdb.go) is optional with its own key and is asked for series only,
// when TMDB finds nothing or the administrator assigned a TVDB ID. Every request runs through the
// provider's ratelimit.Limiter (TMDB 20/s, TVDB 5/s).
//
// Jobs:
//
//   - metadata.match, payload {"itemId": "<ULID>"}, key match:<itemId> (enqueued by library, by
//     QueuePendingMetadata and by the series job). Movie: resolves the TMDB ID (tmdb_id, else
//     imdb_id through /find, else a title search with the parsed year ±1), fetches de-DE and
//     en-US with release dates and credits, writes item_texts for de and en, the item columns, the
//     image paths and the credits, maps the certification after AN-8 and enqueues image.fetch.
//     Series: resolves TMDB (tmdb_id, else tvdb_id or imdb_id through /find, else a title search
//     with year ±1), else TVDB; writes the series like a movie (rating from the content ratings,
//     rating_source "tmdb:DE" or "tvdb:DE"), then every season of the library with its episodes
//     (one transaction per season), and enqueues image.fetch for the series, seasons and episode
//     stills and metadata.match for episodes that still wait. Season: skipped
//     (season_via_series) unless the series job already matched it. Episode: needs a matched
//     series (else skipped/series_unmatched); an episode that is already matched makes no
//     provider call. Audiobook (concept 19 D6.3, book_match.go): once all its parts are probed, the
//     match against the sources of its folder when the payload asks (book, refetch) or the setting
//     auto_match allows it for a book not tried yet or in error; image.fetch follows in any case.
//     Other kinds: skipped (unsupported_kind). A write that finds other provider
//     ids or locked fields on the title (or its series) than the job resolved with, because a
//     manual match or refresh came in meanwhile, writes nothing and fails the attempt, so the queue
//     retries with the new ids. A manual match or refresh raises a queued match job to priority 7.
//   - metadata.fill, payload {"itemId": "<ULID>"}, key fill:<itemId>, priority 2 (fill.go, ADR 0015):
//     walks the provider list of a matched movie or series (items.providers) front to back,
//     fetches each provider's record once (TMDB, TVDB; AniList through the mapping list of
//     Fribb, anilist.go and anime_lists.go) and decides field by field: the first provider with
//     a value wins, item_field_sources records who, a locked field is never touched, a rating is
//     only raised. Seasons and episodes follow when two providers describe them. Queued in the
//     transaction of every match, by a list change of a folder and by QueuePendingMetadata for
//     titles whose provenance is missing or stale.
//   - metadata.vote_backfill, payload {"after": "<ULID>"}, key vote_backfill (vote_backfill:<after>
//     for a successor), priority 2 (vote_backfill.go, concept 08 4.2): fills items.vote_average of
//     the titles matched before migration 00026 in batches of 200, asking TMDB and AniList through
//     their rate limiters; each batch queues the next. QueuePendingMetadata starts it when no job
//     of the type is active and a title waits.
//   - metadata.original_language_backfill, payload {"after": "<ULID>"}, key
//     original_language_backfill (original_language_backfill:<after> for a successor), priority 2
//     (original_language.go, concept 13 11.7): fills items.original_language of the titles
//     matched before migration 00032 in batches of 200 through the providers' rate limiters; a
//     manual type, queued once at the first start after the migration.
//   - image.fetch, payload {"itemId": "<ULID>"}, key image:<itemId>, priority 2 (episode stills 1):
//     downloads the original of the stored image paths (items.tmdb_poster_path for movies, series
//     and seasons; items.tmdb_backdrop_path for movies, series and episode stills) once, scales it
//     with ffmpeg (poster w200, w400, w800; backdrop w780, w1280, w1920; an episode still w780,
//     w1280; never wider than the original) into WebP and JPEG, computes the accent colour from
//     the w200 poster, upserts one images row per kind, size and format and drops the original
//     again (images.go). A kind whose derived rows stem from the current original and whose
//     files exist is skipped, so the job also fills in a size added later and regenerates deleted
//     files; the library scan enqueues it for such titles. A locked kind is not fetched, but its
//     sizes are scaled from the stored image. A palette failure keeps the previous accent; a
//     poster without accent is retried a bounded number of times (maxAccentRetries).
//   - trailer.find, payload {"itemId": "<ULID>"}, key trailer:<itemId>, priority 1: the trailer
//     chain TMDB videos → YouTube Data API (daily quota) → AI (off in M3) for movies and series
//     with a tmdb_id (trailers.go, youtube.go). metadata.match enqueues it after every match;
//     QueuePendingMetadata (after every full scan) enqueues it for titles still pending.
//   - people.images, no payload, key people.images, priority 1 (people_images.go, ADR 0026): fetches
//     the TMDB portraits of people with a role and the TMDB posters of collections into
//     <cache>/people and <cache>/collections, queued after a match with credits or a collection and
//     by QueuePendingMetadata; people.images_backfill (schedule, off by default) deletes the failed
//     fetches and queues it.
//   - podcast.fetch, payload {"podcastId": "<ULID>"}, key podcast:<podcastId>, priority 4: fetches
//     the RSS feed of a podcast subscription (podcast.go, M6 H-2) and stores the channel and its
//     episodes; the schedule podcast.poll (every 5 minutes) enqueues it for every subscription
//     not fetched for FeedInterval.
//   - trakt.refresh, payload {}, key trakt, priority 2: fetches the public Trakt list trending
//     (movies and shows, top 100 each) and replaces spotlight_entries; a failure empties the
//     table (I-7). Its schedule enqueues it every spotlight_config.interval_hours when a client id
//     is configured (trakt.go, M7; concept 09).
//
// Locked fields: items.locked_fields is a JSON array of field names that enrichment never
// overwrites (B-6). The names are the items columns original_title, year, release_date,
// runtime_minutes, genres, tmdb_id, tvdb_id, imdb_id, own_rating, vote_average, original_language,
// the text fields
// title, overview and tagline (item_texts), the image kinds poster and backdrop,
// cast (the credits of the title) and trailer (the automatic trailers). A rating whose
// rating_source is nfo or manual is never replaced either. The text fields and sort_title (the
// item_texts.sort_key) are locked per language with the language after a colon (title:de,
// overview:de, tagline:de, sort_title:de; concept 15 7.5, F-10); the older lock without language
// (title, overview, tagline) holds every language.
//
// Genres: items.genres holds the provider genre names per language as a JSON object
// {"de": ["Drama", …], "en": ["Drama", …]}; the API layer picks the profile language.
package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
	"github.com/slouchcat/slouchcat/server/internal/ratelimit"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/systemq"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// Job types handled by this package.
const (
	JobMatch      = "metadata.match"
	JobImageFetch = "image.fetch"
)

// imageFetchPriority runs image downloads before bulk work but after interactive jobs.
const imageFetchPriority = 2

// KeySource returns the configured provider keys. An empty key without error means that no key
// is configured (the provider is then not used).
type KeySource interface {
	// TMDBKey returns the TMDB v4 read access token.
	TMDBKey(ctx context.Context) (string, error)
	// TVDBKey returns the TVDB v4 API key and the optional subscriber PIN.
	TVDBKey(ctx context.Context) (key, pin string, err error)
	// YouTubeKey returns the YouTube Data API v3 key.
	YouTubeKey(ctx context.Context) (string, error)
	// TraktClientID returns the Trakt client id (M7, E-7).
	TraktClientID(ctx context.Context) (string, error)
	// FanartKeys returns the Fanart.tv project key and the optional personal client key
	// (concept 10 step 6); "" when not configured.
	FanartKeys(ctx context.Context) (key, client string, err error)
	// GoogleBooksKey returns the Google Books API key (concept 19 D6); "" when not configured.
	GoogleBooksKey(ctx context.Context) (string, error)
}

// Service runs the metadata jobs and checks TMDB keys.
type Service struct {
	db     *store.DB
	write  *systemq.Queries
	read   *systemq.Queries
	queue  *jobs.Queue
	keys   KeySource
	cache  paths.Root
	cacheE error // set when cacheDir is not usable as a root
	// externalImageCap bounds the images of titles outside the library (external_image_cache.go).
	externalImageCap int64
	runner           transcode.Runner
	log              *slog.Logger
	client           *Client
	tmdb             *tmdbProvider
	tvdb             *tvdbProvider
	fanart           *fanartProvider // Fanart.tv, the last image source (fanart.go)
	now              func() time.Time
	// sandbox is sandbox mode («Testbetrieb», SLOUCHCAT_SANDBOX=on, concept 29 section 8.1,
	// ADR 0057): sources with a small daily quota (the YouTube search of trailer.find) are not
	// asked (WithSandbox). The podcast hooks only read feeds and write the database; storing
	// episodes is the library's job and blocked there.
	sandbox bool

	anilist    *aniListProvider // AniList, a filler (ADR 0015; anilist.go)
	animeLists *animeLists      // the mapping list of Fribb (anime_lists.go)

	trailersTMDB    TrailerProvider
	trailersYouTube TrailerProvider
	trailersAI      AITrailerProvider

	// recheck ends open direct-play streams whose title became invisible (WithVisibilityRecheck).
	recheck func(ctx context.Context) error
	// newEpisodes is told the ids of new podcast episodes after their transaction (WithNewEpisodes).
	newEpisodes func(ctx context.Context, ids []string) error
	// podcastFetched hears of a fetch with new episodes and of a new subscription (WithPodcastFetched).
	podcastFetched func(ctx context.Context, podcastID string, newIDs []string) error
	// podcastChecked hears of every feed check of a podcast (WithPodcastChecked).
	podcastChecked func(ctx context.Context, podcastID string) error
	// podcastChanged and podcastSavable serve the own setting of a podcast (WithPodcastSettingHooks).
	podcastChanged func(ctx context.Context, podcastID string, stop bool) error
	podcastSavable func(ctx context.Context, podcastID string) error
	// podcastStates adds savable and unclear episodes to the podcasts (WithPodcastStates).
	podcastStates func(ctx context.Context, podcastID string) (map[string]model.PodcastState, error)
	// relink queues the merge of a matched film or series into its soft-deleted twin (WithRelink).
	relink func(ctx context.Context, itemID string) (bool, error)
	// wishTitles names the titles the wishes hold (titles.refresh, WithWishTitles); nil: none.
	wishTitles WishTitles
	// matched hears of a film or series whose provider ids the match wrote (Service.WithMatched).
	matched func(ctx context.Context, m MatchedTitle)

	trakt traktConfig // Trakt lists (trakt.go)

	rejected rejectedKeys // keys TMDB or TVDB rejected (key_rejection.go, concept 21 P-2)

	accentMu      sync.Mutex
	accentRetries map[string]int // per item: queued image checks for a missing accent

	candMu    sync.Mutex
	candCache map[string]candidateEntry // image candidates per title and kind (image_candidates.go)

	imageMu    sync.Mutex
	imageLocks map[string]*imageLock // the image writers per title at work (lockItemImages)

	externalMu     sync.Mutex
	externalMisses map[string]time.Time // titles and images outside the library TMDB refused (external_titles.go)
	externalSearch externalSearchCache  // raw TMDB hits of the search for missing titles (external_search.go)
	recording      recordingCaches      // the answers for the TV recordings (recording_titles.go)
	// ratingCountryChanged hears of a new rating country after the titles outside the library
	// followed it (OnRatingCountryChanged): the recordings compute their ages again.
	ratingCountryChanged func(ctx context.Context) error

	feeds feedFetcher // podcast feeds (podcast.go)

	books bookSources // the audiobook sources (book_provider.go, concept 19 D6)
	// relinkSeries links books to their series inside a transaction (WithAudioSeriesRelink).
	relinkSeries func(ctx context.Context, q *systemq.Queries, itemIDs []string, now time.Time) error
	// authorDisplay queues the recomputation of the unified author names (WithAuthorDisplay).
	authorDisplay func(ctx context.Context) error
}

type options struct {
	apiBase     string
	imageBase   string
	tvdbBase    string
	tvdbArtBase string
	fanartBase  string
	fanartArt   string
	anilistBase string
	anilistImgs string
	anilistOn   bool
	animeLists  string
	animeHTTP   *http.Client
	youtubeBase string
	quota       *ratelimit.Quota
	trailerAI   string
	sandbox     bool // see Service.sandbox and WithSandbox
	http        *http.Client
	now         func() time.Time
	recheck     func(ctx context.Context) error
	feedHTTP    *http.Client
	feedNow     func() time.Time
	feedAgent   string
	newEpisodes func(ctx context.Context, ids []string) error
	relink      func(ctx context.Context, itemID string) (bool, error)
	wishTitles  WishTitles
	// podcastFetched: see WithPodcastFetched; podcastChanged, podcastSavable: WithPodcastSettingHooks.
	podcastFetched func(ctx context.Context, podcastID string, newIDs []string) error
	// podcastChecked: see WithPodcastChecked.
	podcastChecked func(ctx context.Context, podcastID string) error
	podcastChanged func(ctx context.Context, podcastID string, stop bool) error
	podcastSavable func(ctx context.Context, podcastID string) error
	podcastStates  func(ctx context.Context, podcastID string) (map[string]model.PodcastState, error)
	traktID        string
	trakt          traktOptions
	// The audiobook sources (book_provider.go): addresses and the Google Books key.
	bookURLs       *BookSourceURLs
	bookUnlimited  bool // the limits of the sources lifted (WithTestBookSources)
	googleBooksKey func(ctx context.Context) (string, error)
	relinkSeries   func(ctx context.Context, q *systemq.Queries, itemIDs []string, now time.Time) error
	authorDisplay  func(ctx context.Context) error
}

// Option configures New.
type Option func(*options)

// WithBaseURL replaces the TMDB API and image base URLs (tests use an httptest.Server).
func WithBaseURL(api, images string) Option {
	return func(o *options) { o.apiBase, o.imageBase = api, images }
}

// WithFanartBaseURL replaces the Fanart.tv API and asset base URLs (tests use an httptest.Server).
func WithFanartBaseURL(api, assets string) Option {
	return func(o *options) { o.fanartBase, o.fanartArt = api, assets }
}

// WithTVDBBaseURL replaces the TVDB API and artwork base URLs (tests use an httptest.Server).
func WithTVDBBaseURL(api, artworks string) Option {
	return func(o *options) { o.tvdbBase, o.tvdbArtBase = api, artworks }
}

// WithAniList switches the AniList filler on or off server-wide (SLOUCHCAT_ANILIST; off keeps
// the ticks on the folders, listMetadataProviders reports configured false).
func WithAniList(enabled bool) Option {
	return func(o *options) { o.anilistOn = enabled }
}

// WithAniListBaseURL replaces the AniList GraphQL endpoint and image host (tests use an
// httptest.Server).
func WithAniListBaseURL(api, images string) Option {
	return func(o *options) { o.anilistBase, o.anilistImgs = api, images }
}

// WithAnimeListsURL replaces the URL of the mapping list and the client that fetches it (tests
// use an httptest.Server).
func WithAnimeListsURL(url string, hc *http.Client) Option {
	return func(o *options) { o.animeLists, o.animeHTTP = url, hc }
}

// WithYouTubeBaseURL replaces the YouTube Data API base URL (tests use an httptest.Server).
func WithYouTubeBaseURL(api string) Option {
	return func(o *options) { o.youtubeBase = api }
}

// WithYouTubeQuota replaces the daily YouTube quota (default 10'000 units, reset at 08:00 UTC,
// ratelimit.EightUTC); tests pass one with a mock clock.
func WithYouTubeQuota(q *ratelimit.Quota) Option {
	return func(o *options) { o.quota = q }
}

// WithTrailerAI sets the AI step of the trailer chain (SLOUCHCAT_TRAILER_AI). M3 knows only
// "off"; any other value logs a warning and stays off.
func WithTrailerAI(mode string) Option {
	return func(o *options) { o.trailerAI = mode }
}

// WithSandbox switches sandbox mode («Testbetrieb», SLOUCHCAT_SANDBOX=on, concept 29 section 8.1,
// ADR 0057) on: sources with a small daily quota (the YouTube search of trailer.find) are not
// asked.
func WithSandbox(on bool) Option {
	return func(o *options) { o.sandbox = on }
}

// WithVisibilityRecheck sets the function a match calls after it changed the own rating of a
// title (the triggers pass it on to seasons, episodes and extras), so open direct-play streams of
// a title that became invisible end (playback.Service.RecheckVisibility). Without it nothing is
// rechecked.
func WithVisibilityRecheck(recheck func(ctx context.Context) error) Option {
	return func(o *options) { o.recheck = recheck }
}

// WithNewEpisodes sets the function a podcast fetch calls with the ids of the episodes it inserted,
// after their transaction (notify.Service.NewEpisodes, M7 E-8). An error is logged.
func WithNewEpisodes(fn func(ctx context.Context, ids []string) error) Option {
	return func(o *options) { o.newEpisodes = fn }
}

// WithPodcastFetched sets the function that hears what a podcast should store (concept 19 part
// A, 5.2; library.Service.QueuePodcastSync): a feed fetch calls it with the ids of the episodes it
// reports as new (the same ones as WithNewEpisodes, after their transactions, also when a later
// batch failed), and only when there are some; Subscribe calls it with none, so a new subscription
// never counts its first fetch as new episodes (P-14) but the planner can still load the N newest
// or all of them. An error is logged.
func WithPodcastFetched(fn func(ctx context.Context, podcastID string, newIDs []string) error) Option {
	return func(o *options) { o.podcastFetched = fn }
}

// WithPodcastChecked sets the function that hears of every feed check of a podcast, whatever the
// feed answered (new content, not modified, a failure), after the episodes are stored and before
// WithPodcastFetched: library.Service.PairPodcastEpisodes pairs the files of the podcast with its
// feed episodes there (addendum of 16 November 2026 to ADR 0029). An error is logged.
func WithPodcastChecked(fn func(ctx context.Context, podcastID string) error) Option {
	return func(o *options) { o.podcastChecked = fn }
}

// WithPodcastSettingHooks sets the functions UpdatePodcastDownloads calls (concept 19 part A, 5.3):
// savable before an own setting turns a podcast to «Speichern» (library.Service.PodcastSavable; its
// error refuses the setting), changed after the setting was stored with whether it ended
// «Speichern» (library.Service.QueuePodcastSettingChanged, the planner; an error is logged). Without them nothing is checked
// or planned.
func WithPodcastSettingHooks(savable func(ctx context.Context, podcastID string) error,
	changed func(ctx context.Context, podcastID string, stop bool) error,
) Option {
	return func(o *options) { o.podcastSavable, o.podcastChanged = savable, changed }
}

// WithPodcastStates sets the function the list of the administration asks for the state of the
// stored episodes of a podcast (library.Service.PodcastStates; concept 19 part A, section 11):
// whether «Speichern» may apply and how many episodes the riegel leave unclear, for one podcast or
// with an empty id for all. Without it every podcast is not savable and has nothing unclear.
func WithPodcastStates(fn func(ctx context.Context, podcastID string) (map[string]model.PodcastState, error)) Option {
	return func(o *options) { o.podcastStates = fn }
}

// WithRelink sets the function a match calls after it wrote the provider ids of a film or series
// (library.Service.QueueRelink, ADR 0023): it reports whether the title has a soft-deleted twin
// with the same ids and then queues the job that merges the title into it. A title with a twin is
// about to go, so its match ends there; the survivor gets its own match after the merge. An error
// fails the match, which the queue retries.
func WithRelink(fn func(ctx context.Context, itemID string) (bool, error)) Option {
	return func(o *options) { o.relink = fn }
}

// MatchedTitle is a film or series of the library after its match: the provider ids it carries
// now (0 and "" unknown). Kind is movie or series.
type MatchedTitle struct {
	ItemID string
	Kind   string
	TMDBID int64
	TVDBID int64
	IMDBID string
}

// WithMatched sets the hook a match calls once the provider ids of a film or series are written:
// after the relink hook found no twin (also when the relink is skipped), for a series after its
// seasons (concept 25, architecture 11: package wishes reconciles its wishes with the library).
// A title with a twin gets no call; the twin's match makes it. A series is reported again after
// the job of one of its episodes ended (matched or not): a later scan brought an episode the
// series job did not write, so the playable episodes of the series changed; a series with a
// soft-deleted twin is not reported this way (episodeHook). The hook must not fail the match: it
// logs its own errors. Set it before the workers start.
func (s *Service) WithMatched(fn func(ctx context.Context, m MatchedTitle)) { s.matched = fn }

// matchedHook calls the hook of WithMatched with the written ids of item.
func (s *Service) matchedHook(ctx context.Context, item systemq.Item) {
	if s.matched == nil {
		return
	}
	s.matched(ctx, MatchedTitle{ItemID: item.ID, Kind: item.Kind, TMDBID: item.TmdbID.Int64, TVDBID: item.TvdbID.Int64, IMDBID: item.ImdbID.String})
}

// WithAudioSeriesRelink sets the function a book match calls inside its transaction after it wrote
// the fields of a book (library.RelinkAudioSeries, concept 19 D4.4: a series name or author from a
// source moves the book to the series of its new key). Without it no book is relinked.
func WithAudioSeriesRelink(fn func(ctx context.Context, q *systemq.Queries, itemIDs []string, now time.Time) error) Option {
	return func(o *options) { o.relinkSeries = fn }
}

// WithAuthorDisplay sets the function a book match calls after it wrote an author, and a change of
// the switches «Vereinheitlichen» (library.Service.QueueAuthorDisplay, concept 19 D6.4); an error
// is logged. Without it nothing is queued.
func WithAuthorDisplay(fn func(ctx context.Context) error) Option {
	return func(o *options) { o.authorDisplay = fn }
}

// WithHTTPClient replaces the HTTP client (default: 15 s timeout).
func WithHTTPClient(c *http.Client) Option {
	return func(o *options) { o.http = c }
}

// WithClock replaces the clock used for matched_at, updated_at and created_at.
func WithClock(now func() time.Time) Option {
	return func(o *options) { o.now = now }
}

// New returns the service. cacheDir is the absolute, existing cache directory; images go to
// <cacheDir>/images. runner scales the images (ffmpeg).
func New(db *store.DB, queue *jobs.Queue, keys KeySource, cacheDir string, runner transcode.Runner, log *slog.Logger, opts ...Option) *Service {
	o := options{apiBase: DefaultAPIBase, imageBase: DefaultImageBase, tvdbBase: DefaultTVDBBase,
		tvdbArtBase: DefaultTVDBArtworkBase, fanartBase: DefaultFanartBase, fanartArt: DefaultFanartAssets, youtubeBase: DefaultYouTubeBase, trailerAI: "off", now: time.Now,
		anilistBase: DefaultAniListBase, anilistImgs: DefaultAniListImageBase, anilistOn: true, animeLists: DefaultAnimeListsURL}
	for _, opt := range opts {
		opt(&o)
	}
	root, err := paths.NewRoot(cacheDir)
	if err != nil {
		err = fmt.Errorf("metadata cache dir: %w", err)
	}
	client := NewClient(o.apiBase, o.imageBase, o.http)
	client.log = log
	if o.quota == nil {
		o.quota = ratelimit.NewQuota("youtube", youtubeDailyUnits, ratelimit.EightUTC)
	}
	tvdb := newTVDBProvider(o.tvdbBase, o.tvdbArtBase, o.http, keys)
	fanart := newFanartProvider(o.fanartBase, o.fanartArt, o.http, keys)
	tvdb.log = log
	svc := &Service{
		db:     db,
		write:  systemq.New(db.Write),
		read:   systemq.New(db.Read),
		queue:  queue,
		keys:   keys,
		cache:  root,
		cacheE: err,

		externalImageCap: ExternalImageCacheBytes,
		runner:           runner,
		log:              log,
		client:           client,
		tmdb:             &tmdbProvider{client: client, keys: keys},
		tvdb:             tvdb,
		fanart:           fanart,
		now:              o.now,
		sandbox:          o.sandbox,

		anilist:    newAniListProvider(o.anilistBase, o.anilistImgs, o.http, o.anilistOn, log),
		animeLists: newAnimeLists(o.animeLists, o.animeHTTP, root, o.now, log),

		trailersTMDB:    &tmdbTrailers{client: client, keys: keys},
		trailersYouTube: newYouTubeTrailers(o.youtubeBase, o.http, o.quota, keys),
		trailersAI:      newAITrailers(o.trailerAI, log),
		recheck:         o.recheck,
		newEpisodes:     o.newEpisodes,
		podcastFetched:  o.podcastFetched,
		podcastChecked:  o.podcastChecked,
		podcastChanged:  o.podcastChanged,
		podcastSavable:  o.podcastSavable,
		podcastStates:   o.podcastStates,
		relink:          o.relink,
		wishTitles:      o.wishTitles,
		relinkSeries:    o.relinkSeries,
		authorDisplay:   o.authorDisplay,
		trakt:           newTraktConfig(o.traktID, o.trakt, o.now, o.feedAgent),

		accentRetries: map[string]int{},
		feeds:         newFeedFetcher(o.feedHTTP, o.feedNow, o.feedAgent),
	}
	// The TMDB detail request of the record language asks for the images block in the languages
	// of the image chains of the default and of every folder (ADR 0018, concept 24 3.3); read per
	// call, so a changed setting applies at once.
	svc.tmdb.imageLangs = func(ctx context.Context) []string {
		langs, err := svc.imageLanguages(ctx)
		if err != nil {
			log.Warn("metadata settings for the image languages", "err", err)
			return []string{}
		}
		return langs
	}
	svc.tmdb.includeAdult = func(ctx context.Context) bool {
		st, err := svc.Settings(ctx)
		return err == nil && st.TMDBIncludeAdult
	}
	svc.fanart.enabled = func(ctx context.Context) bool {
		st, err := svc.Settings(ctx)
		return err == nil && st.FanartEnabled
	}
	if o.googleBooksKey == nil && keys != nil {
		o.googleBooksKey = keys.GoogleBooksKey
	}
	svc.books = newBookSources(svc, o)
	// The Audible region and the Audnexus address of the page «Hörbücher: Quellen», read per call.
	audnexusDefault := svc.books.audible.audnexus
	svc.books.audible.region = func(ctx context.Context) string {
		st, err := svc.BookSettings(ctx)
		if err != nil {
			log.Warn("book settings for the audible region", "err", err)
			return DefaultAudibleRegion
		}
		return st.AudibleRegion
	}
	// An address given by option (tests, SLOUCHCAT_TEST_BOOKS_BASE_URL in development mode) wins over
	// the setting, so a mock is never left for the real Audnexus.
	fixedAudnexus := o.bookURLs != nil && o.bookURLs.Audnexus != ""
	svc.books.audible.audnexus = func(ctx context.Context) string {
		if fixedAudnexus {
			return audnexusDefault(ctx)
		}
		v, err := svc.bookSetting(ctx, SettingBookAudnexusURL)
		if err != nil {
			log.Warn("book settings for the audnexus address", "err", err)
		}
		if u, ok := normalAudnexusURL(v); ok {
			return u
		}
		return audnexusDefault(ctx)
	}
	return svc
}

// RegisterTypes registers the job types of the metadata enrichment on r (concept 09, ADR 0017):
// metadata.match, metadata.fill, metadata.vote_backfill, image.fetch, trailer.find and
// podcast.fetch are event types; podcast.poll (the 5-minute tick that queues podcast.fetch for
// the due subscriptions, no handler of its own) and trakt.refresh are schedule types.
// metadata.vote_backfill is an event type: concept 08 queues it after every full scan and at the
// start of the server while titles wait for a vote (QueuePendingMetadata), so it has no Run.
// metadata.original_language_backfill (concept 13 11.7) is queued once at the first start after
// migration 00032; since concept 15 P-3 it is a schedule type every 7 days with the schedule off
// by default, so later runs start by hand or by its schedule. people.images (an event type with a
// time window of its own) fetches the person and collection images; people.images_backfill is
// its schedule type without a handler, off by default (people_images.go, ADR 0026).
// people.details (an event type with a time window of its own) fetches the facts of the person
// page from TMDB (people_details.go, concept 21 P-8). metadata.ratings_reread (an event type,
// ratings_reread.go, concept 22 section 4.11) reads the ratings anew once after the update and
// after every change of the rating country. titles.refresh (a schedule type, daily, priority 7)
// fetches the titles outside the library again that are older than ExternalTitleMaxAge
// (external_titles.go, concept 25). series.catalog (a schedule type, daily, priority 7; the run of
// one series is queued at priority 4 by QueueSeriesCatalog) stores the seasons of the series of the
// library at TMDB (series_catalog.go, concept 25 step 4.1).
func (s *Service) RegisterTypes(r *jobs.Registry) {
	atStart := time.Duration(0)
	r.Register(jobs.Type{Name: JobMatch, Group: jobs.GroupMetadata, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerEvent, Priority: matchPriority, Handler: s.handleMatch})
	r.Register(jobs.Type{Name: JobFill, Group: jobs.GroupMetadata, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerEvent, Priority: fillPriority, Handler: s.handleFill})
	r.Register(jobs.Type{Name: JobVoteBackfill, Group: jobs.GroupMetadata, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerEvent, Priority: fillPriority, Handler: s.handleVoteBackfill})
	r.Register(jobs.Type{
		Name: JobOriginalLanguageBackfill, Group: jobs.GroupMetadata, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerSchedule,
		Priority: fillPriority, Handler: s.handleOriginalLanguageBackfill, Run: s.runOriginalLanguageBackfill,
		Every: originalLanguageEvery,
		Seed:  jobs.SeedOff,
	})
	r.Register(jobs.Type{Name: JobImageFetch, Group: jobs.GroupMetadata, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerEvent, Priority: imageFetchPriority, Handler: s.handleImageFetch})
	r.Register(jobs.Type{Name: JobRatingsReread, Group: jobs.GroupMetadata, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerEvent, Priority: fillPriority, Handler: s.handleRatingsReread})
	r.Register(jobs.Type{Name: JobApply, Group: jobs.GroupMetadata, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerEvent, Priority: applyPriority, Handler: s.handleApply})
	r.Register(jobs.Type{Name: JobTrailerFind, Group: jobs.GroupMetadata, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerEvent, Priority: trailerPriority, Handler: s.handleTrailerFind})
	r.Register(jobs.Type{Name: JobPodcastFetch, Group: jobs.GroupMetadata, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerEvent, Priority: podcastFetchPriority, Handler: s.handlePodcastFetch})
	r.Register(jobs.Type{
		Name: JobPodcastPoll, Group: jobs.GroupMetadata, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerSchedule,
		Priority: podcastFetchPriority, Run: s.runPodcastPoll, Every: feedPollInterval, StartDelay: &atStart,
	})
	r.Register(jobs.Type{
		Name: JobPeopleImages, Group: jobs.GroupMetadata, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerEvent,
		Priority: peopleImagesPriority, Handler: s.handlePeopleImages, Windowable: true,
	})
	r.Register(jobs.Type{
		Name: JobPeopleDetails, Group: jobs.GroupMetadata, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerEvent,
		Priority: peopleDetailsPriority, Handler: s.handlePeopleDetails, Windowable: true,
	})
	r.Register(jobs.Type{
		Name: JobPeopleImagesBackfill, Group: jobs.GroupMetadata, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerSchedule,
		Priority: peopleImagesPriority, Run: s.runPeopleImagesBackfill, Every: peopleImagesBackfillEvery,
		Seed: jobs.SeedOff,
	})
	r.Register(jobs.Type{
		Name: JobTraktRefresh, Group: jobs.GroupMetadata, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerSchedule,
		Priority: traktPriority, Handler: s.handleTraktRefresh, Run: s.runTrakt, Every: traktDefaultInterval, Seed: s.traktSeed,
	})
	r.Register(jobs.Type{
		Name: JobTitlesRefresh, Group: jobs.GroupMetadata, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerSchedule,
		Priority: titlesRefreshPriority, Handler: s.handleTitlesRefresh, Run: s.runTitlesRefresh, Every: titlesRefreshEvery,
	})
	r.Register(jobs.Type{
		Name: JobSeriesCatalog, Group: jobs.GroupMetadata, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerSchedule,
		Priority: seriesCatalogPriority, Handler: s.handleSeriesCatalog, Run: s.runSeriesCatalog, Every: seriesCatalogEvery,
	})
}

// CheckKey validates a TMDB key. It returns nil, model.ErrTMDBKeyInvalid or
// model.ErrTMDBUnreachable.
func (s *Service) CheckKey(ctx context.Context, key string) error {
	return s.client.CheckKey(ctx, key)
}

// itemPayload is the payload of both jobs. Images marks a fill queued by metadata.apply for
// the images: it fetches the records and decides the image kinds again even for a folder with
// one provider, which an ordinary fill leaves to the match (section 1.1 of concept 10). NoRelink
// marks a match queued by package library after its library.relink of the title failed for good
// or was cancelled: the match skips the relink hook (WithRelink) and completes the title, so it
// does not hand the title back to the relink it just left.
//
// Book and Refetch are for audiobooks (concept 19 D6.3): Book asks for the book match whatever the
// setting auto_match says (match-all, the switch to all, the first run), Refetch fetches the entry
// of the stored match again (refreshItem with fromProvider).
//
// Recheck marks the trailer.find of the one-time run after concept 21 stage 2 (recheckTrailers):
// TMDB only, no YouTube search.
type itemPayload struct {
	ItemID   string `json:"itemId"`
	Images   bool   `json:"images,omitempty"`
	NoRelink bool   `json:"noRelink,omitempty"`
	Book     bool   `json:"book,omitempty"`
	Refetch  bool   `json:"refetch,omitempty"`
	Recheck  bool   `json:"recheck,omitempty"`
}

func parsePayload(j *jobs.Job) (string, error) {
	p, err := parseItemPayload(j)
	return p.ItemID, err
}

func parseItemPayload(j *jobs.Job) (itemPayload, error) {
	var p itemPayload
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return itemPayload{}, fmt.Errorf("%s payload: %w", j.Type, err)
	}
	if !isULID(p.ItemID) {
		return itemPayload{}, fmt.Errorf("%s payload: invalid itemId %q", j.Type, p.ItemID)
	}
	return p, nil
}

// logRequest records an outbound provider request at debug level: provider, host and path, never
// the query (the YouTube key travels there) or a header. Operators count requests per host with
// it (docs/perf/bibliotheken.md).
func logRequest(log *slog.Logger, provider string, req *http.Request) {
	if log != nil {
		log.Debug("metadata request", "provider", provider, "host", req.URL.Host, "path", req.URL.Path)
	}
}

// isULID accepts the 26 Crockford base32 characters of an item ID, which also makes the ID safe
// as a directory name under the cache root.
func isULID(id string) bool {
	if len(id) != 26 {
		return false
	}
	for _, r := range id {
		if (r < '0' || r > '9') && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') {
			return false
		}
	}
	return true
}

// Text fields with a lock per language (concept 15 7.5): the lock name is field:lang.
const fieldSortTitle = "sort_title"

var textLockFields = []string{"title", "overview", "tagline", fieldSortTitle}

// textLockName is the lock of a text field in one language (title:de).
func textLockName(field, lang string) string { return model.TextLockName(field, lang) }

// textLocked reports whether a field is locked in lang: by its lock per language or by the lock
// without language, which holds every language (and is the only lock of the fields without one).
func textLocked(locked map[string]bool, field, lang string) bool {
	return locked[field] || (lang != "" && locked[textLockName(field, lang)])
}

// langLocked reports whether any text field holds a lock per language in lang.
func langLocked(locked map[string]bool, lang string) bool {
	for _, f := range textLockFields {
		if locked[textLockName(f, lang)] {
			return true
		}
	}
	return false
}

// lockedFields parses items.locked_fields; an invalid value locks nothing.
func lockedFields(raw string) map[string]bool {
	var names []string
	if err := json.Unmarshal([]byte(raw), &names); err != nil {
		return map[string]bool{}
	}
	out := make(map[string]bool, len(names))
	for _, n := range names {
		out[n] = true
	}
	return out
}
