// Starts the Slouchcat binary for the Playwright suite with fresh temporary config and cache
// directories, so every run begins at the setup wizard. Playwright's `webServer` runs this script
// and stops it after the run; the temporary directories are removed on exit. The local podcast
// feed (feed-server.mjs, M6), the Trakt mock (trakt-server.mjs, M7) and the mocks of the
// notification channels and the update check (smtp-, push-, telegram- and update-server.mjs, M8)
// the Radio Browser with the test station (radio-server.mjs, concept 16) and the book sources of
// audiobooks (books-server.mjs, concept 19 D3), Seerr (seerr-server.mjs, concept 25), TMDB
// (tmdb-server.mjs, concept 25 stage 2) and Radarr and Sonarr (arr-server.mjs, stage 4) run in this process and stop with the server;
// the live TV source simulator (server/bin/livesim, concept 28) runs as a child process.
//
// The suite runs bin/slouchcat-e2e, the server built with the tags radiotest and livetest (`task
// build`): only that build reads the catalog URL from the environment and lets the radio dial the
// loopback (plan 3.8), and lets live TV reach the simulator (concept 28). The production binary
// bin/slouchcat never carries a test tag.
//
// The server's output goes to the console as before and into node_modules/.playwright/server.log
// (emptied at every start), which global-teardown.ts scans for secrets (A-9).
import { spawn } from 'node:child_process';
import {
  createWriteStream,
  existsSync,
  mkdirSync,
  mkdtempSync,
  rmSync,
  writeFileSync,
} from 'node:fs';
import { connect } from 'node:net';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { startArrServer } from './arr-server.mjs';
import { startBooksServer } from './books-server.mjs';
import { startFeedServer } from './feed-server.mjs';
import { startPushServer } from './push-server.mjs';
import { startRadioServer } from './radio-server.mjs';
import { startSeerrServer } from './seerr-server.mjs';
import { SMTP_FROM, SMTP_PASSWORD, SMTP_USER, startSmtpServer } from './smtp-server.mjs';
import { startTelegramServer, TELEGRAM_BOT_TOKEN } from './telegram-server.mjs';
import { startTmdbServer } from './tmdb-server.mjs';
import { startTraktServer, TRAKT_CLIENT_ID } from './trakt-server.mjs';
import { startUpdateServer } from './update-server.mjs';

const binary = fileURLToPath(new URL('../../server/bin/slouchcat-e2e', import.meta.url));
const liveSimBinary = fileURLToPath(new URL('../../server/bin/livesim', import.meta.url));
const liveMedia = fileURLToPath(new URL('../../testdata/media/live', import.meta.url));
// The folder browser and the rule that a new library folder lies below a browsable root (idea 02,
// E14) default to /media, which no test machine has: the suite's libraries live in testdata/media,
// or in the copy of it that SLOUCHCAT_E2E_MEDIA names (env.ts MEDIA_DIR, e2e/parallel.mjs).
const browseRoots =
  process.env.SLOUCHCAT_E2E_MEDIA?.replace(/\/+$/, '') ??
  fileURLToPath(new URL('../../testdata/media', import.meta.url));
const port = process.env.SLOUCHCAT_E2E_PORT ?? '8097';

if (!existsSync(binary)) {
  console.error(`slouchcat e2e binary not found at ${binary}; run \`task build\` first.`);
  process.exit(1);
}
if (!existsSync(liveSimBinary)) {
  console.error(`live TV simulator not found at ${liveSimBinary}; run \`task build\` first.`);
  process.exit(1);
}

/** Starts the live TV source simulator on 127.0.0.1:port, its output with the server's. */
function startLiveSim(port) {
  const args = ['-listen', `127.0.0.1:${port}`, '-base', `http://127.0.0.1:${port}`];
  if (existsSync(liveMedia)) args.push('-media', liveMedia);
  const sim = spawn(liveSimBinary, args, { stdio: ['ignore', 'inherit', 'inherit'] });
  sim.on('exit', (code, signal) => {
    if (signal !== 'SIGTERM' && code !== 0) console.error(`livesim exited with ${code ?? signal}`);
  });
  return sim;
}

/** Waits until something accepts connections on 127.0.0.1:port (at most 10 s). */
async function waitForPort(port) {
  const deadline = Date.now() + 10_000;
  while (Date.now() < deadline) {
    const open = await new Promise((resolve) => {
      const socket = connect({ port, host: '127.0.0.1' }, () => {
        socket.end();
        resolve(true);
      });
      socket.on('error', () => resolve(false));
    });
    if (open) return;
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error(`live TV simulator not listening on ${port}`);
}

// Before the server: the global setup subscribes to the feed right after the server is up. Its
// port follows the app's (env.ts FEED_PORT), so runs on other ports do not collide.
const feed = await startFeedServer({
  port: Number(process.env.SLOUCHCAT_E2E_FEED_PORT ?? Number(port) - 2),
});

// Trakt (E-7): three below the app's port (8094 next to 8097), like the feed two below.
const trakt = await startTraktServer({
  port: Number(process.env.SLOUCHCAT_E2E_TRAKT_PORT ?? Number(port) - 3),
});

// The channels and the update check (M8): SMTP four, push five, Telegram six and the release
// manifest seven below the app's port, the SMTP mock's mailbox (HTTP) eight below (env.ts).
const below = (name, offset) =>
  Number(process.env[`SLOUCHCAT_E2E_${name}_PORT`] ?? Number(port) - offset);
const smtp = await startSmtpServer({ port: below('SMTP', 4), httpPort: below('SMTP_HTTP', 8) });
const push = await startPushServer({ port: below('PUSH', 5) });
const telegram = await startTelegramServer({ port: below('TELEGRAM', 6) });
const update = await startUpdateServer({ port: below('UPDATE', 7) });
// The Radio Browser and the test station nine below the app's port (radio-server.mjs).
const radio = await startRadioServer({ port: below('RADIO', 9) });
// The book sources ten below (books-server.mjs): the automatic match at start asks them.
const books = await startBooksServer({ port: below('BOOKS', 10) });
// Radarr thirteen and Sonarr fourteen below (arr-server.mjs, concept 25 stage 4): the profile tags
// and the download progress. The server takes their address and key from Seerr, as in production.
const radarr = await startArrServer({ kind: 'radarr', port: below('RADARR', 13) });
const sonarr = await startArrServer({ kind: 'sonarr', port: below('SONARR', 14) });
// Seerr eleven below (seerr-server.mjs, concept 25). No SLOUCHCAT_SEERR_* variable: the specs
// enter its address in the form, which a value of the environment would lock.
const seerr = await startSeerrServer({
  port: below('SEERR', 11),
  radarrPort: radarr.port,
  sonarrPort: sonarr.port,
});
// TMDB twelve below (tmdb-server.mjs, concept 25 stage 2): the titles outside the library. The
// server asks it only with a TMDB key, which the run has not (see SLOUCHCAT_TMDB_API_KEY below):
// the wish specs store one through the administration and clear it afterwards (e2e/wishes.ts).
const tmdb = await startTmdbServer({ port: below('TMDB', 12) });
// The live TV source simulator three above (server/bin/livesim, tag livetest, concept 28; env.ts
// says why not below): the streams of `task testdata:live` when they exist, else its synthetic channels. Only the e2e binary
// may reach it (SLOUCHCAT_TEST_LIVE_SIM below); it stops with the server.
const liveSimPort = below('LIVE_SIM', -3);
const liveSim = startLiveSim(liveSimPort);
await waitForPort(liveSimPort);

// The artefact folder of env.ts ARTEFACTS (SLOUCHCAT_E2E_ARTEFACTS moves it, e2e/parallel.mjs).
const logFile = process.env.SLOUCHCAT_E2E_ARTEFACTS
  ? join(process.env.SLOUCHCAT_E2E_ARTEFACTS, 'server.log')
  : fileURLToPath(new URL('../node_modules/.playwright/server.log', import.meta.url));
mkdirSync(dirname(logFile), { recursive: true });
// Emptied, then appended to: every write lands at the end, also next to other writers.
writeFileSync(logFile, '');
const log = createWriteStream(logFile, { flags: 'a' });

const root = mkdtempSync(join(tmpdir(), 'slouchcat-e2e-'));
const configDir = join(root, 'config');
const cacheDir = join(root, 'cache');

const server = spawn(
  binary,
  [
    'serve',
    '--listen',
    `:${port}`,
    '--config-dir',
    configDir,
    '--cache-dir',
    cacheDir,
    '--dev',
    '--log-format',
    'text',
    // Debug records go into the log scan of global-teardown.ts too (A-9).
    '--log-level',
    'debug',
  ],
  {
    stdio: ['ignore', 'pipe', 'pipe'],
    env: {
      ...process.env,
      // No TMDB key in the e2e run: titles come from the file names. A wish spec stores a key for
      // its own time; TMDB is then the mock (with --dev only), which knows none of the library's
      // titles, so they stay as they are.
      SLOUCHCAT_TMDB_API_KEY: '',
      SLOUCHCAT_TEST_TMDB_BASE_URL: `http://127.0.0.1:${tmdb.port}/3`,
      SLOUCHCAT_TEST_TMDB_IMAGE_BASE_URL: `http://127.0.0.1:${tmdb.port}/t/p`,
      // The specs that log in, try PINs or open invitation links give every test its own client
      // address (X-Forwarded-For, e2e/fixtures.ts), so the limit of 10 attempts per minute and
      // address does not couple tests to each other. The browser connects from the loopback.
      SLOUCHCAT_TRUSTED_PROXIES: 'private',
      // The library folders of the suite lie here, not under the default /media (idea 02, E14).
      SLOUCHCAT_BROWSE_ROOTS: browseRoots,
      // The public Trakt lists come from the local mock (trakt-server.mjs) with a fake client id.
      SLOUCHCAT_TRAKT_CLIENT_ID: TRAKT_CLIENT_ID,
      SLOUCHCAT_TRAKT_BASE_URL: `http://127.0.0.1:${trakt.port}`,
      // E-mail through the SMTP mock, plain text (fake credentials; the log scan looks for them).
      SLOUCHCAT_SMTP_HOST: '127.0.0.1',
      SLOUCHCAT_SMTP_PORT: String(smtp.port),
      SLOUCHCAT_SMTP_USER: SMTP_USER,
      SLOUCHCAT_SMTP_PASSWORD: SMTP_PASSWORD,
      SLOUCHCAT_SMTP_FROM: SMTP_FROM,
      SLOUCHCAT_SMTP_TLS: 'none',
      // The Telegram bot API and the release manifest of the mocks; the server honours both base
      // URLs in development mode (--dev) only. Push needs no setting: the endpoints come with the
      // subscriptions, which the specs take from the push mock.
      SLOUCHCAT_TELEGRAM_BOT_TOKEN: TELEGRAM_BOT_TOKEN,
      SLOUCHCAT_TELEGRAM_BASE_URL: `http://127.0.0.1:${telegram.port}`,
      SLOUCHCAT_UPDATE_MANIFEST_URL: `http://127.0.0.1:${update.port}/manifest.json`,
      // The radio catalog and the Wikidata endpoint of the mock (read by the radiotest build
      // only) and the relay buffers in the artefact folder. It is no tmpfs; the radiotest build
      // takes it as one with SLOUCHCAT_TEST_RADIO_DISK_BUFFER (plan D-14), so the relays keep a
      // time shift window and the player can play behind live (concept 16 stage 2). Never set in
      // production.
      SLOUCHCAT_TEST_RADIO_CATALOG_URL: `http://127.0.0.1:${radio.port}`,
      SLOUCHCAT_TEST_RADIO_WIKIDATA_URL: `http://127.0.0.1:${radio.port}/sparql`,
      SLOUCHCAT_RADIO_DIR: join(dirname(logFile), 'radio'),
      SLOUCHCAT_TEST_RADIO_DISK_BUFFER: '1',
      // Every audiobook source (Audible, Audnexus, DNB, Apple Books, Open Library, Google Books)
      // asks the mock instead of the internet; the server honours it with --dev only.
      SLOUCHCAT_TEST_BOOKS_BASE_URL: `http://127.0.0.1:${books.port}`,
      // The spotlight stage starts at slide 0 in the suite instead of a random one (concept 08).
      SLOUCHCAT_HERO_START: '0',
      // One manual spotlight fetch every 2 s instead of every minute (discover.ts refreshSpotlight):
      // the specs that refresh twice waited the minute out, up to 60 s per test and browser. The
      // server honours it with --dev only; the full minute is checked by TestSpotlightRefresh.
      SLOUCHCAT_TEST_SPOTLIGHT_REFRESH_GAP: '2s',
      // 1000 new wishes per profile and hour instead of 20: the specs make their wishes as the
      // owner's primary profile, in two browsers (and a retry) on one server, and the server keeps
      // the count in its database. --dev only; the 20 are checked by contract_wishes_test.go.
      SLOUCHCAT_TEST_WISH_CREATE_PER_HOUR: '1000',
      // The live TV source simulator (read by the livetest build only): the one local address live
      // TV may reach. Never set in production.
      SLOUCHCAT_TEST_LIVE_SIM: `127.0.0.1:${liveSimPort}`,
    },
  },
);

// To the console as before, and into the log file for the scan.
server.stdout.pipe(process.stdout);
server.stderr.pipe(process.stderr);
server.stdout.pipe(log, { end: false });
server.stderr.pipe(log, { end: false });

const cleanup = () => rmSync(root, { recursive: true, force: true });

for (const signal of ['SIGINT', 'SIGTERM']) {
  process.on(signal, () => server.kill(signal));
}
server.on('exit', (code) => {
  liveSim.kill('SIGTERM');
  cleanup();
  log.end();
  void Promise.all([
    feed.close(),
    trakt.close(),
    smtp.close(),
    push.close(),
    telegram.close(),
    update.close(),
    radio.close(),
    books.close(),
    seerr.close(),
    tmdb.close(),
    radarr.close(),
    sonarr.close(),
  ]).finally(() => process.exit(code ?? 0));
});
