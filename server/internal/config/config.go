// Package config loads the server configuration from command-line flags and environment
// variables (prefix SLOUCHCAT_). Flags win over environment variables, which win over defaults.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/logging"
	"github.com/slouchcat/slouchcat/server/internal/notify/email"
	"github.com/slouchcat/slouchcat/server/internal/notify/push"
	"github.com/slouchcat/slouchcat/server/internal/updater"
)

// EnvPrefix is the prefix of every environment variable the server reads.
const EnvPrefix = "SLOUCHCAT_"

// DefaultRadioDir is the tmpfs of the webradio buffers in deploy/compose.yaml.
const DefaultRadioDir = "/run/slouchcat/radio"

// Config is the validated server configuration.
type Config struct {
	Listen    string // TCP address of the HTTP server, for example ":8096".
	ConfigDir string // Absolute path of the persistent directory (database, backups).
	CacheDir  string // Absolute path of the regenerable cache directory.
	// RadioDir is the directory of the webradio relay buffers (concept 16, ADR 0025): the tmpfs of
	// the compose file; elsewhere the relays run in memory mode. A path, not a security switch.
	RadioDir  string
	LogLevel  slog.Level     // Minimum level that is logged.
	LogFormat logging.Format // json or text.
	Dev       bool           // Development mode.
	FFmpeg    string         // ffmpeg binary (name on PATH or absolute path).
	FFprobe   string         // ffprobe binary (name on PATH or absolute path).
	Workers   int            // Number of job workers.
	// HW selects the transcode backend: auto (detect), nvenc, qsv, vaapi or software (M1b).
	HW string
	// HWExplicit is true when --hw or a non-empty SLOUCHCAT_HW set HW. Only then it wins over the
	// choice stored in the administration (concept 22, F-10); without it the default auto gives
	// way. An empty SLOUCHCAT_HW counts as unset, as deploy/compose.yaml passes it empty.
	HWExplicit bool
	// HDRTonemap selects where HDR → SDR tonemapping runs: auto, gpu or cpu (M4, transcode.TonemapPref*).
	HDRTonemap string
	// TrustedProxies are the networks whose X-Forwarded-For header the server believes (reverse
	// proxy in front); empty ignores the header.
	TrustedProxies []netip.Prefix
	// BrowseRoots are the directories the folder browser of the library form may list, and the
	// directories a new library root must lie below (idea 02, E4 and E14). Absolute, cleaned and
	// without duplicates; the default is DefaultBrowseRoots.
	BrowseRoots []string
	// TranscodeBudget overrides the admission budget of the transcode backend; 0 = backend default.
	TranscodeBudget float64
	// DownloadBudgetGB caps the prepared downloads in <cache>/downloads (AN-20, decision 8: 100 GB);
	// when full, new preparations wait. The admin setting follows in M8.
	DownloadBudgetGB int
	// TVDBAPIKey and TVDBPIN enable the optional TVDB provider for series (M3); empty = off.
	// Secrets come from the environment only: command-line flags show up in process lists.
	TVDBAPIKey string
	TVDBPIN    string
	// YouTubeAPIKey enables the YouTube step of the trailer chain (M3); empty = off.
	YouTubeAPIKey string
	// TrailerAI selects the AI step of the trailer chain; "off" (default) is the only provider in M3.
	TrailerAI string
	// AniList switches the AniList filler of the metadata lists on (default) or off server-wide
	// (SLOUCHCAT_ANILIST=off, ADR 0015); the ticks on the folders stay.
	AniList bool
	// TraktClientID enables the daily Trakt list (M7, M11, AN-3, I-7); empty = off, the spotlight row
	// stays hidden. TraktBaseURL overrides the API base for mocks (development and tests only).
	TraktClientID string
	TraktBaseURL  string
	// TestBooksBaseURL points every audiobook source and Audnexus at one mock server
	// (SLOUCHCAT_TEST_BOOKS_BASE_URL, concept 19 D6; metadata.BookSourceURLsFromBase); honoured in
	// development mode only.
	TestBooksBaseURL string
	// TestTMDBBaseURL and TestTMDBImageBaseURL point the TMDB API and its images at a mock
	// (SLOUCHCAT_TEST_TMDB_BASE_URL, SLOUCHCAT_TEST_TMDB_IMAGE_BASE_URL, the e2e suite of concept
	// 25); honoured in development mode only. An empty image base keeps TMDB's.
	TestTMDBBaseURL      string
	TestTMDBImageBaseURL string
	// SMTP* configure the e-mail server of the notifications (M8, A-6); empty SMTPHost = none (the
	// admin may store one in the settings). SMTPTLS is starttls (default), tls or none; SMTPPort
	// defaults to 587, 465 or 25 by SMTPTLS when a host is set. Secrets come from the environment only.
	SMTPHost     string
	SMTPPort     int
	SMTPUser     string
	SMTPPassword string
	SMTPFrom     string
	SMTPTLS      string
	// TelegramBotToken enables the Telegram channel (M8); TelegramBaseURL points the bot client at a
	// mock and is honoured in development mode only (TelegramAPIBase).
	TelegramBotToken string
	TelegramBaseURL  string
	// UpdateManifestURL is the release manifest of the update check (M8, A-5); another value than
	// DefaultUpdateManifestURL is honoured in development mode only (ManifestURL).
	UpdateManifestURL string
	// UpdaterURL is the updater companion as the server reaches it on the internal Docker network
	// (concept 15 9.3, ADR 0024), for example updater.DefaultURL; deploy/compose.updater.yaml sets
	// it. Empty = no companion: the update card shows the manual steps.
	UpdaterURL string
	// TestUpdaterDir replaces the shared folder of the companion (updater.ServerDir) for tests and
	// the e2e suite; honoured in development mode only (UpdaterDir).
	TestUpdaterDir string
	// PublicURL is the address of the server for links in e-mails and messages (M8); it wins over the
	// stored setting. Empty = the setting or no links.
	PublicURL string
	// PushRelay is the origin of the push relay of the Android app (concept 27 7.3, ADR 0044): its
	// push endpoints get the smaller record and only 410 deletes them. Default
	// push.DefaultRelayOrigin (SLOUCHCAT_PUSH_RELAY; scheme and host only).
	PushRelay string
	// HeroStart is the fixed start index of the spotlight stage for tests (concept 08, F-2; the e2e
	// suite sets 0); -1 = a random start per page view.
	HeroStart int
	// TestSpotlightRefreshGap shortens the least time between two manual spotlight fetches (one a
	// minute, refreshSpotlight 429) for the e2e suite, which would otherwise wait that minute out
	// several times per run. The raw value of SLOUCHCAT_TEST_SPOTLIGHT_REFRESH_GAP, validated and
	// honoured in development mode only (SpotlightRefreshGap); without --dev it is not even read
	// as a duration, main only warns that it is ignored. Empty = the administration's default.
	TestSpotlightRefreshGap string
	// TestWishCreatePerHour raises the limit of new wishes per profile and hour (createWish, 20)
	// for the e2e suite: its specs run in two browsers on one server, and the count is stored, so
	// the owner's primary profile would reach it. The raw value of
	// SLOUCHCAT_TEST_WISH_CREATE_PER_HOUR, validated and honoured in development mode only
	// (WishCreatePerHour) like TestSpotlightRefreshGap. Empty = the default.
	TestWishCreatePerHour string
	// UpdateChannel is the release channel of the update check and the updater companion
	// (SLOUCHCAT_UPDATE_CHANNEL, concept 29 section 7, ADR 0056): UpdateChannelStable or
	// UpdateChannelCandidate. A choice between two fixed manifests (ChannelManifestURL), never a
	// free address.
	UpdateChannel string
	// Sandbox is the sandbox mode («Testbetrieb», SLOUCHCAT_SANDBOX=on, concept 29 section 8,
	// ADR 0057): the server sends no e-mail, push or Telegram message, changes nothing in Seerr,
	// Radarr and Sonarr, stores no podcast episodes and deletes no library files. It comes from the
	// environment only: never from the database, never from the administration, so a copied
	// database can neither switch it on nor off.
	Sandbox bool
	// SandboxLiveSlots is the number of live TV receptions sandbox mode may open at once over all
	// sources (SLOUCHCAT_SANDBOX_LIVE_SLOTS, concept 31 section 5.11): 0 (or unset) opens none. Like
	// Sandbox it comes from the environment only. The value is checked in every mode, so a typo
	// stops the start, but it takes effect only in sandbox mode: without it the field is 0.
	SandboxLiveSlots int
	// MulticastSocket is the Unix socket of the multicast companion of live TV
	// (SLOUCHCAT_MULTICAST_SOCKET, concept 31 section 8.2, build plan B.8): an absolute path, by
	// default DefaultMulticastSocket. Without a companion listening there, multicast sources answer
	// «Begleiter fehlt».
	MulticastSocket string
	// InstanceName is the name of this instance (SLOUCHCAT_INSTANCE_NAME, concept 29 section 9),
	// shown as a badge so that copies of one server can be told apart; empty = no name. At most
	// InstanceNameMaxLen printable characters.
	InstanceName string
}

// Release channels of SLOUCHCAT_UPDATE_CHANNEL (concept 29 section 7).
const (
	UpdateChannelStable    = "stable"
	UpdateChannelCandidate = "candidate"
)

// CandidateUpdateManifestURL is the manifest of the candidate channel: the release that the
// pointer "candidate" names (concept 29 section 6.3).
const CandidateUpdateManifestURL = "https://github.com/SlouchCat/slouchcat/releases/download/candidate/manifest.json"

// InstanceNameMaxLen is the longest SLOUCHCAT_INSTANCE_NAME in characters (runes).
const InstanceNameMaxLen = 20

// DefaultMulticastSocket is where the server looks for the multicast companion (the socket folder
// that deploy/compose.multicast.yaml mounts into both containers).
const DefaultMulticastSocket = "/run/slouchcat-multicast/multicast.sock"

// SandboxMarkerFile is the marker of a copy in the config directory: with it the server starts only
// in sandbox mode (concept 29 section 8, CheckSandboxMarker).
const SandboxMarkerFile = "sandbox-required"

// ParseUpdateChannel validates SLOUCHCAT_UPDATE_CHANNEL: empty or "stable" is UpdateChannelStable,
// "candidate" is UpdateChannelCandidate, anything else is an error.
func ParseUpdateChannel(value string) (string, error) {
	switch value {
	case "", UpdateChannelStable:
		return UpdateChannelStable, nil
	case UpdateChannelCandidate:
		return UpdateChannelCandidate, nil
	}
	return "", fmt.Errorf("%sUPDATE_CHANNEL %q: want stable or candidate", EnvPrefix, value)
}

// ChannelManifestURL returns the fixed manifest of a release channel: CandidateUpdateManifestURL
// for UpdateChannelCandidate, DefaultUpdateManifestURL for every other value.
func ChannelManifestURL(channel string) string {
	if channel == UpdateChannelCandidate {
		return CandidateUpdateManifestURL
	}
	return DefaultUpdateManifestURL
}

// CheckSandboxMarker refuses a start without sandbox mode when the config directory carries the
// marker of a copy (SandboxMarkerFile). Any file type counts, a directory or a symlink too; an error
// other than "does not exist" while looking for it is returned as well (fail closed).
func (c Config) CheckSandboxMarker() error {
	if c.Sandbox {
		return nil
	}
	marker := filepath.Join(c.ConfigDir, SandboxMarkerFile)
	_, err := os.Lstat(marker)
	switch {
	case err == nil:
		return fmt.Errorf("the config directory carries the marker of a copy (%s): the server starts only with %sSANDBOX=on",
			marker, EnvPrefix)
	case errors.Is(err, os.ErrNotExist):
		return nil
	default:
		return fmt.Errorf("check the marker of a copy %s: %w", marker, err)
	}
}

// EnsureSandboxMarker makes the marker a ratchet: in sandbox mode it makes sure the config
// directory carries SandboxMarkerFile (an empty file, mode 0600), creating the directory first when
// it is missing. An existing marker of any type (file, directory, symlink) is left as it is. A
// config directory that ran in sandbox mode once thereby never starts without it again
// (CheckSandboxMarker) until someone deletes the marker by hand. Without sandbox mode it does
// nothing. An error names the path; the caller refuses the start.
func (c Config) EnsureSandboxMarker() error {
	if !c.Sandbox {
		return nil
	}
	marker := filepath.Join(c.ConfigDir, SandboxMarkerFile)
	if err := os.MkdirAll(c.ConfigDir, 0o750); err != nil {
		return fmt.Errorf("create the marker of a copy %s: %w", marker, err)
	}
	switch _, err := os.Lstat(marker); {
	case err == nil:
		return nil
	case !errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("check the marker of a copy %s: %w", marker, err)
	}
	f, err := os.OpenFile(marker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // G304: the fixed marker name in the configured config directory
	if errors.Is(err, os.ErrExist) {
		return nil // made meanwhile: whatever it is, it stays
	}
	if err != nil {
		return fmt.Errorf("create the marker of a copy %s: %w", marker, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("create the marker of a copy %s: %w", marker, err)
	}
	return nil
}

// parseSandbox validates SLOUCHCAT_SANDBOX: exactly "on" or exactly "off" or empty. No trimming and
// no case folding: a typo must never mean off.
func parseSandbox(value string) (bool, error) {
	switch value {
	case "on":
		return true, nil
	case "", "off":
		return false, nil
	}
	return false, fmt.Errorf("%sSANDBOX %q: want on or off", EnvPrefix, value)
}

// SandboxLiveSlotsMax is the largest SLOUCHCAT_SANDBOX_LIVE_SLOTS.
const SandboxLiveSlotsMax = 16

// parseSandboxLiveSlots validates SLOUCHCAT_SANDBOX_LIVE_SLOTS: empty (0) or digits only, 0 to
// SandboxLiveSlotsMax. No trimming and no sign: a typo stops the start instead of opening
// receptions nobody meant.
func parseSandboxLiveSlots(value string) (int, error) {
	if value == "" {
		return 0, nil
	}
	n := 0
	for _, r := range value {
		if r < '0' || r > '9' || n > SandboxLiveSlotsMax {
			return 0, fmt.Errorf("%sSANDBOX_LIVE_SLOTS %q: want a number from 0 to %d", EnvPrefix, value, SandboxLiveSlotsMax)
		}
		n = n*10 + int(r-'0')
	}
	if n > SandboxLiveSlotsMax {
		return 0, fmt.Errorf("%sSANDBOX_LIVE_SLOTS %q: want a number from 0 to %d", EnvPrefix, value, SandboxLiveSlotsMax)
	}
	return n, nil
}

// parseInstanceName validates SLOUCHCAT_INSTANCE_NAME: surrounding spaces are trimmed; the rest is
// valid UTF-8 of at most InstanceNameMaxLen printable characters.
func parseInstanceName(value string) (string, error) {
	if !utf8.ValidString(value) {
		return "", fmt.Errorf("%sINSTANCE_NAME: not valid UTF-8", EnvPrefix)
	}
	name := strings.TrimSpace(value)
	if n := utf8.RuneCountInString(name); n > InstanceNameMaxLen {
		return "", fmt.Errorf("%sINSTANCE_NAME %q: %d characters, at most %d", EnvPrefix, name, n, InstanceNameMaxLen)
	}
	for _, r := range name {
		if !unicode.IsPrint(r) {
			return "", fmt.Errorf("%sINSTANCE_NAME %q: only printable characters", EnvPrefix, name)
		}
	}
	return name, nil
}

// DefaultUpdateManifestURL is the release manifest the update check reads (M8, A-5) on the stable
// channel: the manifest of the release GitHub lists as "latest". A tag is a candidate first (a
// pre-release, never "latest"); only promote.yml makes it "latest", after test has run it
// (ADR 0056).
const DefaultUpdateManifestURL = "https://github.com/SlouchCat/slouchcat/releases/latest/download/manifest.json"

// TelegramAPIBase returns the base URL of the Telegram bot API client: TelegramBaseURL in
// development mode (mocks), else empty, which means the real API.
func (c Config) TelegramAPIBase() string {
	if !c.Dev {
		return ""
	}
	return c.TelegramBaseURL
}

// ManifestURL returns the release manifest the update check reads: in development mode an
// explicitly set UpdateManifestURL (mocks, the e2e suite), else the fixed manifest of UpdateChannel
// (ChannelManifestURL). Outside development mode UpdateManifestURL is ignored.
func (c Config) ManifestURL() string {
	if c.Dev && c.UpdateManifestURL != "" && c.UpdateManifestURL != DefaultUpdateManifestURL {
		return c.UpdateManifestURL
	}
	return ChannelManifestURL(c.UpdateChannel)
}

// UpdaterDir returns the shared folder of the updater companion (token, state.json, server.json):
// TestUpdaterDir in development mode, else updater.ServerDir.
func (c Config) UpdaterDir() string {
	if !c.Dev || c.TestUpdaterDir == "" {
		return updater.ServerDir
	}
	return c.TestUpdaterDir
}

// SpotlightRefreshGap returns the least time between two manual spotlight fetches that the e2e
// suite asks for (TestSpotlightRefreshGap) in development mode, else 0, which means the
// administration's default of one minute. A production server never runs with a shortened limit,
// whatever its environment says.
func (c Config) SpotlightRefreshGap() time.Duration {
	if !c.Dev || c.TestSpotlightRefreshGap == "" {
		return 0
	}
	d, _ := time.ParseDuration(c.TestSpotlightRefreshGap) // validated by Load in development mode
	return d
}

// WishCreatePerHour returns the limit of new wishes per profile and hour that the e2e suite asks
// for (TestWishCreatePerHour) in development mode, else 0, which means the default of package
// wishes. A production server never runs with another limit, whatever its environment says.
func (c Config) WishCreatePerHour() int {
	if !c.Dev || c.TestWishCreatePerHour == "" {
		return 0
	}
	n, _ := strconv.Atoi(c.TestWishCreatePerHour) // validated by Load in development mode
	return n
}

// TranscodeDir is the work directory of HLS output: <cache>/transcode, wiped at every start.
func (c Config) TranscodeDir() string { return filepath.Join(c.CacheDir, "transcode") }

// DownloadsDir holds the prepared downloads (M5, AN-20): <cache>/downloads. Unlike the transcode
// directory it survives restarts, so an interrupted preparation continues.
func (c Config) DownloadsDir() string { return filepath.Join(c.CacheDir, "downloads") }

// DefaultDownloadBudgetGB is the download budget without SLOUCHCAT_DOWNLOAD_BUDGET_GB (decision 8).
const DefaultDownloadBudgetGB = 100

// DefaultBrowseRoots is the value of SLOUCHCAT_BROWSE_ROOTS when it is not set: the media mount of
// deploy/compose.yaml, which is the only one a normal installation has (idea 02, E4).
const DefaultBrowseRoots = "/media"

// hwBackends are the values of SLOUCHCAT_HW / --hw.
var hwBackends = map[string]bool{"auto": true, "nvenc": true, "qsv": true, "vaapi": true, "software": true}

// hdrTonemaps are the values of SLOUCHCAT_HDR_TONEMAP / --hdr-tonemap.
var hdrTonemaps = map[string]bool{"auto": true, "gpu": true, "cpu": true}

// Load parses args (without the program name and subcommand) and the environment read through
// getenv, then validates the result.
func Load(args []string, getenv func(string) string) (Config, error) {
	fs := flag.NewFlagSet("slouchcat", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	env := func(name, def string) string {
		if v := getenv(EnvPrefix + name); v != "" {
			return v
		}
		return def
	}
	listen := fs.String("listen", env("LISTEN", ":8096"), "HTTP listen address (env SLOUCHCAT_LISTEN)")
	configDir := fs.String("config-dir", env("CONFIG_DIR", "/config"), "persistent data directory (env SLOUCHCAT_CONFIG_DIR)")
	cacheDir := fs.String("cache-dir", env("CACHE_DIR", "/cache"), "cache directory (env SLOUCHCAT_CACHE_DIR)")
	radioDir := fs.String("radio-dir", env("RADIO_DIR", DefaultRadioDir), "webradio buffer directory, a tmpfs (env SLOUCHCAT_RADIO_DIR)")
	logLevel := fs.String("log-level", env("LOG_LEVEL", "info"), "debug, info, warn or error (env SLOUCHCAT_LOG_LEVEL)")
	logFormat := fs.String("log-format", env("LOG_FORMAT", string(logging.FormatJSON)), "json or text (env SLOUCHCAT_LOG_FORMAT)")
	devDefault, err := parseBool(env("DEV", "false"))
	if err != nil {
		return Config{}, fmt.Errorf("%sDEV: %w", EnvPrefix, err)
	}
	dev := fs.Bool("dev", devDefault, "development mode (env SLOUCHCAT_DEV)")
	ffmpeg := fs.String("ffmpeg", env("FFMPEG", "ffmpeg"), "ffmpeg binary (env SLOUCHCAT_FFMPEG)")
	ffprobe := fs.String("ffprobe", env("FFPROBE", "ffprobe"), "ffprobe binary (env SLOUCHCAT_FFPROBE)")
	workers := fs.Int("workers", 0, "number of job workers, 0 = automatic (env SLOUCHCAT_WORKERS)")
	hw := fs.String("hw", env("HW", "auto"), "transcode backend: auto, nvenc, qsv, vaapi or software (env SLOUCHCAT_HW)")
	hdrTonemap := fs.String("hdr-tonemap", env("HDR_TONEMAP", "auto"), "HDR to SDR tonemapping: auto, gpu or cpu (env SLOUCHCAT_HDR_TONEMAP)")
	proxies := fs.String("trusted-proxies", env("TRUSTED_PROXIES", ""),
		"reverse proxies whose X-Forwarded-For is trusted: empty = none, private = RFC 1918, loopback and fc00::/7, or comma-separated CIDRs (env SLOUCHCAT_TRUSTED_PROXIES)")
	browseRoots := fs.String("browse-roots", env("BROWSE_ROOTS", DefaultBrowseRoots),
		"directories the folder browser may list and new library folders must lie below, comma-separated (env SLOUCHCAT_BROWSE_ROOTS)")
	budget := fs.Float64("transcode-budget", 0, "transcode admission budget, 0 = backend default (env SLOUCHCAT_TRANSCODE_BUDGET)")
	downloadBudget := fs.Int("download-budget-gb", DefaultDownloadBudgetGB, "space for prepared downloads in GB (env SLOUCHCAT_DOWNLOAD_BUDGET_GB)")
	trailerAI := fs.String("trailer-ai", env("TRAILER_AI", "off"), "AI step of the trailer search: off (env SLOUCHCAT_TRAILER_AI)")
	heroStart := fs.Int("hero-start", -1, "fixed start index of the spotlight stage for tests, -1 = random (env SLOUCHCAT_HERO_START)")
	if v := env("TRANSCODE_BUDGET", ""); v != "" {
		b, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return Config{}, fmt.Errorf("%sTRANSCODE_BUDGET: invalid number %q", EnvPrefix, v)
		}
		*budget = b
	}
	if v := env("DOWNLOAD_BUDGET_GB", ""); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return Config{}, fmt.Errorf("%sDOWNLOAD_BUDGET_GB: invalid number %q", EnvPrefix, v)
		}
		*downloadBudget = n
	}
	if v := env("WORKERS", ""); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return Config{}, fmt.Errorf("%sWORKERS: invalid count %q", EnvPrefix, v)
		}
		*workers = n
	}
	if v := env("HERO_START", ""); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return Config{}, fmt.Errorf("%sHERO_START: invalid index %q", EnvPrefix, v)
		}
		*heroStart = n
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fs.SetOutput(os.Stderr)
			fs.PrintDefaults()
		}
		return Config{}, err
	}
	if fs.NArg() > 0 {
		return Config{}, fmt.Errorf("unexpected arguments: %v", fs.Args())
	}

	cfg := Config{Listen: *listen, LogFormat: logging.Format(*logFormat), Dev: *dev,
		FFmpeg: *ffmpeg, FFprobe: *ffprobe, Workers: *workers, HeroStart: *heroStart,
		TestSpotlightRefreshGap: strings.TrimSpace(env("TEST_SPOTLIGHT_REFRESH_GAP", "")),
		TestWishCreatePerHour:   strings.TrimSpace(env("TEST_WISH_CREATE_PER_HOUR", ""))}
	// A test setting: checked only where it counts. A production server with a stray value in its
	// environment starts and ignores it (main warns), instead of refusing to start over it.
	if cfg.Dev && cfg.TestSpotlightRefreshGap != "" {
		if d, err := time.ParseDuration(cfg.TestSpotlightRefreshGap); err != nil || d <= 0 {
			return Config{}, fmt.Errorf("%sTEST_SPOTLIGHT_REFRESH_GAP: want a positive duration such as 1s, got %q",
				EnvPrefix, cfg.TestSpotlightRefreshGap)
		}
	}
	if cfg.Dev && cfg.TestWishCreatePerHour != "" {
		if n, err := strconv.Atoi(cfg.TestWishCreatePerHour); err != nil || n <= 0 {
			return Config{}, fmt.Errorf("%sTEST_WISH_CREATE_PER_HOUR: want a positive whole number such as 1000, got %q",
				EnvPrefix, cfg.TestWishCreatePerHour)
		}
	}
	if cfg.FFmpeg == "" || cfg.FFprobe == "" {
		return Config{}, errors.New("ffmpeg and ffprobe must not be empty")
	}
	if cfg.Workers < 0 {
		return Config{}, errors.New("workers must not be negative")
	}
	if cfg.HeroStart < -1 {
		return Config{}, errors.New("hero start must be -1 (random) or an index >= 0")
	}
	if cfg.TrustedProxies, err = ParseTrustedProxies(*proxies); err != nil {
		return Config{}, fmt.Errorf("trusted proxies: %w", err)
	}
	if cfg.BrowseRoots, err = ParseBrowseRoots(*browseRoots); err != nil {
		return Config{}, fmt.Errorf("browse roots: %w", err)
	}
	cfg.HW, cfg.TranscodeBudget, cfg.DownloadBudgetGB = *hw, *budget, *downloadBudget
	cfg.HWExplicit = getenv(EnvPrefix+"HW") != ""
	fs.Visit(func(f *flag.Flag) { cfg.HWExplicit = cfg.HWExplicit || f.Name == "hw" })
	cfg.HDRTonemap = strings.ToLower(strings.TrimSpace(*hdrTonemap))
	cfg.TVDBAPIKey, cfg.TVDBPIN = strings.TrimSpace(env("TVDB_API_KEY", "")), strings.TrimSpace(env("TVDB_PIN", ""))
	cfg.YouTubeAPIKey = strings.TrimSpace(env("YOUTUBE_API_KEY", ""))
	cfg.TraktClientID = strings.TrimSpace(env("TRAKT_CLIENT_ID", ""))
	cfg.TraktBaseURL = strings.TrimSpace(env("TRAKT_BASE_URL", ""))
	cfg.TestBooksBaseURL = strings.TrimSpace(env("TEST_BOOKS_BASE_URL", ""))
	cfg.TestTMDBBaseURL = strings.TrimSpace(env("TEST_TMDB_BASE_URL", ""))
	cfg.TestTMDBImageBaseURL = strings.TrimSpace(env("TEST_TMDB_IMAGE_BASE_URL", ""))
	if err := loadNotifyConfig(&cfg, env); err != nil {
		return Config{}, err
	}
	if cfg.UpdateChannel, err = ParseUpdateChannel(getenv(EnvPrefix + "UPDATE_CHANNEL")); err != nil {
		return Config{}, err
	}
	if cfg.Sandbox, err = parseSandbox(getenv(EnvPrefix + "SANDBOX")); err != nil {
		return Config{}, err
	}
	slots, err := parseSandboxLiveSlots(getenv(EnvPrefix + "SANDBOX_LIVE_SLOTS"))
	if err != nil {
		return Config{}, err
	}
	if cfg.Sandbox {
		cfg.SandboxLiveSlots = slots
	}
	cfg.MulticastSocket = env("MULTICAST_SOCKET", DefaultMulticastSocket)
	if !filepath.IsAbs(cfg.MulticastSocket) {
		return Config{}, fmt.Errorf("%sMULTICAST_SOCKET %q: want an absolute path", EnvPrefix, cfg.MulticastSocket)
	}
	if cfg.InstanceName, err = parseInstanceName(getenv(EnvPrefix + "INSTANCE_NAME")); err != nil {
		return Config{}, err
	}
	cfg.TrailerAI = strings.ToLower(strings.TrimSpace(*trailerAI))
	if cfg.TrailerAI == "" {
		cfg.TrailerAI = "off"
	}
	switch strings.ToLower(strings.TrimSpace(env("ANILIST", "on"))) {
	case "on", "true", "1", "yes":
		cfg.AniList = true
	case "off", "false", "0", "no":
		cfg.AniList = false
	default:
		return Config{}, fmt.Errorf("%sANILIST: want on or off", EnvPrefix)
	}
	if !hwBackends[cfg.HW] {
		return Config{}, fmt.Errorf("hw %q: want auto, nvenc, qsv, vaapi or software", cfg.HW)
	}
	if !hdrTonemaps[cfg.HDRTonemap] {
		return Config{}, fmt.Errorf("hdr-tonemap %q: want auto, gpu or cpu", cfg.HDRTonemap)
	}
	if cfg.TranscodeBudget < 0 || math.IsNaN(cfg.TranscodeBudget) || math.IsInf(cfg.TranscodeBudget, 0) {
		return Config{}, errors.New("transcode budget must be a finite number >= 0")
	}
	if cfg.DownloadBudgetGB < 1 || cfg.DownloadBudgetGB > 100_000 {
		return Config{}, errors.New("download budget must be between 1 and 100000 GB")
	}
	if cfg.Workers == 0 {
		cfg.Workers = max(2, min(4, runtime.NumCPU()))
	}
	if err := cfg.LogLevel.UnmarshalText([]byte(*logLevel)); err != nil {
		return Config{}, fmt.Errorf("log level: %w", err)
	}
	if cfg.LogFormat != logging.FormatJSON && cfg.LogFormat != logging.FormatText {
		return Config{}, fmt.Errorf("log format %q: want json or text", *logFormat)
	}
	if _, _, err := net.SplitHostPort(cfg.Listen); err != nil {
		return Config{}, fmt.Errorf("listen address: %w", err)
	}
	if cfg.ConfigDir, err = absDir("config dir", *configDir); err != nil {
		return Config{}, err
	}
	if cfg.CacheDir, err = absDir("cache dir", *cacheDir); err != nil {
		return Config{}, err
	}
	if cfg.ConfigDir == cfg.CacheDir {
		return Config{}, errors.New("config dir and cache dir must differ")
	}
	if cfg.RadioDir, err = absDir("radio dir", *radioDir); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// LogValue groups the effective configuration for the startup log line.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("listen", c.Listen),
		slog.String("config_dir", c.ConfigDir),
		slog.String("cache_dir", c.CacheDir),
		slog.String("radio_dir", c.RadioDir),
		slog.String("log_level", c.LogLevel.String()),
		slog.String("log_format", string(c.LogFormat)),
		slog.Bool("dev", c.Dev),
		slog.String("ffmpeg", c.FFmpeg),
		slog.String("ffprobe", c.FFprobe),
		slog.Int("workers", c.Workers),
		slog.String("hw", c.HW),
		slog.String("hdr_tonemap", c.HDRTonemap),
		slog.Any("trusted_proxies", c.TrustedProxies),
		slog.Any("browse_roots", c.BrowseRoots),
		slog.Float64("transcode_budget", c.TranscodeBudget),
		slog.Int("download_budget_gb", c.DownloadBudgetGB),
		slog.Bool("tvdb_configured", c.TVDBAPIKey != ""),
		slog.Bool("youtube_configured", c.YouTubeAPIKey != ""),
		slog.Bool("trakt_configured", c.TraktClientID != ""),
		slog.String("trailer_ai", c.TrailerAI),
		slog.Bool("anilist", c.AniList),
		slog.Bool("smtp_configured", c.SMTPHost != ""),
		slog.String("smtp_tls", c.SMTPTLS),
		slog.Bool("telegram_configured", c.TelegramBotToken != ""),
		slog.String("public_url", c.PublicURL),
		slog.String("push_relay", c.PushRelay),
		slog.Bool("update_manifest_default", c.ManifestURL() == DefaultUpdateManifestURL),
		slog.String("update_channel", c.UpdateChannel),
		slog.Bool("sandbox", c.Sandbox),
		slog.Int("sandbox_live_slots", c.SandboxLiveSlots),
		slog.String("multicast_socket", c.MulticastSocket),
		slog.String("instance_name", c.InstanceName),
		slog.String("updater_url", c.UpdaterURL),
		slog.String("updater_dir", c.UpdaterDir()),
		slog.Int("hero_start", c.HeroStart),
		slog.Duration("spotlight_refresh_gap", c.SpotlightRefreshGap()),
		slog.Int("wish_create_per_hour", c.WishCreatePerHour()),
	)
}

// loadNotifyConfig reads the e-mail server, the Telegram bot, the update manifest, the updater
// companion and the public URL (M8, concept 15) into cfg and validates them.
func loadNotifyConfig(cfg *Config, env func(name, def string) string) error {
	cfg.SMTPHost = strings.TrimSpace(env("SMTP_HOST", ""))
	cfg.SMTPUser = strings.TrimSpace(env("SMTP_USER", ""))
	cfg.SMTPPassword = env("SMTP_PASSWORD", "")
	cfg.SMTPFrom = strings.TrimSpace(env("SMTP_FROM", ""))
	cfg.SMTPTLS = strings.ToLower(strings.TrimSpace(env("SMTP_TLS", email.TLSStartTLS)))
	defaultPort, ok := email.DefaultPort(cfg.SMTPTLS)
	if !ok {
		return fmt.Errorf("%sSMTP_TLS %q: want starttls, tls or none", EnvPrefix, cfg.SMTPTLS)
	}
	if v := strings.TrimSpace(env("SMTP_PORT", "")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("%sSMTP_PORT: invalid port %q", EnvPrefix, v)
		}
		cfg.SMTPPort = n
	} else if cfg.SMTPHost != "" {
		cfg.SMTPPort = defaultPort
	}
	cfg.TelegramBotToken = strings.TrimSpace(env("TELEGRAM_BOT_TOKEN", ""))
	cfg.TelegramBaseURL = strings.TrimSpace(env("TELEGRAM_BASE_URL", ""))
	cfg.UpdateManifestURL = strings.TrimSpace(env("UPDATE_MANIFEST_URL", DefaultUpdateManifestURL))
	if cfg.UpdateManifestURL == "" {
		cfg.UpdateManifestURL = DefaultUpdateManifestURL
	}
	if !httpURL(cfg.UpdateManifestURL) {
		return fmt.Errorf("%sUPDATE_MANIFEST_URL: want an http or https URL", EnvPrefix)
	}
	cfg.UpdaterURL = strings.TrimRight(strings.TrimSpace(env("UPDATER_URL", "")), "/")
	if cfg.UpdaterURL != "" {
		u, err := url.Parse(cfg.UpdaterURL)
		if err != nil || !httpURL(cfg.UpdaterURL) || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
			return fmt.Errorf("%sUPDATER_URL: want an http or https URL without query, fragment or credentials", EnvPrefix)
		}
	}
	if d := strings.TrimSpace(env("TEST_UPDATER_DIR", "")); d != "" {
		if !filepath.IsAbs(d) {
			return fmt.Errorf("%sTEST_UPDATER_DIR: want an absolute path", EnvPrefix)
		}
		cfg.TestUpdaterDir = filepath.Clean(d)
	}
	cfg.PublicURL = strings.TrimRight(strings.TrimSpace(env("PUBLIC_URL", "")), "/")
	if cfg.PublicURL != "" {
		u, err := url.Parse(cfg.PublicURL)
		if err != nil || !httpURL(cfg.PublicURL) || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
			return fmt.Errorf("%sPUBLIC_URL: want an http or https URL without query, fragment or credentials", EnvPrefix)
		}
	}
	// One origin or several, comma-separated (the old and the new while the relay moves, ADR 0044).
	var origins []string
	for o := range strings.SplitSeq(env("PUSH_RELAY", push.DefaultRelayOrigin), ",") {
		o = strings.TrimRight(strings.TrimSpace(o), "/")
		if u, err := url.Parse(o); err != nil || !httpURL(o) || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
			return fmt.Errorf("%sPUSH_RELAY: want origins of the push relay, comma-separated, for example %s", EnvPrefix, push.DefaultRelayOrigin)
		}
		origins = append(origins, o)
	}
	cfg.PushRelay = strings.Join(origins, ",")
	return nil
}

// httpURL reports whether s is an absolute http or https URL with a host.
func httpURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// privateNetworks are the networks of the value "private": RFC 1918, loopback, IPv6 loopback and
// unique local addresses.
var privateNetworks = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "127.0.0.0/8", "::1/128", "fc00::/7"}

// TrustedProxyWarning reports why the configured trusted proxies are a risk, or "" when they are
// not one. SLOUCHCAT_TRUSTED_PROXIES=private trusts every sender out of a whole private network,
// and in a household the clients live in those networks themselves: a device in the same network
// can then set X-Forwarded-For and hand the server any client address it likes. The limit on login
// attempts is keyed on that address, so a fresh value per attempt empties it (security review of
// 23 October 2026, M-1). That is only safe while nothing but the reverse proxy can reach this
// port, which the server cannot see from the inside -- hence a warning and not a refusal. Naming
// the proxy's own network instead (for example 172.18.0.0/16, `docker network inspect` prints it)
// ends both the risk and this warning.
func (c Config) TrustedProxyWarning() string {
	for _, p := range c.TrustedProxies {
		for _, wide := range privateNetworks {
			if w, err := netip.ParsePrefix(wide); err == nil && p == w.Masked() {
				return "trusted_proxies covers the whole private network " + p.String() +
					": every device in it can set X-Forwarded-For and so pick its own client address," +
					" which empties the limit on login attempts. Safe only while nothing but the reverse" +
					" proxy reaches this port (deploy/compose.https-only.yaml). Name the proxy's own" +
					" network as a CIDR instead."
			}
		}
	}
	return ""
}

// BrowseRootWarning reports why the configured browsable roots are a risk, or "" when they are
// not one. Two cases are a risk. An empty list switches the rule off that a new library folder
// must lie below a browsable root, so a library may be created anywhere the server can read. And
// the root "/" turns the folder browser into a file manager for the whole container. Both end at
// /config, where the database, the backups and secret.key live. The server cannot tell a
// deliberate choice from a slip, so it warns and goes on, as it does for
// SLOUCHCAT_TRUSTED_PROXIES.
func (c Config) BrowseRootWarning() string {
	if len(c.BrowseRoots) == 0 {
		return "browse_roots is empty: the folder browser has nothing to list, and a library may" +
			" be created on any directory the server can read, /config with the database, the" +
			" backups and secret.key included. Name the media mounts instead, for example /media."
	}
	for _, root := range c.BrowseRoots {
		if root == "/" {
			return "browse_roots contains \"/\": the folder browser then lists the whole container," +
				" including /config with the database, the backups and secret.key, and a library may be" +
				" created there. Name the media mounts instead, for example /media."
		}
	}
	return ""
}

// ParseBrowseRoots parses SLOUCHCAT_BROWSE_ROOTS: a comma-separated list of absolute directories,
// cleaned and without duplicates; empty means no root at all, which switches the folder browser
// off and lets every valid path through when a library is created (idea 02, E14). Whether a root
// exists is not checked here: a missing one is logged and skipped at start-up, so a typo does not
// keep the server from coming up.
func ParseBrowseRoots(value string) ([]string, error) {
	out := []string{}
	for item := range strings.SplitSeq(value, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if !filepath.IsAbs(item) {
			return nil, fmt.Errorf("%q is not an absolute path", item)
		}
		if clean := filepath.Clean(item); !slices.Contains(out, clean) {
			out = append(out, clean)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// ParseTrustedProxies parses SLOUCHCAT_TRUSTED_PROXIES: empty = no proxy is trusted, "private" =
// privateNetworks, otherwise a comma-separated list of CIDRs or single addresses.
func ParseTrustedProxies(value string) ([]netip.Prefix, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	items := strings.Split(value, ",")
	if strings.EqualFold(value, "private") {
		items = privateNetworks
	}
	out := make([]netip.Prefix, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if p, err := netip.ParsePrefix(item); err == nil {
			out = append(out, p.Masked())
			continue
		}
		ip, err := netip.ParseAddr(item)
		if err != nil {
			return nil, fmt.Errorf("%q is neither a CIDR nor an address", item)
		}
		out = append(out, netip.PrefixFrom(ip.Unmap(), ip.Unmap().BitLen()))
	}
	return out, nil
}

func absDir(name, dir string) (string, error) {
	if dir == "" {
		return "", fmt.Errorf("%s must not be empty", name)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return abs, nil
}

func parseBool(s string) (bool, error) {
	b, err := strconv.ParseBool(s)
	if err != nil {
		return false, fmt.Errorf("invalid boolean %q", s)
	}
	return b, nil
}
