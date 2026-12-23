package live

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/logo"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Logos before the choice (concept 34, section 4.2): a source has thousands of entries, so the server
// fetches the logo of one when the administration shows it, never ahead and never for a viewer. The
// fetch is that of the logo job (getLogo); its results are a cache on the disk (logo.EntryFile) and,
// for an hour, the failures in memory.

const (
	// entryLogoFetches is how many entry logos are fetched at a time.
	entryLogoFetches = 4
	// entryLogoFailed is how long a failed fetch is not repeated.
	entryLogoFailed = time.Hour
	// entryLogoFailedMax bounds the failures in memory: beyond it the expired ones go, then all.
	entryLogoFailedMax = 50_000
	// entryLogoLimit is the most the files hold.
	entryLogoLimit = 200 << 20
	// entryLogoControl: the browser keeps the logo but asks each time (ETag, 304): the address of an
	// entry may change with a sync, and the id of a deleted entry may come back for another one.
	entryLogoControl = "private, no-cache"
)

// entryLogos are the fetches of entry logos under way and what they left in memory.
type entryLogos struct {
	mu      sync.Mutex
	stopped bool
	flights map[string]*logoFlight // by the file of the logo
	failed  map[string]time.Time   // by the file of the logo: when it may be tried again
	slots   chan struct{}
	// size is what the folder holds, -1 before it was read; limit overrides entryLogoLimit in the tests.
	size, limit int64
}

// logoFlight is one fetch and the requests that wait for it. While it waits for a slot it ends with the
// last of them, so a page scrolled on does not fetch what nobody sees; once it runs it ends by itself
// and leaves its logo in the cache.
type logoFlight struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiting int
	running bool
	ok      bool // set before done is closed
}

// stop ends every fetch and refuses new ones.
func (l *entryLogos) stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stopped = true
	for _, f := range l.flights {
		f.cancel()
	}
}

// ServeEntryLogo answers getAdminLiveEntryLogo: the logo of an entry from the cache of the entry logos,
// else fetched now through the guarded fetch of the logo job (logo.Fetch: no grants, no credentials of
// the source, encoded anew), at most four at a time; requests for the same logo share one fetch. A
// failed fetch is not repeated for an hour. The cache is a folder of its own with an upper limit, the
// oldest go first; nothing is stored in the database and no address is logged. model.ErrNotFound for an
// unknown entry, one without a logo and a logo that cannot be fetched.
func (s *Service) ServeEntryLogo(w http.ResponseWriter, r *http.Request, entryID int64) error {
	src, err := liveq.New(s.db.Read).GetLiveEntryLogoSource(r.Context(), entryID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !src.LogoUrlEnc.Valid) {
		return model.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("live: entry logo: %w", err)
	}
	address, err := s.keys.Decrypt(src.LogoUrlEnc.String)
	if err != nil {
		return model.ErrNotFound // unreadable until the next sync writes it again
	}
	file := logo.EntryFile(address)
	version := strings.TrimSuffix(filepath.Base(file), ".webp")
	if err := s.serveLogoFile(w, r, file, version, entryLogoControl); !errors.Is(err, model.ErrNotFound) {
		return err
	}
	if s.o.recoder == nil || s.o.cacheDir == "" || !s.waitEntryLogo(r.Context(), file, func(ctx context.Context) error {
		b, err := s.getLogo(ctx, address, logoOrigin{kind: src.SourceKind, addressEnc: src.AddressEnc, userEnc: src.XtreamUserEnc,
			passEnc: src.XtreamPassEnc, userAgent: src.UserAgent})
		if err != nil {
			return err
		}
		size, err := logo.StoreEntry(ctx, s.o.recoder, s.o.cacheDir, address, b)
		if err != nil {
			return err
		}
		s.countEntryLogo(size)
		return nil
	}) {
		return model.ErrNotFound
	}
	return s.serveLogoFile(w, r, file, version, entryLogoControl)
}

// waitEntryLogo runs fetch for the logo file, or waits for the fetch of it under way; false when it
// failed, failed within the last hour, or ctx ended.
func (s *Service) waitEntryLogo(ctx context.Context, file string, fetch func(context.Context) error) bool {
	l := &s.entryLogos
	l.mu.Lock()
	if until, ok := l.failed[file]; l.stopped || (ok && s.now().Before(until)) {
		l.mu.Unlock()
		return false
	}
	f := l.flights[file]
	if f == nil {
		if l.flights == nil {
			l.flights, l.failed, l.slots, l.size = map[string]*logoFlight{}, map[string]time.Time{}, make(chan struct{}, entryLogoFetches), -1
		}
		fctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		f = &logoFlight{done: make(chan struct{}), cancel: cancel}
		l.flights[file] = f
		s.bg.Go(func() { s.flyEntryLogo(fctx, file, f, fetch) })
	}
	f.waiting++
	l.mu.Unlock()

	ok := false
	select {
	case <-f.done:
		ok = f.ok
	case <-ctx.Done():
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if f.waiting--; f.waiting == 0 && !f.running {
		f.cancel()
		if l.flights[file] == f {
			delete(l.flights, file) // the next request starts anew
		}
	}
	return ok
}

// flyEntryLogo is one fetch: it takes a slot, fetches, and remembers a failure that is not its own end.
func (s *Service) flyEntryLogo(ctx context.Context, file string, f *logoFlight, fetch func(context.Context) error) {
	defer f.cancel()
	l := &s.entryLogos
	var err error
	select {
	case l.slots <- struct{}{}:
		l.mu.Lock()
		if err = ctx.Err(); err == nil {
			f.running = true
		}
		l.mu.Unlock()
		if err == nil {
			err = fetch(ctx)
		}
		<-l.slots
	case <-ctx.Done():
		err = ctx.Err()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	f.ok = err == nil
	if err != nil && ctx.Err() == nil {
		now := s.now()
		if len(l.failed) >= entryLogoFailedMax {
			for k, until := range l.failed {
				if !now.Before(until) {
					delete(l.failed, k)
				}
			}
			if len(l.failed) >= entryLogoFailedMax {
				clear(l.failed)
			}
		}
		l.failed[file] = now.Add(entryLogoFailed)
	}
	if l.flights[file] == f {
		delete(l.flights, file)
	}
	close(f.done)
}

// countEntryLogo adds a stored file to the size of the folder and removes the oldest beyond the limit.
func (s *Service) countEntryLogo(size int64) {
	l := &s.entryLogos
	l.mu.Lock()
	defer l.mu.Unlock()
	limit := l.limit
	if limit == 0 {
		limit = entryLogoLimit
	}
	if l.size >= 0 {
		if l.size += size; l.size <= limit {
			return
		}
	}
	left, err := logo.TrimEntries(s.o.cacheDir, limit)
	if err != nil {
		s.log.Warn("live entry logos not trimmed", "err", err)
		left = -1 // read again with the next logo
	}
	l.size = left
}
