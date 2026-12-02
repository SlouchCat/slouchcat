package api

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Services the HTTP layer depends on. Each is implemented by one package and wired in
// cmd/slouchcat. Handlers never query the database themselves.

// AuthService resolves and creates sessions (package auth).
type AuthService interface {
	// SetupRequired reports whether no account exists yet.
	SetupRequired(ctx context.Context) (bool, error)
	// Login checks e-mail and password and creates a session. It returns the plain token exactly
	// once; the store keeps only its hash. Unknown e-mail and wrong password both return
	// model.ErrInvalidCredentials; a client over the attempt limit (model.ClientIP of ctx) gets
	// model.ErrTooManyAttempts.
	Login(ctx context.Context, email, password, userAgent string) (model.Session, string, error)
	// AppLogin is Login for an Android app (ADR 0040): it starts an app session (deviceKind phone or
	// tablet) or a device session (tv), writes the device with deviceName and deviceKind and returns
	// the session (its DeviceID is the device the server kept: deviceID when it may, else a fresh
	// one) with the plain bearer token.
	AppLogin(ctx context.Context, email, password, deviceName, deviceKind, deviceID, userAgent string) (model.Session, string, error)
	// Resolve returns the session of a plain token or model.ErrNotFound. It may extend the
	// session (sliding expiry) and then reports extended, so the cookie is re-issued.
	Resolve(ctx context.Context, token string) (session model.Session, extended bool, err error)
	// Logout revokes the session.
	Logout(ctx context.Context, sessionID int64) error
}

// PairingService is the pairing of a TV and the proof of the server's identity (package auth,
// concept 27 sections 6 and 10, ADR 0040).
type PairingService interface {
	// ServerKey is the server's Ed25519 public key in base64url (getHealth.serverKey).
	ServerKey() string
	// ProveServer signs auth.ServerProofPrefix followed by the nonce; model.ErrTooManyAttempts per
	// client address (model.ClientIP), *model.ValidationError for a nonce of another length.
	ProveServer(ctx context.Context, nonce []byte) ([]byte, error)
	// CreatePairingVoucher issues a voucher bound to tvKey for the session's account. Errors:
	// model.ErrAppSessionRequired, model.ErrPrimaryProfileRequired, *model.ValidationError,
	// model.ErrTooManyAttempts.
	CreatePairingVoucher(ctx context.Context, session model.Session, tvKey string) (model.PairingVoucher, error)
	// RedeemPairingVoucher starts the device session of a voucher and seals its token for tvKey.
	// Errors: *model.ValidationError, model.ErrVoucherInvalid, model.ErrTooManyAttempts.
	RedeemPairingVoucher(ctx context.Context, voucher, tvKey, deviceName, systemVersion string) (model.PairingRedeemed, error)
}

// ProfileService is the profile picker, the PIN check and the profile management of the signed-in
// account (package auth). Methods that take the session act for its account and require the
// primary profile to be active (model.ErrPrimaryProfileRequired otherwise).
type ProfileService interface {
	// ListMyProfiles returns the account's profiles for the picker; works without an active profile.
	ListMyProfiles(ctx context.Context, accountID int64) ([]model.Profile, error)
	// SelectProfile activates a profile in place and returns the updated session. Errors:
	// model.ErrNotFound (not a profile of the account), model.ErrPinRequired, model.ErrPinInvalid,
	// *model.PinLockedError, model.ErrTooManyAttempts, *model.ValidationError. The device comes
	// from model.DeviceID(ctx).
	SelectProfile(ctx context.Context, session model.Session, profileID int64, pin string) (model.Session, error)
	// ListAccountLibraries returns the libraries the account may see (all for the main account), by name.
	ListAccountLibraries(ctx context.Context, account model.Account) ([]model.LibraryRef, error)
	ListProfiles(ctx context.Context, session model.Session) ([]model.Profile, error)
	CreateProfile(ctx context.Context, session model.Session, in model.ProfileInput) (model.Profile, error)
	UpdateProfile(ctx context.Context, session model.Session, id int64, in model.ProfileInput) (model.Profile, error)
	// AvailableMetadataLanguages are the metadata languages a profile may choose (ADR 0018).
	AvailableMetadataLanguages(ctx context.Context) ([]string, error)
	// RatingSystem is the server's rating country with its steps (SessionInfo.ratingSystem,
	// concept 22 section 4.11).
	RatingSystem(ctx context.Context) (model.RatingSystem, error)
	// DeleteProfile deletes a non-primary profile; end runs after the checks, before the delete.
	DeleteProfile(ctx context.Context, session model.Session, id int64, end func(ctx context.Context, profileID int64) error) error
	SetProfilePIN(ctx context.Context, session model.Session, id int64, pin string) error
	RemoveProfilePIN(ctx context.Context, session model.Session, id int64) error
	// SetOfflinePIN stores the PBKDF2 verifier of the separate offline PIN (AN-19, 6 to 12 digits,
	// *model.ValidationError otherwise); RemoveOfflinePIN clears it. model.ErrNotFound for a profile
	// of another account.
	SetOfflinePIN(ctx context.Context, session model.Session, id int64, pin string) error
	RemoveOfflinePIN(ctx context.Context, session model.Session, id int64) error
	// GetPlaybackPrefs and SetPlaybackPrefs read and replace the language and subtitle preferences
	// of the session's active profile (concept 13, F-13; *model.ValidationError on a bad value);
	// ResetSeriesTracks forgets the languages the profile chose per series.
	GetPlaybackPrefs(ctx context.Context, session model.Session) (model.PlaybackPrefs, error)
	SetPlaybackPrefs(ctx context.Context, session model.Session, prefs model.PlaybackPrefs) (model.PlaybackPrefs, error)
	ResetSeriesTracks(ctx context.Context, session model.Session) error
	// UpdateAccount changes the e-mail or the password of the session's account after checking the
	// current password (M8, A-2) and returns the session with the changed account; a new password
	// revokes every other session of the account. Errors: model.ErrInvalidCredentials,
	// model.ErrEmailTaken, *model.ValidationError, model.ErrTooManyAttempts.
	UpdateAccount(ctx context.Context, session model.Session, upd model.AccountUpdate) (model.Session, error)
	// ListMyDevices returns the devices that hold a living session or a download of the session's
	// account («Meine Geräte», concept 27 4.5); every profile may read them.
	ListMyDevices(ctx context.Context, session model.Session) ([]model.MyDevice, error)
	// SignOutMyDevice removes the account's sessions, downloads, push subscriptions and
	// auto-download rules on a device; end runs with the session ids before they are revoked.
	// Errors: model.ErrPrimaryProfileRequired, model.ErrNotFound.
	SignOutMyDevice(ctx context.Context, session model.Session, deviceID string, end func(ctx context.Context, sessionIDs []int64) error) error
}

// AccessService is the invitation and account management of the administration plus the public
// invitation links (package auth).
type AccessService interface {
	// GetInvitation is the preview of an open link (model.ErrNotFound, model.ErrInvitationGone,
	// model.ErrTooManyAttempts for model.ClientIP of ctx).
	GetInvitation(ctx context.Context, token string) (model.InvitationPreview, error)
	// AcceptInvitation creates the account and starts its session (plain token returned once).
	AcceptInvitation(ctx context.Context, in model.AcceptInvitation, userAgent string) (model.Session, string, error)
	CreateInvitation(ctx context.Context, creator model.Account, req model.InvitationRequest) (model.Invitation, error)
	ListInvitations(ctx context.Context) ([]model.Invitation, error)
	RevokeInvitation(ctx context.Context, id int64) error
	// UpdateAccountAccess changes ceiling, libraries and W-8 caps of an account that administers
	// nothing. Errors: model.ErrNotFound, model.ErrAdminLimitsFixed, *model.ValidationError.
	UpdateAccountAccess(ctx context.Context, id int64, in model.AccountAccessUpdate) error
	// DeleteAccount revokes and deletes an account; end runs after the checks, before the delete.
	// Errors: model.ErrNotFound, model.ErrOwnerProtected, model.ErrLastAdmin.
	DeleteAccount(ctx context.Context, accountID int64, end func(ctx context.Context, accountID int64) error) error
	// SetAccountRole appoints an administrator or takes the role away (ADR 0014). Errors:
	// model.ErrNotFound, model.ErrOwnerProtected, model.ErrLastAdmin, *model.ValidationError.
	// Who may call it is the visibility level owner, decided in the middleware.
	SetAccountRole(ctx context.Context, id int64, role string) error
}

// AdminService implements the wizard and library administration (package admin).
type AdminService interface {
	// RunSetup creates the owner account, its default profile and the first library, stores the
	// TMDB key encrypted after checking it, queues the first scan and returns a session with its
	// plain token. Errors: model.ErrSetupDone, *model.ValidationError, model.ErrLibraryPathInvalid,
	// model.ErrTMDBKeyInvalid, model.ErrTMDBUnreachable.
	RunSetup(ctx context.Context, req model.SetupRequest, userAgent string) (model.Session, string, error)
	ListLibraries(ctx context.Context) ([]model.Library, error)
	GetLibrary(ctx context.Context, id int64) (model.Library, error)
	// CreateLibrary validates the path, detects the file system and queues the first scan.
	CreateLibrary(ctx context.Context, req model.LibraryRequest) (model.Library, error)
	// ScanLibrary queues a full scan (idempotent while one is active).
	ScanLibrary(ctx context.Context, id int64) (model.Library, error)
	// AcceptLibraryLoss lifts the loss protection for the next scan and queues it.
	AcceptLibraryLoss(ctx context.Context, id int64) (model.Library, error)
	// ListMetadataProviders describes the providers (ADR 0015; the book sources since concept 19 D6).
	// textLangs is the language list being edited (concept 24 3.3); nil = the default's.
	ListMetadataProviders(ctx context.Context, textLangs []string) ([]model.MetadataProviderInfo, error)
	// Metadata settings of concept 10 (ADR 0018): server settings and the apply run per folder.
	MetadataSettings(ctx context.Context) (model.MetadataSettings, error)
	UpdateMetadataSettings(ctx context.Context, m model.MetadataSettings) (model.MetadataSettings, error)
	ApplyMetadata(ctx context.Context, req model.ApplyMetadataRequest) (model.ApplyMetadataResult, error)
	// DeleteLibrary deletes a library for good, never a file (concept 20 P-8). Errors:
	// model.ErrNotFound, *model.ValidationError, model.ErrConfirmMismatch, *model.PlayingError.
	DeleteLibrary(ctx context.Context, libraryID int64, confirmName string, by model.Actor) (model.LibraryDeletionQueued, error)
	// SetItemRating overrides (or, with nil, clears) the age rating of a title and returns its
	// ratings; model.ErrNotFound for an unknown title.
	SetItemRating(ctx context.Context, itemID string, rating *int) (model.ItemRating, error)

	// M3 (design 4.2). Every method answers model.ErrNotFound for an unknown or deleted title and
	// *model.ValidationError for invalid input.

	// CancelLibraryScan cancels the queued or running scan of a library.
	CancelLibraryScan(ctx context.Context, libraryID int64) (model.Library, error)
	// GetAdminItem returns the unfiltered administration view of a title.
	GetAdminItem(ctx context.Context, itemID string) (model.AdminItem, error)
	// SetItemMatch assigns a film or series to a provider entry (B-6) and queues the match.
	SetItemMatch(ctx context.Context, itemID, provider, providerID string) (model.AdminItem, error)
	// RefreshItem queues metadata, images, trailers and probes of a title.
	RefreshItem(ctx context.Context, itemID string, unlockAll bool) (model.AdminItem, error)
	// CreateItemTrailer stores a manual trailer from a YouTube id or URL.
	CreateItemTrailer(ctx context.Context, itemID, lang, youtubeID, url string) (model.Trailer, error)
	// DeleteItemTrailer removes a trailer of a title.
	DeleteItemTrailer(ctx context.Context, itemID string, trailerID int64) error
	// The image choice per title (concept 10 6.4, 7.3).
	ItemImageCandidates(ctx context.Context, itemID, kind string, refresh bool) (model.ImageCandidateList, error)
	SetItemImage(ctx context.Context, itemID, kind, provider, source string) (model.AdminItem, error)
	ClearItemImage(ctx context.Context, itemID, kind string) (model.AdminItem, error)
	// UploadItemImage stores an uploaded image for a kind and locks the kind (concept 15 7.5;
	// model.ErrNotFound, *model.ValidationError).
	UploadItemImage(ctx context.Context, itemID, kind string, data []byte) (model.AdminItem, error)
	SetItemOriginalLanguage(ctx context.Context, itemID string, lang *string) (model.AdminItem, error)
	// UpdateItemMetadata writes, locks and unlocks the editor's fields of a title in the server's
	// metadata language (concept 15 7.5): model.ErrNotFound, *model.ValidationError.
	UpdateItemMetadata(ctx context.Context, itemID string, edit model.ItemMetadataEdit) (model.AdminItem, error)
	// UpdateAudioSeries is «Reihe bearbeiten» (contract 1.25.0, concept 19 D5.4): name set and
	// locked; with writeToVolumes also written and locked into every volume the profile may see.
	// Errors: model.ErrNotFound, *model.ValidationError.
	UpdateAudioSeries(ctx context.Context, profileID int64, seriesID, name string, writeToVolumes bool) (model.AdminAudioSeries, error)
	// ListAdminGenres returns the server's metadata language and every genre of the live films and
	// series in it (concept 15 7.5).
	ListAdminGenres(ctx context.Context) (string, []string, error)
	ItemImageCandidatePreview(ctx context.Context, itemID, source string) (model.StreamSource, error)
	// SetItemsRating applies SetItemRating to many titles; unknown ids are skipped and not counted.
	SetItemsRating(ctx context.Context, itemIDs []string, rating *int) (int, error)
	// SearchMetadata asks a provider (model.ErrProviderNotConfigured, model.ErrTMDBKeyInvalid,
	// model.ErrTMDBUnreachable).
	SearchMetadata(ctx context.Context, provider, kind, query string, year *int) ([]model.MetadataCandidate, error)
	// The book sources of audiobooks (contract 1.26.0, concept 19 D5.2, D6.6): the search, the
	// comparison and the match in the editor, the refetch, and the page «Hörbücher: Quellen».
	// Errors: model.ErrNotFound, *model.ValidationError (a failing source is the field error
	// provider provider_unreachable, provider_paused or provider_not_configured; an unknown entry
	// providerId not_found; a refetch without match fromProvider not_matched), *model.EnvWinsError.
	SearchBooks(ctx context.Context, q model.BookSearch) ([]model.MetadataCandidate, error)
	GetMatchPreview(ctx context.Context, itemID, provider, providerID, region string) (model.MatchPreview, error)
	SetBookMatch(ctx context.Context, itemID, provider, providerID, region string, fields []string) (model.AdminItem, error)
	RefreshItemFromProvider(ctx context.Context, itemID string, unlockAll bool) (model.AdminItem, error)
	AudiobookSources(ctx context.Context) (model.AudiobookSources, error)
	UpdateAudiobookSources(ctx context.Context, upd model.AudiobookSourcesUpdate) (model.AudiobookSources, error)
	MatchAllAudiobooks(ctx context.Context) (int, error)
	ListAudiobookReview(ctx context.Context) ([]model.BookReviewEntry, error)
	// ListIssues returns one page of maintenance issues of a kind (limit 0 = 50).
	ListIssues(ctx context.Context, kind string, libraryID *int64, limit, offset int) (model.IssuePage, error)
	// ListDuplicates returns the duplicate groups.
	ListDuplicates(ctx context.Context, libraryID *int64) ([]model.DuplicateGroup, error)
	// MergeItems merges the sources into the target and returns the target.
	MergeItems(ctx context.Context, targetID string, sourceIDs []string) (model.AdminItem, error)
	// CleanupItems soft-deletes orphaned titles and removes media files as ignored.
	CleanupItems(ctx context.Context, itemIDs, mediaFileIDs []string) (items, files int, err error)
	// Deleting a title (concept 20 P-9): the preview, the delete, the removed titles and their way
	// back. Errors: model.ErrNotFound, model.ErrNotDeletable, model.ErrConfirmMismatch,
	// *model.PlayingError, *model.ScanRunningError, *model.ValidationError, model.ErrChanged (the
	// files differ from the preview's expectedFiles).
	GetItemDeletion(ctx context.Context, itemID string) (model.ItemDeletionPreview, error)
	DeleteItem(ctx context.Context, itemID, mode, confirmTitle string, expected model.ExpectedFiles, by model.Actor) (model.ItemDeletionResult, error)
	ListRemovedItems(ctx context.Context, limit, offset int) (model.RemovedItemPage, error)
	RestoreRemovedItem(ctx context.Context, itemID string) (int, error)
	// ListRelinkPairs returns the soft-deleted titles with a live copy and their user data
	// (ADR 0023); RelinkItems merges the copies into them (*model.ValidationError for a malformed
	// request, *model.ScanRunningError when a scan stopped the run before any merge) and returns
	// the merged pairs, the skipped count and why the run stopped early.
	ListRelinkPairs(ctx context.Context, libraryID *int64) (model.RelinkPairList, error)
	RelinkItems(ctx context.Context, pairs []model.RelinkPairRef) (model.RelinkOutcome, error)

	// M4 (design section 8): devices (W-7) and running streams (W-6).

	// ListDevices returns the devices with owner, capability profile and running streams.
	ListDevices(ctx context.Context) ([]model.AdminDevice, error)
	// DeleteDevice ends the device's streams, revokes its sessions and PIN counters and deletes it
	// (model.ErrNotFound for an unknown device).
	DeleteDevice(ctx context.Context, id string) error
	// ListStreams returns the running playback sessions with plain titles, newest first.
	ListStreams(ctx context.Context) ([]model.AdminStream, error)
	// StopStream ends a running playback session (model.ErrNotFound for an unknown or ended one).
	StopStream(ctx context.Context, id string) error

	// M6 (design 3.4): library settings and podcast subscriptions.

	// UpdateLibrary renames a library or sets the default rating of an audio library; titles rated
	// by the library follow (model.ErrNotFound, *model.ValidationError).
	UpdateLibrary(ctx context.Context, id int64, upd model.LibraryUpdate) (model.Library, error)
	// SaveLibrary saves the form «Bibliothek bearbeiten» in one transaction (concept 24 4.3;
	// model.ErrNotFound, *model.ValidationError, model.ErrStale, model.ErrRootUnlisted,
	// model.ErrScanRunning).
	SaveLibrary(ctx context.Context, id int64, req model.LibrarySave) (model.LibrarySaved, error)
	// ListPodcasts returns every podcast subscription, newest first.
	ListPodcasts(ctx context.Context) ([]model.AdminPodcast, error)
	// CreatePodcast subscribes a podcast library to a feed after one fetch (*model.ValidationError,
	// model.ErrFeedExists, model.ErrFeedUnreachable, model.ErrFeedInvalid).
	CreatePodcast(ctx context.Context, req model.PodcastCreate) (model.AdminPodcast, error)
	// DeletePodcast soft-deletes a subscription with its episodes (model.ErrNotFound).
	DeletePodcast(ctx context.Context, id string) error
	// RefreshPodcast queues the fetch of a subscription now (model.ErrNotFound).
	RefreshPodcast(ctx context.Context, id string) (model.AdminPodcast, error)
	// Stored podcast episodes (concept 19 part A, contract 1.27.0): the own setting of a podcast
	// (model.ErrNotFound, *model.ValidationError, model.ErrRootNotWritable, model.ErrRootRequired),
	// the downloads of its episodes without file or of the given ones (model.ErrNotFound), and the
	// estimate of an imagined setting (model.ErrNotFound, *model.ValidationError).
	UpdatePodcast(ctx context.Context, id string, upd model.PodcastDownloadsUpdate) (model.AdminPodcast, error)
	DownloadPodcastEpisodes(ctx context.Context, podcastID string, episodeIDs []string) (int, error)
	EstimatePodcastDownloads(ctx context.Context, libraryID int64, req model.PodcastDownloadEstimateRequest) (model.PodcastDownloadEstimate, error)
	// The page «Podcast» and the section «Downloads» (concept 19 part A, 12.2 and 12.3; contract
	// 1.29.0): one podcast, the episodes with the state of their file, the queue, «Abbrechen».
	GetPodcast(ctx context.Context, id string) (model.AdminPodcast, error)
	PodcastEpisodes(ctx context.Context, podcastID, filter string, offset, limit int) (model.AdminPodcastEpisodePage, error)
	CancelPodcastDownload(ctx context.Context, podcastID, episodeID string) error
	PodcastDownloadQueue(ctx context.Context, limit int) (model.PodcastDownloadPage, error)

	// User picks (concept 18 part B, ADR 0028): the current picks, anonymous, newest first;
	// RemoveUserPick removes every pick of a title (model.ErrNotFound without one); the retention
	// in days, 7..365 (*model.ValidationError).
	ListUserPicks(ctx context.Context) ([]model.AdminUserPick, error)
	RemoveUserPick(ctx context.Context, itemID string) error
	PicksRetention(ctx context.Context) (int, error)
	SetPicksRetention(ctx context.Context, days int) (int, error)
	// SearchItems finds titles by name without any profile filter (admin dialogs).
	SearchItems(ctx context.Context, query string, limit int) ([]model.AdminItemHit, error)
	// Collections (E-6): TMDB collections are read-only (model.ErrNotEditable).
	ListCollections(ctx context.Context) ([]model.AdminCollection, error)
	GetCollection(ctx context.Context, id string) (model.AdminCollection, error)
	CreateCollection(ctx context.Context, name string) (model.AdminCollection, error)
	UpdateCollection(ctx context.Context, id, name string) (model.AdminCollection, error)
	DeleteCollection(ctx context.Context, id string) error
	SetCollectionItems(ctx context.Context, id string, itemIDs []string) (model.AdminCollection, error)
	// Start page rows (E-9): all eight keys exactly once (*model.ValidationError).
	HomeRows(ctx context.Context) ([]model.HomeRowSetting, error)
	SetHomeRows(ctx context.Context, rows []model.HomeRowSetting) ([]model.HomeRowSetting, error)
	// «Meine Medien» (concept 21 P-11): every entry with its hiding per place and its count (radio
	// 0, the handler takes the offer's); SetMyMedia stores the order by id (*model.ValidationError).
	MyMedia(ctx context.Context) ([]model.MyMediaSetting, error)
	SetMyMedia(ctx context.Context, entries []model.MyMediaSetting) ([]model.MyMediaSetting, error)
	// Trakt (E-7, I-7): the state of the daily lists and a refresh out of schedule
	// (model.ErrProviderNotConfigured without a client id).
	TraktStatus(ctx context.Context) (model.TraktStatus, error)
	// Spotlight (M11, ADR 0011): the configuration with the catalogue of list kinds, the fetched
	// entries with hits and overrides, one override, and a manual fetch.
	// SetSpotlightConfig: *model.ValidationError (ranges, media not offered by the kind, listUrl
	// invalid_value for a non-list or watchlist address). SetSpotlightEntryOverride:
	// model.ErrNotFound (neither entry nor override), model.ErrRankTaken, *model.ValidationError.
	// RefreshSpotlight: model.ErrProviderNotConfigured, model.ErrRefreshTooSoon.
	SpotlightConfig(ctx context.Context) (model.SpotlightConfig, error)
	SetSpotlightConfig(ctx context.Context, in model.SpotlightConfigUpdate) (model.SpotlightConfig, error)
	SpotlightEntries(ctx context.Context) (model.SpotlightEntries, error)
	SetSpotlightEntryOverride(ctx context.Context, media string, tmdbID int64, in model.SpotlightOverrideUpdate) (model.SpotlightEntry, error)
	RefreshSpotlight(ctx context.Context) error

	// M8 (design sections 1 and 3). The folder browser of the library form (idea 02, A-2).
	// BrowsePaths: *model.ValidationError, model.ErrPathNotBrowsable, model.ErrPathUnreachable,
	// model.ErrBrowseBusy.
	// The guided wizard of concept 22 part A (setup_wizard.go). SetupPending: the wizard is open.
	// UpdateSetupProgress: *model.ValidationError, model.ErrSetupDone (finished, never reopened).
	// FinishSetup: model.ErrLibraryRequired; the restart for a new transcode choice runs through
	// RestartServer with accountID.
	SetupPending(ctx context.Context) (bool, error)
	// DismissMinimumAgeNotice closes the one-time hint that ratings are minimum ages now
	// (concept 22 section 4.11).
	DismissMinimumAgeNotice(ctx context.Context) error
	SetupProgress(ctx context.Context) (model.SetupProgress, error)
	UpdateSetupProgress(ctx context.Context, upd model.SetupProgressUpdate) (model.SetupProgress, error)
	FinishSetup(ctx context.Context, accountID int64) (model.SetupFinished, error)
	BrowseRoots(ctx context.Context) ([]model.BrowseRoot, error)
	BrowsePaths(ctx context.Context, req model.BrowseRequest) (model.DirectoryListing, error)
	// SystemInfo returns version, transcode hardware, inotify limit and file systems; no secrets.
	SystemInfo(ctx context.Context) (model.SystemInfo, error)
	// Dashboard returns the admin overview (A-3).
	Dashboard(ctx context.Context) (model.Dashboard, error)
	// ForgetDashboardCounts drops the kept counts of the admin sidebar after a change on the
	// accounts page (concept 11); the next dashboard recomputes them.
	ForgetDashboardCounts()
	// RetryJob queues a failed job again (model.ErrNotFound, model.ErrJobNotFailed); CancelJob
	// cancels a queued or running one (model.ErrNotFound for an unknown or ended job).
	RetryJob(ctx context.Context, id int64) (model.JobSummary, error)
	CancelJob(ctx context.Context, id int64) error
	// The page "Hintergrundjobs" (concept 09): model.ErrNotFound for an unknown type,
	// model.ErrJobTypeNotRunnable, model.ErrJobTypePaused, model.ErrJobTypeNotScheduled,
	// *model.ValidationError, and the services' own refusals of a manual run
	// (model.ErrProviderNotConfigured, model.ErrRefreshTooSoon, model.ErrUpdateCheckDisabled).
	ListJobTypes(ctx context.Context) (model.JobOverview, error)
	// ListJobRuns with an empty typ lists the failed runs of every type (concept 20, P-6).
	ListJobRuns(ctx context.Context, typ, state string, limit, offset int) (model.JobRunPage, error)
	RunJobType(ctx context.Context, typ string) ([]model.JobRun, error)
	PauseJobType(ctx context.Context, typ string) (model.JobTypeInfo, error)
	ResumeJobType(ctx context.Context, typ string) (model.JobTypeInfo, error)
	UpdateJobSchedule(ctx context.Context, typ string, upd model.JobScheduleUpdate) (model.JobTypeInfo, error)
	// UpdateJobTypeWindow: model.ErrNotFound, model.ErrJobTypeNotWindowable, *model.ValidationError
	// (concept 15, 4.3).
	UpdateJobTypeWindow(ctx context.Context, typ string, upd model.JobTypeWindowUpdate) (model.JobTypeInfo, error)
	CancelJobRuns(ctx context.Context, typ string, all bool) (int, error)
	// RetryFailedJobs and DismissFailedJobs act on the failed runs of typ, "" for every type, each
	// in one transaction (concept 20, P-6); model.ErrNotFound for an unknown type.
	RetryFailedJobs(ctx context.Context, typ string) (model.JobFailedRetry, error)
	DismissFailedJobs(ctx context.Context, typ string) (int, error)
	// Settings and integrations (A-2). UpdateSettings checks everything before it stores anything:
	// *model.ValidationError, *model.EnvWinsError, model.ErrTelegramTokenInvalid,
	// model.ErrTelegramUnreachable; a new TMDB or TVDB key is stored and then checked, its
	// rejection is KeyState.Rejected (concept 21 P-2).
	Settings(ctx context.Context) (model.AdminSettings, error)
	UpdateSettings(ctx context.Context, upd model.AdminSettingsUpdate) (model.AdminSettings, error)
	// CheckProviderKey asks a provider whether its key holds (concept 20, P-12); the key is
	// neither returned nor logged.
	CheckProviderKey(ctx context.Context, provider string) (model.KeyCheck, error)
	// SendTestEmail sends a test mail to to, or to the main account when empty
	// (model.ErrEmailNotConfigured, *model.SendError with model.ErrEmailSendFailed,
	// model.ErrTooManyAttempts for the client in model.ClientIP of ctx).
	SendTestEmail(ctx context.Context, to string) error
	// RotatePushKeys creates a new VAPID pair and deletes every push subscription.
	RotatePushKeys(ctx context.Context) (model.AdminSettings, error)
	// ItemImage opens a stored image of a title system-wide, without a profile check
	// (getAdminItemImage, M11 step 5b): WebP when preferWebP and stored, else JPEG.
	// model.ErrNotFound for an unknown or deleted title, a missing image or a row without file.
	ItemImage(ctx context.Context, itemID, kind, size string, preferWebP bool) (model.StreamSource, error)
	// Backup and restore (A-4). Names are file names of ListBackups (model.ErrNotFound otherwise).
	// CreateBackup: model.ErrPassphraseRequired, model.ErrPassphraseTooShort. The restores stage the
	// archive and schedule the restart: model.ErrBackupInvalid, model.ErrPassphraseRequired,
	// model.ErrPassphraseWrong, model.ErrBackupNewerThanServer.
	ListBackups(ctx context.Context) ([]model.Backup, error)
	CreateBackup(ctx context.Context, req model.BackupRequest) (model.Backup, error)
	OpenBackup(ctx context.Context, name string) (model.StreamSource, error)
	DeleteBackup(ctx context.Context, name string) error
	RestoreBackupUpload(ctx context.Context, archive io.Reader, passphrase string) (model.RestoreResult, error)
	RestoreBackup(ctx context.Context, name, passphrase string) (model.RestoreResult, error)
	// RestartServer schedules a restart of the server (concept 11) and records it for the account:
	// model.ErrBackupBusy while a backup or restore runs, model.ErrRestartPending while a restart
	// or a restore is scheduled. The restores answer model.ErrRestartPending as well.
	RestartServer(ctx context.Context, accountID int64) (model.RestartAccepted, error)
	// Update check (A-5); CheckForUpdate: model.ErrUpdateCheckDisabled. UpdateAvailable is the
	// header notice of SessionInfo for the main account, answered from memory; nil = none.
	UpdateState(ctx context.Context) (model.UpdateState, error)
	CheckForUpdate(ctx context.Context) (model.UpdateState, error)
	UpdateAvailable(ctx context.Context) *model.UpdateNotice
	// InstallUpdate asks the updater companion to install the newest release (ADR 0024):
	// model.ErrUpdaterUnavailable, model.ErrUpdateRunning, *model.UpdateRefusedError.
	// InstallStatus reads its last install from state.json (idle without one).
	InstallUpdate(ctx context.Context) (model.UpdateInstall, error)
	InstallStatus(ctx context.Context) (model.UpdateInstall, error)
	// ListAccounts returns the main account first, then the guests, newest first (A-2).
	ListAccounts(ctx context.Context) ([]model.AdminAccount, error)
	// Stats returns the statistics of the last days days: 7, 30, 90 or 365 (*model.ValidationError).
	Stats(ctx context.Context, days int) (model.Stats, error)
	// Announcements (A-7): *model.ValidationError, model.ErrNotFound, model.ErrAnnouncementPublished
	// (UpdateAnnouncement of a published one). Publishing sends it on the channels once.
	ListAnnouncements(ctx context.Context) ([]model.Announcement, error)
	CreateAnnouncement(ctx context.Context, creator model.Account, in model.AnnouncementInput) (model.Announcement, error)
	UpdateAnnouncement(ctx context.Context, id int64, title, body string) (model.Announcement, error)
	PublishAnnouncement(ctx context.Context, id int64) (model.Announcement, error)
	DeleteAnnouncement(ctx context.Context, id int64) error

	// Webhook integrations of Radarr and Sonarr (M9, I-8): *model.ValidationError and
	// model.ErrNotFound. CreateIntegration and RenewIntegrationToken return the integration with
	// its address, which exists only in that answer.
	ListIntegrations(ctx context.Context) ([]model.Integration, error)
	CreateIntegration(ctx context.Context, name, kind string) (model.Integration, error)
	RenewIntegrationToken(ctx context.Context, id int64) (model.Integration, error)
	SetIntegrationPathMap(ctx context.Context, id int64, pairs []model.PathMapping) (model.Integration, error)
	DeleteIntegration(ctx context.Context, id int64) error
	IntegrationEvents(ctx context.Context, id int64) ([]model.IntegrationEvent, error)

	// Seerr and the wishes (concept 25, contract 1.41.0): the connection without its key and the
	// settings of the wishes. UpdateSeerrSettings: *model.ValidationError, model.EnvWinsError,
	// model.ErrSeerrKeyRequired; SetWishSettings: *model.ValidationError, model.ErrSeerrNotTested.
	SeerrSettings(ctx context.Context) (model.SeerrSettings, error)
	UpdateSeerrSettings(ctx context.Context, upd model.SeerrSettingsUpdate) (model.SeerrSettings, error)
	WishSettings(ctx context.Context) (model.WishSettings, error)
	SetWishSettings(ctx context.Context, upd model.WishSettingsUpdate) (model.WishSettings, error)
}

// CatalogService answers the start page and the detail page through the visibility layer
// (package discover).
type CatalogService interface {
	// Home returns the start page; start repeats an earlier draw of the stage's first title when it
	// lies in the stage row (concept 08, F-2), nil or outside draws again.
	Home(ctx context.Context, profile model.Profile, start *int) (model.HomePage, error)
	// Item returns the detail or model.ErrNotFound when the item is unknown or not visible.
	Item(ctx context.Context, profile model.Profile, itemID string) (model.ItemDetail, error)
	// Image opens a stored image of a visible item (WebP when preferWebP and stored, else JPEG) or
	// returns model.ErrNotFound.
	Image(ctx context.Context, profile model.Profile, itemID, kind, size string, preferWebP bool) (model.StreamSource, error)
	// PersonImage opens the portrait of a person with a role on a visible title, CollectionImage
	// the TMDB poster of a fully visible collection (WebP when preferWebP and stored, else JPEG);
	// model.ErrNotFound otherwise (concept 17 stage 3, ADR 0026).
	PersonImage(ctx context.Context, profile model.Profile, personID int64, preferWebP bool) (model.StreamSource, error)
	CollectionImage(ctx context.Context, profile model.Profile, collectionID string, preferWebP bool) (model.StreamSource, error)
	// Trailers returns the trailers of a visible item, the profile language first, or model.ErrNotFound.
	Trailers(ctx context.Context, profile model.Profile, itemID string) ([]model.Trailer, error)
	// Person returns a person with the credits on visible titles; model.ErrNotFound when the person
	// is unknown or has no visible credit.
	Person(ctx context.Context, profile model.Profile, personID int64) (model.Person, error)
	// PodcastEpisodes returns one page of the visible episodes of a visible podcast, newest first,
	// and their total (M6); model.ErrNotFound for an invisible title or one that is no podcast.
	PodcastEpisodes(ctx context.Context, profile model.Profile, podcastID string, offset, limit int) ([]model.ItemSummary, int, error)

	// Discover (M7). Search over the FTS index through the visibility layer (E-4); genres of the
	// visible titles; a collection with one page of its visible members (model.ErrNotFound without
	// a visible member); the watchlist (E-5) of the profile. Add/Remove answer model.ErrNotFound
	// for an invisible title, model.ErrNotListable for seasons and extras.
	Search(ctx context.Context, profile model.Profile, q model.SearchQuery) (model.SearchResult, error)
	Genres(ctx context.Context, profile model.Profile) ([]model.GenreRef, error)
	Collection(ctx context.Context, profile model.Profile, id string, offset, limit int) (model.Collection, error)
	// Collections lists every collection with a visible member (the page «Sammlungen», concept 20 O-3).
	Collections(ctx context.Context, profile model.Profile) ([]model.CollectionRef, error)
	Watchlist(ctx context.Context, profile model.Profile, offset, limit int) ([]model.ItemSummary, int, error)
	// Watched returns one page of the page «Gesehen» (listWatched, concept 20 section 15.4); a
	// content or sort outside its values is a *model.ValidationError.
	Watched(ctx context.Context, profile model.Profile, q model.WatchedQuery) (model.WatchedPage, error)
	AddToWatchlist(ctx context.Context, profile model.Profile, itemID string) error
	RemoveFromWatchlist(ctx context.Context, profile model.Profile, itemID string) error
	// User picks (concept 18 part B, ADR 0028): Recommend stores or renews the profile's pick,
	// Unrecommend takes it back; model.ErrNotFound for an invisible title, a season, an extra and
	// a profile outside the owner's account (owner false).
	Recommend(ctx context.Context, profile model.Profile, owner bool, itemID string) (model.UserPick, error)
	Unrecommend(ctx context.Context, profile model.Profile, owner bool, itemID string) error

	// Library views (concept 08, ADR 0016). VisibleLibraries lists the libraries with a visible
	// top-level title; LibraryItems answers one page of a library with its facets
	// (model.ErrNotFound for a library without a visible title, *model.ValidationError for an
	// invalid query); PicksPage pages the user picks with their total.
	VisibleLibraries(ctx context.Context, profile model.Profile) ([]model.LibraryNav, error)
	// MyMedia lists the side navigation's group «Meine Medien» (listMyMedia, concept 21 P-9): the
	// stored order without the entries hidden there, the libraries the profile sees.
	MyMedia(ctx context.Context, profile model.Profile) ([]model.MyMediaEntry, error)
	LibraryItems(ctx context.Context, profile model.Profile, libraryID int64, q model.LibraryQuery) (model.LibraryPage, error)
	PicksPage(ctx context.Context, profile model.Profile, offset, limit int) ([]model.ItemSummary, int, error)
	// HomeList pages the list behind a row title of the start page (listHomeRow, concept 20 P-7):
	// key continue, recent, released or spotlight, content one kind of the top level ("" = all);
	// model.ErrNotFound for another key and for the spotlight while it has no row.
	HomeList(ctx context.Context, profile model.Profile, key, content string, offset, limit int) ([]model.ItemSummary, int, error)
	// Audiobook series (contract 1.25.0, concept 19 stage D2). AudioGroups answers the row «Reihen
	// und Sammlungen» of a library with the filters of LibraryItems (genre, years, maxRating,
	// status); AudioSeries the page of a series. model.ErrNotFound for a library the profile does
	// not see and for a series with fewer than two visible volumes.
	AudioGroups(ctx context.Context, profile model.Profile, libraryID int64, q model.LibraryQuery) (model.AudioGroupList, error)
	AudioSeries(ctx context.Context, profile model.Profile, libraryID int64, seriesID string) (model.AudioSeries, error)
}

// NotifyService is the in-app inbox of a profile (package notify, M7 E-8, plan 5.5), the
// notification channels of an account and the announcements of a profile (M8). Inbox entries whose
// episode the profile may no longer see are omitted.
type NotifyService interface {
	// Notifications returns one page, newest first, with the total and the unread count.
	Notifications(ctx context.Context, profile model.Profile, offset, limit int) (list []model.Notification, total, unread int, err error)
	// MarkRead marks one entry of the profile (model.ErrNotFound for another profile's entry).
	MarkRead(ctx context.Context, profile model.Profile, id int64) error
	MarkAllRead(ctx context.Context, profile model.Profile) error

	// Channels of the session's account (M8, A-6, 5.5): email, push and telegram in this order.
	// Every method that changes them (all but Channels and PushPublicKey) answers
	// model.ErrPrimaryProfileRequired for a session whose active profile is not the primary one.
	// UpdateChannel: model.ErrNotFound (unknown channel), model.ErrChannelUnavailable (switching on a
	// channel the server lacks), model.ErrEventNotAllowed (errors on a guest account),
	// *model.ValidationError. TestChannel: model.ErrChannelUnavailable, model.ErrChannelDisabled,
	// *model.SendError with model.ErrSendFailed, model.ErrTooManyAttempts (attempt limit of the
	// client in model.ClientIP of ctx).
	Channels(ctx context.Context, session model.Session) ([]model.ChannelSetting, error)
	UpdateChannel(ctx context.Context, session model.Session, channel string, upd model.ChannelSettingUpdate) (model.ChannelSetting, error)
	TestChannel(ctx context.Context, session model.Session, channel string) error
	// CreateTelegramLink issues a new link code (model.ErrChannelUnavailable without a bot);
	// DeleteTelegramLink unlinks the chat and drops an open code.
	CreateTelegramLink(ctx context.Context, session model.Session) (model.ChannelSetting, error)
	DeleteTelegramLink(ctx context.Context, session model.Session) error
	// Web Push: the VAPID public key and the subscriptions of the session's account
	// (model.ErrPushUnavailable without a key pair; DeletePushSubscription: model.ErrNotFound).
	PushPublicKey(ctx context.Context) (string, error)
	CreatePushSubscription(ctx context.Context, session model.Session, in model.PushSubscriptionInput) (model.PushSubscription, error)
	DeletePushSubscription(ctx context.Context, session model.Session, id int64) error
	// Announcements of the profile (A-7): the published ones it has not acknowledged, newest first;
	// AckAnnouncement answers model.ErrNotFound for an unknown or unpublished one.
	Announcements(ctx context.Context, profile model.Profile) ([]model.ProfileAnnouncement, error)
	AckAnnouncement(ctx context.Context, profile model.Profile, id int64) error
}

// PlaybackService decides playback, issues and checks stream tokens and records progress
// (package playback).
type PlaybackService interface {
	// Start decides the playback mode, creates a playback session of the browser session and
	// returns the playback description with the token URL. Errors: model.ErrNotFound,
	// *model.ValidationError, model.ErrTranscodeBusy, *model.WatchLimitError (K-5),
	// *model.StreamLimitError (W-8).
	Start(ctx context.Context, session model.Session, itemID string, req model.PlaybackRequest) (model.PlaybackInfo, error)
	// Authorize resolves a stream token; model.ErrUnauthenticated when it is missing, forged,
	// revoked or expired.
	Authorize(ctx context.Context, token string) (model.PlaybackGrant, error)
	// ProxyEnclosure answers the stream of a direct-play grant without media file (a podcast episode,
	// M6) from the enclosure with Range pass-through after re-checking visibility; errors before the
	// response started: model.ErrNotFound, model.ErrEnclosureUnavailable.
	ProxyEnclosure(ctx context.Context, g model.PlaybackGrant, w http.ResponseWriter, r *http.Request) error
	// OpenGrant opens the media file of a direct-play grant through the paths package after
	// re-checking visibility (model.ErrNotFound otherwise). When the File has a method
	// Done() <-chan struct{}, a close of that channel means the playback was revoked: the
	// handler aborts the response.
	OpenGrant(ctx context.Context, g model.PlaybackGrant) (model.StreamSource, error)
	// HLS returns the HLS output of a grant after re-checking visibility (model.ErrNotFound
	// otherwise). An output the transcoder lost (server restart) is rebuilt and starts at
	// segment; model.ErrTranscodeBusy when the budget stays exhausted.
	HLS(ctx context.Context, g model.PlaybackGrant, segment int) (model.HLSStream, error)
	// Stop ends a playback session of the browser session (model.ErrNotFound for any other).
	Stop(ctx context.Context, session model.Session, playbackID string) error
	// ChapterImage opens the image of chapter idx of a media file of a visible title (concept 13
	// stage 3); model.ErrNotFound for anything that is not visible, not a ULID of a file of the
	// title, or has no image.
	// version is the v of the image URL (library.ChapterImagesVersion); the ETag of the result
	// names the version the image belongs to.
	ChapterImage(ctx context.Context, profile model.Profile, itemID, mediaFileID string, idx int, version string) (model.StreamSource, error)
	// Trickplay returns the preview set of a media file of a visible title (getTrickplay, concept
	// 18); model.ErrNotFound when the title is not visible, the file is not one of its files or the
	// title gets no preview.
	Trickplay(ctx context.Context, profile model.Profile, itemID, mediaFileID string) (model.Trickplay, error)
	// TrickplaySheet opens a sheet of the preview set of a media file of a visible title at its
	// current version (getTrickplaySheet) and returns that version; model.ErrNotFound otherwise.
	TrickplaySheet(ctx context.Context, profile model.Profile, itemID, mediaFileID string, n int) (model.StreamSource, string, error)
	// State reports from memory whether a playback session of the browser session still runs
	// (concept 13); model.ErrNotFound for any other and for one the server does not know.
	State(session model.Session, playbackID string) (model.PlaybackState, error)
	// EndSession ends every playback session of a browser session (logout, profile switch).
	EndSession(ctx context.Context, sessionID int64) error
	// EndAccount ends every playback session of an account (guest revocation).
	EndAccount(ctx context.Context, accountID int64) error
	// EndProfile ends every playback session of a profile (profile deleted).
	EndProfile(ctx context.Context, profileID int64) error
	// RecheckVisibility ends the open direct-play streams whose title their profile may no longer
	// see; called after a change of ratings, ceilings or library rights.
	RecheckVisibility(ctx context.Context) error
	// Report stores a progress event and returns the merged progress (with the watch time of a
	// profile with a daily limit; at the limit its playback sessions are revoked).
	Report(ctx context.Context, profile model.Profile, itemID string, ev model.ProgressEvent) (model.Progress, error)
	// SetWatched sets or removes the check mark of a visible title, or of every visible episode of
	// a season, series or podcast (setItemWatched, concept 20 section 6.4), or model.ErrNotFound.
	SetWatched(ctx context.Context, profile model.Profile, itemID string, watched bool) error
	// SetCollectionWatched sets or removes the check mark of every visible member of a collection
	// (setCollectionWatched, concept 21 O-19), or model.ErrNotFound.
	SetCollectionWatched(ctx context.Context, profile model.Profile, collectionID string, watched bool) error
	// Tracks returns the audio and subtitle tracks of a media file of a visible title (empty id:
	// the primary file), or model.ErrNotFound.
	Tracks(ctx context.Context, profile model.Profile, itemID, mediaFileID string) (model.TrackList, error)
	// Subtitle returns the WebVTT file of the text subtitle track a grant selected; any other
	// track, a bitmap track and an invisible title return model.ErrNotFound.
	Subtitle(ctx context.Context, g model.PlaybackGrant, trackID int64) (model.StreamSource, error)
	// WatchReport returns the minutes per day of a profile of the session's account (K-5); only
	// the primary profile (model.ErrPrimaryProfileRequired), model.ErrNotFound for another
	// account's profile, *model.ValidationError for days outside 1–90 (0 = 30).
	WatchReport(ctx context.Context, session model.Session, profileID int64, days int) (model.WatchReport, error)
	// ReportOffline stores the progress events of offline playback for profiles of the session's
	// account (O-5, AN-10) and returns one result per event in request order; events of other
	// accounts' profiles or of invisible titles are rejected, not errors. *model.ValidationError
	// for an empty or oversized batch or a missing sentAt.
	ReportOffline(ctx context.Context, session model.Session, sentAt time.Time, events []model.OfflineEvent) (model.OfflineEventResult, error)
}

// IntegrationService receives the webhooks of Radarr and Sonarr (package integrations, M9, I-8).
// The administration operations of the same service live in AdminService.
type IntegrationService interface {
	// Receive handles one webhook for the integration the token belongs to. Errors:
	// model.ErrWebhookToken (401), model.ErrWebhookRateLimited (429),
	// model.ErrWebhookPathOutside (422) and *model.ValidationError (422, an acting event without
	// a path). Every other event is accepted and reported as ignored.
	Receive(ctx context.Context, token string, p model.WebhookPayload) (model.WebhookReceipt, error)
}

// RadioService is the webradio of concept 16 stage 1 (package radio, contract 1.17.0, ADR 0025).
// Every method that takes the session acts for its active profile. A station the profile may not
// reach (hidden, or of a country the setting excludes) answers model.ErrNotFound, never a 403.
// Methods that read the catalog answer model.ErrRadioCatalogLoading before the first sync.
type RadioService interface {
	// ListStations and Facets read the in-memory index: only stations of the offer, broken ones
	// only while its switch hide_broken is off. *model.ValidationError for a bad value.
	ListStations(ctx context.Context, session model.Session, q model.RadioQuery) (model.RadioStationPage, error)
	Facets(ctx context.Context, session model.Session, q model.RadioQuery) (model.RadioFacets, error)
	// Station returns one station, broken and missing ones included.
	Station(ctx context.Context, session model.Session, stationID int64) (model.RadioStation, error)
	// Favorites returns the profile's favourites in its order, without those outside the offer.
	Favorites(ctx context.Context, session model.Session) ([]model.RadioStation, error)
	// SetFavoriteOrder stores the complete new order; another set of ids is a
	// *model.ValidationError on field stationIds.
	SetFavoriteOrder(ctx context.Context, session model.Session, stationIDs []int64) error
	AddFavorite(ctx context.Context, session model.Session, stationID int64) error
	RemoveFavorite(ctx context.Context, session model.Session, stationID int64) error
	// Listen starts or joins the station's relay and opens a listen session. Errors:
	// model.ErrNotFound, *model.RadioCapacityError, model.ErrRadioUnreachable,
	// model.ErrRadioNotAudio, *model.WatchLimitError.
	Listen(ctx context.Context, session model.Session, stationID int64) (model.RadioListen, error)
	// Heartbeat keeps a listen session of the profile open. Errors: model.ErrNotFound (unknown or
	// another profile's session), *model.WatchLimitError (the session ended at the limit),
	// model.ErrRadioUnreachable (the relay ended; the handler answers 410).
	Heartbeat(ctx context.Context, session model.Session, listenID string, playing bool) (model.RadioHeartbeat, error)
	// EndListen ends a listen session of the profile (idempotent; model.ErrNotFound for an unknown
	// or another profile's session).
	EndListen(ctx context.Context, session model.Session, listenID string) error
	// Now returns the title timeline of the station's running relay after since (zero = all).
	Now(ctx context.Context, session model.Session, stationID int64, since time.Time) (model.RadioNow, error)
	Preferences(ctx context.Context, session model.Session) (model.RadioPreferences, error)
	// SetPreferences replaces the preferences (*model.ValidationError for a bad value).
	SetPreferences(ctx context.Context, session model.Session, p model.RadioPreferences) (model.RadioPreferences, error)

	// AuthorizeLive resolves the listen token of a live request; a forged token, a token of
	// another listen session, an ended or expired session answer model.ErrUnauthenticated. Every
	// call slides the session's expiry.
	AuthorizeLive(ctx context.Context, listenID, token string) (model.RadioGrant, error)
	// Playlist returns the live playlist; skip is the _HLS_skip query value ("" = full list).
	Playlist(ctx context.Context, g model.RadioGrant, skip string) ([]byte, error)
	// Init returns the fMP4 initialisation segment of a relay generation (model.ErrNotFound
	// outside the window).
	Init(ctx context.Context, g model.RadioGrant, gen int) ([]byte, error)
	// Segment returns one fMP4 segment (model.ErrNotFound outside the window) and a channel that
	// closes when the listen session is revoked, so the handler cuts a running write.
	Segment(ctx context.Context, g model.RadioGrant, n int64) ([]byte, <-chan struct{}, error)
	// Image opens a station image (kind logo; size w96, w256 or w512) as WebP or PNG. admin
	// false applies the viewer rules (outside the offer → model.ErrNotFound); no logo is
	// model.ErrNotFound as well.
	Image(ctx context.Context, stationID int64, kind, size string, webp, admin bool) (model.StreamSource, error)
	// Cover opens the cover of a title (contract 1.19.0, radio_tracks; size w96, w256 or w512) as
	// WebP or PNG; hash is the v of the URL. An unknown, expired or missing one, or another hash,
	// is model.ErrNotFound.
	Cover(ctx context.Context, trackID int64, size, hash string, webp bool) (model.StreamSource, error)

	// Administration (x-visibility admin).
	Config(ctx context.Context) (model.RadioConfig, error)
	// UpdateConfig changes the settings (*model.ValidationError for a value out of range).
	UpdateConfig(ctx context.Context, upd model.RadioConfigUpdate) (model.RadioConfig, error)
	CatalogState(ctx context.Context) (model.RadioCatalogState, error)
	// SyncCatalog queues the catalog sync with manual priority (or names the queued or running
	// one) and returns its job id.
	SyncCatalog(ctx context.Context) (int64, error)
	AdminStations(ctx context.Context, q model.AdminRadioQuery) (model.AdminRadioStationPage, error)
	AdminStation(ctx context.Context, stationID int64) (model.AdminRadioStation, error)
	// UpdateStation applies a patch; a set field locks itself. Errors: model.ErrNotFound,
	// *model.ValidationError.
	UpdateStation(ctx context.Context, stationID int64, patch model.AdminRadioStationPatch) (model.AdminRadioStation, error)
	// Probe checks a stream of the station (streamID 0 = the best ranked) within 10 s. Errors:
	// model.ErrNotFound, model.ErrRadioUnreachable, model.ErrRadioNotAudio.
	Probe(ctx context.Context, stationID, streamID int64) (model.RadioProbe, error)
	// SetLogo stores an uploaded logo (at most model.MaxImageUploadBytes, already limited by the
	// handler) and locks the field logo. Errors: model.ErrNotFound, *model.ValidationError on
	// field file (unsupported_format, too_many_pixels).
	SetLogo(ctx context.Context, stationID int64, r io.Reader) (model.AdminRadioStation, error)
	// DeleteLogo removes an uploaded logo and lifts the lock, so the logo chain runs again.
	DeleteLogo(ctx context.Context, stationID int64) (model.AdminRadioStation, error)
	// CreateStation adds an own station (contract 1.19.0). *model.ValidationError for a bad value,
	// local_address for a stream address or homepage in the local network (F-15).
	CreateStation(ctx context.Context, c model.AdminRadioStationCreate) (model.AdminRadioStation, error)
	// DeleteStation deletes an own station; a catalog station is a *model.ValidationError
	// (stationId not_own), an unknown one model.ErrNotFound.
	DeleteStation(ctx context.Context, stationID int64) error
	// Offer returns the stored offer (contract 1.28.0, concept 19 part B).
	Offer(ctx context.Context) (model.RadioOffer, error)
	// PreviewOffer applies steps to a copy of the stored offer without storing or queueing
	// anything; list (nil: none) asks for a page of a country's stations (*model.ValidationError
	// on steps or list).
	PreviewOffer(ctx context.Context, steps []model.RadioOfferStep, list *model.RadioOfferListQuery) (model.RadioOfferPreview, error)
	// ApplyOffer stores steps on the offer of version; another stored version is
	// model.ErrRadioOfferConflict, a bad step a *model.ValidationError.
	ApplyOffer(ctx context.Context, version int64, steps []model.RadioOfferStep) (model.RadioOfferApplied, error)
	Relays(ctx context.Context) (model.RadioRelays, error)
	// StopListener ends a listen session (ended_by admin); model.ErrNotFound for an unknown or
	// ended one.
	StopListener(ctx context.Context, listenID string) error

	// Session hooks: the login session ended (by model.StoppedByLogout or model.StoppedByRevoked
	// for a profile switch), a profile's sessions ended (by model.StoppedBy*), an account was
	// revoked. Each ends the listen sessions concerned; their next live request answers 401.
	EndSession(ctx context.Context, sessionID int64, by string) error
	EndProfile(ctx context.Context, profileID int64, by string) error
	EndAccount(ctx context.Context, accountID int64) error
}

// LiveService is live TV for the viewers (concept 28 stage 1a, contract 1.46.0, ADR 0046). Every
// method that takes the session acts for its active profile and checks first, in this order, the
// right «Live-TV» of account and profile and then the visibility of the object (RT-12): without
// the right, for a channel outside live_visible_channels and for a live session of another profile
// it answers model.ErrNotFound, never a 403. Throttling (*model.LiveTooFastError), the server caps
// (*model.LiveCapacityError) and states come only after these checks.
type LiveService interface {
	// Home returns the rows of the start page (LS-01): the channels watched last and the
	// favourites, at most 24 each.
	Home(ctx context.Context, session model.Session) (model.LiveHome, error)
	// ListChannels and ChannelFacets read the visible channels; *model.ValidationError for a bad
	// value, *model.LiveTooFastError for a search too often.
	ListChannels(ctx context.Context, session model.Session, q model.LiveChannelQuery) (model.LiveChannelPage, error)
	ChannelFacets(ctx context.Context, session model.Session, q model.LiveChannelQuery) (model.LiveChannelFacets, error)
	Channel(ctx context.Context, session model.Session, channelID int64) (model.LiveChannel, error)
	// Favorites returns the visible favourites in their order.
	Favorites(ctx context.Context, session model.Session) ([]model.LiveChannel, error)
	// SetFavoriteOrder stores the complete order of the visible favourites; another set is a
	// *model.ValidationError on field channelIds.
	SetFavoriteOrder(ctx context.Context, session model.Session, channelIDs []int64) error
	AddFavorite(ctx context.Context, session model.Session, channelID int64) error
	RemoveFavorite(ctx context.Context, session model.Session, channelID int64) error
	// Recent returns the visible channels watched last, newest first (at most 20).
	Recent(ctx context.Context, session model.Session) ([]model.LiveChannel, error)
	ClearRecent(ctx context.Context, session model.Session) error
	// ChannelLogo opens the stored logo of a channel (size w96, w256 or w512) as WebP or PNG. A
	// channel without a stored logo is model.ErrNotFound; an administrator with the primary
	// profile also gets disabled channels (S-4).
	ChannelLogo(ctx context.Context, session model.Session, channelID int64, size string, webp bool) (model.StreamSource, error)

	// CreateSession opens a live session on the device of the sign-in and tunes the channel; it
	// waits up to 3 s for the first segment. Errors: model.ErrNotFound, *model.StreamLimitError,
	// *model.WatchLimitError, *model.LiveTooFastError, *model.LiveCapacityError,
	// model.ErrTranscodeBusy, *model.ValidationError (a track the channel has not).
	CreateSession(ctx context.Context, session model.Session, req model.LiveSessionRequest) (model.LiveSession, error)
	// Tune tunes another channel in the same live session. Besides the errors of CreateSession:
	// model.ErrLiveSuperseded (a newer tune overtook this one), model.ErrLiveSessionGone (the own
	// session ended) and a *model.LiveConflictError. Since stage 3 the request names the direction
	// and the zap list for the preload of the neighbours.
	Tune(ctx context.Context, session model.Session, liveSessionID string, req model.LiveTuneRequest) (model.LiveSession, error)
	// Heartbeat keeps the live session alive. model.ErrLiveSessionGone when the own session ended
	// or the right or the sign-in check (at most 30 s old) fails; *model.WatchLimitError when it
	// ended at the daily limit.
	Heartbeat(ctx context.Context, session model.Session, liveSessionID string, hb model.LiveHeartbeatRequest) (model.LiveHeartbeat, error)
	// SetOutput starts a new output generation (quality, audio track, subtitle track).
	SetOutput(ctx context.Context, session model.Session, liveSessionID string, out model.LiveOutput) (model.LiveSession, error)
	// EndSession ends a live session of the profile (idempotent for an ended one).
	EndSession(ctx context.Context, session model.Session, liveSessionID string) error
	// EndLogin ends the live sessions of a sign-in at once (logout, profile switch, a device
	// signed out); without it they end at the next check of the sign-in, at most 30 s later
	// (AK-L-265). It returns the number ended.
	EndLogin(loginID int64) int

	// AuthorizePlay checks the live token lt of a playlist or segment request for the session and
	// tune of the path: HMAC first, then the session in memory; a playlist request also checks the
	// right and the sign-in at most 30 s old. Every failure is model.ErrNotFound (08 4.2).
	AuthorizePlay(ctx context.Context, liveSessionID string, tune int, token string, playlist bool) (model.LiveGrant, error)
	// Master and Media return the HLS playlists of the tune.
	Master(ctx context.Context, g model.LiveGrant) ([]byte, error)
	Media(ctx context.Context, g model.LiveGrant) ([]byte, error)
	// Segment returns one MPEG-TS segment of an output generation (model.ErrNotFound outside the
	// ring) and a channel that closes when the session ends, so the handler cuts a running write.
	Segment(ctx context.Context, g model.LiveGrant, gen int, n int64) ([]byte, <-chan struct{}, error)
}

// LiveAdminService is the administration of live TV (x-visibility admin, concept 28 stage 1a):
// receivers, diagnosis, sources and imports, channels and settings. No value it returns carries
// an address, a user, a password or a header value of a source (T-28). Unknown ids are
// model.ErrNotFound.
type LiveAdminService interface {
	Overview(ctx context.Context) (model.LiveOverview, error)
	Ingests(ctx context.Context, q model.LiveIngestQuery) ([]model.LiveIngest, error)
	// ReconnectIngest and StopIngest act on the running receiver of a channel (model.ErrNotFound
	// without one).
	ReconnectIngest(ctx context.Context, channelID int64) error
	StopIngest(ctx context.Context, channelID int64) error
	Diagnostics(ctx context.Context) (model.LiveDiagnostics, error)
	Events(ctx context.Context, q model.LiveEventQuery) (model.LiveEventPage, error)

	Sources(ctx context.Context) ([]model.LiveSource, error)
	// TestSource tests a new source (sourceID 0) or an existing one with w overriding its fields;
	// a list gives a preview run. *model.LiveTooFastError, *model.ValidationError.
	TestSource(ctx context.Context, sourceID int64, w model.LiveSourceWrite) (model.LiveSourceTest, error)
	// CreateSource adds a source; *model.ValidationError (an unsupported scheme on field url).
	CreateSource(ctx context.Context, w model.LiveSourceWrite) (model.LiveSource, error)
	Source(ctx context.Context, sourceID int64) (model.LiveSource, error)
	// UpdateSource changes a source. A change of address, credentials, headers or origins needs
	// confirm, the number of running viewers; otherwise a *model.LiveConflictError
	// (confirm_running). confirm nil = not given.
	UpdateSource(ctx context.Context, sourceID int64, w model.LiveSourceWrite, confirm *int) (model.LiveSource, error)
	// DeleteSource removes a source, its orphaned channels too with deleteOrphans; confirm as
	// UpdateSource; model.ErrLiveImportRunning during an import.
	DeleteSource(ctx context.Context, sourceID int64, deleteOrphans bool, confirm *int) error
	// RefreshSource queues the import job and returns its id; model.ErrLiveImportRunning.
	RefreshSource(ctx context.Context, sourceID int64) (int64, error)
	SourceImports(ctx context.Context, sourceID int64) ([]model.LiveImport, error)
	Import(ctx context.Context, importID int64) (model.LiveImport, error)
	ImportItems(ctx context.Context, importID int64, q model.LiveImportItemQuery) (model.LiveImportItemPage, error)
	// Upload stores an uploaded list (kind m3u; the handler limits the body) for 1 hour.
	Upload(ctx context.Context, kind string, r io.Reader) (model.LiveUpload, error)

	AdminChannels(ctx context.Context, q model.AdminLiveChannelQuery) (model.AdminLiveChannelPage, error)
	AdminChannel(ctx context.Context, channelID int64) (model.AdminLiveChannel, error)
	// UpdateChannel changes a channel; a set field locks itself. *model.ValidationError.
	UpdateChannel(ctx context.Context, channelID int64, u model.LiveChannelUpdate) (model.AdminLiveChannel, error)
	// EndChannelNow ends the playback on a disabled or missing channel and returns the number of
	// ended viewers; *model.LiveConflictError (active, changed).
	EndChannelNow(ctx context.Context, channelID int64, confirm *int) (int, error)
	// DeleteChannel deletes a channel without source; *model.LiveConflictError (has_source).
	DeleteChannel(ctx context.Context, channelID int64) error
	// SetChannelStreams stores the complete ranking of the channel's streams.
	SetChannelStreams(ctx context.Context, channelID int64, streamIDs []int64) (model.AdminLiveChannel, error)
	// TestStream checks one stream within 15 s; *model.LiveTooFastError.
	TestStream(ctx context.Context, streamID int64) (model.LiveStreamTest, error)

	Config(ctx context.Context) (model.LiveConfig, error)
	// UpdateConfig changes the settings; *model.ValidationError for a value out of range.
	UpdateConfig(ctx context.Context, u model.LiveConfigUpdate) (model.LiveConfig, error)
}

// LiveNetTargetService resolves fixed targets in the home network for their confirmation
// (x-visibility admin, concept 28 stage H, contract 1.47.0, 04 10.9, 12 4.5) and, since contract
// 1.55.0, proposes them for the blocked entries of a source. Nothing connects to a target.
type LiveNetTargetService interface {
	// Resolve looks up req.Host once and answers the addresses that may be confirmed and the
	// refused ones with their reason; the confirmToken binds host, addresses, ports and protocol
	// to the administrator adminID and the source req.SourceID (0: a new source) for 10 minutes. *model.ValidationError for a host that does not
	// resolve, a network wider than /28 or /124 or more than 16 ports; *model.LiveTooFastError
	// after 10 requests per minute of the same administrator.
	Resolve(ctx context.Context, adminID int64, req model.LiveNetTargetResolve) (model.LiveNetTargetResolution, error)
	// Proposal computes the fixed targets proposed for the blocked entries of a source (contract
	// 1.55.0, ninth addendum to question 37), with a token bound to adminID and the source for 10
	// minutes; only reads. model.ErrNotFound for an unknown source.
	Proposal(ctx context.Context, adminID, sourceID int64) (model.LiveNetTargetProposal, error)
	// AcceptProposal stores the proposal its token binds as confirmed targets of the source through
	// the write of updateLiveSource and returns the source: *model.ValidationError for an invalid
	// token (token invalid) or a rule (enabled interface_missing), *model.LiveConflictError changed
	// when targets or blocked entries changed since the proposal, confirm_running as UpdateSource.
	AcceptProposal(ctx context.Context, sourceID int64, a model.LiveNetTargetProposalAccept, confirm *int) (model.LiveSource, error)
}

// The channel management of live TV (x-visibility admin, concept 28 stage 1b, contract 1.48.0):
// small services per area, so groups, bulk changes, duplicates, the logo upload and the held back
// list can be built apart. A nil service answers 501 on its operations. Unknown ids are
// model.ErrNotFound; a bad value is a *model.ValidationError.

// LiveGroupService manages the channel groups (LA-08). Groups are no rights.
type LiveGroupService interface {
	// Groups returns every group in its order, hidden ones too.
	Groups(ctx context.Context) ([]model.LiveGroup, error)
	// CreateGroup adds an own group at the end of the order; w.Name is required. ChannelIDs sets
	// its channels and their lock groups.
	CreateGroup(ctx context.Context, w model.LiveGroupWrite) (model.LiveGroup, error)
	// UpdateGroup changes a group; a new name of a group from a source locks the name, ChannelIDs
	// replaces the members and sets the lock groups of every channel that joins or leaves.
	UpdateGroup(ctx context.Context, groupID int64, w model.LiveGroupWrite) (model.LiveGroup, error)
	// DeleteGroup deletes a group and its memberships, never a channel; a *model.LiveConflictError
	// (from_source) for a group a source still delivers.
	DeleteGroup(ctx context.Context, groupID int64) error
	// SetGroupOrder stores the complete order of every group and returns the groups in it; another
	// set is a *model.ValidationError on field groupIds.
	SetGroupOrder(ctx context.Context, groupIDs []int64) ([]model.LiveGroup, error)
}

// LiveBulkService applies one action of the BulkBar (LA-05) to many channels.
type LiveBulkService interface {
	// BulkUpdateChannels changes the channels of req in batches of 500 in one transaction and
	// locks the changed fields; a number another channel holds is an entry number_taken of the
	// result, not an error.
	BulkUpdateChannels(ctx context.Context, req model.LiveBulkRequest) (model.LiveBulkResult, error)
}

// LiveMergeService suggests duplicates and merges or splits channels (LA-07, LA-06, 07 7.4).
type LiveMergeService interface {
	// Duplicates computes the suggestions per request, without the dismissed pairs.
	Duplicates(ctx context.Context, q model.LiveDuplicateQuery) (model.LiveDuplicatePage, error)
	// DismissDuplicate remembers every pair of channelIDs as «Kein Duplikat» (idempotent).
	DismissDuplicate(ctx context.Context, channelIDs []int64) error
	// PreviewMerge says what MergeChannels would do and changes nothing.
	PreviewMerge(ctx context.Context, req model.LiveMergeRequest) (model.LiveMergePreview, error)
	// MergeChannels merges req.MergeIDs into req.KeepID in one transaction and ends the receivers
	// of the given up channels within 5 s; confirm is the number of their viewers (nil = not
	// given), otherwise a *model.LiveConflictError (confirm_running). It returns the channel that
	// stays.
	MergeChannels(ctx context.Context, req model.LiveMergeRequest, confirm *int) (model.AdminLiveChannel, error)
	// SplitStream makes a stream of the channel the only stream of a new channel and returns it;
	// confirm as MergeChannels when the receiver runs on this stream, *model.LiveConflictError
	// (last_stream) for the only stream.
	SplitStream(ctx context.Context, channelID, streamID int64, confirm *int) (model.AdminLiveChannel, error)
}

// LiveLogoUploadService stores an own logo of a channel (LA-06, 12 SM-13).
type LiveLogoUploadService interface {
	// UploadLogo takes PNG only, recognised by the content (at most model.MaxLiveLogoBytes, the
	// handler limits the body; any other format is unsupported_format), checks the size before it
	// decodes, stores the logo encoded anew as PNG, sets the logo mode upload with the lock logo and
	// returns the channel. A *model.ValidationError on field file (required, unsupported_format,
	// too_many_pixels, invalid_value).
	UploadLogo(ctx context.Context, channelID int64, r io.Reader) (model.AdminLiveChannel, error)
}

// LiveHeldImportService takes over a held back channel list (LA-04, 07 7.3).
type LiveHeldImportService interface {
	// ApplyHeldImport queues the job that applies exactly the list the held run read and returns
	// its id: a *model.LiveConflictError (not_held) for a run that is not the newest held one of
	// its source, (changed) when the rules of the source changed since; model.ErrLiveImportRunning.
	ApplyHeldImport(ctx context.Context, importID int64) (int64, error)
}

// LiveProgrammeService is the programme guide for the viewers (concept 28 stage 2, contract
// 1.49.0, 09 8). Every method checks the right «Live-TV» first and then the visibility of the
// channel (RT-12): without it model.ErrNotFound, never a 403; only then model.ErrLiveEPGRebuilding
// while the programme data are rebuilt and a *model.ValidationError for values. Programmes never
// pass an age check (LTV-015).
type LiveProgrammeService interface {
	// Guide answers one page of the visible channels of the filter with their programmes in the
	// window; a *model.ValidationError (to, from) for a window longer than 6 hours or outside the
	// look-back and the preview.
	Guide(ctx context.Context, session model.Session, q model.LiveGuideQuery) (model.LiveGuide, error)
	// ChannelProgrammes answers the programme of a channel on day (YYYY-MM-DD) in the IANA zone tz,
	// with the gaps; a *model.ValidationError (tz, day).
	ChannelProgrammes(ctx context.Context, session model.Session, channelID int64, day, tz string) (model.LiveDayProgramme, error)
	// Programme resolves a LiveProgrammeRef again; a programme no longer found is model.ErrNotFound.
	Programme(ctx context.Context, session model.Session, ref string) (model.LiveProgramme, error)
	// SearchProgrammes searches titles and episode titles (each word a plain string, never a
	// search syntax) or lists genres; *model.LiveTooFastError for a search too often.
	SearchProgrammes(ctx context.Context, session model.Session, q model.LiveProgrammeSearch) (model.LiveProgrammeSearchPage, error)
	// ProgrammeImage opens a stored programme image of key in width size (w320, w640, w1280) as
	// WebP or JPEG; model.ErrNotFound without the right, for an unknown key, with images off or
	// after a failed fetch.
	ProgrammeImage(ctx context.Context, session model.Session, key, size string, webp bool) (model.StreamSource, error)
}

// LiveReminderService manages the reminders of the active profile (stage 2, 09 10). The right and
// the ownership come first (RT-12): a reminder of another profile is model.ErrNotFound like an
// unknown one.
type LiveReminderService interface {
	// Reminders answers the reminders of programmes that have not ended, by start.
	Reminders(ctx context.Context, session model.Session, offset, limit int) (model.LiveReminderPage, error)
	// CreateReminder sets a reminder lead minutes before the programme ref; created is false when
	// the open one of this programme exists already (it is returned). model.ErrLiveProgrammePast,
	// model.ErrLiveNoEPG, a *model.ValidationError (programmeRef limit) over
	// model.MaxLiveOpenReminders open ones.
	CreateReminder(ctx context.Context, session model.Session, ref string, lead int) (r model.LiveReminder, created bool, err error)
	// UpdateReminder sets a new lead time; model.ErrLiveProgrammePast for a reminder that is no
	// longer open or whose programme is over.
	UpdateReminder(ctx context.Context, session model.Session, reminderID string, lead int) (model.LiveReminder, error)
	// DeleteReminder deletes the reminder (RD-20).
	DeleteReminder(ctx context.Context, session model.Session, reminderID string) error
}

// LiveNotifyTitlesService reads the switch of the active profile for titles in reminders outside
// the bell (stage 2, SM-56, getMyChannels). The switch is written through
// model.ChannelSettingUpdate.LiveTitles (NotifyService.UpdateChannel).
type LiveNotifyTitlesService interface {
	// LiveTitles answers the switch; ok is false without an active profile or without the right
	// «Live-TV» (the answer leaves liveTitles out).
	LiveTitles(ctx context.Context, session model.Session) (t model.LiveNotifyTitles, ok bool, err error)
}

// LiveEPGSourceService manages the EPG sources of the administration (stage 2, LA-10, 09 2, 3).
// No answer carries the address of a source (T-28).
type LiveEPGSourceService interface {
	EPGSources(ctx context.Context) ([]model.LiveEPGSource, error)
	// TestEPGSource reads at most the first 5 MiB of a new (epgSourceID 0) or an existing source
	// and stores nothing; *model.LiveTooFastError, *model.ValidationError.
	TestEPGSource(ctx context.Context, epgSourceID int64, w model.LiveEPGSourceWrite) (model.LiveEPGSourceTest, error)
	// CreateEPGSource adds a source and queues its first import; *model.ValidationError.
	CreateEPGSource(ctx context.Context, w model.LiveEPGSourceWrite) (model.LiveEPGSource, error)
	// UpdateEPGSource changes a source; a change of its fixed targets ends a running import.
	UpdateEPGSource(ctx context.Context, epgSourceID int64, w model.LiveEPGSourceWrite) (model.LiveEPGSource, error)
	// DeleteEPGSource removes a source with its targets, runs, programme data and mappings;
	// model.ErrLiveImportRunning.
	DeleteEPGSource(ctx context.Context, epgSourceID int64) error
	// RefreshEPGSource queues an import and returns its job id; model.ErrLiveImportRunning,
	// *model.LiveTooFastError, *model.ValidationError (uploadId file_missing).
	RefreshEPGSource(ctx context.Context, epgSourceID int64) (int64, error)
	// AcceptHeldEPGImport imports the file of the newest held run without the check and returns
	// the job id; a *model.LiveConflictError (not_held), model.ErrLiveImportRunning.
	AcceptHeldEPGImport(ctx context.Context, epgSourceID int64) (int64, error)
	// SetEPGSourceOrder sets the complete order; another set is a *model.ValidationError
	// (epgSourceIds).
	SetEPGSourceOrder(ctx context.Context, epgSourceIDs []int64) ([]model.LiveEPGSource, error)
	// EPGImports answers the newest 10 runs of a source.
	EPGImports(ctx context.Context, epgSourceID int64) ([]model.LiveEPGImport, error)
}

// LiveEPGMappingService maps channels to EPG channels (stage 2, LA-11, 09 5): exactly one mapping
// per channel (DR-19), automatic only by an id (E-28-26 (a)).
type LiveEPGMappingService interface {
	EPGMappings(ctx context.Context, q model.LiveEPGMappingQuery) (model.LiveEPGMappingPage, error)
	// SetEPGMapping maps a channel by hand or marks it «bewusst ohne»; model.ErrNotFound for an
	// unknown channel, a *model.ValidationError (xmltvId not_found) for an unknown EPG channel.
	SetEPGMapping(ctx context.Context, channelID int64, w model.LiveEPGMappingWrite) (model.LiveEPGMapping, error)
	// RemoveEPGMapping removes the mapping (idempotent); model.ErrNotFound for an unknown channel.
	RemoveEPGMapping(ctx context.Context, channelID int64) error
	// AcceptEPGSuggestions turns suggestions into manual mappings and returns their number.
	AcceptEPGSuggestions(ctx context.Context, a model.LiveEPGSuggestionAccept) (int, error)
	// RunEPGAutoMapping maps the channels without a mapping by an id; model.ErrLiveImportRunning
	// while an EPG import runs.
	RunEPGAutoMapping(ctx context.Context) (model.LiveEPGAutoMappingResult, error)
	// SearchEPGChannels searches the EPG channels of all sources (q at least 2 characters).
	SearchEPGChannels(ctx context.Context, q string, limit int) ([]model.LiveEPGChannel, error)
}

// LiveScheduleService manages the named reception schedules of the administration (stage 3,
// contract 1.50.0, LA-09, 07 3.4). A change takes effect within 5 s and ends no running playback.
type LiveScheduleService interface {
	// Schedules answers every schedule by name with its windows and the number of its channels.
	Schedules(ctx context.Context) ([]model.LiveSchedule, error)
	// CreateSchedule adds a schedule: a *model.ValidationError for a missing name or window, a name
	// taken (name taken), an unknown zone (timeZone) or a window that starts where it ends.
	CreateSchedule(ctx context.Context, w model.LiveScheduleWrite) (model.LiveSchedule, error)
	// UpdateSchedule changes the given fields; model.ErrNotFound, *model.ValidationError as above.
	UpdateSchedule(ctx context.Context, scheduleID int64, w model.LiveScheduleWrite) (model.LiveSchedule, error)
	// DeleteSchedule sets the channels of the schedule back to the default in the same transaction,
	// deletes it and returns their number; a *model.LiveConflictError (default_schedule) for the
	// default schedule, model.ErrNotFound.
	DeleteSchedule(ctx context.Context, scheduleID int64) (channelsReset int, err error)
}

// LiveSourceSwitchService switches a running receiver to the next stream of its channel (stage 3,
// contract 1.50.0, LA-12).
type LiveSourceSwitchService interface {
	// SwitchIngestSource connects the next stream in rank; model.ErrNotFound without a running
	// receiver, a *model.LiveConflictError (no_other_source) without a further stream outside
	// quarantine.
	SwitchIngestSource(ctx context.Context, channelID int64) error
}

// LiveSeekService plays a live session from a time of its own session buffer (stage 4, contract
// 1.51.0, seekLiveSession, 05 4.5, 10 6).
type LiveSeekService interface {
	// Seek plays the live session on from at: on the original path a new start position in the same
	// playlist, with a transcode a new output generation from the keyframe before at (W-1). A time
	// before the window plays from its start, one after the live edge from the live edge.
	// model.ErrNotFound for an unknown session, one of another profile and one without the right
	// «Timeshift» or without a session buffer (the same 404); model.ErrLiveSessionGone,
	// *model.LiveTooFastError (more than 2 in 10 s), model.ErrTranscodeBusy.
	Seek(ctx context.Context, session model.Session, liveSessionID string, at time.Time) (model.LiveSession, error)
}

// LiveStorageService manages the storage location «Timeshift» of the administration (stage 4,
// contract 1.51.0, LA-16, 10 10). The handlers answer every role but timeshift with 404 before they
// call it (W-6), so it knows only that role.
type LiveStorageService interface {
	// Storage answers the location with its health and use and the orphans: sums only.
	Storage(ctx context.Context) (model.LiveStorage, error)
	// Candidates answers the writable mounted folders the location may move to; never a media root
	// or /config, in sandbox mode only the folder below the cache.
	Candidates(ctx context.Context) ([]model.LiveStorageCandidate, error)
	// Validate runs the checks for path: a *model.ValidationError (path not_candidate) for a path
	// outside Candidates, model.ErrSandbox for a folder other than the one below the cache in
	// sandbox mode (no write probe there).
	Validate(ctx context.Context, path string) (model.LiveStorageValidation, error)
	// SetLocation moves the location to path after every check passed: *model.ValidationError
	// (path not_candidate, not_responding or the name of the failed check), model.ErrSandbox as
	// Validate. A folder with a renewal needs its confirmation: *model.ValidationError
	// (confirmation required or changed), before anything is written.
	SetLocation(ctx context.Context, path, confirmation string) (model.LiveStorageLocation, error)
	// SetReserve changes the reserve of the location (LTV-019.13); nil fields keep their value.
	// *model.ValidationError (reserve.bytes, reserve.pct out_of_range); a location that is not set
	// up is *model.LiveConflictError no_location.
	SetReserve(ctx context.Context, u model.LiveStorageReserveUpdate) (model.LiveStorageLocation, error)
	// Check checks the location now and answers it with its health.
	Check(ctx context.Context) (model.LiveStorageLocation, error)
	// Cleanup removes the files of ended session buffers now and answers what it removed.
	Cleanup(ctx context.Context) (model.LiveStorageCleanup, error)
}

// LiveRecordingService is the private recordings of the viewers (stage 5, contract 1.52.0, 11-dvr.md,
// ADR 0053; package live/dvr). Every method checks first the right of the active profile and then
// the ownership of the row (RT-12): without them model.ErrNotFound, the same 404 as an unknown row.
// The right is «Aufnahmen» (model.LiveRights.Recordings); the exception A-12 lets the primary
// profile list, read, measure and delete the recordings of a profile of its account with an age
// limit also without its own «Live-TV» (never edit, stop or, without «Live-TV», its appointments).
// Only then values (*model.ValidationError, model.LiveRecordingCreate.Validate), states
// (*model.LiveRecordingConflictError) and capacity.
type LiveRecordingService interface {
	// Recordings answers one page of the own recordings or, with q.ProfileID, of a profile of the
	// account with an age limit for the primary profile (appointments read only).
	Recordings(ctx context.Context, session model.Session, q model.LiveRecordingQuery) (model.LiveRecordingPage, error)
	// Usage answers the storage of the account as the profile (profileID 0) or, for the primary
	// profile, a profile with an age limit sees it.
	Usage(ctx context.Context, session model.Session, profileID int64) (model.LiveRecordingUsage, error)
	// Preview answers times, expected size and warnings of a request; it stores nothing.
	// model.ErrLiveProgrammePast, model.ErrLiveNoEPG, *model.ValidationError.
	Preview(ctx context.Context, session model.Session, c model.LiveRecordingCreate) (model.LiveRecordingPreview, error)
	// Create stores a recording; Created false when the same one existed (RD-10). An instant
	// recording only: model.ErrLiveQuotaFull, model.ErrLiveStorageFull,
	// model.ErrLiveStorageUnavailable, *model.LiveCapacityError.
	Create(ctx context.Context, session model.Session, c model.LiveRecordingCreate) (model.LiveRecordingCreated, error)
	Recording(ctx context.Context, session model.Session, recordingID string) (model.LiveRecording, error)
	// Update changes a row of the own profile; *model.LiveRecordingConflictError (changed) for
	// another rev.
	Update(ctx context.Context, session model.Session, recordingID string, u model.LiveRecordingUpdate) (model.LiveRecording, error)
	// Stop ends a running recording and keeps it; an ended one is answered as it is.
	Stop(ctx context.Context, session model.Session, recordingID string) (model.LiveRecording, error)
	// Delete deletes a recording or an appointment; *model.LiveRecordingConflictError (running).
	Delete(ctx context.Context, session model.Session, recordingID string) error
	// DeleteMany deletes up to 200 like Delete and names the skipped ones (not_found, running).
	DeleteMany(ctx context.Context, session model.Session, recordingIDs []string) (model.LiveRecordingsDeleted, error)
	// Warnings answers the own appointments and running recordings with a warning, by start.
	Warnings(ctx context.Context, session model.Session) ([]model.LiveRecordingWarnings, error)
	// ProfileRecordings answers the profiles with an age limit for the primary profile (LS-14) with
	// their total; model.ErrNotFound for every other profile.
	ProfileRecordings(ctx context.Context, session model.Session, offset, limit int) ([]model.LiveProfileRecordings, int, error)
}

// LiveRuleService is the series and recurring recordings of the viewers (stage 6, contract 1.53.0,
// 08 2.5, 3.6, 11-dvr.md 2.1, 2.4, 3.5; package live/dvr). Every method checks first the right of
// the active profile and then the ownership of the rule (RT-12): without them model.ErrNotFound,
// the same 404 as an unknown rule. The right is «Aufnahmen»; the primary profile reads (Rules with
// q.ProfileID, Rule) the rules of a profile of its account with an age limit only with its own
// «Live-TV» (A-12 is for recordings only) and never changes them. Only then values
// (*model.ValidationError: model.LiveRuleCreate.Validate, model.LiveRuleUpdate.Validate), the
// programme (model.ErrLiveNoEPG, model.ErrLiveProgrammePast) and states
// (*model.LiveRuleConflictError).
type LiveRuleService interface {
	// Rules answers one page of the own rules or, with q.ProfileID, of a profile of the account
	// with an age limit for the primary profile (read only); Upcoming and Skipped are nil.
	Rules(ctx context.Context, session model.Session, q model.LiveRuleQuery) (model.LiveRulePage, error)
	// Preview answers what a rule would plan; it stores nothing. With ruleID the change of that own
	// rule (DropsOnKeepLast).
	Preview(ctx context.Context, session model.Session, ruleID string, c model.LiveRuleCreate) (model.LiveRulePreview, error)
	// Create stores a rule and plans its appointments; Created false when the same rule existed
	// (RD-10).
	Create(ctx context.Context, session model.Session, c model.LiveRuleCreate) (model.LiveRuleCreated, error)
	// Rule answers a rule with Upcoming and Skipped.
	Rule(ctx context.Context, session model.Session, ruleID string) (model.LiveRule, error)
	// Update changes an own rule and its scheduled appointments; *model.LiveRuleConflictError
	// (changed, rule_exists).
	Update(ctx context.Context, session model.Session, ruleID string, u model.LiveRuleUpdate) (model.LiveRule, error)
	// Delete ends an own rule; deleteRecordings also deletes its recordings (running ones stay).
	Delete(ctx context.Context, session model.Session, ruleID string, deleteRecordings bool) error
	// ClearEpisodes empties the memory of the episodes of an own rule.
	ClearEpisodes(ctx context.Context, session model.Session, ruleID string) error
}

// ProfileLiveUsageService answers the number and the size of the recordings of a profile for the
// dialog that deletes it (stage 5, getProfileLiveUsage, DR-04). model.ErrPrimaryProfileRequired
// for another profile than the primary one, model.ErrNotFound for a profile of another account.
type ProfileLiveUsageService interface {
	ProfileLiveUsage(ctx context.Context, session model.Session, profileID int64) (model.ProfileLiveUsage, error)
}

// LiveRecordingStorageService is the location «Aufnahmen» of the administration (stage 5, LA-16,
// 11 10; package live/storage): the methods of LiveStorageService for the role recordings (Storage
// answers its locations, active and read_only, the use per account and the orphan files; Cleanup
// is not called) and the deletion of the orphan files. In sandbox mode a folder outside the cache
// is model.ErrSandbox (Z-2).
type LiveRecordingStorageService interface {
	LiveStorageService
	// DeleteOrphanRecordingFiles deletes the files without a recording when confirm is their number
	// now; otherwise a *model.LiveConflictError (orphans_changed with Files, no_location).
	DeleteOrphanRecordingFiles(ctx context.Context, confirm int) (model.LiveOrphanRecordingsDeleted, error)
	// SetCap sets the limit «Aufnahmen insgesamt höchstens» (LA-16; 0 = no limit): a
	// *model.ValidationError (capBytes out_of_range), a *model.LiveConflictError (no_location).
	SetCap(ctx context.Context, capBytes int64) (model.LiveStorageLocation, error)
}

// LiveRecordingAdmin is what the administration asks the recordings (stage 5): what an update would
// interrupt (getLiveOverview.updateImpact, installUpdate, E-28-48 (a)).
type LiveRecordingAdmin interface {
	UpdateImpact(ctx context.Context) (model.LiveUpdateImpact, error)
}
