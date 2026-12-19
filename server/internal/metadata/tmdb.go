package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/ratelimit"
)

// TMDB endpoints and limits (plan section 9: at most 20 requests per second).
const (
	DefaultAPIBase   = "https://api.themoviedb.org/3"
	DefaultImageBase = "https://image.tmdb.org/t/p"
	tmdbRate         = 20
	tmdbBurst        = 20
	httpTimeout      = 15 * time.Second
	maxJSONBytes     = 4 << 20
	maxImageBytes    = 20 << 20
	// cdnRate and cdnBurst limit DownloadCDNImage (ADR 0026): the person and collection images of
	// people.images go to image.tmdb.org at 10 per second, apart from the API limiter, so a run over
	// thousands of portraits does not take the requests of the matches.
	cdnRate  = 10
	cdnBurst = 10
	// maxCDNRedirects bounds the same-host redirects of DownloadCDNImage (cdnRedirect).
	maxCDNRedirects = 5
)

// Languages fetched for every title (B-3).
const (
	langDE = "de-DE"
	langEN = "en-US"
)

// Client talks to the TMDB API v3 with a v4 read access token. The token is sent only in the
// Authorization header of API requests, never in a URL and never to the image host, and it is
// never logged. A Client is safe for concurrent use; copies made with WithKey share the limiter.
type Client struct {
	apiBase   string
	imageBase string
	http      *http.Client
	limiter   *ratelimit.Limiter
	cdn       *ratelimit.Limiter // DownloadCDNImage only
	key       string
	log       *slog.Logger // set by New; nil logs nothing
}

// NewClient returns a client for the given API and image base URLs (without trailing slash).
// hc nil means a client with a 15 s timeout.
func NewClient(apiBase, imageBase string, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: httpTimeout}
	}
	return &Client{
		apiBase:   strings.TrimRight(apiBase, "/"),
		imageBase: strings.TrimRight(imageBase, "/"),
		http:      hc,
		limiter:   ratelimit.New("tmdb", tmdbRate, tmdbBurst),
		cdn:       ratelimit.New("tmdb-cdn", cdnRate, cdnBurst),
	}
}

// WithKey returns a copy of c that authenticates with key.
func (c *Client) WithKey(key string) *Client {
	cp := *c
	cp.key = key
	return &cp
}

// CheckKey validates key with GET /configuration. It returns nil, model.ErrTMDBKeyInvalid
// (HTTP 401 or an empty key) or model.ErrTMDBUnreachable (network error, timeout, 5xx).
func (c *Client) CheckKey(ctx context.Context, key string) error {
	if strings.TrimSpace(key) == "" {
		return model.ErrTMDBKeyInvalid
	}
	var cfg struct {
		Images struct {
			SecureBaseURL string `json:"secure_base_url"`
		} `json:"images"`
	}
	return c.WithKey(key).getJSON(ctx, "/configuration", nil, &cfg)
}

// Genre is a TMDB genre with its localised name.
type Genre struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Release is one release of a movie in a country.
type Release struct {
	Certification string `json:"certification"`
	Type          int    `json:"type"` // 1 premiere, 2 limited, 3 theatrical, 4 digital, 5 physical, 6 TV
	ReleaseDate   string `json:"release_date"`
}

// CountryReleases lists the releases of one country (ISO 3166-1).
type CountryReleases struct {
	Country      string    `json:"iso_3166_1"`
	ReleaseDates []Release `json:"release_dates"`
}

// ReleaseDates is the append_to_response=release_dates part of a movie.
type ReleaseDates struct {
	Results []CountryReleases `json:"results"`
}

// Movie is the TMDB movie detail in one language.
type Movie struct {
	ID            int64  `json:"id"`
	IMDBID        string `json:"imdb_id"`
	Title         string `json:"title"`
	OriginalTitle string `json:"original_title"`
	// OriginalLanguage is TMDB's ISO 639-1 code of the original language (cn, xx included).
	OriginalLanguage string       `json:"original_language"`
	Overview         string       `json:"overview"`
	Tagline          string       `json:"tagline"`
	ReleaseDate      string       `json:"release_date"` // YYYY-MM-DD or empty
	Status           string       `json:"status"`       // Released, Post Production, …
	Runtime          int          `json:"runtime"`      // minutes, 0 when unknown
	VoteAverage      float64      `json:"vote_average"` // 0 to 10, 0 when nobody voted
	Genres           []Genre      `json:"genres"`
	PosterPath       string       `json:"poster_path"`
	BackdropPath     string       `json:"backdrop_path"`
	ReleaseDates     ReleaseDates `json:"release_dates"`
	Credits          Credits      `json:"credits"`
	Images           Images       `json:"images"` // append_to_response=images (ADR 0018)
	// BelongsToCollection is the TMDB collection of the film (E-6), nil when it has none.
	BelongsToCollection *MovieCollection `json:"belongs_to_collection"`
}

// Image is one entry of the images block of a movie, series or season: the path, its language
// (null for an image without text), its size and its votes.
type Image struct {
	FilePath    string  `json:"file_path"`
	Lang        *string `json:"iso_639_1"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	VoteAverage float64 `json:"vote_average"`
	VoteCount   int     `json:"vote_count"`
}

// Images is the append_to_response=images part of a movie, series or season.
type Images struct {
	Posters   []Image `json:"posters"`
	Backdrops []Image `json:"backdrops"`
	Logos     []Image `json:"logos"`
	Stills    []Image `json:"stills"` // /tv/{id}/season/{n}/episode/{e}/images: the episode stills (kind backdrop)
}

// imageQuery adds images to append_to_response with the wanted languages (plus null, the images
// without text) when imageLangs is not nil; TMDB returns the block only for the languages named.
func imageQuery(q url.Values, appendTo string, imageLangs []string) url.Values {
	if imageLangs == nil {
		q.Set("append_to_response", appendTo)
		return q
	}
	q.Set("append_to_response", appendTo+",images")
	langs := append([]string{}, imageLangs...)
	langs = append(langs, "null")
	q.Set("include_image_language", strings.Join(langs, ","))
	return q
}

// MovieCollection is the belongs_to_collection part of a TMDB movie in one language.
type MovieCollection struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Overview   string `json:"overview"`
	PosterPath string `json:"poster_path"`
}

// CastMember is one entry of the cast of a TMDB credits list.
type CastMember struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Character   string `json:"character"`
	Order       int    `json:"order"`
	ProfilePath string `json:"profile_path"`
}

// CrewMember is one entry of the crew of a TMDB credits list.
type CrewMember struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Job         string `json:"job"`
	Department  string `json:"department"`
	ProfilePath string `json:"profile_path"`
}

// Credits is the append_to_response=credits part of a movie or series.
type Credits struct {
	Cast []CastMember `json:"cast"`
	Crew []CrewMember `json:"crew"`
}

// Movie returns the detail of movie id in lang (de-DE, en-US) including its release dates and
// credits.
// Movie returns the detail of movie id in lang; imageLangs (nil = none) adds the images block
// for those languages (ADR 0018).
func (c *Client) Movie(ctx context.Context, id int64, lang string, imageLangs []string) (Movie, error) {
	var m Movie
	q := imageQuery(url.Values{"language": {lang}}, "release_dates,credits", imageLangs)
	err := c.getJSON(ctx, "/movie/"+strconv.FormatInt(id, 10), q, &m)
	return m, err
}

// AllImages reads the images of a title in every language (/movie/{id}/images, /tv/{id}/images,
// /tv/{id}/season/{n}/images, /tv/{id}/season/{n}/episode/{e}/images without language filter), the candidates of the image choice per
// title (concept 10 6.4). path is the title's path without "/images".
func (c *Client) AllImages(ctx context.Context, path string) (Images, error) {
	var im Images
	err := c.getJSON(ctx, path+"/images", nil, &im)
	return im, err
}

// TV is the TMDB series detail in one language with content ratings, external IDs and credits.
type TV struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	OriginalName string `json:"original_name"`
	// OriginalLanguage is TMDB's ISO 639-1 code of the original language (cn, xx included).
	OriginalLanguage string  `json:"original_language"`
	Overview         string  `json:"overview"`
	Tagline          string  `json:"tagline"`
	FirstAirDate     string  `json:"first_air_date"`
	EpisodeRunTime   []int   `json:"episode_run_time"`
	VoteAverage      float64 `json:"vote_average"` // 0 to 10, 0 when nobody voted
	Genres           []Genre `json:"genres"`
	PosterPath       string  `json:"poster_path"`
	BackdropPath     string  `json:"backdrop_path"`
	Seasons          []struct {
		SeasonNumber int    `json:"season_number"`
		EpisodeCount int    `json:"episode_count"`
		PosterPath   string `json:"poster_path"`
		AirDate      string `json:"air_date"`
	} `json:"seasons"`
	// Status is TMDB's state of the series (Returning Series, Ended, …); the last aired and the
	// next episode are nil when TMDB names none (titles outside the library, concept 25).
	Status           string     `json:"status"`
	InProduction     bool       `json:"in_production"` // the series catalog (series_catalog.go)
	LastEpisodeToAir *TVEpisode `json:"last_episode_to_air"`
	NextEpisodeToAir *TVEpisode `json:"next_episode_to_air"`
	CreatedBy        []struct {
		ID          int64  `json:"id"`
		Name        string `json:"name"`
		ProfilePath string `json:"profile_path"`
	} `json:"created_by"`
	ContentRatings struct {
		Results []struct {
			Country string `json:"iso_3166_1"`
			Rating  string `json:"rating"`
		} `json:"results"`
	} `json:"content_ratings"`
	ExternalIDs struct {
		IMDBID string `json:"imdb_id"`
		TVDBID int64  `json:"tvdb_id"`
	} `json:"external_ids"`
	Credits Credits `json:"credits"`
	Images  Images  `json:"images"` // append_to_response=images (ADR 0018)
}

// TV returns the detail of series id in lang; imageLangs (nil = none) adds the images block.
func (c *Client) TV(ctx context.Context, id int64, lang string, imageLangs []string) (TV, error) {
	var tv TV
	q := imageQuery(url.Values{"language": {lang}}, "content_ratings,external_ids,credits", imageLangs)
	err := c.getJSON(ctx, "/tv/"+strconv.FormatInt(id, 10), q, &tv)
	return tv, err
}

// TVEpisode is one episode of a TMDB season, or the detail of an episode.
type TVEpisode struct {
	SeasonNumber  int    `json:"season_number"`
	EpisodeNumber int    `json:"episode_number"`
	Name          string `json:"name"`
	Overview      string `json:"overview"`
	AirDate       string `json:"air_date"`
	Runtime       int    `json:"runtime"`
	StillPath     string `json:"still_path"`
}

// TVSeason is the detail of one season of a series in one language.
type TVSeason struct {
	SeasonNumber int         `json:"season_number"`
	Name         string      `json:"name"`
	Overview     string      `json:"overview"`
	AirDate      string      `json:"air_date"`
	PosterPath   string      `json:"poster_path"`
	Episodes     []TVEpisode `json:"episodes"`
	Images       Images      `json:"images"` // append_to_response=images (season posters, ADR 0018)
}

// TVSeason returns season n of series id in lang; imageLangs (nil = none) adds the season posters.
func (c *Client) TVSeason(ctx context.Context, id int64, n int, lang string, imageLangs []string) (TVSeason, error) {
	var s TVSeason
	path := "/tv/" + strconv.FormatInt(id, 10) + "/season/" + strconv.Itoa(n)
	q := url.Values{"language": {lang}}
	if imageLangs != nil {
		q = imageQuery(q, "", imageLangs)
		q.Set("append_to_response", "images")
	}
	err := c.getJSON(ctx, path, q, &s)
	return s, err
}

// TVEpisode returns episode e of season s of series id in lang.
func (c *Client) TVEpisode(ctx context.Context, id int64, s, e int, lang string) (TVEpisode, error) {
	var ep TVEpisode
	path := "/tv/" + strconv.FormatInt(id, 10) + "/season/" + strconv.Itoa(s) + "/episode/" + strconv.Itoa(e)
	err := c.getJSON(ctx, path, url.Values{"language": {lang}}, &ep)
	return ep, err
}

// SearchResult is one movie or series of a TMDB search or find answer.
type SearchResult struct {
	ID            int64  `json:"id"`
	Title         string `json:"title"`          // movie
	OriginalTitle string `json:"original_title"` // movie
	ReleaseDate   string `json:"release_date"`   // movie
	Name          string `json:"name"`           // series
	OriginalName  string `json:"original_name"`  // series
	FirstAirDate  string `json:"first_air_date"` // series
	Overview      string `json:"overview"`
	PosterPath    string `json:"poster_path"`
}

// Find looks up an external ID; source is imdb_id or tvdb_id. It returns the movie and the series
// results.
func (c *Client) Find(ctx context.Context, externalID, source string) (movies, series []SearchResult, err error) {
	var res struct {
		MovieResults []SearchResult `json:"movie_results"`
		TVResults    []SearchResult `json:"tv_results"`
	}
	q := url.Values{"external_source": {source}}
	if err := c.getJSON(ctx, "/find/"+url.PathEscape(externalID), q, &res); err != nil {
		return nil, nil, err
	}
	return res.MovieResults, res.TVResults, nil
}

// Search runs /search/movie or /search/tv (kind "movie" or "tv") in English. year filters by
// release year (movie) or first air date year (tv).
func (c *Client) Search(ctx context.Context, kind, query string, year *int, includeAdult bool) ([]SearchResult, error) {
	return c.SearchIn(ctx, kind, query, langEN, year, includeAdult)
}

// SearchIn is Search with the request language lang (de-DE, en-US): TMDB names the hits in it, so
// a title of the programme data in that language can be compared with them (the recordings, concept
// 32 section 10.2).
func (c *Client) SearchIn(ctx context.Context, kind, query, lang string, year *int, includeAdult bool) ([]SearchResult, error) {
	list, _, err := c.SearchPage(ctx, kind, query, lang, year, includeAdult, 1)
	return list, err
}

// SearchPage is SearchIn for page n (from 1) of the results, with the number of pages TMDB has.
func (c *Client) SearchPage(ctx context.Context, kind, query, lang string, year *int, includeAdult bool, n int) ([]SearchResult, int, error) {
	var res struct {
		Results    []SearchResult `json:"results"`
		TotalPages int            `json:"total_pages"`
	}
	q := url.Values{"query": {query}, "language": {lang}}
	if n > 1 {
		q.Set("page", strconv.Itoa(n))
	}
	if includeAdult {
		q.Set("include_adult", "true") // metadata.tmdb_include_adult (concept 10 4.1)
	}
	if year != nil {
		if kind == "tv" {
			q.Set("first_air_date_year", strconv.Itoa(*year))
		} else {
			q.Set("year", strconv.Itoa(*year))
		}
	}
	if err := c.getJSON(ctx, "/search/"+kind, q, &res); err != nil {
		return nil, 0, err
	}
	return res.Results, res.TotalPages, nil
}

// Video is one entry of /movie/{id}/videos or /tv/{id}/videos. Lang is empty for a video without
// language (null).
type Video struct {
	Lang        string `json:"iso_639_1"`
	Country     string `json:"iso_3166_1"`
	Name        string `json:"name"`
	Key         string `json:"key"`
	Site        string `json:"site"`
	Type        string `json:"type"`
	Official    bool   `json:"official"`
	PublishedAt string `json:"published_at"`
	// Size is the resolution TMDB names (360, 480, 720, 1080, 2160), 0 when missing (concept 21 P-1).
	Size int `json:"size"`
}

// Videos returns the videos of a movie or series (kind "movie" or "tv") in the video languages
// videoLangs (ISO 639-1, the trailer languages of the library) and without language (null,
// concept 21 P-4); lang is the request language (de-DE, en-US).
func (c *Client) Videos(ctx context.Context, kind string, id int64, lang string, videoLangs []string) ([]Video, error) {
	var res struct {
		Results []Video `json:"results"`
	}
	q := url.Values{"language": {lang}, "include_video_language": {strings.Join(append(slices.Clone(videoLangs), "null"), ",")}}
	if err := c.getJSON(ctx, "/"+kind+"/"+strconv.FormatInt(id, 10)+"/videos", q, &res); err != nil {
		return nil, err
	}
	return res.Results, nil
}

// PersonDetail is the TMDB person detail of /person/{id} (concept 21 P-8): the fields TMDB has no
// value for are empty (null decodes to ""). CombinedCredits is set only when it was asked for.
type PersonDetail struct {
	ID                 int64  `json:"id"`
	Biography          string `json:"biography"`
	Birthday           string `json:"birthday"`
	Deathday           string `json:"deathday"`
	PlaceOfBirth       string `json:"place_of_birth"`
	KnownForDepartment string `json:"known_for_department"`
	CombinedCredits    *struct {
		Cast []PersonCreditRef `json:"cast"`
		Crew []PersonCreditRef `json:"crew"`
	} `json:"combined_credits"`
}

// PersonCreditRef is a title of a person's combined_credits: a cast or a crew entry.
type PersonCreditRef struct {
	ID        int64  `json:"id"`
	MediaType string `json:"media_type"` // movie, tv
}

// TotalCredits returns the number of titles in the combined credits, every title once however many
// roles the person has in it; ok is false when the credits were not asked for.
func (d PersonDetail) TotalCredits() (n int, ok bool) {
	if d.CombinedCredits == nil {
		return 0, false
	}
	seen := map[PersonCreditRef]bool{}
	for _, list := range [][]PersonCreditRef{d.CombinedCredits.Cast, d.CombinedCredits.Crew} {
		for _, c := range list {
			seen[PersonCreditRef{ID: c.ID, MediaType: c.MediaType}] = true
		}
	}
	return len(seen), true
}

// Person returns the detail of person id in lang (de-DE, en-US), with combined_credits when
// withCredits is set.
func (c *Client) Person(ctx context.Context, id int64, lang string, withCredits bool) (PersonDetail, error) {
	var d PersonDetail
	q := url.Values{"language": {lang}}
	if withCredits {
		q.Set("append_to_response", "combined_credits")
	}
	err := c.getJSON(ctx, "/person/"+strconv.FormatInt(id, 10), q, &d)
	return d, err
}

// CollectionDetail is the part of a TMDB /collection answer the collection page uses (concept 21
// O-18).
type CollectionDetail struct {
	ID       int64  `json:"id"`
	Overview string `json:"overview"`
}

// Collection returns the detail of collection id in lang (de-DE, en-US).
func (c *Client) Collection(ctx context.Context, id int64, lang string) (CollectionDetail, error) {
	var d CollectionDetail
	err := c.getJSON(ctx, "/collection/"+strconv.FormatInt(id, 10), url.Values{"language": {lang}}, &d)
	return d, err
}

// DownloadURL fetches an image (a TMDB original or a TVDB artwork) without credentials. The caller
// closes body. mediaType comes from the Content-Type of the answer.
func (c *Client) DownloadURL(ctx context.Context, rawURL string) (body io.ReadCloser, mediaType string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", fmt.Errorf("image request: %w", err)
	}
	resp, err := c.send(ctx, req)
	if err != nil {
		return nil, "", err
	}
	if err := statusError(resp, "image "+req.URL.Path); err != nil {
		return nil, "", err
	}
	mediaType, _, _ = mime.ParseMediaType(resp.Header.Get("Content-Type"))
	return limitedBody{io.LimitReader(resp.Body, maxImageBytes+1), resp.Body}, mediaType, nil
}

// DownloadCDNImage fetches the TMDB image path in size (w300, w500) from the image host without
// credentials, through the CDN limiter instead of the API limiter (people.images, ADR 0026),
// following redirects only to https on the same host (cdnRedirect). It
// reads the whole answer (at most maxImageBytes) and returns it with the media type of its
// Content-Type. A network error, a timeout, 429 after the retries and 5xx are
// model.ErrTMDBUnreachable; every other error (a 404 is ErrNotFound, another 4xx, an answer above
// maxImageBytes, a request that cannot be built) comes again the same way.
func (c *Client) DownloadCDNImage(ctx context.Context, size, path string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.imageURL(size, path), nil)
	if err != nil {
		return nil, "", fmt.Errorf("image request: %w", err)
	}
	logRequest(c.log, ProviderTMDB, req)
	hc := *c.http // the same transport and timeout; only the redirects differ
	hc.CheckRedirect = cdnRedirect
	resp, err := c.cdn.Do(ctx, &hc, req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, "", ctxErr
		}
		return nil, "", fmt.Errorf("%w: %s: %w", model.ErrTMDBUnreachable, req.URL.Path, err)
	}
	if err := statusError(resp, "image "+req.URL.Path); err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, "", ctxErr
		}
		return nil, "", fmt.Errorf("%w: read image: %w", model.ErrTMDBUnreachable, err)
	}
	if len(data) > maxImageBytes {
		return nil, "", fmt.Errorf("image larger than %d bytes", maxImageBytes)
	}
	mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	return data, mediaType, nil
}

// cdnRedirect follows a redirect of the image host only to https on the same host, at most
// maxCDNRedirects times. Any other redirect stops there: its 3xx answer is the result, an error that
// comes again the same way.
func cdnRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxCDNRedirects || req.URL.Scheme != "https" || req.URL.Host != via[0].URL.Host {
		return http.ErrUseLastResponse
	}
	return nil
}

// imageURL is the public URL of an image; it carries no secret and is stored as source_url.
func (c *Client) imageURL(size, path string) string {
	return c.imageBase + "/" + size + "/" + strings.TrimLeft(path, "/")
}

type limitedBody struct {
	io.Reader
	io.Closer
}

func (c *Client) getJSON(ctx context.Context, path string, q url.Values, out any) error {
	u := c.apiBase + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return fmt.Errorf("tmdb request %s: %w", path, err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.key)
	resp, err := c.send(ctx, req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := statusError(resp, path); err != nil {
		return err
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxJSONBytes)).Decode(out); err != nil {
		return fmt.Errorf("%w: decode %s: %w", model.ErrTMDBUnreachable, path, err)
	}
	return nil
}

// send runs req through the shared limiter. Network errors and timeouts become
// model.ErrTMDBUnreachable; a cancelled ctx stays a context error.
func (c *Client) send(ctx context.Context, req *http.Request) (*http.Response, error) {
	logRequest(c.log, ProviderTMDB, req)
	resp, err := c.limiter.Do(ctx, c.http, req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		// The *url.Error names the whole address with its query, a search term among it (rule 10):
		// only the error inside it is kept.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("%w: %s: %w", model.ErrTMDBUnreachable, req.URL.Path, err)
	}
	return resp, nil
}

// statusError maps a non-2xx answer to an error and closes the body in that case.
func statusError(resp *http.Response, what string) error {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return fmt.Errorf("%w: %s: status 401", keyRejected(ProviderTMDB), what)
	case resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("%w: %s", ErrNotFound, what)
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		return fmt.Errorf("%w: %s: status %d", model.ErrTMDBUnreachable, what, resp.StatusCode)
	default:
		return fmt.Errorf("tmdb %s: status %d", what, resp.StatusCode)
	}
}

// yearOf parses the year of a YYYY-MM-DD date.
func yearOf(date string) (int, bool) {
	if len(date) < 4 {
		return 0, false
	}
	y, err := strconv.Atoi(date[:4])
	if err != nil || y < 1800 {
		return 0, false
	}
	return y, true
}
