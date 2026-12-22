package live

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/live/grants"
	"github.com/slouchcat/slouchcat/server/internal/live/m3u"
	"github.com/slouchcat/slouchcat/server/internal/live/probe"
	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/live/xtream"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Bounds of an Xtream login (contract LiveXtreamInput) and of its calls.
const (
	xtreamFieldMaxLen = 256
	// xtreamTimeout bounds the calls of one login or sync (player_api.php answers up to 64 MB).
	xtreamTimeout = 2 * time.Minute
)

// xtreamLogin is the three fields of an Xtream login. Pass is a secret: never logged, never returned.
type xtreamLogin struct {
	server, user, pass string
}

// xtreamFromAddress reads a login from an address with the marks of an Xtream login (9.1 step 2):
// username and password from the query or from the path /live/<user>/<password>/<n>, the server
// is scheme, host and port with the path before the script or /live.
func xtreamFromAddress(address string) (xtreamLogin, bool) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || !probe.XtreamMarks(u) {
		return xtreamLogin{}, false
	}
	l := xtreamLogin{user: u.Query().Get("username"), pass: u.Query().Get("password")}
	p := u.Path
	if i := strings.Index(p, "/live/"); i >= 0 && (l.user == "" || l.pass == "") {
		segs := strings.Split(strings.Trim(p[i:], "/"), "/")
		if len(segs) == 4 {
			l.user, l.pass = segs[1], segs[2]
		}
		p = p[:i]
	}
	if i := strings.LastIndex(p, "/"); i >= 0 && strings.HasSuffix(strings.ToLower(p), ".php") {
		p = p[:i]
	}
	if l.user == "" || l.pass == "" {
		return xtreamLogin{}, false
	}
	l.server = (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: strings.TrimRight(p, "/")}).String()
	return l, true
}

// xtreamInput validates the login of an input: the three fields, or the address with asXtream.
// stored, if not nil, fills a missing password (an update keeps the stored one) while the server
// keeps its origin: the stored password never goes to another host (security review K31).
func xtreamInput(in model.LiveSourceInput, stored *xtreamLogin) (xtreamLogin, *model.ValidationError) {
	var verr *model.ValidationError
	if in.Xtream == nil {
		address := ""
		if in.Address != nil {
			address = *in.Address
		}
		l, ok := xtreamFromAddress(address)
		if !ok {
			return xtreamLogin{}, verr.Add("address", model.LiveAddressInvalid)
		}
		return l, nil
	}
	l := xtreamLogin{server: strings.TrimSpace(in.Xtream.Server), user: in.Xtream.Username}
	if in.Xtream.Password != nil {
		l.pass = *in.Xtream.Password
	} else if stored != nil && sameOrigin(l.server, stored.server) {
		l.pass = stored.pass
	}
	if l.server == "" || utf8.RuneCountInString(l.server) > addressMaxLen {
		verr = verr.Add("xtream.server", model.LiveAddressInvalid)
	} else if _, err := xtream.New(l.server, "u", "p", nil, ""); err != nil {
		verr = verr.Add("xtream.server", model.LiveAddressInvalid)
	}
	for field, v := range map[string]string{"xtream.username": l.user, "xtream.password": l.pass} {
		switch {
		case v == "":
			verr = verr.Add(field, "required")
		case utf8.RuneCountInString(v) > xtreamFieldMaxLen || strings.ContainsAny(v, "/?#"):
			verr = verr.Add(field, "invalid_value")
		}
	}
	return l, verr
}

// sameOrigin reports whether two server addresses have the same scheme, host and port (the
// scheme's port when none is given).
func sameOrigin(a, b string) bool {
	ua, errA := url.Parse(strings.TrimSpace(a))
	ub, errB := url.Parse(strings.TrimSpace(b))
	if errA != nil || errB != nil || ua.Host == "" {
		return false
	}
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		if u.Scheme == "https" {
			return "443"
		}
		return "80"
	}
	return ua.Scheme == ub.Scheme && strings.EqualFold(ua.Hostname(), ub.Hostname()) && port(ua) == port(ub)
}

// xtreamAnswer is what one login and sync brought: the state of the login and the channels as
// list entries with their stable keys (the stream_id, 9.3).
type xtreamAnswer struct {
	account  xtream.Account
	httpOnly bool
	guideURL string // xmltv.php of the login, a secret like the password
	list     *m3u.List
	keys     []string
}

// xtreamCall logs in with l and, with channels, reads the categories and the live channels. The
// calls go through the source's guarded transport (grants set) and take a reception slot of the
// login (key) while they run.
func (s *Service) xtreamCall(ctx context.Context, l xtreamLogin, key loginKey, userAgent string, set *grants.Set, channels bool) (xtreamAnswer, error) {
	ctx, cancel := context.WithTimeout(ctx, xtreamTimeout)
	defer cancel()
	opts := []source.Option{source.WithUserAgent(userAgent), source.WithGrants(set, s.homePrefixes)}
	opts = append(opts, s.testDial()...)
	h, err := source.NewHTTP(l.server, opts...)
	if err != nil {
		return xtreamAnswer{}, (&model.ValidationError{}).Add("xtream.server", model.LiveAddressInvalid)
	}
	defer h.Close()
	c, err := xtream.New(l.server, l.user, l.pass, h.Client(), userAgent)
	if err != nil {
		return xtreamAnswer{}, (&model.ValidationError{}).Add("xtream.server", model.LiveAddressInvalid)
	}
	if err := s.slots.acquire(key, forProbe); err != nil {
		return xtreamAnswer{}, err
	}
	defer s.slots.release(key, true) // the calls of the player API are connections of the login
	a, err := c.Login(ctx, s.now())
	if err != nil {
		return xtreamAnswer{}, err
	}
	out := xtreamAnswer{account: a, httpOnly: c.HTTPOnly(), guideURL: c.GuideURL()}
	if !channels || a.Status == model.LiveXtreamExpired || a.Status == model.LiveXtreamLoginFailed {
		return out, nil
	}
	cats, err := c.Categories(ctx)
	if err != nil {
		return xtreamAnswer{}, err
	}
	groups := make(map[string]string, len(cats))
	for _, cat := range cats {
		groups[cat.ID] = cat.Name
	}
	chs, err := c.Channels(ctx)
	if err != nil {
		return xtreamAnswer{}, err
	}
	out.list = &m3u.List{Entries: make([]m3u.Entry, 0, len(chs))}
	seen := make(map[string]bool, len(chs))
	for _, ch := range chs {
		if seen[ch.StreamID] || ch.Name == "" {
			continue
		}
		seen[ch.StreamID] = true
		e := m3u.Entry{Name: ch.Name, TvgID: ch.EpgChannelID, Logo: ch.Logo, Group: groups[ch.CategoryID],
			URL: c.StreamURL(ch.StreamID, a)}
		if ch.Num > 0 && ch.Num <= m3u.MaxNumber {
			e.Number = int(ch.Num)
		}
		e.Name = truncateRunes(e.Name, nameMaxLen)
		e.Group = truncateRunes(e.Group, nameMaxLen)
		out.list.Entries = append(out.list.Entries, e)
		out.keys = append(out.keys, "stream:"+ch.StreamID)
	}
	return out, nil
}

// truncateRunes cuts v to at most n runes.
func truncateRunes(v string, n int) string {
	if utf8.RuneCountInString(v) <= n {
		return v
	}
	return string([]rune(v)[:n])
}

// xtreamError maps an error of the Xtream calls to the problem code of a probe; the text of the
// other side never reaches it (K31-S-01).
func xtreamError(err error) error {
	var pe *model.LiveProbeError
	var ve *model.ValidationError
	var ne net.Error
	var status *xtream.StatusError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &pe), errors.As(err, &ve), isSlotsBusy(err):
		return err
	case errors.Is(err, xtream.ErrLoginFailed):
		return &model.LiveProbeError{Code: model.LiveProbeLoginFailed}
	case errors.Is(err, xtream.ErrNoAnswer), errors.Is(err, xtream.ErrTooLarge):
		return &model.LiveProbeError{Code: model.LiveProbeNotTVData}
	case errors.Is(err, netguard.ErrRefused), errors.Is(err, grants.ErrGrantMissing), errors.Is(err, grants.ErrAddressChanged):
		return &model.LiveProbeError{Code: model.LiveProbeLocalNotAllowed}
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return &model.LiveProbeError{Code: model.LiveProbeTimeout}
	case errors.As(err, &status):
		return &model.LiveProbeError{Code: model.LiveProbeUnreachable}
	}
	return &model.LiveProbeError{Code: model.LiveProbeUnreachable}
}

// isSlotsBusy reports the refusal of a full login (409 live_slots_busy).
func isSlotsBusy(err error) bool {
	var busy *model.LiveSlotsBusyError
	return errors.As(err, &busy)
}

// accountError is the probe error of a login that answered but cannot be used, nil when usable.
func accountError(a xtream.Account) error {
	switch a.Status {
	case model.LiveXtreamExpired:
		return &model.LiveProbeError{Code: model.LiveProbeAccountExpired}
	case model.LiveXtreamLoginFailed:
		return &model.LiveProbeError{Code: model.LiveProbeLoginFailed}
	}
	return nil
}

// xtreamState returns the columns of the state of a login.
func xtreamState(a xtream.Account) (status sql.NullString, expires, maxConn, active sql.NullInt64) {
	status = sql.NullString{String: a.Status, Valid: a.Status != ""}
	if !a.ExpiresAt.IsZero() {
		expires = sql.NullInt64{Int64: a.ExpiresAt.UnixMilli(), Valid: true}
	}
	if a.MaxConnections != nil {
		maxConn = sql.NullInt64{Int64: int64(*a.MaxConnections), Valid: true}
	}
	if a.ActiveConnections != nil {
		active = sql.NullInt64{Int64: int64(*a.ActiveConnections), Valid: true}
	}
	return status, expires, maxConn, active
}

// probeXtream answers a probe of an address with the marks of an Xtream login (9.1 step 2): it asks
// player_api.php, and a login that answers is the kind xtream with server and user, never the
// password (B.18); a refused or ended login says so. Any other outcome goes on to the first bytes
// (done false): the address may still be a list or a stream.
func (s *Service) probeXtream(ctx context.Context, address string) (model.LiveProbe, bool, error) {
	l, ok := xtreamFromAddress(address)
	if !ok || s.xtreamOff {
		return model.LiveProbe{}, false, nil
	}
	ans, err := s.xtreamCall(ctx, l, loginOf(0, model.LiveSourceXtream, l.server, l.user), s.o.userAgent, noGrants.set, false)
	switch {
	case errors.Is(err, xtream.ErrLoginFailed), isSlotsBusy(err):
		return model.LiveProbe{}, true, xtreamError(err)
	case err != nil:
		return model.LiveProbe{}, false, nil
	}
	if err := accountError(ans.account); err != nil {
		return model.LiveProbe{}, true, err
	}
	return model.LiveProbe{Kind: model.LiveProbeXtream, XtreamServer: l.server, XtreamUsername: l.user}, true, nil
}

// createXtream stores an Xtream login with its channels (section 10, K31-F-05): it logs in, reads
// the categories and the live channels and syncs them by their stream_id. The password stays in the
// server (B.18).
func (s *Service) createXtream(ctx context.Context, in model.LiveSourceInput) (model.LiveSource, error) {
	if in.Xtream != nil && in.Address != nil {
		return model.LiveSource{}, (&model.ValidationError{}).Add("address", "required")
	}
	name := ""
	if in.Name != nil {
		name = *in.Name
	}
	name, _, verr := s.validate(ctx, name, "", true, false)
	l, lerr := xtreamInput(in, nil)
	if lerr != nil {
		verr = mergeValidation(verr, lerr)
	}
	f, ferr := s.sourceFields(ctx, in, nil, model.LiveSourceXtream)
	if ferr != nil {
		verr = mergeValidation(verr, ferr)
	}
	if in.TakeMissing && !in.Setup {
		verr = mergeValidation(verr, (&model.ValidationError{}).Add("take", "required"))
	}
	if verr != nil {
		return model.LiveSource{}, verr
	}
	ua := s.o.userAgent
	if f.UserAgent.Valid {
		ua = f.UserAgent.String
	}
	ans, err := s.xtreamCall(ctx, l, loginOf(0, model.LiveSourceXtream, l.server, l.user), ua, noGrants.set, true)
	if err != nil {
		return model.LiveSource{}, xtreamError(err)
	}
	if err := accountError(ans.account); err != nil {
		return model.LiveSource{}, err
	}
	if len(ans.list.Entries) == 0 {
		return model.LiveSource{}, &model.LiveProbeError{Code: model.LiveProbeNotTVData}
	}
	sealed := make([]string, 3)
	for i, v := range []string{l.server, l.user, l.pass} {
		if sealed[i], err = s.keys.Encrypt(v); err != nil {
			return model.LiveSource{}, fmt.Errorf("live: seal login: %w", err)
		}
	}
	status, expires, maxConn, active := xtreamState(ans.account)
	var id int64
	var res model.LiveSyncResult
	err = s.tx(ctx, func(q *liveq.Queries) error {
		var err error
		id, err = q.InsertLiveXtreamSource(ctx, liveq.InsertLiveXtreamSourceParams{Name: name,
			AddressEnc: sql.NullString{String: sealed[0], Valid: true}, Origin: originOf(l.server),
			XtreamUserEnc: nullString(sealed[1]), XtreamPassEnc: nullString(sealed[2]), Slots: f.Slots, SharesSlotsWith: f.SharesSlotsWith,
			LockMs: f.LockMs, OnlyHome: f.OnlyHome, UserAgent: f.UserAgent, GuideTimezone: f.GuideTimezone,
			XtreamStatus: status, XtreamExpiresAt: expires, XtreamMaxConn: maxConn, XtreamActiveCons: active,
			XtreamHttpOnly: boolInt(ans.httpOnly), Now: s.now().UnixMilli()})
		if err != nil {
			return fmt.Errorf("insert source: %w", err)
		}
		if res, err = s.syncLocked(ctx, q, id, createMode(in.Choose || in.Setup), ans.list, ans.keys, true); err != nil {
			return err
		}
		if err := s.ensureDerivedGuide(ctx, q, id, name, ans.guideURL); err != nil { // xmltv.php (13.1)
			return err
		}
		return s.startSetup(ctx, q, id, in.Setup)
	})
	if err != nil {
		return model.LiveSource{}, err
	}
	s.afterSync(ctx, res)
	if err := s.reloadAdopting(ctx, id); err != nil {
		return model.LiveSource{}, err
	}
	return s.getSource(ctx, id)
}

// storedXtream reads the login of an Xtream source.
func (s *Service) storedXtream(src liveq.LiveSource) (xtreamLogin, error) {
	var l xtreamLogin
	var err error
	if l.server, err = s.keys.Decrypt(src.AddressEnc.String); err != nil {
		return l, fmt.Errorf("live: open login: %w", err)
	}
	if l.user, err = s.keys.Decrypt(src.XtreamUserEnc.String); err != nil {
		return l, fmt.Errorf("live: open login: %w", err)
	}
	if l.pass, err = s.keys.Decrypt(src.XtreamPassEnc.String); err != nil {
		return l, fmt.Errorf("live: open login: %w", err)
	}
	return l, nil
}

// updateXtreamLogin logs in with new login fields of an Xtream source and stores them with its
// channels (their stream addresses carry the login).
func (s *Service) updateXtreamLogin(ctx context.Context, src liveq.LiveSource, in model.LiveSourceInput) error {
	stored, err := s.storedXtream(src)
	if err != nil {
		return err
	}
	l, verr := xtreamInput(model.LiveSourceInput{Xtream: in.Xtream}, &stored)
	if verr != nil {
		return verr
	}
	_, err = s.syncXtream(ctx, src, &l, true, syncByHand)
	return err
}

// syncXtream logs in and syncs the channels of an Xtream source (refreshLiveSource, a new login of
// updateLiveSource): the state of the login is stored also when the login fails, and a refused or
// expired login is never tried again by itself (10.2). l, if not nil, is a new login, stored only
// after it logged in.
func (s *Service) syncXtream(ctx context.Context, src liveq.LiveSource, l *xtreamLogin, force bool, mode syncMode) (model.LiveSyncResult, error) {
	login := l
	if login == nil {
		stored, err := s.storedXtream(src)
		if err != nil {
			return model.LiveSyncResult{}, err
		}
		login = &stored
	}
	ua := s.o.userAgent
	if src.UserAgent.Valid {
		ua = src.UserAgent.String
	}
	key := s.cat.Load().sourceLogin[src.ID]
	if key == "" || l != nil {
		key = loginOf(src.ID, model.LiveSourceXtream, login.server, login.user)
	}
	set := s.cat.Load().grantsOf(src.ID).set
	if l != nil {
		set = noGrants.set
	}
	ans, err := s.xtreamCall(ctx, *login, key, ua, set, true)
	q := liveq.New(s.db.Write)
	if errors.Is(err, xtream.ErrLoginFailed) && l == nil {
		s.setXtreamStatus(ctx, src.ID, model.LiveXtreamLoginFailed)
	}
	if err != nil {
		s.markSync(ctx, src.ID, model.LiveSyncFailed)
		return model.LiveSyncResult{}, xtreamError(err)
	}
	if l == nil {
		status, expires, maxConn, active := xtreamState(ans.account)
		if err := q.SetLiveXtreamState(ctx, liveq.SetLiveXtreamStateParams{XtreamStatus: status, XtreamExpiresAt: expires,
			XtreamMaxConn: maxConn, XtreamActiveCons: active, ID: src.ID}); err != nil {
			return model.LiveSyncResult{}, fmt.Errorf("live: store login state: %w", err)
		}
	}
	if err := accountError(ans.account); err != nil {
		s.markSync(ctx, src.ID, model.LiveSyncFailed)
		return model.LiveSyncResult{}, err
	}
	var res model.LiveSyncResult
	err = s.tx(ctx, func(q *liveq.Queries) error {
		if l != nil {
			sealed := make([]string, 3)
			for i, v := range []string{l.server, l.user, l.pass} {
				var err error
				if sealed[i], err = s.keys.Encrypt(v); err != nil {
					return fmt.Errorf("seal login: %w", err)
				}
			}
			now := s.now().UnixMilli()
			if _, err := q.SetLiveXtreamLogin(ctx, liveq.SetLiveXtreamLoginParams{AddressEnc: sql.NullString{String: sealed[0], Valid: true},
				Origin: originOf(l.server), XtreamUserEnc: nullString(sealed[1]), XtreamPassEnc: nullString(sealed[2]),
				XtreamHttpOnly: boolInt(ans.httpOnly), Now: now, ID: src.ID}); err != nil {
				return fmt.Errorf("store login: %w", err)
			}
			status, expires, maxConn, active := xtreamState(ans.account)
			if err := q.SetLiveXtreamState(ctx, liveq.SetLiveXtreamStateParams{XtreamStatus: status, XtreamExpiresAt: expires,
				XtreamMaxConn: maxConn, XtreamActiveCons: active, ID: src.ID}); err != nil {
				return fmt.Errorf("store login state: %w", err)
			}
		}
		var err error
		if res, err = s.syncLocked(ctx, q, src.ID, mode, ans.list, ans.keys, force); err != nil {
			return err
		}
		return s.ensureDerivedGuide(ctx, q, src.ID, src.Name, ans.guideURL)
	})
	if err != nil {
		return model.LiveSyncResult{}, err
	}
	s.afterSync(ctx, res)
	return res, s.reloadAdopting(ctx, src.ID)
}

// setXtreamStatus stores the status of a login.
func (s *Service) setXtreamStatus(ctx context.Context, sourceID int64, status string) {
	err := liveq.New(s.db.Write).SetLiveXtreamStatus(context.WithoutCancel(ctx), liveq.SetLiveXtreamStatusParams{
		XtreamStatus: sql.NullString{String: status, Valid: true}, ID: sourceID})
	if err != nil {
		s.log.WarnContext(ctx, "live login state not stored", "source_id", sourceID, "err", err)
	}
}

// xtreamAfterFault asks player_api.php once after a stream of an Xtream login was refused (10.1
// «nach einem Fehler»): the state tells whether the login failed or expired. A login known to have
// failed or expired is not asked again (10.2: no automatic retry). The caller holds s.mu and has
// checked s.stopped, so the job never starts after Stop's bg.Wait.
func (s *Service) xtreamAfterFault(sourceID int64) {
	s.bg.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), xtreamTimeout)
		defer cancel()
		src, err := liveq.New(s.db.Read).GetLiveSource(ctx, sourceID)
		if err != nil || src.Kind != model.LiveSourceXtream {
			return
		}
		if src.XtreamStatus.String == model.LiveXtreamLoginFailed || src.XtreamStatus.String == model.LiveXtreamExpired {
			return
		}
		l, err := s.storedXtream(src)
		if err != nil {
			return
		}
		ua := s.o.userAgent
		if src.UserAgent.Valid {
			ua = src.UserAgent.String
		}
		ans, err := s.xtreamCall(ctx, l, s.cat.Load().sourceLogin[sourceID], ua, s.cat.Load().grantsOf(sourceID).set, false)
		switch {
		case errors.Is(err, xtream.ErrLoginFailed):
			s.setXtreamStatus(ctx, sourceID, model.LiveXtreamLoginFailed)
		case err != nil:
			s.log.InfoContext(ctx, "live login check failed", "source_id", sourceID, "problem", errorCode(xtreamError(err)))
		default:
			status, expires, maxConn, active := xtreamState(ans.account)
			if err := liveq.New(s.db.Write).SetLiveXtreamState(ctx, liveq.SetLiveXtreamStateParams{XtreamStatus: status,
				XtreamExpiresAt: expires, XtreamMaxConn: maxConn, XtreamActiveCons: active, ID: sourceID}); err != nil {
				s.log.WarnContext(ctx, "live login state not stored", "source_id", sourceID, "err", err)
			}
		}
	})
}

// errorCode is the code of a probe error, "" for others.
func errorCode(err error) string {
	var pe *model.LiveProbeError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

// xtreamStateOut is the administration's view of the state of a login; the password never appears.
func (s *Service) xtreamStateOut(r liveq.ListLiveSourcesAdminRow) *model.LiveXtreamState {
	out := &model.LiveXtreamState{Status: model.LiveXtreamUnknown, HTTPOnly: r.XtreamHttpOnly == 1}
	if r.XtreamStatus.Valid {
		out.Status = r.XtreamStatus.String
	}
	if r.XtreamUserEnc.Valid {
		if user, err := s.keys.Decrypt(r.XtreamUserEnc.String); err == nil {
			out.Username = user
		}
	}
	if r.XtreamExpiresAt.Valid {
		out.ExpiresAt = time.UnixMilli(r.XtreamExpiresAt.Int64).UTC()
	}
	if r.XtreamMaxConn.Valid {
		n := int(r.XtreamMaxConn.Int64)
		out.MaxConnections = &n
	}
	if r.XtreamActiveCons.Valid {
		n := int(r.XtreamActiveCons.Int64)
		out.ActiveConnections = &n
	}
	if r.XtreamServerEnc.Valid {
		if server, err := s.keys.Decrypt(r.XtreamServerEnc.String); err == nil {
			out.Server = plainServer(server)
		}
	}
	return out
}

// plainServer is the server of a login without user info, query and fragment ("" when unreadable).
func plainServer(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}).String()
}
