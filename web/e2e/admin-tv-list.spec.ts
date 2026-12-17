import type { APIRequestContext, Locator, Page } from '@playwright/test';
import { CSRF } from './catalog';
import { expect, test } from './fixtures';
import {
  expectFocusOn,
  expectNoFocusTrap,
  expectVisibleFocus,
  resetFocus,
  tabTo,
} from './keyboard';
import { TABS_TO_PAGE_ACTION } from './admin';
import {
  BIG_GROUPS,
  BIG_LIST,
  BIG_PER_GROUP,
  addBigListFile,
  bigGroup,
  expectBarStaysOnFocus,
  removeSources,
} from './livetv';

// «Senderliste» of one source (concept 31 package 14, 20.3.8) by keyboard (rule 8) against the
// real administration API: a list file of 600 invented channels in 30 groups goes up with
// «Auswählen …», which leads into the channel list of the new source; nothing is in the offer yet.
// The groups are one Tab stop with ↑/↓, Home and End inside; Space chooses a group, Enter on its
// name opens its channels, Space there makes an exception; «Übernehmen …» opens the dialog, Escape
// closes it onto its button, the confirming button names the action with its count, and the focus
// lands on the title of «Unterwegs» (or of the list) after it. Leaving with a draft asks first.
// Taking a channel out shows the facts and a danger button with the count; a change of the list
// meanwhile (through the API) is refused and keeps the draft. Below 1100 px the channels are a
// step of their own with «Alle Gruppen» back. Back leaves for «Quellen»; visible focus, no focus
// trap. Every address is a `.example` name: nothing is received.

const NAME = 'E2E Gross';
const TOTAL = BIG_GROUPS * BIG_PER_GROUP;

/** The box of group `n` in the groups table. */
const groupBox = (page: Page, n: number): Locator =>
  page.getByRole('checkbox', { name: `${bigGroup(n)} wählen: alle Sender, auch neue` });

/**
 * Another administrator changes the stored channel list meanwhile: one channel `name` is marked
 * through the API, which gives the list a new version.
 */
async function markThroughApi(owner: APIRequestContext, sourceId: number, name: string) {
  const base = `/api/v1/admin/live/sources/${sourceId}/list`;
  const found = await owner.post(`${base}/preview`, {
    headers: CSRF,
    data: { steps: [], filter: { q: name }, limit: 10 },
  });
  expect(found.status(), await found.text()).toBe(200);
  const page = (await found.json()) as {
    listVersion: number;
    entries: { id: number; name: string }[];
  };
  const id = page.entries.find((entry) => entry.name === name)?.id;
  expect(id, name).toBeDefined();
  const applied = await owner.post(`${base}/apply`, {
    headers: CSRF,
    data: { steps: [{ kind: 'mark', entryIds: [id] }], targets: [], listVersion: page.listVersion },
  });
  expect(applied.status(), await applied.text()).toBe(200);
}

/**
 * Where the row with the focus stands: its top and bottom, the bottom of the fixed header and the
 * top of the bar of the draft (the window's bottom without a bar).
 */
const focusedRowBand = (page: Page) =>
  page.evaluate(() => {
    const row = document.activeElement?.closest('tr');
    if (!row) return null;
    const box = row.getBoundingClientRect();
    const fixed = (element: Element) =>
      ['fixed', 'sticky'].includes(getComputedStyle(element).position);
    const headerBottom = Math.max(
      0,
      ...[...document.querySelectorAll('header')]
        .filter(fixed)
        .map((header) => header.getBoundingClientRect().bottom),
    );
    const bar = document.querySelector('[data-draft-bar]');
    const barTop = bar ? bar.getBoundingClientRect().top : window.innerHeight;
    return {
      top: Math.round(box.top),
      bottom: Math.round(box.bottom),
      headerBottom: Math.round(headerBottom),
      barTop: Math.round(barTop),
    };
  });

/**
 * Walks `steps` rows down and back up with the arrows; after every step the focused row stands
 * fully between the fixed header and the bar of the draft (scroll padding, WCAG 2.2 2.4.11).
 */
async function walkRows(page: Page, steps: number) {
  for (const key of ['ArrowDown', 'ArrowUp']) {
    for (let step = 0; step < steps; step += 1) {
      await page.keyboard.press(key);
      await expectRowInside(page);
    }
  }
}

/** The focused row stands fully between the fixed header and the bar of the draft. */
async function expectRowInside(page: Page) {
  await expect
    .poll(async () => {
      const band = await focusedRowBand(page);
      return band !== null && band.top >= band.headerBottom && band.bottom <= band.barTop
        ? 'inside'
        : JSON.stringify(band);
    })
    .toBe('inside');
}

/**
 * Space on a row that starts the draft, and ↓ at once, before the bar of the draft is drawn (QA
 * N1): the row the focus went to does not stay under the bar when it comes.
 */
async function chooseAndStep(page: Page) {
  await page.keyboard.press('Space');
  await page.keyboard.press('ArrowDown');
  await expectRowInside(page);
}

/** The top of the first record row of each table, rounded. */
const firstRowTops = (tables: Locator[]) =>
  Promise.all(
    tables.map(async (table) =>
      Math.round((await table.locator('tbody tr[data-row-key]').first().boundingBox())?.y ?? -1),
    ),
  );

/** Whether the focus is inside `locator`. */
const focusIn = (locator: Locator) =>
  locator.evaluate((element) => element.contains(document.activeElement));

test('choose a group of a big source, make an exception and take it by keyboard @keyboard', async ({
  page,
  owner,
}) => {
  await removeSources(owner);
  await page.setViewportSize({ width: 1440, height: 900 });
  try {
    await page.goto('/admin/tv?tab=quellen');
    await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();

    // «Quelle hinzufügen», a name, the file; the file has no count, so the form asks what comes in.
    const add = page.getByRole('button', { name: 'Quelle hinzufügen' });
    await resetFocus(page);
    await tabTo(page, add, TABS_TO_PAGE_ACTION + 4);
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog', { name: 'Quelle hinzufügen' });
    await expectFocusOn(page, dialog.getByRole('textbox', { name: /^Name/ }));
    await page.keyboard.type(NAME);
    await tabTo(page, dialog.getByRole('button', { name: 'Datei wählen …' }), 4);
    const chooser = page.waitForEvent('filechooser');
    await page.keyboard.press('Enter');
    await (
      await chooser
    ).setFiles({
      name: 'e2e-gross.m3u',
      mimeType: 'audio/x-mpegurl',
      buffer: Buffer.from(BIG_LIST),
    });
    await expect(dialog.getByText(/^e2e-gross\.m3u \(\d+ kB\): /)).toBeVisible();
    // Without a count «Auswählen …» is preselected, and the button says where it leads.
    const choose = dialog.getByRole('radio', { name: /^Auswählen …/ });
    await expect(choose).toBeChecked();
    await tabTo(page, choose, 8);
    await tabTo(page, dialog.getByRole('button', { name: 'Hinzufügen und auswählen' }), 8);
    await page.keyboard.press('Enter');

    // The channel list of the new source: nothing in the offer yet.
    await expect(page).toHaveURL(/\/admin\/tv\/sources\/\d+$/);
    const sourceId = Number(/\/sources\/(\d+)$/.exec(page.url())?.[1]);
    const listTitle = page.getByRole('heading', { level: 2, name: `Senderliste von «${NAME}»` });
    await expect(listTitle).toBeVisible();
    await expect(page.getByText('Noch nichts im Angebot.')).toBeVisible();
    await expect(page.getByText(`0 von ${TOTAL} Sendern im Angebot`).first()).toBeVisible();
    const groups = page.getByRole('table', { name: 'Gruppen der Quelle' });
    const channels = page.getByRole('table', { name: 'Sender der Quelle' });
    await expect(groupBox(page, 1)).toBeVisible();
    // At 1440 × 900 the first rows of both lists stand in the window without scrolling.
    for (const row of [groups.getByRole('row').nth(1), channels.getByRole('row').nth(1)]) {
      const box = await row.boundingBox();
      expect(box).not.toBeNull();
      expect(box!.y + box!.height).toBeLessThanOrEqual(900);
    }
    // From 1100 px both tables fit their panes: no sideways scroll that would hide a box or the
    // state of a channel.
    for (const width of [1100, 1280, 1920, 1440]) {
      await page.setViewportSize({ width, height: 900 });
      for (const table of [groups, channels]) {
        await expect
          .poll(() =>
            table.evaluate((element) => {
              const frame = element.parentElement;
              return frame ? frame.scrollWidth - frame.clientWidth : -1;
            }),
          )
          .toBe(0);
      }
    }

    // The groups are one Tab stop: ↓, End and Home move inside, Tab leaves after the row.
    await resetFocus(page);
    await tabTo(page, groupBox(page, 1), 60);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, groupBox(page, 2));
    await page.keyboard.press('End');
    await expectFocusOn(page, groupBox(page, BIG_GROUPS));
    await page.keyboard.press('Home');
    await expectFocusOn(page, groupBox(page, 1));

    // Space chooses the group: all its channels, new ones come along; nothing is applied yet. The
    // step is spoken, not shown above the panes: no list moves under the pointer.
    const before = await firstRowTops([groups, channels]);
    await page.keyboard.press('Space');
    await expect(groupBox(page, 1)).toBeChecked();
    await expect(groups.getByText('Entwurf: alle, neue kommen dazu')).toBeVisible();
    const bar = page.getByRole('region', { name: 'Entwurf der Senderliste' });
    await expect(bar.getByText(`${BIG_PER_GROUP} kommen dazu`)).toBeVisible();
    await expect(page.getByRole('status').filter({ hasText: /gewählt: / })).toHaveCount(1);
    expect(await firstRowTops([groups, channels])).toEqual(before);

    // The channels by keyboard: down and up again, the focused row never under the header or
    // under the bar of the draft.
    await resetFocus(page);
    await tabTo(page, channels.getByRole('checkbox').first(), 60);
    await walkRows(page, 22);
    // Into the bar of the draft and back: the page does not scroll (QA D5 on the bulk bar).
    await expectBarStaysOnFocus(page, bar, 'the bar of the draft');

    // Leaving with a draft asks first: Enter stays (the default) and the draft stays.
    const crumb = page
      .getByRole('list', { name: 'Pfad in Fernsehen' })
      .getByRole('link', { name: 'Quellen' });
    const question = page.getByRole('alertdialog', {
      name: 'Seite mit ungespeicherten Änderungen verlassen?',
    });
    await resetFocus(page);
    await tabTo(page, crumb, 60);
    await page.keyboard.press('Enter');
    await expectFocusOn(page, question.getByRole('button', { name: 'Auf der Seite bleiben' }));
    await page.keyboard.press('Enter');
    await expect(question).toHaveCount(0);
    await expect(page).toHaveURL(/\/admin\/tv\/sources\/\d+$/);
    await expect(bar.getByText(`${BIG_PER_GROUP} kommen dazu`)).toBeVisible();
    // «Verwerfen und verlassen» leaves and drops it: Back finds the list without a draft.
    await resetFocus(page);
    await tabTo(page, crumb, 60);
    await page.keyboard.press('Enter');
    await tabTo(page, question.getByRole('button', { name: 'Verwerfen und verlassen' }), 4);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/admin\/tv\?tab=quellen$/);
    await page.goBack();
    await expect(listTitle).toBeVisible();
    await expect(groupBox(page, 1)).not.toBeChecked();
    await expect(bar.getByText(`${BIG_PER_GROUP} kommen dazu`)).toHaveCount(0);
    // The group again, by keyboard, at 1100 px where the next row stands where the bar comes: ↓
    // right after Space brings that row into view above the bar.
    await page.setViewportSize({ width: 1100, height: 900 });
    await resetFocus(page);
    await tabTo(page, groupBox(page, 1), 60);
    await chooseAndStep(page);
    await expectFocusOn(page, groupBox(page, 2));
    await page.keyboard.press('ArrowUp');
    await expectFocusOn(page, groupBox(page, 1));
    await page.setViewportSize({ width: 1440, height: 900 });
    await expect(groupBox(page, 1)).toBeChecked();
    await expect(bar.getByText(`${BIG_PER_GROUP} kommen dazu`)).toBeVisible();

    // Tab reaches the group's name, the next Tab leaves the table.
    await page.keyboard.press('Tab');
    const name1 = groups.getByRole('button', { name: new RegExp(`^${bigGroup(1)}`) });
    await expectFocusOn(page, name1);
    await page.keyboard.press('Tab');
    expect(await focusIn(groups)).toBe(false);

    // Shift+Tab comes back onto the name; Enter opens its channels, the pane's title takes the
    // focus.
    await page.keyboard.press('Shift+Tab');
    await expectFocusOn(page, name1);
    await page.keyboard.press('Enter');
    const title = page.getByRole('heading', { level: 3, name: `«${bigGroup(1)}»` });
    await expect(title).toBeFocused();
    const inGroup = page.getByRole('table', { name: `Sender in ${bigGroup(1)}` });
    const first = inGroup.getByRole('checkbox', { name: 'E2E Kanal 01-01 markieren' });
    await tabTo(page, first, 40);
    await expect(first).toBeChecked();
    // Space takes one channel out: an exception of the chosen group, which keeps following.
    await page.keyboard.press('Space');
    await expect(first).not.toBeChecked();
    await expect(inGroup.getByRole('cell', { name: 'ausgenommen' })).toBeVisible();
    // The group's head lists it with «Wieder markieren».
    await expect(page.getByText('Ausgenommen (1)')).toBeVisible();
    await expect(
      page.getByRole('button', { name: 'Wieder markieren: E2E Kanal 01-01' }),
    ).toBeVisible();
    await expect(bar.getByText(`${BIG_PER_GROUP - 1} kommen dazu`)).toBeVisible();
    await expect(groups.getByText('Entwurf: alle ausser 1, neue kommen dazu')).toBeVisible();

    // «Übernehmen …»: Escape closes the dialog onto its button.
    const applyOpen = bar.getByRole('button', { name: 'Übernehmen …' });
    await tabTo(page, applyOpen, 60);
    await page.keyboard.press('Enter');
    const apply = page.getByRole('dialog', { name: `Senderliste von «${NAME}» übernehmen` });
    await expect(apply.getByText(`${BIG_PER_GROUP - 1} Sender kommen ins Angebot`)).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(apply).toHaveCount(0);
    await expectFocusOn(page, applyOpen);

    // Enter again: the suggested group without the prefix, and the button names the action.
    await page.keyboard.press('Enter');
    await expect(apply.getByRole('combobox', { name: `Gruppe für ${bigGroup(1)}` })).toHaveValue(
      'Neue Gruppe «E2E Gruppe 01»',
    );
    const confirm = apply.getByRole('button', {
      name: `${BIG_PER_GROUP - 1} Sender ins Angebot nehmen`,
    });
    await tabTo(page, confirm, 20);
    await page.keyboard.press('Enter');
    await expect(apply).toHaveCount(0);
    const result = page.getByText(
      `Übernommen: ${BIG_PER_GROUP - 1} Sender neu im Angebot. Logos und Programmdaten sind unterwegs.`,
    );
    await expect(result).toBeVisible();
    // Under the head, in the window, not after the long list of groups (QA N3).
    await expect(result).toBeInViewport();
    await expect(page.locator('section[aria-labelledby="source-list-title"]')).toContainText(
      'Übernommen:',
    );
    // Both panes fit their frames and a channel's state stands on one line (design review N-4).
    const offered = inGroup.getByText('im Angebot', { exact: true }).first();
    await expect(offered).toBeVisible();
    for (const width of [1100, 1280, 1440, 1920]) {
      await page.setViewportSize({ width, height: 900 });
      await expect
        .poll(() =>
          page.evaluate(() =>
            [...document.querySelectorAll('table')].map((table) => {
              const frame = table.parentElement;
              return frame ? frame.scrollWidth - frame.clientWidth : -1;
            }),
          ),
        )
        .toEqual([0, 0]);
      expect(await offered.evaluate((state) => state.getClientRects().length), `${width}`).toBe(1);
    }
    // At 768 and 390 no sideways scroll either: below 768 px a long state wraps and a long name
    // ends with an ellipsis (QA D7: «wird Ausnahme» 330/357), and no cell cuts its text (the
    // facts line under the name, 15 px at 390 in QA 3).
    for (const [width, height] of [
      [768, 1024],
      [390, 844],
    ] as const) {
      await page.setViewportSize({ width, height });
      await expect(offered).toBeVisible();
      await expect
        .poll(() =>
          page.evaluate(() =>
            [...document.querySelectorAll('table')].map((table) => {
              const frame = table.parentElement;
              return frame ? frame.scrollWidth - frame.clientWidth : -1;
            }),
          ),
        )
        .toEqual([0, 0]);
      expect(
        await page.evaluate(() =>
          [...document.querySelectorAll('td, th')]
            .filter((cell) => cell.scrollWidth > cell.clientWidth + 1)
            .map((cell) => (cell.textContent ?? '').slice(0, 40)),
        ),
        `${width}: cells that cut their text`,
      ).toEqual([]);
    }
    await page.setViewportSize({ width: 1440, height: 900 });
    // The focus lands on the title of «Unterwegs» while the strip stands, else on the list's
    // title (the strip leaves once nothing was seen under way).
    const stripTitle = page.getByText(
      /^(Unterwegs|Fertig vorbereitet): \d+ Sender neu im Angebot$/,
    );
    await expect
      .poll(() =>
        page.evaluate(() => {
          const element = document.activeElement;
          return (
            element?.id === 'source-list-title' ||
            /^(Unterwegs|Fertig vorbereitet): \d+ Sender neu im Angebot$/.test(
              element?.textContent ?? '',
            )
          );
        }),
      )
      .toBe(true);
    if ((await stripTitle.count()) > 0) await expect(stripTitle).toBeFocused();
    else await expect(listTitle).toBeFocused();
    await expectVisibleFocus(page);
    await expect(
      page.getByText(`${BIG_PER_GROUP - 1} von ${TOTAL} Sendern im Angebot`).first(),
    ).toBeVisible();

    // Taking a channel out: Space in its row, then the facts before it leaves the offer.
    const second = inGroup.getByRole('checkbox', { name: 'E2E Kanal 01-02 markieren' });
    await tabTo(page, first, 40);
    await page.keyboard.press('ArrowDown');
    await expectFocusOn(page, second);
    await expect(second).toBeChecked();
    await page.keyboard.press('Space');
    await expect(second).not.toBeChecked();
    await expect(bar.getByText('1 fällt weg')).toBeVisible();
    await tabTo(page, applyOpen, 60);
    await page.keyboard.press('Enter');
    await expect(
      apply.getByRole('heading', { name: '1 Sender fällt aus dem Angebot' }),
    ).toBeVisible();
    await expect(apply.getByRole('heading', { name: 'Geht verloren' })).toBeVisible();
    await expect(apply.getByText(/^Die Nummer \d+ wird frei\.$/)).toBeVisible();
    await expect(apply.getByRole('heading', { name: 'Bleibt gespeichert' })).toBeVisible();
    await expect(
      apply.getByText(
        `«${bigGroup(1)}» bleibt gewählt; diese Sender werden dort Ausnahmen, neue Sender kommen weiter dazu.`,
      ),
    ).toBeVisible();
    await expect(
      apply.getByRole('heading', { name: `${BIG_PER_GROUP - 2} Sender bleiben im Angebot` }),
    ).toBeVisible();
    const takeOut = apply.getByRole('button', { name: '1 Sender aus dem Angebot nehmen' });
    await expect(takeOut).toBeEnabled();

    // Meanwhile the list changes through the API: the server refuses, the draft stays, and the
    // dialog reads the list anew; the second press takes the channel out.
    await markThroughApi(owner, sourceId, 'E2E Kanal 03-01');
    await tabTo(page, takeOut, 30);
    await page.keyboard.press('Enter');
    await expect(apply.getByText(/^Inzwischen hat sich die Senderliste geändert/)).toBeVisible();
    await expect(takeOut).toBeEnabled();
    await tabTo(page, takeOut, 30);
    await page.keyboard.press('Enter');
    await expect(apply).toHaveCount(0);
    await expect(page.getByText('Übernommen: 1 Sender aus dem Angebot genommen.')).toBeVisible();
    // Nothing joined: the focus goes to the list's title.
    await expectFocusOn(page, listTitle);
    await expect(second).not.toBeChecked();
    // 19 less the one taken out, plus the one marked through the API.
    await expect(
      page.getByText(`${BIG_PER_GROUP - 1} von ${TOTAL} Sendern im Angebot`).first(),
    ).toBeVisible();

    // Below 1100 px the channels are a step of their own: «Alle Gruppen» leads back to the group.
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(groups).toBeHidden();
    const back = page.getByRole('button', { name: 'Alle Gruppen' });
    await resetFocus(page);
    await tabTo(page, back, 60);
    await page.keyboard.press('Enter');
    await expect(groups).toBeVisible();
    await expectFocusOn(page, name1);
    await page.keyboard.press('Enter');
    await expect(title).toBeFocused();
    await expect(groups).toBeHidden();
    // The rows of the step by keyboard: never under the fixed header. The table's one Tab stop is
    // the row used last; Home goes to the first.
    await tabTo(page, second, 40);
    await page.keyboard.press('Home');
    await expectFocusOn(page, first);
    await walkRows(page, BIG_PER_GROUP - 1);
    await expect(page.locator('#content')).not.toContainText('{{');
    await expect(page.locator('#content')).not.toContainText('tv.example');

    await resetFocus(page);
    await expectNoFocusTrap(page, 120);

    // Back leaves for «Quellen», where the dialog led from.
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goBack();
    await expect(page).toHaveURL(/\/admin\/tv\?tab=quellen$/);
  } finally {
    await removeSources(owner);
  }
});

test.describe('the ways into the channel list', () => {
  // The result of a sync comes from page.route (a list from a file is never synced); requests
  // through the service worker would pass it by.
  test.use({ serviceWorkers: 'block' });

  test('«Neue zeigen» starts it with the filter «Neu», the hint of «Sender» with its search @keyboard', async ({
    page,
    owner,
  }) => {
    await removeSources(owner);
    await page.setViewportSize({ width: 1440, height: 900 });
    try {
      const id = await addBigListFile(owner, NAME);
      // The report goes once it is closed (the server's own DELETE, then no report any more).
      let dismissed = false;
      await page.route(`**/api/v1/admin/live/sources/${id}/sync-report`, async (route) => {
        dismissed = true;
        await route.fallback();
      });
      await page.route('**/api/v1/admin/live/sources', async (route) => {
        const response = await route.fetch();
        const body = (await response.json()) as { sources: { id: number }[] };
        await route.fulfill({
          response,
          json: {
            sources: body.sources.map((source) =>
              source.id === id && !dismissed
                ? {
                    ...source,
                    syncReport: {
                      at: new Date().toISOString(),
                      scheduled: true,
                      newOther: { channels: 3, groups: [bigGroup(2)] },
                    },
                  }
                : source,
            ),
          },
        });
      });
      await page.goto('/admin/tv?tab=quellen');
      await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();

      // «Neue zeigen» below the result of the sync: the channels of every group, only the new.
      const showNew = page.getByRole('link', { name: `Neue in ${NAME} zeigen` });
      await resetFocus(page);
      await tabTo(page, showNew, 60);
      await expectVisibleFocus(page);
      await page.keyboard.press('Enter');
      await expect(page).toHaveURL(new RegExp(`/admin/tv/sources/${id}\\?new=true$`));
      await expect(
        page.getByRole('heading', { level: 3, name: 'Alle Sender der Quelle' }),
      ).toBeVisible();
      await expect(
        page.getByRole('button', { name: 'Filter Neu: Ja, seit einem Abgleich entfernen' }),
      ).toBeVisible();
      await page.goBack();
      await expect(page).toHaveURL(/\/admin\/tv\?tab=quellen$/);

      // «Schliessen» closes the result of the sync; the focus goes to the page's title.
      const close = page.getByRole('button', {
        name: `Ergebnis des Abgleichs von ${NAME} schliessen`,
      });
      await resetFocus(page);
      await tabTo(page, close, 60);
      await page.keyboard.press('Enter');
      await expect(close).toHaveCount(0);
      await expect(showNew).toHaveCount(0);
      await expect(page.getByRole('heading', { level: 1, name: 'Fernsehen' })).toBeFocused();

      // «Sender» by arrows; nothing of the source is in the offer, so a search names the matches
      // in its channel list, and the address keeps the search.
      const sources = page.getByRole('tab', { name: 'Quellen' });
      await resetFocus(page);
      await tabTo(page, sources, 30);
      await page.keyboard.press('ArrowRight');
      await expectFocusOn(page, page.getByRole('tab', { name: 'Sender' }));
      const search = page.getByRole('searchbox', { name: /^Suchen/ });
      await tabTo(page, search, 10);
      await page.keyboard.type('Kanal 07-1');
      await expect(page).toHaveURL(/\/admin\/tv\?tab=sender&q=Kanal(%20|\+)07-1$/);
      const hint = page.getByRole('link', {
        name: new RegExp(`Sender mit «Kanal 07-1» bei «${NAME}»$`),
      });
      await tabTo(page, hint, 20);
      await expectVisibleFocus(page);
      await page.keyboard.press('Enter');

      // The channel list starts with that search across all groups; each hit names its group.
      await expect(page).toHaveURL(new RegExp(`/admin/tv/sources/${id}\\?q=Kanal(%20|\\+)07-1$`));
      await expect(
        page.getByRole('heading', { level: 3, name: 'Alle Sender der Quelle' }),
      ).toBeVisible();
      await expect(
        page.getByRole('searchbox', { name: /In der ganzen Senderliste suchen/ }),
      ).toHaveValue('Kanal 07-1');
      const hits = page.getByRole('table', { name: 'Sender der Quelle' });
      await expect(hits.getByText('E2E Kanal 07-10')).toBeVisible();
      await expect(hits.getByText(bigGroup(7)).first()).toBeVisible();
      await expect(page.locator('#content')).not.toContainText('{{');
      await resetFocus(page);
      await expectNoFocusTrap(page, 120);

      // Back returns to «Sender» with its search.
      await page.goBack();
      await expect(page).toHaveURL(/\/admin\/tv\?tab=sender&q=Kanal(%20|\+)07-1$/);
      await expect(page.getByRole('searchbox', { name: /^Suchen/ })).toHaveValue('Kanal 07-1');
    } finally {
      await removeSources(owner);
    }
  });
});
