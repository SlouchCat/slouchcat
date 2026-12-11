// Package xtream speaks the Xtream Codes API of an IPTV provider (concept 31 section 10). There is
// no official specification, so every answer is read tolerantly (section 10.2): one reading type
// for numbers, texts and null, lists also as objects with numbered keys, answers also in Base64.
// The package calls only three things (section 10.1): player_api.php without an action (login and
// state), get_live_categories and get_live_streams. It never calls anything of VOD, series,
// catch-up or timeshift, get_short_epg or get_simple_data_table, and it never reads direct_source
// or any other foreign address of an answer: the stream address is built from the server address
// the administrator typed (StreamURL). xmltv.php is only named (GuideURL); package epg reads it.
//
// Every request goes through the HTTP client the caller hands in (the guarded transport of the
// source, K31-S-02). Credentials never appear in an error (K31-S-01): errors are classes, never
// the provider's text or the address. The package keeps no state, has no database and does not
// log.
package xtream

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// Limits of the client (K31-S-06, K31-S-05).
const (
	// MaxAnswer is the largest answer the client reads (64 MB).
	MaxAnswer = 64 << 20
	// maxName is the longest name of a channel or group, in characters.
	maxName = 256
	// maxID is the longest programme id (epg_channel_id), in characters.
	maxID = 256
	// maxLogoURL is the longest logo address kept.
	maxLogoURL = 2048
)

// Errors of the client. None of them carries text of the provider or an address.
var (
	// ErrAddress: the server address is no http(s) address with a host, or carries credentials
	// or a query of its own.
	ErrAddress = errors.New("xtream: server address unusable")
	// ErrNoAnswer: HTTP 200, but no Xtream answer (an HTML page, an error text, an empty body,
	// user_info null); the old state stays.
	ErrNoAnswer = errors.New("xtream: no xtream answer")
	// ErrTooLarge: the answer is larger than MaxAnswer.
	ErrTooLarge = errors.New("xtream: answer too large")
	// ErrLoginFailed: the provider refused the login (HTTP 401 or 403, or auth 0). Final: the
	// caller does not try again on its own (section 10.2, danger of a ban).
	ErrLoginFailed = errors.New("xtream: login refused")
)

// StatusError is an HTTP status other than 2xx, 401 and 403.
type StatusError struct{ Code int }

func (e *StatusError) Error() string { return "xtream: provider answered HTTP " + strconv.Itoa(e.Code) }

// Client is the login of one Xtream source.
type Client struct {
	base      *url.URL // scheme, host and path prefix of the typed server address
	user      string
	pass      string
	http      *http.Client
	userAgent string
}

// New returns the client of the server address server (as typed, e.g. http://tv.example:8080)
// with the login user and pass. A trailing player_api.php, get.php or xmltv.php and trailing
// slashes are dropped; an address with user info or a query is refused (the credentials come
// only from user and pass). hc is the guarded client of the source; userAgent is sent with every
// request when not empty.
func New(server, user, pass string, hc *http.Client, userAgent string) (*Client, error) {
	u, err := url.Parse(strings.TrimSpace(server))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" || user == "" || pass == "" {
		return nil, ErrAddress
	}
	p := strings.TrimRight(u.Path, "/")
	for _, f := range []string{"/player_api.php", "/get.php", "/xmltv.php"} {
		p = strings.TrimSuffix(p, f)
	}
	return &Client{
		base:      &url.URL{Scheme: u.Scheme, Host: u.Host, Path: strings.TrimRight(p, "/")},
		user:      user,
		pass:      pass,
		http:      hc,
		userAgent: userAgent,
	}, nil
}

// HTTPOnly says the provider is spoken to over plain HTTP: the credentials go to it unencrypted
// (section 10.2).
func (c *Client) HTTPOnly() bool { return c.base.Scheme == "http" }

// apiURL is player_api.php with the login and, if not empty, the action.
func (c *Client) apiURL(action string) string {
	q := url.Values{"username": {c.user}, "password": {c.pass}}
	if action != "" {
		q.Set("action", action)
	}
	u := *c.base
	u.Path += "/player_api.php"
	u.RawQuery = q.Encode()
	return u.String()
}

// GuideURL is the address of xmltv.php of the login (section 13.1). It carries the credentials:
// a secret like the source address.
func (c *Client) GuideURL() string {
	u := *c.base
	u.Path += "/xmltv.php"
	u.RawQuery = url.Values{"username": {c.user}, "password": {c.pass}}.Encode()
	return u.String()
}

// StreamURL is the address of a live stream, built from the typed server address and never from
// server_info or an answer (section 10.1): /live/<user>/<pass>/<id>.ts, or .m3u8 when the login
// allows HLS but not ts. It carries the credentials.
func (c *Client) StreamURL(streamID string, a Account) string {
	ext := ".ts"
	if !a.allows("ts") && a.allows("m3u8") {
		ext = ".m3u8"
	}
	u := *c.base
	u.Path += "/live/" + c.user + "/" + c.pass + "/" + streamID + ext
	return u.String()
}

// Account is the state of the login from player_api.php without an action.
type Account struct {
	Status            string    // model.LiveXtream*
	ExpiresAt         time.Time // zero = no end named
	MaxConnections    *int
	ActiveConnections *int
	// Formats are the allowed output formats (allowed_output_formats: «ts», «m3u8», «rtmp»), in
	// lower case; empty = unknown, then ts is assumed.
	Formats []string
}

func (a Account) allows(f string) bool {
	if len(a.Formats) == 0 {
		return f == "ts"
	}
	for _, x := range a.Formats {
		if x == f {
			return true
		}
	}
	return false
}

// loginAnswer is the part of the answer of player_api.php without an action the client reads.
type loginAnswer struct {
	UserInfo *struct {
		Auth           Value           `json:"auth"`
		Status         Value           `json:"status"`
		ExpDate        Value           `json:"exp_date"`
		MaxConnections Value           `json:"max_connections"`
		ActiveCons     Value           `json:"active_cons"`
		RawFormats     json.RawMessage `json:"allowed_output_formats"`
	} `json:"user_info"`
}

// Login calls player_api.php without an action and returns the state of the login. now decides
// whether an end date already passed. A refused login is ErrLoginFailed; an answer that is no
// Xtream answer ErrNoAnswer.
func (c *Client) Login(ctx context.Context, now time.Time) (Account, error) {
	var ans loginAnswer
	if err := c.get(ctx, "", &ans); err != nil {
		return Account{}, err
	}
	ui := ans.UserInfo
	if ui == nil {
		return Account{}, ErrNoAnswer
	}
	if n, ok := ui.Auth.Int(); ok && n == 0 {
		return Account{}, ErrLoginFailed
	}
	a := Account{Status: model.LiveXtreamUnknown}
	switch strings.ToLower(ui.Status.String()) {
	case "active":
		a.Status = model.LiveXtreamActive
	case "expired":
		a.Status = model.LiveXtreamExpired
	case "banned", "disabled":
		a.Status = model.LiveXtreamLoginFailed
	}
	if s, ok := ui.ExpDate.Int(); ok && s > 0 {
		a.ExpiresAt = time.Unix(s, 0).UTC()
		if !a.ExpiresAt.After(now) {
			a.Status = model.LiveXtreamExpired
		}
	}
	a.MaxConnections = count(ui.MaxConnections)
	a.ActiveConnections = count(ui.ActiveCons)
	a.Formats = formats(ui.RawFormats)
	return a, nil
}

// count reads a non-negative count, nil when unknown.
func count(v Value) *int {
	n, ok := v.Int()
	if !ok || n < 0 || n > 1<<20 {
		return nil
	}
	i := int(n)
	return &i
}

// formats reads allowed_output_formats: a list (also as an object) or one comma separated text.
func formats(raw json.RawMessage) []string {
	raw = bytes.TrimSpace(raw)
	var out []string
	add := func(s string) {
		s = strings.ToLower(strings.TrimSpace(s))
		if s != "" && len(s) <= 16 {
			out = append(out, s)
		}
	}
	if len(raw) > 0 && raw[0] == '"' {
		var v Value
		_ = v.UnmarshalJSON(raw)
		for _, f := range strings.Split(v.String(), ",") {
			add(f)
		}
		return out
	}
	// List skips elements that are no objects, so read the elements of a list of texts directly.
	var arr []Value
	if err := json.Unmarshal(raw, &arr); err == nil {
		for _, v := range arr {
			add(v.String())
		}
		return out
	}
	var m map[string]Value
	if err := json.Unmarshal(raw, &m); err == nil {
		for _, v := range m {
			add(v.String())
		}
	}
	return out
}

// Category is a group of live channels.
type Category struct {
	ID   string
	Name string
}

// Categories calls get_live_categories. Entries without an id are skipped.
func (c *Client) Categories(ctx context.Context) ([]Category, error) {
	var ans List[struct {
		ID   Value `json:"category_id"`
		Name Value `json:"category_name"`
	}]
	if err := c.getList(ctx, "get_live_categories", &ans); err != nil {
		return nil, err
	}
	out := make([]Category, 0, len(ans))
	for _, e := range ans {
		id := clean(e.ID.String(), maxID)
		if id == "" {
			continue
		}
		out = append(out, Category{ID: id, Name: clean(e.Name.String(), maxName)})
	}
	return out, nil
}

// Channel is a live channel of the login. StreamID is digits only (it goes into the stream path).
type Channel struct {
	StreamID     string
	Num          int64 // 0 = unknown
	Name         string
	Logo         string // an http(s) address or ""; the server fetches it itself (section 10.3)
	EpgChannelID string
	CategoryID   string
}

// streamTypes are the stream_type values of live channels; others (movie, series) are skipped.
var streamTypes = map[string]bool{"": true, "live": true, "created_live": true}

// Channels calls get_live_streams. Entries without a numeric stream_id or of another type are
// skipped; direct_source and other addresses of the answer are not read.
func (c *Client) Channels(ctx context.Context) ([]Channel, error) {
	var ans List[struct {
		Num          Value `json:"num"`
		Name         Value `json:"name"`
		Type         Value `json:"stream_type"`
		StreamID     Value `json:"stream_id"`
		Icon         Value `json:"stream_icon"`
		EpgChannelID Value `json:"epg_channel_id"`
		CategoryID   Value `json:"category_id"`
	}]
	if err := c.getList(ctx, "get_live_streams", &ans); err != nil {
		return nil, err
	}
	out := make([]Channel, 0, len(ans))
	for _, e := range ans {
		if !streamTypes[strings.ToLower(e.Type.String())] {
			continue
		}
		id, ok := e.StreamID.Int()
		if !ok || id <= 0 {
			continue
		}
		ch := Channel{
			StreamID:     strconv.FormatInt(id, 10),
			Name:         clean(e.Name.String(), maxName),
			Logo:         logoURL(e.Icon.String()),
			EpgChannelID: clean(e.EpgChannelID.String(), maxID),
			CategoryID:   clean(e.CategoryID.String(), maxID),
		}
		if n, ok := e.Num.Int(); ok && n > 0 {
			ch.Num = n
		}
		out = append(out, ch)
	}
	return out, nil
}

// logoURL keeps an http(s) address with a host and without user info, else "".
func logoURL(s string) string {
	if len(s) > maxLogoURL {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return ""
	}
	return u.String()
}

// clean makes a text of the provider plain text (K31-S-05): control and format characters (among
// them the direction marks) go, white space runs become one space, at most max characters.
func clean(s string, max int) string {
	var b strings.Builder
	space := false
	n := 0
	for _, r := range s {
		switch {
		case r == utf8.RuneError, unicode.Is(unicode.Cf, r), unicode.Is(unicode.Co, r):
			continue
		case unicode.IsSpace(r) || unicode.IsControl(r):
			space = b.Len() > 0
			continue
		}
		if n >= max {
			break
		}
		if space {
			b.WriteByte(' ')
			n++
			space = false
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

// errRedirectTarget replaces the error text of a Location header the client could not use (it
// quotes the raw value, which can carry credentials).
var errRedirectTarget = errors.New("redirect target unusable")

// get calls player_api.php with the action and decodes the answer into v.
func (c *Client) get(ctx context.Context, action string, v any) error {
	body, err := c.fetch(ctx, action)
	if err != nil {
		return err
	}
	return decode(body, v)
}

// getList is get for an answer that is a list. Some providers answer a list action with the
// object of a refused login ({"user_info":{"auth":0}}) or another object with user_info: that is
// ErrLoginFailed or ErrNoAnswer, never an empty list.
func (c *Client) getList(ctx context.Context, action string, v any) error {
	body, err := c.fetch(ctx, action)
	if err != nil {
		return err
	}
	var probe struct {
		UserInfo json.RawMessage `json:"user_info"`
	}
	if decode(body, &probe) == nil && probe.UserInfo != nil {
		var ui struct {
			Auth Value `json:"auth"`
		}
		if json.Unmarshal(probe.UserInfo, &ui) == nil {
			if n, ok := ui.Auth.Int(); ok && n == 0 {
				return ErrLoginFailed
			}
		}
		return ErrNoAnswer
	}
	return decode(body, v)
}

// fetch calls player_api.php with the action and returns the body of a 2xx answer.
func (c *Client) fetch(ctx context.Context, action string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.apiURL(action), nil)
	if err != nil {
		return nil, ErrAddress
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) && ue.Err != nil && strings.Contains(ue.Err.Error(), "Location header") {
			ue.Err = errRedirectTarget
		}
		return nil, netguard.Clean(err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, ErrLoginFailed
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return nil, &StatusError{Code: resp.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxAnswer+1))
	if err != nil {
		return nil, fmt.Errorf("xtream: read answer: %w", netguard.Clean(err))
	}
	if len(body) > MaxAnswer {
		return nil, ErrTooLarge
	}
	return body, nil
}

// decode reads a JSON answer, also when the provider sent it in Base64; anything else is
// ErrNoAnswer.
func decode(body []byte, v any) error {
	body = bytes.TrimSpace(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf")))
	if len(body) == 0 {
		return ErrNoAnswer
	}
	if body[0] != '{' && body[0] != '[' {
		dec, err := base64.StdEncoding.DecodeString(string(body))
		if err != nil {
			return ErrNoAnswer
		}
		body = bytes.TrimSpace(dec)
		if len(body) == 0 || (body[0] != '{' && body[0] != '[') {
			return ErrNoAnswer
		}
	}
	if err := json.Unmarshal(body, v); err != nil {
		return ErrNoAnswer
	}
	return nil
}
