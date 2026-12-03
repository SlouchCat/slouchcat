package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Sources of the administrator (LA-02, LA-03; 07 3.2, 6, 10.3; 08 3.7).

const (
	kindURL    = "m3u_url"
	kindFile   = "m3u_file"
	kindXtream = "xtream"
	kindSingle = "single"

	tableSources = "live_sources"
	tableHeaders = "live_source_headers"
	tableStreams = "live_channel_streams"
	tableChannel = "live_channels"

	maxURLLen      = 4096
	maxCredLen     = 256
	maxHeaders     = 16
	maxHeaderValue = 4 << 10
	maxOrigins     = 32
	maxNameLen     = 200
)

var headerName = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// forbiddenHeader reports request headers no source may set, also not the administrator (12 5.2):
// the list of the receivers (ingest.ForbiddenHeader), so a source the catalogue takes is one the
// receivers can connect. The User-Agent has a field of its own.
func forbiddenHeader(name string) bool { return ingest.ForbiddenHeader(name) }

type header struct{ name, value string }

// sourceRow is a source with its values decrypted, in memory only.
type sourceRow struct {
	liveq.LiveSource
	url, user, pass, ua string
	headers             []header
	origins             []liveq.LiveSourceOrigin
	targets             []liveq.LiveNetTarget
	// missing: a value is the placeholder of a backup without secrets or unreadable with this
	// key; the source is not fetched until the access is entered again (AK-L-329).
	missing bool
}

// sourceID is the id of the source; 0 for no source (a new one).
func (r *sourceRow) sourceID() int64 {
	if r == nil {
		return 0
	}
	return r.ID
}

// targetRows are the stored fixed targets; none for no source.
func (r *sourceRow) targetRows() []liveq.LiveNetTarget {
	if r == nil {
		return nil
	}
	return r.targets
}

func (r *sourceRow) adminOrigins() []string {
	var out []string
	for _, o := range r.origins {
		if o.AddedBy == "admin" {
			out = append(out, o.Origin)
		}
	}
	return out
}

// siteOf is the site of an address for a log line; "" for a source without one (a file).
func siteOf(u *url.URL) string {
	if u == nil {
		return ""
	}
	return site(u)
}

// secure reports whether the source's own address is https (ingest.Target.Secure).
func (r *sourceRow) secure() bool {
	u, err := url.Parse(r.url)
	return err == nil && u.Scheme == "https"
}

func (r *sourceRow) originList() []string {
	out := make([]string, len(r.origins))
	for i, o := range r.origins {
		out[i] = o.Origin
	}
	return out
}

// credentials are the values a fetch sends to the fixed origins.
func (r *sourceRow) credentials() Credentials {
	c := Credentials{UserAgent: r.ua}
	if r.Kind != kindXtream {
		c.Username, c.Password = r.user, r.pass
	}
	if len(r.headers) > 0 {
		c.Header = http.Header{}
		for _, h := range r.headers {
			c.Header.Set(h.name, h.value)
		}
	}
	return c
}

func headerColumn(name string) string { return "value_enc." + strings.ToLower(name) }

func (s *Service) loadSource(ctx context.Context, q *liveq.Queries, id int64) (*sourceRow, error) {
	src, err := q.GetLiveSource(ctx, id)
	if err != nil {
		return nil, notFound(err)
	}
	r := &sourceRow{LiveSource: src}
	open := func(v sql.NullString, column string) string {
		plain, err := s.open(v, tableSources, column, id)
		if err != nil {
			r.missing = true
		}
		return plain
	}
	r.url = open(src.UrlEnc, "url_enc")
	r.user = open(src.UsernameEnc, "username_enc")
	r.pass = open(src.PasswordEnc, "password_enc")
	r.ua = open(src.UserAgentEnc, "user_agent_enc")
	hs, err := q.ListLiveSourceHeaders(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list live source headers: %w", err)
	}
	for _, h := range hs {
		v, err := s.open(sql.NullString{String: h.ValueEnc, Valid: true}, tableHeaders, headerColumn(h.Name), id)
		if err != nil {
			r.missing = true
		}
		r.headers = append(r.headers, header{name: h.Name, value: v})
	}
	if r.origins, err = q.ListLiveSourceOrigins(ctx, id); err != nil {
		return nil, fmt.Errorf("list live source origins: %w", err)
	}
	if r.targets, err = s.sourceTargets(ctx, q, id); err != nil {
		return nil, err
	}
	return r, nil
}

// SourcesWithoutAccess returns the sources whose access is not there (Target.AccessMissing, AK-L-329):
// a value of theirs is the placeholder of a backup without secrets, or another key wrote it. The
// server never connects to them, so their entries do not count for the health of a channel
// (model.LiveHealthOf). An entry whose own value is the placeholder is found by the queries; one that
// only another key wrote, below a source without any value of its own, is not.
func (s *Service) SourcesWithoutAccess(ctx context.Context) ([]int64, error) {
	rows, err := s.read.ListLiveSources(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live sources: %w", err)
	}
	headers, err := s.read.ListLiveSourceHeaderValues(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live source headers: %w", err)
	}
	missing := map[int64]bool{}
	for _, h := range headers {
		if _, err := s.open(sql.NullString{String: h.ValueEnc, Valid: true}, tableHeaders, headerColumn(h.Name), h.SourceID); err != nil {
			missing[h.SourceID] = true
		}
	}
	out := []int64{}
	for _, r := range rows {
		for column, v := range map[string]sql.NullString{"url_enc": r.UrlEnc, "username_enc": r.UsernameEnc,
			"password_enc": r.PasswordEnc, "user_agent_enc": r.UserAgentEnc} {
			if _, err := s.open(v, tableSources, column, r.ID); err != nil {
				missing[r.ID] = true
			}
		}
		if missing[r.ID] {
			out = append(out, r.ID)
		}
	}
	return out, nil
}

// NotPermitted lists the visible channels the viewers see as not_permitted, each with every source
// it has an entry of that counts (the one rule for every count, model.LiveHealthOf).
func (s *Service) NotPermitted(ctx context.Context) ([]liveq.ListLiveNotPermittedChannelsRow, error) {
	none, err := s.SourcesWithoutAccess(ctx)
	if err != nil {
		return nil, err
	}
	noAccess, err := json.Marshal(none)
	if err != nil {
		return nil, err
	}
	rows, err := s.read.ListLiveNotPermittedChannels(ctx, string(noAccess))
	if err != nil {
		return nil, fmt.Errorf("list live channels not permitted: %w", err)
	}
	return rows, nil
}

// Sources lists every source with its numbers (listLiveSources, LA-02).
func (s *Service) Sources(ctx context.Context) ([]model.LiveSource, error) {
	rows, err := s.read.ListLiveSources(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live sources: %w", err)
	}
	counts, err := s.sourceCounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]model.LiveSource, 0, len(rows))
	for _, row := range rows {
		m, err := s.sourceModel(ctx, row.ID, counts)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// SetSourceHints names the hint of a source with preload on (LiveSource.Hint, stage 3): the live
// service knows whether the source refused a further connection or cut the older one
// (single_connection, 04 5.3). Main sets it once at start; nil names no hint.
func (s *Service) SetSourceHints(fn func(sourceID int64) string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sourceHint = fn
}

func (s *Service) hintOf() func(int64) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sourceHint
}

// Source returns one source without secrets (getLiveSource).
func (s *Service) Source(ctx context.Context, id int64) (model.LiveSource, error) {
	counts, err := s.sourceCounts(ctx)
	if err != nil {
		return model.LiveSource{}, err
	}
	return s.sourceModel(ctx, id, counts)
}

// sourceCounts are the numbers of every source that read all its channels, read once for a list.
type sourceCounts struct {
	channels     map[int64]liveq.LiveSourceChannelCountsRow
	notPermitted map[int64]int
}

func (s *Service) sourceCounts(ctx context.Context) (sourceCounts, error) {
	out := sourceCounts{channels: map[int64]liveq.LiveSourceChannelCountsRow{}, notPermitted: map[int64]int{}}
	rows, err := s.read.LiveSourceChannelCounts(ctx)
	if err != nil {
		return out, fmt.Errorf("count live source channels: %w", err)
	}
	for _, c := range rows {
		out.channels[c.SourceID] = c
	}
	blocked, err := s.NotPermitted(ctx)
	if err != nil {
		return out, err
	}
	for _, b := range blocked {
		out.notPermitted[b.SourceID]++
	}
	return out, nil
}

func (s *Service) sourceModel(ctx context.Context, id int64, counts sourceCounts) (model.LiveSource, error) {
	r, err := s.loadSource(ctx, s.read, id)
	if err != nil {
		return model.LiveSource{}, err
	}
	m := model.LiveSource{
		ID: r.ID, Kind: r.Kind, Name: r.Name, Enabled: r.Enabled == 1, Site: r.Site.String,
		HasCredentials: r.UsernameEnc.Valid, HasCustomUserAgent: r.UserAgentEnc.Valid, Origins: r.originList(),
		HeaderNames:        []string{},
		NewChannelsEnabled: r.NewEnabled == 1, TakeGroups: r.TakeGroups == 1, TakeNumbers: r.TakeNumbers == 1,
		ImportState: r.ImportState, ImportError: r.ImportError.String, LastImportAt: msTime(r.LastImportAt),
		AccessState: r.AccessState, AccessRetryAt: msTime(r.AccessRetryAt), HostMismatch: r.HostMismatch == 1,
		LocalTargets: targetModels(r.targets), ListenInterface: r.ListenInterface.String,
		RefreshEveryMinutes: int(r.RefreshMinutes.Int64), GuardIncomplete: r.GuardIncomplete == 1,
		PreloadEnabled: r.PreloadEnabled == 1,
	}
	if hint := s.hintOf(); hint != nil && m.PreloadEnabled {
		m.Hint = hint(id) // single_connection, only for a source with the switch on (15 V-7)
	}
	if r.RefreshAtMinute.Valid {
		at := int(r.RefreshAtMinute.Int64)
		m.RefreshAtMinute = &at
	}
	if r.EpgOfferSite.Valid { // stage 2 (Z-6): offered until a url EPG source has that site
		n, err := s.read.CountLiveEPGSourcesAtSite(ctx, r.EpgOfferSite)
		if err != nil {
			return model.LiveSource{}, fmt.Errorf("count live epg sources: %w", err)
		}
		if n == 0 {
			m.EPGOffer = r.EpgOfferSite.String
		}
	}
	if r.RefreshMinutes.Valid {
		m.NextRefreshAt = msTime(r.NextRefreshAt)
	}
	for _, h := range r.headers {
		m.HeaderNames = append(m.HeaderNames, h.name)
	}
	if r.missing {
		m.ImportError = codeAccessMissing // «Zugang neu eingeben» (RD-08, AK-L-329)
	}
	s.mu.Lock()
	if p, ok := s.progress[id]; ok && r.ImportState == "running" {
		m.Progress = &p
	}
	s.mu.Unlock()
	if s.running != nil {
		v := s.running.SourceViewers(id)
		m.RunningViewers = &v
		if rr, ok := s.running.(RecordingRunning); ok {
			n := rr.SourceRecordings(id)
			m.RunningRecordings = &n
		}
	}
	c := counts.channels[id]
	m.Channels, m.Active, m.Missing, m.Groups = int(c.Channels), int(c.Active), int(c.Missing), int(c.GroupCount)
	m.Offered, m.NotPermitted = int(c.Offered), counts.notPermitted[id]
	orphans, err := s.read.ListLiveSourceOrphans(ctx, id)
	if err != nil {
		return model.LiveSource{}, fmt.Errorf("list live source orphans: %w", err)
	}
	m.Orphans = len(orphans)
	favs, err := s.read.CountLiveSourceOrphanFavorites(ctx, id)
	if err != nil {
		return model.LiveSource{}, fmt.Errorf("count live orphan favourites: %w", err)
	}
	m.OrphanFavorites = int(favs)
	if m.LocalNotAllowed, err = s.localNotAllowed(ctx, id); err != nil {
		return model.LiveSource{}, err
	}
	return m, nil
}

// sourceInput is a checked LiveSourceWrite merged with the stored source.
type sourceInput struct {
	kind, name                                 string
	url                                        *url.URL // without credentials; nil for a file
	user, pass, ua                             string
	headers                                    []header
	adminOrigins                               []string
	enabled, newEnabled, takeGroups, takeNums  bool
	preload                                    bool // stage 3: «Vorladen für Sender dieser Quelle»
	uploadID                                   string
	previewID                                  int64
	exclude                                    []int
	newChannelName                             string
	newChannelNumber                           int
	addToChannel                               int64
	urlChanged, credChanged, uaChanged         bool
	headersChanged, originsChanged, fileChange bool
	// Stage H: the fixed targets in the home network (the whole new list and the stored one), the
	// listening interface, and the administrator a new target is confirmed by.
	targets, curTargets           []netTarget
	listen                        string
	targetsChanged, listenChanged bool
	adminID                       int64
	// tokens are the confirmTokens of the new targets, spent when they are stored.
	tokens []tokenUse
	// Stage 1b: the interval in minutes (0: by hand only) and the minute of the day (-1: any
	// time) of the refresh on a schedule.
	refreshMinutes, refreshAt int64
	refreshChanged            bool
}

// rulesChanged: the change ends the receivers of the source (07 10.3, 04 10.9).
func (in *sourceInput) rulesChanged() bool {
	return in.secretsChanged() || in.targetsChanged || in.listenChanged
}

func (in *sourceInput) secretsChanged() bool {
	return in.urlChanged || in.credChanged || in.uaChanged || in.headersChanged || in.originsChanged
}

// defaultOrigin is the origin of the entered address (T-28: ab Werk nur dieser); a udp or rtp
// stream has none (it sends no request).
func (in *sourceInput) defaultOrigin() string {
	if in.url == nil || udpScheme(in.url.Scheme) {
		return ""
	}
	return origin(in.url)
}

func (in *sourceInput) urlString() string {
	if in.url == nil {
		return ""
	}
	return in.url.String()
}

// resolveWrite checks w and merges it with cur (nil for a new source).
func (s *Service) resolveWrite(ctx context.Context, w model.LiveSourceWrite, cur *sourceRow) (*sourceInput, error) {
	var verr *model.ValidationError
	in := &sourceInput{enabled: true, newEnabled: true, takeGroups: true, takeNums: true}
	if cur != nil {
		in.kind, in.name = cur.Kind, cur.Name
		in.user, in.pass, in.ua = cur.user, cur.pass, cur.ua
		in.headers = slices.Clone(cur.headers)
		in.adminOrigins = cur.adminOrigins()
		in.enabled, in.newEnabled, in.takeGroups, in.takeNums = cur.Enabled == 1, cur.NewEnabled == 1, cur.TakeGroups == 1, cur.TakeNumbers == 1
		in.preload = cur.PreloadEnabled == 1
		if cur.url != "" {
			in.url, _ = url.Parse(cur.url)
		}
		in.curTargets = storedTargets(cur.targets)
		in.listen = cur.ListenInterface.String
	}
	in.targets, in.adminID = in.curTargets, w.AdminID
	if w.LocalTargets != nil {
		in.targets, in.targetsChanged, in.tokens, verr = s.resolveTargets(*w.LocalTargets, w.AdminID, cur.sourceID(), in.curTargets, verr)
	}
	if w.ListenInterface != nil {
		var name string
		if name, verr = s.resolveListen(*w.ListenInterface, verr); name != in.listen && verr == nil {
			in.listen, in.listenChanged = name, true
		}
	}
	switch {
	case w.Kind != nil && cur != nil && *w.Kind != cur.Kind:
		verr = verr.Add("kind", "immutable")
	case w.Kind != nil:
		in.kind = *w.Kind
	}
	if !slices.Contains([]string{kindURL, kindFile, kindXtream, kindSingle}, in.kind) {
		verr = verr.Add("kind", "required")
	}
	verr = resolveRefresh(in, w, cur, verr)
	if w.Name != nil {
		in.name = strings.TrimSpace(*w.Name)
	}
	if n := utf8.RuneCountInString(in.name); n < 1 || n > maxNameLen || strings.ContainsFunc(in.name, isControl) {
		verr = verr.Add("name", "invalid")
	}
	user, pass := w.Username, w.Password
	if w.URL != nil {
		u, code := s.checkSourceURL(*w.URL, in.kind, guardTargets(in.targets))
		if code != "" {
			verr = verr.Add("url", code)
		} else {
			// The sender of udp://sender@group:port is no credential (A-3).
			if eu, ep, had := splitCredentials(u); had && !udpScheme(u.Scheme) {
				if user == nil {
					user = &eu
				}
				if pass == nil {
					pass = &ep
				}
			}
			in.urlChanged = cur == nil || cur.url != u.String() || cur.missing
			in.url = u
		}
	}
	if in.kind != kindFile && in.url == nil && verr == nil {
		verr = verr.Add("url", "required")
	}
	for field, v := range map[string]*string{"username": user, "password": pass, "userAgent": w.UserAgent} {
		if v != nil && (len(*v) > maxCredLen || strings.ContainsFunc(*v, isControl)) {
			verr = verr.Add(field, "invalid")
		}
	}
	if user != nil && *user != in.user {
		in.user, in.credChanged = *user, true
	}
	if pass != nil && *pass != in.pass {
		in.pass, in.credChanged = *pass, true
	}
	if w.UserAgent != nil && *w.UserAgent != in.ua {
		in.ua, in.uaChanged = strings.TrimSpace(*w.UserAgent), true
	}
	if in.kind == kindXtream && (in.user == "" || in.pass == "") {
		verr = verr.Add("username", "required")
	}
	if w.Headers != nil {
		verr = s.resolveHeaders(in, *w.Headers, cur, verr)
	}
	if w.Origins != nil {
		var list []string
		for _, o := range *w.Origins {
			c, ok := parseOrigin(o)
			switch {
			case !ok:
				verr = verr.Add("origins", "invalid")
			case c != in.defaultOrigin() && !slices.Contains(list, c):
				list = append(list, c)
			}
		}
		if len(list) > maxOrigins {
			verr = verr.Add("origins", "too_many")
		}
		in.originsChanged = !slices.Equal(list, in.adminOrigins)
		in.adminOrigins = list
	}
	// Secrets of an https source never go to an http origin (RT-14, 12 5.2): checked on the result,
	// so a source that moves to https keeps no http origin it had before.
	if in.url != nil && in.url.Scheme == "https" && slices.ContainsFunc(in.adminOrigins, func(o string) bool { return strings.HasPrefix(o, "http://") }) {
		verr = verr.Add("origins", "http_origin")
	}
	if in.kind == kindFile && (w.Headers != nil && len(*w.Headers) > 0 || in.ua != "" || in.user != "") {
		verr = verr.Add("headers", "invalid")
	}
	if w.UploadID != nil {
		if in.kind != kindFile {
			verr = verr.Add("uploadId", "invalid")
		} else if _, err := s.uploadPath(*w.UploadID); err != nil {
			verr = verr.Add("uploadId", "not_found")
		} else {
			in.uploadID, in.fileChange = *w.UploadID, true
		}
	}
	if in.kind == kindFile && cur == nil && in.uploadID == "" {
		verr = verr.Add("uploadId", "required")
	}
	if w.PreviewImportID != nil {
		in.previewID = *w.PreviewImportID
		in.exclude = w.ExcludeEntries
		if in.kind == kindSingle {
			verr = verr.Add("previewImportId", "invalid")
		}
	}
	for _, b := range []struct {
		v   *bool
		dst *bool
	}{{w.Enabled, &in.enabled}, {w.NewChannelsEnabled, &in.newEnabled}, {w.TakeGroups, &in.takeGroups}, {w.TakeNumbers, &in.takeNums},
		{w.PreloadEnabled, &in.preload}} {
		if b.v != nil {
			*b.dst = *b.v
		}
	}
	if in.kind == kindSingle && cur == nil {
		verr = s.resolveSingle(ctx, in, w, verr)
	}
	if verr != nil {
		return nil, verr
	}
	return in, nil
}

// checkInterface is S-13 for createLiveSource and updateLiveSource (seventh addendum to question
// 37, point 8, interpretation Z-8b of the build session), not for a test: a source that would be on
// with a confirmed udp target and without a listening interface is refused when the write turns it
// on or changes its targets or its interface. One that is on from an older state stays on and shows
// «Schnittstelle fehlt» (LiveSource.InterfaceMissing). cur is nil for a new source.
func (in *sourceInput) checkInterface(cur *sourceRow) error {
	// For a new source every target is a change as well (targetsChanged), so turnsOn only matters
	// for a stored source that is off.
	turnsOn := cur == nil || cur.Enabled == 0
	if in.enabled && (turnsOn || in.targetsChanged || in.listenChanged) && model.LiveInterfaceMissing(in.listen, targetProtocols(in.targets)) {
		var verr *model.ValidationError
		return verr.Add("enabled", "interface_missing")
	}
	return nil
}

// targetProtocols lists the protocols of the fixed targets (model.LiveInterfaceMissing).
func targetProtocols(list []netTarget) []string {
	out := make([]string, len(list))
	for i, t := range list {
		out[i] = string(t.proto)
	}
	return out
}

func isControl(r rune) bool { return r < 0x20 || r == 0x7f }

// checkSourceURL checks the address of a source: http or https with a host, for a single stream
// since stage H also udp or rtp; in the home network only inside the fixed targets tg of the
// source (T-5, 04 10.9). The code is "" for a usable one.
func (s *Service) checkSourceURL(raw, kind string, tg []netguard.Target) (*url.URL, string) {
	raw = strings.TrimSpace(raw)
	if kind == kindFile {
		return nil, "invalid"
	}
	if raw == "" || len(raw) > maxURLLen || strings.ContainsFunc(raw, isControl) {
		return nil, "invalid"
	}
	parse := parseStreamURL
	if kind == kindSingle {
		parse = parseEntryURL
	}
	pu, fault := parse(raw)
	switch fault {
	case "":
	case faultUnsupportedScheme:
		return nil, codeUnsupportedScheme
	default:
		return nil, "invalid"
	}
	if s.blockedURL(tg, pu.u) {
		return nil, codeLocalNotAllowed
	}
	pu.u.Fragment = ""
	return pu.u, ""
}

func (s *Service) resolveHeaders(in *sourceInput, hs []model.LiveSourceHeader, cur *sourceRow, verr *model.ValidationError) *model.ValidationError {
	if len(hs) > maxHeaders {
		return verr.Add("headers", "too_many")
	}
	var out []header
	for _, h := range hs {
		name := strings.TrimSpace(h.Name)
		switch {
		case !headerName.MatchString(name):
			return verr.Add("headers", "invalid")
		case forbiddenHeader(name):
			return verr.Add("headers", "forbidden_header")
		case slices.ContainsFunc(out, func(o header) bool { return strings.EqualFold(o.name, name) }):
			return verr.Add("headers", "duplicate")
		}
		if h.Value == nil {
			i := -1
			if cur != nil {
				i = slices.IndexFunc(cur.headers, func(o header) bool { return strings.EqualFold(o.name, name) })
			}
			if i < 0 {
				return verr.Add("headers", "value_required")
			}
			out = append(out, header{name: name, value: cur.headers[i].value})
			continue
		}
		if len(*h.Value) > maxHeaderValue || strings.ContainsAny(*h.Value, "\r\n\x00") {
			return verr.Add("headers", "invalid")
		}
		out = append(out, header{name: name, value: *h.Value})
	}
	in.headersChanged = !slices.Equal(out, in.headers)
	in.headers = out
	return verr
}

func (s *Service) resolveSingle(ctx context.Context, in *sourceInput, w model.LiveSourceWrite, verr *model.ValidationError) *model.ValidationError {
	in.newChannelName = in.name
	if w.NewChannelName != nil && strings.TrimSpace(*w.NewChannelName) != "" {
		in.newChannelName = truncateRunes(strings.TrimSpace(*w.NewChannelName), maxChannelName)
	}
	if w.AddToChannelID != nil {
		if _, err := s.read.GetLiveChannel(ctx, *w.AddToChannelID); err != nil {
			return verr.Add("single.addToChannelId", "not_found")
		}
		in.addToChannel = *w.AddToChannelID
	}
	if w.NewChannelNumber != nil {
		n := *w.NewChannelNumber
		if n < 1 || n > maxChannelNumber {
			return verr.Add("single.newChannel.number", "out_of_range")
		}
		taken, err := s.read.LiveChannelNumberTaken(ctx, liveq.LiveChannelNumberTakenParams{Number: sql.NullInt64{Int64: int64(n), Valid: true}})
		if err != nil || taken {
			return verr.Add("single.newChannel.number", "number_taken")
		}
		in.newChannelNumber = n
	}
	return verr
}

// writeSecrets stores the encrypted values, headers and origins of source id (in the caller's
// transaction).
func (s *Service) writeSecrets(ctx context.Context, q *liveq.Queries, id int64, in *sourceInput) error {
	seal := func(plain, column string, always bool) (sql.NullString, error) {
		if plain == "" && !always {
			return sql.NullString{}, nil
		}
		v, err := s.keys.EncryptBound(plain, secrets.Binding{Table: tableSources, Column: column, Row: id})
		return sql.NullString{String: v, Valid: true}, err
	}
	creds := in.user != "" || in.pass != ""
	p := liveq.SetLiveSourceSecretsParams{ID: id, Now: s.nowMs()}
	var errs []error
	var err error
	if in.url != nil {
		p.UrlEnc, err = seal(in.url.String(), "url_enc", true)
		errs = append(errs, err)
		p.Site = nullString(site(in.url))
	}
	p.UsernameEnc, err = seal(in.user, "username_enc", creds)
	errs = append(errs, err)
	p.PasswordEnc, err = seal(in.pass, "password_enc", creds)
	errs = append(errs, err)
	p.UserAgentEnc, err = seal(in.ua, "user_agent_enc", false)
	errs = append(errs, err)
	if err := errors.Join(errs...); err != nil {
		return err
	}
	if err := q.SetLiveSourceSecrets(ctx, p); err != nil {
		return fmt.Errorf("store live source secrets: %w", err)
	}
	if err := q.DeleteLiveSourceHeaders(ctx, id); err != nil {
		return fmt.Errorf("replace live source headers: %w", err)
	}
	for i, h := range in.headers {
		v, err := s.keys.EncryptBound(h.value, secrets.Binding{Table: tableHeaders, Column: headerColumn(h.name), Row: id})
		if err != nil {
			return err
		}
		if err := q.InsertLiveSourceHeader(ctx, liveq.InsertLiveSourceHeaderParams{SourceID: id, Name: h.name, ValueEnc: v, Position: int64(i)}); err != nil {
			return fmt.Errorf("store live source header: %w", err)
		}
	}
	if err := q.DeleteLiveSourceOrigins(ctx, id); err != nil {
		return fmt.Errorf("replace live source origins: %w", err)
	}
	if o := in.defaultOrigin(); o != "" {
		if err := q.InsertLiveSourceOrigin(ctx, liveq.InsertLiveSourceOriginParams{SourceID: id, Origin: o, AddedBy: "default", Now: s.nowMs()}); err != nil {
			return fmt.Errorf("store live source origin: %w", err)
		}
	}
	for _, o := range in.adminOrigins {
		if err := q.InsertLiveSourceOrigin(ctx, liveq.InsertLiveSourceOriginParams{SourceID: id, Origin: o, AddedBy: "admin", Now: s.nowMs()}); err != nil {
			return fmt.Errorf("store live source origin: %w", err)
		}
	}
	return nil
}

// writeRefresh stores the interval and the minute of the day of a source with its next run
// counted from base (in the caller's transaction).
func (s *Service) writeRefresh(ctx context.Context, q *liveq.Queries, id int64, in *sourceInput, base time.Time, now int64) error {
	every, at, next := s.refreshColumns(in.refreshMinutes, in.refreshAt, base)
	if err := q.SetLiveSourceRefresh(ctx, liveq.SetLiveSourceRefreshParams{ID: id, RefreshMinutes: every, RefreshAtMinute: at,
		NextRefreshAt: next, Now: now}); err != nil {
		return fmt.Errorf("store live source refresh: %w", err)
	}
	return nil
}

// CreateSource adds a source (createLiveSource, LA-03 step 6): from a preview run it applies
// exactly that state; a single stream gets its channel right away; any other source is queued
// for its first import. A create with a preview is all or nothing: the transaction claims the
// preview, so an expired or already used one adds no source, and a failed apply removes the new
// source again.
func (s *Service) CreateSource(ctx context.Context, w model.LiveSourceWrite) (model.LiveSource, error) {
	in, err := s.resolveWrite(ctx, w, nil)
	if err == nil {
		err = in.checkInterface(nil)
	}
	if err != nil {
		return model.LiveSource{}, err
	}
	var fileSHA string
	if in.kind == kindFile {
		if fileSHA, err = s.uploadSHA(in.uploadID); err != nil {
			return model.LiveSource{}, err
		}
	}
	var id int64
	var events []netTargetEvent
	err = s.inTx(ctx, func(q *liveq.Queries) error {
		creds := in.user != "" || in.pass != ""
		p := liveq.InsertLiveSourceParams{
			Kind: in.kind, Name: in.name, Enabled: boolInt(in.enabled), NewEnabled: boolInt(in.newEnabled),
			TakeGroups: boolInt(in.takeGroups), TakeNumbers: boolInt(in.takeNums), Now: s.nowMs(),
			FileSha256: nullString(fileSHA), PreloadEnabled: boolInt(in.preload), // off unless asked (E-28-29 (b))
		}
		if in.url != nil {
			p.UrlEnc = nullString(secrets.Placeholder)
		}
		if creds {
			p.UsernameEnc, p.PasswordEnc = nullString(secrets.Placeholder), nullString(secrets.Placeholder)
		}
		var err error
		if id, err = q.InsertLiveSource(ctx, p); err != nil {
			return fmt.Errorf("insert live source: %w", err)
		}
		if in.previewID != 0 {
			n, err := q.ClaimLiveSourcePreview(ctx, liveq.ClaimLiveSourcePreviewParams{SourceID: nullInt(id),
				ID: in.previewID, Since: s.now().Add(-previewTTL).UnixMilli()})
			if err != nil {
				return fmt.Errorf("claim live preview: %w", err)
			}
			if n == 0 {
				var verr *model.ValidationError
				return verr.Add("previewImportId", "not_found")
			}
		}
		if err := s.writeSecrets(ctx, q, id, in); err != nil {
			return err
		}
		if in.listen != "" {
			if err := q.SetLiveSourceListenInterface(ctx, liveq.SetLiveSourceListenInterfaceParams{ID: id,
				ListenInterface: nullString(in.listen), Now: p.Now}); err != nil {
				return fmt.Errorf("store live listen interface: %w", err)
			}
		}
		if in.refreshChanged {
			// The first import sets the next run from its end; until then the interval counts
			// from now.
			if err := s.writeRefresh(ctx, q, id, in, s.now(), p.Now); err != nil {
				return err
			}
		}
		if err := s.spendTokens(in.tokens); err != nil {
			return err
		}
		if events, err = s.writeTargets(ctx, q, id, in, p.Now); err != nil {
			return err
		}
		if in.kind == kindSingle {
			return s.insertSingle(ctx, q, id, in)
		}
		return nil
	})
	if err != nil {
		return model.LiveSource{}, err
	}
	s.logTargets(ctx, id, in.adminID, events)
	// Warn and not Info: the project keeps no audit table, these lines are the trace of what the
	// administrator did with the sources (SM-41). The site only, never an address or a secret.
	s.log.WarnContext(ctx, "live source created", "source_id", id, "kind", in.kind, "name", in.name, "site", siteOf(in.url),
		"origins", len(in.adminOrigins), "headers", len(in.headers), "credentials", in.user != "" || in.pass != "",
		"net_targets", len(in.targets), "listen_interface", in.listen, "preload", in.preload)
	// The preview carries its list, so the upload is adopted only once the preview applied: a
	// failed create leaves the upload in place for the next test.
	if in.previewID != 0 {
		if _, err := s.applyPreview(ctx, id, in.previewID, in.exclude, "create"); err != nil {
			return model.LiveSource{}, s.undoCreate(ctx, id, in, err)
		}
	}
	if in.kind == kindFile {
		if err := s.adoptUpload(in.uploadID, id); err != nil {
			return model.LiveSource{}, s.undoCreate(ctx, id, in, err)
		}
	}
	if in.previewID == 0 && in.kind != kindSingle && s.queue != nil {
		if _, err := s.queueRefresh(ctx, id, "create"); err != nil {
			return model.LiveSource{}, err
		}
	}
	return s.Source(ctx, id)
}

// undoCreate removes a source whose create failed after its commit and returns cause: the
// administrator sees an error, so no source may stay behind, or the next attempt adds the same
// list a second time. Channels the preview created become tombstones (a new source has no
// favourites), and the confirmTokens of its targets are free again for that attempt.
func (s *Service) undoCreate(ctx context.Context, id int64, in *sourceInput, cause error) error {
	if err := s.removeSource(context.WithoutCancel(ctx), id, in.name, in.kind, true); err != nil {
		s.log.ErrorContext(ctx, "live source left after a failed create", "source_id", id, "err", err)
		return cause
	}
	s.releaseTokens(in.tokens)
	s.log.WarnContext(ctx, "live source removed after a failed create", "source_id", id, "err", cause)
	return cause
}

// insertSingle creates the channel of a single stream, or adds the stream to an existing channel
// as a further source entry (LA-03 step 4).
func (s *Service) insertSingle(ctx context.Context, q *liveq.Queries, sourceID int64, in *sourceInput) error {
	now := s.nowMs()
	channelID, rank := in.addToChannel, int64(1)
	if channelID == 0 {
		p := liveq.InsertLiveChannelParams{Name: in.newChannelName, NameNorm: nameNorm(in.newChannelName),
			SortKey: nameNorm(in.newChannelName), Enabled: 1, LogoState: "none", Now: now}
		if in.newChannelNumber > 0 {
			p.Number = sql.NullInt64{Int64: int64(in.newChannelNumber), Valid: true}
		}
		var err error
		if channelID, err = q.InsertLiveChannel(ctx, p); err != nil {
			return fmt.Errorf("insert live channel: %w", err)
		}
	} else {
		r, err := q.MaxLiveChannelStreamRank(ctx, channelID)
		if err != nil {
			return fmt.Errorf("rank of live channel: %w", err)
		}
		rank = r + 1
	}
	e := Entry{Name: truncateRunes(in.name, maxSourceName), URL: in.urlString()}
	p := s.prepare(e, nil, guardTargets(in.targets))
	_, err := s.insertStream(ctx, q, sourceID, channelID, rank, p, now)
	return err
}

// UpdateSource changes a source (updateLiveSource). A change of address, credentials, headers or
// origins needs confirm, the number of running viewers, and ends the receivers of the source
// after the commit (07 10.3).
func (s *Service) UpdateSource(ctx context.Context, id int64, w model.LiveSourceWrite, confirm *int) (model.LiveSource, error) {
	return s.updateSource(ctx, id, w, confirm, nil)
}

// updateSource is UpdateSource; acc, when not nil, is an accepted proposal (AcceptProposal): the
// stored targets must still be the ones it was computed with, and its token is spent with the
// targets.
func (s *Service) updateSource(ctx context.Context, id int64, w model.LiveSourceWrite, confirm *int, acc *accepted) (model.LiveSource, error) {
	cur, err := s.loadSource(ctx, s.read, id)
	if err != nil {
		return model.LiveSource{}, err
	}
	if acc != nil && !sameIDs(storedTargets(cur.targets), acc.ids) {
		return model.LiveSource{}, &model.LiveConflictError{Reason: model.LiveConflictChanged}
	}
	in, err := s.resolveWrite(ctx, w, cur)
	if err == nil {
		err = in.checkInterface(cur)
	}
	if err != nil {
		return model.LiveSource{}, err
	}
	if acc != nil {
		in.tokens = append(in.tokens, acc.use)
	}
	if in.rulesChanged() {
		if err := s.checkConfirm(id, confirm); err != nil {
			return model.LiveSource{}, err
		}
	}
	var fileSHA string
	if in.fileChange {
		if fileSHA, err = s.uploadSHA(in.uploadID); err != nil {
			return model.LiveSource{}, err
		}
	}
	if s.beforeSourceWrite != nil {
		s.beforeSourceWrite()
	}
	var rev int64
	var events []netTargetEvent
	err = s.inTx(ctx, func(q *liveq.Queries) error {
		if err := s.sameInterface(ctx, q, cur, in); err != nil {
			return err
		}
		now := s.nowMs()
		if err := q.SetLiveSourceSettings(ctx, liveq.SetLiveSourceSettingsParams{ID: id, Name: in.name, Enabled: boolInt(in.enabled),
			NewEnabled: boolInt(in.newEnabled), TakeGroups: boolInt(in.takeGroups), TakeNumbers: boolInt(in.takeNums),
			PreloadEnabled: boolInt(in.preload), Now: now}); err != nil {
			return fmt.Errorf("update live source: %w", err)
		}
		if in.takeGroups && cur.TakeGroups == 0 {
			// The groups come from the stored entries: a list that stays the same (304, the same
			// checksum, an uploaded file) never reaches the import that would build them.
			if _, err := s.syncSourceGroups(ctx, q, id, true, now); err != nil {
				return err
			}
		}
		if in.secretsChanged() {
			if err := s.writeSecrets(ctx, q, id, in); err != nil {
				return err
			}
		}
		if in.listenChanged {
			if err := q.SetLiveSourceListenInterface(ctx, liveq.SetLiveSourceListenInterfaceParams{ID: id,
				ListenInterface: nullString(in.listen), Now: now}); err != nil {
				return fmt.Errorf("store live listen interface: %w", err)
			}
		}
		if in.refreshChanged {
			// The interval counts from the end of the last run (interpretation B-6); a source
			// never imported counts from now.
			base := s.now()
			if cur.LastImportAt.Valid {
				base = time.UnixMilli(cur.LastImportAt.Int64)
			}
			if err := s.writeRefresh(ctx, q, id, in, base, now); err != nil {
				return err
			}
		}
		if in.targetsChanged {
			// The list was checked against the targets read before the transaction; another
			// save may have changed them since (C6 of the review of stage H). The writes of the
			// server are serialised, so the targets read here are the ones this write replaces.
			if err := s.sameTargets(ctx, q, id, in.curTargets); err != nil {
				return err
			}
			if acc != nil {
				if err := acc.sameSites(ctx, q); err != nil {
					return err
				}
			}
			if err := s.spendTokens(in.tokens); err != nil {
				return err
			}
			var err error
			if events, err = s.writeTargets(ctx, q, id, in, now); err != nil {
				return err
			}
		}
		if in.rulesChanged() {
			var err error
			if rev, err = q.BumpLiveSourceRules(ctx, liveq.BumpLiveSourceRulesParams{ID: id, Now: now}); err != nil {
				return fmt.Errorf("raise live source rules: %w", err)
			}
		}
		if in.fileChange {
			if err := q.SetLiveSourceFile(ctx, liveq.SetLiveSourceFileParams{ID: id, FileSha256: nullString(fileSHA), Now: now}); err != nil {
				return fmt.Errorf("update live source file: %w", err)
			}
		}
		if in.kind == kindSingle && in.urlChanged {
			return s.moveSingle(ctx, q, id, in, now)
		}
		return nil
	})
	if err != nil {
		return model.LiveSource{}, err
	}
	s.log.WarnContext(ctx, "live source changed", "source_id", id, "name", in.name, "site", siteOf(in.url), "enabled", in.enabled,
		"address_changed", in.urlChanged, "credentials_changed", in.credChanged, "user_agent_changed", in.uaChanged,
		"headers_changed", in.headersChanged, "origins_changed", in.originsChanged, "origins", len(in.adminOrigins),
		"file_changed", in.fileChange, "net_targets", len(in.targets), "net_targets_changed", in.targetsChanged,
		"listen_interface", in.listen, "rules_rev", rev, "refresh_minutes", in.refreshMinutes, "refresh_at_minute", in.refreshAt,
		"preload", in.preload)
	s.logTargets(ctx, id, in.adminID, events)
	// A change of the source starts its resting period again at 30 minutes (04 5.3); a change of
	// the switch reaches the reception of its channels.
	s.tellReception(ReceptionChange{SourceID: id, All: in.preload != (cur.PreloadEnabled == 1)})
	if in.refreshChanged {
		s.pollSource(ctx, id)
	}
	if rev > 0 {
		s.cancelImport(id)
		s.tellSource(SourceChange{SourceID: id, RulesRev: rev})
	}
	if in.fileChange {
		if err := s.adoptUpload(in.uploadID, id); err != nil {
			return model.LiveSource{}, err
		}
	}
	switch {
	case in.previewID != 0:
		trigger := "manual"
		if in.fileChange {
			trigger = "upload"
		}
		if _, err := s.applyPreview(ctx, id, in.previewID, in.exclude, trigger); err != nil {
			return model.LiveSource{}, err
		}
	case in.kind != kindSingle && (in.urlChanged || in.credChanged || in.fileChange) && s.queue != nil:
		trigger := "manual"
		if in.fileChange {
			trigger = "upload"
		}
		if _, err := s.queueRefresh(ctx, id, trigger); err != nil && !errors.Is(err, model.ErrLiveImportRunning) {
			return model.LiveSource{}, err
		}
	}
	return s.Source(ctx, id)
}

// sameTargets is a 409 live_conflict (reason changed) when the stored targets of a source are no
// longer cur, the ones the write was checked against: the administrator reloads and saves again.
func (s *Service) sameTargets(ctx context.Context, q *liveq.Queries, sourceID int64, cur []netTarget) error {
	rows, err := s.sourceTargets(ctx, q, sourceID)
	if err != nil {
		return err
	}
	now := storedTargets(rows)
	if !slices.EqualFunc(now, cur, func(a, b netTarget) bool { return a.id == b.id }) {
		return &model.LiveConflictError{Reason: model.LiveConflictChanged}
	}
	return nil
}

// sameInterface is S-13 against the row as it is in the transaction (review N-3): another save
// may have changed the listening interface or the switch since cur was read, and checkInterface
// saw cur. When the source would then end up on, with a udp target and without an interface, the
// write is a 409 live_conflict (reason changed); the administrator reloads and saves again. A
// write that sets the interface itself was checked with it and stores it.
func (s *Service) sameInterface(ctx context.Context, q *liveq.Queries, cur *sourceRow, in *sourceInput) error {
	row, err := q.GetLiveSource(ctx, cur.ID)
	if err != nil {
		return notFound(err)
	}
	if row.ListenInterface == cur.ListenInterface && row.Enabled == cur.Enabled {
		return nil
	}
	listen := in.listen
	if !in.listenChanged {
		listen = row.ListenInterface.String
	}
	if in.enabled && model.LiveInterfaceMissing(listen, targetProtocols(in.targets)) {
		return &model.LiveConflictError{Reason: model.LiveConflictChanged}
	}
	return nil
}

// moveSingle gives the stream of a single source its new address.
func (s *Service) moveSingle(ctx context.Context, q *liveq.Queries, sourceID int64, in *sourceInput, now int64) error {
	rows, err := q.ListLiveSourceStreamsForImport(ctx, sourceID)
	if err != nil {
		return fmt.Errorf("list single stream: %w", err)
	}
	for _, r := range rows {
		e := Entry{Name: r.NameInSource, URL: in.urlString()}
		if err := s.updateStream(ctx, q, r.ID, s.prepare(e, nil, guardTargets(in.targets)), now); err != nil {
			return err
		}
	}
	return nil
}

// checkConfirm compares the confirmed number of viewers with the current one (08 3.7).
func (s *Service) checkConfirm(sourceID int64, confirm *int) error {
	viewers := 0
	if s.running != nil {
		viewers = s.running.SourceViewers(sourceID)
	}
	if confirm == nil || *confirm != viewers {
		return &model.LiveConflictError{Reason: model.LiveConflictConfirmRunning, Viewers: viewers}
	}
	return nil
}

// DeleteSource removes a source (deleteLiveSource, 07 10.3) in one transaction: its orphaned
// channels stay disabled with their favourites, or become tombstones with deleteOrphans; the
// cascade removes headers, origins, runs and source entries through their indexes (RD-04).
func (s *Service) DeleteSource(ctx context.Context, id int64, deleteOrphans bool, confirm *int) error {
	src, err := s.read.GetLiveSource(ctx, id)
	if err != nil {
		return notFound(err)
	}
	if src.ImportState == "running" {
		return model.ErrLiveImportRunning
	}
	if err := s.checkConfirm(id, confirm); err != nil {
		return err
	}
	return s.removeSource(ctx, id, src.Name, src.Kind, deleteOrphans)
}

// removeSource is DeleteSource after its checks (name and kind for the log); a failed create
// calls it for its new source (undoCreate).
func (s *Service) removeSource(ctx context.Context, id int64, name, kind string, deleteOrphans bool) error {
	var tombstones []int64
	var targets []netTarget
	err := s.inTx(ctx, func(q *liveq.Queries) error {
		now := s.nowMs()
		rows, err := s.sourceTargets(ctx, q, id)
		if err != nil {
			return err
		}
		// The cascade removes the targets; the log of the administration keeps each (SM-41). The
		// operation names no administrator, the events carry none.
		targets = storedTargets(rows)
		for _, t := range targets {
			if err := s.netEvent(ctx, q, id, netTargetEvent{kind: eventNetRevoked, t: t}, 0, "", now); err != nil {
				return err
			}
		}
		if deleteOrphans {
			ids, err := q.ListLiveSourceOrphans(ctx, id)
			if err != nil {
				return fmt.Errorf("list live orphans: %w", err)
			}
			for _, c := range ids {
				if err := s.tombstone(ctx, q, c, now); err != nil {
					return err
				}
			}
			tombstones = ids
		} else if err := q.DisableLiveSourceOrphans(ctx, liveq.DisableLiveSourceOrphansParams{SourceID: id, Now: now}); err != nil {
			return fmt.Errorf("disable live orphans: %w", err)
		}
		if err := detachSourceGroups(ctx, q, id, now); err != nil {
			return err
		}
		n, err := q.DeleteLiveSource(ctx, id)
		if err != nil {
			return fmt.Errorf("delete live source: %w", err)
		}
		if n == 0 {
			return model.ErrNotFound
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.log.WarnContext(ctx, "live source deleted", "source_id", id, "name", name, "kind", kind,
		"orphans_deleted", deleteOrphans, "channels_deleted", len(tombstones), "net_targets", len(targets))
	for _, t := range targets {
		s.log.WarnContext(ctx, "live net target revoked", "source_id", id, "address", t.display(),
			"port", int(t.ports.First), "port_last", int(t.ports.Last), "wide", t.wide)
	}
	if f, ok := s.fetch.(interface{ Forget(int64) }); ok {
		f.Forget(id) // the transport of the source and its idle connections (SM-02)
	}
	if p, err := s.cachePath("sources", sourceFile(id)); err == nil {
		_ = os.Remove(p)
	}
	s.dropHeld(id)
	s.tellSource(SourceChange{SourceID: id, Removed: true})
	for _, c := range tombstones {
		s.tellChannel(ChannelChange{ChannelID: c, Deleted: true})
	}
	return nil
}
