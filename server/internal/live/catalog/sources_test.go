package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/store"
)

// TestSourceSecretsNeverInTheDatabase (AK-L-243, T-28): the database file holds no test value of
// user, password, token, path or header; only site is in clear; a value copied into another row
// does not decrypt; no answer of the service carries one.
func TestSourceSecretsNeverInTheDatabase(t *testing.T) {
	h := newHarness(t)
	values := []string{"FAKE-user-7", "FAKE-pass-7", "FAKE-token-7", "FAKE-pfad-7", "FAKE-header-7", "FAKE-agent-7"}
	src, err := h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("Geheim"),
		URL:       ptr("https://FAKE-user-7:FAKE-pass-7@panel.example.invalid:8443/FAKE-pfad-7/list.m3u?token=FAKE-token-7"),
		Headers:   &[]model.LiveSourceHeader{{Name: "X-Token", Value: ptr("FAKE-header-7")}},
		UserAgent: ptr("FAKE-agent-7")})
	if err != nil {
		t.Fatal(err)
	}
	other := h.createURLSource("Andere", "https://other.example.invalid/l.m3u")
	if src.Site != "https://panel.example.invalid:8443" || !src.HasCredentials || !src.HasCustomUserAgent ||
		len(src.HeaderNames) != 1 || src.HeaderNames[0] != "X-Token" || src.Origins[0] != "https://panel.example.invalid:8443" {
		t.Errorf("answer %+v", src)
	}
	answers, _ := h.svc.Sources(h.ctx)
	b, _ := json.Marshal(answers)
	for _, v := range values {
		if bytes.Contains(b, []byte(v)) {
			t.Errorf("answer contains %s", v)
		}
	}
	// The whole database, WAL included, after a copy (VACUUM INTO).
	cp := filepath.Join(t.TempDir(), "copy.db")
	if err := store.Snapshot(h.ctx, h.db.Write, cp); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(cp)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range values {
		if bytes.Contains(raw, []byte(v)) {
			t.Errorf("database contains %s", v)
		}
	}
	if !bytes.Contains(raw, []byte("https://panel.example.invalid:8443")) {
		t.Error("site not in clear")
	}
	row, err := h.svc.loadSource(h.ctx, h.svc.read, src.ID)
	if err != nil || row.url != "https://panel.example.invalid:8443/FAKE-pfad-7/list.m3u?token=FAKE-token-7" || row.user != "FAKE-user-7" ||
		row.pass != "FAKE-pass-7" || row.headers[0].value != "FAKE-header-7" || row.missing {
		t.Fatalf("decrypted %+v %v", row, err)
	}
	h.exec(`UPDATE live_sources SET url_enc = (SELECT url_enc FROM live_sources WHERE id = ?) WHERE id = ?`, src.ID, other.ID)
	if r, _ := h.svc.loadSource(h.ctx, h.svc.read, other.ID); !r.missing || r.url != "" {
		t.Error("a value copied into another row decrypted")
	}
	if s, _ := h.svc.Source(h.ctx, other.ID); s.ImportError != codeAccessMissing {
		t.Errorf("copied value: %+v", s)
	}
}

// TestSourceValidation: schemes, local addresses, forbidden headers, http origins of an https
// source, Xtream without credentials, a changed kind.
func TestSourceValidation(t *testing.T) {
	h := newHarness(t)
	field := func(err error) string {
		var v *model.ValidationError
		if !errors.As(err, &v) || len(v.Fields) == 0 {
			return fmt.Sprint(err)
		}
		return v.Fields[0].Field + ":" + v.Fields[0].Code
	}
	cases := map[string]struct {
		w    model.LiveSourceWrite
		want string
	}{
		"ftp": {model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("x"), URL: ptr("ftp://f.example.invalid/l")}, "url:unsupported_scheme"},
		// Stage H: a udp stream is a single stream in the home network, received only at a fixed
		// target; a list is fetched over http or https only.
		"udp":          {model.LiveSourceWrite{Kind: ptr(kindSingle), Name: ptr("x"), URL: ptr("udp://@239.0.0.1:5000")}, "url:local_not_allowed"},
		"udp list":     {model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("x"), URL: ptr("udp://@239.0.0.1:5000")}, "url:unsupported_scheme"},
		"udp port":     {model.LiveSourceWrite{Kind: ptr(kindSingle), Name: ptr("x"), URL: ptr("udp://@239.0.0.1:500")}, "url:invalid"},
		"home network": {model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("x"), URL: ptr("http://192.168.1.20/l.m3u")}, "url:local_not_allowed"},
		"metadata":     {model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("x"), URL: ptr("http://169.254.169.254/")}, "url:local_not_allowed"},
		"decimal host": {model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("x"), URL: ptr("http://2130706433/l.m3u")}, "url:local_not_allowed"},
		"hex host":     {model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("x"), URL: ptr("http://0x7f000001/l.m3u")}, "url:local_not_allowed"},
		"short host":   {model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("x"), URL: ptr("http://127.1/l.m3u")}, "url:local_not_allowed"},
		"no url":       {model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("x")}, "url:required"},
		"no name":      {model.LiveSourceWrite{Kind: ptr(kindURL), URL: ptr("http://a.example.invalid/")}, "name:invalid"},
		"host header":  {model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("x"), URL: ptr("http://a.example.invalid/"), Headers: &[]model.LiveSourceHeader{{Name: "Host", Value: ptr("x")}}}, "headers:forbidden_header"},
		"proxy header": {model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("x"), URL: ptr("http://a.example.invalid/"), Headers: &[]model.LiveSourceHeader{{Name: "X-Forwarded-For", Value: ptr("x")}}}, "headers:forbidden_header"},
		// The list of the receivers (review of stage 1a, S5): what the catalogue takes, they connect.
		"keep-alive header": {model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("x"), URL: ptr("http://a.example.invalid/"), Headers: &[]model.LiveSourceHeader{{Name: "Keep-Alive", Value: ptr("x")}}}, "headers:forbidden_header"},
		"encoding header":   {model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("x"), URL: ptr("http://a.example.invalid/"), Headers: &[]model.LiveSourceHeader{{Name: "Accept-Encoding", Value: ptr("x")}}}, "headers:forbidden_header"},
		"agent header":      {model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("x"), URL: ptr("http://a.example.invalid/"), Headers: &[]model.LiveSourceHeader{{Name: "user-agent", Value: ptr("x")}}}, "headers:forbidden_header"},
		"header newline":    {model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("x"), URL: ptr("http://a.example.invalid/"), Headers: &[]model.LiveSourceHeader{{Name: "X-A", Value: ptr("a\r\nB: c")}}}, "headers:invalid"},
		"http origin":       {model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("x"), URL: ptr("https://a.example.invalid/"), Origins: &[]string{"http://a.example.invalid"}}, "origins:http_origin"},
		"origin path":       {model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("x"), URL: ptr("https://a.example.invalid/"), Origins: &[]string{"https://b.example.invalid/x"}}, "origins:invalid"},
		"xtream no user":    {model.LiveSourceWrite{Kind: ptr(kindXtream), Name: ptr("x"), URL: ptr("http://a.example.invalid/")}, "username:required"},
		"file no upload":    {model.LiveSourceWrite{Kind: ptr(kindFile), Name: ptr("x")}, "uploadId:required"},
	}
	for name, c := range cases {
		if _, err := h.svc.CreateSource(h.ctx, c.w); field(err) != c.want {
			t.Errorf("%s: %s, want %s", name, field(err), c.want)
		}
	}
	src := h.createURLSource("ok", "http://a.example.invalid/l.m3u")
	if _, err := h.svc.UpdateSource(h.ctx, src.ID, model.LiveSourceWrite{Kind: ptr(kindXtream)}, nil); field(err) != "kind:immutable" {
		t.Errorf("kind change: %s", field(err))
	}
	if h.count(`SELECT count(*) FROM live_sources`) != 1 {
		t.Error("a refused source was stored")
	}
}

type fakeRunning struct{ viewers int }

func (f fakeRunning) SourceViewers(int64) int  { return f.viewers }
func (f fakeRunning) ChannelViewers(int64) int { return f.viewers }

// TestSourceRulesChange (T-29, 07 10.3, 08 3.7): a change of address, credentials, headers or
// origins needs the confirmed number of viewers, raises rules_rev and tells the receivers; name
// and switches change no rule.
func TestSourceRulesChange(t *testing.T) {
	h := newHarness(t, func(_ *harness, o *Options) { o.Running = fakeRunning{viewers: 2} })
	src := h.createURLSource("Q", "https://a.example.invalid/l.m3u")
	var got []SourceChange
	h.svc.OnSourceChange(func(c SourceChange) { got = append(got, c) })
	if _, err := h.svc.UpdateSource(h.ctx, src.ID, model.LiveSourceWrite{Name: ptr("Neu"), NewChannelsEnabled: ptr(false)}, nil); err != nil {
		t.Fatalf("name change: %v", err)
	}
	var conflict *model.LiveConflictError
	for _, c := range []*int{nil, ptr(1)} {
		_, err := h.svc.UpdateSource(h.ctx, src.ID, model.LiveSourceWrite{Password: ptr("FAKE-neu")}, c)
		if !errors.As(err, &conflict) || conflict.Reason != model.LiveConflictConfirmRunning || conflict.Viewers != 2 {
			t.Errorf("confirm %v: %v", c, err)
		}
	}
	for i, w := range []model.LiveSourceWrite{
		{Password: ptr("FAKE-neu")},
		{URL: ptr("https://b.example.invalid/l.m3u")},
		{Headers: &[]model.LiveSourceHeader{{Name: "Referer", Value: ptr("https://r.example.invalid/")}}},
		{Origins: &[]string{"https://cdn.example.invalid"}},
		{UserAgent: ptr("Agent/1")},
	} {
		s, err := h.svc.UpdateSource(h.ctx, src.ID, w, ptr(2))
		if err != nil {
			t.Fatalf("change %d: %v", i, err)
		}
		if len(got) != i+1 || got[i].RulesRev != int64(i+2) || got[i].Removed {
			t.Errorf("change %d: events %+v", i, got)
		}
		if i == 1 && s.Site != "https://b.example.invalid" {
			t.Errorf("site %s", s.Site)
		}
	}
	s, _ := h.svc.Source(h.ctx, src.ID)
	if s.Name != "Neu" || s.NewChannelsEnabled || len(s.Origins) != 2 || s.Origins[1] != "https://cdn.example.invalid:443" ||
		s.RunningViewers == nil || *s.RunningViewers != 2 {
		t.Errorf("source %+v", s)
	}
	// A header kept by name only keeps its value.
	if _, err := h.svc.UpdateSource(h.ctx, src.ID, model.LiveSourceWrite{Headers: &[]model.LiveSourceHeader{{Name: "Referer"}}}, ptr(2)); err != nil {
		t.Fatal(err)
	}
	if r, _ := h.svc.loadSource(h.ctx, h.svc.read, src.ID); r.headers[0].value != "https://r.example.invalid/" {
		t.Errorf("header value %q", r.headers[0].value)
	}
}

// TestFetchCredentialsOnlyToOrigins (T-28, SM-20): credentials, own headers and User-Agent go to
// the origin of the source only; a redirect to another origin gets the default User-Agent and
// nothing else.
func TestFetchCredentialsOnlyToOrigins(t *testing.T) {
	type seen struct{ auth, token, ua string }
	var got []seen
	record := func(w http.ResponseWriter, r *http.Request) {
		got = append(got, seen{r.Header.Get("Authorization"), r.Header.Get("X-Token") + r.Header.Get("Agent") + r.Header.Get("Ept"), r.Header.Get("User-Agent")})
	}
	foreign := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record(w, r)
		_, _ = w.Write([]byte("#EXTM3U\n"))
	}))
	own := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record(w, r)
		http.Redirect(w, r, foreign+"/l.m3u", http.StatusFound)
	}))
	f := openFetcher()
	u := own + "/l.m3u"
	// «Agent» and «Ept» are parts of the names kept for every origin: they must not pass as those
	// (review of stage 1a, S5: the check was a substring of "User-Agent,Accept,Range").
	resp, err := f.Get(t.Context(), Request{URL: u, Origins: []string{originOf(t, u)}, Accept: acceptList,
		Credentials: Credentials{Username: "FAKE-u", Password: "FAKE-p", UserAgent: "FAKE-agent",
			Header: http.Header{"X-Token": {"FAKE-t"}, "Agent": {"FAKE-a"}, "Ept": {"FAKE-e"}}}})
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if len(got) != 2 || got[0].auth == "" || got[0].token != "FAKE-tFAKE-aFAKE-e" || got[0].ua != "FAKE-agent" {
		t.Fatalf("own origin got %+v", got)
	}
	if got[1] != (seen{ua: defaultUserAgent}) {
		t.Errorf("foreign origin got %+v", got[1])
	}
	if s := fmt.Sprint(Credentials{Password: "FAKE-p"}); strings.Contains(s, "FAKE") {
		t.Errorf("credentials print %q", s)
	}
}

func originOf(t *testing.T, raw string) string {
	t.Helper()
	pu, fault := parseStreamURL(raw)
	if fault != "" {
		t.Fatal(fault)
	}
	return origin(pu.u)
}

// TestConfig: the settings of live_config and their ranges.
func TestConfig(t *testing.T) {
	h := newHarness(t, func(_ *harness, o *Options) { o.MemTotal = func() int64 { return 2 << 30 } })
	c, err := h.svc.Config(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if c.MaxIngests != 8 || c.GraceSeconds != 30 || c.RingBudgetMB != 0 || c.EffectiveRingBudgetMB != 256 || !c.AlertUsedOnly {
		t.Errorf("defaults %+v", c)
	}
	var verr *model.ValidationError
	if _, err := h.svc.UpdateConfig(h.ctx, model.LiveConfigUpdate{GraceSeconds: ptr(5), AlertAfterMinutes: ptr(7)}); !errors.As(err, &verr) || len(verr.Fields) != 2 {
		t.Errorf("out of range: %v", err)
	}
	c, err = h.svc.UpdateConfig(h.ctx, model.LiveConfigUpdate{GraceSeconds: ptr(60), RingBudgetMB: ptr(1024), AlertUsedOnly: ptr(false)})
	if err != nil || c.GraceSeconds != 60 || c.RingBudgetMB != 1024 || c.EffectiveRingBudgetMB != 1024 || c.AlertUsedOnly || c.MaxIngests != 8 {
		t.Errorf("update %+v %v", c, err)
	}
}

// TestPreviewAndCreate (S-2, S-3, AK-L-036 for lists, AK-L-034 file and address alike): a test
// writes no channel; creating from its preview applies exactly that state minus the unticked
// entries; a file and an address of the same list give the same rows.
func TestPreviewAndCreate(t *testing.T) {
	h := newHarness(t)
	list := m3u(streamBase, 12, nil)
	u := h.put("/l.m3u", list)
	res, err := h.svc.TestSource(h.ctx, 0, model.LiveSourceWrite{Kind: ptr(kindURL), URL: ptr(u)})
	if err != nil {
		t.Fatal(err)
	}
	if res.Result != "playlist" || *res.Entries != 12 || *res.Groups != 2 || *res.WithLogo != 12 || res.PreviewImportID == 0 {
		t.Fatalf("test %+v", res)
	}
	if h.count(`SELECT count(*) FROM live_channels`)+h.count(`SELECT count(*) FROM live_sources`) != 0 {
		t.Error("a test wrote channels or sources")
	}
	var tooFast *model.LiveTooFastError
	if _, err := h.svc.TestSource(h.ctx, 0, model.LiveSourceWrite{Kind: ptr(kindURL), URL: ptr(u)}); !errors.As(err, &tooFast) {
		t.Errorf("a second test within a second: %v", err)
	}
	items, _ := h.svc.ImportItems(h.ctx, res.PreviewImportID, model.LiveImportItemQuery{Kinds: []string{itemNew}})
	if items.Total != 12 {
		t.Fatalf("preview items %+v", items)
	}
	// The preview file holds the stream addresses (tokens): never in the clear (review of stage
	// 1a, S9).
	pf, err := os.ReadFile(filepath.Join(h.cache, "live", "previews", previewFile(res.PreviewImportID)))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(pf, []byte("stream.example.invalid")) || !bytes.HasPrefix(pf, []byte("v2:")) {
		t.Errorf("preview file in the clear: %.80s", pf)
	}
	h.svc.lastTest = h.svc.lastTest.Add(-testInterval)
	a, err := h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("Adresse"), URL: ptr(u),
		PreviewImportID: ptr(res.PreviewImportID), ExcludeEntries: []int{1, 2}})
	if err != nil {
		t.Fatal(err)
	}
	if a.Channels != 10 || h.count(`SELECT count(*) FROM live_source_imports WHERE outcome = 'preview'`) != 0 {
		t.Errorf("from preview: %+v", a)
	}

	up, err := h.svc.Upload(h.ctx, "m3u", strings.NewReader(list))
	if err != nil {
		t.Fatal(err)
	}
	f, err := h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindFile), Name: ptr("Datei"), UploadID: ptr(up.ID)})
	if err != nil {
		t.Fatal(err)
	}
	h.runImport(f.ID)
	h.exec(`DELETE FROM live_channel_streams WHERE source_id = ? AND tvg_id IN ('s001.invalid', 's002.invalid')`, f.ID)
	rows := func(id int64) string {
		var out []string
		h.rows(`SELECT name_in_source, tvg_id, url_fp, group_in_source, number_in_source FROM live_channel_streams WHERE source_id = ? ORDER BY tvg_id`,
			func(v []any) { out = append(out, fmt.Sprint(v...)) }, id)
		return strings.Join(out, "\n")
	}
	if rows(a.ID) != rows(f.ID) || rows(a.ID) == "" {
		t.Error("file and address give different rows")
	}
	if _, err := h.svc.Upload(h.ctx, "m3u", bytes.NewReader(make([]byte, maxListBytes+1))); !errors.Is(err, model.ErrLiveUploadTooLarge) {
		t.Errorf("upload over the limit: %v", err)
	}
}

// TestTestSourceErrors: a local address is never fetched, an HLS manifest is told apart.
func TestTestSourceErrors(t *testing.T) {
	h := newHarness(t)
	res, err := h.svc.TestSource(h.ctx, 0, model.LiveSourceWrite{Kind: ptr(kindURL), URL: ptr("http://10.0.0.1/l.m3u")})
	if err != nil || res.Result != "error" || res.Error != codeLocalNotAllowed {
		t.Errorf("local %+v %v", res, err)
	}
	h.svc.lastTest = h.svc.lastTest.Add(-testInterval)
	u := h.put("/hls.m3u", "#EXTM3U\n#EXT-X-TARGETDURATION:2\n#EXTINF:2,\n1.ts\n")
	res, err = h.svc.TestSource(h.ctx, 0, model.LiveSourceWrite{Kind: ptr(kindURL), URL: ptr(u)})
	if err != nil || res.Error != codeHLSManifest || res.ErrorLine != 2 {
		t.Errorf("hls %+v %v", res, err)
	}
	h.svc.lastTest = h.svc.lastTest.Add(-testInterval)
	if _, err := h.svc.TestSource(h.ctx, 0, model.LiveSourceWrite{Kind: ptr(kindSingle), URL: ptr(u)}); !errors.Is(err, ErrProbeUnavailable) {
		t.Errorf("single without prober: %v", err)
	}
}

// TestFetchRefusesNumericHostsAndOwnTargets: numeric host notations are refused before any
// lookup, directly and after a redirect; the default dial control (a netguard.Guard) refuses
// loopback.
func TestFetchRefusesNumericHostsAndOwnTargets(t *testing.T) {
	jump := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://0x7f000001:1/l.m3u", http.StatusFound)
	}))
	for _, u := range []string{"http://2130706433/l.m3u", "http://127.1/l.m3u", "http://0177.0.0.1/x"} {
		if _, err := openFetcher().Get(t.Context(), Request{URL: u}); fetchCode(err) != codeLocalNotAllowed {
			t.Errorf("%s: %v", u, err)
		}
	}
	if _, err := openFetcher().Get(t.Context(), Request{URL: jump + "/l.m3u"}); fetchCode(err) != codeLocalNotAllowed {
		t.Errorf("redirect to a numeric host: %v", err)
	}
	if _, err := NewHTTPFetcher(FetcherOptions{}).Get(t.Context(), Request{URL: jump + "/l.m3u"}); fetchCode(err) != codeLocalNotAllowed {
		t.Errorf("default guard on loopback: %v", err)
	}
}

// TestRestoredWithoutSecrets (AK-L-329, AK-L-276 catalogue part): after a backup without secrets
// (every value v0:, as admin.liveStrip writes it) or with another key every source shows
// access_missing, is not fetched and works again once the access is entered anew.
func TestRestoredWithoutSecrets(t *testing.T) {
	h := newHarness(t)
	var hits int
	u := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = w.Write([]byte(m3u(streamBase, 3, nil)))
	})) + "/l.m3u"
	src, err := h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("Q"), URL: ptr(u),
		Username: ptr("FAKE-u"), Password: ptr("FAKE-p")})
	if err != nil {
		t.Fatal(err)
	}
	h.runImport(src.ID)
	hits = 0
	h.exec(`UPDATE live_sources SET url_enc = 'v0:', username_enc = 'v0:', password_enc = 'v0:'`)
	h.exec(`UPDATE live_channel_streams SET url_enc = 'v0:', logo_url_enc = CASE WHEN logo_url_enc IS NULL THEN NULL ELSE 'v0:' END`)
	if s, _ := h.svc.Source(h.ctx, src.ID); s.ImportError != codeAccessMissing || s.Site == "" {
		t.Errorf("source after the restore %+v", s)
	}
	if im := h.runImport(src.ID); im.Outcome != "failed" || im.Error != codeAccessMissing || hits != 0 {
		t.Errorf("import without access %+v, %d requests", im, hits)
	}
	ts, _ := h.svc.Targets(h.ctx, int64(h.count(`SELECT min(id) FROM live_channels`)))
	if len(ts) != 1 || !ts[0].AccessMissing || ts[0].URL.Reveal() != "" {
		t.Errorf("target without access %+v", ts)
	}
	if _, err := h.svc.UpdateSource(h.ctx, src.ID, model.LiveSourceWrite{URL: ptr(u), Username: ptr("FAKE-u"), Password: ptr("FAKE-p")}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	if s, _ := h.svc.Source(h.ctx, src.ID); s.ImportError == codeAccessMissing {
		t.Errorf("access still missing after entering it: %+v", s)
	}
	if im := h.runImport(src.ID); im.Outcome != "ok" || hits != 1 {
		t.Errorf("import with the new access %+v", im)
	}
	other := New(h.db, mustKeys(t), Options{CacheDir: h.cache, Fetcher: openFetcher()})
	if s, _ := other.Source(h.ctx, src.ID); s.ImportError != codeAccessMissing {
		t.Error("another key read the values")
	}
}

func mustKeys(t *testing.T) *secrets.Keyring {
	t.Helper()
	k, err := secrets.Load(t.TempDir(), discardLog())
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// The secrets of an https source never go to an http origin (RT-14, AK-L-348; review of stage
// 1a, S1): Target.Secure follows the source's own address, not the first of its sorted origins
// (http sorts before https), and a source that moves to https keeps no http origin it had.
func TestSecureFollowsTheSourceAddress(t *testing.T) {
	h := newHarness(t)
	src, err := h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindSingle), Name: ptr("Einzel"),
		URL: ptr("https://tv.example.invalid/live.ts"), Username: ptr("FAKE-u"), Password: ptr("FAKE-p")})
	if err != nil {
		t.Fatal(err)
	}
	// An http origin beside the https source, as an older state may have left it.
	h.exec(`INSERT INTO live_source_origins (source_id, origin, added_by, created_at) VALUES (?, 'http://cdn.example.invalid:80', 'admin', 0)`, src.ID)
	var channelID int64
	if err := h.db.Read.QueryRowContext(h.ctx, `SELECT channel_id FROM live_channel_streams WHERE source_id = ?`, src.ID).Scan(&channelID); err != nil {
		t.Fatal(err)
	}
	ts, err := h.svc.Targets(h.ctx, channelID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ts) != 1 || !ts[0].Secure {
		t.Fatalf("targets %v: the https source is not secure (origins %v)", ts, ts[0].Origins)
	}

	list := h.createURLSource("Liste", h.put("/l.m3u", m3u(streamBase, 3, nil)))
	if _, err := h.svc.UpdateSource(h.ctx, list.ID, model.LiveSourceWrite{Origins: &[]string{"http://cdn.example.invalid"}}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	_, err = h.svc.UpdateSource(h.ctx, list.ID, model.LiveSourceWrite{URL: ptr("https://list.example.invalid/l.m3u")}, ptr(0))
	var verr *model.ValidationError
	if !errors.As(err, &verr) || !slices.ContainsFunc(verr.Fields, func(f model.FieldError) bool { return f.Field == "origins" && f.Code == "http_origin" }) {
		t.Fatalf("https address with an http origin kept: %v, want origins:http_origin", err)
	}
}

// Creating, changing and deleting a source leave a WARN line each with the id, the site and what
// changed, never an address, a credential or a header value (SM-41; review of stage 1a, S7).
func TestSourceChangesAreLogged(t *testing.T) {
	var buf bytes.Buffer
	h := newHarness(t, func(_ *harness, o *Options) {
		o.Logger = slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	})
	src, err := h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("Protokoll"),
		URL: ptr("http://list.example.invalid/FAKE-path.m3u?token=FAKE-token"), Username: ptr("FAKE-user"), Password: ptr("FAKE-pass"),
		Headers: &[]model.LiveSourceHeader{{Name: "X-Token", Value: ptr("FAKE-header")}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.UpdateSource(h.ctx, src.ID, model.LiveSourceWrite{Origins: &[]string{"http://cdn.example.invalid"}}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.DeleteSource(h.ctx, src.ID, false, ptr(0)); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, msg := range []string{"live source created", "live source changed", "live source deleted"} {
		if !strings.Contains(out, `"msg":"`+msg+`"`) {
			t.Errorf("no line %q:\n%s", msg, out)
		}
	}
	if !strings.Contains(out, `"origins_changed":true`) || !strings.Contains(out, `"site":"http://list.example.invalid`) {
		t.Errorf("the change or the site is missing:\n%s", out)
	}
	if strings.Contains(out, "FAKE") {
		t.Errorf("a secret in the log:\n%s", out)
	}
}
