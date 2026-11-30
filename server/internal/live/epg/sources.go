package epg

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/store/epgq"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The EPG sources of the administration (LA-10, contract 1.49.0, 09 2): list, test, create,
// change, delete, order and the runs of a source. No answer carries the address of a source
// (T-28): url_enc is sealed and bound to its row, only its site is shown.

// Kinds of EPG sources.
const (
	kindFile   = "file"
	kindURL    = "url"
	kindXtream = "xtream"
)

// Bounds of a source (contract LiveEpgSourceWrite, 09 2.4 and 2.5).
const (
	maxNameRunes    = 200
	maxURLBytes     = 2048
	maxShiftMinutes = 720
	minEveryMinutes = 60
	maxEveryMinutes = 7 * 24 * 60
	// defaultEvery is the interval of a new url or xtream source (09 2.5).
	defaultEvery = 24 * 60
	maxSources   = 100 // LiveEpgSourceOrder.epgSourceIds
	// refreshInterval is the least time between two runs started by hand (429 live_too_fast).
	refreshInterval = 10 * time.Second
	testInterval    = time.Second
	tableSources    = "live_epg_sources"
)

// EPGSources lists every source in the order of the automatic mapping (listLiveEpgSources).
func (s *Service) EPGSources(ctx context.Context) ([]model.LiveEPGSource, error) {
	rows, err := s.read.ListLiveEPGSources(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live epg sources: %w", err)
	}
	st, err := s.stats(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]model.LiveEPGSource, 0, len(rows))
	for _, r := range rows {
		m, err := s.sourceModel(ctx, r, st)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// epgSource returns one source as the administration sees it.
func (s *Service) epgSource(ctx context.Context, id int64) (model.LiveEPGSource, error) {
	r, err := s.read.GetLiveEPGSource(ctx, id)
	if err != nil {
		return model.LiveEPGSource{}, notFound(err)
	}
	st, err := s.stats(ctx)
	if err != nil {
		return model.LiveEPGSource{}, err
	}
	return s.sourceModel(ctx, r, st)
}

// sourceStats are the numbers of every source (LiveEpgSource.counts, until).
type sourceStats struct {
	epg    map[int64]epgq.ImpSourceStatsRow
	mapped map[int64]int
}

func (s *Service) stats(ctx context.Context) (sourceStats, error) {
	st := sourceStats{epg: map[int64]epgq.ImpSourceStatsRow{}, mapped: map[int64]int{}}
	db, err := s.file()
	if err != nil {
		return st, err
	}
	rows, err := epgq.New(db.Read).ImpSourceStats(ctx)
	if err != nil {
		return st, fmt.Errorf("live epg source numbers: %w", err)
	}
	for _, r := range rows {
		st.epg[r.SourceID] = r
	}
	mapped, err := s.read.CountLiveEPGMapped(ctx)
	if err != nil {
		return st, fmt.Errorf("live epg mapped channels: %w", err)
	}
	for _, m := range mapped {
		st.mapped[m.EpgSourceID] = int(m.Mapped)
	}
	return st, nil
}

func (s *Service) sourceModel(ctx context.Context, r liveq.LiveEpgSource, st sourceStats) (model.LiveEPGSource, error) {
	m := model.LiveEPGSource{ID: r.ID, Kind: r.Kind, Name: r.Name, Position: int(r.Position), Enabled: r.Enabled == 1,
		Site: r.Site.String, InputSourceID: r.InputSourceID.Int64, NaiveTZ: r.NaiveTz, ShiftMinutes: int(r.ShiftMinutes),
		PreferredLanguage: r.PreferredLang.String, State: r.State, StateReason: r.StateReason.String,
		LastSuccessAt: msTime(r.LastSuccessAt), LastAttemptAt: msTime(r.LastAttemptAt), NextFetchAt: msTime(r.NextFetchAt)}
	if r.Kind != kindFile {
		every := int(r.EveryMinutes.Int64) // 0: only by hand
		m.EveryMinutes = &every
		if r.Enabled == 0 || !r.EveryMinutes.Valid {
			m.NextFetchAt = time.Time{}
		}
	}
	m.Stale = stale(r, s.now())
	if r.Kind == kindFile {
		if _, err := os.Stat(s.sourceFile(r.ID)); err != nil {
			m.FileMissing = true
		}
	}
	if r.InputSourceID.Valid {
		if in, err := s.read.GetLiveEPGInputSource(ctx, r.InputSourceID.Int64); err == nil {
			m.InputSourceName = in.Name
		}
	}
	if e, ok := st.epg[r.ID]; ok {
		m.Channels, m.Programmes = int(e.Channels), int(e.Programmes)
		if e.UntilUtc > 0 {
			m.Until = time.UnixMilli(e.UntilUtc)
		}
	}
	m.Mapped = st.mapped[r.ID]
	if s.targets != nil && r.Kind == kindURL {
		t, err := s.targets.EPGTargets(ctx, r.ID)
		if err != nil {
			return m, err
		}
		m.LocalTargets = t
	}
	return m, nil
}

// stale reports «Programmdaten vom …»: the last successful import is older than twice the
// interval (09 3.6); a source without an interval is never stale.
func stale(r liveq.LiveEpgSource, now time.Time) bool {
	if !r.LastSuccessAt.Valid || !r.EveryMinutes.Valid || r.EveryMinutes.Int64 <= 0 {
		return false
	}
	return now.Sub(time.UnixMilli(r.LastSuccessAt.Int64)) > 2*time.Duration(r.EveryMinutes.Int64)*time.Minute
}

// Stale reports «Programmdaten vom …» of the source epgSourceID for the guide (AK-L-113): its
// last successful import with whether it is older than twice the interval.
func (s *Service) Stale(ctx context.Context, epgSourceID int64) (asOf time.Time, isStale bool, err error) {
	r, err := s.read.GetLiveEPGSource(ctx, epgSourceID)
	if err != nil {
		return time.Time{}, false, notFound(err)
	}
	return msTime(r.LastSuccessAt), stale(r, s.now()), nil
}

func msTime(v sql.NullInt64) time.Time {
	if !v.Valid {
		return time.Time{}
	}
	return time.UnixMilli(v.Int64)
}

// sourceInput is a checked write: the new state of a source.
type sourceInput struct {
	kind, name    string
	enabled       bool
	url           *url.URL // url: the address; nil unchanged on update
	site          string
	uploadID      string // file: a new upload
	inputSourceID int64
	zone          string
	shift         int
	lang          string
	every         int // minutes; 0 only by hand
	plan          *catalog.EPGTargetPlan
	// what changed (update): the address, the file, the settings the import reads, the targets
	urlChanged, fileChanged, readChanged, enabledNow bool
}

// resolveWrite checks w against the stored source cur (nil: a new one) and returns the new state.
func (s *Service) resolveWrite(ctx context.Context, epgSourceID int64, w model.LiveEPGSourceWrite, cur *liveq.LiveEpgSource) (*sourceInput, error) {
	var verr *model.ValidationError
	in := &sourceInput{enabled: true, zone: "UTC", every: defaultEvery}
	if cur != nil {
		in.kind, in.name, in.enabled, in.site = cur.Kind, cur.Name, cur.Enabled == 1, cur.Site.String
		in.inputSourceID, in.zone, in.shift, in.lang = cur.InputSourceID.Int64, cur.NaiveTz, int(cur.ShiftMinutes), cur.PreferredLang.String
		in.every = int(cur.EveryMinutes.Int64)
		if w.Kind != nil && *w.Kind != cur.Kind {
			verr = verr.Add("kind", "invalid")
		}
	} else {
		switch {
		case w.Kind == nil:
			verr = verr.Add("kind", "required")
		case *w.Kind != kindFile && *w.Kind != kindURL && *w.Kind != kindXtream:
			verr = verr.Add("kind", "invalid")
		default:
			in.kind = *w.Kind
		}
		if w.Name == nil {
			verr = verr.Add("name", "required")
		}
	}
	if w.Name != nil {
		name := strings.TrimSpace(*w.Name)
		if n := utf8.RuneCountInString(name); n < 1 || n > maxNameRunes || strings.ContainsFunc(name, unicode.IsControl) {
			verr = verr.Add("name", "invalid")
		}
		in.name = name
	}
	if w.Enabled != nil {
		in.enabledNow = *w.Enabled && !in.enabled
		in.enabled = *w.Enabled
	}
	verr = s.resolveKind(ctx, in, w, cur, verr)
	verr = resolveSettings(in, w, cur, verr)
	if in.kind == kindURL && s.targets != nil {
		plan, v, err := s.targets.CheckEPGTargets(ctx, epgSourceID, w.AdminID, w.LocalTargets, verr)
		if err != nil {
			return nil, err
		}
		verr, in.plan = v, plan
		if in.url != nil {
			if blocked, _ := s.targets.BlockedEPGURL(plan, in.url); blocked {
				verr = verr.Add("url", "local_not_allowed")
			}
		}
	} else if w.LocalTargets != nil && len(*w.LocalTargets) > 0 {
		verr = verr.Add("localTargets", "invalid") // only a url source has targets of its own
	}
	if verr != nil {
		return nil, verr
	}
	return in, nil
}

// resolveKind checks the fields that depend on the kind: the upload, the address, the Xtream
// source.
func (s *Service) resolveKind(ctx context.Context, in *sourceInput, w model.LiveEPGSourceWrite, cur *liveq.LiveEpgSource, verr *model.ValidationError) *model.ValidationError {
	foreign := func(field string, set bool, kind string) {
		if set && in.kind != kind && in.kind != "" {
			verr = verr.Add(field, "invalid")
		}
	}
	foreign("uploadId", w.UploadID != nil, kindFile)
	foreign("url", w.URL != nil, kindURL)
	foreign("offerSourceId", w.OfferSourceID != nil, kindURL)
	foreign("inputSourceId", w.InputSourceID != nil, kindXtream)
	switch in.kind {
	case kindFile:
		if w.UploadID != nil {
			if _, err := s.uploadFile(*w.UploadID); err != nil {
				verr = verr.Add("uploadId", "not_found")
			}
			in.uploadID, in.fileChanged = *w.UploadID, true
		} else if cur == nil {
			verr = verr.Add("uploadId", "required")
		}
	case kindURL:
		raw, field := "", "url"
		switch {
		case w.URL != nil && w.OfferSourceID != nil:
			verr = verr.Add("url", "invalid")
		case w.URL != nil:
			raw = *w.URL
		case w.OfferSourceID != nil:
			field = "offerSourceId"
			offer, err := s.offerURL(ctx, *w.OfferSourceID)
			if err != nil {
				return verr.Add(field, "not_found")
			}
			raw = offer
		case cur == nil:
			verr = verr.Add("url", "required")
		}
		if raw != "" {
			u, code := checkURL(raw)
			if code != "" {
				return verr.Add(field, code)
			}
			if w.OfferSourceID != nil && localHost(u.Hostname()) {
				return verr.Add(field, "local_not_allowed") // only public targets (Z-6)
			}
			in.url, in.site, in.urlChanged = u, siteOf(u), true
		}
	case kindXtream:
		if w.InputSourceID != nil {
			src, err := s.read.GetLiveEPGInputSource(ctx, *w.InputSourceID)
			if err != nil || src.Kind != "xtream" {
				verr = verr.Add("inputSourceId", "not_found")
			} else {
				in.inputSourceID, in.site = src.ID, src.Site.String
				in.readChanged = in.readChanged || cur == nil || cur.InputSourceID.Int64 != src.ID
				in.urlChanged = cur != nil && cur.InputSourceID.Int64 != src.ID
			}
		} else if cur == nil {
			verr = verr.Add("inputSourceId", "required")
		}
	}
	return verr
}

// offerURL is the url-tvg of a live source (offerSourceId).
func (s *Service) offerURL(ctx context.Context, sourceID int64) (string, error) {
	if s.o.EPGOffer == nil {
		return "", model.ErrNotFound
	}
	return s.o.EPGOffer(ctx, sourceID)
}

// resolveSettings checks the time zone, the shift, the language and the interval.
func resolveSettings(in *sourceInput, w model.LiveEPGSourceWrite, cur *liveq.LiveEpgSource, verr *model.ValidationError) *model.ValidationError {
	if w.NaiveTZ != nil {
		z := strings.TrimSpace(*w.NaiveTZ)
		if _, err := zoneOf(z); err != nil || z == "" {
			verr = verr.Add("naiveTimeZone", "invalid")
		}
		in.readChanged = in.readChanged || z != in.zone
		in.zone = z
	}
	if w.ShiftMinutes != nil {
		if *w.ShiftMinutes < -maxShiftMinutes || *w.ShiftMinutes > maxShiftMinutes {
			verr = verr.Add("shiftMinutes", "invalid")
		}
		in.readChanged = in.readChanged || *w.ShiftMinutes != in.shift
		in.shift = *w.ShiftMinutes
	}
	if w.PreferredLanguage != nil {
		l := strings.ToLower(strings.TrimSpace(*w.PreferredLanguage))
		if n := len(l); n != 0 && (n < 2 || n > 3 || strings.ContainsFunc(l, func(r rune) bool { return r < 'a' || r > 'z' })) {
			verr = verr.Add("preferredLanguage", "invalid")
		}
		in.readChanged = in.readChanged || l != in.lang
		in.lang = l
	}
	if w.EveryMinutes != nil {
		e := *w.EveryMinutes
		switch {
		case in.kind == kindFile:
			verr = verr.Add("everyMinutes", "invalid")
		case e != 0 && (e < minEveryMinutes || e > maxEveryMinutes):
			verr = verr.Add("everyMinutes", "invalid")
		}
		in.every = e
	} else if cur == nil && in.kind == kindFile {
		in.every = 0
	}
	return verr
}

// zoneOf is the zone of times without offset: UTC or an IANA zone (09 2.4); "Local" is refused,
// the server never guesses a zone.
func zoneOf(name string) (*time.Location, error) {
	if name == "" || name == "UTC" {
		return nil, nil //nolint:nilnil // nil is UTC for the parser
	}
	if name == "Local" {
		return nil, errors.New("live epg: zone Local")
	}
	return time.LoadLocation(name)
}

// checkURL checks the address of a url source: http or https with a host, at most 2048 bytes, no
// control characters. The code is "" for a usable one.
func checkURL(raw string) (*url.URL, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxURLBytes || strings.ContainsFunc(raw, unicode.IsControl) {
		return nil, "invalid"
	}
	u, err := url.Parse(raw)
	switch {
	case err != nil:
		return nil, "invalid"
	case u.Scheme != "http" && u.Scheme != "https":
		return nil, "unsupported_scheme"
	case u.Host == "" || u.Hostname() == "":
		return nil, "invalid"
	}
	u.Fragment = ""
	return u, ""
}

// siteOf is scheme, host and port of an address (LiveEpgSource.site); never the path or the
// credentials.
func siteOf(u *url.URL) string {
	if u == nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// localHost reports a literal address of the home network or loopback (an offer of a list never
// reaches one, Z-6); host names are left to the guard of the dialer.
func localHost(host string) bool { return catalog.LocalHost(host) }

func (in *sourceInput) everyColumn() sql.NullInt64 {
	return nullInt(int64(in.every), in.kind != kindFile && in.every > 0)
}

// CreateEPGSource adds a source and queues its first import (createLiveEpgSource).
func (s *Service) CreateEPGSource(ctx context.Context, w model.LiveEPGSourceWrite) (model.LiveEPGSource, error) {
	in, err := s.resolveWrite(ctx, 0, w, nil)
	if err != nil {
		return model.LiveEPGSource{}, err
	}
	var sha string
	if in.kind == kindFile {
		if sha, err = s.uploadSHA(in.uploadID); err != nil {
			return model.LiveEPGSource{}, err
		}
	}
	now := s.nowMs()
	var id int64
	err = s.inTx(ctx, func(q *liveq.Queries) error {
		pos, err := q.NextLiveEPGSourcePosition(ctx)
		if err != nil {
			return fmt.Errorf("live epg source position: %w", err)
		}
		p := liveq.InsertLiveEPGSourceParams{Kind: in.kind, Name: in.name, Position: pos, Enabled: boolInt(in.enabled),
			Site: nullString(in.site), InputSourceID: nullInt(in.inputSourceID, in.kind == kindXtream), FileSha256: nullString(sha),
			NaiveTz: in.zone, ShiftMinutes: int64(in.shift), PreferredLang: nullString(in.lang), EveryMinutes: in.everyColumn(), Now: now}
		if in.kind == kindURL {
			p.UrlEnc = nullString(secrets.Placeholder)
		}
		if id, err = q.InsertLiveEPGSource(ctx, p); err != nil {
			return fmt.Errorf("insert live epg source: %w", err)
		}
		if in.kind == kindURL {
			if err := s.writeURL(ctx, q, id, in, now); err != nil {
				return err
			}
			return s.targets.WriteEPGTargets(ctx, q, id, in.plan, now)
		}
		return nil
	})
	if err != nil {
		return model.LiveEPGSource{}, err
	}
	if in.plan != nil {
		s.targets.EPGTargetsSaved(ctx, id, in.plan)
	}
	// Warn: the project keeps no audit table, these lines are the trace of the administration
	// (SM-41). The site only, never an address.
	s.log.WarnContext(ctx, "live epg source created", "epg_source_id", id, "kind", in.kind, "name", in.name, "site", in.site,
		"net_targets", in.plan.Count())
	if in.kind == kindFile {
		if err := s.adoptUpload(in.uploadID, id); err != nil {
			return model.LiveEPGSource{}, err
		}
	}
	if in.enabled {
		if _, err := s.enqueue(ctx, id, payload{Trigger: triggerCreate}, importPriority); err != nil {
			return model.LiveEPGSource{}, err
		}
	}
	return s.epgSource(ctx, id)
}

// writeURL seals the address of a url source, bound to its row (07 W-13).
func (s *Service) writeURL(ctx context.Context, q *liveq.Queries, id int64, in *sourceInput, now int64) error {
	enc, err := s.keys.EncryptBound(in.url.String(), secrets.Binding{Table: tableSources, Column: "url_enc", Row: id})
	if err != nil {
		return err
	}
	if err := q.SetLiveEPGSourceURL(ctx, liveq.SetLiveEPGSourceURLParams{ID: id, UrlEnc: nullString(enc), Site: nullString(in.site), Now: now}); err != nil {
		return fmt.Errorf("store live epg source address: %w", err)
	}
	return nil
}

// UpdateEPGSource changes a source (updateLiveEpgSource). A change of its fixed targets ends a
// running fetch (catalog) and a running import of the source (09 3.2); a new address, file or
// Xtream source queues a fetch, a new time zone, shift or language a new read of the cached file.
func (s *Service) UpdateEPGSource(ctx context.Context, epgSourceID int64, w model.LiveEPGSourceWrite) (model.LiveEPGSource, error) {
	cur, err := s.read.GetLiveEPGSource(ctx, epgSourceID)
	if err != nil {
		return model.LiveEPGSource{}, notFound(err)
	}
	in, err := s.resolveWrite(ctx, epgSourceID, w, &cur)
	if err != nil {
		return model.LiveEPGSource{}, err
	}
	var sha string
	if in.fileChanged {
		if sha, err = s.uploadSHA(in.uploadID); err != nil {
			return model.LiveEPGSource{}, err
		}
	}
	now := s.nowMs()
	everyChanged := in.everyColumn() != cur.EveryMinutes
	next := cur.NextFetchAt
	if everyChanged || in.enabledNow {
		next = nullInt(s.now().Add(time.Duration(in.every)*time.Minute).UnixMilli(), in.everyColumn().Valid)
		if !cur.LastSuccessAt.Valid || in.enabledNow {
			next = nullInt(now, in.everyColumn().Valid)
		}
	}
	err = s.inTx(ctx, func(q *liveq.Queries) error {
		if err := q.UpdateLiveEPGSource(ctx, liveq.UpdateLiveEPGSourceParams{ID: epgSourceID, Name: in.name, Enabled: boolInt(in.enabled),
			InputSourceID: nullInt(in.inputSourceID, in.kind == kindXtream), NaiveTz: in.zone, ShiftMinutes: int64(in.shift),
			PreferredLang: nullString(in.lang), EveryMinutes: in.everyColumn(), NextFetchAt: next, Now: now}); err != nil {
			return fmt.Errorf("update live epg source: %w", err)
		}
		if in.kind == kindURL && in.urlChanged {
			if err := s.writeURL(ctx, q, epgSourceID, in, now); err != nil {
				return err
			}
		}
		if in.kind == kindXtream && in.urlChanged {
			if err := q.SetLiveEPGSourceValidators(ctx, liveq.SetLiveEPGSourceValidatorsParams{ID: epgSourceID}); err != nil {
				return fmt.Errorf("clear live epg validators: %w", err)
			}
		}
		if in.fileChanged {
			if err := q.SetLiveEPGSourceFile(ctx, liveq.SetLiveEPGSourceFileParams{ID: epgSourceID, FileSha256: nullString(sha), Now: now}); err != nil {
				return fmt.Errorf("store live epg source file: %w", err)
			}
		}
		if in.plan != nil {
			return s.targets.WriteEPGTargets(ctx, q, epgSourceID, in.plan, now)
		}
		return nil
	})
	if err != nil {
		return model.LiveEPGSource{}, err
	}
	if in.plan.Changed() {
		s.targets.EPGTargetsSaved(ctx, epgSourceID, in.plan)
		s.interrupt(epgSourceID) // a running import read under the old targets ends (09 3.2)
	}
	if in.urlChanged {
		s.interrupt(epgSourceID)
	}
	s.log.WarnContext(ctx, "live epg source changed", "epg_source_id", epgSourceID, "kind", in.kind, "name", in.name, "site", in.site,
		"address_changed", in.urlChanged, "file_changed", in.fileChanged, "net_targets_changed", in.plan.Changed())
	if in.fileChanged {
		if err := s.adoptUpload(in.uploadID, epgSourceID); err != nil {
			return model.LiveEPGSource{}, err
		}
	}
	if in.enabled {
		var p *payload
		switch {
		case in.urlChanged, in.fileChanged, in.enabledNow, in.plan.Changed():
			p = &payload{Trigger: triggerSettings}
		case in.readChanged:
			p = &payload{Trigger: triggerSettings, Reread: true}
		}
		if p != nil {
			if _, err := s.enqueue(ctx, epgSourceID, *p, importPriority); err != nil {
				return model.LiveEPGSource{}, err
			}
		}
	}
	return s.epgSource(ctx, epgSourceID)
}

// DeleteEPGSource removes a source with its targets, runs and mappings (the cascade of
// slouchcat.db), then its programme data in epg.db and its files. model.ErrLiveImportRunning
// while it imports.
func (s *Service) DeleteEPGSource(ctx context.Context, epgSourceID int64) error {
	cur, err := s.read.GetLiveEPGSource(ctx, epgSourceID)
	if err != nil {
		return notFound(err)
	}
	if cur.State == stateRunning {
		return model.ErrLiveImportRunning
	}
	var plan *catalog.EPGTargetPlan
	err = s.inTx(ctx, func(q *liveq.Queries) error {
		if s.targets != nil {
			var err error
			if plan, err = s.targets.RevokeEPGTargets(ctx, q, epgSourceID, s.nowMs()); err != nil {
				return err
			}
		}
		n, err := q.DeleteLiveEPGSource(ctx, epgSourceID)
		if err != nil {
			return fmt.Errorf("delete live epg source: %w", err)
		}
		if n == 0 {
			return model.ErrNotFound
		}
		return nil
	})
	if err != nil {
		return err
	}
	if plan != nil {
		s.targets.EPGTargetsSaved(ctx, epgSourceID, plan)
	}
	s.interrupt(epgSourceID)
	s.log.WarnContext(ctx, "live epg source deleted", "epg_source_id", epgSourceID, "kind", cur.Kind, "name", cur.Name, "site", cur.Site.String)
	s.removeSourceFiles(epgSourceID)
	// The programme data go after the commit, in small transactions: the source is gone, and the
	// check at the start finishes what a stop interrupts (RD-23).
	db, err := s.file()
	if err != nil {
		return nil // the check at the next open drops the data of the deleted source (RD-23)
	}
	return s.dropSourceData(context.WithoutCancel(ctx), db, epgSourceID)
}

// RefreshEPGSource queues an import by hand («Jetzt laden», refreshLiveEpgSource) and returns its
// job id.
func (s *Service) RefreshEPGSource(ctx context.Context, epgSourceID int64) (int64, error) {
	cur, err := s.read.GetLiveEPGSource(ctx, epgSourceID)
	if err != nil {
		return 0, notFound(err)
	}
	if cur.State == stateRunning {
		return 0, model.ErrLiveImportRunning
	}
	if cur.Kind == kindFile {
		if _, err := os.Stat(s.sourceFile(epgSourceID)); err != nil {
			return 0, (*model.ValidationError)(nil).Add("uploadId", "file_missing")
		}
	}
	if cur.LastAttemptAt.Valid {
		if wait := refreshInterval - s.now().Sub(time.UnixMilli(cur.LastAttemptAt.Int64)); wait > 0 {
			return 0, &model.LiveTooFastError{RetryAfter: wait}
		}
	}
	return s.enqueue(ctx, epgSourceID, payload{Trigger: triggerManual}, manualPriority)
}

// AcceptHeldEPGImport imports the file of the newest held run without the check against
// shrinking («Trotzdem übernehmen», acceptHeldLiveEpgImport) and returns the job id.
func (s *Service) AcceptHeldEPGImport(ctx context.Context, epgSourceID int64) (int64, error) {
	cur, err := s.read.GetLiveEPGSource(ctx, epgSourceID)
	if err != nil {
		return 0, notFound(err)
	}
	if cur.State == stateRunning {
		return 0, model.ErrLiveImportRunning
	}
	runs, err := s.read.ListLiveEPGImports(ctx, liveq.ListLiveEPGImportsParams{SourceID: epgSourceID, Lim: 1})
	if err != nil {
		return 0, fmt.Errorf("list live epg imports: %w", err)
	}
	if len(runs) == 0 || runs[0].Outcome != outcomeHeld || cur.State != outcomeHeld {
		return 0, &model.LiveConflictError{Reason: model.LiveConflictNotHeld}
	}
	return s.enqueue(ctx, epgSourceID, payload{Trigger: triggerApplyHeld, Force: true, HeldImportID: runs[0].ID}, manualPriority)
}

// SetEPGSourceOrder sets the order of the automatic mapping (setLiveEpgSourceOrder): ids must be
// every source exactly once.
func (s *Service) SetEPGSourceOrder(ctx context.Context, ids []int64) ([]model.LiveEPGSource, error) {
	all, err := s.read.ListLiveEPGSourceIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live epg sources: %w", err)
	}
	got := slices.Clone(ids)
	slices.Sort(got)
	if len(ids) > maxSources || !slices.Equal(got, all) {
		return nil, (*model.ValidationError)(nil).Add("epgSourceIds", "invalid")
	}
	now := s.nowMs()
	err = s.inTx(ctx, func(q *liveq.Queries) error {
		for i, id := range ids {
			if err := q.SetLiveEPGSourcePosition(ctx, liveq.SetLiveEPGSourcePositionParams{ID: id, Position: int64(i), Now: now}); err != nil {
				return fmt.Errorf("order live epg sources: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.EPGSources(ctx)
}

// EPGImports answers the newest 10 runs of a source (listLiveEpgImports).
func (s *Service) EPGImports(ctx context.Context, epgSourceID int64) ([]model.LiveEPGImport, error) {
	if _, err := s.read.GetLiveEPGSource(ctx, epgSourceID); err != nil {
		return nil, notFound(err)
	}
	rows, err := s.read.ListLiveEPGImports(ctx, liveq.ListLiveEPGImportsParams{SourceID: epgSourceID, Lim: keptImports})
	if err != nil {
		return nil, fmt.Errorf("list live epg imports: %w", err)
	}
	out := make([]model.LiveEPGImport, 0, len(rows))
	for _, r := range rows {
		out = append(out, importModel(r))
	}
	return out, nil
}

// importModel maps a run; the numbers of a held run are kept in its counters under heldBefore
// and heldAfter (07 3.5 has no column of their own) and leave the counters of the rules.
func importModel(r liveq.LiveEpgImport) model.LiveEPGImport {
	m := model.LiveEPGImport{ID: r.ID, EPGSourceID: r.SourceID, Outcome: r.Outcome, StartedAt: time.UnixMilli(r.StartedAt),
		FinishedAt: msTime(r.FinishedAt), Error: r.Error.String, Counters: map[string]int{}}
	opt64 := func(v sql.NullInt64) *int64 {
		if !v.Valid {
			return nil
		}
		return &v.Int64
	}
	optInt := func(v sql.NullInt64) *int {
		if !v.Valid {
			return nil
		}
		n := int(v.Int64)
		return &n
	}
	m.BytesPacked, m.BytesUnpacked, m.ErrorOffset = opt64(r.BytesPacked), opt64(r.BytesUnpacked), opt64(r.ErrorOffset)
	m.ChannelsSeen, m.ProgrammesKept = optInt(r.ChannelsSeen), optInt(r.ProgrammesKept)
	var counters map[string]int
	_ = json.Unmarshal([]byte(r.Counters), &counters)
	before, hasBefore := counters[heldBefore]
	after, hasAfter := counters[heldAfter]
	delete(counters, heldBefore)
	delete(counters, heldAfter)
	for k, v := range counters {
		if v > 0 {
			m.Counters[k] = v
		}
	}
	if r.Outcome == outcomeHeld {
		m.Held = &model.LiveEPGHeld{Kind: r.Error.String}
		if hasBefore {
			m.Held.Before = &before
		}
		if hasAfter {
			m.Held.After = &after
		}
		m.Error = ""
	}
	return m
}

// inTx runs fn in one transaction of slouchcat.db.
func (s *Service) inTx(ctx context.Context, fn func(q *liveq.Queries) error) error {
	tx, err := s.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin live epg transaction: %w", err)
	}
	if err := fn(liveq.New(tx)); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit live epg transaction: %w", err)
	}
	return nil
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
