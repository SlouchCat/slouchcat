package live

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strconv"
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
// never reaches the provider.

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
)

// WithQueue sets the job queue of the programme load and the logo job (the button and the run
// after a sync); without it both run in the background of the service.
func WithQueue(q *jobs.Queue) Option { return func(o *options) { o.queue = q } }

// WithLogoRecoder sets what encodes a logo anew (transcode.Runner); without it no logo is fetched.
func WithLogoRecoder(r logo.Recoder) Option { return func(o *options) { o.recoder = r } }

func runLogosFetch(ctx context.Context, q *jobs.Queue, prio int) ([]int64, error) {
	id, err := q.Enqueue(ctx, jobs.NewJob{Type: JobLogosFetch, Priority: prio, IdempotencyKey: JobLogosFetch,
		Payload: []byte(`{}`), MaxAttempts: 1})
	if err != nil {
		return nil, fmt.Errorf("enqueue %s: %w", JobLogosFetch, err)
	}
	return []int64{id}, nil
}

// queueLogos queues the logo job after a sync and after channels were switched on; without a queue
// it runs in the background.
func (s *Service) queueLogos(ctx context.Context) {
	if s.o.recoder == nil || s.o.cacheDir == "" {
		return
	}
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

func (s *Service) handleLogosFetch(ctx context.Context, _ *jobs.Job) error { return s.FetchLogos(ctx) }

// FetchLogos fetches the logos that are due one after the other, one run at a time. A logo that fails is marked
// failed and tried again with the next run; the error of the run counts them, without addresses.
// Right before each logo it looks again whether the channel is still on and listed and still has
// this logo address; otherwise the logo is skipped and not marked failed.
func (s *Service) FetchLogos(ctx context.Context) error {
	if s.o.recoder == nil || s.o.cacheDir == "" {
		return nil
	}
	s.logoMu.Lock()
	defer s.logoMu.Unlock()
	rows, err := liveq.New(s.db.Read).ListLiveLogosDue(ctx)
	if err != nil {
		return fmt.Errorf("live: list logos: %w", err)
	}
	changed, failed := 0, 0
	for _, r := range rows {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !s.logoStillDue(ctx, r) {
			continue
		}
		q := liveq.New(s.db.Write)
		if err := q.SetLiveChannelLogo(ctx, liveq.SetLiveChannelLogoParams{LogoState: logoPending, LogoHash: r.LogoHash, ID: r.ID}); err != nil {
			return fmt.Errorf("live: mark logo: %w", err)
		}
		hash, err := s.fetchLogo(ctx, r)
		state := logoOK
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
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
			return fmt.Errorf("live: store logo state: %w", err)
		}
	}
	if changed > 0 {
		if err := s.reload(ctx); err != nil {
			return err
		}
	}
	if failed > 0 {
		return fmt.Errorf("live: %d channel logos not fetched", failed)
	}
	return nil
}

// logoStillDue reports whether the channel of r is still on and listed and still has the logo
// address the run read (one read per logo).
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
	// The credentials of the source never go to a logo address (K31-S-01 c).
	var secrets []string
	if r.SourceKind == model.LiveSourceXtream {
		for _, enc := range []sql.NullString{r.XtreamUserEnc, r.XtreamPassEnc} {
			if v, err := s.keys.Decrypt(enc.String); err == nil && v != "" {
				secrets = append(secrets, v)
			}
		}
	} else if r.AddressEnc.Valid {
		if a, err := s.keys.Decrypt(r.AddressEnc.String); err == nil {
			if l, ok := xtreamFromAddress(a); ok {
				secrets = append(secrets, l.user, l.pass)
			}
		}
	}
	ua := s.o.userAgent
	if r.UserAgent.Valid && r.UserAgent.String != "" {
		ua = r.UserAgent.String
	}
	// No grant opens a local address for a logo, and the global IPv6 prefixes of the home count as
	// local (plan B.7): a list names the logo addresses (security review K31).
	opts := []source.Option{source.WithUserAgent(ua), source.WithGrants(noGrants.set, s.homePrefixes)}
	h, err := source.NewHTTP(address, append(opts, s.testDial()...)...)
	if err != nil {
		return hash, err
	}
	defer h.Close()
	b, err := logo.Fetch(ctx, h.Client(), address, ua, secrets...)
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
	if version == "" || s.o.cacheDir == "" {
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
	f, err := dir.Open(logo.File(channelID, version))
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
	if r.URL.Query().Get("v") == version {
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "private, no-cache")
	}
	http.ServeContent(w, r, "live/"+strconv.FormatInt(channelID, 10)+"/logo.webp", info.ModTime(), f)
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
