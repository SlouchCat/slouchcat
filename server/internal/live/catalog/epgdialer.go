package catalog

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"sync"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The dialer of the EPG sources (concept 28 stage 2, E-28-25 (a); 09 2.1 and 3.2, 12 4.3 and 4.5,
// SM-01, SM-13): package live/epg fetches the XMLTV file of a source only through it, never with a
// client of its own. A url source has its own transport with a guard of its own fixed targets
// (live_net_targets.epg_source_id): public addresses are allowed, an address in the home network
// only inside these targets, never loopback or the server itself, checked at the address really
// dialled, after every redirect too. The targets of a live source never hold for an EPG source,
// and the targets of an EPG source never for anything else. An xtream source fetches xmltv.php of
// its input source with the credentials, the transport and the fixed targets of that live source.
// A change of the targets (or of the rules of the input source) ends a running fetch, while the
// body is read too, with codeInterrupted. The images of a file never use a target (SM-13): they go
// through the transport of no source.

// EPGFetch is one GET of the file of an EPG source.
type EPGFetch struct {
	// URL is the address of a url source, decrypted by package live/epg; it never reaches a log or
	// an error (netguard.Clean). FetchXtreamEPG builds its address itself and ignores it.
	URL string
	// ETag and LastModified make the fetch conditional (If-None-Match, If-Modified-Since); a 304
	// is Response.NotModified with no body.
	ETag, LastModified string
	// MaxBytes is the limit of the body as it comes (packed or not, 09 12); Accept-Encoding is
	// identity, so the bytes are the file as the source serves it.
	MaxBytes int64
}

// EPGDialer fetches the files of the EPG sources (package live/epg, stage 2 P5). Errors are
// *FetchError with a stable code: local_not_allowed for an address outside the targets (no
// connection was made), interrupted when the targets changed during the fetch, and the codes of
// Fetcher.Get otherwise.
type EPGDialer interface {
	// FetchEPG fetches r.URL for the stored url source epgSourceID with its own fixed targets.
	FetchEPG(ctx context.Context, epgSourceID int64, r EPGFetch) (*Response, error)
	// TestEPG fetches r.URL for testLiveEpgSource with the targets of plan, the checked and not
	// yet stored localTargets of the write (CheckEPGTargets), on a transport of its own.
	TestEPG(ctx context.Context, plan *EPGTargetPlan, r EPGFetch) (*Response, error)
	// FetchXtreamEPG fetches xmltv.php of the Xtream source inputSourceID (09 2.1) with its
	// credentials, its transport and its fixed targets; model.ErrNotFound for another source.
	FetchXtreamEPG(ctx context.Context, inputSourceID int64, r EPGFetch) (*Response, error)
}

// EPGTargetPlan is a checked list of the fixed targets of an EPG source (CheckEPGTargets): the
// whole new list against the stored one, with the confirmTokens of its new targets.
type EPGTargetPlan struct {
	owner        Owner // the EPG source the tokens were resolved for (ID 0: a new one)
	adminID      int64
	cur, targets []netTarget
	changed      bool
	tokens       []tokenUse
	events       []netTargetEvent // written by WriteEPGTargets or RevokeEPGTargets
}

// Changed reports a list that differs from the stored one.
func (p *EPGTargetPlan) Changed() bool { return p != nil && p.changed }

// Count is the number of targets of the list.
func (p *EPGTargetPlan) Count() int {
	if p == nil {
		return 0
	}
	return len(p.targets)
}

// Owner is the owner of fixed targets: a live source or, with EPG, an EPG source (stage 2,
// E-28-25 (a)); ID 0 is a new one. A confirmToken is bound to its owner, so a target confirmed
// for one never holds for another, of either kind.
type Owner struct {
	EPG bool
	ID  int64
}

var _ EPGDialer = (*Service)(nil)

// acceptXMLTV is the Accept header of an EPG file.
const acceptXMLTV = "application/xml, text/xml, application/gzip;q=0.9, */*;q=0.5"

// errEPGTargetsChanged is the cause that ends a running fetch of an EPG source when its targets
// (or, for an xtream source, the rules of its input source) change.
var errEPGTargetsChanged = errors.New("live catalog: targets of the EPG source changed")

// epgState is the EPG dialer in memory: the rule revision of every EPG source, raised by each
// change of its targets (the table has none, 07 3.2), and the running fetches per owner, which a
// change ends. Its zero value is ready.
type epgState struct {
	mu    sync.Mutex
	rev   map[int64]int64
	runs  map[scopeKey]map[*epgRun]struct{}
	watch sync.Once
}

type epgRun struct{ cancel context.CancelCauseFunc }

// epgBegin registers a fetch of owner k before its rules are read, so a change committed after
// the read ends it; rev is the revision of an EPG source for its scope.
func (s *Service) epgBegin(ctx context.Context, k scopeKey) (context.Context, int64, func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	r := &epgRun{cancel: cancel}
	e := &s.epg
	e.mu.Lock()
	if e.runs == nil {
		e.runs, e.rev = map[scopeKey]map[*epgRun]struct{}{}, map[int64]int64{}
	}
	if e.runs[k] == nil {
		e.runs[k] = map[*epgRun]struct{}{}
	}
	e.runs[k][r] = struct{}{}
	rev := e.rev[k.id] + 1
	e.mu.Unlock()
	return ctx, rev, func() {
		e.mu.Lock()
		delete(e.runs[k], r)
		if len(e.runs[k]) == 0 {
			delete(e.runs, k)
		}
		e.mu.Unlock()
		cancel(nil)
	}
}

// epgInterrupt ends every running fetch of owner k; for an EPG source it raises the revision and
// drops the transport, so no connection opened under the old targets is used again (SM-02).
func (s *Service) epgInterrupt(k scopeKey) {
	e := &s.epg
	e.mu.Lock()
	if k.epg && e.rev != nil {
		e.rev[k.id]++
	}
	runs := make([]*epgRun, 0, len(e.runs[k]))
	for r := range e.runs[k] {
		runs = append(runs, r)
	}
	e.mu.Unlock()
	for _, r := range runs {
		r.cancel(errEPGTargetsChanged)
	}
	if f, ok := s.fetch.(interface{ ForgetEPG(int64) }); ok && k.epg {
		f.ForgetEPG(k.id)
	}
}

// epgWatch ends the xtream fetches of a live source whose rules changed or that was removed.
func (s *Service) epgWatch() {
	s.epg.watch.Do(func() {
		s.OnSourceChange(func(c SourceChange) { s.epgInterrupt(scopeKey{id: c.SourceID}) })
	})
}

// epgGet performs one fetch of owner k: prepare reads the rules after the fetch is registered;
// done runs when the fetch ends (the body closed or an error).
func (s *Service) epgGet(ctx context.Context, k scopeKey, prepare func(rev int64) (Request, error), done func()) (*Response, error) {
	ctx, rev, release := s.epgBegin(ctx, k)
	end := sync.OnceFunc(func() {
		release()
		if done != nil {
			done()
		}
	})
	r, err := prepare(rev)
	if err != nil {
		end()
		return nil, err
	}
	r.Identity = true
	if r.Accept == "" {
		r.Accept = acceptXMLTV
	}
	resp, err := s.fetch.Get(ctx, r)
	if err != nil {
		end()
		return nil, epgErr(ctx, err)
	}
	if resp.Body == nil {
		end()
		return resp, nil
	}
	resp.Body = &epgBody{rc: resp.Body, ctx: ctx, end: end}
	return resp, nil
}

// epgErr is codeInterrupted when the targets changed during the fetch.
func epgErr(ctx context.Context, err error) error {
	if errors.Is(context.Cause(ctx), errEPGTargetsChanged) {
		return &FetchError{Code: codeInterrupted}
	}
	return err
}

// epgBody is the body of an EPG fetch: an error after a change of the targets is
// codeInterrupted; Close ends the fetch.
type epgBody struct {
	rc  io.ReadCloser
	ctx context.Context //nolint:containedctx // the fetch's own context, which a change of the targets ends
	end func()
}

func (b *epgBody) Read(p []byte) (int, error) {
	n, err := b.rc.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = epgErr(b.ctx, err)
	}
	return n, err
}

func (b *epgBody) Close() error {
	err := b.rc.Close()
	b.end()
	return err
}

// FetchEPG fetches the file of the url EPG source epgSourceID with its own fixed targets only:
// its transport is apart from the live sources', so no target of a live source holds for it
// (AK-L-367). A change of its targets ends the fetch (EPGTargetsSaved).
func (s *Service) FetchEPG(ctx context.Context, epgSourceID int64, r EPGFetch) (*Response, error) {
	o := Owner{EPG: true, ID: epgSourceID}
	if epgSourceID <= 0 {
		return nil, model.ErrNotFound
	}
	return s.epgGet(ctx, scopeKey{epg: true, id: epgSourceID}, func(rev int64) (Request, error) {
		rows, err := s.ownerTargets(ctx, s.read, o)
		if err != nil {
			return Request{}, err
		}
		return Request{URL: r.URL, Scope: Scope{EPGSourceID: epgSourceID, RulesRev: rev, Rules: s.rules(storedTargets(rows))},
			ETag: r.ETag, LastModified: r.LastModified, MaxBytes: r.MaxBytes}, nil
	}, nil)
}

// TestEPG fetches r.URL with the targets of plan (nil: none) on a transport of its own, dropped
// when the fetch ends.
func (s *Service) TestEPG(ctx context.Context, plan *EPGTargetPlan, r EPGFetch) (*Response, error) {
	var list []netTarget
	if plan != nil {
		list = plan.targets
	}
	sc := s.newTestScope(list)
	return s.epgGet(ctx, sc.key(), func(int64) (Request, error) {
		return Request{URL: r.URL, Scope: sc, ETag: r.ETag, LastModified: r.LastModified, MaxBytes: r.MaxBytes}, nil
	}, func() { s.forgetScope(sc) })
}

// FetchXtreamEPG fetches xmltv.php of the Xtream source inputSourceID with its credentials (to its
// fixed origins only), its transport and its fixed targets at its rule revision; a change of its
// rules or its removal ends the fetch. codeAccessMissing while the source lacks its access.
func (s *Service) FetchXtreamEPG(ctx context.Context, inputSourceID int64, r EPGFetch) (*Response, error) {
	s.epgWatch()
	return s.epgGet(ctx, scopeKey{id: inputSourceID}, func(int64) (Request, error) {
		src, err := s.loadSource(ctx, s.read, inputSourceID)
		switch {
		case err != nil:
			return Request{}, err
		case src.Kind != kindXtream:
			return Request{}, model.ErrNotFound
		case src.missing:
			return Request{}, &FetchError{Code: codeAccessMissing}
		}
		a, err := newXtreamAccount(src.url, src.user, src.pass)
		if err != nil {
			return Request{}, err
		}
		return Request{URL: a.xmltvURL(), Scope: Scope{SourceID: src.ID, RulesRev: src.RulesRev, Rules: s.rules(storedTargets(src.targets))},
			Origins: src.originList(), Credentials: src.credentials(), ETag: r.ETag, LastModified: r.LastModified, MaxBytes: r.MaxBytes}, nil
	}, nil)
}

// xmltvURL is the address of the programme guide of the panel (09 2.1); built in memory only.
func (a xtreamAccount) xmltvURL() string {
	u := *a.base
	u.Path += "/xmltv.php"
	u.RawQuery = url.Values{"username": {a.user}, "password": {a.pass}}.Encode()
	return u.String()
}

// CheckEPGTargets checks LiveEPGSourceWrite.localTargets of the EPG source epgSourceID (0: a new
// one) against its stored targets by the rules of the live sources (resolveTargets: an entry
// with id keeps a stored one, a new one needs the confirmToken resolved for this EPG source,
// a network or a range wideConfirm, never a gateway, loopback or the server itself), tcp only
// (Z-5), at most 16. list nil keeps the stored targets. Errors of the entries go to verr under
// localTargets[i]; err is a failed read.
func (s *Service) CheckEPGTargets(ctx context.Context, epgSourceID, adminID int64, list *[]model.LiveNetTargetWrite, verr *model.ValidationError) (*EPGTargetPlan, *model.ValidationError, error) {
	o := Owner{EPG: true, ID: epgSourceID}
	rows, err := s.ownerTargets(ctx, s.read, o)
	if err != nil {
		return nil, verr, err
	}
	p := &EPGTargetPlan{owner: o, adminID: adminID, cur: storedTargets(rows)}
	p.targets = p.cur
	if list != nil {
		p.targets, p.changed, p.tokens, verr = s.resolveOwnerTargets(*list, adminID, o, p.cur, verr)
	}
	return p, verr, nil
}

// WriteEPGTargets stores plan in the caller's transaction q for the EPG source epgSourceID (a new
// source: the id of its insert), after every other check of the write; nothing for an unchanged
// plan. A 409 live_conflict (changed) when another save changed the targets since CheckEPGTargets,
// a 422 when a confirmToken was spent before. Every change writes an event net_target_confirmed
// or net_target_revoked with epg_source_id in its detail (SM-41).
func (s *Service) WriteEPGTargets(ctx context.Context, q *liveq.Queries, epgSourceID int64, p *EPGTargetPlan, now int64) error {
	if !p.Changed() {
		return nil
	}
	if p.owner.ID != 0 && p.owner.ID != epgSourceID {
		return fmt.Errorf("live catalog: targets checked for EPG source %d, written for %d", p.owner.ID, epgSourceID)
	}
	o := Owner{EPG: true, ID: epgSourceID}
	rows, err := s.ownerTargets(ctx, q, o)
	if err != nil {
		return err
	}
	if !slices.EqualFunc(storedTargets(rows), p.cur, func(a, b netTarget) bool { return a.id == b.id }) {
		return &model.LiveConflictError{Reason: model.LiveConflictChanged}
	}
	if err := s.spendTokens(p.tokens); err != nil {
		return err
	}
	p.events, err = s.writeOwnerTargets(ctx, q, o, p.cur, p.targets, p.adminID, now)
	return err
}

// RevokeEPGTargets writes an event net_target_revoked for every target of the EPG source
// epgSourceID in the caller's transaction before the source is deleted: the cascade removes the
// rows, the log of the administration keeps each (SM-41). The operation names no administrator.
// The plan goes to EPGTargetsSaved after the commit.
func (s *Service) RevokeEPGTargets(ctx context.Context, q *liveq.Queries, epgSourceID, now int64) (*EPGTargetPlan, error) {
	o := Owner{EPG: true, ID: epgSourceID}
	rows, err := s.ownerTargets(ctx, q, o)
	if err != nil {
		return nil, err
	}
	p := &EPGTargetPlan{owner: o, cur: storedTargets(rows)}
	p.changed = len(p.cur) > 0
	for _, t := range p.cur {
		e := netTargetEvent{kind: eventNetRevoked, t: t}
		if err := s.netOwnerEvent(ctx, q, o, e, 0, "", now); err != nil {
			return nil, err
		}
		p.events = append(p.events, e)
	}
	return p, nil
}

// EPGTargetsSaved runs after the commit of WriteEPGTargets or RevokeEPGTargets: a warning line per
// change (the trace of the administration, SM-41), and a changed list ends every running fetch of
// the source with codeInterrupted and drops its transport (09 3.2). Confirming a target of an EPG
// source raises no rule revision of a live source.
func (s *Service) EPGTargetsSaved(ctx context.Context, epgSourceID int64, p *EPGTargetPlan) {
	if !p.Changed() {
		return
	}
	s.logOwnerTargets(ctx, Owner{EPG: true, ID: epgSourceID}, p.adminID, p.events)
	s.epgInterrupt(scopeKey{epg: true, id: epgSourceID})
}

// EPGTargets returns the stored targets of an EPG source (LiveEPGSource.localTargets).
func (s *Service) EPGTargets(ctx context.Context, epgSourceID int64) ([]model.LiveNetTarget, error) {
	rows, err := s.ownerTargets(ctx, s.read, Owner{EPG: true, ID: epgSourceID})
	if err != nil {
		return nil, err
	}
	return targetModels(rows), nil
}

// BlockedEPGURL reports the address of a url EPG source that is never fetched: an http or https
// host in the home network (Options.LocalTarget) outside the targets of plan (nil: none), checked
// without a connection (the save answers url local_not_allowed, 12 4.5); hint is its
// LiveLocalHint for testLiveEpgSource. A hostname is never blocked here: the guard decides at
// the address it resolves to.
func (s *Service) BlockedEPGURL(plan *EPGTargetPlan, u *url.URL) (bool, *model.LiveLocalHint) {
	var list []netTarget
	if plan != nil {
		list = plan.targets
	}
	if !s.blockedURL(guardTargets(list), u) {
		return false, nil
	}
	return true, localHint(u)
}
