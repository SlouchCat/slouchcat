import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import {
  expect,
  request,
  test,
  type APIRequestContext,
  type Browser,
  type BrowserContext,
  type Page,
} from '@playwright/test';
import { openGroups } from './admin';
import { CSRF } from './catalog';
import { MEDIA_DIR, SEERR_BASE, SMTP_PORT, TMDB_BASE } from './env';
import { startFreshServer, type FreshServer } from './fresh-server';
import { expectFocusOn, expectNoFocusTrap, focused, resetFocus, tabTo } from './keyboard';
import { mails, resetChannelMocks, setChannel } from './mocks';
import { SMTP_FROM, SMTP_PASSWORD, SMTP_USER } from './smtp-server.mjs';
import { openWishes, seerrRequests } from './wishes';

// Sandbox mode («Testbetrieb», concept 29, 8.4 point 3, «Wächter 3»): a server that runs as a copy
// says so on every page of the administration and next to the logo, and refuses what would reach
// the outside: a test message, a wish. The run's main server is not in sandbox mode, so the spec
// starts a server of its own (fresh-server.ts) with SLOUCHCAT_SANDBOX=on and the instance name
// «Test», pointed at the run's mocks of SMTP, TMDB and Seerr. The mocks are the run's own, so the
// spec proves in them that nothing arrived. The owner is set up through the API; the assertions
// are made in the browser.

test.describe.configure({ mode: 'serial' });
test.use({ storageState: { cookies: [], origins: [] } });

const de = JSON.parse(readFileSync(new URL('../src/locales/de.json', import.meta.url), 'utf8')) as {
  system: { sandbox: { title: string; body: string } };
  errors: { code: { sandbox: string } };
  wishes: { sandbox: string; page: { empty: { title: string } } };
  admin: { home: { server: { sandbox: string; sandboxOn: string } } };
};

const INSTANCE = 'Test';
const OWNER = { email: 'sandbox-owner@example.test', password: 'sandbox-password-0815' };

let server: FreshServer;
let api: APIRequestContext;
let context: BrowserContext;
let page: Page;

/** An empty film folder below the media root: the first library, so the wizard is finished. */
function emptyFolder(): string {
  const path = join(MEDIA_DIR, '.e2e', 'Sandbox', 'Filme');
  mkdirSync(path, { recursive: true });
  writeFileSync(join(path, 'readme.txt'), 'no media here');
  return path;
}

async function signedInPage(browser: Browser): Promise<void> {
  context = await browser.newContext({ locale: 'de-CH', storageState: await api.storageState() });
  page = await context.newPage();
}

test.beforeAll(async ({ browser }) => {
  server = await startFreshServer(undefined, {
    SLOUCHCAT_SANDBOX: 'on',
    SLOUCHCAT_INSTANCE_NAME: INSTANCE,
    // The e-mail server of the run's mock (start-server.mjs): the admin test mail needs one
    // configured before it reaches the sandbox's refusal.
    SLOUCHCAT_SMTP_HOST: '127.0.0.1',
    SLOUCHCAT_SMTP_PORT: String(SMTP_PORT),
    SLOUCHCAT_SMTP_USER: SMTP_USER,
    SLOUCHCAT_SMTP_PASSWORD: SMTP_PASSWORD,
    SLOUCHCAT_SMTP_FROM: SMTP_FROM,
    SLOUCHCAT_SMTP_TLS: 'none',
    // TMDB of the run's mock for the titles outside the library (e2e/wishes.ts stores its key).
    SLOUCHCAT_TEST_TMDB_BASE_URL: `${TMDB_BASE}/3`,
    SLOUCHCAT_TEST_TMDB_IMAGE_BASE_URL: `${TMDB_BASE}/t/p`,
    SLOUCHCAT_TEST_WISH_CREATE_PER_HOUR: '1000',
  });
  api = await request.newContext({ baseURL: server.url, extraHTTPHeaders: CSRF });
  const setup = await api.post('/api/v1/setup', {
    data: {
      ...OWNER,
      language: 'de',
      library: {
        name: 'Filme',
        kind: 'video',
        roots: [{ path: emptyFolder(), content: 'movie', providers: ['tmdb'] }],
      },
    },
  });
  expect(setup.status(), await setup.text()).toBe(201);
  const login = await api.post('/api/v1/auth/login', { data: OWNER });
  expect(login.ok(), await login.text()).toBe(true);
  await resetChannelMocks();
  await signedInPage(browser);
});

test.afterAll(async () => {
  await context?.close();
  await api?.dispose();
  // The Seerr mock is the run's: the next spec finds it as at the start.
  await fetch(`${SEERR_BASE}/__reset`, { method: 'POST' });
  await server?.stop();
});

const band = (on: Page) => on.getByRole('note').filter({ hasText: de.system.sandbox.body });
const badge = (on: Page) => on.getByTitle(INSTANCE, { exact: true });
const brand = (on: Page) => on.getByRole('banner').getByRole('link', { name: /^Slouchcat/ });

test('the band on the administration, the badge next to the logo and in the title, also signed out', async ({
  browser,
}) => {
  await page.goto(`${server.url}/admin`);
  await expect(band(page)).toBeVisible();
  // «Testbetrieb» is the band's title, the sentence its body: both in sight.
  await expect(band(page).getByText(de.system.sandbox.title, { exact: true })).toBeVisible();
  await expect(band(page).getByText(de.system.sandbox.body, { exact: true })).toBeVisible();
  await expect(page.getByRole('banner').getByTitle(INSTANCE, { exact: true })).toBeVisible();
  await expect(page).toHaveTitle(/^\[Test\] /);

  // A further page of the administration: the band again, and the fact «Testbetrieb: an».
  await page.goto(`${server.url}/admin/server`);
  await expect(page.getByRole('heading', { level: 1, name: 'Server' })).toBeVisible();
  await expect(band(page)).toBeVisible();
  const fact = page.locator('dl > div', {
    has: page.locator('dt', { hasText: new RegExp(`^${de.admin.home.server.sandbox}$`) }),
  });
  await expect(fact.locator('dd')).toHaveText(de.admin.home.server.sandboxOn);

  // A viewer page: the badge in the header, no band (only the administration has it).
  await page.goto(`${server.url}/`);
  await expect(page.getByRole('banner').getByTitle(INSTANCE, { exact: true })).toBeVisible();
  await expect(page).toHaveTitle(/^\[Test\] /);
  await expect(band(page)).toHaveCount(0);

  // Signed out: the login page shows the badge next to its logo.
  const guest = await browser.newContext({ locale: 'de-CH' });
  try {
    const login = await guest.newPage();
    await login.goto(`${server.url}/login`);
    await expect(login.getByRole('button', { name: 'Anmelden' })).toBeVisible();
    await expect(badge(login)).toBeVisible();
    await expect(login).toHaveTitle(/^\[Test\] /);
  } finally {
    await guest.close();
  }
});

test('the admin test mail and the test message of the own e-mail channel are refused; no mail goes out', async () => {
  // The administration's test mail: the e-mail server is configured (the environment above).
  await page.goto(`${server.url}/admin/integrations?item=email`);
  const email = page.getByRole('region', { name: 'E-Mail-Server', exact: true });
  await expect(email.getByRole('textbox', { name: 'Server und Port', exact: true })).toHaveValue(
    '127.0.0.1',
  );
  await email.getByRole('button', { name: 'Testmail senden' }).click();
  await expect(email.getByText(de.errors.code.sandbox)).toBeVisible();

  // The owner's own e-mail channel, switched on (a local setting, which sandbox mode keeps).
  await setChannel(api, 'email', {
    enabled: true,
    events: ['errors'],
    email: { address: OWNER.email },
  });
  await page.goto(`${server.url}/settings/notifications`);
  const mail = page.getByRole('region', { name: 'E-Mail' });
  await openGroups(page, mail.getByRole('button', { name: 'E-Mail' }));
  await mail.getByRole('button', { name: 'Testnachricht' }).click();
  await expect(mail.getByText(de.errors.code.sandbox)).toBeVisible();
  await expect(mail.getByText('Testnachricht gesendet.')).toHaveCount(0);

  expect(await mails()).toEqual([]);
});

test('a wish is refused with its message; the wishes page and the Seerr mock stay empty', async () => {
  // The wishes on against the Seerr mock; its connection test only reads, so it passes.
  await openWishes(api);
  expect(await seerrRequests()).toEqual([]);

  await page.goto(`${server.url}/search?q=Glas`);
  const missing = page.getByRole('region', { name: 'Noch nicht in der Bibliothek' });
  await missing.getByRole('button', { name: 'Glasvogel anfordern' }).click();
  const dialog = page.getByRole('dialog', { name: 'Film anfordern: Glasvogel' });
  await dialog.getByRole('button', { name: 'Anfordern', exact: true }).click();
  await expect(dialog.getByText(de.wishes.sandbox)).toBeVisible();

  await page.goto(`${server.url}/wishes`);
  await expect(page.getByText(de.wishes.page.empty.title)).toBeVisible();
  expect(await seerrRequests()).toEqual([]);
});

test('Tab passes the badge and the band: brand link, the next header control, back @keyboard', async () => {
  await page.goto(`${server.url}/admin/server`);
  await expect(band(page)).toBeVisible();
  // Neither the badge nor the band holds a Tab stop.
  const stops = 'a[href], button, input, select, textarea, [tabindex]';
  await expect(badge(page).locator(stops)).toHaveCount(0);
  await expect(band(page).locator(stops)).toHaveCount(0);

  await resetFocus(page);
  await tabTo(page, brand(page));
  await page.keyboard.press('Tab');
  const next = await focused(page);
  const holds = (scope: ReturnType<typeof badge>) =>
    scope.evaluate((element) => element.contains(document.activeElement));
  const where = {
    header: await holds(page.getByRole('banner')),
    badge: await holds(badge(page)),
    band: await holds(band(page)),
  };
  expect(where, `after the brand link: ${next.tag}:${next.name}`).toEqual({
    header: true,
    badge: false,
    band: false,
  });
  await expect(brand(page)).not.toBeFocused();
  await expectFocusOn(page, page.locator(':focus'));

  await page.keyboard.press('Shift+Tab');
  await expectFocusOn(page, brand(page));
  await expectNoFocusTrap(page, 200);
});
