package catalog

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
)

// openFetcher dials loopback (the test servers); production refuses it.
func openFetcher() *HTTPFetcher {
	return NewHTTPFetcher(FetcherOptions{Control: func(string, string, syscall.RawConn) error { return nil }})
}

type fakePanel struct {
	login, categories, streams string
	vod                        atomic.Int32
}

func (p *fakePanel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Query().Get("action") {
	case "":
		_, _ = w.Write([]byte(p.login))
	case "get_live_categories":
		_, _ = w.Write([]byte(p.categories))
	case "get_live_streams":
		_, _ = w.Write([]byte(p.streams))
	default:
		p.vod.Add(1)
		_, _ = w.Write([]byte("[]"))
	}
}

func xtreamCode(err error) string {
	var fe *FetchError
	var pe *ParseError
	switch {
	case errors.As(err, &fe):
		return fe.Code
	case errors.As(err, &pe):
		return pe.Code
	}
	return ""
}

// TestXtreamLive: numbers as strings, VOD entries in the live answer, the host of server_info and
// the error answers of panels (AK-L-037, AK-L-177 without the simulator; the simulator test is in
// import_livetest_test.go).
func TestXtreamLive(t *testing.T) {
	p := &fakePanel{
		login:      `{"user_info":{"auth":"1","username":"FAKE-u"},"server_info":{"url":"panel.example.invalid","port":"80"}}`,
		categories: `[{"category_id":"1","category_name":"Nachrichten"},{"category_id":"2","category_name":"Sport","parent_id":0}]`,
		streams: `[{"num":"1","name":"Testsender Eins","stream_type":"live","stream_id":"11","stream_icon":"http://logo.example.invalid/1.png","epg_channel_id":"eins.invalid","category_id":"1"},
			{"num":2,"name":"Testsender Zwei","stream_type":"live","stream_id":12,"category_id":"2","extra":{"deep":[1,2,{"x":3}]}},
			{"num":3,"name":"Ein Film","stream_type":"movie","stream_id":13},
			{"num":4,"name":"Ohne Kennung","stream_type":"live"}]`,
	}
	srv := httptest.NewServer(p)
	defer srv.Close()
	a, err := newXtreamAccount(srv.URL+"/player_api.php", "FAKE-u", "FAKE-p")
	if err != nil {
		t.Fatal(err)
	}
	res, err := fetchXtream(context.Background(), openFetcher(), a, Scope{}, nil, Credentials{})
	if err != nil {
		t.Fatal(err)
	}
	if !res.hostMismatch || res.categories != 2 {
		t.Errorf("mismatch %v categories %d", res.hostMismatch, res.categories)
	}
	l := res.list
	if len(l.Entries) != 2 || l.VODSkipped != 1 || len(l.Faulty) != 1 {
		t.Fatalf("entries %d vod %d faulty %+v", len(l.Entries), l.VODSkipped, l.Faulty)
	}
	if e := l.Entries[0]; e.XtreamID != 11 || e.Number != 1 || e.Group != "Nachrichten" || e.TvgID != "eins.invalid" || e.URL != "" {
		t.Errorf("first %+v", e)
	}
	if e := l.Entries[1]; e.XtreamID != 12 || e.Number != 2 || e.Group != "Sport" {
		t.Errorf("second %+v", e)
	}
	if p.vod.Load() != 0 {
		t.Errorf("%d requests to VOD or series endpoints", p.vod.Load())
	}
	if got := a.streamURL(11); !strings.HasSuffix(got, "/live/FAKE-u/FAKE-p/11.ts") || !strings.HasPrefix(got, srv.URL) {
		t.Errorf("stream address does not use the entered host: %s", got)
	}

	for name, c := range map[string]struct{ login, want string }{
		"auth 0":       {`{"user_info":{"auth":0}}`, codeAuthRejected},
		"html":         {`<html><body>Error</body></html>`, codeInvalidResponse},
		"deep":         {strings.Repeat("[", 1000) + strings.Repeat("]", 1000), codeTooDeep},
		"no user_info": {`{"x":1}`, codeInvalidResponse},
	} {
		p.login = c.login
		if _, err := fetchXtream(context.Background(), openFetcher(), a, Scope{}, nil, Credentials{}); xtreamCode(err) != c.want {
			t.Errorf("%s: %v, want %s", name, err, c.want)
		}
	}
	p.login = `{"user_info":{"auth":1}}`
	p.streams = `[` + strings.Repeat(`[`, 1000) + strings.Repeat(`]`, 1000) + `]`
	if _, err := fetchXtream(context.Background(), openFetcher(), a, Scope{}, nil, Credentials{}); xtreamCode(err) != codeTooDeep {
		t.Errorf("deep streams: %v", err)
	}
	p.streams = `{"user_info":{"auth":0}}`
	if _, err := fetchXtream(context.Background(), openFetcher(), a, Scope{}, nil, Credentials{}); xtreamCode(err) != codeInvalidResponse {
		t.Errorf("object instead of array: %v", err)
	}
}

// FuzzReadObjects: the token reader of Xtream answers never panics (seeds in every run).
func FuzzReadObjects(f *testing.F) {
	for _, s := range []string{`[{"a":1,"b":"x"}]`, `[[[[`, `{"a":[}`, `[{"a":{"b":[1,{"c":2}]}}, 3, "x"]`, `[{"a":1}`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		_ = readObjects(strings.NewReader(string(b)), 1000, func(map[string]string) {})
	})
}
