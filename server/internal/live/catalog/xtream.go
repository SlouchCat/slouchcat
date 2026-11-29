package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"path"
	"strconv"
	"strings"
)

// Xtream live (LTV-003.11, 12 7.3): login, live categories and live streams through
// player_api.php, read as a token stream with a depth limit. Films and series are never asked for
// (rule 11, AK-L-177); the address of a stream is built in memory from the host the administrator
// entered and the stream id; the host the panel names in server_info is never used (SM-20).

const (
	maxXtreamBytes      = 200 << 20
	maxXtreamLoginBytes = 1 << 20
	maxXtreamDepth      = 32
	maxXtreamField      = 4 << 10
	maxXtreamStreams    = 200_000
	maxXtreamCategories = 5_000
	faultStreamID       = "stream_id_missing"
)

// xtreamAccount is the panel of a source: base address (scheme, host, port, optional path
// prefix), user and password.
type xtreamAccount struct {
	base       *url.URL
	user, pass string
}

// newXtreamAccount reads the server address the administrator entered; a pasted
// player_api.php or get.php is reduced to its folder.
func newXtreamAccount(server, user, pass string) (xtreamAccount, error) {
	u, err := url.Parse(server)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return xtreamAccount{}, &FetchError{Code: codeUnsupportedScheme}
	}
	b := &url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}
	switch path.Base(b.Path) {
	case "player_api.php", "get.php":
		b.Path = path.Dir(b.Path)
	}
	b.Path = strings.TrimSuffix(b.Path, "/")
	if b.Path == "." {
		b.Path = ""
	}
	return xtreamAccount{base: b, user: user, pass: pass}, nil
}

func (a xtreamAccount) apiURL(action string) string {
	u := *a.base
	u.Path += "/player_api.php"
	q := url.Values{"username": {a.user}, "password": {a.pass}}
	if action != "" {
		q.Set("action", action)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// streamURL is the address of a live stream as HTTP-TS (04 10.5); built in memory only.
func (a xtreamAccount) streamURL(id int64) string {
	u := *a.base
	u.Path += "/live/" + url.PathEscape(a.user) + "/" + url.PathEscape(a.pass) + "/" + strconv.FormatInt(id, 10) + ".ts"
	return u.String()
}

// fingerprintURL is the address whose fingerprint identifies stream id across lists of the same
// panel: host and /live/<id>, without credentials.
func (a xtreamAccount) fingerprintURL(id int64) *url.URL {
	return &url.URL{Scheme: a.base.Scheme, Host: a.base.Host, Path: a.base.Path + "/live/x/x/" + strconv.FormatInt(id, 10)}
}

// xtreamResult is a read panel: its live entries and whether server_info names another host.
type xtreamResult struct {
	list         *List
	categories   int
	hostMismatch bool
}

// fetchXtream logs in, reads the live categories and the live streams.
// Own headers and User-Agent of the source go to its fixed origins only (Request.Origins); every
// request uses the transport of the source and rule revision (scope, SM-02).
func fetchXtream(ctx context.Context, f Fetcher, a xtreamAccount, scope Scope, origins []string, cred Credentials) (*xtreamResult, error) {
	get := func(u string, limit int64) (io.ReadCloser, error) {
		return xtreamGet(ctx, f, u, limit, scope, origins, cred)
	}
	login, err := get(a.apiURL(""), maxXtreamLoginBytes)
	if err != nil {
		return nil, err
	}
	var info any
	err = func() error {
		defer func() { _ = login.Close() }()
		dec := json.NewDecoder(login)
		dec.UseNumber()
		v, err := decodeBounded(dec, 1)
		info = v
		return err
	}()
	if err != nil {
		return nil, err
	}
	obj, _ := info.(map[string]any)
	ui, _ := obj["user_info"].(map[string]any)
	if ui == nil {
		return nil, &FetchError{Code: codeInvalidResponse}
	}
	if auth := scalarString(ui["auth"]); auth != "1" {
		return nil, &FetchError{Code: codeAuthRejected}
	}
	res := &xtreamResult{list: &List{Charset: "utf-8"}}
	if si, ok := obj["server_info"].(map[string]any); ok {
		res.hostMismatch = xtreamHostMismatch(a.base, scalarString(si["url"]), scalarString(si["port"]))
	}

	cats := map[string]string{}
	body, err := get(a.apiURL("get_live_categories"), maxXtreamBytes)
	if err != nil {
		return nil, err
	}
	err = readObjects(body, maxXtreamCategories, func(o map[string]string) {
		if id := o["category_id"]; id != "" {
			cats[id] = truncateRunes(cleanText(o["category_name"]), maxSourceName)
		}
	})
	_ = body.Close()
	if err != nil {
		return nil, err
	}
	res.categories = len(cats)

	body, err = get(a.apiURL("get_live_streams"), maxXtreamBytes)
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	pos := 0
	err = readObjects(body, maxXtreamStreams, func(o map[string]string) {
		pos++
		name := truncateRunes(cleanText(o["name"]), maxSourceName)
		switch o["stream_type"] {
		case "", "live", "created_live":
		default:
			res.list.VODSkipped++
			return
		}
		id, err := strconv.ParseInt(o["stream_id"], 10, 64)
		if err != nil || id <= 0 {
			res.list.Faulty = append(res.list.Faulty, Faulty{Line: pos, Name: name, Reason: faultStreamID})
			return
		}
		if name == "" {
			res.list.Faulty = append(res.list.Faulty, Faulty{Line: pos, Reason: faultNameMissing})
			return
		}
		e := Entry{Line: pos, Name: name, XtreamID: id, Group: cats[o["category_id"]], Logo: o["stream_icon"]}
		if tvg := cleanText(o["epg_channel_id"]); len([]rune(tvg)) <= maxTvgID {
			e.TvgID = tvg
		}
		if n, err := strconv.Atoi(o["num"]); err == nil && n >= 1 && n <= maxChannelNumber {
			e.Number = n
		}
		res.list.Entries = append(res.list.Entries, e)
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

func xtreamGet(ctx context.Context, f Fetcher, u string, limit int64, scope Scope, origins []string, cred Credentials) (io.ReadCloser, error) {
	resp, err := f.Get(ctx, Request{URL: u, Scope: scope, Accept: acceptJSON, MaxBytes: limit, Origins: origins, Credentials: cred})
	if err != nil {
		return nil, err
	}
	if resp.NotModified || resp.Body == nil {
		return nil, &FetchError{Code: codeInvalidResponse}
	}
	return resp.Body, nil
}

// xtreamHostMismatch compares the host of server_info with the entered one (04 10.5: shown as a
// note, never used).
func xtreamHostMismatch(base *url.URL, host, port string) bool {
	if host == "" {
		return false
	}
	if !strings.EqualFold(strings.TrimSuffix(host, "."), base.Hostname()) {
		return true
	}
	return port != "" && base.Port() != "" && port != base.Port()
}

func scalarString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case bool:
		if t {
			return "1"
		}
		return "0"
	}
	return ""
}

// readObjects reads a JSON array of objects and hands each object's scalar fields (strings over
// 4 KiB dropped, numbers as text) to fn; nested values are skipped within the depth limit. An
// object instead of the array (a panel's error answer) is invalid_response.
func readObjects(r io.Reader, maxItems int, fn func(map[string]string)) error {
	dec := json.NewDecoder(r)
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return jsonErr(err)
	}
	if d, ok := tok.(json.Delim); !ok || d != '[' {
		return &FetchError{Code: codeInvalidResponse}
	}
	n := 0
	for dec.More() {
		n++
		if n > maxItems {
			return &ParseError{Code: codeTooManyEntries}
		}
		tok, err := dec.Token()
		if err != nil {
			return jsonErr(err)
		}
		if d, ok := tok.(json.Delim); !ok || d != '{' {
			if err := skipValue(dec, tok, 2); err != nil {
				return err
			}
			continue
		}
		obj := map[string]string{}
		for dec.More() {
			kt, err := dec.Token()
			if err != nil {
				return jsonErr(err)
			}
			key, _ := kt.(string)
			vt, err := dec.Token()
			if err != nil {
				return jsonErr(err)
			}
			if d, ok := vt.(json.Delim); ok {
				if err := skipValue(dec, d, 3); err != nil {
					return err
				}
				continue
			}
			if s := scalarString(vt); len(s) <= maxXtreamField {
				obj[key] = s
			}
		}
		if _, err := dec.Token(); err != nil { // '}'
			return jsonErr(err)
		}
		fn(obj)
	}
	if _, err := dec.Token(); err != nil { // ']'
		return jsonErr(err)
	}
	return nil
}

// skipValue skips the value that started with tok at depth.
func skipValue(dec *json.Decoder, tok json.Token, depth int) error {
	d, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	if d != '{' && d != '[' {
		return &FetchError{Code: codeInvalidResponse}
	}
	open := 1
	for open > 0 {
		if depth+open > maxXtreamDepth {
			return &ParseError{Code: codeTooDeep}
		}
		t, err := dec.Token()
		if err != nil {
			return jsonErr(err)
		}
		if d, ok := t.(json.Delim); ok {
			switch d {
			case '{', '[':
				open++
			default:
				open--
			}
		}
	}
	return nil
}

// decodeBounded decodes one value (objects as maps) within the depth limit.
func decodeBounded(dec *json.Decoder, depth int) (any, error) {
	if depth > maxXtreamDepth {
		return nil, &ParseError{Code: codeTooDeep}
	}
	tok, err := dec.Token()
	if err != nil {
		return nil, jsonErr(err)
	}
	d, ok := tok.(json.Delim)
	if !ok {
		if s, isString := tok.(string); isString && len(s) > maxXtreamField {
			return "", nil
		}
		return tok, nil
	}
	switch d {
	case '{':
		m := map[string]any{}
		for dec.More() {
			kt, err := dec.Token()
			if err != nil {
				return nil, jsonErr(err)
			}
			v, err := decodeBounded(dec, depth+1)
			if err != nil {
				return nil, err
			}
			if k, ok := kt.(string); ok {
				if _, dup := m[k]; !dup {
					m[k] = v
				}
			}
		}
		_, err = dec.Token()
		return m, jsonErr(err)
	case '[':
		var out []any
		for dec.More() {
			v, err := decodeBounded(dec, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		_, err = dec.Token()
		return out, jsonErr(err)
	}
	return nil, &FetchError{Code: codeInvalidResponse}
}

func jsonErr(err error) error {
	if err == nil {
		return nil
	}
	var fe *FetchError
	if errors.As(err, &fe) {
		return fe
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return &FetchError{Code: codeInvalidResponse}
	}
	var se *json.SyntaxError
	if errors.As(err, &se) {
		return &FetchError{Code: codeInvalidResponse}
	}
	return &FetchError{Code: fetchCode(err)}
}
