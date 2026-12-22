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
	// SwitchMulticast asks it to switch the multicast companion on or off (concept 33): the errors
	// of InstallUpdate, model.ErrCompanionSwitching, model.ErrUpdaterOutdated. While an order runs,
	// InstallUpdate, RestartServer, the restores and CreateBackup answer model.ErrCompanionSwitching.
	// MulticastControl reports what the updater knows and can do, and the last order.
	InstallUpdate(ctx context.Context) (model.UpdateInstall, error)
	InstallStatus(ctx context.Context) (model.UpdateInstall, error)
	SwitchMulticast(ctx context.Context, on bool) (model.LiveMulticastOrder, error)
	MulticastControl(ctx context.Context) model.LiveMulticastControl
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

// LiveService is live TV («Fernsehen», concept 31 package 1, contract 1.58.0; package live). The
// viewer side reads only the in-memory catalog and the rights the session carries (K31-N-02); a
// failed check of the order of section 5.8 is model.ErrNotFound, never another code.
type LiveService interface {
	// ListChannels returns the enabled channels, ordered by name, then id (since contract 1.59.0
	// by number, then id), and the groups with at least one of them in the order of the
	// administration (package 10; the service builds them, rule 12). Without the right of the
	// account and of the profile (Account.LiveTV, Profile.LiveTV): model.ErrNotFound. r is the
	// request: away from home the channels «Nur im Heimnetz» are left out (since contract 1.59.0).
	ListChannels(ctx context.Context, r *http.Request, session model.Session) (model.LiveChannelList, error)
	// ServeStream answers getLiveChannelStream. Before the first byte it writes nothing and returns
	// the refusal for the handler to map: model.ErrNotFound (no right, unknown or disabled channel,
	// a cookie request from another site), model.ErrLiveSlotsBusy, *model.WatchLimitError,
	// *model.StreamLimitError, model.ErrLiveNoSignal. Once admitted it
	// writes the status, the headers and the stream itself and returns nil when the response ends.
	ServeStream(w http.ResponseWriter, r *http.Request, session model.Session, channelID int64) error
	// Enabled reports SessionInfo.liveTv: the right of the account and of the active profile and at
	// least one enabled channel the device at the place of r sees (as ListChannels). In memory only.
	Enabled(r *http.Request, session model.Session) bool

	// Administration (x-visibility admin). The address never leaves the service.
	// ListSources returns every source with its runtime state, ordered by name, then id.
	ListSources(ctx context.Context) ([]model.LiveSource, error)
	// CreateSource stores a source of the kind stream and its one channel. *model.ValidationError on
	// name (required, too_long) or address (model.LiveAddress*).
	CreateSource(ctx context.Context, in model.LiveSourceInput) (model.LiveSource, error)
	// UpdateSource changes the set fields; a new address ends a running reception and closes the
	// connections of the source. model.ErrNotFound, *model.ValidationError as CreateSource.
	UpdateSource(ctx context.Context, sourceID int64, in model.LiveSourceInput) (model.LiveSource, error)
	// DeleteSource removes the source and its channel and ends a running reception;
	// model.ErrNotFound for an unknown one. With onlySetup a source saved already stays:
	// model.ErrLiveSetupDone.
	DeleteSource(ctx context.Context, sourceID int64, onlySetup bool) error

	// Contract 1.59.0 (concept 31 packages 2 to 8).

	// Viewers. The binary handlers check like ServeStream (404 when a check of 5.8 fails) and
	// write the answer themselves once admitted.
	// ServeHLSPlaylist answers getLiveHlsPlaylist: model.ErrNotFound, model.ErrLiveSlotsBusy (also
	// *model.LiveSlotsBusyError), *model.WatchLimitError, *model.StreamLimitError,
	// model.ErrLiveConversionsBusy, model.ErrLiveNotPlayable,
	// model.ErrLiveTooManyRequests, model.ErrLiveNoSignal (package 4).
	ServeHLSPlaylist(w http.ResponseWriter, r *http.Request, session model.Session, channelID int64) error
	// ServeHLSInit answers getLiveHlsInit; an unknown generation is model.ErrNotFound (package 4).
	ServeHLSInit(w http.ResponseWriter, r *http.Request, session model.Session, channelID int64, gen int) error
	// ServeHLSSegment answers getLiveHlsSegment; a segment outside the window is model.ErrNotFound,
	// a used up watch time *model.WatchLimitError (package 4).
	ServeHLSSegment(w http.ResponseWriter, r *http.Request, session model.Session, channelID, n int64) error
	// ServeLogo answers getLiveChannelLogo from the cache; without a logo model.ErrNotFound, never a
	// request to the provider (package 6).
	ServeLogo(w http.ResponseWriter, r *http.Request, session model.Session, channelID int64) error
	// ServeAdminLogo answers getAdminLiveChannelLogo from the cache for any channel of the catalog;
	// without a logo model.ErrNotFound.
	ServeAdminLogo(w http.ResponseWriter, r *http.Request, channelID int64) error
	// GuideAnswer answers getLiveGuide: the programmes per channel of ListChannels in the window and
	// how far the programme data of those channels reaches (DataUntil); model.ErrNotFound without
	// the right, *model.ValidationError on from and hours (package 6).
	GuideAnswer(ctx context.Context, r *http.Request, session model.Session, window model.LiveGuideWindow) (model.LiveGuide, error)
	// PutFavorite and DeleteFavorite mark and unmark a channel for the active profile, idempotent;
	// model.ErrNotFound for a channel the profile may not watch from the place of r (package 8).
	PutFavorite(ctx context.Context, r *http.Request, session model.Session, channelID int64) error
	DeleteFavorite(ctx context.Context, r *http.Request, session model.Session, channelID int64) error
	// SetPause answers setLivePause (package 11): state is paused, playing or live, for the running
	// stream or browser of the player of r on the channel; model.ErrNotFound without one or without
	// the right, *model.LivePauseUnavailableError for a refused new pause.
	SetPause(ctx context.Context, r *http.Request, session model.Session, channelID int64, state string) (model.LivePause, error)

	// Administration (x-visibility admin). session is the administrator's, for the rate limit and
	// the log of a probe and for who decided a grant.
	// Probe tells what an input is without storing it: *model.LiveProbeError,
	// *model.ValidationError (address), model.ErrLiveSlotsBusy,
	// model.ErrLiveTooManyRequests after 10 probes a minute (package 3, Xtream and HLS 5, guide 6).
	Probe(ctx context.Context, session model.Session, address string) (model.LiveProbe, error)
	// CreateSourceFile stores a list from an uploaded file; *model.ValidationError (name, file),
	// *model.LiveProbeError (package 3).
	CreateSourceFile(ctx context.Context, in model.LiveSourceFile) (model.LiveSource, error)
	// UpdateSourceFile syncs a list from a file with a new version; model.ErrNotFound,
	// *model.ValidationError (file not_a_file_source), *model.LiveProbeError (package 3).
	UpdateSourceFile(ctx context.Context, sourceID int64, in model.LiveSourceFile) (model.LiveSyncResult, error)
	// RefreshSource syncs a list or a login by hand; model.ErrNotFound,
	// *model.LiveProbeError (not_syncable answers 409) (package 3, Xtream 5).
	RefreshSource(ctx context.Context, sourceID int64, force bool) (model.LiveSyncResult, error)
	// SearchAdminChannels answers a page of the channels narrowed by a filter, with the counts per
	// filter value on the first page; *model.ValidationError (package 14.4).
	SearchAdminChannels(ctx context.Context, in model.LiveAdminChannelQuery) (model.LiveAdminChannelPage, error)
	// UpdateChannel changes the set fields; model.ErrNotFound (also an unknown group),
	// *model.ValidationError, *model.LiveFieldError (number_taken, keep_warm_exceeds_slots),
	// *model.LiveQualityInUseError (entryId, concept 34) (package 3, groups 10).
	UpdateChannel(ctx context.Context, channelID int64, in model.LiveChannelInput) (model.LiveAdminChannel, error)
	// UpdateChannels makes one change for several channels (ids or a selection), or with DryRun
	// plans it; unknown ids are skipped; model.ErrNotFound for an unknown group,
	// *model.ValidationError, *model.LiveFieldError (keep_warm_exceeds_slots, too_many_groups),
	// model.ErrLiveSelectionChanged (a selection found another number inside the write)
	// (package 3, groups 10, bulk 14.4).
	UpdateChannels(ctx context.Context, in model.LiveChannelsInput) (model.LiveChannelsResult, error)
	// UpdateGroups, MoveGroup and DeleteGroups change groups in bulk (package 14.4):
	// model.ErrNotFound (MoveGroup), *model.ValidationError (ids, position).
	UpdateGroups(ctx context.Context, ids []int64, hidden bool) (int, error)
	MoveGroup(ctx context.Context, groupID int64, position int) error
	DeleteGroups(ctx context.Context, ids []int64, dryRun bool) (model.LiveGroupsDeleted, error)
	// Channel lists in guided steps (concept 34, contract 1.62.0). model.ErrNotFound for an unknown
	// source or list everywhere.
	// SearchEntries answers the tiles of a source, ListSuggestions the suggestions for channel lists
	// from it: model.ErrLiveNoSourceList for programme data, *model.ValidationError.
	SearchEntries(ctx context.Context, sourceID int64, in model.LiveEntrySearch) (model.LiveEntryPage, error)
	ListSuggestions(ctx context.Context, sourceID int64) ([]model.LiveListSuggestion, error)
	// ServeEntryLogo answers getAdminLiveEntryLogo, from the cache or fetched now; model.ErrNotFound
	// without a logo.
	ServeEntryLogo(w http.ResponseWriter, r *http.Request, entryID int64) error
	// Lists and ListMembers read the channel lists.
	Lists(ctx context.Context) (model.LiveLists, error)
	ListMembers(ctx context.Context, groupID int64) ([]model.LiveListMember, error)
	// Setup and SaveSetup read and replace the draft of a source; model.ErrLiveSetupDone for one that
	// was saved, *model.ValidationError. SaveSetup returns the new revision; model.ErrLiveSetupChanged when
	// the stored one is not in.Revision.
	Setup(ctx context.Context, sourceID int64) (model.LiveSetup, error)
	SaveSetup(ctx context.Context, sourceID int64, in model.LiveSetup) (int64, error)
	// SaveLists stores changed channel lists in one transaction, or with DryRun says what it would do;
	// model.ErrLiveSetupDone, model.ErrLiveSetupChanged, *model.ValidationError, *model.LiveFieldError (name taken,
	// too_many_groups).
	SaveLists(ctx context.Context, in model.LiveListsSave) (model.LiveListsSaved, error)
	// MatchEntries maps channels to programme data without storing it (guideSourceID 0: no choice), with
	// removed out of television; *model.ValidationError.
	MatchEntries(ctx context.Context, refs, removed []model.LiveEntryRef, guideSourceID int64) (model.LiveEntryMatches, error)
	// SetGrantInterface moves the granted multicast groups of a source to another interface;
	// *model.ValidationError (interface unknown_interface, no_grants).
	SetGrantInterface(ctx context.Context, sourceID int64, name string) error
	// ListSourceGroups, PreviewSourceList, ApplySourceList and MarkSourceEntriesSeen work on the
	// channel list of a list or a login (package 14.3): model.ErrNotFound, model.ErrLiveNoSourceList,
	// model.ErrLiveListChanged (apply, «nicht mehr als neu»), *model.ValidationError.
	ListSourceGroups(ctx context.Context, sourceID int64, in model.LiveListGroupQuery) (model.LiveListGroupPage, error)
	PreviewSourceList(ctx context.Context, sourceID int64, in model.LiveListQuery) (model.LiveListPage, error)
	ApplySourceList(ctx context.Context, sourceID int64, in model.LiveListApply) (model.LiveListApplied, error)
	MarkSourceEntriesSeen(ctx context.Context, sourceID int64, in model.LiveSeenInput) (int, error)
	// DismissSyncReport closes the report of the last sync; model.ErrNotFound (package 14.4).
	DismissSyncReport(ctx context.Context, sourceID int64) error
	// Underway reports what is still prepared for new channels (package 14.3).
	Underway(ctx context.Context) (model.LiveUnderway, error)
	// ListGroups, CreateGroup, UpdateGroup, DeleteGroup and SetGroupOrder manage the channel groups
	// (package 10; UpdateGroup renames or hides, package 12): model.ErrNotFound for an unknown group,
	// *model.ValidationError (name, groupIds), *model.LiveFieldError (name taken, too_many_groups).
	ListGroups(ctx context.Context) ([]model.LiveAdminGroup, error)
	CreateGroup(ctx context.Context, name string) (model.LiveAdminGroup, error)
	UpdateGroup(ctx context.Context, groupID int64, name *string, hidden *bool) (model.LiveAdminGroup, error)
	DeleteGroup(ctx context.Context, groupID int64) error
	SetGroupOrder(ctx context.Context, groupIDs []int64) error
	// ListGroupChannels and PlaceGroupChannels read and set the order of the channels of a group
	// (package 12): model.ErrNotFound for an unknown group, *model.ValidationError (channelIds,
	// beforeChannelId).
	ListGroupChannels(ctx context.Context, groupID int64) ([]model.LiveAdminChannel, error)
	PlaceGroupChannels(ctx context.Context, groupID int64, in model.LiveGroupPlace) error
	// Settings and UpdateSettings read and change the settings; *model.ValidationError (package 3,
	// conversions 4, home networks 8).
	Settings(ctx context.Context) (model.LiveSettings, error)
	UpdateSettings(ctx context.Context, in model.LiveSettingsInput) (model.LiveSettings, error)
	// ListGrants returns the open proposals and the decided grants (package 2).
	ListGrants(ctx context.Context) (model.LiveGrantOverview, error)
	// DecideGrants grants or refuses the open proposal of one kind of a source; model.ErrNotFound,
	// *model.ValidationError (kind no_proposal, interface unknown_interface) (package 2).
	DecideGrants(ctx context.Context, session model.Session, sourceID int64, decision model.LiveGrantDecision) error
	// RevokeGrant removes a grant and ends what needs it; model.ErrNotFound (package 2).
	RevokeGrant(ctx context.Context, grantID int64) error
	// Multicast reports the companion and its interfaces (package 2).
	Multicast(ctx context.Context) (model.LiveMulticast, error)
	// ListEpg returns the programme sources, the counts and the suggestions (package 6).
	ListEpg(ctx context.Context) (model.LiveEpgOverview, error)
	// SetChannelEpg maps a channel by hand (both zero: «Keine»); model.ErrNotFound,
	// *model.ValidationError (package 6).
	SetChannelEpg(ctx context.Context, channelID int64, mapping model.LiveEpgMapping) (model.LiveAdminChannel, error)
	// SearchEpgChannels finds channels of the programme data by id or name for a mapping (source 0:
	// every source; limit 0: the default); *model.ValidationError (package 6).
	SearchEpgChannels(ctx context.Context, query string, sourceID int64, limit int) ([]model.LiveEpgChannelHit, error)
	// RefreshEpg starts the job live.epg.load (package 6).
	RefreshEpg(ctx context.Context) error
	// RefreshEpgSource starts live.epg.load for one programme source: model.ErrNotFound for an
	// unknown source, *model.ValidationError on sourceId for one of another kind.
	RefreshEpgSource(ctx context.Context, sourceID int64) error
	// Status returns the overview of the administration (package 8).
	Status(ctx context.Context) (model.LiveStatus, error)
	// EndViewer ends the stream of a viewer; model.ErrNotFound (package 8).
	EndViewer(ctx context.Context, viewerID int64) error
	// CheckChannel queues a check of a channel; model.ErrNotFound (package 8).
	CheckChannel(ctx context.Context, channelID int64) (model.LiveChannelCheck, error)

	// Session hooks, called where the radio's are (logout, profile switch, a removed device, a
	// deleted account) and when the right is taken away: each ends the running streams concerned at
	// once. In memory only.
	EndSession(ctx context.Context, sessionID int64)
	EndAccount(ctx context.Context, accountID int64)
	EndProfile(ctx context.Context, profileID int64)
}

// RecordingService is the TV recordings (concept 32, contract 1.60.0; package recording): the
// recording folder with its checks and state and the quotas of the accounts (package 2), and the
// recordings of the viewers with their rights (package 3b). Every decision about who sees or
// changes a recording falls in the service (rule 12); the request is passed for the rule «Nur im
// Heimnetz».
type RecordingService interface {
	// Settings returns the folder, its state, the result of every check, the warnings, the space and
	// the default quota.
	Settings(ctx context.Context) (model.RecordingSettings, error)
	// UpdateSettings sets the folder and the default quota: *model.ValidationError (quotaDefaultGb,
	// folder.rootId, folder.rel), *model.RecordingFolderError (a failed check), model.ErrSandbox (a
	// folder of production in sandbox mode), model.ErrRecordingActive (a recording runs).
	UpdateSettings(ctx context.Context, in model.RecordingSettingsInput) (model.RecordingSettings, error)
	// Accounts returns the quota of every account.
	Accounts(ctx context.Context) ([]model.RecordingAccount, error)
	// SetQuota sets an own quota or, with nil, the default: *model.ValidationError (quotaGb),
	// model.ErrNotFound.
	SetQuota(ctx context.Context, accountID int64, quotaGb *int) (model.RecordingAccount, error)
	// Activity answers getLiveRecordingActivity: channel, time, state and account, never a title.
	Activity(ctx context.Context) (model.RecordingActivity, error)

	// Create answers createLiveRecording. It returns the recording and whether it was created; a nil
	// recording without an error is an order the profile may not see (202). Errors:
	// model.ErrNotFound, *model.ValidationError, model.ErrProgrammeChanged,
	// model.ErrProgrammeTooLong, model.ErrRecordingStorage, model.ErrRecordingQuota,
	// model.ErrSandbox.
	Create(ctx context.Context, r *http.Request, session model.Session, in model.RecordingInput) (*model.Recording, bool, error)
	// FindRecordings answers listLiveRecordings, with a group key (series) the recordings of a
	// series, with a search text or a kind (q, media; V-3, V-4) the entries of the view library that
	// pass them: model.ErrNotFound without the TV right (before every other check),
	// *model.ValidationError for an unknown view, a cursor or key that is none, a key, a search text
	// or a kind with another view than library, a search text or a kind with a key, a search text
	// out of 2 to 100 characters, an unknown kind.
	FindRecordings(ctx context.Context, r *http.Request, session model.Session, in model.RecordingListQuery) (model.RecordingList, error)
	// Recording answers getLiveRecording: model.ErrNotFound for everything the profile may not see.
	Recording(ctx context.Context, r *http.Request, session model.Session, id string) (model.Recording, error)
	// Place returns where the request comes from for the recordings (section 9.5), as getLiveRecording
	// decides it; the inbox lists entries about recordings with it.
	Place(ctx context.Context, r *http.Request, session model.Session) (model.RecordingPlace, error)
	// StopRecording answers stopLiveRecording: model.ErrNotFound, model.ErrRecordingNotYours,
	// model.ErrSandbox.
	StopRecording(ctx context.Context, r *http.Request, session model.Session, id string) error
	// DeleteRecording answers deleteLiveRecording: model.ErrNotFound, model.ErrRecordingNotYours,
	// model.ErrRecordingActive while it is planned, waits or runs, model.ErrSandbox.
	DeleteRecording(ctx context.Context, r *http.Request, session model.Session, id string) error
	// Storage answers getLiveRecordingStorage: model.ErrNotFound without the TV right.
	Storage(ctx context.Context, session model.Session) (model.RecordingStorage, error)
	// Marks returns the programmes of the account that are planned, wait or run, as far as the
	// profile may see their recording; none without the TV right.
	Marks(ctx context.Context, r *http.Request, session model.Session) ([]model.RecordingMark, error)

	// Package 3b part 2: the series rules, the groups of the library and a deleted account.

	// CreateRule answers createLiveRecordingRule. It returns the rule and whether it was created; a
	// nil rule without an error is a rule the profile may not see (202). Errors: model.ErrNotFound,
	// model.ErrProgrammeChanged, model.ErrRecordingStorage, *model.ValidationError.
	CreateRule(ctx context.Context, r *http.Request, session model.Session, in model.RecordingRuleInput) (*model.RecordingRule, bool, error)
	// Rules answers listLiveRecordingRules: model.ErrNotFound without the TV right.
	Rules(ctx context.Context, r *http.Request, session model.Session) ([]model.RecordingRule, error)
	// DeleteRule answers deleteLiveRecordingRule: model.ErrNotFound, model.ErrRecordingNotYours,
	// model.ErrSandbox.
	DeleteRule(ctx context.Context, r *http.Request, session model.Session, id string) error
	// RuleMarks returns the programmes between from and until that belong to a series rule the
	// profile may see; none without the TV right.
	RuleMarks(ctx context.Context, r *http.Request, session model.Session, from, until time.Time) ([]model.RecordingRuleMark, error)
	// EndAccount ends the running recordings of an account before it is deleted and waits for
	// their end state.
	EndAccount(ctx context.Context, accountID int64) error

	// Package 5a: the correction by hand and the images (section 10).

	// SearchMatch answers searchLiveRecordingMatch: model.ErrNotFound, model.ErrRecordingNotYours,
	// *model.ValidationError, model.ErrTooManyAttempts, model.ErrProviderNotConfigured,
	// model.ErrTMDBKeyInvalid, model.ErrTMDBUnreachable.
	SearchMatch(ctx context.Context, r *http.Request, session model.Session, id string, in model.RecordingMatchQuery) ([]model.RecordingMatchHit, error)
	// SetMatch answers setLiveRecordingMatch: the errors of SearchMatch but the limit, and
	// model.ErrSandbox.
	SetMatch(ctx context.Context, r *http.Request, session model.Session, id string, in model.RecordingMatchInput) error
	// ClearMatch answers clearLiveRecordingMatch: model.ErrNotFound, model.ErrRecordingNotYours,
	// model.ErrSandbox.
	ClearMatch(ctx context.Context, r *http.Request, session model.Session, id string) error
	// RecordingImage answers getLiveRecordingImage: model.ErrNotFound for everything the profile
	// may not see and a request of another site, model.ErrTMDBUnreachable for now.
	RecordingImage(ctx context.Context, r *http.Request, session model.Session, id, kind, size string, preferWebP bool) (model.StreamSource, error)

	// Package 5b: the playback in the form Original (section 11).

	// StartPlayback answers startLiveRecordingPlayback: model.ErrNotFound, *model.WatchLimitError,
	// model.ErrRecordingNotPlayable, *model.StreamLimitError, model.ErrTranscodeBusy (the form
	// conversion found no transcode budget, package 5c), *model.ValidationError.
	StartPlayback(ctx context.Context, r *http.Request, session model.Session, publicID string, in model.RecordingPlayInput) (model.RecordingPlayback, error)
	// ReportProgress answers reportLiveRecordingProgress: model.ErrNotFound, *model.WatchLimitError
	// (the playbacks of the profile ended), *model.ValidationError.
	ReportProgress(ctx context.Context, r *http.Request, session model.Session, id string, in model.RecordingProgressReport) error
	// EndPlayback answers endLiveRecordingPlayback: model.ErrNotFound.
	EndPlayback(ctx context.Context, session model.Session, id string) error
	// ServePlaylist writes the playlist of a playback (getLiveRecordingPlaylist); errors are not
	// written: model.ErrNotFound, model.ErrRecordingNotPlayable.
	ServePlaylist(w http.ResponseWriter, r *http.Request, session model.Session, id string) error
	// ServeSegment writes a segment of a playback (getLiveRecordingSegment); errors are not written:
	// model.ErrNotFound, model.ErrProgressRequired, model.ErrRecordingNotPlayable,
	// model.ErrSegmentRestarted (the form conversion).
	ServeSegment(w http.ResponseWriter, r *http.Request, session model.Session, id string, n int64) error
	// ServeInit writes the head of a section of the form conversion (getLiveRecordingInit, package
	// 5c); errors are not written: model.ErrNotFound, model.ErrProgressRequired,
	// model.ErrRecordingNotPlayable, model.ErrSegmentRestarted.
	ServeInit(w http.ResponseWriter, r *http.Request, session model.Session, id string, section int64) error
	// EndLoginPlayback, EndProfilePlayback and EndAccountPlayback end the playbacks of a login, a
	// profile or an account (SessionEnds).
	EndLoginPlayback(ctx context.Context, sessionID int64)
	EndProfilePlayback(ctx context.Context, profileID int64)
	EndAccountPlayback(ctx context.Context, accountID int64)
}
