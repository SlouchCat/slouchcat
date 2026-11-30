package api

import (
	"net/http"
	"strings"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// MaxBodyBytes caps request bodies (JSON endpoints take a few hundred bytes; the largest is the
// setup wizard), so a client cannot make the server buffer or decode megabytes.
const MaxBodyBytes = 64 << 10

// MaxBatchBodyBytes caps the bodies of the offline batch operations, which carry lists the
// contract bounds: up to 500 offline events of about 300 bytes (uploadOfflineEvents), 2000 held
// downloads (syncOffline) or 2000 download ids (checkOfflineRevocations).
const MaxBatchBodyBytes = 1 << 20

// MaxRestoreBodyBytes caps the upload of a backup to restore (restoreBackupUpload, A-4): the
// archive streams to the administration, which unpacks at most as much.
const MaxRestoreBodyBytes = model.MaxBackupBytes + 1<<20 // the archive plus the multipart framing and the passphrase

// MaxRadioOfferBodyBytes caps a draft of the radio offer (previewRadioOffer, applyRadioOffer,
// contract 1.28.0): steps with lists of up to 5000 station ids, such as the undo of «Nicht
// erreichbare entfernen».
const MaxRadioOfferBodyBytes = 1 << 20

// MaxImageUploadBodyBytes caps the upload of an image for a title (uploadItemImage, concept 15
// 7.5): the image plus the multipart framing; the handler refuses an image above
// model.MaxImageUploadBytes itself.
const MaxImageUploadBodyBytes = model.MaxImageUploadBytes + 1<<20

// MaxLiveUploadBodyBytes caps the upload of an M3U file for live TV (uploadLiveFile, concept 28
// 04 14.9): the raw file; the service refuses more than model.MaxLiveUploadBytes itself.
const MaxLiveUploadBodyBytes = model.MaxLiveUploadBytes + 1

// MaxLiveXMLTVUploadBodyBytes caps the upload of an XMLTV file (uploadLiveFile kind xmltv,
// concept 28 stage 2, 09 12): the raw file, packed or not; the service refuses more than
// model.MaxLiveXMLTVUploadBytes itself.
const MaxLiveXMLTVUploadBodyBytes = model.MaxLiveXMLTVUploadBytes + 1

// MaxLiveLogoBodyBytes caps the upload of a channel logo (uploadLiveChannelLogo, concept 28 stage
// 1b): the raw image; more than model.MaxLiveLogoBytes answers 413.
const MaxLiveLogoBodyBytes = model.MaxLiveLogoBytes + 1

// liveXMLTVUploadPath is the upload route of kind xmltv; its exact entry wins over the pattern
// liveUploadPath in bodyLimit.
const liveXMLTVUploadPath = "/admin/live/uploads/xmltv"

// largeBodies are the routes ("METHOD path") with a larger limit than MaxBodyBytes. A path
// segment in braces ("{id}") is a parameter and matches any one non-empty segment.
var largeBodies = map[string]int64{
	http.MethodPost + " " + BasePath + "/offline/events":            MaxBatchBodyBytes,
	http.MethodPost + " " + BasePath + "/offline/sync":              MaxBatchBodyBytes,
	http.MethodPost + " " + BasePath + "/offline/revocations":       MaxBatchBodyBytes,
	http.MethodPost + " " + BasePath + "/admin/backups/restore":     MaxRestoreBodyBytes,
	http.MethodPut + " " + BasePath + itemImageUploadPath:           MaxImageUploadBodyBytes,
	http.MethodPut + " " + BasePath + radioLogoUploadPath:           MaxImageUploadBodyBytes,
	http.MethodPost + " " + BasePath + "/admin/radio/offer/preview": MaxRadioOfferBodyBytes,
	http.MethodPost + " " + BasePath + "/admin/radio/offer/apply":   MaxRadioOfferBodyBytes,
	http.MethodPut + " " + BasePath + liveUploadPath:                MaxLiveUploadBodyBytes,
	http.MethodPut + " " + BasePath + liveXMLTVUploadPath:           MaxLiveXMLTVUploadBodyBytes,
	http.MethodPut + " " + BasePath + liveChannelLogoPath:           MaxLiveLogoBodyBytes,
}

// bodyLimit returns the larger limit of the route ("METHOD path") from largeBodies, 0 when it has
// none: an exact entry first, else every entry with parameters whose segments match.
func bodyLimit(route string) int64 {
	if n, ok := largeBodies[route]; ok {
		return n
	}
	var out int64
	for pattern, n := range largeBodies {
		if strings.Contains(pattern, "{") && routeMatches(pattern, route) {
			out = max(out, n)
		}
	}
	return out
}

// routeMatches reports whether route has the segments of pattern, a "{…}" segment standing for
// any one non-empty segment.
func routeMatches(pattern, route string) bool {
	ps, rs := strings.Split(pattern, "/"), strings.Split(route, "/")
	if len(ps) != len(rs) {
		return false
	}
	for i, p := range ps {
		if strings.HasPrefix(p, "{") && strings.HasSuffix(p, "}") {
			if rs[i] == "" {
				return false
			}
			continue
		}
		if p != rs[i] {
			return false
		}
	}
	return true
}

// MaxBody wraps every request body in http.MaxBytesReader with limit n, or the larger limit of the
// route in largeBodies (the offline batch routes, the backup upload, the image upload): reading
// past it fails with *http.MaxBytesError, which the JSON decoding of the strict server reports as
// 400.
func MaxBody(n int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, max(n, bodyLimit(r.Method+" "+r.URL.Path)))
			}
			next.ServeHTTP(w, r)
		})
	}
}
