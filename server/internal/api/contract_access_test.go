package api

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/playback"
	"github.com/slouchcat/slouchcat/server/internal/store/appq"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// Contract tests of M2 (plan 10.2 and the M2 design, section 5) for the operations that are not
// scoped: the registries below cover every `account`, `admin` and `public` operation of
// api/openapi.yaml, like profileRegistry covers the `scoped` ones, and TestContractCoversEveryOperation
// fails for an operation without an entry. The remaining tests change the data under a running
// fixture: rating overrides, guest revocation, library rights and profile languages.

// contractOp is one operation of the contract.
type contractOp struct{ contract, vis string }

// contractOperations returns operationId → operation for every operation of api/openapi.yaml.
func contractOperations(t *testing.T) map[string]contractOp {
	t.Helper()
	data, err := os.ReadFile("../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	doc := parseYAML(t, data)
	paths, _ := doc["paths"].(map[string]any)
	out := map[string]contractOp{}
	for path, item := range paths {
		ops, _ := item.(map[string]any)
		for _, method := range httpMethods {
			op, ok := ops[method].(map[string]any)
			if !ok {
				continue
			}
			id, _ := op["operationId"].(string)
			vis, _ := op["x-visibility"].(string)
			if id == "" {
				t.Errorf("%s %s: operation without operationId", method, path)
				continue
			}
			out[id] = contractOp{contract: strings.ToUpper(method) + " " + path, vis: vis}
		}
	}
	if len(out) == 0 {
		t.Fatal("no operations in api/openapi.yaml")
	}
	return out
}

// actor is a kind of caller of the account and admin registries.
type actor struct {
	name    string
	account func(f *vistest.Fixture) model.Account
	profile func(f *vistest.Fixture) model.Profile // active profile; zero = none chosen yet
	choose  func(f *vistest.Fixture) model.Profile // profile that selectProfile picks
}

var (
	actorPrimary = actor{name: "primary",
		account: func(f *vistest.Fixture) model.Account { return f.Account },
		profile: func(f *vistest.Fixture) model.Profile { return f.P18 },
		choose:  func(f *vistest.Fixture) model.Profile { return f.P12 }}
	actorNone = actor{name: "none",
		account: func(f *vistest.Fixture) model.Account { return f.Account },
		profile: func(*vistest.Fixture) model.Profile { return model.Profile{} },
		choose:  func(f *vistest.Fixture) model.Profile { return f.P12 }}
	actorGuest = actor{name: "guest",
		account: func(f *vistest.Fixture) model.Account { return f.Guest },
		profile: func(f *vistest.Fixture) model.Profile { return f.PG },
		choose:  func(f *vistest.Fixture) model.Profile { return f.PG18 }}
)

// accountCall is one call of the account registry; want maps an actor to the expected status.
// {profile} in path is the profile that selectProfile picks, or (fresh) a new profile of the
// actor's account that the call may change or delete.
type accountCall struct {
	contract, path, body string
	fresh                bool
	want                 map[string]int
}

func allWant(status int) map[string]int {
	return map[string]int{"primary": status, "none": status, "guest": status}
}

// accountRegistry covers every operation with x-visibility account. A session without a chosen
// profile may call all of them (never 403 profile_required); profile management then answers 403
// primary_profile_required, which is a different rule.
var accountRegistry = map[string]accountCall{
	"listAccountLibraries": {contract: "GET /libraries", path: "/libraries", want: allWant(http.StatusOK)},
	"getSession":           {contract: "GET /auth/session", path: "/auth/session", want: allWant(http.StatusOK)},
	"logout":               {contract: "POST /auth/logout", path: "/auth/logout", want: allWant(http.StatusNoContent)},
	"listMyProfiles":       {contract: "GET /auth/profiles", path: "/auth/profiles", want: allWant(http.StatusOK)},
	"selectProfile":        {contract: "POST /auth/profiles/{id}/select", path: "/auth/profiles/{profile}/select", body: `{}`, want: allWant(http.StatusOK)},
	"listProfiles": {contract: "GET /profiles", path: "/profiles",
		want: map[string]int{"primary": http.StatusOK, "none": http.StatusForbidden, "guest": http.StatusOK}},
	"createProfile": {contract: "POST /profiles", path: "/profiles", body: `{"name":"Registry"}`,
		want: map[string]int{"primary": http.StatusCreated, "none": http.StatusForbidden, "guest": http.StatusCreated}},
	"updateProfile": {contract: "PATCH /profiles/{id}", path: "/profiles/{profile}", body: `{"name":"Renamed","maxRating":6}`, fresh: true,
		want: map[string]int{"primary": http.StatusOK, "none": http.StatusForbidden, "guest": http.StatusOK}},
	"deleteProfile": {contract: "DELETE /profiles/{id}", path: "/profiles/{profile}", fresh: true,
		want: map[string]int{"primary": http.StatusNoContent, "none": http.StatusForbidden, "guest": http.StatusNoContent}},
	"setProfilePin": {contract: "PUT /profiles/{id}/pin", path: "/profiles/{profile}/pin", body: `{"pin":"4711"}`, fresh: true,
		want: map[string]int{"primary": http.StatusNoContent, "none": http.StatusForbidden, "guest": http.StatusNoContent}},
	"removeProfilePin": {contract: "DELETE /profiles/{id}/pin", path: "/profiles/{profile}/pin", fresh: true,
		want: map[string]int{"primary": http.StatusNoContent, "none": http.StatusForbidden, "guest": http.StatusNoContent}},
	"getWatchReport": {contract: "GET /profiles/{id}/watch-time", path: "/profiles/{profile}/watch-time?days=7",
		want: map[string]int{"primary": http.StatusOK, "none": http.StatusForbidden, "guest": http.StatusOK}},
	// M5: the offline PIN (AN-19) like the PIN, and the upload of offline events (O-5), which any
	// session of an account may send; an event of a profile outside the account is rejected (200).
	"setOfflinePin": {contract: "PUT /profiles/{id}/offline-pin", path: "/profiles/{profile}/offline-pin", body: `{"pin":"135790"}`, fresh: true,
		want: map[string]int{"primary": http.StatusNoContent, "none": http.StatusForbidden, "guest": http.StatusNoContent}},
	"removeOfflinePin": {contract: "DELETE /profiles/{id}/offline-pin", path: "/profiles/{profile}/offline-pin", fresh: true,
		want: map[string]int{"primary": http.StatusNoContent, "none": http.StatusForbidden, "guest": http.StatusNoContent}},
	"uploadOfflineEvents": {contract: "POST /offline/events", path: "/offline/events", want: allWant(http.StatusOK),
		body: `{"sentAt":"2026-10-20T18:00:00Z","events":[{"profileId":999999,"itemId":"` + fixtureFilm6 + `","playbackId":"01JC0000000000000000000009",` +
			`"positionMs":10000,"durationMs":7200000,"playedMs":10000,"seq":1,"state":"playing","clientTime":"2026-10-20T17:59:50Z"}]}`},
	// M8: the own account and the notification channels (TestContractChannels checks their rules).
	// A wrong current password is refused for every session of an account, with or without a
	// profile. The fixture's server has an e-mail server and a VAPID pair but no Telegram bot.
	"updateAccount": {contract: "PUT /auth/account", path: "/auth/account", body: `{"currentPassword":"wrong-password","email":"renamed@example.ch"}`,
		want: allWant(http.StatusUnauthorized)},
	"getMyChannels": {contract: "GET /me/channels", path: "/me/channels", want: allWant(http.StatusOK)},
	"updateMyChannel": {contract: "PUT /me/channels/{channel}", path: "/me/channels/email", body: `{"enabled":false,"events":["announcements"]}`,
		want: allWant(http.StatusOK)},
	"testMyChannel": {contract: "POST /me/channels/{channel}/test", path: "/me/channels/telegram/test",
		want: allWant(http.StatusUnprocessableEntity)},
	"createTelegramLink": {contract: "POST /me/channels/telegram/link", path: "/me/channels/telegram/link",
		want: allWant(http.StatusUnprocessableEntity)},
	"deleteTelegramLink": {contract: "DELETE /me/channels/telegram/link", path: "/me/channels/telegram/link", want: allWant(http.StatusNoContent)},
	"getPushPublicKey":   {contract: "GET /push/vapid-key", path: "/push/vapid-key", want: allWant(http.StatusOK)},
	"createPushSubscription": {contract: "POST /me/push-subscriptions", path: "/me/push-subscriptions",
		body: pushSubscriptionBody("https://push.example.test/send/abc"), want: allWant(http.StatusCreated)},
	"deletePushSubscription": {contract: "DELETE /me/push-subscriptions/{id}", path: "/me/push-subscriptions/9999", want: allWant(http.StatusNotFound)},
	// Concept 27 (ADR 0040): only an app session issues a pairing voucher, every browser session gets
	// 403 app_session_required (TestPairingVoucherRules checks the app side).
	"createPairingVoucher": {contract: "POST /account/pairing-vouchers", path: "/account/pairing-vouchers",
		body: `{"tvKey":"` + contractTVKey + `"}`, want: allWant(http.StatusForbidden)},
	// Concept 27, 4.5: «Meine Geräte» (TestMyDevices checks the sign-out's rules); an unknown device
	// is 404 for every session that may sign out.
	"listMyDevices": {contract: "GET /account/devices", path: "/account/devices", want: allWant(http.StatusOK)},
	"signOutMyDevice": {contract: "DELETE /account/devices/{deviceId}", path: "/account/devices/0123456789abcdef0123456789abcdef",
		want: allWant(http.StatusNotFound)},
}

// adminCall is one call of the admin registry; ownerStatus is the answer for an administrator with
// the primary profile (harmless bodies against unknown ids or invalid input). header replaces
// request headers, such as the content type of a multipart body. fresh runs the call against a
// fixture of its own, for a call that leaves state the others must not see.
type adminCall struct {
	contract, path, body string
	header               map[string]string
	ownerStatus          int
	fresh                bool
}

// ownerCall is one call of the owner registry (x-visibility owner, ADR 0014). ownerStatus is the
// answer for the owner with its primary profile; everybody else gets 403 owner_required, also a
// second administrator.
type ownerCall struct {
	contract, path, body string
	ownerStatus          int
}

// ownerRegistry covers every operation with x-visibility owner. It is deliberately in place before
// the first such operation exists: TestContractCoversEveryOperation reports an owner operation
// without an entry here, so the level cannot be used without being tested.
var ownerRegistry = map[string]ownerCall{
	// An id the fixture does not have: the owner reaches the service and gets 404, everybody else
	// is stopped by the middleware before the service ever sees the id.
	"setAccountRole": {contract: "PUT /admin/accounts/{id}/role", path: "/admin/accounts/9999/role",
		body: `{"role":"admin"}`, ownerStatus: http.StatusNotFound},
	// The guided wizard (concept 22, 3.5): the fixture was set up without one, so it counts as
	// finished; recording a step then is 409 setup_done and finishing again changes nothing.
	"getSetupProgress":    {contract: "GET /admin/setup", path: "/admin/setup", ownerStatus: http.StatusOK},
	"updateSetupProgress": {contract: "PUT /admin/setup", path: "/admin/setup", body: `{"trickplayDefault":true}`, ownerStatus: http.StatusConflict},
	"finishSetup":         {contract: "POST /admin/setup/finish", path: "/admin/setup/finish", ownerStatus: http.StatusOK},
}

// restoreUploadBody is a multipart body of restoreBackupUpload whose file is no backup.
const restoreUploadBody = "--registry\r\nContent-Disposition: form-data; name=\"file\"; filename=\"backup.tar.gz\"\r\n" +
	"Content-Type: application/octet-stream\r\n\r\nnot a backup\r\n--registry--\r\n"

// liveListUploadBody is a multipart body of createLiveSourceFile and updateLiveSourceFile: a name
// and a list with one invented channel.
const liveListUploadBody = "--registry\r\nContent-Disposition: form-data; name=\"name\"\r\n\r\nListe\r\n" +
	"--registry\r\nContent-Disposition: form-data; name=\"take\"\r\n\r\nall\r\n" +
	"--registry\r\nContent-Disposition: form-data; name=\"file\"; filename=\"liste.m3u\"\r\n" +
	"Content-Type: audio/x-mpegurl\r\n\r\n#EXTM3U\n#EXTINF:-1,Eins\nhttps://198.51.100.7/eins.ts\n\r\n--registry--\r\n"

const unknownItemID = "01J0000000000000000000XXXX"

var adminRegistry = map[string]adminCall{
	"listLibraries": {contract: "GET /admin/libraries", path: "/admin/libraries", ownerStatus: http.StatusOK},
	// M9 webhook integrations (I-8): the fixture has none, so every id is unknown.
	"listIntegrations": {contract: "GET /admin/integrations", path: "/admin/integrations", ownerStatus: http.StatusOK},
	"createIntegration": {contract: "POST /admin/integrations", path: "/admin/integrations",
		body: `{"name":"","kind":"radarr"}`, ownerStatus: http.StatusUnprocessableEntity},
	"deleteIntegration":     {contract: "DELETE /admin/integrations/{id}", path: "/admin/integrations/9999", ownerStatus: http.StatusNotFound},
	"renewIntegrationToken": {contract: "POST /admin/integrations/{id}/token", path: "/admin/integrations/9999/token", ownerStatus: http.StatusNotFound},
	"setIntegrationPathMap": {contract: "PUT /admin/integrations/{id}/path-map", path: "/admin/integrations/9999/path-map",
		body: `{"pathMap":[]}`, ownerStatus: http.StatusNotFound},
	"listIntegrationEvents": {contract: "GET /admin/integrations/{id}/events", path: "/admin/integrations/9999/events", ownerStatus: http.StatusNotFound},
	// Concept 25 (contract 1.41.0): the fixture has no Seerr, so the test, the refresh and the
	// instance decision are refused, an unknown account is 404 and «Wünsche aktiv» needs a test.
	// TestContractSeerr talks to a fake Seerr.
	"getSeerrSettings": {contract: "GET /admin/seerr", path: "/admin/seerr", ownerStatus: http.StatusOK},
	"updateSeerrSettings": {contract: "PUT /admin/seerr", path: "/admin/seerr", body: `{"url":"ftp://seerr.lan"}`,
		ownerStatus: http.StatusUnprocessableEntity},
	"testSeerrConnection": {contract: "POST /admin/seerr/test", path: "/admin/seerr/test", body: `{}`,
		ownerStatus: http.StatusUnprocessableEntity},
	"getSeerrStatus": {contract: "GET /admin/seerr/status", path: "/admin/seerr/status", ownerStatus: http.StatusOK},
	"confirmSeerrInstance": {contract: "POST /admin/seerr/instance", path: "/admin/seerr/instance", body: `{"action":"confirm"}`,
		ownerStatus: http.StatusConflict},
	"getWishMappings": {contract: "GET /admin/wishes/mappings", path: "/admin/wishes/mappings", ownerStatus: http.StatusOK},
	"listSeerrUsers":  {contract: "GET /admin/wishes/mappings/users", path: "/admin/wishes/mappings/users", ownerStatus: http.StatusOK},
	"refreshSeerrUsers": {contract: "POST /admin/wishes/mappings/users/refresh", path: "/admin/wishes/mappings/users/refresh",
		ownerStatus: http.StatusUnprocessableEntity},
	"setAccountWishMapping": {contract: "PUT /admin/wishes/mappings/accounts/{accountId}", path: "/admin/wishes/mappings/accounts/9999",
		body: `{"seerrUserId":null}`, ownerStatus: http.StatusNotFound},
	"provisionSeerrAccount": {contract: "POST /admin/wishes/accounts/{accountId}/provision", path: "/admin/wishes/accounts/9999/provision",
		ownerStatus: http.StatusUnprocessableEntity},
	"setSeerrPasswordMode": {contract: "PUT /admin/wishes/accounts/{accountId}/password", path: "/admin/wishes/accounts/9999/password",
		body: `{"mode":"next_login"}`, ownerStatus: http.StatusNotFound},
	"setAccountWishLimit": {contract: "PUT /admin/accounts/{id}/wish-limit", path: "/admin/accounts/9999/wish-limit",
		body: `{"mode":"unlimited"}`, ownerStatus: http.StatusNotFound},
	"provisionSeerrAccounts": {contract: "POST /admin/wishes/accounts/provision", path: "/admin/wishes/accounts/provision",
		ownerStatus: http.StatusUnprocessableEntity},
	"getWishSettings": {contract: "GET /admin/wishes/settings", path: "/admin/wishes/settings", ownerStatus: http.StatusOK},
	// Stage 2 (contract 1.41.0): no wish yet, no Seerr, no stored title outside the library;
	// TestContractWishes covers them with data.
	"listAdminWishes": {contract: "GET /admin/wishes", path: "/admin/wishes?state=open", ownerStatus: http.StatusOK},
	"syncWishesNow":   {contract: "POST /admin/seerr/sync", path: "/admin/seerr/sync", ownerStatus: http.StatusUnprocessableEntity},
	"retryWish":       {contract: "POST /admin/wishes/{id}/retry", path: "/admin/wishes/9999/retry", ownerStatus: http.StatusNotFound},
	"getAdminExternalTitleImage": {contract: "GET /admin/titles/{media}/{tmdbId}/images/{kind}/{size}",
		path: "/admin/titles/movie/603/images/poster/w200", ownerStatus: http.StatusNotFound},
	"setWishSettings": {contract: "PUT /admin/wishes/settings", path: "/admin/wishes/settings", body: `{"enabled":true}`,
		ownerStatus: http.StatusConflict},
	// Stage 4 (contract 1.41.0): no Seerr and no wish in the fixture; TestContractWishesStage4
	// covers them with a fake Seerr.
	"approveWish": {contract: "POST /admin/wishes/{id}/approve", path: "/admin/wishes/9999/approve", ownerStatus: http.StatusNotFound},
	"declineWish": {contract: "POST /admin/wishes/{id}/decline", path: "/admin/wishes/9999/decline", ownerStatus: http.StatusNotFound},
	"importSeerrRequests": {contract: "POST /admin/wishes/mappings/import", path: "/admin/wishes/mappings/import", body: `{}`,
		ownerStatus: http.StatusUnprocessableEntity},
	"countSeerrRequests": {contract: "GET /admin/wishes/mappings/users/{seerrUserId}/requests/count",
		path: "/admin/wishes/mappings/users/7/requests/count", ownerStatus: http.StatusUnprocessableEntity},
	"getArrStatus":      {contract: "GET /admin/seerr/arr", path: "/admin/seerr/arr", ownerStatus: http.StatusOK},
	"updateArrSettings": {contract: "PUT /admin/seerr/arr", path: "/admin/seerr/arr", body: `{"radarrUrl":"ftp://radarr.lan"}`, ownerStatus: http.StatusUnprocessableEntity},
	"testArrConnection": {contract: "POST /admin/seerr/arr/test", path: "/admin/seerr/arr/test", body: `{"service":"radarr"}`,
		ownerStatus: http.StatusUnprocessableEntity},
	"setProfileTagName": {contract: "PUT /admin/wishes/profiles/{profileId}/tag", path: "/admin/wishes/profiles/9999/tag",
		body: `{"name":"sc-x"}`, ownerStatus: http.StatusNotFound},
	"getSeerrWebhookSetup": {contract: "GET /admin/seerr/webhook", path: "/admin/seerr/webhook", ownerStatus: http.StatusOK},
	"createLibrary":        {contract: "POST /admin/libraries", path: "/admin/libraries", body: `{"name":"","kind":"video","roots":[]}`, ownerStatus: http.StatusUnprocessableEntity},
	// Idea 02, the folder browser: the fixture has no browsable root, so the list is empty and
	// every id is unknown -- the same 404 a path outside the roots gets.
	"listBrowseRoots": {contract: "GET /admin/fs/roots", path: "/admin/fs/roots", ownerStatus: http.StatusOK},
	"browseServerPaths": {contract: "POST /admin/fs/browse", path: "/admin/fs/browse",
		body: `{"rootId":"does-not-exist"}`, ownerStatus: http.StatusNotFound},
	"getLibrary": {contract: "GET /admin/libraries/{id}", path: "/admin/libraries/777", ownerStatus: http.StatusNotFound},
	// Concept 24 4.3: the fixture has no library 777.
	"saveLibrary": {contract: "PUT /admin/libraries/{id}", path: "/admin/libraries/777",
		body: `{"revision":"0","name":"X","roots":[],"removeRoots":[]}`, ownerStatus: http.StatusNotFound},
	"scanLibrary":           {contract: "POST /admin/libraries/{id}/scan", path: "/admin/libraries/777/scan", ownerStatus: http.StatusNotFound},
	"acceptLibraryLoss":     {contract: "POST /admin/libraries/{id}/accept-loss", path: "/admin/libraries/777/accept-loss", ownerStatus: http.StatusNotFound},
	"listMetadataProviders": {contract: "GET /admin/metadata/providers", path: "/admin/metadata/providers", ownerStatus: http.StatusOK},
	// Concept 10 (ADR 0018): the metadata settings and the apply run per folder (concept 24); the
	// fake metadata service records nothing.
	"getMetadataSettings": {contract: "GET /admin/settings/metadata", path: "/admin/settings/metadata", ownerStatus: http.StatusOK},
	"updateMetadataSettings": {contract: "PUT /admin/settings/metadata", path: "/admin/settings/metadata", ownerStatus: http.StatusOK,
		body: `{"textLangs":["de","en"],"imageLangs":{"poster":["de","en",""],"backdrop":["","de","en"],"logo":["de","en"]},"imageKinds":["logo"],"imageMinWidth":{"poster":500,"backdrop":1280},"imageByVote":true,"localImages":true,"ratingCountry":"DE","tmdbIncludeAdult":false,"fanartEnabled":false}`},
	"applyMetadata": {contract: "POST /admin/metadata/apply", path: "/admin/metadata/apply", body: `{"what":["texts"]}`, ownerStatus: http.StatusAccepted},
	// Concept 20 P-9: unknown titles; the removed list of the fixture is empty.
	"getItemDeletion": {contract: "GET /admin/items/{id}/deletion", path: "/admin/items/" + unknownItemID + "/deletion", ownerStatus: http.StatusNotFound},
	"deleteItem": {contract: "POST /admin/items/{id}/deletion", path: "/admin/items/" + unknownItemID + "/deletion",
		body: `{"mode":"library","expectedFiles":{"count":0,"hash":"00000000000000000000000000000000"}}`, ownerStatus: http.StatusNotFound},
	"listRemovedItems":   {contract: "GET /admin/maintenance/removed", path: "/admin/maintenance/removed", ownerStatus: http.StatusOK},
	"restoreRemovedItem": {contract: "POST /admin/maintenance/removed/{id}/restore", path: "/admin/maintenance/removed/" + unknownItemID + "/restore", ownerStatus: http.StatusNotFound},
	// Concept 20 P-8: the fixture has no library 777.
	"deleteLibrary": {contract: "POST /admin/libraries/{id}/deletion", path: "/admin/libraries/777/deletion",
		body: `{"confirmName":"Filme"}`, ownerStatus: http.StatusNotFound},
	"listInvitations":     {contract: "GET /admin/invitations", path: "/admin/invitations", ownerStatus: http.StatusOK},
	"createInvitation":    {contract: "POST /admin/invitations", path: "/admin/invitations", body: `{"maxRating":6,"allLibraries":true}`, ownerStatus: http.StatusCreated},
	"revokeInvitation":    {contract: "DELETE /admin/invitations/{id}", path: "/admin/invitations/9999", ownerStatus: http.StatusNotFound},
	"updateAccountAccess": {contract: "PATCH /admin/accounts/{id}", path: "/admin/accounts/9999", body: `{"maxRating":6}`, ownerStatus: http.StatusNotFound},
	"deleteAccount":       {contract: "DELETE /admin/accounts/{id}", path: "/admin/accounts/9999", ownerStatus: http.StatusNotFound},
	"setItemRating":       {contract: "PUT /admin/items/{id}/rating", path: "/admin/items/" + unknownItemID + "/rating", body: `{"rating":12}`, ownerStatus: http.StatusNotFound},
	// M3: requests against fixture titles that leave the fixture unchanged (the fake metadata and
	// library services of the contract fixture record nothing).
	"cancelLibraryScan": {contract: "DELETE /admin/libraries/{id}/scan", path: "/admin/libraries/777/scan", ownerStatus: http.StatusNotFound},
	"getAdminItem":      {contract: "GET /admin/items/{id}", path: "/admin/items/" + fixtureFilm6, ownerStatus: http.StatusOK},
	"setItemMatch": {contract: "PUT /admin/items/{id}/match", path: "/admin/items/" + fixtureFilm6 + "/match",
		body: `{"provider":"tmdb","providerId":"603"}`, ownerStatus: http.StatusAccepted},
	"refreshItem": {contract: "POST /admin/items/{id}/refresh", path: "/admin/items/" + fixtureFilm6 + "/refresh", ownerStatus: http.StatusAccepted},
	"createItemTrailer": {contract: "POST /admin/items/{id}/trailers", path: "/admin/items/" + fixtureFilm6 + "/trailers",
		body: `{"lang":"de","url":"https://youtu.be/dQw4w9WgXcQ"}`, ownerStatus: http.StatusCreated},
	"deleteItemTrailer": {contract: "DELETE /admin/items/{id}/trailers/{trailerId}", path: "/admin/items/" + fixtureFilm6 + "/trailers/999", ownerStatus: http.StatusNotFound},
	// Concept 10 step 5: the image choice per title (the contract fake answers two candidates,
	// accepts every choice and knows no local file for the preview).
	"listItemImageCandidates": {contract: "GET /admin/items/{id}/image-candidates", path: "/admin/items/" + fixtureFilm6 + "/image-candidates?kind=poster",
		ownerStatus: http.StatusOK},
	"getItemImageCandidatePreview": {contract: "GET /admin/items/{id}/image-candidates/preview",
		path: "/admin/items/" + fixtureFilm6 + "/image-candidates/preview?source=file%3AFilm%2Fposter.jpg%3F1-1", ownerStatus: http.StatusNotFound},
	"setItemImage": {contract: "PUT /admin/items/{id}/images/{kind}", path: "/admin/items/" + fixtureFilm6 + "/images/poster",
		body: `{"provider":"tmdb","source":"/p.jpg"}`, ownerStatus: http.StatusOK},
	"clearItemImage": {contract: "DELETE /admin/items/{id}/images/{kind}", path: "/admin/items/" + fixtureFilm6 + "/images/poster", ownerStatus: http.StatusOK},
	// Concept 15 7.5: the upload (binary handler; the contract fake takes a JPEG by its first bytes).
	"uploadItemImage": {contract: "PUT /admin/items/{id}/images/{kind}/upload", path: "/admin/items/" + fixtureFilm6 + "/images/poster/upload",
		body: uploadImageBody("poster.jpg", "\xff\xd8\xff\xe0 a JPEG for the fake"), header: map[string]string{"Content-Type": uploadImageContentType},
		ownerStatus: http.StatusOK},
	// Concept 13 11.7: the original language by hand (the contract fake accepts every value).
	"setItemOriginalLanguage": {contract: "PUT /admin/items/{id}/original-language", path: "/admin/items/" + fixtureFilm6 + "/original-language",
		body: `{"language":"ja"}`, ownerStatus: http.StatusOK},
	// Concept 15 7.5: the metadata editor writes the database, so the registry asks for an unknown
	// title (TestItemMetadataOverHTTP covers 200, 404 and 422); the genre list leaves it unchanged.
	"updateItemMetadata": {contract: "PATCH /admin/items/{id}/metadata", path: "/admin/items/" + unknownItemID + "/metadata",
		body: `{"title":"Neu"}`, ownerStatus: http.StatusNotFound},
	"listAdminGenres": {contract: "GET /admin/genres", path: "/admin/genres", ownerStatus: http.StatusOK},
	// Concept 19 D5.4: «Reihe bearbeiten» writes the database, so the registry asks for an unknown
	// series (TestAudioSeriesOverHTTP covers 200, 404 and 422).
	"updateAudioSeries": {contract: "PATCH /admin/audio-series/{seriesId}", path: "/admin/audio-series/" + unknownItemID,
		body: `{"name":"Neu"}`, ownerStatus: http.StatusNotFound},
	"setItemsRating": {contract: "POST /admin/items/rating", path: "/admin/items/rating",
		body: `{"itemIds":["` + unknownItemID + `"],"rating":12}`, ownerStatus: http.StatusOK},
	"searchMetadata": {contract: "GET /admin/metadata/search", path: "/admin/metadata/search?provider=tvdb&kind=series&query=Show",
		ownerStatus: http.StatusUnprocessableEntity},
	// Concept 19 D6 (contract 1.26.0): the match preview (a film is no audiobook) and the page
	// «Hörbücher: Quellen»; TestBookSourcesOverHTTP covers the answers.
	"getMatchPreview": {contract: "GET /admin/items/{id}/match/preview",
		path: "/admin/items/" + fixtureFilm6 + "/match/preview?provider=audible&providerId=B0TEST0001", ownerStatus: http.StatusUnprocessableEntity},
	"getAudiobookSources": {contract: "GET /admin/metadata/audiobooks", path: "/admin/metadata/audiobooks", ownerStatus: http.StatusOK},
	"updateAudiobookSources": {contract: "PATCH /admin/metadata/audiobooks", path: "/admin/metadata/audiobooks",
		body: `{"tolerancePercent":3}`, ownerStatus: http.StatusOK},
	"matchAllAudiobooks":    {contract: "POST /admin/metadata/audiobooks/match-all", path: "/admin/metadata/audiobooks/match-all", ownerStatus: http.StatusAccepted},
	"listAudiobookReview":   {contract: "GET /admin/metadata/audiobooks/review", path: "/admin/metadata/audiobooks/review", ownerStatus: http.StatusOK},
	"listMaintenanceIssues": {contract: "GET /admin/maintenance/issues", path: "/admin/maintenance/issues?kind=unrated", ownerStatus: http.StatusOK},
	"listDuplicates":        {contract: "GET /admin/maintenance/duplicates", path: "/admin/maintenance/duplicates", ownerStatus: http.StatusOK},
	"mergeItems": {contract: "POST /admin/maintenance/merge", path: "/admin/maintenance/merge",
		body: `{"targetId":"` + fixtureFilm6 + `","sourceIds":["` + fixtureSeries + `"]}`, ownerStatus: http.StatusUnprocessableEntity},
	"cleanupItems": {contract: "POST /admin/maintenance/cleanup", path: "/admin/maintenance/cleanup",
		body: `{"itemIds":["` + fixtureFilm6 + `"]}`, ownerStatus: http.StatusOK},
	// ADR 0023: the fixture has no deleted title with a live copy, so no pair is listed and a
	// requested one is skipped.
	"listRelinkPairs": {contract: "GET /admin/maintenance/relink", path: "/admin/maintenance/relink", ownerStatus: http.StatusOK},
	"relinkItems": {contract: "POST /admin/maintenance/relink", path: "/admin/maintenance/relink",
		body: `{"pairs":[{"deletedId":"` + fixtureFilm6 + `","liveId":"` + fixtureSeries + `"}]}`, ownerStatus: http.StatusOK},
	// M4: device and stream overviews (W-6, W-7).
	"listDevices":  {contract: "GET /admin/devices", path: "/admin/devices", ownerStatus: http.StatusOK},
	"deleteDevice": {contract: "DELETE /admin/devices/{id}", path: "/admin/devices/zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz", ownerStatus: http.StatusNotFound},
	"listStreams":  {contract: "GET /admin/streams", path: "/admin/streams", ownerStatus: http.StatusOK},
	"stopStream":   {contract: "DELETE /admin/streams/{id}", path: "/admin/streams/01JZZZZZZZZZZZZZZZZZZZZZZZ", ownerStatus: http.StatusNotFound},
	// M6: library settings and podcast subscriptions; requests that leave the fixture unchanged
	// (TestContractAudioAdmin changes it).
	"updateLibrary":  {contract: "PATCH /admin/libraries/{id}", path: "/admin/libraries/777", body: `{"name":"Neu"}`, ownerStatus: http.StatusNotFound},
	"listPodcasts":   {contract: "GET /admin/podcasts", path: "/admin/podcasts", ownerStatus: http.StatusOK},
	"createPodcast":  {contract: "POST /admin/podcasts", path: "/admin/podcasts", body: `{"libraryId":777,"feedUrl":"http://127.0.0.1:9/feed.xml"}`, ownerStatus: http.StatusUnprocessableEntity},
	"deletePodcast":  {contract: "DELETE /admin/podcasts/{id}", path: "/admin/podcasts/" + unknownItemID, ownerStatus: http.StatusNotFound},
	"refreshPodcast": {contract: "POST /admin/podcasts/{id}/refresh", path: "/admin/podcasts/" + unknownItemID + "/refresh", ownerStatus: http.StatusNotFound},
	// Stored podcast episodes (concept 19 part A, contract 1.27.0): unknown podcasts and libraries.
	"updatePodcast": {contract: "PATCH /admin/podcasts/{id}", path: "/admin/podcasts/" + unknownItemID, body: `{"mode":"link"}`, ownerStatus: http.StatusNotFound},
	"downloadPodcastEpisodes": {contract: "POST /admin/podcasts/{id}/download", path: "/admin/podcasts/" + unknownItemID + "/download",
		ownerStatus: http.StatusNotFound},
	"estimatePodcastDownloads": {contract: "POST /admin/libraries/{id}/podcast-downloads/estimate", path: "/admin/libraries/777/podcast-downloads/estimate",
		body: `{"mode":"save","scope":"all"}`, ownerStatus: http.StatusNotFound},
	// The page «Podcast» and the section «Downloads» (concept 19 part A, contract 1.29.0).
	"getPodcast": {contract: "GET /admin/podcasts/{id}", path: "/admin/podcasts/" + unknownItemID, ownerStatus: http.StatusNotFound},
	"listAdminPodcastEpisodes": {contract: "GET /admin/podcasts/{id}/episodes", path: "/admin/podcasts/" + unknownItemID + "/episodes",
		ownerStatus: http.StatusNotFound},
	"cancelPodcastDownload": {contract: "DELETE /admin/podcasts/{id}/episodes/{episodeId}/download",
		path: "/admin/podcasts/" + unknownItemID + "/episodes/" + unknownItemID + "/download", ownerStatus: http.StatusNotFound},
	"listPodcastDownloads": {contract: "GET /admin/podcasts/downloads", path: "/admin/podcasts/downloads", ownerStatus: http.StatusOK},
	// M7 curation (stream B1; the Trakt entries belong to stream B2). Unknown ids answer 404,
	// refused input 422.
	// User picks of concept 18 part B (ADR 0028): the list, removing all picks of a title, and the
	// retention (out of range 422).
	"listAdminUserPicks":  {contract: "GET /admin/picks", path: "/admin/picks", ownerStatus: http.StatusOK},
	"removeAdminUserPick": {contract: "DELETE /admin/picks/{itemId}", path: "/admin/picks/" + unknownItemID, ownerStatus: http.StatusNotFound},
	"getPicksSettings":    {contract: "GET /admin/picks/settings", path: "/admin/picks/settings", ownerStatus: http.StatusOK},
	"updatePicksSettings": {contract: "PUT /admin/picks/settings", path: "/admin/picks/settings", body: `{"retentionDays":6}`, ownerStatus: http.StatusUnprocessableEntity},
	"searchAdminItems":    {contract: "GET /admin/items/search", path: "/admin/items/search?q=Fi", ownerStatus: http.StatusOK},
	"listCollections":     {contract: "GET /admin/collections", path: "/admin/collections", ownerStatus: http.StatusOK},
	"createCollection":    {contract: "POST /admin/collections", path: "/admin/collections", body: `{"name":"Registry"}`, ownerStatus: http.StatusCreated},
	"getAdminCollection":  {contract: "GET /admin/collections/{id}", path: "/admin/collections/" + unknownItemID, ownerStatus: http.StatusNotFound},
	"updateCollection":    {contract: "PATCH /admin/collections/{id}", path: "/admin/collections/" + unknownItemID, body: `{"name":"Neu"}`, ownerStatus: http.StatusNotFound},
	"deleteCollection":    {contract: "DELETE /admin/collections/{id}", path: "/admin/collections/" + unknownItemID, ownerStatus: http.StatusNotFound},
	"setCollectionItems":  {contract: "PUT /admin/collections/{id}/items", path: "/admin/collections/" + unknownItemID + "/items", body: `{"itemIds":[]}`, ownerStatus: http.StatusNotFound},
	"getHomeRows":         {contract: "GET /admin/home-rows", path: "/admin/home-rows", ownerStatus: http.StatusOK},
	"setHomeRows": {contract: "PUT /admin/home-rows", path: "/admin/home-rows", ownerStatus: http.StatusOK,
		body: `[{"id":"spotlight","key":"spotlight","position":0,"hidden":false}]`},
	// Concept 21 P-11: «Meine Medien»; TestContractMyMedia checks order, hiding and the delivery.
	"getMyMedia": {contract: "GET /admin/my-media", path: "/admin/my-media", ownerStatus: http.StatusOK},
	"setMyMedia": {contract: "PUT /admin/my-media", path: "/admin/my-media", ownerStatus: http.StatusOK,
		body: `[{"id":"radio","key":"radio","position":0,"hideSidebar":false,"hideHome":false,"count":0}]`},
	"getTraktStatus": {contract: "GET /admin/trakt", path: "/admin/trakt", ownerStatus: http.StatusOK},
	// M11 spotlight: the fixture's list has no entry 4242, and it has no Trakt client id (422
	// provider_not_configured).
	"getSpotlightConfig": {contract: "GET /admin/spotlight", path: "/admin/spotlight", ownerStatus: http.StatusOK},
	"setSpotlightConfig": {contract: "PUT /admin/spotlight", path: "/admin/spotlight", ownerStatus: http.StatusOK,
		body: `{"enabled":true,"listKey":"trending","media":"both","itemCount":20,"minHits":5,"intervalHours":24}`},
	"getSpotlightEntries": {contract: "GET /admin/spotlight/entries", path: "/admin/spotlight/entries", ownerStatus: http.StatusOK},
	"setSpotlightEntryOverride": {contract: "PATCH /admin/spotlight/entries/{media}/{tmdbId}", path: "/admin/spotlight/entries/movie/4242",
		body: `{"hidden":true}`, ownerStatus: http.StatusNotFound},
	"refreshSpotlight": {contract: "POST /admin/spotlight/refresh", path: "/admin/spotlight/refresh", ownerStatus: http.StatusUnprocessableEntity},
	// M11 step 5b: the binary image route of the administration; an unknown title answers 404
	// (TestContractAdminItemImage serves real images).
	"getAdminItemImage": {contract: "GET /admin/items/{id}/images/{kind}/{size}", path: "/admin/items/" + unknownItemID + "/images/poster/w200",
		ownerStatus: http.StatusNotFound},
	// M8 administration: jobs 9999 do not exist; the fixture has no e-mail server (422
	// email_not_configured), checks a mock manifest and writes backups into a temporary directory.
	"getSystemInfo": {contract: "GET /admin/system", path: "/admin/system", ownerStatus: http.StatusOK},
	"getDashboard":  {contract: "GET /admin/dashboard", path: "/admin/dashboard", ownerStatus: http.StatusOK},
	// Concept 22 stage 3 (contract 1.36.0): closing the one-time hint is idempotent (204 again).
	"dismissMinimumAgeNotice": {contract: "DELETE /admin/dashboard/minimum-age-notice", path: "/admin/dashboard/minimum-age-notice",
		ownerStatus: http.StatusNoContent},
	"retryJob":  {contract: "POST /admin/jobs/{id}/retry", path: "/admin/jobs/9999/retry", ownerStatus: http.StatusNotFound},
	"cancelJob": {contract: "DELETE /admin/jobs/{id}", path: "/admin/jobs/9999", ownerStatus: http.StatusNotFound},
	// Concept 20 P-6 (contract 1.31.0): the bulk actions on failed runs; the fixture has none
	// (TestFailedJobsOverHTTP covers the counts, the type filter and the pages).
	"retryFailedJobs":   {contract: "POST /admin/jobs/failed/retry", path: "/admin/jobs/failed/retry", ownerStatus: http.StatusOK},
	"dismissFailedJobs": {contract: "DELETE /admin/jobs/failed", path: "/admin/jobs/failed", ownerStatus: http.StatusOK},
	// Concept 09: the page "Hintergrundjobs"; the fixture's registry knows download.prepare and
	// notify.deliver (event types) and the schedule types of package metadata; nobody.home does
	// not exist (404). updateJobTypeWindow is concept 15, 4.3 (TestJobTypeWindowOverHTTP covers
	// 200, 409 and 422).
	"listJobTypes":        {contract: "GET /admin/job-types", path: "/admin/job-types", ownerStatus: http.StatusOK},
	"listJobRuns":         {contract: "GET /admin/jobs", path: "/admin/jobs?type=download.prepare&state=queued", ownerStatus: http.StatusOK},
	"runJobType":          {contract: "POST /admin/job-types/{type}/run", path: "/admin/job-types/nobody.home/run", ownerStatus: http.StatusNotFound},
	"pauseJobType":        {contract: "POST /admin/job-types/{type}/pause", path: "/admin/job-types/nobody.home/pause", ownerStatus: http.StatusNotFound},
	"resumeJobType":       {contract: "POST /admin/job-types/{type}/resume", path: "/admin/job-types/nobody.home/resume", ownerStatus: http.StatusNotFound},
	"updateJobSchedule":   {contract: "PATCH /admin/job-types/{type}/schedule", path: "/admin/job-types/nobody.home/schedule", body: `{"enabled":true}`, ownerStatus: http.StatusNotFound},
	"cancelJobRuns":       {contract: "DELETE /admin/job-types/{type}/runs", path: "/admin/job-types/nobody.home/runs", ownerStatus: http.StatusNotFound},
	"updateJobTypeWindow": {contract: "PUT /admin/job-types/{type}/window", path: "/admin/job-types/nobody.home/window", body: `{"clearWindow":true}`, ownerStatus: http.StatusNotFound},
	"getAdminSettings":    {contract: "GET /admin/settings", path: "/admin/settings", ownerStatus: http.StatusOK},
	"updateAdminSettings": {contract: "PUT /admin/settings", path: "/admin/settings", body: `{"updateCheckEnabled":true}`, ownerStatus: http.StatusOK},
	"sendTestEmail":       {contract: "POST /admin/settings/email/test", path: "/admin/settings/email/test", body: `{}`, ownerStatus: http.StatusUnprocessableEntity},
	"rotatePushKeys":      {contract: "POST /admin/settings/push/rotate", path: "/admin/settings/push/rotate", ownerStatus: http.StatusOK},
	"checkProviderKey":    {contract: "POST /admin/settings/keys/{provider}/check", path: "/admin/settings/keys/tmdb/check", ownerStatus: http.StatusOK}, // concept 20 P-12, TestCheckProviderKeyOverHTTP
	"listBackups":         {contract: "GET /admin/backups", path: "/admin/backups", ownerStatus: http.StatusOK},
	"createBackup":        {contract: "POST /admin/backups", path: "/admin/backups", body: `{"includeSecrets":false}`, ownerStatus: http.StatusCreated},
	"downloadBackup": {contract: "GET /admin/backups/{name}/download", path: "/admin/backups/missing.tar.gz/download",
		ownerStatus: http.StatusNotFound},
	"deleteBackup": {contract: "DELETE /admin/backups/{name}", path: "/admin/backups/missing.tar.gz", ownerStatus: http.StatusNotFound},
	"restoreBackupUpload": {contract: "POST /admin/backups/restore", path: "/admin/backups/restore", body: restoreUploadBody,
		header: map[string]string{"Content-Type": "multipart/form-data; boundary=registry"}, ownerStatus: http.StatusUnprocessableEntity},
	"restoreBackup": {contract: "POST /admin/backups/{name}/restore", path: "/admin/backups/missing.tar.gz/restore", body: `{}`,
		ownerStatus: http.StatusNotFound},
	// Concept 11: the fixture's restart function is a fake (profileFixture.restarts). Its own
	// fixture, because the scheduled restart makes the restores answer restart_pending.
	"restartServer":  {contract: "POST /admin/server/restart", path: "/admin/server/restart", ownerStatus: http.StatusAccepted, fresh: true},
	"getUpdateState": {contract: "GET /admin/update", path: "/admin/update", ownerStatus: http.StatusOK},
	"checkForUpdate": {contract: "POST /admin/update/check", path: "/admin/update/check", ownerStatus: http.StatusOK},
	// Concept 15 P-8 (ADR 0024): the fixture has no updater companion, so the install answers 503
	// and the status idle; TestUpdateInstallOverHTTP talks to a fake companion.
	"installUpdate":          {contract: "POST /admin/update/install", path: "/admin/update/install", ownerStatus: http.StatusServiceUnavailable},
	"getUpdateInstallStatus": {contract: "GET /admin/update/status", path: "/admin/update/status", ownerStatus: http.StatusOK},
	"listAccounts":           {contract: "GET /admin/accounts", path: "/admin/accounts", ownerStatus: http.StatusOK},
	"getStats":               {contract: "GET /admin/stats", path: "/admin/stats?days=7", ownerStatus: http.StatusOK},
	"listAnnouncements":      {contract: "GET /admin/announcements", path: "/admin/announcements", ownerStatus: http.StatusOK},
	"createAnnouncement":     {contract: "POST /admin/announcements", path: "/admin/announcements", body: `{"title":"Hallo","body":"Text"}`, ownerStatus: http.StatusCreated},
	"updateAnnouncement":     {contract: "PUT /admin/announcements/{id}", path: "/admin/announcements/9999", body: `{"title":"Hallo","body":"Text"}`, ownerStatus: http.StatusNotFound},
	"deleteAnnouncement":     {contract: "DELETE /admin/announcements/{id}", path: "/admin/announcements/9999", ownerStatus: http.StatusNotFound},
	"publishAnnouncement":    {contract: "POST /admin/announcements/{id}/publish", path: "/admin/announcements/9999/publish", ownerStatus: http.StatusNotFound},
	// Webradio (concept 16 stage 1, contract 1.17.0): the real radio service of the fixture on the
	// stations of vistest.AddRadio. The administration sees the demarked station; ids it does not
	// have answer 404; the fixture stations have no logo. The body of an administration of 1.26 with
	// countries is TestRadioConfigIgnoresTheOldCountries.
	"getRadioConfig": {contract: "GET /admin/radio/config", path: "/admin/radio/config", ownerStatus: http.StatusOK},
	"updateRadioConfig": {contract: "PATCH /admin/radio/config", path: "/admin/radio/config", body: `{"graceSeconds":120}`,
		ownerStatus: http.StatusOK},
	"getRadioCatalog":  {contract: "GET /admin/radio/catalog", path: "/admin/radio/catalog", ownerStatus: http.StatusOK},
	"syncRadioCatalog": {contract: "POST /admin/radio/catalog/sync", path: "/admin/radio/catalog/sync", ownerStatus: http.StatusAccepted},
	"listAdminRadioStations": {contract: "GET /admin/radio/stations", path: "/admin/radio/stations?offered=false&state=noLogo&sort=name",
		ownerStatus: http.StatusOK},
	"getAdminRadioStation": {contract: "GET /admin/radio/stations/{stationId}", path: "/admin/radio/stations/" + radioHidden,
		ownerStatus: http.StatusOK},
	"updateAdminRadioStation": {contract: "PATCH /admin/radio/stations/{stationId}", path: "/admin/radio/stations/9999",
		body: `{"recommended":true,"region":null}`, ownerStatus: http.StatusNotFound},
	"probeRadioStation": {contract: "POST /admin/radio/stations/{stationId}/probe", path: "/admin/radio/stations/9999/probe",
		body: `{}`, ownerStatus: http.StatusNotFound},
	"uploadRadioStationLogo": {contract: "PUT /admin/radio/stations/{stationId}/logo", path: "/admin/radio/stations/9999/logo",
		body: uploadImageBody("logo.png", "\x89PNG a PNG for the fake"), header: map[string]string{"Content-Type": uploadImageContentType},
		ownerStatus: http.StatusNotFound},
	"deleteRadioStationLogo": {contract: "DELETE /admin/radio/stations/{stationId}/logo", path: "/admin/radio/stations/9999/logo",
		ownerStatus: http.StatusNotFound},
	"getAdminRadioImage": {contract: "GET /admin/radio/images/{id}/{kind}/{size}", path: "/admin/radio/images/" + radioHidden + "/logo/w96",
		ownerStatus: http.StatusNotFound},
	"listRadioRelays": {contract: "GET /admin/radio/relays", path: "/admin/radio/relays", ownerStatus: http.StatusOK},
	"stopRadioListener": {contract: "DELETE /admin/radio/listeners/{listenId}", path: "/admin/radio/listeners/" + radioDummyListen,
		ownerStatus: http.StatusNotFound},
	// Concept 16 stage 2 (contract 1.19.0): an own station in the local network is refused (F-15),
	// so the call creates nothing; an unknown station answers 404; a rule with an unknown value 422.
	"createRadioStation": {contract: "POST /admin/radio/stations", path: "/admin/radio/stations",
		body: `{"name":"Lokal","streamUrl":"http://192.168.1.10:8000/stream"}`, ownerStatus: http.StatusUnprocessableEntity},
	"deleteRadioStation": {contract: "DELETE /admin/radio/stations/{stationId}", path: "/admin/radio/stations/9999",
		ownerStatus: http.StatusNotFound},
	// Concept 19 part B (contract 1.28.0): the offer. The preview stores nothing; the apply of version
	// 0 (the fixture's) runs on a fresh fixture because it stores the offer.
	// Live TV (concept 31 package 1, contract 1.58.0): the real live service. Since contract 1.59.0
	// adding an address probes it (section 9.1); a local address is refused before any fetch, so
	// nothing is dialled. It runs on a fixture of its own, so the channel list of the other tests
	// stays empty; an unknown source answers 404.
	"listLiveSources": {contract: "GET /admin/live/sources", path: "/admin/live/sources", ownerStatus: http.StatusOK},
	"createLiveSource": {contract: "POST /admin/live/sources", path: "/admin/live/sources",
		body: `{"name":"Eins","address":"http://127.0.0.1/eins.ts"}`, ownerStatus: http.StatusUnprocessableEntity, fresh: true},
	"updateLiveSource": {contract: "PATCH /admin/live/sources/{sourceId}", path: "/admin/live/sources/9999",
		body: `{"name":"Zwei"}`, ownerStatus: http.StatusNotFound},
	"deleteLiveSource": {contract: "DELETE /admin/live/sources/{sourceId}", path: "/admin/live/sources/9999",
		ownerStatus: http.StatusNotFound},
	// Package 3 (step K1-4): a multicast address is told by its scheme alone (no fetch); a list from
	// a file is stored on a fixture of its own; an unknown source answers 404.
	"probeLiveSource": {contract: "POST /admin/live/sources/probe", path: "/admin/live/sources/probe",
		body: `{"address":"udp://@239.1.1.1:1234"}`, ownerStatus: http.StatusOK},
	"createLiveSourceFile": {contract: "POST /admin/live/sources/file", path: "/admin/live/sources/file", body: liveListUploadBody,
		header: map[string]string{"Content-Type": "multipart/form-data; boundary=registry"}, ownerStatus: http.StatusCreated, fresh: true},
	"updateLiveSourceFile": {contract: "PUT /admin/live/sources/{sourceId}/file", path: "/admin/live/sources/9999/file",
		body: liveListUploadBody, header: map[string]string{"Content-Type": "multipart/form-data; boundary=registry"},
		ownerStatus: http.StatusNotFound},
	"refreshLiveSource": {contract: "POST /admin/live/sources/{sourceId}/refresh", path: "/admin/live/sources/9999/refresh",
		body: `{}`, ownerStatus: http.StatusNotFound},
	// Package 2 (step K1-10): the network grants; an unknown source or grant answers 404.
	"decideLiveGrants": {contract: "POST /admin/live/sources/{sourceId}/grants", path: "/admin/live/sources/9999/grants",
		body: `{"kind":"multicast","decision":"grant"}`, ownerStatus: http.StatusNotFound},
	"listLiveGrants": {contract: "GET /admin/live/grants", path: "/admin/live/grants", ownerStatus: http.StatusOK},
	"revokeLiveGrant": {contract: "DELETE /admin/live/grants/{grantId}", path: "/admin/live/grants/9999",
		ownerStatus: http.StatusNotFound},
	// Package 2 (step K1-11): the companion's state; without one it is «missing», still 200.
	"getLiveMulticast": {contract: "GET /admin/live/multicast", path: "/admin/live/multicast", ownerStatus: http.StatusOK},
	// Concept 33 (contract 1.61.0): the fixture has no updater companion;
	// TestMulticastCompanionOverHTTP talks to a fake one.
	"enableLiveMulticastCompanion": {contract: "POST /admin/live/multicast/enable", path: "/admin/live/multicast/enable",
		ownerStatus: http.StatusServiceUnavailable},
	"disableLiveMulticastCompanion": {contract: "POST /admin/live/multicast/disable", path: "/admin/live/multicast/disable",
		ownerStatus: http.StatusServiceUnavailable},
	// Package 3 (step K1-7): the fixture has no channel; an unknown id in a bulk change is left
	// out, an unknown channel answers 404; the settings change on a fixture of their own.
	"searchLiveAdminChannels": {contract: "POST /admin/live/channels/search", path: "/admin/live/channels/search",
		body: `{"filter":{"q":"eins"}}`, ownerStatus: http.StatusOK},
	"updateLiveChannels": {contract: "PATCH /admin/live/channels", path: "/admin/live/channels",
		body: `{"ids":[9999],"enabled":true}`, ownerStatus: http.StatusOK},
	"updateLiveChannel": {contract: "PATCH /admin/live/channels/{channelId}", path: "/admin/live/channels/9999",
		body: `{"name":"Drei"}`, ownerStatus: http.StatusNotFound},
	"setLiveChannelEpg": {contract: "PUT /admin/live/channels/{channelId}/epg", path: "/admin/live/channels/9999/epg",
		body: `{}`, ownerStatus: http.StatusNotFound},
	"checkLiveChannel": {contract: "POST /admin/live/channels/{channelId}/check", path: "/admin/live/channels/9999/check",
		ownerStatus: http.StatusNotFound},
	// Package 10 (step G1): the fixture has no group, so the empty order is complete; a new group is
	// made on a fixture of its own; an unknown group answers 404.
	"listLiveGroups": {contract: "GET /admin/live/groups", path: "/admin/live/groups", ownerStatus: http.StatusOK},
	"createLiveGroup": {contract: "POST /admin/live/groups", path: "/admin/live/groups",
		body: `{"name":"Sport"}`, ownerStatus: http.StatusCreated, fresh: true},
	"setLiveGroupOrder": {contract: "PUT /admin/live/groups/order", path: "/admin/live/groups/order",
		body: `{"groupIds":[]}`, ownerStatus: http.StatusNoContent},
	"updateLiveGroup": {contract: "PATCH /admin/live/groups/{groupId}", path: "/admin/live/groups/9999",
		body: `{"name":"Kino"}`, ownerStatus: http.StatusNotFound},
	"deleteLiveGroup": {contract: "DELETE /admin/live/groups/{groupId}", path: "/admin/live/groups/9999",
		ownerStatus: http.StatusNotFound},
	// Package 14.4: groups in bulk leave unknown ids out; an unknown group cannot move (404).
	"updateLiveGroups": {contract: "PATCH /admin/live/groups", path: "/admin/live/groups",
		body: `{"ids":[9999],"hidden":true}`, ownerStatus: http.StatusOK},
	"deleteLiveGroups": {contract: "POST /admin/live/groups/delete", path: "/admin/live/groups/delete",
		body: `{"ids":[9999],"dryRun":true}`, ownerStatus: http.StatusOK},
	"moveLiveGroup": {contract: "PUT /admin/live/groups/{groupId}/position", path: "/admin/live/groups/9999/position",
		body: `{"position":1}`, ownerStatus: http.StatusNotFound},
	// Package 14.4: the channel list of an unknown source answers 404; the strip «Unterwegs» of
	// the fixture is empty.
	"listLiveSourceGroups": {contract: "POST /admin/live/sources/{sourceId}/list/groups", path: "/admin/live/sources/9999/list/groups",
		body: `{}`, ownerStatus: http.StatusNotFound},
	"previewLiveSourceList": {contract: "POST /admin/live/sources/{sourceId}/list/preview", path: "/admin/live/sources/9999/list/preview",
		body: `{}`, ownerStatus: http.StatusNotFound},
	"applyLiveSourceList": {contract: "POST /admin/live/sources/{sourceId}/list/apply", path: "/admin/live/sources/9999/list/apply",
		body: `{"listVersion":1}`, ownerStatus: http.StatusNotFound},
	"markLiveSourceEntriesSeen": {contract: "POST /admin/live/sources/{sourceId}/list/seen", path: "/admin/live/sources/9999/list/seen",
		body: `{"refs":[{"entryId":1}],"listVersion":1}`, ownerStatus: http.StatusNotFound},
	"dismissLiveSyncReport": {contract: "DELETE /admin/live/sources/{sourceId}/sync-report", path: "/admin/live/sources/9999/sync-report",
		ownerStatus: http.StatusNotFound},
	"getLiveUnderway": {contract: "GET /admin/live/underway", path: "/admin/live/underway", ownerStatus: http.StatusOK},
	// Package 12: an unknown group answers 404.
	"listLiveGroupChannels": {contract: "GET /admin/live/groups/{groupId}/channels", path: "/admin/live/groups/9999/channels",
		ownerStatus: http.StatusNotFound},
	"placeLiveGroupChannels": {contract: "POST /admin/live/groups/{groupId}/channels", path: "/admin/live/groups/9999/channels",
		body: `{"channelIds":[1]}`, ownerStatus: http.StatusNotFound},
	// An unknown channel has no logo (404 not_found), whatever the rights of the profile.
	"getAdminLiveChannelLogo": {contract: "GET /admin/live/channels/{channelId}/logo", path: "/admin/live/channels/9999/logo",
		ownerStatus: http.StatusNotFound},
	// Contract 1.62.0 (concept 34): unknown sources, lists and entries answer 404.
	"getAdminLiveEntryLogo": {contract: "GET /admin/live/entries/{entryId}/logo", path: "/admin/live/entries/9999/logo",
		ownerStatus: http.StatusNotFound},
	"searchLiveEntries": {contract: "POST /admin/live/sources/{sourceId}/entries/search", path: "/admin/live/sources/9999/entries/search",
		body: `{}`, ownerStatus: http.StatusNotFound},
	"listLiveListSuggestions": {contract: "GET /admin/live/sources/{sourceId}/suggestions", path: "/admin/live/sources/9999/suggestions",
		ownerStatus: http.StatusNotFound},
	"getLiveSetup": {contract: "GET /admin/live/sources/{sourceId}/setup", path: "/admin/live/sources/9999/setup",
		ownerStatus: http.StatusNotFound},
	"saveLiveSetup": {contract: "PUT /admin/live/sources/{sourceId}/setup", path: "/admin/live/sources/9999/setup",
		body: `{"step":2,"changes":{},"mappings":[]}`, ownerStatus: http.StatusNotFound},
	// 501 until package S1 of concept 34 implements it, then 200.
	"listLiveLists": {contract: "GET /admin/live/lists", path: "/admin/live/lists", ownerStatus: http.StatusNotImplemented},
	"saveLiveLists": {contract: "POST /admin/live/lists", path: "/admin/live/lists",
		body: `{"sourceId":9999,"changes":{}}`, ownerStatus: http.StatusNotFound},
	"getLiveListMembers": {contract: "GET /admin/live/lists/{groupId}/members", path: "/admin/live/lists/9999/members",
		ownerStatus: http.StatusNotFound},
	"matchLiveEntries": {contract: "POST /admin/live/epg/match", path: "/admin/live/epg/match",
		body: `{"refs":[]}`, ownerStatus: http.StatusUnprocessableEntity},
	"setLiveGrantInterface": {contract: "PUT /admin/live/sources/{sourceId}/grants/interface", path: "/admin/live/sources/9999/grants/interface",
		body: `{"interface":"eth1"}`, ownerStatus: http.StatusNotFound},
	"getLiveSettings": {contract: "GET /admin/live/settings", path: "/admin/live/settings", ownerStatus: http.StatusOK},
	"updateLiveSettings": {contract: "PATCH /admin/live/settings", path: "/admin/live/settings",
		body: `{"lingerSeconds":30}`, ownerStatus: http.StatusOK, fresh: true},
	// Concept 32 package 2: the fixture has no configured root, so the folder stays unset; an unknown
	// account has no quota (404). TestRecordingAdministration sets a folder.
	"getLiveRecordingSettings": {contract: "GET /admin/live/recordings/settings", path: "/admin/live/recordings/settings",
		ownerStatus: http.StatusOK},
	"updateLiveRecordingSettings": {contract: "PUT /admin/live/recordings/settings", path: "/admin/live/recordings/settings",
		body: `{"quotaDefaultGb":60}`, ownerStatus: http.StatusOK, fresh: true},
	"listLiveRecordingAccounts": {contract: "GET /admin/live/recordings/accounts", path: "/admin/live/recordings/accounts",
		ownerStatus: http.StatusOK},
	"setLiveRecordingQuota": {contract: "PUT /admin/live/recordings/accounts/{accountId}/quota",
		path: "/admin/live/recordings/accounts/9999/quota", body: `{"quotaGb":10}`, ownerStatus: http.StatusNotFound},
	// Concept 32 package 3b: what the recordings do now, without titles; the fixture has none.
	"getLiveRecordingActivity": {contract: "GET /admin/live/recordings/activity", path: "/admin/live/recordings/activity",
		ownerStatus: http.StatusOK},
	"listLiveEpg":    {contract: "GET /admin/live/epg", path: "/admin/live/epg", ownerStatus: http.StatusOK},
	"refreshLiveEpg": {contract: "POST /admin/live/epg/refresh", path: "/admin/live/epg/refresh", ownerStatus: http.StatusAccepted},
	"refreshLiveEpgSource": {contract: "POST /admin/live/epg/sources/{sourceId}/refresh", path: "/admin/live/epg/sources/9999/refresh",
		ownerStatus: http.StatusNotFound},
	"getLiveStatus": {contract: "GET /admin/live/status", path: "/admin/live/status", ownerStatus: http.StatusOK},
	"endLiveViewer": {contract: "DELETE /admin/live/status/viewers/{viewerId}", path: "/admin/live/status/viewers/9999",
		ownerStatus: http.StatusNotFound},
	"searchLiveEpgChannels": {contract: "GET /admin/live/epg/channels", path: "/admin/live/epg/channels?q=eins",
		ownerStatus: http.StatusOK},
	"getRadioOffer": {contract: "GET /admin/radio/offer", path: "/admin/radio/offer", ownerStatus: http.StatusOK},
	"previewRadioOffer": {contract: "POST /admin/radio/offer/preview", path: "/admin/radio/offer/preview",
		body: `{"steps":[{"op":"chooseCountry","country":"FR"},{"op":"demarkMatching","country":"CH","q":"broken"},` +
			`{"op":"mark","stationIds":[9003]},{"op":"setHideBroken","value":false}],"list":{"country":"CH","q":"fixture","limit":10}}`,
		ownerStatus: http.StatusOK},
	"applyRadioOffer": {contract: "POST /admin/radio/offer/apply", path: "/admin/radio/offer/apply",
		body:        `{"version":0,"steps":[{"op":"chooseCountry","country":"FR"},{"op":"demarkUnreachable"}]}`,
		ownerStatus: http.StatusOK, fresh: true},
}

// Fixed ids of the vistest fixture (vistest.addMovie: "01J9000000000000000000R0" + label).
const (
	fixtureFilm6  = "01J9000000000000000000R006"
	fixtureSeries = "01J9000000000000000000R0SS"
)

// publicCall is one call of the public registry (no session).
type publicCall struct {
	contract, path, body string
	status               int
}

const unknownInvitationToken = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" // 43 characters

const unknownWebhookToken = "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB" // 43 characters

var publicRegistry = map[string]publicCall{
	"getHealth":      {contract: "GET /healthz", path: "/healthz", status: http.StatusOK},
	"getSetupStatus": {contract: "GET /setup", path: "/setup", status: http.StatusOK},
	"runSetup": {contract: "POST /setup", path: "/setup", status: http.StatusConflict,
		body: `{"email":"setup@example.ch","password":"long-enough-password","library":{"name":"A","kind":"video","roots":[{"path":"/x","content":"movie","providers":["tmdb"]}]}}`},
	"login": {contract: "POST /auth/login", path: "/auth/login", body: `{"email":"nobody@example.ch","password":"wrong-password"}`, status: http.StatusUnauthorized},
	// Concept 27 (ADR 0040): the sign-in of the Android apps shares the rules of login.
	"appLogin": {contract: "POST /auth/app-login", path: "/auth/app-login", status: http.StatusUnauthorized,
		body: `{"email":"nobody@example.ch","password":"wrong-password","deviceName":"Pixel","kind":"phone"}`},
	"getInvitation": {contract: "GET /invitations/{token}", path: "/invitations/" + unknownInvitationToken, status: http.StatusNotFound},
	"acceptInvitation": {contract: "POST /invitations/{token}/accept", path: "/invitations/" + unknownInvitationToken + "/accept", status: http.StatusNotFound,
		body: `{"email":"guest2@example.ch","password":"long-enough-password","profileName":"G"}`},
	// M5: without the device cookie the revocation list is empty (K-7).
	"checkOfflineRevocations": {contract: "POST /offline/revocations", path: "/offline/revocations", status: http.StatusOK,
		body: `{"ids":["01J9AAAAAAAAAAAAAAAAAAAAAA"]}`},
	// M9: an unknown webhook token is 401, whatever the body says (I-8).
	"receiveWebhook": {contract: "POST /webhooks/{token}", path: "/webhooks/" + unknownWebhookToken,
		body: `{"eventType":"Test"}`, status: http.StatusUnauthorized},
	// Concept 27 (ADR 0040): an unknown voucher is 410 voucher_invalid, the proof signs any nonce.
	"redeemPairingVoucher": {contract: "POST /auth/pairing/redeem", path: "/auth/pairing/redeem", status: http.StatusGone,
		body: `{"voucher":"` + unknownInvitationToken + `","tvKey":"` + contractTVKey + `","deviceName":"TV","systemVersion":"Android TV 14"}`},
	"proveServer": {contract: "POST /server/prove", path: "/server/prove", status: http.StatusOK,
		body: `{"nonce":"` + unknownWebhookToken + `"}`},
}

// contractTVKey is an X25519 public key of a TV (RFC 7748 6.1, Bob's key), base64url.
const contractTVKey = "3p7bfXt9wbTTW2HC7OQ1Nz-DQ8hbeGdNrfx-FG-IK08"

// A missing registry entry fails the test: every operation of the contract is in exactly the
// registry of its x-visibility, with the same method and path.
func TestContractCoversEveryOperation(t *testing.T) {
	t.Parallel()
	ops := contractOperations(t)
	ids := make([]string, 0, len(ops))
	for id := range ops {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	check := func(id, registry, contract string, ok bool, op contractOp) {
		switch {
		case !ok:
			t.Errorf("operation %s (%s, x-visibility %s) has no entry in %s", id, op.contract, op.vis, registry)
		case contract != op.contract:
			t.Errorf("%s entry %s targets %q, the contract says %q", registry, id, contract, op.contract)
		}
	}
	for _, id := range ids {
		op := ops[id]
		switch op.vis {
		case "scoped":
			c, ok := profileRegistry[id]
			check(id, "profileRegistry", c.contract, ok, op)
		case "account":
			c, ok := accountRegistry[id]
			check(id, "accountRegistry", c.contract, ok, op)
		case "admin":
			c, ok := adminRegistry[id]
			check(id, "adminRegistry", c.contract, ok, op)
		case "owner":
			c, ok := ownerRegistry[id]
			check(id, "ownerRegistry", c.contract, ok, op)
		case "public":
			c, ok := publicRegistry[id]
			check(id, "publicRegistry", c.contract, ok, op)
		default:
			t.Errorf("operation %s has x-visibility %q, which no registry covers", id, op.vis)
		}
	}
	for name, reg := range map[string][]string{
		"profileRegistry": keysOf(profileRegistry), "accountRegistry": keysOf(accountRegistry),
		"adminRegistry": keysOf(adminRegistry), "ownerRegistry": keysOf(ownerRegistry),
		"publicRegistry": keysOf(publicRegistry),
	} {
		for _, id := range reg {
			if _, ok := ops[id]; !ok {
				t.Errorf("%s entry %s is not an operation of the contract", name, id)
			}
		}
	}
}

func keysOf[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// secretsIn lists markers that no response may carry: PIN hashes, password hashes, tokens.
var secretsIn = []string{"argon2id", "pin_hash", "pinHash", "password_hash", "tokenHash"}

func assertNoSecrets(t *testing.T, label string, rec *httptest.ResponseRecorder) {
	t.Helper()
	for _, s := range secretsIn {
		if strings.Contains(rec.Body.String(), s) {
			t.Errorf("%s: response carries %q: %s", label, s, rec.Body.String())
		}
	}
}

// Account operations work without a chosen profile, never answer 403 profile_required, never
// contain a title id and never expose hashes.
func TestContractAccountOperations(t *testing.T) {
	t.Parallel()
	ops := contractOperations(t)
	pf := newProfileFixture(t)
	f, h := pf.f, pf.h
	titles := f.All()
	q := appq.New(f.DB.Write)

	// ADR 0014 lock 5: no account operation writes the account's own ceiling or library switch.
	// Only updateAccountAccess (x-visibility admin) does, and updateAccount changes nothing but
	// e-mail and password. The limits are read before the whole run and compared after it.
	limits := func() map[int64][2]int64 {
		t.Helper()
		rows, err := f.DB.Read.Query(`SELECT id, max_rating, all_libraries FROM accounts ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[int64][2]int64{}
		for rows.Next() {
			var id, rating, all int64
			if err := rows.Scan(&id, &rating, &all); err != nil {
				t.Fatal(err)
			}
			out[id] = [2]int64{rating, all}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := limits()

	ids := keysOf(accountRegistry)
	sort.Strings(ids)
	for _, id := range ids {
		call := accountRegistry[id]
		if ops[id].vis != "account" {
			continue // reported by TestContractCoversEveryOperation
		}
		method := strings.Fields(call.contract)[0]
		for _, a := range []actor{actorPrimary, actorNone, actorGuest} {
			t.Run(id+"/"+a.name, func(t *testing.T) {
				account := a.account(f)
				name := id + "-" + a.name
				pf.newSession(t, name, a.profile(f))
				target := a.choose(f)
				if call.fresh {
					row, err := q.InsertProfile(context.Background(), appq.InsertProfileParams{
						AccountID: account.ID, Name: "Target", MaxRating: 18, Language: "de", AllLibraries: 1, AudioLanguages: "[]", SubtitleMode: "forced", SubtitleLanguages: "[]", Now: 1,
					})
					if err != nil {
						t.Fatal(err)
					}
					target = model.Profile{ID: row.ID}
				}
				path := strings.ReplaceAll(call.path, "{profile}", fmt.Sprint(target.ID))
				rec := send(t, h, method, BasePath+path, name, call.body, nil)
				if want := call.want[a.name]; rec.Code != want {
					t.Fatalf("status %d (%s), want %d", rec.Code, rec.Body.String(), want)
				}
				if rec.Code >= 400 && problemCode(t, rec) == "profile_required" {
					t.Errorf("an account operation answered profile_required: %s", rec.Body.String())
				}
				// createPairingVoucher refuses every browser session before it looks at the profile.
				appOnly := id == "createPairingVoucher" && problemCode(t, rec) == "app_session_required"
				if a.name == "none" && rec.Code == http.StatusForbidden && problemCode(t, rec) != "primary_profile_required" && !appOnly {
					t.Errorf("session without profile on profile management: code %s, want primary_profile_required", problemCode(t, rec))
				}
				if found := itemIDsIn(t, rec, titles); len(found) != 0 {
					t.Errorf("response contains title ids %v", found)
				}
				assertNoSecrets(t, id, rec)
			})
		}
	}
	for id, want := range before {
		if got := limits()[id]; got != want {
			t.Errorf("account %d: limits changed from %v to %v during the account operations (ADR 0014 lock 5)", id, want, got)
		}
	}
}

// Admin operations: an account without administration, a non-primary profile of an administrator
// and an administrator without a chosen profile get 403 forbidden; an administrator with the
// primary profile gets through. Since ADR 0014 that includes the second administrator: its child
// profile PA2K is in the refused set of every operation, and its primary profile PA2 is checked
// against every GET of the registry. The non-GET operations are left to the owner's session on
// purpose - running them twice would change the fixture twice, and the gate they pass is the same
// role check for both administrators.
func TestContractAdminOperations(t *testing.T) {
	t.Parallel()
	ops := contractOperations(t)
	pf := newProfileFixture(t)
	h := pf.h

	ids := keysOf(adminRegistry)
	sort.Strings(ids)
	for _, id := range ids {
		call := adminRegistry[id]
		if ops[id].vis != "admin" {
			continue
		}
		method := strings.Fields(call.contract)[0]
		t.Run(id, func(t *testing.T) {
			h := h
			if call.fresh {
				h = newProfileFixture(t).h
			}
			for _, token := range []string{"pg", "pg18", "p6", "p0", "pa2k", "none"} {
				rec := send(t, h, method, BasePath+call.path, token, call.body, call.header)
				if rec.Code != http.StatusForbidden || problemCode(t, rec) != "forbidden" {
					t.Errorf("%s: status %d (%s), want 403 forbidden", token, rec.Code, rec.Body.String())
				}
			}
			if rec := send(t, h, method, BasePath+call.path, "", call.body, call.header); rec.Code != http.StatusUnauthorized {
				t.Errorf("without a session: status %d, want 401", rec.Code)
			}
			if method == http.MethodGet {
				second := send(t, h, method, BasePath+call.path, "pa2", call.body, call.header)
				if second.Code != call.ownerStatus {
					t.Errorf("second administrator with the primary profile: status %d (%s), want %d",
						second.Code, second.Body.String(), call.ownerStatus)
				}
			}
			rec := send(t, h, method, BasePath+call.path, "p18", call.body, call.header)
			if rec.Code != call.ownerStatus {
				t.Errorf("owner with the primary profile: status %d (%s), want %d", rec.Code, rec.Body.String(), call.ownerStatus)
			}
			// Administration views name titles by id (unfiltered, owner only) but never as ItemRef,
			// which carries scoped image URLs; their posters go through getAdminItemImage (M11 5b).
			if refs := itemRefsIn(t, rec); len(refs) != 0 {
				t.Errorf("response contains ItemRef objects %v", refs)
			}
			if strings.Contains(rec.Body.String(), `"`+BasePath+`/items/`) {
				t.Errorf("response contains scoped URLs: %s", rec.Body.String())
			}
			assertNoSecrets(t, id, rec)
		})
	}
}

// Owner operations (ADR 0014): only the owner with its primary profile gets through. A second
// administrator with its primary profile, a child profile of the owner, an account without
// administration and a session without a profile all get 403 owner_required, and a request
// without a session gets 401. The registry is empty until the first owner operation exists; the
// loop then covers every one of them, because TestContractCoversEveryOperation refuses an owner
// operation without an entry here.
func TestContractOwnerOperations(t *testing.T) {
	t.Parallel()
	ops := contractOperations(t)
	pf := newProfileFixture(t)
	h := pf.h

	ids := keysOf(ownerRegistry)
	sort.Strings(ids)
	for _, id := range ids {
		call := ownerRegistry[id]
		if ops[id].vis != "owner" {
			continue // reported by TestContractCoversEveryOperation
		}
		method := strings.Fields(call.contract)[0]
		t.Run(id, func(t *testing.T) {
			for _, token := range []string{"pa2", "pa2k", "pg", "p6", "none"} {
				rec := send(t, h, method, BasePath+call.path, token, call.body, nil)
				if rec.Code != http.StatusForbidden || problemCode(t, rec) != "owner_required" {
					t.Errorf("%s: status %d (%s), want 403 owner_required", token, rec.Code, rec.Body.String())
				}
			}
			if rec := send(t, h, method, BasePath+call.path, "", call.body, nil); rec.Code != http.StatusUnauthorized {
				t.Errorf("without a session: status %d, want 401", rec.Code)
			}
			rec := send(t, h, method, BasePath+call.path, "p18", call.body, nil)
			if rec.Code != call.ownerStatus {
				t.Errorf("the owner with the primary profile: status %d (%s), want %d", rec.Code, rec.Body.String(), call.ownerStatus)
			}
			assertNoSecrets(t, id, rec)
		})
	}
}

// Public operations work without a session and carry no title ids.
func TestContractPublicOperations(t *testing.T) {
	t.Parallel()
	ops := contractOperations(t)
	pf := newProfileFixture(t)
	titles := pf.f.All()
	ids := keysOf(publicRegistry)
	sort.Strings(ids)
	for _, id := range ids {
		call := publicRegistry[id]
		if ops[id].vis != "public" {
			continue
		}
		t.Run(id, func(t *testing.T) {
			rec := send(t, pf.h, strings.Fields(call.contract)[0], BasePath+call.path, "", call.body, nil)
			if rec.Code != call.status {
				t.Fatalf("status %d (%s), want %d", rec.Code, rec.Body.String(), call.status)
			}
			if found := itemIDsIn(t, rec, titles); len(found) != 0 {
				t.Errorf("response contains title ids %v", found)
			}
			assertNoSecrets(t, id, rec)
		})
	}
}

// getTitle returns the status of getItem for a token.
func getTitle(t *testing.T, h http.Handler, token, id string) int {
	t.Helper()
	return send(t, h, http.MethodGet, BasePath+"/items/"+id, token, "", nil).Code
}

// homeIDs returns every title id of the start page of token.
func homeIDs(t *testing.T, h http.Handler, token string) []string {
	t.Helper()
	_, rows := homeRows(t, send(t, h, http.MethodGet, BasePath+"/home", token, "", nil))
	var out []string
	for _, ids := range rows {
		out = append(out, ids...)
	}
	return out
}

func setRating(t *testing.T, h http.Handler, token, itemID, body string) *httptest.ResponseRecorder {
	t.Helper()
	return send(t, h, http.MethodPut, BasePath+"/admin/items/"+itemID+"/rating", token, body, nil)
}

// Plan 10.2 "Freigabe-Änderung": the owner raises the series from 12 to 16; for P12 the series, the
// season and both episodes vanish at once (404 by id, absent from the start page) and a running
// stream of an episode answers 404 on its next segment request. Back to 12 they return, while the
// episode with its own rating 16 stays invisible for P12.
func TestContractRatingChange(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	f, h := pf.f, pf.h
	show := f.Show
	segment := func(ps, st string) int {
		return send(t, h, http.MethodGet, BasePath+"/playback/sessions/"+ps+"/seg/0?st="+url.QueryEscape(st), "", "", nil).Code
	}

	for _, m := range []vistest.Movie{show.Series, show.Season, show.E1} {
		if got := getTitle(t, h, "p12", m.ID); got != http.StatusOK {
			t.Fatalf("P12 getItem %s %s before the change: %d", m.Kind, m.Label, got)
		}
	}
	if got := getTitle(t, h, "p12", show.E2.ID); got != http.StatusNotFound {
		t.Fatalf("P12 getItem E2 (own rating 16) before the change: %d, want 404", got)
	}
	if !slices.Contains(homeIDs(t, h, "p12"), show.Series.ID) {
		t.Fatal("the series is absent from P12's start page before the change")
	}
	ps, st := pf.mint(t, "p12", show.E1, "remux")
	if got := segment(ps, st); got != http.StatusOK {
		t.Fatalf("segment of the running stream before the change: %d", got)
	}

	// Only the owner with the primary profile may override: the guest's attempt changes nothing.
	if rec := setRating(t, h, "pg", show.Series.ID, `{"rating":16}`); rec.Code != http.StatusForbidden {
		t.Fatalf("guest override: %d", rec.Code)
	}
	if rec := setRating(t, h, "p18", show.Series.ID, `{"rating":7}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid rating: %d (%s)", rec.Code, rec.Body.String())
	}

	rec := setRating(t, h, "p18", show.Series.ID, `{"rating":16}`)
	var view struct {
		ID              string `json:"id"`
		Kind            string `json:"kind"`
		OwnRating       *int   `json:"ownRating"`
		EffectiveRating *int   `json:"effectiveRating"`
		RatingSource    string `json:"ratingSource"`
	}
	decode(t, rec, &view)
	if rec.Code != http.StatusOK || view.ID != show.Series.ID || view.Kind != "series" || view.OwnRating == nil || *view.OwnRating != 16 ||
		view.EffectiveRating == nil || *view.EffectiveRating != 16 || view.RatingSource != "manual" {
		t.Fatalf("setItemRating 16 = %d %s", rec.Code, rec.Body.String())
	}
	if locked, source := f.ItemFlags(t, show.Series.ID); source != "manual" || !strings.Contains(locked, "own_rating") {
		t.Errorf("after the override locked_fields = %s, rating_source = %s, want own_rating locked and manual", locked, source)
	}
	home := homeIDs(t, h, "p12")
	for _, m := range show.All() {
		if got := getTitle(t, h, "p12", m.ID); got != http.StatusNotFound {
			t.Errorf("P12 getItem %s %s after the raise: %d, want 404", m.Kind, m.Label, got)
		}
		if slices.Contains(home, m.ID) {
			t.Errorf("P12 start page still lists %s %s after the raise", m.Kind, m.Label)
		}
	}
	if got := segment(ps, st); got != http.StatusNotFound {
		t.Errorf("segment of the running stream after the raise: %d, want 404", got)
	}
	if rec := send(t, h, http.MethodGet, BasePath+"/items/"+show.Series.ID+"/trailers", "p12", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("P12 trailers of the raised series: %d, want 404", rec.Code)
	}
	if got := getTitle(t, h, "p16", show.Series.ID); got != http.StatusOK {
		t.Errorf("P16 must see the series rated 16: %d", got)
	}
	if got := getTitle(t, h, "p18", show.E2.ID); got != http.StatusOK {
		t.Errorf("P18 must still see everything: %d", got)
	}

	// Back to 12: the tree returns for P12 except E2, whose own rating 16 keeps it hidden.
	if rec := setRating(t, h, "p18", show.Series.ID, `{"rating":12}`); rec.Code != http.StatusOK {
		t.Fatalf("setItemRating 12 = %d %s", rec.Code, rec.Body.String())
	}
	home = homeIDs(t, h, "p12")
	for _, m := range []vistest.Movie{show.Series, show.Season, show.E1, show.E3, show.Specials, show.Special, show.Extra} {
		if got := getTitle(t, h, "p12", m.ID); got != http.StatusOK {
			t.Errorf("P12 getItem %s %s after the way back: %d, want 200", m.Kind, m.Label, got)
		}
	}
	if d := getDetail(t, h, "p12", show.Series.ID); !slices.Equal(refIDs(d.Seasons), []string{show.Season.ID, show.Specials.ID}) ||
		!slices.Equal(refIDs(d.Extras), []string{show.Extra.ID}) || d.TrailerCount != 2 {
		t.Errorf("P12 series after the way back: seasons %v, extras %v, trailers %d", refIDs(d.Seasons), refIDs(d.Extras), d.TrailerCount)
	}
	if got := getTitle(t, h, "p12", show.E2.ID); got != http.StatusNotFound {
		t.Errorf("P12 getItem E2 after the way back: %d, want 404 (own rating 16)", got)
	}
	if !slices.Contains(home, show.Series.ID) || slices.Contains(home, show.E2.ID) {
		t.Errorf("P12 start page after the way back: %v", home)
	}
	if got := segment(ps, st); got != http.StatusOK {
		t.Errorf("segment of the same stream after the way back: %d, want 200", got)
	}

	// Clearing the override drops the lock and the source; the title counts as unrated until the
	// metadata job fills it in again (unknown = 18), then an explicit level restores it.
	rec = setRating(t, h, "p18", show.Series.ID, `{"rating":null}`)
	view.OwnRating, view.RatingSource = nil, ""
	decode(t, rec, &view)
	if rec.Code != http.StatusOK || view.OwnRating != nil || view.RatingSource != "" {
		t.Fatalf("setItemRating null = %d %s", rec.Code, rec.Body.String())
	}
	if locked, source := f.ItemFlags(t, show.Series.ID); source != "" || strings.Contains(locked, "own_rating") {
		t.Errorf("after clearing locked_fields = %s, rating_source = %s", locked, source)
	}
	if got := getTitle(t, h, "p12", show.Series.ID); got != http.StatusNotFound {
		t.Errorf("P12 on the unrated series: %d, want 404", got)
	}
	if rec := setRating(t, h, "p18", show.Series.ID, `{"rating":12}`); rec.Code != http.StatusOK {
		t.Fatalf("restore 12: %d", rec.Code)
	}

	// The extras of a film follow the film: raised to 16, its trailer and featurette vanish for P12.
	m6 := f.Rated(6)
	for _, x := range f.Extras {
		if got := getTitle(t, h, "p12", x.ID); got != http.StatusOK {
			t.Fatalf("P12 getItem extra %s before the raise: %d", x.Label, got)
		}
	}
	if rec := setRating(t, h, "p18", m6.ID, `{"rating":16}`); rec.Code != http.StatusOK {
		t.Fatalf("raise the 6-rated film: %d", rec.Code)
	}
	for _, x := range f.Extras {
		if got := getTitle(t, h, "p12", x.ID); got != http.StatusNotFound {
			t.Errorf("P12 getItem extra %s of the raised film: %d, want 404", x.Label, got)
		}
		if got := getTitle(t, h, "p16", x.ID); got != http.StatusOK {
			t.Errorf("P16 getItem extra %s of the film rated 16: %d, want 200", x.Label, got)
		}
	}
	if rec := setRating(t, h, "p18", m6.ID, `{"rating":6}`); rec.Code != http.StatusOK {
		t.Fatalf("restore the film to 6: %d", rec.Code)
	}

	// The guest's profile PG18 allows 18 but its account stops at 12: nothing above 12, nothing
	// of library X, on every path.
	for _, token := range []string{"pg", "pg18"} {
		profile := pf.tokens[token]
		titles := f.All()
		for _, m := range titles {
			if want := f.VisibleTo(profile, m); want != (getTitle(t, h, token, m.ID) == http.StatusOK) {
				t.Errorf("%s getItem %s: want visible %v", profile.Name, m.Label, want)
			}
		}
		home := send(t, h, http.MethodGet, BasePath+"/home", token, "", nil)
		assertOnlyVisible(t, f, "getHome", profile, titles, itemIDsIn(t, home, titles))
		other := edgeCase(f, func(m vistest.Movie) bool { return m.OtherLibrary })
		for _, m := range []vistest.Movie{f.Rated(16), f.Rated(18), f.Unrated(), show.E2, other} {
			if got := getTitle(t, h, token, m.ID); got != http.StatusNotFound {
				t.Errorf("%s getItem %s: %d, want 404", profile.Name, m.Label, got)
			}
			if slices.Contains(homeIDs(t, h, token), m.ID) {
				t.Errorf("%s start page lists %s", profile.Name, m.Label)
			}
		}
		if got := getTitle(t, h, token, f.Rated(12).ID); got != http.StatusOK {
			t.Errorf("%s getItem on the 12-rated movie: %d, want 200 (off-by-one)", profile.Name, got)
		}
	}
}

// K-7: revoking a guest answers 401 for its cookie and its stream tokens from the next request on
// and aborts a Range response that is already streaming.
// Not parallel: K-7 asks for the open Range response to end within one second of the
// revocation, and that second is measured on the clock.
func TestContractAccountDeletion(t *testing.T) {
	pf := newProfileFixture(t)
	f, h := pf.f, pf.h
	m := f.Rated(6)
	// A long film: a sparse file far larger than the socket buffers.
	if err := os.Truncate(filepath.Join(f.MediaDir, filepath.FromSlash(m.RelPath)), 1<<30); err != nil {
		t.Fatal(err)
	}
	_, directST := pf.mint(t, "pg", m, "direct")
	hlsID, hlsST := pf.mint(t, "pg", f.Show.E1, "remux")
	direct := BasePath + "/items/" + m.ID + "/stream?st=" + url.QueryEscape(directST)
	hls := BasePath + "/playback/sessions/" + hlsID + "/media.m3u8?st=" + url.QueryEscape(hlsST)
	if got := send(t, h, http.MethodGet, BasePath+"/auth/session", "pg", "", nil).Code; got != http.StatusOK {
		t.Fatalf("guest session before: %d", got)
	}
	if got := send(t, h, http.MethodGet, hls, "", "", nil).Code; got != http.StatusOK {
		t.Fatalf("guest HLS stream before: %d", got)
	}

	closed := make(chan struct{})
	var once sync.Once
	srv := httptest.NewUnstartedServer(h)
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateClosed {
			once.Do(func() { close(closed) })
		}
	}
	srv.Start()
	defer srv.Close()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+direct, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Range", "bytes=0-")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("range: %d", resp.StatusCode)
	}
	if _, err := io.CopyN(io.Discard, resp.Body, 1<<20); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond) // the server fills the socket buffers and blocks in a write

	// The administration finds the account in the one list and deletes it.
	var accounts []struct {
		ID        int64  `json:"id"`
		Email     string `json:"email"`
		Role      string `json:"role"`
		MaxRating int    `json:"maxRating"`
		Profiles  []struct {
			ID int64 `json:"id"`
		} `json:"profiles"`
	}
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/accounts", "p18", "", nil), &accounts)
	var target int
	for i, a := range accounts {
		if a.ID == f.Guest.ID {
			target = i
		}
	}
	if accounts[target].ID != f.Guest.ID || accounts[target].Role != "user" ||
		accounts[target].MaxRating != 12 || len(accounts[target].Profiles) != 2 {
		t.Fatalf("account list = %+v", accounts)
	}
	start := time.Now()
	if rec := send(t, h, http.MethodDelete, BasePath+fmt.Sprintf("/admin/accounts/%d", f.Guest.ID), "p18", "", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("deleteAccount: %d %s", rec.Code, rec.Body.String())
	}
	checks := map[string]*httptest.ResponseRecorder{
		"cookie":   send(t, h, http.MethodGet, BasePath+"/auth/session", "pg", "", nil),
		"cookie 2": send(t, h, http.MethodGet, BasePath+"/home", "pg18", "", nil),
		"direct":   send(t, h, http.MethodGet, direct, "", "", map[string]string{"Range": "bytes=0-9"}),
		"hls":      send(t, h, http.MethodGet, hls, "", "", nil),
	}
	elapsed := time.Since(start)
	for name, rec := range checks {
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s after the revocation: %d, want 401", name, rec.Code)
		}
	}
	t.Logf("revoke guest -> cookie and stream token answer 401 after %v", elapsed)
	if elapsed > time.Second {
		t.Errorf("revocation took %v, want < 1 s", elapsed)
	}
	if stops := pf.tc.stops(); !strings.Contains(strings.Join(stops, ","), hlsID) {
		t.Errorf("the guest's HLS output was not stopped: %v", stops)
	}

	// The open Range response is aborted although the client does not read on.
	select {
	case <-closed:
		t.Logf("revoke guest -> open Range response closed after %v", time.Since(start))
	case <-time.After(time.Second):
		t.Fatal("the guest's connection is still open a second after the revocation")
	}
	if n, err := io.Copy(io.Discard, resp.Body); err == nil {
		t.Errorf("response completed after the revocation (%d more bytes)", n)
	}

	// Account, profiles and sessions are gone; the owner's data is untouched.
	var left int
	if err := f.DB.Read.QueryRow(`SELECT (SELECT count(*) FROM accounts WHERE id = ?) + (SELECT count(*) FROM profiles WHERE account_id = ?)
	                              + (SELECT count(*) FROM sessions WHERE account_id = ?)`, f.Guest.ID, f.Guest.ID, f.Guest.ID).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Errorf("%d rows of the guest account remain", left)
	}
	if got := send(t, h, http.MethodGet, BasePath+"/auth/session", "p18", "", nil).Code; got != http.StatusOK {
		t.Errorf("owner session after the guest's revocation: %d", got)
	}
	if rec := send(t, h, http.MethodDelete, BasePath+fmt.Sprintf("/admin/accounts/%d", f.Guest.ID), "p18", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("second revocation: %d, want 404", rec.Code)
	}
}

// Removing a library right takes effect with the next request: after the owner's primary profile
// takes library 1 away from PX, the titles of library 1 answer 404 for PX and leave its start page.
func TestContractLibraryRightRevoked(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	f, h := pf.f, pf.h
	movie := f.Rated(12)
	if got := getTitle(t, h, "px", movie.ID); got != http.StatusOK {
		t.Fatalf("PX before: %d", got)
	}
	if !slices.Contains(homeIDs(t, h, "px"), movie.ID) {
		t.Fatal("PX start page lacks the movie before the change")
	}
	_, st := pf.mint(t, "px", movie, "direct")
	stream := BasePath + "/items/" + movie.ID + "/stream?st=" + url.QueryEscape(st)
	if got := send(t, h, http.MethodGet, stream, "", "", map[string]string{"Range": "bytes=0-9"}).Code; got != http.StatusPartialContent {
		t.Fatalf("PX stream before: %d", got)
	}

	// Another profile cannot do it: P6 is not the primary profile.
	body := fmt.Sprintf(`{"allLibraries":false,"libraryIds":[%d]}`, f.OtherLibraryID())
	if rec := send(t, h, http.MethodPatch, BasePath+fmt.Sprintf("/profiles/%d", f.PX.ID), "p6", body, nil); rec.Code != http.StatusForbidden || problemCode(t, rec) != "primary_profile_required" {
		t.Fatalf("update by a non-primary profile: %d %s", rec.Code, rec.Body.String())
	}
	rec := send(t, h, http.MethodPatch, BasePath+fmt.Sprintf("/profiles/%d", f.PX.ID), "p18", body, nil)
	var p struct {
		AllLibraries bool    `json:"allLibraries"`
		LibraryIDs   []int64 `json:"libraryIds"`
	}
	decode(t, rec, &p)
	if rec.Code != http.StatusOK || p.AllLibraries || !slices.Equal(p.LibraryIDs, []int64{f.OtherLibraryID()}) {
		t.Fatalf("updateProfile = %d %s", rec.Code, rec.Body.String())
	}
	other := edgeCase(f, func(m vistest.Movie) bool { return m.OtherLibrary })
	for _, m := range f.Movies {
		want := http.StatusNotFound
		if m.ID == other.ID {
			want = http.StatusOK
		}
		if got := getTitle(t, h, "px", m.ID); got != want {
			t.Errorf("PX getItem %s after the change: %d, want %d", m.Label, got, want)
		}
	}
	for _, m := range f.Show.All() {
		if got := getTitle(t, h, "px", m.ID); got != http.StatusNotFound {
			t.Errorf("PX getItem %s %s after the change: %d, want 404", m.Kind, m.Label, got)
		}
	}
	if home := homeIDs(t, h, "px"); slices.Contains(home, movie.ID) || !slices.Contains(home, other.ID) {
		t.Errorf("PX start page after the change: %v", home)
	}
	if got := send(t, h, http.MethodGet, stream, "", "", map[string]string{"Range": "bytes=0-9"}).Code; got != http.StatusNotFound {
		t.Errorf("PX stream after the change: %d, want 404", got)
	}

	// Library rights beyond the account are refused; an unknown library id too.
	for _, bad := range []string{`{"allLibraries":false,"libraryIds":[9999]}`} {
		rec := send(t, h, http.MethodPatch, BasePath+fmt.Sprintf("/profiles/%d", f.PX.ID), "p18", bad, nil)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "unknown_library") {
			t.Errorf("unknown library: %d %s", rec.Code, rec.Body.String())
		}
	}
	guestBad := fmt.Sprintf(`{"allLibraries":false,"libraryIds":[%d]}`, f.OtherLibraryID())
	if rec := send(t, h, http.MethodPatch, BasePath+fmt.Sprintf("/profiles/%d", f.PG18.ID), "pg", guestBad, nil); rec.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(rec.Body.String(), "unknown_library") {
		t.Errorf("guest profile with a library outside the account: %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodPatch, BasePath+fmt.Sprintf("/profiles/%d", f.PG18.ID), "pg", `{"maxRating":18}`, nil); rec.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(rec.Body.String(), "above_account_limit") {
		t.Errorf("guest profile above the account ceiling: %d %s", rec.Code, rec.Body.String())
	}
}

// B-3: the texts follow the profile language, falling back to English.
func TestContractProfileLanguage(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	f, h := pf.f, pf.h
	title := func(token, id string) string {
		t.Helper()
		var d struct {
			Title string `json:"title"`
		}
		decode(t, send(t, h, http.MethodGet, BasePath+"/items/"+id, token, "", nil), &d)
		return d.Title
	}
	if got := title("p6", f.Rated(6).ID); got != "Movie 06" {
		t.Errorf("P6 (en) title = %q, want Movie 06", got)
	}
	if got := title("p12", f.Rated(12).ID); got != "Film 12" {
		t.Errorf("P12 (de) title = %q, want Film 12", got)
	}
	// The home rows use the same language.
	var page struct {
		Rows []struct {
			Items []struct {
				ID, Title string
			} `json:"items"`
		} `json:"rows"`
	}
	decode(t, send(t, h, http.MethodGet, BasePath+"/home", "p6", "", nil), &page)
	found := false
	for _, row := range page.Rows {
		for _, it := range row.Items {
			if it.ID == f.Rated(6).ID {
				found = true
				if it.Title != "Movie 06" {
					t.Errorf("P6 home title = %q, want Movie 06", it.Title)
				}
			}
		}
	}
	if !found {
		t.Error("the 6-rated movie is missing from P6's start page")
	}
	// Switching the language of a profile applies from the next request.
	if rec := send(t, h, http.MethodPatch, BasePath+fmt.Sprintf("/profiles/%d", f.P6.ID), "p18", `{"language":"de"}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("language change: %d %s", rec.Code, rec.Body.String())
	}
	if got := title("p6", f.Rated(6).ID); got != "Film 06" {
		t.Errorf("P6 after the switch to de: title = %q, want Film 06", got)
	}
}

// listAccountLibraries: the main account sees every library, a guest the ones of its account, both
// by name, without a profile and without titles.
func TestListAccountLibraries(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	f := pf.f
	type lib struct {
		ID            int64  `json:"id"`
		Name          string `json:"name"`
		Kind          string `json:"kind"`
		DefaultRating *int   `json:"defaultRating"`
	}
	list := func(token string) []lib {
		t.Helper()
		rec := send(t, pf.h, http.MethodGet, BasePath+"/libraries", token, "", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", token, rec.Code, rec.Body.String())
		}
		var out []lib
		decode(t, rec, &out)
		return out
	}
	zero := 0
	want := []lib{{ID: f.LibraryID(), Name: "Filme", Kind: "video"}, {ID: f.OtherLibraryID(), Name: "Filme X", Kind: "video"},
		{ID: f.Audio.AudiobookLibraryID, Name: "Hörbücher", Kind: "audiobooks", DefaultRating: &zero},
		{ID: f.Audio.PodcastLibraryID, Name: "Podcasts", Kind: "podcasts", DefaultRating: &zero}}
	same := func(a, b lib) bool {
		return a.ID == b.ID && a.Name == b.Name && a.Kind == b.Kind && (a.DefaultRating == nil) == (b.DefaultRating == nil) &&
			(a.DefaultRating == nil || *a.DefaultRating == *b.DefaultRating)
	}
	for _, token := range []string{"p18", "p6", "px", "none"} {
		if got := list(token); !slices.EqualFunc(got, want, same) {
			t.Errorf("%s libraries = %+v, want %+v", token, got, want)
		}
	}
	for _, token := range []string{"pg", "pg18"} {
		if got := list(token); !slices.EqualFunc(got, want[:1], same) {
			t.Errorf("%s libraries = %+v, want only %+v", token, got, want[:1])
		}
	}
	if rec := send(t, pf.h, http.MethodGet, BasePath+"/libraries", "", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("without a session: %d", rec.Code)
	}
}

// A guest (with its own primary profile) cannot touch the profiles of another account: its
// management calls with the owner's profile ids answer 404, and nothing changes.
// Not parallel: waits a second for the stream of a revoked guest to close.
func TestContractGuestCannotReachOwnerProfiles(t *testing.T) {
	pf := newProfileFixture(t)
	f, h := pf.f, pf.h
	target := fmt.Sprint(f.P12.ID)
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, "/auth/profiles/" + target + "/select", `{}`},
		{http.MethodPatch, "/profiles/" + target, `{"name":"Gehackt"}`},
		{http.MethodPut, "/profiles/" + target + "/pin", `{"pin":"1234"}`},
		{http.MethodDelete, "/profiles/" + target + "/pin", ""},
		{http.MethodDelete, "/profiles/" + target, ""},
	} {
		rec := send(t, h, tc.method, BasePath+tc.path, "pg", tc.body, nil)
		if rec.Code != http.StatusNotFound || problemCode(t, rec) != "not_found" {
			t.Errorf("%s %s as the guest: %d %s, want 404", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
	var list []struct {
		ID     int64  `json:"id"`
		Name   string `json:"name"`
		HasPin bool   `json:"hasPin"`
	}
	decode(t, send(t, h, http.MethodGet, BasePath+"/profiles", "p18", "", nil), &list)
	i := slices.IndexFunc(list, func(p struct {
		ID     int64  `json:"id"`
		Name   string `json:"name"`
		HasPin bool   `json:"hasPin"`
	}) bool {
		return p.ID == f.P12.ID
	})
	if i < 0 || list[i].Name != "P12" || list[i].HasPin {
		t.Errorf("the owner's profile changed: %+v", list)
	}
	// And the guest's session still has its own profile.
	if info := sessionOf(t, send(t, h, http.MethodGet, BasePath+"/auth/session", "pg", "", nil)); info.Profile == nil || info.Profile.Id != f.PG.ID {
		t.Errorf("guest session after the attempts: %+v", info)
	}
}

// openRange opens a Range response "bytes=0-" of stream URL on a real server and reads a megabyte,
// so the server sits in a blocked write like it does for a browser with a full buffer. closed is
// closed when the server closes the connection.
func openRange(t *testing.T, h http.Handler, streamURL string) (closed <-chan struct{}, body io.ReadCloser) {
	t.Helper()
	done := make(chan struct{})
	var once sync.Once
	srv := httptest.NewUnstartedServer(h)
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateClosed {
			once.Do(func() { close(done) })
		}
	}
	srv.Start()
	t.Cleanup(srv.Close)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+streamURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Range", "bytes=0-")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("range: %d", resp.StatusCode)
	}
	if _, err := io.CopyN(io.Discard, resp.Body, 1<<20); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	return done, resp.Body
}

func expectClosed(t *testing.T, what string, closed <-chan struct{}) {
	t.Helper()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatalf("%s: the connection is still open a second after the change", what)
	}
}

// Direct play of an episode that stops being visible: the open Range response ends when the
// administrator raises the series (plan 10.2 for direct play; HLS ends with its next segment request).
func TestContractRatingChangeEndsOpenDirectStream(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	f, h := pf.f, pf.h
	e1 := f.Show.E1
	if err := os.Truncate(filepath.Join(f.MediaDir, filepath.FromSlash(e1.RelPath)), 1<<30); err != nil {
		t.Fatal(err)
	}
	_, st := pf.mint(t, "p12", e1, "direct")
	closed, body := openRange(t, h, BasePath+"/items/"+e1.ID+"/stream?st="+url.QueryEscape(st))

	if rec := setRating(t, h, "p18", f.Show.Series.ID, `{"rating":16}`); rec.Code != http.StatusOK {
		t.Fatalf("raise: %d %s", rec.Code, rec.Body.String())
	}
	expectClosed(t, "open Range response of P12 after the series went to 16", closed)
	if n, err := io.Copy(io.Discard, body); err == nil {
		t.Errorf("response completed after the change (%d more bytes)", n)
	}
	// The token itself still resolves, but the title is gone: 404 like every other request.
	if got := send(t, h, http.MethodGet, BasePath+"/items/"+e1.ID+"/stream?st="+url.QueryEscape(st), "", "", map[string]string{"Range": "bytes=0-9"}).Code; got != http.StatusNotFound {
		t.Errorf("new Range request after the change: %d, want 404", got)
	}
}

// M3 review, findings 9 and 10: merging a title into another deletes the source, so an open
// direct stream of the source ends like after a rating change.
func TestContractMergeEndsOpenDirectStream(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	f, h := pf.f, pf.h
	source, target := f.Rated(6), f.Rated(0)
	if err := os.Truncate(filepath.Join(f.MediaDir, filepath.FromSlash(source.RelPath)), 1<<30); err != nil {
		t.Fatal(err)
	}
	_, st := pf.mint(t, "p18", source, "direct")
	closed, _ := openRange(t, h, BasePath+"/items/"+source.ID+"/stream?st="+url.QueryEscape(st))
	body := `{"targetId":"` + target.ID + `","sourceIds":["` + source.ID + `"]}`
	if rec := send(t, h, http.MethodPost, BasePath+"/admin/maintenance/merge", "p18", body, nil); rec.Code != http.StatusOK {
		t.Fatalf("merge: %d %s", rec.Code, rec.Body.String())
	}
	expectClosed(t, "open Range response of the merged source", closed)
}

// Lowering a guest's ceiling, taking a library right from a profile and changing a profile's
// rating all end the open direct streams they hide.
func TestContractLoweredAccessEndsOpenDirectStreams(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	f, h := pf.f, pf.h
	m := f.Rated(12)
	if err := os.Truncate(filepath.Join(f.MediaDir, filepath.FromSlash(m.RelPath)), 1<<30); err != nil {
		t.Fatal(err)
	}
	stream := func(token string) (<-chan struct{}, io.ReadCloser) {
		_, st := pf.mint(t, token, m, "direct")
		return openRange(t, h, BasePath+"/items/"+m.ID+"/stream?st="+url.QueryEscape(st))
	}

	guestClosed, _ := stream("pg")
	pxClosed, _ := stream("px")
	p12Closed, _ := stream("p12")
	// Lower the guest to 6: the 12-rated movie is above it.
	if rec := send(t, h, http.MethodPatch, BasePath+fmt.Sprintf("/admin/accounts/%d", f.Guest.ID), "p18", `{"maxRating":6}`, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("updateAccountAccess: %d %s", rec.Code, rec.Body.String())
	}
	expectClosed(t, "guest stream after the ceiling dropped to 6", guestClosed)
	select {
	case <-pxClosed:
		t.Fatal("the stream of PX ended for a change that does not concern it")
	case <-p12Closed:
		t.Fatal("the stream of P12 ended for a change that does not concern it")
	default:
	}
	// Take the library from PX.
	body := fmt.Sprintf(`{"allLibraries":false,"libraryIds":[%d]}`, f.OtherLibraryID())
	if rec := send(t, h, http.MethodPatch, BasePath+fmt.Sprintf("/profiles/%d", f.PX.ID), "p18", body, nil); rec.Code != http.StatusOK {
		t.Fatalf("updateProfile: %d %s", rec.Code, rec.Body.String())
	}
	expectClosed(t, "PX stream after its library right was removed", pxClosed)
	// Lower P12's rating below the title.
	if rec := send(t, h, http.MethodPatch, BasePath+fmt.Sprintf("/profiles/%d", f.P12.ID), "p18", `{"maxRating":6}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("updateProfile: %d %s", rec.Code, rec.Body.String())
	}
	expectClosed(t, "P12 stream after its rating dropped to 6", p12Closed)
}

// slipPlayback interleaves a step into the first EndAccount call, after the real one.
type slipPlayback struct {
	*playback.Service
	calls int
	slip  func()
}

func (p *slipPlayback) EndAccount(ctx context.Context, id int64) error {
	p.calls++
	err := p.Service.EndAccount(ctx, id)
	if p.calls == 1 && p.slip != nil {
		p.slip()
	}
	return err
}

// The order of a guest revocation: the sessions are revoked before the playback ends (so nothing
// new can be authorised), and a stream that a request already past its checks opens between the
// steps is still ended by the second call after the account is gone.
func TestContractAccountDeletionOrder(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	f := pf.f
	m := f.Rated(6)
	ctx := context.Background()
	_, st := pf.mint(t, "pg", m, "direct")
	grant, err := pf.pb.Authorize(ctx, st) // the request is past its token check
	if err != nil {
		t.Fatal(err)
	}

	var slipped model.StreamSource
	wrapper := &slipPlayback{Service: pf.pb}
	wrapper.slip = func() {
		if _, _, err := pf.pa.Resolve(ctx, "pg"); err == nil {
			t.Error("the guest session still resolves while its playback ends: sessions must be revoked first")
		}
		if _, err := pf.pb.Authorize(ctx, st); err == nil {
			t.Error("a stream token still authorises after the sessions were revoked")
		}
		var accounts int
		if err := f.DB.Read.QueryRow(`SELECT count(*) FROM accounts WHERE id = ?`, f.Guest.ID).Scan(&accounts); err != nil || accounts != 1 {
			t.Errorf("the account must still exist during the first end: %d (%v)", accounts, err)
		}
		src, err := pf.pb.OpenGrant(ctx, grant) // the late stream
		if err != nil {
			t.Error(err)
			return
		}
		slipped = src
	}
	h := pf.handlerWithPlayback(wrapper)
	if rec := send(t, h, http.MethodDelete, BasePath+fmt.Sprintf("/admin/accounts/%d", f.Guest.ID), "p18", "", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("deleteAccount: %d %s", rec.Code, rec.Body.String())
	}
	if wrapper.calls != 2 {
		t.Errorf("EndAccount ran %d times, want 2 (before and after the delete)", wrapper.calls)
	}
	if slipped.File == nil {
		t.Fatal("the late stream was not opened")
	}
	defer slipped.File.Close()
	select {
	case <-slipped.File.(interface{ Done() <-chan struct{} }).Done():
	default:
		t.Error("the stream that slipped in between survived the revocation")
	}
}

// A profile may read its metadata in a third language of the server's list (concept 10, ADR 0018):
// getSession names the languages, updateProfile takes one of them (422 otherwise) or "" to read
// the interface language again, and the texts follow from the next request.
func TestContractMetadataLanguage(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	f, h := pf.f, pf.h
	var info struct {
		Available []string `json:"availableMetadataLanguages"`
		Profile   struct {
			MetadataLanguage *string `json:"metadataLanguage"`
		} `json:"profile"`
	}
	decode(t, send(t, h, http.MethodGet, BasePath+"/auth/session", "p12", "", nil), &info)
	if !slices.Equal(info.Available, []string{"de", "en"}) || info.Profile.MetadataLanguage != nil {
		t.Fatalf("session before any setting: %+v", info)
	}
	// A language outside the list is refused.
	rec := send(t, h, http.MethodPatch, BasePath+fmt.Sprintf("/profiles/%d", f.P12.ID), "p18", `{"metadataLanguage":"es"}`, nil)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "metadataLanguage") {
		t.Fatalf("metadataLanguage outside the list: %d %s", rec.Code, rec.Body.String())
	}
	// The administrator adds Spanish to the server's list; a Spanish text exists for one film.
	if _, err := f.DB.Write.Exec(`INSERT INTO settings (key, value, updated_at) VALUES ('metadata.text_langs', '["de","en","es"]', 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.DB.Write.Exec(`INSERT INTO item_texts (item_id, lang, title, rank, sort_key) VALUES (?, 'es', 'Película 12', 2, 'pelicula 12')`, f.Rated(12).ID); err != nil {
		t.Fatal(err)
	}
	decode(t, send(t, h, http.MethodGet, BasePath+"/auth/session", "p12", "", nil), &info)
	if !slices.Equal(info.Available, []string{"de", "en", "es"}) {
		t.Fatalf("available after the setting: %v", info.Available)
	}
	rec = send(t, h, http.MethodPatch, BasePath+fmt.Sprintf("/profiles/%d", f.P12.ID), "p18", `{"metadataLanguage":"es"}`, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"metadataLanguage":"es"`) {
		t.Fatalf("set metadataLanguage: %d %s", rec.Code, rec.Body.String())
	}
	title := func(id string) string {
		t.Helper()
		var d struct {
			Title    string `json:"title"`
			Overview string `json:"overview"`
		}
		decode(t, send(t, h, http.MethodGet, BasePath+"/items/"+id, "p12", "", nil), &d)
		return d.Title + " / " + d.Overview
	}
	if got := title(f.Rated(12).ID); got != "Película 12 / Handlung 12" {
		t.Errorf("P12 in es: %q, want the Spanish title and the German overview (field-wise)", got)
	}
	if got := title(f.Rated(6).ID); got != "Film 06 / Handlung 06" {
		t.Errorf("P12 in es, title without es text: %q, want German", got)
	}
	decode(t, send(t, h, http.MethodGet, BasePath+"/auth/session", "p12", "", nil), &info)
	if info.Profile.MetadataLanguage == nil || *info.Profile.MetadataLanguage != "es" {
		t.Errorf("session profile metadataLanguage = %v, want es", info.Profile.MetadataLanguage)
	}
	// "" reads the interface language again.
	rec = send(t, h, http.MethodPatch, BasePath+fmt.Sprintf("/profiles/%d", f.P12.ID), "p18", `{"metadataLanguage":""}`, nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"metadataLanguage"`) {
		t.Fatalf("reset metadataLanguage: %d %s", rec.Code, rec.Body.String())
	}
	if got := title(f.Rated(12).ID); got != "Film 12 / Handlung 12" {
		t.Errorf("P12 after the reset: %q, want German", got)
	}
}
