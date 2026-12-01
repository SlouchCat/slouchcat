//go:build livetest

package live

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The play routes of session buffers through the real handlers of the API (concept 28 stage 4,
// P6; 17 AK-L-011, AK-L-172 session part, AK-L-263; 12 9.1 and 9.3; W-9, Z-8): every forbidden
// cell answers the same 404, byte for byte with the same headers but Date, for a foreign token, no
// token, a guessed token, an ended session and guessed numbers; «does not exist» and «not yours»
// take the same path (the token first, no state) and the same time; no file of a buffer is
// reachable as an address.

// tspLive is the live service of the API for the play routes: the sessions.
type tspLive struct {
	api.LiveService
	s *Sessions
}

func (l tspLive) AuthorizePlay(ctx context.Context, id string, tune int, token string, playlist bool) (model.LiveGrant, error) {
	return l.s.AuthorizePlay(ctx, id, tune, token, playlist)
}

func (l tspLive) Master(ctx context.Context, g model.LiveGrant) ([]byte, error) {
	return l.s.Master(ctx, g)
}
func (l tspLive) Media(ctx context.Context, g model.LiveGrant) ([]byte, error) {
	return l.s.Media(ctx, g)
}
func (l tspLive) Segment(ctx context.Context, g model.LiveGrant, gen int, n int64) ([]byte, <-chan struct{}, error) {
	return l.s.Segment(ctx, g, gen, n)
}

// tspAnswer is a response without Date.
type tspAnswer struct {
	status int
	header string
	body   string
}

func tspGet(h http.Handler, path, token string) tspAnswer {
	target := api.BasePath + path
	if token != "" {
		target += "?lt=" + url.QueryEscape(token)
	}
	r := httptest.NewRequest(http.MethodGet, target, nil)
	r.Header.Set(api.HeaderRequestID, "tsp-request-0001")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var lines []string
	for k, v := range w.Result().Header {
		if k != "Date" {
			lines = append(lines, k+": "+strings.Join(v, ", "))
		}
	}
	sort.Strings(lines)
	return tspAnswer{status: w.Code, header: strings.Join(lines, "\n"), body: w.Body.String()}
}

func tspSegPath(id string, tune, gen int, n int64) string {
	return "/live/play/" + id + "/" + strconv.Itoa(tune) + "/seg/" + strconv.Itoa(gen) + "/" + strconv.FormatInt(n, 10)
}

// AK-L-011, AK-L-263, AK-L-172 (session part): two accounts and two devices of one profile, each
// with its own buffer; the matrix of forbidden cells on the addresses of B.
func TestTimeshiftPlayForeignBuffers(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	pa := te.profile("A", model.PlaybackLimits{})
	a := te.mustCreate(te.timeshiftLogin(pa), 1)
	a2 := te.mustCreate(te.timeshiftLogin(pa), 1) // the same profile on a second device
	other := te.exec(`INSERT INTO accounts (email, password_hash, role, is_owner, max_rating, all_libraries, can_live_tv, can_live_timeshift, created_at, updated_at)
		VALUES ('other@example.invalid', 'x', 'admin', 0, 18, 1, 1, 1, 1, 1)`)
	pbID := te.exec(`INSERT INTO profiles (account_id, name, max_rating, all_libraries, is_default, can_live_tv, can_live_timeshift, created_at, updated_at)
		VALUES (?, 'B', 18, 1, 1, 1, 1, 1, 1)`, other)
	pb := model.Profile{ID: pbID, AccountID: other, Name: "B", MaxRating: 18, CanLiveTV: true, CanLiveTimeshift: true}
	lb := te.login(pb)
	lb.Account.ID, lb.Account.Role, lb.Account.CanLiveTimeshift = other, model.RoleAdmin, true
	b := te.mustCreate(lb, 1)
	plain := te.mustCreate(te.login(te.profile("C", model.PlaybackLimits{})), 1) // without «Timeshift»
	ba := te.waitBuffer(a, 10*time.Second)
	ba2 := te.waitBuffer(a2, 10*time.Second)
	bb := te.waitBuffer(b, 10*time.Second)
	plain.waitSegments(1, 10*time.Second)
	if ba == ba2 || ba == bb || te.folder(a, 1) == te.folder(a2, 1) {
		t.Fatal("two tunes share a buffer")
	}
	tspWaitSegments(t, bb, 6, 10*time.Second)
	lb2 := b.waitList(6, 10*time.Second)
	h := api.NewHandler(api.Options{Logger: slog.New(slog.DiscardHandler), Version: "test", Live: tspLive{s: te.sess}})

	// The own cells: B gets its own segment, A its own under the same numbers or 404.
	seg := lb2.segs[2]
	own := tspGet(h, tspSegPath(b.ls.ID, b.ls.Tune, seg.gen, seg.seq), b.ls.Token)
	want, _ := bb.Read(mustLookup(t, bb, seg.seq))
	if own.status != http.StatusOK || own.body != string(want) || !strings.Contains(own.header, "Cache-Control: no-store") {
		t.Fatalf("own segment: %d %q", own.status, own.header)
	}
	for _, s := range []*viewer{a, a2} {
		s.waitList(1, 5*time.Second) // a buffer segment answers once the list names the buffer
		got := tspGet(h, tspSegPath(s.ls.ID, s.ls.Tune, seg.gen, seg.seq), s.ls.Token)
		mine, ok := te.tuneOf(s).buf.buffer().Lookup(seg.seq)
		if ok {
			data, _ := te.tuneOf(s).buf.buffer().Read(mine)
			if got.status != http.StatusOK || got.body != string(data) {
				t.Errorf("%s: number %d is not its own segment (%d)", s.ls.ID, seg.seq, got.status)
			}
		} else if got.status != http.StatusNotFound {
			t.Errorf("%s: number %d outside its window: %d", s.ls.ID, seg.seq, got.status)
		}
	}
	// A range request of the own segment: 206.
	r := httptest.NewRequest(http.MethodGet, api.BasePath+tspSegPath(b.ls.ID, b.ls.Tune, seg.gen, seg.seq)+"?lt="+url.QueryEscape(b.ls.Token), nil)
	r.Header.Set("Range", "bytes=0-187")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusPartialContent || !isPAT(w.Body.Bytes()) || w.Body.Len() != 188 {
		t.Errorf("range of the own segment: %d, %d bytes", w.Code, w.Body.Len())
	}

	// The forbidden cells on the same path answer the same bytes.
	bad := []byte(b.ls.Token)
	bad[len(bad)-2] ^= 1
	paths := []string{tspSegPath(b.ls.ID, b.ls.Tune, seg.gen, seg.seq), "/live/play/" + b.ls.ID + "/" + strconv.Itoa(b.ls.Tune) + "/media.m3u8"}
	ref := map[string]tspAnswer{}
	cells := map[string]string{"token of A": a.ls.Token, "token of A's second device": a2.ls.Token, "token of C": plain.ls.Token,
		"no token": "", "guessed token": string(bad)}
	check := func(name, path, token string) {
		got := tspGet(h, path, token)
		r, ok := ref[path]
		if !ok {
			ref[path] = got
			r = got
		}
		if got.status != http.StatusNotFound || got != r {
			t.Errorf("%s on %s: %d\n%s\n%s\nwant\n%s\n%s", name, path, got.status, got.header, got.body, r.header, r.body)
		}
	}
	for _, p := range paths {
		for name, tok := range cells {
			check(name, p, tok)
		}
	}
	// Guessed numbers on the own path (0 to 10'000) and segments of the ring: 404 or the own data.
	edge := bb.Segments()
	first, last := edge[0].Seq, edge[len(edge)-1].Seq
	for n := int64(0); n <= 10_000; n += 37 {
		p := tspSegPath(b.ls.ID, b.ls.Tune, seg.gen, n)
		if n >= first && n <= last+200 { // the own window, and what it may grow to meanwhile
			continue
		}
		check("guessed number", p, b.ls.Token)
		check("guessed number, token of A", p, a.ls.Token)
	}
	for _, gen := range []int{bufferGenBase, bufferGenBase + 2, bufferGenBase + 1<<20} {
		p := tspSegPath(b.ls.ID, b.ls.Tune, gen, seg.seq)
		check("another buffer of the tune", p, b.ls.Token)
		check("another buffer of the tune, no token", p, "")
	}
	// No file of a buffer is an address.
	dir := timeshift.Owner{Session: b.ls.ID, Tune: b.ls.Tune}.Dir()
	for _, p := range []string{"/live/play/" + b.ls.ID + "/" + strconv.Itoa(b.ls.Tune) + "/000001.ts", "/live/timeshift/" + dir + "/000001.ts",
		"/" + dir + "/000001.ts", "/live/play/" + dir + "/000001.ts"} {
		if got := tspGet(h, p, b.ls.Token); got.status != http.StatusNotFound || !strings.Contains(got.header, "Content-Type: "+api.ContentTypeProblem) {
			t.Errorf("file address %s: %d", p, got.status)
		}
	}
	// The ended session: its token is the same 404 on the same paths.
	if err := te.sess.EndSession(context.Background(), b.login, b.ls.ID); err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		check("ended session", p, b.ls.Token)
	}
}

func mustLookup(t *testing.T, b *timeshift.Buffer, n int64) timeshift.Segment {
	t.Helper()
	s, ok := b.Lookup(n)
	if !ok {
		t.Fatalf("segment %d not in the buffer", n)
	}
	return s
}

// AK-L-011 (time), Z-8, 12 9.1: a token checks before any state, so «does not exist» (an unknown
// session) and «not yours» (the session of B with the token of A) take the same path: the check
// answers while the sessions are locked, and 1'000 interleaved pairs through the handler differ
// by less than 20 % in their medians.
func TestTimeshiftPlaySameTimeForUnknownAndForeign(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	a := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	b := te.mustCreate(te.timeshiftLogin(te.profile("B", model.PlaybackLimits{})), 1)
	te.waitBuffer(b, 10*time.Second)
	unknown := "01J9FAKE00000000000000000X"

	// Structure: with the sessions locked both checks answer at once.
	te.sess.mu.Lock()
	done := make(chan [2]error, 1)
	go func() {
		_, e1 := te.sess.AuthorizePlay(context.Background(), unknown, 1, a.ls.Token, false)
		_, e2 := te.sess.AuthorizePlay(context.Background(), b.ls.ID, b.ls.Tune, a.ls.Token, true)
		done <- [2]error{e1, e2}
	}()
	select {
	case errs := <-done:
		te.sess.mu.Unlock()
		if errs[0] != model.ErrNotFound || errs[1] != model.ErrNotFound { //nolint:errorlint // the same error
			t.Fatalf("token checks: %v %v", errs[0], errs[1])
		}
	case <-time.After(2 * time.Second):
		te.sess.mu.Unlock()
		t.Fatal("the token check waits for the state of the sessions")
	}

	h := api.NewHandler(api.Options{Logger: slog.New(slog.DiscardHandler), Version: "test", Live: tspLive{s: te.sess}})
	pu, pf := tspSegPath(unknown, b.ls.Tune, bufferGenBase+1, 3), tspSegPath(b.ls.ID, b.ls.Tune, bufferGenBase+1, 3)
	measure := func(p string) time.Duration {
		start := time.Now()
		if got := tspGet(h, p, a.ls.Token); got.status != http.StatusNotFound {
			t.Fatalf("%s: %d", p, got.status)
		}
		return time.Since(start)
	}
	for range 100 { // warm up
		measure(pu)
		measure(pf)
	}
	const pairs = 1000
	us, fs := make([]time.Duration, 0, pairs), make([]time.Duration, 0, pairs)
	for i := range pairs {
		if i%2 == 0 {
			us, fs = append(us, measure(pu)), append(fs, measure(pf))
		} else {
			fs, us = append(fs, measure(pf)), append(us, measure(pu))
		}
	}
	slices.Sort(us)
	slices.Sort(fs)
	mu, mf := us[pairs/2], fs[pairs/2]
	if ratio := float64(mf) / float64(mu); ratio < 0.8 || ratio > 1.2 {
		t.Errorf("median «does not exist» %v, «not yours» %v (ratio %.2f)", mu, mf, ratio)
	}
}

// W-2 through the handler: _HLS_skip=YES on the media playlist of a buffer is a delta update.
func TestTimeshiftPlayDeltaThroughTheHandler(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	b := te.waitBuffer(v, 10*time.Second)
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		var sum time.Duration
		for _, s := range b.Segments() {
			sum += s.Duration
		}
		if sum > 50*time.Second {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the buffer holds only %v", sum)
		}
	}
	h := api.NewHandler(api.Options{Logger: slog.New(slog.DiscardHandler), Version: "test", Live: tspLive{s: te.sess}})
	p := "/live/play/" + v.ls.ID + "/" + strconv.Itoa(v.ls.Tune) + "/media.m3u8"
	r := httptest.NewRequest(http.MethodGet, api.BasePath+p+"?_HLS_skip=YES&lt="+url.QueryEscape(v.ls.Token), nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	full := tspGet(h, p, v.ls.Token)
	if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte("#EXT-X-SKIP:SKIPPED-SEGMENTS=")) ||
		full.status != http.StatusOK || strings.Contains(full.body, "#EXT-X-SKIP") || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("delta %d:\n%s\nfull %d", w.Code, w.Body.String(), full.status)
	}
}
