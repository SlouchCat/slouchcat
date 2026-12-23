package live

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live/logo"
	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Channel logos (concept 31 section 10.3, K31-S-05): the job live.logos.fetch fetches the logo
// address of a channel through the plain guarded client (no grants, no credentials, no slot),
// encodes it anew as a WebP in the logo's own proportion below the cache and versions it by the
// SHA-256 of the source marked with the form of the file (logo_hash, plan B.27, logo.Hash). A logo
// stored in the square form of before package 13 is due again: the next run fetches its source and
// encodes it anew; until then it is served as it was. A viewer's request only reads the cache; it
// never reaches the provider. The logos of the entries of a channel list the administration shows
// before the choice are apart from this (entrylogos.go).

// JobLogosFetch fetches the logos of the channels that have none yet.
const JobLogosFetch = "live.logos.fetch"

const (
	// logoOK and the other values are live_channels.logo_state.
	logoOK      = "ok"
	logoPending = "pending"
	logoFailed  = "failed"
	// logosEvery is the default interval of the logo job; a sync queues it as well.
	logosEvery = 24 * time.Hour
	// logosPriority is below the sync: logos are decoration.
	logosPriority = 3
	// logoPortion is how many logos one job of live.logos.fetch fetches before it queues the rest
	// as a new job (a minute or so at most), so other jobs of the general pool get the worker.
	logoPortion = 100
)

// WithQueue sets the job queue of the programme load and the logo job (the button and the run
// after a sync); without it both run in the background of the service.
func WithQueue(q *jobs.Queue) Option { return func(o *options) { o.queue = q } }

// WithLogoRecoder sets what encodes a logo anew (transcode.Runner); without it no logo is fetched.
func WithLogoRecoder(r logo.Recoder) Option { return func(o *options) { o.recoder = r } }

func runLogosFetch(ctx context.Context, q *jobs.Queue, prio int) ([]int64, error) {
	id, err := enqueueLogos(ctx, q, prio, logosPayload{})
	if err != nil {
		return nil, err
	}
	return []int64{id}, nil
}

// logosPayload is where a portion of the logo job starts: after the channel id After (0: from the
// first channel); Failed counts the logos the earlier portions of the run could not fetch, so the
// run fails once, at its last portion.
type logosPayload struct {
	After  int64 `json:"after,omitempty"`
	Failed int   `json:"failed,omitempty"`
}

func enqueueLogos(ctx context.Context, q *jobs.Queue, prio int, p logosPayload) (int64, error) {
	payload, err := json.Marshal(p)
	if err != nil {
		return 0, fmt.Errorf("payload %s: %w", JobLogosFetch, err)
	}
	id, err := q.Enqueue(ctx, jobs.NewJob{Type: JobLogosFetch, Priority: prio, IdempotencyKey: JobLogosFetch,
		Payload: payload, MaxAttempts: 1})
	if err != nil {
		return 0, fmt.Errorf("enqueue %s: %w", JobLogosFetch, err)
	}
	return id, nil
}

// queueLogos queues the logo job after a sync and after channels were switched on; a run that waits
// or runs already starts its next portion from the first channel again (logosFromStart), so a
// channel switched on behind its position is not left for the next day. Without a queue it runs in
// the background.
func (s *Service) queueLogos(ctx context.Context) {
	if s.o.recoder == nil || s.o.cacheDir == "" {
		return
	}
	s.logosFromStart.Store(true)
	if s.o.queue != nil {
		if _, err := runLogosFetch(ctx, s.o.queue, logosPriority); err != nil {
			s.log.WarnContext(ctx, "live logo job not queued", "err", err)
		}
		return
	}
	s.bg.Go(func() {
		if err := s.FetchLogos(context.WithoutCancel(ctx)); err != nil {
			s.log.WarnContext(ctx, "live logos", "err", err)
		}
	})
}

// handleLogosFetch runs one portion of the logo job (at most logoPortion logos) and queues the
// next portion as a new job, so a job that waits meanwhile, such as a programme load, gets the
// worker in between (a running job is never interrupted).
func (s *Service) handleLogosFetch(ctx context.Context, j *jobs.Job) error {
	var p logosPayload
	if j != nil && len(j.Payload) > 0 {
		_ = json.Unmarshal(j.Payload, &p) // written by enqueueLogos; an unreadable one starts from the first
	}
	if s.logosFromStart.Swap(false) {
		p.After = 0
	}
	next, more, failed, err := s.fetchLogoPortion(ctx, p.After)
	if err != nil {
		return err
	}
	if s.logosFromStart.Swap(false) {
		next, more = 0, true
	}
	if more && s.o.queue != nil && j != nil {
		// The next portion under the same key: this job gives the key up first.
		if _, err := s.o.queue.ReleaseRunningKey(ctx, j.ID, j.Payload); err != nil {
			return fmt.Errorf("live: %w", err)
		}
		if _, err := enqueueLogos(context.WithoutCancel(ctx), s.o.queue, logosPriority, logosPayload{After: next, Failed: p.Failed + failed}); err != nil {
			return fmt.Errorf("live: %w", err)
		}
		return nil
	}
	if failed += p.Failed; failed > 0 {
		return fmt.Errorf("live: %d channel logos not fetched", failed)
	}
	return nil
}

// FetchLogos fetches every logo that is due, portion by portion, one run at a time. A logo that
// fails is marked failed and tried again with the next run; the error of the run counts them,
// without addresses.
func (s *Service) FetchLogos(ctx context.Context) error {
	var after int64
	failed := 0
	for {
		next, more, f, err := s.fetchLogoPortion(ctx, after)
		if err != nil {
			return err
		}
		failed += f
		if !more {
			break
		}
		after = next
	}
	if failed > 0 {
		return fmt.Errorf("live: %d channel logos not fetched", failed)
	}
	return nil
}

// fetchLogoPortion fetches the due logos of at most logoPortion channels after the id after, one
// after the other. Right before each it looks again whether the channel is still on and listed and
// still has this logo address; otherwise the logo is skipped and not marked failed. It returns the
// last id it read, whether more may follow, and how many failed.
func (s *Service) fetchLogoPortion(ctx context.Context, after int64) (next int64, more bool, failed int, err error) {
	if s.o.recoder == nil || s.o.cacheDir == "" {
		return 0, false, 0, nil
	}
	s.logoMu.Lock()
	defer s.logoMu.Unlock()
	portion := s.logoPortion
	if portion <= 0 {
		portion = logoPortion
	}
	rows, err := liveq.New(s.db.Read).ListLiveLogosDue(ctx, liveq.ListLiveLogosDueParams{After: after, Max: int64(portion)})
	if err != nil {
		return 0, false, 0, fmt.Errorf("live: list logos: %w", err)
	}
	changed := 0
	for _, r := range rows {
		if ctx.Err() != nil {
			return 0, false, 0, ctx.Err()
		}
		next = r.ID
		if !s.logoStillDue(ctx, r) {
			continue
		}
		q := liveq.New(s.db.Write)
		if err := q.SetLiveChannelLogo(ctx, liveq.SetLiveChannelLogoParams{LogoState: logoPending, LogoHash: r.LogoHash, ID: r.ID}); err != nil {
			return 0, false, 0, fmt.Errorf("live: mark logo: %w", err)
		}
		hash, err := s.fetchLogo(ctx, r)
		state := logoOK
		if err != nil {
			if ctx.Err() != nil {
				return 0, false, 0, ctx.Err()
			}
			state, hash = logoFailed, r.LogoHash
			if r.LogoState == logoOK {
				state = logoOK // a square logo not encoded anew stays as it was, tried again next run
			}
			failed++
		} else {
			changed++
		}
		if err := q.SetLiveChannelLogo(context.WithoutCancel(ctx), liveq.SetLiveChannelLogoParams{LogoState: state, LogoHash: hash,
			ID: r.ID}); err != nil {
			return 0, false, 0, fmt.Errorf("live: store logo state: %w", err)
		}
	}
	if changed > 0 {
		if err := s.reloadCatalog(ctx); err != nil { // logo states are not in the channel list
			return 0, false, 0, err
		}
	}
	return next, len(rows) == portion, failed, nil
}

// logoStillDue reports whether the channel of r is still on and listed and still has the logo
// address the portion read (one read per logo).
func (s *Service) logoStillDue(ctx context.Context, r liveq.ListLiveLogosDueRow) bool {
	enc, err := liveq.New(s.db.Read).GetLiveLogoAddress(ctx, r.ID)
	if err != nil || !enc.Valid {
		return false // switched off, missing or gone (or unreadable: the next run looks again)
	}
	if enc.String == r.LogoUrlEnc.String {
		return true
	}
	now, err1 := s.keys.Decrypt(enc.String)
	was, err2 := s.keys.Decrypt(r.LogoUrlEnc.String)
	return err1 == nil && err2 == nil && now == was
}

// fetchLogo fetches and stores the logo of one channel; the hash of the stored source.
func (s *Service) fetchLogo(ctx context.Context, r liveq.ListLiveLogosDueRow) (hash sql.NullString, err error) {
	address, err := s.keys.Decrypt(r.LogoUrlEnc.String)
	if err != nil {
		return hash, fmt.Errorf("open logo address: %w", err)
	}
	b, err := s.getLogo(ctx, address, logoOrigin{kind: r.SourceKind, addressEnc: r.AddressEnc, userEnc: r.XtreamUserEnc,
		passEnc: r.XtreamPassEnc, userAgent: r.UserAgent})
	if err != nil {
		return hash, err
	}
	if logo.Hash(b) == r.LogoHash.String && logo.Stored(s.o.cacheDir, r.ID, r.LogoHash.String) {
		return r.LogoHash, nil // the same logo in the current form: nothing to encode
	}
	got, err := logo.Store(ctx, s.o.recoder, s.o.cacheDir, r.ID, b)
	if err != nil {
		return hash, err
	}
	return nullString(got), nil
}

// logoOrigin is what a logo address needs of its source: the credentials that must not go to it and
// the User-Agent.
type logoOrigin struct {
	kind                                    string
	addressEnc, userEnc, passEnc, userAgent sql.NullString
}

// getLogo fetches the logo at address through the plain guarded client, checked by its content.
func (s *Service) getLogo(ctx context.Context, address string, r logoOrigin) ([]byte, error) {
	// The credentials of the source never go to a logo address (K31-S-01 c).
	var secrets []string
	if r.kind == model.LiveSourceXtream {
		for _, enc := range []sql.NullString{r.userEnc, r.passEnc} {
			if v, err := s.keys.Decrypt(enc.String); err == nil && v != "" {
				secrets = append(secrets, v)
			}
		}
	} else if r.addressEnc.Valid {
		if a, err := s.keys.Decrypt(r.addressEnc.String); err == nil {
			if l, ok := xtreamFromAddress(a); ok {
				secrets = append(secrets, l.user, l.pass)
			}
		}
	}
	ua := s.o.userAgent
	if r.userAgent.Valid && r.userAgent.String != "" {
		ua = r.userAgent.String
	}
	// No grant opens a local address for a logo, and the global IPv6 prefixes of the home count as
	// local (plan B.7): a list names the logo addresses (security review K31).
	opts := []source.Option{source.WithUserAgent(ua), source.WithGrants(noGrants.set, s.homePrefixes)}
	h, err := source.NewHTTP(address, append(opts, s.testDial()...)...)
	if err != nil {
		return nil, err
	}
	defer h.Close()
	return logo.Fetch(ctx, h.Client(), address, ua, secrets...)
}

// ServeLogo answers getLiveChannelLogo from the cache, checked like the stream (404 when the
// profile may not watch the channel, it is «Nur im Heimnetz» and the device away, or it has no logo).
func (s *Service) ServeLogo(w http.ResponseWriter, r *http.Request, session model.Session, channelID int64) error {
	c, err := s.visibleChannel(r, session, channelID)
	if err != nil {
		return err
	}
	return s.serveLogo(w, r, channelID, c.LogoVersion)
}

// ServeAdminLogo answers getAdminLiveChannelLogo from the cache: any channel of the catalog,
// without the rights of the profile and the place of the device (the page «Streams», 11.6).
func (s *Service) ServeAdminLogo(w http.ResponseWriter, r *http.Request, channelID int64) error {
	c := s.channelOf(channelID)
	if c == nil {
		return model.ErrNotFound
	}
	return s.serveLogo(w, r, channelID, c.logo)
}

// serveLogo serves the cached logo of version of the channel; model.ErrNotFound without one.
func (s *Service) serveLogo(w http.ResponseWriter, r *http.Request, channelID int64, version string) error {
	if version == "" {
		return model.ErrNotFound
	}
	control := "private, no-cache"
	if r.URL.Query().Get("v") == version {
		control = "private, max-age=31536000, immutable"
	}
	return s.serveLogoFile(w, r, logo.File(channelID, version), version, control)
}

// serveLogoFile serves the logo rel below the cache with version as its ETag; model.ErrNotFound without
// the file.
func (s *Service) serveLogoFile(w http.ResponseWriter, r *http.Request, rel, version, cacheControl string) error {
	if s.o.cacheDir == "" {
		return model.ErrNotFound
	}
	root, err := paths.NewRoot(s.o.cacheDir)
	if err != nil {
		return fmt.Errorf("live: logo cache: %w", err)
	}
	dir, err := paths.Open(root)
	if err != nil {
		return fmt.Errorf("live: logo cache: %w", err)
	}
	defer dir.Close()
	f, err := dir.Open(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return model.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("live: open logo: %w", err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("live: stat logo: %w", err)
	}
	w.Header().Set("Content-Type", logo.MediaType)
	w.Header().Set("ETag", `"`+version+`"`)
	w.Header().Set("Cache-Control", cacheControl)
	http.ServeContent(w, r, "logo.webp", info.ModTime(), f)
	return nil
}

// visibleChannel returns the channel of the profile's list as the device at the place of r sees
// it, model.ErrNotFound otherwise.
func (s *Service) visibleChannel(r *http.Request, session model.Session, channelID int64) (model.LiveChannel, error) {
	if !mayWatch(session) {
		return model.LiveChannel{}, model.ErrNotFound
	}
	for _, c := range s.seenFrom(r) {
		if c.ID == channelID {
			return c, nil
		}
	}
	return model.LiveChannel{}, model.ErrNotFound
}
