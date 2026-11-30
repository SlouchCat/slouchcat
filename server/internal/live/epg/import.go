package epg

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live/epg/xmltv"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/epgq"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The import of one source (09 3): the file (fetched, uploaded or cached) is parsed as a stream;
// the EPG channels go to epg_channels, the programmes of the channels mapped to an enabled channel
// in batches of 500 into epg_stage; a plausible result is swapped in per EPG channel and time
// window, in transactions of at most 500 rows on the own writer of epg.db, so a reader sees the
// old or the new programmes of a channel, never a mix (AK-L-023). A failure before the swap leaves
// the programme data as they were; a run that stopped during the swap runs again from the start
// and gives the same result (AK-L-116).

// States of a source and outcomes of a run (07 3.5).
const (
	stateRunning     = "running"
	outcomeOK        = "ok"
	outcomeUnchanged = "unchanged"
	outcomeFailed    = "failed"
	outcomeHeld      = "held"
)

// A held run (09 3.6).
const (
	heldNoProgrammes = "no_programmes"
	heldShrunk       = "shrunk"
	heldBefore       = "held_before" // keys in live_epg_imports.counters
	heldAfter        = "held_after"
	shrinkPercent    = 50 // under half of today's programmes of the window: held (09 M-10)
)

const (
	stageBatch     = 500 // rows per transaction (internal/jobs/queue.go, 09 3.5)
	keptImports    = 10  // runs per source (07 3.5)
	importDeadline = 30 * time.Minute
	perChannelDay  = 100 // the cap of one import: channels x days x 100 (SM-53)
	dayMs          = int64(24 * time.Hour / time.Millisecond)
	categorySep    = "\x1f"
)

// errInterrupted is the cause that ends a running import when its source changed (targets,
// address) or was deleted.
var errInterrupted = errors.New("live epg: source changed during the import")

// run is the result of one import run.
type run struct {
	outcome, code string
	offset        int64 // -1: none
	rep           *xmltv.Report
	held          string
	before, after int
	kept          int
	fetched       bool   // the file came from the source in this run
	stopped       bool   // stopped from outside (shutdown, pause, cancel): next_fetch stays, no message
	file          string // the file read, to be kept as the cached file or held file
	validators    *liveq.SetLiveEPGSourceValidatorsParams
}

func failed(code string) *run { return &run{outcome: outcomeFailed, code: code, offset: -1} }

// RunImport imports source epgSourceID now (the handler of livetv.epg.import). A failed fetch or
// parse ends the run failed with a stable code; only model.ErrNotFound and errors of the server
// itself (database, cache) are errors. A run stopped from outside (ctx ends: a shutdown, a pause
// of the type or of its window, a cancel) ends interrupted without moving the next fetch and
// without a message, and returns the error of ctx, so that the worker hands the job back and it
// runs again (C2 of the review of stage 2, AK-L-116).
func (s *Service) RunImport(ctx context.Context, epgSourceID int64, p payload) error {
	src, err := s.read.GetLiveEPGSource(ctx, epgSourceID)
	if err != nil {
		return notFound(err)
	}
	outer := ctx
	ctx, cancel := context.WithTimeout(ctx, importDeadline)
	defer cancel()
	ctx, untrack := s.track(ctx, epgSourceID)
	defer untrack()
	s.importing.Add(1)
	defer s.importing.Add(-1)
	start := s.nowMs()
	var runID int64
	err = s.inTx(ctx, func(q *liveq.Queries) error {
		// A run that never ended (a stop, or this job again after its lease) is over now.
		if _, err := q.FailRunningLiveEPGImports(ctx, liveq.FailRunningLiveEPGImportsParams{SourceID: epgSourceID, Now: nullInt(start, true)}); err != nil {
			return fmt.Errorf("end live epg imports: %w", err)
		}
		if err := q.SetLiveEPGSourceRunning(ctx, liveq.SetLiveEPGSourceRunningParams{ID: epgSourceID, Now: nullInt(start, true)}); err != nil {
			return fmt.Errorf("live epg source running: %w", err)
		}
		var err error
		runID, err = q.InsertLiveEPGImport(ctx, liveq.InsertLiveEPGImportParams{SourceID: epgSourceID, Now: start})
		return err
	})
	if err != nil {
		return err
	}
	r, err := s.collect(ctx, src, p)
	if outer.Err() != nil {
		_ = s.clearStage(context.WithoutCancel(ctx), epgSourceID)
		_ = os.Remove(s.sourceFile(epgSourceID) + ".part") // a fetched file goes; the next run fetches again
		stopped := failed(codeInterrupted)
		stopped.stopped = true
		return errors.Join(outer.Err(), s.endRun(context.WithoutCancel(ctx), src, runID, stopped))
	}
	if err != nil {
		// An error of the server itself: the run ends failed, the source never stays running.
		_ = s.clearStage(context.WithoutCancel(ctx), epgSourceID)
		return errors.Join(err, s.endRun(context.WithoutCancel(ctx), src, runID, failed(codeInternal)))
	}
	return s.endRun(context.WithoutCancel(ctx), src, runID, r)
}

// track registers the running import of a source, which interrupt ends.
func (s *Service) track(ctx context.Context, id int64) (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	s.mu.Lock()
	s.runs[id] = cancel
	s.mu.Unlock()
	return ctx, func() {
		s.mu.Lock()
		delete(s.runs, id)
		s.mu.Unlock()
		cancel(nil)
	}
}

// interrupt ends the running import of a source: its targets or its address changed, or it was
// deleted (09 3.2). The import ends failed with interrupted; the old programme data stay.
func (s *Service) interrupt(id int64) {
	s.mu.Lock()
	cancel := s.runs[id]
	s.mu.Unlock()
	if cancel != nil {
		cancel(errInterrupted)
	}
}

// collect reads the file of a run and swaps the programmes in when they are plausible.
func (s *Service) collect(ctx context.Context, src liveq.LiveEpgSource, p payload) (*run, error) {
	if err := s.checkReserve(); err != nil {
		if errors.Is(err, errReserve) {
			return failed(codeReserve), nil
		}
		return nil, err
	}
	r, file, err := s.source(ctx, src, p)
	if r != nil || err != nil {
		return r, err
	}
	r = &run{outcome: outcomeOK, offset: -1, file: file.path, fetched: file.fetched, validators: file.validators}
	zone, err := zoneOf(src.NaiveTz)
	if err != nil {
		r.outcome, r.code = outcomeFailed, codeZone
		return r, nil
	}
	days, lookback, err := s.window(ctx)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(file.path)
	if err != nil {
		r.outcome, r.code = outcomeFailed, codeFileMissing
		return r, nil
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if err := s.clearStage(ctx, src.ID); err != nil {
		return nil, err
	}
	now := s.now()
	pctx, stopParse := context.WithCancel(ctx)
	defer stopParse()
	edb, err := s.file()
	if err != nil {
		return nil, err
	}
	st := &stager{s: s, db: edb, ctx: ctx, stop: stopParse, source: src.ID, now: now.UnixMilli(), days: days, chans: map[string]int64{},
		titles: map[titleKey]bool{}}
	rep, perr := xmltv.Parse(pctx, f, fi.Size(), xmltv.Options{Zone: zone, ShiftMinutes: int(src.ShiftMinutes),
		Lang: s.lang(src.PreferredLang.String), Now: now, Days: days, LookbackHours: lookback}, st.sink())
	if st.err != nil {
		_ = s.clearStage(context.WithoutCancel(ctx), src.ID)
		return nil, st.err
	}
	if perr == nil {
		perr = st.finish()
	}
	rep.Counts.OverTotalLimit += st.over
	rep.Programmes -= st.over
	r.rep = rep
	if perr != nil {
		_ = s.clearStage(context.WithoutCancel(ctx), src.ID)
		return s.parseFailure(ctx, r, perr)
	}
	if !p.Force {
		if held, err := s.hold(ctx, st, r, days); err != nil || held {
			_ = s.clearStage(context.WithoutCancel(ctx), src.ID)
			return r, err
		}
	}
	kept, err := s.swap(ctx, src.ID)
	_ = s.clearStage(context.WithoutCancel(ctx), src.ID)
	if err != nil {
		if code := s.cancelCode(ctx, err); code != "" {
			r.outcome, r.code = outcomeFailed, code
			return r, nil
		}
		return nil, err
	}
	r.kept = kept
	return r, nil
}

// sourceFile of a run: the path read, whether it was fetched in this run, and the validators to
// store once it is applied.
type runFile struct {
	path       string
	fetched    bool
	validators *liveq.SetLiveEPGSourceValidatorsParams
}

// source chooses the file of a run: an upload or a reread reads the cached file, «trotzdem
// übernehmen» the held file, any other run of a url or xtream source fetches (conditionally). r
// is set for a run that ends here (failed or unchanged).
func (s *Service) source(ctx context.Context, src liveq.LiveEpgSource, p payload) (*run, runFile, error) {
	cached := s.sourceFile(src.ID)
	_, statErr := os.Stat(cached)
	have := statErr == nil
	if src.Kind == kindFile {
		switch {
		case !have:
			return failed(codeFileMissing), runFile{}, nil
		case !p.Reread && !p.Force && src.ContentSha256.Valid && src.ContentSha256 == src.FileSha256:
			return &run{outcome: outcomeUnchanged, offset: -1}, runFile{}, nil
		}
		return nil, runFile{path: cached, validators: &liveq.SetLiveEPGSourceValidatorsParams{ID: src.ID, ContentSha256: src.FileSha256}}, nil
	}
	if p.Force {
		if _, err := os.Stat(s.heldFile(src.ID)); err != nil {
			return failed(codeFileMissing), runFile{}, nil
		}
		return nil, runFile{path: s.heldFile(src.ID), fetched: true}, nil
	}
	if p.Reread && have {
		return nil, runFile{path: cached}, nil
	}
	f, err := s.fetch(ctx, src, have && !p.Reread)
	if err != nil {
		if code := s.cancelCode(ctx, err); code != "" {
			return failed(code), runFile{}, nil
		}
		var pe *os.PathError
		if errors.As(err, &pe) {
			return nil, runFile{}, err
		}
		return failed(fetchCode(err)), runFile{}, nil
	}
	v := &liveq.SetLiveEPGSourceValidatorsParams{ID: src.ID, Etag: nullString(f.etag), LastModified: nullString(f.lm)}
	if f.notModified {
		v.ContentSha256 = src.ContentSha256
		if v.Etag.String == "" {
			v.Etag = src.Etag
		}
		if v.LastModified.String == "" {
			v.LastModified = src.LastModified
		}
		return &run{outcome: outcomeUnchanged, offset: -1, fetched: true, validators: v}, runFile{}, nil
	}
	v.ContentSha256 = nullString(f.sha)
	if have && src.ContentSha256.Valid && src.ContentSha256.String == f.sha {
		_ = os.Remove(f.part)
		return &run{outcome: outcomeUnchanged, offset: -1, fetched: true, validators: v}, runFile{}, nil
	}
	return nil, runFile{path: f.part, fetched: true, validators: v}, nil
}

// cancelCode is the code of a run its context ended: interrupted (the source changed, a pause or
// a cancel of the job), timeout (30 minutes); "" when the context is still alive.
func (s *Service) cancelCode(ctx context.Context, err error) string {
	switch {
	case errors.Is(context.Cause(ctx), errInterrupted), errors.Is(err, errInterrupted):
		return codeInterrupted
	case errors.Is(err, errReserve):
		return codeReserve
	case ctx.Err() == nil:
		if fetchCode(err) == codeInterrupted {
			return codeInterrupted // the targets changed during the fetch (catalog)
		}
		return ""
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return xmltv.CodeTimeout
	}
	return codeInterrupted
}

// parseFailure ends a run whose parse or stage failed.
func (s *Service) parseFailure(ctx context.Context, r *run, err error) (*run, error) {
	r.outcome = outcomeFailed
	var xe *xmltv.Error
	if errors.As(err, &xe) {
		r.code, r.offset = xe.Code, xe.Offset
		if xe.Code == xmltv.CodeCancelled || xe.Code == xmltv.CodeTimeout {
			if code := s.cancelCode(ctx, err); code != "" {
				r.code = code
			}
		}
		return r, nil
	}
	if code := s.cancelCode(ctx, err); code != "" {
		r.code = code
		return r, nil
	}
	return nil, err
}

// hold checks the staged programmes (09 3.6): none for mapped channels, or under half of the
// programmes of today's window [now, now + days] of the same channels, holds the run back.
func (s *Service) hold(ctx context.Context, st *stager, r *run, days int) (bool, error) {
	if len(st.wanted) == 0 {
		return false, nil // nothing mapped yet: the run stores the EPG channels only
	}
	from, to := st.now, st.now+int64(days)*dayMs
	w := epgq.New(st.db.Write)
	after, err := w.ImpCountStage(ctx, epgq.ImpCountStageParams{SourceID: st.source, FromUtc: from, ToUtc: to})
	if err != nil {
		return false, fmt.Errorf("count live epg stage: %w", err)
	}
	rows, err := w.ImpCountProgrammes(ctx, epgq.ImpCountProgrammesParams{SourceID: st.source, FromUtc: from, ToUtc: to})
	if err != nil {
		return false, fmt.Errorf("count live epg programmes: %w", err)
	}
	wantedIDs := map[int64]bool{}
	for id := range st.wanted {
		if e, ok := st.chans[id]; ok {
			wantedIDs[e] = true
		}
	}
	var before int64
	for _, c := range rows {
		if wantedIDs[c.EpgChannelID] {
			before += c.N
		}
	}
	switch {
	case st.staged == 0:
		r.held = heldNoProgrammes
	case before > 0 && after*100 < before*shrinkPercent:
		r.held = heldShrunk
	default:
		return false, nil
	}
	r.outcome, r.before, r.after = outcomeHeld, int(before), int(after)
	return true, nil
}

// swapUnit is one EPG channel, or one day of a channel with more than 500 staged programmes,
// with its window.
type swapUnit struct {
	channel, lo, hi, rows int64
}

// swap replaces, per EPG channel, the programmes starting in the window of the staged ones with
// the staged ones (09 3.5); programmes outside the window stay. Units go together into one
// transaction up to 500 rows. It returns the number of programmes written.
func (s *Service) swap(ctx context.Context, sourceID int64) (int, error) {
	db, err := s.file()
	if err != nil {
		return 0, err
	}
	w := epgq.New(db.Write)
	chans, err := w.ImpStageChannels(ctx, sourceID)
	if err != nil {
		return 0, fmt.Errorf("list live epg stage: %w", err)
	}
	var units []swapUnit
	for _, c := range chans {
		if c.RowsStaged <= stageBatch {
			units = append(units, swapUnit{channel: c.EpgChannelID, lo: c.FirstStart, hi: c.LastStart, rows: c.RowsStaged})
			continue
		}
		// Cut by UTC days: the parser keeps at most 500 per channel and day (SM-53).
		for d := floorDiv(c.FirstStart, dayMs); d <= floorDiv(c.LastStart, dayMs); d++ {
			lo, hi := max(c.FirstStart, d*dayMs), min(c.LastStart, (d+1)*dayMs-1)
			units = append(units, swapUnit{channel: c.EpgChannelID, lo: lo, hi: hi, rows: stageBatch})
		}
	}
	kept, n := 0, 0
	for i := 0; i < len(units); {
		j, rows := i, int64(0)
		for j < len(units) && (j == i || rows+units[j].rows <= stageBatch) {
			rows += units[j].rows
			j++
		}
		if err := s.checkReserve(); err != nil {
			return kept, err
		}
		written, err := s.swapTx(ctx, sourceID, units[i:j])
		if err != nil {
			return kept, err
		}
		kept += written
		n++
		if s.afterSwap != nil {
			s.afterSwap(n)
		}
		i = j
		if err := context.Cause(ctx); err != nil && ctx.Err() != nil {
			return kept, err
		}
		s.pause(ctx)
	}
	return kept, nil
}

// swapTx swaps units in one transaction of epg.db.
func (s *Service) swapTx(ctx context.Context, sourceID int64, units []swapUnit) (int, error) {
	kept := 0
	err := s.epgTx(ctx, func(q *epgq.Queries) error {
		for _, u := range units {
			if _, err := q.ImpDeleteWindow(ctx, epgq.ImpDeleteWindowParams{EpgChannelID: u.channel, Lo: u.lo, Hi: u.hi}); err != nil {
				return fmt.Errorf("delete live epg window: %w", err)
			}
			n, err := q.ImpSwapWindow(ctx, epgq.ImpSwapWindowParams{SourceID: sourceID, EpgChannelID: u.channel, Lo: u.lo, Hi: u.hi})
			if err != nil {
				return fmt.Errorf("swap live epg window: %w", err)
			}
			kept += int(n)
		}
		return nil
	})
	return kept, err
}

func floorDiv(a, b int64) int64 {
	q := a / b
	if a%b != 0 && a < 0 {
		q--
	}
	return q
}

// clearStage empties the stage of a source.
func (s *Service) clearStage(ctx context.Context, sourceID int64) error {
	db, err := s.file()
	if err != nil {
		return err
	}
	if _, err := epgq.New(db.Write).ImpClearStage(ctx, sourceID); err != nil {
		return fmt.Errorf("clear live epg stage: %w", err)
	}
	return nil
}

// window is the preview in days and the lookback in hours (live_config, 09 2.6, 2.7).
func (s *Service) window(ctx context.Context) (days, lookback int, err error) {
	c, err := s.read.GetLiveConfig(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("live epg settings: %w", err)
	}
	return int(c.EpgDays), int(c.EpgLookbackHours), nil
}

// endRun records the end of a run: the report, the state of the source, the validators and the
// cached file of an applied run, the next fetch, at most 10 runs, the hooks and the message to
// the administrators.
func (s *Service) endRun(ctx context.Context, src liveq.LiveEpgSource, runID int64, r *run) error {
	// A held file sits next to the cached file and the next fetch (09 3.6): below the reserve of
	// the volume it is not kept and the run ends at the reserve (SM-53).
	if r.outcome == outcomeHeld && src.Kind != kindFile && r.file != "" && r.file != s.heldFile(src.ID) {
		if err := s.checkReserve(); err != nil {
			r.outcome, r.code, r.held = outcomeFailed, codeReserve, ""
			if !errors.Is(err, errReserve) {
				r.code = codeInternal
			}
		}
	}
	now := s.nowMs()
	counters := map[string]int{}
	end := liveq.EndLiveEPGImportParams{ID: runID, Now: nullInt(now, true), Outcome: r.outcome, Error: nullString(r.code),
		ErrorOffset: nullInt(r.offset, r.offset >= 0)}
	if rep := r.rep; rep != nil {
		b, _ := json.Marshal(rep.Counts)
		_ = json.Unmarshal(b, &counters)
		end.BytesPacked = nullInt(rep.PackedBytes, rep.PackedBytes > 0)
		end.BytesUnpacked = nullInt(rep.UnpackedBytes, rep.UnpackedBytes > 0)
		end.ChannelsSeen = nullInt(int64(rep.Channels), true)
	}
	switch r.outcome {
	case outcomeOK:
		end.ProgrammesKept = nullInt(int64(r.kept), true)
	case outcomeHeld:
		end.Error = nullString(r.held)
		counters[heldBefore], counters[heldAfter] = r.before, r.after
	}
	for k, v := range counters {
		if v == 0 {
			delete(counters, k)
		}
	}
	b, _ := json.Marshal(counters)
	end.Counters = string(b)
	state, reason := r.outcome, nullString(r.code)
	if r.outcome == outcomeHeld {
		reason = nullString(r.held)
	}
	success := r.outcome == outcomeOK || r.outcome == outcomeUnchanged
	next := src.NextFetchAt
	// A run stopped from outside or interrupted by a change of the source keeps the next fetch:
	// the job runs again, or the change queued a run of its own (C1, C2 of the review).
	if src.EveryMinutes.Valid && (r.fetched || r.outcome == outcomeFailed) && !r.stopped && r.code != codeInterrupted {
		next = nullInt(s.now().Add(time.Duration(src.EveryMinutes.Int64)*time.Minute).UnixMilli(), true)
	}
	// The files first: a renamed cached file belongs to the validators stored below.
	keep := ""
	switch {
	case r.file == "":
	case r.outcome == outcomeOK && r.file != s.sourceFile(src.ID):
		keep = s.sourceFile(src.ID)
	case r.outcome == outcomeHeld && src.Kind != kindFile && r.file != s.heldFile(src.ID):
		keep = s.heldFile(src.ID)
	}
	if keep != "" {
		if err := os.Rename(r.file, keep); err != nil {
			return fmt.Errorf("live epg: keep file: %w", err)
		}
	}
	if r.outcome == outcomeOK && src.Kind != kindFile {
		_ = os.Remove(s.heldFile(src.ID)) // a new run discards the held one
	}
	if strings.HasSuffix(r.file, ".part") && keep == "" {
		_ = os.Remove(r.file)
	}
	err := s.inTx(ctx, func(q *liveq.Queries) error {
		if err := q.EndLiveEPGImport(ctx, end); err != nil {
			return fmt.Errorf("end live epg import: %w", err)
		}
		if err := q.EndLiveEPGSourceRun(ctx, liveq.EndLiveEPGSourceRunParams{ID: src.ID, State: state, StateReason: reason,
			Success: boolInt(success), NextFetchAt: next, Now: nullInt(now, true)}); err != nil {
			return fmt.Errorf("end live epg source run: %w", err)
		}
		if r.validators != nil && success {
			if err := q.SetLiveEPGSourceValidators(ctx, *r.validators); err != nil {
				return fmt.Errorf("live epg validators: %w", err)
			}
		}
		if _, err := q.PruneLiveEPGImports(ctx, src.ID); err != nil {
			return fmt.Errorf("prune live epg imports: %w", err)
		}
		return nil
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	s.log.InfoContext(ctx, "live epg import ended", "epg_source_id", src.ID, "outcome", r.outcome, "code", reason.String,
		"programmes", r.kept)
	switch r.outcome {
	case outcomeOK:
		s.mu.Lock()
		hooks := append([]func(context.Context, int64){}, s.hooks...)
		s.mu.Unlock()
		for _, fn := range hooks {
			fn(ctx, src.ID)
		}
	case outcomeFailed, outcomeHeld:
		if s.o.Failed != nil && !r.stopped {
			s.o.Failed(ctx, src.ID, src.Name, reason.String)
		}
	}
	return nil
}

// epgTx runs fn in one transaction of epg.db with statements prepared once.
func (s *Service) epgTx(ctx context.Context, fn func(q *epgq.Queries) error) error {
	db, err := s.file()
	if err != nil {
		return err
	}
	tx, err := db.Write.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin live epg.db transaction: %w", err)
	}
	st := &stmtTx{tx: tx, m: map[string]*sql.Stmt{}}
	defer st.close()
	if err := fn(epgq.New(st)); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit live epg.db transaction: %w", err)
	}
	return nil
}

// titleKey is a text of the title dictionary.
type titleKey struct{ kind, text string }

// stager is the Sink of one import: it stores the EPG channels before the first programme (and
// then runs the automatic mapping, 09 3.1), reads only the programmes of mapped channels (09 3.4)
// and stages them in batches of 500.
type stager struct {
	s       *Service
	db      *store.EPGDB    // epg.db of the import
	ctx     context.Context //nolint:containedctx // the context of the one import
	stop    context.CancelFunc
	err     error // an error of the server in Wanted
	source  int64
	now     int64
	days    int
	chans   map[string]int64 // xmltv id -> epg_channels.id
	pending []xmltv.Channel  // declared, not yet stored
	flushed bool
	wanted  map[string]bool
	limit   int // channels x days x 100
	staged  int
	over    int
	batch   []epgq.ImpInsertStageParams
	titles  map[titleKey]bool
}

func (st *stager) sink() xmltv.Sink {
	return xmltv.Sink{
		Wanted: func(id string) bool {
			if !st.flushed {
				if err := st.flushChannels(); err != nil {
					// Wanted returns no error: the parse ends, the import reports err.
					st.err = err
					st.stop()
				}
			}
			return st.wanted[id]
		},
		Channel: func(c xmltv.Channel) error {
			st.pending = append(st.pending, c)
			return nil
		},
		Programme: st.programme,
	}
}

// flushChannels stores the declared EPG channels, runs the automatic mapping and reads which
// channels are wanted.
func (st *stager) flushChannels() error {
	st.flushed = true
	if err := st.storeChannels(); err != nil {
		return err
	}
	if st.s.o.AutoMap != nil {
		if err := st.s.o.AutoMap(st.ctx, st.source); err != nil {
			return err
		}
	}
	ids, err := st.s.read.ListLiveEPGWanted(st.ctx, nullInt(st.source, true))
	if err != nil {
		return fmt.Errorf("live epg wanted channels: %w", err)
	}
	st.wanted = make(map[string]bool, len(ids))
	for _, id := range ids {
		st.wanted[id.String] = true
	}
	st.limit = max(len(st.wanted), 1) * max(st.days, 1) * perChannelDay
	return nil
}

// storeChannels upserts the pending EPG channels, 500 per transaction.
func (st *stager) storeChannels() error {
	for len(st.pending) > 0 {
		chunk := st.pending[:min(len(st.pending), stageBatch)]
		st.pending = st.pending[len(chunk):]
		err := st.s.epgTx(st.ctx, func(q *epgq.Queries) error {
			for _, c := range chunk {
				names, _ := json.Marshal(c.Names)
				norm := ""
				if len(c.Names) > 0 {
					norm = xmltv.NormTitle(c.Names[0])
				}
				id, err := q.ImpUpsertChannel(st.ctx, epgq.ImpUpsertChannelParams{SourceID: st.source, XmltvID: c.ID,
					DisplayNames: string(names), NameNorm: norm, IconUrl: nullString(c.Icon), Now: st.now})
				if err != nil {
					return fmt.Errorf("store live epg channel: %w", err)
				}
				st.chans[c.ID] = id
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	if len(st.chans) == 0 {
		rows, err := epgq.New(st.db.Write).ImpListChannels(st.ctx, st.source)
		if err != nil {
			return fmt.Errorf("list live epg channels: %w", err)
		}
		for _, r := range rows {
			st.chans[r.XmltvID] = r.ID
		}
	}
	return nil
}

// programme stages one programme of a wanted channel.
func (st *stager) programme(p xmltv.Programme) error {
	if st.staged >= st.limit {
		st.over++
		return nil
	}
	id, ok := st.chans[p.Channel]
	if !ok {
		// Mapped before the import, declared later or never in the file (09 3.3 point 3).
		var err error
		if id, err = epgq.New(st.db.Write).ImpEnsureChannel(st.ctx, epgq.ImpEnsureChannelParams{SourceID: st.source,
			XmltvID: p.Channel, Now: st.now}); err != nil {
			return fmt.Errorf("live epg channel: %w", err)
		}
		st.chans[p.Channel] = id
	}
	st.batch = append(st.batch, epgq.ImpInsertStageParams{SourceID: st.source, EpgChannelID: id, StartUtc: p.Start.UnixMilli(),
		StopUtc: nullInt(p.Stop.UnixMilli(), !p.Stop.IsZero()), Flags: int64(p.Flags), Title: p.Title, Subtitle: nullString(p.Subtitle),
		TitleNorm: p.TitleNorm, Description: nullString(p.Description), Categories: nullString(strings.Join(p.Categories, categorySep)),
		EpisodeNs: nullString(p.EpisodeNS), EpisodeOnscreen: nullString(p.EpisodeOnscreen), ExtProgID: nullString(p.ExtProgID),
		IsNew: boolInt(p.New), IsRerun: boolInt(p.Rerun), Year: nullInt(int64(p.Year), p.Year > 0), IconUrl: nullString(p.Icon)})
	st.staged++
	if len(st.batch) >= stageBatch {
		return st.writeBatch()
	}
	return nil
}

// writeBatch writes the batch to the stage with its titles, after the check of the reserve
// (SM-53: before every batch).
func (st *stager) writeBatch() error {
	if len(st.batch) == 0 {
		return nil
	}
	if err := st.s.checkReserve(); err != nil {
		return err
	}
	err := st.s.epgTx(st.ctx, func(q *epgq.Queries) error {
		for _, row := range st.batch {
			if err := st.title(q, "title", row.Title, row.TitleNorm); err != nil {
				return err
			}
			if row.Subtitle.Valid {
				if err := st.title(q, "subtitle", row.Subtitle.String, xmltv.NormTitle(row.Subtitle.String)); err != nil {
					return err
				}
			}
			if err := q.ImpInsertStage(st.ctx, row); err != nil {
				return fmt.Errorf("stage live epg programme: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	st.batch = st.batch[:0]
	jobs.Progress(st.ctx, int64(st.staged), 0, "")
	st.s.pause(st.ctx)
	return st.ctx.Err()
}

func (st *stager) title(q *epgq.Queries, kind, text, norm string) error {
	k := titleKey{kind, text}
	if st.titles[k] {
		return nil
	}
	if err := q.ImpInsertTitle(st.ctx, epgq.ImpInsertTitleParams{Kind: kind, Text: text, TextNorm: norm}); err != nil {
		return fmt.Errorf("live epg title: %w", err)
	}
	st.titles[k] = true
	return nil
}

// finish stores what the parse left: the last batch, the channels declared after the programmes,
// all channels of a file without programmes.
func (st *stager) finish() error {
	if !st.flushed {
		if err := st.flushChannels(); err != nil {
			return err
		}
	}
	if err := st.writeBatch(); err != nil {
		return err
	}
	return st.storeChannels()
}

// stmtTx is an epgq.DBTX that prepares every statement once per transaction: a batch runs the
// same statements 500 times.
type stmtTx struct {
	tx *sql.Tx
	m  map[string]*sql.Stmt
}

func (t *stmtTx) stmt(ctx context.Context, q string) (*sql.Stmt, error) {
	if st, ok := t.m[q]; ok {
		return st, nil
	}
	st, err := t.tx.PrepareContext(ctx, q)
	if err != nil {
		return nil, err
	}
	t.m[q] = st
	return st, nil
}

func (t *stmtTx) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	st, err := t.stmt(ctx, q) //nolint:sqlclosecheck // closed with the transaction (stmtTx.close)
	if err != nil {
		return nil, err
	}
	return st.ExecContext(ctx, args...)
}

func (t *stmtTx) PrepareContext(ctx context.Context, q string) (*sql.Stmt, error) {
	return t.tx.PrepareContext(ctx, q)
}

func (t *stmtTx) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	st, err := t.stmt(ctx, q) //nolint:sqlclosecheck // closed with the transaction (stmtTx.close)
	if err != nil {
		return nil, err
	}
	return st.QueryContext(ctx, args...)
}

func (t *stmtTx) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	st, err := t.stmt(ctx, q) //nolint:sqlclosecheck // closed with the transaction (stmtTx.close)
	if err != nil {
		return t.tx.QueryRowContext(ctx, q, args...)
	}
	return st.QueryRowContext(ctx, args...)
}

func (t *stmtTx) close() {
	for _, st := range t.m {
		_ = st.Close()
	}
}
