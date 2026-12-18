package xtream_test

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/xtream"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

const (
	user = "user-FAKE"
	pass = "pw-FAKE"
)

var now = time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

// fake is a synthetic provider: it answers per action and records every call.
type fake struct {
	mu      sync.Mutex
	calls   []string // path?action
	answers map[string]func(w http.ResponseWriter)
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	action := q.Get("action")
	f.mu.Lock()
	f.calls = append(f.calls, r.URL.Path+"?"+action)
	h := f.answers[action]
	f.mu.Unlock()
	if q.Get("username") != user || q.Get("password") != pass || h == nil {
		http.NotFound(w, r)
		return
	}
	h(w)
}

func text(body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) { _, _ = io.WriteString(w, body) }
}

func status(code int) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) { w.WriteHeader(code) }
}

func start(t *testing.T, answers map[string]func(http.ResponseWriter), path string) (*xtream.Client, *fake) {
	t.Helper()
	f := &fake{answers: answers}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c, err := xtream.New(srv.URL+path, user, pass, srv.Client(), "Slouchcat/test")
	if err != nil {
		t.Fatal(err)
	}
	return c, f
}

// noSecret fails when an error text carries the credentials.
func noSecret(t *testing.T, err error) {
	t.Helper()
	if err != nil && (strings.Contains(err.Error(), pass) || strings.Contains(err.Error(), user)) {
		t.Fatalf("error carries the credentials: %v", err)
	}
}

func TestLogin(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString([]byte(`{"user_info":{"auth":1,"status":"Active"}}`))
	cases := []struct {
		name   string
		answer func(http.ResponseWriter)
		want   xtream.Account
		err    error
	}{
		{"numbers as text", text(`{"user_info":{"auth":"1","status":"Active","exp_date":"1798761600","max_connections":"2","active_cons":"0","allowed_output_formats":["m3u8","ts","rtmp"]},"server_info":{"url":"other.example"}}`),
			xtream.Account{Status: model.LiveXtreamActive, ExpiresAt: time.Unix(1798761600, 0).UTC(), MaxConnections: ptr(2), ActiveConnections: ptr(0), Formats: []string{"m3u8", "ts", "rtmp"}}, nil},
		{"text as number, null", text(`{"user_info":{"auth":1,"status":"Active","exp_date":null,"max_connections":3,"active_cons":null,"allowed_output_formats":null}}`),
			xtream.Account{Status: model.LiveXtreamActive, MaxConnections: ptr(3)}, nil},
		{"formats as object and float", text(`{"user_info":{"auth":true,"status":"Active","max_connections":"1.0","allowed_output_formats":{"0":"M3U8"}}}`),
			xtream.Account{Status: model.LiveXtreamActive, MaxConnections: ptr(1), Formats: []string{"m3u8"}}, nil},
		{"formats as text", text(`{"user_info":{"auth":1,"status":"Active","allowed_output_formats":"ts, m3u8"}}`),
			xtream.Account{Status: model.LiveXtreamActive, Formats: []string{"ts", "m3u8"}}, nil},
		{"missing fields", text(`{"user_info":{}}`), xtream.Account{Status: model.LiveXtreamUnknown}, nil},
		{"expired by status", text(`{"user_info":{"auth":1,"status":"Expired"}}`), xtream.Account{Status: model.LiveXtreamExpired}, nil},
		{"expired by date", text(`{"user_info":{"auth":1,"status":"Active","exp_date":1700000000}}`),
			xtream.Account{Status: model.LiveXtreamExpired, ExpiresAt: time.Unix(1700000000, 0).UTC()}, nil},
		{"banned", text(`{"user_info":{"auth":1,"status":"Banned"}}`), xtream.Account{Status: model.LiveXtreamLoginFailed}, nil},
		{"base64", text(b64), xtream.Account{Status: model.LiveXtreamActive}, nil},
		{"auth 0", text(`{"user_info":{"auth":0}}`), xtream.Account{}, xtream.ErrLoginFailed},
		{"user_info null", text(`{"user_info":null}`), xtream.Account{}, xtream.ErrNoAnswer},
		{"html page", text(`<html><body>Login</body></html>`), xtream.Account{}, xtream.ErrNoAnswer},
		{"empty body", text(``), xtream.Account{}, xtream.ErrNoAnswer},
		{"error text", text(`Access denied for ` + user), xtream.Account{}, xtream.ErrNoAnswer},
		{"array", text(`[]`), xtream.Account{}, xtream.ErrNoAnswer},
		{"broken json", text(`{"user_info":{"auth":1`), xtream.Account{}, xtream.ErrNoAnswer},
		{"401", status(http.StatusUnauthorized), xtream.Account{}, xtream.ErrLoginFailed},
		{"403", status(http.StatusForbidden), xtream.Account{}, xtream.ErrLoginFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := start(t, map[string]func(http.ResponseWriter){"": tc.answer}, "")
			got, err := c.Login(context.Background(), now)
			noSecret(t, err)
			if !errors.Is(err, tc.err) {
				t.Fatalf("err = %v, want %v", err, tc.err)
			}
			if tc.err != nil {
				return
			}
			if got.Status != tc.want.Status || !got.ExpiresAt.Equal(tc.want.ExpiresAt) ||
				!eqPtr(got.MaxConnections, tc.want.MaxConnections) || !eqPtr(got.ActiveConnections, tc.want.ActiveConnections) ||
				!slices.Equal(got.Formats, tc.want.Formats) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
	t.Run("server error", func(t *testing.T) {
		c, _ := start(t, map[string]func(http.ResponseWriter){"": status(http.StatusBadGateway)}, "")
		_, err := c.Login(context.Background(), now)
		var se *xtream.StatusError
		if !errors.As(err, &se) || se.Code != http.StatusBadGateway {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("unreachable", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		u := srv.URL
		srv.Close()
		c, err := xtream.New(u, user, pass, http.DefaultClient, "")
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Login(context.Background(), now)
		if err == nil {
			t.Fatal("no error")
		}
		noSecret(t, err)
	})
}

func TestCategories(t *testing.T) {
	c, _ := start(t, map[string]func(http.ResponseWriter){
		"get_live_categories": text(`{"10":{"category_id":10,"category_name":"Sport"},"2":{"category_id":"2","category_name":"News\u202e"},"x":"odd","3":{"category_name":"no id"}}`),
	}, "")
	got, err := c.Categories(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []xtream.Category{{ID: "2", Name: "News"}, {ID: "10", Name: "Sport"}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestChannels(t *testing.T) {
	c, _ := start(t, map[string]func(http.ResponseWriter){
		"get_live_streams": text(`[
			{"num":1,"name":"Eins  HD","stream_type":"live","stream_id":"101","stream_icon":"https://logo.example/1.png","epg_channel_id":"eins.de","category_id":"2","direct_source":"http://198.51.100.7/raw.ts"},
			{"num":"2","name":"Zwei\u0007\u200f","stream_id":102,"stream_icon":"javascript:alert(1)","epg_channel_id":null,"category_id":null},
			{"num":null,"name":"Drei","stream_type":"created_live","stream_id":103.0,"stream_icon":"http://u:p@logo.example/3.png"},
			{"num":4,"name":"Film","stream_type":"movie","stream_id":104},
			{"num":5,"name":"No id","stream_id":null},
			{"num":6,"name":"Bad id","stream_id":"12/../x"},
			"not an object",
			{"num":7,"name":"Negative","stream_id":-1}
		]`),
	}, "")
	got, err := c.Channels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []xtream.Channel{
		{StreamID: "101", Num: 1, Name: "Eins HD", Logo: "https://logo.example/1.png", EpgChannelID: "eins.de", CategoryID: "2"},
		{StreamID: "102", Num: 2, Name: "Zwei"},
		{StreamID: "103", Name: "Drei"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestListAnswers(t *testing.T) {
	cases := []struct {
		name   string
		answer func(http.ResponseWriter)
		err    error
	}{
		{"refused login object", text(`{"user_info":{"auth":0}}`), xtream.ErrLoginFailed},
		{"login object", text(`{"user_info":{"auth":1}}`), xtream.ErrNoAnswer},
		{"html", text(`<!DOCTYPE html><title>x</title>`), xtream.ErrNoAnswer},
		{"empty", text(" \n"), xtream.ErrNoAnswer},
		{"null", text(`null`), xtream.ErrNoAnswer},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := start(t, map[string]func(http.ResponseWriter){"get_live_streams": tc.answer}, "")
			_, err := c.Channels(context.Background())
			if !errors.Is(err, tc.err) {
				t.Fatalf("err = %v, want %v", err, tc.err)
			}
		})
	}
	t.Run("empty list", func(t *testing.T) {
		c, _ := start(t, map[string]func(http.ResponseWriter){"get_live_streams": text(`[]`)}, "")
		got, err := c.Channels(context.Background())
		if err != nil || len(got) != 0 {
			t.Fatalf("got %v, %v", got, err)
		}
	})
}

// TestTooLarge: an answer over 64 MB is a named error; the client reads at most one byte more.
func TestTooLarge(t *testing.T) {
	chunk := []byte("[" + strings.Repeat(" ", 1<<20-1))
	c, _ := start(t, map[string]func(http.ResponseWriter){
		"get_live_streams": func(w http.ResponseWriter) {
			for range xtream.MaxAnswer/len(chunk) + 1 {
				if _, err := w.Write(chunk); err != nil {
					return
				}
			}
		},
	}, "")
	_, err := c.Channels(context.Background())
	if !errors.Is(err, xtream.ErrTooLarge) {
		t.Fatalf("err = %v", err)
	}
}

// TestCalls: a whole sync calls only player_api.php without an action, get_live_categories and
// get_live_streams, never anything of VOD or series and never direct_source.
func TestCalls(t *testing.T) {
	c, f := start(t, map[string]func(http.ResponseWriter){
		"":                    text(`{"user_info":{"auth":1,"status":"Active"}}`),
		"get_live_categories": text(`[]`),
		"get_live_streams":    text(`[{"stream_id":1,"direct_source":"http://198.51.100.7/x.ts"}]`),
	}, "/tv/")
	ctx := context.Background()
	if _, err := c.Login(ctx, now); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Categories(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Channels(ctx); err != nil {
		t.Fatal(err)
	}
	want := []string{"/tv/player_api.php?", "/tv/player_api.php?get_live_categories", "/tv/player_api.php?get_live_streams"}
	if !slices.Equal(f.calls, want) {
		t.Fatalf("calls %v, want %v", f.calls, want)
	}
}

func TestAddresses(t *testing.T) {
	for _, bad := range []string{"", "ftp://tv.example", "http://", "http://u:p@tv.example", "http://tv.example/?x=1", "tv.example:8080"} {
		if _, err := xtream.New(bad, user, pass, http.DefaultClient, ""); !errors.Is(err, xtream.ErrAddress) {
			t.Errorf("%q: err = %v", bad, err)
		}
	}
	if _, err := xtream.New("http://tv.example", "", pass, http.DefaultClient, ""); !errors.Is(err, xtream.ErrAddress) {
		t.Errorf("empty user: err = %v", err)
	}
	c, err := xtream.New("https://tv.example:8443/panel/player_api.php", user, pass, http.DefaultClient, "")
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPOnly() {
		t.Error("https counts as HTTP only")
	}
	cases := []struct {
		formats []string
		want    string
	}{
		{nil, "https://tv.example:8443/panel/live/user-FAKE/pw-FAKE/7.ts"},
		{[]string{"m3u8", "ts"}, "https://tv.example:8443/panel/live/user-FAKE/pw-FAKE/7.ts"},
		{[]string{"m3u8"}, "https://tv.example:8443/panel/live/user-FAKE/pw-FAKE/7.m3u8"},
		{[]string{"rtmp"}, "https://tv.example:8443/panel/live/user-FAKE/pw-FAKE/7.ts"},
	}
	for _, tc := range cases {
		if got := c.StreamURL("7", xtream.Account{Formats: tc.formats}); got != tc.want {
			t.Errorf("formats %v: %s, want %s", tc.formats, got, tc.want)
		}
	}
	if got, want := c.GuideURL(), "https://tv.example:8443/panel/xmltv.php?password=pw-FAKE&username=user-FAKE"; got != want {
		t.Errorf("guide %s, want %s", got, want)
	}
	h, _ := xtream.New("http://tv.example:8080/", user, pass, http.DefaultClient, "")
	if !h.HTTPOnly() {
		t.Error("http is not HTTP only")
	}
}

func ptr(i int) *int { return &i }

func eqPtr(a, b *int) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
