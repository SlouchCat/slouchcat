import type { APIRequestContext, Page } from '@playwright/test';
import { CSRF } from './catalog';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import { addListFile, removeSources } from './livetv';

// What «Fernsehen» begins with (concept 34, section 6) by keyboard (rule 8): a draft goes on where
// it stopped or is discarded after a question, new channels are put away, and the channel lists
// and sources stand above the overview. The lists and the draft are the server's own; only the
// number of new channels comes from a route, as it needs a second sync of a provider. Then the
// quality of a channel in its dialog. Nothing is received: every address is reserved (`.example`).

test.use({ serviceWorkers: 'block' });

const DRAFT = 'E2E Entwurf';
const SOURCE = 'E2E Quelle';

/** A source from a file that is begun and not saved. */
async function addDraft(owner: APIRequestContext): Promise<number> {
  const response = await owner.post('/api/v1/admin/live/sources/file', {
    headers: CSRF,
    multipart: {
      name: DRAFT,
      setup: 'true',
      file: {
        name: 'e2e-entwurf.m3u',
        mimeType: 'audio/x-mpegurl',
        buffer: Buffer.from('#EXTM3U\n#EXTINF:-1,E2E Vier\nhttps://tv.example/vier.ts\n'),
      },
    },
  });
  expect(response.status(), await response.text()).toBe(201);
  return ((await response.json()) as { id: number }).id;
}

/** Three new channels at `sourceId` until they are seen. */
async function mockNew(page: Page, sourceId: number): Promise<{ seen: () => unknown }> {
  let seen: unknown;
  await page.route('**/api/v1/admin/live/sources', async (route) => {
    const response = await route.fetch();
    const body = (await response.json()) as {
      sources: { id: number; offer?: { newEntries: number } }[];
    };
    for (const source of body.sources) {
      if (source.id === sourceId && source.offer && !seen) source.offer.newEntries = 3;
    }
    await route.fulfill({ response, json: body });
  });
  await page.route(`**/api/v1/admin/live/sources/${sourceId}/list/seen`, async (route) => {
    seen = route.request().postDataJSON();
    await route.fulfill({ json: { updated: 3 } });
  });
  return { seen: () => seen };
}

test('the start of live TV by keyboard: new channels, the lists and a draft @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  try {
    const sourceId = await addListFile(owner, SOURCE);
    const draftId = await addDraft(owner);
    const fresh = await mockNew(page, sourceId);
    await page.goto('/admin');
    await page.goto('/admin/tv');
    const title = page.getByRole('heading', { level: 1, name: 'Fernsehen' });
    await expect(title).toBeVisible();

    // «Nicht mehr zeigen» puts the notice away; the title takes the focus.
    await expect(page.getByText(`3 neue Kanäle bei ${SOURCE}`)).toBeVisible();
    const hide = page.getByRole('button', { name: 'Nicht mehr zeigen' });
    await resetFocus(page);
    await tabTo(page, hide, 40);
    await expectVisibleFocus(page);
    await page.keyboard.press('Enter');
    await expect(hide).toHaveCount(0);
    expect(fresh.seen()).toMatchObject({ all: true });
    await expect(title).toBeFocused();

    // The channel lists and the source in use; the draft is none of them.
    const lists = page.getByRole('region', { name: 'Kanallisten' });
    await expect(lists.getByRole('link', { name: /E2E Nachrichten/ })).toContainText('2 Kanäle');
    const used = page.getByRole('region', { name: 'Quellen in Gebrauch' });
    await expect(used).toContainText(SOURCE);
    await expect(used).not.toContainText(DRAFT);
    const change = lists.getByRole('link', { name: 'Kanallisten ändern' });
    await tabTo(page, change, 40);
    await expectVisibleFocus(page);

    // The draft: Escape keeps it and gives the focus back, Enter discards it.
    const draft = page.getByRole('region', { name: `${DRAFT}: angefangen` });
    await expect(draft.getByRole('link', { name: `Mit ${DRAFT} weitermachen` })).toHaveAttribute(
      'href',
      `/admin/tv/quelle/${draftId}/einrichten?schritt=2`,
    );
    const discard = draft.getByRole('button', { name: `Entwurf von ${DRAFT} verwerfen` });
    await resetFocus(page);
    await tabTo(page, discard, 40);
    await page.keyboard.press('Enter');
    const confirm = page.getByRole('alertdialog', { name: `Entwurf von ${DRAFT} verwerfen?` });
    await expect(confirm).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(confirm).toHaveCount(0);
    await expectFocusOn(page, discard);
    await page.keyboard.press('Enter');
    await tabTo(page, confirm.getByRole('button', { name: 'Entwurf verwerfen' }), 5);
    await page.keyboard.press('Enter');
    await expect(page.getByText(`Der Entwurf von ${DRAFT} ist verworfen.`)).toBeVisible();
    await expect(draft).toHaveCount(0);
    await expect(title).toBeFocused();
    await expect(page.locator('#content')).not.toContainText('{{');

    await resetFocus(page);
    await expectNoFocusTrap(page);
    await page.goBack();
    await expect(page).toHaveURL(/\/admin$/);
  } finally {
    await removeSources(owner);
  }
});

test('the first channels: the way in by keyboard while there is no source @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  await page.goto('/admin/tv');
  await expect(page.getByRole('heading', { name: 'Noch keine Kanäle' })).toBeVisible();
  const add = page.getByRole('link', { name: 'Kanäle hinzufügen' });
  await expect(add).toHaveAttribute('href', '/admin/tv/neu');
  await resetFocus(page);
  await tabTo(page, add, 40);
  await expectVisibleFocus(page);
});

test('the quality of a channel by keyboard in its dialog @keyboard', async ({ page, owner }) => {
  await removeSources(owner);
  try {
    const sourceId = await addListFile(owner, SOURCE);
    // The qualities the source carries of the channel, one of them a channel of its own.
    await page.route(`**/api/v1/admin/live/sources/${sourceId}/entries/search`, async (route) => {
      const response = await route.fetch();
      const body = (await response.json()) as {
        entries: { ref: { entryId: number }; channelId?: number; qualities: object[] }[];
      };
      for (const entry of body.entries) {
        entry.qualities = [
          { entryId: entry.ref.entryId, quality: 'HD', channelId: entry.channelId },
          { entryId: 900_001, quality: 'SD' },
          { entryId: 900_002, quality: 'UHD', channelId: 900_002 },
        ];
      }
      await route.fulfill({ response, json: body });
    });
    let sent: unknown;
    await page.route(/\/api\/v1\/admin\/live\/channels\/\d+$/, async (route) => {
      sent = route.request().postDataJSON();
      await route.fulfill({
        status: 409,
        contentType: 'application/problem+json',
        json: { type: 'about:blank', title: 'e2e', status: 409, code: 'live_quality_in_use' },
      });
    });
    await page.goto('/admin/tv?tab=sender');
    const edit = page.getByRole('button', { name: 'Bearbeiten: E2E Eins' });
    await expect(edit).toBeVisible();
    await edit.focus();
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog', { name: 'E2E Eins bearbeiten' });
    const quality = dialog.getByRole('combobox', { name: 'Qualität' });
    await tabTo(page, quality, 20);
    await expectVisibleFocus(page);
    await expect(
      quality.getByRole('option', { name: 'UHD (schon ein eigener Kanal)' }),
    ).toBeDisabled();
    await page.keyboard.press('S');
    await expect(quality.locator('option:checked')).toHaveText('SD');
    await tabTo(page, dialog.getByRole('button', { name: 'Speichern' }), 20);
    await page.keyboard.press('Enter');
    // Refused at the field; the dialog stays, and Escape leads back to the row.
    await expect(
      dialog.getByText('Diese Qualität ist bereits ein eigener Sender im Fernsehen.'),
    ).toBeVisible();
    expect(sent).toMatchObject({ entryId: 900_001 });
    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);
    await expectFocusOn(page, edit);
  } finally {
    await removeSources(owner);
  }
});
