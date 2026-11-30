package epg

import (
	"context"
	"fmt"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/store/epgq"
)

// Prune is the cleanup of epg.db, a task of jobs.prune (09 11): programmes that ended before the
// lookback, titles without a programme (not while an import runs: its stage names titles by text),
// the rows and files of sources that no longer exist, 500 rows per transaction. It returns the number
// of rows and files removed. epg.db gets no VACUUM while the server runs. The programme images and
// the reminders have cleanups of their own (images.go, package reminder).
func (s *Service) Prune(ctx context.Context) (int64, error) {
	_, lookback, err := s.window(ctx)
	if err != nil {
		return 0, err
	}
	before := s.now().Add(-time.Duration(lookback) * time.Hour).UnixMilli()
	db, err := s.file()
	if err != nil {
		return 0, err
	}
	w := epgq.New(db.Write)
	var total int64
	loop := func(what string, fn func() (int64, error)) error {
		for {
			n, err := fn()
			if err != nil {
				return fmt.Errorf("prune live epg %s: %w", what, err)
			}
			total += n
			if n == 0 || ctx.Err() != nil {
				return ctx.Err()
			}
			s.pause(ctx)
		}
	}
	if err := loop("ended programmes", func() (int64, error) {
		return w.PruneEPGProgrammesEnded(ctx, nullInt(before, true))
	}); err != nil {
		return total, err
	}
	if err := loop("open programmes", func() (int64, error) { return w.PruneEPGProgrammesOpen(ctx, before) }); err != nil {
		return total, err
	}
	if s.importing.Load() == 0 {
		maxID, err := w.PruneEPGMaxTitleID(ctx)
		if err != nil {
			return total, fmt.Errorf("prune live epg titles: %w", err)
		}
		for after := int64(0); after < maxID && s.importing.Load() == 0; after += stageBatch {
			n, err := w.PruneEPGTitles(ctx, epgq.PruneEPGTitlesParams{After: after, Upto: after + stageBatch})
			if err != nil {
				return total, fmt.Errorf("prune live epg titles: %w", err)
			}
			total += n
			if ctx.Err() != nil {
				return total, ctx.Err()
			}
		}
	}
	// A source removed with its Xtream source (the cascade of slouchcat.db) leaves its rows in
	// epg.db (RD-23). epg.db is read first: a source created after the list of slouchcat.db has
	// no rows in it yet, and ids are never used twice (AUTOINCREMENT).
	held, err := w.ImpSourceIDs(ctx)
	if err != nil {
		return total, fmt.Errorf("prune live epg sources: %w", err)
	}
	ids, err := s.read.ListLiveEPGSourceIDs(ctx)
	if err != nil {
		return total, fmt.Errorf("prune live epg files: %w", err)
	}
	known := make(map[int64]bool, len(ids))
	for _, id := range ids {
		known[id] = true
	}
	for _, id := range held {
		if !known[id] {
			if err := s.dropSourceData(ctx, db, id); err != nil {
				return total, err
			}
			total++
		}
	}
	return total + s.removeStrayFiles(known), nil
}
