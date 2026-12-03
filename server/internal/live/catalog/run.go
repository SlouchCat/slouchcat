package catalog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Runs of an import, previews and the job types (07 7.3, 08 3.7, R-2).

const (
	// JobRefresh imports a source: "Jetzt aktualisieren", the planner JobPoll (stage 1b) and
	// «Liste trotzdem so übernehmen» of a held run.
	JobRefresh = "livetv.sources.refresh"
	// JobLogo loads the queued channel logos.
	JobLogo = "livetv.logo.fetch"
	// jobGroup is the group «Live-TV» of the job page (contract enum value livetv).
	jobGroup = jobs.Group("livetv")

	previewTTL     = time.Hour
	importDeadline = 10 * time.Minute // 12 7.4
	logoPriority   = 3
	testInterval   = time.Second
)

type refreshPayload struct {
	SourceID int64  `json:"sourceId"`
	Trigger  string `json:"trigger"`
	// HeldImportID is the held run whose list a run with trigger apply_held applies.
	HeldImportID int64 `json:"heldImportId,omitempty"`
}

// RegisterJobs registers the three job types and the cleanup of expired uploads and previews
// (jobs.prune).
func (s *Service) RegisterJobs(r *jobs.Registry) {
	r.Register(jobs.Type{
		Name: JobRefresh, Group: jobGroup, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerManual,
		Priority: jobs.ManualPriority, Handler: s.handleRefresh, Run: s.runAllRefresh,
	})
	atStart := time.Duration(0) // sources due while the server was down run at once
	r.Register(jobs.Type{
		Name: JobPoll, Group: jobGroup, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerSchedule,
		Priority: pollPriority, Run: s.runPoll, Every: pollEvery, StartDelay: &atStart,
	})
	r.Register(jobs.Type{
		Name: JobLogo, Group: jobGroup, Pool: jobs.PoolDownload, Trigger: jobs.TriggerEvent,
		Priority: logoPriority, Handler: s.handleLogos,
	})
	r.Queue().AddPruneTask(s.Sweep)
}

func refreshKey(id int64) string { return JobRefresh + ":" + strconv.FormatInt(id, 10) }

// runAllRefresh is "Jetzt ausführen" of the job type: every enabled source with a list.
func (s *Service) runAllRefresh(ctx context.Context, q *jobs.Queue, prio int) ([]int64, error) {
	rows, err := s.read.ListLiveSources(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live sources: %w", err)
	}
	var ids []int64
	for _, r := range rows {
		if r.Enabled == 0 || r.Kind == kindSingle {
			continue
		}
		id, err := s.enqueueRefresh(ctx, q, r.ID, "manual", prio)
		if err != nil {
			return ids, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (s *Service) enqueueRefresh(ctx context.Context, q *jobs.Queue, sourceID int64, trigger string, prio int) (int64, error) {
	payload, _ := json.Marshal(refreshPayload{SourceID: sourceID, Trigger: trigger})
	id, err := q.Enqueue(ctx, jobs.NewJob{Type: JobRefresh, Priority: prio, IdempotencyKey: refreshKey(sourceID), Payload: payload, MaxAttempts: 1})
	if err != nil {
		return 0, fmt.Errorf("enqueue %s: %w", JobRefresh, err)
	}
	if _, err := q.RaiseQueuedPriority(ctx, id, prio); err != nil {
		return 0, err
	}
	// A refresh of the planner that waits for its time under the same key runs now, as this one
	// (AK-L-046: by hand and on schedule at once give one run).
	if _, err := q.PullQueuedForward(ctx, id); err != nil {
		return 0, err
	}
	if _, err := q.SetQueuedPayload(ctx, id, payload); err != nil {
		return 0, err
	}
	return id, nil
}

// RefreshSource queues the import of a source (refreshLiveSource) and returns the job id; two
// calls at once give one run (AK-L-046). model.ErrLiveImportRunning while an import runs.
func (s *Service) RefreshSource(ctx context.Context, sourceID int64) (int64, error) {
	if _, err := s.read.GetLiveSource(ctx, sourceID); err != nil {
		return 0, notFound(err)
	}
	return s.queueRefresh(ctx, sourceID, "manual")
}

func (s *Service) queueRefresh(ctx context.Context, sourceID int64, trigger string) (int64, error) {
	if s.queue == nil {
		return 0, errors.New("live catalog: no job queue")
	}
	src, err := s.read.GetLiveSource(ctx, sourceID)
	if err != nil {
		return 0, notFound(err)
	}
	if src.ImportState == "running" {
		return 0, model.ErrLiveImportRunning
	}
	return s.enqueueRefresh(ctx, s.queue, sourceID, trigger, jobs.ManualPriority)
}

func (s *Service) handleRefresh(ctx context.Context, j *jobs.Job) error {
	var p refreshPayload
	if err := json.Unmarshal(j.Payload, &p); err != nil || p.SourceID == 0 {
		return fmt.Errorf("%s: bad payload", JobRefresh)
	}
	if p.Trigger == "" {
		p.Trigger = "manual"
	}
	var err error
	switch {
	case p.Trigger == triggerApplyHeld:
		_, err = s.applyHeld(ctx, p.SourceID, p.HeldImportID)
	case p.Trigger == triggerSchedule && !s.scheduledDue(ctx, p.SourceID):
		jobs.Skip(ctx)
		return nil
	default:
		_, err = s.RunImport(ctx, p.SourceID, p.Trigger)
	}
	if errors.Is(err, model.ErrNotFound) || errors.Is(err, model.ErrLiveImportRunning) || errors.Is(err, model.ErrLiveConflict) {
		jobs.Skip(ctx)
		return nil
	}
	return err
}

// listSpec says where a list comes from.
type listSpec struct {
	kind        string
	url         string
	user, pass  string
	cred        Credentials
	origins     []string
	file        string // a stored list (m3u_file, an upload)
	keep        string // where a fetched list is kept (source-<id>.bin), "" = not kept
	keepID      int64  // the source the kept list belongs to (its binding)
	etag, lastM string
	sha         string // checksum of the last list read
	// scope is the source and rule revision of the fetch with its fixed targets (SM-02).
	scope Scope
}

// listRead is a read list. unchanged: 304 or the same checksum, nothing to compare.
type listRead struct {
	list       *List
	base       string // Xtream server (scheme, host, port, path) for the fingerprints
	hostMis    bool
	categories int
	unchanged  bool
	etag, lm   string
	sha        string
}

func (lr *listRead) account() *xtreamAccount {
	if lr.base == "" {
		return nil
	}
	u, err := url.Parse(lr.base)
	if err != nil {
		return nil
	}
	return &xtreamAccount{base: u}
}

// readList fetches or opens a list and parses it; nothing is written to the database.
func (s *Service) readList(ctx context.Context, sp listSpec) (*listRead, error) {
	switch sp.kind {
	case kindXtream:
		a, err := newXtreamAccount(sp.url, sp.user, sp.pass)
		if err != nil {
			return nil, err
		}
		res, err := fetchXtream(ctx, s.fetch, a, sp.scope, sp.origins, sp.cred)
		if err != nil {
			return nil, err
		}
		return &listRead{list: res.list, base: a.base.String(), hostMis: res.hostMismatch, categories: res.categories}, nil
	case kindFile:
		f, err := os.Open(sp.file)
		if err != nil {
			return nil, &FetchError{Code: codeFileMissing}
		}
		defer func() { _ = f.Close() }()
		h := sha256.New()
		l, err := ParseM3U(io.TeeReader(f, h))
		if err != nil {
			return nil, err
		}
		return &listRead{list: l, sha: hex.EncodeToString(h.Sum(nil))}, nil
	case kindURL:
		return s.fetchList(ctx, sp)
	}
	return nil, &FetchError{Code: codeNotAPlaylist}
}

func (s *Service) fetchList(ctx context.Context, sp listSpec) (*listRead, error) {
	resp, err := s.fetch.Get(ctx, Request{URL: sp.url, Scope: sp.scope, Origins: sp.origins, Credentials: sp.cred,
		ETag: sp.etag, LastModified: sp.lastM, Accept: acceptList, MaxBytes: maxListBytes})
	if err != nil {
		return nil, err
	}
	if resp.NotModified {
		return &listRead{unchanged: true, etag: resp.ETag, lm: resp.LastModified, sha: sp.sha}, nil
	}
	defer func() { _ = resp.Body.Close() }()
	out := &listRead{etag: resp.ETag, lm: resp.LastModified}
	h := sha256.New()
	if sp.keep == "" {
		l, err := ParseM3U(io.TeeReader(resp.Body, h))
		if err != nil {
			return nil, err
		}
		out.list, out.sha = l, hex.EncodeToString(h.Sum(nil))
		if sp.sha != "" && sp.sha == out.sha {
			out.unchanged = true
		}
		return out, nil
	}
	// The clipboard of 07 7.3 step 1: .part, then renamed. The list holds the stream addresses
	// with their tokens: it is kept sealed and bound to its source like a preview (review of
	// stage 1a, S9), never in the clear.
	b, err := io.ReadAll(io.TeeReader(resp.Body, h))
	if err != nil {
		return nil, err
	}
	out.sha = hex.EncodeToString(h.Sum(nil))
	if sp.sha != "" && sp.sha == out.sha {
		out.unchanged = true
		return out, nil
	}
	sealed, err := s.keys.EncryptBound(string(b), sourceListBinding(sp.keepID))
	if err != nil {
		return nil, fmt.Errorf("live list clipboard: %w", err)
	}
	part := sp.keep + ".part"
	if err := os.WriteFile(part, []byte(sealed), 0o600); err != nil {
		_ = os.Remove(part)
		return nil, fmt.Errorf("live list clipboard: %w", err)
	}
	if err := os.Rename(part, sp.keep); err != nil {
		return nil, fmt.Errorf("live list clipboard: %w", err)
	}
	if out.list, err = ParseM3U(bytes.NewReader(b)); err != nil {
		return nil, err
	}
	return out, nil
}

// sourceListBinding binds the kept list of a URL source to its source.
func sourceListBinding(id int64) secrets.Binding {
	return secrets.Binding{Table: tableSources, Column: "list_file", Row: id}
}

func (s *Service) specOf(r *sourceRow) (listSpec, error) {
	sp := listSpec{kind: r.Kind, url: r.url, user: r.user, pass: r.pass, cred: r.credentials(), origins: r.originList(),
		etag: r.Etag.String, lastM: r.LastModified.String, sha: r.ContentSha256.String,
		scope: Scope{SourceID: r.ID, RulesRev: r.RulesRev, Rules: s.rules(storedTargets(r.targets))}}
	if r.Kind == kindFile || (r.Kind == kindURL && s.cacheDir != "") {
		p, err := s.cachePath("sources", sourceFile(r.ID))
		if err != nil {
			return sp, err
		}
		if r.Kind == kindFile {
			sp.file = p
		} else {
			sp.keep, sp.keepID = p, r.ID
		}
	}
	return sp, nil
}

func (s *Service) setProgress(id int64, done, total int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if total == 0 {
		delete(s.progress, id)
		return
	}
	s.progress[id] = model.LiveProgress{Done: done, Total: total}
}

// RunImport imports source sourceID now (the handler of JobRefresh) and returns the id of the
// run. A failed fetch or parse ends the run as failed with a stable code and changes no channel
// (LTV-018.20, AK-L-021); a list the guard of 07 7.3 step 3 holds ends held and changes no channel
// either (stage 1b). Only ErrNotFound, ErrLiveImportRunning and database errors are errors.
func (s *Service) RunImport(ctx context.Context, sourceID int64, trigger string) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, importDeadline)
	defer cancel()
	run, src, err := s.startRun(ctx, sourceID, trigger, nil)
	if err != nil {
		return 0, err
	}
	held := false
	defer func() { s.runEnded(ctx, sourceID, held) }()
	defer s.setProgress(sourceID, 0, 0)
	ctx, stop := s.trackImport(ctx, sourceID)
	defer stop()
	fail := func(cause error) (int64, error) {
		code, line := fetchCode(cause), 0
		if errors.Is(context.Cause(ctx), errRulesChanged) || errors.Is(cause, errRulesChanged) {
			code = codeInterrupted // the rules changed while the list was fetched (SM-02, T-29)
		}
		var pe *ParseError
		if errors.As(cause, &pe) {
			line = pe.Line
		}
		return run.id, s.failRun(context.WithoutCancel(ctx), run, code, line, nil)
	}
	// abort ends the run after an error of the server itself (cache, database): the source must
	// never stay «running», or no later import would start (07 7.3).
	abort := func(err error) (int64, error) {
		return 0, errors.Join(err, s.failRun(context.WithoutCancel(ctx), run, codeInterrupted, 0, nil))
	}
	if src.missing {
		return fail(&FetchError{Code: codeAccessMissing})
	}
	if src.Kind == kindSingle {
		if err := s.endUnchanged(ctx, run, nil, nil); err != nil {
			return abort(err)
		}
		return run.id, nil
	}
	sp, err := s.specOf(src)
	if err != nil {
		return abort(err)
	}
	lr, err := s.readList(ctx, sp)
	if err != nil {
		return fail(err)
	}
	validators := &liveq.SetLiveSourceValidatorsParams{ID: sourceID, Etag: nullString(lr.etag), LastModified: nullString(lr.lm), ContentSha256: nullString(lr.sha)}
	if lr.unchanged {
		if err := s.endUnchanged(ctx, run, nil, validators); err != nil {
			return abort(err)
		}
		return run.id, nil
	}
	s.setProgress(sourceID, 0, len(lr.list.Entries))
	jobs.Progress(ctx, 0, int64(len(lr.list.Entries)), "")
	ex, locks, favs, err := s.readState(ctx, sourceID)
	if err != nil {
		return abort(err)
	}
	pl := s.compare(lr.list, lr.account(), sp.scope.Rules.Targets, ex, locks, favs)
	pl.hostMis = lr.hostMis
	if why := holdReason(pl, src.GuardIncomplete == 1); why != nil {
		// The validators stay those of the applied list: the next run reads this list again.
		held = true
		hd := heldData{previewData: previewData{Kind: src.Kind, Base: lr.base, HostMis: lr.hostMis, Categories: lr.categories, List: lr.list},
			RulesRev: src.RulesRev, ETag: lr.etag, LastModified: lr.lm, SHA256: lr.sha}
		if err := s.holdRun(context.WithoutCancel(ctx), run, pl, why, hd); err != nil {
			return abort(err)
		}
		return run.id, nil
	}
	if err := s.apply(ctx, sourceID, src.LiveSource, pl, run, validators); err != nil {
		if ctx.Err() != nil || errors.Is(err, errRulesChanged) {
			return fail(errors.Join(ctx.Err(), err))
		}
		return abort(err)
	}
	s.setProgress(sourceID, len(lr.list.Entries), len(lr.list.Entries))
	jobs.Progress(ctx, int64(len(lr.list.Entries)), int64(len(lr.list.Entries)), "")
	s.afterApply(ctx)
	return run.id, nil
}

// errRulesChanged is the cause that ends a running import when the rules of its source change.
var errRulesChanged = errors.New("live catalog: rules of the source changed")

// trackImport makes the context of a running import that cancelImport ends.
func (s *Service) trackImport(ctx context.Context, sourceID int64) (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	s.mu.Lock()
	s.imports[sourceID] = cancel
	s.mu.Unlock()
	return ctx, func() {
		s.mu.Lock()
		delete(s.imports, sourceID)
		s.mu.Unlock()
		cancel(nil)
	}
}

// cancelImport ends the running import of a source after its rules changed: its connections
// were opened under the rules before (SM-02); the run fails as interrupted and changes nothing.
func (s *Service) cancelImport(sourceID int64) {
	s.mu.Lock()
	cancel := s.imports[sourceID]
	s.mu.Unlock()
	if cancel != nil {
		cancel(errRulesChanged)
	}
}

// startRun marks the source running (a conditional update: one run at a time) and records the
// run. check, when not nil, runs in the transaction that marks the source running, so nothing
// else runs between it and the run: an error of check leaves the source and its runs as they were
// and is the error of startRun.
func (s *Service) startRun(ctx context.Context, sourceID int64, trigger string, check func(q *liveq.Queries) error) (importRun, *sourceRow, error) {
	wq := liveq.New(s.db.Write)
	var n int64
	err := s.inTx(ctx, func(q *liveq.Queries) error {
		var err error
		if n, err = q.StartLiveSourceImport(ctx, sourceID); err != nil {
			return fmt.Errorf("start live import: %w", err)
		}
		if n == 0 || check == nil {
			return nil
		}
		return check(q)
	})
	if err != nil {
		return importRun{}, nil, err
	}
	if n == 0 {
		if _, err := s.read.GetLiveSource(ctx, sourceID); err != nil {
			return importRun{}, nil, notFound(err)
		}
		return importRun{}, nil, model.ErrLiveImportRunning
	}
	src, err := s.loadSource(ctx, s.read, sourceID)
	if err == nil {
		var id int64
		id, err = wq.InsertLiveSourceImport(ctx, liveq.InsertLiveSourceImportParams{SourceID: nullInt(sourceID), Trigger: trigger, Now: s.nowMs(), Outcome: "running"})
		if err == nil {
			return importRun{id: id, sourceID: sourceID, outcome: "ok"}, src, nil
		}
	}
	_ = wq.FinishLiveSourceImport(context.WithoutCancel(ctx), liveq.FinishLiveSourceImportParams{ID: sourceID, State: "failed", Error: nullString(codeInterrupted), Now: sql.NullInt64{Int64: s.nowMs(), Valid: true}})
	return importRun{}, nil, err
}

func (s *Service) failRun(ctx context.Context, run importRun, code string, line int, pl *plan) error {
	run.outcome = "failed"
	return s.inTx(ctx, func(q *liveq.Queries) error {
		if err := s.writeRun(ctx, q, run, pl, code, line); err != nil {
			return err
		}
		return s.finishSource(ctx, q, run.sourceID, "failed", code)
	})
}

func (s *Service) endUnchanged(ctx context.Context, run importRun, pl *plan, v *liveq.SetLiveSourceValidatorsParams) error {
	run.outcome = "unchanged"
	return s.inTx(ctx, func(q *liveq.Queries) error {
		if err := s.writeRun(ctx, q, run, pl, "", 0); err != nil {
			return err
		}
		if v != nil {
			if err := q.SetLiveSourceValidators(ctx, *v); err != nil {
				return err
			}
		}
		return s.finishSource(ctx, q, run.sourceID, "unchanged", "")
	})
}

// afterApply queues the logo job when logos wait.
func (s *Service) afterApply(ctx context.Context) {
	if s.queue == nil {
		return
	}
	n, err := s.read.CountQueuedLiveLogos(ctx)
	if err != nil || n == 0 {
		return
	}
	if _, err := s.queue.Enqueue(ctx, jobs.NewJob{Type: JobLogo, Priority: logoPriority, IdempotencyKey: JobLogo}); err != nil {
		s.log.Warn("queue live logos", "err", err)
	}
}

// previewData is the content of a preview run, kept 1 hour below <cache>/live/previews (07 3.2).
// It holds the stream addresses of the list, often with tokens in them: the file is encrypted and
// bound to its run like the columns (previewBinding; review of stage 1a, S9).
type previewData struct {
	Kind       string `json:"kind"`
	Base       string `json:"base,omitempty"`
	HostMis    bool   `json:"hostMismatch,omitempty"`
	Categories int    `json:"categories,omitempty"`
	List       *List  `json:"list"`
}

// TestSource fetches a new or stored source once and changes no channel (testLiveSource, S-2):
// a list gives a preview run with its items (S-3), a single stream is probed (Prober).
func (s *Service) TestSource(ctx context.Context, sourceID int64, w model.LiveSourceWrite) (model.LiveSourceTest, error) {
	if err := s.testSlot(); err != nil {
		return model.LiveSourceTest{}, err
	}
	defer s.testDone()
	var cur *sourceRow
	if sourceID != 0 {
		var err error
		if cur, err = s.loadSource(ctx, s.read, sourceID); err != nil {
			return model.LiveSourceTest{}, err
		}
		// Testing a stored source starts its resting period again at 30 minutes (04 5.3, stage 3).
		defer s.tellReception(ReceptionChange{SourceID: sourceID})
	}
	if cur == nil && w.Name == nil {
		name := "test"
		w.Name = &name
	}
	if w.URL != nil {
		// A local address outside the fixed targets of the source (those of the request, else the
		// stored ones) is never fetched (no oracle, 12 4.5), an unsupported scheme (a tuner, a
		// protocol of a later stage) never connected: the answer says so at once (contract
		// testLiveSource, AK-L-175), with the address the administrator entered himself (O-10).
		kind := deref(w.Kind, kindURL)
		if cur != nil {
			kind = cur.Kind
		}
		var tg []netguard.Target
		if cur != nil {
			tg = guardTargets(storedTargets(cur.targets))
		}
		if w.LocalTargets != nil {
			list, _, _, verr := s.resolveTargets(*w.LocalTargets, w.AdminID, cur.sourceID(), storedTargets(cur.targetRows()), nil)
			if verr != nil {
				return model.LiveSourceTest{}, verr
			}
			tg = guardTargets(list)
		}
		if u, code := s.checkSourceURL(*w.URL, kind, tg); u == nil && (code == codeLocalNotAllowed || code == codeUnsupportedScheme) {
			res := model.LiveSourceTest{Result: "error", Error: code}
			if pu, fault := parseEntryURL(strings.TrimSpace(*w.URL)); code == codeLocalNotAllowed && fault == "" {
				res.LocalHint = localHint(pu.u)
			}
			return res, nil
		}
	}
	// The stored credentials of an existing source are gone (a backup without secrets, RD-08):
	// without new ones nothing is fetched.
	if cur != nil && cur.missing && w.URL == nil && w.Username == nil && w.Password == nil {
		return model.LiveSourceTest{Result: "error", Error: codeAccessMissing}, nil
	}
	in, err := s.resolveWrite(ctx, w, cur)
	if err != nil {
		return model.LiveSourceTest{}, err
	}
	if in.kind == kindSingle {
		if s.prober == nil {
			return model.LiveSourceTest{}, ErrProbeUnavailable
		}
		t := Target{SourceID: sourceID, SourceKind: kindSingle, URL: secretURL(in.urlString()), Site: site(in.url),
			Origins: []string{in.defaultOrigin()}, Secure: in.url != nil && in.url.Scheme == "https", Credentials: inputCredentials(in),
			Scheme: in.url.Scheme, ListenInterface: in.listen, Rules: s.rules(in.targets)}
		if udpScheme(in.url.Scheme) {
			// A udp or rtp stream is received only once its group or sender is a confirmed target
			// (12 4.10); checkSourceURL refused it otherwise.
			e, _ := parseUDP(in.url)
			t.UDP = &UDPTarget{Group: e.group, Sender: e.sender, Port: e.port}
			t.Site = e.site(in.url.Scheme)
		}
		st, err := s.prober.Probe(ctx, t)
		if err != nil {
			return model.LiveSourceTest{}, err
		}
		if st.Code != "" {
			return model.LiveSourceTest{Result: "error", Error: testCode(st.Code), Stream: &st}, nil
		}
		return model.LiveSourceTest{Result: "single_stream", Stream: &st}, nil
	}
	// A test has a transport of its own with the targets of the request (SM-02): it never shares a
	// connection with the source it may describe, and the transport is dropped afterwards.
	scope := s.newTestScope(in.targets)
	defer s.forgetScope(scope)
	sp := listSpec{kind: in.kind, url: in.urlString(), user: in.user, pass: in.pass, cred: inputCredentials(in),
		origins: append([]string{in.defaultOrigin()}, in.adminOrigins...), scope: scope}
	if in.kind == kindFile {
		switch {
		case in.uploadID != "":
			sp.file, _ = s.uploadPath(in.uploadID)
		case cur != nil:
			sp.file, _ = s.cachePath("sources", sourceFile(sourceID))
		}
	}
	lr, err := s.readList(ctx, sp)
	if err != nil {
		res := model.LiveSourceTest{Result: "error", Error: testCode(fetchCode(err))}
		var pe *ParseError
		if errors.As(err, &pe) {
			res.ErrorLine = pe.Line
		}
		return res, nil
	}
	ex, locks, favs, err := s.readState(ctx, sourceID)
	if err != nil {
		return model.LiveSourceTest{}, err
	}
	pl := s.compare(lr.list, lr.account(), guardTargets(in.targets), ex, locks, favs)
	previewID, err := s.storePreview(ctx, sourceID, in.kind, lr, pl)
	if err != nil {
		return model.LiveSourceTest{}, err
	}
	out := model.LiveSourceTest{PreviewImportID: previewID, LocalNotAllowed: localRows(pl.local)}
	entries, groups, logos := len(lr.list.Entries), map[string]bool{}, 0
	for _, e := range lr.list.Entries {
		if e.Group != "" {
			groups[e.Group] = true
		}
		if e.Logo != "" {
			logos++
		}
	}
	ng := len(groups)
	if in.kind == kindXtream {
		out.Result = "xtream_ok"
		out.XtreamChannels, out.XtreamGroups = &entries, &lr.categories
	} else {
		out.Result = "playlist"
		out.Entries, out.Groups, out.WithLogo = &entries, &ng, &logos
	}
	return out, nil
}

// newTestScope is the scope of a test: a negative number of its own, never a source id.
func (s *Service) newTestScope(list []netTarget) Scope {
	s.mu.Lock()
	s.testScope--
	id := s.testScope
	s.mu.Unlock()
	return Scope{SourceID: id, RulesRev: 1, Rules: s.rules(list)}
}

func (s *Service) forgetScope(sc Scope) {
	if f, ok := s.fetch.(interface{ Forget(int64) }); ok {
		f.Forget(sc.SourceID)
	}
}

func deref(p *string, def string) string {
	if p == nil {
		return def
	}
	return *p
}

func inputCredentials(in *sourceInput) Credentials {
	r := &sourceRow{LiveSource: liveq.LiveSource{Kind: in.kind}, user: in.user, pass: in.pass, ua: in.ua, headers: in.headers}
	return r.credentials()
}

// testCode maps a code of the import to the closed list of LiveSourceTest.error.
func testCode(code string) string {
	switch code {
	case codeAuthRejected, codeTimeout, codeLocalNotAllowed, codeHLSManifest, codeUnsupportedScheme, codeNotAPlaylist, codeTooLarge, "drm":
		return code
	case codeLineTooLong, codeTooManyEntries:
		return codeTooLarge
	case codeTruncated, codeInvalidResponse, codeTooDeep, codeFileMissing, "not_a_stream", "no_picture", "playlist_invalid":
		return codeNotAPlaylist
	case codeRedirectDowngrade, "https_downgrade":
		return codeRedirectDowngrade
	case codeTooManyRedirects, "redirect_limit", "redirect_loop":
		return codeTooManyRedirects
	case codeAccessMissing:
		return codeAccessMissing
	case "unsupported":
		return codeUnsupportedScheme
	}
	return codeUnreachable
}

// testSlot allows one test at a time and at most one per second (429 live_too_fast).
func (s *Service) testSlot() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if wait := testInterval - now.Sub(s.lastTest); s.testing || wait > 0 {
		return &model.LiveTooFastError{RetryAfter: max(wait, testInterval)}
	}
	s.testing, s.lastTest = true, now
	return nil
}

func (s *Service) testDone() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.testing = false
}

// storePreview records a preview run with its items and keeps its content 1 hour.
func (s *Service) storePreview(ctx context.Context, sourceID int64, kind string, lr *listRead, pl *plan) (int64, error) {
	var id int64
	err := s.inTx(ctx, func(q *liveq.Queries) error {
		var err error
		id, err = q.InsertLiveSourceImport(ctx, liveq.InsertLiveSourceImportParams{SourceID: nullInt(sourceID), Trigger: "test", Now: s.nowMs(), Outcome: "preview"})
		if err != nil {
			return fmt.Errorf("insert live preview: %w", err)
		}
		return s.writeRun(ctx, q, importRun{id: id, sourceID: sourceID, outcome: "preview"}, pl, "", 0)
	})
	if err != nil {
		return 0, err
	}
	p, err := s.cachePath("previews", previewFile(id))
	if err != nil {
		return id, nil // without a cache the preview cannot be applied, but the test answered
	}
	b, err := json.Marshal(previewData{Kind: kind, Base: lr.base, HostMis: lr.hostMis, Categories: lr.categories, List: lr.list})
	if err == nil {
		var sealed string
		if sealed, err = s.keys.EncryptBound(string(b), previewBinding(id)); err == nil {
			err = os.WriteFile(p, []byte(sealed), 0o600)
		}
	}
	if err != nil {
		return 0, fmt.Errorf("store live preview: %w", err)
	}
	return id, nil
}

// previewBinding binds the file of a preview to its run.
func previewBinding(id int64) secrets.Binding {
	return secrets.Binding{Table: "live_source_imports", Column: "preview_file", Row: id}
}

// applyPreview applies exactly the state of a preview run to source sourceID (S-3); excluded
// holds the sequence numbers of new entries the administrator unticked (LA-04).
func (s *Service) applyPreview(ctx context.Context, sourceID, previewID int64, excluded []int, trigger string) (int64, error) {
	pr, err := s.read.GetLiveSourceImport(ctx, previewID)
	var verr *model.ValidationError
	if err != nil || pr.Outcome != "preview" || (pr.SourceID.Valid && pr.SourceID.Int64 != sourceID) ||
		s.now().Sub(time.UnixMilli(pr.StartedAt)) > previewTTL {
		return 0, verr.Add("previewImportId", "not_found")
	}
	p, err := s.cachePath("previews", previewFile(previewID))
	if err != nil {
		return 0, verr.Add("previewImportId", "not_found")
	}
	b, err := os.ReadFile(p) //nolint:gosec // G304: below <cache>/live
	var pd previewData
	if err != nil {
		return 0, verr.Add("previewImportId", "not_found")
	}
	plain, err := s.keys.DecryptBound(string(b), previewBinding(previewID))
	if err != nil || json.Unmarshal([]byte(plain), &pd) != nil || pd.List == nil {
		return 0, verr.Add("previewImportId", "not_found")
	}
	run, src, err := s.startRun(ctx, sourceID, trigger, nil)
	if err != nil {
		return 0, err
	}
	held := false
	defer func() { s.runEnded(ctx, sourceID, held) }()
	lr := &listRead{list: pd.List, base: pd.Base, hostMis: pd.HostMis}
	ex, locks, favs, err := s.readState(ctx, sourceID)
	if err != nil {
		return 0, errors.Join(err, s.failRun(context.WithoutCancel(ctx), run, codeInterrupted, 0, nil))
	}
	pl := s.compare(lr.list, lr.account(), guardTargets(storedTargets(src.targets)), ex, locks, favs)
	pl.hostMis = lr.hostMis
	for _, seq := range excluded {
		if i := seq - 1; i >= 0 && i < len(pl.items) && pl.items[i].kind == itemNew {
			pl.items[i].excluded = true
		}
	}
	if why := holdReason(pl, src.GuardIncomplete == 1); why != nil {
		held = true
		pd.Kind = src.Kind
		if err := s.holdRun(context.WithoutCancel(ctx), run, pl, why, heldData{previewData: pd, RulesRev: src.RulesRev}); err != nil {
			return 0, errors.Join(err, s.failRun(context.WithoutCancel(ctx), run, codeInterrupted, 0, nil))
		}
		return run.id, nil
	}
	if err := s.apply(ctx, sourceID, src.LiveSource, pl, run, nil); err != nil {
		return 0, errors.Join(err, s.failRun(context.WithoutCancel(ctx), run, codeInterrupted, 0, nil))
	}
	// The channels are in: a preview left behind (a cancelled request) only waits for the sweep
	// (Sweep, 1 hour), it never turns the applied run into an error.
	if err := liveq.New(s.db.Write).DeleteLiveSourceImport(context.WithoutCancel(ctx), previewID); err != nil {
		s.log.WarnContext(ctx, "live preview not deleted", "import_id", previewID, "err", err)
	} else {
		_ = os.Remove(p)
	}
	s.afterApply(ctx)
	return run.id, nil
}

// SourceImports returns the last 10 runs of a source (listLiveSourceImports).
func (s *Service) SourceImports(ctx context.Context, sourceID int64) ([]model.LiveImport, error) {
	if _, err := s.read.GetLiveSource(ctx, sourceID); err != nil {
		return nil, notFound(err)
	}
	rows, err := s.read.ListLiveSourceImports(ctx, nullInt(sourceID))
	if err != nil {
		return nil, fmt.Errorf("list live imports: %w", err)
	}
	out := make([]model.LiveImport, len(rows))
	for i, r := range rows {
		out[i] = importModel(r)
	}
	return out, nil
}

// Import returns a run or a preview (getLiveSourceImport).
func (s *Service) Import(ctx context.Context, importID int64) (model.LiveImport, error) {
	r, err := s.read.GetLiveSourceImport(ctx, importID)
	if err != nil {
		return model.LiveImport{}, notFound(err)
	}
	return importModel(r), nil
}

func importModel(r liveq.LiveSourceImport) model.LiveImport {
	var c counters
	_ = json.Unmarshal([]byte(r.Counters), &c)
	// The reason of a held run sits next to the counters (SetLiveSourceImportHeld).
	var h struct {
		Kind   string `json:"held_kind"`
		Before int    `json:"held_before"`
		After  int    `json:"held_after"`
	}
	_ = json.Unmarshal([]byte(r.Counters), &h)
	var held *model.LiveHeldReason
	if r.Outcome == "held" && h.Kind != "" {
		held = &model.LiveHeldReason{Kind: h.Kind, Before: h.Before, After: h.After}
	}
	counts := map[string]int{"new": c.New, "changed": c.Changed, "missing": c.Missing, "duplicates": c.Duplicates,
		"faulty": c.Faulty, "unchanged": c.Unchanged, "blockedLocal": c.BlockedLocal, "drm": c.DRM}
	if c.GroupsSkipped > 0 {
		counts["groupsSkipped"] = c.GroupsSkipped
	}
	return model.LiveImport{
		ID: r.ID, Trigger: r.Trigger, Outcome: r.Outcome, StartedAt: time.UnixMilli(r.StartedAt), FinishedAt: msTime(r.FinishedAt),
		Counts: counts, Error: r.Error.String, ErrorLine: int(r.ErrorLine.Int64), HeldReason: held,
	}
}

// ImportItems lists the items of a run or preview (listLiveSourceImportItems), limit 1 to 500.
func (s *Service) ImportItems(ctx context.Context, importID int64, q model.LiveImportItemQuery) (model.LiveImportItemPage, error) {
	if _, err := s.read.GetLiveSourceImport(ctx, importID); err != nil {
		return model.LiveImportItemPage{}, notFound(err)
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	limit = min(limit, 500)
	kinds := q.Kinds
	if kinds == nil {
		kinds = []string{}
	}
	kb, _ := json.Marshal(kinds)
	rows, err := s.read.ListLiveSourceImportItems(ctx, liveq.ListLiveSourceImportItemsParams{ImportID: importID, Kinds: string(kb), Off: int64(max(q.Offset, 0)), Lim: int64(limit)})
	if err != nil {
		return model.LiveImportItemPage{}, fmt.Errorf("list live import items: %w", err)
	}
	total, err := s.read.CountLiveSourceImportItems(ctx, liveq.CountLiveSourceImportItemsParams{ImportID: importID, Kinds: string(kb)})
	if err != nil {
		return model.LiveImportItemPage{}, fmt.Errorf("count live import items: %w", err)
	}
	page := model.LiveImportItemPage{Items: make([]model.LiveImportItem, len(rows)), Total: int(total), Offset: max(q.Offset, 0)}
	for i, r := range rows {
		var d itemDetail
		_ = json.Unmarshal([]byte(r.Detail.String), &d)
		page.Items[i] = model.LiveImportItem{Seq: int(r.Seq), Kind: r.Kind, ChannelID: r.ChannelID.Int64, EntryName: r.EntryName.String,
			Line: int(r.Line.Int64), Changes: d.Changes, Excluded: r.Excluded == 1, Kept: d.Kept, Favorites: d.Favorites, Reason: d.Reason}
	}
	return page, nil
}
