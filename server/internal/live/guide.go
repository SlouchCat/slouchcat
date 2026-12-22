package live

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/live/epg"
	"github.com/slouchcat/slouchcat/server/internal/live/grants"
	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Programme data (concept 31 section 13, package 6): programme sources of the kind guide (an own
// address, the url-tvg of a list, the xmltv.php of a login), loaded by the job live.epg.load into
// live_epg_channels and live_programmes, mapped to the channels (13.3) and kept as a now and next
// table in memory (13.4). The data path reads only that table; no programme source is asked when
// a viewer zaps (K31-F-44, N-07).

const (
	// nowNextSpan is the stretch of programmes the table in memory holds per channel, nowNextMax
	// how many of them; nowNextEvery how often it is read again (and after every load), so it
	// follows the programme boundaries.
	nowNextSpan  = 6 * time.Hour
	nowNextMax   = 4
	nowNextEvery = 30 * time.Minute
	// guideKeepBack: programmes that ended longer ago are deleted after a load (13.2: 3 hours back).
	guideKeepBack = 3 * time.Hour
	// upcomingSpan is «in the next 24 hours» of mapping rule 1 (13.3).
	upcomingSpan = 24 * time.Hour
	// guideDefaultHours and guideMaxHours bound the window of getLiveGuide (B.26), guideDescMax
	// the description in its answer. guideMaxAhead bounds its start (from): 7 days ahead
	// (decision E-M24 of 21 December 2026), the window of the stored programmes; it also caps
	// dataUntil. There is no bound back: a client keeps from at the time its guide was opened.
	guideDefaultHours = 4
	guideMaxHours     = 24
	guideDescMax      = 1000
	guideMaxAhead     = epg.WindowAhead
	// guideLeastGap is the shortest stretch without a programme the guide names (gaps).
	guideLeastGap = time.Hour
	// guideFiller: an entry this long («Sendepause» over days, a night of teleshopping) fills no
	// gap and does not extend the reach (dataUntil).
	guideFiller = 6 * time.Hour
	// guideFetchTimeout bounds one download of programme data.
	guideFetchTimeout = 10 * time.Minute
)

// nowNext is the table in memory: the next programmes of each mapped channel by start.
type nowNext map[int64][]model.LiveProgramme

// WithCacheDir sets the folder below which programme downloads are spooled (and logos are kept);
// without it the temporary folder of the system.
func WithCacheDir(dir string) Option { return func(o *options) { o.cacheDir = dir } }

// spoolDir is the folder of the temporary programme files.
func (s *Service) spoolDir() string {
	if s.o.cacheDir != "" {
		return s.o.cacheDir
	}
	return os.TempDir()
}

// ensureDerivedGuide keeps the programme source that follows a list (url-tvg) or a login
// (xmltv.php) in line with address, inside the transaction of q (13.1: the server takes these
// references itself, K31-F-40). An empty address removes it.
func (s *Service) ensureDerivedGuide(ctx context.Context, q *liveq.Queries, parentID int64, parentName, address string) error {
	rows, err := q.ListLiveDerivedGuides(ctx, sql.NullInt64{Int64: parentID, Valid: true})
	if err != nil {
		return fmt.Errorf("list derived guides: %w", err)
	}
	if address == "" || utf8.RuneCountInString(address) > addressMaxLen {
		for _, r := range rows {
			if err := q.DeleteLiveGuideSource(ctx, r.ID); err != nil {
				return fmt.Errorf("delete guide: %w", err)
			}
		}
		return nil
	}
	enc, err := s.keys.Encrypt(address)
	if err != nil {
		return fmt.Errorf("seal guide address: %w", err)
	}
	now := s.now().UnixMilli()
	if len(rows) == 0 {
		_, err := q.InsertLiveGuideSource(ctx, liveq.InsertLiveGuideSourceParams{Name: parentName,
			AddressEnc: sql.NullString{String: enc, Valid: true}, Origin: originOf(address),
			DerivedFrom: sql.NullInt64{Int64: parentID, Valid: true}, Now: now})
		if err != nil {
			return fmt.Errorf("insert guide: %w", err)
		}
		return nil
	}
	if old, err := s.keys.Decrypt(rows[0].AddressEnc.String); err == nil && old == address {
		return nil
	}
	if err := q.SetLiveGuideAddress(ctx, liveq.SetLiveGuideAddressParams{AddressEnc: sql.NullString{String: enc, Valid: true},
		Origin: originOf(address), Now: now, ID: rows[0].ID}); err != nil {
		return fmt.Errorf("set guide address: %w", err)
	}
	return nil
}

// createGuide stores a programme source of an own address (the probe found XMLTV data), with the grants
// of allowed (allowedLocal, given by accountID).
func (s *Service) createGuide(ctx context.Context, name, address string, f sourceSettings, allowed []grants.Target, accountID int64) (model.LiveSource, error) {
	enc, err := s.keys.Encrypt(address)
	if err != nil {
		return model.LiveSource{}, fmt.Errorf("live: seal address: %w", err)
	}
	var id int64
	err = s.tx(ctx, func(q *liveq.Queries) error {
		var err error
		id, err = q.InsertLiveGuideSource(ctx, liveq.InsertLiveGuideSourceParams{Name: name,
			AddressEnc: sql.NullString{String: enc, Valid: true}, Origin: originOf(address), GuideTimezone: f.GuideTimezone,
			UserAgent: f.UserAgent, Now: s.now().UnixMilli()})
		if err != nil {
			return fmt.Errorf("insert guide: %w", err)
		}
		return s.storeAllowed(ctx, q, id, allowed, accountID)
	})
	if err != nil {
		return model.LiveSource{}, err
	}
	if err := s.reload(ctx); err != nil {
		return model.LiveSource{}, err
	}
	return s.getSource(ctx, id)
}

// guideLoad is one programme source in a run of LoadGuides.
type guideLoad struct {
	row   liveq.ListLiveGuideSourcesRow
	file  *epg.File
	opts  epg.Options
	guide *epg.Guide
	etag  string
	lm    string
	// stored: the load replaced programmes of this source (the hook after the load, guidehook.go).
	stored bool
}

// LoadGuides loads every programme source, one run at a time (13.2): a download with ETag and Last-Modified (304 is
// «unchanged»: nothing is read), spooled within the limits, read as a stream. The channels of
// the file are stored, the channels are mapped (13.3), and the programmes of the mapped enabled
// channels are replaced per channel in small transactions (K31-N-07). A failed download changes
// nothing that is stored. byHand (the administrator's button) fetches anew. Sandbox mode changes
// nothing here (decision of 14 December 2026). The error names source ids and classes only.
func (s *Service) LoadGuides(ctx context.Context, byHand bool) error {
	return s.loadGuides(ctx, byHand, 0)
}

// loadGuides is LoadGuides; with sourceID not 0 only that programme source is fetched, and the
// mapping takes the others as stored. A source that is gone meanwhile loads nothing.
func (s *Service) loadGuides(ctx context.Context, byHand bool, sourceID int64) error {
	var loads []*guideLoad
	// The hook after the programme data (concept 32 K32-T-28, A-17): after every run, also one that
	// fails or breaks off, with the sources whose programmes it replaced. Deferred before the lock, so
	// it is told after the lock is released; it does not wait for the hook.
	defer func() { s.guideHook.fire(s.log, storedSources(loads)) }()
	s.guideMu.Lock()
	defer s.guideMu.Unlock()
	rows, err := liveq.New(s.db.Read).ListLiveGuideSources(ctx)
	if err != nil {
		return fmt.Errorf("live: list guides: %w", err)
	}
	if sourceID != 0 {
		rows = slices.DeleteFunc(rows, func(r liveq.ListLiveGuideSourcesRow) bool { return r.ID != sourceID })
		if len(rows) == 0 {
			return nil
		}
	}
	now := s.now()
	var failed []string
	defer func() {
		for _, l := range loads {
			_ = l.file.Close()
		}
	}()
	for _, r := range rows {
		l, err := s.fetchGuide(ctx, r, now, byHand)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s.markGuideFailed(ctx, r, guideErrorClass(err))
			failed = append(failed, fmt.Sprintf("source %d: %s", r.ID, guideErrorClass(err)))
			continue
		}
		if l == nil { // 304: unchanged
			s.markGuide(ctx, r, model.LiveSyncUnchanged, nil)
			continue
		}
		loads = append(loads, l)
		if l.guide, err = l.file.Read(ctx, l.opts); err != nil {
			s.markGuideFailed(ctx, r, guideErrorClass(err))
			failed = append(failed, fmt.Sprintf("source %d: %s", r.ID, guideErrorClass(err)))
			l.guide = nil
			continue
		}
		if err := s.storeEpgChannels(ctx, r.ID, l.guide); err != nil {
			return err
		}
		s.guideSeen.keep(r, l.guide, now)
	}
	if err := s.mapGuides(ctx, loads, now); err != nil {
		return err
	}
	for _, l := range loads {
		if l.guide == nil {
			continue
		}
		if err := s.storeProgrammes(ctx, l); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s.markGuideFailed(ctx, l.row, guideErrorClass(err))
			failed = append(failed, fmt.Sprintf("source %d: %s", l.row.ID, guideErrorClass(err)))
			continue
		}
		s.markGuide(ctx, l.row, model.LiveSyncOK, l)
	}
	if _, err := liveq.New(s.db.Write).DeleteLiveProgrammesBefore(ctx, now.Add(-guideKeepBack).UnixMilli()); err != nil {
		return fmt.Errorf("live: prune programmes: %w", err)
	}
	s.refreshNowNext(ctx)
	if len(failed) > 0 {
		return fmt.Errorf("live: %d programme sources not loaded (%s)", len(failed), strings.Join(failed, ", "))
	}
	return nil
}

// guideErrorClass names the class of a failed load (contract LiveGuideProblem), never a text of
// the other side (K31-S-01).
func guideErrorClass(err error) string {
	var status *source.StatusError
	switch {
	case errors.Is(err, source.ErrAuthRejected):
		return model.LiveProbeLoginFailed
	case errors.As(err, &status):
		return model.LiveGuideProblemHTTPStatus
	case errors.Is(err, epg.ErrTooLarge):
		return model.LiveGuideProblemTooLarge
	case errors.Is(err, epg.ErrTruncated):
		return model.LiveGuideProblemTruncated
	case errors.Is(err, epg.ErrSyntax), errors.Is(err, epg.ErrGzip):
		return model.LiveProbeNotTVData
	case errors.Is(err, netguard.ErrRefused):
		return model.LiveProbeLocalNotAllowed
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded):
		return model.LiveProbeTimeout
	}
	return model.LiveProbeUnreachable
}

// fetchGuide downloads the programme data of a source through its guarded transport with the
// validators of the last load; nil without an error when the source answered 304. The button
// (fresh) reads the whole file: a mapping by hand needs programmes a 304 would not bring.
func (s *Service) fetchGuide(ctx context.Context, r liveq.ListLiveGuideSourcesRow, now time.Time, fresh bool) (*guideLoad, error) {
	address, err := s.keys.Decrypt(r.AddressEnc.String)
	if err != nil {
		return nil, fmt.Errorf("live: open guide address: %w", err)
	}
	ua := s.o.userAgent
	if r.UserAgent.Valid {
		ua = r.UserAgent.String
	}
	opts := []source.Option{source.WithUserAgent(ua), source.WithGrants(s.cat.Load().grantsOf(r.ID).set, s.homePrefixes)}
	opts = append(opts, s.testDial()...)
	h, err := source.NewHTTP(address, opts...)
	if err != nil {
		return nil, err
	}
	defer h.Close()
	ctx, cancel := context.WithTimeout(ctx, guideFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, source.ErrScheme
	}
	req.Header.Set("User-Agent", ua)
	if r.FetchEtag.Valid && !fresh {
		req.Header.Set("If-None-Match", r.FetchEtag.String)
	}
	if r.FetchLastModified.Valid && !fresh {
		req.Header.Set("If-Modified-Since", r.FetchLastModified.String)
	}
	resp, err := h.Client().Do(req)
	if err != nil {
		return nil, netguard.Clean(err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusNotModified:
		return nil, nil
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, source.ErrAuthRejected
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return nil, &source.StatusError{Code: resp.StatusCode}
	}
	body, done := s.guideProg.track(r.ID, resp.ContentLength, resp.Body) // «Unterwegs» shows how far the download is (sourcelist.go)
	defer done()
	file, err := epg.Spool(ctx, body, s.spoolDir(), epg.DefaultLimits)
	if err != nil {
		return nil, err
	}
	zone := time.UTC
	if r.GuideTimezone.Valid {
		if loc, err := time.LoadLocation(r.GuideTimezone.String); err == nil {
			zone = loc
		}
	}
	return &guideLoad{row: r, file: file, opts: epg.Options{Now: now, Zone: zone}, etag: resp.Header.Get("ETag"),
		lm: resp.Header.Get("Last-Modified")}, nil
}

// guideFailure is the class of the last failed load of a programme source and since when its
// loads fail.
type guideFailure struct {
	class string
	since time.Time
}

// markGuideFailed stores a failed load with its class; the administration shows the class
// (listLiveSources, listLiveEpg, getLiveStatus), never a text of the other side or the address.
func (s *Service) markGuideFailed(ctx context.Context, r liveq.ListLiveGuideSourcesRow, class string) {
	s.mu.Lock()
	f, ok := s.guideFail[r.ID]
	if !ok {
		f.since = s.now()
	}
	f.class = class
	s.guideFail[r.ID] = f
	s.mu.Unlock()
	s.markGuide(ctx, r, model.LiveSyncFailed, nil)
}

// guideFailureOf returns the class of the last failed load of a programme source, if any.
func (s *Service) guideFailureOf(id int64) (guideFailure, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.guideFail[id]
	return f, ok
}

// withGuideProblem adds the class of the last failed load to the sync state of a programme source.
func (s *Service) withGuideProblem(id int64, st *model.LiveSyncState) {
	if st == nil || st.Result != model.LiveSyncFailed {
		return
	}
	if f, ok := s.guideFailureOf(id); ok {
		st.Problem = f.class
	}
}

// markGuide stores the result of a load; l, if not nil, brings the validators of the answer. A
// result other than failed clears the class of an earlier failure.
func (s *Service) markGuide(ctx context.Context, r liveq.ListLiveGuideSourcesRow, result string, l *guideLoad) {
	if result != model.LiveSyncFailed {
		s.mu.Lock()
		delete(s.guideFail, r.ID)
		s.mu.Unlock()
	}
	p := liveq.SetLiveGuideFetchParams{FetchEtag: r.FetchEtag, FetchLastModified: r.FetchLastModified,
		SyncAt: sql.NullInt64{Int64: s.now().UnixMilli(), Valid: true}, SyncResult: sql.NullString{String: result, Valid: true}, ID: r.ID}
	if l != nil {
		p.FetchEtag, p.FetchLastModified = nullString(l.etag), nullString(l.lm)
	}
	if err := liveq.New(s.db.Write).SetLiveGuideFetch(context.WithoutCancel(ctx), p); err != nil {
		s.log.WarnContext(ctx, "live guide state not stored", "source_id", r.ID, "err", err)
	}
}

// storeEpgChannels stores the channels a file names with their display names; channels it no
// longer names go with their programmes (a mapping to them becomes stale at the mapping).
func (s *Service) storeEpgChannels(ctx context.Context, sourceID int64, g *epg.Guide) error {
	ids := make([]string, 0, len(g.Channels))
	return s.tx(ctx, func(q *liveq.Queries) error {
		for _, c := range g.Channels {
			names, err := json.Marshal(append([]string{}, c.Names...))
			if err != nil {
				return fmt.Errorf("names: %w", err)
			}
			if err := q.UpsertLiveEpgChannel(ctx, liveq.UpsertLiveEpgChannelParams{SourceID: sourceID, EpgChannelID: c.ID,
				Names: string(names)}); err != nil {
				return fmt.Errorf("store guide channel: %w", err)
			}
			ids = append(ids, c.ID)
		}
		raw, err := json.Marshal(ids)
		if err != nil {
			return fmt.Errorf("ids: %w", err)
		}
		if err := q.DeleteLiveEpgChannelsExcept(ctx, liveq.DeleteLiveEpgChannelsExceptParams{SourceID: sourceID, Ids: string(raw)}); err != nil {
			return fmt.Errorf("remove guide channels: %w", err)
		}
		return nil
	})
}

// mapGuides maps the channels to the programme channels of every source (13.3): the sources of
// this run with what their files said, the others with what is stored. Manual mappings and «Keine»
// stay; the suggestions are kept in memory for the administration.
func (s *Service) mapGuides(ctx context.Context, loads []*guideLoad, now time.Time) error {
	q := liveq.New(s.db.Read)
	chans, err := q.ListLiveEpgMappings(ctx)
	if err != nil {
		return fmt.Errorf("live: list mappings: %w", err)
	}
	stored, err := q.ListLiveEpgChannels(ctx, liveq.ListLiveEpgChannelsParams{Now: now.UnixMilli(), Until: now.Add(upcomingSpan).UnixMilli()})
	if err != nil {
		return fmt.Errorf("live: list guide channels: %w", err)
	}
	fresh := map[int64]*epg.Guide{}
	for _, l := range loads {
		if l.guide != nil {
			fresh[l.row.ID] = l.guide
		}
	}
	var theirs []epg.Theirs
	for id, g := range fresh {
		for _, c := range g.Channels {
			theirs = append(theirs, epg.Theirs{SourceID: id, ID: c.ID, Names: c.Names, Upcoming: c.Upcoming, Current: c.Current})
		}
	}
	for _, r := range stored {
		if fresh[r.SourceID] != nil {
			continue
		}
		var names []string
		_ = json.Unmarshal([]byte(r.Names), &names) // the column holds a JSON array (CHECK)
		theirs = append(theirs, epg.Theirs{SourceID: r.SourceID, ID: r.EpgChannelID, Names: names, Upcoming: r.Upcoming == 1})
	}
	ours := make([]epg.Ours, 0, len(chans))
	byID := make(map[int64]liveq.ListLiveEpgMappingsRow, len(chans))
	for _, c := range chans {
		name := c.Name
		if c.OwnName.Valid {
			name = c.OwnName.String
		}
		ours = append(ours, epg.Ours{ChannelID: c.ID, TvgID: c.TvgID.String, Name: name, Mode: c.EpgMode,
			SourceID: c.EpgSourceID.Int64, EpgID: c.EpgChannelID.String})
		byID[c.ID] = c
	}
	results := epg.Match(ours, theirs)
	if s.mapRead != nil {
		s.mapRead()
	}
	suggestions := map[int64][]epg.Candidate{}
	err = s.tx(ctx, func(q *liveq.Queries) error {
		for _, r := range results {
			if len(r.Candidates) > 0 {
				suggestions[r.ChannelID] = r.Candidates
			}
			c := byID[r.ChannelID]
			if c.EpgMode == r.Mode && c.EpgSourceID.Int64 == r.SourceID && c.EpgChannelID.String == r.EpgID {
				continue
			}
			// Only while the channel has the mapping read above: one set by hand meanwhile stays.
			p := liveq.SetLiveChannelEpgMappingIfUnchangedParams{EpgMode: r.Mode, ID: r.ChannelID,
				WasMode: c.EpgMode, WasSourceID: c.EpgSourceID, WasChannelID: c.EpgChannelID}
			if r.SourceID != 0 {
				p.EpgSourceID = sql.NullInt64{Int64: r.SourceID, Valid: true}
				p.EpgChannelID = nullString(r.EpgID)
			}
			if err := q.SetLiveChannelEpgMappingIfUnchanged(ctx, p); err != nil {
				return fmt.Errorf("store mapping: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.suggest.Store(&suggestions)
	return nil
}

// storeProgrammes reads the programmes of the channels mapped to an enabled channel and replaces
// them per channel, one small transaction each (K31-N-07).
func (s *Service) storeProgrammes(ctx context.Context, l *guideLoad) error {
	chans, err := liveq.New(s.db.Read).ListLiveEpgMappings(ctx)
	if err != nil {
		return fmt.Errorf("live: list mappings: %w", err)
	}
	want := map[string]bool{}
	for _, c := range chans {
		if c.Enabled == 1 && c.EpgSourceID.Int64 == l.row.ID && c.EpgChannelID.Valid && mapped(c.EpgMode) {
			want[c.EpgChannelID.String] = true
		}
	}
	opts := l.opts
	opts.Want = func(id string) bool { return want[id] }
	g, err := l.file.Read(ctx, opts)
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(want))
	for _, c := range g.Channels {
		if !want[c.ID] {
			continue
		}
		ids = append(ids, c.ID)
		err := s.tx(ctx, func(q *liveq.Queries) error {
			if err := q.DeleteLiveProgrammesOf(ctx, liveq.DeleteLiveProgrammesOfParams{SourceID: l.row.ID, EpgChannelID: c.ID}); err != nil {
				return fmt.Errorf("delete programmes: %w", err)
			}
			for _, p := range c.Programmes {
				if p.Title == "" {
					continue
				}
				cats, err := episodeCategories(p.Categories)
				if err != nil {
					return err
				}
				if err := q.InsertLiveProgramme(ctx, liveq.InsertLiveProgrammeParams{SourceID: l.row.ID, EpgChannelID: c.ID,
					StartMs: p.Start.UnixMilli(), StopMs: p.Stop.UnixMilli(), Title: p.Title, Subtitle: nullString(p.Subtitle),
					Description: nullString(p.Description), Season: nullCount(p.Season), Episode: nullCount(p.Episode),
					EpisodeID: nullString(p.EpisodeID), SeriesID: nullString(p.SeriesID), Categories: cats,
					Year: nullCount(p.Year)}); err != nil {
					return fmt.Errorf("insert programme: %w", err)
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		l.stored = true
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return fmt.Errorf("live: ids: %w", err)
	}
	if err := liveq.New(s.db.Write).DeleteLiveProgrammesExcept(ctx, liveq.DeleteLiveProgrammesExceptParams{SourceID: l.row.ID,
		Ids: string(raw)}); err != nil {
		return fmt.Errorf("live: remove programmes: %w", err)
	}
	l.stored = true
	return nil
}

// mapped reports a mapping that follows a programme channel.
func mapped(mode string) bool {
	return mode == model.LiveEpgByID || mode == model.LiveEpgByName || mode == model.LiveEpgManual
}

// refreshNowNext reads the table in memory again: the programmes of the next nowNextSpan of every
// mapped channel (13.4), one refresh at a time, so an older reading never replaces a newer one.
func (s *Service) refreshNowNext(ctx context.Context) {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	now := s.now()
	rows, err := liveq.New(s.db.Read).ListLiveChannelProgrammes(ctx, liveq.ListLiveChannelProgrammesParams{From: now.UnixMilli(),
		Until: now.Add(nowNextSpan).UnixMilli()})
	if err != nil {
		s.log.WarnContext(ctx, "live now and next not read", "err", err)
		return
	}
	t := nowNext{}
	for _, r := range rows {
		if len(t[r.ChannelID]) < nowNextMax {
			t[r.ChannelID] = append(t[r.ChannelID], model.LiveProgramme{Start: time.UnixMilli(r.StartMs).UTC(),
				End: time.UnixMilli(r.StopMs).UTC(), Title: r.Title})
		}
	}
	s.nowNext.Store(&t)
	last, err := liveq.New(s.db.Read).ListLiveChannelLastStarts(ctx, guideFiller.Milliseconds())
	if err != nil {
		s.log.WarnContext(ctx, "live reach of the programme data not read", "err", err)
		return
	}
	starts := make(map[int64]int64, len(last))
	for _, r := range last {
		if r.LastStartMs != 0 {
			starts[r.ChannelID] = r.LastStartMs
		}
	}
	s.lastStarts.Store(&starts)
	stretches, err := liveq.New(s.db.Read).ListLiveChannelSpans(ctx, liveq.ListLiveChannelSpansParams{
		GapMs: guideLeastGap.Milliseconds(), FillerMs: guideFiller.Milliseconds()})
	if err != nil {
		s.log.WarnContext(ctx, "live gaps of the programme data not read", "err", err)
		return
	}
	spans := map[int64][]span{}
	for _, r := range stretches {
		spans[r.ChannelID] = append(spans[r.ChannelID], span{r.StartMs, r.StopMs})
	}
	s.spans.Store(&spans)
}

// span is a stretch of time in Unix milliseconds.
type span struct{ start, stop int64 }

// gaps are the stretches of at least guideLeastGap between now and until (dataUntil) in which none
// of the channels has a programme, by start. It reads the table in memory.
func (s *Service) gaps(list []model.LiveChannel, now, until time.Time) []model.LiveGuideGap {
	spans := s.spans.Load()
	if spans == nil || until.IsZero() {
		return nil
	}
	var all []span
	for _, c := range list {
		all = append(all, (*spans)[c.ID]...)
	}
	slices.SortFunc(all, func(a, b span) int { return cmp.Compare(a.start, b.start) })
	var out []model.LiveGuideGap
	at, end := now.UnixMilli(), until.UnixMilli()
	add := func(to int64) {
		if to-at >= guideLeastGap.Milliseconds() {
			out = append(out, model.LiveGuideGap{Start: time.UnixMilli(at).UTC(), End: time.UnixMilli(to).UTC()})
		}
	}
	for _, p := range all {
		if p.start >= end {
			break
		}
		add(p.start)
		at = max(at, p.stop)
	}
	add(end)
	return out
}

// dataUntil is the start of the latest programme of the channels, at most now plus guideMaxAhead;
// zero without one that starts after now. It reads the table in memory.
func (s *Service) dataUntil(list []model.LiveChannel, now time.Time) time.Time {
	starts := s.lastStarts.Load()
	if starts == nil {
		return time.Time{}
	}
	var latest int64
	for _, c := range list {
		latest = max(latest, (*starts)[c.ID])
	}
	if latest <= now.UnixMilli() {
		return time.Time{}
	}
	return time.UnixMilli(min(latest, now.Add(guideMaxAhead).UnixMilli())).UTC()
}

// withNowNext fills Now and Next of the channels from the table in memory at now.
func (s *Service) withNowNext(list []model.LiveChannel, now time.Time) {
	t := s.nowNext.Load()
	if t == nil {
		return
	}
	for i := range list {
		ps := (*t)[list[i].ID]
		for j, p := range ps {
			if !p.End.After(now) {
				continue
			}
			if !p.Start.After(now) {
				list[i].Now = brief(p)
				if j+1 < len(ps) {
					list[i].Next = brief(ps[j+1])
				}
			} else {
				list[i].Next = brief(p)
			}
			break
		}
	}
}

func brief(p model.LiveProgramme) *model.LiveProgrammeBrief {
	return &model.LiveProgrammeBrief{Title: p.Title, Start: p.Start, End: p.End}
}

// Guide is the programmes of the channels the profile sees in the window (from, default now, at
// most 7 days ahead; hours 1 to 24, default 4; B.26), descriptions cut to 1000 characters. The
// channels are those of ListChannels from the place of r.
func (s *Service) Guide(ctx context.Context, r *http.Request, session model.Session, w model.LiveGuideWindow) ([]model.LiveGuideChannel, error) {
	g, err := s.GuideAnswer(ctx, r, session, w)
	return g.Channels, err
}

// GuideAnswer is Guide with how far the programme data reaches: DataUntil is the start of the
// latest programme of those channels, at most now plus guideMaxAhead, the same in every window;
// zero without a programme that starts after now. It comes from the table in memory (lastStarts),
// so a request reads no more of the database than Guide. Gaps come from memory too (spans).
func (s *Service) GuideAnswer(ctx context.Context, r *http.Request, session model.Session, w model.LiveGuideWindow) (model.LiveGuide, error) {
	shown, err := s.ListChannels(ctx, r, session)
	if err != nil {
		return model.LiveGuide{}, err
	}
	list := shown.Channels
	hours := w.Hours
	if hours == 0 {
		hours = guideDefaultHours
	}
	if hours < 1 || hours > guideMaxHours {
		return model.LiveGuide{}, (&model.ValidationError{}).Add("hours", "invalid_value")
	}
	now := s.now()
	from := w.From
	if from.IsZero() {
		from = now
	}
	if from.After(now.Add(guideMaxAhead)) {
		return model.LiveGuide{}, (&model.ValidationError{}).Add("from", "invalid_value")
	}
	rows, err := liveq.New(s.db.Read).ListLiveChannelProgrammes(ctx, liveq.ListLiveChannelProgrammesParams{From: from.UnixMilli(),
		Until: from.Add(time.Duration(hours) * time.Hour).UnixMilli()})
	if err != nil {
		return model.LiveGuide{}, fmt.Errorf("live: guide: %w", err)
	}
	by := map[int64][]model.LiveProgramme{}
	for _, r := range rows {
		by[r.ChannelID] = append(by[r.ChannelID], model.LiveProgramme{Start: time.UnixMilli(r.StartMs).UTC(),
			End: time.UnixMilli(r.StopMs).UTC(), Title: r.Title, Subtitle: r.Subtitle.String,
			Description: truncateRunes(r.Description.String, guideDescMax)})
	}
	out := make([]model.LiveGuideChannel, 0, len(list))
	for _, c := range list {
		out = append(out, model.LiveGuideChannel{ChannelID: c.ID, Programmes: append([]model.LiveProgramme{}, by[c.ID]...)})
	}
	until := s.dataUntil(list, now)
	return model.LiveGuide{Channels: out, DataUntil: until, Gaps: s.gaps(list, now, until)}, nil
}
