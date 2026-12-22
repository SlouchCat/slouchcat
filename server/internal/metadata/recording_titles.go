package metadata

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// The metadata of the TV recordings (concept 32 package 5a, section 10, K32-T-41): package recording
// asks, this file answers, and nothing here is stored in a table. The search, the details of a film
// or a series, the episodes of a season and the images use the TMDB provider of the library with
// its key, its limiter and its guard (the image host only, redirects only to https on the same host);
// IMDb ids come only from TMDB's mapping. The answers are kept in memory for recordingCacheTTL, so
// the job recording.match asks once per search key and the manual correction does not ask again for
// the same page. Nothing here writes items, the titles outside the library (external_titles) or any
// other table of the library: package recording writes the result into its own tables.
//
// The images of a recording are fetched on their first request (OpenRecordingImage), scaled like the
// images of the titles outside the library into <cache>/recordings/<hash of the TMDB path>/, so an
// image that many recordings name lies there once (K32-T-43). The TMDB path is the handle package
// recording stores; it never leaves the server. PruneRecordingImages removes the folders no
// recording names any more (the daily upkeep of package recording).

const (
	// recordingCacheTTL is how long a search, a title and a season stay in memory.
	recordingCacheTTL = 10 * time.Minute
	// recordingImagesDir is the folder of the images of the recordings below the cache.
	recordingImagesDir = "recordings"
)

// RecordingText is the title (or episode title) and the overview in one text language.
type RecordingText struct {
	Title    string `json:"title,omitempty"`
	Overview string `json:"overview,omitempty"`
}

// RecordingTitle is a film or a series as the recordings keep it (section 10.3). Poster and
// Backdrop are TMDB paths, the handles of OpenRecordingImage ("" = none).
type RecordingTitle struct {
	Media          string // MediaMovie or MediaShow
	TMDBID         int64
	TVDBID         int64  // 0 = unknown
	IMDBID         string // "" = unknown
	OriginalTitle  string
	Year           int // 0 = unknown
	Texts          map[string]RecordingText
	Genres         []ExternalGenre
	Cast           []string
	Certifications map[string]string // rating country -> certificate as delivered
	MinAge         *int              // nil = unknown (counts as 18)
	Poster         string
	Backdrop       string
	Seasons        []int // a series: the numbers of its seasons with episodes, specials (0) left out
}

// RecordingEpisode is one episode of a season; Still is the TMDB path of its image ("" = none).
type RecordingEpisode struct {
	Season, Number int
	Texts          map[string]RecordingText
	Still          string
}

// ttlCache keeps values per key for recordingCacheTTL.
type ttlCache[V any] struct {
	mu      sync.Mutex
	entries map[string]ttlEntry[V]
}

type ttlEntry[V any] struct {
	v  V
	at time.Time
}

func (c *ttlCache[V]) get(key string, now time.Time) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok || now.Sub(e.at) >= recordingCacheTTL {
		var zero V
		return zero, false
	}
	return e.v, true
}

func (c *ttlCache[V]) put(key string, v V, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]ttlEntry[V]{}
	}
	for k, e := range c.entries { // the old ones go on every write; the map stays small
		if now.Sub(e.at) >= recordingCacheTTL {
			delete(c.entries, k)
		}
	}
	c.entries[key] = ttlEntry[V]{v: v, at: now}
}

// recordingCaches are the answers kept for the recordings.
type recordingCaches struct {
	search  ttlCache[recordingSearch]
	titles  ttlCache[RecordingTitle]
	seasons ttlCache[[]RecordingEpisode]
}

// recordingError maps an error of the TMDB provider to the errors of the model.
func recordingError(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return model.ErrNotFound
	case errors.Is(err, errNotConfigured):
		return model.ErrProviderNotConfigured
	}
	return err
}

// recordingLangs are the text languages of the server's default ("en" without one).
func (s *Service) recordingLangs(ctx context.Context) ([]string, error) {
	st, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	if len(st.TextLangs) == 0 {
		return []string{"en"}, nil
	}
	return st.TextLangs, nil
}

// SearchRecordingTitles asks TMDB for films (media movie), series (show) or both (""), films first,
// in the first text language of the server, so the hits carry the titles a programme of that
// language has (section 10.2), with the original titles and the years. It answers
// model.ErrProviderNotConfigured without a TMDB key, model.ErrTMDBKeyInvalid and
// model.ErrTMDBUnreachable as TMDB answered.
func (s *Service) SearchRecordingTitles(ctx context.Context, media, query string) ([]ExternalHit, error) {
	hits, _, err := s.searchRecordings(ctx, media, query, 1)
	return hits, err
}

// recordingMatchPages is how many pages of results SearchRecordingMatches reads at most.
const recordingMatchPages = 3

// SearchRecordingMatches is SearchRecordingTitles for the automatic match: it reads the further
// pages of the results too, up to recordingMatchPages, so a second candidate with the same title on a
// later page is seen (K32-T-42). complete is false when TMDB has more pages than that: the match
// then counts no candidate as unique.
func (s *Service) SearchRecordingMatches(ctx context.Context, media, query string) (hits []ExternalHit, complete bool, err error) {
	return s.searchRecordings(ctx, media, query, recordingMatchPages)
}

// recordingSearch is what the cache keeps of a search: the hits and whether they are all.
type recordingSearch struct {
	hits     []ExternalHit
	complete bool
}

func (s *Service) searchRecordings(ctx context.Context, media, query string, pages int) ([]ExternalHit, bool, error) {
	query = strings.Join(strings.Fields(query), " ")
	langs, err := s.recordingLangs(ctx)
	if err != nil {
		return nil, false, err
	}
	lang := tmdbLang(langs[0])
	key := fmt.Sprintf("%s\x00%s\x00%d\x00%s", media, lang, pages, strings.ToLower(query))
	if r, ok := s.recording.search.get(key, s.now()); ok {
		return r.hits, r.complete, nil
	}
	c, err := s.tmdb.keyed(ctx)
	if err != nil {
		return nil, false, recordingError(err)
	}
	hits, complete := []ExternalHit{}, true
	for _, m := range []string{MediaMovie, MediaShow} {
		if media != "" && media != m {
			continue
		}
		kind := "movie"
		if m == MediaShow {
			kind = "tv"
		}
		for n := 1; ; n++ {
			rs, total, err := c.SearchPage(ctx, kind, query, lang, nil, s.tmdb.adult(ctx), n)
			if err != nil {
				return nil, false, recordingError(err)
			}
			for _, r := range rs {
				h := ExternalHit{Media: m, TMDBID: r.ID, Title: r.Title, OriginalTitle: r.OriginalTitle, Year: hitYear(r.ReleaseDate)}
				if m == MediaShow {
					h.Title, h.OriginalTitle, h.Year = r.Name, r.OriginalName, hitYear(r.FirstAirDate)
				}
				if h.TMDBID > 0 {
					hits = append(hits, h)
				}
			}
			if n >= total || len(rs) == 0 {
				break
			}
			if n == pages {
				complete = false
				break
			}
		}
	}
	s.recording.search.put(key, recordingSearch{hits: hits, complete: complete}, s.now())
	return hits, complete, nil
}

// RecordingTitle reads a film or a series from TMDB in every text language of the server: texts,
// genres, the first cast members, the certifications and the minimum age from them (ADR 0034, the
// rating country first), the ids, the TMDB paths of poster and backdrop and, for a series, the
// numbers of its seasons. model.ErrNotFound for a title TMDB does not know; the errors of
// SearchRecordingTitles otherwise.
func (s *Service) RecordingTitle(ctx context.Context, media string, tmdbID int64) (RecordingTitle, error) {
	if !validExternal(media, tmdbID) {
		return RecordingTitle{}, model.ErrNotFound
	}
	st, err := s.Settings(ctx)
	if err != nil {
		return RecordingTitle{}, err
	}
	// MinAge depends on the rating country: a title read for another country is read again.
	key := externalKey(media, tmdbID) + "\x00" + st.RatingCountry
	if t, ok := s.recording.titles.get(key, s.now()); ok {
		return t, nil
	}
	c, err := s.tmdb.keyed(ctx)
	if err != nil {
		return RecordingTitle{}, recordingError(err)
	}
	langs, err := s.recordingLangs(ctx)
	if err != nil {
		return RecordingTitle{}, err
	}
	imageLangs := primaryLanguages(langs)
	t := RecordingTitle{Media: media, TMDBID: tmdbID, Texts: map[string]RecordingText{}, Cast: []string{}, Genres: []ExternalGenre{}}
	genres := map[int64]*ExternalGenre{}
	var order []int64
	addGenres := func(lang string, list []Genre) {
		for _, g := range list {
			if g.ID <= 0 || g.Name == "" {
				continue
			}
			if genres[g.ID] == nil {
				genres[g.ID] = &ExternalGenre{ID: g.ID, Names: map[string]string{}}
				order = append(order, g.ID)
			}
			genres[g.ID].Names[lang] = g.Name
		}
	}
	addText := func(lang, title, overview string) {
		if title = strings.TrimSpace(title); title != "" {
			t.Texts[lang] = RecordingText{Title: title, Overview: strings.TrimSpace(overview)}
		}
	}
	var credits Credits
	var imgs Images
	var poster, backdrop, date string
	if media == MediaMovie {
		var main Movie
		for i, l := range langs {
			var il []string
			if i == 0 {
				il = imageLangs
			}
			m, err := c.Movie(ctx, tmdbID, tmdbLang(l), il)
			if err != nil {
				return RecordingTitle{}, recordingError(err)
			}
			if i == 0 {
				main = m
			}
			addText(l, m.Title, m.Overview)
			addGenres(l, m.Genres)
		}
		t.Certifications = releaseCertifications(main.ReleaseDates)
		t.IMDBID, t.OriginalTitle = strings.TrimSpace(main.IMDBID), strings.TrimSpace(main.OriginalTitle)
		credits, imgs, poster, backdrop, date = main.Credits, main.Images, main.PosterPath, main.BackdropPath, main.ReleaseDate
	} else {
		var main TV
		for i, l := range langs {
			var il []string
			if i == 0 {
				il = imageLangs
			}
			tv, err := c.TV(ctx, tmdbID, tmdbLang(l), il)
			if err != nil {
				return RecordingTitle{}, recordingError(err)
			}
			if i == 0 {
				main = tv
			}
			addText(l, tv.Name, tv.Overview)
			addGenres(l, tv.Genres)
		}
		t.Certifications = tvCertifications(main)
		t.IMDBID, t.OriginalTitle = strings.TrimSpace(main.ExternalIDs.IMDBID), strings.TrimSpace(main.OriginalName)
		t.TVDBID = max(main.ExternalIDs.TVDBID, 0)
		credits, imgs, poster, backdrop, date = main.Credits, main.Images, main.PosterPath, main.BackdropPath, main.FirstAirDate
		for _, se := range main.Seasons {
			if se.SeasonNumber > 0 && se.EpisodeCount > 0 && !slices.Contains(t.Seasons, se.SeasonNumber) {
				t.Seasons = append(t.Seasons, se.SeasonNumber)
			}
		}
		slices.Sort(t.Seasons)
	}
	if t.Certifications == nil {
		t.Certifications = map[string]string{}
	}
	t.MinAge, _ = ageFromCertifications(t.Certifications, st.RatingCountry)
	t.Year = hitYear(validDate(date))
	for _, id := range order {
		t.Genres = append(t.Genres, *genres[id])
	}
	for _, m := range credits.Cast {
		if name := strings.TrimSpace(m.Name); name != "" && len(t.Cast) < maxCast {
			t.Cast = append(t.Cast, name)
		}
	}
	t.Poster = pickExternalImage(imgs.Posters, imageLangs, poster, false)
	t.Backdrop = pickExternalImage(imgs.Backdrops, imageLangs, backdrop, true)
	s.recording.titles.put(key, t, s.now())
	return t, nil
}

// RecordingSeason reads the episodes of season n of a series in every text language of the server,
// by number, with the TMDB path of each still. model.ErrNotFound when TMDB has no such season.
func (s *Service) RecordingSeason(ctx context.Context, tmdbID int64, n int) ([]RecordingEpisode, error) {
	if tmdbID <= 0 || n <= 0 {
		return nil, model.ErrNotFound
	}
	key := fmt.Sprintf("%d:%d", tmdbID, n)
	if eps, ok := s.recording.seasons.get(key, s.now()); ok {
		return eps, nil
	}
	c, err := s.tmdb.keyed(ctx)
	if err != nil {
		return nil, recordingError(err)
	}
	langs, err := s.recordingLangs(ctx)
	if err != nil {
		return nil, err
	}
	var out []RecordingEpisode
	at := map[int]int{}
	for _, l := range langs {
		season, err := c.TVSeason(ctx, tmdbID, n, tmdbLang(l), nil)
		if err != nil {
			return nil, recordingError(err)
		}
		for _, e := range season.Episodes {
			if e.EpisodeNumber <= 0 {
				continue
			}
			i, ok := at[e.EpisodeNumber]
			if !ok {
				i = len(out)
				at[e.EpisodeNumber] = i
				out = append(out, RecordingEpisode{Season: n, Number: e.EpisodeNumber, Texts: map[string]RecordingText{}})
			}
			if out[i].Still == "" && tmdbImagePath(e.StillPath) {
				out[i].Still = e.StillPath
			}
			if name := strings.TrimSpace(e.Name); name != "" {
				out[i].Texts[l] = RecordingText{Title: name, Overview: strings.TrimSpace(e.Overview)}
			}
		}
	}
	s.recording.seasons.put(key, out, s.now())
	return out, nil
}

// RecordingAge is the minimum age of the certifications in the rating country of the server and
// the order of ADR 0034; nil when none is known (counts as 18). No TMDB request.
func (s *Service) RecordingAge(ctx context.Context, certs map[string]string) (*int, error) {
	st, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	age, _ := ageFromCertifications(certs, st.RatingCountry)
	return age, nil
}

// RecordingImageKind reports whether kind and size name an image of a recording: a poster in the
// sizes of a poster, a backdrop or the still of an episode in the sizes of a backdrop.
func RecordingImageKind(kind, size string) bool {
	switch kind {
	case "poster", "backdrop":
		return ExternalImageSize(kind, size)
	case "still":
		return ExternalImageSize("backdrop", size)
	}
	return false
}

// recordingImageFolder is the folder of the images of a TMDB path below the cache.
func recordingImageFolder(src string) string {
	sum := sha256.Sum256([]byte(src))
	return recordingImagesDir + "/" + hex.EncodeToString(sum[:16])
}

// OpenRecordingImage opens the image of the TMDB path src as kind (poster, backdrop, still) in size:
// the WebP with preferWebP, else the JPEG; a size the original was too small for falls back to the
// widest stored one. It fetches and scales the image on its first request through the guarded image
// download. model.ErrNotFound for an unknown kind or size, a path that is none and an image TMDB
// refuses; model.ErrTMDBUnreachable when the download failed for now. It checks no profile: package
// recording asks the visibility of the recording first (404 otherwise).
func (s *Service) OpenRecordingImage(ctx context.Context, src, kind, size string, preferWebP bool) (model.StreamSource, error) {
	if !RecordingImageKind(kind, size) || !tmdbImagePath(src) {
		return model.StreamSource{}, model.ErrNotFound
	}
	if s.cacheE != nil {
		return model.StreamSource{}, s.cacheE
	}
	scale := kind
	if kind == "still" {
		scale = "backdrop" // a still is scaled and named like a backdrop: one file per path
	}
	format, ext := FallbackFormat(scale), "jpg"
	if preferWebP {
		format, ext = string(transcode.ImageWebP), "webp"
	}
	root, err := paths.Open(s.cache)
	if err != nil {
		return model.StreamSource{}, fmt.Errorf("open cache: %w", err)
	}
	defer root.Close()
	dir := recordingImageFolder(src)
	rel := s.recordingImageFile(root, dir, scale, size, ext)
	if rel == "" {
		if err := s.fetchRecordingImage(ctx, root, dir, scale, src); err != nil {
			return model.StreamSource{}, err
		}
		if rel = s.recordingImageFile(root, dir, scale, size, ext); rel == "" {
			return model.StreamSource{}, model.ErrNotFound
		}
	}
	f, err := root.Open(rel)
	if err != nil {
		return model.StreamSource{}, fmt.Errorf("open recording image: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return model.StreamSource{}, fmt.Errorf("stat recording image: %w", err)
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		_ = f.Close()
		return model.StreamSource{}, fmt.Errorf("read recording image: %w", err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		_ = f.Close()
		return model.StreamSource{}, fmt.Errorf("read recording image: %w", err)
	}
	mediaType := "image/jpeg"
	if format == string(transcode.ImageWebP) {
		mediaType = "image/webp"
	}
	return model.StreamSource{File: f, MediaType: mediaType, Size: info.Size(), ModTime: info.ModTime(), Name: rel,
		ETag: `"` + hex.EncodeToString(h.Sum(nil)[:16]) + `"`}, nil
}

// recordingImageFile returns the stored file of size in the format ext, else the widest stored one
// of the format; "" when none is stored.
func (s *Service) recordingImageFile(root *os.Root, dir, kind, size, ext string) string {
	exists := rootExists(root)
	if rel := dir + "/" + kind + "-" + size + "." + ext; exists(rel) {
		return rel
	}
	widths := imageWidths[kind]
	for i := len(widths) - 1; i >= 0; i-- {
		if rel := dir + "/" + kind + "-" + sizeName(widths[i]) + "." + ext; exists(rel) {
			return rel
		}
	}
	return ""
}

// fetchRecordingImage downloads the TMDB original of src and stores its sizes below dir; one caller
// per path at a time. An image TMDB refuses is not asked for again for externalMissAge.
func (s *Service) fetchRecordingImage(ctx context.Context, root *os.Root, dir, kind, src string) error {
	release, err := s.lockItemImages(ctx, dir)
	if err != nil {
		return err
	}
	defer release()
	if s.recordingImageFile(root, dir, kind, sizeName(imageWidths[kind][0]), "jpg") != "" {
		return nil // another request stored them meanwhile
	}
	missKey := recordingImagesDir + ":" + src
	if s.externalMissed(missKey) {
		return model.ErrNotFound
	}
	data, _, err := s.client.DownloadCDNImage(ctx, originalSize, src)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if errors.Is(err, model.ErrTMDBUnreachable) {
			return err
		}
		s.externalMiss(missKey) // a 4xx, too large: the same answer next time
		return model.ErrNotFound
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		s.externalMiss(missKey)
		return model.ErrNotFound
	}
	if _, err := s.scaleExternal(ctx, root, dir, kind, data, cfg.Width, format); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if errors.Is(err, transcode.ErrImageExit) {
			s.externalMiss(missKey)
			return model.ErrNotFound
		}
		return err
	}
	return nil
}

// PruneRecordingImages removes the image folders of the recordings whose TMDB path keep does not
// name and returns how many went. The folders are listed before keep is asked, so a folder made
// meanwhile is never taken for an unused one.
func (s *Service) PruneRecordingImages(ctx context.Context, keep func(ctx context.Context) ([]string, error)) (int, error) {
	if s.cacheE != nil {
		return 0, s.cacheE
	}
	names, err := paths.ReadDirNames(s.cache, recordingImagesDir, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("list recording images: %w", err)
	}
	used, err := keep(ctx)
	if err != nil {
		return 0, err
	}
	kept := make(map[string]bool, len(used))
	for _, src := range used {
		kept[recordingImageFolder(src)] = true
	}
	root, err := paths.Open(s.cache)
	if err != nil {
		return 0, fmt.Errorf("open cache: %w", err)
	}
	defer root.Close()
	removed := 0
	for _, name := range names {
		dir := recordingImagesDir + "/" + name
		if kept[dir] || ctx.Err() != nil {
			continue
		}
		release, err := s.lockItemImages(ctx, dir)
		if err != nil {
			return removed, err
		}
		err = root.RemoveAll(dir) //nolint:forbidigo // the cache root (images of the recordings), never a library root (ADR 0032)
		release()
		if err != nil {
			return removed, fmt.Errorf("remove recording image folder: %w", err)
		}
		removed++
	}
	return removed, ctx.Err()
}

// OnRatingCountryChanged sets what runs after the rating country changed and the titles outside
// the library computed their ages again: the recordings compute theirs from their stored
// certifications (concept 32 section 9.3). The server sets it once, before the first request.
func (s *Service) OnRatingCountryChanged(fn func(ctx context.Context) error) {
	s.ratingCountryChanged = fn
}
