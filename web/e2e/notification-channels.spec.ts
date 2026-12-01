import { appendFileSync, constants, copyFileSync, readdirSync, rmSync } from 'node:fs';
import { join } from 'node:path';
import type { Page, TestInfo } from '@playwright/test';
import { createProfile, loginOwner } from './accounts';
import { CSRF } from './catalog';
import { introSeason, setWatchlist } from './discover';
import { OWNER, OWNER_PROFILE } from './env';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import {
  addPushSubscription,
  botMessages,
  channel,
  mailsTo,
  newPushSubscription,
  pushes,
  resetChannels,
  setChannel,
  smtpRejectAuth,
  telegramDrop,
  telegramStart,
} from './mocks';
import { INTRO_SHOW_TITLE, itemIdByTitle } from './playback';
import { SMTP_FROM } from './smtp-server.mjs';
import { BOT_USERNAME, CHAT_ID } from './telegram-server.mjs';
import { areaTab, openGroups } from './admin';

// Notification channels (A-6, E-8 channel part) against the server and the mocks of
// start-server.mjs: e-mail through the SMTP mock, Telegram through the bot API mock, Web Push
// through the push service mock (headless browsers cannot receive pushes, so the spec registers a
// subscription of the mock through the API, as the page would). The settings page by keyboard
// (rule 8): one block per channel that folds away by its band (concept 12, mockup Ben-A). Every
// test leaves the main account's channels off again.

test.afterEach(async ({ owner }) => {
  await resetChannels(owner);
});

/** A channel's block: a region named by its band. */
const card = (page: Page, name: 'E-Mail' | 'Web-Push' | 'Telegram') =>
  page.getByRole('region', { name });

const pageTitle = (page: Page) =>
  page.getByRole('heading', { level: 1, name: 'Benachrichtigungskanäle' });

/** The page with every block opened: they start closed (concept 24, P-3). */
async function openSettings(page: Page): Promise<void> {
  await page.goto('/settings/notifications');
  await expect(pageTitle(page)).toBeVisible();
  await openGroups(page, card(page, 'E-Mail').getByRole('button', { name: 'E-Mail' }));
}

/** Switches the channel of `name` on and stores it with its events as they are. */
async function switchOn(page: Page, name: 'E-Mail' | 'Web-Push' | 'Telegram'): Promise<void> {
  const box = card(page, name);
  const toggle = box.getByRole('switch', { name: 'Aktiv' });
  // Already on (linking Telegram switches it on): «Speichern» would send nothing (decision 18).
  if (await toggle.isChecked()) return;
  // The switch's input is visually hidden under its track: a pointer clicks the label around both.
  await box.locator('label', { has: page.getByRole('switch', { name: 'Aktiv' }) }).click();
  await box.getByRole('button', { name: 'Speichern' }).click();
  await expect(box.getByText('Gespeichert.')).toBeVisible();
  await expect(toggle).toBeChecked();
}

test('e-mail: the test message reaches the mail server; a refused login shows the failure', async ({
  page,
}) => {
  await openSettings(page);
  const mail = card(page, 'E-Mail');
  await expect(mail.getByLabel('E-Mail-Adresse')).toHaveValue(OWNER.email);
  await expect(mail.getByRole('checkbox', { name: 'Fehler' })).toBeVisible();
  // M9: the acquisition event is gone with its producer I-1. Concept 25 F-14 added the three of
  // the wishes, offered whether the wishes are on or not: seven types for the owner.
  // Since contract 1.49.0 (concept 28 LS-22) «Live-TV: Erinnerungen» for a profile with live TV.
  // Since contract 1.52.0 (stage 5, 11 section 11) «Live-TV: Aufnahme fertig» and «Live-TV:
  // Aufnahme fehlgeschlagen»; the notices only for the bell (live_channel_gone and the others)
  // have no switch here.
  await expect(mail.getByRole('checkbox')).toHaveCount(10);
  await expect(mail.getByRole('checkbox', { name: 'Live-TV: Aufnahme fertig' })).toBeVisible();
  await expect(
    mail.getByRole('checkbox', { name: 'Live-TV: Aufnahme fehlgeschlagen' }),
  ).toBeVisible();
  await expect(mail.getByRole('checkbox', { name: 'Beschaffungsstatus' })).toHaveCount(0);
  await switchOn(page, 'E-Mail');

  await mail.getByRole('button', { name: 'Testnachricht' }).click();
  await expect(mail.getByText('Testnachricht gesendet.')).toBeVisible();
  await expect.poll(async () => (await mailsTo(OWNER.email)).length).toBe(1);
  const [sent] = await mailsTo(OWNER.email);
  expect(sent?.from).toBe(SMTP_FROM);
  expect(sent?.subject).not.toBe('');

  // The mail server refuses the (right) password once: the send fails with the password in play,
  // and the log scan of the run (global-teardown.ts) checks that it did not reach the log (A-9).
  await smtpRejectAuth(1);
  await mail.getByRole('button', { name: 'Testnachricht' }).click();
  await expect(mail.getByText(/Die Nachricht ging nicht weg/)).toBeVisible();
  expect(await mailsTo(OWNER.email)).toHaveLength(1);
});

test('Telegram: the link code to the bot, "Verknüpft" within 10 s, the test message, unlink', async ({
  page,
  owner,
}) => {
  await openSettings(page);
  const bot = card(page, 'Telegram');
  await expect(bot.getByText('Nicht verknüpft')).toBeVisible();
  await bot.getByRole('button', { name: 'Verknüpfen' }).click();
  const instruction = bot.getByText(`Sende dem Bot @${BOT_USERNAME} die Nachricht /start`);
  await expect(instruction).toBeVisible();
  const code = /\/start ([A-Z0-9]{6})$/.exec((await instruction.textContent()) ?? '')?.[1];
  expect(code, 'link code in the instruction').toBeDefined();
  await expect(bot.getByRole('link', { name: /In Telegram öffnen/ })).toHaveAttribute(
    'href',
    `https://t.me/${BOT_USERNAME}?start=${code}`,
  );

  // The user sends "/start CODE"; the server polls the bot, links the chat and confirms there.
  await telegramStart(code!);
  // The status line announces it (the chip says it as well).
  await expect(bot.getByRole('status').getByText(`Verknüpft mit Chat ${CHAT_ID}`)).toBeVisible({
    timeout: 10_000,
  });
  const linkedChip = bot.getByText(`Verknüpft mit Chat ${CHAT_ID}`).first();
  await expect(instruction).toHaveCount(0);
  await expect
    .poll(
      async () =>
        (await botMessages()).filter((message) => message.chatId === String(CHAT_ID)).length,
    )
    .toBeGreaterThanOrEqual(1);
  await switchOn(page, 'Telegram');

  // A lost connection to the bot API (the token is in its URL, A-9): the send fails once.
  await telegramDrop(1, 'sendMessage');
  await bot.getByRole('button', { name: 'Testnachricht' }).click();
  await expect(bot.getByText(/Die Nachricht ging nicht weg/)).toBeVisible();

  const before = (await botMessages()).length;
  await bot.getByRole('button', { name: 'Testnachricht' }).click();
  await expect(bot.getByText('Testnachricht gesendet.')).toBeVisible();
  await expect.poll(async () => (await botMessages()).length).toBe(before + 1);
  expect((await botMessages()).at(-1)?.chatId).toBe(String(CHAT_ID));

  // «Verknüpfung lösen» asks first (concept 12, 11.5 point 5), by keyboard: Escape keeps the
  // link and gives the focus back to the button; Enter on the confirmation unlinks, and the h1
  // takes the focus of the button that went with the link.
  const unlink = bot.getByRole('button', { name: 'Verknüpfung lösen' });
  await resetFocus(page);
  await tabTo(page, unlink, 60);
  await page.keyboard.press('Enter');
  const question = page.getByRole('alertdialog', { name: 'Verknüpfung lösen?' });
  await expect(question).toBeVisible();
  await expectFocusOn(page, question.getByRole('button', { name: 'Verknüpfung lösen' }));
  await page.keyboard.press('Escape');
  await expect(question).toHaveCount(0);
  await expectFocusOn(page, unlink);
  await expect(linkedChip).toBeVisible();
  await page.keyboard.press('Enter');
  await expect(question).toBeVisible();
  await expectFocusOn(page, question.getByRole('button', { name: 'Verknüpfung lösen' }));
  await page.keyboard.press('Enter');
  await expect(question).toHaveCount(0);
  await expect(bot.getByText('Nicht verknüpft')).toBeVisible();
  await expect(pageTitle(page)).toBeFocused();
  expect((await channel(owner, 'telegram')).telegram?.linked).toBe(false);
});

test('Web Push: the test message reaches the push service encrypted; an expired one goes', async ({
  page,
  owner,
}) => {
  const subscription = await newPushSubscription();
  await addPushSubscription(owner, subscription, 'E2E-Gerät');
  await openSettings(page);
  const web = card(page, 'Web-Push');
  await expect(web.getByRole('list', { name: 'Angemeldete Geräte' })).toContainText('E2E-Gerät');
  await switchOn(page, 'Web-Push');

  await web.getByRole('button', { name: 'Testnachricht' }).click();
  await expect(web.getByText('Testnachricht gesendet.')).toBeVisible();
  await expect
    .poll(async () => (await pushes()).filter((push) => push.status === 201).length)
    .toBe(1);
  const [delivered] = (await pushes()).filter((push) => push.status === 201);
  expect(delivered?.error, 'the mock decrypts what the server encrypted').toBeNull();
  expect(delivered?.payload).toMatchObject({ title: expect.any(String) });

  // A subscription its push service reports gone (410) is deleted by the server.
  await addPushSubscription(owner, await newPushSubscription(true), 'Abgelaufen');
  await web.getByRole('button', { name: 'Testnachricht' }).click();
  await expect.poll(async () => (await pushes()).some((push) => push.status === 410)).toBe(true);
  await expect
    .poll(async () =>
      ((await channel(owner, 'push')).push?.subscriptions ?? []).map((entry) => entry.deviceName),
    )
    .toEqual(['E2E-Gerät']);
});

/** Copies of E-8 (S01E13, S01E14, S01E18, S01E19): numbers notifications.spec.ts does not use. */
function copyTarget(testInfo: TestInfo): string {
  const project = Math.max(0, ['chromium', 'firefox', 'webkit'].indexOf(testInfo.project.name));
  return String(13 + project * 5 + Math.min(testInfo.retry, 1)).padStart(2, '0');
}

test('E-8: a new episode of a series on the watchlist reaches the e-mail channel with the profile name', async ({
  owner,
}, testInfo) => {
  // Copy to mail: the scan, the dispatch through the job queue and the SMTP delivery (plan A-6).
  test.setTimeout(180_000);
  await setChannel(owner, 'email', { enabled: true, events: ['new_content'] });
  const series = await itemIdByTitle(owner, INTRO_SHOW_TITLE);
  await setWatchlist(owner, series, true);

  const season = introSeason();
  const source = readdirSync(season).find((name) => /S01E01\.\w+$/.test(name));
  if (!source) throw new Error(`no S01E01 in ${season}`);
  const number = copyTarget(testInfo);
  const target = join(season, source.replace('S01E01', `S01E${number}`));
  // Bytes of its own at the end: the scan must not take the copy for a file of an earlier copy
  // that moved (equal size and partial hash, B-9).
  copyFileSync(join(season, source), target, constants.COPYFILE_EXCL);
  appendFileSync(target, `slouchcat-e2e ${testInfo.project.name} ${Date.now()}`);
  try {
    await expect
      .poll(async () => (await mailsTo(OWNER.email)).map((mail) => mail.subject), {
        timeout: 120_000,
        intervals: [2000],
      })
      .toContainEqual(expect.stringMatching(new RegExp(`^\\[${OWNER_PROFILE}\\] `)));
  } finally {
    rmSync(target, { force: true });
  }
});

test('keyboard: arrows to "Kanäle einstellen", Tab/Space/Enter in the blocks, fold, leave; no trap @keyboard', async ({
  page,
  owner,
}) => {
  // The main account starts with "Neue Inhalte" chosen (plan 5.2) and other tests choose it too:
  // the e-mail channel starts without it here, so Space has something to switch on.
  await setChannel(owner, 'email', { enabled: false, events: ['announcements'] });
  // The inbox is a browsing page: the arrows reach the link next to "Zurück". The first arrow
  // lands on the newest entry (on "Zurück" when the inbox is empty); up reaches the buttons.
  await page.goto('/notifications');
  await expect(page.getByRole('heading', { level: 1, name: 'Benachrichtigungen' })).toBeVisible();
  const link = page.getByRole('link', { name: 'Kanäle einstellen' });
  await resetFocus(page);
  await page.keyboard.press('ArrowDown');
  await expect(page.locator(':focus')).toHaveCount(1);
  const entries = page.getByRole('list', { name: 'Benachrichtigungen' });
  if ((await entries.locator(':focus').count()) > 0) await page.keyboard.press('ArrowUp');
  await expectVisibleFocus(page);
  for (let presses = 0; presses < 3; presses += 1) {
    if (await link.evaluate((element) => element === document.activeElement)) break;
    await page.keyboard.press('ArrowRight');
  }
  await expectFocusOn(page, link);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/settings\/notifications$/);
  await expect(pageTitle(page)).toBeVisible();
  // Every account has this page: no administration shell, so it keeps today's density (S-1).
  expect(await page.evaluate(() => document.documentElement.dataset.shell ?? null)).toBeNull();

  // Every block starts closed and its band says what it holds (concept 24, P-3); Space on the
  // band opens the e-mail block, the focus stays on the band.
  const mail = card(page, 'E-Mail');
  const mailBand = mail.getByRole('button', { name: 'E-Mail' });
  const toggle = mail.getByRole('switch', { name: 'Aktiv' });
  await expect(mailBand).toHaveAttribute('aria-expanded', 'false');
  await expect(mail.getByText(OWNER.email)).toBeVisible();
  await expect(toggle).toBeHidden();
  await resetFocus(page);
  await tabTo(page, mailBand);
  await page.keyboard.press('Space');
  await expect(mailBand).toHaveAttribute('aria-expanded', 'true');
  await expectFocusOn(page, mailBand);

  // E-mail block: Space switches, Tab reaches the address, the events and "Speichern".
  await tabTo(page, toggle);
  await page.keyboard.press('Space');
  await expect(toggle).toBeChecked();
  await page.keyboard.press('Tab');
  await expectFocusOn(page, mail.getByLabel('E-Mail-Adresse'));
  // Arrows move the caret inside the field, not the focus.
  await page.keyboard.press('ArrowLeft');
  await expect(mail.getByLabel('E-Mail-Adresse')).toBeFocused();
  const newContent = mail.getByRole('checkbox', { name: 'Neue Inhalte' });
  await tabTo(page, newContent);
  await page.keyboard.press('Space');
  await expect(newContent).toBeChecked();
  await tabTo(page, mail.getByRole('button', { name: 'Speichern' }));
  await page.keyboard.press('Enter');
  await expect(mail.getByText('Gespeichert.')).toBeVisible();
  // «Testnachricht» stands before «Speichern» (mockup Ben-A).
  await page.keyboard.press('Shift+Tab');
  await expectFocusOn(page, mail.getByRole('button', { name: 'Testnachricht' }));

  // An unsaved change survives folding the block by its band (Enter) and unfolding it again.
  const announcements = mail.getByRole('checkbox', { name: 'Ankündigungen' });
  await resetFocus(page);
  await tabTo(page, announcements);
  await page.keyboard.press('Space');
  await expect(announcements).not.toBeChecked();
  const band = mail.getByRole('button', { name: 'E-Mail' });
  await resetFocus(page);
  await tabTo(page, band);
  await page.keyboard.press('Enter');
  await expect(band).toHaveAttribute('aria-expanded', 'false');
  await expect(announcements).toBeHidden();
  await expect(mail.getByText('Ungespeicherte Änderungen')).toBeVisible();
  await expect(mail.getByText(OWNER.email)).toBeVisible();
  await page.keyboard.press('Enter');
  await expect(band).toHaveAttribute('aria-expanded', 'true');
  await expect(announcements).not.toBeChecked();

  // Leaving the page with it asks first; Enter stays on «Auf der Seite bleiben».
  await resetFocus(page);
  await tabTo(page, page.getByRole('banner').getByRole('link', { name: 'Slouchcat' }));
  await page.keyboard.press('Enter');
  const question = page.getByRole('alertdialog', {
    name: 'Seite mit ungespeicherten Änderungen verlassen?',
  });
  await expect(question).toBeVisible();
  await expectFocusOn(page, question.getByRole('button', { name: 'Auf der Seite bleiben' }));
  await page.keyboard.press('Enter');
  await expect(question).toHaveCount(0);
  await expect(page).toHaveURL(/\/settings\/notifications$/);
  await expect(announcements).not.toBeChecked();
  // Changing it back is no change any more.
  await resetFocus(page);
  await tabTo(page, announcements);
  await page.keyboard.press('Space');
  await expect(announcements).toBeChecked();
  await expect(mail.getByText('Ungespeicherte Änderungen')).toHaveCount(0);

  // On through the other blocks to the end of the page; Enter opens the Telegram block.
  const botBand = card(page, 'Telegram').getByRole('button', { name: 'Telegram' });
  await tabTo(page, botBand, 60);
  await page.keyboard.press('Enter');
  await expect(botBand).toHaveAttribute('aria-expanded', 'true');
  await tabTo(page, card(page, 'Telegram').getByRole('button', { name: 'Verknüpfen' }), 60);
  await expectNoFocusTrap(page);

  // The browser's back returns to the inbox.
  await page.goBack();
  await expect(page).toHaveURL(/\/notifications$/);
  const stored = await channel(page.request, 'email');
  expect(stored).toMatchObject({ enabled: true });
  expect(stored.events).toContain('new_content');
});

test('admin: the page stays in the administration, compact, with the link to the integrations @keyboard', async ({
  page,
}) => {
  await page.goto('/admin/notifications');
  await expect(pageTitle(page)).toBeVisible();
  const nav = page.getByRole('navigation', { name: 'Verwaltung' });
  // The sidebar's tree marks the area «Automatisierung» and the page, its tabs the page (build
  // plan 2.5).
  await expect(nav.getByRole('button', { name: /^Automatisierung(,|$)/ })).toHaveAttribute(
    'aria-current',
    'true',
  );
  await expect(nav.getByRole('link', { name: /^Benachrichtigungen(,|$)/ })).toHaveAttribute(
    'aria-current',
    'page',
  );
  const entry = areaTab(page, 'Benachrichtigungen');
  await expect(entry).toHaveAttribute('aria-current', 'page');
  await expect(page.getByRole('navigation', { name: 'Hauptnavigation' })).toHaveCount(0);
  // The administration's shell sets the compact density.
  expect(await page.evaluate(() => document.documentElement.dataset.shell)).toBe('admin');
  const toServer = page.getByRole('link', {
    name: 'Kanäle des Servers einrichten → Integrationen',
  });
  await expect(toServer).toBeVisible();

  // The area's tabs are one Tab stop; ← reaches «Integrationen», Enter follows and keeps the
  // sidebar.
  await resetFocus(page);
  await tabTo(page, entry);
  await page.keyboard.press('ArrowLeft');
  await expectFocusOn(page, areaTab(page, 'Integrationen'));
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/admin\/integrations$/);
  await expect(nav).toBeVisible();
  // Back returns to the page and the entry is current again.
  await page.goBack();
  await expect(page).toHaveURL(/\/admin\/notifications$/);
  await expect(entry).toHaveAttribute('aria-current', 'page');

  // The link at the top of the page by Tab and Enter; Back returns.
  await resetFocus(page);
  await tabTo(page, toServer);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/admin\/integrations$/);
  await expect(page.getByRole('heading', { level: 1, name: 'Integrationen' })).toBeVisible();
  await page.goBack();
  await expect(pageTitle(page)).toBeVisible();

  // A block starts closed (concept 24, P-3), unfolds by its band (Enter) and folds again; the
  // page has no focus trap.
  const band = card(page, 'E-Mail').getByRole('button', { name: 'E-Mail' });
  await expect(band).toHaveAttribute('aria-expanded', 'false');
  await resetFocus(page);
  await tabTo(page, band);
  await page.keyboard.press('Enter');
  await expect(band).toHaveAttribute('aria-expanded', 'true');
  await expectFocusOn(page, band);
  await page.keyboard.press('Enter');
  await expect(band).toHaveAttribute('aria-expanded', 'false');
  await expectNoFocusTrap(page);

  // The account page under /settings stays outside: app column, no link to the integrations.
  await page.goto('/settings/notifications');
  await expect(pageTitle(page)).toBeVisible();
  await expect(toServer).toHaveCount(0);
  await expect(page.getByRole('navigation', { name: 'Verwaltung' })).toHaveCount(0);
});

test('another profile than the primary one sees the channels without controls', async ({
  browser,
  baseURL,
  extraHTTPHeaders,
  owner,
}) => {
  // Only the primary profile changes the account's channels (the server answers 403
  // primary_profile_required); another profile gets the notice of /settings/profiles.
  const second = await createProfile(owner, { name: 'E2E Kanäle', language: 'de' });
  const context = await browser.newContext({ baseURL, locale: 'de-CH', extraHTTPHeaders });
  try {
    await loginOwner(context.request);
    const selected = await context.request.post(`/api/v1/auth/profiles/${second.id}/select`, {
      headers: CSRF,
    });
    expect(selected.status()).toBe(200);
    const page = await context.newPage();
    await openSettings(page);
    await expect(page.getByText('Nur im Hauptprofil')).toBeVisible();
    const mail = card(page, 'E-Mail');
    await expect(mail.getByRole('term')).toHaveText(['Ereignisse', 'E-Mail-Adresse']);
    await expect(mail.getByRole('definition').last()).toHaveText(OWNER.email);
    await expect(card(page, 'Web-Push')).toBeVisible();
    await expect(card(page, 'Telegram')).toBeVisible();
    // Nothing to change: the only buttons in the list fold the blocks.
    const list = page.getByRole('list', { name: 'Kanäle' });
    for (const role of ['switch', 'checkbox', 'textbox'] as const) {
      await expect(list.getByRole(role)).toHaveCount(0);
    }
    await expect(list.getByRole('button')).toHaveText(['E-Mail', 'Telegram', 'Web-Push']);

    // By keyboard: Tab reaches "Profil wechseln" with a visible focus and Enter opens the profile
    // picker; back on the page, nothing traps the focus.
    const action = page.getByRole('link', { name: 'Profil wechseln', exact: true });
    await resetFocus(page);
    await tabTo(page, action);
    await expectVisibleFocus(page);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/profiles$/);
    await page.goBack();
    await expect(page).toHaveURL(/\/settings\/notifications$/);
    await expect(card(page, 'E-Mail')).toBeVisible();
    await resetFocus(page);
    await expectNoFocusTrap(page);
  } finally {
    await context.close();
    await owner.delete(`/api/v1/profiles/${second.id}`, { headers: CSRF });
  }
});
