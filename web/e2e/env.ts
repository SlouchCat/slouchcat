import { fileURLToPath } from 'node:url';

/** Port of the server the suite starts (start-server.mjs); 8096 stays free for development. */
export const PORT = Number(process.env.SLOUCHCAT_E2E_PORT ?? 8097);
/**
 * Origin the specs open. Set SLOUCHCAT_E2E_BASE_URL to run against a server you started yourself
 * (for example `vite preview` proxying to a Go server); Playwright then starts no server.
 */
export const EXTERNAL_BASE_URL = process.env.SLOUCHCAT_E2E_BASE_URL;
export const BASE_URL = EXTERNAL_BASE_URL ?? `http://localhost:${PORT}`;

/**
 * Run artefacts (session state, traces, report, server log) live under node_modules/.playwright,
 * which git, ESLint and Prettier already ignore. SLOUCHCAT_E2E_ARTEFACTS moves them, so runs side by
 * side on one machine (e2e/parallel.mjs, one folder per shard) do not share a session file or a
 * server log. Ends with a slash, like the default.
 */
export const ARTEFACTS = process.env.SLOUCHCAT_E2E_ARTEFACTS
  ? `${process.env.SLOUCHCAT_E2E_ARTEFACTS.replace(/\/+$/, '')}/`
  : fileURLToPath(new URL('../node_modules/.playwright/', import.meta.url));

/** Storage state with the session cookie of the main account, written by global-setup.ts. */
export const STORAGE_STATE = `${ARTEFACTS}owner.json`;

/**
 * The media root of the run: the server may browse it and a library folder must lie below it
 * (idea 02, E14, web/e2e/start-server.mjs sets SLOUCHCAT_BROWSE_ROOTS to it). Specs write into it
 * (a sidecar subtitle, a copied episode, library folders under .e2e), so runs side by side get a
 * copy each through SLOUCHCAT_E2E_MEDIA (e2e/parallel.mjs; a folder that ends in testdata/media,
 * the folder browser specs look for that path).
 */
export const MEDIA_DIR = process.env.SLOUCHCAT_E2E_MEDIA
  ? process.env.SLOUCHCAT_E2E_MEDIA.replace(/\/+$/, '')
  : fileURLToPath(new URL('../../testdata/media', import.meta.url));

/** Generated test media (`task testdata:media`), scanned as the first library. */
export const MOVIES_DIR = `${MEDIA_DIR}/Movies`;

/** Generated series (`task testdata:media`), scanned as the series library "Serien" (M3). */
export const TV_DIR = `${MEDIA_DIR}/TV`;

/**
 * Generated audiobooks (`task testdata:media`, M6): one M4B with 12 chapters and one folder of 10
 * MP3 files, scanned as the library "Hörbücher" (kind audiobooks, default rating 0).
 */
export const AUDIOBOOKS_DIR = `${MEDIA_DIR}/Audiobooks`;

/**
 * Port of the local podcast feed (feed-server.mjs, started by start-server.mjs): the server
 * subscribes to it instead of the internet (H-2, no network in CI). Two below the app's port
 * (8095 next to 8097), so parallel runs on other ports do not collide.
 */
export const FEED_PORT = Number(process.env.SLOUCHCAT_E2E_FEED_PORT ?? PORT - 2);
export const FEED_BASE = `http://127.0.0.1:${FEED_PORT}`;
/** The feed the global setup subscribes to in the library "Podcasts". */
export const FEED_URL = `${FEED_BASE}/feed.xml`;

/** Ids of the test audiobooks by title, written by global-setup.ts (e2e/audio.ts audioItemId). */
export const AUDIO_IDS = `${ARTEFACTS}audio-ids.json`;

/** Fixed test account; exists only in the throw-away config directory of the run. */
export const OWNER = {
  email: 'e2e-owner@slouchcat.test',
  password: 'e2e-password-0123',
} as const;

/** Name of the main account's primary profile: the setup wizard takes it from the e-mail address. */
export const OWNER_PROFILE = OWNER.email.split('@')[0];

// Mocks of the notification channels and the update check (M8, start-server.mjs), below the app's
// port like the feed and Trakt: SMTP four, Web Push five, Telegram six, the release manifest seven,
// the mailbox of the SMTP mock (HTTP) eight below (8093 … 8089 next to 8097).
export const SMTP_PORT = Number(process.env.SLOUCHCAT_E2E_SMTP_PORT ?? PORT - 4);
export const SMTP_HTTP_BASE = `http://127.0.0.1:${Number(process.env.SLOUCHCAT_E2E_SMTP_HTTP_PORT ?? PORT - 8)}`;
export const PUSH_BASE = `http://127.0.0.1:${Number(process.env.SLOUCHCAT_E2E_PUSH_PORT ?? PORT - 5)}`;
export const TELEGRAM_BASE = `http://127.0.0.1:${Number(process.env.SLOUCHCAT_E2E_TELEGRAM_PORT ?? PORT - 6)}`;
export const UPDATE_BASE = `http://127.0.0.1:${Number(process.env.SLOUCHCAT_E2E_UPDATE_PORT ?? PORT - 7)}`;
// The Radio Browser and the test station of the webradio (radio-server.mjs, concept 16) nine
// below: GET /drop cuts every open stream of the test station.
export const RADIO_BASE = `http://127.0.0.1:${Number(process.env.SLOUCHCAT_E2E_RADIO_PORT ?? PORT - 9)}`;
// The book sources of audiobooks (books-server.mjs, concept 19 D3) ten below: Audible, Audnexus,
// DNB, Apple Books, Open Library and Google Books in one mock (SLOUCHCAT_TEST_BOOKS_BASE_URL).
export const BOOKS_BASE = `http://127.0.0.1:${Number(process.env.SLOUCHCAT_E2E_BOOKS_PORT ?? PORT - 10)}`;
// Seerr (seerr-server.mjs, concept 25) eleven below; the specs enter this address in the form.
export const SEERR_BASE = `http://127.0.0.1:${Number(process.env.SLOUCHCAT_E2E_SEERR_PORT ?? PORT - 11)}`;
// TMDB (tmdb-server.mjs, concept 25 stage 2) twelve below; the server reaches it with a key only.
export const TMDB_BASE = `http://127.0.0.1:${Number(process.env.SLOUCHCAT_E2E_TMDB_PORT ?? PORT - 12)}`;
// Radarr and Sonarr (arr-server.mjs, concept 25 stage 4) thirteen and fourteen below; Seerr names them.
export const RADARR_BASE = `http://127.0.0.1:${Number(process.env.SLOUCHCAT_E2E_RADARR_PORT ?? PORT - 13)}`;
export const SONARR_BASE = `http://127.0.0.1:${Number(process.env.SLOUCHCAT_E2E_SONARR_PORT ?? PORT - 14)}`;
// The live TV source simulator (server/cmd/livesim, concept 28) three above, between the app and
// the fresh server (fifteen below would be the next shard's fresh server, e2e/parallel.mjs): the
// e2e binary may reach it, and nothing else local. Its streams are /ts/<name>, /hls/<name>/index.m3u8, its
// lists /m3u/<corpus>.m3u; the control API below /_sim/ sets faults (livetest README).
export const LIVE_SIM_PORT = Number(process.env.SLOUCHCAT_E2E_LIVE_SIM_PORT ?? PORT + 3);
export const LIVE_SIM_BASE = `http://127.0.0.1:${LIVE_SIM_PORT}`;

/** Copy of the server's log, written by start-server.mjs and scanned by global-teardown.ts (A-9). */
export const SERVER_LOG = `${ARTEFACTS}server.log`;

/** Passphrase of the backups the specs create (A-4); a fake secret the log scan looks for (A-9). */
export const BACKUP_PASSPHRASE = 'e2e-backup-passphrase-7c41d9';

/** YouTube key the integrations spec stores (A-2); a fake secret the log scan looks for (A-9). */
export const YOUTUBE_KEY = 'e2e-youtube-key-0000-wxyz';

/** Password of the guest accounts the specs create; a fake secret the log scan looks for (A-9). */
export const GUEST_PASSWORD = 'gast-passwort-0123';
