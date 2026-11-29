package catalog

import (
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// testLiveSource maps every code of the import onto the closed list of LiveSourceTest.error
// (contract 1.46.0): redirects and missing credentials keep their own codes, the rest folds.
func TestTestCodeIsClosed(t *testing.T) {
	allowed := map[string]bool{}
	for _, c := range []string{codeAuthRejected, codeUnreachable, codeTimeout, codeNotAPlaylist, codeTooLarge, "drm", codeLocalNotAllowed,
		codeHLSManifest, codeUnsupportedScheme, codeRedirectDowngrade, codeTooManyRedirects, codeAccessMissing} {
		allowed[c] = true
	}
	for in, want := range map[string]string{
		codeRedirectDowngrade: codeRedirectDowngrade, "https_downgrade": codeRedirectDowngrade, codeTooManyRedirects: codeTooManyRedirects,
		"redirect_limit": codeTooManyRedirects, "redirect_loop": codeTooManyRedirects, codeAccessMissing: codeAccessMissing,
		"unsupported": codeUnsupportedScheme, codeLineTooLong: codeTooLarge, codeTruncated: codeNotAPlaylist, "certificate": codeUnreachable,
		codeHTTPStatus: codeUnreachable, codeInterrupted: codeUnreachable, "anything new": codeUnreachable,
	} {
		got := testCode(in)
		if got != want || !allowed[got] {
			t.Errorf("testCode(%q) = %q, want %q", in, got, want)
		}
	}
}

// An existing source whose stored credentials cannot be opened (a backup without secrets) tests
// as access_missing without a fetch; new values in the request test as usual.
func TestTestSourceAccessMissing(t *testing.T) {
	h := newHarness(t)
	h.exec(`INSERT INTO live_sources (id, kind, name, url_enc, created_at, updated_at) VALUES (7, 'm3u_url', 'Ohne Zugang', 'v1:x', 1, 1)`)
	res, err := h.svc.TestSource(h.ctx, 7, model.LiveSourceWrite{})
	if err != nil || res.Result != "error" || res.Error != codeAccessMissing {
		t.Fatalf("test of a source without its credentials: %+v %v", res, err)
	}
	h.svc.lastTest = h.svc.lastTest.Add(-testInterval)
	u := h.put("/list.m3u", "#EXTM3U\n#EXTINF:-1,Fiktiv\nhttp://iptv.invalid/1.ts\n")
	res, err = h.svc.TestSource(h.ctx, 7, model.LiveSourceWrite{URL: &u})
	if err != nil || res.Result != "playlist" {
		t.Errorf("test with a new address: %+v %v", res, err)
	}
}
