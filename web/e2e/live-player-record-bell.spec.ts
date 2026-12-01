import type { Page } from '@playwright/test';
import type { components } from '@slouchcat/api-client';
import { expect, test } from './fixtures';
import { expectNoFocusTrap, resetFocus, tabTo } from './keyboard';
import { liveRights } from './live-stubs';

// The recordings in the bell and in the notification channels (concept 28 stage 5, P15) by
// keyboard (rule 8): LS-23 the entries of the recordings with the sign ●, their words and targets
// (the recording, the appointments, the warnings, LS-14 for «Kontingent voll» of a profile), the
// replaced PIN without content and target (AK-L-366); LS-22 the events «Aufnahme fertig» and
// «Aufnahme fehlgeschlagen», offered only with the right «Aufnahmen» (AK-L-219). The bell and the
// channels are stubbed with the contract's types; P12 runs them against the real server.

test.use({ serviceWorkers: 'block', timezoneId: 'Europe/Zurich' });

type Notification = components['schemas']['Notification'];

const RECORDING = '01JD0000000000000000000R01';
const at = new Date('2026-11-28T20:15:00+01:00').getTime();
const live = {
  ref: RECORDING,
  title: 'Testsendung Alpha',
  channelId: 1,
  channelName: 'Testkanal 1',
  at,
};

const entries = [
  { id: 9901, kind: 'live_recording_done', createdAt: '2026-11-28T21:00:00Z', live },
  {
    id: 9902,
    kind: 'live_recording_rejected',
    createdAt: '2026-11-28T20:00:00Z',
    live: { ...live, reason: 'quota_full' },
  },
  {
    id: 9903,
    kind: 'live_schedule_conflict',
    createdAt: '2026-11-28T19:00:00Z',
    readAt: '2026-11-28T19:30:00Z',
    live,
  },
  {
    id: 9904,
    kind: 'live_quota_rejected_profile',
    createdAt: '2026-11-28T18:00:00Z',
    live: { ref: RECORDING, profileName: 'Mia' },
  },
  { id: 9905, kind: 'profile_pin_changed', createdAt: '2026-11-28T17:00:00Z' },
  { id: 9906, kind: 'live_recording_deleted', createdAt: '2026-11-28T16:00:00Z', live },
] satisfies Notification[];

async function stubBell(page: Page, list: readonly unknown[]) {
  await page.route(/\/api\/v1\/notifications(\?.*)?$/, (route) =>
    route.fulfill({
      json: { notifications: list, total: list.length, unread: 5, offset: 0, limit: 50 },
    }),
  );
}

test('LS-23: the recordings in the bell, with sign, words and target @keyboard', async ({
  page,
}) => {
  await liveRights(page, { tv: true, recordings: true });
  await stubBell(page, entries);
  await page.goto('/notifications');
  const list = page.getByRole('list', { name: 'Benachrichtigungen' });
  const done = list.getByRole('link', { name: /^Ungelesen: Testsendung Alpha ist aufgenommen\./ });
  await expect(done).toContainText('Aufnahme fertig');
  await expect(done).toHaveAttribute('href', `/live/recordings/${RECORDING}`);
  await expect(done.locator('svg')).toHaveCount(1);
  const rejected = list.getByRole('link', {
    name: /Testsendung Alpha · Nicht aufgenommen: Der Speicher des Kontos war voll\./,
  });
  await expect(rejected).toContainText('Nicht aufgenommen');
  await expect(rejected).toHaveAttribute('href', `/live/recordings/${RECORDING}`);
  await expect(
    list.getByRole('link', { name: /Testsendung Alpha hat einen Konflikt\./ }),
  ).toHaveAttribute('href', '/live/scheduled/warnings');
  await expect(
    list.getByRole('link', {
      name: /Eine Aufnahme von Mia wurde nicht gemacht: Der Speicher des Kontos ist voll\./,
    }),
  ).toHaveAttribute('href', '/live/recordings/profiles');
  const pin = list.getByRole('link', { name: /Deine PIN wurde vom Hauptprofil geändert\./ });
  await expect(pin).toContainText('PIN geändert');
  // No content of the profile and no title in the entry of the PIN (E-28-63 (b)).
  await expect(pin).not.toContainText('Testsendung');
  await expect(
    list.getByRole('link', { name: /Das Hauptprofil hat Testsendung Alpha gelöscht\./ }),
  ).toHaveAttribute('href', '/live/recordings');
  await expect(page.locator('#content')).not.toContainText('{{');

  // Keyboard: Tab reaches the entry, Enter opens the recording.
  await resetFocus(page);
  await tabTo(page, done, 60);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(new RegExp(`/live/recordings/${RECORDING}$`));
});

/** `getMyChannels` of the real server; every channel offered, the events as stored. */
async function stubChannels(page: Page) {
  await page.route(/\/api\/v1\/me\/channels$/, async (route) => {
    const response = await route.fetch();
    const body = (await response.json()) as components['schemas']['ChannelSettings'];
    await route.fulfill({
      response,
      json: { ...body, liveTitles: { enabled: false, pinLocked: false } },
    });
  });
}

test('LS-22: «Aufnahme fertig» and «Aufnahme fehlgeschlagen» with the right «Aufnahmen» @keyboard', async ({
  page,
}) => {
  await liveRights(page, { tv: true, recordings: true });
  await stubChannels(page);
  await page.goto('/settings/notifications');
  await expect(
    page.getByRole('heading', { level: 1, name: 'Benachrichtigungskanäle' }),
  ).toBeVisible();
  await page
    .getByRole('button', { name: /^E-Mail/ })
    .first()
    .click();
  const done = page.getByRole('checkbox', { name: 'Live-TV: Aufnahme fertig' }).first();
  await expect(done).toBeVisible();
  await expect(
    page.getByRole('checkbox', { name: 'Live-TV: Aufnahme fehlgeschlagen' }).first(),
  ).toBeVisible();
  await resetFocus(page);
  await tabTo(page, done, 150);
  await page.keyboard.press('Space');
  await expect(done).toBeChecked();
  await resetFocus(page);
  await expectNoFocusTrap(page, 200);
});

test('LS-22 without «Aufnahmen»: the events of the recordings are not offered', async ({
  page,
}) => {
  await liveRights(page, { tv: true, recordings: false });
  await stubChannels(page);
  await page.goto('/settings/notifications');
  await page
    .getByRole('button', { name: /^E-Mail/ })
    .first()
    .click();
  await expect(page.getByRole('checkbox', { name: 'Live-TV: Erinnerungen' }).first()).toBeVisible();
  await expect(page.getByRole('checkbox', { name: /Live-TV: Aufnahme/ })).toHaveCount(0);
});
